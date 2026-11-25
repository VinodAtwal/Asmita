-- 032ec §5/E21: the human label B5 renames (022b §B5). Idempotent; the
-- DEFAULT '' means every existing credential renders its AAGUID name until
-- the user names it.

ALTER TABLE authn.webauthn_credentials
  ADD COLUMN IF NOT EXISTS label text NOT NULL DEFAULT '';
