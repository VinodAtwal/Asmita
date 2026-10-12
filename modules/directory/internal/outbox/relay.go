package outbox

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/VinodAtwal/Asmita/libs/evbus"
	"github.com/VinodAtwal/Asmita/libs/spi"
)

// maxAttempts dead-letters a row after this many failed deliveries (research
// root §3; M1.7 picks 10). No replay UI at M1.7.
const maxAttempts = 10

// Relay drains directory.outbox through the libs/spi.Publisher seam (013 §3.4).
// It mirrors modules/audit/relay.go: the append is in-tx on the request path,
// the drain is an instance job on the system_batch pool. Delivery is
// at-least-once and unordered; the consumer dedupes on event_id.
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

// Run pumps immediately, then loops on the poll interval until ctx is cancelled
// (mirrors audit.Relay.Run so a backlog drains without waiting one interval).
func (r *Relay) Run(ctx context.Context) {
	t := time.NewTicker(r.poll)
	defer t.Stop()
	for {
		if err := r.Pump(ctx); err != nil && !errors.Is(err, context.Canceled) {
			r.log.Error("directory relay pump failed", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// Pump claims up to batch events and publishes each, marking it published. A
// publish failure leaves the row pending (attempts already bumped) for the next
// poll; redelivery is safe because the consumer dedupes on event_id.
func (r *Relay) Pump(ctx context.Context) error {
	events, err := r.store.claimNext(ctx, r.batch)
	if err != nil {
		return err
	}
	for _, e := range events {
		if err := r.publisher.Publish(ctx, e); err != nil {
			r.log.Error("directory relay publish failed",
				"event_id", e.ID, "subject", e.Type, "err", err)
			continue
		}
		if err := r.store.markPublished(ctx, e.ID); err != nil {
			r.log.Error("directory relay markPublished failed", "event_id", e.ID, "err", err)
		}
	}
	return nil
}

// claimNext claims the next unpublished batch with FOR UPDATE SKIP LOCKED and a
// deterministic order; rows that exhausted maxAttempts are excluded.
func (s *Store) claimNext(ctx context.Context, batch int) ([]evbus.Event, error) {
	tx, err := s.system.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	rows, err := tx.Query(ctx, `
		SELECT event_id, tenant_id, region, subject, source, corr_id, op_id, payload, recorded_at
		FROM directory.outbox
		WHERE published_at IS NULL AND attempts < $2
		ORDER BY recorded_at, event_id
		FOR UPDATE SKIP LOCKED
		LIMIT $1`, batch, maxAttempts)
	if err != nil {
		return nil, err
	}

	events := []evbus.Event{}
	defer rows.Close()
	for rows.Next() {
		var e evbus.Event
		if err := rows.Scan(&e.ID, &e.TenantID, &e.Region, &e.Type, &e.Source,
			&e.CorrID, &e.OpID, &e.Payload, &e.Time); err != nil {
			return nil, err
		}
		events = append(events, e)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}

	// Increment attempts up-front (best-effort; a crash between claim and publish
	// is fine — redelivery re-claims and the inbox dedupes on event_id).
	_ = s.bumpAttempts(ctx, events)
	return events, nil
}

func (s *Store) bumpAttempts(ctx context.Context, events []evbus.Event) error {
	if len(events) == 0 {
		return nil
	}
	_, err := s.system.Exec(ctx, `
		UPDATE directory.outbox SET attempts = attempts + 1 WHERE event_id = ANY($1)`,
		eventIDs(events))
	return err
}

func (s *Store) markPublished(ctx context.Context, eventID string) error {
	_, err := s.system.Exec(ctx,
		`UPDATE directory.outbox SET published_at = now() WHERE event_id = $1`, eventID)
	return err
}

func eventIDs(events []evbus.Event) []string {
	ids := make([]string, len(events))
	for i, e := range events {
		ids[i] = e.ID
	}
	return ids
}
