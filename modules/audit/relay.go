package audit

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/VinodAtwal/Pramanik/libs/evbus"
	"github.com/VinodAtwal/Pramanik/libs/spi"
)

// Relay drains audit.outbox and delivers events via the spi.Publisher seam
// (D006 §4). With no broker the default destination is the inbox table; the
// inbox UNIQUE(event_id) + ON CONFLICT DO NOTHING is the broker-less dedupe
// (consumer-side, at-least-once). Started by cmd/pramanik (composition root
// owns lifecycle); poll interval + batch set via env in cmd.
type Relay struct {
	store     *Store
	publisher spi.Publisher
	poll      time.Duration
	batch     int
	log       *slog.Logger
}

func NewRelay(store *Store, publisher spi.Publisher, poll time.Duration, batch int, log *slog.Logger) *Relay {
	if poll <= 0 {
		poll = 500 * time.Millisecond
	}
	if batch <= 0 {
		batch = 100
	}
	return &Relay{store: store, publisher: publisher, poll: poll, batch: batch, log: log}
}

// Run loops Pump until ctx is cancelled.
func (r *Relay) Run(ctx context.Context) {
	t := time.NewTicker(r.poll)
	defer t.Stop()
	for {
		if err := r.Pump(ctx); err != nil && !errors.Is(err, context.Canceled) {
			r.log.Error("outbox relay pump failed", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// Pump performs one delivery pass: claim ≤ batch rows, publish each, mark
// published. Idempotent per event_id (see package doc).
func (r *Relay) Pump(ctx context.Context) error {
	// Claim rows in a short read tx so locks release before delivery.
	next, err := r.store.claimNext(ctx, r.batch)
	if err != nil {
		return err
	}

	for _, e := range next {
		if err := r.publisher.Publish(ctx, e); err != nil {
			r.log.Error("outbox publish failed", "event_id", e.ID, "subject", e.Type, "err", err)
			continue
		}
		if err := r.store.markPublished(ctx, e.ID); err != nil {
			r.log.Error("outbox mark failed", "event_id", e.ID, "err", err)
			continue
		}
		r.log.Info("outbox row published", "event_id", e.ID, "subject", e.Type, "corr_id", e.CorrID)
	}
	return nil
}

// claimNext claims the next unpublished batch (FOR UPDATE SKIP LOCKED).
func (s *Store) claimNext(ctx context.Context, batch int) ([]evbus.Event, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	events, err := nextOutbox(ctx, tx, batch)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}

	// Increment attempts up-front (best-effort; crash between claim and publish
	// is fine — redelivery re-claims and the inbox dedupes on event_id).
	_ = s.bumpAttempts(ctx, events)
	return events, nil
}

func (s *Store) bumpAttempts(ctx context.Context, events []evbus.Event) error {
	if len(events) == 0 {
		return nil
	}
	_, err := s.pool.Exec(ctx, `
		UPDATE audit.outbox
		SET attempts = attempts + 1
		WHERE event_id = ANY($1)`,
		eventIDs(events))
	return err
}

// markPublished flips the row published in a fresh one-statement tx.
func (s *Store) markPublished(ctx context.Context, eventID string) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := markPublishedStmt(ctx, tx, eventID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func eventIDs(events []evbus.Event) []string {
	ids := make([]string, len(events))
	for i, e := range events {
		ids[i] = e.ID
	}
	return ids
}
