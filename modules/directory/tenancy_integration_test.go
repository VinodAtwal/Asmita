//go:build integration

package directory

import (
	"context"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/VinodAtwal/Asmita/libs/ids"
	"github.com/VinodAtwal/Asmita/libs/tenancy"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// M1.1 acceptance ("RLS enforced even after a misused pooler SET"): needs the
// directory schema migrated (make dev && make migrate schema=directory ...).
// Skips when DATABASE_URL is unset so `make check` stays hermetic.

func testDSN(t *testing.T) string {
	t.Helper()
	if os.Getenv("DATABASE_URL") == "" && os.Getenv("CI") == "" {
		t.Skip("DATABASE_URL unset; skipping integration test")
	}
	if d := os.Getenv("DATABASE_URL"); d != "" {
		return d
	}
	return "postgres://asmita:asmita@localhost:5432/asmita?sslmode=disable"
}

// seed adds one namespace-root row via the system_batch pool (bypasses RLS,
// exactly as the M1 seed/admin path does per D008).
func seed(t *testing.T, pool *pgxpool.Pool, id, name, region string) {
	t.Helper()
	if _, err := pool.Exec(context.Background(),
		"INSERT INTO directory.tenants (id, name, region, slug) VALUES ($1,$2,$3,$4)",
		id, name, region, "t-"+strings.ReplaceAll(id, "-", "")); err != nil {
		t.Fatalf("seed tenant %s: %v", name, err)
	}
}

// seedName builds a unique tenant name from the random tail of a UUIDv7: the
// leading hex chars are the millisecond timestamp and collide within a test.
func seedName(kind, id string) string {
	hex := strings.ReplaceAll(id, "-", "")
	return fmt.Sprintf("%s-%s", kind, hex[len(hex)-16:])
}

// querier is the Query shape shared by *pgxpool.Pool, *pgx.Conn and pgx.Tx so
// the same helper proves queries on raw/pooled/tx connections.
type querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

func tenantIDs(t *testing.T, q querier) []string {
	t.Helper()
	ctx := context.Background()
	rows, err := q.Query(ctx, "SELECT id::text FROM directory.tenants ORDER BY name")
	if err != nil {
		t.Fatalf("tenant_ids: %v", err)
	}
	defer rows.Close()
	var got []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			t.Fatalf("scan: %v", err)
		}
		got = append(got, id)
	}
	return got
}

func TestRoleSeamPoolsRunAsMatrixRoles(t *testing.T) {
	dsn := testDSN(t)
	ctx := context.Background()
	sys, err := tenancy.NewSystemPool(ctx, dsn)
	if err != nil {
		t.Fatalf("system pool: %v", err)
	}
	defer sys.Close()

	user, err := tenancy.NewTenantPool(ctx, dsn)
	if err != nil {
		t.Fatalf("tenant pool: %v", err)
	}
	defer user.Close()

	// D008 §6 row 7: the pooling role is verifiable from the connection config.
	var got string
	if err := sys.QueryRow(ctx, "SELECT current_user").Scan(&got); err != nil {
		t.Fatal(err)
	}
	if got != "system_batch" {
		t.Errorf("system pool effective role = %q, want system_batch", got)
	}
	tx, err := user.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := tx.QueryRow(ctx, "SELECT current_user").Scan(&got); err != nil {
		t.Fatal(err)
	}
	if got != "tenant_app" {
		t.Errorf("tenant pool effective role = %q, want tenant_app", got)
	}
	_ = tx.Rollback(ctx)
}

// TestTenantCtxIsolatesRows is the happy path: a request for tenant A sees only
// tenant A, even though B exists in the same namespace.
func TestTenantCtxIsolatesRows(t *testing.T) {
	ctx := context.Background()
	sys, err := tenancy.NewSystemPool(ctx, testDSN(t))
	if err != nil {
		t.Fatalf("system pool: %v", err)
	}
	defer sys.Close()
	user, err := tenancy.NewTenantPool(ctx, testDSN(t))
	if err != nil {
		t.Fatalf("tenant pool: %v", err)
	}
	defer user.Close()

	aID, _ := ids.New()
	aName := seedName("alpha", aID)
	bID, _ := ids.New()
	bName := seedName("beta", bID)
	t.Cleanup(func() {
		_, _ = sys.Exec(ctx, "DELETE FROM directory.tenants WHERE id::text = ANY($1)", []string{aID, bID})
	})
	seed(t, sys, aID, aName, "eu")
	seed(t, sys, bID, bName, "us")

	tx, err := tenancy.Begin(ctx, user, tenancy.Tenant{ID: aID, Region: "eu"})
	if err != nil {
		t.Fatalf("Begin: %v", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var who string
	if err := tx.QueryRow(ctx, "SELECT name FROM directory.tenants").Scan(&who); err != nil {
		t.Fatalf("read tenant row: %v", err)
	}
	if who != aName {
		t.Errorf("tenant A saw %q, want %q (B must be invisible)", who, aName)
	}
}

// TestMisusedPoolerSetIsOverridden is the M1.1 acceptance proof: a recycled
// connection carrying a stale session-level SET (the #1 Go+pgx RLS footgun,
// D008 §6 row 1) leaks — unless every request path re-asserts the tenant at tx
// start. TenantCtx does; the leak scenario must not survive it.
func TestMisusedPoolerSetIsOverridden(t *testing.T) {
	ctx := context.Background()
	sys, err := tenancy.NewSystemPool(ctx, testDSN(t))
	if err != nil {
		t.Fatalf("system pool: %v", err)
	}
	defer sys.Close()
	user, err := tenancy.NewTenantPool(ctx, testDSN(t))
	if err != nil {
		t.Fatalf("tenant pool: %v", err)
	}
	defer user.Close()

	aID, _ := ids.New()
	aName := seedName("alpha", aID)
	bID, _ := ids.New()
	bName := seedName("beta", bID)
	t.Cleanup(func() {
		_, _ = sys.Exec(ctx, "DELETE FROM directory.tenants WHERE id::text = ANY($1)", []string{aID, bID})
	})
	seed(t, sys, aID, aName, "eu")
	seed(t, sys, bID, bName, "us")

	conn, err := user.Acquire(ctx)
	if err != nil {
		t.Fatalf("acquire: %v", err)
	}
	defer conn.Release()

	// A misused pooler SET the tenant non-locally (is_local=false): it persists
	// on the session beyond any tx the operator's code forgot to wrap.
	if _, err := conn.Exec(ctx, "SELECT set_config('app.tenant_id', $1, false)", bID); err != nil {
		t.Fatalf("misused pooler SET: %v", err)
	}

	// The leak is real when nothing re-asserts: tenant A's connection now sees
	// B's row and A's is hidden.
	ids := tenantIDs(t, conn)
	if len(ids) != 1 || ids[0] != bID {
		t.Fatalf("without TenantCtx the stale SET leaked: saw %v, want only %s", ids, bID)
	}

	// With TenantCtx the tx-start SET LOCAL overrides the stale session value:
	// tenant A sees only its own row again.
	tx, err := tenancy.Begin(ctx, user, tenancy.Tenant{ID: aID, Region: "eu"})
	if err != nil {
		t.Fatalf("Begin: %v", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var who string
	if err := tx.QueryRow(ctx, "SELECT name FROM directory.tenants").Scan(&who); err != nil {
		t.Fatalf("read tenant row: %v", err)
	}
	if who != aName {
		t.Errorf("after TenantCtx saw %q, want %q (stale SET must not leak)", who, aName)
	}
}

// TestMissingTenantContextYieldsZeroRows is deny-closed (D008 §2/§6 row 1): no
// app.tenant_id (NULL) means zero rows, never a leak.
func TestMissingTenantContextYieldsZeroRows(t *testing.T) {
	ctx := context.Background()
	sys, err := tenancy.NewSystemPool(ctx, testDSN(t))
	if err != nil {
		t.Fatalf("system pool: %v", err)
	}
	defer sys.Close()

	aID, _ := ids.New()
	aName := seedName("alpha", aID)
	t.Cleanup(func() { _, _ = sys.Exec(ctx, "DELETE FROM directory.tenants WHERE id::text = $1", aID) })
	seed(t, sys, aID, aName, "eu")

	user, err := tenancy.NewTenantPool(ctx, testDSN(t))
	if err != nil {
		t.Fatalf("tenant pool: %v", err)
	}
	defer user.Close()

	conn, err := user.Acquire(ctx)
	if err != nil {
		t.Fatalf("acquire: %v", err)
	}
	defer conn.Release()
	// Make the session context deterministically absent regardless of what a
	// reused pooled connection carried before.
	if _, err := conn.Exec(ctx, "SELECT set_config('app.tenant_id', NULL, false)"); err != nil {
		t.Fatalf("clear tenant_id: %v", err)
	}

	var n int
	if err := conn.QueryRow(ctx, "SELECT count(*) FROM directory.tenants").Scan(&n); err != nil {
		t.Fatalf("count: %v", err)
	}
	if n != 0 {
		t.Errorf("missing tenant context returned %d rows, want 0 (deny-closed)", n)
	}
}

// TestSystemPoolReadsAcrossTenants proves the system_batch role bypasses RLS
// cross-tenant (the entire reason it exists — D008 §3/§4) and is not the
// request path.
func TestSystemPoolReadsAcrossTenants(t *testing.T) {
	ctx := context.Background()
	sys, err := tenancy.NewSystemPool(ctx, testDSN(t))
	if err != nil {
		t.Fatalf("system pool: %v", err)
	}
	defer sys.Close()

	aID, _ := ids.New()
	aName := seedName("alpha", aID)
	bID, _ := ids.New()
	bName := seedName("beta", bID)
	t.Cleanup(func() {
		_, _ = sys.Exec(ctx, "DELETE FROM directory.tenants WHERE id::text = ANY($1)", []string{aID, bID})
	})
	seed(t, sys, aID, aName, "eu")
	seed(t, sys, bID, bName, "us")

	// BYPASSRLS: the instance job sees every tenant that exists, not just its
	// own — the entire reason system_batch exists.
	got := tenantIDs(t, sys)
	if !slices.Contains(got, aID) || !slices.Contains(got, bID) {
		t.Errorf("system_batch cross-tenant read failed: want %s and %s visible, saw %v", aID, bID, got)
	}
}
