-- 033 §4: session-cookie persistence flag on the pending auth request (D9 —
-- server-side step state per umbrella D-S3, never a cookie/hidden field) and
-- the persisted backup-code "saved" acknowledgement (D17/§5.9).

ALTER TABLE authn.auth_requests
  ADD COLUMN IF NOT EXISTS remember_session boolean NOT NULL DEFAULT false;

ALTER TABLE authn.backup_codes
  ADD COLUMN IF NOT EXISTS acknowledged_at timestamptz;
