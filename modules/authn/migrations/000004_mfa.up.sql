-- M2.4: TOTP MFA and backup codes (corrected 032d D1: text tenant_id + region
-- + FORCE RLS + grants + idempotent — replaces the uuid/no-RLS original; see
-- research 2026-10-22 R4.1. Already-applied DBs converge via 000010.)
DROP TABLE IF EXISTS authn.backup_codes;
DROP TABLE IF EXISTS authn.totp_secrets;   -- drop-then-create (rule 11: objects w/o CREATE OR REPLACE)

CREATE TABLE IF NOT EXISTS authn.totp_secrets (
  tenant_id     text NOT NULL CHECK (tenant_id <> ''),
  region        text NOT NULL,
  user_id       text NOT NULL CHECK (user_id <> ''),   -- directory subject (opaque); no cross-schema FK (rule 2 / ADR 002)
  secret_encrypted text NOT NULL,                      -- keystore AES-GCM seal (032d D7); plaintext never stored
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
  code_hash text NOT NULL,                             -- argon2 PHC (032d D5)
  used_at   timestamptz,
  created_at timestamptz NOT NULL DEFAULT now()
);

-- invariants / lookups (all idempotent)
CREATE UNIQUE INDEX IF NOT EXISTS ux_totp_secrets_verified
  ON authn.totp_secrets (tenant_id, user_id) WHERE verified_at IS NOT NULL;
CREATE INDEX IF NOT EXISTS ix_backup_codes_active
  ON authn.backup_codes (tenant_id, user_id) WHERE used_at IS NULL;

-- RLS (matches 000003's DO-block style)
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
