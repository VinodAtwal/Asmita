-- M1.5 (D008 §3): the audit module's public recorder seam gains the audit-only
-- path used by the directory admin write path. Directory mutations run on a
-- tenant_app tx (RLS-enforced request path); that role therefore needs INSERT
-- on the append-only trail. No SELECT is granted, so the request path can write
-- but never read across tenants. Idempotent by rule 11 (STRUCTURE).
--
-- The role is created (guarded) here too so this migration is order-independent
-- with directory's 000001 (which also creates both roles idempotently).

DO $$
BEGIN
    IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname = 'tenant_app') THEN
        CREATE ROLE tenant_app NOLOGIN NOBYPASSRLS;
    END IF;
END
$$;

GRANT USAGE ON SCHEMA audit TO tenant_app;
GRANT INSERT ON audit.audit_log TO tenant_app;

-- M0 proof scaffolding ONLY (D006 §10 / issue #106): removed at M1.5 now that
-- real directory mutations exercise business write + audit in one tx.
DROP TABLE IF EXISTS demo_probes;
