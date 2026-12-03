//go:build integration

package keystore

import (
	"context"
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/VinodAtwal/Asmita/libs/tenancy"
)

// I2b (035 §4): deterministic proof of the !inserted branch — createKey's
// targetless ON CONFLICT DO NOTHING reports a lost race as inserted=false
// (never a raw 23505), and the re-select path returns the race winner's kid,
// so no caller can ever see a kid that is not in the database. This lives in
// the internal package because createKey is unexported and the existing
// integration file is package keystore_test.
func TestCreateKeyLostRaceIsIdempotent(t *testing.T) {
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" && os.Getenv("CI") == "" {
		t.Skip("DATABASE_URL unset; skipping integration test")
	}
	if dsn == "" {
		dsn = "postgres://asmita:asmita@localhost:5432/asmita?sslmode=disable"
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("pool: %v", err)
	}
	t.Cleanup(pool.Close)

	tenant := tenancy.Tenant{ID: uuid.NewString(), Region: "local"}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(),
			`DELETE FROM authn.signing_keys WHERE tenant_id = $1`, tenant.ID)
	})
	var master MasterKey
	for i := range master {
		master[i] = byte(i + 1)
	}

	first, inserted, err := createKey(ctx, pool, tenant, master, "EdDSA", StateActive, nil, PurposeOIDC)
	if err != nil {
		t.Fatalf("first createKey: %v", err)
	}
	if !inserted {
		t.Fatal("first createKey reported inserted=false")
	}

	second, inserted, err := createKey(ctx, pool, tenant, master, "EdDSA", StateActive, nil, PurposeOIDC)
	if err != nil {
		t.Fatalf("second createKey must be an idempotent no-op, got error: %v", err)
	}
	if inserted {
		t.Fatal("second createKey reported inserted=true, want the conflict branch")
	}
	if second == first {
		t.Fatal("the second call reused the first kid")
	}

	// The re-select path (Generate's loser branch) returns the winner.
	var winner string
	if err := pool.QueryRow(ctx, `
		SELECT kid FROM authn.signing_keys
		WHERE tenant_id = $1 AND state = $2 AND purpose = $3 AND algorithm = $4 LIMIT 1`,
		tenant.ID, StateActive, PurposeOIDC, "EdDSA").Scan(&winner); err != nil {
		t.Fatalf("re-select winner: %v", err)
	}
	if winner != first {
		t.Fatalf("re-select = %q, want the race winner %q", winner, first)
	}
	var count int
	if err := pool.QueryRow(ctx,
		`SELECT count(*) FROM authn.signing_keys WHERE tenant_id = $1 AND state = 'active'`,
		tenant.ID).Scan(&count); err != nil {
		t.Fatalf("count active: %v", err)
	}
	if count != 1 {
		t.Fatalf("active rows = %d, want 1", count)
	}
}
