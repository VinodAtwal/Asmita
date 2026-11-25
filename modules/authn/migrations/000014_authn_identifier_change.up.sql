-- 032ec §9.2/§9.3: B4's confirmation code rides the 032eb code table with its
-- own purpose, so a password-reset code can never authorise an identifier
-- change (and vice versa) even though both are HMACs over the same tenant key.
-- Drop-then-create keeps the statement idempotent (STRUCTURE rule 8).

ALTER TABLE authn.recovery_codes
  DROP CONSTRAINT IF EXISTS recovery_codes_purpose_check;

ALTER TABLE authn.recovery_codes
  ADD CONSTRAINT recovery_codes_purpose_check
  CHECK (purpose IN ('password_reset', 'identifier_change'));
