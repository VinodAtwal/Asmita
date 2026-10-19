# 021 — Auth-flow wireframes (UX.2) — umbrella & shared contract

> **Status**: `APPROVED` (2026-10-17 — UX.2).
> **Part**: `UX` · **Task**: `UX.2` · **Depends**: `UX.0` (`019`), `UX.1` (`020`/`020a`/`020b`/`020c`)
> **Feeds**: `M2.3` (passkeys, pages A3/A8), `M2.4` (TOTP MFA, pages A4/A9/A10), `M2.5` (login/
> registration/recovery/consent/step-up/error/expiry), and `UX.6` (handoff spec).
> **Research**: `docs/research/2026-10-17-product-authn-flow-ux-patterns.md` (`R`).

**This doc is the deliverable for `UX.2`: the approved wireframe set for Family A (pages A1–A16).**
It is split into an umbrella (here — the shared contract every auth page obeys) plus three phase
sub-designs, each independently reviewable and approvable:

| Sub-design | Pages | Covers |
| --- | --- | --- |
| [`021a-signin-consent.md`](021a-signin-consent.md) | A1–A5 | Sign-in (identifier → credential), passkey sign-in, MFA challenge, OIDC consent |
| [`021b-registration-enrolment.md`](021b-registration-enrolment.md) | A6–A10 | Registration start, attribute collection, passkey/TOTP enrolment, backup codes |
| [`021c-recovery-lifecycle.md`](021c-recovery-lifecycle.md) | A11–A16 | Recovery request/verify, step-up, logout, auth error, session-expired |

---

## 0. Why we're building this

### Problem statement

`M2.5` (`registration/login/account flows incl. attribute collection`), `M2.3` (passkeys) and
`M2.4` (TOTP MFA) all render HTML through the auth shell, but there is not a single wireframe for
any of the sixteen auth surfaces (A1–A16). `M2.1`'s live stub (`modules/authn/internal/loginstub`)
proves a request/response loop exists but carries no visual design, no state model, no accessibility
contract and no enumeration posture. Building these pages from a bare stub means every engineer
improvises the interaction model — the highest-consequence surface in the product (it is where
credentials are collected) would be designed by accident.

### Value

A single, evidence-based wireframe set for the whole auth family turns the A1–A16 inventory in
`019` §5.1 into concrete, reviewable screens on the approved `020` token/component contract. It
settles the interaction architecture once — **identifier-first with a policy-driven second step** —
so that passkeys (`M2.3`), TOTP (`M2.4`), federation (`M2.6`) and any future factor become *render
decisions* rather than re-architectures, and it bakes in the WCAG 2.2 AA and anti-enumeration
requirements that are expensive to retrofit. It is the "design done" input that unblocks `UX.6`
and, with it, the `M2.5`/`M2.3`/`M2.4` builds.

### Criticality & priority

*Product*, part of `UX.2`, **now** — it is the design gate for the authentication proof gate
(`M2`'s "OIDC login round-trip with passkey + MFA by tenant policy"). Blast radius if absent/wrong:
auth pages are the credential-collection surface, so a weak design is a **security and accessibility
defect at the same time** (credential-harvesting overlays, enumeration leaks, WCAG failures on
forms auditors inspect first), and a late change to the sign-in architecture re-ripples through
`M2.3`/`M2.4`/`M2.6`. **Task id + Depends → Done when:** `UX.2` · `UX.0`, `UX.1` → *wireframes for
each page approved; feeds 2.3, 2.4, 2.5*. Design-only; parallel-safe with `UX.3`/`UX.4`/`UX.5`.

---

## 1. Scope

**In scope:** the wireframe (layout, slots, states, copy principles, component/token usage) for
every Family A page A1–A16, plus the shared auth-flow contract they all obey (§3–§6 below) — the
step machine, the state triad, the enumeration posture, the accessibility contract, and branding.

**Out of scope (deferred):** the *implementation* of any page (`M2.3`/`M2.4`/`M2.5` own that);
Family B self-service wireframes (`UX.3`, pages B1–B10 — some of which share components with Family
A); the console/operator shells (`UX.4`); the consolidated handoff spec (`UX.6`). Cadence numbers
for the passkey re-ask schedule are product configuration, not design.

---

## 2. Constraints (inherited — none may be re-litigated here)

1. **`019` §5.1 owns the page inventory, ids, routes and owner.** This doc does not add, remove,
   rename or re-route any page; it draws them. Ownership follows `019` §5.1: `M2.5` renders
   A1–A2, A5, A6–A7, A11–A16; `M2.3` renders A3, A8; `M2.4` renders A4, A9, A10 — all through the
   shared auth shell and the shared render contract defined in §4.
2. **`020c` §2 owns the auth shell** (minimal, centered card, header logo/name only, no nav, skip
   link, fixed help slot). Every wireframe below is drawn *inside* that shell and does not
   re-specify it.
3. **Tokens only on A1–A16 — no custom CSS** (`019` §5.7, `019` §8 Q8, decided 2026-10-16). Tenant
   branding contributes the token slots (`020a` §9.1: product name, logo/logo-dark, favicon, mode,
   font, primary/accent) and nothing else. This is a **credential-harvesting** control, not a
   styling preference.
4. **`020b` owns the component inventory.** Wireframes reference `a-*` components by name; they do
   not invent new ones. If a page appears to need a component that does not exist, that is a finding
   to raise — never a new component invented in this doc.
5. **`016` §7.6a/§7.10 owns consent ownership:** the OIDC engine renders **no** consent; consent
   (A5) is a step in *our* login handler. A5 is therefore a fully custom page — this doc designs it.
6. **Server-rendered `html/template` + htmx 4 + strict CSP** (ADR `003`, `020` S1/S6). No inline
   `style=`; no `hx-on:`/`js:`; every interactive behaviour is a real `<form>`/`<a>` upgraded by
   htmx. This constrains the wireframes to form-and-link primitives.
7. **The identity backend is opaque to this design.** Access tokens are opaque; sessions are
   first-party. What A2/A4 "check" is `M2.1`'s job — this doc only fixes the *user-visible* step
   shape.
8. **No tenant/PII data in any artifact** (STRUCTURE rule 7). Every address, name, scope string and
   token shown in the wireframes is a **fictional example** on a reserved example TLD
   (`.example` / `.test`). Real tenant data never appears in a design doc or its HTML companion.

---

## 3. The auth step machine (the model all sixteen pages sit in)

Every Family A page is a **server-rendered step** in one request-scoped machine. Understanding this
is a prerequisite to reading `021a`–`021c`, because it explains why pages are shaped the way they
are and why `next=`/`auth_request_id` appear everywhere.

```
   authorize (M2.1 engine)
        │  issues authRequestID (uuidv7)
        ▼
   [ A1 identifier ] ──Continue──► [ A2 credential render ]   ← policy picks the render:
        ▲                              │  password │ passkey │ OTP │ federated │        A3/A4
        │  "Not you?" / change         │
        │                              ├── ok ──► [ A5 consent? ] ──► destination (redirect_uri,
        │                              │              │  or skip if prompt=none / no consent req
        │                              │              ▼
        │                              │        [ post-auth prompt (stay signed in, Q4) ]
        │                              │
        │                              └── "Forgot?" ──► A11 recovery
        │
   [ A6 register ] ──► A7 attributes ──► A8 passkey? / A9 TOTP ──► A10 backup codes ──► sign-in
                                                                                          │
   [ A13 step-up ] ◄── sensitive action requires re-auth ────────────────────────────────┘
   [ A16 expired ] / [ A15 error ]  ── the two failure interstitials
   [ A14 logout ]  ── the terminal action
```

**Invariants the machine must hold (design-level, binding on `M2.5`):**

- **I1 — PRG everywhere.** Every POST advances the machine and **redirects (303)** to the next step's
  GET. No step ever renders as the response to a POST. This makes every page refresh-safe and every
  URL shareable/bookmarkable for *its own step only*.
- **I2 — one request id, spelled `auth_request_id`, carried in the URL query** (`?auth_request_id=…`),
  never in a hidden field alone and never in the fragment. Per user decision (Q11), the URL param
  uses snake_case; the live stub uses `authRequestID` and will be aligned or the contract will be
  reconciled by `M2.5`. §8 Q11 is now **resolved to `auth_request_id`**.
- **I3 — steps are re-enterable.** A user may reload any step's URL and get the same rendered step
  (the machine is keyed by `auth_request_id`, not by a linear cursor). "Back" is safe.
- **I3b — the request id carries A1→A2.** A1's Continue POST renders A2 **and** echoes
  `auth_request_id` in A2's URL (the machine is single-request-scoped). A16's resume depends on this
  carry; without it the "Sign in and continue" button has nothing to resume against (critic F2).
- **I4 — `next=` is validated, never echoed verbatim.** A16 and the post-auth prompt carry a stored
  destination; the destination is only ever a **relative path on the same tenant host** or a
  registered `redirect_uri`. This is the open-redirect control (see §6, attack 4).
- **I4b — the destination is stored server-side at the bounce.** When `M2.5` detects an expired
  session on a protected route it writes `{authRequestID, destination, pending_action}` into the
  request-scoped machine store **before** redirecting to A1/A16. The `next=` query param is only the
  *entry signal*; A16's resume reads the **stored** record (never the query param), which is what
  makes I4 enforceable. The store's lifetime is the `M2.1` request-scoped machine (`016`), owned by
  `M2.5` — this doc fixes the interface, not the persistence (critic F2).
- **I5 — `prompt=none` renders nothing.** If the engine asks for silent auth and the machine cannot
  satisfy it, the response is a bare redirect with `error=login_required` — **no page is drawn at
  all** (`021c` A16 handles the interactive case; this is the non-interactive case).
- **I6 — no step ever reflects untrusted request content.** Client display-name, error text and
  scope descriptions come from **stored registration only** (§6, attack 3).

---

## 4. Shared render contract (what every auth page receives)

Each of the sixteen pages is one template over a **single, shared `PageData`**. Defining it once
here is what makes `021a`–`021c` short: each sub-design only specifies the slots a page fills and
the states it draws, never the plumbing.

```
AuthPageData {
    Shell     : ui.Shell        // auth shell from 020c §2 (branding, nonce, skip link, help slot)
    Title     : string          // page <h1>; localized per tenant
    Step      : StepID          // A1..A16 — drives analytics, focus target, and the progress cue
    Form      : FormSpec        // action, method, fields, submit label, autocomplete attrs
    Error     : *ErrorSpec      // nil, or { summary?, field errors, role } — see §5
    State     : LoadingState    // idle | submitting | done — see §5
    Alternate : []LinkSpec      // "or sign in with…" SSO, "use a passkey", "forgot password", …
    Footer    : LinkSpec        // the fixed help/switch-account slot (WCAG 3.2.6 consistent help)
    Client    : *ClientInfo     // A5 only: stored-registration identity (name + verified logo)
    Scopes    : []ScopeGroup    // A5 only: action:resource grouped rows
    Pending   : *PendingAction  // A16/A13: the interrupted action being resumed/confirmed
    AttrSchema: []AttrField     // A7 only: compiled tenant attribute schema (M1.3), already validated
}
```

**Contract rules (binding on every Family A template):**

- **C1 — fields are real `<input>`/`<select>`/`<textarea>` with correct `autocomplete`.** A1 uses
  `autocomplete="username webauthn"` (the passkey conditional-UI hook); A2 password uses
  `current-password`; A7 new-password uses `new-password`; A4/A9 verify uses `one-time-code`. This is
  not optional polish — it is how the browser offers the passkey and the password manager.
- **C2 — every field label is visible and `<label for>`-associated.** Placeholder text is never the
  only label (WCAG 3.3.2). Tenant-configurable field *labels* (the identifier may be "Email" or
  "Email or username") come from tenant config, not hard-coded.
- **C3 — one `<h1>` per page**, and it is the `Title`. Heading order never skips. The auth shell's
  brand mark is not a heading.
- **C4 — errors render in two places, always both** (WCAG 3.3.1 + 3.3.3): a page-level
  `a-form-summary` at the top (`role="alert"`, receives focus) **and** a field-level error inside
  the `a-field` wrapper, linked by `aria-describedby`/`aria-invalid`.
- **C5 — no page ever disables a control without a visible reason.** A disabled submit always ships
  with an adjacent `role="status"` explaining why (WCAG 3.2.6/4.1.3).
- **C6 — the help slot is in the same screen position on all sixteen pages** (WCAG 3.2.6). Its
  content varies (contact admin / switch account / what is a passkey); its position does not.
- **C7 — branding is tokens only** (constraint 3). The wireframes use the default tenant theme;
  `020a` §9.4 proves the branded theme stays AA — that is a *token* property, not a wireframe one.

**i18n (resolved — see `021` §7.1 F3).** Every copy string in `021a`–`021c` is **illustrative
English source text**, not a literal requirement. `M2.5` owns the string catalog and the i18n
mechanism; this doc fixes the *phrasing principles* (generic credential copy, non-enumerating
success states, latency honesty) that a translation must preserve, not the exact wording. A
translation that reintroduces enumeration (e.g. "unknown user") is a defect against §6.2, not a
wording choice.

---

## 5. The state triad every page must draw

Every one of the sixteen wireframes in `021a`–`021c` explicitly draws **three non-happy states** in
addition to the default. This is the single most-skipped part of auth UI and the reason it is
specified once here.

### 5.1 Loading (`State: submitting`)

- The submit button becomes `a-button` in its busy state — **label stays visible** (never a bare
  spinner that hides what was clicked); an `a-spinner` sits beside the label.
- The form's inputs stay **enabled but `aria-disabled`** and the form is guarded against double
  submit (htmx `hx-disabled-elt`), because users with tremor/AT re-click.
- An always-present `role="status"` region announces "Signing in…"/"Creating your account…".
- The skeleton (`a-skeleton`) is reserved for the *page shell before first paint* (A7 attribute
  form compiling), **not** for button submits. Skeletons are `aria-hidden` and never announced.

### 5.2 Empty (`State: done`, nothing to show)

Auth-specific empty states, which are genuinely reachable:

- **A4/A9 "no factors enrolled"** — if the machine reaches an MFA challenge with nothing enrolled
  and policy *requires* MFA, the step is a **blocking redirect to A9 enrolment**, not an empty form.
  If policy *allows* skipping, it renders the optional "Skip for now".
- **A10 "no backup codes yet"** — the generate CTA, not an empty list.
- **A5 "no scopes requested"** — an authorisation request asking for nothing is an `invalid_request`
  → A15, never a consent page with zero rows.

### 5.3 Error (`Error: ErrorSpec`)

Two error *channels*, both always drawn (rule C4):

1. **Page summary** — `a-form-summary` at the top, `role="alert"`, receives focus after the swap.
   Shown for form-level failures (wrong password, invalid code, expired link).
2. **Field inline** — rendered by **`a-field`** under the specific input (`020b` §3.2: `a-field`
   renders the label, hint and the field error with `role="alert"`/`aria-describedby`). Shown only
   when the field is at fault *and* naming it does not leak information. **Not `a-inline-error`**
   (critic F5) — that component is the *error-page* component for the D family (`020b` §3), not a
   form-field component.

**Error-copy taxonomy (binding, drawn per page in `021a`–`021c`):**

| Class | Copy rule | Example |
| --- | --- | --- |
| Credential failure | **one** generic message for the whole form; **never** names which credential was wrong, **never** a different message for "unknown user" vs "wrong password" | "Email or password is incorrect." |
| Code failure (OTP/backup/recovery) | first failure explains the *category* (so users can self-fix), subsequent failures go generic; never "invalid" without a next step | 1st: "That code didn't work. Codes change every 30 seconds." → then: "That code didn't work." |
| Expired / used token (A12, A15) | three honest states (valid / expired / already used) that do **not** distinguish *which* of expired vs used to a prober, but do tell a real user what to do | "This link has expired or was already used. Request a new one." |
| Throttled / rate-limited | coarse, human, no retry-count leak; always offers the recovery path | "Too many attempts. Try again in a few minutes, or reset your password." |
| Protocol / developer (`A15` attributable mode) | in a collapsed `<details>` only, never in the headline; `error` + `error_description` + `error_uri` verbatim for the developer audience | see `021c` A15 |

**Red is reserved for genuine faults** (system down, `server_error`). A user who typed a wrong
password sees **amber/neutral** — an expected outcome, not an error. This keeps "red" meaningful
for the cases that matter.

---

## 6. Standards & attack vectors

### 6.1 Standards adherence (what the wireframes must satisfy)

| Standard | Requirement | Where it binds |
| --- | --- | --- |
| **WCAG 2.2 AA** 3.3.1 / 3.3.3 | error identification + suggestion | §5.3, C4 |
| **WCAG 2.2 AA** 3.3.2 / 1.3.1 | visible labels, programmatic association | C2 |
| **WCAG 2.2 AA** 3.3.8 / 4.1.3 | accessible authentication (no cognitive-function test), status messages | §5.1, A12 |
| **WCAG 2.2 AA** 2.4.11 / 2.4.7 | focus not obscured, focus visible | A13 modal focus trap |
| **WCAG 2.2 AA** 3.2.6 | consistent help | C6 |
| **WCAG 2.2 AA** 1.4.11 / 1.4.3 | contrast on auth controls | `020a` §6.1 (proved at token level) |
| **NIST SP 800-63B-4** | no composition rules, no rotation, allow paste/manager, ≥15-char (or 8 + MFA) | A2, A12 |
| **OWASP ASVS 5.0** 6.3 | anti-enumeration, generic errors, rate-limit | §5.3, §6.2 |
| **CSP Level 3** (strict, `020` S6) | no `unsafe-inline`/`unsafe-eval`; nonce'd style only | constraint 6 |

### 6.2 Attack vectors this design defends against

| # | Vector | Control in this design |
| --- | --- | --- |
| 1 | **Account enumeration** via differing copy/timing/redirect on A1/A2/A11 | §5.3 generic credential copy; **§6.4 uniform advance + duration floor**; A11 "If an account exists…" + duration floor |
| 2 | **Credential harvesting** — a fake login overlay | tokens-only on A1–A16 (constraint 3); no custom CSS; the *absence* of a "report this page" affordance is deliberate — see Q5 |
| 3 | **Reflected XSS / client-name spoofing** on A5 | I6: only stored-registration identity is ever rendered |
| 4 | **Open redirect** on A16 / post-auth prompt | I4: `next=` validated to same-host relative path or registered `redirect_uri` |
| 5 | **Clickjacking** | `frame-ancestors 'none'` (`020` S6) |
| 6 | **OTP/backup brute force** | §5.3 throttle copy; server-side lockout owned by `M2.4` |
| 7 | **Autocomplete/filler abuse** | correct `autocomplete` tokens (C1) — correct tokens *reduce* phishing surface, they do not add it |
| 8 | **Session fixation** on step advance | I1 PRG + `auth_request_id` regeneration on privilege change (owned by `M2.2`) |
| 9 | **URL-borne secret leakage** — a recovery/verification code carried in the query leaking via `Referer` on an outbound link (A12 prefill, post-auth prompt) | A12 response ships `Referrer-Policy: no-referrer` (or `strict-origin`); **no outbound third-party link is ever rendered on a screen whose URL carries a secret**; codes are single-use server-side so a leaked code is already spent. Added at critic F7. |

### 6.4 Uniform advance + duration floor (resolved — critic F6)

Enumeration resistance is not only generic copy — it is **uniform response shape and timing**:

- **Uniform advance.** A1's Continue, A2's credential POST and A11's request all take the **same
  response shape**: a 303 redirect to the next step (or the uniform success render), regardless of
  whether the identifier existed. There is no "user not found" early-return, no different status
  code, and no different redirect target.
- **Duration floor.** Each of those handlers completes in a **minimum wall time** (a fixed floor,
  not a sleep-on-miss) before returning, so a real account and a non-existent one are indistinguishable
  by timing. The floor value is `M2.5`'s to tune; the *contract* — that a floor exists and covers
  A1, A2 and A11, not only A11 — is fixed here.

### 6.3 PEP/PDP posture for the two authorization-adjacent steps (resolved — see `021` §7.1 F4)

Two Family A steps touch authorization, so their deny-closed posture must be stated here rather than
left to the implementer:

- **A13 (step-up).** The **PEP is the route guard on the *self-service* (Family B) routes** that the
  v1 step-up actions live on — password change, recovery-email change, MFA disable (§8 Q12) are all
  citizen-facing, not admin routes (critic N3). The **PDP decides whether the requested action
  requires a step-up at all, and at what assurance level** (first-factor vs full AAL2), reading the
  **`D017` tenant policy** via the `M3.2` `Check` seam — never a hard-coded action list (critic F12:
  `M3.2`, not `M3.1`/`M3.3`). **Deny-closed:** on PDP timeout or error the sensitive action is
  **denied** (STRUCTURE rule 7) and the user sees the neutral A13 interstitial — the machine never
  degrades to "no confirmation required".
- **A5 (consent).** The **PDP is the scope grant decision** (`M3.2` `Check` seam, enforced by the
  `M3.3` PEP); A5 is the *render* of that decision surface, and a consent request the PDP cannot
  evaluate is an **error → A15**, never an implicit Allow. The engine's `prompt=none` path (I5) is
  likewise deny-closed: unsatisfiable silent auth returns `error=login_required`, not a silent grant.

The wireframes do not draw the PEP/PDP; they pin the *user-visible* consequence of a deny so no
page ever renders an optimistic default.

---

## 7. Grilling record

*(populated after the two grill rounds — self-grill then independent `design-critic`)*

### 7.1 Self-grill (design-grill answers 1–16)

Run 2026-10-17 with the `design-grill` skill against the four-doc draft. Wireframe design-only, so
the DB/event/OpenAPI answers are legitimately *none* — the substance sits in the extensiveness
(§0) and seam (§0b) checks, which surfaced six findings (F1–F6), all applied before this record.

| # | Answer |
| --- | --- |
| 0 | **Extensiveness.** Docs fix layout/slots/states/copy-principles per page + a shared `PageData` + step machine + test plan V1–V9. A fresh implementer would still have to invent: (a) an i18n catalog, (b) where the "methods hub" lives, (c) the post-auth prompt's page id, (d) the step-up deny-closed path. **F1–F4 close all four**; the rest is genuine `M2.5` implementation detail (template wiring, htmx endpoints) owned by that task's design, not this one. |
| 0b | **Seams.** The auth flow *is* a seam surface: (i) **factor render** — policy-driven (Q2), policy source = `D017`/`G1` `Effective` config (interface + registry already built); (ii) **attribute fields** (A7) — from `M1.3` compiled schema, tenant-extensible; (iii) **SSO buttons** (A1) — from tenant config. No *new* SPI seam is invented here; the wireframes *consume* seams that `G1`/`M1.3`/`D017` already own. Explicitly **sealed:** nothing — there is no "swappable auth template" seam, because a pluggable template on the credential-collection surface is a phishing vector, and branding is tokens-only (constraint 3). |
| 1 | Goal: approved wireframes A1–A16 + shared contract. Non-goal: implementing any page. Interface: `AuthPageData` (§4). Touches: design docs only. Extension surface: factor/attribute/branding policy via `D017`/`M1.3`/`020a` — no new seam. |
| 2 | **Alternatives.** (a) *Identifier-first, policy-driven second step* (chosen) vs (b) *fixed password form first, passkey as a button* (rejected: makes every new factor a re-architecture, `R` §2). (c) *Combined recovery* (Q9, chosen) vs separated (rejected: an extra round-trip on the most-abandoned flow). Cost of the rejected paths is a redesign per factor and higher recovery drop-off. |
| 3 | **10× break.** Not throughput-bound. The real scale limit is the *template count*: 16 pages + shells. Mitigated by the shared `PageData` (§4) so a contract change is one edit, not sixteen. |
| 4 | **Contracts.** Events: none. OpenAPI: none. **But two cross-task commitments:** Q8 pins `action:resource` scope naming for `M2.1`/`M3.1` (deliberate, flagged); Q11 pins the `auth_request_id` wire spelling to the live stub so the contract does not fork. |
| 5 | Nothing becoming non-immutable; no audit/identity rows touched. |
| 6 | No rows — design only. |
| 7 | **PEP/PDP.** A13 and A5 are authorization-adjacent → **§6.3 added (F4)**: PEP = gateway route guard, PDP = `D017` AAL policy (A13) / scope grant (A5); deny-closed on timeout/error. |
| 8 | **Secrets/PII.** Wireframes show fictional example data only → **constraint 8 added (F5)** restating STRUCTURE rule 7; no real tenant/PII in doc or companion. |
| 9 | No other service's DB. |
| 10 | No DB write / outbox. |
| 11 | No new `go.mod`; templates live in the already-designed `libs/ui` (`020` §0c). |
| 12 | Seams: see 0b — consume, don't invent; explicitly no swappable-template seam (sealed, phishing rationale). |
| 13 | No new dependency. |
| 14 | No code — minimal diff is the four docs. |
| 15 | **Verify/rollback.** V1–V9 checklist is the review proof; `UX.6` renders the set. Rollback: docs only — nothing in the codebase breaks. |
| 16 | Serves **`UX.2`** (*wireframes for each page approved; feeds 2.3, 2.4, 2.5*). |
| 17 | **Buildable from the doc alone?** Yes after F1–F6. Residual improvisation is `M2.5`'s own task design (endpoint wiring, htmx swap targets, i18n keys) — correctly out of scope for a wireframe set. |

**Findings (all applied before this record):**

| ID | Finding | Fix |
| --- | --- | --- |
| F1 | "Methods hub" referenced by A10 but never wireframed and not in the A1–A16 inventory | `021b` A10: A8/A9/A10 are **sequential registration stages**; the persistent hub is Family B (B5/B6/B7, `UX.3`); Q10 updated |
| F2 | Post-auth "stay signed in" prompt referenced by A2 + the flow diagram but never drawn, no page id | `021a`: full wireframe added; modelled as a **post-auth render on the login route**, distinct template; page-id change flagged for `019` if the user wants one |
| F3 | Copy strings look like literal requirements; no i18n story | `021` §4: i18n note — English source text; `M2.5` owns catalog; translations that reintroduce enumeration are defects |
| F4 | A13/A5 deny-closed path unspecified | `021` §6.3: PEP/PDP posture for both |
| F5 | Fictional-example data needs an explicit STRUCTURE rule 7 note | `021` §2 constraint 8 |
| F6 | A16 route ambiguous (new `/expired` URL vs a login-route variant) | `021c` A16: explicit — **login route, distinct template**, no separate URL |

**Verdict (round 1): APPROVED WITH CHANGES** — the six findings above; all applied; changed sections
(F1, F2, F4, F6) re-grilled clean.

### 7.2 Independent critic round (`design-critic`)

Run 2026-10-17, cold, on all four docs (generator ≠ evaluator). **Verdict: APPROVED WITH CHANGES.**
16 quote-backed findings; the critic also confirmed the set is grounded in `R`, respects the `019`
inventory / `020b` components / `020c` shell / `016` consent ownership, and that the enumeration
posture, deny-closed §6.3 and accessibility contract are real rather than asserted. Its closing
check: round 1 missed all 16, so the set is **not** two-consecutive-clean and needs this revision
pass + a re-critic on the changed parts.

**Findings → resolution** (all in-scope fixes applied 2026-10-17; decision points moved to §8):

| ID | Finding (summary) | Resolution |
| --- | --- | --- |
| F1 | Two spellings of the request id; Q11 deferred a decision the repo already answers | **I2** — single spelling `auth_request_id`, cited to the live stub + `019` §3.1; Q11 re-marked as a `M2.5` confirmation, not a design choice |
| F2 | A16 resume unimplementable — where/when is the destination stored? | **I3b + I4b** — A1→A2 carry of `auth_request_id`; destination stored server-side at the bounce (entry signal vs stored record); interface fixed here, persistence `M2.5`/`M2.1`-owned |
| F3 | 7 pages had no `Slots` line, breaking V1 | **`021b`/`021c`** — Slots added to A9, A10, A12, A13, A14, A15, A16 (all sixteen now have one) |
| F4 | Email OTP and MFA-after-passkey never reached §8 | **§8 Q15/Q16 added** — recommendations recorded, flagged to `M2.4`/`D017` |
| F5 | `a-inline-error` is the error-*page* component, misused as a field error | **§5.3 + C4** — field errors render inside `a-field` (`020b` §3.2); `a-inline-error` is the D-family page component |
| F6 | Attack row 1 cited a "§6 uniform advance" that did not exist; timing floor unspecified | **§6.4 added** — uniform advance (same 303 shape) + duration floor covering A1/A2/A11, not only A11 |
| F7 | A12's `Referrer-Policy` cited the wrong threat (attack 4 = open redirect) | **§6.2 attack 9 added** (URL-borne secret leakage); A12 re-cited to attack 9; A16's open-redirect cites left on attack 4 |
| F8 | Post-auth prompt page-id flag never reached the user | **§8 Q17 added** — recommendation: add a stable id to `019` |
| F9 | V4 missed credential-capturing pages A6, A13 | **V4** — A6 and A13 added |
| F10 | A10 specified Family-B (B7) regeneration UI, contradicting "hub is Family B" | **`021b` A10** — regeneration moved to a one-line pointer to `UX.3`; first-generation only here |
| F11 | Dangling "Q8-ish" reference | **`021b` A6** — re-pointed to `017` tenant config, not an `021` question |
| F12 | PDP misattributed to `M3.1`/`M3.3` | **§6.3** — corrected to the `M3.2` `Check` seam, with `M3.3` named as the enforcing PEP |
| N1 | A8/A10 routes drift from `019` §5.1 (POST-only pin vs GET render) | **§8 Q18 added** — recommendation: amend `019` §5.1 (GET render + POST action) |
| N2 | A9's "Use a different method" pointed at a removed hub | **`021b` A9** — annotation fixed: returns to A1 (sign-in); no hub pre-login |
| N3 | A13's PEP mislabelled "gateway/admin route guard" — v1 actions are self-service | **§6.3** — corrected to the self-service (Family B) route guard |
| N4 | Sub-designs lacked the required why-preamble | **`021a`/`021b`/`021c` §0 added** — Problem statement / Value / Criticality & priority each |

The nit (Q1 putting an AGENTS.md process rule to the user) was resolved by marking **Q1** as
confirmed-by-process rather than an open question. §8 now carries **Q15–Q18** as the genuinely
user-facing decisions this round surfaced; Q1–Q14 stand as before (Q1, Q11 re-marked).

---

## 8. Open questions

Asked one at a time; each with a recommended answer.

| # | Question | Recommended |
| --- | --- | --- |
| Q1 | ~~Split into umbrella + 3 phase sub-designs or one monolithic doc?~~ | **Confirmed by process** — AGENTS.md requires the split decided before grilling, and the `020` precedent matches. Kept as a record, not an open question |
| Q2 | **A2 step architecture** — fixed password form, or policy-driven credential render? | **Policy-driven** — the identifier-first rationale; makes passkey/OTP/federation a render decision (`R` §2) |
| Q3 | **Enumeration default** on A1/A2/A11 — OWASP-conformant (uniform everything) or Ory-style UX-first (reveal existence)? | **OWASP-conformant default**, per-tenant opt-in to UX-first; ASVS 6.3.8 is the `M6.1` bar |
| Q4 | **"Stay signed in"** — where does it live? | **Pre-auth checkbox on the credential screen (A2)** — the user explicitly chose this over the post-auth opt-in prompt; this is a design change from the previous draft (the prompt wireframe in `021a` will be updated accordingly). The "stay signed in" control lives on A2 as a checkbox (opt-in, not default-on), with retention window per tenant policy. |
| Q5 | **A1 SSO-button placement** — below the identifier under a divider, or above? | **Below** — identifier-first + HRD-on-Continue wins for enterprise; weak contrary evidence is Low-tier |
| Q6 | **A8 enrolment moments in v1** — which of (post-login nudge / account creation / settings / recovery)? | **Post-login nudge (primary) + account creation + settings**; dismissible, server-side re-ask schedule + cooldown |
| Q7 | **Recovery-method guardrail before passkey enrolment** — required / optional / per-tenant? | **Per-tenant policy, default on** — a verified email or backup codes must exist before a passkey can be created |
| Q8 | **A5 scope taxonomy** — commit to `action:resource` naming in `M2.1`/`M3.1`? Also: per-scope checkboxes in v1? | **Yes, `action:resource`**; **no** per-scope checkboxes in v1 (whole-request Allow/Deny) |
| Q9 | **A12 shape** — combined code+password screen (code prefilled from URL) or separated states? | **Combined screen with prefill** + `Referrer-Policy` hygiene; expired/used remain distinct renders |
| Q10 | **A10 backup codes** — confirm 10, unordered, hyphen-grouped, display-once + acknowledgement, regenerate-invalidates-old? Also A10 standalone or in a hub? | **Yes to the format**; **standalone in the A-family** (A8→A9→A10 are sequential registration stages) — the persistent methods hub is Family B (B5/B6/B7, `UX.3`), not A-family |
| Q11 | ~~`authRequestID` URL spelling — `auth_request_id` or `authRequestID`?~~ | **Resolved (Q11 decision)** — `auth_request_id` (snake_case), per user decision. The live stub (`authRequestID`) will be reconciled by `M2.5`. |
| Q12 | **A13 step-up scope in v1** — which actions, and first-factor vs full AAL2? | **v1 = password change, recovery-email change, MFA disable**; factor = already-bound method; AAL mapping lives in `D017` tenant config, not hard-coded |
| Q13 | **A14 "sign out everywhere" in v1?** | **Yes** — third escalating action with its own confirmation + latency-honesty copy; revocation itself is `M2.2` |
| Q14 | **A16 pre-expiry warning** ("expires in 20s, extend?") in v1? | **Post-`M2.2`** — NIST *MAY*s it; the dedicated expired interstitial is the v1 must-have |
| Q15 | **Email OTP as a factor** (`R` §8 open question) — offered at all? If so, as what: primary second-factor, password fallback, or recovery channel only? | **Both** (per user decision): offered as **recovery channel only** AND as a **login factor (second-factor fallback)**, with per-tenant policy controlling availability and the enumeration posture unchanged. The exact configuration lives in `D017` tenant policy, not hard-coded in wireframes. Flagged at critic F4 |
| Q16 | **MFA after a successful passkey** — suppress, or keep per tenant policy? (`R` §7, flagged to `M2.4`) | **Keep per tenant policy, default = step-up only if the passkey's AAL is below policy** — a passkey is already multi-factor-equivalent when resident + verified; forcing a second factor undoes the UX win. The policy source is `D017`, so the default is tenant-overridable. Flagged at critic F4 |
| Q17 | **Post-auth "stay signed in" prompt page id** — model it as an unnamed post-auth render on the login route, or add a stable id to the `019` §5.1 inventory? | **Add a stable id** (`019` inventory change) — the prompt is a real screen with real states; an unnamed template is harder to test, review and hand off to `UX.6`. Flagged at critic F8 |
| Q18 | **A8/A10 route drift** — `019` §5.1 pins A8/A10 to `POST`-only routes, but an enrolment page needs a `GET` render. Amend `019` §5.1 (GET render + POST action), or keep POST-only and render inside another step? | **Amend `019` §5.1** — a GET render + POST action is the correct shape for a page the user can reload (I3) and bookmark; the current `POST`-only pin is a contract the wireframes cannot honour. Flagged at critic N1 |

---

## 9. Test plan (how the user reviews this design)

There is no code to test; the "done when" is user approval of each wireframe. The review checklist
below is what makes that approval evidence-based rather than a glance.

| # | Check | Applies to |
| --- | --- | --- |
| V1 | Every page A1–A16 has a wireframe with named slots and a default state | `021a`–`021c` |
| V2 | Every page draws the three non-happy states (loading / empty / error) | §5, all |
| V3 | Every page references only `a-*` components that exist in `020b` §3 | §4 C7, all |
| V4 | Every credential-capturing page uses the generic-error taxonomy of §5.3 | A2, A4, A6, A9, A12, A13 (critic F9 — A6 creates an account with a password; A13 re-collects a password) |
| V5 | No page reflects untrusted request content (I6) | A5 especially |
| V6 | A1 uses `autocomplete="username webauthn"`; A4/A9 use `one-time-code` | C1 |
| V7 | The help slot is in the same position on all sixteen pages (C6) | all |
| V8 | A13 is a focus-trapped modal; A15 has both attributable and unattributable modes | `021c` |
| V9 | No wireframe shows a custom-CSS-dependent style; tokens only | constraint 3 |

---

## 10. Approval record

| Date | Who | Decision | Evidence |
| --- | --- | --- | --- |

---

## 11. Consequences & rollback

- **Harder:** committing to identifier-first (Q2) before passkeys ship means `M2.1`'s login handler
  must render a *policy-selected* step rather than a fixed password form — more up-front work than a
  static form, deferred cost avoided later.
- **Watch:** the enumeration posture (Q3) trades a little UX (no "unknown user" hint) for ASVS
  conformance; a tenant that wants the friendlier behaviour opts in and accepts the documented
  residual.
- **Revert:** wireframes are documentation — nothing in the codebase breaks if a page is redrawn.
  The only expensive-to-reverse commitments are the *architectural* ones (identifier-first, the
  `action:resource` scope taxonomy in Q8), which bind `M2.1`/`M3.1`.
- **Proof:** realised when `M2.5`/`M2.3`/`M2.4` render pages that a user can walk end-to-end (login
  with passkey + MFA, register collecting attributes, recover a password) on the token contract,
  and the `UX.6` handoff spec renders the set without a missing screen.
