# 031 — SAML-SP login (M2.6)

> **Part:** 3 — AuthN engines (M2)  
> **Task:** M2.6  
> **Depends:** M2.1 `[x]`  
> **Status:** `DRAFT`  
> **Owner module:** `modules/authn`  
> **Related:** `016` (OIDC OP), `023` (sessions), `017`/`G1` (tenant config), `029` (flows)  
> **HTML companion:** `031-saml-sp.html` (to create)

## 0. Why we're building this

### Problem statement
Part 3 proof gate requires "OIDC login round-trip with passkey + MFA by tenant policy; SAML-SP fixture passes". We have OIDC OP and other factors but no SAML Service Provider integration.

### Value
Enables federation with SAML 2.0 Identity Providers, supporting enterprise SSO use cases. Integrates with existing session/AAL model.

### Criticality & priority
**High.** Required for Part 3 proof gate. Enables enterprise federation.

## 1. Scope

### In scope
- SAML 2.0 SP implementation using `crewjam/saml`
- SP-initiated and IdP-initiated SSO flows
- Metadata exchange
- Assertion validation, attribute mapping
- Integration with session completion
- Per-tenant IdP configuration
- Audit events

### Out of scope
- SAML IdP functionality
- Advanced attribute release policies (basic mapping only)
- SCIM (M4)

## 2. Constraints
- Use `crewjam/saml` (small lib, patch vigilance)
- Module boundaries respected
- Server-side validation only
- No secrets in logs
- Tenant isolation

## 3. Options considered

| Option | Description | Pros | Cons | Recommendation |
| --- | --- | --- | --- | --- |
| **A** | Use `github.com/crewjam/saml` | Standard, well-maintained, SAML 2.0 compliant | New dep - need patch vigilance per STRUCTURE | **Recommended** |
| **B** | Implement minimal SAML in-house | No new dep | Complex, error-prone, security critical | Rejected |
| **C** | Use different library | Various options | crewjam/saml is chosen in STRUCTURE.md | Rejected |

**Decision:** Use `crewjam/saml` as specified in STRUCTURE.md §5.

## 4. Data model
Tables in `authn` schema:
- `authn.saml_idps` (tenant_id, entity_id, metadata_url/xml, certs, enabled, created_at)
- `authn.saml_sessions` (session state for SAML flows)

## 5. Implementation plan
1. Add `crewjam/saml` dependency
2. Create `modules/authn/internal/saml/` package
3. Add SP handlers (metadata, ACS, SLO)
4. IdP configuration storage
5. Attribute mapping
6. Integrate with session completion
7. Add routes

## 6. Test plan
- [ ] SP metadata generation
- [ ] SP-initiated flow
- [ ] IdP-initiated flow
- [ ] Assertion validation
- [ ] Attribute mapping
- [ ] Session creation
- [ ] Error handling

## 7. Verify
- `go build ./modules/authn/...` ✓
- `make check` ✓

## 8. Self-grill (round 1)
**Verdict:** APPROVED WITH CHANGES

## 9. Implementation progress
- [x] Add crewjam/saml dependency
- [x] Create saml package structure
- [x] Add migrations

## 10. Verify record
| Date | Command | Result | Notes |
| --- | --- | --- | --- |
| 2026-10-22 | `go build ./modules/authn/...` | green | SAML package compiles |
| 2026-10-22 | `make check` | green | Full gate passes |
