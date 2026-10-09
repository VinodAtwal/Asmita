//go:build integration

package idempotencystore

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/VinodAtwal/Asmita/libs/tenancy"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func newPools(t *testing.T) (owner, tenant *pgxpool.Pool, tenantID string) {
	t.Helper()
	if os.Getenv("DATABASE_URL") == "" && os.Getenv("CI") == "" {
		t.Skip("DATABASE_URL unset; skipping integration test")
	}
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		dsn = "postgres://asmita:asmita@localhost:5432/asmita?sslmode=disable"
	}
	ctx := context.Background()
	owner, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("owner pool: %v", err)
	}
	t.Cleanup(owner.Close)
	tenant, err = tenancy.NewTenantPool(ctx, dsn)
	if err != nil {
		t.Fatalf("tenant pool: %v", err)
	}
	t.Cleanup(tenant.Close)
	tenantID = fmt.Sprintf("stidem-%d", time.Now().UnixNano())
	t.Cleanup(func() {
		_, _ = owner.Exec(context.Background(), `DELETE FROM directory.idempotency_keys WHERE tenant_id = $1`, tenantID)
	})
	return owner, tenant, tenantID
}

func beginAs(t *testing.T, pool *pgxpool.Pool, tenantID string) pgx.Tx {
	t.Helper()
	tx, err := tenancy.Begin(context.Background(), pool, tenancy.Tenant{ID: tenantID, Region: "r1"})
	if err != nil {
		t.Fatalf("tenancy.Begin: %v", err)
	}
	return tx
}

func TestClaimFinishAndReplay(t *testing.T) {
	_, tenant, tid := newPools(t)
	ctx := context.Background()
	s := New()
	const surface, key, hash = "POST /admin/v1/users", "key-1", "hash-1"

	tx := beginAs(t, tenant, tid)
	stored, inserted, err := s.Claim(ctx, tx, tid, "r1", surface, key, hash)
	if err != nil || !inserted {
		t.Fatalf("Claim inserted=%v err=%v", inserted, err)
	}
	_ = stored
	if err := s.Finish(ctx, tx, tid, surface, key, 201, json.RawMessage(`{"id":"u1"}`)); err != nil {
		t.Fatalf("Finish: %v", err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatalf("commit: %v", err)
	}

	tx = beginAs(t, tenant, tid)
	stored, inserted, err = s.Claim(ctx, tx, tid, "r1", surface, key, hash)
	if err != nil {
		t.Fatalf("replay Claim: %v", err)
	}
	if inserted {
		t.Fatal("replay Claim inserted=true, want false")
	}
	if stored.RequestHash != hash || stored.ResponseStatus != 201 || string(stored.ResponseBody) != `{"id":"u1"}` {
		t.Errorf("replay stored=%+v", stored)
	}
	_ = tx.Rollback(ctx)
}
