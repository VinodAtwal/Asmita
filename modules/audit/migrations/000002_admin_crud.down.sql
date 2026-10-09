-- Reverses 000002_admin_crud.up.sql: recreate the M0 demo_probes stand-in and
-- revoke the tenant_app audit grant. Idempotent by rule 11 (STRUCTURE).

REVOKE INSERT ON audit.audit_log FROM tenant_app;

CREATE TABLE IF NOT EXISTS demo_probes (
    id        uuid PRIMARY KEY,
    tenant_id text NOT NULL,
    region    text NOT NULL,
    route     text NOT NULL,
    hit_at    timestamptz NOT NULL DEFAULT now(),
    corr_id   text NOT NULL,
    op_id     text NOT NULL
);
