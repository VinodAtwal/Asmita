package recovery

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/VinodAtwal/Asmita/libs/ids"
)

// ErrCodeInvalid is the single, uniform A12 failure: unknown, already used,
// expired and superseded codes are indistinguishable to the caller (and so to
// a prober) — 021c A12's "three states … without leaking which".
var ErrCodeInvalid = errors.New("recovery: code invalid")

// Store owns authn.recovery_codes. Every method takes an already-open pgx.Tx:
// the Service opens it (tenancy.Begin), never the handler and never the bare
// pool — the RLS policy needs SET LOCAL app.tenant_id (STRUCTURE rule 4).
// Expire is the one exception: it runs on the system_batch purge ticker.
type Store struct{ pool *pgxpool.Pool }

func NewStore(pool *pgxpool.Pool) *Store { return &Store{pool: pool} }

// Code purposes (000014). The CHECK constraint is the authority; these are the
// two values it admits, and a code minted for one purpose can never authorise
// the other.
const (
	purposePasswordReset    = "password_reset"
	purposeIdentifierChange = "identifier_change"
)

// Issue supersedes any live code for the subject and inserts the new one in
// the caller's transaction. The supersede UPDATE row-locks the live row, so
// two concurrent issuers serialize; the INSERT's ON CONFLICT DO NOTHING covers
// the first-ever-code race (both saw zero live rows) and the one retry then
// supersedes the winner's row. ux_recovery_codes_live is the authority — no
// advisory locks. Superseding ignores purpose: one live code per subject, so a
// user who asks for a second code never holds two usable secrets.
func (s *Store) Issue(ctx context.Context, tx pgx.Tx, tenantID, region, userID, purpose, codeHash string, ttl time.Duration) error {
	id, err := ids.New()
	if err != nil {
		return err
	}
	for attempt := 0; attempt < 2; attempt++ {
		if _, err := tx.Exec(ctx, `
UPDATE authn.recovery_codes SET used_at = now()
WHERE tenant_id = $1 AND user_id = $2 AND used_at IS NULL`, tenantID, userID); err != nil {
			return fmt.Errorf("recovery: supersede: %w", err)
		}
		tag, err := tx.Exec(ctx, `
INSERT INTO authn.recovery_codes (id, tenant_id, region, user_id, purpose, code_hash, expires_at)
VALUES ($1, $2, $3, $4, $5, $6, now() + make_interval(secs => $7::double precision))
ON CONFLICT (tenant_id, user_id) WHERE used_at IS NULL DO NOTHING`,
			id, tenantID, region, userID, purpose, codeHash, ttl.Seconds())
		if err != nil {
			return fmt.Errorf("recovery: issue: %w", err)
		}
		if tag.RowsAffected() == 1 {
			return nil
		}
	}
	return errors.New("recovery: could not issue a code")
}

// Consume atomically claims a live, unexpired code of that purpose and returns
// its subject. A zero rowcount is ErrCodeInvalid — one sentinel for unknown,
// used, expired, superseded and wrong-purpose alike.
func (s *Store) Consume(ctx context.Context, tx pgx.Tx, tenantID, purpose, codeHash string) (string, error) {
	var userID string
	err := tx.QueryRow(ctx, `
UPDATE authn.recovery_codes SET used_at = now()
WHERE tenant_id = $1 AND purpose = $2 AND code_hash = $3 AND used_at IS NULL AND expires_at > now()
RETURNING user_id`, tenantID, purpose, codeHash).Scan(&userID)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrCodeInvalid
	}
	if err != nil {
		return "", fmt.Errorf("recovery: consume: %w", err)
	}
	return userID, nil
}

// Release un-claims the exact row this request consumed (032eb §6.3 step 3:
// the password write failed, so the code must stay usable). It keys on
// code_hash, never on user_id, so it can only ever clear the row it claimed: a
// newer live code makes the UPDATE violate ux_recovery_codes_live, which fails
// the release and leaves the code consumed — the designed fail-closed branch
// (I7c).
func (s *Store) Release(ctx context.Context, tx pgx.Tx, tenantID, codeHash string) error {
	_, err := tx.Exec(ctx, `
UPDATE authn.recovery_codes SET used_at = NULL
WHERE tenant_id = $1 AND code_hash = $2 AND used_at IS NOT NULL`, tenantID, codeHash)
	if err != nil {
		return fmt.Errorf("recovery: release: %w", err)
	}
	return nil
}

// Expire purges rows created before the retention horizon. It runs on the
// EXISTING session-purge ticker (032eb §9 Q5 A) under system_batch (BYPASSRLS,
// no tenant context) — never on the request path. Correctness never depends on
// it: Consume reads expires_at, so an unswept expired row is already unusable.
func (s *Store) Expire(ctx context.Context, before time.Time) (int64, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return 0, fmt.Errorf("recovery: begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	tag, err := tx.Exec(ctx, `DELETE FROM authn.recovery_codes WHERE created_at < $1`, before)
	if err != nil {
		return 0, fmt.Errorf("recovery: expire: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, fmt.Errorf("recovery: expire commit: %w", err)
	}
	return tag.RowsAffected(), nil
}
