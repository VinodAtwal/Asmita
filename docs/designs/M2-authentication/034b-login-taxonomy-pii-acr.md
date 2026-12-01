# 034b — `authn.login.*` taxonomy, the PII boundary & ACR unification (M2.7 slice 2)

- **Status**: `APPROVED` — user decision 2026-11-25 (grill gate: rounds 12–13 clean; §8 Q-B1…Q-B10 answered)
- **Parent**: [`034-m27-authn-events.md`](034-m27-authn-events.md) (umbrella: why, commitment
  inventory C1–C15, shared decisions SH-D1…D7) · **Task**: M2.7 (GH #84) · **Date**: 2026-11-21
- **Read-first**: umbrella §0/§2/§3 → research **`2026-11-21-technical-authn-events-taxonomy.md`**
  (F3 = token-in-logs, F5 = ACR, F6 = local state) → `025` §4/§4b (writer convention, outcome
  rule, payload render allowlist) → `016` §7.11 (audit envelope) → `034a` (the outbox substrate
  this slice writes `authn.v1.login.succeeded` through).
- Covers umbrella commitments **C2, C4, C5, C6 (ACR half), C8, C9, C10, C11, C13 (login-row
  half), C14, C15**.
- **Depends on `034a`** (§7): the funnel's event append **and the F1–F4 failure pairing** need
  `recordMutation` + `SubjectLoginSucceeded`/`SubjectLoginFailed` (Q-A6=B). The `audit_log`
  index (§3.6) is independent of `034a`.

---

## 0. Why

### 0.1 Problem statement

Asmita ships every real login path but **records no login-failure rows at all**: `flows/signin.go`
has zero `recordAudit` calls (wrong password re-renders the form), the rate limiters answer 429
with *"nothing is written, so no state"* (`signin.go:215`), `DenyAuthRequest` audits only the
consent-deny path, and **no `authn.login.*` audit action exists anywhere** — `032c` §8 explicitly
gave *"the whole `authn.login.*` taxonomy"* to M2.7 (D10 shipped one escape hatch,
`authn.consent.denied`). ASVS 5.0 **V16.3.1** — *log all authentication operations, successful
and unsuccessful* — is therefore unmet. Three more gaps ride the same task: (a) **no log-scrub
mechanism** — `007` threat #3 promised a *"log scrub rule in M2.7"* and the logger is built
bare (`cmd/asmita/main.go:79`); (b) **no proof** that token material stays out of logs/audit/events
(the Done-when is asserted by discipline, never tested — C15); (c) **three live ACR vocabularies**
in shipped logins — flows publishes `urn:asmita:acr:pwd|mfa` while WebAuthn and SAML publish
`urn:asmita:aal1|aal2` (`032d` R6 promised unification "until M2.7"). Finally, `audit.audit_log`
carries **no tenant/time index** (PK only), so `025`'s viewer filter would seq-scan (C9).

### 0.2 Value

One designed login family (`authn.login.succeeded` + `authn.login.failed{reason}`) makes every
sign-in outcome auditable and queryable; a taxonomy reconciliation guarantees every action renders
a truthful outcome under `025`'s binding derivation rule; a stdlib scrub guard + **canary
integration test** turns the no-token-material promise into a repeatable CI proof (the Done-when);
one ACR pair removes a known inconsistency from every RP-visible `id_token`; and the index makes
the M5.1 audit viewer's primary query indexed. Directly feeds the Part 3 proof gate and M6.1's
evidence pack (ASVS V16.2.5/V16.3.1 rows become demonstrable).

### 0.3 Criticality & priority

- **Criticality — high (security axis)**: unauditable sign-ins defeat incident response;
  a leak discovered *after* tokens have landed in a log store is a credential incident; two ACR
  vocabularies force every future RP integration to handle both. Blast radius if wrong: missed
  security evidence + a secret in logs + contract churn at M3/M5.
- **Priority**: user-set order M2.4/M2.5 → **M2.7** → M2.8; task `2.7`, *Depends* `2.2`,
  *Done when* *events audited in-tx; no token material in logs/audit*. This slice is the
  Done-when's *"no token material"* half (§3.4) plus C4's taxonomy.

## 1. Scope

**In**: the `authn.login.*` audit family (funnel success + every failure/throttle site, §3.1 —
success **and** failure pair their events per `034a` Q-A6=B/Q-A6b=A); the full taxonomy
reconciliation against `025` §4/§4b incl. payload-outcome fixes and the label
amendment (§3.2); the log-scrub mechanism (§3.3); the canary + correlation proofs (§3.4); ACR
unification (§3.5); the `audit_log` index + RLS disposition (§3.6); evidence discharges for
already-built items (§3.7).

**Out (with owners)**: event **emission** mechanics (`034a` — this slice only supplies the
funnel + F1–F4 call sites); the audit viewer UI,
CSV, reader queries (M5.1); `audit_log` RLS + `GRANT SELECT` (Q-B6 deferral → M5.1 reader task);
step transitions stay unaudited (`032c` D31 re-affirmed); A9b/A10 second-factor-limiter hits
(authenticated self-service throttles — no login fact; recorded as a non-goal in §3.1); the
invite-email flow (`034b` §3.7 discharge → M5.1).

## 2. Constraints (inherited, not re-litigated)

- STRUCTURE rules **3/4/6/11**: mutation + audit (+ outbox when a subject exists) in ONE tx;
  `corr_id`/`op_id` from context only; no new Go deps; every statement idempotent.
- SH-D2…D5 (umbrella): shared `event_id` for paired audit+outbox rows; metadata-only payloads
  (`025` §4b governs *rendering* — non-allowlisted keys render `"…": "<redacted>"`, which is
  deliberate per `025` Q3); writer convention `<domain>.<entity>.<event>` with the S1 outcome
  derivation (failure tokens `{failed,error,rejected}`, deny tokens `{deny,denied,detected,blocked}`)
  or an explicit `payload.outcome`.
- ASVS 5.0 V16.2.5 / V16.3.1 / V16.3.3 + OWASP Logging Cheat Sheet exclusion list (research F3)
  are the acceptance yardsticks cited in §10.
- Minimal diff: no shipped action renamed; no approved design (`031`, `026c`, `032d`, `032eb`)
  violated without a recorded §8 decision.

## 3. Design

### 3.1 The `authn.login.*` audit family

Two new actions (SH-D4-compliant by construction):

| Action | Last segment | Derived | Written at | Payload (keys ⊆ metadata) |
| --- | --- | --- | --- | --- |
| `authn.login.succeeded` | `succeeded` | **Success** | funnel, one tx with session creation (`034a` E11) | `{client_id, amr, aal, acr}` |
| `authn.login.failed` | `failed` | **Failed** | every flows sign-in failure/throttle site (pairs `authn.v1.login.failed`, `034a` E12) | `{reason, attempts?}` — `reason` ∈ closed set below |

**Reason allowlist (closed — helpers reject nothing but callers pass consts only):**
`invalid_credentials` · `invalid_code` · `rate_limited`.

**Success hook (Q-B1 option A):** inside `SetAuthRequestAuthorized`
(`modules/authn/internal/opstorage/authrequest.go:287`), after the `auth_requests` UPDATE and
**before `tx.Commit`**:

```go
payload, _ := json.Marshal(map[string]any{
    "client_id": clientID, "amr": amr, "aal": aal, "acr": acr,
})
if err := s.recordMutation(ctx, tx, tenant, "authn.login.succeeded",
    subject, sess.ID, outbox.SubjectLoginSucceeded, payload); err != nil {
    return session.Session{}, err
}
```

- `recordMutation` (defined in `034a` §3.3) mints **one** `event_id`, writes the audit row and
  the `authn.v1.login.succeeded` outbox row on this tx (SH-D2). Entity = session id, actor = subject.
- **All four callers are logins**: flows consent-finalize (`consent.go:140`), WebAuthn
  (`webauthn/flows.go:419`), SAML ACS (`saml/handlers.go:379`), login stub (`loginstub:102`).
  Re-auth/step-up (`033`) do **not** call it (verified — they bump AAL on an existing session and
  audit `authn.session.step_up`); the registration direct-session path (`register.go:344`
  `SessionCreate.Start`) does **not** call it either — registration is not a login (it is covered
  by `session.created` + its own actions; recorded here so nobody "fixes" the gap later).

**Failure sites (exact edits):**

| # | Site (verified 2026-11-21) | Today | Edit |
| --- | --- | --- | --- |
| F1 | `flows/signin.go:293-306` — `ErrInvalidCredentials` case | `UpdateSignIn(patch{Attempts,LastError})` only | call new `h.deps.SignIn.FailSignInAttempt(r.Context(), tenant, st.ID, "invalid_credentials", attempts, notify.Fingerprint(st.Identifier))` — one tx: the attempt patch **+** `authn.login.failed` audit **+ the paired `authn.v1.login.failed` outbox row** (Q-A6=B: the seam writes through `recordMutation`, one shared `event_id`, SH-D2). **Error handling mirrors the `UpdateSignIn` call it replaces** (`signin.go:298-305`): `ErrAuthRequestNotFound` ⇒ the same callback redirect; else log + `terminalError(500)` — never a different response shape |
| F2 | `flows/mfa.go:146-160` — `mfa.ErrFactorRejected` case (A4 challenge) | same patch-only pattern | `FailSignInAttempt(..., "invalid_code", attempts, notify.Fingerprint(st.Identifier))` — same one-tx audit + paired-event shape as F1 (Q-A6=B) — with the **same** notFound-redirect / else-500 handling (`mfa.go:151-158`) |
| F3 | `flows/signin.go:217-222` — login limiter 429 (`"nothing is written"` comment at 215-216) | no write | after `Allow` fails: `h.deps.SignIn.RecordLoginFailure(r.Context(), tenant, st.ID, "rate_limited", notify.Fingerprint(st.Identifier))` — **own tx, audit + paired event** (Q-A6=B: `recordMutation`, `034a` §3.3 — no attempt columns touched, same as before); **the 429 response is written first and stands regardless** — an audit/event-write failure is logged, never promoted to a 500 (a throttle must not become a server error) |
| F4 | `flows/mfa.go:103` — `mfaLimiterAllow` under `mfaPOST` (A4; def at `:409`) | no write | `mfaLimiterAllow` gains an `authRequestID string` param. **Values pinned**: A4 (`mfa.go:103`) passes `st.ID`; A9b (`:242`) and A10 (`:324`) pass `""`. The helper writes `RecordLoginFailure(..., "rate_limited")` **only when `authRequestID != ""`** — so only the A4 site produces a login row **and its paired `authn.v1.login.failed` outbox row** (Q-A6=B); the A9b/A10 sites are authenticated self-service throttles: **no login row, no event** (non-goal above). **Tenant pinned (GRILL #6 R6-2)**: the helper re-derives `tenancy.Tenant` from `issuer.TenantFromContext(r.Context())` (`r` is already its param; `issuer` is already imported — `mfa.go:102`), so its signature gains exactly the one pinned param — widening `tenantID` to `tenancy.Tenant` or adding a second param is out of the pin. **Q-B9(a) delta (now definitive — Q-B9=A)**: `mfaLimiterAllow` also gains the trailing `identifierFP string` (A4 passes `notify.Fingerprint(st.Identifier)` — `st` is loaded at `mfa.go:95`, before the limiter; A9b/A10 pass `""`) and forwards it to `RecordLoginFailure` — the same one-param-per-site delta as F1/F2/F3 |
| F5 | `webauthn/flows.go:389-391` and `:408-410` — both `401 invalid_grant` verification failures in `loginFinish` | nothing written | new `h.deps.Store.RecordAuthenticationFailed(r.Context(), t, cer.ID, subject, "verification_failed")` — mirrors `RecordRegistrationFailed` (own tx, `Source: "authn.webauthn"`), action **`authn.webauthn.authentication_failed`** (pair of `authn.webauthn.authenticated`); `cer.ID` is the ceremony id both sites have in scope (entity = ceremony id, actor = subject or `"system"`) |
| F6 | `saml/handlers.go:231` — ACS limiter 429 | nothing written | `authn.saml.login_failed` (existing const `ActionLoginFailed`, `handlers.go:33`) with payload `{reason:"rate_limited"}` via `h.audit` (`handlers.go:468` — the handler's own audit helper), **entity `""`** (the limiter fires before the AuthnRequest is resolved — same posture as `relay_state_replayed`'s `""` entity) — **method-twin rule** (Q-B2 C): federated paths use their own action |
| F7 | `flows/recover.go:127` — recovery-request limiter 429 | nothing written | Q-B3 option A: new seam method `Recovery.RecordRateLimited(ctx, t, email string)` on `flows.Recovery` (`interfaces.go:156`), implemented by `recovery.Service` via its existing `auditOnly` (`recovery/service.go:460`) → action `authn.recovery.rate_limited`, payload `{recipient_fp, outcome:"failure"}` (SH-D4 explicit override — `rate_limited` alone derives Success). **The seam takes the raw email** (the handler already holds `v.email`; consistent with `Request(ctx, t, email, …)` on the same interface) and `recovery` fingerprints it internally via `notify.Fingerprint` (`notify/log.go:29`) — PII stays inside `recovery`, `flows` never computes a fingerprint here |
| F8 | `flows/signin.go:307-311` (`default:` — D27 directory outage) + `flows/mfa.go:161-164` default | log-only | **unchanged** — infrastructure faults are not authentication failures; recorded as a decision (no attacker signal, no mutation) |

**Audit/event-write failure posture (general rule — GRILL #7 R7-1, F3's rationale applied to every
row above):** at **F4, F5 and F7** an audit (or, under Q-A6=B, audit+event) write failure is
**logged and never promoted** —
the handler's response (429 / 401) stands. Precedents: F3's own cell; `webauthn/flows.go:177-179`
(`RecordRegistrationFailed` error → `Log.ErrorContext`, then the response is written anyway —
F5 mirrors this at the call site, not only at the store method); `h.audit` in SAML has no return
value at all (F6, posture carried). Logger: `h.deps.Log.ErrorContext` (in scope at all three
sites — `recover.go:121` uses it today). **F1/F2 keep their own pinned posture** (mirror
`UpdateSignIn`: not-found ⇒ callback redirect, else log + terminal 500) — a verification-path
infrastructure fault *is* a 500 there; this rule does not touch it.

**New/changed seams (exact signatures):**

```go
// flows/interfaces.go — SignInStore gains (Q-B9=A, 2026-11-24: trailing fingerprint):
FailSignInAttempt(ctx context.Context, t tenancy.Tenant, id, reason string, attempts int, identifierFP string) error
RecordLoginFailure(ctx context.Context, t tenancy.Tenant, id, reason string, identifierFP string) error // audit + paired event (Q-A6=B)
// `identifierFP` = the flows caller's notify.Fingerprint(st.Identifier) —
// opstorage never sees the raw identifier; `""` ⇒ the key is omitted from
// the payload. F1/F2/F3 pass it at their call sites; F4's `mfaLimiterAllow`
// forwards it (A4 computes it from the loaded `st`, A9b/A10 pass `""`).

// flows/interfaces.go — Recovery gains (F7: raw email in, fingerprint
// computed inside recovery via notify.Fingerprint — PII never leaves the
// package that already owns it):
RecordRateLimited(ctx context.Context, t tenancy.Tenant, email string) error

// opstorage (Storage implements both):
//  - UpdateSignIn refactored: extract updateSignInTx(ctx, tx, t, id, p) (string, error)
//    (existing body, signin.go:134, plus `RETURNING COALESCE(subject,'')` on its UPDATE);
//    UpdateSignIn = Begin + updateSignInTx + Commit, ignoring the subject (unchanged API).
//  - FailSignInAttempt = Begin + updateSignInTx(patch{Attempts:&attempts, LastError:&reason})
//    -> subject + recordMutation("authn.login.failed", actor = subject-or-"system", entity = id,
//    outbox.SubjectLoginFailed, payload {reason, attempts}) + Commit.
//    // rule 3: mutation + audit + outbox, ONE tx, one event_id (Q-A6=B)
//  - RecordLoginFailure = own tx (tenancy.Begin) + `SELECT COALESCE(subject,'') FROM
//    authn.auth_requests WHERE tenant_id=$1 AND id=$2` + recordMutation("authn.login.failed",
//    actor by the same rule, outbox.SubjectLoginFailed, payload {reason}) + Commit —
//    same tail as FailSignInAttempt (no attempt columns touched).
//
// Actor resolution pinned (GRILL #5 R5-9): the subject is read IN-TX from the row the
// statement already touches — never a caller-supplied or best-effort value. `subject`
// lands only via SetSignInProof's UPDATE (opstorage/signin.go:202 `SET subject = $3…`,
// first called on password success at flows/signin.go:283) or the authorize UPDATE — so
// F1 (no proof written yet) and F3 (the limiter at flows/signin.go:217 runs before any
// proof) resolve actor "system", while F2 (password proof already landed) resolves the
// subject. Empty/NULL ⇒ "system".

// webauthn Store gains (F5):
RecordAuthenticationFailed(ctx context.Context, t tenancy.Tenant, id, subject, reason string) error
// own tx, action authn.webauthn.authentication_failed, Source "authn.webauthn",
// actor = subject or "system". entity = id — the CEREMONY id, always in scope at
// both loginFinish sites (flows.go:389/408). Note the deliberate divergence from
// RecordRegistrationFailed (store.go:221), whose entity is the subject: registration
// always knows its subject, an authentication failure may not (discoverable login with
// an unknown credential), and cer.ID is the stable forensics join back to the ceremony
// row (which carries auth_request_id/subject).
```

Nil-seam posture: `SignInStore`/`Recovery` nil ⇒ deny-closed terminal error (existing `032c`
convention) — the audit rides the seam that already gates the action, never a best-effort extra.
**Reconciled with F3 (GRILL #2 C2b-1):** a nil `SignIn` is *unreachable* at F3/F4 — the caller
resolves `st` via `SignIn.SignInState` (`signin.go:158`) before `verifyStep` (`:213`) runs the
limiter — so a genuinely nil seam has already failed upstream under the convention above, and
F3's "stands regardless" governs **audit/event write failures** only (log it, keep the 429).

### 3.2 Taxonomy reconciliation (C2/C8 — the binding compliance table)

Method: every audit action reachable through `recordAudit`/`recordMutation`/`newEntry` call sites
(policy-key literals excluded — `authn.login.require_verified_identifier`, `authn.session.*_ttl`,
`grace_seconds`, `history_days`, `location.enabled`, `authn.token.*_format/*_ttl/jwe_*/jws_*`,
`authn.webauthn.{allow_list_login,attestation,conditional_ui,credential_max,enabled,mds,name_mode,
recent_auth_window,resident_key,sign_count_policy}`, and the `Source` strings `authn.mfa`,
`authn.recovery`). Expected outcome = `025` §4's S1 rule (last segment) unless `payload.outcome`
is set.

| Action | S1 derivation | Expected | Verdict / fix in this design |
| --- | --- | --- | --- |
| `authn.session.created/.ended/.revoked/.logout/.step_up` | not a failure/deny token | Success | ✅ compliant — note `authn.session.reuse_eraser` is a **tenantconfig policy key** only (`token/policy.go:45`, `session/store.go:30`), not an audit action; the eraser's real action is `authn.token.reuse_detected` (row below) |
| `authn.session.create_failed` | `failed` → Failure | Failed | ✅ |
| `authn.session.revoke_denied` | `denied` → Denied | Denied | ✅ |
| `authn.token.issued/.revoked/.refresh_rotated/.policy_clamped` | — | Success | ✅ |
| `authn.token.reuse_detected` | `detected` → Denied | Denied | ✅ |
| `authn.grant.revoked`, `authn.consent.denied`, `authn.client.auth_failed` | — | Success/Denied/Failed | ✅ |
| `authn.logout.delivered/.skipped/.delivery_failed` | — | Success/Success/Failed | ✅ (matches `025`'s own mapping) |
| `authn.mfa.{enrolled,verified,removed,backup_codes_issued,remember_device_issued,remember_device_used}` | — | Success | ✅ |
| `authn.webauthn.{registered,authenticated,removed,renamed}` | — | Success | ✅ |
| `authn.webauthn.registration_failed` | `failed` | Failed | ✅ |
| `authn.webauthn.clone_warning` | not a failure/deny token | Success | ✅ accepted — a clone warning documents a *successful* auth with a security note; `025` has exactly three states and the warning lives in `payload.reason` (recorded, not changed) |
| **`authn.webauthn.authentication_failed`** (new, F5) | `failed` | Failed | ✅ new action |
| `authn.saml.{login_succeeded,algorithm_opt_in,idp_config_changed}` | — | Success | ✅ |
| `authn.saml.login_failed`, `idp_initiated_denied` | `failed`/`denied` | Failed/Denied | ✅ |
| **`authn.saml.relay_state_replayed`** | `replayed` → **Success** | Denied | ⚠️ **fixed**: add `payload.outcome:"denied"` at the write site (anti-replay is a denial; action stays — `031`-shipped and tested) |
| `authn.recovery.{code_issued,reset,revoked_all}` | — | Success | ✅ |
| `authn.recovery.code_rejected` | `rejected` → Failure | Failed | ✅ |
| `authn.recovery.reset_abandoned` | not a token | Success | ✅ accepted (neutral/expected outcome, `025` §2) |
| **`authn.recovery.requested`** (miss path — fires **only** when the identifier is unknown, `recovery/service.go:134`) | `requested` → **Success** | Failure | ⚠️ **fixed**: add `payload.outcome:"failure"` (its rows are 100% "no code issued"; naming stays per S4b) |
| **`authn.recovery.rate_limited`** (new, F7 — Q-B3=A) | `rate_limited` → Success | Failure | ⚠️ **fixed at creation**: `payload.outcome:"failure"` — the worked SH-D4 example |
| `authn.account.{identifier_added,identifier_applied,password_changed}` | — | Success | ✅ |
| **`authn.login.succeeded`** (new) | `succeeded` | Success | ✅ |
| **`authn.login.failed`** (new) | `failed` | Failed | ✅ |

**Deliverable**: this table *is* the `025` §4 label amendment (Q-B7): label rows for every action
`025`'s 2026-10-16 snapshot predates — `authn.mfa.*`, `authn.webauthn.*` (incl. the new pair),
`authn.saml.*`, `authn.recovery.*`, `authn.account.*`, `authn.login.*`, `authn.logout.*`,
`authn.session.{step_up,logout,revoke_denied}` — with the three failure rows grouped
under the human label **"Sign-in failed"** (method detail stays in `payload.reason`). The three
⚠️ rows are the only shipped-behavior changes; each is a payload addition, never an action rename
— and because two of them alter rows shipped under `031`/`032eb`, they are surfaced as **Q-B10**
(GRILL #2 C2b-2: §2's constraint requires a recorded §8 decision for any change touching an
approved design).

### 3.3 Log scrub (C5 — the mechanism)

New file `cmd/asmita/log.go` (stdlib only; the production logger is built at exactly one place,
`cmd/asmita/main.go:79`):

```go
// newJSONLogger is the process logger: JSON handler + deny-suffix ReplaceAttr
// guard (034b §3.3). Any attribute key matching the deny set is replaced with
// "[redacted]" before serialization — a last-resort net for secrets passed as
// structured attributes (research F3).
func newJSONLogger(w io.Writer) *slog.Logger {
	return slog.New(slog.NewJSONHandler(w, &slog.HandlerOptions{ReplaceAttr: scrubAttr}))
}

// scrubAttr deny set — exact keys: token, secret, password, passphrase, code,
// authorization, cookie, bearer, jwt; key suffixes: _token, _secret, _password,
// _passphrase, _jwt, _cookie, _authorization, _code. Non-matching attrs pass
// through; group nesting is handled by the handler (ReplaceAttr sees every
// key). "[redacted]" replaces the value — the key stays for debuggability.
// (GRILL #2 C2b-4: bare `jwt` must be an exact key — the `_jwt` suffix alone
// does not match it, and T6 asserts it. C2b-7: the `_code` suffix over-matches
// `error_code`/`country_code` — accepted as a conservative deny; grep
// 2026-11-22 found no `*code`/`jwt` structured attrs logged anywhere today.)
func scrubAttr(groups []string, a slog.Attr) slog.Attr { /* … */ }
```

- **Layer 2 — type-owned redaction (convention, documented in the README):** any authn type that
  holds a secret and is ever passed to a logger implements `slog.LogValuer` returning a redacted
  form (official stdlib pattern). No such type is logged today; the canary (§3.4) is the
  enforcement — if a canary ever leaks, the fix is a `LogValue` method, not a call-site edit.
- **Layer 3 — writer discipline**: audit/event payloads never receive secrets (SH-D3; §3.4
  proves it).
- Message-side regex scrubbing (`Bearer …`, `password=…` in `msg`) is **not** shipped — Q-B4
  option **A** is the chosen scope (option B's message-regex add-on is what's declined; GRILL
  #4 F-R4-3): `msg` strings are compile-time constants today and the canary proves no secret
  reaches them; per-record regex cost is paid on every line for a risk the canary already gates.
  Escalation path recorded: if a canary scenario fails, add the value-patterns then.

### 3.4 The Done-when proof: canary + correlation (C15)

New integration test `cmd/asmita/pii_canary_integration_test.go` (package `main`, real Postgres;
logger built with **the production guard** — `newJSONLogger(&buf)` — so the test exercises the
shipping code path, and `oidcEnvOpts.logOut`-style capture already exists as precedent
(`authn_integration_test.go:300`)).

**Canaries (planted secrets) and scenarios:**

| # | Canary | Scenario | Asserted absent from |
| --- | --- | --- | --- |
| K1 | password `Canary-Pw-…` | **failed** login (F1 path) | log buffer · `audit_log.payload::text` · `authn.outbox.payload::text` (tenant-scoped `LIKE` over all rows) |
| K2 | password `Canary-Pw-…` | **successful** login → consent → token exchange | same three stores |
| K3 | issued **access token** + **refresh token** values (captured from the token-endpoint response body) | same exchange as K2 | same three stores |
| K4 | TOTP **manual key** (base32) | A9a enrol — read the manual-key line from the **`GET /register/mfa`** page response (A9a renders it; the A9b POST is the verify) | same three stores |
| K5 | one **backup code** (from the A10 display-once response) | issue + consume | same three stores |
| K6 | **recovery code** (plaintext exists only in the Mailpit email — read it from the message body via the `mailpitCode` helper, `cmd/asmita/recovery_integration_test.go:65`, same package `main`; `authn.recovery_codes` stores only the keyed-HMAC `code_hash`, so the table **cannot** yield the plaintext — earlier draft defect, caught in grill round 1) | A11 → A12 | same three stores |

Each row = one `t.Run` scenario; one helper `assertNoCanary(t, stores, canaries...)` does the
three scans (buffer string; `SELECT payload::text FROM audit.audit_log WHERE tenant_id=$1`;
`SELECT payload::text FROM authn.outbox WHERE tenant_id=$1`). **Any hit fails the test** — this
is the §10 evidence for *"no token material in logs/audit"* (plus the event half, §3.4 note).

**Correlation assertions (SH-D5 / `016` §7.11):**

- K7 — **two requests, each with its own `X-Request-ID: canary-corr-…`**: one failing login
  (F1) and one succeeding login. Assert the `authn.login.failed` row's `corr_id` equals the
  failing request's id and the `authn.login.succeeded` row's equals the succeeding request's
  (one request cannot produce both rows — earlier draft wording, caught in grill round 1), both
  with `op_id` non-empty (the envelope is populated from context, never `""`).
- K8 — the paired outbox rows share the **same `event_id`** as their audit rows (SH-D2,
  cross-checked here because this slice creates the pairing): `authn.v1.login.succeeded` at the
  funnel **and** `authn.v1.login.failed` at an F1 site (Q-A6=B — both pairings asserted).

### 3.5 ACR unification (C6)

Today `flows/handler.go:20-21` defines `acrPassword = "urn:asmita:acr:pwd"` and
`acrMFA = "urn:asmita:acr:mfa"`, published at `consent.go:135,138` and `register.go:344`, while
WebAuthn (`webauthn/session.go` `AAL1`/`AAL2`) and SAML (`saml/handlers.go:254-257`) publish
`urn:asmita:aal1|aal2`. `032d` R6: *"unify … until M2.7"*. `026d` §3 and the ACR table in
`016` §7 already document the aal pair as the RP-visible vocabulary.

**Edit (rename, Q-B5 option A):**

```go
// flows/handler.go — the two constants become:
const (
	acrAAL1 = "urn:asmita:aal1" // password-only login (1.3.6.1.5.5.7.1.1 not yet reached)
	acrAAL2 = "urn:asmita:aal2" // MFA achieved (passkey or TOTP)
)
```

- Call sites: `consent.go:135` (`acr := acrPassword` — the AAL-1 default) → `acrAAL1`;
  `consent.go:138` (`acr = acrMFA` under `if st.AAL >= 2` at `:137` — the **achieved-AAL**
  branch, 032d D10: computed from the ROW's proof, never the request's asked-for
  `acr_values`; it is **not** an amr-membership test — GRILL #5 R5-8) → `acrAAL2`;
  `register.go:344` (direct-session registration) → `acrAAL1`
  (no MFA yet); the WebAuthn AAL mapping (`webauthn/flows.go:515-533`, feeding the `:419` call)
  already emits the pair — unchanged (GRILL #2 C2b-6); `authn.login.succeeded.payload.acr`
  (§3.1) therefore carries a pair value on the flows/WebAuthn/SAML paths — **the dev-only login
  stub passes `""`** (`loginstub/handler.go:102`, C2b-10), recorded so no test ever asserts the
  stub's `acr`.
- **No other vocabulary exists**: grep for `urn:asmita:acr` must return zero after the edit
  (§4 **T7** proves the new constants; the repo-wide zero grep is a §10 verify line — an
  earlier draft cited a nonexistent "T-ACR-1", GRILL #5 R5-10); `urn:asmita:aal1|aal2` are
  the only `urn:asmita:*` ACR values.
- **Compat**: both flows constants are *internal* — nothing outside `flows` imports them, no
  policy key or DB value stores `acr:pwd` (`032d` R6 verified the ACR never persisted), and the
  only RP-visible consumer is the `id_token.acr` claim (M2.1 clients). Audit payloads do **not**
  carry `acr` today: `session.created`'s payload is `{}` (`session/store.go:708` default, no
  enrichment at `:253-258`) and `step_up`'s is `{action}` (`:415`); `016` §7.11's table covers
  only the token/client rows (GRILL #2 C2b-3). Under **034a Q-A9(a)**, `session.created` would
  gain `acr` *concurrently with this rename*, so no stale `acr:pwd` value is ever written. No
  migration, no config. The change is a rename with zero data impact — the option set (A rename / B keep
  both / C drop flows to WebAuthn's pair only) is in §8 Q-B5; **A is recommended** (one
  vocabulary, `032d` R6 discharged).
- **Docs/tests touched** (full blast radius, grep-verified 2026-11-21). **Zero-grep scope
  pinned (GRILL #8 R8-1):** `urn:asmita:acr` and `acrPassword|acrMFA` must be zero after the
  edit **in `*.go` files + `modules/authn/README.md`** — the two living surfaces. The
  `docs/designs/**` and `docs/research/**` records **keep their as-shipped vocabulary
  deliberately** (dated historical records — scrubbing them would falsify decided history):
  `032d` ×11 (Q4/D10/U27/I6), `033` ×2 (D18/I14), `032ea` ×2 (Q12/C27), the two research
  reports ×7, and this design set's own prose (`034:35`, `034b` §0/§3.5) — an earlier draft's
  "repo-wide zero outside this design + its HTML" was unachievable against that set. Full
  list:
  **compile-breaking identifier refs** — `flows/mfa_test.go:688-689`, `flows/account_stepup_test.go:63`;
  **literal assertions** — `cmd/asmita/mfa_integration_test.go:340` (`acr:mfa` → `aal2`, comment
  at :282), `cmd/asmita/account_mfa_integration_test.go:434` (`acr:pwd` → `aal1`); **seed-SQL
  literals** — `cmd/asmita/session_bootstrap_integration_test.go:119`,
  `webauthn/session_cookie_integration_test.go:38` (`'urn:asmita:acr:pwd'` → `'urn:asmita:aal1'`);
  **docs** — `modules/authn/README.md:166` (the remember-device ACR line), `032d` R6 note
  (unification now done), `033` §A4 ACR mention, `032ea` §A7 if it cites `acr:pwd`. Production
  data needs **no migration**: no prod code compares an ACR value (grep-verified), the only
  prod writer is the three consent/register sites, and `id_token.acr` is freshly written per
  login — pre-rename rows are inert.

### 3.6 `audit_log` index (C9)

`modules/audit/migrations/000003_audit_index.up.sql` + `000003_audit_index.down.sql` —
**paired golang-migrate files** (the runner every module uses, `cmd/asmita/internal/migrate`:
a single `.sql` with `-- +migrate` headers would never be picked up — earlier draft defect,
caught in grill round 1). Idempotent, additive, no data rewrite:

```sql
-- 000003_audit_index.up.sql
CREATE INDEX IF NOT EXISTS ix_audit_log_tenant_occurred
    ON audit.audit_log (tenant_id, occurred_at DESC);
CREATE INDEX IF NOT EXISTS ix_audit_log_tenant_corr
    ON audit.audit_log (tenant_id, corr_id)
    WHERE corr_id IS NOT NULL AND corr_id <> '';
```

```sql
-- 000003_audit_index.down.sql
DROP INDEX IF EXISTS audit.ix_audit_log_tenant_occurred;
DROP INDEX IF EXISTS audit.ix_audit_log_tenant_corr;
```

- Rationale: `025` §3's primary query is `tenant_id = $1 AND occurred_at BETWEEN … ORDER BY
  occurred_at DESC` (the M5.1 viewer); today only the PK `(id)` exists → per-tenant seq scan.
  The composite order matches the filter+sort exactly; the partial corr index serves the
  incident-response "all events for one request" lookup without indexing empty strings
  (envelope `corr_id` is `''` when unset — `016` §7.11).
- **RLS/GRANT for `audit_log`** is *not* changed here (Q-B6): enabling RLS without a reader
  grant would break the existing viewer path and the M5.1 reader task owns the read seam
  (STRUCTURE rule 4 is already satisfied for authn writes — `audit_log` is append-only by
  INSERT-only grants). Recommended deferral with an explicit note in the M5.1 row.

### 3.7 Evidence discharges (C10, C11, C14 — nothing to build)

| Commitment | Status | Evidence |
| --- | --- | --- |
| C10 — "authn owns delivery (M2.7)" (B4 identifier-change email) | **already built (S4b)** | `modules/authn/internal/notify/notify.go:29` (`Notifier` seam) + `log.go:29` (`Fingerprint` — the recipient-fingerprint capability; **no `RecipientFP` symbol and no `notifier.go` file exist**, GRILL #2 C2b-5), `recovery/service.go:460` auditOnly — UX handoff wording "delivery → M2.7" is stale; §5 updates the UX refs |
| C11 — "invite email once M2.7" (`024` Q4:515, `024a`:229,421) | **discharged — nothing to build in M2.7** | the `Notifier`/`Fingerprint` delivery seam exists (S4b, row above); the invite *flow* is M5.1's onboarding-picker surface per `024a` itself — M2.7 owns only the delivery substrate, which is already built. (Context for F7: the `flows.Recovery` seam at `interfaces.go:156` exists and gains `RecordRateLimited` in §3.1 — not a commitment row.) |
| C14 — `SessionCreated` AAL/AMR/ACR fields | **already built (M2.3)** | `session.Session` `AAL`/`AMR`/`ACR` + `authn.session.created` payload (`026b`/`026c`); consumed by §3.1's `authn.login.succeeded` payload |

## 4. Test plan (enumerated — every assertion)

**Unit (new `modules/authn/internal/opstorage/loginfailure_test.go` + `flows` + `saml`):**

- **T1** `FailSignInAttempt` writes exactly one `authn.login.failed` row with
  `{reason:"invalid_credentials", attempts, identifier_fp}` (the test passes a fingerprint —
  Q-B9=A; a second call with `""` **omits** `identifier_fp` — both asserted) and bumps
  `attempts` in **one** tx (audit
  row count before/after = +1; `attempts` = n+1) — failure of the audit **or outbox** insert
  rolls the attempt patch back (fault-inject either statement).
- **T2** `RecordLoginFailure` mutates no attempt columns: `attempts` and `last_error_code` unchanged
  after the call; row payload `{reason:"rate_limited", identifier_fp}` (Q-B9=A; `""` ⇒ key
  omitted — asserted) **+ the paired `authn.v1.login.failed`
  outbox row, same `event_id`** (Q-A6=B); own tx (a panic between the writes and
  commit leaves neither row).
- **T3** `Recovery.RecordRateLimited` → `authn.recovery.rate_limited` with
  `{recipient_fp, outcome:"failure"}` (SH-D4 override asserted literally).
- **T4** `RecordAuthenticationFailed` (webauthn) → one `authn.webauthn.authentication_failed`
  row, `Source:"authn.webauthn"`, entity = ceremony id, actor = subject (or `"system"` when
  the subject is unknown — the pre-session `loginFinish` case).
- **T5** taxonomy compliance table (§3.2) as a **data test**: a table of every action →
  expected outcome, executed against the real writer helpers where constructible (the ⚠️ rows
  assert `payload.outcome` is present and wins over the S1 derivation — the two shipped-row
  asserts assume **Q-B10(a)**; the new `rate_limited` row always carries it).
- **T6** `scrubAttr`: exact-key + suffix matches redacted (`token`/`access_token`/
  `refresh_token`/`password`/`authorization`/`code`/`cookie`/`bearer`/`jwt`/`secret`/
  `passphrase`); non-matches pass (`attempt`, `client_id`, `reason`, `attempts`); group
  nesting handled (attr under `attrs.token` still redacted).
- **T7** ACR rename: the two `flows` constants are exactly `urn:asmita:aal1` /
  `urn:asmita:aal2` (table assert on the const values). The consent branch itself is
  **pre-existing behaviour this design does not touch** — it reads only `st.AAL >= 2`
  (`consent.go:137`), never `amr` (an earlier draft modelled T7 on amr sets — GRILL #5
  R5-8) — and is covered end-to-end by **I6** (password → `aal1`; TOTP/passkey/SAML →
  `aal2`).
- **T8** `scrubAttr` is wired into the production constructor (compile-time: `newJSONLogger`
  used by `main.go`; a test calls `newJSONLogger(&buf)` and asserts a planted
  `slog.String("access_token","x")` line contains `"[redacted]"`).

**Integration (`cmd/asmita/`):**

- **I1** K1–K6 canaries: each scenario green (§3.4 table) — `assertNoCanary` over log buffer +
  `audit.audit_log` + `authn.outbox` for the tenant; a **negative control** (one test that
  deliberately logs a canary with the *unguarded* handler) proves the assertion can fail.
- **I2** K7 correlation: `X-Request-ID` reaches `corr_id` on both new login rows; `op_id`
  non-empty.
- **I3** K8 pairing: `authn.v1.login.succeeded` **and** `authn.v1.login.failed` outbox rows
  `event_id` == their audit rows' `event_id` (SH-D2; the failure half covers F1 — Q-A6=B),
  payload metadata-only (no `subject`/PII beyond id — `025` §4b).
- **I4** F1–F7 failure sites end-to-end on a real binary: wrong password → `authn.login.failed`
  (`invalid_credentials`) **and** `attempts` bumped; wrong TOTP → `invalid_code`; 11th
  login attempt → `rate_limited` (limiter 429 **and** a row — the F3 change); WebAuthn wrong
  origin/`verification_failed` → `authn.webauthn.authentication_failed`; SAML limiter →
  `authn.saml.login_failed`; recovery limiter → `authn.recovery.rate_limited`; F8 default
  branch → **no** row (assert absence).
- **I5** success funnel: a full login (password + consent) writes exactly **one**
  `authn.login.succeeded` row per session creation — the stub, WebAuthn and SAML logins each
  produce it once (three paths, one hook); registration direct-session produces **none**
  (§3.1 note).
- **I6** ACR end-to-end: `id_token.acr` ∈ {`urn:asmita:aal1`,`urn:asmita:aal2`} for password,
  TOTP, passkey and SAML logins (four paths); `authn.session.created.acr` same pair — **the
  second half assumes 034a Q-A9(a)** (the created payload gains `acr` in that edit);
  Q-A9 was **decided (a) 2026-11-24**, so the half stands (GRILL #2 C2b-3).
- **I7** migration `000003_audit_index` up → down → up replay — a **new** audit-schema replay
  test mirroring `cmd/asmita/internal/migrate/authn_migration_integration_test.go` (no
  audit-schema replay harness exists today — earlier draft claimed one; caught in grill round 1)
  + both indexes present after up (`pg_indexes` assertion) + dirty-state recovery pattern reused.
- **I8** `make check` + `make test-integration` + `make docs-links` green (§10).

## 5. Same-change docs

`025` §4/§4b label+outcome amendment (the §3.2 table as an appendix row set) · `016` §7.11
(`acr` vocabulary note) · `032d` R6 (discharged) · `033` ACR mention · `032ea` (if it cites
`acr:pwd`) · authn README (login actions + scrub convention + LogValuer rule) · audit README
(index + RLS disposition) · `023` §E1-E3 note (SH-D1 supersedes `iam.v1.session.*` draft —
umbrella Q-A1) · UX handoff wording "delivery → M2.7" → "built in S4b" (C10 discharge) ·
STRUCTURE §5 (no new dep) · HTML companions (`034`, `034a`, `034b`, `025`, `016`).

## 6. Rollback

Revert the commit; the two shipped ⚠️ payload additions (Q-B10) and the four new actions
(`authn.login.succeeded`, `authn.login.failed`, `authn.webauthn.authentication_failed`,
`authn.recovery.rate_limited` — Q-B3=A) are additive (old rows unaffected); ACR rename reverts
to `acr:pwd|mfa` (internal constants — under Q-A9(a) already-written audit payloads keep the
`aal1|aal2` values, which nothing compares, so they stay inert); `000003_audit_index`
down-migration drops both indexes (data untouched); canary test removed with the commit. No
schema down-side effects, no config.

## 7. Dependencies & sequencing

- **Blocks on `034a`**: §3.1 — the funnel hook (`recordMutation` + `SubjectLoginSucceeded`)
  **and the F1–F4 failure pairing** (`recordMutation` + `SubjectLoginFailed`, Q-A6=B) — plus
  **§3.4's K8** (asserts the paired `authn.v1.login.succeeded` **and** `authn.v1.login.failed`
  outbox rows — the Done-when proof cannot pass without the substrate) and test **I6**'s
  `session.created.acr` half (assumes Q-A9(a)'s E1 enrichment). F5–F7, §3.2, §3.3, §3.5–§3.7
  are independent of `034a` and can be built in parallel if the user prefers (recommended
  order: `034a` → `034b`, as the umbrella states).
- No new Go deps; no migration other than `000003_audit_index`; no env/config keys.

## 8. Open questions (presented to the user, one at a time)

| # | Question | Recommended | Evidence |
| --- | --- | --- | --- |
| **Q-B1** | Success hook placement: inside `SetAuthRequestAuthorized` (A) vs each of the 4 call sites (B) vs flows-finalize only (C) | **A** — one funnel, all four login paths covered, reauth/stepup excluded by construction. **Answered: A — 2026-11-24 (user).** | `authrequest.go:287` callers verified (consent.go:140, webauthn/flows.go:419, saml/handlers.go:379, loginstub:102); reauth/stepup/registration verified NOT to call it |
| **Q-B2** | Failure family shape: flows `authn.login.failed{reason}` + WebAuthn twin `authn.webauthn.authentication_failed` + SAML keeps `authn.saml.login_failed` (C) vs unify all three under `authn.login.failed` (B) vs only flows (A) | **C** — federated/self-service paths keep their shipped actions (method-twin rule, `031`/`026c` tested), flows get the designed family; no shipped action renamed. **Answered: C — 2026-11-24 (user).** | `031` ActionLoginFailed, `026c` audit taxonomy tests; umbrella SH-D4 |
| **Q-B3** | F7 recovery limiter: build `RecordRateLimited` seam (A) vs leave unaudited (B) | **A** — ASVS V16.3.1 covers throttled attempts; seam is 1 method reusing `auditOnly`. **Answered: A — 2026-11-24 (user).** | `interfaces.go:156`, `recovery/service.go:460` |
| **Q-B4** | Scrub scope: deny-suffix `ReplaceAttr` only (A) vs A + message-regex scrub (B) | **A** — canary proves no secret reaches `msg` today; regex cost on every line for a gated risk. **Answered: A — 2026-11-24 (user).** | research F3; `main.go:79` single build site |
| **Q-B5** | ACR: rename flows constants to `urn:asmita:aal1\|aal2` (A) vs keep both vocabularies (B) vs drop to WebAuthn pair only (C) | **A** — `032d` R6's stated end-state; internal constants, zero persisted data. **Answered: A — 2026-11-24 (user).** | `handler.go:20-21`, `016` §7, `026d` §3 |
| **Q-B6** | `audit_log` RLS + `GRANT SELECT`: build now (A) vs defer to M5.1 reader task (B) | **B** — no reader exists; enabling RLS without a grant breaks nothing today but ships an untested policy; M5.1 owns the read seam. **Answered: B — 2026-11-24 (user).** | `012 §8 Q17` standing item; STRUCTURE rule 4 satisfied for writes |
| **Q-B7** | Label amendment: ship the §3.2 table as `025` §4b appendix rows (A) vs leave `025` as-is (B) | **A** — `025` §4 is the binding taxonomy doc; the amendment is the deliverable C8 names. **Answered: A — 2026-11-24 (user).** | `025` §4/§4b; umbrella C8 |
| **Q-B8** | Clone-warning outcome: keep Success + `payload.reason` (A) vs force Denied (B) | **A** — the auth *succeeded*; the warning is a security note, `025` has three states only. **Answered: A — 2026-11-24 (user).** | `025` §2 outcome states; `026c` clone-warning tests |
| **Q-B9** | Failed-login identifier: add a pseudonymous **`identifier_fp`** (12-hex `notify.Fingerprint` of the submitted identifier) to the `authn.login.failed` payload + one `025` §4b allowlist row (A) vs keep the entity-only join via `auth_request_id` (B) vs raw identifier in payload (C) | **A** — the entity join dies with `authn.auth_requests` (purged on its own TTL) while `audit_log` outlives it, so (B) leaves credential-stuffing runs unattributable after the purge; a fingerprint is *not* an identifier value (SH-D3 wording intact) and the precedent already ships: `authn.recovery.requested`/`code_issued` carry `recipient_fp` the same way (`recovery/service.go:159`). (C) rejected outright — raw identifier in audit violates SH-D3. Scope if chosen: the flows family only (`authn.login.failed` at F1/F2/F3 — WebAuthn/SAML twins unchanged), computed by the caller (`notify.Fingerprint(st.Identifier)`) so `opstorage` sees only the fingerprint. **Answered: (A) — 2026-11-24 (user).** *Resulting change:* the seam signatures below carry the trailing `identifierFP string` param (the conditional Q-B9(a) delta is now the definitive signature) and the F1/F2/F3 call sites pass it; `""` ⇒ key omitted. | ASVS V16.3.1 (failed attempts attributable); `notify/log.go:29` Fingerprint; `025` §4b render allowlist; umbrella SH-D3 |
| **Q-B10** | The two ⚠️ shipped-payload changes touch rows shipped under `031` (`relay_state_replayed`, payload `{idp_entity_id}` today) and `032eb` (`recovery.requested`, payload `{recipient_fp}` today) — §2's constraint requires a recorded §8 decision for any change to an approved design's behavior (GRILL #2 C2b-2). | **(a) apply both** `payload.outcome` additions (Denied / Failure — truthful under `025` §4's derivation rule) · (b) only `recovery.requested` · (c) neither (labels-only; S1 keeps deriving Success for both) · ~~(a)~~ **Answered: (a) — 2026-11-24 (user)** — a blocked replay and a miss-path lookup are not successes; both are additive payload keys (no rename, no schema, old rows unaffected), and (c) leaves the viewer rendering two rows the taxonomy table itself flags ⚠️ as Success. *Resulting change:* both `payload.outcome` additions are now committed build scope (§3.2 rows + the `031`/`032eb` same-change notes in §5). | `saml/handlers.go:286-288`, `recovery/service.go:134-136`, `025` §4/§4b, `031`, `032eb` |

## 9. Grill record

- **Self-grill round 1** (`design-grill` 1–17 + §2b failure probes) — **run 2026-11-21 against
  the DRAFT; verdict REWORK → all findings applied in this round; re-read of every changed
  section clean.** Findings (file:line evidence verified against the repo):

  | # | Sev | Finding → fix |
  | --- | --- | --- |
  | B1 | major | F5 seam `RecordAuthenticationFailed(ctx, t, subject, reason)` had **no ceremony-id param** while the Edit cell claimed "entity = ceremony id" → signature gains `id string`; the divergence from `RecordRegistrationFailed` (`store.go:221`, entity = subject) is now documented — registration always knows its subject, a discoverable-login failure may not, and `cer.ID` is the stable join (both sites have it in scope) |
  | B2 | major | K6 canary was "read from `authn.recovery_codes`" — impossible: the table stores only the keyed-HMAC `code_hash` → plaintext comes from the Mailpit message via `mailpitCode` (`cmd/asmita/recovery_integration_test.go:65`, same package) |
  | B3 | major | §3.6 migration `000003_audit_index.sql` with `-- +migrate Up/Down` headers is **sql-migrate style; the repo runs golang-migrate paired files** (`cmd/asmita/internal/migrate`) — that file would never execute → split into `000003_audit_index.{up,down}.sql`, headers dropped |
  | B4 | major | I7 claimed an "existing audit-migration replay harness" — none exists (only directory + authn replay tests) → new audit-schema replay test specified, mirroring `authn_migration_integration_test.go` |
  | B5 | med | F1/F3/F8 line ranges wrong → corrected to verified `signin.go:293-306` / `217-222` / `307-311` + `mfa.go:146-160` / `161-164` |
  | B6 | med | F1/F2 error handling + F3 audit-failure posture unpinned → pinned: mirror the `UpdateSignIn` call each replaces (`ErrAuthRequestNotFound` ⇒ same callback redirect, else log + terminal 500); F3's 429 stands regardless of audit failure (a throttle must not become a 500) |
  | B7 | med | F4 param semantics self-contradictory ("all three pass `st.ID`" vs "A4 site only") → pinned: A4 (`mfa.go:103`) passes `st.ID`; A9b (`:242`)/A10 (`:324`) pass `""`; helper records only when non-empty |
  | B8 | med | F6 entity unpinned → `""`, precedent `relay_state_replayed` (limiter fires before the AuthnRequest resolves) |
  | B9 | med | F7 seam took a pre-computed `recipientFP`, pushing fingerprinting into `flows` → seam takes the **raw email** (matches `Request(ctx, t, email, …)` on the same interface), `recovery` fingerprints via `notify.Fingerprint` — PII stays in the package that owns it |
  | B10 | med | Phantom action `authn.session.reuse_eraser` in the §3.2 taxonomy row + the label-amendment list — it is a **tenantconfig policy key** only (`token/policy.go:45`, `session/store.go:30`); the eraser's real action is `authn.token.reuse_detected` → removed ×2 with a note |
  | B11 | med | ACR-rename blast radius incomplete: missed compile-breaking `flows/mfa_test.go:688-689`, `flows/account_stepup_test.go:63`, literal assertions `cmd/asmita/mfa_integration_test.go:340` + `account_mfa_integration_test.go:434`, seed SQL `session_bootstrap_integration_test.go:119`, and `README.md:166` → §3.5 now carries the full grep-verified list + the no-prod-comparison/no-migration rationale |
  | B12 | med | K4 canary read the manual key from the "A9b enrolment response" — the key renders on the **A9a GET** page (`/register/mfa`); A9b is the verify POST → fixed |
  | B13 | med | K7 asked one request to produce **both** `login.succeeded` and `login.failed` rows → two requests, distinct `X-Request-ID`s, each asserted against its own row |
  | B14 | med | §3.7 C11 row described the `flows.Recovery` seam — umbrella C11 is the **invite-email** discharge (`024` Q4:515, `024a`:229,421) → row rewritten; Recovery seam demoted to context for F7 |
  | B15 | low | F3 cited `recordCreateFailed` at `authrequest.go:365` → function is at **:359** |
  | B16 | new Q | The F1/F3 forensics gap surfaced a real design decision — the `auth_request_id` entity dies with `authn.auth_requests` while `audit_log` outlives it → **Q-B9** added (`identifier_fp` vs entity-only vs raw; raw rejected on SH-D3) |
  | B17 | low | §11 manifest updated for B3/B4/B11 (paired migration, new replay test, ACR test files, README:166) |

- **Independent critic round 2** (`design-critic`, in-session — sub-agents unavailable,
  precedent `033` §12) — **run 2026-11-22 as a cold read of the whole doc after the round-1
  fixes; verdict REWORK → all eleven findings applied in this round.** Evidence verified
  in-repo:

  | # | Sev | Finding → fix |
  | --- | --- | --- |
  | C2b-1 | med | The nil-seam posture ("nil ⇒ deny-closed terminal error") contradicted F3's "the 429 stands regardless" at the same site → reconciliation added: a nil `SignIn` is *unreachable* at F3/F4 (the caller resolves `st` via `SignIn.SignInState` `signin.go:158` before `verifyStep` `:213` runs the limiter), and F3's rule governs **audit write** failures only |
  | C2b-2 | med | The two ⚠️ shipped-payload changes (`031`'s `relay_state_replayed`, `032eb`'s `recovery.requested` gaining `outcome`) alter approved-design behavior with **no §8 record**, while §2's constraint demands one → **Q-B10** added (recommend (a) apply both) + §3.2 note |
  | C2b-3 | med | §3.5's compat claim listed `session.created`/`step_up` audit payloads as `acr` consumers (`016` §7.11 cite) — both are false: `created`'s payload is `{}` (`store.go:708`, no enrichment) and `step_up`'s is `{action}` (`:415`), and §7.11's table covers only token/client rows → consumer list corrected with the Q-A9(a) interaction; **I6**'s `session.created.acr` half now marked as assuming Q-A9(a) |
  | C2b-4 | med | Scrub deny set lacked the exact key `jwt` while **T6 asserts `jwt` is redacted** — the `_jwt` suffix does not match the bare key, so T6 would fail → `jwt` added to the exact keys |
  | C2b-5 | low-med | §3.7's C10 row cited `notify/notifier.go` + a `RecipientFP` symbol — **neither exists** (`notify.go:29` holds `Notifier`, `log.go:29` holds `Fingerprint`), and the row label didn't match umbrella C10's ("authn owns delivery") → both rows corrected; C11's `RecipientFP` → `Fingerprint` |
  | C2b-6 | low | §3.5's WebAuthn mapping cite "`flows.go` ~419" pointed at the `SetAuthRequestAuthorized` call — the ACR mapping is `webauthn/flows.go:515-533` (constants `:34-35`) → cite fixed |
  | C2b-7 | low | The `_code` suffix over-matches `error_code`/`country_code` → acceptance note added (conservative deny; grep 2026-11-22 found no `*code`/`jwt` structured attrs logged anywhere today) |
  | C2b-8 | low | §11 manifest listed `saml/store.go (login_failed payload outcome)` — `login_failed` derives Failed correctly (no outcome needed) and all SAML audits go through `h.audit` (`handlers.go:468`), not `store.go` → manifest now attributes F6 + the `relay_state_replayed` outcome (`:286`) to `handlers.go` and drops the `store.go` entry |
  | C2b-9 | low | F6's edit cell said "via the saml store helper" — the helper is `h.audit` (`handlers.go:468`) → cite fixed |
  | C2b-10 | low | §3.5 said `login.succeeded.payload.acr` "always carries a pair value" — the dev-only login stub passes `""` (`loginstub/handler.go:102`) → carve-out recorded so no test asserts the stub's `acr` |
  | C2b-11 | low | §6 rollback counted "three ⚠️ payload additions and the two new actions" — actually **two** shipped additions (Q-B10) and **four** new actions → fixed, plus the Q-A9(a) persisted-payload nuance on rename revert |

  **Verified clean this round (no finding):** the four `SetAuthRequestAuthorized` callers are
  exact (`consent.go:140`, `webauthn/flows.go:419`, `saml/handlers.go:379`,
  `loginstub/handler.go:102`); `recovery.requested`'s miss-path cite is exact
  (`service.go:134`, payload `{recipient_fp}` today ⇒ the ⚠️ addition is accurate) and Q-B9's
  `service.go:159` `code_issued`/`recipient_fp` precedent is exact; F3's line range matches
  (`verifyStep` at `:213`, limiter `:217-222`).

- **Independent critic rounds 3–4** (round 3 = implementation-readiness lens; round 4 =
  cross-doc consistency lens) — **run 2026-11-22/23; verdict APPROVED WITH CHANGES → all
  findings applied.**

  | Round | # | Sev | Finding → fix |
  | --- | --- | --- | --- |
  | 3 | R3-4 | med | The §3.1 seam signatures were pinned for **Q-B9(b)** only — under Q-B9(a) the implementer would improvise the fingerprint plumbing → Q-B9(a) delta pinned in the signature block: both `SignInStore` methods gain a trailing `identifierFP string`, flows callers compute `notify.Fingerprint(st.Identifier)` (opstorage never sees the raw identifier), `""` ⇒ key omitted, F1/F3/F4 call sites gain the same arg |
  | 4 | F-R4-3 | med | §3.3 credited the no-regex decision to "Q-B4 option B" — option B is *A + message-regex*, i.e. the opposite of what shipped → cite corrected to option **A** (the B add-on is what's declined) |
  | 4 | F-R4-1 | low | (cross-doc, umbrella-owned — recorded in umbrella §9.3) this doc's "Covers" line gained **C13 (login-row half)** |
  | 4 | — | — | otherwise clean: every body option-letter cite matches its §8 row (Q-B1/B2/B3/B5/B6/B7/B9/B10), no stale `pending` markers |

- **Independent critic round 5** (cold full re-read + in-repo verification of every
  load-bearing cite) — **run 2026-11-23; verdict APPROVED WITH CHANGES → all findings applied.**

  | Round | # | Sev | Finding → fix |
  | --- | --- | --- | --- |
  | 5 | R5-8 | med | §3.5 described `consent.go:138` as "(amr contains `otp` or `mfa`)" and T7 table-tested "consent.go's amr branches" — the real branch is `if st.AAL >= 2` (`consent.go:137`; `acr := acrPassword` at `:135` is the AAL-1 default), computed from the ROW's achieved proof (032d D10), never amr → call-site description corrected; T7 re-modelled (assert the two const values; the branch reads only `st.AAL`, covered end-to-end by I6) |
  | 5 | R5-9 | med | `FailSignInAttempt`/`RecordLoginFailure` said "actor = subject-if-known else `system`" but never said **where the subject comes from** — an implementer could improvise (param vs query) → pinned in-tx: `updateSignInTx` gains `RETURNING COALESCE(subject,'')` (`UpdateSignIn` ignores it), `RecordLoginFailure` runs a `SELECT` on its own tx; `subject` lands only via `SetSignInProof`'s UPDATE (`opstorage/signin.go:202`, first called on password success at `flows/signin.go:283`) ⇒ F1/F3 (pre-proof) = `system`, F2 (post-password-proof) = subject |
  | 5 | R5-10 | low | §3.5 cited "test **T-ACR-1** below" — no such id exists in §4 → corrected to §4 **T7** + the §10 `urn:asmita:acr` = 0 grep line |
  | 5 | — | — | otherwise clean (every cite re-verified): F2 `mfa.go:146-160`/`151-158`/`161-164` + `attempts := st.Attempts+1` ✓ · F5 `webauthn/flows.go:389-391`/`408-410` both contain the `httperr.Write` (`:390`/`:410`), `h.deps.Store` ✓ · F6 `saml/handlers.go:231` + `ActionLoginFailed` `:33` + `h.audit` ✓ · F7 `interfaces.go:156` + `recovery/service.go:460` `auditOnly` ✓ · `mfaLimiterAllow` `:103/:242/:324` ✓ · `recover.go:127` ✓ · audit migration `000003` = next pair after `000001/000002` ✓ · taxonomy actions `auth_failed`/`revoke_denied`/`identifier_added` all exist ✓ · `register.go:344` inside `SessionCreate.Start`, `register.go` never calls `SetAuthRequestAuthorized` ✓ |

- **Independent critic round 6** (fresh pass after the round-5 fixes; lens: seam plumbing
  completeness + test-assertion names re-verified against the migrations) — **run
  2026-11-23/24; verdict APPROVED WITH CHANGES → both findings applied.**

  | Round | # | Sev | Finding → fix |
  | --- | --- | --- | --- |
  | 6 | R6-2 | low-med | F4 pinned "`mfaLimiterAllow` gains an `authRequestID string` param", but the `RecordLoginFailure` call inside needs `tenancy.Tenant` while the helper only holds `tenantID string` — where the tenant comes from was unpinned (param widening vs re-derivation), and under Q-B9(a) the `identifierFP` forward through the helper was also unstated → pinned in the F4 cell: re-derive via `issuer.TenantFromContext(r.Context())` (`r` is already its param; `issuer` already imported at `mfa.go:102`) so the signature gains exactly the one param; under (a) the helper additionally gains the trailing `identifierFP string` (`st` loaded at `mfa.go:95`, before the limiter at `:103`) |
  | 6 | R6-3 | med | T1/T2/I4 asserted column names that **do not exist**: `sign_in_attempts` and `last_error` — the real columns (migration `000009`) are `attempts` (`:13`) and `last_error_code` (`:15`), so the tests as written could never pass → ×4 corrected (T1 ×2, T2, I4) |
  | 6 | — | — | otherwise clean: the §3.1 success hook is implementable as written — `clientID` declared `authrequest.go:311` and selected `:312-314`, `sess` at `:322`, UPDATE `:339-350`, `Commit` `:351` ⇒ both in scope at the hook point ✓ · the `recordMutation` call shape matches `034a` §3.3's 8-arg signature ✓ · F1/F3/F5/F6/F7 call shapes match the pinned seams ✓ |

- **Independent critic round 7** (transaction-boundary/error-path audit) — **run 2026-11-24;
  verdict APPROVED WITH CHANGES → the one finding applied.**

  | Round | # | Sev | Finding → fix |
  | --- | --- | --- | --- |
  | 7 | R7-1 | low-med | The audit-write **error posture** existed only inside F3's cell ("logged, never promoted") — F4/F5/F7 each force an error decision (errcheck in `make check`) with no rule: F5's "mirrors `RecordRegistrationFailed`" covered the store method, not the call site (its precedent `webauthn/flows.go:177-179` logs via `ErrorContext` then writes the response anyway), and F4/F7 had nothing — an implementer could return the error and turn a 429/401 into a 500 → general rule added after the failure-sites table: at F4/F5/F7 an audit-write failure is logged (`h.deps.Log.ErrorContext`, in scope at all three sites — `recover.go:121` uses it today) and **never promoted** — the response stands; F1/F2 keep their own pinned `UpdateSignIn` mirroring (a verification-path fault *is* a 500 there); F6's posture is carried by `h.audit` (no return value, `handlers.go:468`) |
  | 7 | — | — | otherwise clean: success-hook error → `return session.Session{}, err` (tx fails, deny-closed) ✓ · F1/F2 pinned by B6 ✓ · `recordAudit` fills `corr_id`/`op_id` from context (`opstorage/storage.go:142-143`) so the new rows satisfy SH-D5/K7 without extra wiring ✓ · `json.Marshal` of a fixed map cannot fail (blank err acceptable, `check-blank` off by default) ✓ |

- **Independent critic round 8** (security/PII adversarial lens + DDL practicality) — **run
  2026-11-24; verdict APPROVED WITH CHANGES → the one finding applied.**

  | Round | # | Sev | Finding → fix |
  | --- | --- | --- | --- |
  | 8 | R8-1 | med | §3.5 claimed "`urn:asmita:acr` … **repo-wide** must be zero after the edit, outside this design + its HTML" while its own docs-touched list only *adds notes* to `032d`/`033`/`032ea` — the string in fact lives in `032d` ×11 (Q4/D10/U27/I6), `033` ×2 (D18/I14), `032ea` ×2 (Q12/C27), both research reports ×7, **and the umbrella `034:35` itself** — a repo-wide zero is unachievable without falsifying dated records, so the §10 verify line "`urn:asmita:acr` = 0" would fail at close → **grep scope pinned in both places**: zero in `*.go` + `modules/authn/README.md` (the living surfaces; all 14 `.go` hits are in the blast list), `docs/designs/**` + `docs/research/**` excluded as dated records |
  | 8 | — | — | otherwise clean: scrub deny-set covers T6's redacted list exactly and `ReplaceAttr` sees **leaf** keys (`groups []string` carries nesting, so the `attrs.token` group case matches exact key `token`) ✓ · "logger built at exactly one place" verified — `main.go:79` is the only production `NewJSONHandler` (the other five are tests) ✓ · index SQL schema-qualified consistently (`CREATE … ON audit.audit_log` ⇒ `audit.ix_*`, matching the `DROP`) ✓ · partial corr index rationale matches `corr_id = ''`-when-unset (`016` §7.11) ✓ |

- **Independent critic round 9** (test-plan ↔ claim completeness + a cold check of the
  §3.5 blast list against a fresh repo-wide grep) — **run 2026-11-24; verdict APPROVED —
  clean, no findings.**

  | Round | # | Sev | Finding → fix |
  | --- | --- | --- | --- |
  | 9 | — | — | clean: R8-1's pinned scope now matches reality — a fresh grep finds all 14 `.go` hits inside the blast list (compile refs `mfa_test.go:688-689`, `account_stepup_test.go:63`; assertions `mfa_integration_test.go:282,340`, `account_mfa_integration_test.go:434`; seeds `session_bootstrap_integration_test.go:119`, `session_cookie_integration_test.go:38`; writers `consent.go:135,138`, `register.go:344`, defs `handler.go:17,20,21`) and every excluded doc hit (`032d` ×11, `033` ×2, `032ea` ×2, research ×7, umbrella `034:35`) is a dated record ✓ · §10's grep line and §3.5's scope paragraph are byte-consistent after R8-1 ✓ · every §3 pin has a test that would catch a violation (T1–T8 ↔ F1–F7, I1 ↔ K-canaries, I4 ↔ end-to-end F1–F7, I7 ↔ index migration, K7/K8 ↔ SH-D5/SH-D2) ✓ · §10's "F1–F7/I1–I8 results" reads as site-results + test-ids (I4 covers F1–F7 explicitly) — loose wording, not a gate defect |

- **Independent critic round 10** (§8 question-readiness + manifest ↔ body completeness) —
  **run 2026-11-24; verdict APPROVED — clean, no findings.**

  | Round | # | Sev | Finding → fix |
  | --- | --- | --- | --- |
  | 10 | — | — | clean: **Q-B1…Q-B10 all carry explicit options + recommendation + evidence** (Q-B1 A/B/C · Q-B2 C/B/A · Q-B3 A/B · Q-B4 A/B · Q-B5 A/B/C · Q-B6 A/B · Q-B7 A/B · Q-B8 A/B · Q-B9 A/B/C with (C) rejected on SH-D3 · Q-B10 (a)/(b)/(c)) ✓ · no two questions overlap ✓ · §11 Created/Modified/Untouched lists account for every file the body touches (`log.go`, `main.go` swap, the F1–F7 sites, the ACR blast radius, `000003` pair, I7 harness) and the **Untouched (explicit)** list pre-empts the tempting wrong turns (`audit_log` RLS per Q-B6, `025` UI, `go.mod`, shipped action names) ✓ |

- **Independent critic round 11** (quantitative/figure verification + build-order dependency
  audit + §5 same-change docs) — **run 2026-11-24; verdict APPROVED WITH CHANGES → the one
  finding applied.**

  | Round | # | Sev | Finding → fix |
  | --- | --- | --- | --- |
  | 11 | R11-2 | low-med | §7 claimed "**Blocks on `034a` for the funnel hook only** (§3.1 …); F1–F7, **§3.2–§3.7** are independent" — but **§3.4's K8** asserts the paired `authn.v1.login.succeeded` outbox row (the Done-when proof itself cannot pass without `034a`'s substrate) and test **I6**'s `session.created.acr` half assumes Q-A9(a)'s E1 enrichment (§9 R5-8/C2b-3 both say so) → enumeration narrowed to the true set (§3.1 hook + K8 + I6's half block; F1–F7, §3.2, §3.3, §3.5–§3.7 independent) — *superseded in part by the later Q-A6=B decision: F1–F4 now block on `034a` too (see §7)* |
  | 11 | — | — | otherwise clean: recommended order (`034a` → `034b`) was already stated correctly, so no plan could be misled · §5 same-change docs all name real targets (`025` §4b, `016` §7.11, `032d` R6, `033` ACR, READMEs, STRUCTURE §5, HTML siblings) ✓ · §6 rollback consistent with the additive-payload + `DROP INDEX IF EXISTS` posture ✓ · §7's "no migration other than `000003_audit_index`" matches §11 ✓ |

- **Independent critic rounds 12–13** (round 12 = numbering/link/status/table hygiene;
  round 13 = cold linear read of §0–§2 + §3.1 + cross-doc spot-checks) — **run 2026-11-24;
  verdicts APPROVED — both clean, no findings (gate rounds).**

  | Round | # | Sev | Finding → fix |
  | --- | --- | --- | --- |
  | 12 | — | — | clean: §0–§11 contiguous (§3.1–§3.7 all present), Status `DRAFT`, `make docs-links` green (485 links, exit 0) · finding-count cross-ref (B1–B17) exact · table sweep: 0 issues |
  | 13 | — | — | clean: §0 why-preamble complete (problem → value → criticality) · Covers = 11 commitments, both split halves matching the umbrella ✓ · `signin.go:215-216` quote exact ("nothing is written, so no state") ✓ · §1's "non-goal in §3.1" ↔ F4's "non-goal above" cross-reference resolves both ways ✓ · all F1–F8 line cites match round-5 verification; R5-9/R6-2/R7-1 fixes present ✓ · success-hook call shape matches `034a` §3.3 (8 args, `return session.Session{}, err`) ✓ · the header's "(§7)" pointer correctly defers the dependency enumeration to the R11-2-corrected §7 ✓ |

## 10. Verify record

**Date: 2026-12-01** (build close; sub-agents unavailable — the independent implementation
critic ran **in-session** over the full diff, precedent `033` §12).

| Command | Result |
| --- | --- |
| `make check` | **exit 0** — build + vet + boundary + gofmt + lint (0 issues, every module) + unit tests, **40 packages ok, 0 FAIL** |
| `make test-integration` | **exit 0** — **47 packages ok, 0 FAIL** (incl. `cmd/asmita` 74.8s with I4/I5/I6, `internal/migrate` I7 replay) |
| `make docs-links` | **exit 0** — 485 links (class L 193, class C 292) |

**Canary I1–I3 (§3.4, three stores scanned, zero hits):** `TestPIICanary` **PASS** —
K1 failed login · K2/K3 login+tokens · K4 TOTP manual key · K5 backup code · K6 recovery code,
each asserting the canary appears in **none** of the slog sink / `audit.audit_log` /
`authn.outbox` (`strpos`, not `LIKE`); `TestPIICanaryNegativeControl` **PASS** (the detector
proves it can fail — the zeroes are a boundary, not a blind spot). K7 (distinct
`X-Request-ID`s landing on the two login rows, `op_id` non-empty) and K8 (`audit_log.id ==
outbox.event_id` for both facts) ride K1/K2 inside the same run.

**ACR zero-grep (R8-1 scope):** `urn:asmita:acr` · `acrPassword` · `acrMFA` = **0** in
`*.go` **and** 0 in `modules/authn/README.md` (grep exit 1 on both); `docs/designs/**` and
`docs/research/**` excluded as dated records per §3.5. A stray literal in `acr_test.go`'s
header comment was caught by this grep at close and reworded (critic finding 4).

**I7 migration replay:** `TestAuditIndexMigrationReplay` **PASS** (up → down → up, both
indexes present via `pg_indexes`, dirty-state recovery).

**Taxonomy (T1–T8):** `TestTaxonomyTableData` **PASS** (49-row table: no duplicate action,
every non-override row S1-compliant, **exactly the three ⚠️ overrides** Q-B10=a) ·
`TestLoginFamilyTaxonomyExecuted` **PASS** (succeeded derives Success + paired fact;
failed derives Failed on both seams) · `TestFailSignInAttemptSingleTx` ·
`TestRecordLoginFailureLeavesAttemptsAlone` **PASS** · scrub T6/T8 unit tests **PASS** ·
T7 `TestACRConstantsAreAALVocabulary` **PASS**.

**F1–F7 legs (module + cmd):** stub — `TestStubLoginWritesFunnelRow` **PASS** (exactly one
`authn.login.succeeded` + one paired fact; replay writes no second row; **acr `""` = C2b-10** —
the prod `/login` mount gate makes the stub unreachable in cmd, so the I5 stub leg lives in
`loginstub/handler_integration_test.go`) · passkey — `TestCeremonyLoginVerificationFailedAudited`
+ `TestRecordAuthenticationFailed` **PASS** (F5, entity = ceremony id, actor falls back to
`system`; I5's *row* is proven on the password/stub/SAML legs which run the real store, the
funnel firing **once** is proven at the seam via `recordingAuthorizer.calls==1`, and the acr
pair values at the seam: aal2 discoverable / aal1 UP-only) · SAML — `TestI15_ACSRateLimited`
**PASS** (F6: 429 stands, one `{reason:"rate_limited"}` row, entity `""`, no PII) + I4 ACS
**one** `authn.login.succeeded` with paired fact + `session.created.acr` == session row (I6,
aal1) + T5 replay `outcome:"denied"` · TOTP — `TestMFARoundTripChallenge` invalid_code row +
pair, F4 `TestMFALimiter` **exactly 2** `rate_limited` rows each carrying `identifier_fp`
(loop 429 + trailing still-limited POST) with 2 paired facts · F7 — `TestRecoveryRequestThrottle`
**PASS** (`outcome:"failure"` + `recipient_fp`, zero address hits) · F8 — directory-outage
default branch writes no login row · I4 registration bypass — `TestLoginFunnelRegistrationWritesNoLoginRow`
**PASS**.

**Critic findings applied (in-session, all in-scope):** (1) `recovery/service.go` orphaned
`auditOnly` doc comment above `RecordRateLimited` → comment restored to its function; (2)
authn README in-tx list missing `authn.login.{succeeded,failed}` → added with F1/F2 context;
(3) `025` §4b claimed "§4.2 gains" the login payload rows but §4.2's table lacked them →
rows added so the claim is true; (4) the `acr_test.go` header literal (zero-grep catch);
(5) three stale flow unit tests still asserting the pre-F1/F2 `UpdateSignIn` seam
(`TestMFAPostWrongCodeIncrementsAttempts`, `TestMFAPostBackupEmptyCodeIsUniformFailure`,
`TestWriteTimeNotFoundIsCallbackRedirect`) → moved to `failures`/`failErr`; (6) gofmt on
`loginfailure_test.go`. No finding changed the approved design.

**Discharges recorded at close:** `023` §5.5 SH-D1 note already landed at commit `4c6fb3c`
(line 248) — discharged, **no edit**; `STRUCTURE.md` §5 = **no-op** (git status shows no
`go.mod` change — no new dependency); the SAML test env now wires the **real** outbox posture
(`outbox.NewStore(sysP)` on both the session store and `opstorage.Deps`) — a test-harness
decision so I5/I6 can assert the pairs, no production change.

## 11. Manifest (files created/modified)

**Created:** `cmd/asmita/log.go` (`newJSONLogger`, `scrubAttr`, `scrubKey`) · `cmd/asmita/log_test.go`
(T6 deny-set/nesting + T8 planted-secret) · `cmd/asmita/pii_canary_integration_test.go`
(K1–K8, I1–I3 + negative control) · `modules/audit/migrations/000003_audit_index.{up,down}.sql`
(golang-migrate pair) · `cmd/asmita/internal/migrate/audit_migration_integration_test.go`
(I7 — **new** audit replay harness) · `modules/authn/internal/opstorage/loginfailure_test.go`
(T1 single-tx · T2 attempts-untouched · T5a taxonomy-table invariants · T5b login family
executed) · `modules/authn/internal/flows/acr_test.go` (T7) ·
`modules/authn/internal/loginstub/handler_integration_test.go` (the I5 stub leg — the prod
mount gate makes the stub unreachable in cmd) · I4–I6 additions to the existing flow
harnesses (`cmd/asmita/{signin,mfa,saml,recovery}_integration_test.go` — the flows already
have homes there).

**Modified:** `modules/authn/internal/opstorage/signin.go` (`updateSignInTx` extract,
`FailSignInAttempt`, `RecordLoginFailure`) · `modules/authn/internal/opstorage/authrequest.go`
(§3.1 hook) · `modules/authn/internal/flows/interfaces.go` (2 + 1 seam methods) ·
`modules/authn/internal/flows/signin.go` (F1, F3) · `modules/authn/internal/flows/mfa.go`
(F2, F4) · `modules/authn/internal/flows/recover.go` (F7) · `modules/authn/internal/flows/handler.go`
(ACR constants) · `modules/authn/internal/flows/consent.go`, `register.go` (ACR call sites) ·
`modules/authn/internal/webauthn/store.go` (`RecordAuthenticationFailed`) ·
`modules/authn/internal/webauthn/flows.go` (F5 ×2) · `modules/authn/internal/saml/handlers.go`
(F6 + the `relay_state_replayed` `payload.outcome` addition at `:286` — GRILL #2 C2b-8; no
`saml/store.go` change: its `recordAudit` serves only the IDP-config tx writes) ·
`modules/authn/internal/recovery/service.go` (requested `outcome`, `RecordRateLimited`) ·
`cmd/asmita/main.go` (use `newJSONLogger`) · **ACR rename blast radius** (§3.5, grep-verified):
`flows/{mfa_test.go,account_stepup_test.go}` (identifier refs) ·
`cmd/asmita/{mfa_integration_test,account_mfa_integration_test,session_bootstrap_integration_test}.go`
(assertions + seed SQL) · `webauthn/session_cookie_integration_test.go` (seed literal) ·
`modules/authn/README.md:166` · docs per §5 · **test-harness changes for the F1/F2 seam swap and
the new taxonomy rows:** `flows/signin_test.go` + `flows/mfa_test.go` + `flows/recover_test.go`
(fakes grew `failures`/`failErr`/`fakeRecovery.RecordRateLimited`; stale `UpdateSignIn`
assertions moved), `recovery/service_test.go` (T3/T5), `webauthn/{ceremony,store}_integration_test.go`
(I5/T4), `saml/saml_integration_test.go` (I5/I6 + I15 + T5, real-outbox test posture),
`outbox/store_integration_test.go` (ACR literal), `cmd/asmita/{signin,mfa,recovery,authn}_integration_test.go`
(I4–I6 rows + JSON log sink), `modules/authn/internal/loginstub/` (I5 stub leg).

**Untouched (explicit):** `audit_log` RLS/grants · `025` UI · step transitions · A9b/A10
limiter rows · invite flow · `go.mod` (no deps) · any shipped action name.
