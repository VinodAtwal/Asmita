# 031 — SAML-SP login (M2.6)

> **Part:** 3 — AuthN engines (M2)  
> **Task:** M2.6  
> **Depends:** M2.1 `[x]`  
> **Status:** `DRAFT`  
> **Owner module:** `modules/authn`  
> **Related:** `016` (OIDC OP), `023` (sessions/tokens), `017`/`G1` (tenant config), `029` (flows), `spec.md` §3  
> **HTML companion:** `031-saml-sp.html`

## 0. Why we're building this

### Problem statement
Part 3 proof gate requires "OIDC login round-trip with passkey + MFA by tenant policy; SAML-SP fixture passes". Enterprise federation requires SAML 2.0 SP support.

### Value
Enables federation with SAML Identity Providers, supporting enterprise SSO. Integrates with existing session/AAL model and tenant policy.

### Criticality & priority
**High.** Required for Part 3 proof gate. **Task:** M2.6 · **Depends:** M2.1 → **Done when:** IdP-initiated + SP-initiated flows; metadata exchange fixtures

## 1. Scope

### In scope
- SAML 2.0 SP using `github.com/crewjam/saml`
- SP-initiated SSO flow
- IdP-initiated SSO flow  
- SP metadata endpoint
- Assertion Consumer Service (ACS)
- IdP configuration per tenant
- Attribute mapping
- Integration with session completion via `opstorage.SetAuthRequestAuthorized`
- Audit events
- Routes in auth flows

### Out of scope
- SAML IdP functionality
- Advanced attribute release policies
- Single Logout (SLO) - basic support only if easy
- SCIM (M4)

## 2. Constraints
- Use `crewjam/saml` (small lib, patch vigilance per STRUCTURE.md §5)
- Module boundaries respected
- Server-side validation only
- No secrets/PII in logs
- Tenant isolation via RP ID/origin
- Follow package firewall pattern

## 3. Options considered

| Option | Description | Pros | Cons | Recommendation |
| --- | --- | --- | --- | --- |
| **A** | Use `github.com/crewjam/saml` | SAML 2.0 compliant, well-tested, active maintenance | New dep, need patch vigilance | **Chosen** per STRUCTURE.md |
| **B** | Implement minimal SAML | No new dep | Complex, security critical, error-prone | Rejected |
| **C** | Use different SAML library | Various options | Not specified as chosen | Rejected |

## 4. Data model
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

## 5. Implementation walkthrough
**Files:**
- `modules/authn/go.mod` - add `github.com/crewjam/saml`
- `modules/authn/internal/saml/` - package (sp.go, handlers.go, store.go, config.go)
- `modules/authn/migrations/000005_saml.*.sql`
- `modules/authn/internal/flows/saml.go` - route handlers
- `modules/authn/internal/mount/mount.go` - wire routes

**Routes:**
- `GET /{tenant}/saml/metadata` - SP metadata
- `GET /{tenant}/saml/login` - SP-initiated login
- `POST /{tenant}/saml/acs` - Assertion Consumer Service
- `GET /{tenant}/saml/sso` - IdP-initiated (also handled via ACS)

**Flow:**
1. SP-initiated: user clicks SSO → redirect to IdP AuthnRequest
2. IdP posts SAML Response to ACS
3. Validate assertion, map attributes, find/create user
4. Call `SetAuthRequestAuthorized` to complete session
5. Redirect to original destination

## 6. Test plan
- [ ] SP metadata generation correct
- [ ] SP-initiated flow with mock IdP
- [ ] IdP-initiated flow
- [ ] Invalid assertion rejected
- [ ] Attribute mapping works
- [ ] Session created on success
- [ ] Audit events emitted

## 7. Verify
- `go build ./modules/authn/...`
- `go test ./modules/authn/...`
- `make check`

## 8. Self-grill
**Verdict:** APPROVED WITH CHANGES

## 9. Approval record
_(pending)_
