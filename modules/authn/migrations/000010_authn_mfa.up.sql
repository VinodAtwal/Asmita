-- 032d D1/D3: (a) converge every already-applied DB on the corrected MFA shape
-- (dev recorded 000004 before the rewrite; drop-then-create is idempotent and
-- both tables are pre-production); (b) add the enrolment-interposition steps.
DROP TABLE IF EXISTS authn.backup_codes;
DROP TABLE IF EXISTS authn.totp_secrets;

CREATE TABLE IF NOT EXISTS authn.totp_secrets (
  tenant_id     text NOT NULL CHECK (tenant_id <> ''),
  region        text NOT NULL,
  user_id       text NOT NULL CHECK (user_id <> ''),
  secret_encrypted text NOT NULL,
  verified_at   timestamptz,
  created_at    timestamptz NOT NULL DEFAULT now(),
  updated_at    timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (tenant_id, user_id)
);

CREATE TABLE IF NOT EXISTS authn.backup_codes (
  id        uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id text NOT NULL CHECK (tenant_id <> ''),
  region    text NOT NULL,
  user_id   text NOT NULL CHECK (user_id <> ''),
  code_hash text NOT NULL,
  used_at   timestamptz,
  created_at timestamptz NOT NULL DEFAULT now()
);

CREATE UNIQUE INDEX IF NOT EXISTS ux_totp_secrets_verified
  ON authn.totp_secrets (tenant_id, user_id) WHERE verified_at IS NOT NULL;
CREATE INDEX IF NOT EXISTS ix_backup_codes_active
  ON authn.backup_codes (tenant_id, user_id) WHERE used_at IS NULL;

DO $$
DECLARE t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['totp_secrets','backup_codes'] LOOP
    EXECUTE format('ALTER TABLE authn.%I ENABLE ROW LEVEL SECURITY', t);
    EXECUTE format('ALTER TABLE authn.%I FORCE ROW LEVEL SECURITY', t);
    EXECUTE format('DROP POLICY IF EXISTS %I ON authn.%I', t||'_tenant', t);
    EXECUTE format('CREATE POLICY %I ON authn.%I USING (tenant_id = current_setting(''app.tenant_id'', true)) WITH CHECK (tenant_id = current_setting(''app.tenant_id'', true))', t||'_tenant', t);
  END LOOP;
END $$;

GRANT SELECT, INSERT, UPDATE, DELETE ON authn.totp_secrets  TO tenant_app;
GRANT SELECT, INSERT, UPDATE, DELETE ON authn.backup_codes  TO tenant_app;
GRANT SELECT, INSERT, UPDATE, DELETE ON authn.totp_secrets  TO system_batch;
GRANT SELECT, INSERT, UPDATE, DELETE ON authn.backup_codes  TO system_batch;

-- enrolment steps for the A9/A10 interposition (032d D3; drop-then-add, the
-- 000009 pattern — constraints have no CREATE OR REPLACE)
ALTER TABLE authn.auth_requests DROP CONSTRAINT IF EXISTS auth_requests_step_check;
ALTER TABLE authn.auth_requests
  ADD CONSTRAINT auth_requests_step_check
  CHECK (step IN ('identifier', 'credential', 'mfa', 'enrol_totp', 'enrol_codes', 'consent', 'done'));
