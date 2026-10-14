-- M1.6 (014 §3.6.1, §7 Q2=A revised to C): request-path and system-path logins
-- are distinct non-superuser roles. Membership only; the pools SET ROLE
-- tenant_app / system_batch. No password here (rule 7): the deploy path applies
-- env-only passwords via `asmita provision-logins` (host/CI connections arrive
-- from the Docker gateway, not loopback, so scram-sha-256 requires a secret).
-- Idempotent by rule 11: guarded CREATE ROLE.

DO $$
BEGIN
  IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'tenant_login') THEN
    CREATE ROLE tenant_login LOGIN;
  END IF;
  IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'system_login') THEN
    CREATE ROLE system_login LOGIN;
  END IF;
END $$;

GRANT tenant_app   TO tenant_login;   -- tenant_login is NOT a member of system_batch
GRANT system_batch TO system_login;
