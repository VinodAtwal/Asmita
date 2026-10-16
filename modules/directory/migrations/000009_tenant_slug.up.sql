ALTER TABLE directory.tenants ADD COLUMN IF NOT EXISTS slug text;
-- Backfill with the SAME canonicalization the resolver validates:
-- lower, non-alnum -> '-', squeeze repeats, trim leading/trailing '-', cap 63.
WITH base AS (
  SELECT id,
         left(trim(both '-' FROM regexp_replace(lower(name), '[^a-z0-9]+', '-', 'g')), 63) AS s
    FROM directory.tenants
   WHERE slug IS NULL
), dedup AS (
  SELECT id,
         CASE WHEN row_number() OVER (PARTITION BY s ORDER BY id) = 1
              THEN s
              ELSE left(s, 58) || '-' || (row_number() OVER (PARTITION BY s ORDER BY id) - 1)::text
         END AS slug
    FROM base
)
UPDATE directory.tenants t SET slug = d.slug FROM dedup d WHERE t.id = d.id;
ALTER TABLE directory.tenants ALTER COLUMN slug SET NOT NULL;
CREATE UNIQUE INDEX IF NOT EXISTS ux_tenants_slug ON directory.tenants (slug);

DO $$ BEGIN
  IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname='tenant_lookup') THEN
    CREATE ROLE tenant_lookup NOLOGIN NOBYPASSRLS;
  END IF;
END $$;
GRANT USAGE ON SCHEMA directory TO tenant_lookup;
GRANT SELECT (id, name, region, slug, status) ON directory.tenants TO tenant_lookup;
DROP POLICY IF EXISTS tenants_lookup ON directory.tenants;
CREATE POLICY tenants_lookup ON directory.tenants FOR SELECT TO tenant_lookup USING (true);
-- Login-role membership so the lookup pool can SET ROLE tenant_lookup
-- (mirrors the 000008 tenant_app/system_batch membership pattern). tenant_login
-- is created by 000008.
GRANT tenant_lookup TO tenant_login;
