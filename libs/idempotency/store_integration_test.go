//go:build integration

package idempotency

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/VinodAtwal/Asmita/libs/tenancy"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// The store is schema-agnostic (036a D-idem), so this test owns a probe schema
// instead of borrowing directory's table: CREATE ... IF NOT EXISTS + the
// production RLS posture (tenant_app bound by SET ROLE in the tenant pool),
// granted to both login roles. Requires `make migrate` to have run once (the
// tenant_app/system_batch roles come from the directory migrations).

const (
	probeSchema = "idempotency_probe"
	probeTable  = probeSchema + ".keys"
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

	mustExec := func(sql string) {
		t.Helper()
		if _, err := owner.Exec(ctx, sql); err != nil {
			t.Fatalf("probe schema setup: %v", err)
		}
	}
	mustExec("CREATE SCHEMA IF NOT EXISTS " + probeSchema)
	mustExec(`CREATE TABLE IF NOT EXISTS ` + probeTable + ` (
		tenant_id     text        NOT NULL,
		region        text        NOT NULL,
		surface       text        NOT NULL,
		key           text        NOT NULL,
		request_hash  text        NOT NULL,
		response_status  integer,
		response_body bytea,
		created_at    timestamptz NOT NULL DEFAULT now(),
		updated_at    timestamptz NOT NULL DEFAULT now(),
		CONSTRAINT keys_pkey PRIMARY KEY (tenant_id, surface, key)
	)`)
	mustExec(`ALTER TABLE ` + probeTable + ` ENABLE ROW LEVEL SECURITY`)
	mustExec(`ALTER TABLE ` + probeTable + ` FORCE ROW LEVEL SECURITY`)
	mustExec(`DROP POLICY IF EXISTS keys_tenant ON ` + probeTable)
	mustExec(`CREATE POLICY keys_tenant ON ` + probeTable +
		` USING (tenant_id = current_setting('app.tenant_id', true))
		WITH CHECK (tenant_id = current_setting('app.tenant_id', true))`)
	mustExec("GRANT USAGE ON SCHEMA " + probeSchema + " TO tenant_app, system_batch")
	mustExec(`GRANT SELECT, INSERT, UPDATE, DELETE ON ` + probeTable + ` TO tenant_app`)
	mustExec(`GRANT ALL ON ` + probeTable + ` TO system_batch`)

	tenantID = fmt.Sprintf("stidem-%d", time.Now().UnixNano())
	t.Cleanup(func() {
		_, _ = owner.Exec(context.Background(), `DELETE FROM `+probeTable+` WHERE tenant_id = $1`, tenantID)
	})
	return owner, tenant, tenantID
}

func beginAs(t *testing.T, pool *pgxpool.Pool, tenantID string) pgx.Tx {
	t.Helper()
	ctx := context.Background()
	tx, err := tenancy.Begin(ctx, pool, tenancy.Tenant{ID: tenantID, Region: "r1"})
	if err != nil {
		t.Fatalf("tenancy.Begin: %v", err)
	}
	// Registered so a Fatalf mid-test cannot leave the tx (and its pool
	// connection) open — pool.Close in newPools' cleanup would then hang.
	t.Cleanup(func() { _ = tx.Rollback(ctx) })
	return tx
}

func TestClaimFinishAndReplay(t *testing.T) {
	_, tenant, tid := newPools(t)
	ctx := context.Background()
	s, err := New(probeTable)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	const surface, key, hash = "POST /admin/v1/roles", "key-1", "hash-1"

	tx := beginAs(t, tenant, tid)
	replay, claimed, err := s.Claim(ctx, tx, tid, "r1", surface, key, hash)
	if err != nil || !claimed || replay != nil {
		t.Fatalf("Claim fresh: replay=%v claimed=%v err=%v", replay, claimed, err)
	}
	if err := s.Finish(ctx, tx, tid, surface, key, 201, json.RawMessage(`{"id":"u1"}`)); err != nil {
		t.Fatalf("Finish: %v", err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatalf("commit: %v", err)
	}

	// Same values ⇒ Replay carries the stored status and byte-identical body.
	tx = beginAs(t, tenant, tid)
	replay, claimed, err = s.Claim(ctx, tx, tid, "r1", surface, key, hash)
	if err != nil || claimed {
		t.Fatalf("Claim replay: claimed=%v err=%v", claimed, err)
	}
	if replay == nil || replay.Status != 201 || string(replay.Body) != `{"id":"u1"}` {
		t.Fatalf("replay = %+v, want status 201 body {\"id\":\"u1\"}", replay)
	}
	_ = tx.Rollback(ctx)

	// Different hash for the same key ⇒ ErrKeyReuse.
	tx = beginAs(t, tenant, tid)
	_, _, err = s.Claim(ctx, tx, tid, "r1", surface, key, "hash-2")
	if !errors.Is(err, ErrKeyReuse) {
		t.Fatalf("Claim different hash: err = %v, want ErrKeyReuse", err)
	}
	_ = tx.Rollback(ctx)

	// A rolled-back claim leaves no row: a fresh claim succeeds afterwards.
	tx = beginAs(t, tenant, tid)
	_, claimed, err = s.Claim(ctx, tx, tid, "r1", surface, "key-rollback", hash)
	if err != nil || !claimed {
		t.Fatalf("Claim before rollback: claimed=%v err=%v", claimed, err)
	}
	_ = tx.Rollback(ctx)
	tx = beginAs(t, tenant, tid)
	_, claimed, err = s.Claim(ctx, tx, tid, "r1", surface, "key-rollback", hash)
	if err != nil || !claimed {
		t.Fatalf("Claim after rollback: claimed=%v err=%v (row leaked)", claimed, err)
	}
	_ = tx.Rollback(ctx)
}
