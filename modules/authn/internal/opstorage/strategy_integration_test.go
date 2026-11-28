//go:build integration

package opstorage

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/zitadel/oidc/v3/pkg/oidc"

	"github.com/VinodAtwal/Asmita/libs/cache"
	"github.com/VinodAtwal/Asmita/libs/tenancy"
	"github.com/VinodAtwal/Asmita/libs/tenantconfig"
	auditstore "github.com/VinodAtwal/Asmita/modules/audit"
	"github.com/VinodAtwal/Asmita/modules/authn/contract"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/issuer"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/session"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/token"
)

// strategyEnv is a tenant with a confidential client and a session, used to
// exercise the 023d access-token strategy end to end against a real database.
type strategyEnv struct {
	st         *Storage
	tenant     tenancy.Tenant
	ctx        context.Context
	tenantPool *pgxpool.Pool
	sysPool    *pgxpool.Pool
	ownerPool  *pgxpool.Pool
	subject    string
	clientID   string
}

// newStrategyEnv seeds a client of the requested app_type/token_type and puts
// the resolved Effective config (policies) on the request context, mirroring the
// resolution middleware at runtime. A nil cache disables the introspection cache.
// The cache parameter is the interface (not *stubCache) so passing nil really
// disables it instead of storing a typed nil (which would panic on Delete).
func newStrategyEnv(t *testing.T, subject, clientID, appType, tokenType string, confidential bool, policies map[tenantconfig.Key]any, c cache.Cache) *strategyEnv {
	t.Helper()
	tenantPool, sysPool, ownerPool := opTestEnv(t)
	ctx := context.Background()
	tenant := tenancy.Tenant{ID: uuid.NewString(), Region: "local"}

	audit := auditstore.NewStore(tenantPool)
	st := New(Config{AccessTokenTTL: 15 * time.Minute, RefreshTokenTTL: 720 * time.Hour},
		Deps{Pool: tenantPool, Audit: audit, Log: noopLogger(),
			Sessions: session.New(tenantPool, audit, nil, nil, nil), Cache: c})

	var secret *string
	if confidential {
		h := "argon2id$v=19$m=65536,t=3,p=2$c2FsdA$aGFzaA"
		secret = &h
	}
	if _, err := sysPool.Exec(ctx, `
		INSERT INTO authn.clients (tenant_id, region, client_id, app_type, secret_hash, access_token_type, redirect_uris)
		VALUES ($1,$2,$3,$4,$5,$6,'{https://client.test/cb}')`,
		tenant.ID, tenant.Region, clientID, appType, secret, tokenType); err != nil {
		t.Fatalf("seed client: %v", err)
	}

	eff := tenantconfig.Effective{TenantID: tenant.ID, Region: tenant.Region, Profile: "default", Policies: policies}
	ctx = tenantconfig.WithEffective(ctx, eff)
	return &strategyEnv{
		st: st, tenant: tenant, ctx: issuer.WithTenant(ctx, tenant, "t"),
		tenantPool: tenantPool, sysPool: sysPool, ownerPool: ownerPool,
		subject: subject, clientID: clientID,
	}
}

// login creates a real session through the login path (as 023a does).
func (e *strategyEnv) login(t *testing.T) (authReqID, sessionID string) {
	t.Helper()
	authReqID = uuid.NewString()
	if _, err := e.sysPool.Exec(e.ctx, `
		INSERT INTO authn.auth_requests (tenant_id, region, id, client_id, scopes, response_type, redirect_uri, expires_at)
		VALUES ($1,$2,$3,$4,'{openid,profile}','code','https://client.test/cb', now() + interval '10 minutes')`,
		e.tenant.ID, e.tenant.Region, authReqID, e.clientID); err != nil {
		t.Fatalf("seed auth request: %v", err)
	}
	if _, err := e.st.SetAuthRequestAuthorized(e.ctx, e.tenant, authReqID, e.subject,
		[]string{"pwd"}, "", 1, time.Now().UTC(), session.SessionInput{
			Device: contract.DeviceInfo{Family: "Chrome", OS: "Windows", DeviceType: "desktop", Browser: "Chrome"},
			UAHash: "abc123", IP: "198.51.100.4",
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

func (e *strategyEnv) exchange(t *testing.T, authReqID string) string {
	t.Helper()
	req := fakeAuthRequest{
		id: authReqID, clientID: e.clientID, subject: e.subject,
		scopes: []string{"openid", "profile", "offline_access"},
		amr:    []string{"pwd"}, authTime: time.Now().UTC(),
	}
	accessID, refreshID, _, err := e.st.CreateAccessAndRefreshTokens(e.ctx, req, "")
	if err != nil {
		t.Fatalf("code exchange: %v", err)
	}
	if accessID == "" || refreshID == "" {
		t.Fatalf("empty token ids: access=%q refresh=%q", accessID, refreshID)
	}
	return accessID
}

func (e *strategyEnv) tokenType(t *testing.T, accessID string) string {
	t.Helper()
	var tt string
	if err := withTx(e.ctx, e.tenant, e.tenantPool, func(tx pgx.Tx) error {
		return tx.QueryRow(e.ctx, `SELECT token_type FROM authn.access_tokens WHERE id=$1`, accessID).Scan(&tt)
	}); err != nil {
		t.Fatalf("read token_type: %v", err)
	}
	return tt
}

func (e *strategyEnv) accessTTL(t *testing.T, accessID string) time.Duration {
	t.Helper()
	var issued, expires time.Time
	if err := withTx(e.ctx, e.tenant, e.tenantPool, func(tx pgx.Tx) error {
		return tx.QueryRow(e.ctx,
			`SELECT issued_at, expiration FROM authn.access_tokens WHERE id=$1`, accessID).Scan(&issued, &expires)
	}); err != nil {
		t.Fatalf("read token lifetime: %v", err)
	}
	return expires.Sub(issued)
}

func (e *strategyEnv) denylistCount(t *testing.T, jti string) int {
	t.Helper()
	var n int
	if err := withTx(e.ctx, e.tenant, e.tenantPool, func(tx pgx.Tx) error {
		return tx.QueryRow(e.ctx,
			`SELECT count(*) FROM authn.jwt_denylist WHERE tenant_id=$1 AND jti=$2`, e.tenant.ID, jti).Scan(&n)
	}); err != nil {
		t.Fatalf("count denylist: %v", err)
	}
	return n
}

func (e *strategyEnv) introspect(t *testing.T, accessID string) (*oidc.IntrospectionResponse, error) {
	t.Helper()
	resp := &oidc.IntrospectionResponse{}
	err := e.st.SetIntrospectionFromToken(e.ctx, resp, accessID, e.subject, e.clientID)
	return resp, err
}

// auditCount reads audit.audit_log on the owner pool: the login-role pools have
// no grant on schema audit (023c §10).
func (e *strategyEnv) auditCount(t *testing.T, action string) int {
	t.Helper()
	var n int
	if err := e.ownerPool.QueryRow(e.ctx,
		`SELECT count(*) FROM audit.audit_log WHERE tenant_id=$1 AND action=$2`,
		e.tenant.ID, action).Scan(&n); err != nil {
		t.Fatalf("count audit %s: %v", action, err)
	}
	return n
}

func assertNotActive(t *testing.T, err error) {
	t.Helper()
	if err == nil {
		t.Fatal("introspection/userinfo on a revoked token returned no error")
	}
	var nf interface{ IsNotFound() }
	if !errors.As(err, &nf) {
		t.Fatalf("err = %v (%T), want a not-found error", err, err)
	}
}

// 023d §8 #4 — `jwt_access_ttl` unset ⇒ the 5m default, with no clamp audit.
func TestJWTAccessTTLDefault(t *testing.T) {
	e := newStrategyEnv(t, "ttl-default-user", "ttl-default-client", "web", "jwt", true,
		map[tenantconfig.Key]any{token.KeyAccessTokenFormat: []string{"opaque", "jwt"}}, nil)
	authReqID, _ := e.login(t)
	accessID := e.exchange(t, authReqID)

	if got := e.accessTTL(t, accessID); got < token.JWTAccessTTLMax || got > token.JWTAccessTTLMax+2*time.Second {
		t.Errorf("jwt access ttl = %v, want the %v default", got, token.JWTAccessTTLMax)
	}
	if n := e.auditCount(t, "authn.token.policy_clamped"); n != 0 {
		t.Errorf("policy_clamped audit rows = %d, want 0 for the default", n)
	}
}

// 023d §8 #4 — an over-cap `jwt_access_ttl` is clamped to the 5m ceiling and the
// clamp is recorded (slog warning + `authn.token.policy_clamped` audit row), so
// the enforcement is observable rather than silent (vector 7).
func TestJWTAccessTTLClampedAndAudited(t *testing.T) {
	e := newStrategyEnv(t, "ttl-clamp-user", "ttl-clamp-client", "web", "jwt", true, map[tenantconfig.Key]any{
		token.KeyAccessTokenFormat: []string{"opaque", "jwt"},
		token.KeyJWTAccessTTL:      time.Hour,
	}, nil)
	authReqID, _ := e.login(t)
	accessID := e.exchange(t, authReqID)

	if got := e.accessTTL(t, accessID); got < token.JWTAccessTTLMax || got > token.JWTAccessTTLMax+2*time.Second {
		t.Errorf("jwt access ttl = %v, want clamped to %v", got, token.JWTAccessTTLMax)
	}
	if n := e.auditCount(t, "authn.token.policy_clamped"); n != 1 {
		t.Errorf("policy_clamped audit rows = %d, want 1", n)
	}
}

// 023d §8 #9 — a confidential client under a `{opaque,jwt}` tenant gets a JWT
// access token (token_type='jwt', TTL from jwt_access_ttl); introspection is
// active while the session lives, and revoking denylists the jti so introspection
// and userinfo both go inactive.
func TestJWTRevocationEndToEnd(t *testing.T) {
	cache := newStubCache()
	e := newStrategyEnv(t, "jwt-user", "jwt-client", "web", "jwt", true, map[tenantconfig.Key]any{
		token.KeyAccessTokenFormat: []string{"opaque", "jwt"},
		token.KeyJWTAccessTTL:      4 * time.Minute,
	}, cache)

	authReqID, _ := e.login(t)
	accessID := e.exchange(t, authReqID)

	if tt := e.tokenType(t, accessID); tt != "jwt" {
		t.Fatalf("token_type = %q, want jwt", tt)
	}
	if got := e.accessTTL(t, accessID); got < 4*time.Minute || got > 4*time.Minute+2*time.Second {
		t.Errorf("jwt access ttl = %v, want 4m (from jwt_access_ttl)", got)
	}

	resp, err := e.introspect(t, accessID)
	if err != nil {
		t.Fatalf("introspect before revoke: %v", err)
	}
	if resp.Subject != e.subject || resp.ClientID != e.clientID {
		t.Fatalf("introspection subject/client = %q/%q, want %q/%q", resp.Subject, resp.ClientID, e.subject, e.clientID)
	}

	if err := e.st.RevokeToken(e.ctx, accessID, e.subject, e.clientID); err != nil {
		t.Fatalf("RevokeToken: %v", err)
	}
	if n := e.denylistCount(t, accessID); n != 1 {
		t.Errorf("denylist rows for the jti = %d, want 1", n)
	}
	if _, err := e.introspect(t, accessID); err == nil {
		t.Error("introspection active after revocation of a JWT access token")
	}
	ui := &oidc.UserInfo{}
	if err := e.st.SetUserinfoFromToken(e.ctx, ui, accessID, e.subject, e.clientID); err == nil {
		t.Error("userinfo active after revocation of a JWT access token")
	}
}

// 023d §8 #6 — the denylist is enforced for both storage methods, and an opaque
// token's id never lands on the denylist (its revocation is the row flag).
func TestJWTDenylistEnforcedBothPaths(t *testing.T) {
	e := newStrategyEnv(t, "jwt-user2", "jwt-client2", "web", "jwt", true, map[tenantconfig.Key]any{
		token.KeyAccessTokenFormat: []string{"opaque", "jwt"},
	}, nil)
	authReqID, _ := e.login(t)
	accessID := e.exchange(t, authReqID)

	// Deny directly (as the eraser does), without revoking the row.
	if err := withTx(e.ctx, e.tenant, e.tenantPool, func(tx pgx.Tx) error {
		var expiration time.Time
		if err := tx.QueryRow(e.ctx, `SELECT expiration FROM authn.access_tokens WHERE id=$1`, accessID).Scan(&expiration); err != nil {
			return err
		}
		_, err := tx.Exec(e.ctx, `
			INSERT INTO authn.jwt_denylist (tenant_id, region, jti, subject, expires_at, reason)
			VALUES ($1,$2,$3,$4,$5,'revoked') ON CONFLICT (tenant_id, jti) DO NOTHING`,
			e.tenant.ID, e.tenant.Region, accessID, e.subject, expiration)
		return err
	}); err != nil {
		t.Fatalf("deny: %v", err)
	}

	if _, err := e.introspect(t, accessID); err == nil {
		t.Error("introspection active for a denylisted jti (row not revoked)")
	}
	ui := &oidc.UserInfo{}
	if err := e.st.SetUserinfoFromToken(e.ctx, ui, accessID, e.subject, e.clientID); err == nil {
		t.Error("userinfo active for a denylisted jti (row not revoked)")
	}
}

// 023d §8 #10 — the opaque default is unchanged by the JWT work: revocation is
// immediate via the row flag, and nothing is denylisted.
func TestOpaqueStaysRevocable(t *testing.T) {
	e := newStrategyEnv(t, "opq-user", "opq-client", "web", "opaque", true, map[tenantconfig.Key]any{
		token.KeyAccessTokenFormat: []string{"opaque"},
	}, nil)
	authReqID, _ := e.login(t)
	accessID := e.exchange(t, authReqID)

	if tt := e.tokenType(t, accessID); tt != "opaque" {
		t.Fatalf("token_type = %q, want opaque", tt)
	}
	if _, err := e.introspect(t, accessID); err != nil {
		t.Fatalf("introspect before revoke: %v", err)
	}
	if err := e.st.RevokeToken(e.ctx, accessID, e.subject, e.clientID); err != nil {
		t.Fatalf("RevokeToken: %v", err)
	}
	if _, err := e.introspect(t, accessID); err == nil {
		t.Error("introspection active after opaque revocation")
	}
	if n := e.denylistCount(t, accessID); n != 0 {
		t.Errorf("opaque id denylisted (%d rows); only JWT jtis belong there", n)
	}
}

// 023d §8 #11 — with `authn.token.introspection_cache_ttl` unset the cache is
// never read or written, and revocation is visible on the very next call.
func TestIntrospectionCacheOffByDefault(t *testing.T) {
	cache := newStubCache()
	e := newStrategyEnv(t, "cacheoff-user", "cacheoff-client", "web", "jwt", true, map[tenantconfig.Key]any{
		token.KeyAccessTokenFormat: []string{"opaque", "jwt"},
	}, cache)
	authReqID, _ := e.login(t)
	accessID := e.exchange(t, authReqID)

	if _, err := e.introspect(t, accessID); err != nil {
		t.Fatalf("introspect #1: %v", err)
	}
	if _, err := e.introspect(t, accessID); err != nil {
		t.Fatalf("introspect #2: %v", err)
	}
	if cache.gets != 0 || cache.sets != 0 {
		t.Errorf("cache touched with the key unset: gets=%d sets=%d, want 0/0", cache.gets, cache.sets)
	}

	if err := e.st.RevokeToken(e.ctx, accessID, e.subject, e.clientID); err != nil {
		t.Fatalf("RevokeToken: %v", err)
	}
	if _, err := e.introspect(t, accessID); err == nil {
		t.Error("revocation not visible immediately with the cache off")
	}
}

// 023d §7.5 (extends #8/#11) — when enabled, a repeated introspection is served
// from the cache, and a revocation invalidates the entry write-through.
func TestIntrospectionCacheEnabledInvalidated(t *testing.T) {
	cache := newStubCache()
	e := newStrategyEnv(t, "cacheon-user", "cacheon-client", "web", "jwt", true, map[tenantconfig.Key]any{
		token.KeyAccessTokenFormat:     []string{"opaque", "jwt"},
		token.KeyIntrospectionCacheTTL: 30 * time.Second,
	}, cache)
	authReqID, _ := e.login(t)
	accessID := e.exchange(t, authReqID)

	if _, err := e.introspect(t, accessID); err != nil {
		t.Fatalf("introspect #1: %v", err)
	}
	if cache.sets != 1 {
		t.Fatalf("cache sets=%d, want 1 after the first introspection", cache.sets)
	}
	if _, err := e.introspect(t, accessID); err != nil {
		t.Fatalf("introspect #2: %v", err)
	}
	if cache.gets == 0 {
		t.Error("second introspection did not consult the cache")
	}
	if cache.sets != 1 {
		t.Errorf("cache sets=%d, want 1 (second served from cache)", cache.sets)
	}

	if err := e.st.RevokeToken(e.ctx, accessID, e.subject, e.clientID); err != nil {
		t.Fatalf("RevokeToken: %v", err)
	}
	if cache.dels == 0 {
		t.Error("revocation did not invalidate the cached introspection")
	}
	assertNotActive(t, func() error { _, err := e.introspect(t, accessID); return err }())
}
