//go:build integration

package opstorage

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/zitadel/oidc/v3/pkg/oidc"
	"github.com/zitadel/oidc/v3/pkg/op"

	"github.com/VinodAtwal/Asmita/libs/tenancy"
	"github.com/VinodAtwal/Asmita/libs/tenantconfig"
	auditstore "github.com/VinodAtwal/Asmita/modules/audit"
	"github.com/VinodAtwal/Asmita/modules/authn/contract"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/issuer"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/session"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/token"
)

// rotateEnv is a logged-in tenant with one subject, ready to mint and rotate.
type rotateEnv struct {
	st         *Storage
	tenant     tenancy.Tenant
	ctx        context.Context
	tenantPool *pgxpool.Pool
	sysPool    *pgxpool.Pool
	ownerPool  *pgxpool.Pool
	subject    string
}

func newRotateEnv(t *testing.T, subject string, clientIDs ...string) *rotateEnv {
	t.Helper()
	tenantPool, sysPool, ownerPool := opTestEnv(t)
	ctx := context.Background()
	tenant := tenancy.Tenant{ID: uuid.NewString(), Region: "local"}

	audit := auditstore.NewStore(tenantPool)
	st := New(Config{AccessTokenTTL: 15 * time.Minute, RefreshTokenTTL: 720 * time.Hour},
		Deps{Pool: tenantPool, Audit: audit, Log: noopLogger(), Sessions: session.New(tenantPool, audit, nil, nil, nil)})

	for _, cid := range clientIDs {
		if _, err := sysPool.Exec(ctx, `
			INSERT INTO authn.clients (tenant_id, region, client_id, app_type, redirect_uris)
			VALUES ($1,$2,$3,'spa','{https://client.test/cb}')`,
			tenant.ID, tenant.Region, cid); err != nil {
			t.Fatalf("seed client %s: %v", cid, err)
		}
	}
	return &rotateEnv{
		st: st, tenant: tenant, ctx: issuer.WithTenant(ctx, tenant, "t"),
		tenantPool: tenantPool, sysPool: sysPool, ownerPool: ownerPool, subject: subject,
	}
}

// login authorises a pending auth request for clientID, creating a real session
// and binding it to the auth request (023a).
func (e *rotateEnv) login(t *testing.T, clientID string) (authReqID, sessionID string) {
	t.Helper()
	authReqID = uuid.NewString()
	if _, err := e.sysPool.Exec(e.ctx, `
		INSERT INTO authn.auth_requests (tenant_id, region, id, client_id, scopes, response_type, redirect_uri, expires_at)
		VALUES ($1,$2,$3,$4,'{openid,profile}','code','https://client.test/cb', now() + interval '10 minutes')`,
		e.tenant.ID, e.tenant.Region, authReqID, clientID); err != nil {
		t.Fatalf("seed auth request: %v", err)
	}
	if _, err := e.st.SetAuthRequestAuthorized(e.ctx, e.tenant, authReqID, e.subject,
		[]string{"pwd"}, "", 1, time.Now().UTC(), session.SessionInput{
			Device: contract.DeviceInfo{Family: "Chrome", OS: "Windows", DeviceType: "desktop", Browser: "Chrome"},
			UAHash: "abc123", IP: "198.51.100.4",
			Location: &contract.Location{Country: "DE", City: "Berlin"},
		}); err != nil {
		t.Fatalf("SetAuthRequestAuthorized: %v", err)
	}
	if err := withTx(e.ctx, e.tenant, e.tenantPool, func(tx pgx.Tx) error {
		return tx.QueryRow(e.ctx,
			`SELECT session_id FROM authn.auth_requests WHERE id=$1`, authReqID).Scan(&sessionID)
	}); err != nil {
		t.Fatalf("read session_id: %v", err)
	}
	return authReqID, sessionID
}

// exchange performs the authorization-code grant, minting the first token pair.
func (e *rotateEnv) exchange(t *testing.T, authReqID, clientID string) (access, refresh string) {
	t.Helper()
	req := fakeAuthRequest{
		id: authReqID, clientID: clientID, subject: e.subject,
		scopes: []string{"openid", "profile", "offline_access"},
		amr:    []string{"pwd"}, authTime: time.Now().UTC(),
	}
	access, refresh, _, err := e.st.CreateAccessAndRefreshTokens(e.ctx, req, "")
	if err != nil {
		t.Fatalf("code exchange: %v", err)
	}
	if access == "" || refresh == "" {
		t.Fatalf("empty token ids: access=%q refresh=%q", access, refresh)
	}
	return access, refresh
}

type refreshState struct {
	familyID    string
	generation  int
	parentID    *string
	sessionID   *string
	consumedAt  *time.Time
	firstUsedAt *time.Time
	usedTimes   int
	expiration  time.Time
	idleExpires *time.Time
	revoked     bool
	scopes      []string
}

// refreshState reads a refresh row by its stored id — which is sha256(value),
// so looking one up by hash is itself proof that only hashes are at rest.
func (e *rotateEnv) refreshState(t *testing.T, storedID string) refreshState {
	t.Helper()
	var s refreshState
	if err := withTx(e.ctx, e.tenant, e.tenantPool, func(tx pgx.Tx) error {
		return tx.QueryRow(e.ctx, `
			SELECT family_id, generation, parent_id, session_id, consumed_at,
			       first_used_at, used_times, expiration, idle_expiration, revoked, scopes
			FROM authn.refresh_tokens WHERE id = $1`, storedID).
			Scan(&s.familyID, &s.generation, &s.parentID, &s.sessionID, &s.consumedAt,
				&s.firstUsedAt, &s.usedTimes, &s.expiration, &s.idleExpires, &s.revoked, &s.scopes)
	}); err != nil {
		t.Fatalf("read refresh row %s: %v", storedID, err)
	}
	return s
}

func (e *rotateEnv) count(t *testing.T, query string, args ...any) int {
	t.Helper()
	var n int
	if err := withTx(e.ctx, e.tenant, e.tenantPool, func(tx pgx.Tx) error {
		return tx.QueryRow(e.ctx, query, args...).Scan(&n)
	}); err != nil {
		t.Fatalf("count: %v", err)
	}
	return n
}

func (e *rotateEnv) auditCount(t *testing.T, action string) int {
	t.Helper()
	var n int
	if err := e.ownerPool.QueryRow(e.ctx,
		`SELECT count(*) FROM audit.audit_log WHERE tenant_id=$1 AND action=$2`,
		e.tenant.ID, action).Scan(&n); err != nil {
		t.Fatalf("count audit: %v", err)
	}
	return n
}

// assertInvalidGrant requires an oidc invalid_grant error (023b §7.9).
func assertInvalidGrant(t *testing.T, err error) {
	t.Helper()
	var oe *oidc.Error
	if !errors.As(err, &oe) {
		t.Fatalf("err = %v (%T), want *oidc.Error invalid_grant", err, err)
	}
	if oe.ErrorType != oidc.InvalidGrant {
		t.Fatalf("error type = %q, want %q", oe.ErrorType, oidc.InvalidGrant)
	}
}

// TestRefreshRotationSequential is 023b §8 #1/#2/#8/#10/#11/#12: hashing at
// rest, a fresh family on the code grant, one family across three rotations with
// generations 0→1→2, idle/absolute lifetimes capped by the session, the session
// carried, narrowed scopes inherited, and no token material in the audit trail.
func TestRefreshRotationSequential(t *testing.T) {
	e := newRotateEnv(t, "rot-user", "rot-client")
	authReqID, sessionID := e.login(t, "rot-client")
	access0, refresh0 := e.exchange(t, authReqID, "rot-client")

	if access0 == "" || refresh0 == "" {
		t.Fatal("empty token ids")
	}

	// #1: the raw refresh value is never a stored id.
	var rawStored int
	if err := e.ownerPool.QueryRow(e.ctx,
		`SELECT count(*) FROM authn.refresh_tokens WHERE id = $1`, refresh0).Scan(&rawStored); err != nil {
		t.Fatalf("raw lookup: %v", err)
	}
	if rawStored != 0 {
		t.Error("the raw refresh value is stored as a row id — only sha256(value) may be stored")
	}

	st0 := e.refreshState(t, hashRefreshToken(refresh0))
	if st0.familyID == "" {
		t.Error("code grant minted no token family")
	}
	if st0.generation != 0 {
		t.Errorf("code grant generation = %d, want 0", st0.generation)
	}
	if st0.parentID != nil {
		t.Errorf("code grant parent_id = %s, want NULL", *st0.parentID)
	}
	if st0.consumedAt != nil || st0.usedTimes != 0 {
		t.Errorf("fresh token consumed: consumed_at=%v used_times=%d", st0.consumedAt, st0.usedTimes)
	}
	if st0.sessionID == nil || *st0.sessionID != sessionID {
		t.Errorf("session_id = %v, want %s", st0.sessionID, sessionID)
	}
	if st0.revoked {
		t.Error("fresh token already revoked")
	}
	// #8: the absolute expiry never runs past the session's, the idle window is
	// the configured refresh TTL.
	var sessionExpires time.Time
	if err := withTx(e.ctx, e.tenant, e.tenantPool, func(tx pgx.Tx) error {
		return tx.QueryRow(e.ctx,
			`SELECT expires_at FROM authn.sessions WHERE tenant_id=$1 AND id=$2`,
			e.tenant.ID, sessionID).Scan(&sessionExpires)
	}); err != nil {
		t.Fatalf("read session: %v", err)
	}
	if st0.expiration.After(sessionExpires) {
		t.Errorf("refresh expiration %v runs past session expiry %v", st0.expiration, sessionExpires)
	}
	if st0.idleExpires == nil {
		t.Fatal("idle_expiration is NULL")
	}
	if d := time.Until(*st0.idleExpires); d < 719*time.Hour || d > 721*time.Hour {
		t.Errorf("idle window = %v, want ~720h", d)
	}

	family := st0.familyID
	prevStored, prevValue := hashRefreshToken(refresh0), refresh0
	prevIdle := *st0.idleExpires

	for gen := 1; gen <= 3; gen++ {
		r, err := e.st.TokenRequestByRefreshToken(e.ctx, prevValue)
		if err != nil {
			t.Fatalf("rotation %d lookup: %v", gen, err)
		}
		// #10: the successor's scopes are a subset — narrow them the way the
		// engine does before the exchange.
		wantScopes := []string{"openid", "profile", "offline_access"}
		if gen == 3 {
			if rr, ok := r.(*refreshTokenRow); ok {
				rr.SetCurrentScopes([]string{"openid"})
			}
			wantScopes = []string{"openid"}
		}
		_, nextValue, _, err := e.st.CreateAccessAndRefreshTokens(e.ctx, r, prevValue)
		if err != nil {
			t.Fatalf("rotation %d: %v", gen, err)
		}
		if nextValue == prevValue {
			t.Fatalf("rotation %d reused the presented value", gen)
		}

		next := e.refreshState(t, hashRefreshToken(nextValue))
		if next.familyID != family {
			t.Errorf("rotation %d family = %s, want %s", gen, next.familyID, family)
		}
		if next.generation != gen {
			t.Errorf("rotation %d generation = %d, want %d", gen, next.generation, gen)
		}
		if next.parentID == nil || *next.parentID != prevStored {
			t.Errorf("rotation %d parent_id = %v, want %s", gen, next.parentID, prevStored)
		}
		if next.sessionID == nil || *next.sessionID != sessionID {
			t.Errorf("rotation %d lost the session binding: %v", gen, next.sessionID)
		}
		if next.revoked || next.consumedAt != nil {
			t.Errorf("rotation %d successor is not live: revoked=%v consumed=%v", gen, next.revoked, next.consumedAt)
		}
		if len(next.scopes) != len(wantScopes) {
			t.Errorf("rotation %d scopes = %v, want %v", gen, next.scopes, wantScopes)
		}
		if next.expiration.After(sessionExpires) {
			t.Errorf("rotation %d expiration %v past session expiry %v", gen, next.expiration, sessionExpires)
		}
		if !next.idleExpires.After(prevIdle) {
			t.Errorf("rotation %d did not extend the idle window: %v <= %v", gen, *next.idleExpires, prevIdle)
		}

		// The presented row is consumed exactly once, with a stable window start.
		prev := e.refreshState(t, prevStored)
		if prev.consumedAt == nil {
			t.Errorf("rotation %d left the presented token unconsumed", gen)
		}
		if prev.firstUsedAt == nil || !prev.firstUsedAt.Equal(*prev.consumedAt) {
			t.Errorf("rotation %d first_used_at = %v, want consumed_at %v", gen, prev.firstUsedAt, prev.consumedAt)
		}
		if prev.usedTimes != 1 {
			t.Errorf("rotation %d used_times = %d, want 1", gen, prev.usedTimes)
		}
		if prev.revoked {
			t.Errorf("rotation %d revoked the presented token — supersession is not revocation", gen)
		}

		prevStored, prevValue, prevIdle = hashRefreshToken(nextValue), nextValue, *next.idleExpires
	}

	// Every token of the family is still live (classification never revokes).
	if live := e.count(t, `
		SELECT count(*) FROM authn.refresh_tokens
		WHERE tenant_id=$1 AND family_id=$2 AND NOT revoked`, e.tenant.ID, family); live != 4 {
		t.Errorf("live family rows = %d, want 4", live)
	}
	if e.auditCount(t, "authn.token.refresh_rotated") != 3 {
		t.Errorf("refresh_rotated audits = %d, want 3", e.auditCount(t, "authn.token.refresh_rotated"))
	}
	if e.auditCount(t, "authn.token.issued") == 0 {
		t.Error("no authn.token.issued audit row")
	}

	// #11: no token value ever reaches the audit trail.
	rows, err := e.ownerPool.Query(e.ctx,
		`SELECT payload::text FROM audit.audit_log WHERE tenant_id=$1 AND action LIKE 'authn.token.%'`,
		e.tenant.ID)
	if err != nil {
		t.Fatalf("read audit payloads: %v", err)
	}
	defer rows.Close()
	for rows.Next() {
		var payload string
		if err := rows.Scan(&payload); err != nil {
			t.Fatalf("scan payload: %v", err)
		}
		for _, secret := range []string{refresh0, prevValue} {
			if strings.Contains(payload, secret) {
				t.Errorf("audit payload leaks a refresh value: %s", payload)
			}
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("audit rows: %v", err)
	}
}

// TestRefreshRotationGraceRetry is 023b §8 #3: a retry inside the grace window
// succeeds without sliding the window start, but still counts as a use.
func TestRefreshRotationGraceRetry(t *testing.T) {
	e := newRotateEnv(t, "grace-user", "rot-client")
	authReqID, _ := e.login(t, "rot-client")
	_, refresh0 := e.exchange(t, authReqID, "rot-client")

	r, err := e.st.TokenRequestByRefreshToken(e.ctx, refresh0)
	if err != nil {
		t.Fatalf("lookup: %v", err)
	}
	_, refresh1, _, err := e.st.CreateAccessAndRefreshTokens(e.ctx, r, refresh0)
	if err != nil {
		t.Fatalf("first rotation: %v", err)
	}
	st0 := e.refreshState(t, hashRefreshToken(refresh0))
	firstUsed := *st0.firstUsedAt
	if st0.usedTimes != 1 {
		t.Fatalf("used_times = %d, want 1", st0.usedTimes)
	}

	// Present the superseded token again inside the 30 s default grace window.
	r2, err := e.st.TokenRequestByRefreshToken(e.ctx, refresh0)
	if err != nil {
		t.Fatalf("superseded token must still resolve inside the grace window: %v", err)
	}
	_, refreshRetry, _, err := e.st.CreateAccessAndRefreshTokens(e.ctx, r2, refresh0)
	if err != nil {
		t.Fatalf("grace retry must succeed: %v", err)
	}
	if refreshRetry == refresh1 {
		t.Error("grace retry returned the sibling's value")
	}

	st0 = e.refreshState(t, hashRefreshToken(refresh0))
	if !st0.firstUsedAt.Equal(firstUsed) {
		t.Errorf("first_used_at slid from %v to %v — the grace window must not extend", firstUsed, *st0.firstUsedAt)
	}
	if st0.usedTimes != 2 {
		t.Errorf("used_times = %d, want 2 (the retry counts)", st0.usedTimes)
	}
	if st0.revoked {
		t.Error("a tolerated retry must not revoke the presented token")
	}
	retry := e.refreshState(t, hashRefreshToken(refreshRetry))
	if retry.generation != 1 {
		t.Errorf("grace retry generation = %d, want 1 (sibling of the first rotation)", retry.generation)
	}
	if retry.familyID != st0.familyID {
		t.Errorf("grace retry family = %s, want %s", retry.familyID, st0.familyID)
	}
}

// TestRefreshReuseDetectedIsolates is 023b §8 #4: a replay outside the grace
// window is contained durably (sessions ended, every token revoked) before the
// grant is denied, the reuse is audited exactly once, a second replay is a plain
// invalid token, and a cross-tenant replay is filtered by RLS.
func TestRefreshReuseDetectedIsolates(t *testing.T) {
	e := newRotateEnv(t, "reuse-user", "rot-client")
	authReqID, sessionID := e.login(t, "rot-client")
	_, refresh0 := e.exchange(t, authReqID, "rot-client")

	// First rotation consumes generation 0.
	r, err := e.st.TokenRequestByRefreshToken(e.ctx, refresh0)
	if err != nil {
		t.Fatalf("lookup: %v", err)
	}
	_, refresh1, _, err := e.st.CreateAccessAndRefreshTokens(e.ctx, r, refresh0)
	if err != nil {
		t.Fatalf("rotation: %v", err)
	}
	// Close the grace window.
	if err := withTx(e.ctx, e.tenant, e.tenantPool, func(tx pgx.Tx) error {
		_, err := tx.Exec(e.ctx,
			`UPDATE authn.refresh_tokens SET first_used_at = now() - interval '10 minutes'
			 WHERE tenant_id=$1 AND id=$2`,
			e.tenant.ID, hashRefreshToken(refresh0))
		return err
	}); err != nil {
		t.Fatalf("backdate grace: %v", err)
	}

	reuseAudits := e.auditCount(t, "authn.token.reuse_detected")

	// Replaying generation 0 is reuse: 400 invalid_grant after containment.
	r2, err := e.st.TokenRequestByRefreshToken(e.ctx, refresh0)
	if err != nil {
		t.Fatalf("superseded token must still resolve pre-classification: %v", err)
	}
	_, _, _, err = e.st.CreateAccessAndRefreshTokens(e.ctx, r2, refresh0)
	assertInvalidGrant(t, err)

	// Sessions are dead with reason reuse_detected (all_user is the default).
	var active bool
	var endReason *string
	if err := withTx(e.ctx, e.tenant, e.tenantPool, func(tx pgx.Tx) error {
		return tx.QueryRow(e.ctx,
			`SELECT active, end_reason FROM authn.sessions WHERE tenant_id=$1 AND id=$2`,
			e.tenant.ID, sessionID).Scan(&active, &endReason)
	}); err != nil {
		t.Fatalf("read session: %v", err)
	}
	if active {
		t.Error("reuse did not end the subject's session")
	}
	if endReason == nil || *endReason != "reuse_detected" {
		t.Errorf("end_reason = %v, want reuse_detected", endReason)
	}

	// Every token of the subject is revoked.
	if n := e.count(t, `
		SELECT count(*) FROM authn.refresh_tokens WHERE tenant_id=$1 AND subject=$2 AND NOT revoked`,
		e.tenant.ID, e.subject); n != 0 {
		t.Errorf("live refresh tokens after reuse = %d, want 0", n)
	}
	if n := e.count(t, `
		SELECT count(*) FROM authn.access_tokens WHERE tenant_id=$1 AND subject=$2 AND NOT revoked`,
		e.tenant.ID, e.subject); n != 0 {
		t.Errorf("live access tokens after reuse = %d, want 0", n)
	}
	// The reuse is audited in the same transaction that contains it.
	if got := e.auditCount(t, "authn.token.reuse_detected"); got != reuseAudits+1 {
		t.Errorf("reuse_detected audits = %d, want %d", got, reuseAudits+1)
	}

	// A second replay cannot re-trigger the eraser (no extra containment run).
	if _, err := e.st.TokenRequestByRefreshToken(e.ctx, refresh0); !errors.Is(err, op.ErrInvalidRefreshToken) {
		t.Fatalf("replay after containment: err = %v, want ErrInvalidRefreshToken", err)
	}
	if got := e.auditCount(t, "authn.token.reuse_detected"); got != reuseAudits+1 {
		t.Errorf("replay re-ran the eraser: audits = %d, want %d", got, reuseAudits+1)
	}

	// A cross-tenant presentation of the same value is invisible under RLS.
	other := tenancy.Tenant{ID: uuid.NewString(), Region: "local"}
	otherCtx := issuer.WithTenant(context.Background(), other, "t")
	if _, err := e.st.TokenRequestByRefreshToken(otherCtx, refresh1); !errors.Is(err, op.ErrInvalidRefreshToken) {
		t.Fatalf("cross-tenant replay: err = %v, want ErrInvalidRefreshToken", err)
	}
	if n := e.auditCount(t, "authn.token.reuse_detected"); n != reuseAudits+1 {
		t.Errorf("cross-tenant replay wrote an audit row: %d", n)
	}
}

// TestRefreshReuseEraserScopes is 023b §8 #5/#6: `family_grant` touches only the
// replayed family plus that client's grant; `all_user` (the default) wipes the
// subject. Live JWT access tokens are denylisted first (critic BL-2), opaque
// ones and already-revoked JWTs are not.
func TestRefreshReuseEraserScopes(t *testing.T) {
	t.Run("family_grant", func(t *testing.T) {
		e := newRotateEnv(t, "scope-user", "rot-client", "other-client")
		authA, sessionA := e.login(t, "rot-client")
		_, refreshA := e.exchange(t, authA, "rot-client")
		authB, sessionB := e.login(t, "other-client")
		accessB, refreshB := e.exchange(t, authB, "other-client")

		// Two JWT access tokens: one for this family, one for the other client,
		// plus one already revoked (the denylist predicate must skip it).
		jwtA, jwtB, jwtDead := uuid.NewString(), uuid.NewString(), uuid.NewString()
		for _, id := range []string{jwtA, jwtB} {
			if _, err := e.sysPool.Exec(e.ctx, `
				INSERT INTO authn.access_tokens
					(tenant_id, region, id, client_id, subject, expiration, token_type)
				VALUES ($1,$2,$3, CASE WHEN $3=$4 THEN 'rot-client' ELSE 'other-client' END,
				        $5, now() + interval '1 hour', 'jwt')`,
				e.tenant.ID, e.tenant.Region, id, jwtA, e.subject); err != nil {
				t.Fatalf("seed jwt token: %v", err)
			}
		}
		if _, err := e.sysPool.Exec(e.ctx, `
			INSERT INTO authn.access_tokens
				(tenant_id, region, id, client_id, subject, expiration, token_type, revoked)
			VALUES ($1,$2,$3,'rot-client',$4, now() + interval '1 hour', 'jwt', true)`,
			e.tenant.ID, e.tenant.Region, jwtDead, e.subject); err != nil {
			t.Fatalf("seed revoked jwt: %v", err)
		}

		ctx := tenantconfig.WithEffective(e.ctx, tenantconfig.Effective{
			TenantID: e.tenant.ID, Region: e.tenant.Region,
			Policies: map[tenantconfig.Key]any{token.KeyReuseEraser: eraserFamilyGrant},
		})

		r, err := e.st.TokenRequestByRefreshToken(ctx, refreshA)
		if err != nil {
			t.Fatalf("lookup: %v", err)
		}
		_, _, _, err = e.st.CreateAccessAndRefreshTokens(ctx, r, refreshA)
		if err != nil {
			t.Fatalf("rotation: %v", err)
		}
		if err := withTx(e.ctx, e.tenant, e.tenantPool, func(tx pgx.Tx) error {
			_, err := tx.Exec(e.ctx,
				`UPDATE authn.refresh_tokens SET first_used_at = now() - interval '10 minutes'
				 WHERE tenant_id=$1 AND id=$2`, e.tenant.ID, hashRefreshToken(refreshA))
			return err
		}); err != nil {
			t.Fatalf("backdate grace: %v", err)
		}
		r2, err := e.st.TokenRequestByRefreshToken(ctx, refreshA)
		if err != nil {
			t.Fatalf("superseded lookup: %v", err)
		}
		_, _, _, err = e.st.CreateAccessAndRefreshTokens(ctx, r2, refreshA)
		assertInvalidGrant(t, err)

		// The replayed family is gone …
		if n := e.count(t, `
			SELECT count(*) FROM authn.refresh_tokens
			WHERE tenant_id=$1 AND subject=$2 AND client_id='rot-client' AND NOT revoked`,
			e.tenant.ID, e.subject); n != 0 {
			t.Errorf("live rot-client refresh tokens = %d, want 0", n)
		}
		// … the other client's grant survives untouched.
		if n := e.count(t, `
			SELECT count(*) FROM authn.refresh_tokens WHERE tenant_id=$1 AND id=$2 AND NOT revoked`,
			e.tenant.ID, hashRefreshToken(refreshB)); n != 1 {
			t.Errorf("other-client refresh token revoked by a family-scoped eraser")
		}
		if n := e.count(t, `
			SELECT count(*) FROM authn.access_tokens WHERE tenant_id=$1 AND id=$2 AND NOT revoked`,
			e.tenant.ID, accessB); n != 1 {
			t.Errorf("other-client access token revoked by a family-scoped eraser")
		}
		// Only the family's session ends.
		for sid, wantEnded := range map[string]bool{sessionA: true, sessionB: false} {
			var active bool
			if err := withTx(e.ctx, e.tenant, e.tenantPool, func(tx pgx.Tx) error {
				return tx.QueryRow(e.ctx,
					`SELECT active FROM authn.sessions WHERE tenant_id=$1 AND id=$2`,
					e.tenant.ID, sid).Scan(&active)
			}); err != nil {
				t.Fatalf("read session: %v", err)
			}
			if active == wantEnded {
				t.Errorf("session %s active = %v, want %v", sid, active, !wantEnded)
			}
		}
		// Denylist: the live JWT of this family is listed, the other client's and
		// the pre-revoked one are not (denylist runs before the revocation UPDATE).
		for id, wantListed := range map[string]bool{jwtA: true, jwtB: false, jwtDead: false} {
			var n int
			if err := withTx(e.ctx, e.tenant, e.tenantPool, func(tx pgx.Tx) error {
				return tx.QueryRow(e.ctx,
					`SELECT count(*) FROM authn.jwt_denylist WHERE tenant_id=$1 AND jti=$2`,
					e.tenant.ID, id).Scan(&n)
			}); err != nil {
				t.Fatalf("read denylist: %v", err)
			}
			if (n == 1) != wantListed {
				t.Errorf("denylist[%s] present = %v, want %v", id, n == 1, wantListed)
			}
		}
	})

	t.Run("all_user", func(t *testing.T) {
		e := newRotateEnv(t, "scope-user-2", "rot-client", "other-client")
		authA, sessionA := e.login(t, "rot-client")
		_, refreshA := e.exchange(t, authA, "rot-client")
		authB, _ := e.login(t, "other-client")
		sessionB := e.sessionIDOf(t, authB)

		r, err := e.st.TokenRequestByRefreshToken(e.ctx, refreshA)
		if err != nil {
			t.Fatalf("lookup: %v", err)
		}
		if _, _, _, err = e.st.CreateAccessAndRefreshTokens(e.ctx, r, refreshA); err != nil {
			t.Fatalf("rotation: %v", err)
		}
		if err := withTx(e.ctx, e.tenant, e.tenantPool, func(tx pgx.Tx) error {
			_, err := tx.Exec(e.ctx,
				`UPDATE authn.refresh_tokens SET first_used_at = now() - interval '10 minutes'
				 WHERE tenant_id=$1 AND id=$2`, e.tenant.ID, hashRefreshToken(refreshA))
			return err
		}); err != nil {
			t.Fatalf("backdate grace: %v", err)
		}
		r2, err := e.st.TokenRequestByRefreshToken(e.ctx, refreshA)
		if err != nil {
			t.Fatalf("superseded lookup: %v", err)
		}
		_, _, _, err = e.st.CreateAccessAndRefreshTokens(e.ctx, r2, refreshA)
		assertInvalidGrant(t, err)

		// Default scope: every token and session of the subject is gone.
		if n := e.count(t, `
			SELECT count(*) FROM authn.refresh_tokens WHERE tenant_id=$1 AND subject=$2 AND NOT revoked`,
			e.tenant.ID, e.subject); n != 0 {
			t.Errorf("live refresh tokens = %d, want 0 (all_user)", n)
		}
		if n := e.count(t, `
			SELECT count(*) FROM authn.access_tokens WHERE tenant_id=$1 AND subject=$2 AND NOT revoked`,
			e.tenant.ID, e.subject); n != 0 {
			t.Errorf("live access tokens = %d, want 0 (all_user)", n)
		}
		for _, sid := range []string{sessionA, sessionB} {
			var active bool
			if err := withTx(e.ctx, e.tenant, e.tenantPool, func(tx pgx.Tx) error {
				return tx.QueryRow(e.ctx,
					`SELECT active FROM authn.sessions WHERE tenant_id=$1 AND id=$2`,
					e.tenant.ID, sid).Scan(&active)
			}); err != nil {
				t.Fatalf("read session: %v", err)
			}
			if active {
				t.Errorf("session %s still active after all_user reuse", sid)
			}
		}
	})
}

func (e *rotateEnv) sessionIDOf(t *testing.T, authReqID string) string {
	t.Helper()
	var sid string
	if err := withTx(e.ctx, e.tenant, e.tenantPool, func(tx pgx.Tx) error {
		return tx.QueryRow(e.ctx,
			`SELECT session_id FROM authn.auth_requests WHERE id=$1`, authReqID).Scan(&sid)
	}); err != nil {
		t.Fatalf("read session_id: %v", err)
	}
	return sid
}

// TestRefreshDeadSessionInvalidatesRefresh is 023b §8 #9: an idle-expired or
// ended session invalidates refresh even inside the token's absolute window.
func TestRefreshDeadSessionInvalidatesRefresh(t *testing.T) {
	e := newRotateEnv(t, "dead-user", "rot-client")
	authReqID, sessionID := e.login(t, "rot-client")
	_, refresh0 := e.exchange(t, authReqID, "rot-client")

	setSession := func(set string, args ...any) {
		t.Helper()
		if err := withTx(e.ctx, e.tenant, e.tenantPool, func(tx pgx.Tx) error {
			_, err := tx.Exec(e.ctx,
				`UPDATE authn.sessions SET `+set+` WHERE tenant_id=$1 AND id=$2`,
				append(args, e.tenant.ID, sessionID)...)
			return err
		}); err != nil {
			t.Fatalf("update session: %v", err)
		}
	}

	// Idle-expired: the refresh row itself is still absolutely valid.
	setSession(`idle_expires_at = now() - interval '1 hour'`)
	if _, err := e.st.TokenRequestByRefreshToken(e.ctx, refresh0); !errors.Is(err, op.ErrInvalidRefreshToken) {
		t.Fatalf("idle-expired session: err = %v, want ErrInvalidRefreshToken", err)
	}
	// Ended session: same refusal.
	setSession(`idle_expires_at = now() + interval '10 hours', active = false,
	            ended_at = now(), end_reason = 'logout'`)
	if _, err := e.st.TokenRequestByRefreshToken(e.ctx, refresh0); !errors.Is(err, op.ErrInvalidRefreshToken) {
		t.Fatalf("ended session: err = %v, want ErrInvalidRefreshToken", err)
	}
	// Revived session: refresh resolves again — nothing was revoked.
	setSession(`active = true, ended_at = NULL, end_reason = NULL`)
	if _, err := e.st.TokenRequestByRefreshToken(e.ctx, refresh0); err != nil {
		t.Fatalf("revived session must resolve refresh: %v", err)
	}
}

// TestRefreshRotationConcurrent is 023b §8 #13: twenty concurrent presentations
// of one token inside the grace window all succeed, nobody is logged out, and
// used_times proves a single CAS winner plus counted retries.
func TestRefreshRotationConcurrent(t *testing.T) {
	e := newRotateEnv(t, "conc-user", "rot-client")
	authReqID, sessionID := e.login(t, "rot-client")
	_, refresh0 := e.exchange(t, authReqID, "rot-client")

	const n = 20
	var wg sync.WaitGroup
	var mu sync.Mutex
	var successes, failures int

	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r, err := e.st.TokenRequestByRefreshToken(e.ctx, refresh0)
			if err == nil {
				_, _, _, err = e.st.CreateAccessAndRefreshTokens(e.ctx, r, refresh0)
			}
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				failures++
			} else {
				successes++
			}
		}()
	}
	wg.Wait()

	if failures != 0 {
		t.Errorf("%d of %d concurrent rotations failed: nobody may be logged out by a benign retry", failures, n)
	}
	if successes == 0 {
		t.Fatal("no rotation succeeded")
	}

	st0 := e.refreshState(t, hashRefreshToken(refresh0))
	if st0.usedTimes != n {
		t.Errorf("used_times = %d, want %d (one CAS winner + counted retries)", st0.usedTimes, n)
	}
	if st0.revoked {
		t.Error("concurrent retries were treated as reuse")
	}
	if got := e.auditCount(t, "authn.token.reuse_detected"); got != 0 {
		t.Errorf("reuse_detected audits = %d, want 0", got)
	}
	var active bool
	if err := withTx(e.ctx, e.tenant, e.tenantPool, func(tx pgx.Tx) error {
		return tx.QueryRow(e.ctx,
			`SELECT active FROM authn.sessions WHERE tenant_id=$1 AND id=$2`,
			e.tenant.ID, sessionID).Scan(&active)
	}); err != nil {
		t.Fatalf("read session: %v", err)
	}
	if !active {
		t.Error("concurrent rotation ended the session")
	}
	if live := e.count(t, `
		SELECT count(*) FROM authn.refresh_tokens
		WHERE tenant_id=$1 AND family_id=$2 AND NOT revoked`, e.tenant.ID, st0.familyID); live != successes+1 {
		t.Errorf("live family rows = %d, want %d", live, successes+1)
	}
}

// TestRefreshRotationRetries40001 is 023b §8 #15: an injected serialization
// failure is retried and the real rotation succeeds — it is never surfaced as
// invalid_grant (§7.9).
func TestRefreshRotationRetries40001(t *testing.T) {
	e := newRotateEnv(t, "retry-user", "rot-client")
	authReqID, _ := e.login(t, "rot-client")
	_, refresh0 := e.exchange(t, authReqID, "rot-client")

	var calls int
	_, nextValue, _, err := retryRotation(func() (string, string, time.Time, error) {
		calls++
		if calls == 1 {
			return "", "", time.Time{}, &pgconn.PgError{Code: "40001"}
		}
		r, err := e.st.TokenRequestByRefreshToken(e.ctx, refresh0)
		if err != nil {
			return "", "", time.Time{}, err
		}
		return e.st.CreateAccessAndRefreshTokens(e.ctx, r, refresh0)
	})
	if err != nil {
		t.Fatalf("retry surfaced an error instead of recovering: %v", err)
	}
	if calls != 2 {
		t.Errorf("attempts = %d, want 2", calls)
	}
	if nextValue == "" {
		t.Fatal("no successor minted after the retry")
	}
	if got := e.auditCount(t, "authn.token.reuse_detected"); got != 0 {
		t.Errorf("a serialization failure was misread as reuse: %d audits", got)
	}
}
