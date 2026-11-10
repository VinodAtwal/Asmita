ALTER TABLE authn.backup_codes DROP COLUMN IF EXISTS acknowledged_at;
ALTER TABLE authn.auth_requests DROP COLUMN IF EXISTS remember_session;
