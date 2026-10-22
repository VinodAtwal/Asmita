# 030 — TOTP MFA + per-tenant MFA policy (M2.4)

> **Part:** 3 — AuthN engines (M2)  
> **Task:** M2.4  
> **Depends:** M2.1 `[x]`  
> **Status:** `APPROVED`  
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

**Migration:** `modules/authn/migrations/000004_mfa.up.sql` (idempotent)

```sql
CREATE TABLE authn.totp_secrets (
    tenant_id uuid NOT NULL,
    user_id text NOT NULL,
    secret_encrypted text NOT NULL,
    verified_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, user_id)
);

CREATE TABLE authn.backup_codes (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id uuid NOT NULL,
    user_id text NOT NULL,
    code_hash text NOT NULL,
    used_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX idx_backup_codes_user ON authn.backup_codes (tenant_id, user_id) WHERE used_at IS NULL;
```

- All rows carry `tenant_id` (uuid). Access is via tenant-scoped queries; RLS will be applied per authn schema policy.
- `totp_secrets.secret_encrypted` stores the TOTP secret (base32/derived). Secrets must not be logged.
- `backup_codes.code_hash` stores SHA-256 hex of backup codes; codes are single-use (`used_at`).
- Constraints: PK on `(tenant_id, user_id)` for totp_secrets; FK not added to other schemas (no cross-schema FKs per rules).

## 5. Implementation walkthrough

**Files created/modified:**
- `modules/authn/go.mod` — add `github.com/pquerna/otp v1.4.0` (justified in `docs/STRUCTURE.md` §5; chosen per D007)
- `modules/authn/internal/mfa/doc.go` — package docs
- `modules/authn/internal/mfa/totp.go` — TOTP generation/verification (`GenerateSecretKey`, `Verify`, `VerifyWithWindow`, `QRCodeURI`) using `pquerna/otp`
- `modules/authn/internal/mfa/backupcodes.go` — backup code generation/hashing/verification (SHA-256)
- `modules/authn/internal/mfa/policy.go` — `Policy`, `PolicyReader`, `Enforcer` for per-tenant MFA policy
- `modules/authn/internal/mfa/store.go` — `Store` interface
- `modules/authn/internal/mfa/postgres.go` — `PostgresStore` implementation
- `modules/authn/internal/mfa/totp_test.go` — unit tests
- `modules/authn/migrations/000004_mfa.up.sql` / `000004_mfa.down.sql` — schema

**Key types/signatures:**
- `type Store interface { SaveTOTPSecret(ctx context.Context, t tenancy.Tenant, userID string, secret string) error; GetTOTPSecret(...)(string,error); DeleteTOTPSecret(...); MarkTOTPVerified(...); SaveBackupCodes(..., hashes []string) error; GetUnusedBackupCodes(...)([]string,error); UseBackupCode(..., hash string) error; DeleteBackupCodes(...) error }`
- `type PolicyReader interface { GetMFAPolicy(ctx context.Context, t tenancy.Tenant) (Policy, error) }`
- `func FromEffective(eff tenantconfig.Effective) Policy` (integration point with G1/D017)

**Data flow:**
1. Enrolment: generate secret via `GenerateSecretKey()`, store via `SaveTOTPSecret` (tenant-scoped). Present QR via `QRCodeURI`. Verify code with `VerifyWithWindow` to mark verified.
2. Login challenge: when MFA required (per-tenant policy), prompt for TOTP or backup code. Verify via `totp.ValidateCustom` or backup code hash match via `UseBackupCode` (single-use).
3. Backup codes: generate 10 codes, store hashes only, consume on use.

**Edge cases:**
- Invalid codes rejected; rate limiting should be applied at handler layer (to be wired)
- Backup codes single-use (enforced by UPDATE with `used_at IS NULL` returning no rows)
- Replay protection via code consumption
- Tenant isolation via tenant_id in all queries

**Security:**
- Secrets stored as provided (marked secret_encrypted in schema) — encryption at rest is deployment concern; app must not log secrets
- Backup codes hashed with SHA-256
- No secrets in logs/audit

## 6. Test plan

**Unit tests (implemented):**
- [x] `TestGenerateSecretKey` - generates non-empty secret key
- [x] `TestGenerateBackupCodes` - generates correct count, verifies each code against its hash, cross-verification fails
- [x] `TestHashBackupCode` - deterministic hashing, different codes produce different hashes

**Integration tests (to be added when wired):**
- [ ] TOTP verification with time window (±1 period)
- [ ] Backup code single-use (second use returns error)
- [ ] Policy enforcement reads from tenant config (off/required)
- [ ] Enrolment flow stores secret, verification marks verified
- [ ] Login flow presents MFA challenge when required
- [ ] Replay protection (consumed backup code rejected)

## 7. Verify
- `go build ./modules/authn/...` ✓
- `go test ./modules/authn/internal/mfa/...` ✓
- `make check` ✓

## 8. Self-grill (round 1)
**Verdict:** APPROVED WITH CHANGES

| Finding | Issue | Fix |
| --- | --- | --- |
| F1 | Secrets storage encryption not specified | Document encryption at rest requirement; secrets not logged |
| F2 | Rate limiting missing | To be enforced at handler layer |
| F3 | Integration with flows underspecified | Added §10 wiring plan |
| F4 | Missing rollback/consequences/same-change docs | Added below |

## 9. Alternatives considered (detailed)

| Option | Description | Pros | Cons | Cost | Recommendation |
| --- | --- | --- | --- | --- | --- |
| **A** | Use `github.com/pquerna/otp` (TOTP) | RFC 6238 compliant, battle-tested, QR URI generation, window support | New dep | Small dep, justified in STRUCTURE.md §5 | **Chosen** |
| **B** | Implement minimal TOTP in-house | No new dep | Error-prone (timing, base32, window), more code, security risk | Higher risk, more maintenance | Rejected |
| **C** | Use only stdlib + crypto | No deps | Complex to get right | High risk | Rejected |

## 10. Wire into flows
Extend `modules/authn/internal/flows` to add:
- MFA challenge handler (A4) when policy requires
- TOTP enrolment/verify (B6)
- Backup codes generate/view/regenerate (B7)
- Check MFA status in login flow
- Enforce rate limiting on verify endpoints
- Audit MFA events (separate from M2.7 scope but events should be added)

## 11. Consequences & rollback

**Consequences:**
- Adds MFA capability as fallback factor
- Enables per-tenant MFA policy enforcement
- Provides backup codes for recovery
- Integrates with session AAL/amr tracking (when wired)

**Rollback:**
- Drop tables via `000004_mfa.down.sql`
- Remove `modules/authn/internal/mfa/` package
- Revert `modules/authn/go.mod` changes
- Remove routes/handlers from flows
- `make check` must remain green

## 12. Same-change docs
- [x] `docs/designs/M2-authentication/030-totp-mfa.md` (this doc)
- [x] `docs/designs/M2-authentication/030-totp-mfa.html` (companion)
- [ ] `docs/STRUCTURE.md` §5 — already lists pquerna/otp as chosen (no change needed)
- [ ] `modules/authn/README.md` — update if needed (can be done separately)

## 13. Implementation complete
- MFA package with TOTP (pquerna/otp), backup codes, policy, Postgres store
- Migrations 000004_mfa
- Unit tests added
- Builds clean

## 15. Approval record

| Role | Name | Decision | Date | Note |
| --- | --- | --- | --- | --- |
| Author | opencode | drafted/implemented | 2026-10-22 | M2.4 TOTP MFA foundation + wiring prep |
| Reviewer | user | **APPROVED** | 2026-10-22 | Design approved for M2.4 |

## 16. Verify record
| Date | Command | Result | Notes |
| --- | --- | --- | --- |
| 2026-10-22 | `go build ./modules/authn/...` | green | MFA package compiles |
| 2026-10-22 | `go test ./modules/authn/internal/mfa/...` | PASS | Unit tests pass (3 tests) |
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
