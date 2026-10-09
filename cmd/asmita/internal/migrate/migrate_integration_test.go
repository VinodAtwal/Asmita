//go:build integration

// Integration test — runs against deployments/compose (Postgres 16).
// Proves the M0.4 done-when: migrate up → down → up reproducible per schema.
package migrate_test

import (
	"context"
	"os"
	"testing"

	"github.com/VinodAtwal/Asmita/cmd/asmita/internal/migrate"
	"github.com/jackc/pgx/v5"
)

const probeSchema = "m0_4_probe"

func TestMigrateUpDownUp(t *testing.T) {
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Skip("DATABASE_URL not set (start with: make dev)")
	}

	s := migrate.Schema{Name: probeSchema, FS: os.DirFS("testdata/probe"), Dir: "."}

	ctx := context.Background()
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(func() {
		_, _ = conn.Exec(ctx, "DROP SCHEMA IF EXISTS "+probeSchema+" CASCADE")
		_ = conn.Close(ctx)
	})
	if _, err := conn.Exec(ctx, "DROP SCHEMA IF EXISTS "+probeSchema+" CASCADE"); err != nil {
		t.Fatalf("clean start: %v", err)
	}

	tableExists := func() bool {
		var n int
		err := conn.QueryRow(ctx,
			"SELECT count(*) FROM information_schema.tables WHERE table_schema=$1 AND table_name='probe_items'",
			probeSchema).Scan(&n)
		if err != nil {
			t.Fatalf("query: %v", err)
		}
		return n == 1
	}

	if err := migrate.Up(ctx, dsn, s); err != nil {
		t.Fatalf("up #1: %v", err)
	}
	if !tableExists() {
		t.Fatal("table absent after first up")
	}

	if err := migrate.Down(ctx, dsn, s); err != nil {
		t.Fatalf("down: %v", err)
	}
	if tableExists() {
		t.Fatal("table still present after down")
	}

	if err := migrate.Up(ctx, dsn, s); err != nil {
		t.Fatalf("up #2 (reproducibility): %v", err)
	}
	if !tableExists() {
		t.Fatal("table absent after second up")
	}
}

// TestDirectoryMigrationUpDownUp is the M1.2 done-when proof (009 §7.2#15,
// round-2 F3): the REAL directory migrations replay up -> down -> up inside
// make test-integration. mirror of TestMigrateUpDownUp against
// modules/directory/migrations (the directory module cannot import this
// internal package, so the replay runs here).
func TestDirectoryMigrationUpDownUp(t *testing.T) {
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Skip("DATABASE_URL not set (start with: make dev)")
	}

	// Run from make test-integration the cwd is cmd/asmita/internal/migrate;
	// the real migrations live four levels up (repo root).
	s := migrate.Schema{
		Name: "directory",
		FS:   os.DirFS("../../../../modules/directory/migrations"),
		Dir:  ".",
	}

	ctx := context.Background()
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer func() { _ = conn.Close(ctx) }()

	// The schema and 000001–000003 are prerequisites (make test-integration
	// migrated up first). Down reverts ONE step: 000004 (credentials +
	// identifiers + the two tenants policy columns). 000001–000003 (and their
	// rows) stay in place — asserted — then Up replays 000004. Leave the
	// cluster UP at the end so sibling tests see the populated schema.
	tableExists := func(name string) bool {
		var n int
		err := conn.QueryRow(ctx,
			"SELECT count(*) FROM information_schema.tables WHERE table_schema='directory' AND table_name=$1",
			name).Scan(&n)
		if err != nil {
			t.Fatalf("query: %v", err)
		}
		return n == 1
	}
	columnExists := func(table, column string) bool {
		var n int
		err := conn.QueryRow(ctx,
			"SELECT count(*) FROM information_schema.columns WHERE table_schema='directory' AND table_name=$1 AND column_name=$2",
			table, column).Scan(&n)
		if err != nil {
			t.Fatalf("query: %v", err)
		}
		return n == 1
	}
	dataTables := func() bool {
		for _, name := range []string{"users", "groups", "memberships"} {
			if !tableExists(name) {
				return false
			}
		}
		return true
	}
	schemaTables := func() bool {
		return tableExists("schema_versions") && tableExists("schema_config")
	}
	credTables := func() bool {
		return tableExists("credentials") && tableExists("identifiers")
	}
	policyColumns := func() bool {
		return columnExists("tenants", "password_policy") && columnExists("tenants", "login_policy")
	}

	if err := migrate.Down(ctx, dsn, s); err != nil {
		t.Fatalf("down #1: %v", err)
	}
	if credTables() {
		t.Fatal("credentials/identifiers still present after down (000004)")
	}
	if policyColumns() {
		t.Fatal("password_policy/login_policy still present after down (000004)")
	}
	if !schemaTables() {
		t.Fatal("000004 down must NOT revert 000003: attribute-schema tables gone")
	}
	if !dataTables() {
		t.Fatal("000004 down must NOT revert 000001/000002: data tables gone")
	}

	if err := migrate.Up(ctx, dsn, s); err != nil {
		t.Fatalf("up: %v", err)
	}
	if !dataTables() || !schemaTables() || !credTables() || !policyColumns() {
		t.Fatal("objects absent after re-up (000001..000004)")
	}
}
