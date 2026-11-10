# 021a — Sign-in & consent wireframes (UX.2, pages A1–A5)

> **Status**: `APPROVED` (2026-10-17 — UX.2).
> **Parent**: [`021-auth-flow-wireframes.md`](021-auth-flow-wireframes.md) — read §3–§6 first (the
> step machine, render contract, state triad, standards & attacks all live there).
> **Pages**: A1, A2, A3, A4, A5 · **Feeds**: `M2.5`, `M2.3` (A3), `M2.4` (A4).
> **Research**: `R` §2 (login), §6 (consent), §7 (accessible states).

All wireframes are drawn **inside the auth shell** (`020c` §2: header logo + product name, centered
card, skip link, fixed help slot) and use **tokens only — no custom CSS** (constraint 3). The default
tenant theme is shown; the branded theme is a token swap proved at `020a` §9.4.

Convention: `+--+` card edges, `[ ]` input, `[====]` primary button, `( )` secondary/link button,
`▼` the page `<h1>`, `⋯` repeated field. States are drawn as annotations, not separate canvases,
unless the state *changes the layout materially*.

> **S2 build note (`032c`, built 2026-10-29 — three deliberate omissions, user decisions
> `032c` §8 Q3/Q4/Q5 = A).** The first shipped implementation of A1/A2/A5 (slice S2 of the
> authn-flows rework) renders **less** than these wireframes, on purpose — each omission is
> recorded in [`032c` §8](../M2-authentication/032c-signin.md) with its reason, and each returns
> with the slice that owns its target:
> 1. **(Q3) No SSO buttons, no passkey primer, no `Create an account`, no `Forgot password?`**
>    on A1/A2 — every one of those targets (`/register`, `/recover`, the `/webauthn` login entry)
>    is `032d`/`032e`, and rendering a link to a 501 is exactly the dead end these wireframes
>    reject. The auth shell's own `Forgot your password?` link is what `032c` D14 makes non-broken
>    in the meantime (a real HTML page with the recovery copy, not JSON).
> 2. **(Q4) A1's identifier label ships as the fixed literal `"Email or username"`** — the
>    tenant-configurable-text variant of `021a` §A1 needs an `authn.login.identifier_label`
>    tenant-config key and an admin surface to set it; both are M5.1 obligations, so S2 ships the
>    default rather than a key nothing can write.
> 3. **(Q5) A2 has no `Stay signed in on this device` checkbox** — no first-party browser session
>    cookie exists yet (the session row is created per-authorization), so the checkbox would
>    persist nothing. It lands with the session-cookie bootstrap slice. **Delivered: `033`
>    (2026-11-09) ships the checkbox** — opt-in, never pre-checked, persisted server-side on
>    `auth_requests.remember_session` (`000011`), honoured at `finalize` where the session cookie
>    gains `Max-Age` (see the `021a` §A2 delivery note).
>
> Everything else in A1/A2/A5 — identifier-first, PRG, the `Not you?`/`[Switch]` re-entry link,
> the `a-identity` line, the scope list, Allow/Deny — **is** built in S2.

---

## 0. Why we're building this

### Problem statement

The sign-in surfaces (A1–A5) have no wireframe. These are the pages every user hits first and the
pages a credential-harvesting attacker imitates: the identifier step, the password/passkey/OTP
credential render, the passkey sign-in, the MFA challenge, and the custom OIDC consent screen. `M2.1`'s
stub proves a request/response loop exists but carries no interaction model, no enumeration posture
and no accessibility contract — so the highest-consequence surface in the product would be designed
by accident.

### Value

Fixes the sign-in interaction once — **identifier-first with a policy-driven second step** — so that
passkeys (`M2.3`), TOTP (`M2.4`), federation (`M2.6`) and any future factor become *render
decisions* rather than re-architectures, and bakes in the generic-error, tokens-only and WCAG 2.2 AA
requirements that are expensive to retrofit. It is the input `M2.5`/`M2.3`/`M2.4` build against.

### Criticality & priority

*Product*, part of `UX.2`, **now** — it is the design gate for the M2 authentication proof gate
(`M2`'s "OIDC login round-trip with passkey + MFA by tenant policy"). Blast radius if absent/wrong:
a weak sign-in design is a **security and accessibility defect at the same time** (enumeration leaks,
harvestable overlays, WCAG failures on the forms auditors inspect first), and a late change to the
sign-in architecture re-ripples through `M2.3`/`M2.4`/`M2.6`. **Task id + Depends → Done when:**
`UX.2` · `UX.0`, `UX.1` → *wireframes for each page approved; feeds 2.3, 2.4, 2.5*. Design-only;
parallel-safe with `UX.3`/`UX.4`/`UX.5`.

---

## A1 — Sign-in (identifier)

`GET/POST /t/{tenant}/login` · owner `M2.5` · `019` §5.1 A1

**Purpose.** The single entry to the whole auth family. Collects the identifier and lets the machine
decide the second step — **this is the identifier-first decision (Q2)**, so there is deliberately
**no password field here**.

```
      +--------------------------------------------------+
      |  ◧ logo   Acme IAM                              |  ← auth shell header (branding tokens)
      |                                                  |
      |                 ▼ Sign in                        |  ← <h1> Title
      |                                                  |
      |   Email                                          |  ← visible label (C2); tenant-configurable
      |   [ alice@acme.example________________________ ] |     text: "Email" / "Email or username"
      |                                                  |
      |   [======== Continue ========]                   |  ← a-button primary, busy state on submit
      |                                                  |
      |   ───────────  or sign in with  ───────────      |  ← divider (below identifier, Q5)
      |                                                  |
      |   [ Continue with SSO — Okta ]                   |  ← a-button secondary; tenant-configured
      |   [ Continue with Google ]                       │     list from tenant policy
      |                                                  |
      |   New here?  Create an account                   │  ← a-link → A6
      |                                                  |
      |   Need help?  Contact your admin                 │  ← a-help-slot — FIXED position (C6)
      +--------------------------------------------------+
```

**Slots.** `Title` "Sign in" · `Form{action:/login, identifier, autocomplete:"username webauthn",
submit:"Continue"}` · `Alternate[]` = SSO buttons (tenant-configured, **below** the identifier, Q5)
+ "Create an account" · `Footer` help slot.

**Machine behaviour.** Submit POSTs the identifier, the machine records it, and **always advances to
A2 with a uniform response shape and timing** (I1, §6.2 attack 1). It does not branch on "does this
user exist" — that is the OWASP-conformant default (Q3). If the tenant is configured for federated
home-realm-discovery by email domain, the Continue button may short-circuit to the IdP redirect —
that redirect is *uniform for a domain*, never for a single account.

**States (V2).**

| State | Drawing |
| --- | --- |
| loading | `Continue` → busy (`a-spinner` + label retained, `aria-disabled` on inputs); `role="status"` "Signing in…" |
| empty | n/a — A1 always has the identifier field |
| error | **never** an "unknown user" error. A syntactically invalid email is a *field* inline error ("Enter a valid email address.") — that is format validation, not existence. A failed Continue is never rendered as an error; it is always a redirect to A2 |

**Accessibility.** `autocomplete="username webauthn"` is load-bearing — it is how the browser offers
the passkey via conditional UI (A3). The help slot is in the fixed position (C6). One `<h1>` (C3).

**Notes.** No "remember me" here (Q4 is post-auth). No CAPTCHA on the first attempt.

---

## A2 — Credential step (policy-driven render)

`GET/POST /t/{tenant}/login` (step 2) · owner `M2.5` · `019` §5.1 A2

**Purpose.** Renders the credential the **tenant policy selects** for this user after A1. The wireframe
below is the *password* render; A3/A4 are the passkey and OTP renders of the same step (they share
this shell, differ in `Form`).

```
      +--------------------------------------------------+
      |  ◧ logo   Acme IAM                              |
      |                                                  |
      |                 ▼ Sign in                        |
      |                                                  |
      |   alice@acme.example        Not you?             │  ← identifier shown as static text +
      |   (a-link "Not you?" → back to A1)               │     change affordance (I3 re-enterable)
      |                                                  |
      |   Password                                       |
      |   [ ••••••••••••••••________________ ]  [Show]    │  ← a-password; paste allowed; toggle
      |                                                  │     (NIST: no cognitive-function test)
      |                                                  |
      |   Forgot password?                              │  ← a-link → A11 (right-aligned slot)
      |                                                  |
      |   [======== Sign in ========]                   │
      |                                                  |
      |   ⚠ Email or password is incorrect.              │  ← a-form-summary, role="alert", focused
      |                                                  │     (amber/neutral — NOT red, §5.3)
      |   ───────────  or  ───────────                   |
      |   [ Sign in with a passkey ]                     │  ← a-button secondary → A3
      |                                                  |
      |   Need help?  Contact your admin                 │  ← a-help-slot (fixed)
      +--------------------------------------------------+
```

**Slots.** `Title` "Sign in" · `Form{password, autocomplete:"current-password", showPassword:true,
submit:"Sign in"}` · `Alternate[]` = "Sign in with a passkey" (→ A3), "Forgot password?" (→ A11),
"Not you?" (→ A1) · `Error` generic.

**Render selection.** After A1 the machine consults tenant policy + user state and renders one of:
**password** (above), **passkey** (A3's primer), **OTP** (A4), or **federated redirect** (no page).
This is the identifier-first payoff: a new factor is a new `Form` here, not a new route (Q2).

**States (V2).**

| State | Drawing |
| --- | --- |
| loading | `Sign in` busy; `role="status"` "Signing in…" |
| empty | n/a |
| error | **one** generic message for the whole form (§5.3). Never names which credential failed. Never distinguishes "no such user" from "wrong password" (Q3). Repeat failure → throttle copy + recovery link, no retry-count leak |

**"Stay signed in" (Q4) — pre-auth checkbox on the credential screen.** A checkbox on **A2**
(recommended in this revision, per user decision Q4) — not a post-auth prompt. The control is
opt-in, never default-on; retention window is tenant policy. (The earlier prompt sketch has been
superseded.)

The checkbox is placed beneath the credential field (or in the action area, with the primary button)
and reads "Stay signed in on this device" with help text; the warning about shared devices appears in
the hint text per tenant policy. The checkbox is **opt-in, never pre-checked**. The retention window
is tenant policy (`D017`). (Earlier post-auth prompt sketch superseded.)

> **Delivered (`033`, built 2026-11-09).** The checkbox is rendered on A2 exactly as specified
> ("Stay signed in on this device" / *"Don't use this on a shared device."*), never pre-checked,
> and persists **server-side** on `authn.auth_requests.remember_session` (migration `000011`) — a
> step-state column, not a cookie and not a hidden field carried across steps (`033` D9, umbrella
> D-S3). It is read only at `finalize`, where an A2 `remember=1` turns the browser-session session
> cookie into `Max-Age ≈ absolute TTL` (`033` D8). Idle/absolute expiry remain authoritative on the
> server; the checkbox only decides the browser's cookie lifetime. The tenant-configurable
> shared-device hint key stays M5.1 (`033` §8 Q4).

**Accessibility.** `autocomplete="current-password"`; password manager and paste fully allowed
(NIST §3.1.1/ASVS). Show-password toggle is a real `<button>`, not a JS-only eye. Error summary
receives focus after the htmx swap (C4).

**NIST/ASVS constraints baked in.** No composition rule hints ("must contain a symbol") — only the
tenant's minimum length and, if applicable, blocklist rejection reason. No forced periodic rotation.
≥15-char (or 8-char + MFA) enforced by `M1.4`, not by the UI nagging.

---

## A3 — Passkey sign-in

`POST /t/{tenant}/login/passkey` · owner `M2.3` · `019` §5.1 A3

**Purpose.** The **explicit** "sign in with a passkey" path. (Conditional UI means the passkey is
*also* offered via the A1 autofill — this page is for when the user clicks the button.)

```
      +--------------------------------------------------+
      |  ◧ logo   Acme IAM                              |
      |                                                  |
      |          ▼ Sign in with a passkey                |
      |                                                  |
      |   Use the passkey saved for acme.example —       │  ← RP-owned primer BEFORE the OS dialog
      |   on this device, or on your phone.              │     (so the browser prompt is not a surprise)
      |                                                  |
      |   [==== Continue with a passkey ====]            │  ← a-button primary → WebAuthn get()
      |                                                  |
      |   [ Use another sign-in method ]                 │  ← ALWAYS present (escape hatch) → back to A2
      |                                                  |
      |   Don't have your device?  Use a backup code     │  ← a-link → A4 backup-code path
      |                                                  |
      |   Need help?  What is a passkey?                 │  ← help slot content varies (C6), position fixed
      +--------------------------------------------------+
```

**Slots.** `Title` "Sign in with a passkey" · primer copy (`a-panel`) · `Form{primary:"Continue with a
passkey"}` triggers WebAuthn · `Alternate[]` = "Use another sign-in method" (→ A2, never removed),
"Don't have your device?" (→ A4).

**States (V2).**

| State | Drawing |
| --- | --- |
| loading | `Continue` busy while the OS dialog is open; `role="status"` "Waiting for your passkey…" |
| empty | n/a |
| error | **`NotAllowedError` is swallowed → fall back to A2 silently, never a dead-end** and never a silent downgrade to a *weaker* factor without the user seeing A2. Cross-device: render the hybrid QR (`a-qr`) with "Scan with your phone" and a cancel |

**Design decision (research §3).** The browser/platform dialog is *not* ours to style — our job is
the **primer before** (so the user knows why a prompt is appearing) and the **escape after** (so a
failure is never a dead-end). "Use another sign-in method" is on screen at all times.

---

## A4 — MFA challenge

`GET/POST /t/{tenant}/mfa` · owner `M2.4` · `019` §5.1 A4

**Purpose.** The second factor challenge when policy requires (or offers) MFA after A2.

```
      +--------------------------------------------------+
      |  ◧ logo   Acme IAM                              |
      |                                                  |
      |            ▼ Enter your verification code        |
      |                                                  |
      |   Open your authenticator app and enter the      │
      |   6-digit code.                                  │
      |                                                  |
      |   Verification code                              |
      |   [ 1 2 3 4 5 6 ]                                │  ← ONE real <input>, autocomplete=
      |                                                  │     "one-time-code", inputmode="numeric";
      |                                                  │     segmented look is CSS enhancement only
      |                                                  |
      |   [======== Verify ========]                    │
      |                                                  |
      |   ⚠ That code didn't work. Codes change every    │  ← 1st failure = category hint (§5.3)
      |     30 seconds. Try again.                       │     (amber/neutral)
      |                                                  |
      |   Use a backup code                            │  ← a-link → A4 backup-code render
      |   (optional mode only) Skip for now             │  ← hidden entirely when policy requires MFA
      |                                                  |
      |   Need help?  Contact your admin                 │
      +--------------------------------------------------+
```

**Slots.** `Title` "Enter your verification code" · `Form{otp, autocomplete:"one-time-code",
inputmode:"numeric", submit:"Verify"}` · `Alternate[]` = "Use a backup code", "Skip for now"
(**only** when policy is optional).

**States (V2).**

| State | Drawing |
| --- | --- |
| loading | `Verify` busy; status "Verifying…" |
| empty | **policy requires MFA + nothing enrolled → blocking redirect to A9 enrolment**, never an empty form. Policy optional → the "Skip for now" affordance is the empty path |
| error | 1st failure: category hint ("codes change every 30s"). Subsequent: generic. Throttle: coarse + recovery link. **No** "invalid code" without a next step |

**Design decisions.** **One real input**, segmented visuals are CSS-only (a segmented control that
is 6 separate inputs breaks paste and password managers — `R` §4). Backup-code entry reuses this
layout with a different label and `a-secret` styling. The "Skip" affordance is *removed from the
DOM* when MFA is required — not disabled (C5).

> **S3 build note (`032d`, built 2026-11-03).** (1) The `(optional mode only) Skip for now` link
> has **no render condition** in the shipped build: the tenant policy enum is `off|required`
> (`032d` §7 R4) — there is no optional mode to skip, so the wireframe's optional branch never
> renders. If an `optional` value is ever added, the link returns with it (flagged for UX.3/M5.1).
> (2) Backup entry is the same page with the label switched to `Backup code` on the `a-otp` input
> (9 chars, `dddd-dddd`, `032d` D6/§5.12) — the wireframe's `a-secret` styling for the backup
> input is not applied; §5.12 pins one `a-otp` partial for both modes.
>
> **Session-bootstrap build note (`033`, built 2026-11-09) — the remember-device opt-in slot
> (A4-D).** A4 gained one more optional control, added by the sibling slice: a **`Remember this
> device`** checkbox above the primary button, rendered **only** when the tenant's
> `mfa.remember_seconds > 0`, never pre-checked, with the help copy *"Skip this check on this
> device for up to N hour(s)."* (`N` = `remember_seconds` in whole hours, singular for 3600). Ticking
> it issues an HMAC remember cookie on successful verification; the challenge interposition then
> skips ahead to consent on a later login. It is **never** offered on the enrolment path
> (`032d` A9) — a subject without a verified secret must enrol, remembered or not.

---

## A5 — Consent

`GET/POST /t/{tenant}/consent` · owner `M2.5` · `019` §5.1 A5 · **custom page, `016` §7.6a**

**Purpose.** The OIDC consent screen. The engine renders none (`016` §7.6a) — this is fully ours.
It shows **what the app is asking for, in plain language**, and offers Allow/Deny.

```
      +--------------------------------------------------+
      |  ◧ logo   Acme IAM                              |
      |                                                  |
      |          ▼ Acme Analytics wants access           │  ← stored-registration client name ONLY (I6)
      |                                                  │     + verified logo if available
      |   Signed in as alice@acme.example  [Switch]      │  ← who is consenting + switch affordance
      |                                                  |
      |   This app will be able to:                      │
      |                                                  │
      |   ▸ View your profile                           │  ← a-consent-scopes row: icon + title
      |     Name, email, avatar                         │     + description line
      |   ▸ Read and write your posts                   │  ← grouped action:resource rows (Q8)
      |     Create, edit and delete posts you own       │     "Posts: read and write"
      |   ▸ See your group memberships                 │
      |     Read-only                                   │
      |                                                  |
      |   [======== Allow ========]                     │  ← a-button primary
      |   [ Deny ]                                       │  ← a-button secondary — ALWAYS visible (Q8),
      |                                                  │     never an "×", never hidden
      |                                                  |
      |   Need help?  About data sharing                │
      +--------------------------------------------------+
```

**Slots.** `Title` "{client} wants access" · `Client{name, logoURL}` from **stored registration
only** · `Scopes[]` grouped `action:resource` rows (Q8) · `Form{allow, deny}` · signed-in user +
"Switch".

**Design decisions (research §6).**

- **Grouped, not flat.** Scopes group by resource with concatenated actions ("Posts: read and write")
  — an `action:resource` taxonomy makes this mechanical, which is why Q8 commits to it.
- **No per-scope checkboxes in v1** (Q8) — the request is All-or-Nothing (Allow/Deny). Checkboxes
  are Low-tier-evidence and add a whole grant-management surface.
- **Deny is a first-class, visible button**, not a corner "×" — a user who does not want to grant
  must be able to find "no".
- **Zero reflection of request params** (I6, attack 3). Client display strings come from stored
  registration. A malicious `client_name` in the authorize request is never rendered — this is the
  credential/identity-spoofing control.
- **Dual display strings** (Microsoft pattern): a user-facing and an admin-facing phrasing per
  scope, because a tenant admin's consent prompt and a citizen's differ in register.

**States (V2).**

| State | Drawing |
| --- | --- |
| loading | `Allow`/`Deny` busy; status "Redirecting…" |
| empty | **no scopes requested → `invalid_request` → A15**, never a consent page with zero rows |
| error | `access_denied` is **neutral/amber**, not red (§5.3) — declining is a valid choice, not a fault |

**Silent path.** `prompt=none` **never reaches this page** (I5) — it returns a bare redirect with
`error=login_required` when consent/interaction is required but cannot be shown.

---

## A1–A5 cross-checks

| Check | A1 | A2 | A3 | A4 | A5 |
| --- | :-: | :-: | :-: | :-: | :-: |
| V6 correct `autocomplete` | `username webauthn` | `current-password` | — | `one-time-code` | — |
| V4 generic-error taxonomy | ✓ (never errors) | ✓ | ✓ (silent fall-back) | ✓ | ✓ (amber) |
| V5 no reflection of request content | ✓ | ✓ | ✓ | ✓ | **✓ (client name)** |
| V7 help slot fixed position | ✓ | ✓ | ✓ | ✓ | ✓ |
| Tokens only, no custom CSS | ✓ | ✓ | ✓ | ✓ | ✓ |
| Draws loading / empty / error | ✓ | ✓ | ✓ | ✓ | ✓ |
