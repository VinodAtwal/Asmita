-- The pre-000014 shape cannot represent an identifier-change code, so those
-- rows go before the narrower CHECK returns. Codes are short-lived single-use
-- tokens (never user data); dropping them loses nothing recoverable.

DELETE FROM authn.recovery_codes WHERE purpose <> 'password_reset';

ALTER TABLE authn.recovery_codes
  DROP CONSTRAINT IF EXISTS recovery_codes_purpose_check;

ALTER TABLE authn.recovery_codes
  ADD CONSTRAINT recovery_codes_purpose_check
  CHECK (purpose IN ('password_reset'));
