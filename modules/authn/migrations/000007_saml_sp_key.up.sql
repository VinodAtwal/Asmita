-- D031 M2.6 (D13 as amended 2026-10-22, user decision): the SAML Service
-- Provider has its OWN RSA key.
--
-- The previous shape reused the tenant's OIDC signing key, which forced the
-- tenant's OIDC algorithm to be RSA (XML-DSig has no EdDSA) — so a tenant on
-- the platform default (EdDSA) had no SAML SP at all. The SP key is now a
-- separate row with its own lifecycle; the OIDC key stays free.
ALTER TABLE authn.signing_keys
  ADD COLUMN IF NOT EXISTS purpose text NOT NULL DEFAULT 'oidc'
  CHECK (purpose IN ('oidc','saml'));

-- The SP publishes exactly one KeyDescriptor: at most one active SP key per
-- tenant. The OIDC side keeps its existing "one active key per (tenant,
-- algorithm)" rule (§7.7 as amended by 035).
CREATE UNIQUE INDEX IF NOT EXISTS ix_signing_keys_tenant_active_saml
  ON authn.signing_keys (tenant_id)
  WHERE state = 'active' AND purpose = 'saml';

-- No new RLS policy and no new grants: authn.signing_keys already carries
-- FORCE RLS with the tenant policy from 000001, tenant_app holds SELECT and
-- system_batch holds ALL on it.
