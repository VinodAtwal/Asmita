-- D031 M2.6: SAML Service Provider — per-tenant IdP configuration.
-- Schema authn; roles exist from 000001. Idempotent by STRUCTURE rule 8.
-- tenant_id is text (not uuid) to match every other authn table: the tenant
-- identifier is a slug, and a uuid column would make the RLS policy comparison
-- against current_setting('app.tenant_id') always false.

CREATE TABLE IF NOT EXISTS authn.saml_idps (
  tenant_id             text NOT NULL CHECK (tenant_id <> ''),
  region                text NOT NULL,
  id                    text PRIMARY KEY,
  entity_id             text NOT NULL,
  metadata_url          text,
  metadata_xml          bytea,
  certificate_pem       text,
  sso_url               text NOT NULL,
  name_id_format        text NOT NULL DEFAULT 'unspecified',
  signature_algorithms  text[] NOT NULL DEFAULT '{http://www.w3.org/2001/04/xmldsig-more#rsa-sha256}',
  attribute_mapping     jsonb NOT NULL DEFAULT '{}'::jsonb,
  idp_initiated_enabled boolean NOT NULL DEFAULT false,
  enabled               boolean NOT NULL DEFAULT false,
  created_at            timestamptz NOT NULL DEFAULT now(),
  updated_at            timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT saml_idps_tenant_id     UNIQUE (tenant_id, id),
  CONSTRAINT saml_idps_tenant_entity UNIQUE (tenant_id, entity_id)
);

CREATE INDEX IF NOT EXISTS ix_saml_idps_tenant_enabled
  ON authn.saml_idps (tenant_id) WHERE enabled = true;

-- RLS: FORCE, tenant-scoped, one policy per table (mirrors 000003).
DO $$
DECLARE t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['saml_idps'] LOOP
    EXECUTE format('ALTER TABLE authn.%I ENABLE ROW LEVEL SECURITY', t);
    EXECUTE format('ALTER TABLE authn.%I FORCE  ROW LEVEL SECURITY', t);
    EXECUTE format('DROP POLICY IF EXISTS %I ON authn.%I', t||'_tenant', t);
    EXECUTE format('CREATE POLICY %I ON authn.%I USING (tenant_id = current_setting(''app.tenant_id'', true)) WITH CHECK (tenant_id = current_setting(''app.tenant_id'', true))', t||'_tenant', t);
  END LOOP;
END $$;

-- Grants: tenant_app gets request-path DML; system_batch gets ALL for the
-- admin/purge path (mirrors webauthn_users).
GRANT SELECT, INSERT, UPDATE, DELETE ON authn.saml_idps TO tenant_app;
GRANT ALL ON authn.saml_idps TO system_batch;
