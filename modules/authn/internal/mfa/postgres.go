package mfa

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/VinodAtwal/Asmita/libs/tenancy"
)

// PostgresStore implements Store
type PostgresStore struct {
	pool *pgxpool.Pool
}

func NewPostgresStore(pool *pgxpool.Pool) *PostgresStore {
	return &PostgresStore{pool: pool}
}

func (s *PostgresStore) SaveTOTPSecret(ctx context.Context, t tenancy.Tenant, userID string, secret string) error {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO authn.totp_secrets (tenant_id, user_id, secret_encrypted)
		VALUES ($1, $2, $3)
		ON CONFLICT (tenant_id, user_id) DO UPDATE SET secret_encrypted = $3, updated_at = now()`,
		t.ID, userID, secret)
	return err
}

func (s *PostgresStore) GetTOTPSecret(ctx context.Context, t tenancy.Tenant, userID string) (string, error) {
	var secret string
	err := s.pool.QueryRow(ctx, `
		SELECT secret_encrypted FROM authn.totp_secrets WHERE tenant_id = $1 AND user_id = $2`,
		t.ID, userID).Scan(&secret)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrNotFound
	}
	return secret, err
}

func (s *PostgresStore) DeleteTOTPSecret(ctx context.Context, t tenancy.Tenant, userID string) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM authn.totp_secrets WHERE tenant_id = $1 AND user_id = $2`, t.ID, userID)
	return err
}

func (s *PostgresStore) MarkTOTPVerified(ctx context.Context, t tenancy.Tenant, userID string) error {
	_, err := s.pool.Exec(ctx, `
		UPDATE authn.totp_secrets SET verified_at = now(), updated_at = now()
		WHERE tenant_id = $1 AND user_id = $2`,
		t.ID, userID)
	return err
}

func (s *PostgresStore) SaveBackupCodes(ctx context.Context, t tenancy.Tenant, userID string, hashes []string) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	_, err = tx.Exec(ctx, `DELETE FROM authn.backup_codes WHERE tenant_id = $1 AND user_id = $2`, t.ID, userID)
	if err != nil {
		return err
	}

	for _, h := range hashes {
		_, err = tx.Exec(ctx, `
			INSERT INTO authn.backup_codes (tenant_id, user_id, code_hash)
			VALUES ($1, $2, $3)`,
			t.ID, userID, h)
		if err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

func (s *PostgresStore) GetUnusedBackupCodes(ctx context.Context, t tenancy.Tenant, userID string) ([]string, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT code_hash FROM authn.backup_codes 
		WHERE tenant_id = $1 AND user_id = $2 AND used_at IS NULL`,
		t.ID, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var hashes []string
	for rows.Next() {
		var h string
		if err := rows.Scan(&h); err != nil {
			return nil, err
		}
		hashes = append(hashes, h)
	}
	return hashes, rows.Err()
}

func (s *PostgresStore) UseBackupCode(ctx context.Context, t tenancy.Tenant, userID string, hash string) error {
	tag, err := s.pool.Exec(ctx, `
		UPDATE authn.backup_codes SET used_at = now()
		WHERE tenant_id = $1 AND user_id = $2 AND code_hash = $3 AND used_at IS NULL`,
		t.ID, userID, hash)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrCodeUsed
	}
	return nil
}

func (s *PostgresStore) DeleteBackupCodes(ctx context.Context, t tenancy.Tenant, userID string) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM authn.backup_codes WHERE tenant_id = $1 AND user_id = $2`, t.ID, userID)
	return err
}
