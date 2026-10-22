-- Rollback of the dedicated SAML SP key (000007).
DROP INDEX IF EXISTS ix_signing_keys_tenant_active_saml;

-- The column is dropped with its rows' purpose: the SP keys that existed
-- under it are simply no longer addressable as SAML keys (the tenant's OIDC
-- key keeps working — it never depended on this column).
ALTER TABLE authn.signing_keys DROP COLUMN IF EXISTS purpose;
