-- D017: per-tenant capability/policy/compliance config (owner: directory). Idempotent.
-- NOTE: no FK to directory.tenants — tenants.id is uuid and every business table
-- carries tenant_id text with no FK (M1.2 convention); a text->uuid FK is invalid and
-- the (tenant_id,id) composite used by M1.6 is impossible on the namespace root.
CREATE TABLE IF NOT EXISTS directory.tenant_config (
  tenant_id       text PRIMARY KEY CHECK (tenant_id <> ''),
  region          text NOT NULL,
  residency       text NOT NULL DEFAULT 'global' CHECK (residency IN ('global','eu','us','ap')),
  profile         text NOT NULL DEFAULT 'default',
  profile_version integer NOT NULL DEFAULT 1,
  capabilities    jsonb NOT NULL DEFAULT '{}'::jsonb,
  policies        jsonb NOT NULL DEFAULT '{}'::jsonb,
  version         bigint NOT NULL DEFAULT 1,
  updated_at      timestamptz NOT NULL DEFAULT now(),
  updated_by      text
);

-- Append-only config diff history (M6 evidence + console diff).
CREATE TABLE IF NOT EXISTS directory.tenant_config_history (
  tenant_id   text NOT NULL CHECK (tenant_id <> ''),
  region      text NOT NULL,
  version     bigint NOT NULL,
  changed_keys text[] NOT NULL DEFAULT '{}',
  before      jsonb,
  after       jsonb,
  actor       text,
  corr_id     text NOT NULL,
  recorded_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (tenant_id, version)
);

DO $$
DECLARE t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['tenant_config','tenant_config_history'] LOOP
    EXECUTE format('ALTER TABLE directory.%I ENABLE ROW LEVEL SECURITY', t);
    EXECUTE format('ALTER TABLE directory.%I FORCE  ROW LEVEL SECURITY', t);
    EXECUTE format('DROP POLICY IF EXISTS %I ON directory.%I', t||'_tenant', t);
    EXECUTE format('CREATE POLICY %I ON directory.%I USING (tenant_id = current_setting(''app.tenant_id'', true)) WITH CHECK (tenant_id = current_setting(''app.tenant_id'', true))', t||'_tenant', t);
  END LOOP;
END $$;

GRANT SELECT, INSERT, UPDATE ON directory.tenant_config TO tenant_app;
GRANT SELECT, INSERT ON directory.tenant_config_history TO tenant_app;   -- append-only
GRANT ALL ON directory.tenant_config, directory.tenant_config_history TO system_batch;
