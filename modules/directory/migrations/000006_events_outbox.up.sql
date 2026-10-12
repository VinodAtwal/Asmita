-- M1.7 (013 §3.2): directory-owned transactional outbox (D008 §4, D006 §3,
-- STRUCTURE rule 3). The business row, this outbox row and the audit row commit
-- in ONE tenant_app tx; a module-internal relay drains it via libs/spi.Publisher
-- (default: audit.inbox). Idempotent per rule 11 (IF NOT EXISTS, drop-then-create
-- policy, grants re-run unconditionally). search_path pins `directory`.

CREATE TABLE IF NOT EXISTS directory.outbox (
    event_id     uuid PRIMARY KEY,
    tenant_id    text NOT NULL,
    region       text NOT NULL,
    subject      text NOT NULL,
    source       text NOT NULL,
    corr_id      text NOT NULL,
    op_id        text NOT NULL,
    payload      jsonb NOT NULL DEFAULT '{}'::jsonb,
    recorded_at  timestamptz NOT NULL DEFAULT now(),
    attempts     integer NOT NULL DEFAULT 0,
    published_at timestamptz
);

-- RLS: like every directory table (rule 4). tenant_app writes only its own
-- tenant's events (WITH CHECK); system_batch (BYPASSRLS) drains the queue.
ALTER TABLE directory.outbox ENABLE ROW LEVEL SECURITY;
ALTER TABLE directory.outbox FORCE ROW LEVEL SECURITY;

DROP POLICY IF EXISTS outbox_tenant ON directory.outbox;
CREATE POLICY outbox_tenant ON directory.outbox
	FOR ALL
	USING (tenant_id = current_setting('app.tenant_id', true))
	WITH CHECK (tenant_id = current_setting('app.tenant_id', true));

-- Partial index: pending rows only (stays small forever); deterministic claim
-- order by (recorded_at, event_id).
CREATE INDEX IF NOT EXISTS directory_outbox_pending_idx
	ON directory.outbox (recorded_at, event_id)
	WHERE published_at IS NULL;

-- tenant_app: INSERT its own events (RLS WITH CHECK). system_batch: drain.
GRANT INSERT ON directory.outbox TO tenant_app;
GRANT SELECT, INSERT, UPDATE, DELETE ON directory.outbox TO system_batch;
