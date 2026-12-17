-- 036e §3.7 (025 §3 option B / Q2's named M3.5 upgrade): the authoritative
-- outcome column. Idempotent by rule 8; the append-only trigger (000001)
-- blocks the backfill UPDATE, so drop-then-recreate it in the SAME file.

DROP TRIGGER IF EXISTS audit_log_immutable ON audit_log;

ALTER TABLE audit_log ADD COLUMN IF NOT EXISTS outcome text;

-- Backfill by 025 §3 S1 exactly as the reader derives it: payload override
-- first, then the action token's last segment (failure before deny).
UPDATE audit_log
SET outcome = COALESCE(
    CASE WHEN payload ->> 'outcome' IN ('success', 'failure', 'denied')
         THEN payload ->> 'outcome' END,
    CASE
        WHEN split_part(action, '.', -1) ~ '(failed|error|rejected)' THEN 'failure'
        WHEN split_part(action, '.', -1) ~ '(deny|denied|detected|blocked)' THEN 'denied'
        ELSE 'success'
    END)
WHERE outcome IS NULL;

ALTER TABLE audit_log ALTER COLUMN outcome SET NOT NULL;

DO $$ BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM pg_constraint
        WHERE conname = 'audit_log_outcome_check'
          AND conrelid = 'audit_log'::regclass
    ) THEN
        ALTER TABLE audit_log ADD CONSTRAINT audit_log_outcome_check
            CHECK (outcome IN ('success', 'failure', 'denied'));
    END IF;
END $$;

CREATE INDEX IF NOT EXISTS ix_audit_log_tenant_outcome
    ON audit_log (tenant_id, outcome, occurred_at DESC);

-- Recreate the append-only guarantee (drop-then-create, rule 8).
DROP TRIGGER IF EXISTS audit_log_immutable ON audit_log;
CREATE TRIGGER audit_log_immutable
    BEFORE UPDATE OR DELETE ON audit_log
    FOR EACH ROW EXECUTE FUNCTION audit_deny_mutation();
