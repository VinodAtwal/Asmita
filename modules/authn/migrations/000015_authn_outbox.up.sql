-- M2.7 (034a §3.2): authn-owned transactional outbox (034 §3 SH-D2/D6). The
-- business row, this outbox row and the audit row commit in ONE tenant_app tx
-- sharing one event_id; a module-internal relay drains it via libs/spi.Publisher
-- (default: audit.inbox), routing authn.v1.logout.deliver rows to the
-- back-channel executor instead (034a §3.6). Idempotent per rule 11.
-- Mechanics mirror directory.outbox (013 §3.2); next_attempt_at is the one
-- addition (per-row retry scheduling for logout delivery backoff).

CREATE TABLE IF NOT EXISTS authn.outbox (
    event_id        uuid PRIMARY KEY,
    tenant_id       text NOT NULL,
    region          text NOT NULL,
    subject         text NOT NULL,
    source          text NOT NULL,
    corr_id         text NOT NULL,
    op_id           text NOT NULL,
    payload         jsonb NOT NULL DEFAULT '{}'::jsonb,
    recorded_at     timestamptz NOT NULL DEFAULT now(),
    next_attempt_at timestamptz NOT NULL DEFAULT now(),
    attempts        integer NOT NULL DEFAULT 0,
    published_at    timestamptz
);

ALTER TABLE authn.outbox ENABLE ROW LEVEL SECURITY;
ALTER TABLE authn.outbox FORCE ROW LEVEL SECURITY;

DROP POLICY IF EXISTS outbox_tenant ON authn.outbox;
CREATE POLICY outbox_tenant ON authn.outbox
	FOR ALL
	USING (tenant_id = current_setting('app.tenant_id', true))
	WITH CHECK (tenant_id = current_setting('app.tenant_id', true));

CREATE INDEX IF NOT EXISTS authn_outbox_pending_idx
	ON authn.outbox (recorded_at, event_id)
	WHERE published_at IS NULL;

GRANT INSERT ON authn.outbox TO tenant_app;
GRANT SELECT, INSERT, UPDATE, DELETE ON authn.outbox TO system_batch;
