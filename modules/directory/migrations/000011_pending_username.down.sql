-- Reverting restores the one-row-per-user username invariant. An unverified
-- pending username cannot be represented by the old index, so the pending row
-- is dropped first (the verified value is untouched: no user loses a login
-- identifier). Idempotent (STRUCTURE rule 8).

DELETE FROM directory.identifiers WHERE type = 'username' AND NOT verified;

DROP INDEX IF EXISTS directory.ux_identifiers_one_pending_username;
DROP INDEX IF EXISTS directory.ux_identifiers_one_verified_username;

CREATE UNIQUE INDEX IF NOT EXISTS ux_identifiers_one_username
    ON directory.identifiers (tenant_id, user_id) WHERE type = 'username';
