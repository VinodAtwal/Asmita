//go:build integration

// Integration test — the 036a §6 I1 done-when for the authz schema: migrate
// 000001_authz_catalog up → down → up replays cleanly on the real Postgres, all
// 7 tables carry RLS ENABLE+FORCE, and tenant_app has USAGE on the schema (the
// grant the request path needs — production SQL is authz.*-qualified).
// The authz schema cannot be replayed from inside the authz module (the runner
// is internal), so the replay lives here — mirroring TestAuthnMigrationUpDownUp.
package migrate_test

import (
	"context"
	"os"
	"testing"

	"github.com/VinodAtwal/Asmita/cmd/asmita/internal/migrate"
	"github.com/jackc/pgx/v5"
)

var authzTables = []string{
	"permissions", "roles", "role_permissions",
	"role_user_assignments", "role_group_assignments",
	"policy_state", "idempotency_keys",
}

func TestAuthzMigrationUpDownUp(t *testing.T) {
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Skip("DATABASE_URL not set (start with: make dev)")
	}

	// cwd is cmd/asmita/internal/migrate; the authz migrations live four levels up.
	s := migrate.Schema{
		Name: "authz",
		FS:   os.DirFS("../../../../modules/authz/migrations"),
		Dir:  ".",
	}

	ctx := context.Background()
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(func() {
		_ = migrate.Up(ctx, dsn, s) // best effort: leave the schema up
		_ = conn.Close(ctx)
	})

	tableExists := func(name string) bool {
		var n int
		if err := conn.QueryRow(ctx,
			"SELECT count(*) FROM information_schema.tables WHERE table_schema='authz' AND table_name=$1",
			name).Scan(&n); err != nil {
			t.Fatalf("query table %s: %v", name, err)
		}
		return n == 1
	}
	schemaExists := func() bool {
		var n int
		if err := conn.QueryRow(ctx,
			"SELECT count(*) FROM information_schema.schemata WHERE schema_name='authz'").Scan(&n); err != nil {
			t.Fatalf("query schema: %v", err)
		}
		return n == 1
	}
	rlsForced := func(name string) (bool, bool) {
		var rls, force bool
		if err := conn.QueryRow(ctx,
			"SELECT relrowsecurity, relforcerowsecurity FROM pg_class WHERE oid = $1::regclass",
			"authz."+name).Scan(&rls, &force); err != nil {
			t.Fatalf("%s rls: %v", name, err)
		}
		return rls, force
	}
	assertTables := func() {
		t.Helper()
		for _, name := range authzTables {
			if !tableExists(name) {
				t.Errorf("authz.%s absent", name)
			}
			rls, force := rlsForced(name)
			if !rls || !force {
				t.Errorf("authz.%s rowsecurity=%v force=%v, want both true", name, rls, force)
			}
		}
	}

	// Up #1 (idempotent; make test-integration already migrated up).
	if err := migrate.Up(ctx, dsn, s); err != nil {
		t.Fatalf("up #1: %v", err)
	}
	assertTables()

	// The request path runs as tenant_app with authz.*-qualified SQL: it needs
	// schema USAGE (the grant 036a §5's build note adds alongside directory's).
	var hasUsage bool
	if err := conn.QueryRow(ctx,
		`SELECT has_schema_privilege('tenant_app', 'authz', 'USAGE')`).Scan(&hasUsage); err != nil {
		t.Fatalf("schema privilege: %v", err)
	}
	if !hasUsage {
		t.Error("tenant_app lacks USAGE on schema authz")
	}
	// The tenant-inclusive composite FK on role_permissions (ADR 002 posture):
	// (tenant_id, role_id) → roles (tenant_id, id), ON DELETE CASCADE.
	var fkCols []string
	rows, err := conn.Query(ctx, `
		SELECT kcu.column_name
		FROM information_schema.table_constraints tc
		JOIN information_schema.key_column_usage kcu
		  ON kcu.constraint_name = tc.constraint_name AND kcu.table_schema = tc.table_schema
		WHERE tc.table_schema = 'authz' AND tc.table_name = 'role_permissions'
		  AND tc.constraint_type = 'FOREIGN KEY' AND kcu.constraint_name = 'role_permissions_role_fk'
		ORDER BY kcu.ordinal_position`)
	if err != nil {
		t.Fatalf("query fk: %v", err)
	}
	for rows.Next() {
		var col string
		if err := rows.Scan(&col); err != nil {
			rows.Close()
			t.Fatalf("scan fk: %v", err)
		}
		fkCols = append(fkCols, col)
	}
	rows.Close()
	if len(fkCols) != 2 || fkCols[0] != "tenant_id" || fkCols[1] != "role_id" {
		t.Fatalf("role_permissions.role_id FK columns = %v, want [tenant_id role_id]", fkCols)
	}

	// Walk down (one migration today; budget grows with the schema).
	for steps := 0; steps < 4; steps++ {
		if !tableExists("permissions") {
			break
		}
		if err := migrate.Down(ctx, dsn, s); err != nil {
			t.Fatalf("down #%d: %v", steps+1, err)
		}
		if !schemaExists() {
			t.Fatalf("authz schema lost after down #%d", steps+1)
		}
	}
	if tableExists("permissions") {
		t.Fatal("could not walk authz schema fully down within budget")
	}
	for _, name := range authzTables[1:] {
		if tableExists(name) {
			t.Fatalf("authz.%s survived full down", name)
		}
	}

	// Up #2 replays cleanly and recreates every table + grant.
	if err := migrate.Up(ctx, dsn, s); err != nil {
		t.Fatalf("up #2 (reproducibility): %v", err)
	}
	assertTables()
	if err := conn.QueryRow(ctx,
		`SELECT has_schema_privilege('tenant_app', 'authz', 'USAGE')`).Scan(&hasUsage); err != nil {
		t.Fatalf("schema privilege after replay: %v", err)
	}
	if !hasUsage {
		t.Error("tenant_app lacks USAGE on schema authz after replay")
	}
}
