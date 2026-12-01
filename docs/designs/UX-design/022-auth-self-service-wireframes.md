# 022 — Self-service wireframes (UX.3) — umbrella & shared contract

> **Status**: `APPROVED` (user approved 2026-10-20). Grilled: self-grill r1/r3 + independent `design-critic` r2, r4–r10 (see §8); user decisions applied 2026-10-20 (see §8, §9).
> **Part**: `UX` · **Task**: `UX.3` · **Depends**: `UX.0` (`019`), `UX.1` (`020`/`020a`/`020b`/`020c`)
> **Feeds**: `M2.5` (account flows, B1–B4/B10), `M2.2` (sessions, B8), `M2.3` (passkeys, B5),
> `M2.4` (TOTP + backup codes, B6/B7), `M1.3` (attribute schema → profile, B2), `M1.4` (password
> policy, B3), `M1.2` (lifecycle, B10), `M2.1`/`M2.2` (grants, B9), and `UX.6` (handoff spec).
> **Research**: `docs/research/2026-10-17-product-self-service-ux-patterns.md` (`R`).

**This doc is the deliverable for `UX.3`: the approved wireframe set for Family B (pages B1–B10).**
It is split into an umbrella (here — the shared contract every self-service page obeys) plus three
grouping sub-designs, each independently reviewable and approvable:

| Sub-design | Pages | Covers |
| --- | --- | --- |
| [`022a-overview-profile.md`](022a-overview-profile.md) | B1–B4 | Account overview/security hub, profile (schema-driven), password change, identifiers |
| [`022b-factors-sessions.md`](022b-factors-sessions.md) | B5–B9 | Passkeys, authenticator app (TOTP), backup codes, sessions & devices, connected apps |
| [`022c-danger-zone.md`](022c-danger-zone.md) | B10 | Danger zone — deactivate / delete account with a **v1 grace window + restore** (`restore_until`), confirmation ladder (`M1.2` + `D017` grace prereqs) |

All four docs are drafted and their wireframes **drawn** (B1–B10), matching the `021a`–`021c` fidelity;
this set is in the grill/review loop (§8).

---

## 0. Why we're building this

### Problem statement

Family B — the authenticated self-service account center (B1–B10, `019` §5.1) — has no wireframe.
These are the pages a signed-in user lives in: the overview/security hub, the schema-driven profile,
password and identifier change, the credential/method hub (passkeys, TOTP, backup codes), sessions,
connected apps, and the danger zone. They are served by `authn` (`M2.5`, with `M2.2`/`M2.3`/`M2.4`/
`M1.3`/`M1.2` panels per `019` §5.1) and live in the **account shell** (`020c` §3.3), but no screen has
been designed — every engineer would improvise the hub shape, the profile render (editable vs
read-only vs hidden attributes), the step-up moments, the destructive-confirmation pattern and the
empty/error states. These are exactly the surfaces where a wrong default is a **security defect**
(no re-auth before a password/email change, a bare "Are you sure?" before account deletion) rather
than a cosmetic one.

### Value

A single, evidence-based wireframe set for the whole self-service family turns the B1–B10 inventory in
`019` §5.1 into concrete, reviewable screens on the approved `020` token/component/shell contract. It
settles the account-center architecture once — **state before controls**, a **list-of-methods** hub,
and a **reusable step-up (A13) + confirmation** pattern — so that `M2.5`/`M2.2`/`M2.3`/`M2.4` build
*render decisions* rather than re-architectures, and it bakes in the WCAG 2.2 AA, step-up and
verify-before-change requirements that are expensive to retrofit. It is the "design done" input that
unblocks `UX.6` and, with it, the account-center builds.

### Criticality & priority

*Product*, part of `UX.3`, **now** — it is the design gate for the account-center surfaces that the
`M2` authentication proof gate and the `M5` console proof gate both consume. Blast radius if
absent/wrong: the self-service center is where credentials and identifiers are changed and where an
account is destroyed, so a weak design is a **security and accessibility defect at the same time**
(credential change without step-up, identifier change without verify-before-change, destructive
action without a confirmation ladder, WCAG failures on forms and dialogs auditors inspect first), and
a late change to the hub/step-up/confirmation architecture re-ripples through `M2.2`–`M2.5`. **Task
id + Depends → Done when:** `UX.3` · `UX.0`, `UX.1` → *wireframes approved; feeds 2.5*. Design-only;
parallel-safe with `UX.2`/`UX.4`/`UX.5`.

---

## 1. Scope

**In scope:** the wireframe (layout, slots, states, copy principles, component/token usage) for every
Family B page B1–B10, plus the shared self-service contract they all obey (§3–§6 below) — the account
shell contract, the navigation model, the state triad, the step-up (A13) reuse, and the confirmation
(alert-dialog) contract.

**Out of scope (deferred):** the *implementation* of any page (`M2.2`/`M2.3`/`M2.4`/`M2.5` own that);
Family A auth-flow wireframes (`UX.2`, `021` — some components are shared, all are referenced, none
re-specified); the console/operator shells and pages (`UX.4`); the consolidated handoff spec (`UX.6`);
the per-grant **last-used recording** build dependency behind B9 (`R` Q6), the custom-CSS sanitizer
implementation (`M5.1`/`019` §5.7), and the email delivery/template ownership (delivery substrate
**built in S4b** — `034b` §3.7 C10 discharges the old `M2.7` pointer; the *template* ownership
stays out of scope here).

---

## 2. Constraints (inherited — none may be re-litigated here)

1. **`019` §5.1 owns the page inventory, ids, routes and owner.** This doc does not add, remove,
   rename or re-route any page; it draws them. Ownership follows `019` §5.1: `M2.5` renders B1–B4 and
   B10; `M2.3` renders B5; `M2.4` renders B6/B7; `M2.2` renders B8; `M2.1`/`M2.2` own the grants behind
   B9 — all through the shared account shell and the shared contract defined in §4.
2. **`020c` §3.3 owns the account shell** (top bar product name · user menu · sign out; left nav;
   single `max-inline-size: 48rem` content column; responsive collapse to a menu under `md`). Every
   wireframe below is drawn *inside* that shell and does not re-specify it.
3. **The nav list is frozen by `019` §3.3/§5.3** — the ten items are quoted, not re-invented; `UX.3`
   may not silently rename or drop one (nav *grouping* is raised as a question, §9 Q9, not applied).
 4. **`020b` owns the component inventory.** Wireframes reference `a-*` components by name; they do not
    invent new ones. If a page appears to need a component that does not exist, that is a finding to
    raise — never a new component invented in this doc. The reusable confirmation dialog (§6.2) is a
    **composition of existing `020b` primitives**, named **`a-confirm-dialog`** (recorded as a `020b`
    amendment in §9.2 F4/N11); genuinely-new components remain findings, not inventions.
5. **Branding is Layer 1 tokens + opt-in Layer 2 custom CSS**, and custom CSS is **scoped to the shell
   wrapper and never overlays or restyles security controls** (`019` §5.7; `020c` §3.4; `020` S5). On
   Family B this means a tenant stylesheet can restyle chrome but must never be able to hide, move or
   disguise a security control — that is a rendering-control property, not a styling preference.
6. **Server-rendered `html/template` + htmx 4 + strict CSP** (ADR `003`, `020` S1/S6). No inline
   `style=`; no `hx-on:`/`js:`; every interactive behaviour is a real `<form>`/`<a>` upgraded by htmx.
   Content swaps use `aria-live` status regions (WCAG 4.1.3, `R` §9).
7. **Sensitive actions require step-up (A13), and identifiers require verify-before-change.** Both are
   fixed by this contract (§6): the action set and assurance level come from the `D017` tenant policy
   read through the `M3.2` `Check` seam, falling back to the contract's built-in **v1 default set**
   (§6.1) when no policy key exists — never an *unoverridable* or *fail-open* action list, never an
   optimistic default.
8. **Every page is authenticated and tenant-scoped.** The `{tenant}` path segment is a routing hint
   only, never an authority (`019` §5.2 deny-closed tenant rule); render-time RBAC and the server-side
   re-check (`019` §5.6) apply.
9. **No tenant/PII data in any artifact** (STRUCTURE rule 7). Every address, device and app name shown
   in the wireframes is a **fictional example** on a reserved example TLD (`.example` / `.test`). Real
   tenant data never appears in a design doc or its HTML companion.

---

## 3. The account-center model (the shape all ten pages sit in)

Family B is not a flow — it is a **set of independent, re-enterable pages** under one shell, reached
from the account nav (B1–B10). Two structural rules from `019` §3.2 govern every page:

```
   account shell (020c §3.3):  top bar (product · user menu · sign out)
        │
        ▼
   [ B1 overview / security hub ]  ── state summary strip  →  task-grouped panels linking B2–B10
        │                             (show STATE before CONTROLS; danger zone separated)
        ├── B2 Profile ──────────── schema-driven attributes (editable/read-only/hidden)
        ├── B3 Password change ──── step-up → new+confirm → submit
        ├── B4 Identifiers ──────── step-up → new value → verify-before-change → pending → apply
        ├── B5 Passkeys ─────────── list-of-methods (add / rename / remove; lock-out guard)
        ├── B6 Authenticator app ── status card + setup wizard; remove behind step-up
        ├── B7 Backup codes ─────── view (single-show) / regenerate behind step-up (first generation: no step-up)
        ├── B8 Sessions ─────────── table, current marked; per-row revoke + revoke-all-others
        ├── B9 Connected apps ───── grant list + Revoke access
        └── B10 Danger zone ─────── deactivate (reversible) / delete (→ grace window + restore, then purge; v1) — separated, confirmation ladder
                                              │
   sensitive action  ───────────────────────►┘  [ A13 step-up modal ]  (021c — reused, not redrawn)
```

**Invariants the account center must hold (design-level, binding on `M2.x`):**

- **I1 — PRG everywhere.** Every mutating POST redirects (303) to the page's GET (or the B1 hub on a
  page-level change); fragments use the htmx `200` convention (`019` §5.2). No page renders as the
  response to its own POST.
- **I2 — state before controls (`019` §3.2).** B1 leads with a **status summary** (passkeys on · MFA
  on · password set · N sessions) rendered *above* any control; the danger zone is visually separated.
- **I3 — one shell, frozen nav (`020c` §3.3).** Every page renders the account shell with the same
  landmarks and the same nav list (`019` §5.3), current item marked `aria-current="page"` (WCAG 3.2.3
  Consistent Navigation).
- **I4 — no sensitive operation without step-up (§6.1).** A sensitive change is denied-closed on PDP
  timeout/error; the UI never degrades to "no confirmation required".
- **I5 — no identifier change without verify-before-change (§6.3).** The old identifier stays valid
  until the new one is confirmed; there is a visible **pending** state.
- **I6 — no destructive action without a confirmation ladder (§6.2).** Consequences → step-up → typed
  phrase → destructive button (not default focus); Cancel is prominent and distinct from close.
- **I7 — render ≠ enforce.** A control the principal cannot use is **not rendered** (M3.3); the server
  re-checks on submit regardless (`019` §5.6). Nothing sensitive is authorised by hiding a button.

---

## 4. Shared render contract (what every account page receives)

Each of the ten pages is one template over a **single, shared `AccountPageData`** (plus page-specific
sub-structs). `AccountPageData` **is the `Page.Data` payload** (`020c` §4 `Page{Title,Branding,Nonce,Data,Nav}`);
page title, branding, nonce and nav live on `Page`, **not** here (F2/F17). Defining the payload once is
what keeps `022a`–`022c` short: each sub-design only specifies the slots a page fills and the states it
draws, never the plumbing.

```
AccountPageData {                 // == 020c §4 Page.Data
    ID         : PageID           // B1..B10 — drives analytics, focus target
    Form       : []FormSpec       // nil/empty for read-only pages; per-group forms (B2 has several), each {name, action, method, fields, submit label}
    Notice     : *NoticeSpec      // success/neutral banner (e.g. "Password changed") — a-alert
    Error      : *ErrorSpec       // nil, or { summary?, field errors, role } — see §5.3
    State      : LoadingState     // idle | submitting | done — see §5
    LiveRegion : *LiveRegionSpec  // always-present status region (role="status", aria-live="polite", aria-atomic="true") for HTMX swaps (F6)
    Help       : LinkSpec         // fixed help slot (WCAG 3.2.6), same position as the shell
    // page-specific sub-structs (filled in the sub-designs):
    Summary    : *HealthSummary   // B1 only: the state-before-controls strip
    AttrSchema : []AttrField      // B2 only: compiled tenant attribute schema (M1.3), already validated
    Factors    : []FactorRow      // B5/B6/B7 only: list-of-methods rows (status, last-used)
    Sessions   : []SessionRow     // B8 only: a-session-row entries (device, location, last active, current)
    Grants     : []GrantRow       // B9 only: app name, grouped scopes, authorised, last used
    Danger     : *DangerState     // B10 only: lifecycle status, restore-until, confirmation stage
}
```

**Contract rules (binding on every Family B template):**

- **C1 — fields are real `<input>`/`<select>`/`<textarea>` with correct `autocomplete`.** B3/B4 new
  values use `new-password` / `email`; the step-up re-auth (§6.1) reuses A13's `current-password`.
  Correct tokens reduce phishing surface; they are not optional polish.
- **C2 — every field label is visible and `<label for>`-associated.** Placeholder text is never the
  only label (WCAG 3.3.2); tenant-configurable *labels* come from tenant config, not hard-coded.
- **C3 — one `<h1>` per page**, and it is the shell `Page.Title` (`020c` §4); heading order never skips. The shell chrome is
  not a heading.
- **C4 — errors render in two places, always both** (WCAG 3.3.1 + 3.3.3): a page-level
  `a-form-summary` at the top (`role="alert"`, receives focus) **and** a field-level error inside the
  `a-field` wrapper, linked by `aria-describedby`/`aria-invalid`.
- **C5 — HTMX swaps announce.** Any partial update (per-group profile save, revoke row, regenerate)
  writes its result into an always-present `LiveRegion` (`role="status"`, `aria-live="polite"`, `aria-atomic="true"`) (WCAG 4.1.3) and moves focus per `020c` §6 (F6).
- **C6 — no control is disabled without a visible reason.** A disabled action ships with an adjacent
  `role="status"` explaining why (WCAG 3.2.6/4.1.3) — or is removed from the DOM when policy forbids
  it entirely.
- **C7 — no color-only signal.** Status (on/off, enabled, pending) always carries text/icon, not colour
  alone (WCAG 1.4.1) — `a-badge`/`a-status-dot` include an `sr-only`/visible label.
- **C8 — help slot fixed.** The help slot is in the same screen position on all ten pages (WCAG 3.2.6);
  content varies, position does not.

**i18n (as `021` §4).** Every copy string in `022a`–`022c` is **illustrative English source text**,
not a literal requirement. `M2.5` owns the string catalog and i18n mechanism; this doc fixes the
*phrasing principles* (plain-language scope wording, honest destructive copy, latency honesty), not
exact wording.

---

## 5. The state triad every page must draw

Every one of the ten wireframes in `022a`–`022c` explicitly draws **three non-happy states** in
addition to the default. `019` §5.6 fixes that every list page defines empty + loading; this section
specifies the self-service shape once.

### 5.1 Loading (`State: submitting` / fragment swap)

- A submitting form's button becomes `a-button` in its busy state — **label stays visible** (never a
  bare spinner that hides what was clicked); an `a-spinner` sits beside the label.
- Only the **submit button** is disabled during submit (`hx-disabled-elt` scoped to the button, with an `a-button` busy state); **value-bearing inputs stay enabled** but `readonly` so their values are still serialized (F19; `aria-disabled` is deliberately **not** used — it would contradict "stay enabled" for AT), and the form is guarded against double submit; progress is announced via the `LiveRegion` (F6, N10). The earlier "enabled but aria-disabled" contradiction is resolved.
- Panel/table regions loaded by htmx use `a-skeleton` (B1 panels, B5/B8/B9 lists) with `aria-busy` on
  the container and `aria-hidden` on the skeleton — skeletons are never announced.

### 5.2 Empty (`State: done`, nothing to show)

Self-service empty states, which are genuinely reachable (D7/D8):

- **B5/B6/B7 "no factor of this kind yet"** — an `a-empty-state` with the add/enrol CTA, never a bare
  empty list. (B7 has no "empty" in the same sense — it shows the generate CTA, not a list.)
- **B8 "one session only"** — the table renders the current session; per-row revoke for it is the
  "sign out" affordance, and "revoke all other sessions" is hidden until there is another session.
- **B9 "no connected apps"** — `a-empty-state` "No apps have access to your account".
- **B2 "all attributes admin-managed"** — a read-only profile with an explanatory note, not a form
  with no fields.

### 5.3 Error (`Error: ErrorSpec`)

Two error *channels*, both always drawn (rule C4):

1. **Page summary** — `a-form-summary` at the top, `role="alert"`, receives focus after the swap.
   Shown for form-level failures (wrong current password on step-up, invalid new value, verification
   failed).
2. **Field inline** — rendered by **`a-field`** under the specific input (`020b` §3.2). Shown only
   when the field is at fault *and* naming it does not leak information. **Not `a-inline-error`**,
   which is the error-*page* component for the D family.

**Copy taxonomy (binding, drawn per page in `022a`–`022c`):**

| Class | Copy rule | Example |
| --- | --- | --- |
| Step-up failure (wrong current password/factor) | **one** generic message for the whole form; never names which factor failed | "That didn't work. Try again." |
| Policy rejection (new password fails rule) | explains the *category* so the user can self-fix; no composition-rule nagging (NIST) | "That password is too short. Minimum is 15 characters." |
| Verification pending (B4) | states plainly that the change is **not yet active** and that the old value still works | "Check your new email to confirm the change. Until then, use your old email." |
| Conflict (B4 — address already in use) | non-enumerating; offers the next step | "We can't use that email. If you already have an account with it, sign in instead." |
| Rate-limited | coarse, human, no retry-count leak; always offers the path forward | "Too many attempts. Try again in a few minutes." |
| System fault | **red** is reserved for genuine faults (system down, `server_error`) | "Something went wrong on our end." |

---

## 6. Cross-cutting behaviours (fixed here, reused by every sub-design)

### 6.1 Step-up — reuse A13, never redraw it

Every sensitive mutation on Family B is gated by the **A13 step-up modal defined in `021c`** — this doc
**reuses** it, it does not redraw it. The contract:

- **A13 is a focus-trapped `a-modal`** (`021c` A13) that **names the protected action** ("before
  changing your password"), accepts only an **already-bound** factor, restores focus to the interrupted
  form on success, and never silently completes the action on Esc/Cancel. The confirmation dialog for destructive actions uses `role="alertdialog"` with Cancel receiving initial focus (WCAG 2.4.7/2.4.11).
- **The PEP owns the gate.** The PEP (`M3.3`) is the route guard on the self-service (Family B) routes;
  the **PDP** (`M3.2` `Check` seam) decides *whether* an action requires a step-up and at what level,
  reading the **`D017`** tenant policy when a key exists, otherwise the contract's built-in **v1
  default set** (§6.1, step-up policy bullet) — never an unoverridable or fail-open list.
- **Deny-closed.** On PDP timeout/error the action is **denied** (STRUCTURE rule 7) and the user sees
  the neutral A13 interstitial; the machine never degrades to "no confirmation required".
- **Step-up policy (F7).** The D017 policy registry (`00-global/017`) does **not** yet include explicit step-up policy keys for self-service actions (G1 dependency, N1). Therefore, for **UX.3 v1**, the gated action set is treated as a **hard-coded, reviewable v1 set** (consistent with §5/§8 in `R` and this doc's action list) to avoid fabricating keys that do not exist: v1 gated actions include B3 password change, B4 identifier change, B5 passkey add/remove, B6 TOTP remove, B7 backup-code **regenerate** (first-time generation is not gated — nothing to invalidate), B10 deactivate/delete. **Revoke-all-other-sessions (B8)** and **revoke a grant (B9)** are in the same v1 default set (step-up required); a future `D017` key may relax or tighten either per tenant, and an *unset/unreadable* key must resolve **fail-closed to the v1 default**, never to "no step-up" (F21). **Revoking a single other session (B8, per-row) is confirmation-only in v1** (targeted, visible, individually confirmed) and revoking the *current* session is the sign-out confirmation; neither is step-up-gated (NEW-3). The **fresh step-up carrier/context** for post-step-up verification (e.g. `auth_time`/`acr`/`amr` and step-up inputs consistent with `016` §7.6, `prompt/max_age/acr_values`) is carried as the **A13 step-up session state** (name: **fresh-step-up carrier**) returned to the protected form on success. See §9 (Decision F7) for registering the required step-up policy keys via G1.
- **Timing.** Step-up is enforced **at the mutation endpoint** as well as in the UI (render ≠ enforce,
  I7). A direct POST without a fresh step-up is rejected server-side.

The wireframes in `022a`–`022c` show only the *trigger* (a button that opens A13) and the *return*
(focus restored, `Notice` shown) — the modal itself lives in `021c`.

### 6.2 Confirmations — one reusable alert-dialog contract

Cross-provider norm (`R` §8) and WCAG 2.2 SC **3.3.4 Error Prevention (Legal/Financial/Data)** for
destructive actions. One **reusable confirmation dialog** is shared by **B5/B6/B7/B8/B9/B10** (research
Q8) — B4 uses step-up + pending only, no destructive dialog. The **destructive variant**
(`a-confirm-dialog--danger`) is used by B5 remove, B7 regenerate, B9 revoke, B10 delete; the **lighter
confirm** (`a-confirm-dialog`, no modifier) is used by B6 remove and B8 sign-out/revoke-all (F5):

- **Role & labelling.** `role="alertdialog"` + `aria-modal="true"`, labelled by its heading; the
  heading **names the consequence**, not "Are you sure?".
- **Focus.** Initial focus lands on **Cancel** (the safe action); focus is trapped while open; focus
  returns to the triggering control on close/success (WCAG 2.4.7/2.4.11).
- **Labels.** Buttons are **specific verbs** ("Remove passkey", "Delete my account"), never "OK/Cancel"
  ambiguity; the destructive button is `a-button--danger` and is **never the default focus**.
- **Cancel ≠ close.** A real, prominent Cancel distinct from a close affordance (`R` §8; NN/g). Esc
  always closes without performing the action.
- **Built on `020b` primitives** (`a-modal` variant `confirm-destructive`, `a-button` danger). This composition is named **`a-confirm-dialog`** and recorded as a `020b` amendment in §9.2 (F4/N11); this doc references that name throughout.

The **B10 typed-confirmation ladder** (consequences → step-up → typed phrase → destructive button) is
this same dialog *plus* a type-to-confirm field and is specified in `022c`.

### 6.3 Verify-before-change — the identifier rule (B4)

Identifier changes (B4) follow the canonical OWASP "Changing Registered Email Address" flow (`R` §4):
step-up → collect new value → **verify the new value before it takes effect** (a verify link/nonce to
the new address, a "not me"/reversal notice to the old) → a visible **pending** state where the old
identifier stays valid → apply → notify the old address → invalidate other sessions. Anti-enumeration
copy is mandatory. Full wireframes live in `022a`; B4 is named here because **no identifier page may
skip the pending state** (I5).

### 6.4 PEP/PDP posture (deny-closed)

Family B is the primary **citizen-facing authorization surface** of the platform. The wireframes do
not draw the PEP/PDP; they pin the *user-visible consequence of a deny*: a sensitive action a policy
forbids is **not rendered** (render-time RBAC, M3.3), a direct POST is **rejected server-side**, and a
PDP outage yields the neutral denied state — never an optimistic default.

---

## 7. Standards & attack vectors

### 7.1 Standards adherence (what the wireframes must satisfy)

| Standard | Requirement | Where it binds |
| --- | --- | --- |
| **WCAG 2.2 AA** 3.3.4 | error prevention (legal/financial/data) on destructive actions | §6.2, `022c` B10 |
| **WCAG 2.2 AA** 3.3.1 / 3.3.3 | error identification + suggestion | §5.3, C4 |
| **WCAG 2.2 AA** 3.3.2 / 1.3.1 | visible labels, programmatic association | C2 |
| **WCAG 2.2 AA** 3.2.3 / 3.2.6 | consistent navigation + consistent help | I3, C8 |
| **WCAG 2.2 AA** 4.1.3 | status messages on HTMX swaps | C5, §5.1 |
| **WCAG 2.2 AA** 1.4.1 / 1.4.3 / 1.4.11 | not colour-only; contrast on controls | C7, `020a` §6.1 |
| **WCAG 2.2 AA** 2.4.7 / 2.4.11 | focus visible + not obscured | §6.2 dialog focus |
| **WCAG 2.2 AA** 3.3.7 / 3.3.8 | no redundant entry; accessible auth | C1, B3/B4 |
| **NIST SP 800-63B-4** | no composition rules, no rotation, allow paste/manager, length+blocklist | B3 |
| **OWASP** (email change, auth cheatsheets) | re-auth + verify-before-change, anti-enumeration, rate-limit | §6.3, B4 |
| **RFC 7009** | token revocation under grant revoke | B9 |
| **CSP Level 3** (strict, `020` S6) | no `unsafe-inline`/`unsafe-eval`; nonce'd style only | constraint 6 |

### 7.2 Attack vectors this design defends against

| # | Vector | Control in this design |
| --- | --- | --- |
| 1 | **Credential/identifier change without re-auth** (session-riding attacker) | §6.1 step-up on B3/B4 (deny-closed); server-side enforcement I7 |
| 2 | **Identifier takeover via unverified change** | §6.3 verify-before-change + pending state + old-address notice (I5) |
| 3 | **Credit-harvesting overlay via tenant custom CSS** | constraint 5: custom CSS scoped, never restyles security controls (`019` §5.7) |
| 4 | **Account enumeration via identifier change (B4)** | non-enumerating conflict copy (§5.3); uniform response shape |
| 5 | **Irreversible accidental deletion** | §6.2 + B10 confirmation ladder, typed phrase (I6); delete enters a **v1 grace window** with `restore_until` + a step-up-gated **Restore** action, so deletion is reversible until the purge date (§9.2 F13)* |
| 6 | **Cross-tenant / IDOR by session or path tampering** | `019` §5.2 deny-closed tenant rule; query tenant from verified `TenantCtx` |
| 7 | **CSRF on state-changing POSTs** | same-origin + CSRF/`SameSite` posture owned by `M2.5`/`M5.1` (`020b` §8) |
| 8 | **XSS via reflected profile/grant/device values** | all dynamic text via `html/template` auto-escaping; no `style=`/`hx-on:` |
| 9 | **Clickjacking of confirmation dialogs** | `frame-ancestors 'none'` (`020` S6) |
| 10 | **MFA/factor removal to weaken the account** | B5/B6 lock-out guard: explicit "you may lose access" acknowledgement (research §5) |

---

## 8. Grilling record

*(self-grill recorded below; the independent `design-critic` round 2 is in §8.2, later critic rounds in §8.3)*

### 8.1 Self-grill (design-grill answers 0–17)

Re-run 2026-10-17 (round 3) with the `design-grill` skill against the four-doc `022` set as it now
stands — umbrella + `022a`/`022b`/`022c` carrying per-page `Wireframe` sections, the always-present
`LiveRegion`, the named `a-confirm-dialog` amendment, a hard-coded v1 step-up set with explicit G1
dependencies, design-level consumer-defined contracts, and an `M1.2`-mapped lifecycle. Wireframe
design-only, so the DB/event/OpenAPI answers stay *none*; the substance is §0 extensiveness and §0b
seams. The re-grill retains the F1–F13 series (statused below) and surfaces **F14–F22**.

**F1 — CLOSED (2026-10-17 drawing pass).** Initially all three sub-designs opened with *"Scaffold —
wireframes pending the grill pass"* and every page's `Wireframe` section was a **bullet-point
slot/layout list**. All ten pages (B1–B10) are now drawn as **boxed wireframes** matching the
`021a`–`021c` fidelity (shell frame + content column + B10 confirmation ladder), the scaffold status
lines are cleared, and V1 is satisfied. **F20 (the fidelity gate) is closed by the same pass** — the
"draw, or redefine wireframe" choice was resolved by drawing.

**Status of the round-1 series after the rework:**

| ID | Status |
| --- | --- |
| F1 | **Closed** — B1–B10 drawn (F20 closed by the drawing pass). |
| F2 | **Closed** — §4 rewritten as the `020c` `Page.Data` payload; `Shell`/`Title`/`Breadcrumb` removed (F17 applied). |
| F3 | Closed — `Breadcrumb` removed from §4. |
| F4 | Closed (design level) — `a-confirm-dialog` amendment recorded in §9.2; V3 qualified (F18). |
| F5 | Closed — §6.2/Q8 scope reconciled to B5/B6/B7/B8/B9/B10 with destructive vs lighter variants named. |
| F6 | Closed — `LiveRegion` slot added (§4, C5). |
| F7 | Closed — fresh-step-up carrier named (§6.1); G1 dep recorded. But it contradicts §2 constraint 7 → **F14**. |
| F8 | Closed — B2 uses `a-attribute-list`. |
| F9 | Closed — B9 uses `a-consent-scopes`. |
| F10 | Closed — Q10 added (rename in v1). |
| F11 | Closed — §9.2 F11 display-once. |
| F12 | Closed — §9.2 F12, B8 device + last-active default. |
| F13 | Superseded (Q1=B, 2026-10-20) — v1 renders the grace/restore flow: self-deactivate maps to `disabled`; delete enters a pending-deletion state with `restore_until` + restore; `M1.2` schema slice + `D017` grace key are prerequisites. |

**Answers 0–17 (re-grill 2026-10-17):**

| # | Answer |
| --- | --- |
| 0 | **Extensiveness.** Per-page **boxed `Wireframe`s** now exist for B1–B10 (shell frame + content + B10 ladder), and the umbrella contract (why-preamble, `AccountPageData` as the `020c` `Page.Data` payload, state triad, A13 reuse, `a-confirm-dialog`, verify-before-change, PEP/PDP, standards, attack vectors, V1–V10, Q1–Q10) is present and cross-referenced. F14–F22 applied (fix pass 2026-10-17, re-verified by the post-fix critic rounds in §8.3/NEW-1·NEW-3·NEW-5). |
| 0b | **Seams (consumed, not invented).** (i) attribute render from the compiled `M1.3` schema; (ii) factor rows from `M2.3`/`M2.4`; (iii) step-up policy from `D017` via the `M3.2` `Check` seam; (iv) branding via `020a`/`tenant_config`; (v) scope catalogue + grants from `authn` (`M2.1`/`M2.2`). No *new* SPI seam. **Sealed:** no per-page/swappable account template (branding is tokens-only, constraint 5); the confirmation dialog is a **composition** of `020b` primitives, not a provider seam — but it needs the `alertdialog` role added to `020b` (**F4**, not yet landed → **F18**). Consumer-defined contracts named at design level (`AttributeSchemaReader`/`IdentifierStore`/`SelfServiceLifecycle`, N2); signatures deferred to `M2.5`. |
| 1 | Goal: approved wireframes B1–B10 + the shared self-service contract (`AccountPageData`, state triad, A13 reuse, alert-dialog contract, verify-before-change). Non-goal: implementing any page. Interface: `AccountPageData` (§4). Touches: design docs only. Extension surface: attribute schema / factor status / step-up policy / branding — consumed seams, no new one. |
| 2 | **Alternatives.** (a) *State-before-controls hub* (chosen) vs *control-first dashboard* (rejected: hides posture). (b) *List-of-methods credential hub* (chosen) vs *one form per factor* (rejected: no overview, re-architecture per factor). (c) *One reusable alert-dialog* (chosen) vs *ad-hoc dialog per page* (rejected: inconsistent focus/labels, WCAG drift). (d) *Umbrella + 3 sub-designs* (AGENTS/`020` precedent) vs *monolith* (rejected). |
| 3 | **10× break.** Not throughput-bound; the limit is template/state count — 10 pages over one shell + one shared struct. The wide `AccountPageData` (every page's sub-struct on one type) is the maintenance cost; mitigated because a sub-design fills only its slots. Revisit if pages exceed ~16. |
| 4 | **Contracts.** Events: none · OpenAPI: none · DB: **B10 needs an `M1.2` schema slice (pending-deletion state + `restore_until`) + a `D017` grace key — prerequisites for `M2.5`** (Q1=B/F13). Cross-task commitments: nav grouping → `019` amendment (**Q9**); `alertdialog` role → `020b` amendment (**F4**); scope catalogue ownership → `authn` (**Q6**, with `021` Q8 `action:resource`); per-grant last-used build dependency (**Q6**); B10 lifecycle values + grace → `M1.2`/`017` (**F13**). |
| 5 | Nothing becoming non-immutable. B10 is a **status transition** (not a row-drop) audited append-only via `M1.7` (`022c`), consistent with `009` §3's status-flip model — but the transition *values* are unresolved (**F13**). |
| 6 | No rows — design only. Every page is tenant-scoped (constraint 8); a B10 transition writes through the `M1.2` tenant-scoped table (`tenant_id`+`region`). |
| 7 | **PEP/PDP.** §6.4 pins PEP = `M3.3` route guard on Family B routes, PDP = `M3.2` `Check` reading `D017`; deny-closed on timeout/error; a forbidden action is not rendered (I7). Fresh-step-up carrier named (§6.1). **F21 resolved:** B8 revoke-all-others + B9 revoke are in the v1 default set, single-other-session/current-session revoke are not, and an unset/unreadable key resolves **fail-closed to the v1 default** (§6.1). |
| 8 | **Secrets/PII.** Fictional example data only (constraint 9; STRUCTURE rule 7). Concern: `a-session-row` advertises IP; default should be device+last-active, IP/location policy-gated (**F12**). |
| 9 | No other service's DB — pages are served by `authn`; B10 goes through the `M1.2` contract/status transition, never a cross-module read. |
| 10 | DB write + outbox in ONE tx — yes: the B10 transition writes status + outbox + audit in one tx (`M1.7`, stated in `022c`). |
| 11 | No new `go.mod`; templates live in the already-approved `libs/ui` (`020` §0c, `020c`). |
| 12 | Seams: see 0b — consume, don't invent; explicitly no swappable account template (sealed); confirmation dialog is a composition, not a seam. |
| 13 | No new dependency (stdlib + `libs/ui` + existing seams). |
| 14 | No code — minimal diff is the four docs, plus drawing the ten wireframes (F1). |
| 15 | **Verify/rollback.** V1–V10 checklist + `UX.6` renders the set; rollback = docs only. The expensive-to-reverse commitments are architectural (state-before-controls, A13 reuse, verify-before-change) and bind `M2.2`–`M2.5`. V3 currently fails as written (`a-confirm-dialog` absent from `020b` §3 → **F18**); V2 is over-ticked on pages whose empty state is n/a (**F22**). |
| 16 | Serves **`UX.3`** (*wireframes approved; feeds 2.5*). |
| 17 | **Buildable from the doc alone?** Not yet — the wireframes are layout lists, not drawn (**F20**); and the B2 step-up contradiction (**F15**), B3 double-collect (**F16**) and the disable-inputs-submit hazard (**F19**) would each be improvised. Once F14–F22 are applied, residual improvisation is `M2.5`'s own task design (template wiring, htmx endpoints, i18n keys), correctly out of scope for a wireframe set. |

**Findings (round 1):**

| ID | Finding | Fix |
| --- | --- | --- |
| **F1** | Ten wireframes undrawn — `022a`–`022c` all say "Wireframe (TBD — drawn in the grill pass)"; V1 requires a wireframe per page; the sub-design cross-check ✓s are pre-ticked | **Draw B1–B10 in `022a`–`022c` in this pass**, and tick the cross-check rows only once drawn. **Blocking.** |
| F2 | `AccountPageData.Shell` (branding/nonce/skip-link/nav) plus a separate `Nav` field duplicate shell state and do not reconcile with `020c` §4's `Page{Title,Branding,Nonce,Data any,Nav}` + `Render(w,shell,page,data Page)` | State that `AccountPageData` is the page-specific `Data` payload passed via `Page.Data`; drop/define the `Shell`/`Nav` duplication; reconcile `021` §4 the same way (cross-family). |
| F3 | `Breadcrumb` is in `AccountPageData`, but `020c` §3.3 account shell has "page header (title + optional actions)"; only the console shell §3.4 has a breadcrumb | Drop `Breadcrumb` (one-level-deep pages; nav marks current) or amend `020c` §3.3. |
| F4 | §6.2 requires `role="alertdialog"`; `020b` `a-modal` ships only `dialog`/`confirm-destructive` with `role=dialog` | Add an `alertdialog` role to the `a-modal` `confirm-destructive` variant (or a named component) as a `020b` amendment. |
| F5 | §6.2/Q8 scope the confirmation dialog to B4/B5/B7/B10; `022b` also uses it on B6 ("step-up + confirmation"), B8 ("sign-out confirmation"), B9 ("(confirmation, §6.2)") | Reconcile the list; distinguish the destructive variant (B5/B7/B10) from the lighter confirm (B6/B8/B9). *(Resolution 2026-10-17: scope corrected to **B5/B6/B7/B8/B9/B10** — B4 uses step-up + pending only; see §6.2/Q8.)* |
| F6 | §4 C5 + §5.1 require an always-present `aria-live` status region; `AccountPageData` has no such slot (`Notice`/`Error` are banners) | Add a `Status`/live-region slot to the contract (mirror `021` §5.1's always-present `role=status`). |
| F7 | §6.1 says a direct POST without a "fresh step-up" is rejected, but no carrier (auth_time/acr freshness, per-action policy) is named | Name the freshness carrier + window source (`D017`); flag to `M2.5`/`M2.2`. |
| F8 | B2 does not reference the existing `020b` `a-attribute-list` (editable/readonly/redacted profile) | Reference `a-attribute-list` (+ `a-fieldset`/`a-field`) so there is one profile renderer. |
| F9 | B9's plain-language scopes do not reference `020b` `a-consent-scopes`, and the scope catalogue is not tied to A5's source | Reference `a-consent-scopes` (or a table variant); tie it to the same `authn` scope catalogue (`021` Q8). |
| F10 | B5 leaves passkey rename ambiguous (`rename?/remove`) — not in §9 Q1–Q10 | Decide (recommend rename in v1, per `R` §5) or add to §9. |
| F11 | B7 shows "remaining-count" though codes are single-show/display-once (`Q3`) | Clarify: display-once with no persistent count, or specify `M2.4` issued/consumed tracking. |
| F12 | `020b` `a-session-row` shows IP; `Q5`/`R` §6 want no location by default, and constraint 9 forbids PII | Default device + last-active; IP/location only when tenant policy enables it (the user's own data). |
| **F13** | `Q1`'s recommended lifecycle (`active→deactivated`, `deletion request→grace→purge`) is **not** supported by the shipped `M1.2` schema — `CHECK (status IN ('active','disabled','deleted'))` (migration `000002`; `009` §3), with no restore-until/grace column and no `D017` grace key (`017` registry is closed) | Either map self-deactivate onto the existing `disabled` (and reject a separate `deactivated`), or specify the `M1.2`-owned CHECK values + grace columns + the `017` key in the same change; say which. Flagged to `M1.2`/`G1`. |

**Verdict (round 1): APPROVED WITH CHANGES** — F1 is blocking; F2–F13 required. The umbrella's
why-preamble, render contract, state triad, A13 reuse, verify-before-change, PEP/PDP and attack-vector
sections are sound and grounded in `R`/`019`/`020`; the required changes are additive (draw + reconcile),
not architectural. The changed parts (the ten wireframes + F2–F13) re-grill before round 2.

**Findings (re-grill, 2026-10-17):**

| ID | Finding | Fix |
| --- | --- | --- |
| **F14** | §2 constraint 7 says step-up reads `D017` *"never a hard-coded action list"* (`022` lines 102–103), but §6.1/F7 now defines a **hard-coded v1 gated set** (`022` line 279) | Reconcile. Recommended: allow a hard-coded **v1 default that is `D017`-overridable and fail-closed**, and rephrase constraint 7 as "never an *unoverridable, unfail-closed* action list." |
| **F15** | **B2 step-up contradiction.** `022a` B2 wireframe requires A13 step-up before mutation (line 92) and in `Slots` (line 82), but B2 is **not** in §6.1's v1 gated set (line 279) and the B1–B4 cross-check marks B2 **V5 = "—"** (line 153). (B5 `Rename` also takes step-up, line 62, but §6.1 lists only "B5 passkey add/remove".) | Decide B2's rule: recommend **no step-up for ordinary profile save** (re-auth fatigue); require it only for `M1.3` sensitivity=security / identifier fields. Then align the wireframe, §6.1's set and the cross-check. Same for B5 rename. |
| **F16** | **B3 double-collects the current password.** `022a` B3 `Form{current-password (step-up), new-password, confirm-new}` (line 106) plus *"include `current-password` in step-up context"* (line 115), while §4 C1 says the step-up re-auth reuses **A13's** `current-password` (line 187) and A13 already collects it (`021c` A13). Redundant entry (WCAG 3.3.7). | Remove `current-password` from the B3 form; A13 owns the re-auth. |
| **F17** | **`AccountPageData` still duplicates 020c `Page`.** §4 lists `Shell : ui.Shell` and `Title` (lines 165–166) though §9.2 F2–F3 says `AccountPageData` is the page-specific `Page.Data` payload and no longer duplicates `Shell`/`Nav`; `020c` §4 defines `Page{Title,Branding,Nonce,Data any,Nav}` + `Render(w,shell,page,data Page)`. | Rewrite the §4 struct to drop `Shell`/`Title` (they are `shell`/`Page` args) and state exactly how `Page.Data` carries `AccountPageData`; reconcile `021` §4 the same way. |
| **F18** | **V3 fails as written.** §10 V3 requires *"only `a-*` components that exist in `020b` §3"*, but `a-confirm-dialog` (used by B5/B6/B7/B8/B9/B10) does not exist there — `020b` line 127 ships `a-modal` with `role=dialog` only; the amendment is recorded in §9.2 F4/N11 but `020b` is not edited (N13). | Land the `020b` `a-confirm-dialog`/`alertdialog` amendment, and qualify V3: "in `020b` §3 **or** the amendments recorded in §9.2." |
| **F19** | **`hx-disabled-elt` on value-bearing inputs can drop the POST body.** §5.1/C5 and every page say *"inputs are disabled during submit (`hx-disabled-elt`)"* (e.g. `022a` B3 line 116); disabling controls excludes them from form serialization, so a mutation can POST without its data. | Disable only the **submit button** (`a-button` busy state); use `readonly`/`aria-disabled` on value-bearing inputs; keep the double-submit guard. Reconciles the earlier "enabled but aria-disabled" concern without losing values. |
| **F20** | **F1 not closed (fidelity).** The sub-designs still open *"Scaffold — wireframes pending the grill pass"* (`022a`/`022b`/`022c` line 3) and render `Wireframe` as **bullet lists**, not drawn screens; `021a`–`021c` draw full boxed wireframes (`021c` lines 296–312). | Draw B1–B10 as boxed wireframes (as `021`) **or** formally define "wireframe = slot/layout spec" in V1 and clear the status lines. **Gate for approval.** |
| **F21** | **B8/B9 unset step-up default is undefined.** §6.1: *"B8 revoke-all-others and B9 revoke a grant default to **policy-gated** … but may be unset in v1"* (line 279) — an unset key reads as *no* step-up, i.e. fail-open, against I4/STRUCTURE rule 7. | State the fail-closed default explicitly (recommend: require step-up for **revoke-all-others**; revoke-one and revoke-grant may be unconfirmed), and register the keys in G1. |
| **F22** | **Minor consistency.** V2 is ✓ on pages whose empty state is `n/a` (B3/B4, `022a` lines 151–153) against §5.2/N5; §8 has two `### 8.2` headings and §8.1's answer-0 mentions "Q1–Q9" though **Q10** exists; `Q1` (line 436) still recommends three lifecycle states without the F13 annotation §9.2 claims. | Split V2 (loading/error always; empty only where reachable) and mark `n/a`; renumber the critic headings; sync the Q-list and annotate Q1 with the F13 v1 mapping. |

**Verdict (round 3): APPROVED WITH CHANGES** — the contract, seams and architecture remain sound and
grounded in `R`/`019`/`020`/`021`/`016`/`017`; F14–F17 are required, F18–F22 minor, and **F20 is the
approval gate** (the deliverable is a drawn wireframe set). The changed parts re-grill, then a fresh
independent `design-critic` pass runs before the user review.

**Resolution (2026-10-17 fix pass).** All findings are applied in-scope: **F14** (constraint 7 rephrased:
v1 default set, `D017`-overridable, fail-closed) · **F15** (no step-up on ordinary B2 save or B5 rename;
§6.1 set, wireframes and cross-checks aligned) · **F16** (B3 no longer collects the current password;
A13 owns re-auth) · **F17** (§4 rewritten as the `020c` `Page.Data` payload; `Shell`/`Title`/`Breadcrumb`
removed) · **F18** (V3 qualifies `020b` §3 *or* §9.2 amendments; `a-confirm-dialog` amendment recorded) ·
**F19** (only the submit button disables on submit; inputs stay enabled/serialize) · **F20** (B1–B10 drawn
as boxed wireframes; status lines cleared) · **F21** (B8 revoke-all + B9 revoke move into the v1 default
set; unset/unreadable key resolves fail-closed) · **F22** (V2 split into V2a/V2b; §8 headings renumbered;
Q-list synced to Q10; Q1 annotated with the F13 v1 mapping; `R` citation corrected). Re-grill of the
changed parts and a fresh independent critic follow before the user review.

### 8.2 Independent critic (design-critic) — round 2

The independent `design-critic` (2026-10-17, round 2) returned **REWORK** with findings **N1–N14**
overlapping F1–F13. These were addressed in-scope in the rework: drawing wireframes (F1), aligning
`AccountPageData` to `020c` (F2–F3), step-up policy + fresh-step-up carrier (F7, N1), lifecycle schema
dependency (F13, N3), `a-confirm-dialog` amendment (F4, N11), live-region slot (F6, N10),
`a-session-row` IP policy (F12), `a-attribute-list`/`a-consent-scopes` usage (F8–F9), B10 restore entry
point (N7). The N-series decisions are carried in §9.2.

### 8.3 Independent critic — rounds 4–10 (post-fix)

Round numbering: **r1** = self-grill (F1–F13, §8.1) · **r2** = independent critic (N1–N14, §8.2) ·
**r3** = self-grill re-pass (F14–F22, §8.1 answers 0–17) · **r4–r10** = independent critic post-fix (below).

**Round 4 (2026-10-17, cold on the fixed set): APPROVED WITH CHANGES.** The critic accepted that F14–F22
were largely resolved but returned three required changes:

| ID | Finding | Fix |
| --- | --- | --- |
| **NEW-1** | `022c` had no per-page cross-check table (unlike `022a`/`022b`), leaving B10's V-checks ambiguous | Added the B10 cross-check table (`022c`) |
| **NEW-3** | B8 per-row revoke of a single *other* session was underspecified — was it step-up-gated? | Made explicit: single-other-session revoke = confirmation-only in v1; current-session = sign-out confirmation; only revoke-**all**-others is step-up-gated (§6.1, `022b` B8) |
| **NEW-5** | Grilling-record terminology inconsistency ("round-4 critic" vs "round 3 pending") | This renumbered section; §8.1 answer-0 wording |

**Round 5 (2026-10-17, cold on the r4 fixes): APPROVED WITH CHANGES.** The critic verified NEW-1
correctly applied, confirmed NEW-3/NEW-5 applied at the named sites, and found they left contradicting
text plus a still-open F5. Required changes **R1–R3** and minor **M1–M5** were applied:

| ID | Finding | Fix |
| --- | --- | --- |
| **R1** | §9.2 **F7/N1** row still read "B8/B9 policy-gated if unset" (fail-open), contradicting F21/§6.1 | Rewrote §9.2 F7/N1 to the fail-closed v1 default + NEW-3 carve-out; cleared the §8.1 answer-7 gap note |
| **R2** | `022a` B3 still said "Inputs disabled per §5.1" (the F19 hazard, on B3 itself) | Replaced with the F19 wording (submit button only; value-bearing inputs enabled/`readonly`) |
| **R3** | F5 still `Partial`; §6.2/Q8 listed dialog scope as B4/B5/B7/B10 (B4 has none; B6/B8/B9 omitted) | Reconciled §6.2/Q8 to **B5/B6/B7/B8/B9/B10** (B4 = step-up + pending only) with destructive vs lighter variants named; F5 marked closed |
| **M1** | §8 preamble said "round 3 is pending" while §8.3 recorded it | Reworded the preamble; this section renumbered r1–r6 |
| **M2** | Round-1 status table showed F1 `Open`, F2 `Partial` after both were fixed | Refreshed F1/F2 rows to `Closed`; removed the stale "Reopened as F20" line |
| **M3** | Cross-check row sets diverged from §10 (`022a` lacks V3; `022b` lacks V3/V9; `022b` ticks V4 for B8/B9 but §10 scopes V4 to B2–B7,B10) | Aligned the three tables' rows/symbols to §10 (V4 restored to B8/B9; explicit n/a where a check is not applicable) |
| **M4** | §3 diagram still showed "B5 … rename?" (F10 closed rename in v1) | Dropped the "?" |
| **M5** | B7 gating wording: `022`/`022a` said "regenerate", `022b` said "generate/regenerate" | Unified: **regeneration** is step-up-gated; **first-time generation** is not (no old set to invalidate) |

**Round 6 (2026-10-17, cold on the R1–R3/M1–M5 fixes): CLEAN.** The critic verified all required and
minor fixes correctly applied across the umbrella + `022a`–`022c` (fail-closed v1 step-up default with
the B8 carve-out; submit-button-only F19 wording on B3; dialog scope B5/B6/B7/B8/B9/B10; renumbered
grilling record; refreshed r1 status table; aligned cross-check tables; B5 rename; B7 generate vs
regenerate) and raised **zero new findings**.

**Round 7 (2026-10-17, cold end-to-end): NOT CLEAN — 6 new findings (F-A–F-F).** Applied:

| ID | Finding | Fix |
| --- | --- | --- |
| **F-A** | B5 passkey **add** in the umbrella's gated set (`:282`) but B5 page gated only **remove** (`022b` B5) | `022b` B5 purpose/slots/wireframe/V5 now gate **add + remove** (adding an authenticator credential is security-relevant) |
| **F-B** | B6 empty state `n/a` in the cross-check but declared reachable in `022b` B6 States + §5.2 | V2b B6 → ✓ |
| **F-C** | `N9` cited in `022a` (`:103`,`:128`) but never defined in §9.2 | Added the **N9** decision row (B2 synthesized fixed identity fields; identifiers read-only on B2, changed via B4) |
| **F-D** | B10 Delete v1 self-contradiction ("v1 does not purge" vs "delete flow not implemented in v1 UI") | Stated explicitly: v1 ships **Deactivate → `disabled`** and **Delete → `deleted`** (immediate tombstone, **no purge, no grace/restore window**); grace/purge deferred; no `restore_until` UI until `D017`/`M1.2` add it |
| **F-E** | B2 rendered the **Phone** identifier as an editable field with a `pending` annotation, bypassing B4/I5 | B2 Phone is now **read-only** with a "[ Change in Identifiers →]" link (like email); `pending` indicator lives on B4 (N9) |
| **F-F** | All four docs' status lines still said "not yet grilled / pending self-grill" despite the §8 record | Status lines refreshed to "grilled (r1–r6); round 7 reconciliations applied; pending user approval" |

**Round 8 (2026-10-17, cold on the r7 fixes): NOT CLEAN — 4 new findings (F-G–F-J).** Applied:

| ID | Finding | Fix |
| --- | --- | --- |
| **F-G** | `N9` (added in r7) lists `name`/`username` as synthesized B2 fields, but the drawn B2 wireframe labelled `name` a *schema attr* and omitted `username` | B2 wireframe now shows `name` as an editable synthesized field and a read-only `username` identifier (link B4); `N9` clarified (identifiers `email`/`username`/`phone` read-only, `name` editable) and matched to `010` §1 |
| **F-H** | F-D said v1 shows no grace/`restore_until` UI, but the B10 wireframe/ladder/alert still promised "restore within the grace window"/"restore until `<date>`" | B10 wireframe, alert line, ladder step-1 and the lifecycle-transition bullet now state v1 reality (deactivate re-enable later; delete irreversible tombstone); grace/purge marked deferred; umbrella §3/§7.2 aligned |
| **F-I** | §6.2 still said "whether named is a finding to raise in the grill" after F4/N11 decided the name | §6.2 now states `a-confirm-dialog` is named and recorded (§9.2 F4/N11) |
| **F-J** | The UX.3 v1 step-up set silently extended `021c` A13's "v1 actions" list without a recorded `021` amendment (N13) | §9.2 F7/N1 now records the extension as a `021c` A13 amendment; N13 updated |

**Round 9 (2026-10-17, cold on the r8 fixes): NOT CLEAN — 7 findings (F-1–F-7).** F-G and F-J verified
applied; F-H and F-I incomplete. All applied:

| ID | Finding | Fix |
| --- | --- | --- |
| **F-1** | F-I only fixed §6.2; **§2 constraint 4** still said "whether it needs a named component is a finding" | Constraint 4 now states the dialog is named `a-confirm-dialog` (recorded amendment); "finding" reserved for genuinely-new components |
| **F-2** | F-H missed the `022c` why-preamble ("with a visible restore-until date", "delete (grace period)") and the umbrella sub-design table ("grace period") | Preamble + table now state v1 (deactivate=`disabled`, delete=`deleted` tombstone; grace/purge deferred, G1; no restore-until in v1) |
| **F-3** | F-H's ladder conflated the Deactivate confirmation with the Delete typed-confirm (step-1 "Deactivate…" → step-3 "[ Delete ]") and never stated Delete's irreversibility | Drew **two distinct ladders** (Deactivate 2-step; Delete 3-step destructive with irreversibility + v1 no-purge copy) |
| **F-4** | B8 wireframe drew the current row's Action as "—", omitting the sign-out affordance the Slots/caption/§5.2 require | Current row Action → `[ Sign out ]` (+ caption "This-device row → sign-out confirmation") |
| **F-5** | B10 delete card copy "Permanently remove your account and data" over-promised a purge v1 does not perform | Copy → "Delete your account. This cannot be undone." |
| **F-6** | `AccountPageData.Form` was singular but B2 is specified as per-group forms/saves | `Form : []FormSpec` (per-group) |
| **F-7** | Status lines stale again (r1–r6 / "round 7") after r7/r8 | Refreshed to r1–r8 |

**Round 10 (2026-10-17, cold on the r9 fixes): NOT CLEAN — 4 cosmetic findings (F-8–F-11) + 1 historical note (F-12).** All applied except F-12:

| ID | Finding | Fix |
| --- | --- | --- |
| **F-8** | Status lines enumerated the terminal round as r8 while r9 had already landed (round-number chasing) | Status lines now name the grill span explicitly and point at §8.3 for residue |
| **F-9** | §5.1 said value-bearing inputs stay "enabled but `readonly`/`aria-disabled`" — `aria-disabled` contradicts "stay enabled" for AT | Dropped `aria-disabled`; `readonly` only (explicit note added) |
| **F-10** | B10 ladders were labelled "2 steps"/"3 steps" while each draws three stages, so the counts read as inconsistent | Relabelled by stages: Deactivate = consequences → step-up → confirm; Delete = consequences → step-up → type-to-confirm |
| **F-11** | §6.2 named only the destructive variant; the lighter confirm variant was unnamed, so V3's "components exist" check was ambiguous for B6/B8 | Lighter variant named `a-confirm-dialog` (default); destructive = `a-confirm-dialog--danger` |
| **F-12** | §8.1's inline per-answer prose is a point-in-time record and in places still quotes pre-fix state | **Not edited** — §8.1 is a historical snapshot; §8.3 is the authoritative post-fix record (recorded as an explicit convention, not a defect) |

**Grill frozen at r10 (user decision 2026-10-17).** The exit condition ("two consecutive clean rounds")
was **not** met by auto-looping: r6 was clean, but r7–r10 each surfaced new issues, and after r8 the
findings were uniformly cosmetic (round-number bookkeeping, AT wording, label counts, variant naming,
historical-record conventions) — the design itself was already stable. Per the user's decision the loop
was stopped and the set advanced to **user review** rather than chased to convergence. The residual
items above are closed or recorded; any further issue the user raises in review is handled as a normal
counter-question (§9).

---

## 9. Open questions

Asked one at a time; each with a recommended answer. Q1–Q8 are **drawn from the research's open questions** (`docs/research/2026-10-17-product-self-service-ux-patterns.md` §"Open questions for the UX.3 design doc" — not a numbered key finding). Q9 is flagged by this draft; Q10 folds F10. Decisions land in this table after the user review.

| # | Question | Recommended |
| --- | --- | --- |
| Q1 | **B10 deactivate vs delete semantics** — one destructive "delete", or a two-state lifecycle? | **Answered 2026-10-20: grace/restore flow in v1** — *deactivate (reversible → `disabled`)* and *delete → grace window (`restore_until`) → Restore / purge*. The shipped `M1.2` CHECK has no grace column and `D017` no grace key, so the **`M1.2` schema slice + `D017` grace key are recorded as prerequisites** for `M2.5` (see §9.1 Q1, §9.2 F13). *(The earlier recommended "v1 defers grace to G1" was overridden by the user.)* |
| Q2 | **B2 sensitive/optional attributes** — inline, disclosed, or hidden? And the required-but-admin-only state? | **Inline with a sensitivity note** for read/write attributes; a **`<details>` disclosure** only for long optional groups; **never hide a required attribute**. Required-but-admin-only → show **read-only with "set by your organisation"** and block submit with a clear message (`R` §2) |
| Q3 | **B7 backup-code count & regeneration UX** — how many, and what gates regeneration? | **16 codes** (user decision 2026-10-17 — GitHub-style, overrides the researched 10), single-show; regeneration requires **step-up** and offers other-session termination. Inherited from `021` A10 gate semantics |
| Q4 | **B5 passkey cap** — maximum count, and restricted-recovery state? | **Configurable** (user decision 2026-10-17): the maximum is a per-tenant `D017` config key, **default 10, fail-closed to the default when unset**; reaching the cap disables add with an explanation; a soft prompt to add a second key. **No** restricted-recovery state in v1 — warn instead (`R` §5) |
| Q5 | **B8 session device naming fidelity** — geolocation? user-visible rename? | **Approximate location (IP-derived) on by default** for the user's own sessions (user decision 2026-10-17; overrides F12); tenant policy can disable; device = parsed User-Agent label + last-active; **no user-visible rename for v1** (`R` §6) |
| Q6 | **B9 scope wording source, and is per-grant last-used in scope?** | A **plain-language scope catalogue owned by `authn`** (grouped); **last-used tracking is a build dependency** — confirm whether it ships in the first authn build or is deferred (flag to `M2.1`/`M2.2`) (`R` §7) |
| Q7 | **B4 delivery & copy** — flow, and who owns email delivery/templates? | **Verify-before-change with a pending state and two nonces**; **`authn` owns delivery** (substrate **built in S4b** — `034b` §3.7 C10; the old `M2.7` pointer was stale); anti-enumeration copy confirmed (`R` §4) |
| Q8 | **Confirmation-dialog component** — one reusable `alertdialog`, or ad-hoc per page? | **One reusable `alertdialog`** (role, focus-Cancel, focus-return, specific labels) shared by **B5/B6/B7/B8/B9/B10** (B4 uses step-up + pending only), built on `020b` primitives (`R` §8) |
| Q9 | **Account nav grouping** — keep the frozen 10-item list (`019` §5.3), or group it into the research-recommended 5 task groups (Overview / Profile / Sign-in & security / Activity / Danger zone)? | **Keep the frozen 10-item list** — `019` §5.3/`020c` §3.3 freeze nav, and `UX.3` may not silently change it. If grouping is wanted, it is an **`019` amendment** the user must approve, not a `UX.3` change. Flagged by this draft (research §9 recommends grouping) |
| Q10 | **Passkey rename (B5)** — support rename in v1? | **Support rename in v1** (explicit action), consistent with `R` §5 and to avoid ambiguity in the method list. (folds F10/N4) |

### 9.1 User decisions (user review, 2026-10-17)

Recorded verbatim as the user's answers (one at a time); the resulting change is noted where it
deviates from the draft. These supersede the corresponding "Recommended" cells above.

| # | User answer | Resulting change |
| --- | --- | --- |
| Q1 | **Grace/restore flow in v1** (2026-10-20, supersedes the 2026-10-17 "grace deferred" answer) | **CHANGED (deviation)** — `022c` B10 now renders the grace/restore flow: **Delete** enters a pending-deletion state with a `restore_until` date and a step-up-gated **Restore** action; the pending state replaces the two actions; the delete ladder's step-1 copy states the grace period + purge date. The **`M1.2` schema slice** (pending-deletion status + `restore_until` column) and the **`D017`/G1 grace-length key** (default 14 days, fail-closed) are recorded as **prerequisites** for `M2.5`'s B10 build (§9.2 F13). |
| Q2 | **Inline + sensitivity note; never hide required** | No change — matches draft. |
| Q3 | **16 codes, single-show, step-up** | **Deviation** — `022b` B7 count `10`→`16`; wireframe redrawn (16 codes); Q3 row updated. Generation UX otherwise unchanged. |
| Q4 | **Configurable cap (config key, default 10)** | **Deviation** — `022b` B5 add-cap made a `D017` key (default 10, fail-closed); wireframe gains a cap-guard line; new G1 item 4. |
| Q5 | **Geo on by default, user's own sessions, policy can disable** | **Deviation / override of F12** — `022b` B8 wireframe gains an approximate-location column (on by default) + source note; F12 rewritten; G1 item 3 updated. Location kept as classified PII. |
| Q6 | **authn-owned catalogue; last-used as build dep** | No change — matches draft. |
| Q7 | **Verify-before-change, authn owns delivery** | No change — matches draft. |
| Q8 | **One reusable `a-confirm-dialog`** | No change — matches draft (F4/N11). |
| Q9 | **Keep frozen 10-item list** | No change — matches draft (no `019` amendment). |
| Q10 | **Support rename in v1** | No change — matches draft (F10). |

### 9.2 Decisions from F1–F13 and N1–N14 (in-scope)

These are design-level decisions recorded here; changes to referenced docs (020b/021) are **amendments** listed below, not code.

| Ref | Decision |
| --- | --- |
| **F2–F3** | **AccountPageData alignment to 020c.** `Breadcrumb` is removed from the shared contract (account shell §3.3 has no breadcrumb; console does). `Shell.Data` already contains branding/nav per `020c`; `AccountPageData` no longer duplicates `Nav`/`Shell` as siblings. Record: this is an alignment decision (no change to `020c` itself; reconcile against `019` Q9 if grouping changes in future). |
| **F4, N11** | **`a-confirm-dialog` variant.** Add to `020b` (amendment): introduce a named `a-confirm-dialog` composition (built on `a-modal` primitives) with `role="alertdialog"`, initial focus on **Cancel**, focus trap+return, specific verb labels, destructive button never default focus. The destructive variant is `a-confirm-dialog--danger` / uses `a-modal` `confirm-destructive` under composition. This doc references `a-confirm-dialog` going forward. |
| **F5** | **Dialog scopes per page.** Each page that opens a confirmation specifies the scoped consequences in the dialog heading/body (not global). The reusable `a-confirm-dialog` contract is per-trigger (consequences explicit). |
| **F6, N10** | **Live region slot.** `AccountPageData.LiveRegion` is always-present (`role="status"`, `aria-live="polite"`, `aria-atomic="true"`) for HTMX swaps. Submit disables **only the submit button** (`hx-disabled-elt` scoped to the button; value-bearing inputs stay enabled/`readonly` so they serialize — F19) and announces progress via LiveRegion; the "enabled but aria-disabled on inputs" contradiction is rejected. |
| **F7, N1** | **Step-up policy (v1 default set + G1 dependency).** D017 does not yet contain self-service step-up policy keys. For UX.3 v1, the gated action set is the **hard-coded v1 default set** (B3,B4,B5 add/remove,B6 remove,B7 regenerate,B10 deactivate/delete, **B8 revoke-all-other-sessions, B9 revoke a grant**); single-other-session revoke (B8 per-row, NEW-3) and revoke-current-session are **not** gated. An **unset/unreadable** policy key resolves **fail-closed to this v1 default**, never to "no step-up" (F21). **Amendment to `021c` A13 (recorded per N13):** this self-service v1 set **extends** the A13 page's own "v1 actions" list (password change, recovery-email change, MFA disable); the two are one policy-driven set, with `021c` A13 providing the modal and this doc the self-service default. The **fresh-step-up carrier** (A13 step-up session state carrying `auth_time`/`acr`/`amr` and `prompt/max_age/acr_values` per `016` §7.6) is named and returned to the interrupted form. **Dependency to G1 (`00-global/017`):** register step-up policy keys for self-service actions (exact key names TBD, fail-closed). Do not fabricate keys in this doc. |
| **F8** | **Attribute rendering.** B2 uses `a-attribute-list` (with `a-field`/`a-fieldset`) for schema-driven attributes (editable/read-only/hidden), including redacted states (M3.4). |
| **F9** | **Consent/scopes.** B9 uses `a-consent-scopes` and ties scope wording to the authn plain-language scope catalogue (consistent with `021` Q8). |
| **F10** | **Passkey rename.** Q10 set to recommend support in v1. |
| **F11** | **B7 remaining-count vs display-once.** B7 codes are **single-show/display-once**. Do not present a persistent "remaining count" across views; show only status/state (generated, not yet viewed/saved acknowledgement) per `M2.4` tracking. |
| **F12** | **`a-session-row` location visibility (amended by Q5).** Default to **device + approximate location + last-active**. Location is IP-derived and shown **only to the authenticated user on their own session list**, **on by default** (user decision 2026-10-17); tenant policy can disable it. Location is classified PII (STRUCTURE rule 7). Update expectation for `020b` `a-session-row`. |
| **F13, N3** | **Account lifecycle mapping to M1.2 schema (superseded by Q1=B, 2026-10-20).** Current `M1.2` status CHECK is `('active','disabled','deleted')` (migration `000002`, `009` §3); no `pending_deletion`/`restore_until` columns and no `D017` grace key exist yet. Per the **2026-10-20 user decision (Q1=B)**, UX.3 v1 **renders the grace/restore flow** rather than deferring it: **self-deactivate** maps onto **`status='disabled'`**, and **delete** maps onto a **pending-deletion state with `restore_until`** (Restore within the window → back to `active`; purge at window end). **Prerequisites (must land before `M2.5` builds B10):** (1) `M1.2` schema slice — pending-deletion lifecycle state + `restore_until` column (+ any purge marker), idempotent migration; (2) `D017`/G1 **grace-length key** (default 14 days, fail-closed); (3) a purge job for elapsed windows. These are recorded dependencies; the wireframe never invents keys or columns. |
| **N2** | **Consumer-defined interfaces (design-level).** For B2/B4/B10, no internal package imports in wireframes. The design names consumer-defined interfaces at design level: `AttributeSchemaReader`, `IdentifierStore`, `SelfServiceLifecycle`. These are **consumer-defined contracts** (authn/consumer side) intended to be satisfied by a directory adapter behind the directory/contract seam (or a new consumer-defined contract in authn per STRUCTURE rule: contract interfaces, consumer-defined). Exact method signatures are **deferred to M2.5 implementation** (naming is implementation-ready, not code). |
| **N4** | **Identifier policy.** Identifiers rendered/managed according to `login_policy.enabled_identifier_types`; exactly-one-username enforced where applicable; `verified=false` maps to a visible **pending** state. Reference `000004` where relevant. |
| **N5** | **V2 states.** Loading + error always drawn; empty states drawn only where reachable (§5.2). Cross-checks reflect this. |
| **N6** | **V4 scope.** Page scope includes all relevant B-pages as specified per sub-design; cross-checks are corrected to not pre-tick aspirationally. |
| **N7** | **B10 restore entry point (now v1).** Restore path (reactivating from disabled/grace window) is described at UI level: if an account is disabled or has a pending deletion, the sign-in or account interstitial surfaces the restore path, and B10 renders the pending state with `restore_until` + a step-up-gated **Restore** action (v1 per Q1=B, 2026-10-20). |
| **N8** | **B3 session policy default.** On password change, the default side-effect is **sign out all other sessions except current** (explicitly stated in B3 success copy), with policy override possible via tenant config if present. |
| **N9** | **B2 synthesized fixed fields.** B2 renders the compiled `M1.3` schema attributes merged with **synthesized fixed fields** (`name`, `email`, `username`) that are **column/identifier-backed, outside the attribute schema** (`010` §1 scope boundary, decisions A4/B1/G3), not jsonb-bag attributes. Of these, **login identifiers** (`email`, `username`, `phone`) are **read-only on B2** with a "[ Change in Identifiers → ]" link, changed via **B4** under verify-before-change (I5); the non-identifier fixed field `name` is editable on B2; schema attributes are editable per their `M1.3` `editable` flag. |
| **N10** | **Submit guard.** Only the submit button is disabled during submit (`hx-disabled-elt` scoped to the button); value-bearing inputs stay enabled/`readonly` so they serialize (F19); guarded against double submit; live region announces progress. |
| **N11** | **`a-confirm-dialog` named variant.** See F4 above. |
| **N12** | **R citation fix.** References to `R` sections are maintained consistently (022a–022c reference appropriate subsections). |
| **N13** | **Amendments consolidated.** All `020b`/`021` amendments are recorded here in §9 (Decisions F4/N11 — `a-confirm-dialog`; F12 — `a-session-row` IP default; **F7/N1 — the self-service v1 step-up set extends `021c` A13's "v1 actions" list**). No silent edits to 020b/021 in this doc. |
| **N14** | **HTML companions.** HTML companions are built ad-hoc for the four docs (umbrella + `022a`–`022c`) per the AGENTS rule (Markdown remains source of truth); all four `.html` files are written and pass the structural check (`ERRORS: [] unclosed: []`). |

**What must go to G1 (`00-global/017`, `docs/designs/00-global/017-tenant-configuration-and-compliance.md`):**
1. **Step-up policy keys** for self-service actions (B3,B4,B5,B6,B7,B10,B8/B9 as applicable) — to replace v1 hard-coded set (F7/N1).
2. **Lifecycle/grace keys** (grace length, default 14 days; purge timing) and the associated **`M1.2` schema slice** (pending-deletion state + `restore_until` column) — **prerequisites for `M2.5`'s B10** because v1 renders the grace/restore flow (Q1=B, F13).
3. **Session location visibility policy** toggle for `a-session-row` location display, **default on** (Q5/F12); location is PII.
4. **Passkey maximum** per-tenant config key, **default 10**, fail-closed (Q4).

These are explicitly **dependencies** (not fabricated here), with fail-closed behavior.

---

## 10. Test plan (how the user reviews this design)

There is no code to test; the "done when" is user approval of each wireframe. The review checklist
below makes that approval evidence-based rather than a glance.

| # | Check | Applies to |
| --- | --- | --- |
| V1 | Every page B1–B10 has a **drawn boxed wireframe** (account shell + content, named slots) with a default state — matching the `021a`–`021c` fidelity | `022a`–`022c` |
| V2a | Every page draws the **loading** and **error** states | §5, all |
| V2b | Every page draws an **empty** state *where reachable* (§5.2); genuinely unreachable empties are marked `n/a` | §5.2, all |
| V3 | Every page references only `a-*` components that exist in `020b` §3 **or** the amendments recorded in §9.2 (notably `a-confirm-dialog`) | §4 C-rules, all |
| V4 | Every sensitive/capturing page (B2–B10) uses the error taxonomy of §5.3 | B2, B3, B4, B5, B6, B7, B8, B9, B10 |
| V5 | Every sensitive mutation shows the A13 step-up trigger + return (§6.1) | B3, B4, B5, B6, B7, B8, B9, B10 |
| V6 | B4 shows the verify-before-change pending state; old identifier stays valid (I5) | B4 |
| V7 | B10 uses the confirmation ladder; Cancel prominent; destructive button not default focus | B10, §6.2 |
| V8 | The nav list matches `019` §5.3 exactly; current item marked `aria-current` | all, I3 |
| V9 | The help slot is in the same position on all ten pages (C8) | all |
| V10 | No wireframe depends on custom CSS restyling a security control (constraint 5) | all |

---

## 11. Approval record

| Date | Who | Decision | Evidence |
| --- | --- | --- | --- |
| User review (Status → `APPROVED`) | **user** | **APPROVED** — all open questions answered 2026-10-20; deviations applied to md + HTML companions | chat, 2026-10-20 |

---

## 12. Consequences & rollback

- **Harder:** committing to state-before-controls (I2), a list-of-methods hub and a shared
  step-up/confirmation pattern up front means `M2.5` must render the hub and dialogs as first-class
  surfaces rather than bolting them on — more up-front work, deferred cost avoided later.
- **Watch:** the nav-grouping recommendation (`R` §9) conflicts with the frozen `019` list; the
  decision (Q9) is the user's, and adopting grouping would be an `019` amendment, not a `UX.3` edit.
- **Revert:** wireframes are documentation — nothing in the codebase breaks if a page is redrawn.
  The expensive-to-reverse commitments are the *architectural* ones (state-before-controls, the A13
  reuse contract, verify-before-change), which bind `M2.2`–`M2.5`.
- **Proof:** realised when `M2.5` (with `M2.2`/`M2.3`/`M2.4`) renders pages a user can walk
  end-to-end (edit profile, change password with step-up, verify a new email, manage passkeys/TOTP/
  backup codes, revoke sessions/apps, deactivate the account) on the token/component/shell contract,
  and the `UX.6` handoff spec renders the set without a missing screen.
