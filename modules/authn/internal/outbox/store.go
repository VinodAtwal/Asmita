package outbox

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/VinodAtwal/Asmita/libs/evbus"
)

// Store owns authn.outbox. Append is called on the caller's tenant_app tx
// (same tx as the business + audit rows); the drain/count methods use the
// system_batch pool (instance job; BYPASSRLS).
type Store struct {
	system *pgxpool.Pool
}

func NewStore(system *pgxpool.Pool) *Store { return &Store{system: system} }

// Append writes one outbox row on the caller's tx. event_id is the shared
// correlation key with the audit_log row (034 §3 SH-D2).
func (s *Store) Append(ctx context.Context, tx pgx.Tx, e evbus.Event) error {
	_, err := tx.Exec(ctx, `
		INSERT INTO authn.outbox
			(event_id, tenant_id, region, subject, source, corr_id, op_id, payload,
			 recorded_at, next_attempt_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,now(),now())`,
		e.ID, e.TenantID, e.Region, e.Type, e.Source, e.CorrID, e.OpID, e.Payload)
	return err
}

// PendingCount reports unpublished rows (lag sign).
func (s *Store) PendingCount(ctx context.Context) (int, error) {
	var n int
	err := s.system.QueryRow(ctx,
		`SELECT count(*) FROM authn.outbox WHERE published_at IS NULL`).Scan(&n)
	return n, err
}

// DeadLetterCount reports rows that exhausted maxAttempts (never published).
func (s *Store) DeadLetterCount(ctx context.Context) (int, error) {
	var n int
	err := s.system.QueryRow(ctx,
		`SELECT count(*) FROM authn.outbox WHERE published_at IS NULL AND attempts >= $1`,
		maxAttempts).Scan(&n)
	return n, err
}
