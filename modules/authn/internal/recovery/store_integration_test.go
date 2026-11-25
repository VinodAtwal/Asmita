//go:build integration

// 032eb §10 integration proofs for the recovery store: issuance and supersede
// (I1/I2), one-time consumption and replay (I5), the release branch (I7b), the
// purge ticker (I17) and cross-tenant isolation under the provisioned
// NOBYPASSRLS login (I9). They drive Postgres through the same pools the
// composition root wires.
package recovery

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/VinodAtwal/Asmita/libs/tenancy"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/keystore"
)

// recoveryPools mirrors mfaPools: owner (DATABASE_URL), tenant_app (NOBYPASSRLS)
// and system_batch (BYPASSRLS).
func recoveryPools(t *testing.T) (owner, tenantPool, sys *pgxpool.Pool) {
	t.Helper()
	if os.Getenv("DATABASE_URL") == "" && os.Getenv("CI") == "" {
		t.Skip("DATABASE_URL unset; skipping integration test")
	}
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		dsn = "postgres://asmita:asmita@localhost:5432/asmita?sslmode=disable"
	}
	tenantDSN := os.Getenv("TENANT_DATABASE_URL")
	if tenantDSN == "" {
		tenantDSN = dsn
	}
	sysDSN := os.Getenv("SYSTEM_DATABASE_URL")
	if sysDSN == "" {
		sysDSN = dsn
	}
	ctx := context.Background()
	owner, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("owner pool: %v", err)
	}
	tenantPool, err = tenancy.NewTenantPool(ctx, tenantDSN)
	if err != nil {
		owner.Close()
		t.Fatalf("tenant pool: %v", err)
	}
	sys, err = tenancy.NewSystemPool(ctx, sysDSN)
	if err != nil {
		owner.Close()
		tenantPool.Close()
		t.Fatalf("system pool: %v", err)
	}
	t.Cleanup(func() {
		owner.Close()
		tenantPool.Close()
		sys.Close()
	})
	return owner, tenantPool, sys
}

func cleanupRecoveryRows(ctx context.Context, sys *pgxpool.Pool, tenants ...string) {
	if _, err := sys.Exec(ctx, `DELETE FROM authn.recovery_codes WHERE tenant_id = ANY($1)`, tenants); err != nil {
		_ = err // best-effort cleanup
	}
}

func testService(t *testing.T) *Service {
	t.Helper()
	var m keystore.MasterKey
	for i := range m {
		m[i] = byte(i + 1)
	}
	return &Service{master: m}
}

// issue writes one code in its own tenant tx, the way Service.Request does.
func issue(t *testing.T, ctx context.Context, pool *pgxpool.Pool, store *Store, tt tenancy.Tenant, subject, code string, ttl time.Duration) {
	t.Helper()
	tx, err := tenancy.Begin(ctx, pool, tt)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := store.Issue(ctx, tx, tt.ID, tt.Region, subject, purposePasswordReset, testService(t).codeHash(tt, code), ttl); err != nil {
		t.Fatalf("issue: %v", err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatalf("commit: %v", err)
	}
}

// I1: a known address leaves exactly one live row, expiring ~1 h out, whose
// stored value is not the plaintext code.
func TestIssueStoresHashedLiveRow(t *testing.T) {
	_, tenantPool, sys := recoveryPools(t)
	ctx := context.Background()
	tt := tenancy.Tenant{ID: "rec-i1-" + uuid.NewString()[:8], Region: "r1"}
	t.Cleanup(func() { cleanupRecoveryRows(ctx, sys, tt.ID) })
	store := NewStore(tenantPool)

	issue(t, ctx, tenantPool, store, tt, "user-1", "7K2P-9Q4M", codeTTL)

	var hash string
	var expires time.Time
	var used *time.Time
	if err := sys.QueryRow(ctx, `
SELECT code_hash, expires_at, used_at FROM authn.recovery_codes
WHERE tenant_id = $1 AND user_id = 'user-1'`, tt.ID).Scan(&hash, &expires, &used); err != nil {
		t.Fatalf("read row: %v", err)
	}
	if used != nil {
		t.Fatal("a freshly issued code is already used")
	}
	if hash == "7K2P-9Q4M" {
		t.Fatal("code_hash stores the plaintext code")
	}
	if hash != testService(t).codeHash(tt, "7K2P-9Q4M") {
		t.Fatal("stored hash is not the tenant-scoped HMAC")
	}
	if d := time.Until(expires); d < 55*time.Minute || d > 65*time.Minute {
		t.Fatalf("expires in %s, want ≈1h", d)
	}
}

// I2: issuing twice leaves exactly ONE live row and marks the first used.
func TestIssueSupersedes(t *testing.T) {
	_, tenantPool, sys := recoveryPools(t)
	ctx := context.Background()
	tt := tenancy.Tenant{ID: "rec-i2-" + uuid.NewString()[:8], Region: "r1"}
	t.Cleanup(func() { cleanupRecoveryRows(ctx, sys, tt.ID) })
	store := NewStore(tenantPool)

	issue(t, ctx, tenantPool, store, tt, "user-1", "AAAA-1111", codeTTL)
	issue(t, ctx, tenantPool, store, tt, "user-1", "BBBB-2222", codeTTL)

	var live, used int
	if err := sys.QueryRow(ctx, `
SELECT count(*) FILTER (WHERE used_at IS NULL), count(*) FILTER (WHERE used_at IS NOT NULL)
FROM authn.recovery_codes WHERE tenant_id = $1`, tt.ID).Scan(&live, &used); err != nil {
		t.Fatalf("count: %v", err)
	}
	if live != 1 || used != 1 {
		t.Fatalf("live=%d used=%d, want 1/1 (ux_recovery_codes_live)", live, used)
	}
	// The superseded code can no longer be claimed.
	tx, err := tenancy.Begin(ctx, tenantPool, tt)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := store.Consume(ctx, tx, tt.ID, purposePasswordReset, testService(t).codeHash(tt, "AAAA-1111")); !errors.Is(err, ErrCodeInvalid) {
		t.Fatalf("superseded code: err = %v, want ErrCodeInvalid", err)
	}
}

// I5: a consumed code cannot be replayed.
func TestConsumeIsOneTime(t *testing.T) {
	_, tenantPool, sys := recoveryPools(t)
	ctx := context.Background()
	tt := tenancy.Tenant{ID: "rec-i5-" + uuid.NewString()[:8], Region: "r1"}
	t.Cleanup(func() { cleanupRecoveryRows(ctx, sys, tt.ID) })
	store := NewStore(tenantPool)
	svc := testService(t)
	issue(t, ctx, tenantPool, store, tt, "user-1", "7K2P-9Q4M", codeTTL)

	consume := func() (string, error) {
		tx, err := tenancy.Begin(ctx, tenantPool, tt)
		if err != nil {
			t.Fatalf("begin: %v", err)
		}
		defer func() { _ = tx.Rollback(ctx) }()
		subject, err := store.Consume(ctx, tx, tt.ID, purposePasswordReset, svc.codeHash(tt, "7K2P-9Q4M"))
		if err != nil {
			return "", err
		}
		return subject, tx.Commit(ctx)
	}
	subject, err := consume()
	if err != nil || subject != "user-1" {
		t.Fatalf("first consume = (%q, %v), want (user-1, nil)", subject, err)
	}
	if _, err := consume(); !errors.Is(err, ErrCodeInvalid) {
		t.Fatalf("replay: err = %v, want ErrCodeInvalid", err)
	}
}

// I7b: Release un-claims exactly the row it claimed, so the same code works
// again — the failed-password-policy branch.
func TestReleaseRestoresTheSameCode(t *testing.T) {
	_, tenantPool, sys := recoveryPools(t)
	ctx := context.Background()
	tt := tenancy.Tenant{ID: "rec-i7b-" + uuid.NewString()[:8], Region: "r1"}
	t.Cleanup(func() { cleanupRecoveryRows(ctx, sys, tt.ID) })
	store := NewStore(tenantPool)
	svc := testService(t)
	issue(t, ctx, tenantPool, store, tt, "user-1", "7K2P-9Q4M", codeTTL)

	tx, err := tenancy.Begin(ctx, tenantPool, tt)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	if _, err := store.Consume(ctx, tx, tt.ID, purposePasswordReset, svc.codeHash(tt, "7K2P-9Q4M")); err != nil {
		t.Fatalf("consume: %v", err)
	}
	if err := store.Release(ctx, tx, tt.ID, svc.codeHash(tt, "7K2P-9Q4M")); err != nil {
		t.Fatalf("release: %v", err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatalf("commit: %v", err)
	}

	tx2, err := tenancy.Begin(ctx, tenantPool, tt)
	if err != nil {
		t.Fatalf("begin 2: %v", err)
	}
	defer func() { _ = tx2.Rollback(ctx) }()
	if subject, err := store.Consume(ctx, tx2, tt.ID, purposePasswordReset, svc.codeHash(tt, "7K2P-9Q4M")); err != nil || subject != "user-1" {
		t.Fatalf("after release: (%q, %v), want (user-1, nil)", subject, err)
	}
}

// I17: Expire sweeps rows past the horizon and leaves fresh ones alone.
func TestExpireSweepsOnlyOldRows(t *testing.T) {
	_, tenantPool, sys := recoveryPools(t)
	ctx := context.Background()
	tt := tenancy.Tenant{ID: "rec-i17-" + uuid.NewString()[:8], Region: "r1"}
	t.Cleanup(func() { cleanupRecoveryRows(ctx, sys, tt.ID) })
	store := NewStore(tenantPool)

	issue(t, ctx, tenantPool, store, tt, "old-user", "AAAA-1111", codeTTL)
	issue(t, ctx, tenantPool, store, tt, "new-user", "BBBB-2222", codeTTL)
	if _, err := sys.Exec(ctx, `
UPDATE authn.recovery_codes SET created_at = now() - interval '2 days'
WHERE tenant_id = $1 AND user_id = 'old-user'`, tt.ID); err != nil {
		t.Fatalf("age row: %v", err)
	}

	sweeper := NewStore(sys) // system_batch: BYPASSRLS, no tenant context
	n, err := sweeper.Expire(ctx, time.Now().Add(-24*time.Hour))
	if err != nil {
		t.Fatalf("expire: %v", err)
	}
	if n < 1 {
		t.Fatalf("expire removed %d rows, want ≥1", n)
	}
	var remaining int
	if err := sys.QueryRow(ctx, `SELECT count(*) FROM authn.recovery_codes WHERE tenant_id = $1`, tt.ID).Scan(&remaining); err != nil {
		t.Fatalf("count: %v", err)
	}
	if remaining != 1 {
		t.Fatalf("remaining = %d, want 1 (the fresh row)", remaining)
	}
}

// I9: under the tenant_app login (NOBYPASSRLS) another tenant's context sees
// and claims nothing, and the code stays live for its owner.
func TestCrossTenantIsolation(t *testing.T) {
	_, tenantPool, sys := recoveryPools(t)
	ctx := context.Background()
	tA := tenancy.Tenant{ID: "rec-iso-a-" + uuid.NewString()[:8], Region: "r1"}
	tB := tenancy.Tenant{ID: "rec-iso-b-" + uuid.NewString()[:8], Region: "r1"}
	t.Cleanup(func() { cleanupRecoveryRows(ctx, sys, tA.ID, tB.ID) })
	store := NewStore(tenantPool)
	svc := testService(t)

	issue(t, ctx, tenantPool, store, tA, "user-a", "7K2P-9Q4M", codeTTL)

	// B's context cannot consume A's code, even with A's exact hash.
	txB, err := tenancy.Begin(ctx, tenantPool, tB)
	if err != nil {
		t.Fatalf("begin B: %v", err)
	}
	if _, err := store.Consume(ctx, txB, tB.ID, purposePasswordReset, svc.codeHash(tA, "7K2P-9Q4M")); !errors.Is(err, ErrCodeInvalid) {
		_ = txB.Rollback(ctx)
		t.Fatalf("cross-tenant consume: err = %v, want ErrCodeInvalid", err)
	}
	_ = txB.Rollback(ctx)

	// The owner can still claim it — B's attempt changed nothing.
	txA, err := tenancy.Begin(ctx, tenantPool, tA)
	if err != nil {
		t.Fatalf("begin A: %v", err)
	}
	defer func() { _ = txA.Rollback(ctx) }()
	if subject, err := store.Consume(ctx, txA, tA.ID, purposePasswordReset, svc.codeHash(tA, "7K2P-9Q4M")); err != nil || subject != "user-a" {
		t.Fatalf("owner consume after cross-tenant attempt: (%q, %v)", subject, err)
	}
}

// I12b (032ec §9.2): a code is bound to its purpose. A password-reset code can
// never authorise an identifier change — the wrong-purpose consume matches no
// row, so it neither succeeds nor burns the code.
func TestConsumeIsPurposeScoped(t *testing.T) {
	_, tenantPool, sys := recoveryPools(t)
	ctx := context.Background()
	tt := tenancy.Tenant{ID: "rec-purpose-" + uuid.NewString()[:8], Region: "r1"}
	t.Cleanup(func() { cleanupRecoveryRows(ctx, sys, tt.ID) })
	store := NewStore(tenantPool)
	svc := testService(t)

	issue(t, ctx, tenantPool, store, tt, "user-1", "7K2P-9Q4M", codeTTL)

	tx, err := tenancy.Begin(ctx, tenantPool, tt)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	if _, err := store.Consume(ctx, tx, tt.ID, purposeIdentifierChange, svc.codeHash(tt, "7K2P-9Q4M")); !errors.Is(err, ErrCodeInvalid) {
		_ = tx.Rollback(ctx)
		t.Fatalf("cross-purpose consume: err = %v, want ErrCodeInvalid", err)
	}
	_ = tx.Rollback(ctx)

	// The row is untouched: the real purpose still claims it.
	tx2, err := tenancy.Begin(ctx, tenantPool, tt)
	if err != nil {
		t.Fatalf("begin 2: %v", err)
	}
	defer func() { _ = tx2.Rollback(ctx) }()
	if subject, err := store.Consume(ctx, tx2, tt.ID, purposePasswordReset, svc.codeHash(tt, "7K2P-9Q4M")); err != nil || subject != "user-1" {
		t.Fatalf("owner consume after cross-purpose attempt: (%q, %v)", subject, err)
	}
}
