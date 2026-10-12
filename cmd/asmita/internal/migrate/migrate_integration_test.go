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

	// The schema and 000001–000005 are prerequisites (make test-integration
	// migrated up first, through 000006). Each Down reverts ONE step: the first
	// drops 000006 (directory.outbox), the second drops 000005
	// (directory.idempotency_keys). Earlier migrations (and their rows) stay in
	// place — asserted — then Up replays both. Leave the schema UP at the end
	// so sibling tests see the populated schema.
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
	indexCount := func(name string) int {
		var n int
		err := conn.QueryRow(ctx,
			"SELECT count(*) FROM pg_indexes WHERE schemaname='directory' AND indexname=$1", name).Scan(&n)
		if err != nil {
			t.Fatalf("query index: %v", err)
		}
		return n
	}

	// down #1 reverts 000006 (directory.outbox) only.
	if err := migrate.Down(ctx, dsn, s); err != nil {
		t.Fatalf("down #1: %v", err)
	}
	if tableExists("outbox") {
		t.Fatal("000006 down must drop directory.outbox")
	}
	if !credTables() {
		t.Fatal("000006 down must NOT revert 000004: credentials/identifiers gone")
	}
	if !tableExists("idempotency_keys") {
		t.Fatal("000006 down must NOT revert 000005: idempotency_keys gone")
	}
	if !schemaTables() || !dataTables() {
		t.Fatal("000006 down must NOT revert 000001..000003")
	}

	// Down #2 reverts one more step: 000005 (idempotency_keys).
	if err := migrate.Down(ctx, dsn, s); err != nil {
		t.Fatalf("down #2: %v", err)
	}
	if tableExists("idempotency_keys") {
		t.Fatal("000005 down must drop directory.idempotency_keys")
	}
	if !credTables() {
		t.Fatal("000005 down must NOT revert 000004: credentials/identifiers gone")
	}

	// Up replays 000005 + 000006; rule-8 idempotency: objects exist exactly once.
	if err := migrate.Up(ctx, dsn, s); err != nil {
		t.Fatalf("up: %v", err)
	}
	if !dataTables() || !schemaTables() || !credTables() || !policyColumns() {
		t.Fatal("objects absent after re-up (000001..000004)")
	}
	if !tableExists("idempotency_keys") {
		t.Fatal("idempotency_keys absent after re-up (000005)")
	}
	if !tableExists("outbox") {
		t.Fatal("directory.outbox absent after re-up (000006)")
	}
	if n := indexCount("directory_outbox_pending_idx"); n != 1 {
		t.Fatalf("directory_outbox_pending_idx count=%d, want 1", n)
	}
	var policies int
	if err := conn.QueryRow(ctx,
		"SELECT count(*) FROM pg_policies WHERE schemaname='directory' AND tablename='outbox' AND policyname='outbox_tenant'").Scan(&policies); err != nil {
		t.Fatalf("query policy: %v", err)
	}
	if policies != 1 {
		t.Fatalf("outbox_tenant policy count=%d, want 1", policies)
	}
}
