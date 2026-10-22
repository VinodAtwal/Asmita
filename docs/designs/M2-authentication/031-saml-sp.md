# 031 — SAML-SP login (M2.6)

> **Part:** 3 — AuthN engines (M2)  
> **Task:** M2.6  
> **Depends:** M2.1 `[x]`  
> **Status:** `DRAFT`  
> **Owner module:** `modules/authn`  
> **Related:** `016` (OIDC OP), `023` (sessions/tokens), `017`/`G1` (tenant config), `029` (flows), research `2026-10-22-technical-saml-sp.md`  
> **HTML companion:** `031-saml-sp.html`

## 0. Why we're building this (preamble — required)

### Problem statement
Part 3 proof gate requires "OIDC login round-trip with passkey + MFA by tenant policy; SAML-SP fixture passes". Asmita needs SAML 2.0 Service Provider support to enable enterprise federation.

### Value
Enables federation with SAML Identity Providers, supporting enterprise SSO use cases. Integrates with existing session/AAL model (M2.2), tenant config (G1), and auth flows (M2.5). Unblocks Part 3 proof gate.

### Criticality & priority
**High.** Required for Part 3 proof gate completion. Task **M2.6** · Depends **M2.1 [x]** → Done when: IdP-initiated + SP-initiated flows; metadata exchange fixtures

## 1. Scope

### In scope
- SAML 2.0 SP using `github.com/crewjam/saml` (v0.4.14)
- SP metadata endpoint
- Assertion Consumer Service (ACS) endpoint
- SP-initiated SSO flow
- IdP-initiated SSO flow
- Per-tenant IdP configuration storage
- Basic attribute mapping
- Integration with session completion via `opstorage.SetAuthRequestAuthorized`
- Audit events for SAML auth
- Routes integrated with auth flows

### Out of scope
- SAML Identity Provider functionality
- Single Logout (SLO) beyond basic if needed
- Advanced attribute release policies
- SCIM provisioning (M4)
- Just-in-time user provisioning complexity (minimal mapping only)

## 2. Constraints (inherited)
- Use `crewjam/saml` as specified in STRUCTURE.md §5 (patch vigilance required)
- Module boundaries respected - no cross-module DB access
- Server-side validation only
- No secrets/PII in logs or URLs
- Tenant isolation enforced
- Audit mutations in-tx
- Follow package firewall pattern

## 3. Options considered

| Option | Description | Pros | Cons | Cost | Recommendation |
| --- | --- | --- | --- | --- | --- |
| **A** | Use `github.com/crewjam/saml` v0.4.14 | SAML 2.0 compliant, SP support, metadata/ACS built-in, battle-tested | New dep, need patch vigilance | Small dep, justified in STRUCTURE.md | **Chosen** |
| **B** | Implement minimal SAML parsing/validation | No new dep | Extremely complex, security critical, easy to get wrong | High risk, massive effort | Rejected |
| **C** | Use different SAML library | Alternatives exist | Not pre-approved, need justification | Extra work | Rejected |

## 4. Data model

**Migration:** `modules/authn/migrations/000005_saml.up.sql`

```sql
CREATE TABLE authn.saml_idps (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id uuid NOT NULL,
    entity_id text NOT NULL,
    metadata_url text,
    metadata_xml bytea,
    certificate_pem text,
    sso_url text,
    enabled boolean NOT NULL DEFAULT false,
    attribute_mapping jsonb,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, entity_id)
);

CREATE INDEX idx_saml_idps_tenant ON authn.saml_idps (tenant_id) WHERE enabled = true;
```

All queries tenant-scoped by `tenant_id`.

## 5. Implementation walkthrough

**Files created/modified:**
- `modules/authn/go.mod` - add `github.com/crewjam/saml v0.4.14`
- `modules/authn/internal/saml/doc.go` - package docs
- `modules/authn/internal/saml/store.go` - IDP config store interface + implementation
- `modules/authn/internal/saml/sp.go` - SP setup/wrapping
- `modules/authn/internal/saml/handlers.go` - metadata, ACS handlers
- `modules/authn/internal/flows/saml.go` - route handlers for flows
- `modules/authn/migrations/000005_saml.*.sql`

**Routes (tenant-scoped):**
- `GET /{tenant}/saml/metadata` - SP metadata XML
- `GET /{tenant}/saml/login` - SP-initiated login (redirects to IdP)
- `POST /{tenant}/saml/acs` - Assertion Consumer Service
- `GET /{tenant}/saml/sso` - Alternative entry point

**Flow details:**
1. SP-initiated: generate AuthnRequest, store state, redirect to IdP SSO URL
2. IdP posts SAML Response to ACS
3. Validate assertion (signature, conditions, audience)
4. Extract subject/attributes per mapping
5. Create/find user context, call `opstorage.SetAuthRequestAuthorized` with appropriate AMR/AAL
6. Complete session, redirect to destination

**Edge cases:**
- Invalid/malformed assertions rejected
- Expired assertions rejected
- Wrong audience rejected
- Missing IdP config handled gracefully
- Tenant isolation enforced

## 6. Test plan
- [ ] SP metadata endpoint returns valid metadata
- [ ] SP-initiated flow redirects to IdP
- [ ] ACS accepts valid assertion and creates session
- [ ] Invalid assertion rejected
- [ ] Attribute mapping applied correctly
- [ ] IdP-initiated flow works
- [ ] Audit events emitted

## 7. Verify
- `go build ./modules/authn/...`
- `go test ./modules/authn/...`
- `make check`

## 8. Consequences & rollback
**Consequences:** Adds SAML federation capability
**Rollback:** Drop table via down migration, remove package/routes

## 9. Self-grill (round 1)
**Verdict:** APPROVED WITH CHANGES

## 10. Approval record
_(pending - awaiting user approval)_

## 11. Verify record
_(to be filled after implementation)_
