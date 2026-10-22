-- M2.6: SAML Service Provider
CREATE TABLE authn.saml_idps (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id uuid NOT NULL,
    entity_id text NOT NULL,
    metadata_url text,
    metadata_xml bytea,
    certificate_pem text,
    sso_url text,
    enabled boolean NOT NULL DEFAULT false,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, entity_id)
);

CREATE INDEX idx_saml_idps_tenant ON authn.saml_idps (tenant_id) WHERE enabled = true;
