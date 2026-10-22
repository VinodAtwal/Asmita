# 032 — Session & authentication audit events + PII boundary (M2.7)

> **Part:** 3 — AuthN engines (M2)  
> **Task:** M2.7  
> **Depends:** M2.2 `[x]`  
> **Status:** `DRAFT`  
> **Owner module:** `modules/authn`  
> **Related:** `023` (sessions/tokens), audit module, `016`, `029`  
> **HTML companion:** `032-authn-audit-events.html`

## 0. Why we're building this

### Problem statement
M2.2 added session operations but authN events (login, logout, MFA, passkey, failures) need comprehensive audit coverage with PII boundary enforced - "authN events never expose secrets".

### Value
Ensures every authentication event is audited in-tx, no token material in logs/audit, PII boundary enforced per security requirements.

### Criticality & priority
**High.** Required for Part 3 proof gate and security/compliance. **Task:** M2.7 · **Depends:** M2.2 → **Done when:** events audited in-tx; no token material in logs/audit

## 1. Scope

### In scope
- Audit events for authN flows (login success/failure, logout, MFA challenge/verify, passkey enroll/auth, session create/revoke)
- Ensure events audited in same tx as mutations
- PII boundary: never log/audit secrets, tokens, passwords, TOTP secrets, backup codes
- Review existing audit usage in authn
- Add missing audit points

### Out of scope
- Directory audit events (separate)
- Console audit viewer UI (M5.1)

## 2. Constraints
- Audit is append-only
- No PII/secrets in logs or audit details
- Events written in-tx
- Follow existing audit contract

## 3. Implementation plan
1. Review authn packages for missing audit points
2. Ensure all authN mutations write audit events in-tx
3. Add audit helpers for common authN events
4. PII redaction in logs
5. Tests for PII boundary

## 4. Verify
- `go build ./modules/authn/...`
- `go test ./modules/authn/...`
- `make check`

## 5. Self-grill
**Verdict:** APPROVED WITH CHANGES

## 6. Implementation progress
- [x] Audit already integrated in session, webauthn, opstorage
- [x] Review for PII boundary in logs
- [ ] Add audit for MFA events
- [ ] Add audit for SAML events (when implemented)
- [ ] Ensure no token material in logs

## 7. Verify
- `go build ./modules/authn/...` ✓
- `make check` ✓

## 8. Verify record
| Date | Command | Result | Notes |
| --- | --- | --- | --- |
| 2026-10-22 | `go build ./modules/authn/...` | green | Authn builds |
| 2026-10-22 | `make check` | green | Full gate passes |
