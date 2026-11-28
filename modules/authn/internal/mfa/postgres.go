package mfa

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/VinodAtwal/Asmita/libs/tenancy"
	auditcontract "github.com/VinodAtwal/Asmita/modules/audit/contract"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/outbox"
)

// PostgresStore implements Store over the authn schema. Every method opens its
// own tenancy tx (tenancy.Begin — SET LOCAL app.tenant_id/region, FORCE RLS);
// mutations write their in-tx audit row in the same tx (rule 3).
type PostgresStore struct {
	pool   *pgxpool.Pool
	audit  auditcontract.AuditRecorder
	outbox EventAppender
	log    *slog.Logger
}

func NewPostgresStore(pool *pgxpool.Pool, audit auditcontract.AuditRecorder, log *slog.Logger, outbox EventAppender) *PostgresStore {
	if log == nil {
		log = slog.Default()
	}
	return &PostgresStore{pool: pool, audit: audit, outbox: outbox, log: log}
}

// GetTOTPSecret reads the sealed secret + verified flag (032d §5.5).
func (s *PostgresStore) GetTOTPSecret(ctx context.Context, t tenancy.Tenant, userID string) (string, bool, error) {
	tx, err := tenancy.Begin(ctx, s.pool, t)
	if err != nil {
		return "", false, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var sealed string
	var verified bool
	err = tx.QueryRow(ctx, `
		SELECT secret_encrypted, (verified_at IS NOT NULL) FROM authn.totp_secrets
		WHERE tenant_id = $1 AND user_id = $2`, t.ID, userID).Scan(&sealed, &verified)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", false, ErrNotFound
	}
	if err != nil {
		return "", false, err
	}
	if err := tx.Commit(ctx); err != nil {
		return "", false, err
	}
	return sealed, verified, nil
}

// SaveTOTP inserts the pending secret; an existing row is untouched
// (ON CONFLICT DO NOTHING — refresh must not rotate the QR).
func (s *PostgresStore) SaveTOTP(ctx context.Context, t tenancy.Tenant, userID, sealed string) error {
	tx, err := tenancy.Begin(ctx, s.pool, t)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if _, err := tx.Exec(ctx, `
		INSERT INTO authn.totp_secrets (tenant_id, region, user_id, secret_encrypted, updated_at)
		VALUES ($1, $2, $3, $4, now())
		ON CONFLICT (tenant_id, user_id) DO NOTHING`,
		t.ID, t.Region, userID, sealed); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// MarkTOTPVerified sets verified_at and appends the in-tx enrolled audit
// (032d §5.6) — one tx, so the audit can never claim an enrolment the row did
// not record.
func (s *PostgresStore) MarkTOTPVerified(ctx context.Context, t tenancy.Tenant, userID string) error {
	tx, err := tenancy.Begin(ctx, s.pool, t)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	tag, err := tx.Exec(ctx, `
		UPDATE authn.totp_secrets SET verified_at = now(), updated_at = now()
		WHERE tenant_id = $1 AND user_id = $2`, t.ID, userID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	if err := s.recordPayload(ctx, tx, t, userID, "authn.mfa.enrolled",
		outbox.SubjectMFAEnrolled, map[string]any{"method": "totp"}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// SaveBackupCodes replaces the subject's set (DELETE + batch INSERT, one tx)
// with the issued audit.
func (s *PostgresStore) SaveBackupCodes(ctx context.Context, t tenancy.Tenant, userID string, hashes []string) error {
	tx, err := tenancy.Begin(ctx, s.pool, t)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if _, err := tx.Exec(ctx, `
		DELETE FROM authn.backup_codes WHERE tenant_id = $1 AND user_id = $2`,
		t.ID, userID); err != nil {
		return err
	}
	for _, h := range hashes {
		if _, err := tx.Exec(ctx, `
			INSERT INTO authn.backup_codes (tenant_id, region, user_id, code_hash)
			VALUES ($1, $2, $3, $4)`, t.ID, t.Region, userID, h); err != nil {
			return err
		}
	}
	if err := s.recordPayload(ctx, tx, t, userID, "authn.mfa.backup_codes_issued",
		"", map[string]any{"count": len(hashes)}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// GetUnusedBackupCodeHashes lists active hashes (used_at IS NULL).
func (s *PostgresStore) GetUnusedBackupCodeHashes(ctx context.Context, t tenancy.Tenant, userID string) ([]string, error) {
	tx, err := tenancy.Begin(ctx, s.pool, t)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	rows, err := tx.Query(ctx, `
		SELECT code_hash FROM authn.backup_codes
		WHERE tenant_id = $1 AND user_id = $2 AND used_at IS NULL`, t.ID, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var h string
		if err := rows.Scan(&h); err != nil {
			return nil, err
		}
		out = append(out, h)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return out, nil
}

// UseBackupCode marks one code used atomically; 0 rows ⇒ ErrCodeUsed (the
// concurrent double-spend rolls the tx — and its audit — back). Its tx
// carries the verified {"method":"backup"} audit row (032d §5.7).
func (s *PostgresStore) UseBackupCode(ctx context.Context, t tenancy.Tenant, userID, hash string) error {
	tx, err := tenancy.Begin(ctx, s.pool, t)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	tag, err := tx.Exec(ctx, `
		UPDATE authn.backup_codes SET used_at = now()
		WHERE tenant_id = $1 AND user_id = $2 AND code_hash = $3 AND used_at IS NULL`,
		t.ID, userID, hash)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrCodeUsed
	}
	if err := s.recordPayload(ctx, tx, t, userID, "authn.mfa.verified",
		outbox.SubjectMFAVerified, map[string]any{"method": "backup"}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// recordPayload appends an in-tx, metadata-only audit row through the shared
// helper (service.go); a nil recorder is a no-op (tests). eventSubject != ""
// pairs the outbox fact row on the same tx/event_id (034a §3.5 E9).
func (s *PostgresStore) recordPayload(ctx context.Context, tx pgx.Tx, t tenancy.Tenant, subject, action, eventSubject string, payload map[string]any) error {
	if s.audit == nil {
		return nil
	}
	return recordAuditPayload(ctx, s.audit, s.outbox, tx, t, subject, action, eventSubject, payload)
}

// GetTOTPStatus reads verified_at; no row ⇒ (TOTPStatus{}, nil) — off (the
// pending-but-unverified row also reads as off; ?setup=on reuses it via
// BeginEnrolment's ON CONFLICT DO NOTHING) (033 §5.10).
func (s *PostgresStore) GetTOTPStatus(ctx context.Context, t tenancy.Tenant, userID string) (TOTPStatus, error) {
	tx, err := tenancy.Begin(ctx, s.pool, t)
	if err != nil {
		return TOTPStatus{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var verifiedAt *time.Time
	err = tx.QueryRow(ctx, `
		SELECT verified_at FROM authn.totp_secrets
		WHERE tenant_id = $1 AND user_id = $2`, t.ID, userID).Scan(&verifiedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return TOTPStatus{}, nil
	}
	if err != nil {
		return TOTPStatus{}, err
	}
	return TOTPStatus{Enabled: verifiedAt != nil, VerifiedAt: verifiedAt}, nil
}

// DeleteTOTP removes the row with the authn.mfa.removed audit in ONE tx;
// absent row ⇒ nil and NO audit (only a real transition is audited) (033 §5.10).
func (s *PostgresStore) DeleteTOTP(ctx context.Context, t tenancy.Tenant, userID string) error {
	tx, err := tenancy.Begin(ctx, s.pool, t)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	tag, err := tx.Exec(ctx, `
		DELETE FROM authn.totp_secrets
		WHERE tenant_id = $1 AND user_id = $2`, t.ID, userID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return tx.Commit(ctx)
	}
	if err := s.recordPayload(ctx, tx, t, userID, "authn.mfa.removed",
		outbox.SubjectMFARemoved, map[string]any{"method": "totp"}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// BackupCodesSaved reports whether an active set exists and every active row
// is acknowledged (033 §5.9/B7). No audit (read).
func (s *PostgresStore) BackupCodesSaved(ctx context.Context, t tenancy.Tenant, userID string) (bool, error) {
	tx, err := tenancy.Begin(ctx, s.pool, t)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var saved bool
	if err := tx.QueryRow(ctx, `
		SELECT count(*) > 0 AND count(*) = count(acknowledged_at)
		FROM authn.backup_codes
		WHERE tenant_id = $1 AND user_id = $2 AND used_at IS NULL`, t.ID, userID).Scan(&saved); err != nil {
		return false, err
	}
	if err := tx.Commit(ctx); err != nil {
		return false, err
	}
	return saved, nil
}

// AckBackupCodes acknowledges the surviving active rows — idempotent,
// presentation state, NO audit row (033 D17/§5.10).
func (s *PostgresStore) AckBackupCodes(ctx context.Context, t tenancy.Tenant, userID string) error {
	tx, err := tenancy.Begin(ctx, s.pool, t)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if _, err := tx.Exec(ctx, `
		UPDATE authn.backup_codes SET acknowledged_at = now()
		WHERE tenant_id = $1 AND user_id = $2 AND used_at IS NULL AND acknowledged_at IS NULL`,
		t.ID, userID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
