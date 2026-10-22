-- Drop the SAML tracking columns and the SP certificate column. All five are
-- nullable, so this is safe with in-flight rows present.
DROP INDEX IF EXISTS authn.ix_auth_requests_saml_request_id;
DROP INDEX IF EXISTS authn.ix_auth_requests_saml_relay_state;

ALTER TABLE authn.auth_requests
  DROP COLUMN IF EXISTS saml_consumed_at,
  DROP COLUMN IF EXISTS saml_issuer,
  DROP COLUMN IF EXISTS saml_relay_state,
  DROP COLUMN IF EXISTS saml_request_id;

ALTER TABLE authn.signing_keys
  DROP COLUMN IF EXISTS certificate_pem;
