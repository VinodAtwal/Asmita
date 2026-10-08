-- D008 M1.1: pooled+RLS tenancy foundation (ADR 001) — schema: directory.
-- Idempotent by rule 11 (STRUCTURE): every statement re-runs safely —
-- CREATE ROLE guarded by pg_roles, drop-then-create for policies.

-- Roles are cluster-level and created idempotently. Dev/CI create them here
-- (the DSN user is the deploy role/superuser); production may pre-create them
-- and this block simply skips. tenant_app = request path (NOBYPASSRLS, RLS
-- enforced); system_batch = instance-level cross-tenant jobs (BYPASSRLS,
-- separate pool, never the request path — D008 §3/§4).
DO $$
BEGIN
    IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname = 'tenant_app') THEN
        CREATE ROLE tenant_app NOLOGIN NOBYPASSRLS;
    END IF;
    IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname = 'system_batch') THEN
        CREATE ROLE system_batch NOLOGIN BYPASSRLS;
    END IF;
END
$$;

-- Namespace root: the one table with NO tenant_id — it IS the tenant's own
-- row (D008 §3 documented exception); it does carry region. Seeded as plain
-- rows via the admin/seed path (system_batch); password policy column (JSON)
-- is added at M1.4.
CREATE TABLE IF NOT EXISTS tenants (
    id         uuid PRIMARY KEY,
    name       text NOT NULL UNIQUE,
    region     text NOT NULL,
    status     text NOT NULL DEFAULT 'active',
    created_at timestamptz NOT NULL DEFAULT now()
);

-- Grants: request path is SELECT-only on the namespace root (seed/admin writes
-- go through system_batch / the deploy role). system_batch gets full access
-- for instance-level jobs (migrate/seed, backup, fixtures).
GRANT USAGE ON SCHEMA directory TO tenant_app, system_batch;
GRANT SELECT ON directory.tenants TO tenant_app;
GRANT ALL ON directory.tenants TO system_batch;

ALTER TABLE directory.tenants ENABLE ROW LEVEL SECURITY;
ALTER TABLE directory.tenants FORCE ROW LEVEL SECURITY;

-- A tenant_app session sees only its own namespace-root row. current_setting
-- with missing_ok=true yields NULL when the GUC is absent => zero rows, never
-- a leak (deny-closed, D008 §2 and §6 row 1).
DROP POLICY IF EXISTS tenants_self ON directory.tenants;
CREATE POLICY tenants_self ON directory.tenants
    FOR SELECT
    USING (id::text = current_setting('app.tenant_id', true));