//go:build integration

// Integration test — runs against deployments/compose (Postgres 16).
// Proves the M0.4 done-when: migrate up → down → up reproducible per schema.
package migrate_test

import (
	"context"
	"os"
	"testing"

	"github.com/VinodAtwal/Pramanik/cmd/pramanik/internal/migrate"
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
