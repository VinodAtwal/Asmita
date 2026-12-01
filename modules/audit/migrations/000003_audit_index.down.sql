-- Reverses 000003_audit_index.up.sql: drop the two viewer indexes.
-- Idempotent by rule 11 (STRUCTURE).
DROP INDEX IF EXISTS audit.ix_audit_log_tenant_occurred;
DROP INDEX IF EXISTS audit.ix_audit_log_tenant_corr;
