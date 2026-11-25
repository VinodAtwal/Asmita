# 021c — Recovery & lifecycle wireframes (UX.2, pages A11–A16)

> **Status**: `APPROVED` (2026-10-17 — UX.2).
> **Parent**: [`021-auth-flow-wireframes.md`](021-auth-flow-wireframes.md) — read §3–§6 first.
> **Pages**: A11, A12, A13, A14, A15, A16 · **Feeds**: `M2.5` (A11–A12, A15–A16), `M2.2` (A14), and
> the step-up policy in `D017` (A13).
> **Research**: `R` §5 (recovery), §7 (accessible error/empty/loading, consent error codes).

## 0. Why we're building this

**Problem statement.** Recovery, step-up, logout and the two failure interstitials (A11–A16) have
no wireframe. These are the surfaces auditors and support tickets inspect first, and the ones where
a wrong default is a security defect rather than a cosmetic one — enumeration on A11, open redirect
on A16, no deny-closed step-up on A13.

**Value.** Fixes the recovery posture once — a non-enumerating request, combined prefill
verify+reset with a post-recovery session question, a step-up modal that names the protected
action, three escalating logout actions, a two-mode error interstitial, and a dedicated
session-expired resume that preserves the pending action — so `M2.2`/`M2.4`/`M2.5` build against a
reviewed contract instead of improvising on the surfaces that decide whether a compromised account
can be recovered.

**Criticality & priority.** Product, part of UX.2, now — the design gate for the `M2`
authentication proof gate; blast radius if wrong is a recovery flow that leaks account existence or
a step-up that silently degrades to no confirmation. Task UX.2 · Depends UX.0, UX.1 → wireframes
for each page approved; feeds 2.3, 2.4, 2.5. Design-only; parallel-safe with UX.3/UX.4/UX.5.

This sub-design covers the surfaces auditors and support tickets find first: account recovery,
step-up re-auth, logout, and the two failure interstitials.

---

## A11 — Recovery request

`GET/POST /t/{tenant}/recover` · owner `M2.5` · `019` §5.1 A11

**Purpose.** Non-enumerating "I forgot my password" request. Must never reveal whether an account
exists (attack 1).

```
      +--------------------------------------------------+
      |  ◧ logo   Acme IAM                              |
      |                                                  |
      |           ▼ Reset your password                  │
      |                                                  |
      |   Enter your email and we'll send you a link     │  ← proactive-positive copy (never
      |   to set a new password.                         │     "Enter your username to see if…")
      |                                                  |
      |   Email                                          │
      |   [ alice@acme.example________________________ ] │
      |                                                  |
      |   [======== Send reset link ========]           │
      |                                                  |
      |   ✓ If an account exists for that email, we've   │  ← UNIFORM success state (§6.2 attack 1)
      |     sent a reset link. Check your inbox.         │     shown regardless of existence
      |                                                  │     ("If an account exists…" — OWASP)
      |                                                  │
      |   Remembered it?  Back to sign in                │  ← a-link → A1
      |                                                  |
      |   Need help?  Contact your admin                 │
      +--------------------------------------------------+
```

**Slots.** `Title` "Reset your password" · `Form{identifier(email), submit:"Send reset link"}` ·
success render (uniform).

**Design decisions (research §5).**

- **Uniform success state, always.** A11 returns "If an account exists… we've sent a link" whether
  or not the account exists — this is the OWASP-required anti-enumeration posture.
- **Duration floor normalisation.** The success render takes a *fixed minimum time* whether or not
  the email was sent, so timing does not leak existence (`R` §5).
- **No security questions, ever.** They are a knowledge factor that is neither secret nor verifiable
  and are prohibited by modern guidance (`R` §5).
- **Rate limit + CAPTCHA after abuse; no lockout on abuse.** Locking out a real user because an
  attacker spammed their identifier is a denial-of-service on the legitimate owner.

**States (V2).** Loading = `Send reset link` busy (≥ the duration floor). Empty = n/a. Error =
throttle copy ("Too many attempts. Try again in a few minutes.") — coarse, no retry-count, always
offers the recovery path.

---

## A12 — Recovery verify + reset

`GET/POST /t/{tenant}/recover/confirm` · owner `M2.5` · `019` §5.1 A12

**Purpose.** Combined code + new-password screen (code prefilled from the URL), then a fresh
sign-in — **never an auto-login** (research §5).

```
      +--------------------------------------------------+
      |  ◧ logo   Acme IAM                              |
      |                                                  |
      |           ▼ Set a new password                   │
      |                                                  |
      |   We sent a code to alice@acme.example.          │
      |                                                  |
      |   Verification code                              │
      |   [ 7K2P-9Q4M____________________ ]              │  ← PREFILLED from URL query (Q9); + Referrer-
      |                                                  │     Policy hygiene (attack 9)
      |   New password                                   │
      |   [ ••••••••••••••••________________ ]          │  ← autocomplete="new-password"
      |   [ ••••••••••••••••________________ ]          │     (repeat)
      |                                                  │
      |   Minimum 15 characters. No other rules.         │  ← NIST length floor; NO composition nag
      |                                                  │
      |   [======== Set new password ========]          │
      |                                                  |
      |   ⚠ This link has expired or was already used.   │  ← a-form-summary; three states (valid /
      |     Request a new one.                           │     expired / used) that do NOT distinguish
      |                                                  │     expired vs used to a prober (§5.3)
      |   Request a new link                            │  ← a-link → A11
      |                                                  |
      |   Need help?  Contact your admin                 │
      +--------------------------------------------------+
```

**After success** → a confirmation render → fresh sign-in at A1, plus a **sessions question**:

```
      +--------------------------------------------------+
      |  ✓ Password updated                             │  ← a-alert success
      |                                                  |
      |   Sign in with your new password.                │
      |                                                  |
      |   Want to sign out your other devices?           │  ← post-recovery session invalidation prompt
      |   [ Sign out other devices ]   [ Not now ]       │     (OWASP post-recovery invalidation)
      +--------------------------------------------------+
```

**Slots.** `Title` "Set a new password" · `Form{verification code (prefilled), new-password,
repeat-password, submit:"Set new password"}` · error/alert region (`a-form-summary`) · post-success
sessions-prompt region.

**Design decisions (research §5, Q9).**

- **Combined screen with prefill (Q9).** The verification code rides in the URL query and is
  prefilled, so the user clicks one link and types only the new password. Because the token is in
  the URL, the response carries `Referrer-Policy: no-referrer` (or `strict-origin`) so the code does
  not leak via an outbound link (attack 9).
- **No auto-login after reset.** Forcing a fresh sign-in proves the new credential works and
  invalidates any hijacker's session. Auto-login after a reset is a session-fixation vector.
- **Sessions question is offered, not forced** — the user may not know what "other devices" means;
  it is a prompt with a clear opt-out.
- **`M1.4` owns the length floor**; the UI states the minimum and **no composition rules** (NIST).

**States (V2).** Loading = submit busy. Empty = n/a. Error = three honest states (valid/expired/used)
without leaking which to a prober; wrong code → category hint then generic.

---

## A13 — Step-up / re-auth

`GET/POST /t/{tenant}/reauth` · owner `M2.5` (+ `D017` policy) · `019` §5.1 A13

**Purpose.** Re-authenticate for a sensitive action, **naming the action**, as a **focus-trapped
modal** over the interrupted page (research §5).

```
   ┌──────────────────────────────────────────────────┐
   │                                                  │
   │   Confirm it's you                               │  ← a-modal (020b), focus-trapped, Esc closes
   │   before changing your recovery email            │  ← header NAMES the protected action (Q12)
   │                                                  │     — never a generic "Confirm it's you"
   │   You're signed in as alice@acme.example.        │
   │                                                  │
   │   Password                                       │
   │   [ ••••••••••••••••________________ ]          │  ← only an ALREADY-BOUND factor is accepted
   │                                                  │     (never enrol a new one here)
   │   [======== Confirm ========]                   │
   │                                                  │
   │   [ Use a passkey ]   [ Cancel ]                 │  ← alternate bound factor + cancel
   │                                                  │
   │   ⚠ That didn't work.                            │
   │                                                  │
   └──────────────────────────────────────────────────┘
```

**Slots.** `Title` "Confirm it's you" + protected-action name · `a-modal` wrapper (focus-trapped) ·
`Form{password, submit:"Confirm"}` · alternate-factor link ("Use a passkey", `a-link`) · `Cancel`.

**Design decisions (research §5, Q12).**

- **Names the protected action** ("before changing your recovery email"), never a bare "Confirm it's
  you" — the user must know *what* they are authorising.
- **Accepts only an already-bound factor.** A step-up that enrols a new factor is an escalation
  attack surface, not a re-auth.
- **Focus returns to the interrupted form** on success (WCAG 2.4.11/2.4.7 focus management).
- **First-factor vs full AAL2 is per-action policy in `D017`, not hard-coded** in this page (Q12).
  v1 actions: password change, recovery-email change, MFA disable, (later) admin elevation.

**States (V2).** Loading = Confirm busy. Empty = n/a (the modal is only reachable with a session).
Error = generic + Cancel always available; **Esc/Cancel never silently completes the action**.

> **`033` build note (A13-minimal, built 2026-11-09).** The sibling session-bootstrap slice ships
> the **base** of this wireframe, at the recommended option A (`033` §8 Q1): `POST /t/{tenant}/reauth`
> with the **freshness-based** `DefaultStepUpChecker` (5-minute window, unknown action ⇒ required,
> an AAL2 session is *not* a shortcut) and the focus-trapped `a-modal` composition —
> `Title` = `"Confirm it's you " + <action name>` from a fixed table (never reflected input),
> `Form{password, submit:"Confirm"}`, `Cancel` returning to the interrupted page. The trigger is
> PRG (`303 → GET <page>?stepup=<action>`), success 303s to `<resume>?stepup=done`, and a credential
> failure PRGs back with one fixed generic alert.
>
> - **Deviation — no identity line.** The wireframe's `You're signed in as alice@acme.example.`
>   row is **not** rendered in v1: the interrupted page already carries the session context, and
>   the subject is an id, not a name, until B1's profile card exists. Recorded as `033` **§7.2 L5**
>   and owned by `032e`.
> - **Deviation — no alternate factor.** `[ Use a passkey ]` is not offered: `033` §7.2 **L3**
>   records that step-up accepts **password only** (a passkey-only subject cannot yet satisfy
>   `/reauth`), and `D017`'s per-action factor policy is not wired. The "already-bound factor
>   only" rule holds — `/reauth` never enrols anything.
> - **Action naming ships for the two B6/B7 actions** (`totp_disable`, `backup_codes_regen`); the
>   remaining A13 moments (B3 password change, B4 recovery email, B5, B10) are `032e`'s to wire
>   into the same endpoint — never a second re-auth.

---

## A14 — Logout

`GET/POST /t/{tenant}/logout` · owner `M2.2` + `M2.5` · `019` §5.1 A14

**Purpose.** Confirmation with **three escalating actions**, because "sign out" and "sign out
everywhere" are different security operations with different costs (research §5).

```
      +--------------------------------------------------+
      |  ◧ logo   Acme IAM                              |
      |                                                  |
      |              ▼ Sign out?                        │
      |                                                  |
      |   You're signed in on 3 devices.                │  ← session count (a-session-row summary)
      |                                                  │     from M2.2
      |   [======== Sign out ========]                  │  ← primary: this device only
      |                                                  |
      |   [ Sign out of other sessions ]                │  ← secondary: everything but here
      |                                                  |
      |   ─────────────────────────────────────────     │
      |   [ Sign out everywhere ]                       │  ← DISTINCT security action, visually
      |     ⚠ This signs you out on every device,       │     separated; own confirmation + latency
      |       including this one.                       │     honesty ("This can take a moment.")
      |                                                  │     (Q13)
      |   Need help?  Contact your admin                 │
      +--------------------------------------------------+
```

**Slots.** `Title` "Sign out?" · session-count summary region (`a-session-row`) · primary "Sign
out" · secondary "Sign out of other sessions" · distinct "Sign out everywhere" (own confirmation +
latency copy).

**Design decisions (research §5, Q13).**

- **Three escalating actions, not one.** A user who suspects compromise needs "sign out everywhere";
  conflating it with a normal sign-out hides the security affordance.
- **Latency-honesty copy** — global revocation is not instant; claiming it is erodes trust when the
  next device still works for a second.
- **RP-initiated logout** (engine-driven, `id_token_hint`-less) renders this page as the
  confirmation step; a logout with a valid `id_token_hint` and a registered post-logout redirect may
  skip the interstitial (OIDC RP-Initiated Logout).
- Revocation **itself** is `M2.2` scope — this wireframe reserves the slot and the copy (Q13).

> **`033` build note (A14-lite, built 2026-11-09).** The sibling slice ships the **two-action
> lite** version: `GET /t/{tenant}/logout` renders the confirm (`Sign out?` / *"This will sign you
> out on this device only."* / primary `Sign out` + `Cancel`) in the **account shell** when a
> session resolves, and directly in `shell-auth` (signed-out state, no account nav — its links
> would dead-end) when none does. `POST /logout` is origin-checked, resolves the session, ends it
> (`authn.session.ended`, `end_reason='logout'`), sweeps **both** cookie names and 303s
> `?state=signed_out` — idempotent and cookie-independent (CVE-2025-12390). A resolve **fault** is
> a 500 with **no sweep**: a fault must never look like a successful sign-out.
>
> **`032ed` build note (A14 full, built 2026-11-19).** The three items above now ship as **A14 full**
> in S4d (`032ed` §9): `GET /t/{tenant}/logout` renders the session-count summary (`a-session-row`
> over `SessionReader.ListSessions`), `[ Sign out of other sessions ]` and
> `[ Sign out everywhere ]` with the latency-honesty copy over the same confirm. **Count line:**
> *"You're signed in on N devices."* with **N=1 ⇒ *"You're signed in on 1 device."*** — this
> supersedes `033`'s *"This will sign you out on this device only."* for **every** N (`032ed` §15
> C36, `033` §15 Round 3 F3; that sentence survives **only** as the seam-absent/read-fault
> fallback), and `session_bootstrap_integration_test.go` was touched accordingly (the N=1 assertion
> now expects the count). **Still not built:** the RP-initiated logout interstitial
> (`033` §7.2 **L2**, `032ed` §18 Q1 = deferred — `/end_session` still does not clear the cookie; it
> is denied server-side and swept at the next `/logout`).

**States (V2).** Loading = action busy + "Signing out…". Empty = n/a. Error = revocation failure →
`a-alert`, offer retry + "your local session was cleared anyway" honesty.

---

## A15 — Auth error

`GET /t/{tenant}/error` · owner `M2.5` · `019` §5.1 A15

**Purpose.** The single error interstitial for the authorize flow, with **two modes** (research §7).

### Attributable mode (client is known & trusted)

```
      +--------------------------------------------------+
      |  ◧ logo   Acme IAM                              |
      |                                                  |
      |            ▼ You can't sign in right now         │  ← human headline; NEVER the error code
      |                                                  │
      |   Acme Analytics couldn't complete the request.  │  ← client name (stored registration, I6)
      |                                                  │
      |   [ Return to Acme Analytics ]                  │  ← back to registered redirect_uri
      |                                                  │
      |   <details> Technical details                    │  ← collapsed; developer audience only
      │     error: access_denied                        │     (error / error_description / error_uri)
      │     error_description: ...                      │     (`R` §7 — RFC 6749: description is for
      │   </details>                                    │      the client dev, not the end user)
      |                                                  |
      |   Need help?  Contact your admin                 │
      +--------------------------------------------------+
```

### Unattributable mode (invalid `redirect_uri` / unknown client)

```
      +--------------------------------------------------+
      |  ◧ logo   Acme IAM                              |
      |                                                  |
      |            ▼ Something went wrong                │  ← terminal; generic copy
      |                                                  │     NO outbound link to an untrusted client
      |   We couldn't complete that request.             │     (attack 3 / open-redirect)
      |   Please try again, or contact your admin.       │
      |                                                  |
      |   Need help?  Contact your admin                 │  ← help slot ONLY
      +--------------------------------------------------+
```

**Slots.** Attributable mode: `Title` "You can't sign in right now" · client-name region ·
"Return to…" link (`a-link`) · collapsed `<details>` technical region. Unattributable mode:
`Title` "Something went wrong" · generic copy · help slot only.

**Design decisions (research §7).**

- **`error_description` never appears in the headline.** RFC 6749 is explicit that it is for the
  *client developer*; showing it to the end user leaks internals and confuses. It lives in the
  collapsed `<details>` in attributable mode only.
- **`access_denied` is neutral/amber, not red** (§5.3) — a user declining consent is a valid choice.
  Red is reserved for `server_error` and genuine faults.
- **Unattributable is terminal.** With no trusted `redirect_uri`, there is nowhere safe to send the
  user — so there is no "Return to…" button at all, only the help slot. This is the open-redirect
  control (attack 4).

**States (V2).** Loading = n/a (this is a terminal render). Empty = n/a. Error = the *page is* the
error; two modes above.

> **`032ed` build note (both error modes, built 2026-11-19).** A15 ships at
> `GET /t/{tenant}/error` (`032ed` §10) in **both** drawn modes. Unattributable is the default: a
> fixed title-table headline (never the raw code), generic copy, collapsed `<details>` and the help
> slot — **no** outbound link. Attributable builds `[ Return to … ]` from the **stored row's**
> exact `redirect_uri` + `error` + `state` and **never** carries `error_description` in the href
> (§18 **Q3 = A′** — the `desc` query value was the one caller-controlled string that could put
> attacker prose onto a real RP's callback). **Deviation (§18 Q6 = A):** nothing feeds a live
> `authRequestID` to `/error` in v1, so the attributable mode is **built but reachable only by a
> crafted URL** — `contract.ClientReader` ships as a real, tested seam for wireframe fidelity (this
> section draws two modes), **not** because an engine error-redirect is wired (`zitadel/oidc`'s
> `TryErrorRedirect` goes straight to the RP or answers 400; `provider.go` configures no error
> endpoint). `access_denied` renders the amber variant.

---

## A16 — Session expired / continue

`GET /t/{tenant}/login?next=…` · owner `M2.5` · `019` §5.1 A16

**Purpose.** A **dedicated interstitial** when a session dies mid-action, so the user can resume —
never an abrupt bounce to a blank login (research §7).

**Route shape (resolved — see `021` §7.1 F6).** A16 is **not a new route**; it is the **login route
(A1) rendering a distinct template** when the machine carries a stored pending action that died
with the session. Same `authRequestID`, same shell, different template + primary action. There is no
separate `/expired` URL to bookmark — which is also why the pending action is read from stored
server state and never from a request param (attack 4).

```
      +--------------------------------------------------+
      |  ◧ logo   Acme IAM                              |
      |                                                  |
      |        ⚠ Your session has expired                │  ← a-alert role="alert" (GOV.UK banner
      |                                                  │     mechanics); focus on load
      |   Sign in again to continue where you left off.  │
      |                                                  │
      |   You were about to: change your recovery        │  ← pending action from STORED authorize
      |   email                                          │     state — never from a request param
      |                                                  │     (attack 4)
      |   [==== Sign in and continue ====]               │  ← preserves state/nonce/code_challenge
      |   [ Cancel ]                                     │  ← → access_denied to registered redirect_uri
      |                                                  |
      |   Need help?  Contact your admin                 │
      +--------------------------------------------------+
```

**Slots.** `Title` "Your session has expired" · `a-alert` expiry banner (role="alert", focus on
load) · pending-action region (read from stored state) · primary "Sign in and continue" · `Cancel`.

**Design decisions (research §7, Q14).**

- **Dedicated interstitial, not an abrupt bounce.** The user keeps their pending action; the
  `authRequest`'s stored `state`/`nonce`/`code_challenge` are preserved across the re-auth so the
  original authorize completes intact.
- **The pending action is read from stored state**, never from a `next=` request param echoed back —
  that is the open-redirect vector (attack 4). `next=` is validated to a same-host relative path or a
  registered `redirect_uri` (I4).
- **`prompt=none` renders nothing** (I5) — this page is the *interactive* case only; the silent case
  returns a bare `error=login_required` redirect.
- **Pre-expiry warning is post-`M2.2`** (Q14) — NIST *MAY*s a "20s to extend" warning, WCAG 2.2.1's
  20-second rule binds the moment a visible timer exists, and the timer needs session-lifetime
  config (`M2.2`/`D017`) to drive it. The expired interstitial is the v1 must-have.

**States (V2).** Loading = `Sign in and continue` busy → resumes A1→A2→destination. Empty = n/a
(only reachable with a stored pending action; no stored action → plain A1). Error = invalid/absent
stored state → A15 attributable mode.

> **`032ed` build note (A16, built 2026-11-19).** A16 ships as its own template
> (`session-expired.html`, `032ed` §11) — alert banner, pending-action label, primary
> `Sign in and continue`, `[ Cancel ]` and the help slot — **deviation (C9):** it renders from
> **`/error?error=login_required`** (the `handleError` route, not the login route the drawing
> heads), because no live id exists to resume a flow with in v1. A live stored row renders the
> primary button linking that row's id; without one the page shows banner + help slot and no
> outbound control. `[ Cancel ]` carries `error=access_denied` + the row's `state` and, like A15,
> **never** `error_description` (§18 Q3 = A′); both controls are byte-exact matched against the
> registered `redirect_uris`. Statuses (`032ed` §10): the gate answers 302 with a code-only
> `Location`, the render answers **401**, an injected `error_description` answers 400.

---

## A11–A16 cross-checks

| Check | A11 | A12 | A13 | A14 | A15 | A16 |
| --- | :-: | :-: | :-: | :-: | :-: | :-: |
| V4 generic / neutral error taxonomy | ✓ | ✓ | ✓ | ✓ | **✓ (amber)** | ✓ |
| V5 no reflection of request content | ✓ | **✓ (Referrer-Policy)** | ✓ | ✓ | **✓ (stored client only)** | **✓ (stored `next=`)** |
| V8 focus-trapped modal / two modes | — | — | **✓ modal** | — | **✓ two modes** | ✓ |
| V6 correct `autocomplete` | — | `new-password` | — | — | — | — |
| Anti-enumeration / open-redirect control | **✓** | ✓ | ✓ | ✓ | **✓** | **✓** |
| Draws loading / empty / error | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ |
