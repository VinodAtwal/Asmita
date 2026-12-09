//go:build integration

package main

import (
	"context"
	"encoding/base64"
	"io"
	"log/slog"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/VinodAtwal/Asmita/libs/tenancy"
	"github.com/VinodAtwal/Asmita/modules/audit"
	authzcontract "github.com/VinodAtwal/Asmita/modules/authz/contract"
)

// I14 (036a §6 item 24) — wireAuthz's env gate: DIRECTORY_TENANT_ID set ⇒
// exactly the 12 authz admin routes; unset ⇒ zero (deny-closed). Construction
// makes no DB connection (idempotency.New is a regex, the store and the
// PrincipalReader just wrap pools), so this proof needs no Postgres.
func TestWireAuthzRouteTable(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))

	t.Setenv("DIRECTORY_TENANT_ID", "")
	if routes := wireAuthz(log, nil, nil); len(routes) != 0 {
		t.Fatalf("unset DIRECTORY_TENANT_ID ⇒ %d routes, want 0 (deny-closed)", len(routes))
	}

	t.Setenv("DIRECTORY_TENANT_ID", "it-tenant")
	routes := wireAuthz(log, nil, nil)
	want := []string{
		"GET /admin/v1/permissions",
		"GET /admin/v1/roles",
		"POST /admin/v1/roles",
		"GET /admin/v1/roles/{role}",
		"PATCH /admin/v1/roles/{role}",
		"DELETE /admin/v1/roles/{role}",
		"POST /admin/v1/roles/{role}/permissions",
		"DELETE /admin/v1/roles/{role}/permissions/{name}",
		"POST /admin/v1/roles/{role}/users",
		"DELETE /admin/v1/roles/{role}/users/{userID}",
		"POST /admin/v1/roles/{role}/groups",
		"DELETE /admin/v1/roles/{role}/groups/{groupID}",
	}
	if len(routes) != len(want) {
		t.Fatalf("got %d routes, want %d", len(routes), len(want))
	}
	got := make(map[string]bool, len(routes))
	for _, r := range routes {
		got[r.Method+" "+r.Path] = true
	}
	for _, w := range want {
		if !got[w] {
			t.Errorf("missing route %q", w)
		}
	}
}

// I15 (036a §6 item 25) — the seed hook on the OIDC-conformance path: after
// EnsureTenant, runSeedOIDCConformance leaves tenant-admin (is_system) bound to
// the 25 builtin permissions for that tenant. Invokes the command function, not
// the binary; the authn half of the seed runs too (its schema is migrated by
// make test-integration).
func TestSeedOIDCConformanceSeedsAuthz(t *testing.T) {
	if os.Getenv("DATABASE_URL") == "" && os.Getenv("CI") == "" {
		t.Skip("DATABASE_URL unset; skipping integration test")
	}
	t.Setenv("AUTHN_ISSUER_BASE", "https://id.test")
	t.Setenv("AUTHN_TOKEN_CRYPTO_KEY", base64.StdEncoding.EncodeToString(testCryptoKey[:]))
	t.Setenv("AUTHN_SIGNING_KEY_MASTER", base64.StdEncoding.EncodeToString(testMaster[:]))

	slug := "it-authz-" + uuid.NewString()[:8]
	if err := runSeedOIDCConformance([]string{"-tenant", slug, "-region", "local"}); err != nil {
		t.Fatalf("seed-oidc-conformance: %v", err)
	}

	ctx := context.Background()
	dsn := os.Getenv("DATABASE_URL")
	owner, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("owner pool: %v", err)
	}
	defer owner.Close()
	sys, err := tenancy.NewSystemPool(ctx, envOr("SYSTEM_DATABASE_URL", dsn))
	if err != nil {
		t.Fatalf("system pool: %v", err)
	}
	// closed by t.Cleanup below (cleanup runs after this function's defers).
	var tenantID string
	if err := owner.QueryRow(ctx, `SELECT id::text FROM directory.tenants WHERE slug = $1`, slug).Scan(&tenantID); err != nil {
		t.Fatalf("tenant row: %v", err)
	}
	t.Cleanup(func() {
		defer sys.Close()
		c := context.Background()
		for _, q := range []string{
			`DELETE FROM authz.role_permissions WHERE tenant_id = $1`,
			`DELETE FROM authz.role_user_assignments WHERE tenant_id = $1`,
			`DELETE FROM authz.role_group_assignments WHERE tenant_id = $1`,
			`DELETE FROM authz.roles WHERE tenant_id = $1`,
			`DELETE FROM authz.permissions WHERE tenant_id = $1`,
			`DELETE FROM authz.policy_state WHERE tenant_id = $1`,
			`DELETE FROM authz.idempotency_keys WHERE tenant_id = $1`,
			`DELETE FROM authn.clients WHERE tenant_id = $1`,
			`DELETE FROM authn.signing_keys WHERE tenant_id = $1`,
			`DELETE FROM directory.identifiers WHERE tenant_id = $1`,
			`DELETE FROM directory.credentials WHERE tenant_id = $1`,
			`DELETE FROM directory.users WHERE tenant_id = $1`,
			`DELETE FROM directory.tenants WHERE id = $1`,
		} {
			if _, err := sys.Exec(c, q, tenantID); err != nil {
				t.Logf("cleanup %q: %v", q, err)
			}
		}
	})

	var roleCount int
	if err := owner.QueryRow(ctx, `
		SELECT count(*) FROM authz.roles
		WHERE tenant_id = $1 AND name = 'tenant-admin' AND is_system`, tenantID).Scan(&roleCount); err != nil {
		t.Fatalf("role query: %v", err)
	}
	if roleCount != 1 {
		t.Errorf("tenant-admin is_system rows = %d, want 1", roleCount)
	}
	var permCount int
	if err := owner.QueryRow(ctx, `SELECT count(*) FROM authz.permissions WHERE tenant_id = $1`, tenantID).Scan(&permCount); err != nil {
		t.Fatalf("permission query: %v", err)
	}
	if permCount != 25 {
		t.Errorf("permissions = %d, want 25", permCount)
	}
	var boundCount int
	if err := owner.QueryRow(ctx, `
		SELECT count(*) FROM authz.role_permissions rp
		JOIN authz.roles r ON r.tenant_id = rp.tenant_id AND r.id = rp.role_id
		WHERE rp.tenant_id = $1 AND r.name = 'tenant-admin'`, tenantID).Scan(&boundCount); err != nil {
		t.Fatalf("binding query: %v", err)
	}
	if boundCount != 25 {
		t.Errorf("tenant-admin bindings = %d, want 25", boundCount)
	}
}

// I10 (036b §4) — the SINGLE successful wireAuthzChecker call in the whole
// package (the registry is process-global; a duplicate Register fails
// loudly, so no other test may wire). Two ordered subtests: (1) an invalid
// provider fails at cache.Open BEFORE Register, (2) valid wiring registers
// DefaultChecker and contract.Default() is non-nil. TTL is pinned at the top
// so the constructed checker carries I12's 100 ms decision window. The pools
// and the cache are intentionally NOT closed here: I12 reuses
// contract.Default(), which reads through them.
func TestWireAuthzCheckerRegistersDefault(t *testing.T) {
	if os.Getenv("DATABASE_URL") == "" && os.Getenv("CI") == "" {
		t.Skip("DATABASE_URL unset; skipping integration test")
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	ctx := context.Background()
	t.Setenv("AUTHZ_CHECK_CACHE_TTL", "100ms") // baked into the checker for I12's window
	// The live E2E runs up to 3 tx per miss; the shipped 100ms default is a
	// production latency budget, not a test constraint (env knob, 036b §3.10).
	t.Setenv("AUTHZ_CHECK_TIMEOUT", "2s")

	t.Run("invalid provider fails before register", func(t *testing.T) {
		t.Setenv("AUTHZ_CHECK_CACHE_PROVIDER", "no-such-provider")
		if _, err := wireAuthzChecker(ctx, log, nil, nil); err == nil {
			t.Fatal("unknown provider ⇒ nil error, want a wiring error (fails before Register)")
		}
	})

	t.Run("valid wiring registers the default", func(t *testing.T) {
		t.Setenv("AUTHZ_CHECK_CACHE_PROVIDER", "memory")
		dsn := envOr("DATABASE_URL", "postgres://asmita:asmita@localhost:5432/asmita?sslmode=disable")
		owner, err := pgxpool.New(ctx, dsn)
		if err != nil {
			t.Fatalf("owner pool: %v", err)
		}
		tenantPool, err := tenancy.NewTenantPool(ctx, envOr("TENANT_DATABASE_URL", dsn))
		if err != nil {
			t.Fatalf("tenant pool: %v", err)
		}
		c, err := wireAuthzChecker(ctx, log, tenantPool, audit.NewStore(owner))
		if err != nil {
			t.Fatalf("wireAuthzChecker: %v", err)
		}
		if c == nil {
			t.Fatal("wireAuthzChecker returned a nil cache")
		}
		chk, err := authzcontract.Default()
		if err != nil {
			t.Fatalf("contract.Default(): %v", err)
		}
		if chk == nil {
			t.Fatal("contract.Default() = nil after wiring")
		}
	})
}

// I12 (036b §4) — live seam E2E: real directory rows → the real
// MembershipReader (wired by I10) → the real PDP → decision. Declared after
// I10 in this file (source order) and reuses contract.Default() — no second
// wireAuthzChecker call (the registry would reject it) — so the checker
// carries I10's 100 ms decision TTL. Catches a nil/mis-wired Members seam
// (it would panic or deny) that the authz-side fakes cannot see.
func TestCheckerLiveSeamE2E(t *testing.T) {
	if os.Getenv("DATABASE_URL") == "" && os.Getenv("CI") == "" {
		t.Skip("DATABASE_URL unset; skipping integration test")
	}
	ctx := context.Background()
	chk, err := authzcontract.Default()
	if err != nil || chk == nil {
		t.Fatalf("contract.Default() not wired — I10 must run first in this file (err=%v)", err)
	}

	dsn := envOr("DATABASE_URL", "postgres://asmita:asmita@localhost:5432/asmita?sslmode=disable")
	sys, err := tenancy.NewSystemPool(ctx, envOr("SYSTEM_DATABASE_URL", dsn))
	if err != nil {
		t.Fatalf("system pool: %v", err)
	}
	t.Cleanup(sys.Close)

	tenantID, region := uuid.NewString(), "local"
	userID, groupID := uuid.NewString(), uuid.NewString()
	cleanup := func() {
		c := context.Background()
		for _, q := range []string{
			`DELETE FROM directory.memberships WHERE tenant_id = $1`,
			`DELETE FROM directory.groups WHERE tenant_id = $1`,
			`DELETE FROM directory.users WHERE tenant_id = $1`,
			`DELETE FROM authz.role_group_assignments WHERE tenant_id = $1`,
			`DELETE FROM authz.role_permissions WHERE tenant_id = $1`,
			`DELETE FROM authz.roles WHERE tenant_id = $1`,
			`DELETE FROM authz.permissions WHERE tenant_id = $1`,
			`DELETE FROM authz.policy_state WHERE tenant_id = $1`,
		} {
			if _, err := sys.Exec(c, q, tenantID); err != nil {
				t.Logf("cleanup %q: %v", q, err)
			}
		}
	}
	cleanup()
	t.Cleanup(cleanup)

	for _, q := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO directory.users (id, tenant_id, region, email, name, status)
		  VALUES ($1, $2, $3, $4, $5, 'active')`,
			[]any{userID, tenantID, region, "live-" + userID + "@example.test", "Live E2E"}},
		{`INSERT INTO directory.groups (id, tenant_id, region, name)
		  VALUES ($1, $2, $3, $4)`,
			[]any{groupID, tenantID, region, "platform"}},
		{`INSERT INTO directory.memberships (id, tenant_id, region, user_id, group_id, status)
		  VALUES ($1, $2, $3, $4, $5, 'active')`,
			[]any{uuid.NewString(), tenantID, region, userID, groupID}},
		{`INSERT INTO authz.permissions (id, tenant_id, region, name, resource)
		  VALUES ($1, $2, $3, 'user.read', 'user')`,
			[]any{uuid.NewString(), tenantID, region}},
		{`INSERT INTO authz.policy_state (tenant_id, region) VALUES ($1, $2)`,
			[]any{tenantID, region}},
		{`INSERT INTO authz.roles (id, tenant_id, region, name) VALUES ($1, $2, $3, 'reader')`,
			[]any{uuid.NewString(), tenantID, region}},
	} {
		if _, err := sys.Exec(ctx, q.sql, q.args...); err != nil {
			t.Fatalf("seed %q: %v", q.sql, err)
		}
	}
	var roleID, permID string
	if err := sys.QueryRow(ctx,
		`SELECT id FROM authz.roles WHERE tenant_id = $1 AND name = 'reader'`, tenantID).Scan(&roleID); err != nil {
		t.Fatalf("role id: %v", err)
	}
	if err := sys.QueryRow(ctx,
		`SELECT id FROM authz.permissions WHERE tenant_id = $1 AND lower(name) = 'user.read'`,
		tenantID).Scan(&permID); err != nil {
		t.Fatalf("permission id: %v", err)
	}
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO authz.role_permissions (tenant_id, region, role_id, permission_id)
		  VALUES ($1, $2, $3, $4)`, []any{tenantID, region, roleID, permID}},
		{`INSERT INTO authz.role_group_assignments (tenant_id, region, role_id, group_id)
		  VALUES ($1, $2, $3, $4)`, []any{tenantID, region, roleID, groupID}},
	} {
		if _, err := sys.Exec(ctx, q.sql, q.args...); err != nil {
			t.Fatalf("seed %q: %v", q.sql, err)
		}
	}

	checkCtx := tenancy.WithTenant(ctx, tenancy.Tenant{ID: tenantID, Region: region})
	principal := authzcontract.Principal{Type: "user", ID: userID}
	resource := authzcontract.Resource{Type: "user", ID: userID}

	d1, err := chk.Check(checkCtx, principal, "user.read", resource)
	if err != nil {
		t.Fatalf("Check #1: %v", err)
	}
	if !d1.Allow || d1.Reason != "granted" {
		t.Fatalf("Check #1 = %+v, want {true, granted} through the real MembershipReader", d1)
	}

	// Real directory-side disable: no authz version bump — the staleness must
	// be bounded by the 100 ms TTL I10 baked in.
	if _, err := sys.Exec(ctx,
		`UPDATE directory.users SET status = 'disabled' WHERE tenant_id = $1 AND id = $2`,
		tenantID, userID); err != nil {
		t.Fatalf("disable user: %v", err)
	}
	d2, err := chk.Check(checkCtx, principal, "user.read", resource)
	if err != nil {
		t.Fatalf("Check #2: %v", err)
	}
	if !d2.Allow {
		t.Fatalf("Check #2 = %+v, want the cached allow inside the TTL window", d2)
	}

	time.Sleep(150 * time.Millisecond)
	d3, err := chk.Check(checkCtx, principal, "user.read", resource)
	if err != nil {
		t.Fatalf("Check #3: %v", err)
	}
	if d3.Allow || d3.Reason != "unknown_principal" {
		t.Fatalf("Check #3 = %+v, want {false, unknown_principal} after the TTL window", d3)
	}
}
