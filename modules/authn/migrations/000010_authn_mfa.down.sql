-- Rows mid-enrolment return to consent: the A2 proof (subject/amr/aal) was
-- written before interposition, so consent remains reachable; pre-032d code
-- renders it correctly. subject = '' rows (invariant violation) fall back to
-- the credential step.
UPDATE authn.auth_requests SET step = 'consent'
 WHERE step IN ('enrol_totp', 'enrol_codes') AND subject <> '';
UPDATE authn.auth_requests SET step = 'credential'
 WHERE step IN ('enrol_totp', 'enrol_codes');

ALTER TABLE authn.auth_requests DROP CONSTRAINT IF EXISTS auth_requests_step_check;
ALTER TABLE authn.auth_requests
  ADD CONSTRAINT auth_requests_step_check
  CHECK (step IN ('identifier', 'credential', 'mfa', 'consent', 'done'));

DROP TABLE IF EXISTS authn.backup_codes;
DROP TABLE IF EXISTS authn.totp_secrets;
