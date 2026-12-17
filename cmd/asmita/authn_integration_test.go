//go:build integration

package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/VinodAtwal/Asmita/cmd/asmita/internal/confres"
	"github.com/VinodAtwal/Asmita/libs/cache"
	"github.com/VinodAtwal/Asmita/libs/spi"
	"github.com/VinodAtwal/Asmita/libs/tenancy"
	"github.com/VinodAtwal/Asmita/libs/tenantconfig"
	"github.com/VinodAtwal/Asmita/libs/tenantconfig/profiles"
	"github.com/VinodAtwal/Asmita/modules/audit"
	auditcontract "github.com/VinodAtwal/Asmita/modules/audit/contract"
	"github.com/VinodAtwal/Asmita/modules/authn"
	"github.com/VinodAtwal/Asmita/modules/authz"
	"github.com/VinodAtwal/Asmita/modules/directory"
	directorycontract "github.com/VinodAtwal/Asmita/modules/directory/contract"
	"github.com/VinodAtwal/Asmita/modules/gateway"
	gwycontract "github.com/VinodAtwal/Asmita/modules/gateway/contract"
)

// End-to-end OIDC OP proof (D016 §8 #8/#9/#10/#11/#20): the real composition —
// tenant_lookup resolver + tenant_app request pool + the real audit recorder +
// the login stub + the engine — driven over HTTP through the gateway router.
// Lives in cmd/asmita because only the composition root may import both the
// directory and authn modules (D016 §7.13 firewall).

const (
	authnRegion   = "r1"
	authnRedirect = "https://client.test/cb"
	pkceClientID  = "it-pkce"
	webClientID   = "it-web"
)

var (
	testMaster    = fillKey(0x40)
	testCryptoKey = fillKey(0x80)
)

func fillKey(seed byte) [32]byte {
	var k [32]byte
	for i := range k {
		k[i] = seed + byte(i)
	}
	return k
}

type oidcEnv struct {
	srv        http.Handler
	owner      *pgxpool.Pool
	sys        *pgxpool.Pool
	tenantPool *pgxpool.Pool
	slug       string
	tenantID   string
	region     string
	secret     string

	// deliverer is the provider OPRoutes returns for the outbox relay (034a
	// §3.7): the e2e logout proofs pump a relay with it.
	deliverer authn.LogoutDeliverer

	// loginIdentifier / loginPassword are the directory fixture the real
	// A1 → A2 → A5 sign-in runs against (032c I3): the seeded subject gets a
	// login identifier and an argon2id credential so flows can verify a
	// password instead of the removed fixed-seed shortcut.
	loginIdentifier string
	loginPassword   string

	// 036c pep-env fields (nil/empty for every other env): adminCookie is the
	// first-admin session minted by A6 during setup; adminEmail feeds the I9
	// authz-grant CLI; routes is the clean production route table (fixture
	// extras excluded) that I11 walks; pepCfg carries the REAL resolver +
	// checker so I4/I12 rebuild routers with mutated checkers.
	adminCookie *http.Cookie
	adminEmail  string
	routes      []gwycontract.Route
	pepCfg      *gateway.PEPConfig
}

// The sign-in fixture the authorize helper drives (032c I3). The identifier is
// all-lowercase ASCII, so PRECIS Freeform + LowerCase is a fixed point and the
// stored normalized_value equals the raw value (normalize.go identifierProfile).
const (
	itLoginIdentifier = "it-signin@example.test"
	itLoginPassword   = "correct-horse-battery-staple"
)

func newOIDCEnv(t *testing.T) *oidcEnv { return newOIDCEnvWith(t, true) }

// newOIDCEnvWith builds the OIDC env; wireConfig=false omits the tenant-config
// resolution seam (ResolveEffective) to exercise the deny-closed path.
func newOIDCEnvWith(t *testing.T, wireConfig bool) *oidcEnv {
	return newOIDCEnvWithAlg(t, wireConfig, "EdDSA")
}

// newOIDCEnvWithAlg builds the OIDC env with an explicit tenant signing
// algorithm. The SAML SP needs an RSA key (D031 D13), so the SAML wiring
// proof seeds RS256 while the OIDC proofs keep the EdDSA default.
func newOIDCEnvWithAlg(t *testing.T, wireConfig bool, alg string) *oidcEnv {
	return newOIDCEnvOpts(t, oidcEnvOpts{wireConfig: wireConfig, alg: alg, loginStub: true})
}

// oidcEnvOpts are the knobs the OIDC env is built from. loginStub is the
// 032c D4 mount-gate axis: the production posture (false) must reach Flows, so
// I1 builds an env with it unset rather than only proving the stub path (I2).
// logOut, when set, captures the slog lines the handler emits so I10 can assert
// the PII boundary on real output rather than a discarded buffer.
type oidcEnvOpts struct {
	wireConfig bool
	alg        string
	loginStub  bool
	logOut     io.Writer
	// admin mounts the directory admin API on the same router (032ea §9: the
	// registration proofs publish a real attribute schema through the real
	// publish path instead of hand-writing schema rows).
	admin bool
	// redactionAudit injects the 036d §3.5 DecisionAuditor into the directory
	// admin routes so the visibility proofs can assert user.read rows. Zero
	// value = every existing caller: nil Decider ⇒ skip ⇒ zero redaction rows.
	redactionAudit bool
	// pep builds the 036c §4 enforcement env: the env pair + the 12 authz admin
	// routes, the seeded catalog, the REAL PG checker and session resolver, and
	// the first-admin A6 session + tenant-admin grant. Every other env keeps the
	// testPEP doubles.
	pep bool
	// extraRoutes injects fixture routes (036c I7/I8) into the SERVED router
	// only — e.routes stays the clean production table for I11's set equality.
	extraRoutes []gwycontract.Route
	// notifier selects the recovery notification sink (032eb §8.1): "" is the
	// log default (never the secret); "smtp" points at smtpAddr, which the I4
	// round-trip serves from Mailpit.
	notifier string
	smtpAddr string
	// cfg, when non-nil, replaces the literal authn.Config the env is built
	// from (035 R6: the default-posture drill builds the server from
	// ConfigFromEnv() so the TTL-0 default is exercised at the level the
	// operator actually runs). The literal's other fields (login stub, SMTP)
	// then come from the environment instead of these knobs.
	cfg *authn.Config
}

func newOIDCEnvOpts(t *testing.T, o oidcEnvOpts) *oidcEnv {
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
	// 032c I3 fixture: a login identifier + password credential for the seeded
	// subject, so the real flows surface verifies a password instead of the
	// removed fixed-seed shortcut.
	if err := ensureSignInFixture(ctx, sys, provisioner, tnt); err != nil {
		t.Fatalf("seed sign-in fixture: %v", err)
	}
	secret := "web-secret-" + uuid.NewString()[:8]
	if err := authn.Seed(ctx, sys, authn.SeedConfig{
		Tenant:     tenancy.Tenant{ID: tnt.ID, Region: tnt.Region},
		SigningAlg: o.alg,
		Clients: []authn.SeedClient{
			{ClientID: webClientID, Secret: secret, AppType: "web", RedirectURIs: []string{authnRedirect}, DisplayName: "Asmita Test Web"},
			{ClientID: pkceClientID, AppType: "spa", RedirectURIs: []string{authnRedirect}, DisplayName: "Asmita Test PKCE"},
		},
	}, testMaster); err != nil {
		t.Fatalf("seed authn: %v", err)
	}
	// Registered HERE, before cfg/OPRoutes/seed-callback registration: the
	// shared SeedSubject row is poisoned for EVERY later env if this env dies
	// before its cleanup runs (ensureSignInFixture's "sibling env in the same
	// test" branch then sees a live tenant and skips the fixture, so all later
	// logins bounce). Any failure past EnsureTenant must still reclaim.
	t.Cleanup(func() {
		c := context.Background()
		for _, q := range []string{
			`DELETE FROM authn.refresh_tokens WHERE tenant_id = $1`,
			`DELETE FROM authn.access_tokens WHERE tenant_id = $1`,
			`DELETE FROM authn.auth_codes WHERE tenant_id = $1`,
			`DELETE FROM authn.auth_requests WHERE tenant_id = $1`,
			`DELETE FROM authn.session_devices WHERE tenant_id = $1`,
			`DELETE FROM authn.session_clients WHERE tenant_id = $1`,
			`DELETE FROM authn.grants WHERE tenant_id = $1`,
			`DELETE FROM authn.sessions WHERE tenant_id = $1`,
			`DELETE FROM authn.clients WHERE tenant_id = $1`,
			`DELETE FROM authn.signing_keys WHERE tenant_id = $1`,
			`DELETE FROM authn.tenant_token_policy WHERE tenant_id = $1`,
			`DELETE FROM authn.recovery_codes WHERE tenant_id = $1`,
			`DELETE FROM authn.backup_codes WHERE tenant_id = $1`,
			`DELETE FROM authn.totp_secrets WHERE tenant_id = $1`,
			// 034a: every OPRoutes env wires the outbox appender, so each login
			// and exchange leaves fact rows behind — clear them with the tenant.
			`DELETE FROM authn.outbox WHERE tenant_id = $1`,
			// 036c: the pep env seeds the authz catalog + the first-admin
			// assignment (children first — tenant-inclusive composite FKs live
			// INSIDE the authz schema, so directory.tenants is unaffected).
			`DELETE FROM authz.role_user_assignments WHERE tenant_id = $1`,
			`DELETE FROM authz.role_group_assignments WHERE tenant_id = $1`,
			`DELETE FROM authz.role_permissions WHERE tenant_id = $1`,
			`DELETE FROM authz.roles WHERE tenant_id = $1`,
			`DELETE FROM authz.permissions WHERE tenant_id = $1`,
			`DELETE FROM authz.policy_state WHERE tenant_id = $1`,
			`DELETE FROM directory.tenant_config WHERE tenant_id = $1`,
			`DELETE FROM directory.outbox WHERE tenant_id = $1`,
			`DELETE FROM directory.memberships WHERE tenant_id = $1`,
			`DELETE FROM directory.credentials WHERE tenant_id = $1`,
			`DELETE FROM directory.identifiers WHERE tenant_id = $1`,
			`DELETE FROM directory.users WHERE tenant_id = $1`,
			// 032ea §9: the registration proofs publish attribute schemas, and
			// these two tables carry no FK to tenants (000003), so they must be
			// cleared explicitly or every run leaks a version.
			`DELETE FROM directory.schema_config WHERE tenant_id = $1`,
			`DELETE FROM directory.schema_versions WHERE tenant_id = $1`,
			// 036c I10 claims one admin-API idempotency row (keyed by tenant).
			`DELETE FROM directory.idempotency_keys WHERE tenant_id = $1`,
			`DELETE FROM directory.tenants WHERE id = $1`,
		} {
			if _, err := sys.Exec(c, q, tnt.ID); err != nil {
				t.Logf("cleanup %q: %v", q, err)
			}
		}
	})

	cfg := authn.Config{
		IssuerBase:       "https://id.test",
		IssuerMode:       "path",
		TokenCryptoKey:   testCryptoKey,
		SigningKeyMaster: testMaster,
		LoginStub:        o.loginStub,
		AccessTokenTTL:   15 * time.Minute,
		RefreshTokenTTL:  time.Hour,
		JWKSCacheTTL:     0,
		// The back-channel logout RP in these tests is a loopback httptest
		// server speaking http; the production default (https-only) is unit
		// tested in modules/authn/internal/provider/logout_test.go.
		AllowInsecureLogout: true,
		NotifierTransport:   o.notifier,
		SMTPAddr:            o.smtpAddr,
		SMTPFrom:            "asmita@id.test",
		SMTPTimeout:         5 * time.Second,
	}
	if o.cfg != nil {
		cfg = *o.cfg
	}
	// 032ea §4: the two self-service seams share one concrete implementation
	// (the loginverify precedent), so the deps are built once.
	userDeps := directory.UserDeps{
		TenantPool: tenantPool, SystemPool: sys,
		Audit: audit.NewStore(owner), Log: logFor(o),
	}
	deps := authn.Deps{
		TenantPool: tenantPool,
		SystemPool: sys,
		Tenants:    directory.NewResolver(lookupPool),
		Audit:      audit.NewStore(owner),
		Log:        logFor(o),
		// 032c: the sign-in flow verifies a real password (I3) — without this
		// seam every action=verify would fail closed with a 500.
		Credentials: directory.NewCredentialVerifier(tenantPool),
		// 032ea §4: registration + self-service seams, wired exactly as
		// cmd/asmita does so the proofs exercise the production spine.
		Attrs:     directory.NewAttributeSchemaReader(tenantPool, logFor(o)),
		SelfUsers: directory.NewUserWriter(userDeps),
		Account:   directory.NewUserReader(userDeps),
		// 032eb: A11 resolves the address to its owning subject through the
		// same directory seam the sign-in path uses.
		Identifiers: directory.NewIdentifierResolver(tenantPool),
	}
	if o.wireConfig {
		reg := tenantconfig.NewRegistry()
		if err := authn.RegisterConfig(reg, authn.SessionDefaults{
			AccessTTL: cfg.AccessTokenTTL, RefreshTTL: cfg.RefreshTokenTTL,
		}); err != nil {
			t.Fatalf("register config: %v", err)
		}
		// Build the D4-A resolver exactly as cmd/asmita does (018 §5.4): the OP
		// now receives an injected ResolveEffective, not the raw reader/registry.
		mem, err := cache.Open(ctx, cache.DefaultName, cache.Config{Log: testLog()})
		if err != nil {
			t.Fatalf("memory cache: %v", err)
		}
		t.Cleanup(func() { _ = mem.Close() })
		res := confres.New(directory.NewConfigReader(tenantPool), reg, profiles.Lookup, mem, 60*time.Second, 5*time.Second, testLog())
		deps.ResolveEffective = res.Resolve
	}
	routes, deliverer, err := authn.OPRoutes(cfg, deps)
	if err != nil {
		t.Fatalf("authn routes: %v", err)
	}
	if o.admin {
		// 032ea §9: publish the attribute schema through the real admin API so
		// the registration proofs never hand-write schema rows.
		var decider auditcontract.DecisionAuditor // nil unless 036d §4 visibility proofs
		if o.redactionAudit {
			decider = audit.NewStore(owner)
		}
		routes = append(routes, directory.AdminRoutes(directory.AdminConfig{
			TenantID: tnt.ID, Region: tnt.Region,
		}, tenantPool, sys, audit.NewStore(owner), decider, logFor(o))...)
	}
	// 036c §4 steps 1–5: the enforcement env.
	var pepCfg *gateway.PEPConfig
	if o.pep {
		// Step 1 — the env pair (the verified source) + the 12 authz admin
		// routes. REGION must equal the tenant's region: wireAuthz reads it
		// from env and its routes' RLS GUCs would otherwise mismatch.
		t.Setenv("DIRECTORY_TENANT_ID", tnt.ID)
		t.Setenv("DIRECTORY_REGION", tnt.Region)
		routes = append(routes, wireAuthz(logFor(o), tenantPool, audit.NewStore(owner))...)
		// main appends uiRoutes unconditionally — I6/I11 need the exempt
		// asset routes present on this router.
		routes = append(routes, uiRoutes()...)
		// Step 2 — 25 builtin permissions + the tenant-admin role bound to
		// them + policy_state v1 (idempotent seed).
		if err := authz.SeedBuiltin(ctx, sys, tenancy.Tenant{ID: tnt.ID, Region: tnt.Region}); err != nil {
			t.Fatalf("seed builtin catalog: %v", err)
		}
		// Step 3 — the REAL checker, built directly through the constructor
		// (036b I10: no other test may call wireAuthzChecker). Explicit
		// CacheTTL keeps the cache-invalidation proofs unperturbed.
		chkCache, err := cache.Open(ctx, cache.DefaultName, cache.Config{Log: testLog()})
		if err != nil {
			t.Fatalf("checker cache: %v", err)
		}
		t.Cleanup(func() { _ = chkCache.Close() })
		checker := authz.NewPGChecker(authz.CheckerConfig{
			Timeout:  envDuration("AUTHZ_CHECK_TIMEOUT", 100*time.Millisecond),
			CacheTTL: 30 * time.Second,
		}, authz.CheckerDeps{
			TenantPool: tenantPool, Audit: audit.NewStore(owner), Log: testLog(),
			Members: directory.NewMembershipReader(tenantPool), Cache: chkCache,
		})
		// Step 4 — the REAL resolver from the same cfg+deps OPRoutes received.
		resolver, err := authn.NewPrincipalResolver(cfg, deps)
		if err != nil {
			t.Fatalf("principal resolver: %v", err)
		}
		// Step 5 — the PEP. Log is logFor(o): byte-identical to the design's
		// testLog() when logOut is nil, capturing when the test sets it (I2/I4
		// assert the deny log on real output).
		pepCfg = &gateway.PEPConfig{
			Resolver: resolver, Checker: checker,
			Tenant: tenancy.Tenant{ID: tnt.ID, Region: tnt.Region},
			Log:    logFor(o),
		}
	}
	// Step 7 — fixture routes reach the SERVED router only; e.routes stays the
	// clean production table I11 walks.
	routerRoutes := routes
	if len(o.extraRoutes) > 0 {
		routerRoutes = append(append([]gwycontract.Route{}, routes...), o.extraRoutes...)
	}
	pepArg := pepCfg
	if pepArg == nil {
		pepArg = testPEP(tenancy.Tenant{ID: tnt.ID, Region: tnt.Region})
	}
	srv := gateway.NewRouter(testLog(), gwycontract.NewRegistry(), pepArg, routerRoutes...)

	e := &oidcEnv{
		srv: srv, owner: owner, sys: sys, tenantPool: tenantPool, slug: slug, tenantID: tnt.ID,
		region: tnt.Region, secret: secret, deliverer: deliverer,
		loginIdentifier: itLoginIdentifier, loginPassword: itLoginPassword,
		routes: routes, pepCfg: pepCfg,
	}
	if o.pep {
		// Step 6 — the first admin: A6 mints the session OUTSIDE the admin API
		// (§3.9); the tenant-admin grant comes from the privileged store path.
		email := "pep-admin-" + uuid.NewString()[:8] + "@example.com"
		rec := e.a6(regForm(email, "PEP Admin", "password", itStrongPassword))
		if rec.Code != http.StatusSeeOther {
			t.Fatalf("pep: A6 registration status=%d body=%s", rec.Code, rec.Body.String())
		}
		e.adminCookie = regCookie(t, rec)
		e.adminEmail = email
		subject, err := directory.NewIdentifierResolver(tenantPool).ResolveSubject(ctx, tnt.ID, email)
		if err != nil {
			t.Fatalf("pep: resolve admin subject: %v", err)
		}
		if err := authz.EnsureUserAssignment(ctx,
			authz.AdminConfig{TenantID: tnt.ID, Region: tnt.Region},
			authz.AdminDeps{
				TenantPool: tenantPool, Audit: audit.NewStore(owner),
				Log: testLog(), Principals: directory.NewPrincipalReader(tenantPool),
			}, "tenant-admin", subject); err != nil {
			t.Fatalf("pep: grant tenant-admin: %v", err)
		}
	}
	return e
}

// logFor returns the env's logger: a capturing handler when the test asked for
// one (I10/I1 assert the PII boundary on real output), the discard logger
// otherwise. The capturing sink runs the production guard (034b §3.3) — the
// same ReplaceAttr scrub the composed logger uses — so the canary scenarios
// assert the real pipeline, not a permissive test handler.
func logFor(o oidcEnvOpts) *slog.Logger {
	if o.logOut == nil {
		return testLog()
	}
	return newJSONLogger(o.logOut)
}

// ensureSignInFixture makes the constant seed subject usable for this run's
// tenant. SeedSubject's id is a PK across tenants, so three cases:
//
//   - absent            → create it here (EnsureSeedUser + credential fixture).
//   - already ours      → upsert the credential fixture on top.
//   - owned by a tenant that still exists → a second env in the SAME test
//     (TestOIDCCrossTenantTokenRejected builds two). That env never drives the
//     login flow, so it needs no fixture; leave the row alone.
//   - owned by a tenant that is gone → a run that died before its cleanup.
//     Reclaim it (children first: the FKs are NO ACTION).
//
// Test-only fixture — no production code is written for tests (032c §6.2 I3).
func ensureSignInFixture(ctx context.Context, sys *pgxpool.Pool, provisioner *directory.Provisioner, tnt directorycontract.Tenant) error {
	var owner string
	err := sys.QueryRow(ctx,
		`SELECT tenant_id FROM directory.users WHERE id = $1::uuid`, authn.SeedSubject).Scan(&owner)
	switch {
	case err == nil && owner == tnt.ID:
		// ours already
	case err == nil:
		// A live tenant that already carries a sign-in fixture for the subject
		// is a sibling env in the SAME test — leave it alone. Anything else
		// (dead tenant, or a leftover whose fixture never landed) is a crashed
		// run and gets reclaimed.
		var sibling bool
		if e := sys.QueryRow(ctx, `
SELECT t.id IS NOT NULL AND EXISTS (
    SELECT 1 FROM directory.identifiers i WHERE i.user_id = u.id AND i.tenant_id = u.tenant_id)
  FROM directory.users u
  LEFT JOIN directory.tenants t ON t.id::uuid = u.tenant_id::uuid
 WHERE u.id = $1::uuid`, authn.SeedSubject).Scan(&sibling); e != nil {
			return e
		}
		if sibling {
			return nil
		}
		if e := clearSeedSubject(ctx, sys); e != nil {
			return e
		}
	case errors.Is(err, pgx.ErrNoRows):
		// absent
	default:
		return err
	}
	if err := provisioner.EnsureSeedUser(ctx, tnt, authn.SeedSubject); err != nil {
		return err
	}
	return seedSignInCredential(ctx, sys, tnt, authn.SeedSubject, itLoginIdentifier, itLoginPassword)
}

// clearSeedSubject removes any leftover row for the constant seed subject so
// EnsureSeedUser can insert it under this run's tenant. Children first (the
// FKs are NO ACTION). Test-only fixture.
//
// The DELETE is deliberately NOT scoped by tenant_id: directory.users.id is a
// global PRIMARY KEY (000002), so a leftover seed-subject row left behind by a
// previous run sits under a *different* tenant and would collide on insert. It
// is bounded to the single compile-time constant authn.SeedSubject UUID — never
// request input — so it cannot touch any other user.
func clearSeedSubject(ctx context.Context, sys *pgxpool.Pool) error {
	for _, q := range []string{
		`DELETE FROM directory.identifiers WHERE user_id = $1::uuid`,
		`DELETE FROM directory.credentials WHERE user_id = $1::uuid`,
		`DELETE FROM directory.memberships WHERE user_id = $1::uuid`,
		`DELETE FROM directory.users       WHERE id = $1::uuid`,
	} {
		if _, err := sys.Exec(ctx, q, authn.SeedSubject); err != nil {
			return err
		}
	}
	return nil
}

// seedSignInCredential writes the directory rows the credential check reads
// (directory.identifiers + directory.credentials). The system pool is
// system_batch (BYPASSRLS) and holds ALL on both tables (000004 grants), so no
// tenant GUC is needed. Test-only fixture — no production code is written for
// tests (032c §6.2 I3).
func seedSignInCredential(ctx context.Context, sys *pgxpool.Pool, t directorycontract.Tenant, subject, identifier, password string) error {
	hasher, err := spi.DefaultHasher()
	if err != nil {
		return err
	}
	phc, err := hasher.HashPassword([]byte(password))
	if err != nil {
		return err
	}
	if _, err := sys.Exec(ctx, `
INSERT INTO directory.identifiers
	(id, tenant_id, region, user_id, type, value, normalized_value, verified)
VALUES ($1, $2, $3, $4::uuid, 'email', $5, $5, true)
ON CONFLICT (tenant_id, type, normalized_value) DO NOTHING`,
		uuid.NewString(), t.ID, t.Region, subject, identifier); err != nil {
		return err
	}
	_, err = sys.Exec(ctx, `
INSERT INTO directory.credentials (id, tenant_id, region, user_id, kind, phc_hash)
VALUES ($1, $2, $3, $4::uuid, 'password', $5)
ON CONFLICT (tenant_id, user_id, kind) DO UPDATE SET phc_hash = $5, updated_at = now()`,
		uuid.NewString(), t.ID, t.Region, subject, phc)
	return err
}

func (e *oidcEnv) do(method, path string, hdr map[string]string, form url.Values) *httptest.ResponseRecorder {
	var body io.Reader
	if form != nil {
		body = strings.NewReader(form.Encode())
	}
	req := httptest.NewRequest(method, path, body)
	req.Host = "id.test"
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	e.srv.ServeHTTP(rec, req)
	return rec
}

func pathOf(t *testing.T, endpoint string) string {
	t.Helper()
	u, err := url.Parse(endpoint)
	if err != nil {
		t.Fatalf("parse endpoint %q: %v", endpoint, err)
	}
	return u.RequestURI()
}

type discovery struct {
	Issuer                string   `json:"issuer"`
	AuthorizationEndpoint string   `json:"authorization_endpoint"`
	TokenEndpoint         string   `json:"token_endpoint"`
	UserinfoEndpoint      string   `json:"userinfo_endpoint"`
	IntrospectionEndpoint string   `json:"introspection_endpoint"`
	RevocationEndpoint    string   `json:"revocation_endpoint"`
	JWKSURI               string   `json:"jwks_uri"`
	ResponseTypes         []string `json:"response_types_supported"`
}

func (e *oidcEnv) discover(t *testing.T) discovery {
	t.Helper()
	rec := e.do(http.MethodGet, "/t/"+e.slug+"/.well-known/openid-configuration", nil, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("discovery status=%d body=%s", rec.Code, rec.Body.String())
	}
	var d discovery
	if err := json.Unmarshal(rec.Body.Bytes(), &d); err != nil {
		t.Fatalf("discovery decode: %v body=%s", err, rec.Body.String())
	}
	if d.Issuer != "https://id.test/t/"+e.slug {
		t.Errorf("discovery issuer = %q", d.Issuer)
	}
	if d.AuthorizationEndpoint == "" || d.TokenEndpoint == "" {
		t.Fatalf("discovery missing endpoints: %+v", d)
	}
	return d
}

func s256(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

func randomVerifier(t *testing.T) string {
	t.Helper()
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		t.Fatalf("rand: %v", err)
	}
	return base64.RawURLEncoding.EncodeToString(buf)
}

// browser is the Origin a real browser sends on these same-origin POSTs: D6
// rejects a POST carrying neither Origin nor Referer, so every sign-in POST in
// these tests states it explicitly (U8 is the negative control, unit-side).
func (e *oidcEnv) browser() map[string]string {
	return map[string]string{"Origin": "https://id.test"}
}

// signIn drives the sign-in surface the way a browser does — A1 → A2 → A5 →
// allow (032c I3) — and returns the location the final redirect landed on.
// When a remembered grant already covers the request, A5 is skipped and the
// consent GET answers with the finalize redirect instead (I4).
func (e *oidcEnv) signIn(t *testing.T, loginURL *url.URL) string {
	t.Helper()
	target := loginURL.RequestURI()
	reqID := loginURL.Query().Get("authRequestID")
	if reqID == "" {
		t.Fatalf("no authRequestID in %q", loginURL)
	}

	// A1 — I1: the login surface is Flows' identifier page, not an engine 404.
	rec := e.do(http.MethodGet, target, nil, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("login GET status=%d body=%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `name="identifier"`) {
		t.Fatalf("login GET did not render A1: %s", rec.Body.String())
	}

	// A1 → A2 (PRG: the 303 carries the authRequestID back in the query).
	rec = e.do(http.MethodPost, target, e.browser(), url.Values{
		"authRequestID": {reqID}, "action": {"continue"}, "identifier": {e.loginIdentifier},
	})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("continue status=%d body=%s", rec.Code, rec.Body.String())
	}
	target = pathOf(t, rec.Header().Get("Location"))

	rec = e.do(http.MethodGet, target, nil, nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `type="password"`) {
		t.Fatalf("A2 status=%d body=%s", rec.Code, rec.Body.String())
	}

	// A2 → consent (or a remembered grant's direct finalize).
	rec = e.do(http.MethodPost, target, e.browser(), url.Values{
		"authRequestID": {reqID}, "action": {"verify"}, "password": {e.loginPassword},
	})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("verify status=%d body=%s", rec.Code, rec.Body.String())
	}
	target = pathOf(t, rec.Header().Get("Location"))

	rec = e.do(http.MethodGet, target, nil, nil)
	switch rec.Code {
	case http.StatusSeeOther:
		// Grant remembered: A5 never renders (I4).
	case http.StatusOK:
		if !strings.Contains(rec.Body.String(), "Allow") {
			t.Fatalf("consent GET did not render A5: %s", rec.Body.String())
		}
		rec = e.do(http.MethodPost, target, e.browser(), url.Values{
			"authRequestID": {reqID}, "action": {"allow"},
		})
		if rec.Code != http.StatusSeeOther {
			t.Fatalf("allow status=%d body=%s", rec.Code, rec.Body.String())
		}
	default:
		t.Fatalf("consent GET status=%d body=%s", rec.Code, rec.Body.String())
	}
	return pathOf(t, rec.Header().Get("Location"))
}

// authorize drives the full code flow through the real sign-in surface (A1 →
// A2 → A5 → allow) and returns the authorization code the browser receives at
// the client redirect_uri.
func (e *oidcEnv) authorize(t *testing.T, disc discovery, clientID, verifier string) string {
	t.Helper()
	q := url.Values{
		"client_id":             {clientID},
		"redirect_uri":          {authnRedirect},
		"response_type":         {"code"},
		"scope":                 {"openid profile email offline_access"},
		"state":                 {"st-" + clientID},
		"nonce":                 {"n-" + clientID},
		"code_challenge":        {s256(verifier)},
		"code_challenge_method": {"S256"},
	}
	rec := e.do(http.MethodGet, pathOf(t, disc.AuthorizationEndpoint)+"?"+q.Encode(), nil, nil)
	if rec.Code != http.StatusFound {
		t.Fatalf("authorize status=%d body=%s", rec.Code, rec.Body.String())
	}
	loginURL, err := url.Parse(rec.Header().Get("Location"))
	if err != nil {
		t.Fatalf("authorize location %q: %v", rec.Header().Get("Location"), err)
	}
	if !strings.Contains(loginURL.Path, "/t/"+e.slug+"/login") {
		t.Fatalf("login redirect path = %q, want tenant-prefixed /login", loginURL.Path)
	}

	callback := e.signIn(t, loginURL)
	rec = e.do(http.MethodGet, callback, nil, nil)
	if rec.Code != http.StatusFound {
		t.Fatalf("callback status=%d body=%s", rec.Code, rec.Body.String())
	}
	back, err := url.Parse(rec.Header().Get("Location"))
	if err != nil {
		t.Fatalf("callback location %q: %v", rec.Header().Get("Location"), err)
	}
	if back.Scheme != "https" || back.Host != "client.test" || back.Path != "/cb" {
		t.Fatalf("did not return to client redirect_uri: %q", back)
	}
	if got := back.Query().Get("state"); got != "st-"+webClientID && got != "st-"+pkceClientID {
		t.Errorf("state = %q", got)
	}
	code := back.Query().Get("code")
	if code == "" {
		t.Fatalf("no code in callback %q", back)
	}
	return code
}

func (e *oidcEnv) basic(clientID string) map[string]string {
	return map[string]string{
		"Authorization": "Basic " + base64.StdEncoding.EncodeToString([]byte(clientID+":"+e.secret)),
	}
}

func TestOIDCLoginRoundTrip(t *testing.T) {
	e := newOIDCEnv(t)
	disc := e.discover(t)
	if !containsStr(disc.ResponseTypes, "code") {
		t.Errorf("response_types_supported = %v, want to include code", disc.ResponseTypes)
	}
	if disc.JWKSURI == "" {
		t.Error("jwks_uri is empty")
	}

	// #2: the argon2id verify false path — a wrong client secret is refused
	// (client auth happens before code validation) and audited.
	wrongHdr := map[string]string{
		"Authorization": "Basic " + base64.StdEncoding.EncodeToString([]byte(webClientID+":wrong-secret")),
	}
	if rec := e.do(http.MethodPost, pathOf(t, disc.TokenEndpoint), wrongHdr, url.Values{
		"grant_type": {"authorization_code"}, "code": {"unused"},
		"redirect_uri": {authnRedirect}, "code_verifier": {"x"},
	}); rec.Code == http.StatusOK {
		t.Fatalf("token accepted a wrong client secret: %s", rec.Body.String())
	}

	verifier := randomVerifier(t)
	code := e.authorize(t, disc, webClientID, verifier)

	rec := e.do(http.MethodPost, pathOf(t, disc.TokenEndpoint), e.basic(webClientID), url.Values{
		"grant_type":    {"authorization_code"},
		"code":          {code},
		"redirect_uri":  {authnRedirect},
		"code_verifier": {verifier},
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("token status=%d body=%s", rec.Code, rec.Body.String())
	}
	var tok struct {
		AccessToken  string `json:"access_token"`
		IDToken      string `json:"id_token"`
		RefreshToken string `json:"refresh_token"`
		TokenType    string `json:"token_type"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &tok); err != nil {
		t.Fatalf("token decode: %v body=%s", err, rec.Body.String())
	}
	if tok.AccessToken == "" || tok.IDToken == "" || tok.RefreshToken == "" {
		t.Fatalf("incomplete token response: %s", rec.Body.String())
	}
	if !strings.EqualFold(tok.TokenType, "bearer") {
		t.Errorf("token_type = %q, want bearer", tok.TokenType)
	}

	// id_token is a three-part JWS carrying the tenant issuer and subject.
	parts := strings.Split(tok.IDToken, ".")
	if len(parts) != 3 {
		t.Fatalf("id_token is not a JWS: %q", tok.IDToken)
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		t.Fatalf("decode id_token payload: %v", err)
	}
	var claims struct {
		Iss string `json:"iss"`
		Sub string `json:"sub"`
		Exp int64  `json:"exp"`
	}
	if err := json.Unmarshal(payload, &claims); err != nil {
		t.Fatalf("id_token claims: %v payload=%s", err, payload)
	}
	if claims.Iss != "https://id.test/t/"+e.slug {
		t.Errorf("id_token iss = %q", claims.Iss)
	}
	if claims.Sub != authn.SeedSubject {
		t.Errorf("id_token sub = %q, want seed subject", claims.Sub)
	}
	if claims.Exp == 0 {
		t.Error("id_token exp missing")
	}

	// Userinfo answers for the seeded subject.
	rec = e.do(http.MethodGet, pathOf(t, disc.UserinfoEndpoint), map[string]string{"Authorization": "Bearer " + tok.AccessToken}, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("userinfo status=%d body=%s", rec.Code, rec.Body.String())
	}
	var ui struct{ Sub, Email string }
	if err := json.Unmarshal(rec.Body.Bytes(), &ui); err != nil {
		t.Fatalf("userinfo decode: %v", err)
	}
	if ui.Sub != authn.SeedSubject {
		t.Errorf("userinfo sub = %q", ui.Sub)
	}

	// Refresh issues a fresh access token and rotates the refresh token (#10).
	rec = e.do(http.MethodPost, pathOf(t, disc.TokenEndpoint), e.basic(webClientID), url.Values{
		"grant_type":    {"refresh_token"},
		"refresh_token": {tok.RefreshToken},
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("refresh status=%d body=%s", rec.Code, rec.Body.String())
	}
	var refreshed struct {
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &refreshed); err != nil {
		t.Fatalf("refresh decode: %v", err)
	}
	if refreshed.AccessToken == "" || refreshed.RefreshToken == "" {
		t.Fatalf("incomplete refresh response: %s", rec.Body.String())
	}
	if refreshed.RefreshToken == tok.RefreshToken {
		t.Error("refresh token was not rotated")
	}

	// Introspection reports the rotated access token active (#11).
	rec = e.do(http.MethodPost, pathOf(t, disc.IntrospectionEndpoint), e.basic(webClientID), url.Values{"token": {refreshed.AccessToken}})
	if rec.Code != http.StatusOK {
		t.Fatalf("introspect status=%d body=%s", rec.Code, rec.Body.String())
	}
	var intro struct{ Active bool }
	if err := json.Unmarshal(rec.Body.Bytes(), &intro); err != nil {
		t.Fatalf("introspect decode: %v", err)
	}
	if !intro.Active {
		t.Error("introspection active=false, want true")
	}

	// Revocation then flips introspection to inactive.
	rec = e.do(http.MethodPost, pathOf(t, disc.RevocationEndpoint), e.basic(webClientID), url.Values{"token": {refreshed.AccessToken}})
	if rec.Code != http.StatusOK {
		t.Fatalf("revoke status=%d body=%s", rec.Code, rec.Body.String())
	}
	rec = e.do(http.MethodPost, pathOf(t, disc.IntrospectionEndpoint), e.basic(webClientID), url.Values{"token": {refreshed.AccessToken}})
	var intro2 struct{ Active bool }
	_ = json.Unmarshal(rec.Body.Bytes(), &intro2)
	if intro2.Active {
		t.Error("introspection active=true after revocation, want false")
	}

	// Authentication events were audited in-tx (#14). Read the raw row and assert
	// the envelope fields are populated and that no token material leaked.
	var (
		action, actor, subject, region string
		corrID, opID                   string
		auditPayload                   []byte
	)
	if err := e.owner.QueryRow(context.Background(),
		`SELECT action, actor, subject, region, corr_id, op_id, payload
		   FROM audit.audit_log
		  WHERE tenant_id = $1 AND action = 'authn.token.issued'
		  ORDER BY occurred_at LIMIT 1`, e.tenantID).
		Scan(&action, &actor, &subject, &region, &corrID, &opID, &auditPayload); err != nil {
		t.Fatalf("authn audit row: %v", err)
	}
	if !strings.HasPrefix(action, "authn.") {
		t.Errorf("audit action = %q, want authn.*", action)
	}
	if actor == "" || subject == "" {
		t.Error("audit row missing actor/subject")
	}
	if region != authnRegion {
		t.Errorf("audit region = %q, want %q", region, authnRegion)
	}
	if corrID == "" || opID == "" {
		t.Error("audit row missing corr_id/op_id")
	}
	body := string(auditPayload)
	for _, secret := range []string{tok.AccessToken, tok.IDToken, tok.RefreshToken, refreshed.AccessToken, refreshed.RefreshToken} {
		if secret != "" && strings.Contains(body, secret) {
			t.Error("audit payload leaked token material")
		}
	}
}

func TestOIDCUnknownTenantIs404(t *testing.T) {
	e := newOIDCEnv(t)
	rec := e.do(http.MethodGet, "/t/doesnotexist/.well-known/openid-configuration", nil, nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("unknown tenant status=%d, want 404 (deny closed)", rec.Code)
	}
}

func TestOIDCPKCERequiredForPublicClient(t *testing.T) {
	e := newOIDCEnv(t)
	disc := e.discover(t)
	q := url.Values{
		"client_id":     {pkceClientID},
		"redirect_uri":  {authnRedirect},
		"response_type": {"code"},
		"scope":         {"openid"},
		"state":         {"s"},
	}
	rec := e.do(http.MethodGet, pathOf(t, disc.AuthorizationEndpoint)+"?"+q.Encode(), nil, nil)
	if rec.Code != http.StatusFound {
		t.Fatalf("authorize without PKCE status=%d body=%s", rec.Code, rec.Body.String())
	}
	loc, _ := url.Parse(rec.Header().Get("Location"))
	if loc.Query().Get("error") == "" {
		t.Fatalf("public client without PKCE should be refused, got redirect %q", loc)
	}
}

// exchangeCode runs the authorization_code grant for an already-issued code.
func (e *oidcEnv) exchangeCode(t *testing.T, disc discovery, clientID, verifier, code string) *httptest.ResponseRecorder {
	t.Helper()
	return e.do(http.MethodPost, pathOf(t, disc.TokenEndpoint), e.basic(clientID), url.Values{
		"grant_type":    {"authorization_code"},
		"code":          {code},
		"redirect_uri":  {authnRedirect},
		"code_verifier": {verifier},
	})
}

func decodeAccessToken(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	if rec.Code != http.StatusOK {
		t.Fatalf("token status=%d body=%s", rec.Code, rec.Body.String())
	}
	var tok struct {
		AccessToken string `json:"access_token"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &tok); err != nil {
		t.Fatalf("token decode: %v body=%s", err, rec.Body.String())
	}
	if tok.AccessToken == "" {
		t.Fatalf("no access_token: %s", rec.Body.String())
	}
	return tok.AccessToken
}

// D016 §8 #15: the routes the engine serves (via discovery) must match §7.5, so
// the mount/strip logic is not silently wrong. Guards the pinned-version
// assumption and confirms the callback path is the login-UI return path.
func TestOIDCDiscoveryRoutes(t *testing.T) {
	e := newOIDCEnv(t)
	disc := e.discover(t)
	base := "https://id.test/t/" + e.slug
	want := map[string]string{
		"authorization_endpoint": base + "/authorize",
		"token_endpoint":         base + "/oauth/token",
		"userinfo_endpoint":      base + "/userinfo",
		"introspection_endpoint": base + "/oauth/introspect",
		"revocation_endpoint":    base + "/revoke",
		"jwks_uri":               base + "/keys",
	}
	got := map[string]string{
		"authorization_endpoint": disc.AuthorizationEndpoint,
		"token_endpoint":         disc.TokenEndpoint,
		"userinfo_endpoint":      disc.UserinfoEndpoint,
		"introspection_endpoint": disc.IntrospectionEndpoint,
		"revocation_endpoint":    disc.RevocationEndpoint,
		"jwks_uri":               disc.JWKSURI,
	}
	for k, w := range want {
		if got[k] != w {
			t.Errorf("%s = %q, want %q", k, got[k], w)
		}
	}
}

// D016 §8 #9: an authorization code is single-use — replaying it is refused.
func TestOIDCAuthCodeReplayRejected(t *testing.T) {
	e := newOIDCEnv(t)
	disc := e.discover(t)
	verifier := randomVerifier(t)
	code := e.authorize(t, disc, webClientID, verifier)

	if rec := e.exchangeCode(t, disc, webClientID, verifier, code); rec.Code != http.StatusOK {
		t.Fatalf("first exchange status=%d body=%s", rec.Code, rec.Body.String())
	}
	if rec := e.exchangeCode(t, disc, webClientID, verifier, code); rec.Code == http.StatusOK {
		t.Fatalf("code replay accepted (status=%d body=%s)", rec.Code, rec.Body.String())
	}
}

// D016 §8 #13 (GHSA regression): a tampered opaque token is not accepted by
// userinfo and never introspects active.
func TestOIDCTamperedAccessTokenRejected(t *testing.T) {
	e := newOIDCEnv(t)
	disc := e.discover(t)
	verifier := randomVerifier(t)
	code := e.authorize(t, disc, webClientID, verifier)
	token := decodeAccessToken(t, e.exchangeCode(t, disc, webClientID, verifier, code))

	// Tamper the leading byte: trailing base64 bits can be non-canonical (ignored
	// on decode), so a change must hit the significant bits.
	tampered := string(flip(token[0])) + token[1:]

	if rec := e.do(http.MethodGet, pathOf(t, disc.UserinfoEndpoint),
		map[string]string{"Authorization": "Bearer " + tampered}, nil); rec.Code == http.StatusOK {
		t.Errorf("userinfo accepted a tampered token (status=%d body=%s)", rec.Code, rec.Body.String())
	}
	rec := e.do(http.MethodPost, pathOf(t, disc.IntrospectionEndpoint), e.basic(webClientID), url.Values{"token": {tampered}})
	var intro struct{ Active bool }
	_ = json.Unmarshal(rec.Body.Bytes(), &intro)
	if intro.Active {
		t.Error("introspection active=true for a tampered token, want false")
	}
}

// D016 §8 #11: a token minted for tenant A is not valid at tenant B's
// userinfo/introspection (per-tenant isolation of OP state).
func TestOIDCCrossTenantTokenRejected(t *testing.T) {
	a := newOIDCEnv(t)
	b := newOIDCEnv(t)
	discA := a.discover(t)
	verifier := randomVerifier(t)
	code := a.authorize(t, discA, webClientID, verifier)
	token := decodeAccessToken(t, a.exchangeCode(t, discA, webClientID, verifier, code))

	// b serves the same mount paths under its own slug; reuse b's discovery URLs.
	discB := b.discover(t)
	if rec := b.do(http.MethodGet, pathOf(t, discB.UserinfoEndpoint),
		map[string]string{"Authorization": "Bearer " + token}, nil); rec.Code == http.StatusOK {
		t.Errorf("tenant B userinfo accepted tenant A's token (body=%s)", rec.Body.String())
	}
	rec := b.do(http.MethodPost, pathOf(t, discB.IntrospectionEndpoint), b.basic(webClientID), url.Values{"token": {token}})
	var intro struct{ Active bool }
	_ = json.Unmarshal(rec.Body.Bytes(), &intro)
	if intro.Active {
		t.Error("tenant B introspection reported tenant A's token active")
	}
}

// D017 §5.9 fail-closed: when the tenant config cannot be resolved and there is
// no projection row, the OP must deny — never fall back to the broadest default.
func TestAuthnFailClosedWithoutConfig(t *testing.T) {
	e := newOIDCEnvWith(t, false)
	disc := e.discover(t)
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
	rec := e.do(http.MethodGet, pathOf(t, disc.AuthorizationEndpoint)+"?"+q.Encode(), nil, nil)
	if rec.Code == http.StatusFound && strings.Contains(rec.Header().Get("Location"), "/login") {
		t.Fatalf("fail-open: OP proceeded to login with an unresolved tenant policy")
	}
}

func flip(b byte) byte {
	if b == 'a' {
		return 'b'
	}
	return 'a'
}

func containsStr(list []string, want string) bool {
	for _, v := range list {
		if v == want {
			return true
		}
	}
	return false
}
