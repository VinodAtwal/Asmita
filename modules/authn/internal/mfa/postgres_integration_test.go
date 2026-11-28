//go:build integration

// 032d §6 integration proofs that need the store and the keystore together:
// cross-tenant isolation (I4), the RLS-bypass attempt under the provisioned
// login (I5), and sealing at rest with the real master key (I10). They drive
// Postgres through the same pools the composition root wires.
package mfa

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/VinodAtwal/Asmita/libs/tenancy"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/keystore"
)

// mfaPools hands out the three pools these proofs run on: the owner
// (DATABASE_URL — superuser, for cross-tenant seeding/assertions), the tenant
// pool (pinned to tenant_app — NOBYPASSRLS) and the system pool (system_batch
// — BYPASSRLS). Mirrors opstorage's opTestEnv.
func mfaPools(t *testing.T) (owner, tenantPool, sys *pgxpool.Pool) {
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

// cleanupMFARows removes every row these proofs seed, so the suite re-runs
// cleanly (system_batch holds DML on both MFA tables — 000004 grants).
func cleanupMFARows(ctx context.Context, sys *pgxpool.Pool, ids ...string) {
	for _, q := range []string{
		`DELETE FROM authn.backup_codes WHERE tenant_id = ANY($1)`,
		`DELETE FROM authn.totp_secrets WHERE tenant_id = ANY($1)`,
	} {
		if _, err := sys.Exec(ctx, q, ids); err != nil {
			_ = err // best-effort cleanup
		}
	}
}

// I4 (032d §6): cross-tenant isolation through the real store — a secret and
// codes saved and verified under tenant A read back for A (the control) but
// are ErrNotFound / 0 rows for tenant B on both seams.
func TestCrossTenantIsolation(t *testing.T) {
	_, tenantPool, sys := mfaPools(t)
	ctx := context.Background()
	tA := tenancy.Tenant{ID: "mfa-iso-a-" + uuid.NewString()[:8], Region: "r1"}
	tB := tenancy.Tenant{ID: "mfa-iso-b-" + uuid.NewString()[:8], Region: "r1"}
	t.Cleanup(func() { cleanupMFARows(ctx, sys, tA.ID, tB.ID) })

	store := NewPostgresStore(tenantPool, nil, nil, nil)

	sealed, err := keystore.Seal(testMaster(), []byte("JBSWY3DPEHPK3PXP"))
	if err != nil {
		t.Fatalf("Seal: %v", err)
	}
	if err := store.SaveTOTP(ctx, tA, "subject-1", sealed); err != nil {
		t.Fatalf("SaveTOTP: %v", err)
	}
	if err := store.MarkTOTPVerified(ctx, tA, "subject-1"); err != nil {
		t.Fatalf("MarkTOTPVerified: %v", err)
	}
	if err := store.SaveBackupCodes(ctx, tA, "subject-1", []string{
		"$argon2id$v=19$m=1024,t=1,p=1$c2FsdHNhbHQ$aGFzaGhhc2E",
		"$argon2id$v=19$m=1024,t=1,p=1$c2FsdHNhbHQ$aGFzaGhhc2I",
	}); err != nil {
		t.Fatalf("SaveBackupCodes: %v", err)
	}

	// Control: tenant A reads its own verified secret back — the writes are
	// real, so the cross-tenant denials below prove RLS, not a bad fixture.
	got, verified, err := store.GetTOTPSecret(ctx, tA, "subject-1")
	if err != nil || !verified || got != sealed {
		t.Fatalf("tenant A read = (%q, %v, %v), want (sealed, true, nil)", got, verified, err)
	}

	// Cross-tenant: both seams deny.
	if _, _, err := store.GetTOTPSecret(ctx, tB, "subject-1"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-tenant GetTOTPSecret err = %v, want ErrNotFound", err)
	}
	hashes, err := store.GetUnusedBackupCodeHashes(ctx, tB, "subject-1")
	if err != nil {
		t.Fatalf("cross-tenant GetUnusedBackupCodeHashes: %v", err)
	}
	if len(hashes) != 0 {
		t.Fatalf("cross-tenant backup hashes = %d, want 0", len(hashes))
	}
}

// I5 (032d §6): the M1.1 bypass pattern applied to the new tables — the
// tenant login session cannot read tenant A's rows by rewriting
// app.tenant_id mid-session (FORCE RLS + NOBYPASSRLS) and cannot assume the
// BYPASSRLS system_batch role. Skipped when the DSN login is a superuser
// (local DATABASE_URL fallback), where the denial would not be real.
func TestRLSBypassOnMFATables(t *testing.T) {
	_, tenantPool, sys := mfaPools(t)
	ctx := context.Background()

	var login string
	if err := tenantPool.QueryRow(ctx, "SELECT session_user").Scan(&login); err != nil {
		t.Fatalf("session_user: %v", err)
	}
	var super bool
	if err := tenantPool.QueryRow(ctx,
		`SELECT rolsuper FROM pg_roles WHERE rolname = $1`, login).Scan(&super); err != nil {
		t.Fatalf("rolsuper(%s): %v", login, err)
	}
	if super {
		t.Skip("TENANT_DATABASE_URL login is a superuser; bypass proofs need make test-integration (tenant_login)")
	}

	tA := "mfa-bypass-a-" + uuid.NewString()[:8]
	tB := "mfa-bypass-b-" + uuid.NewString()[:8]
	t.Cleanup(func() { cleanupMFARows(ctx, sys, tA, tB) })
	if _, err := sys.Exec(ctx, `
		INSERT INTO authn.totp_secrets (tenant_id, region, user_id, secret_encrypted, updated_at)
		VALUES ($1, 'r1', 'subject-1', 'sealed-blob', now())`, tA); err != nil {
		t.Fatalf("seed tenant A row: %v", err)
	}

	conn, err := tenantPool.Acquire(ctx)
	if err != nil {
		t.Fatalf("acquire: %v", err)
	}
	defer conn.Release()

	// Control: the correct GUC sees exactly one row (without this the
	// cross-tenant zero below could be a broken fixture).
	if _, err := conn.Exec(ctx, "SELECT set_config('app.tenant_id', $1, false)", tA); err != nil {
		t.Fatalf("set tenant A: %v", err)
	}
	var n int
	if err := conn.QueryRow(ctx, `SELECT count(*) FROM authn.totp_secrets`).Scan(&n); err != nil {
		t.Fatalf("count as A: %v", err)
	}
	if n != 1 {
		t.Fatalf("tenant A saw %d rows, want 1", n)
	}

	// Bypass attempt: rewrite the GUC mid-session → tenant B's view is empty.
	if _, err := conn.Exec(ctx, "SELECT set_config('app.tenant_id', $1, false)", tB); err != nil {
		t.Fatalf("misused SET: %v", err)
	}
	if err := conn.QueryRow(ctx, `SELECT count(*) FROM authn.totp_secrets`).Scan(&n); err != nil {
		t.Fatalf("count as B: %v", err)
	}
	if n != 0 {
		t.Fatalf("cross-tenant session saw %d totp_secrets rows, want 0 (FORCE RLS)", n)
	}
	if err := conn.QueryRow(ctx, `SELECT count(*) FROM authn.backup_codes`).Scan(&n); err != nil {
		t.Fatalf("count backup_codes as B: %v", err)
	}
	if n != 0 {
		t.Fatalf("cross-tenant session saw %d backup_codes rows, want 0 (FORCE RLS)", n)
	}

	// The BYPASSRLS role stays unreachable — restore the pool's pinned role
	// unconditionally first so a surprising success cannot poison the pool.
	_, roleErr := conn.Exec(ctx, "SET ROLE system_batch")
	_, _ = conn.Exec(ctx, "SET ROLE tenant_app")
	if roleErr == nil {
		t.Fatal("SET ROLE system_batch succeeded, want SQLSTATE 42501")
	}
	var pgErr *pgconn.PgError
	if !errors.As(roleErr, &pgErr) || pgErr.Code != "42501" {
		t.Fatalf("SET ROLE system_batch err = %v, want SQLSTATE 42501", roleErr)
	}
}

// I10 (032d §6): sealing at rest over the real store — BeginEnrolment seals
// the TOTP secret with the master key (raw ciphertext ≠ plaintext; only
// keystore.Open(master, …) recovers it, a wrong master fails) and issued
// backup codes persist as argon2 PHC hashes, never the digits.
func TestSealingAtRest(t *testing.T) {
	owner, tenantPool, sys := mfaPools(t)
	ctx := context.Background()
	tnt := tenancy.Tenant{ID: "mfa-seal-" + uuid.NewString()[:8], Region: "r1"}
	t.Cleanup(func() { cleanupMFARows(ctx, sys, tnt.ID) })

	master := testMaster()
	svc := NewService(NewPostgresStore(tenantPool, nil, nil, nil), tenantPool, master,
		seedArgon2id(t), nil, nil, nil)

	_, manual, err := svc.BeginEnrolment(effectiveCtx(nil), tnt, "subject-1", "seal@example.test")
	if err != nil {
		t.Fatalf("BeginEnrolment: %v", err)
	}
	codes, err := svc.IssueBackupCodes(effectiveCtx(nil), tnt, "subject-1")
	if err != nil {
		t.Fatalf("IssueBackupCodes: %v", err)
	}
	if len(codes) == 0 {
		t.Fatal("no backup codes issued")
	}

	// Raw at-rest read: the ciphertext is not the plaintext secret.
	var sealed string
	if err := owner.QueryRow(ctx,
		`SELECT secret_encrypted FROM authn.totp_secrets WHERE tenant_id = $1 AND user_id = $2`,
		tnt.ID, "subject-1").Scan(&sealed); err != nil {
		t.Fatalf("read secret_encrypted: %v", err)
	}
	plain := strings.ReplaceAll(manual, " ", "")
	if sealed == plain || strings.Contains(sealed, plain) {
		t.Fatalf("secret_encrypted %q leaks the plaintext secret", sealed)
	}
	got, err := keystore.Open(master, sealed)
	if err != nil {
		t.Fatalf("Open(master): %v", err)
	}
	if string(got) != plain {
		t.Fatalf("Open(master) = %q, want %q", got, plain)
	}
	wrong := master
	wrong[0] ^= 0xff
	if _, err := keystore.Open(wrong, sealed); err == nil {
		t.Fatal("Open(wrong master) succeeded, want an error")
	}

	// The backup hash carries the argon2 PHC prefix — never the digits.
	var hash string
	if err := owner.QueryRow(ctx,
		`SELECT code_hash FROM authn.backup_codes WHERE tenant_id = $1 AND user_id = $2`,
		tnt.ID, "subject-1").Scan(&hash); err != nil {
		t.Fatalf("read code_hash: %v", err)
	}
	if !strings.HasPrefix(hash, "$argon2") {
		t.Errorf("code_hash = %q, want an $argon2 PHC prefix", hash)
	}
	if strings.Contains(hash, codes[0]) {
		t.Errorf("code_hash %q contains the plaintext code", hash)
	}
}
