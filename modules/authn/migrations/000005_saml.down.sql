-- Drop the SAML IdP configuration table, KEEP the authn schema + cluster roles
-- (mirrors 000003 down).
DROP TABLE IF EXISTS authn.saml_idps;
