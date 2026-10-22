# 030 — TOTP MFA + per-tenant MFA policy (M2.4)

> **Part:** 3 — AuthN engines (M2)  
> **Task:** M2.4  
> **Depends:** M2.1 `[x]`  
> **Status:** `DRAFT`  
> **Owner module:** `modules/authn`  
> **Related:** `016` (OIDC OP), `023` (sessions/tokens), `017`/`G1` (tenant config), `029` (flows), `spec.md` §3/§5.1  
> **HTML companion:** `030-totp-mfa.html` (to create)

## 0. Why we're building this

### Problem statement
M2.1 ships OIDC OP with login stub; M2.3 adds passkeys. TOTP MFA is needed for legacy/fallback factor and per-tenant policy enforcement (off/required). The UX track defines MFA challenge (A4) and enrolment/management (B6/B7), but no implementation exists.

### Value
Enables MFA by tenant policy as required by Part 3 proof gate. Provides backup codes for account recovery. Integrates with session AAL/amr tracking.

### Criticality & priority
**High.** Required for "OIDC login round-trip with passkey + MFA by tenant policy". Unblocks full M2.5 MFA flows.

## 1. Scope

### In scope
- TOTP secret generation, QR code URI (otpauth://), verification with window
- Backup codes (generate, verify, consume)
- Per-tenant MFA policy (off/required) via tenant config
- MFA challenge during login (A4) when required
- Enrolment/management in account center (B6/B7)
- Audit events, AAL/amr updates
- Session integration

### Out of scope
- SMS/Email OTP (not in scope)
- WebAuthn changes (M2.3 done)
- Push notifications

## 2. Constraints
- Secrets stored encrypted, never logged
- Backup codes hashed, single-use
- Rate limiting on verification
- Replay protection
- Server-side only
- Module boundaries respected

## 3. Options considered

| Option | Description | Pros | Cons | Recommendation |
| --- | --- | --- | --- | --- |
| **A** | Use `github.com/pquerna/otp` (TOTP) | Standard, well-tested, RFC 6238 compliant | New dep - need to justify in STRUCTURE.md §5 | **Recommended if justified** |
| **B** | Implement minimal TOTP in-house | No new dep | More code, easier to get wrong | Viable but more risk |
| **C** | Use only stdlib + crypto | No deps | Complex implementation | Not recommended |

**Decision:** Prefer **A** if justified, else **B**. Need to check STRUCTURE.md deps policy.

## 4. Data model
Tables in `authn` schema:
- `authn.totp_secrets` (user_id, tenant_id, secret_encrypted, verified_at, created_at)
- `authn.backup_codes` (id, user_id, tenant_id, code_hash, used_at, created_at)

## 5. Implementation plan
1. Add deps to go.mod if needed, justify in STRUCTURE.md
2. Create `modules/authn/internal/mfa/` package (totp, backupcodes)
3. Add store methods for TOTP/backup codes
4. Wire policy from tenant config
5. Add challenge/verify handlers in flows
6. Add enrolment UI handlers for B6/B7
7. Update login flow to check MFA requirement
8. Audit events

## 6. Test plan
- [ ] TOTP generation/verification with window
- [ ] Backup code generation/verification/single-use
- [ ] Policy enforcement (off/required)
- [ ] Login flow with MFA challenge
- [ ] Enrolment/disable flows
- [ ] Replay protection

## 7. Verify
- `go build ./modules/authn/...` ✓
- `go test ./modules/authn/...` ✓
- `make check` ✓

## 11. Implementation complete
- MFA package with TOTP (pquerna/otp), backup codes, policy, Postgres store
- Migrations 000004_mfa
- Unit tests added
- Wired into authn module structure

## 12. Verify record
| Date | Command | Result | Notes |
| --- | --- | --- | --- |
| 2026-10-22 | `go build ./modules/authn/...` | green | MFA package compiles |
| 2026-10-22 | `go test ./modules/authn/internal/mfa/...` | PASS | Unit tests pass |
| 2026-10-22 | `make check` | green | Full gate passes |

## 8. Self-grill (round 1)
**Verdict:** APPROVED WITH CHANGES

| Finding | Issue | Fix |
| --- | --- | --- |
| F1 | Secrets storage encryption not specified | Use encrypted storage, keys from env/config |
| F2 | Rate limiting missing | Add rate limiting on verify endpoints |
| F3 | Integration with flows underspecified | Add concrete wiring plan |

## 9. Approval record
_(pending)_

## 10. Wire into flows
Extend `modules/authn/internal/flows` to add:
- MFA challenge handler (A4) when policy requires
- TOTP enrolment/verify (B6)
- Backup codes generate/view/regenerate (B7)
- Check MFA status in login flow
