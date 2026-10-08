-- 010 M1.3 (APPROVED): per-tenant attribute schema — append-only immutable
-- published versions + per-tenant active pointer. schema_versions rows must
-- never be updated/deleted: the grant split below (SELECT, INSERT only for
-- tenant_app) makes that DB-level, not app discipline (010 §3.1/§3.6).
-- Idempotent by rule 11 (STRUCTURE): IF NOT EXISTS everywhere, policies are
-- drop-then-create, grants re-run unconditionally. search_path pins `directory`.

-- Versions: one immutable row per published spec. spec_hash/compiled_hash are
-- sha256 canonical forms (010 §3.3); spec_jsonb stores the tenant's document.
-- No seed rows here — per-tenant data is never migration-owned (010 §3.5, F4).
CREATE TABLE IF NOT EXISTS directory.schema_versions (
    id            uuid        PRIMARY KEY,
    tenant_id     text        NOT NULL,
    region        text        NOT NULL,
    version       int         NOT NULL,
    spec          jsonb       NOT NULL,
    spec_hash     text        NOT NULL,
    compiled_hash text        NOT NULL,
    created_at    timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT schema_versions_tenant_not_empty   CHECK (tenant_id <> ''),
    CONSTRAINT schema_versions_per_tenant_version UNIQUE (tenant_id, version),
    CONSTRAINT schema_versions_region_not_empty   CHECK (region <> '')
);

-- Active pointer: one row per tenant; NULL = no schema published yet (publish
-- creates the row and flips it). FK keeps the pointer type-safe against
-- schema_versions.id.
CREATE TABLE IF NOT EXISTS directory.schema_config (
    tenant_id         text        PRIMARY KEY,
    region            text        NOT NULL,
    active_version_id uuid        REFERENCES directory.schema_versions(id),
    updated_at        timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT schema_config_tenant_not_empty CHECK (tenant_id <> ''),
    CONSTRAINT schema_config_region_not_empty CHECK (region <> '')
);

-- RLS: mirrors 009 (tenant boundary via the app.tenant_id GUC; a missing
-- context is NULL => 0 rows / WITH CHECK fail => deny, never a leak).
ALTER TABLE directory.schema_versions ENABLE ROW LEVEL SECURITY;
ALTER TABLE directory.schema_versions FORCE ROW LEVEL SECURITY;
ALTER TABLE directory.schema_config    ENABLE ROW LEVEL SECURITY;
ALTER TABLE directory.schema_config    FORCE ROW LEVEL SECURITY;

DROP POLICY IF EXISTS schema_versions_tenant ON directory.schema_versions;
CREATE POLICY schema_versions_tenant ON directory.schema_versions
    USING (tenant_id = current_setting('app.tenant_id', true))
    WITH CHECK (tenant_id = current_setting('app.tenant_id', true));

DROP POLICY IF EXISTS schema_config_tenant ON directory.schema_config;
CREATE POLICY schema_config_tenant ON directory.schema_config
    USING (tenant_id = current_setting('app.tenant_id', true))
    WITH CHECK (tenant_id = current_setting('app.tenant_id', true));

-- The grant split IS the immutability proof (010 §3.6): tenant_app can never
-- UPDATE/DELETE a published version; it may move the active pointer (flip) but
-- never delete the config row. system_batch keeps ALL for instance-level jobs
-- (seed/backup/fixtures); a system_batch UPDATE of a version is out of M1.3
-- scope (010 §3.6 F15, rule 10).
GRANT SELECT, INSERT ON directory.schema_versions TO tenant_app;
GRANT SELECT, INSERT, UPDATE ON directory.schema_config TO tenant_app;
GRANT ALL ON directory.schema_versions, directory.schema_config TO system_batch;