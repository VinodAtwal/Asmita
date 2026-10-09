-- D011 M1.4 (APPROVED): credentials + typed identifiers + per-tenant auth
-- policy columns. Idempotent by rule 11 (STRUCTURE): IF NOT EXISTS everywhere,
-- policies drop-then-create, grants re-run unconditionally. search_path pins
-- `directory`.

-- Per-tenant policies (D008 §2: policy is a per-tenant JSON column on tenants,
-- NOT a settings engine). Validation is server-side (package passwordpolicy);
-- the DB only stores. Defaults MUST stay in lock-step with
-- passwordpolicy.DefaultJSON() / login policy (single source of truth is the Go
-- package; this default is the seed value new/legacy rows get).
ALTER TABLE directory.tenants ADD COLUMN IF NOT EXISTS password_policy jsonb
    NOT NULL DEFAULT '{"min_length":15,"max_length":64,"deny_list":true}'::jsonb;
ALTER TABLE directory.tenants ADD COLUMN IF NOT EXISTS login_policy jsonb
    NOT NULL DEFAULT '{"enabled_identifier_types":["username"]}'::jsonb;

-- credentials: one ACTIVE verifier per (tenant, user, kind). phc_hash is a
-- self-describing PHC string ($algo$v$params$salt$digest) — algorithm+params
-- travel with the hash, so a registry-default switch never breaks existing
-- hashes (D011 §3.3). kind is free text (no CHECK) so M2 adds webauthn/totp
-- rows without a constraint migration. These rows are NOT history: rotation
-- overwrites the row; superseded hashes are cleared, never retained (D008 §7.2
-- Q5). Hashes are secrets — never a log/audit payload.
CREATE TABLE IF NOT EXISTS directory.credentials (
    id         uuid PRIMARY KEY,
    tenant_id  text NOT NULL CHECK (tenant_id <> ''),
    region     text NOT NULL CHECK (region <> ''),
    user_id    uuid NOT NULL REFERENCES directory.users(id),
    kind       text NOT NULL DEFAULT 'password',
    phc_hash   text NOT NULL CHECK (phc_hash <> ''),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT credentials_one_active UNIQUE (tenant_id, user_id, kind)
);

-- identifiers: typed login identifier per G3 (Kratos identity_credential_identifiers
-- shape). value = display form; normalized_value = PRECIS-normalized lookup key
-- (uniqueness lives on the NORMALIZED value: case/width-insensitive). username
-- always-on (G3); email/phone per login_policy. Rows released when a user leaves
-- (M1.5 delete path).
CREATE TABLE IF NOT EXISTS directory.identifiers (
    id               uuid PRIMARY KEY,
    tenant_id        text NOT NULL CHECK (tenant_id <> ''),
    region           text NOT NULL CHECK (region <> ''),
    user_id          uuid NOT NULL REFERENCES directory.users(id),
    type             text NOT NULL CHECK (type IN ('username','email','phone')),
    value            text NOT NULL CHECK (value <> ''),
    normalized_value text NOT NULL CHECK (normalized_value <> ''),
    verified         boolean NOT NULL DEFAULT false,
    created_at       timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT identifiers_unique UNIQUE (tenant_id, type, normalized_value)
);

-- exactly one username per user (always-on identifier); email/phone may be
-- multi/missing.
CREATE UNIQUE INDEX IF NOT EXISTS ux_identifiers_one_username
    ON directory.identifiers (tenant_id, user_id) WHERE type = 'username';

ALTER TABLE directory.credentials ENABLE ROW LEVEL SECURITY;
ALTER TABLE directory.credentials FORCE ROW LEVEL SECURITY;
ALTER TABLE directory.identifiers ENABLE ROW LEVEL SECURITY;
ALTER TABLE directory.identifiers FORCE ROW LEVEL SECURITY;

DROP POLICY IF EXISTS credentials_tenant ON directory.credentials;
CREATE POLICY credentials_tenant ON directory.credentials
    USING (tenant_id = current_setting('app.tenant_id', true))
    WITH CHECK (tenant_id = current_setting('app.tenant_id', true));
DROP POLICY IF EXISTS identifiers_tenant ON directory.identifiers;
CREATE POLICY identifiers_tenant ON directory.identifiers
    USING (tenant_id = current_setting('app.tenant_id', true))
    WITH CHECK (tenant_id = current_setting('app.tenant_id', true));

-- tenant_app: full write set (rotation = UPDATE, superseded = DELETE —
-- credentials are not append-only; only audit/schema_versions are).
-- system_batch: ALL (instance-level jobs).
GRANT SELECT, INSERT, UPDATE, DELETE ON
    directory.credentials, directory.identifiers TO tenant_app;
GRANT ALL ON directory.credentials, directory.identifiers TO system_batch;
