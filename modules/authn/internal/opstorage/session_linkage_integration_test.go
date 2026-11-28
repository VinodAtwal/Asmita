//go:build integration

package opstorage

import (
	"context"
	"io"
	"log/slog"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/zitadel/oidc/v3/pkg/oidc"
	"github.com/zitadel/oidc/v3/pkg/op"

	"github.com/VinodAtwal/Asmita/libs/tenancy"
	auditstore "github.com/VinodAtwal/Asmita/modules/audit"
	auditcontract "github.com/VinodAtwal/Asmita/modules/audit/contract"
	"github.com/VinodAtwal/Asmita/modules/authn/contract"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/issuer"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/session"
)

// withTx runs fn on an RLS-scoped transaction — a raw query on the tenant pool
// has no tenant context, so RLS would filter every row out.
func withTx(ctx context.Context, tenant tenancy.Tenant, pool *pgxpool.Pool, fn func(pgx.Tx) error) error {
	tx, err := tenancy.Begin(ctx, pool, tenant)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// fakeAuthRequest is a complete op.AuthRequest (and therefore op.TokenRequest and
// tokenRequestMeta) so the code-exchange path can be exercised without HTTP.
type fakeAuthRequest struct {
	id       string
	clientID string
	subject  string
	scopes   []string
	amr      []string
	authTime time.Time
}

func (f fakeAuthRequest) GetID() string                         { return f.id }
func (f fakeAuthRequest) GetACR() string                        { return "" }
func (f fakeAuthRequest) GetAMR() []string                      { return f.amr }
func (f fakeAuthRequest) GetAudience() []string                 { return []string{f.clientID} }
func (f fakeAuthRequest) GetAuthTime() time.Time                { return f.authTime }
func (f fakeAuthRequest) GetClientID() string                   { return f.clientID }
func (f fakeAuthRequest) GetCodeChallenge() *oidc.CodeChallenge { return nil }
func (f fakeAuthRequest) GetNonce() string                      { return "" }
func (f fakeAuthRequest) GetRedirectURI() string                { return "https://client.test/cb" }
func (f fakeAuthRequest) GetResponseType() oidc.ResponseType {
	return oidc.ResponseTypeCode
}
func (f fakeAuthRequest) GetResponseMode() oidc.ResponseMode { return "" }
func (f fakeAuthRequest) GetScopes() []string                { return f.scopes }
func (f fakeAuthRequest) GetState() string                   { return "" }
func (f fakeAuthRequest) GetSubject() string                 { return f.subject }
func (f fakeAuthRequest) Done() bool                         { return true }

var (
	_ op.AuthRequest   = fakeAuthRequest{}
	_ op.TokenRequest  = fakeAuthRequest{}
	_ tokenRequestMeta = fakeAuthRequest{}
)

func opTestEnv(t *testing.T) (*pgxpool.Pool, *pgxpool.Pool, *pgxpool.Pool) {
	t.Helper()
	if os.Getenv("DATABASE_URL") == "" && os.Getenv("CI") == "" {
		t.Skip("DATABASE_URL unset; skipping integration test")
	}
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		dsn = "postgres://asmita:asmita@localhost:5432/asmita?sslmode=disable"
	}
	ctx := context.Background()
	tenantDSN := os.Getenv("TENANT_DATABASE_URL")
	if tenantDSN == "" {
		tenantDSN = dsn
	}
	sysDSN := os.Getenv("SYSTEM_DATABASE_URL")
	if sysDSN == "" {
		sysDSN = dsn
	}
	owner, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("owner pool: %v", err)
	}
	tenantPool, err := tenancy.NewTenantPool(ctx, tenantDSN)
	if err != nil {
		owner.Close()
		t.Fatalf("tenant pool: %v", err)
	}
	sysPool, err := tenancy.NewSystemPool(ctx, sysDSN)
	if err != nil {
		owner.Close()
		tenantPool.Close()
		t.Fatalf("system pool: %v", err)
	}
	t.Cleanup(func() {
		tenantPool.Close()
		sysPool.Close()
		owner.Close()
	})
	return tenantPool, sysPool, owner
}

// TestSessionTokenLinkage is 023a §8 #11: the code exchange writes the session id
// onto both the access and the refresh token, upserts the connected-app grant in
// the same transaction, and the login session is bound to the auth request.
func TestSessionTokenLinkage(t *testing.T) {
	tenantPool, sysPool, ownerPool := opTestEnv(t)
	ctx := context.Background()
	tenant := tenancy.Tenant{ID: uuid.NewString(), Region: "local"}

	audit := auditstore.NewStore(tenantPool)
	store := session.New(tenantPool, audit, nil, nil, nil)
	st := New(Config{AccessTokenTTL: 15 * time.Minute, RefreshTokenTTL: 720 * time.Hour},
		Deps{Pool: tenantPool, Audit: audit, Log: noopLogger(), Sessions: store})

	// Clean + seed this tenant's client and a pending auth request.
	for _, q := range []string{
		`DELETE FROM authn.session_clients WHERE tenant_id=$1`,
		`DELETE FROM authn.session_devices WHERE tenant_id=$1`,
		`DELETE FROM authn.grants WHERE tenant_id=$1`,
		`DELETE FROM authn.sessions WHERE tenant_id=$1`,
		`DELETE FROM authn.access_tokens WHERE tenant_id=$1`,
		`DELETE FROM authn.refresh_tokens WHERE tenant_id=$1`,
		`DELETE FROM authn.auth_requests WHERE tenant_id=$1`,
		`DELETE FROM authn.clients WHERE tenant_id=$1`,
	} {
		if _, err := sysPool.Exec(ctx, q, tenant.ID); err != nil {
			t.Fatalf("cleanup: %v", err)
		}
	}
	if _, err := sysPool.Exec(ctx, `
		INSERT INTO authn.clients (tenant_id, region, client_id, app_type, redirect_uris)
		VALUES ($1,$2,'link-client','spa','{https://client.test/cb}')`,
		tenant.ID, tenant.Region); err != nil {
		t.Fatalf("seed client: %v", err)
	}

	authReqID := uuid.NewString()
	if _, err := sysPool.Exec(ctx, `
		INSERT INTO authn.auth_requests (tenant_id, region, id, client_id, scopes, response_type, redirect_uri, expires_at)
		VALUES ($1,$2,$3,'link-client','{openid,profile}','code','https://client.test/cb', now() + interval '10 minutes')`,
		tenant.ID, tenant.Region, authReqID); err != nil {
		t.Fatalf("seed auth request: %v", err)
	}

	ctx = issuer.WithTenant(ctx, tenant, "t")
	if _, err := st.SetAuthRequestAuthorized(ctx, tenant, authReqID, "user-9",
		[]string{"pwd"}, "", 1, time.Now().UTC(), session.SessionInput{
			Device:   contract.DeviceInfo{Family: "Chrome", OS: "Windows", DeviceType: "desktop", Browser: "Chrome"},
			UAHash:   "abc123",
			IP:       "198.51.100.4",
			Location: &contract.Location{Country: "DE", City: "Berlin"},
		}); err != nil {
		t.Fatalf("SetAuthRequestAuthorized: %v", err)
	}

	var sessionID string
	if err := withTx(ctx, tenant, tenantPool, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx,
			`SELECT session_id FROM authn.auth_requests WHERE id=$1`, authReqID).Scan(&sessionID)
	}); err != nil {
		t.Fatalf("read auth_request session_id: %v", err)
	}
	if sessionID == "" {
		t.Fatal("auth_requests.session_id not set by login")
	}

	req := fakeAuthRequest{
		id: authReqID, clientID: "link-client", subject: "user-9",
		scopes: []string{"openid", "profile"}, amr: []string{"pwd"}, authTime: time.Now().UTC(),
	}
	accessID, refreshID, _, err := st.CreateAccessAndRefreshTokens(ctx, req, "")
	if err != nil {
		t.Fatalf("CreateAccessAndRefreshTokens: %v", err)
	}
	if accessID == "" || refreshID == "" {
		t.Fatalf("missing token ids: access=%q refresh=%q", accessID, refreshID)
	}

	var accessSession, refreshSession *string
	if err := withTx(ctx, tenant, tenantPool, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx,
			`SELECT session_id FROM authn.access_tokens WHERE id=$1`, accessID).Scan(&accessSession)
	}); err != nil {
		t.Fatalf("read access token: %v", err)
	}
	if err := withTx(ctx, tenant, tenantPool, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx,
			`SELECT session_id FROM authn.refresh_tokens WHERE id=$1`, hashRefreshToken(refreshID)).Scan(&refreshSession)
	}); err != nil {
		t.Fatalf("read refresh token: %v", err)
	}
	if accessSession == nil || *accessSession != sessionID {
		t.Errorf("access token session_id = %v, want %s", accessSession, sessionID)
	}
	if refreshSession == nil || *refreshSession != sessionID {
		t.Errorf("refresh token session_id = %v, want %s", refreshSession, sessionID)
	}

	// Grant + (session, client) membership recorded in the same exchange.
	var grantSession *string
	var revoked bool
	if err := withTx(ctx, tenant, tenantPool, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `
			SELECT session_id, revoked FROM authn.grants
			WHERE tenant_id=$1 AND subject='user-9' AND client_id='link-client'`,
			tenant.ID).Scan(&grantSession, &revoked)
	}); err != nil {
		t.Fatalf("read grant: %v", err)
	}
	if grantSession == nil || *grantSession != sessionID {
		t.Errorf("grant session_id = %v, want %s", grantSession, sessionID)
	}
	if revoked {
		t.Error("grant revoked after a fresh exchange")
	}
	var members int
	if err := withTx(ctx, tenant, tenantPool, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `
			SELECT count(*) FROM authn.session_clients
			WHERE tenant_id=$1 AND session_id=$2 AND client_id='link-client'`,
			tenant.ID, sessionID).Scan(&members)
	}); err != nil {
		t.Fatalf("read session_clients: %v", err)
	}
	if members != 1 {
		t.Errorf("session_clients rows = %d, want 1", members)
	}

	// The login itself is audited in-tx (023a §8 #11).
	var audits int
	if err := ownerPool.QueryRow(ctx, `
		SELECT count(*) FROM audit.audit_log
		WHERE tenant_id=$1 AND action='authn.session.created'`, tenant.ID).Scan(&audits); err != nil {
		t.Fatalf("count audit: %v", err)
	}
	if audits == 0 {
		t.Error("no authn.session.created audit row for the login")
	}
	// The session is still active after minting tokens (minting never touches it).
	var active bool
	if err := withTx(ctx, tenant, tenantPool, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx,
			`SELECT active FROM authn.sessions WHERE tenant_id=$1 AND id=$2`,
			tenant.ID, sessionID).Scan(&active)
	}); err != nil {
		t.Fatalf("read session: %v", err)
	}
	if !active {
		t.Error("session inactive after token minting")
	}
}

// TestStorageIsPending is 026c §8.1 #4: the ceremony-binding seam only accepts a
// live (unexpired, unfinished) pending request for the tenant.
func TestStorageIsPending(t *testing.T) {
	tenantPool, sysPool, _ := opTestEnv(t)
	ctx := context.Background()
	tenant := tenancy.Tenant{ID: uuid.NewString(), Region: "local"}
	audit := auditstore.NewStore(tenantPool)
	st := New(Config{}, Deps{Pool: tenantPool, Audit: audit, Log: noopLogger(), Sessions: session.New(tenantPool, audit, nil, nil, nil)})

	for _, q := range []string{
		`DELETE FROM authn.sessions WHERE tenant_id=$1`,
		`DELETE FROM authn.auth_requests WHERE tenant_id=$1`,
		`DELETE FROM authn.clients WHERE tenant_id=$1`,
	} {
		if _, err := sysPool.Exec(ctx, q, tenant.ID); err != nil {
			t.Fatalf("cleanup: %v", err)
		}
	}
	if _, err := sysPool.Exec(ctx, `
		INSERT INTO authn.clients (tenant_id, region, client_id, app_type, redirect_uris)
		VALUES ($1,$2,'pending-client','spa','{https://client.test/cb}')`,
		tenant.ID, tenant.Region); err != nil {
		t.Fatalf("seed client: %v", err)
	}
	liveID := uuid.NewString()
	expiredID := uuid.NewString()
	if _, err := sysPool.Exec(ctx, `
		INSERT INTO authn.auth_requests (tenant_id, region, id, client_id, scopes, response_type, redirect_uri, expires_at)
		VALUES ($1,$2,$3,'pending-client','{openid}','code','https://client.test/cb', now() + interval '10 minutes'),
		       ($1,$2,$4,'pending-client','{openid}','code','https://client.test/cb', now() - interval '1 minute')`,
		tenant.ID, tenant.Region, liveID, expiredID); err != nil {
		t.Fatalf("seed auth requests: %v", err)
	}

	ctx = issuer.WithTenant(ctx, tenant, "t")
	if ok, err := st.IsPending(ctx, tenant, liveID); err != nil || !ok {
		t.Fatalf("IsPending(live) = %v, %v; want true, nil", ok, err)
	}
	if ok, err := st.IsPending(ctx, tenant, expiredID); err != nil || ok {
		t.Fatalf("IsPending(expired) = %v, %v; want false, nil", ok, err)
	}
	if ok, err := st.IsPending(ctx, tenant, uuid.NewString()); err != nil || ok {
		t.Fatalf("IsPending(unknown) = %v, %v; want false, nil", ok, err)
	}
	// Once authorized (done), the request is no longer pending.
	if _, err := st.SetAuthRequestAuthorized(ctx, tenant, liveID, "user-1",
		[]string{"pwd"}, "", 1, time.Now().UTC(), session.SessionInput{}); err != nil {
		t.Fatalf("SetAuthRequestAuthorized: %v", err)
	}
	if ok, err := st.IsPending(ctx, tenant, liveID); err != nil || ok {
		t.Fatalf("IsPending(done) = %v, %v; want false, nil", ok, err)
	}
}

// TestSessionCreateFailClosed is 023a §7.8: a session-creation failure at login
// does not complete the auth request, and a create_failed audit row survives.
func TestSessionCreateFailClosed(t *testing.T) {
	tenantPool, sysPool, ownerPool := opTestEnv(t)
	ctx := context.Background()
	tenant := tenancy.Tenant{ID: uuid.NewString(), Region: "local"}

	audit := auditstore.NewStore(tenantPool)
	// A store with no audit recorder makes Create fail after the row insert.
	store := session.New(tenantPool, nilAuditRecorder{}, nil, nil, nil)
	st := New(Config{AccessTokenTTL: 15 * time.Minute, RefreshTokenTTL: 720 * time.Hour},
		Deps{Pool: tenantPool, Audit: audit, Log: noopLogger(), Sessions: store})

	for _, q := range []string{
		`DELETE FROM authn.session_devices WHERE tenant_id=$1`,
		`DELETE FROM authn.sessions WHERE tenant_id=$1`,
		`DELETE FROM authn.auth_requests WHERE tenant_id=$1`,
	} {
		if _, err := sysPool.Exec(ctx, q, tenant.ID); err != nil {
			t.Fatalf("cleanup: %v", err)
		}
	}
	authReqID := uuid.NewString()
	if _, err := sysPool.Exec(ctx, `
		INSERT INTO authn.auth_requests (tenant_id, region, id, client_id, scopes, response_type, redirect_uri, expires_at)
		VALUES ($1,$2,$3,'link-client','{openid}','code','https://client.test/cb', now() + interval '10 minutes')`,
		tenant.ID, tenant.Region, authReqID); err != nil {
		t.Fatalf("seed auth request: %v", err)
	}

	ctx = issuer.WithTenant(ctx, tenant, "t")
	_, err := st.SetAuthRequestAuthorized(ctx, tenant, authReqID, "user-10",
		[]string{"pwd"}, "", 1, time.Now().UTC(), session.SessionInput{
			Device: contract.DeviceInfo{Family: "Chrome", OS: "Windows", DeviceType: "desktop", Browser: "Chrome"},
		})
	if err == nil {
		t.Fatal("expected the login to fail when session creation fails")
	}

	var done bool
	var gotSession *string
	if e := withTx(ctx, tenant, tenantPool, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx,
			`SELECT done, session_id FROM authn.auth_requests WHERE id=$1`,
			authReqID).Scan(&done, &gotSession)
	}); e != nil {
		t.Fatalf("read auth request: %v", e)
	}
	if done {
		t.Error("auth request completed despite session creation failure")
	}
	if gotSession != nil {
		t.Errorf("session_id bound despite failure: %v", gotSession)
	}
	var rows int
	if err := sysPool.QueryRow(ctx, `
		SELECT count(*) FROM authn.sessions WHERE tenant_id=$1`, tenant.ID).Scan(&rows); err != nil {
		t.Fatalf("count sessions: %v", err)
	}
	if rows != 0 {
		t.Errorf("session rows = %d, want 0 (rolled back)", rows)
	}
	// The create_failed audit row survives the rollback of the login tx.
	var failed int
	if err := ownerPool.QueryRow(ctx, `
		SELECT count(*) FROM audit.audit_log
		WHERE tenant_id=$1 AND action='authn.session.create_failed'`, tenant.ID).Scan(&failed); err != nil {
		t.Fatalf("count audit: %v", err)
	}
	if failed == 0 {
		t.Error("no authn.session.create_failed audit row")
	}
}

// nilAuditRecorder fails every audit write, driving the Create failure path.
type nilAuditRecorder struct{}

func (nilAuditRecorder) RecordAudit(context.Context, pgx.Tx, auditcontract.Entry) error {
	return errAuditDown
}

var errAuditDown = errStr("audit recorder unavailable")

type errStr string

func (e errStr) Error() string { return string(e) }

func noopLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}
