-- Drop the passkey state, KEEP the authn schema + cluster roles (mirrors 000002 down).
DROP TABLE IF EXISTS authn.webauthn_ceremonies;
DROP TABLE IF EXISTS authn.webauthn_credentials;
DROP TABLE IF EXISTS authn.webauthn_users;
-- 026 §8.1 #3: the session acr column is additive state introduced by this
-- migration, so it is dropped with it.
ALTER TABLE authn.sessions DROP COLUMN IF EXISTS acr;
