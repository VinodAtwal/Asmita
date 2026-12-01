# 033 — Session bootstrap: browser session cookie, account surface, B6/B7

> **Part:** 3 — AuthN engines (M2) · **Tasks:** M2.4 `[~]` + M2.5 `[~]` (sibling slice — no dedicated
> `MILESTONES.md` row yet, §8 Q8) · **Slice:** the **sibling** of umbrella [`032`](032-authn-flows-rework.md)
> promised by `032d` §8 Q2a (D11) — sequenced **before `032e`** by user decision 2026-11-04.
> **Status**: `APPROVED` — **2026-11-05 (user approval, in chat)**. Both grill rounds complete
> (§9 self-grill: APPROVED, 27 findings applied; §10 independent `design-critic`: APPROVED WITH
> CHANGES → all 10 findings applied → standing APPROVED) and **§8 Q1–Q9 all answered 2026-11-05**
> (every answer = the recommended option, **A**). Build may start.
> **Owner module:** `modules/authn` (+ `libs/ui` shell/component amendments per `020` §0c)
> **Research cited:** [`2026-11-04-technical-session-cookie-account-surface.md`](../../research/2026-11-04-technical-session-cookie-account-surface.md)
> **R1–R5** (cookie mechanics, CSRF, account surfaces, remember-device, hardening) · umbrella `032`
> §3 **D-S1–D-S6** · `032c` **D6/D9/D22/D28/D29/D32** (origin defence, limiter, error gate, PRG) ·
> `032d` **D11/O11** + §8 **Q2/Q2a/Q3** (the promises this slice keeps) · `021a` §A2/§A4 ·
> `021c` §A13/§A14 · `022b` §B6/§B7 · `019` §5.1 (routes) · `026c` §7.2 (webauthn recent-auth window)
> **HTML companion**: `033-session-bootstrap.html` (same directory, same base name; the Markdown
> file is the source of truth) — produced ad-hoc with the `html-artifact` skill at review time.

---

## 0. Why we're building this (preamble — required)

### 0.1 Problem statement

Asmita has server-side sessions but **nothing attaches them to a browser**, so every surface that
needs "the signed-in user" is dead in production. Eleven verified defects:

1. **Zero cookies exist.** `grep -rn "SetCookie" modules/ libs/` (non-test) returns nothing. The
   session row is created inside `SetAuthRequestAuthorized`
   (`modules/authn/internal/opstorage/authrequest.go:287` → `Sessions.Create`), the `sid` lands on
   `auth_requests.session_id`, and then **only `error` is returned** — flows never learns the id it
   would need to set a cookie.
2. **Production wires `DenyAllSessions`.** `modules/authn/authn.go:227` (flows) and `:250`
   (webauthn), plus constructor defaults `flows/handler.go:40` and `webauthn/handler.go:100` —
   every session lookup denies, in prod and in every unwired harness.
3. **`handleAccount` 501s.** `flows/handler.go:193-201` resolves (against DenyAll) then answers
   `501 not_implemented` for *every* `/account*` path — no landing, no dispatch, no pages.
4. **The four webauthn self-service endpoints 401 in prod.** `flows.go:68,134,441,464`
   (registrationBegin/Finish, listCredentials, removeCredential) all route through `sessionCtx`
   → `Deps.Sessions.Resolve` → `DenyAll` → `401 session required`. B5's backend exists but cannot
   run until a real resolver is installed.
5. **B6/B7 are unbuilt.** `022b` §B6 (authenticator status/setup/replace/remove) and §B7 (backup
   codes view/regenerate) are approved wireframes owned by M2.4; `032d` D11/O11=C explicitly
   deferred them to *this* slice.
6. **`mfa.remember_seconds` is dead config.** The registry row + validator shipped in `032d`
   (`mfa/policy.go:23,113`, default 28800) but `mfa.Policy` carries no field and `FromEffective`
   does not decode it — `032d` §8 Q3 made that deliberate; the decode + enforcement land here (D11).
7. **A2's "Stay signed in on this device" checkbox was omitted** in S2 with the recorded promise
   "lands with the session-cookie bootstrap slice" (`032c` §8 Q5, answer A). Without a cookie there
   was nothing for it to persist.
8. **The step-up seam is pre-built and unconsumed.** `flows.Deps.StepUp` + `DefaultStepUpChecker`
   (`stepup.go`) exist; nothing calls `Check`. Worse, the current semantics are **unsound**: a
   password-only (AAL1) session always returns `true`, and re-authenticating with a password keeps
   AAL1 — so a naive consumer would loop forever. B6 Remove / B7 Regenerate mandate step-up
   (`022b`), so this must be fixed before those pages ship.
9. **`session.WithCurrentSessionID` awaits its owner.** `store.go:123` documents "set by the M2.5
   session middleware" — B8's current-session marker (032e) depends on that wiring.
10. **The account shell ships ten dead links.** `libs/ui/templates/shell/shell-account.html`
    hardcodes the 10-item sidebar (Overview → ! Danger zone); only two of those routes will exist
    after this slice.
11. **Three of the four session-completion points never reach `finalize`.** Even with defect #1
    fixed, the cookie would reach OIDC logins only: webauthn `loginFinish`
    (`modules/authn/internal/webauthn/flows.go:418` → JSON `Callback`), the SAML SP ACS
    (`modules/authn/internal/saml/handlers.go:373` → 302 `Callback` at `:393`) and SAML
    IdP-initiated (caller at `saml/handlers.go:362-371` → `completeIDPInitiated` `:398` creates the
    session, then the 303 at `:369`) all complete a session without calling `finalize` —
    passkey/SAML users would get a cookie-less browser (`/account`, B5/B6/B7 dead for them).
    SAML login is fully reachable today (M2.6).
    §5.5a fixes all four sites (**D21**; **Q9** confirms the scope call).

### 0.2 Value

- **Feeds the M2.4 / M2.5 proof gates**: B6/B7 are the last M2.4 wireframe pages, and the account
  surface is the M2.5 "account flows" half that the reopen audit found missing.
- **Turns `authn.sessions` into a product capability**: revocation, reuse-eraser, idle/absolute
  expiry and the audit trail (all built in M2.2) only matter if a browser session exists to revoke.
- **Unblocks `032e` twice over**: it inherits a working `SessionResolver` (both seams), the A13
  step-up machinery (reused, never redrawn — `022` line 137) and the nav/render contract, instead
  of rebuilding them.
- **Research-backed posture** (R1–R5): opaque sid + server-side lookup (revocation stays
  authoritative), `HttpOnly; Secure; SameSite=Lax`, `__Host-` in host mode / tenant path in path
  mode, Origin-check primary CSRF (no token plumbing), remember-device as a separate opt-in
  envelope, cookie-independent logout cleanup (CVE-2025-12390).

### 0.3 Criticality & priority

- **Class**: product/domain capability (authN session lifecycle + account self-service), not infra.
- **Blast radius if absent/wrong**: without the cookie, M2.5's account flows stay `[~]` and the
  Part 3 proof gate ("registration collects attributes … SAML-SP fixture passes" plus the account
  half) cannot be demonstrated end-to-end. If wrong: session fixation, cross-tenant cookie leakage,
  CSRF holes, or MFA skip — hence the deny-closed resolver, strict scoping and §6's negative tests.
- **Task rows served**: `MILESTONES.md` **M2.4** `[~]` (B6/B7 + remember enforcement; *Depends* 2.1
  → *Done when* "policy enforced; TOTP verify + backup codes") and **M2.5** `[~]` (account surface;
  *Depends* UX.6, 1.3, 2.2 → *Done when* "flows collect profile attributes per schema; validation
  rejections are server-side and safe"). No dedicated row exists for the sibling slice — **Q8** asks
  the user whether to add one.
- **Priority vs siblings**: user decision **2026-11-04** — `033` is designed and built **before
  `032e`**, so `032e` ships whole on top of a live session layer. Only the user may re-order again.

---

## 1. Scope

### 1.1 In scope

| # | Item | Source |
| --- | --- | --- |
| S1 | Session cookie helpers (issue/clear/read, mode-scoped name+path, flag matrix) | R1b/R1c/R1d |
| S2 | `session.Resolver` (cookie → `Store.GetFresh` → validation) + both seam adapters (flows direct, webauthn adapter) | `032d` Q2a |
| S3 | `SetAuthRequestAuthorized` returns the created `session.Session`; the cookie is written at **all four** session-completion sites (`finalize`, webauthn `loginFinish`, SAML SP ACS, SAML IdP-initiated — §5.5/§5.5a) | R1a + defect #11 |
| S4 | `authn.auth_requests.remember_session` column + A2 "Stay signed in" checkbox (opt-in persistence) | `032c` Q5 |
| S5 | Account gate + sub-dispatch (`/account`, `/account/authenticator`, `/account/backup-codes`) with the D22 unauthenticated path unchanged | R3 + D22 |
| S6 | `NavState.Items`-driven sidebar (progressive, only shipped routes) + shell-account amendment | R3 (Keycloak flags) |
| S7 | Minimal `/account` landing page | §3 D10 |
| S8 | B6: status card, setup/replace wizard (reuses A9 service ops), remove (step-up + confirm + lock-out guard) | `022b` §B6 |
| S9 | B7: status (generated / saved), first generate, regenerate (step-up), display-once codes, persisted ack | `022b` §B7 |
| S10 | `mfa` service/store: `TOTPStatus`, `DeleteTOTP`, `BackupCodesSaved`, `AckBackupCodes` + flows `MFA` seam widening | `032d` D11 |
| S11 | Step-up: freshness-based `DefaultStepUpChecker` rewrite + `POST /reauth` (A13-minimal: password via the new `Credentials.VerifyPasswordForSubject` seam, D23/O15) + server-rendered `a-modal` over the interrupted page | `022b` + `021c` A13 |
| S12 | Remember-device: `Policy.RememberSeconds` decode, HMAC envelope cookie (`v1.<exp>.<mac>`), A4 opt-in checkbox, interposition skip, audits | `032d` Q3/D11 + R4 |
| S13 | A14-lite: `GET/POST /logout` (this-device only) ends the session, sweeps both cookie names, renders signed-out state | §3 D19 |
| S14 | Migration `000011` (two columns, idempotent) | §4 |
| S15 | Session-domain store ops: `GetFresh`, `Reauthenticate`, `EndSession` (own-tx, in-tx audit) | R1d + A13 |

### 1.2 Out of scope (recorded, not dropped)

- **SSO at `/authorize`** (skip login when a live session cookie exists) — behaviour change to the
  sign-in machine needing its own design/tests; `prompt=none` keeps answering `interaction_required`
  (D28 unchanged). **O11** records the option.
- **`032e`'s pages**: B1–B5, B8–B10, A11/A12/A15/A16, full A14 (three escalating actions), A13's
  full set (per-action D017 policy, passkey alternate) — they reuse what this slice builds.
- **`WithCurrentSessionID` wiring** — no `033` reader exists (rule 10); `032e`'s B8 sets it.
- **Per-device remember registry** (list/forget UI, server rows, revocability) — R4's full shape;
  **O8** settles the slim v1.
- **Passkey step-up** (`021c` A13's "Use a passkey") — no passwordless subject can exist from the
  current A1/A2 machine (every login verifies a password or passkey; step-up accepts the password
  bound in the directory). Recorded as the known limitation **L3**.
- **`Sec-Fetch-Site` / `CrossOriginProtection` second layer** (R2) — the Origin/Referer 403 (D6)
  is OWASP-valid on its own under its stated conditions; **O12** records the belt-and-braces option.
- **M5.1 text keys** (shared-device hint wording, `authn.login.identifier_label`-style keys) —
  fixed default copy here, same deferral pattern as S2's label key.
- **`Clear-Site-Data`**, cookie **id+verifier split** (R1a optional hardening), **per-tenant
  remember TTL keys** beyond `mfa.remember_seconds`.

---

## 2. Options considered (alternatives with trade-offs — required)

### O1 — Cookie payload

| | Option | Trade-offs |
| --- | --- | --- |
| **A** ✅ | **Opaque CSPRNG session id, server-side lookup** (Kratos shape, `.refs/kratos/session/manager_http.go:225-289`) | One indexed row read; revocation/reuse-eraser stay authoritative; cookie <200 B, no PII (OWASP "meaningless value"). |
| B | Signed self-contained envelope (Zitadel `{id,…}` HMAC, `cookies.ts:29-50`) | Tamper-evidence only — upstream still validates server-side; carries payload PII risk (Zitadel's `loginName`); more key plumbing. |
| C | Encrypted transport (gorilla `CookieStore`) | Hides the sid from script but adds a block-key config; server lookup still required, so it buys transport secrecy over TLS only. |

**Recommend A.** Every mature OP we checked resolves server state per request anyway (R1a);
self-contained-only is unrevocable and rejected.

### O2 — Cookie flags, name and scope

| | Option | Trade-offs |
| --- | --- | --- |
| **A** ✅ | **Path mode: name `asmita_session`, `Path=/t/{slug}`, host-only. Host mode: `__Host-asmita_session`, `Path=/`. Never `Domain`. `HttpOnly; Secure; SameSite=Lax`** | Keycloak per-realm path precedent (`AuthenticationManager.java:921-925`); `__Host-` where the prefix is legal; Lax keeps RP→OP top-level redirects working (Strict silently kills SSO). |
| B | `SameSite=Strict` | Breaks inbound `/authorize` cross-site top-level navigations — SSO dead on arrival. |
| C | One name + `Domain` for subdomain sharing | Cookie tossing from sibling subdomains; OWASP explicitly forbids `Domain` for session ids. |
| D | `Secure` always | Correct in prod, but rejects cookies on `http://` dev/integration harnesses; `cfg.Insecure` already exists as the dev posture flag (webauthn deriver). |

`Secure = !cfg.Insecure` (D1). Note R5: `__Host-` mandates `Path=/` ⇒ **mutually exclusive with
tenant-path scoping** — stated, not discovered later.

### O3 — Cookie persistence (the A2 checkbox)

| | Option | Trade-offs |
| --- | --- | --- |
| **A** ✅ | **Unchecked (default) ⇒ browser-session cookie (no `Max-Age`); checked ⇒ `Max-Age = time-to-expires_at`** | Matches `021a` §A2 (opt-in, never pre-checked, "retention window is tenant policy" = the server `authn.session.absolute_ttl` already tenant-configurable). No new policy keys. |
| B | Always persistent | Checkbox becomes decorative; 90-day default cookies for users who never asked. |
| C | Two retention profiles (remembered idle/absolute keys) | New `authn.session.*` keys + admin surface — M5.1/D017 territory for a v1 nobody asked for. |

Server expiry is always authoritative either way (R1d): cookie Max-Age is a browser hint; idle and
absolute are enforced on `Store.GetFresh`.

### O4 — Resolver placement

| | Option | Trade-offs |
| --- | --- | --- |
| **A** ✅ | **`session.Resolver` type; `Resolve(r)` returns `(*Session, error)` and satisfies `flows.SessionResolver` directly; webauthn gets a 6-line adapter** | Zero cost on `/login`/`/authorize`/engine paths (resolve only where a caller asks); consumer-defined interfaces preserved; one core. |
| B | Mount middleware resolving every request | Uniform + sets `WithCurrentSessionID`, but a DB read on **every** request including engine traffic; no `033` reader needs the ctx value (rule 10). |
| C | Per-consumer adapter types in `flows` and `webauthn` | Duplicates validation logic in two packages — drift risk. |

### O5 — Idle sliding (Touch)

| | Option | Trade-offs |
| --- | --- | --- |
| **A** ✅ | **`Store.GetFresh` = read + conditional slide of `last_active_at`/`idle_expires_at` in one tx when the row is older than 60 s** | Browsing account pages slides idle (Kratos `RefreshCookie` pattern); ≤1 write/min/active session; atomic; faults logged, session still valid. |
| B | Touch on every resolve | Write amplification on page loads for no user-visible gain. |
| C | No touch (idle slides only on refresh rotation) | A user who only uses account pages (no RP refresh) hits idle expiry mid-session. |

### O6 — Cookie set point & seam change

| | Option | Trade-offs |
| --- | --- | --- |
| **A** ✅ | **`SetAuthRequestAuthorized` returns `(session.Session, error)`; the cookie is written at **all four** session-completion sites** — `finalize` (`flows/consent.go:145`), webauthn `loginFinish` (`webauthn/flows.go:418`), SAML SP ACS (`saml/handlers.go:373`), SAML IdP-initiated (`saml/handlers.go:362-371` via `completeIDPInitiated`); **never** at `loginstub` (dev stub unreachable when Flows is mounted, `mount.go:82-91`) | The impl already builds `sess` — no extra read. Ripple is compiler-enumerated: **4 production call sites, 4 consumer interfaces, 3 test fakes, 6 opstorage test call sites** (R7 lists them) **plus the package-private `completeIDPInitiated` return-type change** (§5.4/§5.5a). `ErrAuthRequestNotFound` (D29 replay) ⇒ zero `Session` ⇒ no cookie (the first tab's response set it). |
| B | Return only `string` (the sid) | Forces a second read for `ExpiresAt` or a fixed Max-Age guess. |
| C | Read the row back in `finalize` | Extra query + a new seam method for data the write already had. |
| D | Set the cookie only at `finalize` (smallest diff) | Passkey (`026c`) and SAML (M2.6) logins mint sessions no cookie ever reaches → `/account`, B5/B6/B7 dead for those users; SAML is reachable **today**. Rejected — this is defect #11; **Q9** confirms the scope call (fix in `033` vs defer with a recorded L-item). |

### O7 — Unauthenticated `/account` path

| | Option | Trade-offs |
| --- | --- | --- |
| **A** ✅ | **Keep D22: 302 to `/error?error=login_required…` (no `return_to`)** | Status quo, open-redirect surface stays closed; `/login` requires an `authRequestID`, so a Kratos-style `?return_to=` has nowhere to land (D-S3/D22 reasoning). |
| B | Kratos `303 /login?return_to=<orig>` (R3) | Best UX, but needs a standalone login start that does not exist — a different slice. |
| C | 404 | Hides a real condition; worse than an honest 401 error page. |

Known limitation **L1** (recorded): a direct `/account` visit after expiry dead-ends on the error
page; the fix is a standalone account re-login, later.

### O8 — Remember-device mechanism

| | Option | Trade-offs |
| --- | --- | --- |
| **A** ✅ | **HMAC envelope cookie `v1.<exp>.<mac>`; `mac = HMAC-SHA256(master, "remember\|<tenant>\|<subject>\|<exp>")`; subject verified by recomputation, never carried** | Exactly `032d` D11's promise ("Policy field + enforcement"); no table, no write-only store members (rule 10); cookie carries no subject/PII; policy `remember_seconds=0` disables issue *and* accept instantly. |
| B | Server-side registry (R4 full shape: rows bound to tenant+subject+methods, list/forget UI) | Revocable per device, but needs a table + UI that no wireframe owns yet — dead surface until M5.1. |
| C | Auto-issue on every successful MFA (no checkbox) | Not opt-in (R4/`021a` principle); surprises users on shared devices. |
| D | Defer enforcement again | Violates D11/Q3 — the key would stay dead config (rule 10). |

**A** ships the enforcement with a recorded deviation: v1 tokens are TTL-bounded, **not**
per-device revocable (L4); upgrading to B is additive.

### O9 — Step-up for B6/B7 (scope between children — **Q1 for the user**)

| | Option | Trade-offs |
| --- | --- | --- |
| **A** ✅ *(recommended)* | **Build A13-minimal here: freshness-based `DefaultStepUpChecker` rewrite + `POST /reauth` (password) + the modal composition; `032e` wires the remaining moments (B3/B4/B5/B10)** | B6/B7 ship the mandated step-up (`022` lines 131–132; the passkey-variant mention is `022b` line 135); A13 is session-domain (bumps `authenticated_at`); `022` line 137 already mandates "reuse A13, never redrawn" — one build, both slices use it. Also fixes the AAL1 infinite-loop defect before any consumer exists. |
| B | Ship B6/B7 gated by the current `DefaultStepUpChecker` and build `/reauth` in `032e` | AAL1 users get redirected to a 404 — dead end, deny-closed into a lockout. Unacceptable. |
| C | Ship B6/B7 **ungated**; `032e` adds step-up with A13 | Violates `022` §7 ("sensitive actions require step-up") and ships TOTP-removal without re-auth; a documented security gap between slices. |
| D | Pull all of A13 (page + step-up **set** + D017 per-action policy) | The set/policy belong to `032e`/D017 — scope grab, more than B6/B7 need. |

Sub-decisions (settled in §3 unless **Q2** says otherwise): freshness window = **5-minute
constant** (option: 1 h Kratos-style, or a policy key now); step-up satisfies by **recency only**
(AAL is not a shortcut — fixes the loop, and matches the CVE-2026-97176 "never let a carried-over
level satisfy a stricter request" lesson); password-only factor for v1 (**L3**).

### O10 — Account navigation

| | Option | Trade-offs |
| --- | --- | --- |
| **A** ✅ | **`NavState.Items []NavItem{Label,Path}`; shell ranges; flows supplies the shipped list** | Keycloak flag pattern (R3): unbuilt routes are *hidden*, never dead links; `032e` appends as it lands; one shell change instead of per-slice edits. |
| B | Keep the hardcoded 10 and delete items per slice | Shared shell edited twice; interim states wrong either way. |
| C | Render all 10 with `aria-disabled` | Dead links by design — rejected by the reopen audit's standard. |

### O11 — SSO at `/authorize` (skip login on a live session)

| | Option | Trade-offs |
| --- | --- | --- |
| **A** ✅ | **Out of scope for `033`** | The cookie's v1 job is the account surface + webauthn self-service + future SSO; changing the A1/A2 machine's entry decision deserves its own design + tests (prompt/max_age/acr interactions). |
| B | Wire a session short-circuit into `loginGET` now | Touches every step-machine guard (D19/D20/D25/D28) in a slice that is already large; regression risk on the just-closed S2. |

### O12 — CSRF second layer

| | Option | Trade-offs |
| --- | --- | --- |
| **A** ✅ | **Origin/Referer strict 403 (D6) stays the sole primary; SameSite=Lax defence-in-depth** | OWASP permits origin verification standalone **iff** absent ⇒ reject (we do), `Origin: null` rejected, full-origin match, zero mutating GETs (doctrine + tests) — all already true. No token plumbing. |
| B | Add `Sec-Fetch-Site` rejection / `net/http.CrossOriginProtection` now | Cheap, but a second behaviour change to every POST path in an already-large slice; R2 records it as available hardening. |

### O13 — B7 code count (wireframe 16 vs policy default 10) — **Q4 for the user**

| | Option | Trade-offs |
| --- | --- | --- |
| **A** ✅ | **Policy-driven: render `mfa.backup_codes.count` rows (default 10); annotate `022b`** | The count is tenant policy; hardcoding 16 forks the authority. `022b`'s own note says "16 … overrides the researched 10" — an approved-UX reconciliation, recorded as an annotation. |
| B | Bump the `032d` default to 16 | Amends an approved slice's registry default for a cosmetic grid; needs a user call (**Q4** alternative). |
| C | Hardcode 16 in B7 | Bypasses policy — rejected (server is the only authority). |

### O14 — B7 "saved" acknowledgement persistence — **Q5 for the user**

| | Option | Trade-offs |
| --- | --- | --- |
| **A** ✅ | **Persist `authn.backup_codes.acknowledged_at` (nullable); `SaveBackupCodes`'s DELETE+INSERT naturally resets it on regeneration** | Honest status card ("generated, not yet saved" → "saved: yes"); idempotent `UPDATE`; new rows ⇒ new set ⇒ un-acknowledged again, exactly the semantics the wireframe wants. |
| B | Drop the saved state; status shows only generated/not | `022b` §B7's status slot loses half its content; annotate the deviation. |

`032d` D12's *request-scoped* ack (A10's Done) is unchanged in kind — **A10's Done also calls the
persisting op** so the flag is coherent across both surfaces (§5.9).

### O15 — How `/reauth` verifies the password (subject vs identifier) — **D23**

| | Option | Trade-offs |
| --- | --- | --- |
| **A** ✅ | **New `VerifyPasswordForSubject(ctx, tenantID, subject, password) error`** on `flows.CredentialVerifier` **and** `directory/contract.CredentialVerifier`, implemented in `loginverify` (ACTIVE gate by id, equalize on every failure class, uniform `ErrInvalidCredentials`) | The step-up context already *has* the subject (`sess.Subject`); verifying by subject needs no reverse lookup. Mirrors `VerifyPassword` exactly (same store, same status gate, same uniform sentinel), so P2's equalization carries over. Ripple: 1 interface ×2 + 1 impl + test fakes — all compiler-found. |
| B | Reverse resolver (`subject → login identifier`) + existing `VerifyPassword` | Two directory methods instead of one, two lookups per re-auth (extra timing surface), and an ambiguous choice when a user has several identifiers (email *or* username — which one is "the" credential?). Strictly more code for a worse oracle posture. |
| C | Ask the identifier again in the step-up modal | Breaks `021c` A13's wireframe (password only, the context is already signed in) and re-surfaces PII on every sensitive action. |
| D | Passkey step-up instead of password | Already recorded as **L3** (no passwordless subject exists from the current A1/A2 machine; `032e` A13 owns the passkey alternate). |

**Recommend A.** The draft originally called `h.deps.Credentials.Verify(...)` — a method that does
not exist; without this decision `/reauth` could never succeed (self-grill BLOCKER B2).

---

## 3. Decisions (the contract — implementation must match)

| # | Decision |
| --- | --- |
| **D1** | Cookie flags: `HttpOnly` always; `Secure = !cfg.Insecure` (new `flows.Deps.Insecure bool`, passed from `cfg.Insecure`); `SameSite=Lax`; `Domain` never set. |
| **D2** | Names/scope: path mode (`PathPrefixFromContext != ""`) ⇒ name `asmita_session`, `Path=<prefix>`; host mode ⇒ name `__Host-asmita_session` **only when `Secure`** (browsers reject `__Host-` without it), else the plain name with `Path=/` — dev harnesses run `AUTHN_INSECURE=1` (webauthn dev RP), so the insecure host-mode cookie must not be silently dropped. **Clear sweeps both names** (CVE-2025-12390). Remember-device cookie: `asmita_mfa_remember` / `__Host-asmita_mfa_remember`, same rules. |
| **D3** | Payload = opaque sid only. Value charset validated on read (`[A-Za-z0-9-]`, length ≤ 128) before it reaches a query — strict session mode (never accept un-generated ids). |
| **D4** | `session.Resolver.Resolve(r)` reads the cookie (primary name, then the alternate), calls `Store.GetFresh`, and returns `(nil, nil)` for absent/unknown/ended/expired/idle-expired — **callers deny on `nil` or `err`** (fault ⇒ error ⇒ deny). No middleware. |
| **D5** | `flows.SessionResolver` keeps its name and gains two methods — `Reauthenticate(ctx, id, action)` and `EndSession(ctx, id, reason)` (**ctx-based**, tenant read from ctx inside — the `session` package convention, `store.go:301` `Get`) — so the resolver is the single session seam flows talks to. `DenyAllSessions` implements them by returning an error (deny-closed, prod default until wired) and its `Resolve` returns **`(nil, nil)`** — an absent session is not a fault, so an unwired harness reaches the D22 302, never a 500 (I20). webauthn keeps its own narrow `Resolve(ctx,r)` interface + adapter. |
| **D6** | `SetAuthRequestAuthorized` returns `(session.Session, error)`; zero `Session` on `ErrAuthRequestNotFound` (D29 replay ⇒ no cookie — the first tab set it). |
| **D7** | `Store.GetFresh(ctx, id, touchEvery)`: read; if `last_active_at` older than `touchEvery` (resolver uses **60 s**), slide `last_active_at` + `idle_expires_at` (capped at `expires_at`) + `version` in the **same tx**. Touch fault ⇒ logged, session still returned valid. |
| **D8** | Persistence: unchecked (default) ⇒ no `Max-Age` (browser-session cookie); checked ⇒ `Max-Age = int(time.Until(sess.ExpiresAt))` (≥ 1 s). Server idle/absolute always authoritative. |
| **D9** | A2 checkbox is opt-in, never pre-checked, fixed v1 copy (shared-device hint key deferred M5.1). The flag is stored **server-side** on `authn.auth_requests.remember_session` (D-S3: additive column, never a cookie, never a hidden field across steps). |
| **D10** | `/account` dispatch: gate (resolve once, pass `sess` down) → `""` landing · `/authenticator` B6 · `/backup-codes` B7 · else 404. Unauthenticated keeps the **D22** error redirect (L1 recorded). `handleAccount`'s 501 is replaced entirely. |
| **D11** | Nav: `NavState.Items` filled only with shipped routes — `033` ships **Overview, Authenticator app, Backup codes**; `032e` appends. Header dropdown (Overview + Sign out) stays static — both work after this slice. |
| **D12** | Step-up: `DefaultStepUpChecker.Check` = `nil session ⇒ true`; unknown action ⇒ true (deny-closed); else `time.Since(sess.AuthTime) > stepUpFreshness` with `stepUpFreshness = 5 * time.Minute` (**constant, no policy key** — D017 per-action policy later; **Q2**). AAL is **not** a shortcut. **At every gate an `err != nil` from `Check` ⇒ deny**: log + 500 `tryAgain` (the caller never treats a fault as \"step-up not required\"). |
| **D13** | `POST /reauth` (A13-minimal): `sameOrigin(r)` (package func — the caller writes the 403, `signin.go:102-105`) → resolve session (fault ⇒ 500; nil ⇒ D22 error redirect, no exit) → validate `action` (must be a `stepUpTitles` key, else 404 — never reflected, never stored) and `resume` (`validResume`, else 404) → `ReauthLimiter` (10/5 min, key `tenant‖subject` — a dedicated `Deps.ReauthLimiter` instance with its own key space, so login's identifier budgets are untouched) → `deps.Credentials.VerifyPasswordForSubject` (D23/O15-A; uniform `ErrInvalidCredentials` ⇒ `renderStepUpError` PRG with fixed generic copy) → `session.Store.Reauthenticate` (sets `authenticated_at=now()`, in-tx audit `authn.session.step_up`, payload `{"action":…}`) → 303 to the validated `resume`. GET ⇒ 405. |
| **D14** | Step-up trigger (P1): action POST → `Check` true ⇒ **303 to `GET <page>?stepup=<action>`** (PRG); the GET renders the `a-modal` **open** (native `open` attribute) naming the action from a **fixed table** (never reflected input); modal POSTs `/reauth` with hidden `resume` = the server-known tenant-relative path; success ⇒ 303 `<resume>?stepup=done` ⇒ page shows a "Confirmed — continue your action" notice; the user re-triggers the action (fresh `Check` passes). Credential failure ⇒ `renderStepUpError` PRGs back with `?stepup=<action>&reauth_error=1`; that GET re-renders the modal open with **one fixed generic alert** ("That didn't work. Check your password and try again.") — no oracle. Invalid action/resume at `/reauth` ⇒ 404. No mutating GET anywhere. |
| **D15** | `resume` validation: must start with `/account` (`/account` or `/account/…`), `url.Parse` ⇒ no scheme, no host, no `..` (path-clean equality), no `\`. Anything else ⇒ 404 (open-redirect closed). |
| **D16** | B6: setup/replace/first-generate have **no** step-up (wireframes gate only Remove/Regenerate); Remove = step-up gate → lock-out guard → `DeleteTOTP`. Lock-out guard: if policy `Required` && TOTP verified && **no active backup codes** ⇒ refuse with a page alert + link to B7 (deny-closed; Replace still available, so nobody is trapped — §7 R4). |
| **D17** | B7 mirrors `032d` O12-A exactly: GET is a pure read (status: generated? + saved?; empty → Generate CTA); `POST generate` (no step-up) and `POST regenerate` (step-up) render the codes grid **directly** (display-once F11 — a PRG would lose the only showing); `POST done` → `AckBackupCodes` → PRG. "Terminate other sessions" slot skipped (B8 = `032e`). |
| **D18** | Remember-device: issue only when A4's opt-in checkbox is ticked **and** `remember_seconds > 0`; envelope `v1.<unix-exp>.<b64url(mac)>`, `mac = HMAC-SHA256(masterKey, "remember|"+tenant+"|"+subject+"|"+exp)` — subject recomputed at check, never carried (no PII in cookie). Skip applies **only** at the challenge interposition (`signin.go` `NextStep = "mfa"` branch) → `NextStep = "consent"`; **never** skips enrolment (`enrol_totp`) — a subject without a verified secret must enrol. Remembered login honestly stays **AAL1 / `amr=["pwd"]` / acr `urn:asmita:acr:pwd`** (no carried-over level — CVE-2026-97176; *vocabulary note `034b` §3.5, M2.7: the published ACR is now `urn:asmita:aal1` — same value, renamed — this row keeps the as-shipped spelling*). Audits inside the service: `authn.mfa.remember_device_issued` (`{"seconds":N}`) and `authn.mfa.remember_device_used` (`{}`), metadata only. `remember_seconds = 0` disables issue **and** accept (existing cookies die instantly). |
| **D19** | A14-lite, explicit sequence: `GET /logout` renders the confirm (account shell; resolve fault ⇒ 500; no session ⇒ render signed-out state directly). `POST /logout`: `sameOrigin` → `Resolve` — **fault ⇒ 500, no sweep** (a fault must never look like success); nil ⇒ sweep both names + 303; session ⇒ `EndSession(ctx, id, "logout")` — fault ⇒ log + 500, no sweep; nil ⇒ sweep both names + 303 `?state=signed_out` (PRG, idempotent, cookie-independent — CVE-2025-12390). Signed-out state renders in `shell-auth` (no account nav — its links would dead-end). `/end_session` cookie clearing is **not** here — stale cookies are denied server-side; A14 full owns RP-initiated interstitial (`032e`, L2 recorded). |
| **D20** | Writes go through seams only (flows has no pool): `Deps.Sessions.Reauthenticate/EndSession` and `Deps.MFA.*` open their own txs (pattern: `Store.Get`, `mfa.Service` audit tx). All account/reauth/logout POSTs run `sameOrigin` (D6 of `032c`). Audit payloads metadata-only: `{"method":"totp"}`, `{"count":N}`, `{"action":…}` — never a code, hash, secret or password (M2.7 boundary). |
| **D21** | Cookie at **every** session-completion point (defect #11): `finalize`, webauthn `loginFinish`, SAML SP ACS and SAML IdP-initiated each write the cookie on the response that completes the session (§5.5/§5.5a); `webauthn.Deps` and `saml.Deps` gain `Insecure bool` (wired `cfg.Insecure`). Remember-persistence (D8) is honored **only at finalize** — A2 exists only on the OIDC credential step; the other sites write browser-session cookies. `loginstub` completion writes no cookie (dev stub, unreachable when Flows is mounted — `mount.go:82-91`). *(D22 is not used in this doc — it cites `032c` D22 throughout.)* |
| **D23** | Reauth password verification (**O15-A**): `VerifyPasswordForSubject(ctx, tenantID, subject, password) error` joins `flows.CredentialVerifier` (`interfaces.go:38`) and `directory/contract.CredentialVerifier` (`credentials.go:21`); `loginverify` implements it with `VerifyPassword`'s exact posture (ACTIVE status gate by id, equalize on every failure class, uniform `ErrInvalidCredentials`); fakes updated. `/reauth` never resolves an identifier — the subject is already known from the session. |

---

## 4. Data model & migrations (verbatim, idempotent)

Two additive columns. Next free migration number is **`000011`** (032d shipped `000010`).

### 4.1 `modules/authn/migrations/000011_authn_session_bootstrap.up.sql`

```sql
-- 033 §4: session-cookie persistence flag on the pending auth request (D9 —
-- server-side step state per umbrella D-S3, never a cookie/hidden field) and
-- the persisted backup-code "saved" acknowledgement (D17/§5.9).

ALTER TABLE authn.auth_requests
  ADD COLUMN IF NOT EXISTS remember_session boolean NOT NULL DEFAULT false;

ALTER TABLE authn.backup_codes
  ADD COLUMN IF NOT EXISTS acknowledged_at timestamptz;
```

### 4.2 `modules/authn/migrations/000011_authn_session_bootstrap.down.sql`

```sql
ALTER TABLE authn.backup_codes DROP COLUMN IF EXISTS acknowledged_at;
ALTER TABLE authn.auth_requests DROP COLUMN IF EXISTS remember_session;
```

Notes:
- Both `IF NOT EXISTS` / `IF EXISTS` (STRUCTURE rule 8) — replay-safe up→down→up.
- `acknowledged_at` is **nullable** (NULL = generated but not yet saved); it rides the existing
  `tenant_id`+`user_id` rows, so `SaveBackupCodes`'s DELETE+INSERT (postgres.go:110-121) resets it
  to NULL for a fresh set — no extra code, correct semantics (D17/O14).
- No RLS/grant changes (both tables already FORCE RLS with `tenant_app`/`system_batch` grants).
- No index needed: `backup_codes` reads already filter `(tenant_id, user_id)` via
  `ix_backup_codes_active`; the ack is read alongside.

---

## 5. Implementation walkthrough (exact — the implementer does not improvise)

### 5.1 `modules/authn/internal/session/cookie.go` (new)

```go
package session

// Cookie names (033 D2). The __Host- prefix is used only in host mode where
// Path=/ makes it legal AND the cookie is Secure — browsers reject __Host-
// without Secure, and dev harnesses run AUTHN_INSECURE=1 (webauthn dev RP), so
// host+insecure uses the plain name. The two names are different cookies, so
// Clear sweeps both (CVE-2025-12390: logout must not assume which variant
// exists).
const (
	CookieName                 = "asmita_session"
	CookieNameHostPref         = "__Host-asmita_session"
	RememberCookieName         = "asmita_mfa_remember"
	RememberCookieNameHostPref = "__Host-asmita_mfa_remember"
)

// SessionCookieName returns the mode-appropriate session cookie name
// (secure = !cfg.Insecure, D2): path prefix present (path mode) ⇒ plain name;
// host mode + secure ⇒ __Host-; host mode + insecure ⇒ plain name.
func SessionCookieName(ctx context.Context, secure bool) string

// RememberCookieNameFor is the mode-appropriate remember-device cookie name
// (same three-way rule as SessionCookieName).
func RememberCookieNameFor(ctx context.Context, secure bool) string

// siblingName returns the other name of the pair (plain ↔ __Host- prefixed).
// Used by ClearCookie's sweep and by Resolver's primary-then-alternate read.
func siblingName(name string) string

// CookiePath returns the cookie Path: the issuer path prefix in path mode
// ("/t/{slug}"), "/" in host mode.
func CookiePath(ctx context.Context) string

// WriteCookie sets name=value scoped to CookiePath(ctx), HttpOnly always,
// Secure=secure, SameSite=Lax, no Domain. maxAge>0 ⇒ Max-Age; maxAge==0 ⇒
// browser-session cookie; maxAge<0 ⇒ expiry (deletion).
func WriteCookie(w http.ResponseWriter, r *http.Request, name, value string, maxAge time.Duration, secure bool)

// ClearCookie expires name with identical Path/Host/flags (R1d — a mismatched
// Path leaves a live cookie), then expires siblingName(name).
func ClearCookie(w http.ResponseWriter, r *http.Request, name string, secure bool)

// CookieValue reads name from r; ok=false when absent/empty.
func CookieValue(r *http.Request, name string) (string, bool)

// validSessionID is the strict-mode charset gate (D3) applied before any value
// reaches a store query: [A-Za-z0-9-], 1..128 chars.
func validSessionID(v string) bool
```

`SameSite=Lax` rationale recorded in the file comment (research R1b: Strict breaks RP→OP
top-level redirects; None is iframe-only; Chromium's ~2-min Lax-POST quirk ⇒ CSRF rests on the
Origin check, not Lax).

### 5.2 `modules/authn/internal/session/resolver.go` (new)

```go
package session

// touchInterval is the GetFresh slide throttle (D7).
const touchInterval = 60 * time.Second

// Resolver resolves the browser session cookie against the store (033 D4).
// It is the production implementation of flows.SessionResolver.
type Resolver struct {
	store  *Store
	log    *slog.Logger
	secure bool // cookie Secure flag (D2) — decides the primary name
}

// secure = !cfg.Insecure (wiring: session.NewResolver(sessions, log, !cfg.Insecure)).
func NewResolver(store *Store, log *slog.Logger, secure bool) *Resolver

// Resolve reads the session cookie (primary name per D2, then siblingName),
// validates its charset, and returns the live session.
//   - no/invalid cookie, unknown row, ended, expired or idle-expired ⇒ (nil, nil)
//   - store fault ⇒ (nil, err)  — callers deny on either
func (rs *Resolver) Resolve(r *http.Request) (*Session, error)

// Reauthenticate bumps authenticated_at=now for id with the in-tx
// authn.session.step_up audit (D13). No live session ⇒ error (deny).
// Tenant comes from ctx (mount seeds it — same convention as Store.Get).
func (rs *Resolver) Reauthenticate(ctx context.Context, id, action string) error

// EndSession ends id with reason in one tx with its audit (D19). Absent/already
// ended ⇒ nil (idempotent — logout must work without a cookie, CVE-2025-12390).
func (rs *Resolver) EndSession(ctx context.Context, id, reason string) error
```

Validation order inside `Resolve`: `SessionCookieName(ctx, rs.secure)` → `CookieValue` → on miss,
`siblingName` (the alternate of the pair) → `validSessionID` → `store.GetFresh` → predicate
`Active && EndedAt == nil && now < IdleExpiresAt && now < ExpiresAt`.
The tenant comes from the ctx (mount seeds it — STRUCTURE rule 4); a cookie minted for tenant A
used on tenant B's path simply finds no row (cross-tenant deny is inherent).

### 5.3 `modules/authn/internal/session/store.go` (modify)

```go
// GetFresh is Get plus the throttled idle slide (033 D7): when last_active_at
// is older than touchEvery, last_active_at/idle_expires_at (capped at
// expires_at) and version advance in the SAME tx. Read-only when the row was
// touched recently. ErrNoRows ⇒ (Session{}, pgx.ErrNoRows) as Get.
func (s *Store) GetFresh(ctx context.Context, id string, touchEvery time.Duration) (Session, error)

// Reauthenticate sets authenticated_at=now() for the session and records
// authn.session.step_up (payload {"action":action}) in ONE tx (033 D13).
// No live row ⇒ error (never a silent no-op on a vanished session).
func (s *Store) Reauthenticate(ctx context.Context, id, action string) error

// EndSession ends the session (reason) with its authn.session.ended audit in
// one tx — the flows-side twin of opstorage.endSessionTx (033 D19).
// Absent/already ended ⇒ nil (idempotent, via End's ErrNoRows rule).
func (s *Store) EndSession(ctx context.Context, id, reason string) error
```

All three are **ctx-based** (`issuer.TenantFromContext` inside, exactly like `Get` at
`store.go:301-305`) — the `session` package's uniform convention; the resolver callers already
carry the mount-seeded ctx. (D5; the earlier draft's explicit-`t` parameter is dropped.)

**Verbatim SQL** (every statement opens its own `tenancy.Begin` tx — P1; `s.now()` for the clock):

```go
// GetFresh — Get's exact SELECT, then the throttled slide (unguarded CAS-less
// UPDATE, trade-off O5A):
func (s *Store) GetFresh(ctx context.Context, id string, touchEvery time.Duration) (Session, error) {
	t, ok := issuer.TenantFromContext(ctx)
	if !ok {
		return Session{}, errors.New("session: tenant not in context")
	}
	tx, err := tenancy.Begin(ctx, s.pool, t)
	if err != nil {
		return Session{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var sess Session
	var endedAt *time.Time
	var endReason *string
	err = tx.QueryRow(ctx, `
SELECT id, subject, active, version, issued_at, authenticated_at, last_active_at, idle_expires_at, expires_at,
       ended_at, end_reason, aal, COALESCE(acr,''), amr, auth_method
FROM authn.sessions
WHERE tenant_id=$1 AND id=$2`, t.ID, id).
		Scan(&sess.ID, &sess.Subject, &sess.Active, &sess.Version, &sess.CreatedAt, &sess.AuthTime, &sess.LastActiveAt,
			&sess.IdleExpiresAt, &sess.ExpiresAt, &endedAt, &endReason, &sess.AAL, &sess.ACR, &sess.AMR, &sess.AuthMethod)
	if err != nil {
		return Session{}, err // pgx.ErrNoRows passes through as Get does
	}
	sess.EndedAt = endedAt
	sess.EndReason = endReason
	if touchEvery > 0 && time.Since(sess.LastActiveAt) >= touchEvery {
		idle := s.idleTTL(ctx).Seconds()
		if _, err := tx.Exec(ctx, `
UPDATE authn.sessions
SET last_active_at=$1::timestamptz,
    idle_expires_at=CASE WHEN $2::float8 > 0
                         THEN LEAST($1::timestamptz + make_interval(secs => $2::float8), expires_at)
                         ELSE expires_at END,
    version=version+1
WHERE tenant_id=$3 AND id=$4`, s.now(), idle, t.ID, id); err != nil {
			// touch fault ⇒ logged, session still valid (D7)
			_ = tx.Rollback(ctx)
			return sess, nil
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return Session{}, err
	}
	return sess, nil
}

// Reauthenticate — RETURNING subject (End's pattern) so the audit can name the
// actor; 0 rows ⇒ error; payload marshalled (action is client-supplied input —
// never string-concatenated into JSON).
func (s *Store) Reauthenticate(ctx context.Context, id, action string) error {
	t, ok := issuer.TenantFromContext(ctx)
	if !ok {
		return errors.New("session: tenant not in context")
	}
	tx, err := tenancy.Begin(ctx, s.pool, t)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var subject string
	err = tx.QueryRow(ctx, `
UPDATE authn.sessions SET authenticated_at=$1::timestamptz, version=version+1
WHERE tenant_id=$2 AND id=$3 AND active=true AND ended_at IS NULL RETURNING subject`,
		s.now(), t.ID, id).Scan(&subject)
	if errors.Is(err, pgx.ErrNoRows) {
		return errors.New("session: no live session to reauthenticate")
	}
	if err != nil {
		return err
	}
	entry, err := s.newEntry(ctx, t, subject, "authn.session.step_up", id)
	if err != nil {
		return err
	}
	payload, err := json.Marshal(map[string]string{"action": action})
	if err != nil {
		return err
	}
	entry.Payload = payload
	if err := s.audit.RecordAudit(ctx, tx, entry); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// EndSession — End already audits authn.session.ended in-tx and treats
// ErrNoRows (absent/already ended) as nil, so this is Begin + End + Commit.
func (s *Store) EndSession(ctx context.Context, id, reason string) error {
	t, ok := issuer.TenantFromContext(ctx)
	if !ok {
		return errors.New("session: tenant not in context")
	}
	tx, err := tenancy.Begin(ctx, s.pool, t)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := s.End(ctx, tx, id, reason); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
```

- The slide UPDATE is deliberately **unguarded** (two concurrent slides differ by ~0 s; CAS adds a
  retry path for no gain — recorded trade-off O5A); the 60 s throttle already bounds write rate.
- Audit entries use `store.go`'s existing `newEntry(ctx, t, subject, action, entity)` helper
  (`store.go:370` is the `End` precedent; `auditEnded` at `:435-439` is the payload precedent),
  metadata-only — `Reauthenticate`'s payload is `{"action":"…"}` via `json.Marshal`.

### 5.4 `modules/authn/internal/opstorage` (modify)

1. `opstorage/authrequest.go:287` (`Storage.SetAuthRequestAuthorized`) returns `(session.Session,
   error)` — the `sess` the method already builds; `(session.Session{}, err)` on every error path.
   **Full ripple (grep-verified, R7)** — the compiler finds all of it:
   - consumer interfaces (4): `flows/interfaces.go:49`, `webauthn/handler.go:26`,
     `saml/handlers.go:53`, `loginstub/handler.go:36`;
   - production call sites (4): `flows/consent.go:145` (§5.5), `webauthn/flows.go:418` and
     `saml/handlers.go:373` (§5.5a — both now also write the cookie), `loginstub/handler.go:102`
     (error path only — no cookie, D21);
   - test fakes (3): `flows/signin_test.go:138`, `webauthn/ceremony_integration_test.go:54`,
     `saml/saml_integration_test.go:259` (+ its delegating call at `:263`);
   - test call sites adopting `if _, err :=` (6): `opstorage/session_linkage_integration_test.go:161,313,353`,
     `signin_integration_test.go:225`, `strategy_integration_test.go:86`,
     `rotate_integration_test.go:75` (`flows/consent_test.go:164` asserts the call count only —
     unaffected);
   - **plus one package-private change the seam ripple cannot enumerate**: `saml.completeIDPInitiated`
     gains a `session.Session` return so its caller can write the cookie (`handlers.go:362-371`;
     §5.5a row 4).
2. `SignInStep` (`signin.go:53`) gains `RememberSession *bool`; `SignInState` (`signin.go:28`)
   gains `RememberSession bool`; `SignInState`'s SELECT adds `remember_session`;
   `UpdateSignIn`'s dynamic SET includes it when non-nil.
3. Test fakes implementing `flows.SignInStore` are updated for the new signature + field.

### 5.5 `modules/authn/internal/flows` — cookie at finalize, A2 checkbox

**`consent.go` `finalize` (site 1 of 4 — the OIDC credential path; the other three are §5.5a):**

```go
sess, err := h.deps.SignIn.SetAuthRequestAuthorized(r.Context(), tenant, st.ID, st.Subject,
	amr, acr, aal, authTime, h.deviceInput(r))
if errors.Is(err, opstorage.ErrAuthRequestNotFound) {
	err = nil // D29 replay: the first tab's response already set the cookie
}
if err != nil { /* existing error path */ }
// ... existing commit / audit ...
if sess.ID != "" { // D6/D8
	maxAge := time.Duration(0)
	if st.RememberSession {
		if d := time.Until(sess.ExpiresAt); d > time.Second {
			maxAge = d
		}
	}
	session.WriteCookie(w, r, session.SessionCookieName(r.Context(), !h.deps.Insecure), sess.ID, maxAge, !h.deps.Insecure)
}
http.Redirect(w, r, h.deps.Callback(r.Context(), id), http.StatusSeeOther)
```

(Cookie header set **before** `Redirect` writes the response — `WriteCookie` only appends a header.
Name carries the D2 secure flag: `SessionCookieName(ctx, secure)` with `secure = !h.deps.Insecure`.)

**A2 checkbox → server-side flag (`signin.go` `loginPOST`, credential-success branch — the patch
is inserted directly above the existing `SetSignInProof` call, after `Credentials.VerifyPassword`
returned the subject):**

```go
if r.FormValue("remember") == "1" { // D9 — opt-in only; unchecked writes nothing
	v := true
	if err := h.deps.SignIn.UpdateSignIn(r.Context(), tenant, st.ID,
		opstorage.SignInStep{RememberSession: &v}); err != nil {
		h.deps.Log.ErrorContext(r.Context(), "flows: remember_session patch failed", "error", err)
		// non-fatal: the preference degrades to a browser-session cookie (safe direction)
	}
}
```

**`libs/ui` A2 data:** `LoginPage` (`pages.go:7`) gains `RememberOptIn bool` (rendered only when
`Step == "credential"`); `templates/pages/login.html` renders `{{template "a-checkbox" ...}}` with
`Name: "remember"`, `Value: "1"`, unchecked, label **"Stay signed in on this device"**, fixed help
copy + shared-device hint (v1 constant; tenant text key deferred M5.1 — same pattern as
`authn.login.identifier_label`).

### 5.5a Cookie at the other three completion sites (D21 — defect #11)

Each site writes the cookie on the response that completes the session — **after the session row
exists and its tx has committed**, before the response is written. Remember-persistence (D8) is
honored only at finalize (A2 exists only on the OIDC credential step) ⇒ `maxAge = 0`
(browser-session cookie) everywhere here.

| # | Site | Where | Write |
| --- | --- | --- | --- |
| 2 | webauthn `loginFinish` | `webauthn/flows.go:418` — after the widened `SetAuthRequestAuthorized` returns `sess` (its tx is committed by the seam), before the JSON `{"redirect": …}` response | `if sess.ID != "" { session.WriteCookie(w, r, session.SessionCookieName(ctx, !h.deps.Insecure), sess.ID, 0, !h.deps.Insecure) }` |
| 3 | SAML SP ACS | `saml/handlers.go:373` — after the widened call (seam commits), before the 302 to `Callback` (`:393`) | same write with saml's `!h.deps.Insecure` |
| 4 | SAML IdP-initiated | **caller** at `saml/handlers.go:362-371`: `completeIDPInitiated` gains a `session.Session` return (`(session.Session, error)` — `sess` is local to the helper today, `:405`, and the helper has no `w`), the cookie is written in the caller **after `err == nil`** (the helper commits at `:426` before returning) and **before** the 303 at `:369` | same write |

- **`completeIDPInitiated` is the one signature change the seam ripple does *not* enumerate** —
  it is package-private, so the compiler finds its single caller but the doc must name it (it is
  named here and in §5.4). Never write the cookie inside the helper before `tx.Commit`.
- **Deps:** `webauthn.Deps` and `saml.Deps` each gain `Insecure bool`; wired in `authn.go` with
  `Insecure: cfg.Insecure` at the saml construction (`:191-206`) and the webauthn construction
  (`:244-259`).
- **`loginstub` (`loginstub/handler.go:102`) writes no cookie** — the stub only mounts when Flows
  is not (`mount.go:82-91`), i.e. dev posture; recorded, not built (D21).
- Both saml and webauthn widen `SetAuthRequestAuthorized` per §5.4 — the cookie needs the `sess`
  the seam now returns; zero extra reads.
- Tests: **I21** (below) pins all four sites.

### 5.6 `modules/authn/internal/flows/account.go` (new) — gate, dispatch, landing, render

```go
// handleAccount gates and dispatches the account centre (033 D10). It replaces
// handler.go:193 (the 501) entirely. With DenyAllSessions.Resolve returning
// (nil, nil) (D5), an unwired harness reaches the 302 below — never a 500 (I20).
func (h *handler) handleAccount(w http.ResponseWriter, r *http.Request) {
	sess, err := h.deps.Sessions.Resolve(r)
	if err != nil { // store fault — deny, logged
		h.deps.Log.ErrorContext(r.Context(), "flows: session resolve failed", "error", err)
		h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
		return
	}
	if sess == nil { // D22 unchanged (L1)
		prefix := issuer.PathPrefixFromContext(r.Context())
		http.Redirect(w, r, prefix+"/error?error=login_required&error_description=Sign%20in%20first.", http.StatusFound)
		return
	}
	rest := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/account"), "/")
	switch rest {
	case "":
		h.accountHome(w, r, sess)
	case "/authenticator":
		h.handleAuthenticator(w, r, sess)   // B6 — method switch inside
	case "/backup-codes":
		h.handleBackupCodes(w, r, sess)     // B7 — method switch inside
	default:
		httperr.Write(w, http.StatusNotFound, "not_found", "Page not found.")
	}
}

// accountPage renders into the account shell with the SHIPPED nav items (D11).
// accountNavItems() is the single list of routes that exist today; 032e appends.
func (h *handler) accountPage(w http.ResponseWriter, r *http.Request, name, title, current string, data any) error {
	eff, _ := tenantconfig.EffectiveFromContext(r.Context())
	brand, err := ui.BrandingFrom(eff)
	if err != nil { return err }
	prefix := issuer.PathPrefixFromContext(r.Context())
	return ui.Render(w, "shell-account", name, ui.Page{
		Title: title, Branding: brand, Nonce: ui.NonceFromContext(r.Context()), Data: data,
		Nav: ui.NavState{Base: prefix, Current: current, Items: accountNavItems()},
	})
}

func accountNavItems() []ui.NavItem {
	return []ui.NavItem{
		{Label: "Overview", Path: "/account"},
		{Label: "Authenticator app", Path: "/account/authenticator"},
		{Label: "Backup codes", Path: "/account/backup-codes"},
	}
}
```

**Landing** (`accountHome`): `h1 "Your account"`, one `a-panel` per shipped non-overview page
(Authenticator app, Backup codes) linking there, header identity line ("Signed in as …" — from
`sess.Subject`? **no**: subject is a user id, not a display string; v1 shows no identity text
beyond the header dropdown, L5 recorded), footer "Need help? Contact your administrator."
No status queries (rule 10 — the real cards live on B6/B7).

`WithCurrentSessionID` is **not** set here — no `033` reader (rule 10); `032e` B8 adds it.

### 5.7 Step-up — `stepup.go` rewrite + `reauth.go` (new)

`POST /reauth` is already dispatched (`handler.go:90` → `handleReauth`); **`reauth.go` replaces the
existing 501 stub** (`handler.go:166-168`) — the router is untouched.

**`stepup.go` (the AAL semantics are rewritten in place):**

```go
// stepUpFreshness is how recent the last authentication must be before a
// sensitive action proceeds without re-auth (033 D12). Constant in v1 — the
// D017 per-action policy lands later (Q2).
const stepUpFreshness = 5 * time.Minute

// The ten action constants above (ActionPasswordChange, ActionEmailPhoneChange,
// ActionPasskeyAdd, ActionPasskeyRemove, ActionTOTPSetup, ActionTOTPDisable,
// ActionBackupCodesRegen, ActionConnectedAppsRevoke, ActionAccountDeactivate,
// ActionAccountDelete) stay as-is — no redeclaration. stepUpTitles gets a row
// per action as its consumer ships (032e appends for A13's full set).

// Check reports whether action requires re-authentication.
// Deny-closed: nil session, zero AuthTime, or unknown action ⇒ true.
// Recency of the LAST authentication is the only satisfier (AAL is not a
// shortcut — CVE-2026-97176: a carried-over level must not satisfy a stricter
// request; also fixes the AAL1 infinite-step-up loop, §0.1 #8).
// BEHAVIOUR CHANGE vs stepup.go today: known actions drop the AAL>=2 shortcut
// for recency, and the default branch flips from false to true (deny-closed).
// Nothing calls Check today (grep-proven, §0.1 #8), so no live behaviour moves.
func (DefaultStepUpChecker) Check(ctx context.Context, t tenancy.Tenant, s *session.Session, action string) (bool, error) {
	if s == nil || s.AuthTime.IsZero() { return true, nil }
	switch action {
	case ActionPasswordChange, ActionEmailPhoneChange, ActionPasskeyAdd,
		ActionPasskeyRemove, ActionTOTPSetup, ActionTOTPDisable,
		ActionBackupCodesRegen, ActionConnectedAppsRevoke,
		ActionAccountDeactivate, ActionAccountDelete: // all ten existing constants
		return time.Since(s.AuthTime) > stepUpFreshness, nil
	default:
		return true, nil // unknown ⇒ require step-up
	}
}
```

**`reauth.go` (new) — `POST /reauth` only (GET ⇒ 405):**

```go
func (h *handler) handleReauth(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost { h.terminalError(w, r, http.StatusMethodNotAllowed, "invalid_request", "Method not allowed."); return }
	if !sameOrigin(r) { h.terminalError(w, r, http.StatusForbidden, "access_denied", "Request blocked."); return }
	sess, err := h.deps.Sessions.Resolve(r)
	if err != nil { /* store fault: log + terminalError 500 (tryAgain) */ return }
	if sess == nil { // D22: error page, no exit
		prefix := issuer.PathPrefixFromContext(r.Context())
		http.Redirect(w, r, prefix+"/error?error=login_required&error_description=Sign%20in%20first.", http.StatusFound)
		return
	}
	// action/resume validated BEFORE anything spends budget or verifies (D13):
	action, resume := r.FormValue("action"), r.FormValue("resume")
	if stepUpTitles[action] == "" || !validResume(resume) {
		httperr.Write(w, http.StatusNotFound, "not_found", "Page not found.")
		return
	}
	tenant, _ := issuer.TenantFromContext(r.Context())
	if !h.reauthLimiterAllow(w, r, tenant.ID, sess.Subject) { return } // 10/5 min, key tenant‖subject
	// D23/O15-A: verify by the KNOWN subject — never resolve an identifier here.
	err = h.deps.Credentials.VerifyPasswordForSubject(r.Context(), tenant.ID, sess.Subject, r.FormValue("password"))
	if err != nil && !errors.Is(err, directorycontract.ErrInvalidCredentials) {
		// Directory outage (D27 posture, signin.go:295-300): NEVER folded into
		// invalid_credentials — log + 500.
		h.deps.Log.ErrorContext(r.Context(), "flows: reauth verification failed", "error", err)
		h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
		return
	}
	if err != nil {
		// uniform failure (S1a): PRG back with reauth_error=1 — NEVER distinguish
		// wrong-password / no-credential / inactive (D32 posture, P2).
		h.renderStepUpError(w, r, action, resume)
		return
	}
	if err := h.deps.Sessions.Reauthenticate(r.Context(), sess.ID, action); err != nil { /* 500 */ return }
	http.Redirect(w, r, publicPath(r, resume, "stepup=done"), http.StatusSeeOther)
}
```

`resume` is validated by `validResume` (**D15**) before use:

```go
// validResume: tenant-relative account path only — no scheme, no host, no
// backslash, no "..", must be "/account" or "/account/…".
func validResume(p string) bool {
	if p != "/account" && !strings.HasPrefix(p, "/account/") { return false }
	u, err := url.Parse(p)
	if err != nil || u.Scheme != "" || u.Host != "" || strings.Contains(p, `\`) { return false }
	return path.Clean(p) == p
}
```

**`renderStepUpError` (D14's failure path — PRG, never a rendered error on the POST):**

```go
// renderStepUpError redirects back to the interrupted page with the modal
// re-openable and a fixed generic alert. Invalid action/resume ⇒ 404 (same
// gate as the main path — an unvalidated target is never a redirect target).
func (h *handler) renderStepUpError(w http.ResponseWriter, r *http.Request, action, resume string) {
	if stepUpTitles[action] == "" || !validResume(resume) {
		httperr.Write(w, http.StatusNotFound, "not_found", "Page not found.")
		return
	}
	http.Redirect(w, r, publicPath(r, resume, "stepup="+url.QueryEscape(action)+"&reauth_error=1"), http.StatusSeeOther)
}
```

**`ReauthLimiter` (D13):** a new **`Deps.ReauthLimiter limiter`** seam (the same interface as
`LoginLimiter`/`MFALimiter`), defaulted in `Handler()` beside them
(`deps.ReauthLimiter = ratelimit.NewRateLimiter(loginRateLimit, loginRateWindow)` — same 10/5-min
constants). Because it is a **separate limiter instance**, its key space is its own: key =
`tenant‖subject`, no `|reauth|` marker needed (login's identifier budgets are untouched by
construction). Helper mirrors `mfaLimiterAllow` (`mfa.go:394`):

```go
// reauthLimiterAllow: 429 + Retry-After when the subject spends more than
// loginRateLimit POSTs in loginRateWindow — key tenant‖subject.
func (h *handler) reauthLimiterAllow(w http.ResponseWriter, r *http.Request, tenantID, subject string) bool
```

**Modal rendering (D14):** the B6/B7 GET reads `?stepup=` (and `?reauth_error=1`) and maps through
a fixed table:

```go
var stepUpTitles = map[string]string{ // action ⇒ A13 header copy (021c Q12: names the action)
	// 032e appends rows for the actions it wires (A13 full set).
	ActionTOTPDisable:      "before removing your authenticator app",
	ActionBackupCodesRegen: "before regenerating your backup codes",
	ActionTOTPSetup:        "before adding your authenticator app", // appended by `032ed` §18 Q5 = A
}
```

> **Built note (`032ed`, 2026-11-19) — the delegated row and the gate.** The row above is the one
> this section delegated (*"`032e` appends rows for the actions it wires"*), and
> `authenticatorVerifyPOST` now carries the `StepUp.Check(ActionTOTPSetup)` gate its sibling
> `authenticatorRemovePOST` already had (`account_authenticator.go:188-196`, mirroring the passkey
> gates at `account_passkeys.go:227/:348`) — both halves are mandatory, because `stepup.go:108`
> drops any action whose title row is empty (`032ed` §18 Q5, closing `032ec` §14 C4). The rest of
> the A13 set landed with its consumers since this doc shipped: `032ec` appended
> `ActionPasswordChange`, `ActionEmailPhoneChange`, `ActionPasskeyAdd`, `ActionPasskeyRemove`;
> `032ed` appended `ActionSessionsRevokeAll`, `ActionConnectedAppsRevoke`,
> `ActionAccountDeactivate` and `ActionAccountDelete` (title only, no caller — `032ed` §15 C5).
> The built map (`stepup.go:40-51`) carries eleven rows.

Unknown/absent key ⇒ no modal (never reflected). `reauth_error=1` **with** a known `stepup` key ⇒
the modal renders open **plus** one `a-alert`/`a-inline-error` with the fixed copy
"That didn't work. Check your password and try again." (no field echo, no reason). Modal body = a
real form: `POST /reauth` · hidden `action` · hidden `resume` = server-known `r.URL.Path`
(tenant-relative — composed by us, then re-validated at `/reauth` anyway) · password field
(`a-form` row, `autofocus`) · primary Confirm · Cancel (`method="dialog"` close). Rendered via
`{{template "a-modal" ...}}` with `.Open: true` (§5.11 partial amendment). On `?stepup=done` the
page shows an `a-alert` success "Confirmed. Continue your action." — the user re-clicks; the fresh
`Check` passes.

**Seam change for the password check (D23/O15-A) — three files plus fakes:**

- `modules/authn/internal/flows/interfaces.go:38` — `CredentialVerifier` gains
  `VerifyPasswordForSubject(ctx context.Context, tenantID, subject, password string) error`
  (comment: satisfied by `directorycontract.CredentialVerifier`).
- `modules/directory/contract/credentials.go:21` — same method on the directory contract
  (doc comment: uniform `ErrInvalidCredentials` for wrong-password **and** inactive/unknown
  subject; equalized like `VerifyPassword`).
- `modules/directory/internal/loginverify/verify.go` — implementation: resolve the user by id
  (not identifier), ACTIVE status gate, `credentials.Store.Verify`, equalize on every failure
  class; `ErrNoCredential` maps to the same sentinel.
- Test fakes: `flows/signin_test.go` `fakeCreds` gains the method (any fake implementing the
  interface fails to compile otherwise — the compiler enumerates the rest).

### 5.8 `account_authenticator.go` (new) — B6

```go
func (h *handler) handleAuthenticator(w http.ResponseWriter, r *http.Request, sess *session.Session) {
	switch r.Method {
	case http.MethodGet:  h.authenticatorGET(w, r, sess)
	case http.MethodPost:
		if !sameOrigin(r) { h.terminalError(w, r, http.StatusForbidden, "access_denied", "Request blocked."); return }
		switch r.FormValue("action") {
		case "verify":  // ConfirmEnrolment → PRG ?done=enrolled (guide to B7)
		case "remove":  // step-up gate → guard → DeleteTOTP → PRG ?done=removed
		default:        // 400
		}
	default: // 405
	}
}
```

- **GET states**: `?setup=on` → wizard (`a-qr` + manual key + verify form) — the GET calls
  `BeginEnrolment`, which is **create-if-absent and refresh-stable** (`ON CONFLICT DO NOTHING`,
  `mfa/postgres.go:58-73` — the exact shipped A9a pattern, `mfa.go:186-187`: a cold GET may create
  the pending row, repeated GETs never rotate the QR; a separate `POST start` action was drafted
  and **dropped during the grill as redundant**); `?done=enrolled|removed`, `?error=last_factor`,
  `?stepup=…` as above; else status card.
- **Status card**: `a-panel` — "Authenticator app · ● on/off · since <verified_at>" from
  `mfa.TOTPStatus`; `pol.TOTPEnabled == false` ⇒ "not available for this tenant" state, no CTA.
- **Remove gate order (D16)**: `StepUp.Check(ActionTOTPDisable)` — `err != nil` ⇒ log + 500
  (deny, D12); true ⇒ 303 `?stepup=totp_disable`; else lock-out guard
  (`pol.Required && status.Enabled && !hasBackupCodes` ⇒ PRG `?error=last_factor`
  → alert "Generate backup codes first." + link to B7 — Replace remains available so this is not a
  trap); else `DeleteTOTP` → PRG `?done=removed` + `a-alert` with a "Set up again" CTA. Any seam
  fault on this page (status/guard reads too) ⇒ log + 500, the house pattern (`mfa.go:336-338`).
- **Seam widening** (`flows/interfaces.go` `MFA`):

```go
// TOTPStatus reports the enrolment state (033 B6).
TOTPStatus(ctx context.Context, t tenancy.Tenant, subject string) (mfa.TOTPStatus, error)
// DeleteTOTP removes the subject's TOTP row (verified or pending) in-tx with
// the authn.mfa.removed audit. Idempotent: absent row ⇒ nil.
DeleteTOTP(ctx context.Context, t tenancy.Tenant, subject string) error
// RememberToken mints the remember-device envelope (033 D18). remember_seconds
// <= 0 ⇒ ("", 0, nil) — policy disabled, never issued.
RememberToken(ctx context.Context, t tenancy.Tenant, subject string) (value string, maxAge time.Duration, err error)
// RememberUsed checks the envelope for subject and, when valid, records
// authn.mfa.remember_device_used in-tx. Invalid/expired/mismatched/policy-off ⇒ false.
RememberUsed(ctx context.Context, t tenancy.Tenant, subject, value string) bool
```

(Existing six methods unchanged — `BackupCodesSaved` below joins too.)

### 5.9 `account_backupcodes.go` (new) — B7

Mirrors the shipped A10 template's three-branch shape (`libs/ui/templates/pages/backup-codes.html`)
— **the same `backup-codes` page define is reused** (it is data-driven; only `Data.Action` and the
shell differ), plus a status line.

```go
func (h *handler) handleBackupCodes(w http.ResponseWriter, r *http.Request, sess *session.Session) {
	switch r.Method {
	case http.MethodGet: // pure read (D17 / 032d O12-A)
		// HasBackupCodes → generated? ; BackupCodesSaved → saved?
		// none → empty state + Generate CTA (no step-up)
		// generated → status ("generated · saved: yes/no") + Regenerate + Done(ack)
	case http.MethodPost:
		if !sameOrigin(r) { h.terminalError(w, r, http.StatusForbidden, "access_denied", "Request blocked."); return }
		switch r.FormValue("action") {
		case "generate":  // IssueBackupCodes → render codes grid DIRECTLY (display-once F11)
		case "regenerate":// StepUp.Check(ActionBackupCodesRegen): err ⇒ log + 500 (deny, D12);
		                // true → 303 ?stepup=… ; false → IssueBackupCodes → grid
		case "done":      // requires r.PostFormValue("ack") == "on" (A10 done-gate parity,
		                  // mfa.go:333) → AckBackupCodes → PRG (status flips to saved: yes);
		                  // no ack ⇒ re-render the page with the "Tick the box…" field error
		default:          // 400
		}
	}
}
```

- **Count** = `mfa.backup_codes.count` policy (default 10) — the grid renders `count` rows
  (**O13/Q4**; `022b` annotation in §13).
- **"Terminate other sessions"** slot: skipped — B8 owns it (`032e`).
- **A10 coherence**: the login-flow A10 `done` handler (`flows/mfa.go` `enrolCodesPOST`) also calls
  `AckBackupCodes` (one line) so an acknowledgement during enrolment shows on B7 (§5.9 note,
  `032d` §13 record).
- **Seam additions**: `BackupCodesSaved(ctx, t, subject) (bool, error)` and
  `AckBackupCodes(ctx, t, subject) error` on `flows.MFA` + `mfa.Service` (store op: `UPDATE
  authn.backup_codes SET acknowledged_at=now() WHERE tenant_id=$1 AND user_id=$2 AND used_at IS
  NULL AND acknowledged_at IS NULL` — idempotent, no audit, presentation state only, §3 rationale).

### 5.10 `mfa` package — policy field, status/delete, remember envelope

Files touched: `policy.go` (field + decode), `store.go` (**the `Store` interface gains the four
new methods** — its header comment already carries the `tenancy.Begin` + in-tx-audit contract the
new statements inherit, P1), `postgres.go` (the statements below), `service.go` (service methods
+ `Policy` plumbing), `remember.go` (new). Test fakes: **`service_test.go` `fakeStore` (:72)**
gains the new methods — the compiler enumerates every implementer.

**`policy.go`:** `Policy` gains `RememberSeconds int`; `FromEffective` decodes `KeyRememberSeconds`
via the existing `DecodeInt` registry entry (default `defaultRememberSeconds = 28800`, range
0..604800 — the row/validator already shipped in `032d`; this closes the deliberate dead-config
gap per §8 Q3).

**`postgres.go` / `service.go` (verbatim statements — every one inside `tenancy.Begin`, audit via
the existing `recordPayload` helper):**

```go
type TOTPStatus struct { Enabled bool; VerifiedAt *time.Time }

// GetTOTPStatus reads verified_at; no row ⇒ (TOTPStatus{}, nil) — off (the
// pending-but-unverified row also reads as off; ?setup=on reuses it via
// BeginEnrolment's ON CONFLICT DO NOTHING).
func (s *PostgresStore) GetTOTPStatus(ctx context.Context, t tenancy.Tenant, userID string) (TOTPStatus, error) {
	// tx := tenancy.Begin(ctx, s.pool, t)  … commit …
	// var verifiedAt *time.Time
	// err = tx.QueryRow(ctx, `
	// SELECT verified_at FROM authn.totp_secrets
	// WHERE tenant_id = $1 AND user_id = $2`, t.ID, userID).Scan(&verifiedAt)
	// errors.Is(err, pgx.ErrNoRows) ⇒ (TOTPStatus{}, nil)
	// ⇒ TOTPStatus{Enabled: verifiedAt != nil, VerifiedAt: verifiedAt}, nil
}

// DeleteTOTP removes the row with the authn.mfa.removed audit in ONE tx;
// absent row ⇒ nil and NO audit (End's "audit only a real transition" rule).
func (s *PostgresStore) DeleteTOTP(ctx context.Context, t tenancy.Tenant, userID string) error {
	// tx := tenancy.Begin …
	// tag, err := tx.Exec(ctx, `
	// DELETE FROM authn.totp_secrets WHERE tenant_id = $1 AND user_id = $2`, t.ID, userID)
	// tag.RowsAffected() == 0 ⇒ return nil   (idempotent, no audit)
	// s.recordPayload(ctx, tx, t, userID, "authn.mfa.removed", map[string]any{"method": "totp"})
	// tx.Commit(ctx)
}

// BackupCodesSaved: the ACTIVE set exists and every active row is acked.
// (Generated-but-unacked ⇒ false; empty ⇒ false — B7 pairs it with
// HasBackupCodes for the "generated?" half.)
func (s *PostgresStore) BackupCodesSaved(ctx context.Context, t tenancy.Tenant, userID string) (bool, error) {
	// tx := tenancy.Begin …
	// err = tx.QueryRow(ctx, `
	// SELECT count(*) > 0 AND count(*) = count(acknowledged_at)
	// FROM authn.backup_codes
	// WHERE tenant_id = $1 AND user_id = $2 AND used_at IS NULL`, t.ID, userID).Scan(&saved)
	// ⇒ saved, nil   (read-only — commit; no audit)
}

// AckBackupCodes acks the surviving active rows (idempotent, no audit —
// presentation state, §3 rationale). SQL already stated in §5.9.
func (s *PostgresStore) AckBackupCodes(ctx context.Context, t tenancy.Tenant, userID string) error {
	// tx := tenancy.Begin …
	// tx.Exec(ctx, `
	// UPDATE authn.backup_codes SET acknowledged_at = now()
	// WHERE tenant_id = $1 AND user_id = $2 AND used_at IS NULL AND acknowledged_at IS NULL`,
	// t.ID, userID)   — 0 rows is fine (already acked / none active)
	// tx.Commit(ctx)
}
```

Service methods (`TOTPStatus`, `DeleteTOTP`, `BackupCodesSaved`, `AckBackupCodes`) delegate to the
store with the same signatures flows' `MFA` seam declares (§5.8/§5.9) — one tx each, no pooling.

**`remember.go` (new):**

```go
// RememberToken mints "v1.<exp>.<b64url(mac)>" (033 D18).
// mac = HMAC-SHA256(s.master, "remember|"+tenantID+"|"+subject+"|"+exp) — the
// Service's EXISTING `master keystore.MasterKey` (service.go:43, wired from
// cfg.SigningKeyMaster at authn.go:219): no new env, no new key.
// remember_seconds <= 0 ⇒ ("", 0, nil). Also records
// authn.mfa.remember_device_issued {"seconds":N} in an audit-only tx
// (the existing pool pattern from Service.Verify).
func (s *Service) RememberToken(ctx context.Context, t tenancy.Tenant, subject string) (string, time.Duration, error)

// RememberUsed parses, checks exp against now, recomputes the mac FOR THIS
// SUBJECT (constant-time via hmac.Equal) and policy remember_seconds > 0.
// Valid ⇒ records authn.mfa.remember_device_used {} and returns true. If that
// audit write FAILS ⇒ returns false (deny-closed: an MFA skip never goes
// unrecorded — the user is simply challenged again). Anything else ⇒ false.
// Never logs the value.
func (s *Service) RememberUsed(ctx context.Context, t tenancy.Tenant, subject, value string) bool
```

**A4 checkbox (`021a` amendment):** `MFAChallengePage` (`libs/ui/pages.go`) gains
`RememberOptIn bool` + `RememberHours int` (from `RememberSeconds/3600`, rounded up; rendered only
when `> 0`); `templates/pages/mfa-challenge.html` renders a-checkbox
"Remember this device" / help "Skip this check on this device for up to N hours."
`mfaPOST` (A4 success branch, after `Verify` returns nil):

```go
if r.FormValue("remember") == "1" {
	v, maxAge, err := h.deps.MFA.RememberToken(r.Context(), tenant, st.Subject)
	if err != nil {
		// logged; login continues without the cookie (never blocks sign-in)
		h.deps.Log.ErrorContext(r.Context(), "flows: remember-device issue failed", "error", err)
	} else if v != "" {
		session.WriteCookie(w, r, session.RememberCookieNameFor(r.Context(), !h.deps.Insecure), v, maxAge, !h.deps.Insecure)
	}
}
```

**Interposition skip (`signin.go` ~line 266 — challenge paths otherwise untouched, D11):**

```go
if enrolled {
	if h.mfaRemembered(r, tenant, subject) {
		proof.NextStep = "consent" // remembered device: skip ONLY the challenge (D18)
	} else {
		proof.NextStep = "mfa"
	}
} else {
	proof.NextStep = "enrol_totp" // D2 interposition — remember NEVER skips enrolment
}
```

```go
// mfaRemembered: cookie → value → MFA.RememberUsed (subject-bound, policy-gated).
// No cookie / nil seam ⇒ false (deny-closed). AAL/amr/acr are NOT touched — a
// remembered login is honestly AAL1 (§0.1/D18, CVE-2026-97176).
func (h *handler) mfaRemembered(r *http.Request, t tenancy.Tenant, subject string) bool {
	v, ok := session.CookieValue(r, session.RememberCookieNameFor(r.Context(), !h.deps.Insecure))
	if !ok || h.deps.MFA == nil { return false }
	return h.deps.MFA.RememberUsed(r.Context(), t, subject, v)
}
```

### 5.11 `libs/ui` amendments

1. **`template.go`:** `NavState` gains `Items []NavItem`; new `type NavItem struct { Label, Path string }`.
2. **`templates/shell/shell-account.html`:** the ten hardcoded `<li>`s become
   `{{range .Nav.Items}}<li><a href="{{$.Nav.Base}}{{.Path}}"{{if eq $.Nav.Current .Path}} aria-current="page"{{end}}>{{.Label}}</a></li>{{end}}`
   (header dropdown unchanged). Gallery: passes no `Items` ⇒ empty sidebar — verify gallery renders.
3. **`templates/components/feedback.html`:**
   - `a-modal`: `{{if .Open}} open{{end}}` on the `<dialog>` (server-rendered open state, D14) —
     additive field, gallery unaffected.
   - `a-confirm-dialog`: optional `.Form` (form id) — when set, the confirm button renders
     `form="{{.Form}}" type="submit"` (submits the real action form natively) instead of
     `method="dialog"` close-only.
4. **`static/ui.js` `initDialogs()`:** openers with `data-a-confirm` **and** `type="submit"` get
   `preventDefault()` before `showModal()` (otherwise the form submits *and* the dialog opens).
   No-JS: the submit button posts directly — confirm dialogs are **enhancement-only**; the server
   (step-up, validation) is authoritative (the `032d` client-side-is-enhancement doctrine).
5. **Page types (`pages.go`):** `LoginPage.RememberOptIn`, `MFAChallengePage.RememberOptIn` +
   `RememberHours`; new `AccountHomePage`, `AuthenticatorPage` (`Enabled bool, Since string,
   Setup *SetupWizard{URI, Manual, Action string}, StepUp *StepUpModal{Action, Title, Resume,
   Field}`, `Notice`, `Error string`), and the B7 status fields on the reused `BackupCodesPage`
   (`Generated, Saved bool, StatusLine string`). Plain data — `libs/ui` never imports `modules/authn`.
6. **Templates (`templates/pages/`):** `account-home.html` (new), `account-authenticator.html`
   (new — status card, wizard section reusing `a-qr`, remove form with `a-confirm-dialog`
   `.Form`-wired opener, step-up `a-modal` slot, alerts), `login.html` + `mfa-challenge.html`
   checkbox lines, `backup-codes.html` status line + step-up slot.
7. **Base components (`components.go` / `templates/components/`)** — recorded as `020b`
   amendment **A7** (4)–(5): `PasswordInput.Autofocus` (the step-up modal's password row must be
   focused on open, and no-JS needs the real `autofocus` attribute); `Checkbox.Value` (the A2/A4
   remember opt-ins post `value="1"` — a checkbox with no `value` cannot post one) and
   `Checkbox.Help` (the fixed supporting copy), which renders inside a new **`.a-check-wrap`**
   column wrapper in `forms.html` with a matching rule in `components.css` (control over help,
   help indented under the label).

### 5.12 `modules/authn/internal/webauthn` — resolver adapter

```go
// sessionsFrom adapts the shared session.Resolver to webauthn's narrow seam
// (033 D5): subject + auth_time for the recent-auth window (026c §7.2).
type sessionsFrom struct{ core *session.Resolver }

func SessionsFrom(core *session.Resolver) SessionResolver { return sessionsFrom{core: core} }

func (a sessionsFrom) Resolve(ctx context.Context, r *http.Request) (string, time.Time, bool) {
	sess, err := a.core.Resolve(r) // r.Context() carries the seeded tenant (mount)
	if err != nil || sess == nil { return "", time.Time{}, false }
	return sess.Subject, sess.AuthTime, true
}
```

The existing `sessionCtx` guard (`ok == false` ⇒ 401) is unchanged — it now succeeds with a valid
cookie, so registrationBegin/Finish + list/removeCredential go live in subdomain mode.

### 5.13 `modules/authn/authn.go` — wiring (prod posture change)

```go
sessResolver := session.NewResolver(sessions, deps.Log, !cfg.Insecure) // `sessions` = *session.Store (already in scope)
flowsHandler = ui.SecurityHeaders(flows.Handler(flows.Deps{
	// ...
	Sessions:  sessResolver,     // was flows.DenyAllSessions{}   (authn.go:227)
	Insecure:  cfg.Insecure,     // new — cookie Secure flag (D1)
	StepUp:    flows.DefaultStepUpChecker{},
	// ...
}))
// webauthn (only when deriver.Enabled(), authn.go:250):
Sessions: webauthn.SessionsFrom(sessResolver),           // was webauthn.DenyAllSessions{}
```

Plus (D21): `saml.Deps` (`authn.go:191-206`) and `webauthn.Deps` (`authn.go:244-259`) each gain
`Insecure: cfg.Insecure`.

Constructor defaults (`flows/handler.go:40`, `webauthn/handler.go:100`) stay `DenyAllSessions{}` —
unwired harnesses remain deny-closed (D32 posture preserved).

`handleLogout` (`handler.go:170`) — the 501 is replaced by A14-lite (D19's explicit sequence):

```go
// GET: Resolve — fault ⇒ terminalError 500; session ⇒ render confirm (account
// shell, a-form POST /logout, names the action per A14); nil ⇒ render
// signed-out state directly (shell-auth).
// POST: sameOrigin → Resolve:
//   fault ⇒ log + 500 (NO sweep — a fault must never look like success);
//   nil   ⇒ sweep both session names → 303 ?state=signed_out (idempotent);
//   sess  ⇒ Sessions.EndSession(r.Context(), sess.ID, "logout"):
//            fault ⇒ log + 500 (NO sweep); nil ⇒ sweep → 303 ?state=signed_out.
// Sweep = ClearCookie(SessionCookieName(ctx, secure)) which expires the
// sibling too (CVE-2025-12390 — works with the cookie absent/partial).
```

> **Built note (`032ed`, 2026-11-19) — A14-lite is now A14 full.** The confirm `GET` renders the
> session-count summary (`a-session-row` over `SessionReader.ListSessions`) and two extra actions —
> `[ Sign out of other sessions ]` (`RevokeAllOthers`) and `[ Sign out everywhere ]`
> (`GlobalRevoker.RevokeAllForSubject`) — with the latency-honesty copy; `POST` takes an `action`
> parameter for the three escalating actions, each sameOrigin-checked and resolve-first exactly as
> above. Count line: *"You're signed in on N devices."*, **N=1 ⇒ *"You're signed in on
> 1 device."*** (supersedes `033`'s *"This will sign you out on this device only."* for every N —
> that sentence now survives **only** as the seam-absent/read-fault fallback; `032ed` §15 C36).
> `session_bootstrap_integration_test.go`'s N=1 assertion was updated accordingly.

### 5.14 Audit taxonomy added by this slice

| Action | When | Source | Payload (metadata only) |
| --- | --- | --- | --- |
| `authn.session.step_up` | `/reauth` success | `authn.session` | `{"action":"…"}` |
| `authn.session.ended` | `/logout` (via `EndSession` → `Store.End`) | `authn.session` | none — the store's existing `newEntry` shape (`store.go:370`); `end_reason='logout'` lives on the session row itself |
| `authn.mfa.removed` | B6 Remove | `authn.mfa` | `{"method":"totp"}` |
| `authn.mfa.remember_device_issued` | A4 opt-in success | `authn.mfa` | `{"seconds":28800}` |
| `authn.mfa.remember_device_used` | interposition skip | `authn.mfa` | `{}` |

`authn.mfa.backup_codes_issued` already covers generate **and** regenerate (`SaveBackupCodes`).
Ack writes no audit (presentation state — §3 rationale).

### 5.15 `handler` struct additions (`handler.go`)

`Deps.ReauthLimiter limiter` (new seam — defaulted in `Handler()` beside `LoginLimiter`/`MFALimiter`;
helper `reauthLimiterAllow`, §5.7); `Deps.Insecure bool`; the `flows.SessionResolver` interface
widened (D5); `Deps.MFA` widened (§5.8/§5.9). No other handler fields.

---

## 6. Test plan (enumerated — every assertion named)

### 6.1 Unit (non-test files: `session`, `flows`, `mfa`, `libs/ui`)

| # | Assertion |
| --- | --- |
| U1 | `SessionCookieName` three-way matrix (D2): path mode (prefix present) ⇒ `asmita_session` (secure or not); host mode + secure ⇒ `__Host-asmita_session`; host mode + insecure ⇒ `asmita_session`. Same matrix for `RememberCookieNameFor`. |
| U2 | `CookiePath`: `/t/acme` ⇒ `/t/acme`; `""` ⇒ `/`. |
| U3 | `WriteCookie` attrs: `HttpOnly=true`, `SameSite=Lax`, `Domain=""`, `Path` per D2, `Secure` per the passed flag, `MaxAge` 0 / >0 / <0 all set as specified. |
| U4 | `ClearCookie` emits expiry (`MaxAge<0`) for the named cookie **and** its sibling variant, same Path. |
| U5 | `validSessionID`: accepts uuid-shaped `[A-Za-z0-9-]` ≤128; rejects empty, `../`, `%2e`, spaces, >128, unicode. |
| U6 | `validResume`: accepts `/account`, `/account/authenticator`; rejects `//evil`, `/account/../../x`, `https://evil`, `/\evil`, `/accounts`, `""`, `/account?x=..` with a non-clean path. |
| U7 | `DefaultStepUpChecker`: nil session ⇒ true; zero `AuthTime` ⇒ true; unknown action ⇒ true; fresh `AuthTime` (≤5 min) ⇒ false; stale (>5 min) ⇒ true; **AAL2 + stale ⇒ true** (AAL not a shortcut — the loop fix). |
| U8 | `stepUpTitles` covers exactly the two known actions; unknown key lookup ⇒ no modal data. |
| U9 | `FromEffective` decodes `mfa.remember_seconds` (default 28800, explicit 0, explicit 604800, out-of-range falls back) — `Policy.RememberSeconds` populated. |
| U10 | `RememberToken`: `remember_seconds=0` ⇒ `("",0,nil)`; else value matches `^v1\.[0-9]+\.[A-Za-z0-9_-]+$`, `maxAge == remember_seconds`, `exp ≈ now+seconds`. |
| U11 | `RememberUsed`: valid envelope ⇒ true; tampered mac ⇒ false; wrong subject (recompute mismatch) ⇒ false; expired ⇒ false; policy flipped to 0 ⇒ false (existing cookie instantly dead); malformed ⇒ false; **audit recorder fault ⇒ false** (F10 — fail-closed: no unaudited MFA skip; injectable as a failing `AuditRecorder` fake through `NewService`). |
| U12 | `mfaRemembered`: no cookie ⇒ false; nil `MFA` seam ⇒ false. |
| U13 | `accountNavItems` contains exactly Overview/Authenticator/Backup codes and every `Path` has a matching dispatch case (guard against a nav link without a route — the dead-link test). |
| U14 | `NavState.Items` renders in `shell-account` with `aria-current` on the matching item; empty `Items` ⇒ no `<li>`s (gallery still renders). |
| U15 | `a-modal` with `Open` ⇒ `open` attribute present; without ⇒ absent (gallery unchanged). |
| U16 | `a-confirm-dialog` `.Form` set ⇒ confirm button carries `form=` + `type=submit`; unset ⇒ `method="dialog"` (existing behaviour byte-identical). |
| U17 | `LoginPage.RememberOptIn` false ⇒ no checkbox in A2 render; true ⇒ checkbox present, unchecked. Same for `MFAChallengePage` + `RememberHours` label text. |
| U18 | Lock-out guard predicate: `Required && Enabled && !hasBackupCodes` ⇒ deny; policy off ⇒ allow; codes exist ⇒ allow; TOTP off ⇒ allow. |
| U19 | `renderStepUpError`: unknown action ⇒ 404 (no redirect); invalid resume ⇒ 404; valid pair ⇒ 303 with `Location = publicPath(resume, "stepup=<action>&reauth_error=1")` — the raw `action`/`resume` never appear un-validated in a `Location`. Also: `handleReauth` rejects a non-`stepUpTitles` action with 404 **before** the limiter spends budget (D13 ordering). |

### 6.2 Integration (`cmd/asmita` + module `_integration_test.go`, DATABASE_URL trio)

| # | Assertion |
| --- | --- |
| I1 | **Migration replay**: `000011` up → down → up clean; both columns exist after up; down removes them (extend `authn_migration_integration_test.go`). |
| I2 | **Cookie at finalize**: full authorize→login→consent round-trip through a cookie jar; the jar holds `asmita_session` with `HttpOnly`+`SameSite=Lax` and **no** `Max-Age` when the A2 box is unchecked; with the box checked (`remember=1` on A2 POST) the cookie carries `Max-Age ≈ absolute TTL` and `auth_requests.remember_session = true` after finalize. |
| I3 | **Resolver positive**: with I2's cookie, `GET /t/{slug}/account` renders the landing (200, shell-account) — not the error redirect, not 501. |
| I4 | **Resolver negative matrix**: no cookie ⇒ 302 to D22 error; cookie of an ended session (`EndSession` first) ⇒ 302; expired/idle-expired row (backdate `idle_expires_at`) ⇒ 302; garbage value ⇒ 302 and **no** store error in logs; tenant A's cookie on tenant B's path ⇒ 302 (no row). |
| I5 | **Store fault ⇒ deny**: resolver with a closed pool ⇒ 500 terminal, never a rendered account page. |
| I6 | **GetFresh slide**: resolve twice >60 s apart (clock injection or `touchEvery=0` in test) ⇒ `last_active_at`/`idle_expires_at` advanced, `version` bumped; second resolve within the window ⇒ no write. |
| I7 | **Webauthn self-service unblocked**: with a valid session cookie, `POST /t/{slug}/webauthn/register/begin` … (or the list endpoint) returns 2xx where DenyAll returned 401; without a cookie ⇒ 401 (unchanged). *(Subdomain-mode wiring as the deriver allows in the harness.)* |
| I8 | **B6 round-trip**: `GET /account/authenticator` (off) → click Set up → `GET ?setup=on` (BeginEnrolment create-if-absent) shows QR+manual → `POST verify` (live TOTP code) → 303 `?done=enrolled` → status card "on · since …". |
| I9 | **B6 remove + step-up**: fresh `AuthTime` ⇒ `POST remove` deletes + PRG `?done=removed` + `authn.mfa.removed` audit row; stale `AuthTime` (backdate `authenticated_at`) ⇒ `POST remove` 303 `?stepup=totp_disable` → GET renders modal open (named copy) → `POST /reauth` wrong password ⇒ modal again with generic error (no oracle) → correct password ⇒ 303 `?stepup=done` → re-`POST remove` succeeds; `authn.session.step_up` audit row exists. |
| I10 | **Reauth hardening**: `POST /reauth` with cross-origin `Origin` ⇒ 403 (D6); GET ⇒ 405; 11th attempt in 5 min ⇒ limiter response; `resume=https://evil` ⇒ 404; action not in `stepUpTitles` ⇒ 404 (before any limiter/verify work); no session ⇒ 302 D22 error. |
| I11 | **Lock-out guard**: policy required + TOTP verified + zero active codes ⇒ `POST remove` → PRG `?error=last_factor`, row still present, alert + B7 link rendered; after `POST generate` codes on B7 ⇒ remove succeeds. |
| I12 | **B7 generate/display-once/ack**: empty → `POST generate` renders `count` (policy) codes in the response; `GET` afterwards ⇒ placeholder (never codes — F11); `POST done` → `GET` status "saved: yes"; `acknowledged_at` set on all active rows; `POST regenerate` (stale) ⇒ step-up path; (fresh) ⇒ new set, `acknowledged_at` NULL again (reset-by-replace), `authn.mfa.backup_codes_issued` audit with `{"count":N}`. |
| I13 | **A10 coherence**: login-flow A10 `POST done` ⇒ B7 later shows `saved: yes`. |
| I14 | **Remember-device skip**: A4 with `remember=1` + valid code ⇒ `asmita_mfa_remember` cookie set, `authn.mfa.remember_device_issued` audit; next login (same subject) with that cookie ⇒ step goes `consent`, **no** `mfa` page, `authn.mfa.remember_device_used` audit, session `aal=1`/`amr=["pwd"]`/`acr=urn:asmita:acr:pwd` on the created row (honesty; *as-shipped spelling — since `034b` §3.5 the value is `urn:asmita:aal1`*); different subject on same browser ⇒ challenge still shown; `remember_seconds=0` tenant ⇒ no cookie issued **and** existing cookie does not skip; cookie present but subject unenrolled ⇒ `enrol_totp` (never skipped). |
| I15 | **Logout**: `GET /logout` with a session ⇒ confirm render; without ⇒ signed-out render directly; `POST /logout` (sameOrigin) ⇒ session row `active=false, end_reason='logout'`, `authn.session.ended` audit, **both** cookie names expired in the response, 303 `?state=signed_out` renders signed-out state in shell-auth; repeat POST without cookie ⇒ same 303 (idempotent, cookie-independent). |
| I16 | **Nav correctness**: every `href` in the rendered shell-account response resolves (follow each → 200, not 404/501) — the dead-link regression test for D11. |
| I17 | **CSRF sweep**: every new POST route (`/account/*`, `/reauth`, `/logout`) rejects missing/foreign `Origin` with 403 and accepts same-origin (matrix like `032c` I-series). |
| I18 | **No mutating GET**: `?stepup=done`, `?done=*`, `?state=signed_out` render only — assert no state change (row hashes unchanged) on those GETs; `?setup=on` **repeat** GET after enrolment began ⇒ pending row/QR unchanged (A9a create-if-absent — the first GET may create, every later one is a no-op). |
| I19 | **Audit PII boundary**: every new audit row payload parses as JSON and contains none of: code values, hashes, password, cookie values, `subject` inside payloads other than the row's own `entity/actor` columns (grep-style assertion like `032d` I11). |
| I20 | **Deny-closed defaults**: harness with `DenyAllSessions` (unwired) ⇒ `/account` 302 (via `Resolve`'s `(nil, nil)`, D5 — **not** a 500), webauthn self-service 401 — the constructor defaults still deny (D32). |
| I21 | **Cookie at all four completion sites (D21/defect #11)**: (a) OIDC finalize — covered by I2; (b) SAML SP ACS completion response carries `Set-Cookie: …asmita_session…` (saml integration fixture); (c) SAML IdP-initiated completion carries it too (the `completeIDPInitiated` return path, §5.5a row 4); (d) webauthn `loginFinish` response carries it (ceremony integration, as the harness allows — unit-httptest fallback asserting the header). All three non-finalize cookies are **browser-session** (no `Max-Age` — remember exists only on A2), and `loginstub` completion still sets none. |
| I22 | **`loginverify.VerifyPasswordForSubject` against the real store (D23 — moved from the unit table: the concrete stores are not unit-fakeable, `loginverify/verify.go:30-33`)**: correct password ⇒ nil; wrong password ⇒ `ErrInvalidCredentials`; **inactive subject ⇒ same sentinel**; no-credential subject ⇒ same sentinel; unknown-subject/id ⇒ same sentinel — one identical sentinel across all five classes (the equalize path is *exercised* on every failure class; no wall-clock assertion — timing parity is already proven non-flakily by `032a` I5/I11). Same harness as `032a` I5/I11. |

Verify commands (recorded in §11 at close):

```
PATH="$PATH:$(go env GOPATH)/bin" make check
make test-integration        # DATABASE_URL / DATABASE_URL_DIRECT / SYSTEM_DATABASE_URL set
make docs-links              # 482 → 482+ links (§13 additions)
```

---

## 7. Consequences, risks and rollback

### 7.1 Risks

| # | Risk | Mitigation |
| --- | --- | --- |
| R1 | Session fixation via cookie on a pre-auth request | The cookie is written **only at the four session-completion points** (§5.5/§5.5a — `finalize`, webauthn `loginFinish`, SAML SP, SAML IdP-initiated), always with a **fresh server-minted** id (new row / `ErrAuthRequestNotFound` ⇒ no cookie); never on a pre-auth or client-supplied id (strict mode, D3). |
| R2 | Cross-tenant cookie bleed on shared hosts | Path scoping (`/t/{slug}`) in path mode; `__Host-` in host mode when Secure (D2); inherent no-row deny across tenants (I4). |
| R3 | CSRF now that a ambient credential exists | Origin/Referer 403 unchanged and exercised on every new POST (I17); no mutating GET (I18); SameSite=Lax defence-in-depth only (O12). |
| R4 | Lock-out: last-factor removal refused | Guard fires only when policy **requires** MFA and no codes remain; Replace (no step-up) and B7 first-generate (no step-up) both stay reachable, and policy-off tenants can always remove (I11). |
| R5 | Step-up UX friction (5-min window) | Constant documented; A13 modal is one password away; D017 policy can widen it later (Q2). |
| R6 | Remember-device becomes an MFA bypass on a shared browser | Opt-in checkbox only; subject-bound MAC; TTL `remember_seconds` (default 8 h, tenant-settable to 0 = instant kill); skips the **second factor only**, never enrolment/password; audited on issue and use. |
| R7 | `SetAuthRequestAuthorized` signature ripple | Full inventory in §5.4: **4** production call sites, **4** consumer interfaces, **3** test fakes, **6** opstorage test call sites (`if err :=` → `if _, err :=`); the compiler finds them all. The "one call site" claim in the first draft was wrong (self-grill M1) — the ripple spans `flows`, `webauthn`, `saml` and `loginstub`. |
| R8 | Shell nav change breaks gallery/other shells | `Items` additive (empty ⇒ no sidebar); U14 + gallery render check. |
| R9 | A10 behaviour change (persisted ack) | One-line addition, additive column, I13 proves coherence; recorded in `032d` §13. |

### 7.2 Known limitations (carried, not hidden)

- **L1**: direct `/account` visit after session expiry dead-ends on the D22 error page (no
  standalone re-login yet) — future slice.
- **L2**: `/end_session` does not clear the cookie; the stale cookie is denied server-side and
  swept at the next `/logout` — the RP-initiated interstitial/clearing remains **pending**
  (`032ed` §18 Q1 = deferred to its own slice; no `flows` handling of `/end_session` yet).
  *Delivered since (`032ed`, S4d):* the session-count summary, the two extra logout actions
  (`[ Sign out of other sessions ]` / `[ Sign out everywhere ]`) and the latency-honesty copy —
  only the interstitial itself is still L2.
- **L3**: step-up accepts **password only**; a passkey-only subject (possible once passwordless
  login matures) cannot satisfy `/reauth` for B6/B7 — recorded; passkey alternate follows.
- **L4**: remember-device tokens are not per-device revocable (no registry) — TTL + policy-0 are
  the v1 levers; upgrading to R4's full shape is additive (O8-B).
- **L5**: landing page shows no identity display text (subject is an id, not a name) — the
  profile card belongs to B1 (`032e`).
- **L6**: SSO-at-authorize not wired — the cookie does not yet skip login at `/authorize` (O11).

### 7.3 Rollback

- Migration `000011` down drops both columns (nullable/default — no data loss; the ack flag's
  meaning returns to "unknown", status line degrades to generated-only).
- Code: revert the slice commit; `DenyAllSessions` wiring restores the prior deny posture in one
  line (`authn.go:227/:250`); no schema dependencies outside `000011`.
- No outbox/event contract is added or changed; no `libs/` runtime dependency is added (HMAC and
  cookie handling are stdlib).

---

## 8. Open questions for the user (one at a time, each with a recommended answer)

> Per AGENTS.md these are asked **in chat, one at a time**, each with a recommended answer;
> answers are recorded here (and the doc amended if an answer changes the design).

**Q1 — Step-up scope: build A13-minimal in `033` (O9)?**
The umbrella lists A11–A16 under `032e`, but `022b` mandates step-up for B6 Remove and B7
Regenerate, which are *this* slice's pages — so either this slice builds the re-auth capability or
those two actions ship ungated.
**Recommended: A — build A13-minimal here** (`POST /reauth` + freshness checker + modal;
`032e` wires B3/B4/B5/B10 and the D017 per-action policy). Alternatives: C (ship ungated, gate
later — a recorded security gap between slices), B (gate against `/reauth` that 404s — dead end,
rejected), D (pull the whole A13 set — scope grab).
**Answered: A — 2026-11-05 (user).**

**Q2 — Step-up freshness window (D12)?**
**Recommended: 5-minute constant** (no policy key; D017 can key it later). Alternatives: 1-hour
(Kratos `privileged_session_max_age` style — looser), a new `authn.session.step_up_seconds` policy
key now (registry + validator + admin surface now — M5.1 territory).
**Answered: A — 2026-11-05 (user).**

**Q3 — Remember-device shape (O8)?**
**Recommended: A — HMAC envelope + A4 opt-in checkbox** (exactly `032d` D11's "field +
enforcement", no table, subject recomputed not carried). Alternatives: B (server registry with
list/forget — needs UI no wireframe owns; dead until M5.1), C (auto-issue — not opt-in, rejected),
D (defer again — dead config, rejected).
**Answered: A — 2026-11-05 (user).**

**Q4 — B7 code count (O13)?**
**Recommended: A — render the policy count (default 10) and annotate `022b`'s "16"** (server
policy stays the single authority). Alternative: B — bump the `032d` registry default to 16
(amends an approved slice's default; grid matches the wireframe as drawn).
**Answered: A — 2026-11-05 (user).**

**Q5 — B7 "saved" state (O14)?**
**Recommended: A — persist `acknowledged_at`** (migration column; reset-by-replace gives exactly
the right semantics; status card honest). Alternative: B — drop "saved" from the status and
annotate `022b`.
**Answered: A — 2026-11-05 (user).**

**Q6 — A2 "Stay signed in" semantics (O3)?**
**Recommended: A — cookie persistence only** (unchecked ⇒ browser-session cookie; checked ⇒
persistent to the server's absolute expiry; retention window = the existing tenant policy
`authn.session.absolute_ttl`). Alternative: C — dedicated remembered-retention keys (new policy
surface, M5.1/D017).
**Answered: A — 2026-11-05 (user).**

**Q7 — Minimal logout in `033` (D19)?**
The account shell's "Sign out" link must not be dead, and a session cookie without a clear path is
incomplete.
**Recommended: A — A14-lite here** (this-device only; full three-action A14 stays `032e`).
Alternative: C — defer (dead link until `032e`, rejected by the no-dead-links standard),
B — full A14 now (scope grab).
**Answered: A — 2026-11-05 (user).**

**Q8 — `MILESTONES.md` row for this slice?**
`032d` §8 Q2a said a sibling design could get its own row "at that point" — that point is now.
**Recommended: A — add no new row**; this slice closes against the existing M2.4/M2.5 rows' *Done
when* (B6/B7 → M2.4; account surface → M2.5), keeping the reopen note's promise that the M2.4 row
absorbs B6/B7. Alternative: B — add a `2.4b`/`2.5b` row (clearer tracking, more bookkeeping).
**Answered: A — 2026-11-05 (user).**

**Q9 — Cookie at *every* completion site, or finalize only (O6-D / defect #11)?**
The self-grill found that three of the four session-completion points never call `finalize`:
webauthn `loginFinish` (`webauthn/flows.go:418`), SAML SP ACS (`saml/handlers.go:373`) and SAML
IdP-initiated (caller `saml/handlers.go:362-371` → `completeIDPInitiated` `:398`, redirect `:369`).
A cookie written only at `finalize` would leave
passkey/SAML logins cookie-less — `/account`, B5/B6/B7 dead for those users (SAML login is fully
reachable **today**, M2.6; passkey is latent until its UI lands).
**Recommended: A — write the cookie at all four sites in `033`** (D21/§5.5a: ~20 lines across
`saml`+`webauthn` — incl. `completeIDPInitiated`'s return type — plus two `Insecure` Deps fields and I21; it completes this slice's own promise "browser
session cookie"). Alternative: B — finalize-only now, record a carry-forward L-item for `032e`
(ships a known cookie-less path for a shipped login method; the account-surface demo must then
avoid SAML/passkey users).
**Answered: A — 2026-11-05 (user).**

---

## 9. Self-grill (round 1 — `design-grill` answers 1–17 + §2b failure-mode probes)

### 9.1 Priority, scope and restatement

**Priority & scope**: product/domain capability (authN session lifecycle + account self-service)
→ **now** — required by the M2.4/M2.5 *Done when* (B6/B7 + account surface) and by this slice's
own promise (`032d` Q2a/D11). Not infra; no later milestone owns it.
**Goal / non-goal**: goal = attach `authn.sessions` to a browser (cookie + resolver) and ship the
account surface + B6/B7 + step-up core + remember enforcement. Non-goal = SSO-at-authorize (O11),
full A13/A14 sets, `032e`'s pages, per-device remember registry (O8-B).
**Contract impact**: events: none · openapi: none · db: two additive columns on existing RLS
tables (`000011`) · seams: `flows.SessionResolver` +2 methods, `CredentialVerifier` +1 method
(both modules), `flows.MFA` +6 methods, `Deps` fields.
**Extends through**: consumer-defined interfaces with shipped defaults — `session.Resolver`
(production default, wired in `authn.go`), `DenyAllSessions` (deny-closed default until wired),
`DefaultStepUpChecker` (sole `StepUpChecker`), `loginverify` (sole `CredentialVerifier` impl);
cookie format/name policy explicitly **sealed** (one platform, one browser contract — no plausible
second implementer; the mode/secure matrix is fixed policy, not a registry).
**Alternatives considered**: O1–O15 (§2), each with a recommendation.

### 9.2 Grill answers 1–17

1. **Simplest version** — cookie helpers + resolver + account gate/landing + B6/B7 + `POST /reauth`
   + A4/A2 checkboxes + A14-lite. Deleted during the grill: the drafted `POST start` B6 action
   (redundant with the shipped A9a create-if-absent GET, §5.8); `|reauth|` limiter key marker
   (a separate limiter instance owns its key space, §5.7).
2. **Alternatives** — every decision carries ≥2 options with cost (O1–O15; O6 gained option D and
   O15 was added when the reauth-verification seam was found impossible as drafted).
3. **Breaks at 10x** — one indexed row read per resolve (GetFresh), throttled to ≤1 write/min per
   active session (60 s); in-process limiters (10/5 min) are per-instance by design; no N+1,
   no fan-out. At 10x tenants nothing changes (tenant-scoped queries, RLS).
4. **Events/OpenAPI** — none added or changed; no version bump.
5. **Immutability** — audit rows stay append-only (in-tx `RecordAudit`, never updated); the new
   `authenticated_at` bump is a column write on a mutable session row (not audit) — intended.
6. **tenant_id + region** — no new tables; both new columns ride existing `FORCE RLS` tables
   (`authn.auth_requests`, `authn.backup_codes`); every new statement filters `tenant_id` inside
   `tenancy.Begin`.
7. **PEP/PDP** — the resolver is the PEP for the account surface: `nil`/fault ⇒ deny (302/500);
   step-up `Check` deny-closed (`nil` session, zero `AuthTime`, unknown action ⇒ true). No PDP
   timeout path exists (no remote PDP) — nothing to fail open.
8. **Secrets/PII** — no new env/secrets: the remember HMAC reuses `Service.master`
   (`keystore.MasterKey(cfg.SigningKeyMaster)`, `authn.go:219`). Cookie = opaque sid (no PII);
   remember envelope carries no subject (recomputed); audit payloads metadata-only (§5.14, I19).
9. **Other module's DB** — none: `flows` talks only through seams (D20); the directory seam
   change (D23) is an interface method, not a table read.
10. **One tx** — every write (Reauthenticate, EndSession, DeleteTOTP, AckBackupCodes, the A2 flag
    patch) is single-tx with its audit in the same tx where an audit exists; no outbox rows are
    added (no events in this slice).
11. **Layout** — no new `go.mod`, no new dependency (stdlib `hmac`, `net/http` cookies,
    `encoding/json`); `go.work` untouched.
12. **SPI/seams** — see §9.1 "extends through"; defaults shipped and proved: `DenyAllSessions`
    (I20 proves the deny default), `Resolver` (I3/I4), `DefaultStepUpChecker` (U7).
13. **Dependencies** — stdlib-first holds; nothing needs a library (research R1–R5 cite upstream
    implementations, not deps).
14. **Minimal diff** — additions are the enumerated members only; during the grill two pieces of
    draft code were *removed* (§9.2 #1) rather than shipped "just in case".
15. **Verify/rollback** — `make check` + `make test-integration` + `make docs-links` (§6); rollback
    = revert commit + one-line `DenyAllSessions` rewire + `000011` down (§7.3).
16. **Milestone** — `MILESTONES.md` **M2.4** `[~]` (B6/B7, *Done when* "policy enforced; TOTP verify
    + backup codes") and **M2.5** `[~]` (account surface, *Done when* "flows collect profile
    attributes per schema…"); no dedicated row — **Q8**.
17. **Extensiveness** — the doc carries verbatim DDL (§4), verbatim SQL for every new statement
    (§5.3, §5.10, §5.9), exact signatures (§5.1–§5.15), the full seam ripple (§5.4), file-level
    walkthroughs, an enumerated test plan (U1–U19, I1–I22) and rollback. Remaining guess-list was
    emptied by this round's findings (§9.4): the reauth verification method, the completion-site
    cookie writes, the limiter shape, `renderStepUpError`, the logout fault sequence, the store
    SQL, the name/secure matrix.

### 9.3 Failure-mode probes P1–P6

- **P1 — Tenancy/RLS execution trace: PASS.** Every statement in §5.3/§5.9/§5.10 opens its own
  `tenancy.Begin` (verbatim in the doc; the `mfa.Store` interface header already mandates it);
  `GetFresh`/`Reauthenticate`/`EndSession` read `issuer.TenantFromContext` first and fail closed
  without it; the two DDL statements run through the migrate runner on tables that already carry
  `FORCE RLS` + grants (§4 notes). No bare-pool query anywhere in the design.
- **P2 — Branch-equivalence (oracle audit): PASS.** Credential check: one uniform sentinel
  (`ErrInvalidCredentials`) across wrong-password / inactive / no-credential / unknown-subject,
  equalized — I22; `/reauth` never distinguishes. `Resolve`: `(nil, nil)` for every "no session"
  class, `(nil, err)` only for faults (fault ⇒ 500 — an infra class, not a guessable data class,
  I5). `DeleteTOTP`: absent ⇒ nil **without** audit — unobservable to the caller, whose status card
  already shows "off" (I9). `BackupCodesSaved` empty ⇒ false, consistent with the visible status.
  `Reauthenticate` 0-rows ⇒ error (500) — a vanished-row race, not user-distinguishable input.
  `renderStepUpError` copy is fixed text; `stepUpTitles` unknown key ⇒ 404, never a message
  difference (U19).
- **P3 — Error taxonomy: PASS.** Uniform sentinel (`ErrInvalidCredentials`) → the one generic
  PRG copy (D14 `reauth_error=1`); a non-sentinel from the same call (directory outage) → log +
  500, **never** folded into "wrong password" — the shipped D27 shape (`signin.go:281,295-300`),
  finding M9. Typed sentinels → 403 (origin), 404 (invalid action/resume/unknown route), 405
  (GET `/reauth`, unknown method), 429 (limiters); wrapped non-sentinel → 500 `tryAgain` (store
  faults); every infra path resolves to deny/500, never to "verified"/"allowed". No error string
  carries PII, code, hash or cookie value (fixed copy pinned in D14/§5.7; I19 greps payloads).
- **P4 — Call-site & test-feasibility completeness: PASS.** Every new member has ≥1 caller in the
  doc: `VerifyPasswordForSubject` (§5.7), `Reauthenticate`/`EndSession` (§5.7/§5.13), `GetFresh`
  (Resolver), `TOTPStatus`/`DeleteTOTP` (B6), `BackupCodesSaved`/`AckBackupCodes` (B7 + A10),
  `RememberToken`/`RememberUsed` (A4 + interposition), `NavState.Items`/`Modal.Open`/
  `ConfirmDialog.Form` (§5.11), `siblingName` (Clear + Resolve), `Deps.Insecure`
  (all four cookie writes), `Deps.ReauthLimiter` (§5.7). No dead member; every test assertion
  names members that exist in the doc's own signatures (the U/I tables were re-checked against
  §5 while applying findings). The `mfa.Store` interface + `fakeStore` growth is now enumerated
  (§5.10) so the assertions compile (was finding M8).
- **P5 — Read/write validation symmetry: PASS.** `validSessionID` gates every read path (D3) and
  matches server-side generation (uuidv7 charset) — no legacy rows exist outside that charset;
  `validResume` runs on both the `/reauth` use and `renderStepUpError` (same gate, U19); the
  remember envelope is deny-closed on read (parse/exp/MAC/policy, U11); the new A2 column reads
  with `DEFAULT false` — no read-side behaviour change for existing rows.
- **P6 — Reconciliation sweep: PASS (after this pass).** Every artefact the first draft carried
  from an earlier revision was updated in this change: defect count ten → eleven (#11), S3, S13
  (`D13`→`D19`), §4 cross-refs (`D14`→`D17`), O6 "one call site" → full ripple (R7), D2/D5/D13/
  D14/D19, the `RememberCookieName` → `RememberCookieNameFor` name, "`Deps.SessionResolver`" →
  `flows.SessionResolver`, the `stepup.go` comment/constant block (constants verified against
  `stepup.go:11-22` rather than re-declared), §5.14's `ended` payload claim corrected to the
  store's actual `newEntry` shape (`store.go:370` sets no payload), and the stale comments the
  implementer would otherwise follow are listed for same-change update in §13.

### 9.4 Findings (27 — 3 BLOCKER, 9 MAJOR, 15 MINOR/NIT; all applied before presenting)

| # | Sev | Finding | Evidence | Disposition |
| --- | --- | --- | --- | --- |
| B1 | BLOCKER | `DenyAllSessions.Resolve` returns `(nil, http.ErrNoCookie)` but the drafted `handleAccount` maps any `err != nil` to 500 — an unwired harness would 500 instead of the D22 302, contradicting D10/D22 and I20's own expectation | `flows/interfaces.go:138`; doc §5.6 + I20 | **Applied** — `Resolve` now returns `(nil, nil)` with a rewritten comment; D5 states it; §5.6/I20 record it |
| B2 | BLOCKER | `/reauth` verification impossible as drafted: `h.deps.Credentials.Verify(...)` does not exist; `VerifyPassword` resolves *identifiers* (email/phone/username), so passing `sess.Subject` would always fail → step-up permanently broken → B6/B7 deny-closed lockout | `flows/interfaces.go:38-40`; `loginverify/verify.go:112` `candidateTypes` | **Applied** — new **O15** (option A) + **D23**: `VerifyPasswordForSubject` on both interfaces + `loginverify` impl + fakes; §5.7 pseudocode corrected; §6 **I22** added (integration — concrete stores, `verify.go:30-33`) |
| B3 | BLOCKER | Cookie set point incomplete: webauthn `loginFinish`, SAML SP ACS and SAML IdP-initiated complete sessions without `finalize` → those logins get no cookie → account surface/B6/B7 dead for passkey/SAML users (SAML reachable today) | `webauthn/flows.go:418`; `saml/handlers.go:373` + caller `:362-371`/`completeIDPInitiated :398`; grep `SetCookie` = none | **Applied** — defect #11, **D21**, new §5.5a (all four sites + `completeIDPInitiated` return + two `Insecure` Deps), O6-D option, R1 rewritten, I21 added; scope surfaced as **§8 Q9** (user's call) |
| M1 | MAJOR | O6/R7 claimed "one call site" — actual ripple: 4 prod sites, 4 interfaces, 3 fakes, 6 opstorage test call sites across four packages | grep `SetAuthRequestAuthorized` (30 code matches + 3 README prose lines; inventoried) | **Applied** — full inventory in §5.4 + R7 |
| M2 | MAJOR | Drafted `const` block redeclares `ActionTOTPDisable`/`ActionBackupCodesRegen` (compile error); unknown-action behaviour change vs today unrecorded | `stepup.go:11-22` (10 constants), `:46` (`default ⇒ false`) | **Applied** — all ten constants kept, switch covers all ten, behaviour-change comment in the snippet, `stepUpTitles` annotated "032e appends" |
| M3 | MAJOR | `h.sameOrigin(w, r)` — wrong signature (package func takes only `r`; the caller writes the 403) — would not compile | `signin.go:412`; caller pattern `signin.go:102-105` | **Applied** — §5.7/§5.8/§5.9 use the exact house pattern |
| M4 | MAJOR | §5.3 contradicted itself (explicit `t tenancy.Tenant` in signatures vs "pick ctx-based"); `session`'s convention is ctx-based | `store.go:301-305` (`Get` reads `issuer.TenantFromContext`) | **Applied** — ctx-based everywhere (D5, §5.2, §5.3, §5.7, §5.13); rationale recorded |
| M5 | MAJOR | Limiter specified as a handler field + confused `‖reauth‖` key marker on a shared instance (would share login's key space or not exist) | `mfa.go:394` `mfaLimiterAllow` pattern; `handler.go` `Handler()` defaults | **Applied** — `Deps.ReauthLimiter` seam defaulted in `Handler()`, `reauthLimiterAllow` helper, key `tenant‖subject` on a separate instance (D13, §5.7, §5.15) |
| M6 | MAJOR | `renderStepUpError` referenced but never specified — the implementer would invent the failure path (open-redirect risk) | doc (old) §5.7 | **Applied** — defined as PRG with the same action/resume gate (404), `reauth_error=1` GET state, fixed copy; D14 extended; U19 added |
| M7 | MAJOR | Logout POST sequence unspecified (what happens on resolve/EndSession fault? does the sweep run?) — the CVE-2025-12390 sweep and "fault must not look like success" pull opposite ways without a rule | doc (old) D19/§5.13 | **Applied** — explicit fault/nil/sess decision tree in D19 + §5.13; GET states specified; I15 extended |
| M8 | MAJOR | New mfa store methods not added to the `mfa.Store` interface or the test `fakeStore` — assertions in §6 could not compile | `mfa/store.go` (interface header); `service_test.go:72` | **Applied** — §5.10 enumerates `store.go` + `fakeStore` as touched files |
| M9 | MAJOR | `/reauth` folded **every** `VerifyPasswordForSubject` error into the generic wrong-password path — a directory outage would read as "wrong password", violating the shipped D27 doctrine ("never folded into invalid_credentials") | `signin.go:281,295-300` (the `errors.Is(ErrInvalidCredentials)` / `default ⇒ 500` shape) | **Applied** — §5.7 mirrors D27 exactly: sentinel ⇒ `renderStepUpError`, anything else ⇒ log + 500 |
| m1 | MINOR | `reauth.go` "new" ignored the existing `handleReauth` stub and route dispatch | `handler.go:90` (route), `:166-168` (501 stub) | Applied — §5.7 states it replaces the stub, router untouched |
| m2 | MINOR | Stale cross-refs: §4 "(D14/§5.9)"→D17, "(D14/O14)"→D17/O14; §1.1 S13 "§3 D13"→D19 | decision table (D17 = B7, D19 = logout) | Applied |
| m3 | MINOR | Stale comments the implementer would follow: `mfa/policy.go:9-14` header + `RegisterConfig` Describe; `flows/interfaces.go` DenyAll comment; `webauthn/handler.go:41`; `authn.go:249` | repo | Applied — listed in §13 for same-change update |
| m4 | MINOR | `__Host-` name with `Secure=false` is rejected by browsers → host-mode + `AUTHN_INSECURE=1` (webauthn dev) cookie silently dropped | D2/O2 draft; cookie spec `__Host-` requires Secure | Applied — D2 three-way matrix, §5.1 signatures take `secure`, U1 matrix |
| m5 | MINOR | §5.8 "GET only reads/reuses — creation happens on POST start" false: `BeginEnrolment` is create-if-absent (`SaveTOTP` `ON CONFLICT DO NOTHING`) | `mfa.go:186-187`; `postgres.go:58-73` | Applied — `POST start` dropped, GET semantics stated, I8/I18 rescoped |
| m6 | MINOR | New store statements were prose, not verbatim SQL (grill §0 requires exact statements) | doc (old) §5.3/§5.10 | Applied — verbatim SQL added for GetFresh/Reauthenticate/EndSession/GetTOTPStatus/DeleteTOTP/BackupCodesSaved/AckBackupCodes |
| m7 | MINOR | D18's `masterKey` source unnamed (would prompt a new env var) | `mfa/service.go:43` `master`; `authn.go:219` | Applied — §5.10 names `s.master`, no new env |
| m8 | MINOR | B7 `POST done` lacked A10's `ack` gate | `mfa.go:333` (`PostFormValue("ack") != "on"` ⇒ re-render with field error) | Applied — §5.9 mirrors A10 exactly (re-render, not 400) |
| m9 | MINOR | A2 remember patch had no insertion point in `loginPOST` | doc (old) §5.5 | Applied — "directly above `SetSignInProof`, post-verify" |
| m10 | MINOR | §5.10 snippet called `session.RememberCookieName` — the defined name is `RememberCookieNameFor` | §5.1 signature | Applied |
| m11 | MINOR | §5.15 "`Deps.SessionResolver`" — the interface is `flows.SessionResolver` (D5) | doc D5 | Applied |
| n1 | NIT | §5.14 claimed `authn.session.ended` payload `{"reason":"logout"}` — `Store.End` sets no payload | `store.go:370-374` | Applied — payload column corrected |
| n2 | NIT | I9's "modal again with generic error" did not name the mechanism | D14 extension | Applied — PRG `reauth_error=1` state |
| n3 | NIT | O15 needed an explicit "the draft called a non-existent method" rationale | B2 | Applied — closing line of O15 |
| n4 | NIT | §5.5a needed the `loginstub` exclusion stated (D21) | `mount.go:82-91` | Applied |

### 9.5 Targeted re-grill over the changed parts + verdict

The changed parts (B1 resolution, O15/D23 seam, §5.5a completion sites, ctx-based signatures,
limiter shape, `renderStepUpError`, logout tree, store SQL, name matrix) were re-walked against the
repo while applying: the ten `stepup.go` constants and the `default ⇒ false` current behaviour
were read from source (not assumed) — the first draft of the §5.7 switch had listed **invented
constant names**, caught only by reading `stepup.go:11-22` (exactly the class of defect
"evidence beats consistency" exists for); A10's ack gate was read from `mfa.go:333` (re-render,
not 400 — the drafted fix said 400); `sameOrigin`'s caller pattern from `signin.go:102-105`;
`Service.master` from `service.go:43`/`authn.go:219`; `Store.Get/Touch/End/newEntry` shapes from
`store.go:301-441` for the verbatim SQL; the `SetAuthRequestAuthorized` ripple re-grepped (30
code matches + 3 README prose lines). The follow-up surfaced no new BLOCKER/MAJOR — only the NITs above, applied immediately.

**Verdict: APPROVED** (self-grill round 1 — 27 findings, all applied, zero open BLOCKER/MAJOR).
Round 2 = independent `design-critic` → §10.

## 10. Independent critic (round 2 — `design-critic`)

Ran as an independent, read-only agent after round 1 (generator ≠ evaluator): cold read of the
doc, every factual claim re-verified against the repo with `file:line`, quote-backed findings
only, severity ladder BLOCKER/MAJOR/MINOR/NIT, verdict ladder APPROVED / APPROVED WITH CHANGES /
REWORK.

**Verdict returned: APPROVED WITH CHANGES** — 10 findings (**2 MAJOR, 5 MINOR, 3 NIT; zero
BLOCKER**), probes **P1 PASS · P2 PASS · P5 PASS · P6 FAIL · P3 FAIL · P4 FAIL**, extensiveness
present on all §0 items (research, preamble, alternatives, verbatim DDL/SQL, tests, rollback,
same-change docs) with the §0b seams properly defaulted.

### 10.1 Findings and dispositions (all applied)

| # | Sev | Finding | Evidence | Disposition |
| --- | --- | --- | --- | --- |
| F1 | MAJOR | §5.5a mechanism for site 4 was wrong: the IdP-initiated branch **never calls the seam** — `completeIDPInitiated` returns only `error`, `sess` is local to the helper and the redirect runs in the caller where `sess` is out of scope; the doc's blanket "after the seam returns `sess`" + a `Sessions.Create` citation the code contradicts | `saml/handlers.go:398` (helper, `sess` local `:405`, commit `:426`), caller `:362-371`, 303 `:369` — **verified by re-reading the file before applying** | **Applied** — `completeIDPInitiated` gains `(session.Session, error)`; cookie written in the caller post-commit, pre-redirect; §5.5a row 4 rewritten; named in §5.4 as the one change the ripple cannot enumerate; §0.1 #11, O6, §9 B3, Q9 citations corrected; Q9 estimate updated |
| F2 | MAJOR | `mfaRemembered` snippet called `RememberCookieNameFor(r.Context())` — arity mismatch vs §5.1 (won't compile) | doc §5.1 signature | **Applied** — `!h.deps.Insecure` passed |
| F3 | MINOR | B6 remove + B7 regenerate gates omitted `StepUp.Check`'s `err` branch (an implementer would write `if needs` alone) | doc §5.8/§5.9 | **Applied** — `err != nil` ⇒ log + 500 (deny) at both gates + a fault rule for the page's seam reads; **D12** states the rule globally |
| F4 | MINOR | U19 (`loginverify`) is not unit-feasible — the package builds concrete stores | `loginverify/verify.go:30-33` | **Applied** — moved to §6.2 as **I22** (uniform-sentinel across five classes, no wall-clock assertion); U20 → U19; all cross-refs (§9.2 #17 counts, P2, P5, B2/M6 dispositions) updated |
| F5 | MINOR | §13 missing the two UX wireframe deviations this slice introduces | `021c` A13 wireframe, `019` B1 | **Applied** — `021c` row extended (identity-line deviation, L5); new `019` row (state-summary deferral, L5) |
| F6 | MINOR | §9.1 contract impact said `flows.MFA` +4 — actually **+6** (`TOTPStatus`, `DeleteTOTP`, `RememberToken`, `RememberUsed` + `BackupCodesSaved`, `AckBackupCodes`) | doc §5.8 (4) + §5.9 (2) | **Applied** |
| F7 | MINOR | O9 cited `022b` lines 131/132 — those are `022`'s lines; `022b:135` is the separate passkey-variant mention | `022:131-132`, `022b:135` | **Applied** (Q1's prose was line-free ✓) |
| F8 | NIT | A4 snippet's comment claimed "logged" with no log statement | doc §5.10 | **Applied** — real `Log.ErrorContext` line in the snippet |
| F9 | NIT | "33 matches" conflated the `*.go` grep (30) with README prose (3) | both greps | **Applied** — both mentions now "30 code matches + 3 README prose lines" |
| F10 | NIT | `RememberUsed`'s audit-failure outcome unspecified — an implementer might grant the skip with no audit row | doc §5.10 | **Applied** — audit-write failure ⇒ **false** (no unaudited MFA skip); stated in the signature comment + added to U11 (injectable failing `AuditRecorder`) |

### 10.2 Re-grill over the changed parts

The F-fixes were re-walked: the IdP-initiated mechanism was **read from source** before applying
(helpers/caller/commit/redirect verified, F1); the stale `398-409` citation was hunted through the
doc (one survivor in Q9 — fixed, with the estimate corrected); test-number references re-grepped
(clean: `U1–U19, I1–I22`); `flows.MFA` additions recounted from §5.8+§5.9 (4+2=6). **No new
BLOCKER/MAJOR surfaced.**

**Standing verdict: APPROVED** (round 2 returned APPROVED WITH CHANGES; all 10 changes applied;
the follow-up re-grill surfaced nothing new — the ladder's "verdict stands once that follow-up
surfaces nothing new" condition is met).

Both grill rounds are complete with zero open findings → presented to the user with §8 Q1–Q9.

## 11. Verify record (mandatory before close)

**Run 2026-11-10** (after the §12 corrections), local env migrated through `000011` +
`asmita provision-logins`, `DATABASE_URL` / `TENANT_DATABASE_URL` / `SYSTEM_DATABASE_URL` trio set:

| Command | Exit | Result |
| --- | --- | --- |
| `PATH="$PATH:$(go env GOPATH)/bin" make check` | **0** | build + vet + lint + boundary + unit: 37 packages `ok`, 0 `FAIL` |
| `make test-integration` | **0** | 43 packages `ok`, 0 `FAIL` |
| `make docs-links` | **0** | 483 links checked (class L: 193, class C: 290) |

**§6 plan coverage** — every enumerated row maps to a named test:

- **U1–U19** — `session/cookie_test.go` (U1–U5), `flows/account_stepup_test.go` (U6–U8,
  U12–U13, U18–U19 + the §12 `TestStepUpModalStructuredData`), `mfa/policy_test.go` (U9),
  `mfa/remember_test.go` (U10–U11), `libs/ui/stepup_remember_test.go` (U14–U17),
  `libs/ui/template_test.go` (`TestAccountShellNav` = U14).
- **I1–I22** — `cmd/asmita/internal/migrate` (`TestAuthnSessionBootstrapMigrationReplay`),
  `cmd/asmita/session_bootstrap_integration_test.go` (I2–I6, I10, I15–I17),
  `cmd/asmita/account_mfa_integration_test.go` (I8–I9, I11–I14, I18, I18b, I19),
  `modules/authn/internal/webauthn/session_cookie_integration_test.go` (I7, I20b, I21d),
  `modules/authn/internal/saml/saml_integration_test.go` (I21b, I21c),
  `modules/authn/internal/session/store_integration_test.go` (I5 session seam, I6),
  `modules/authn/internal/flows/account_stepup_test.go` (I20a),
  `modules/directory/internal/loginverify/verify_integration_test.go` (I22),
  migration replay (`000011` up→down→up).

Rollback: `000011` down drops both columns (§4.2); no data migration, no backfill.

## 12. Implementation critic (post-build — `implementation-critic`)

**Method.** The `implementation-critic` subagent aborted twice on provider usage limits
(2026-11-10); with the user's explicit choice ("run critic in-session") the review was performed
**in-session against the diff**, on the same two axes — (A) best practices (structure/boundaries,
Go quality, idempotent SQL, tx/audit/outbox, minimal code) and (B) integration/merge (contract and
event compatibility, no duplication of `libs/`/module logic, cross-module impact, same-change docs,
regressions). `file:line` evidence is quoted below. **Caveat recorded honestly: the generator ran
its own review — weaker separation than an independent agent**, and the user reviewed the verdict.

**Verdict: APPROVED WITH CHANGES** — 6 findings applied, 2 dispositioned; tree re-verified after
the corrections (§11, all three gates exit 0).

### Findings

| # | Sev | Finding (evidence) | Disposition |
|---|---|---|---|
| F1 | MAJOR | **The design's own samples carry the `Secure` inversion.** §5.5 (`:644`), §5.5a rows 2–3 (`:682-683`) and §5.10 (`:1110`) pass `h.deps.Insecure` as the `secure` argument to `WriteCookie`, while the prose directly beneath §5.5 says `secure = !h.deps.Insecure`. The build follows the prose — `consent.go:165`, `flows/mfa.go:133`, `webauthn/flows.go:427`, `saml/handlers.go:372,388` all pass `!h.deps.Insecure` (D1/D2: `Secure = !Insecure`) | **Fixed (doc)** — all four samples corrected to `!h.deps.Insecure`; prose was authoritative, build unchanged |
| F2 | should-fix | **D7's "logged" is unimplementable as written.** `Store.GetFresh` swallows the touch fault with only a code comment (`store.go`, `if _, err := tx.Exec(...); err != nil { _ = tx.Rollback(ctx); return sess, nil }`), because `session.New(pool, audit, cfg, now)` carries no logger — and D7 states "Touch fault ⇒ **logged**, session still returned valid" | **Dispositioned** — the behavioural half of D7 (session stays valid) holds; adding a logger would ripple to **10** `session.New` call sites for one signal. Recorded as a known limitation — revisit if ops needs the idle-slide fault |
| F3 | should-fix | **`.a-check-wrap` had no CSS rule anywhere.** `forms.html:46` wraps every `a-checkbox` in `<div class="a-check-wrap">`, but `grep a-check-wrap libs/ui/static/*.css` matched nothing — every pre-existing checkbox's DOM changed for zero visual effect, and the new `Help` line ran unindented under the control | **Fixed** — column rule + `padding-inline-start` on the help added to `components.css` (help now sits under the label, not under the checkbox) |
| F4 | docs | **Two base-component field additions were unrecorded.** `PasswordInput.Autofocus` and `Checkbox.Value`/`Help` (+ `.a-check-wrap`) are forced by D9 (`value="1"`) and D14 (modal autofocus + fixed copy) but appear in neither `033` §5.11 nor the `020b` §3.2 inventory; §13 listed only the modal/confirm/ui.js three. (The `020b` A7 block also cross-referenced `033` §5.12 — the webauthn adapter — instead of §5.11) | **Applied** — `020b` A7 extended with (4)/(5), both §3.2 rows annotated, `033` §5.11 item 7 added, cross-reference corrected; both HTML companions regenerated |
| F5 | should-fix | **Five declared-but-unread struct fields** (STRUCTURE rule 6): `BackupCodesPage.Generated`/`Saved` were written nowhere and read nowhere; `StepUpModal.Action`/`Resume`/`Field` are documented as "structured data for tests" but no test read them | **Fixed** — `renderAccountBackupCodes` now sets `Generated`/`Saved` (their render projection `StatusLine` is asserted in I12/I13); new `TestStepUpModalStructuredData` reads `Action`/`Resume`/`Field`/`Open`/`ID`/`Title`/`Body` |
| F6 | should-fix | **`stepUpModal`'s guard didn't match its own contract.** It returned `(nil, nil)` only on `st.Action == ""`, so an unknown action would still embed the raw key in the hidden `action` input — while the doc comment claimed "Unknown action ⇒ (nil, nil)". `readStepUp` gates in production, so no live exposure | **Fixed** — the guard now also rejects keys absent from `stepUpTitles`; asserted (unknown ⇒ `(nil, nil)`) in the new test |
| F7 | note | **webauthn `loginFinish` writes `Set-Cookie` before `TouchCredential`** (`webauthn/flows.go:427`), so a later `h.fail` ships the cookie alongside an error response | **Kept — design-literal.** §5.5a mandates that placement (the session tx is already committed by the seam and the assertion already succeeded), so the cookie always points at a real live session; no privilege gain |
| F8 | note | **D8's "(≥ 1 s)" vs `consent.go`'s `d > time.Second`:** a session with <1 s remaining gets a browser-session cookie instead of `Max-Age=1` | **Kept.** `Max-Age=0` means "no attribute" — *more* persistent client-side, not less; server idle/absolute expiry remain authoritative, which is what D8's second sentence requires |

### Build-vs-doc mechanics recorded (design-implied, not separately enumerated)

Nothing below changes a decision; each is the mechanical consequence of an approved option.

| Group | Record |
| --- | --- |
| **Cookie `Secure`** | Build first followed §5.5's sample (`h.deps.Insecure`) — the **inversion defect** — then corrected to `!h.deps.Insecure` at 4 files / 5 sites (`consent.go:165`, `flows/mfa.go:133`, `webauthn/flows.go:427`, `saml/handlers.go:372,388`) per D1/D2 and §5.5's own prose; F1 now fixes the samples themselves |
| **Views / copy** | Logout = new `logout-confirm.html` + `signed-out.html`, Cancel is `method="dialog"`; h1 lives in content per `020c` §3.3, so B7 reuses `backup-codes.html` via `BackupCodesPage.Heading` and the landing h1 is in `account-home.html`; step-up title = `"Confirm it's you " + stepUpTitles[action]`; the modal's failure alert rides in `Body` (no separate slot); B6 invalid-code and `last_factor` copy are fixed literals |
| **Page data** | `SetupWizard{URI, Manual, QR, Action, CodeField}` (QR + CodeField beyond §5.11's three — the shipped A9a pattern); `NavItem{Label, Path}`; `reauthKey = tenantID + "\|" + subject`; `storedSecret.verifiedAt`; `StatusDot`/`Since` on B6 |
| **Remember device** | A4 checkbox gated `st.Step == "mfa" && RememberHours > 0`; `RememberHours = (RememberSeconds + 3599) / 3600` with a singular/plural `rememberUnit` ("…up to 1 hour." / "…up to 8 hours."); A2 copy "Stay signed in on this device" / "Don't use this on a shared device."; the remember cookie is **not** swept at logout — D19 sweeps the session pair only (CVE-2025-12390 is about the session cookie) |
| **Seams / defaults** | `fakeSignIn.SetAuthRequestAuthorized` returns `(session.Session, error)` (+12 h `ExpiresAt` in the fake); B6/B7 POSTs get **no** rate limiter (doc-literal); the replace wizard reuses the existing secret; B6's otpauth account label = subject (issuer comes from `mfa.totp.issuer` policy); B7 fresh-issue render reports `saved=false`; `enrolCodesPOST`'s `AckBackupCodes` failure is log-only/non-fatal (it must never block consent); `readStepUp` checks `stepup=done` first; `GetFresh` returns the **pre-touch** snapshot |
| **Test mechanics** | `loginverify` uses `github.com/google/uuid` (already a direct dep of `modules/directory` + `STRUCTURE.md` §5 — **no new dependency**); I6 asserted at the `GetFresh` seam, not through the resolver; I5 split (session seam + flows 500); I14's policy-off leg runs in a second env and "different subject" = an unenrolled subject (env A) + a second-tenant subject (env B); I20a lives at the flows unit harness; I7 reuses one `newWAEnv`; I21d asserts `__Host-asmita_session` with no `Max-Age`; I21b/I21c use a name-agnostic `assertSessionCookie`; I22 rides `assertNoPII`'s empty-identifier guard; `TestAuthnMFAMigrationReplay` asserts `version() >= 10` (later migrations may follow); I16's dead-link sweep excludes the `#main` skip link; **every cmd POST leg needs an `Origin` header or it 403s**; literal template copy is not HTML-escaped (apostrophes render as `&#39;` only in interpolated values); the unknown-action probe uses a non-constant string so the map read can't be flagged |

---

## 13. Same-change docs

| Doc | Change |
| --- | --- |
| `032-authn-flows-rework.md` | Slice map (§2): add the `033` row (sibling slice, order note: before `032e` per user 2026-11-04). |
| `032d-mfa.md` | §8 Q2a/Q3 + D11: record that this sibling design delivered `Delete*` ops, `RememberSeconds` decode + enforcement; §13: A10 `done` now persists `AckBackupCodes` (one-line coherence change). |
| `032c-signin.md` | §8 Q5: record the A2 checkbox landed here (promise kept); §13 note. |
| `020c-layout-shells.md` | Amendment (next free letter): `shell-account` sidebar is `NavState.Items`-driven, shipped-routes-only. |
| `020b-base-components.md` | Amendment **A7**: `a-modal` `Open` field; `a-confirm-dialog` `.Form` field; `ui.js` submit-opener `preventDefault` (no-JS = direct submit, enhancement-only); **A7 (4)–(5)**: `a-password` `Autofocus`, `a-checkbox` `Value` + `Help` and the `.a-check-wrap` wrapper (+ its `components.css` rule); §3.2 rows annotated; `033` §5.12 → §5.11 cross-reference corrected. |
| `021a-signin-consent.md` | A2: checkbox now present (promise note); A4: remember-device opt-in checkbox slot added. |
| `021c-recovery-lifecycle.md` | A13: note the minimal `POST /reauth` shipped in `033` (password-only, L3); **deviation**: the wireframe's identity line ("You're signed in as <name/email>") is **not** rendered in the v1 modal (the interrupted page already shows the session context; the A13 base is the modal shell) — annotated as L5 for `032e`; A14: note A14-lite shipped, full three-action stays M2.5. |
| `019-page-inventory-and-ia.md` | **B1 deviation**: the "Account overview / security hub (state summary)" renders as the **plain link list** in v1 — the *state summary* (MFA on/off, active sessions, passkeys counts) is deferred, status lives on B6/B7 cards (`033` §5.6/§5.8); annotated as L5 pending `032e`. |
| `022b-factors-sessions.md` | B6/B7 annotations: count = policy (Q4-A), status "saved" persisted (Q5-A), progressive nav, B8 "terminate other sessions" slot skipped until `032e`. |
| `MILESTONES.md` | Status note (and row only if Q8 = B): sibling slice designed/built; M2.4/M2.5 remain `[~]`. |
| `modules/authn/README.md` | Session cookie + resolver + account surface + step-up + remember-device contract/event/audit additions; `SetAuthRequestAuthorized` now returns the session (four completion sites set the cookie). |
| `modules/directory/README.md` | `contract.CredentialVerifier` gains `VerifyPasswordForSubject` (D23 — the step-up subject-based re-check) + `loginverify` note. |
| Stale comments (same change — P6/m3) | `mfa/policy.go:9-14` header + `RegisterConfig` `Describe` (dead-config wording now closed by D11); `flows/interfaces.go` `DenyAllSessions` comment (resolve-to-nil semantics, B1); `webauthn/handler.go:41` + `authn.go:249` (both say the resolver is DenyAll until wired — now the constructor default only). |
| `docs/STRUCTURE.md` | §5: no new dependency (stdlib HMAC/cookies only) — confirm-no-change line; env: none new (`cfg.Insecure` pre-exists). |
| Research | `docs/research/2026-11-04-technical-session-cookie-account-surface.md` (created, this slice's evidence base). |
| HTML companion | `033-session-bootstrap.html` (ad-hoc `html-artifact`, at review). |
