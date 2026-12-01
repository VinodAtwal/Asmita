-- 034b §3.6 (C9): serve 025 §3's primary viewer query
--   tenant_id = $1 AND occurred_at BETWEEN ... ORDER BY occurred_at DESC
-- with a matching composite index (today only the PK (id) exists ⇒ per-tenant
-- seq scan), plus a partial corr-id index for the incident-response
-- "all events for one request" lookup (envelope corr_id is '' when unset —
-- 016 §7.11, so empty strings are not indexed). Idempotent by rule 11;
-- additive only — no data rewrite, no RLS/GRANT change (Q-B6: the M5.1 reader
-- task owns the read seam).
CREATE INDEX IF NOT EXISTS ix_audit_log_tenant_occurred
    ON audit.audit_log (tenant_id, occurred_at DESC);
CREATE INDEX IF NOT EXISTS ix_audit_log_tenant_corr
    ON audit.audit_log (tenant_id, corr_id)
    WHERE corr_id IS NOT NULL AND corr_id <> '';
