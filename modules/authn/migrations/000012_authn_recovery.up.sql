-- 032eb §5: one-time, expiring password-recovery codes (A11/A12). Every
-- statement is idempotent (STRUCTURE rule 8); code_hash is an HMAC over the
-- tenant-scoped code (E13), so the row is never a plaintext token.

CREATE TABLE IF NOT EXISTS authn.recovery_codes (
  id         text PRIMARY KEY,                          -- server-minted uuidv7
  tenant_id  text NOT NULL CHECK (tenant_id <> ''),
  region     text NOT NULL,
  user_id    text NOT NULL CHECK (user_id <> ''),
  purpose    text    NOT NULL DEFAULT 'password_reset'
             CONSTRAINT recovery_codes_purpose_check
             CHECK (purpose IN ('password_reset')),
  code_hash  text    NOT NULL CHECK (code_hash <> ''),
  used_at    timestamptz,
  created_at timestamptz NOT NULL DEFAULT now(),
  expires_at timestamptz NOT NULL,
  CONSTRAINT recovery_codes_expiry_check CHECK (expires_at > created_at)
);

-- Issue supersedes: at most ONE live code per subject (structural, so two
-- concurrent A11 posts cannot leave two usable codes).
CREATE UNIQUE INDEX IF NOT EXISTS ux_recovery_codes_live
  ON authn.recovery_codes (tenant_id, user_id) WHERE used_at IS NULL;

-- A12 lookup: tenant-scoped, live codes only.
CREATE INDEX IF NOT EXISTS ix_recovery_codes_lookup
  ON authn.recovery_codes (tenant_id, code_hash) WHERE used_at IS NULL;

DO $$
DECLARE t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['recovery_codes'] LOOP
    EXECUTE format('ALTER TABLE authn.%I ENABLE ROW LEVEL SECURITY', t);
    EXECUTE format('ALTER TABLE authn.%I FORCE ROW LEVEL SECURITY', t);
    EXECUTE format('DROP POLICY IF EXISTS %I ON authn.%I', t||'_tenant', t);
    EXECUTE format('CREATE POLICY %I ON authn.%I USING (tenant_id = current_setting(''app.tenant_id'', true)) WITH CHECK (tenant_id = current_setting(''app.tenant_id'', true))', t||'_tenant', t);
  END LOOP;
END $$;

GRANT SELECT, INSERT, UPDATE, DELETE ON authn.recovery_codes TO tenant_app;
GRANT SELECT, INSERT, UPDATE, DELETE ON authn.recovery_codes TO system_batch;
