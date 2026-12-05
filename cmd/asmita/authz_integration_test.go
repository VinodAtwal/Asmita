//go:build integration

package main

import (
	"context"
	"encoding/base64"
	"io"
	"log/slog"
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/VinodAtwal/Asmita/libs/tenancy"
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
