-- Rollback of the per-tenant NameID mapping (000008).
ALTER TABLE authn.saml_idps DROP COLUMN IF EXISTS name_id_attribute;
