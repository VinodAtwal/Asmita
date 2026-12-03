-- 035 §3.1 — invariant A (user decision 2026-12-01, 016 §13 #17 discharged):
-- at most ONE active OIDC signing key per (tenant, algorithm). The SAML
-- purpose keeps its own per-tenant index (000007); the two indexes coexist.

-- 1) Reconcile legacy duplicates (the open Generate TOCTOU could mint two):
--    keep the NEWEST active key per (tenant, algorithm), demote the rest to
--    retiring — still published for verification, dropped by the next prune.
WITH ranked AS (
  SELECT tenant_id, kid,
         row_number() OVER (PARTITION BY tenant_id, algorithm
                            ORDER BY created_at DESC, kid DESC) AS rn
    FROM authn.signing_keys
   WHERE state = 'active' AND purpose = 'oidc'
)
UPDATE authn.signing_keys k
   SET state = 'retiring', retire_after = now()
  FROM ranked r
 WHERE k.tenant_id = r.tenant_id AND k.kid = r.kid AND r.rn > 1;

-- 2) The invariant itself.
CREATE UNIQUE INDEX IF NOT EXISTS ux_signing_keys_active_oidc_tenant_alg
    ON authn.signing_keys (tenant_id, algorithm)
 WHERE state = 'active' AND purpose = 'oidc';
