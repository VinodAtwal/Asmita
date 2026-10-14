-- M1.6 (014 §3.6.1): drop the non-superuser login roles created by 000008.
-- Idempotent by rule 11. The app roles tenant_app/system_batch stay (000001 down
-- also keeps cluster roles); only these two logins are removed.

DROP ROLE IF EXISTS tenant_login;
DROP ROLE IF EXISTS system_login;
