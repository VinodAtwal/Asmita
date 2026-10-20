//go:build integration

// Integration test — the D016 §8 #6 done-when for the authn schema: migrate
// 000001_authn_op up → down → up replays cleanly on the real Postgres, the OP
// tables carry RLS ENABLE+FORCE, and the signing_keys PK is (tenant_id, kid).
// The authn schema cannot be replayed from inside the authn module (the runner
// is internal), so the replay lives here — mirroring TestDirectoryMigrationUpDownUp.
package migrate_test

import (
	"context"
	"os"
	"testing"

	"github.com/VinodAtwal/Asmita/cmd/asmita/internal/migrate"
	"github.com/jackc/pgx/v5"
)

var opTables = []string{
	"clients", "auth_requests", "auth_codes", "access_tokens",
	"refresh_tokens", "signing_keys", "tenant_token_policy",
}

// sessionTables are created by 000002_authn_sessions (023a §8 #9).
var sessionTables = []string{
	"sessions", "session_devices", "session_clients", "grants", "jwt_denylist",
}

var authnTables = append(append([]string{}, opTables...), sessionTables...)

// accessTokenType is tenant_token_policy.access_token_format's storage type: the
// registry projects a set (`text[]`) since 000002 (023 §5.3, D017 §5.6).
func accessTokenType(t *testing.T, conn *pgx.Conn) string {
	t.Helper()
	var typ string
	if err := conn.QueryRow(context.Background(), `
		SELECT data_type FROM information_schema.columns
		WHERE table_schema='authn' AND table_name='tenant_token_policy'
		  AND column_name='access_token_format'`).Scan(&typ); err != nil {
		t.Fatalf("read access_token_format type: %v", err)
	}
	return typ
}

func TestAuthnMigrationUpDownUp(t *testing.T) {
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Skip("DATABASE_URL not set (start with: make dev)")
	}

	// cwd is cmd/asmita/internal/migrate; the authn migrations live four levels up.
	s := migrate.Schema{
		Name: "authn",
		FS:   os.DirFS("../../../../modules/authn/migrations"),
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
			"SELECT count(*) FROM information_schema.tables WHERE table_schema='authn' AND table_name=$1",
			name).Scan(&n); err != nil {
			t.Fatalf("query table %s: %v", name, err)
		}
		return n == 1
	}
	schemaExists := func() bool {
		var n int
		if err := conn.QueryRow(ctx,
			"SELECT count(*) FROM information_schema.schemata WHERE schema_name='authn'").Scan(&n); err != nil {
			t.Fatalf("query schema: %v", err)
		}
		return n == 1
	}
	rlsForced := func(name string) (bool, bool) {
		var rls, force bool
		if err := conn.QueryRow(ctx,
			"SELECT relrowsecurity, relforcerowsecurity FROM pg_class WHERE oid = $1::regclass",
			"authn."+name).Scan(&rls, &force); err != nil {
			t.Fatalf("%s rls: %v", name, err)
		}
		return rls, force
	}
	assertTables := func() {
		t.Helper()
		for _, name := range authnTables {
			if !tableExists(name) {
				t.Errorf("authn.%s absent", name)
			}
			rls, force := rlsForced(name)
			if !rls || !force {
				t.Errorf("authn.%s rowsecurity=%v force=%v, want both true", name, rls, force)
			}
		}
	}

	// Up #1 (idempotent; make test-integration already migrated up).
	if err := migrate.Up(ctx, dsn, s); err != nil {
		t.Fatalf("up #1: %v", err)
	}
	assertTables()
	if got := accessTokenType(t, conn); got != "ARRAY" {
		t.Errorf("access_token_format type after up = %q, want ARRAY (text[])", got)
	}

	// The signing_keys PK must be (tenant_id, kid) — tenant-scoped key identity.
	var pkCols []string
	rows, err := conn.Query(ctx, `
		SELECT a.attname
		FROM pg_index i
		JOIN pg_attribute a ON a.attrelid = i.indrelid AND a.attnum = ANY(i.indkey)
		WHERE i.indrelid = 'authn.signing_keys'::regclass AND i.indisprimary
		ORDER BY array_position(i.indkey, a.attnum)`)
	if err != nil {
		t.Fatalf("query pk: %v", err)
	}
	for rows.Next() {
		var col string
		if err := rows.Scan(&col); err != nil {
			rows.Close()
			t.Fatalf("scan pk: %v", err)
		}
		pkCols = append(pkCols, col)
	}
	rows.Close()
	if len(pkCols) != 2 || pkCols[0] != "tenant_id" || pkCols[1] != "kid" {
		t.Fatalf("signing_keys PK = %v, want [tenant_id kid]", pkCols)
	}

	// Down reverts ONE step (migrate.Down = Steps(-1)).
	// Down #1 reverts 000002: the session state tables go away, the OP tables
	// stay, and the token-format projection narrows back to scalar `text` — the
	// guarded type change proven in both directions (023a §8 #9).
	if err := migrate.Down(ctx, dsn, s); err != nil {
		t.Fatalf("down #1: %v", err)
	}
	for _, name := range sessionTables {
		if tableExists(name) {
			t.Errorf("authn.%s present after down #1", name)
		}
	}
	for _, name := range opTables {
		if !tableExists(name) {
			t.Errorf("authn.%s absent after down #1", name)
		}
	}
	if got := accessTokenType(t, conn); got != "text" {
		t.Errorf("access_token_format type after down #1 = %q, want scalar text", got)
	}

	// Down #2 drops the OP tables but KEEPS the schema (golang-migrate bookkeeping
	// lives inside it) so the replay stays consistent.
	if err := migrate.Down(ctx, dsn, s); err != nil {
		t.Fatalf("down #2: %v", err)
	}
	for _, name := range authnTables {
		if tableExists(name) {
			t.Errorf("authn.%s present after down #2", name)
		}
	}
	if !schemaExists() {
		t.Fatal("authn schema must be retained after down (schema_migrations lives in it)")
	}
	if !tableExists("schema_migrations") {
		t.Fatal("authn.schema_migrations must survive the down for replay")
	}

	// Up #2 replays cleanly and recreates every table; the guarded type change
	// lands on text[] again (000002 down reverted it to text on the way out).
	if err := migrate.Up(ctx, dsn, s); err != nil {
		t.Fatalf("up #2 (reproducibility): %v", err)
	}
	assertTables()
	if got := accessTokenType(t, conn); got != "ARRAY" {
		t.Errorf("access_token_format type after replay = %q, want ARRAY (text[])", got)
	}
}
