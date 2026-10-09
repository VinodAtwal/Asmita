// Package audit owns schema `audit` (D006): the append-only audit trail, the
// transactional outbox, and the inbox (broker stand-in).
package audit

import (
	"context"
	"errors"
	"time"

	"github.com/VinodAtwal/Asmita/libs/evbus"
	"github.com/VinodAtwal/Asmita/modules/audit/contract"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var ErrUnpublishedOutbox = errors.New("unpublished outbox rows exist")

// Store reads/writes schema `audit`. All rows carry tenant_id + region; the
// values come from operator env config via the handler config (STRUCTURE rule
// 8 pre-session stand-in, replaced by session/token-derived tenant at M1.1).
type Store struct {
	pool *pgxpool.Pool
}

func NewStore(pool *pgxpool.Pool) *Store {
	return &Store{pool: pool}
}

// Record writes the outbox row + audit row for one fact on the caller's tx.
// It never opens its own connection for the write path (D006 §4): the caller
// shares ONE local transaction with its business write (STRUCTURE rule 3).
func (s *Store) Record(ctx context.Context, tx pgx.Tx, e contract.Entry) error {
	if e.EventID == "" {
		return errors.New("audit: Entry.EventID is required")
	}
	now := time.Now().UTC()
	if _, err := tx.Exec(ctx, `
		INSERT INTO audit.outbox
			(event_id, tenant_id, region, subject, source, corr_id, op_id, payload, recorded_at, attempts, published_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,0,NULL)`,
		e.EventID, e.TenantID, e.Region, e.Subject, e.Source, e.CorrID, e.OpID, e.Payload, now); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO audit.audit_log (id, tenant_id, region, actor, action, subject, corr_id, op_id, occurred_at, payload)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`,
		e.EventID, e.TenantID, e.Region, e.Actor, e.Action, e.Entity, e.CorrID, e.OpID, now, e.Payload); err != nil {
		return err
	}
	return nil
}

// RecordAudit writes ONLY the append-only audit_log row for one fact on the
// caller's tx (no outbox event — the audit-only path of D008 §3/§4, for
// mutations with no event subject). It shares the caller's transaction and
// never opens its own connection (D006 §4). EventID is the audit row id (a
// uuidv7): the caller mints it, exactly as on the Record path.
func (s *Store) RecordAudit(ctx context.Context, tx pgx.Tx, e contract.Entry) error {
	if e.EventID == "" {
		return errors.New("audit: Entry.EventID is required")
	}
	now := time.Now().UTC()
	if _, err := tx.Exec(ctx, `
		INSERT INTO audit.audit_log (id, tenant_id, region, actor, action, subject, corr_id, op_id, occurred_at, payload)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`,
		e.EventID, e.TenantID, e.Region, e.Actor, e.Action, e.Entity, e.CorrID, e.OpID, now, e.Payload); err != nil {
		return err
	}
	return nil
}

// PendingOutboxCount reports how many outbox rows are not yet published — the
// health sign the relay is keeping up (audit.outbox.lag checker, D006).
func (s *Store) PendingOutboxCount(ctx context.Context) (int, error) {
	var n int
	if err := s.pool.QueryRow(ctx, `
		SELECT count(*) FROM audit.outbox WHERE published_at IS NULL`).Scan(&n); err != nil {
		return 0, err
	}
	return n, nil
}

// nextOutbox claims a batch of unpublished events for delivery
// (FOR UPDATE SKIP LOCKED — crash-safe concurrent relays). The returned Event
// carries the corr-id and op-id so the trace survives to the consumer.
func nextOutbox(ctx context.Context, tx pgx.Tx, limit int) ([]evbus.Event, error) {
	rows, err := tx.Query(ctx, `
		SELECT event_id, tenant_id, region, subject, source, corr_id, op_id, payload
		FROM audit.outbox
		WHERE published_at IS NULL
		ORDER BY recorded_at
		FOR UPDATE SKIP LOCKED
		LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	events := []evbus.Event{}
	defer rows.Close()
	for rows.Next() {
		var e evbus.Event
		if err := rows.Scan(&e.ID, &e.TenantID, &e.Region, &e.Type, &e.Source, &e.CorrID, &e.OpID, &e.Payload); err != nil {
			return nil, err
		}
		events = append(events, e)
	}
	return events, rows.Err()
}

// markPublishedStmt flips an outbox row to published.
func markPublishedStmt(ctx context.Context, tx pgx.Tx, eventID string) error {
	_, err := tx.Exec(ctx, `
		UPDATE audit.outbox
		SET published_at = now()
		WHERE event_id = $1`, eventID)
	return err
}

// UnpublishedOutbox checks whether any outbox row remains unpublished; used by
// the health checker to report outbox lag (D006 §1).
func (s *Store) UnpublishedOutbox(ctx context.Context) (bool, error) {
	n, err := s.PendingOutboxCount(ctx)
	return n > 0, err
}
