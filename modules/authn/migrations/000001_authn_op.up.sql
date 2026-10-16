-- D016 M2.1: OIDC OP core state (schema: authn). Idempotent by STRUCTURE rule 8.
CREATE SCHEMA IF NOT EXISTS authn;

-- Roles: created defensively so this migration replays standalone (mirror 000001 dir).
DO $$ BEGIN
  IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname='tenant_app')  THEN CREATE ROLE tenant_app  NOLOGIN NOBYPASSRLS; END IF;
  IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname='system_batch') THEN CREATE ROLE system_batch NOLOGIN BYPASSRLS;  END IF;
END $$;

CREATE TABLE IF NOT EXISTS authn.clients (
  tenant_id           text NOT NULL CHECK (tenant_id <> ''),
  region              text NOT NULL,
  client_id           text NOT NULL,
  secret_hash         text,
  app_type            text NOT NULL CHECK (app_type IN ('web','native','spa')),
  redirect_uris       text[] NOT NULL DEFAULT '{}',
  post_logout_uris    text[] NOT NULL DEFAULT '{}',
  grant_types         text[] NOT NULL DEFAULT '{authorization_code,refresh_token}',
  response_types      text[] NOT NULL DEFAULT '{code}',
  scopes              text[] NOT NULL DEFAULT '{openid,profile,email,offline_access}',
  access_token_type   text NOT NULL DEFAULT 'opaque' CHECK (access_token_type IN ('opaque','jwt')),
  id_token_signed_alg text NOT NULL DEFAULT 'EdDSA',
  -- JOSE metadata (§7.14): declared per client; validated subset of authn.tenant_token_policy (fail closed).
  id_token_format        text NOT NULL DEFAULT 'jws' CHECK (id_token_format IN ('jws','jwe')),
  id_token_encrypted_alg text,
  id_token_encryption_enc text,
  userinfo_signed_alg    text,
  userinfo_encrypted_alg text,
  userinfo_encryption_enc text,
  created_at          timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (tenant_id, client_id),
  CONSTRAINT clients_public_no_secret CHECK (app_type NOT IN ('web') OR secret_hash IS NOT NULL),
  CONSTRAINT clients_spa_no_secret    CHECK (app_type NOT IN ('spa','native') OR secret_hash IS NULL)
);

CREATE TABLE IF NOT EXISTS authn.auth_requests (
  tenant_id             text NOT NULL CHECK (tenant_id <> ''),
  region                text NOT NULL,
  id                    text PRIMARY KEY,
  client_id             text NOT NULL,
  subject               text,
  scopes                text[] NOT NULL DEFAULT '{}',
  response_type         text NOT NULL,
  redirect_uri          text NOT NULL,
  state                 text,
  nonce                 text,
  code_challenge        text,
  code_challenge_method text,
  prompt                text,
  max_age               integer,
  amr                   text[] NOT NULL DEFAULT '{}',   -- ["pwd","otp",...] set by our login handler
  acr                   text,                            -- requested/achieved ACR; NULL => default
  auth_time             timestamptz,                     -- when the human last authenticated
  done                  boolean NOT NULL DEFAULT false,
  created_at            timestamptz NOT NULL DEFAULT now(),
  expires_at            timestamptz NOT NULL,
  CONSTRAINT auth_requests_pkce CHECK (code_challenge_method IS NULL OR code_challenge_method = 'S256'),
  -- M1.6/ADR-002 pattern: RI checks bypass RLS, so any child FK must be
  -- tenant-inclusive and the parent must expose (tenant_id, id).
  CONSTRAINT auth_requests_tenant_id UNIQUE (tenant_id, id)
);
CREATE INDEX IF NOT EXISTS ix_auth_requests_tenant_client ON authn.auth_requests (tenant_id, client_id);
CREATE INDEX IF NOT EXISTS ix_auth_requests_expires_at    ON authn.auth_requests (expires_at);

CREATE TABLE IF NOT EXISTS authn.auth_codes (
  tenant_id       text NOT NULL CHECK (tenant_id <> ''),
  region          text NOT NULL,
  code            text PRIMARY KEY,
  auth_request_id text NOT NULL,
  client_id       text NOT NULL,
  subject         text NOT NULL,
  expires_at      timestamptz NOT NULL,
  used            boolean NOT NULL DEFAULT false,
  -- tenant-inclusive FK (M1.6/ADR-002): RI bypasses RLS, so the FK carries
  -- tenant_id and the parent exposes UNIQUE (tenant_id, id).
  CONSTRAINT auth_codes_auth_request_fk
    FOREIGN KEY (tenant_id, auth_request_id)
    REFERENCES authn.auth_requests (tenant_id, id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS ix_auth_codes_tenant ON authn.auth_codes (tenant_id);

CREATE TABLE IF NOT EXISTS authn.access_tokens (
  tenant_id  text NOT NULL CHECK (tenant_id <> ''),
  region     text NOT NULL,
  id         text PRIMARY KEY,
  client_id  text NOT NULL,
  subject    text NOT NULL,
  scopes     text[] NOT NULL DEFAULT '{}',
  audience   text[] NOT NULL DEFAULT '{}',
  issued_at  timestamptz NOT NULL DEFAULT now(),
  expiration timestamptz NOT NULL,
  revoked    boolean NOT NULL DEFAULT false
);
CREATE INDEX IF NOT EXISTS ix_access_tokens_tenant_subject ON authn.access_tokens (tenant_id, subject);
CREATE INDEX IF NOT EXISTS ix_access_tokens_expiration      ON authn.access_tokens (expiration);

CREATE TABLE IF NOT EXISTS authn.refresh_tokens (
  tenant_id       text NOT NULL CHECK (tenant_id <> ''),
  region          text NOT NULL,
  id              text PRIMARY KEY,
  client_id       text NOT NULL,
  subject         text NOT NULL,
  auth_time       timestamptz NOT NULL,
  scopes          text[] NOT NULL DEFAULT '{}',
  audience        text[] NOT NULL DEFAULT '{}',
  amr             text[] NOT NULL DEFAULT '{}',
  expiration      timestamptz NOT NULL,
  idle_expiration timestamptz,
  parent_id       text,
  revoked         boolean NOT NULL DEFAULT false
);
CREATE INDEX IF NOT EXISTS ix_refresh_tokens_tenant_subject ON authn.refresh_tokens (tenant_id, subject);
CREATE INDEX IF NOT EXISTS ix_refresh_tokens_expiration      ON authn.refresh_tokens (expiration);

CREATE TABLE IF NOT EXISTS authn.signing_keys (
  tenant_id    text NOT NULL CHECK (tenant_id <> ''),
  region       text NOT NULL,
  kid          text NOT NULL,                    -- tenant-unique: t{tenant}-{uuidv7}
  algorithm    text NOT NULL CHECK (algorithm IN ('EdDSA','RS256','RS384','RS512','ES256','ES384','ES512')),
  private_jwk  text NOT NULL,                    -- JWK, AES-256-GCM encrypted at rest
  public_jwk   text NOT NULL,                    -- JWK, plaintext
  state        text NOT NULL DEFAULT 'active' CHECK (state IN ('active','next','retiring','retired')),
  created_at   timestamptz NOT NULL DEFAULT now(),
  retire_after timestamptz,
  PRIMARY KEY (tenant_id, kid)
);
CREATE INDEX IF NOT EXISTS ix_signing_keys_state ON authn.signing_keys (tenant_id, state);

-- Per-tenant token/crypto policy (§7.14). One row per tenant; absent => secure defaults in code.
CREATE TABLE IF NOT EXISTS authn.tenant_token_policy (
  tenant_id           text PRIMARY KEY CHECK (tenant_id <> ''),
  region              text NOT NULL,
  compliance_profile  text NOT NULL DEFAULT 'default',  -- global model, design 017 (Q12)
  jws_algs            text[] NOT NULL DEFAULT '{EdDSA,RS256,ES256}',
  jwe_algs            text[] NOT NULL DEFAULT '{}',      -- empty in M2.1 (JWE phased)
  jwe_encs            text[] NOT NULL DEFAULT '{}',
  id_token_format     text NOT NULL DEFAULT 'jws' CHECK (id_token_format IN ('jws','jwe')),
  access_token_format text NOT NULL DEFAULT 'opaque' CHECK (access_token_format IN ('opaque','jwt')),
  updated_at          timestamptz NOT NULL DEFAULT now()
);

-- RLS: FORCE + drop-then-create tenant policy per table.
DO $$
DECLARE t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['clients','auth_requests','auth_codes','access_tokens','refresh_tokens','signing_keys','tenant_token_policy'] LOOP
    EXECUTE format('ALTER TABLE authn.%I ENABLE ROW LEVEL SECURITY', t);
    EXECUTE format('ALTER TABLE authn.%I FORCE  ROW LEVEL SECURITY', t);
    EXECUTE format('DROP POLICY IF EXISTS %I ON authn.%I', t||'_tenant', t);
    EXECUTE format('CREATE POLICY %I ON authn.%I USING (tenant_id = current_setting(''app.tenant_id'', true)) WITH CHECK (tenant_id = current_setting(''app.tenant_id'', true))', t||'_tenant', t);
  END LOOP;
END $$;

-- Grants: least privilege (request path DML on OP state; SELECT-only on registry/keys).
GRANT USAGE ON SCHEMA authn TO tenant_app, system_batch;
GRANT SELECT, INSERT, UPDATE, DELETE ON
  authn.auth_requests, authn.auth_codes, authn.access_tokens, authn.refresh_tokens TO tenant_app;
GRANT SELECT ON authn.clients, authn.signing_keys, authn.tenant_token_policy TO tenant_app;
GRANT ALL ON
  authn.clients, authn.auth_requests, authn.auth_codes, authn.access_tokens,
  authn.refresh_tokens, authn.signing_keys, authn.tenant_token_policy TO system_batch;
