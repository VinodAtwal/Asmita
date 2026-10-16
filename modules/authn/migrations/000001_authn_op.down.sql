-- D016 M2.1 revert: drop the OP state but KEEP the authn schema. golang-migrate's
-- schema_migrations bookkeeping lives inside this schema (search_path-scoped), so
-- dropping the schema would break the down → up replay (mirrors directory 000001).
-- Cluster-level roles are intentionally NOT dropped (shared with other schemas).
DROP TABLE IF EXISTS authn.auth_codes;
DROP TABLE IF EXISTS authn.auth_requests CASCADE;
DROP TABLE IF EXISTS authn.access_tokens;
DROP TABLE IF EXISTS authn.refresh_tokens;
DROP TABLE IF EXISTS authn.signing_keys;
DROP TABLE IF EXISTS authn.tenant_token_policy;
DROP TABLE IF EXISTS authn.clients;
