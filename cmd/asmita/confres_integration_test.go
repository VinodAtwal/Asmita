//go:build integration

package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/VinodAtwal/Asmita/cmd/asmita/internal/confres"
	"github.com/VinodAtwal/Asmita/libs/cache"
	"github.com/VinodAtwal/Asmita/libs/tenancy"
	"github.com/VinodAtwal/Asmita/libs/tenantconfig"
	"github.com/VinodAtwal/Asmita/libs/tenantconfig/profiles"
	"github.com/VinodAtwal/Asmita/modules/audit"
	"github.com/VinodAtwal/Asmita/modules/authn"
	"github.com/VinodAtwal/Asmita/modules/directory"
	directorycontract "github.com/VinodAtwal/Asmita/modules/directory/contract"
	"github.com/VinodAtwal/Asmita/modules/gateway"
	gwycontract "github.com/VinodAtwal/Asmita/modules/gateway/contract"
	rediscache "github.com/VinodAtwal/Asmita/plugins/cache-redis"
)

// End-to-end proof for the D4-A resolution chain (018 §9 #8/#9/#11/#12): an
// admin config write invalidates the cache and the next authn request through
// the real mount seam observes the new Effective — while repeated authn reads
// cost exactly one authoritative ConfigReader read. Lives in cmd/asmita because
// only the composition root may import both directory and authn.

const cacheProofKey = "authn.token.access_token_format"

// countingReader wraps the real ConfigReader and counts authoritative reads, so
// the test can prove the cache absorbs the second read (018 §9 injection seam).
type countingReader struct {
	n     atomic.Int64
	inner directorycontract.ConfigReader
}

func (c *countingReader) Effective(ctx context.Context, tenantID string) (directorycontract.TenantConfig, error) {
	c.n.Add(1)
	return c.inner.Effective(ctx, tenantID)
}

func (c *countingReader) count() int64 { return c.n.Load() }

// errReader always fails, exercising the fail-closed path at the HTTP layer.
type errReader struct{}

func (errReader) Effective(context.Context, string) (directorycontract.TenantConfig, error) {
	return directorycontract.TenantConfig{}, errors.New("config reader down")
}

type cacheProofEnv struct {
	srv      http.Handler
	slug     string
	tenantID string
	reader   *countingReader
	res      *confres.Resolver
	owner    *pgxpool.Pool
}

func newCacheProofEnv(t *testing.T, providerName string) *cacheProofEnv {
	return newCacheProofEnvInner(t, providerName, nil)
}

// newCacheProofEnvInner builds the authn + directory-admin composition over one
// seeded tenant (so the write and the read hit the same tenant, 018 §9). A nil
// inner reader uses the real directory ConfigReader.
func newCacheProofEnvInner(t *testing.T, providerName string, inner directorycontract.ConfigReader) *cacheProofEnv {
	t.Helper()
	if os.Getenv("DATABASE_URL") == "" && os.Getenv("CI") == "" {
		t.Skip("DATABASE_URL unset; skipping integration test")
	}
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		dsn = "postgres://asmita:asmita@localhost:5432/asmita?sslmode=disable"
	}
	ctx := context.Background()
	owner, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("owner pool: %v", err)
	}
	t.Cleanup(owner.Close)
	sys, err := tenancy.NewSystemPool(ctx, envOr("SYSTEM_DATABASE_URL", dsn))
	if err != nil {
		t.Fatalf("system pool: %v", err)
	}
	t.Cleanup(sys.Close)
	tenantPool, err := tenancy.NewTenantPool(ctx, envOr("TENANT_DATABASE_URL", dsn))
	if err != nil {
		t.Fatalf("tenant pool: %v", err)
	}
	t.Cleanup(tenantPool.Close)
	lookupPool, err := tenancy.NewLookupPool(ctx, envOr("LOOKUP_DATABASE_URL", envOr("TENANT_DATABASE_URL", dsn)))
	if err != nil {
		t.Fatalf("lookup pool: %v", err)
	}
	t.Cleanup(lookupPool.Close)

	slug := "it" + strings.ReplaceAll(uuid.NewString(), "-", "")[:8]
	provisioner := directory.NewProvisioner(sys)
	tnt, err := provisioner.EnsureTenant(ctx, slug, authnRegion)
	if err != nil {
		t.Fatalf("provision tenant: %v", err)
	}
	if err := provisioner.EnsureSeedUser(ctx, tnt, authn.SeedSubject); err != nil {
		t.Fatalf("seed subject: %v", err)
	}
	// Registered HERE, before Seed/OPRoutes: the shared SeedSubject row is
	// poisoned for every later env if this env dies before its cleanup runs
	// (ensureSignInFixture's sibling branch would then skip the fixture). Any
	// failure past EnsureTenant must still reclaim.
	t.Cleanup(func() {
		cctx := context.Background()
		for _, q := range []string{
			`DELETE FROM directory.tenant_config_history WHERE tenant_id = $1`,
			`DELETE FROM directory.tenant_config WHERE tenant_id = $1`,
			`DELETE FROM authn.refresh_tokens WHERE tenant_id = $1`,
			`DELETE FROM authn.access_tokens WHERE tenant_id = $1`,
			`DELETE FROM authn.auth_codes WHERE tenant_id = $1`,
			`DELETE FROM authn.auth_requests WHERE tenant_id = $1`,
			`DELETE FROM authn.clients WHERE tenant_id = $1`,
			`DELETE FROM authn.signing_keys WHERE tenant_id = $1`,
			`DELETE FROM authn.tenant_token_policy WHERE tenant_id = $1`,
			`DELETE FROM directory.outbox WHERE tenant_id = $1`,
			`DELETE FROM directory.memberships WHERE tenant_id = $1`,
			`DELETE FROM directory.credentials WHERE tenant_id = $1`,
			`DELETE FROM directory.identifiers WHERE tenant_id = $1`,
			`DELETE FROM directory.users WHERE tenant_id = $1`,
			`DELETE FROM directory.tenants WHERE id = $1`,
		} {
			// audit.audit_log is append-only (D006) and must not be deleted; the
			// owner role holds grants across the remaining schemas.
			if _, err := owner.Exec(cctx, q, tnt.ID); err != nil {
				t.Logf("cleanup %q: %v", q, err)
			}
		}
	})
	secret := "web-secret-" + uuid.NewString()[:8]
	if err := authn.Seed(ctx, sys, authn.SeedConfig{
		Tenant:     tenancy.Tenant{ID: tnt.ID, Region: tnt.Region},
		SigningAlg: "EdDSA",
		Clients: []authn.SeedClient{
			{ClientID: webClientID, Secret: secret, AppType: "web", RedirectURIs: []string{authnRedirect}},
			{ClientID: pkceClientID, AppType: "spa", RedirectURIs: []string{authnRedirect}},
		},
	}, testMaster); err != nil {
		t.Fatalf("seed authn: %v", err)
	}

	reg := tenantconfig.NewRegistry()
	if err := authn.RegisterConfig(reg, authn.SessionDefaults{
		AccessTTL: 15 * time.Minute, RefreshTTL: time.Hour,
	}); err != nil {
		t.Fatalf("register config: %v", err)
	}

	if providerName == rediscache.Name {
		if os.Getenv("TENANT_CONFIG_CACHE_URL") == "" {
			t.Skip("TENANT_CONFIG_CACHE_URL unset; skipping redis-backed cache test")
		}
		if err := rediscache.Register(); err != nil && !errors.Is(err, cache.ErrDuplicate) {
			t.Fatalf("register redis provider: %v", err)
		}
	}
	c, err := cache.Open(ctx, providerName, cache.Config{
		URL: os.Getenv("TENANT_CONFIG_CACHE_URL"), DefaultTTL: time.Minute, Log: testLog(),
	})
	if err != nil {
		t.Fatalf("open cache %q: %v", providerName, err)
	}
	t.Cleanup(func() { _ = c.Close() })

	if inner == nil {
		inner = directory.NewConfigReader(tenantPool)
	}
	reader := &countingReader{inner: inner}
	res := confres.New(reader, reg, profiles.Lookup, c, time.Minute, 5*time.Second, testLog())

	auditStore := audit.NewStore(owner)
	cfg := authn.Config{
		IssuerBase:       "https://id.test",
		IssuerMode:       "path",
		TokenCryptoKey:   testCryptoKey,
		SigningKeyMaster: testMaster,
		LoginStub:        true,
		AccessTokenTTL:   15 * time.Minute,
		RefreshTokenTTL:  time.Hour,
		JWKSCacheTTL:     0,
	}
	authnRoutes, _, err := authn.OPRoutes(cfg, authn.Deps{
		TenantPool:       tenantPool,
		SystemPool:       sys,
		Tenants:          directory.NewResolver(lookupPool),
		Audit:            auditStore,
		Log:              testLog(),
		ResolveEffective: res.Resolve,
	})
	if err != nil {
		t.Fatalf("authn routes: %v", err)
	}
	adminRoutes := directory.AdminRoutes(directory.AdminConfig{
		TenantID: tnt.ID, Region: tnt.Region, Registry: reg, Profiles: profiles.Lookup,
		OnConfigChange: func(hookCtx context.Context, tenantID string) { res.Invalidate(hookCtx, tenantID) },
	}, tenantPool, sys, auditStore, nil, testLog())
	srv := gateway.NewRouter(testLog(), gwycontract.NewRegistry(),
		testPEP(tenancy.Tenant{ID: tnt.ID, Region: tnt.Region}), append(authnRoutes, adminRoutes...)...)

	return &cacheProofEnv{srv: srv, slug: slug, tenantID: tnt.ID, reader: reader, res: res, owner: owner}
}

func (e *cacheProofEnv) putConfig(t *testing.T, body string) {
	t.Helper()
	req := httptest.NewRequest(http.MethodPut, "/admin/v1/tenant-config", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", uuid.NewString())
	rec := httptest.NewRecorder()
	e.srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("put status=%d body=%s", rec.Code, rec.Body.String())
	}
}

// authnRead issues one GET through the mount seam (which resolves the tenant
// config per request).
func (e *cacheProofEnv) authnRead(t *testing.T) {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/t/"+e.slug+"/.well-known/openid-configuration", nil)
	req.Host = "id.test"
	rec := httptest.NewRecorder()
	e.srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("authn read status=%d body=%s", rec.Code, rec.Body.String())
	}
}

func (e *cacheProofEnv) effective(t *testing.T) tenantconfig.Effective {
	t.Helper()
	eff, ok := e.res.Resolve(context.Background(), e.tenantID)
	if !ok {
		t.Fatal("Resolve ok=false, want a value")
	}
	return eff
}

func configBody(format string) string {
	return `{"profile":"default","capabilities":{},"policies":{"` + cacheProofKey + `":["` + format + `"]}}`
}

// isFormatSet reports whether v is the exact []string set want — the decoded
// shape of the access_token_format policy (023d §7.2).
func isFormatSet(v any, want ...string) bool {
	s, ok := v.([]string)
	if !ok || len(s) != len(want) {
		return false
	}
	for i := range s {
		if s[i] != want[i] {
			return false
		}
	}
	return true
}

// §9 #8 (read count / profile bound) + §9 #9 (invalidation), memory provider.
func TestTenantConfigCacheReadCountAndInvalidation(t *testing.T) {
	runCacheReadCountProof(t, newCacheProofEnv(t, cache.DefaultName))
}

// §9 #11 — the same first-read + invalidation asserts through plugins/cache-redis.
func TestTenantConfigCacheRedisBacked(t *testing.T) {
	runCacheReadCountProof(t, newCacheProofEnv(t, rediscache.Name))
}

func runCacheReadCountProof(t *testing.T, e *cacheProofEnv) {
	t.Helper()
	e.putConfig(t, configBody("jwt"))

	base := e.reader.count()
	e.authnRead(t)
	e.authnRead(t)
	if got := e.reader.count() - base; got != 1 {
		t.Errorf("reader advanced by %d over two authn reads, want 1 (second must be a cache hit)", got)
	}
	eff := e.effective(t)
	if got, _ := eff.Policy(cacheProofKey); !isFormatSet(got, "jwt") {
		t.Errorf("effective %s=%v, want [jwt] (profile bound applied)", cacheProofKey, got)
	}
	if eff.Profile != "default" {
		t.Errorf("effective profile=%q, want default", eff.Profile)
	}

	// §9 #9: a changed write invalidates; the next authn read reloads.
	before := e.reader.count()
	e.putConfig(t, configBody("opaque"))
	if got := e.reader.count() - before; got != 0 {
		t.Errorf("the config write itself triggered %d reads, want 0", got)
	}
	e.authnRead(t)
	if got := e.reader.count() - before; got != 1 {
		t.Errorf("after the invalidating write the reader advanced by %d, want 1", got)
	}
	if got, _ := e.effective(t).Policy(cacheProofKey); !isFormatSet(got, "opaque") {
		t.Errorf("effective %s=%v after invalidation, want [opaque]", cacheProofKey, got)
	}
}

// §9 #12 — a reader error at the HTTP layer never falls back to a permissive
// default: with no projection row the OP denies and the authorize request never
// reaches the login surface.
func TestAuthnFailClosedOnReaderError(t *testing.T) {
	e := newCacheProofEnvInner(t, cache.DefaultName, errReader{})
	q := url.Values{
		"client_id":             {webClientID},
		"redirect_uri":          {authnRedirect},
		"response_type":         {"code"},
		"scope":                 {"openid profile email"},
		"state":                 {"st-x"},
		"nonce":                 {"n-x"},
		"code_challenge":        {s256(randomVerifier(t))},
		"code_challenge_method": {"S256"},
	}
	req := httptest.NewRequest(http.MethodGet, "/t/"+e.slug+"/authorize?"+q.Encode(), nil)
	req.Host = "id.test"
	rec := httptest.NewRecorder()
	e.srv.ServeHTTP(rec, req)
	if rec.Code == http.StatusFound && strings.Contains(rec.Header().Get("Location"), "/login") {
		t.Fatalf("fail-open: OP proceeded to login despite a config reader error")
	}
}
