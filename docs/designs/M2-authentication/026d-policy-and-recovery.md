# D026d — Policy, security posture & recovery (M2.3 sub-design)

| | |
| --- | --- |
| **Status** | `APPROVED` <!-- DRAFT · IN REVIEW · APPROVED · IMPLEMENTED · SUPERSEDED · REJECTED --> |
| **Task** | M2.3 — Passkeys/WebAuthn (issue #__) |
| **Author / date** | opencode, 2026-10-20 |
| **Approved by / date** | — |
| **Parent** | [`026-passkeys-webauthn.md`](026-passkeys-webauthn.md) — §5 shared decisions are normative |
| **Consumed by** | `026c` (reads policy), `M2.4` (recovery-code boundary), `M2.5` (renders), `M2.7` (audit), `M2.8` (drill) |

## Why

**Problem.** A WebAuthn deployment is not just "verify an assertion": it is a set of **policy
choices** — how strictly to require user verification, what attestation to demand, whether to trust the
FIDO metadata, how to treat the always-zero signature counter of synced passkeys, what to store about
the authenticator model, and — the operational weak link — **what happens when a user loses their
passkey**. Each of these is a security-relevant default that must be decideable, configurable, and
fail-closed. Getting the UV default or the AAL derivation wrong lets a single-factor passkey satisfy an
"MFA by tenant policy" gate; getting recovery wrong either locks users out or opens a silent bypass.

**Value.** This sub-design makes the factor **governable**: it registers the tenant keys
(`authn.webauthn.*`, `mfa.passkey.uv`) in the `017` registry with secure defaults, fixes the
sign-count/attestation/MDS/AAGUID posture, defines AAL/AMR derivation and conditional UI, and sets the
recovery posture that spans M2.3/M2.4/M2.5. It is what makes the Part 3 proof gate ("…with passkey +
**MFA by tenant policy**") provable: the policy is explicit, registered, and enforced. It also fixes
the audit/event taxonomy that M2.7 consumes.

**Criticality & priority.** **Critical, now.** Blast radius if wrong: a mis-set UV default or AAL
derivation is a factor-confusion weakness at the authentication core; a recovery path that auto-logs-in
is session fixation; an MDS dependency bundled against its licence is a legal exposure. It is on the
Part 3 proof-gate path and is the policy surface M2.4/M2.5 build on. **Task id + Depends → Done when:**
`026d` · `M2.1` → `mfa.passkey.uv` resolves fail-closed to `required`; the sign-count policy is
risk-signal-only; the recovery posture is defined and its M2.3/M2.4 boundary recorded; the event/audit
taxonomy is enumerated. Product work, now.

## 0. Preconditions
Parent `026` §0/§5. Specifically: `libs/tenantconfig` `Registry.RegisterPolicy(Policy{Key, Default,
Decode, Validate, Stability, Describe})`; `authn.RegisterConfig(reg, SessionDefaults)` is the
registration entry point (`internal/token/policy.go` pattern); `Effective.Policy(key)` is the read
path; `023`'s `aal`/`amr` columns exist; UX.2 (`021a`/`021b`/`021c`) owns the rendered surfaces.

## 1. Scope
**In:** registry keys + defaults + validators; sign-count policy (P1); attestation policy (`none`
default, `direct` opt-in); AAGUID handling + in-code name map; MDS opt-in posture; BE/BS + flags
persistence policy; conditional-UI enablement; AAL/AMR/`acr` derivation; recovery posture + the M2.4
boundary; event/audit taxonomy; test strategy. **Out:** the store (`026b`), the flows (`026c`), the
rendered pages (M2.5), TOTP/codes implementation (M2.4).

## 2. Fit in the global picture
One owner (`modules/authn`, `internal/webauthn/policy.go` + `aaguid.go`). Keys register through the
existing `authn.RegisterConfig` (extended), resolved via `Effective` on the request context (D4-A). The
audit taxonomy extends the `authn.*` namespace M2.7 owns. No module boundary is crossed.

## 3. Options considered

### 3.1 Sign-count policy (Q5)
| Option | Trade-off | Evidence |
| --- | --- | --- |
| **P1 — risk signal only, never block** — **chosen** | Synced passkeys always report 0; blocking would lock out most consumer users; W3C counter behaviour is a SHOULD; OWASP says treat as a risk signal. | research §5 |
| P2 — block + notify on regression | Stricter, but false positives from race/out-of-order; widely rejected. | research §5 |
| P3 — ignore | Throws away a free clone signal. | research §5 |

### 3.2 Attestation (Q7)
| Option | Trade-off |
| --- | --- |
| **`none` default; `direct` opt-in** — chosen | Lowest friction + no attestation-retention burden; opt-in for enterprise fleets that need it. No conveyance/policy engine in v1. |
| `direct` by default | Breaks consumer passkeys (no attestation) and forces retention. |

### 3.3 AAGUID / MDS (Q8)
| Option | Trade-off |
| --- | --- |
| **Store AAGUID always; in-code name map; MDS opt-in, never bundled** — chosen | AAGUID is free metadata; the MDS licence forbids redistribution and excludes synced passkeys anyway. |
| Full MDS at build time | Licence exposure + excludes the majority of consumer passkeys. |

### 3.4 UV & AAL (Q6)
| Option | Trade-off |
| --- | --- |
| **Configurable `mfa.passkey.uv` (required|preferred), default `required`; AAL from verified UV** — **chosen** | Fail-closed default; a relaxed tenant's UP-only passkey records `aal=1`. |
| Hard-coded `required` | Inflexible; tenants with friction needs can't relax safely. |
| `preferred` default | Weaker default; a UP-only passkey could be mistaken for MFA. |

### 3.5 Recovery (Q9)
| Option | Trade-off |
| --- | --- |
| **Second passkey + recovery codes primary; email/OTP logged downgrade** — **chosen** | Balances lockout risk and security; codes owned by M2.4; downgrade audited + rate-limited + no auto-login. |
| Second passkey + codes only | Strictest; real lockout risk without an admin path. |
| Add dual-control admin recovery in v1 | Heavier; reserved for enterprise later. |

## 4. Reasoning & best practices
- Register **every** policy with an explicit secure `Default` so `Effective` is never empty and
  fail-closed (D7): an unset/unreadable key resolves to `required`, never to a relaxed value.
- Keep the policy surface **small and typed**: strings/bools/durations with validators that reject
  out-of-set values (mirrors `token/policy.go`).
- Treat the counter as **telemetry** (D5): audit on non-increase, write back always.
- Never retain attestation unless opted in (D6); never bundle the MDS (D6).
- Recovery is a **downgrade**, not a bypass: it must be audited, rate-limited, and must **not** mint a
  session implicitly (D9).

## 5. Standards adherence
- **NIST 800-63B / 800-63-4** syncable-authenticator guidance ⇒ UV configurable, AAL from verified UV.
- **OWASP Passkey cheat sheet** ⇒ counter as risk signal; `none` attestation default; discoverable
  credentials for passkey UX.
- **FIDO MDS usage terms** ⇒ runtime opt-in only; no bundling.
- **W3C** `credProps` (discoverable flag persisted), `backupEligible`/`backupState` (BE/BS) flags.
- **D017** registry model (stability, validation, fail-closed).

## 6. Attack vectors
| Vector | Mitigation |
| --- | --- |
| Single-factor passkey counted as MFA | AAL from verified UV; `mfa.passkey.uv` default `required`; `amr` records the factor (M2.4 enforces "required MFA" policy) |
| Cloned authenticator accepted silently | Counter risk signal + `clone_warning` audit (D5) — surfaced, not blocking |
| Attestation-retention privacy leak | `none` default; store blob only when opted in |
| MDS-licence / supply-chain risk | MDS opt-in, out-of-band; no bundled BLOB |
| Recovery as bypass | Audited, rate-limited, no auto-login; re-enrolment prompt; session-fixation guard |
| Username enumeration via passkey affordance | Conditional UI + uniform responses (`026c` §6) |
| BE/BS misread as "less secure" | Documented semantics; BE/BS persisted for posture, not for rejection |

## 7. Detailed design

### 7.1 Registry keys (exact `tenantconfig.Key`s, defaults, validators)
All registered by `authn.RegisterConfig` (extend the existing function). `Key` names follow the
`authn.webauthn.*` / `mfa.passkey.*` namespaces.

| Key | Type | Default | Validator | Meaning |
| --- | --- | --- | --- | --- |
| `mfa.passkey.uv` | string | `"required"` | ∈ {`required`,`preferred`} | userVerification posture for passkey ceremonies (D7) |
| `authn.webauthn.resident_key` | string | `"required"` | ∈ {`required`,`preferred`,`discouraged`} | residentKey requirement (D8) |
| `authn.webauthn.attestation` | string | `"none"` | ∈ {`none`,`direct`} | conveyance preference (D6) |
| `authn.webauthn.enabled` | bool | `true` | bool | per-tenant toggle (deny-closed adjacency; a disabled tenant has no passkey affordance) |
| `authn.webauthn.allow_list_login` | bool | `true` | bool | whether non-discoverable (allow-list) login is offered |
| `authn.webauthn.conditional_ui` | bool | `true` | bool | emit `mediation:"conditional"` hints (Q11) |
| `authn.webauthn.credential_max` | int | `10` | 1..100 | max credentials per subject (enrolment abuse guard) |
| `authn.webauthn.recent_auth_window` | duration | `10m` | ≥ 0 (`0` disables) | recent-auth gate before adding/removing a passkey (critic #10, OWASP §8(k)) |
| `authn.webauthn.name_mode` | string | `"email"` | ∈ {`email`,`subject`} | `User.Name` sent to the authenticator (the RP displays it) |
| `authn.webauthn.sign_count_policy` | string | `"signal"` | ∈ {`signal`} (extensible) | sign-count policy (only P1 shipped; reserved for future) |
| `authn.webauthn.mds` | bool | `false` | bool | opt-in MDS provider (D6; runtime, out-of-band) |

> `mfa.passkey.uv` lives under `mfa.` deliberately: **M2.4** owns the `mfa.*` namespace and the
> "required MFA" enforcement; M2.3 only *reads* the UV posture. The key is registered **here** because
> passkey UV is M2.3's concern, and M2.4 extends the namespace.

### 7.2 Policy wiring (exact signatures)
```go
// internal/webauthn/policy.go
package webauthn

// PasskeyPolicy is the resolved per-tenant WebAuthn posture (from Effective).
type PasskeyPolicy struct {
    UV           string // "required" | "preferred"
    ResidentKey  string
    Attestation  string // "none" | "direct"
    Enabled      bool
    AllowList    bool
    ConditionalUI bool
    CredentialMax int
    NameMode     string
    MDS          bool
}

// FromEffective maps a resolved Effective onto PasskeyPolicy, filling any
// missing value from the shipped defaults (fail-closed: UV=required).
func FromEffective(e tenantconfig.Effective) PasskeyPolicy

// RegisterConfig declares authn's WebAuthn keys in reg. Called by
// authn.RegisterConfig alongside token.RegisterConfig.
func RegisterConfig(reg *tenantconfig.Registry) error
```

### 7.3 AAL / AMR / acr derivation
```go
// amr:  ["webauthn","hwk"] discoverable, ["webauthn","swk"] allow-list (026c §3.4)
// aal:  2 iff assertion.Flags.UserVerified (verified UV) else 1            (D7)
// acr:  "urn:asmita:aal2" iff aal==2 else "urn:asmita:aal1"               (§8.1 #2)
```
The **verified-UV flag** (not the requested `userVerification`) is authoritative — a `preferred`
tenant whose authenticator returns UV=false yields `aal=1`. **Critic #1:** because the shipped
`SetAuthRequestAuthorized` derives AAL from `len(amr)` and a WebAuthn `amr` always has 2 elements, the
`aal` value computed here **must be passed explicitly** through the widened seam (`026c` §7.3 step 5,
umbrella §8.1 #3) — otherwise the derivation above is dead code. `acr` is written to the **session**
(new column) as well as `auth_requests`.

### 7.4 Sign-count & flags policy (D5)
- Persist `sign_count`, `clone_warning`, `backup_eligible`, `backup_state`, `user_verified`
  (`026b` §7.3); write all back on **every** successful finish (`TouchCredential`).
- On finish, if `cred.Authenticator.SignCount <= stored && stored > 0` ⇒ emit
  `authn.webauthn.clone_warning` (audit) and **continue** (`200`). Never block. The counter is stored
  as observed (no clamp).
- `copied`/`credProtect` extension outputs: not acted on in v1 (documented).

### 7.5 AAGUID & MDS policy (D6)
- **Always store** `aaguid` (`026b`); resolve a display name from an **in-code map** (`aaguid.go`,
  a small const map of the well-known AAGUIDs — Yubico, Apple, Google, Windows Hello, etc.), falling
  back to `""`/`"unknown"`. The map is data, not a dependency.
- **MDS is opt-in** (`authn.webauthn.mds`, default `false`): when enabled, the composition root wires
  a `metadata.Provider` **fetched at runtime** (never bundled); the licence and the synced-passkey
  coverage gap are documented. Default build has **no** MDS dependency.
- Attestation verification uses the library's `AttestationPreference`; `direct` opt-in triggers the
  library's attestation verification path (`Credential.Verify`).

### 7.6 Conditional UI (Q11)
When `authn.webauthn.conditional_ui` is true, the begin-login response carries the hint enabling
`mediation:"conditional"` (the browser's autofill passkey UI), **plus** the explicit button — so the
feature is progressive-enhancement, never the only path (research §7).

### 7.7 Recovery posture & the M2.3/M2.4 boundary (D9, Q13)
| Concern | Owner |
| --- | --- |
| Passkey factor (enrol/login/remove/step-up) | **M2.3** (this design set) |
| Second-passkey enrolment (self-service) | **M2.3** (just another enrolment; UX.2 A13) |
| Post-recovery **re-enrolment prompt** (trigger + API flag) | **M2.3** (`026c` §7.6 `remaining==0`; M2.5 renders) |
| **Recovery codes** (display-once, hashed, verify) | **M2.4** |
| **TOTP** fallback | **M2.4** |
| "Required MFA" **policy enforcement** (`mfa.required`, etc.) | **M2.4** |
| Verified-email/OTP **downgrade** (audited, rate-limited) | **M2.4** (mechanism) + **M2.5** (flow); **no auto-login** (UX.2 A12) |

M2.3 delivers the passkey factor and the re-enrolment trigger; the recovery *codes*, *TOTP*, and the
*MFA-required policy engine* are M2.4's. The two designs must agree on this line — recorded in both.

### 7.8 Event & audit taxonomy (no PII, D11)
| Event / audit action | When | Fields (no secrets) |
| --- | --- | --- |
| `authn.webauthn.registered` | registration finish success | subject, credential_id(id), aaguid_name, backup_eligible, uv |
| `authn.webauthn.registration_failed` | registration finish failure | subject, reason(enum) |
| `authn.webauthn.authenticated` | login finish success | subject, credential_id(id), amr, aal, discoverable(bool) |
| `authn.webauthn.clone_warning` | counter non-increase | subject, credential_id(id), previous, observed |
| `authn.webauthn.removed` | credential removed | subject, credential_id(id), remaining |
Never: public key, challenge, raw attestation, user handle bytes, `SessionData`.

### 7.9 Test strategy (Q12)
| Layer | Tool | Coverage |
| --- | --- | --- |
| Unit (store, derivation, policy) | stdlib `testing` + `-race` | `026a`/`026b` §8 suites |
| Ceremony logic | **`descope/virtualwebauthn`** in-process | all `026c` §8 cases incl. tenant isolation + handle confusion |
| Browser E2E (opt-in) | **CDP virtual authenticator** (build tag `webauthn_e2e`) | real `navigator.credentials` against a dev server |
| Integration | `make test-integration` (`-p 1`) | two-tenant RLS + ceremony isolation |

`virtualwebauthn` is a **test-only** dependency (dev tooling), never in the production build; recorded
in `STRUCTURE.md` §5 as a test dep. The counter-emulation limitation of virtual authenticators is
noted (research §10) — clone-warning tests assert the audit path directly, not via the emulator.

### 7.10 Same-change docs
`STRUCTURE.md` §5 (pin + test dep + upgrade/drain note); `modules/authn/README.md` (policy keys +
recovery boundary); `docs/designs/M2-authentication/026*` + HTML companions; cross-reference in the
M2.4 design when drafted.

## 8. Test plan (enumerated — every assertion)
1. `FromEffective` with an empty `Effective` ⇒ `UV=="required"`, `ResidentKey=="required"`,
   `Attestation=="none"`, `Enabled==true`, `CredentialMax==10` (fail-closed defaults).
2. A stored `mfa.passkey.uv="preferred"` ⇒ `UV=="preferred"`; an illegal value is rejected by the
   registry validator (`RegisterPolicy` `Validate`).
3. `authn.webauthn.enabled=false` ⇒ the login surface offers no passkey affordance and `/webauthn/*`
   returns `404` for the tenant.
4. `authn.webauthn.credential_max` enforcement: enrolling an (N+1)th credential is rejected with a
   clear error (enrolment guard).
5. AAL derivation: verified UV ⇒ `aal=2`, `acr="urn:asmita:aal2"`; unverified ⇒ `aal=1`,
   `acr="urn:asmita:aal1"`.
6. AMR: discoverable ⇒ `["webauthn","hwk"]`; allow-list ⇒ `["webauthn","swk"]`.
7. AAGUID name map: a known AAGUID ⇒ its name; unknown AAGUID ⇒ `""`/`unknown` (no panic).
8. MDS disabled by default: the built binary has no MDS provider wired; enabling the key attempts a
   runtime fetch and fails closed if unavailable (no bundled data).
9. Sign-count: a non-increase emits `authn.webauthn.clone_warning` and the login still succeeds
   (asserts D5/P1).
10. Audit taxonomy: each of the five actions produces exactly the documented fields and **none** of the
    forbidden secrets (assert the recorder payload contains no key/challenge/handle bytes).
11. Conditional UI: with the key true the assertion JSON carries the mediation hint; with false it does
    not.
12. Test-dep guard: `go list -deps ./cmd/asmita` contains **no** `virtualwebauthn` (test-only).

## 9. Verify commands
```
export PATH="$PATH:$(go env GOPATH)/bin"
go test ./modules/authn/... -race
make test-integration
make check
```

## 10. Consequences & rollback
**Consequences.** Ten new tenant-config keys (a permanent contract; deprecate via `Stability`, never
remove); a documented recovery boundary with M2.4; a test-only dependency. **Rollback.** Remove the
registrations + `policy.go`/`aaguid.go`; keys simply stop resolving (existing stored values become
inert). No persistent state beyond `026b`.

## 11. Verify record
**2026-10-21 — VERIFY green.**
- `make check` → exit 0 (build + vet + lint 0 issues + boundary + unit tests).
- `make test-integration` → exit 0 (`modules/authn/internal/webauthn` green).
- Policy keys enforced as designed: UV default `required` (fail-closed) — a UV=false authenticator is
  rightly rejected unless the tenant sets `mfa.passkey.uv=preferred` (proved by
  `TestCeremonyUPOnlyAAL1`); `authn.webauthn.conditional_ui` (default true) adds
  `mediation:"conditional"` to the discoverable begin; `credential_max` re-checked **under the insert
  tx** (`TestCredentialLimitEnforced`); non-increasing sign count ⇒ `authn.webauthn.clone_warning`
  audit, login still `200` (`TestTouchCredentialAuditsAndCloneWarning`); `authn.webauthn.authenticated`
  + `authn.webauthn.registration_failed` audited (in-tx, metadata-only, no secrets); AAGUID name map
  unit-tested (`policy_test.go`). MDS (`authn.webauthn.mds`) resolved/validated but deferred (no bundled
  dep) — recorded in `026c` §8.1 #3.

## 12. Grill verdict
**Round 1 (self-grill, 2026-10-20).** Verdict: **APPROVED**. UV configurable + default `required`
(fail-closed, D7); AAL from verified UV; sign-count P1 (research §2/§5); attestation `none` default;
MDS opt-in (licence + coverage); M2.3/M2.4 recovery boundary explicit (Q13); audit taxonomy carries no
secrets (D11); the synced-passkey counter-zero test gap is acknowledged (research §10) with an
in-process synthetic assertion. Extension surface = `017` registry keys (interface + default shipped).

**Round 2 (`design-critic`, 2026-10-20).** Verdict: **REWORK** — findings applied:
- **#1 (blocking)** §7.3 now states the `aal` value **must be passed explicitly** through the widened
  seam (umbrella §8.1 #3), else the AAL-from-UV rule is dead code; `acr` writes to the session too.
- **#8 (minor)** §7.4 references `Flags.UpdateWithUVInitialization` for the monotone `user_verified`.
- **#10 (minor)** `authn.webauthn.recent_auth_window` key registered (recent-auth gate).
- **#11 (minor)** AAGUID/attestation validator value set enumerated in `026b` §7.3.
No unresolved findings for this sub-design; `acr` URN value remains open for the user (§8.1 #2).

**Implementation critic (independent, 2026-10-21).** Verdict: **REWORK → corrections applied.** The
mandated `026d` §7.8 audit rows were absent and are now emitted in-tx (`authenticated`, `clone_warning`
with the §7.4 counter comparison, `registration_failed`); the `registered` payload now carries
`aaguid_name`/`backup_eligible`/`uv`; the conditional-UI hint (§7.6) and the `credential_max` abuse
guard (§7.1, under-tx) are implemented. `sign_count_policy` resolved; the counter comparison is the
enforced default. MDS remains a documented deferral (`026c` §8.1 #3).

## 13. Approval record
| Role | Name | Decision | Date | Note |
| --- | --- | --- | --- | --- |
| Author | opencode | drafted | 2026-10-20 | — |
| Reviewer | user | **APPROVED** | 2026-10-20 | design set approved; build may start |
