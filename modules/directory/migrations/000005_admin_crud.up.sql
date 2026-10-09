-- M1.5 (012 §3.5): idempotency records for the directory admin mutations.
-- One row per (tenant_id, surface, key); the claim row is written in the SAME
-- tx as the business write + audit row, so only successful txs commit and a
-- committed row always carries the cached 2xx response (no status column).
-- Idempotent by rule 11 (STRUCTURE): IF NOT EXISTS, drop-then-create policy,
-- grants re-run unconditionally. search_path pins `directory`.

CREATE TABLE IF NOT EXISTS directory.idempotency_keys (
    tenant_id       text        NOT NULL,
    region          text        NOT NULL,
    surface         text        NOT NULL,
    key             text        NOT NULL,
    request_hash    text        NOT NULL,
    response_status integer,
    -- bytea, NOT jsonb: the replay contract is byte-identical to the original
    -- 201 body (012 §3.9.1/§5.2). jsonb would reorder keys + reformat, breaking
    -- that guarantee (critic F13 revised at verification).
    response_body   bytea,
    created_at      timestamptz NOT NULL DEFAULT now(),
    updated_at      timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT idempotency_keys_pkey PRIMARY KEY (tenant_id, surface, key),
    CONSTRAINT idempotency_keys_tenant_not_empty CHECK (tenant_id <> ''),
    CONSTRAINT idempotency_keys_surface_not_empty CHECK (surface <> ''),
    CONSTRAINT idempotency_keys_key_not_empty CHECK (key <> ''),
    CONSTRAINT idempotency_keys_status_check CHECK (response_status IS NULL OR (response_status >= 200 AND response_status < 300))
);

ALTER TABLE directory.idempotency_keys ENABLE ROW LEVEL SECURITY;
ALTER TABLE directory.idempotency_keys FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS idempotency_keys_tenant ON directory.idempotency_keys;
CREATE POLICY idempotency_keys_tenant ON directory.idempotency_keys
	USING (tenant_id = current_setting('app.tenant_id', true))
	WITH CHECK (tenant_id = current_setting('app.tenant_id', true));

GRANT SELECT, INSERT, UPDATE ON directory.idempotency_keys TO tenant_app;
GRANT ALL ON directory.idempotency_keys TO system_batch;
