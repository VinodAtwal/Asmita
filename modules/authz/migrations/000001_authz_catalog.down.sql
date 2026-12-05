-- M3.1 rollback (036a §6): drop the 7 tables in child→parent order.
-- RLS policies and grants die with their tables; the authz schema and the
-- cluster roles stay (the runner's bookkeeping lives in the schema, and
-- tenant_app/system_batch are owned by directory 000001).
DROP TABLE IF EXISTS idempotency_keys CASCADE;
DROP TABLE IF EXISTS policy_state CASCADE;
DROP TABLE IF EXISTS role_group_assignments CASCADE;
DROP TABLE IF EXISTS role_user_assignments CASCADE;
DROP TABLE IF EXISTS role_permissions CASCADE;
DROP TABLE IF EXISTS roles CASCADE;
DROP TABLE IF EXISTS permissions CASCADE;
