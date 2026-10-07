-- D006 M0.6: append-only audit trail + outbox in one module (schema: audit).
-- Idempotent by rule 11 (STRUCTURE): every statement re-runs safely.

-- The immutable audit trail: never mutated, the trigger below enforces it.
CREATE TABLE IF NOT EXISTS audit_log (
    id          uuid PRIMARY KEY,
    tenant_id   text NOT NULL,
    region      text NOT NULL,
    actor       text NOT NULL,
    action      text NOT NULL,
    subject     text NOT NULL,
    corr_id     text NOT NULL,
    op_id       text NOT NULL,
    occurred_at timestamptz NOT NULL DEFAULT now(),
    payload     jsonb NOT NULL DEFAULT '{}'::jsonb
);

-- The transactional outbox (STRUCTURE rule 3): written in the SAME tx as the
-- business record and audit row, drained by the relay.
CREATE TABLE IF NOT EXISTS outbox (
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

-- Broker stand-in inbox (M0.6 "or just inbox when no broker"): the relay
-- delivers here, deduping on event_id (STRUCTURE rule 3 consumer-side dedupe).
CREATE TABLE IF NOT EXISTS inbox (
    event_id    uuid PRIMARY KEY,
    tenant_id   text NOT NULL,
    region      text NOT NULL,
    subject     text NOT NULL,
    source      text NOT NULL,
    corr_id     text NOT NULL,
    op_id       text NOT NULL,
    payload     jsonb NOT NULL DEFAULT '{}'::jsonb,
    received_at timestamptz NOT NULL DEFAULT now()
);

-- Relay scan index: only unpublished rows, oldest first.
CREATE INDEX IF NOT EXISTS outbox_pending_idx ON outbox (published_at, recorded_at)
    WHERE published_at IS NULL;

-- M0 proof scaffolding ONLY: the "business write" stand-in (D006, removed at
-- M1 and tracked in the M1 milestone row + GH issue for demo_* removal).
CREATE TABLE IF NOT EXISTS demo_probes (
    id        uuid PRIMARY KEY,
    tenant_id text NOT NULL,
    region    text NOT NULL,
    route     text NOT NULL,
    hit_at    timestamptz NOT NULL DEFAULT now(),
    corr_id   text NOT NULL,
    op_id     text NOT NULL
);

-- Append-only guarantee: the audit trail is immutable by construction
-- (UPDATE or DELETE are rejected even by mistake).
CREATE OR REPLACE FUNCTION audit_deny_mutation() RETURNS trigger AS $$
BEGIN
    RAISE EXCEPTION 'audit_log is append-only: no UPDATE or DELETE allowed (D006)';
END;
$$ LANGUAGE plpgsql;

-- Postgres has no CREATE OR REPLACE TRIGGER: drop-then-create keeps this
-- re-runnable.
DROP TRIGGER IF EXISTS audit_log_immutable ON audit_log;
CREATE TRIGGER audit_log_immutable
    BEFORE UPDATE OR DELETE ON audit_log
    FOR EACH ROW EXECUTE FUNCTION audit_deny_mutation();