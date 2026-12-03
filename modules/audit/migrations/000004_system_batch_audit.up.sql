-- 035 §3.5: instance jobs (system_batch) write in-tx audit rows (key rotation).
-- Both halves are required: schema USAGE and the table INSERT (critic F1).
GRANT USAGE ON SCHEMA audit TO system_batch;
GRANT INSERT ON audit.audit_log TO system_batch;
