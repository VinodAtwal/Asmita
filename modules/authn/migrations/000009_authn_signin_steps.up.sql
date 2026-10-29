-- 032c §5: sign-in step-machine state on the pending auth request, plus the
-- client display name the consent page (A5) must show. Every statement is
-- idempotent (STRUCTURE rule 8); every column is defaulted so the existing
-- INSERTs in opstorage.CreateAuthRequest and the conformance seed keep working.

ALTER TABLE authn.auth_requests
  ADD COLUMN IF NOT EXISTS step            text    NOT NULL DEFAULT 'identifier';
ALTER TABLE authn.auth_requests
  ADD COLUMN IF NOT EXISTS identifier      text;
ALTER TABLE authn.auth_requests
  ADD COLUMN IF NOT EXISTS method          text;
ALTER TABLE authn.auth_requests
  ADD COLUMN IF NOT EXISTS attempts        integer NOT NULL DEFAULT 0;
ALTER TABLE authn.auth_requests
  ADD COLUMN IF NOT EXISTS last_error_code text;
ALTER TABLE authn.auth_requests
  ADD COLUMN IF NOT EXISTS aal             integer NOT NULL DEFAULT 0
  CONSTRAINT auth_requests_aal_check CHECK (aal >= 0 AND aal <= 3);

-- drop-then-create: PostgreSQL has no CREATE OR REPLACE for constraints.
ALTER TABLE authn.auth_requests DROP CONSTRAINT IF EXISTS auth_requests_step_check;
ALTER TABLE authn.auth_requests
  ADD CONSTRAINT auth_requests_step_check
  CHECK (step IN ('identifier', 'credential', 'mfa', 'consent', 'done'));

ALTER TABLE authn.auth_requests DROP CONSTRAINT IF EXISTS auth_requests_method_check;
ALTER TABLE authn.auth_requests
  ADD CONSTRAINT auth_requests_method_check
  CHECK (method IS NULL OR method IN ('password', 'passkey', 'otp', 'saml'));

-- Requests that already completed sit at the terminal step (idempotent).
UPDATE authn.auth_requests SET step = 'done' WHERE done AND step <> 'done';

-- Consent must be able to name the requesting application (021a §A5).
ALTER TABLE authn.clients
  ADD COLUMN IF NOT EXISTS display_name text NOT NULL DEFAULT '';
