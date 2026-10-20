-- Drop the session state, KEEP the authn schema + cluster roles (mirrors 000001 down).
DROP TABLE IF EXISTS authn.session_devices;
DROP TABLE IF EXISTS authn.jwt_denylist;
DROP TABLE IF EXISTS authn.session_clients;
DROP TABLE IF EXISTS authn.grants;
DROP TABLE IF EXISTS authn.sessions;
ALTER TABLE authn.clients          DROP COLUMN IF EXISTS backchannel_logout_uri;
ALTER TABLE authn.access_tokens  DROP COLUMN IF EXISTS token_type;
ALTER TABLE authn.access_tokens  DROP COLUMN IF EXISTS session_id;
ALTER TABLE authn.auth_requests  DROP COLUMN IF EXISTS session_id;
ALTER TABLE authn.refresh_tokens
  DROP COLUMN IF EXISTS session_id,
  DROP COLUMN IF EXISTS family_id,
  DROP COLUMN IF EXISTS generation,
  DROP COLUMN IF EXISTS consumed_at,
  DROP COLUMN IF EXISTS first_used_at,
  DROP COLUMN IF EXISTS used_times;
-- MJ-5: restore the 000001 scalar projection (set -> single format; operational formats were
-- single-valued before M2.2, so narrowing is lossless for existing rows).
ALTER TABLE authn.tenant_token_policy DROP CONSTRAINT IF EXISTS tenant_token_policy_format_values;
-- Drop the array default first: Postgres refuses to auto-cast it back to text.
ALTER TABLE authn.tenant_token_policy ALTER COLUMN access_token_format DROP DEFAULT;
-- Guarded narrowing (mirror of up; re-running would subscript a scalar `text` and error).
DO $$
BEGIN
  IF (SELECT data_type FROM information_schema.columns
        WHERE table_schema='authn' AND table_name='tenant_token_policy'
          AND column_name='access_token_format') = 'ARRAY' THEN
    ALTER TABLE authn.tenant_token_policy
      ALTER COLUMN access_token_format TYPE text USING access_token_format[1];
  END IF;
END $$;
ALTER TABLE authn.tenant_token_policy
  ALTER COLUMN access_token_format SET DEFAULT 'opaque';
ALTER TABLE authn.tenant_token_policy DROP CONSTRAINT IF EXISTS tenant_token_policy_access_token_format_check;
ALTER TABLE authn.tenant_token_policy ADD CONSTRAINT tenant_token_policy_access_token_format_check
  CHECK (access_token_format IN ('opaque','jwt'));
