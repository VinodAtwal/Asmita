-- D026 M2.3: WebAuthn/passkey credential store + server-side ceremony state.
-- Schema authn; roles exist from 000001. Idempotent by STRUCTURE rule 8.
-- Column set follows the go-webauthn v0.18.2 "Storage" guidance (explicit per-field).
--
-- Migration-numbering note (D026 M2.3 / 026 §8.1 #3): the seam widening adds
-- `authn.sessions.acr`; it is folded into this same migration rather than a
-- separate 000004 because nothing has run 000003 yet (no applied version exists
-- between M2.2 and M2.3), so both changes land as one replayable step.

-- 026 §8.1 #3: sessions now carry the acr (the assurance context the OP
-- authenticated to), mirroring authn.auth_requests.acr.
ALTER TABLE authn.sessions ADD COLUMN IF NOT EXISTS acr text;

-- Per-user WebAuthn handle: one row per (tenant, rp_id, subject). The handle is
-- the opaque User.WebAuthnID exchanged with authenticators and MUST be stable
-- for the account's lifetime (library requirement); it is stored once per user.
CREATE TABLE IF NOT EXISTS authn.webauthn_users (
  tenant_id   text NOT NULL CHECK (tenant_id <> ''),
  region      text NOT NULL,
  id          text NOT NULL,                       -- uuidv7 (internal PK)
  rp_id       text NOT NULL CHECK (rp_id <> ''),   -- scoping RP ID (026a)
  subject     text NOT NULL CHECK (subject <> ''), -- directory user (opaque)
  handle      bytea NOT NULL,                      -- User.WebAuthnID; stable per (rp_id,subject)
  created_at  timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (tenant_id, id),
  CONSTRAINT webauthn_users_subject_uniq UNIQUE (tenant_id, rp_id, subject),
  CONSTRAINT webauthn_users_handle_uniq  UNIQUE (tenant_id, rp_id, handle)
);
CREATE INDEX IF NOT EXISTS ix_webauthn_users_subject ON authn.webauthn_users (tenant_id, subject);

CREATE TABLE IF NOT EXISTS authn.webauthn_credentials (
  tenant_id         text NOT NULL CHECK (tenant_id <> ''),
  region            text NOT NULL,
  id                text NOT NULL,                 -- uuidv7 (internal PK)
  rp_id             text NOT NULL CHECK (rp_id <> ''),
  subject           text NOT NULL CHECK (subject <> ''),
  credential_id     bytea NOT NULL,                -- Credential.ID (authenticator)
  public_key        bytea NOT NULL,                -- Credential.PublicKey
  attestation_type  text NOT NULL DEFAULT 'none',  -- Credential.AttestationType
  attestation_format text NOT NULL DEFAULT '',     -- Credential.AttestationFormat
  attestation       bytea,                          -- raw object; NULL when type=none (D6)
  transport         text NOT NULL DEFAULT '',      -- comma-separated: usb,nfc,ble,internal,hybrid
  discoverable      boolean NOT NULL DEFAULT false,-- credProps.rk result: resident/discoverable
  aaguid            bytea,                          -- Authenticator.AAGUID (always stored, D6)
  sign_count        bigint NOT NULL DEFAULT 0,      -- Authenticator.SignCount (D5)
  clone_warning     boolean NOT NULL DEFAULT false,-- Authenticator.CloneWarning (D5)
  attachment        text NOT NULL DEFAULT '',      -- Authenticator.Attachment (platform|cross-platform)
  flags             bytea NOT NULL DEFAULT '\x00', -- CredentialFlags.ProtocolValue (one octet)
  user_present      boolean NOT NULL DEFAULT false,-- Flags.UserPresent
  user_verified     boolean NOT NULL DEFAULT false,-- uvInitialized; only advances false->true (D5/D7)
  backup_eligible   boolean NOT NULL DEFAULT false,-- Flags.BackupEligible
  backup_state      boolean NOT NULL DEFAULT false,-- Flags.BackupState
  extensions        bytea,                          -- durable extension results (credProps), NULL ok
  created_at        timestamptz NOT NULL DEFAULT now(),
  last_used_at      timestamptz,
  PRIMARY KEY (tenant_id, id),
  -- Scoping key (D2/026a): a credential is unique within its RP scope.
  CONSTRAINT webauthn_credentials_kid_uniq UNIQUE (tenant_id, rp_id, credential_id)
  -- NOTE (self-grill S3): NO CHECK on attestation_type/attestation_format. In
  -- go-webauthn >= v0.17 these are version-coupled strings (AttestationType was
  -- split from AttestationFormat; the library ships IsAttestationFormatString to
  -- migrate old rows), so a hard DB enum would break on a library bump. They are
  -- validated in Go (model.go) against the pinned library's values instead.
);
CREATE INDEX IF NOT EXISTS ix_webauthn_credentials_subject ON authn.webauthn_credentials (tenant_id, subject);

-- Server-side ceremony state (D3): the challenge + reconstructed SessionData,
-- single-use, short-lived, RP-ID-bound. This is a work queue, not a record.
CREATE TABLE IF NOT EXISTS authn.webauthn_ceremonies (
  tenant_id   text NOT NULL CHECK (tenant_id <> ''),
  region      text NOT NULL,
  id          text NOT NULL,                       -- uuidv7
  challenge   bytea NOT NULL,                      -- raw challenge bytes (also unique below)
  rp_id       text NOT NULL CHECK (rp_id <> ''),
  subject     text NOT NULL DEFAULT '',            -- bound user (empty for discoverable begin)
  kind        text NOT NULL CHECK (kind IN ('registration','authentication')),
  session_data bytea NOT NULL,                     -- go-webauthn SessionData (json or msgpack)
  created_at  timestamptz NOT NULL DEFAULT now(),
  expires_at  timestamptz NOT NULL,
  PRIMARY KEY (tenant_id, id),
  CONSTRAINT webauthn_ceremonies_challenge_uniq UNIQUE (tenant_id, challenge)
);
CREATE INDEX IF NOT EXISTS ix_webauthn_ceremonies_expires ON authn.webauthn_ceremonies (expires_at);

-- 026c §8.1 #4: bind a login ceremony to the live pending authorization request
-- it was begun for, so finish completes the *bound* request (never a client-supplied
-- id). Empty for registration ceremonies. Idempotent ALTER (STRUCTURE rule 8);
-- forward-only within the M2.3 design set (no prior deployment runs 000003).
ALTER TABLE authn.webauthn_ceremonies ADD COLUMN IF NOT EXISTS auth_request_id text NOT NULL DEFAULT '';

-- RLS: FORCE, tenant-scoped, one policy per table (mirrors 000002).
DO $$
DECLARE t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['webauthn_users','webauthn_credentials','webauthn_ceremonies'] LOOP
    EXECUTE format('ALTER TABLE authn.%I ENABLE ROW LEVEL SECURITY', t);
    EXECUTE format('ALTER TABLE authn.%I FORCE  ROW LEVEL SECURITY', t);
    EXECUTE format('DROP POLICY IF EXISTS %I ON authn.%I', t||'_tenant', t);
    EXECUTE format('CREATE POLICY %I ON authn.%I USING (tenant_id = current_setting(''app.tenant_id'', true)) WITH CHECK (tenant_id = current_setting(''app.tenant_id'', true))', t||'_tenant', t);
  END LOOP;
END $$;

-- Grants: the tenant_app role gets DML only (no DDL) on the new tables.
GRANT SELECT, INSERT, UPDATE, DELETE ON authn.webauthn_users       TO tenant_app;
GRANT SELECT, INSERT, UPDATE, DELETE ON authn.webauthn_credentials TO tenant_app;
GRANT SELECT, INSERT, UPDATE, DELETE ON authn.webauthn_ceremonies  TO tenant_app;
-- The ceremony reaper runs on the system_batch pool (mirrors StartSessionMaintenance),
-- so system_batch needs full DML on the ceremony queue. Users/credentials are
-- request-path only, but grant ALL there too for the bulk-purge/account-deletion seam.
GRANT ALL ON authn.webauthn_ceremonies TO system_batch;
GRANT ALL ON authn.webauthn_users, authn.webauthn_credentials TO system_batch;
