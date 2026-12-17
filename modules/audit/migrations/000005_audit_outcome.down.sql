DROP INDEX IF EXISTS ix_audit_log_tenant_outcome;
ALTER TABLE audit_log DROP CONSTRAINT IF EXISTS audit_log_outcome_check;
ALTER TABLE audit_log DROP COLUMN IF EXISTS outcome;
