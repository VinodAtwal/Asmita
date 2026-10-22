-- D031 M2.6: SAML request correlation, stored on the pending OIDC authorization
-- request (the tracker IS the auth request — no parallel saml_requests table).
-- Additive only: 000001 is never edited (STRUCTURE rule 8).
ALTER TABLE authn.auth_requests
  ADD COLUMN IF NOT EXISTS saml_request_id  text,
  ADD COLUMN IF NOT EXISTS saml_relay_state text,
  ADD COLUMN IF NOT EXISTS saml_issuer      text,
  ADD COLUMN IF NOT EXISTS saml_consumed_at timestamptz;

-- RelayState is unique per tenant while it is live, so a race cannot bind two
-- pending requests to one handle (D3/D5).
CREATE UNIQUE INDEX IF NOT EXISTS ix_auth_requests_saml_relay_state
  ON authn.auth_requests (tenant_id, saml_relay_state)
  WHERE saml_relay_state IS NOT NULL;

CREATE INDEX IF NOT EXISTS ix_auth_requests_saml_request_id
  ON authn.auth_requests (tenant_id, saml_request_id)
  WHERE saml_request_id IS NOT NULL;

-- D13: SAML SP metadata must publish an X.509 KeyDescriptor, but
-- authn.signing_keys stores only JWKs. Add the self-signed certificate for the
-- tenant's key so the SP reuses ONE key lifecycle (the same key the OIDC JWKS
-- publishes, rotated by the same M2.8 drill).
ALTER TABLE authn.signing_keys
  ADD COLUMN IF NOT EXISTS certificate_pem text;

-- No new RLS policy and no new grants: both tables already carry FORCE RLS with
-- the tenant policy from 000001, and tenant_app already holds DML on
-- authn.auth_requests plus SELECT on authn.signing_keys.
