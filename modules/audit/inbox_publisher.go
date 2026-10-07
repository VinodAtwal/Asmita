package audit

import (
	"context"

	"github.com/VinodAtwal/Pramanik/libs/evbus"
)

// InboxPublisher is the default spi.Publisher: inserts the event into the
// inbox table, deduping on event_id (ON CONFLICT DO NOTHING — STRUCTURE rule 3
// consumer-side dedupe, at-least-once). This is the broker-less M0.6 default;
// a NATS publisher can be registered + set default later without touching the
// relay (SPI seam, D006 §4).
type InboxPublisher struct {
	store *Store
}

func NewInboxPublisher(store *Store) *InboxPublisher {
	return &InboxPublisher{store: store}
}

// Publish delivers one event to audit.inbox. Returns nil when the event_id
// already exists (redelivery dedupe).
func (p *InboxPublisher) Publish(ctx context.Context, e evbus.Event) error {
	_, err := p.store.pool.Exec(ctx, `
		INSERT INTO audit.inbox (event_id, tenant_id, region, subject, source, corr_id, op_id, payload, received_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,now())
		ON CONFLICT (event_id) DO NOTHING`,
		e.ID, e.TenantID, e.Region, e.Type, e.Source, e.CorrID, e.OpID, e.Payload)
	return err
}
