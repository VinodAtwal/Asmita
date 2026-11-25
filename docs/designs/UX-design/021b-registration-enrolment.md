# 021b — Registration & enrolment wireframes (UX.2, pages A6–A10)

> **Status**: `APPROVED` (2026-10-17 — UX.2).
> **Parent**: [`021-auth-flow-wireframes.md`](021-auth-flow-wireframes.md) — read §3–§6 first.
> **Pages**: A6, A7, A8, A9, A10 · **Feeds**: `M2.5` (A6–A7), `M2.3` (A8), `M2.4` (A9–A10).
> **Research**: `R` §3 (registration + attribute collection), §4 (passkey enrolment), §5 (TOTP/backup).

## 0. Why we're building this

### Problem statement

Registration and enrolment (A6–A10) has no wireframe. Attribute collection must honour the tenant
attribute schema (`M1.3`), and the passkey/TOTP enrolment moments are the highest drop-off point in
the whole auth family — so building them without a design means each engineer invents the moment,
the copy and the skip affordance.

### Value

Fixing the enrolment interaction once — attribute-driven forms from the `M1.3` compiled schema,
dismissible passkey enrolment with a server-side re-ask schedule, TOTP with QR + manual + verify,
display-once backup codes — lets `M2.3`/`M2.4`/`M2.5` build against a reviewed contract rather than
improvising on the surface users abandon most.

### Criticality & priority

*Product*, part of `UX.2`, **now** — it is the design gate for the `M2` authentication proof gate.
Blast radius if wrong: enrolment drop-off plus a recovery-posture gap (no backup codes) that surfaces
only in an incident. **Task id + Depends → Done when:** `UX.2` · `UX.0`, `UX.1` → *wireframes for
each page approved; feeds 2.3, 2.4, 2.5*. Design-only; parallel-safe with `UX.3`/`UX.4`/`UX.5`.

---

Registration is a **staged** flow (progressive disclosure): A6 collects the minimum to create the
account, A7 collects the tenant's profile attributes from the `M1.3` attribute schema, then A8/A9/A10
are the enrolment steps offered per tenant policy. Each stage is a redirect (I1), each is
re-enterable (I3).

---

## A6 — Registration start

`GET/POST /t/{tenant}/register` · owner `M2.5` · `019` §5.1 A6

**Purpose.** The minimum viable sign-up: an identifier and an auth-method choice. Deliberately
**not** a long form — attribute collection is A7's job (progressive disclosure, `R` §3).

```
      +--------------------------------------------------+
      |  ◧ logo   Acme IAM                              |
      |                                                  |
      |            ▼ Create your account                 |
      |                                                  |
      |   Email                                          │
      |   [ alice@acme.example________________________ ] │  ← identifier (email default from tenant config, 017)
      |                                                  │     email is VERIFIED before activation
      |                                                  |
      |   How would you like to sign in?                │  ← a-radio-group (method choice, per policy)
      |   ( ) Use a passkey                             │  ← recommended / shown first when available
      |   ( ) Use a password                            │     ALWAYS a non-passkey path exists (no lockout)
      |                                                  │
      |   Password                                      │  ← rendered only when "password" chosen
      |   [ ••••••••••••••••________________ ]          │  ← autocomplete="new-password"
      |   [ ••••••••••••••••________________ ]          │
      |                                                  |
      |   [======== Create account ========]            │
      |                                                  |
      |   Already have an account?  Sign in             │  ← a-link → A1
      |                                                  |
      |   Need help?  Contact your admin                 │
      +--------------------------------------------------+
```

**Slots.** `Title` "Create your account" · `Form{identifier(email), authMethod(radio), password?,
submit:"Create account"}` · `Alternate[]` = "Sign in" (→ A1).

**Design decisions (research §3).**

- **Minimal first screen.** Identifier + method + (conditional) password only. Progressive
  disclosure is strongly supported (`R` §3); the "80%-of-content" heuristic that would justify more
  fields is Low-tier and is *not* relied on.
- **Email as identifier**, verified **before activation** — which is *why* A6 can be enumeration-safe
  without the "If an account exists…" hedge that A11 needs: a duplicate submit simply re-sends the
  verification email rather than revealing "already registered". This is a direct consequence of the
  verify-before-activate ordering (Q9-adjacent; recorded as a note, not a new question).
- **Server is the only authority** for any client-side format check (C1/C4). Inline email-format
  validation is a nicety; a syntactically-valid-but-unknown domain is still accepted and verified.
- **Conditional — username `@` rule (user decision 2026-10-22, `032a` §8 Q3).** A6 collects
  **email only** today, so no hint is drawn here. *If* S4/`032e` ever renders a username input on
  this page (tenant enables `username` in `login_policy.enabled_identifier_types`), it must carry
  the same persistent helper text as console C4 — *"Can't contain @ — @ is reserved for email
  addresses (you can sign in with either your username or your email)"* — plus matching inline
  copy; the server rejects via `identifiers.ErrUsernameAtSign`. Recorded here so the rule is not
  lost when the registration form grows a field.

**States (V2).**

| State | Drawing |
| --- | --- |
| loading | `Create account` busy; status "Creating your account…" |
| empty | n/a |
| error | duplicate identifier → **does not reveal "already registered"**; re-sends verification and shows a uniform "Check your email to finish setting up your account." Password policy failure → field-level reason from `M1.4` (length), **not** a composition nag |

**Build deviations (`032ea`, built 2026-11-17).**

- **The duplicate branch's copy is not rendered at all.** The drawing's uniform *"Check your email
  to finish setting up your account."* hedge assumed verify-before-activate; `032ea` D-E5/Q5=A
  activates immediately and lands identifiers at `verified=false`, so **both** branches leave A6
  with the *identical* `303` + `Location: /register/profile` + empty body + a session cookie of the
  same shape (the only asymmetry is one unobservable decoy argon2). There is nothing to hedge, and
  rendering a "check your email" page would itself be the enumeration oracle the uniform response
  exists to prevent.
- **`Full name` is added to A6** (a required text row after the email): `name` is a
  reserved, column-backed field that A7's schema can never collect, and A7 may be skipped entirely
  for a tenant with no self-writable attributes. It is rendered as *"Full name"* and required.
- **The passkey radio is conditional**: drawn only when the tenant can actually serve a ceremony
  (`Passkeys.Enabled`), i.e. never in issuer path mode. A passkey default with no ceremony route
  would produce a subject with no credential at all.
- **`Sign in` sits under the form** (`LoginPage.Alternate`) so an existing user can leave A6; the
  link preserves the authorize request's query string so an OIDC registration is not silently
  downgraded to a standalone one.
- **Errors render as a `422` re-render** (buffered, explicit status) with the summary heading
  *"We couldn't create your account"* and control-level anchors: `/password` *"must not be empty"*,
  `/confirm` *"passwords do not match"*, `/method` *"choose how you would like to sign in"*.
  `email`/`name`/`method` are preserved; the two password fields never are.

---

## A7 — Attribute collection (secondary form)

`GET/POST /t/{tenant}/register/profile` · owner `M2.5` (+ `M1.3` schema) · `019` §5.1 A7

**Purpose.** The **secondary-forms surface**: collect the tenant's declared profile attributes from
the `M1.3` attribute schema, server-validated, after the account is created but before activation
completes.

```
      +--------------------------------------------------+
      |  ◧ logo   Acme IAM                              |
      |                                                  |
      |            ▼ Tell us about yourself              │  ← <h1>; a-progress "Step 2 of 2"
      |   ▓▓▓▓▓▓▓░░░  Step 2 of 2                        │     (multi-step must feel progressive)
      |                                                  |
      |   * Full name                                    │  ← required first (a-field; * = required)
      |   [ Alice Example____________________________ ] │
      |                                                  |
      |   * Department                                   │  ← a-select from schema enum
      |   [ Engineering                           ▾ ]   │
      |                                                  |
      |   Employee ID                                    │  ← optional, deferred but present
      |   [ EMP-00123_______________________________ ]  │
      |                                                  |
      |   Manager email                                  │  ← sensitivity=sensitive → note explaining
      |   [ alice.manager@acme.example_______________ ]  │     who can see it (a-field description)
      |   Used for approvals. Visible to admins.        │
      |                                                  |
      |   [======== Continue ========]                  │
      |                                                  |
      |   ⚠ Full name is required.                       │  ← a-form-summary (server-side rejections)
      |                                                  │     + per-field error rendered by a-field (C4)
      |                                                  |
      |   Need help?  Contact your admin                 │
      +--------------------------------------------------+
```

**Slots.** `Title` "Tell us about yourself" · `Progress` step cue · `AttrSchema[]` → one `a-field`
per compiled attribute, honouring `requiredness`, `sensitivity`, `read-only`, and enum `options` ·
`Error` = server-side rejections · `Form{submit:"Continue"}`.

**Design decisions (research §3 — the heart of the `M1.3` contract).**

- **Server-side validation is the only authority.** `M1.3` compiles the schema deny-closed; the
  browser renders what the compiled schema says and the server re-validates on submit. Any client-side
  check is a nicety that may never be the enforcement point.
- **Ordering: required first, then optional, then sensitive.** Required fields are never below the
  fold of an optional one. Sensitive fields carry an inline **description** explaining visibility
  ("Visible to admins") — sensitivity without explanation is just friction.
- **Read-only attributes are rendered as read-only text, not as a disabled input** — a disabled input
  looks editable and breaks AT expectations.
- **Submitted values are preserved on rejection** (except secrets, which are never re-rendered).
- **Progress indication is mandatory.** A multi-step form without a step cue reads as "broken",
  which is the single largest abandonment cause in staged registration (`R` §3).
- **Email verified before final submit** — activation is gated on A7 completing *and* the email
  being verified (ties back to A6's ordering).

**States (V2).**

| State | Drawing |
| --- | --- |
| loading | `Continue` busy; status "Saving…" |
| empty | **schema compiled to zero attributes → skip A7 entirely** and redirect to the next policy step. An empty attribute form is never rendered |
| error | per-field error rendered by `a-field` from the compiled schema's validators + page summary; submitted values preserved |

**Build deviations (`032ea`, built 2026-11-17).**

- **The drawn `* Full name ← required first` row is not rendered here.** The name is collected once
  at A6 (`032ea` §8 Q3=A) because `name` is a reserved column-backed field that the attribute
  schema cannot declare, and A7 must keep its *"skip entirely when empty"* state true.
- **Zero attributes ⇒ `303` to the next step**, exactly as drawn — implemented as
  `len(fields) == 0 ⇒ nextRegistrationStep` (so a tenant that publishes nothing still reaches A8,
  and an unpublished tenant is not an error: `contract.ErrNoActiveSchema` maps to an empty list;
  every other failure is a terminal 500).
- **Rendering is per-`Kind`**: string-ish → `a-input`; number/date → `a-input type=number|date`;
  boolean → `a-checkbox`; `enum` ≤4 → `a-radio-group`, >4 → `a-select`; `array` → `a-textarea`
  (one value per line); read-only → static text, **never a `disabled` input**. Four of those rows
  self-wrap (no `a-field` label) so the attribute name is never printed twice.
- **Bucket order is required → optional → optional∩sensitive** (required wins over sensitivity;
  declaration order stable inside each bucket). A sensitive row carries its visibility hint.
- **Errors render as a `422` re-render** with the summary heading *"We couldn't save your details"*,
  every failing attribute named at its control, and the accepted values preserved. A blank input
  encodes as `null` (clearing), never `""` — so `required` actually fires and a cleared value
  actually disappears.

---

## A8 — Passkey enrolment

`GET/POST /t/{tenant}/register/passkey` · owner `M2.3` · `019` §5.1 A8

**Purpose.** Offer (never force) passkey creation during registration. **Post-login and account-
creation nudges beat mandatory enrolment by a wide margin** (Microsoft ~25% vs <1%; Yahoo! JAPAN 97%
from the prompt; FIDO found mid-sign-in prompts underperform) — `R` §4, Q6.

```
      +--------------------------------------------------+
      |  ◧ logo   Acme IAM                              |
      |                                                  |
      |        ▼ Add a passkey for faster sign-in        │  ← benefits-led primer BEFORE the OS dialog
      |                                                  │     (name the platform unlock feature when
      |   A passkey lets you sign in with your face,     │     detectable; generic fallback otherwise)
      |   fingerprint or device PIN — no password to     │
      |   remember or leak.                             │
      |                                                  |
      |   [==== Create a passkey ====]                   │  ← a-button primary → WebAuthn create()
      |   [ Skip for now ]                               │  ← a-button secondary; server-side re-ask
      |                                                  │     schedule + cooldown (never re-prompt
      |                                                  │     this session after skip)
      |                                                  |
      |   ✓ Passkey created for "iPhone 15"              │  ← post-creation CONFIRMATION PAGE (not a toast)
      |     You can add another one in Settings.         │     (a-alert success) — Q6
      |                                                  |
      |   Need help?  What is a passkey?                 │
      +--------------------------------------------------+
```

**Slots.** `Title` "Add a passkey for faster sign-in" · benefits primer (`a-panel`) · `Form{primary:
"Create a passkey", secondary:"Skip for now"}` · success render (confirmation page).

**Design decisions (research §4).**

- **Benefits before the browser prompt.** The OS dialog is a surprise if unexplained; the primer
  names the unlock method ("your face, fingerprint or device PIN") so the prompt makes sense.
- **"Skip for now" is a real, visible choice** (FIDO freedom-of-choice) with a **server-side re-ask
  schedule + cooldown** — never re-prompt in the same session, never nag within the cooldown.
- **Post-creation is a confirmation PAGE, not a toast** — the user needs to read and acknowledge,
  and a toast is missed/AT-invisible.
- **Recovery-method guardrail (Q7, default on):** if tenant policy requires it, this step is gated
  behind a verified email or backup codes existing — a passkey with no recovery path is a lockout
  waiting to happen (OWASP: "security limited by its weakest recovery route").
- **Cross-device:** when the enrolment (or sign-in) happened via hybrid/QR, offer to save a
  passkey **on this device too** — the "you just used your phone, want one here?" follow-up.

**States (V2).**

| State | Drawing |
| --- | --- |
| loading | `Create a passkey` busy while OS dialog open; status "Waiting for your device…" |
| empty | n/a |
| error | `NotAllowedError` / user cancelled → **fall back gracefully to the password path**, never a dead-end and never a downgrade that skips a required factor. Unsupported browser → show the password path with an explanatory line, no error colour |

**Build deviations (`032ea`, built 2026-11-17 — this step moved from M2.3's header into S4).**

- **`Skip for now` is unconditional** (no server-side re-ask schedule + cooldown yet). The
  zero-credential window it leaves behind is accepted for v1 with `021b`'s A11 (the account
  centre's *add a passkey*) as the mitigation; the re-ask scheduler is not built.
- **The recovery-method guardrail (Q7) is not built.** The step is offered whenever the tenant can
  serve a ceremony; it is never gated on a verified identifier or backup codes existing.
- **`NotAllowedError`/cancel** is announced in-page by the existing `ui.js` `announce()` machinery
  (the create hook posts to `/webauthn/registration/{begin,finish}`); the password path is one
  `Skip` away and never requires a second form.
- **Both `Skip` and `Continue` take the same exit** (the post-registration step) — the step grants
  nothing, so its two buttons differ only in what they *say*. The confirmation state is reached
  with `?created=1` and is **client-asserted**: no privilege depends on it.
- **When the tenant cannot serve a ceremony the route is not part of the flow at all** — a direct
  `GET`/`POST /register/passkey` takes the terminal exit rather than rendering a create button
  whose route is not mounted.

---

## A9 — TOTP enrolment

`GET/POST /t/{tenant}/register/mfa` · owner `M2.4` · `019` §5.1 A9

**Purpose.** Two screens: (A9a) the QR + manual secret, then (A9b) the live-code verify. Universal
two-stage pattern (`R` §5).

### A9a — Scan / enter the secret

```
      +--------------------------------------------------+
      |  ◧ logo   Acme IAM                              |
      |                                                  |
      |         ▼ Set up your authenticator app          │
      |                                                  |
      |   +----------------+   Can't scan the code?      │
      |   |  ▓▓▓ ▓▓▓ ▓▓▓   |                            │
      |   |  ▓   QR  ▓▓▓   |   Setup key                │  ← a-qr + ALWAYS-visible manual secret
      |   |  ▓▓▓ ▓▓▓ ▓▓▓   |   [ JBSW Y3DP EHPK 3PXP ]  │     (a-secret); auto-shown on small viewports
      |   +----------------+   [Copy]                     │     — never hidden behind a toggle
      |                                                  │
      |   Use any authenticator app — Google             │  ← APP-NEUTRAL list (never "Google
      |   Authenticator, Authy, 1Password, or any TOTP   │     Authenticator only" — `R` §5)
      |   app.                                           │
      |                                                  |
      |   [======== Continue ========]                  │  → A9b verify
      |                                                  |
      |   Need help?  What is an authenticator app?      │
      +--------------------------------------------------+
```

### A9b — Verify a live code

```
      +--------------------------------------------------+
      |  ◧ logo   Acme IAM                              |
      |                                                  |
      |         ▼ Enter the code from your app           │
      |                                                  |
      |   Verification code                              │
      |   [ 1 2 3 4 5 6 ]                                │  ← single <input>, autocomplete=
      |                                                  │     "one-time-code", inputmode numeric
      |   [======== Verify ========]                    │
      |                                                  |
      |   ⚠ That code didn't work. Codes change every    │  ← category hint on 1st failure (§5.3)
      |     30 seconds. Check your phone's time is       │     + clock-drift guidance (Keycloak
      |     set automatically.                           │     "look around" pattern, `R` §5)
      |                                                  |
      |   [ Use a different method ]                     │  ← returns to A1 (sign-in); restart or
      |                                                  │     pick another path (no hub pre-login)
      +--------------------------------------------------+
```

**Slots.** `Title` "Set up your authenticator app" (A9a) / "Enter the code from your app" (A9b) ·
`Secret` region = `a-qr` + always-visible `a-secret` + `Copy` · `Form{submit:"Continue"}` (A9a) ·
`Form{otp, submit:"Verify"}` (A9b) · `Error` = clock-drift hint · `Alternate[]` = "Use a different
method" (→ A1).

> **S3 build note (`032d`, built 2026-11-03).** (A9a) The `[Copy]` beside the setup key is built
> with the existing `data-a-copy`/`data-a-copy-text` hooks — no new JS (N5a, as the wireframe
> already drew it). (A9b) `[Use a different method]` is built as the verify view's alternate link
> → `/login?…&reenter=1`, the A1 re-entry (N5b, as the wireframe already drew it); A9b carries no
> backup-code link — the codes don't exist until A10.

**Design decisions (research §5).**

- **Two screens, not one.** QR + secret on one; live-code verify on the other. Merging them makes
  the "did it work?" state ambiguous.
- **Manual secret is always visible** ("Can't scan?"), not a disclosure toggle — small viewports and
  screen readers cannot rely on hover/toggle.
- **App-neutral copy.** "any authenticator app" + a neutral example list. Naming only Google
  Authenticator is vendor lock-in in the UI.
- **Clock-drift guidance on first failure.** The most common TOTP failure is device clock skew, and
  a generic "invalid code" sends users to reset rather than fix their clock. This is the Keycloak
  "look around a time step" guidance (`R` §5).

**States (V2).** Loading = `Verify` busy. Empty = `a-alert` "Open your authenticator app and scan the
code" (never a blank QR area). Error = 1st-failure drift hint → subsequent generic → throttle.

---

## A10 — Backup codes

`GET/POST /t/{tenant}/register/backup-codes` · owner `M2.4` · `019` §5.1 A10

**Purpose.** Generate and force-acknowledge a one-time recovery set.

**Where A10 lives (resolved — see `021` §7.1 F1).** During **registration** (A6–A10), A8/A9/A10 are
**sequential stages of the registration machine**, not a shared hub: the user lands on A8 after A7
and advances through whatever the tenant policy offers. The persistent **"your sign-in methods"
hub** — where a *signed-in* user manages passkeys/TOTP/backup codes together — is a **self-service
surface (Family B, pages B5/B6/B7, owned by `UX.3`)**, not part of the A-family. A10's "Done"
returns to the registration continuation (or to the destination), not to a hub.

```
      +--------------------------------------------------+
      |  ◧ logo   Acme IAM                              |
      |                                                  |
      |            ▼ Save your backup codes              │
      |                                                  |
      |   Each code works once. Keep them somewhere      │  ← a-panel explaining semantics
      |   safe — you won't see them again.              │     ("once", "won't see again")
      |                                                  |
      |   ┌────────────────────────────────────────┐    │
      |   │  4821-7739   1950-6624   9037-4418     │    │  ← a-code grid; hyphen-grouped (Q10)
      |   │  6612-8845   2377-9051   7409-3386     │    │     10 codes, unordered (any, once)
      |   │  5194-2270   8863-4415   3028-7792     │    │
      |   │  6641-0938                          │    │
      |   └────────────────────────────────────────┘    │
      |                                                  |
      |   [ Copy codes ]   [ Download .txt ]             │  ← both offered (`R` §5)
      |                                                  │
      |   [✓] I have saved these codes                   │  ← a-checkbox GATES completion (mandatory)
      |                                                  │
      |   [======== Done ========]                      │  ← disabled until the checkbox is ticked
      |                                                  │     (with a visible reason — C5)
      |                                                  |
      |   Need help?  Contact your admin                 │
      +--------------------------------------------------+
```

**Slots.** `Title` "Save your backup codes" · guidance primer (`a-panel`) · `Codes` grid (`a-code`)
· `Actions[]` = "Copy codes", "Download .txt" · `Acknowledge` checkbox "I have saved these codes" ·
`Form{submit:"Done"}` (disabled until acknowledged).

> **S3 build note (`032d` D12/M4, built 2026-11-03).** First visit shows a **`Generate codes`
> button** before the grid — the display-once set exists only in the generate POST's 200 response,
> so the wireframe's grid state is reached by POST, never by a mutating GET (the no-mutating-GET
> doctrine's cost; the wireframe's own "Empty = Generate CTA" state is the GET). A re-GET after
> generation renders an issued placeholder (warning + `Regenerate` + the mandatory ack + `Done`).
> The client-side disabled-until-ticked `Done` (C5) is an **enhancement only** — the server is the
> authority: a missing `ack=on` re-renders with an error summary and never advances the step.
> Codes display `dddd-dddd` per O6=A, and `Copy`/`Download` use the `data-a-copy`/`data-a-download`
> hooks (the `.txt` filename is `asmita-recovery-codes.txt`).

**Regeneration** of backup codes is a **Family-B (B7, `UX.3`) surface** — this doc covers
first-generation during registration only. The security property carries over there: regenerating
invalidates the old set (`R` §5).

**Design decisions (research §5).**

- **10 codes, unordered, hyphen-grouped** (Q10) — 3-of-4 provider convergence (Google 10, Keycloak
  12, GitHub 16) with NIST count-agnostic. Unordered means *any* code, *once* — no sequential-use
  state for an attacker to reason about.
- **Display-once.** Never re-readable from the server. This is the mechanism that makes them a true
  recovery factor rather than a second password.
- **Mandatory acknowledgement checkbox gates Done** — the codes are useless if not saved, and a
  user who clicks through without saving is the exact support ticket this page exists to prevent.
- **The persistent methods hub is Family B, not here.** During registration A8→A9→A10 run
  sequentially under tenant policy; the *signed-in* "Your sign-in methods" surface that groups all
  factors (passkey, TOTP, backup codes) in one place is self-service **B5/B6/B7** and is drawn in
  `UX.3`. Keeping the two distinct stops the A-family from growing a management surface it does not
  own.

**States (V2).** Loading = generation busy. Empty = "Generate backup codes" CTA (never an empty
grid). Error = generation failure → `a-alert`, offer retry; **never** show a partially-generated set.

---

## A6–A10 cross-checks

| Check | A6 | A7 | A8 | A9 | A10 |
| --- | :-: | :-: | :-: | :-: | :-: |
| V6 correct `autocomplete` | `new-password` | — | — | `one-time-code` | — |
| Server is only authority | ✓ | **✓ (schema)** | ✓ | ✓ | ✓ |
| V3 only existing `a-*` components | ✓ | ✓ | ✓ | `a-qr`/`a-secret` | `a-code` |
| Progressive / staged, not one big form | ✓ | ✓ | ✓ | ✓ | ✓ |
| Draws loading / empty / error | ✓ | ✓ | ✓ | ✓ | ✓ |
| No custom-CSS dependency | ✓ | ✓ | ✓ | ✓ | ✓ |
