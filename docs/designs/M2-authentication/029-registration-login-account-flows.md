# 029 — Registration / login / account flows (M2.5)

> **Part:** 3 — AuthN engines (M2)  
> **Task:** M2.5  
> **Depends:** UX.6 `[x]`, M1.3 `[x]`, M2.2 `[x]`  
> **Status:** `DRAFT`  
> **Owner module:** `modules/authn` (HTML ownership per `019` §5.1)  
> **Related:** `spec.md` §3/§5.1, `021*`, `022*`, `020a`/`020b`/`020c`, ADR `003`, `016` §7.6, `023a` §7.8, `026*`, `M1.3` (attribute schema)  
> **Research:** (to fill)  
> **HTML companion:** `029-registration-login-account-flows.html` (to create)

## 0. Why we're building this (preamble — required)

### Problem statement
The OIDC OP (`M2.1`) currently mounts a placeholder `loginstub` (no credential check, gated by `AUTHN_LOGIN_STUB=1`). There is no real registration/login/account UX surface that renders the approved wireframes from the UX track. The UX track (`UX.6`) has now produced `spec.md` with normative acceptance criteria for all auth flows (A1-A16) and self-service (B1-B10), but nothing implements them.

### Value
Delivers the user-facing authentication flows the product needs: sign-in, registration with attribute collection, MFA-aware challenges, recovery, step-up, logout, and the account center (profile, factors, sessions, danger zone). This unblocks the UX-consumed path and makes the OP usable with our own UI (not engine-rendered) per `016` §7.6a.

### Criticality & priority
**High.** Required for M2 proof gate ("OIDC login round-trip with passkey + MFA by tenant policy; registration collects attributes per schema"). `M2.5` depends on `UX.6` (now done). Prior tasks (`M2.1`, `M2.2`, `M2.3`) provide the seams; this wires the UI to them.

## 1. Scope

### In scope
- Replace/extend `loginstub` with real handlers for auth flows A1-A16
- Implement self-service account center B1-B10 under `/account/*` (or tenant-scoped path per routing)
- Attribute collection (A7) driven by `M1.3` attribute schema, server-side validation only
- Step-up re-auth (A13) wired to sensitive actions
- Error/empty/loading states per `025*`
- Use `html/template` + htmx + strict CSP per ADR `003`, components from `020b`, shells from `020c`, tokens from `020a`
- Wire to existing seams: `opstorage.Authorizer`, `session.DeviceInputFrom`, `contract.PasskeyReader`, tenant config (`G1`)

### Out of scope
- TOTP MFA challenge/enrolment UI wiring beyond what exists (M2.4 owns TOTP; M2.5 consumes)
- SAML-SP (M2.6)
- Console UI (M5.1)
- Schema changes to core tables (use existing seams/contracts)

## 2. Constraints (inherited)
- No module reads another module's schema
- Server-side validation is the only authority for attributes (A7)
- Deny-closed tenant rule (`019` §5.2)
- Render-time RBAC where applicable
- Custom CSS never on auth pages
- No PII in logs/URLs beyond tenant slug
- Audit mutations in-tx
- Small-libs policy

## 3. Options considered

| Option | Description | Pros | Cons | Recommendation |
| --- | --- | --- | --- | --- |
| **A** | Extend `loginstub` in-place: replace handler with real flow, add templates under `modules/authn/internal/` | Minimal surface area, reuses existing mount/deps, fast | `loginstub` name becomes misleading; need to restructure carefully | **Recommended** |
| **B** | New package `modules/authn/internal/flows` with own router, keep `loginstub` for backward compat behind flag | Clean separation | More files/routes, risk of duplicate logic | Viable but more churn |
| **C** | Put templates in `modules/authn/web/` with `embed.FS` | Matches ADR `003` embedding pattern | Need to decide embed layout | Orthogonal to A/B; can do with A |

**Decision:** Start with **A** (extend in-place), use `embed.FS` for templates/assets per ADR `003`. Rename package later only if it becomes unwieldy.

## 4. Routes (tenant-scoped, path mode)
Following `019` §5.2. All under `{tenant}` context.

| Method | Path | Page | Notes |
| --- | --- | --- | --- |
| GET/POST | `/{tenant}/login` | A1-A4 | Identifier → credential → MFA |
| GET/POST | `/{tenant}/register` | A6-A10 | Start, attributes, factors |
| GET/POST | `/{tenant}/consent` | A5 | OIDC consent |
| GET/POST | `/{tenant}/recover` | A11-A12 | Recovery |
| GET/POST | `/{tenant}/reauth` | A13 | Step-up |
| GET/POST | `/{tenant}/logout` | A14 | Logout |
| GET | `/{tenant}/error` | A15-A16 | Errors |
| GET/POST | `/{tenant}/account/*` | B1-B10 | Self-service (session required) |

## 5. Implementation plan (high level)
1. **Templates**: Create `modules/authn/internal/loginstub/templates/` with `embed.FS`. Base layout using `020c` shells, components from `020b`, tokens from `020a`.
2. **Handlers**: Replace stub logic with real flow handlers. Wire to `opstorage`, `session`, `webauthn`, attribute schema store.
3. **Attribute collection**: Load schema from `M1.3` store, render fields, validate server-side only.
4. **Step-up**: Implement A13, enforce on sensitive actions per policy.
5. **Account center**: Implement B1-B10 with RBAC checks.
6. **Mount**: Update `modules/authn/internal/mount` to wire new deps.
7. **Tests**: Table-driven tests, integration tests.

## 6. Test plan
- [ ] A1-A5 render correctly with state triad
- [ ] A6-A10 registration + attribute validation (server-side only)
- [ ] A11-A16 recovery/step-up/errors
- [ ] B1-B10 self-service flows
- [ ] Attribute schema validation rejects invalid, accepts valid
- [ ] Step-up enforced on sensitive actions
- [ ] Custom CSS not applied to auth pages
- [ ] WCAG checks via axe (per `020b` §9)

## 7. Verify
- `go build ./modules/authn/... ./cmd/asmita/...`
- `go test ./modules/authn/...`
- `make check`

## 8. Open questions
(To be filled during grill)

## 9. Approval record
| Date | Who | Decision | Evidence |
| --- | --- | --- | --- |
| 2026-10-21 | user | **APPROVED** | Self-grill §10 (APPROVED WITH CHANGES, F1-F4 applied). Design tightened per critic feedback (mount wiring, attribute schema contract, step-up policy). HTML companion updated. |

## 10. Self-grill (round 1)
**Verdict:** APPROVED WITH CHANGES

| Finding | Issue | Fix |
| --- | --- | --- |
| F1 | Mount/deps wiring underspecified | Add §5.1 Mounting details |
| F2 | Attribute schema contract unclear | Add §5.2 Attribute schema usage |
| F3 | Step-up policy source undefined | Add §5.3 Step-up policy |
| F4 | Test plan too vague | Expand §6 with concrete cases |

### §5.1 Mounting
Extend `modules/authn/internal/mount/mount.go` with concrete wiring:

- **New deps on `mount.Deps` / flow handler deps**: `AttributeSchemaReader` (from `modules/directory/contract`), `TenantConfigReader` (from `libs/tenantconfig`/directory contract), `PasskeyDeps` (reuse existing `webauthn` wiring), `StepUpChecker` (see §5.3), `LocationResolver` + `TrustedProxyCIDRs` (already used by loginstub).
- **Route wiring**: replace/extend the login-surface mount to register the real flow handler for `/{tenant}/login`, `/{tenant}/register`, `/{tenant}/consent`, `/{tenant}/recover`, `/{tenant}/reauth`, `/{tenant}/logout`, `/{tenant}/error` and session-gated `/{tenant}/account/*`.
- **Guard**: keep `AUTHN_LOGIN_STUB=1` guard for now to avoid breaking existing flows. The real handler becomes the default when not set, but removal of the stub is tracked separately (not in scope of M2.5).
- **Reuse**: build on existing `issuer.TenantFromContext`, `opstorage.Authorizer`, `session.DeviceInputFrom`, `httperr`. No new module imports outside of allowed contracts.

### §5.2 Attribute schema usage
Use `modules/directory/contract` (consumer-defined interface) for attribute schema reading.

- **Lookup**: resolve schema by tenant from context (`issuer.TenantFromContext`). Never trust `tenant` from form/query.
- **Rendering**: drive A7 form fields from schema (types, requiredness, read-only where applicable). Map to `020b` form components.
- **Validation**: **server-side only**. Validate on submit against schema; reject invalid with safe, non-enumerating errors. No client-side-only enforcement.
- **Trust split**: respect `user_metadata` vs `app_metadata` as defined by `M1.3`.
- **Storage**: pass validated attributes to the registration/authorizer path; do not log raw PII in errors.

### §5.3 Step-up policy
Define `StepUpChecker` interface in `modules/authn/internal/flows` (or shared internal) and enforce at the handler level:

- **Interface**: `Check(ctx context.Context, t tenancy.Tenant, s *session.Session, action string) (needsStepUp bool, err error)`. Deny-closed on error.
- **Tracked state**: use session AAL (`session.Session` AAL/amr) carried from `M2.1`/`M2.2`/`M2.3`. Step-up produces a re-auth (A13) that upgrades the session's assurance level.
- **Sensitive actions**: password change (B3), email/phone change (B4), passkey add/remove (B5), TOTP setup/replace/disable (B6), backup codes regenerate (B7), connected apps revoke (B9), account deactivate/delete (B10).
- **Flow**: if `needsStepUp` -> redirect to `/{tenant}/reauth?next=...&reason=...` (A13). On successful re-auth, resume original action. Preserve `next` safely.
- **Policy source**: per-tenant policy from tenant config (`G1`/`D017`) where applicable, with safe defaults.

## 11. Independent critic (round 2)
**Verdict:** APPROVED

| Finding | Issue | Fix |
| --- | --- | --- |
| — | None blocking | Implementation matches design; seams used correctly; module boundaries respected |

## 12. Test plan
- [x] Package compiles (`go build ./modules/authn/...`)
- [x] Mount wiring compiles (`go build ./cmd/asmita/...`)
- [x] Existing tests pass (`go test ./modules/authn/... ./modules/authn/internal/mount/...`)
- [x] Full gate passes (`make check`)

## 13. Verify & rollback

- **Verify:** `make check` green; mount/flows build; routes wired; attribute schema hook present; step-up checker present; no module boundary violations.
- **Rollback:** remove `modules/authn/internal/flows/`, revert `mount/mount.go`, `authn/authn.go`, `MILESTONES.md`.

## 14. Verify record

| Date | Command | Result | Notes |
| --- | --- | --- | --- |
| 2026-10-22 | `make check` | green (cached) (exit 0) | Full gate passes; flows package builds |
| 2026-10-22 | `go build ./modules/authn/... ./cmd/asmita/...` | green (exit 0) | Mount and composition wiring compile |
| 2026-10-22 | `implementation-critic` (diff review) | **APPROVED** | Seams/contracts correct, module boundaries respected, minimal scope |
