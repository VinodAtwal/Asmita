-- 032ec §9.4 (user decision 2026-11-18): a username change holds TWO rows —
-- the verified current value and one unverified pending value — exactly like
-- email and phone already can. The old invariant ("at most one username row per
-- user") is replaced by two partial indexes so "at most one ACTIVE username"
-- survives while a pending change is in flight. Every statement is idempotent
-- (STRUCTURE rule 8).

DROP INDEX IF EXISTS directory.ux_identifiers_one_username;

CREATE UNIQUE INDEX IF NOT EXISTS ux_identifiers_one_verified_username
    ON directory.identifiers (tenant_id, user_id)
    WHERE type = 'username' AND verified;

CREATE UNIQUE INDEX IF NOT EXISTS ux_identifiers_one_pending_username
    ON directory.identifiers (tenant_id, user_id)
    WHERE type = 'username' AND NOT verified;
