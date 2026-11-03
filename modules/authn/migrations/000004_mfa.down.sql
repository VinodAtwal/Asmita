-- 032d R4.2: drop both tables with IF EXISTS; NEVER restore the old uuid shape
-- (it was never valid and never shipped to a consumer).
DROP TABLE IF EXISTS authn.backup_codes;
DROP TABLE IF EXISTS authn.totp_secrets;
