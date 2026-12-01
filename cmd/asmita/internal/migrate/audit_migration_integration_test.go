//go:build integration

// Integration test — 034b §4 I7: migration 000003_audit_index replays
// up → down → up on the real Postgres, both viewer indexes are present after
// the up (pg_indexes) and gone after the down, and the down touches indexes
// only (audit_log survives). Mirrors authn_migration_integration_test.go —
// no audit-schema replay harness existed before this design (034b §4 I7).
package migrate_test

import (
	"context"
	"os"
	"testing"

	"github.com/VinodAtwal/Asmita/cmd/asmita/internal/migrate"
	"github.com/jackc/pgx/v5"
)

// auditIndexNames are the two indexes 000003 creates (034b §3.6).
var auditIndexNames = []string{"ix_audit_log_tenant_occurred", "ix_audit_log_tenant_corr"}

func TestAuditIndexMigrationReplay(t *testing.T) {
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Skip("DATABASE_URL not set (start with: make dev)")
	}

	// cwd is cmd/asmita/internal/migrate; the audit migrations live four levels up.
	s := migrate.Schema{
		Name: "audit",
		FS:   os.DirFS("../../../../modules/audit/migrations"),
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

	version := func() int {
		t.Helper()
		var v int
		if err := conn.QueryRow(ctx, "SELECT version FROM audit.schema_migrations").Scan(&v); err != nil {
			t.Fatalf("read schema version: %v", err)
		}
		return v
	}
	indexExists := func(name string) bool {
		t.Helper()
		var n int
		if err := conn.QueryRow(ctx,
			"SELECT count(*) FROM pg_indexes WHERE schemaname='audit' AND indexname=$1",
			name).Scan(&n); err != nil {
			t.Fatalf("read index %s: %v", name, err)
		}
		return n == 1
	}
	auditLogExists := func() bool {
		t.Helper()
		var n int
		if err := conn.QueryRow(ctx,
			"SELECT count(*) FROM information_schema.tables WHERE table_schema='audit' AND table_name='audit_log'").
			Scan(&n); err != nil {
			t.Fatalf("read audit_log: %v", err)
		}
		return n == 1
	}
	assertIndexes := func(stage string) {
		t.Helper()
		for _, name := range auditIndexNames {
			if !indexExists(name) {
				t.Errorf("[%s] audit.%s missing", stage, name)
			}
		}
	}

	// Up #1 (idempotent; make test-integration already migrated up).
	if err := migrate.Up(ctx, dsn, s); err != nil {
		t.Fatalf("up #1: %v", err)
	}
	if version() < 3 {
		t.Fatalf("audit schema version = %d, want >= 3 (000003 applied)", version())
	}
	assertIndexes("up")

	// Down steps HEAD only: 3 → 2 drops exactly the two indexes.
	if err := migrate.Down(ctx, dsn, s); err != nil {
		t.Fatalf("down: %v", err)
	}
	if version() != 2 {
		t.Fatalf("version after down = %d, want 2", version())
	}
	for _, name := range auditIndexNames {
		if indexExists(name) {
			t.Errorf("audit.%s survived the 000003 down", name)
		}
	}
	if !auditLogExists() {
		t.Fatal("the 000003 down dropped audit_log (it only creates indexes)")
	}

	// Replay: the idempotent CREATE IF NOT EXISTS restores both indexes.
	if err := migrate.Up(ctx, dsn, s); err != nil {
		t.Fatalf("up (replay): %v", err)
	}
	if version() != 3 {
		t.Fatalf("version after replay = %d, want 3", version())
	}
	assertIndexes("replay")

	// A second up on head is a clean no-op, not an error (rule 8: idempotency
	// must not depend on runner bookkeeping alone).
	if err := migrate.Up(ctx, dsn, s); err != nil {
		t.Fatalf("up #2 (no-op on head): %v", err)
	}
	assertIndexes("head no-op")
}
