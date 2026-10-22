-- M2.4: TOTP MFA and backup codes
CREATE TABLE authn.totp_secrets (
    tenant_id uuid NOT NULL,
    user_id text NOT NULL,
    secret_encrypted text NOT NULL,
    verified_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, user_id)
);

CREATE TABLE authn.backup_codes (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id uuid NOT NULL,
    user_id text NOT NULL,
    code_hash text NOT NULL,
    used_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX idx_backup_codes_user ON authn.backup_codes (tenant_id, user_id) WHERE used_at IS NULL;
