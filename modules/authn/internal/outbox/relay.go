package outbox

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/VinodAtwal/Asmita/libs/evbus"
	"github.com/VinodAtwal/Asmita/libs/spi"
)

// maxAttempts dead-letters a row after this many failed attempts (013 §3.4; no
// replay UI at M2.7 — a dead row waits for M5.1's replay).
const maxAttempts = 10

// LogoutDeliverer executes ONE logout-deliver row: resolve the member's target,
// mint a fresh logout_token, POST, audit (034a §3.6). Declared by outbox
// (consumer, rule 5), implemented by the provider's logoutFanout (023c §7.4),
// obtained from OPRoutes and passed to NewRelay as a constructor value — no
// package-global registry (multi-env tests build one OP per env; §8 Q-A8).
type LogoutDeliverer interface {
	DeliverLogout(ctx context.Context, e evbus.Event) error
}

// drainStore is the relay's view of the store: the three queue operations
// Pump needs. *Store implements it; the interface lets §4's no-DB unit tests
// (U3/U4/U8) drive Pump over a fake while NewRelay keeps its *Store signature.
type drainStore interface {
	claim(ctx context.Context, batch int, deliverOK, factOK bool) ([]claimed, error)
	markPublished(ctx context.Context, eventID string) error
	reschedule(ctx context.Context, eventID string, delay time.Duration) error
}

// Relay drains authn.outbox: fact rows through the libs/spi.Publisher seam
// (default audit.inbox), deliver rows through the LogoutDeliverer. One queue,
// deterministic order, at-least-once (034a §3.4).
type Relay struct {
	store     drainStore
	publisher spi.Publisher
	deliverer LogoutDeliverer
	poll      time.Duration
	batch     int
	log       *slog.Logger
}

// NewRelay defaults poll/batch/log like directory's. A nil publisher makes
// fact rows wait (never claimed, so attempts are not burned); a nil deliverer
// makes deliver rows wait — the other side still drains (§3.4).
func NewRelay(store *Store, publisher spi.Publisher, deliverer LogoutDeliverer,
	poll time.Duration, batch int, log *slog.Logger) *Relay {
	if poll <= 0 {
		poll = 500 * time.Millisecond
	}
	if batch <= 0 {
		batch = 100
	}
	if log == nil {
		log = slog.Default()
	}
	return &Relay{store: store, publisher: publisher, deliverer: deliverer,
		poll: poll, batch: batch, log: log}
}

// Run pumps immediately, then loops on the poll interval until ctx is
// cancelled (mirrors directory.Relay.Run so a backlog drains without waiting
// one interval).
func (r *Relay) Run(ctx context.Context) {
	if r.publisher == nil {
		r.log.Warn("authn relay: no publisher; fact rows wait, deliveries still run")
	}
	t := time.NewTicker(r.poll)
	defer t.Stop()
	for {
		if err := r.Pump(ctx); err != nil && !errors.Is(err, context.Canceled) {
			r.log.Error("authn relay pump failed", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// Pump claims up to batch claimable rows and routes each: deliver rows to the
// LogoutDeliverer (error ⇒ reschedule on the outer backoff ladder), fact rows
// to the publisher (error ⇒ left pending for the next poll). A success on
// either leg marks the row published.
func (r *Relay) Pump(ctx context.Context) error {
	if r.publisher == nil && r.deliverer == nil {
		return nil // nothing can drain; do not claim (and never burn attempts)
	}
	claimed, err := r.store.claim(ctx, r.batch, r.deliverer != nil, r.publisher != nil)
	if err != nil {
		return err
	}
	for _, row := range claimed {
		e := row.Event
		if e.Type == SubjectLogoutDeliver {
			if err := r.deliverer.DeliverLogout(ctx, e); err != nil {
				r.log.Warn("authn relay logout delivery failed; rescheduled",
					"event_id", e.ID, "attempts", row.attempts, "err", err)
				if derr := r.store.reschedule(ctx, e.ID, backoff(row.attempts)); derr != nil {
					return derr
				}
				continue
			}
		} else {
			if err := r.publisher.Publish(ctx, e); err != nil {
				// Left pending: attempts already bumped, next_attempt_at is
				// unchanged (facts retry on the poll interval, §3.4).
				r.log.Error("authn relay publish failed; left pending",
					"event_id", e.ID, "subject", e.Type, "err", err)
				continue
			}
		}
		if err := r.store.markPublished(ctx, e.ID); err != nil {
			return err
		}
	}
	return nil
}

// backoff is the OUTER (relay) retry delay for a deliver row after its
// attempts-th failure: {30s, 2m, 10m, 1h…} capped (034a §3.4). The INNER
// {1s, 4s, 16s} ladder stays inside deliver()/post() — both are pinned
// (GRILL #5 R5-7); an implementer must not strip one.
func backoff(attempts int) time.Duration {
	switch {
	case attempts <= 1:
		return 30 * time.Second
	case attempts == 2:
		return 2 * time.Minute
	case attempts == 3:
		return 10 * time.Minute
	default:
		return time.Hour
	}
}

// claimed is one claimed outbox row: the event plus the attempt count the
// claim tx bumped it to (for the backoff ladder).
type claimed struct {
	evbus.Event
	attempts int
}

// claim takes up to batch unpublished, not-yet-dead, due rows with FOR UPDATE
// SKIP LOCKED in deterministic order, and bumps attempts INSIDE the same tx
// (034a §3.4). deliverOK = deliverer != nil guards deliver rows (a relay built
// without a deliverer never claims them); factOK = publisher != nil symmetric
// guard, so a nil publisher makes facts wait instead of burning attempts to
// dead-letter.
func (s *Store) claim(ctx context.Context, batch int, deliverOK, factOK bool) ([]claimed, error) {
	if !deliverOK && !factOK {
		return nil, nil
	}
	tx, err := s.system.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	rows, err := tx.Query(ctx, `
		SELECT event_id, tenant_id, region, subject, source, corr_id, op_id, payload,
		       recorded_at, attempts
		FROM authn.outbox
		WHERE published_at IS NULL AND attempts < $2 AND next_attempt_at <= now()
		  AND ($3::boolean OR subject <> 'authn.v1.logout.deliver')
		  AND ($4::boolean OR subject = 'authn.v1.logout.deliver')
		ORDER BY recorded_at, event_id
		FOR UPDATE SKIP LOCKED
		LIMIT $1`, batch, maxAttempts, deliverOK, factOK)
	if err != nil {
		return nil, err
	}
	var out []claimed
	defer rows.Close()
	for rows.Next() {
		var c claimed
		if err := rows.Scan(&c.ID, &c.TenantID, &c.Region, &c.Type, &c.Source,
			&c.CorrID, &c.OpID, &c.Payload, &c.Time, &c.attempts); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(out) == 0 {
		return nil, tx.Commit(ctx)
	}
	ids := make([]string, len(out))
	for i, c := range out {
		ids[i] = c.ID
	}
	if _, err := tx.Exec(ctx,
		`UPDATE authn.outbox SET attempts = attempts + 1 WHERE event_id = ANY($1)`,
		ids); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	// The bump is now durable; report the POST-bump count so backoff indexes
	// the attempt that just failed (1 → 30s, 2 → 2m, 3 → 10m, 4+ → 1h).
	for i := range out {
		out[i].attempts++
	}
	return out, nil
}

func (s *Store) markPublished(ctx context.Context, eventID string) error {
	_, err := s.system.Exec(ctx,
		`UPDATE authn.outbox SET published_at = now() WHERE event_id = $1`, eventID)
	return err
}

// reschedule pushes a failed deliver row's next attempt out by delay (outer
// ladder). The attempts < maxAttempts claim predicate keeps dead rows parked.
func (s *Store) reschedule(ctx context.Context, eventID string, delay time.Duration) error {
	_, err := s.system.Exec(ctx, `
		UPDATE authn.outbox SET next_attempt_at = now() + $2::interval
		WHERE event_id = $1 AND published_at IS NULL`,
		eventID, delay.String())
	return err
}
