-- D023 M2.2: first-class sessions + device metadata + connected-app grants + JWT denylist.
-- Schema authn; roles exist from 000001. Idempotent by STRUCTURE rule 8.

CREATE TABLE IF NOT EXISTS authn.sessions (
  tenant_id        text NOT NULL CHECK (tenant_id <> ''),
  region           text NOT NULL,
  id               text PRIMARY KEY,                        -- server-minted uuidv7 (the sid)
  subject          text NOT NULL,
  client_id        text NOT NULL,                           -- first/primary client
  active           boolean NOT NULL DEFAULT true,
  authenticated_at timestamptz NOT NULL,
  issued_at        timestamptz NOT NULL DEFAULT now(),
  last_active_at   timestamptz NOT NULL DEFAULT now(),
  idle_expires_at  timestamptz NOT NULL,
  expires_at       timestamptz NOT NULL,                    -- absolute; never extended by rotation
  aal              smallint NOT NULL DEFAULT 1,
  amr              text[] NOT NULL DEFAULT '{}',
  auth_method      text NOT NULL DEFAULT 'pwd',
  remember_me      boolean NOT NULL DEFAULT false,
  ended_at         timestamptz,
  end_reason       text CHECK (end_reason IS NULL OR end_reason IN ('logout','revoked','expired','reuse_detected','admin')),
  version          integer NOT NULL DEFAULT 0,              -- optimistic CAS for rotations/touch
  CONSTRAINT sessions_tenant_id UNIQUE (tenant_id, id)      -- composite-FK parent (ADR 002)
);
CREATE INDEX IF NOT EXISTS ix_sessions_subject_active ON authn.sessions (tenant_id, subject, active);
CREATE INDEX IF NOT EXISTS ix_sessions_expires_at     ON authn.sessions (expires_at);
CREATE INDEX IF NOT EXISTS ix_sessions_idle_expires   ON authn.sessions (idle_expires_at);

CREATE TABLE IF NOT EXISTS authn.session_devices (
  tenant_id        text NOT NULL CHECK (tenant_id <> ''),
  region           text NOT NULL,
  session_id       text NOT NULL,
  ua_family        text,
  ua_version       text,
  os_family        text,
  os_version       text,
  device_type      text,
  browser          text,
  is_mobile        boolean,
  raw_ua_hash      text,                                    -- hash only; never raw UA
  ip_address       text,                                    -- PII; purged with location
  location_country text,                                    -- PII; approximate
  location_city    text,                                    -- PII; approximate
  location_source  text CHECK (location_source IS NULL OR location_source IN ('cdn_header','geoip')),
  first_seen_at    timestamptz NOT NULL DEFAULT now(),
  last_seen_at     timestamptz NOT NULL DEFAULT now(),
  pii_purged_at    timestamptz,
  PRIMARY KEY (tenant_id, session_id),
  CONSTRAINT session_devices_session_fk
    FOREIGN KEY (tenant_id, session_id) REFERENCES authn.sessions (tenant_id, id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS authn.session_clients (
  tenant_id   text NOT NULL CHECK (tenant_id <> ''),
  region      text NOT NULL,
  session_id  text NOT NULL,
  client_id   text NOT NULL,
  granted_at  timestamptz NOT NULL DEFAULT now(),
  last_seen_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (tenant_id, session_id, client_id),
  CONSTRAINT session_clients_session_fk
    FOREIGN KEY (tenant_id, session_id) REFERENCES authn.sessions (tenant_id, id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS ix_session_clients_client ON authn.session_clients (tenant_id, client_id);

CREATE TABLE IF NOT EXISTS authn.grants (
  tenant_id     text NOT NULL CHECK (tenant_id <> ''),
  region        text NOT NULL,
  id            text PRIMARY KEY,                           -- uuidv7
  subject       text NOT NULL,
  client_id     text NOT NULL,
  session_id    text,                                       -- session that first authorised (nullable)
  scopes        text[] NOT NULL DEFAULT '{}',
  authorized_at timestamptz NOT NULL DEFAULT now(),
  last_used_at  timestamptz,
  revoked       boolean NOT NULL DEFAULT false,
  revoked_at    timestamptz,
  CONSTRAINT grants_tenant_id UNIQUE (tenant_id, id),
  CONSTRAINT grants_subject_client UNIQUE (tenant_id, subject, client_id)
);
CREATE INDEX IF NOT EXISTS ix_grants_subject ON authn.grants (tenant_id, subject, revoked);

CREATE TABLE IF NOT EXISTS authn.jwt_denylist (
  tenant_id  text NOT NULL CHECK (tenant_id <> ''),
  region     text NOT NULL,
  jti        text NOT NULL,
  subject    text,
  expires_at timestamptz NOT NULL,
  revoked_at timestamptz NOT NULL DEFAULT now(),
  reason     text,
  PRIMARY KEY (tenant_id, jti)
);
CREATE INDEX IF NOT EXISTS ix_jwt_denylist_expires ON authn.jwt_denylist (expires_at);

-- Client-side back-channel logout registration (semantics owned by 023c).
ALTER TABLE authn.clients ADD COLUMN IF NOT EXISTS backchannel_logout_uri text;

-- Record the minted access-token format so revocation can decide on denylisting (023d).
ALTER TABLE authn.access_tokens ADD COLUMN IF NOT EXISTS token_type text NOT NULL DEFAULT 'opaque'
  CHECK (token_type IN ('opaque','jwt'));

-- MJ-5 / parent §8.1 #6: the tenant's allowed access-token format becomes a SET ⊆ {opaque,jwt}
-- (was a scalar text CHECK (… IN ('opaque','jwt')) in 000001). `authn.tenant_token_policy` is the
-- projection of the `017` registry key `authn.token.access_token_format`; the registry already
-- decodes string sets (libs/tenantconfig Strings s), so only the projection column + Go types change.
-- Idempotent: drop the 000001 scalar CHECK, widen to text[], re-add a set CHECK + non-empty guard.
ALTER TABLE authn.tenant_token_policy DROP CONSTRAINT IF EXISTS tenant_token_policy_access_token_format_check;
-- The old scalar default has to go first: Postgres refuses to auto-cast
-- 'opaque' to text[] when the column is widened (the same refusal undoes this
-- on down). DROP DEFAULT is idempotent.
ALTER TABLE authn.tenant_token_policy ALTER COLUMN access_token_format DROP DEFAULT;
-- Guarded type change (round-3 m1): re-running `ARRAY[access_token_format]` on an already-`text[]`
-- column would build a 2-D array and corrupt the data, so only widen when the column is still `text`.
DO $$
BEGIN
  IF (SELECT data_type FROM information_schema.columns
        WHERE table_schema='authn' AND table_name='tenant_token_policy'
          AND column_name='access_token_format') = 'text' THEN
    ALTER TABLE authn.tenant_token_policy
      ALTER COLUMN access_token_format TYPE text[] USING ARRAY[access_token_format];
  END IF;
END $$;
ALTER TABLE authn.tenant_token_policy
  ALTER COLUMN access_token_format SET DEFAULT ARRAY['opaque']::text[];
-- Re-add the value + non-empty constraints (idempotent drop-then-create).
ALTER TABLE authn.tenant_token_policy DROP CONSTRAINT IF EXISTS tenant_token_policy_format_values;
ALTER TABLE authn.tenant_token_policy ADD CONSTRAINT tenant_token_policy_format_values
  CHECK (access_token_format <@ ARRAY['opaque','jwt']::text[] AND array_length(access_token_format,1) >= 1);

-- Link tokens to their session; add refresh lineage columns (semantics owned by 023b).
ALTER TABLE authn.access_tokens  ADD COLUMN IF NOT EXISTS session_id text;
ALTER TABLE authn.refresh_tokens ADD COLUMN IF NOT EXISTS session_id   text;

-- Bind the pending auth request to the session created during login, so the code
-- exchange (CreateAccessAndRefreshTokens) can link tokens to it (critic B5).
ALTER TABLE authn.auth_requests ADD COLUMN IF NOT EXISTS session_id text;

ALTER TABLE authn.refresh_tokens ADD COLUMN IF NOT EXISTS family_id    text;
ALTER TABLE authn.refresh_tokens ADD COLUMN IF NOT EXISTS generation   integer NOT NULL DEFAULT 0;
ALTER TABLE authn.refresh_tokens ADD COLUMN IF NOT EXISTS consumed_at  timestamptz;
ALTER TABLE authn.refresh_tokens ADD COLUMN IF NOT EXISTS first_used_at timestamptz;
ALTER TABLE authn.refresh_tokens ADD COLUMN IF NOT EXISTS used_times   integer NOT NULL DEFAULT 0;
CREATE INDEX IF NOT EXISTS ix_access_tokens_session  ON authn.access_tokens (tenant_id, session_id);
CREATE INDEX IF NOT EXISTS ix_refresh_tokens_session ON authn.refresh_tokens (tenant_id, session_id);
CREATE INDEX IF NOT EXISTS ix_refresh_tokens_family  ON authn.refresh_tokens (tenant_id, family_id);

-- RLS: FORCE + drop-then-create tenant policy on every new table.
DO $$
DECLARE t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['sessions','session_devices','session_clients','grants','jwt_denylist'] LOOP
    EXECUTE format('ALTER TABLE authn.%I ENABLE ROW LEVEL SECURITY', t);
    EXECUTE format('ALTER TABLE authn.%I FORCE  ROW LEVEL SECURITY', t);
    EXECUTE format('DROP POLICY IF EXISTS %I ON authn.%I', t||'_tenant', t);
    EXECUTE format('CREATE POLICY %I ON authn.%I USING (tenant_id = current_setting(''app.tenant_id'', true)) WITH CHECK (tenant_id = current_setting(''app.tenant_id'', true))', t||'_tenant', t);
  END LOOP;
END $$;

-- Grants: least privilege (request path DML on session state; denylist insert/delete only).
GRANT SELECT, INSERT, UPDATE, DELETE ON authn.sessions, authn.session_devices, authn.session_clients, authn.grants TO tenant_app;
GRANT SELECT, INSERT, DELETE ON authn.jwt_denylist TO tenant_app;
GRANT ALL ON authn.sessions, authn.session_devices, authn.session_clients, authn.grants, authn.jwt_denylist TO system_batch;
