DROP POLICY IF EXISTS tenants_lookup ON directory.tenants;
REVOKE SELECT (id, name, region, slug, status) ON directory.tenants FROM tenant_lookup;
REVOKE USAGE ON SCHEMA directory FROM tenant_lookup;
REVOKE tenant_lookup FROM tenant_login;
DROP INDEX IF EXISTS ux_tenants_slug;
ALTER TABLE directory.tenants DROP COLUMN IF EXISTS slug;
-- role tenant_lookup intentionally retained (cluster-level, mirrors 000001's roles).
