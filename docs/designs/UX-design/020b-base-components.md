# 020b — Base components

> **Status**: `APPROVED` (2026-10-16 — UX.1; approved by user 2026-10-16; Q1 resolved).
> **Part**: UX (`docs/designs/UX-design/`) · **Milestone task**: `UX.1` · **Depends**: `UX.0`
> (`019`) · **Done when** (contributes): component inventory in `docs/designs/UX-design/`.
> **Parent**: [`020-design-foundation.md`](020-design-foundation.md) (S1–S7).
> **Depends on**: [`020a-design-tokens.md`](020a-design-tokens.md) (components read only semantic
> tokens).
> **Feeds**: `UX.2`–`UX.5` wireframes (compose these), `020c` shells (compose these).
> **Companion**: `020b-base-components.html` (same dir) at review time.
> **Research**: `R` §2 (WCAG 2.2 AA component constraints), §3 (HTMX semantics).

---

### Why We're Building This

#### Problem statement
With tokens defined (`020a`) but no component contract, each wireframe/build task would invent its
own button, input, field-error, table, and modal markup — re-deciding states, ARIA, keyboard
behaviour, and target sizes every time, which is exactly how accessibility regressions and visual
drift enter a product. Asmita's forms are security-critical (login, password, MFA, consent), so
their field semantics (labels, autocomplete, paste-allowed, error announcement) must be fixed once.

#### Value
One inventory of named components, each with an explicit **state matrix** and **a11y contract**,
turns WCAG 2.2 AA into a reusable property and lets `UX.2`–`UX.5` wireframes and the three UI builds
compose rather than invent. It is the component half of `UX.1`'s *Done when*.

#### Criticality & priority
- **Blast radius if wrong:** every form/table/dialog in every surface; a bad auth-field contract
  fails 3.3.8 or leaks UX of credentials.
- **Priority:** **product**, part of `UX.1`, **now**; depends only on `020a`. Design-only,
  parallel-safe.
- **Task id + Depends → Done when:** `UX.1` · `UX.0` → component inventory in `docs/designs/`.

---

### 1. Scope
**In:** the component inventory (grouped), conventions (naming/states/markup), full **state matrices**
for interactive elements, the **a11y contract** per component, the keyboard/focus map, and the test
plan. **Out:** shells → `020c`; page-level composition → `UX.2`–`UX.5`; charting/rich data-viz (none
in v1).

---

### 2. Conventions

- **Naming (S7):** block `a-<name>`; element `a-<name>__<el>`; modifier `a-<name>--<mod>`. One root
  class per component.
- **States are attributes, not classes:** `:disabled`, `[aria-disabled]`, `[aria-expanded]`,
  `[data-state="open|closed"]`, `[data-loading]`, `[aria-invalid="true"]`. Styling keys off these so
  JS/HTMX only toggles semantics.
- **Tokens only (S3):** every rule resolves to a semantic token (`020a` §5) or component token;
  primitives are never referenced directly by component CSS.
- **HTMX contract (S1):** interactive partials are real `<form>`/`<a>` first, progressively
  enhanced with `hx-get/post`, `hx-target`, `hx-swap`; server returns an HTML fragment. Fragment
  detection via `HX-Request`. No `hx-on:`/`js:` attributes (S6 CSP).
- **Every control** that submits uses the existing idempotency key contract (`M1.5`) where it writes.

---

### 3. Component inventory

Legend: **States** = default/hover/active/focus/disabled (+loading/invalid/selected where relevant).

> **Amendments landed** (recorded by the wireframe docs, applied here in the `032b` S1b change,
> 2026-10-25): **A1** — `a-inline-error` gains a `429` variant ([`025` §8](025-audit-and-states.md));
> **A4** — `a-input` gains a `date` variant ([`025` §8](025-audit-and-states.md));
> **F4** — the named `a-confirm-dialog` composition with `role=alertdialog`
> ([`022` §9.2 F4](022-auth-self-service-wireframes.md)). The components are implemented by
> `libs/ui` (`032b`).
>
> **Amendments landed by `032c` (S2, 2026-10-29)** — recorded by [`032c` §1.5](../M2-authentication/032c-signin.md),
> applied here in the same change: **A5** — `a-form`, the form's layout wrapper (§3.2);
> **A6** — `a-identity`, the quiet "signed in as … [Not you?]" line (§3.3). Both are implemented
> by `libs/ui` (`032c` D33); verbatim CSS in `032c` §13.
>
> **Amendment A7 — landed by `033` (M2.5 session bootstrap, 2026-11-09)**, recorded by
> [`033` §5.11](../M2-authentication/033-session-bootstrap.md): (1) **`a-modal` gains an `Open`
> field** — the step-up dialog is rendered **already open** from the server (the native `open`
> attribute on `<dialog>`), because a PRG redirect must not depend on JS to appear (§4.5);
> (2) **`a-confirm-dialog` gains a `.Form` field** — the dialog's buttons submit a form, so the
> sign-out confirm posts `/logout` with its own origin-checked CSRF posture rather than the dialog
> driving a fetch; (3) **`ui.js` submit-opener calls `preventDefault()`** — a submit handler that
> only *enhances* (open a dialog, focus a control) must not swallow the submit when JS is absent:
> no-JS falls back to the plain form POST; (4) **`a-password` gains an `Autofocus` field** — the
> step-up modal's password row must be focused on open, and no-JS needs the real `autofocus`
> attribute rather than a script; (5) **`a-checkbox` gains `Value` and `Help` fields** — the `033`
> A2/A4 remember opt-ins post `value="1"` (a checkbox with no `value` cannot post one) and both
> carry fixed supporting copy, which renders as an `.a-hint` inside a new **`.a-check-wrap`**
> column wrapper (control over help, help indented under the label — `components.css`). All five
> are additive fields/behaviour, no component variant added.
>
> **Amendment A8 — landed by `032ec` (M2.5 account centre, 2026-11-18)**, recorded by
> [`032ec` §14 C19](../M2-authentication/032ec-account-centre.md): **`a-input` gains a
> `MaxLength` field** — when non-zero it emits the native `maxlength` attribute, mirroring a
> **server-side** bound so the browser blocks an over-long value before the round trip. The
> server stays the only authority (an over-long value still answers `422` if it arrives); the
> attribute is a client-side courtesy, not validation. First consumer: B5's passkey label
> (`webauthn.LabelMaxRunes = 64`), where an over-long name would otherwise cost a full POST
> round trip. Additive field, no component variant added.

#### 3.1 Actions & navigation

| Component | Variants | States | Key a11y |
| --- | --- | --- | --- |
| `a-button` | primary, secondary, ghost, danger; sizes sm/md; `[data-icon]` | default/hover/active/focus/disabled/loading | 2.5.8 ≥24×24 (min-height 2.25rem); `aria-busy` on loading; icon-only needs `aria-label` |
| `a-link` | inline, nav, subtle | default/hover/focus/visited | ≥4.5:1; focus ring; underline not the only cue (1.4.1) |
| `a-button-group` | — | — | roving tabindex only for segmented; container `role=group` |
| `a-skip-link` | — | focus-visible only | first focusable; targets `#main` (2.4.1) |
| `a-breadcrumb` | — | — | `nav[aria-label]`, `aria-current=page` |
| `a-tabs` | underline, pill | selected/hover/focus/disabled | roles `tablist/tab/tabpanel`, arrow-key roving, `aria-selected`, `aria-controls` |
| `a-pagination` | — | current/disabled | `nav[aria-label]`, `aria-current=page`, ≥24×24 targets |
| `a-menu` | dropdown, contextless | open/closed/item hover/focus | `role=menu/menuitem`, Esc closes + returns focus, typeahead, arrow keys |
| `a-dropdown-trigger` | — | — | `aria-haspopup=menu`, `aria-expanded` |
| `a-avatar` | size sm/md/lg; fallback initials | — | `img alt`; initials decorative `aria-hidden` |

#### 3.2 Forms

| Component | Variants | States | Key a11y |
| --- | --- | --- | --- |
| `a-field` (wrapper) | — | default/invalid/required/disabled | renders `<label for>`, hint (`aria-describedby`), error (`role=alert` on change, `aria-live`), required as text not colour (1.4.1/3.3.2) |
| `a-input` (amendment **A8**: `MaxLength` field) | text, email, password, number, search, tel, url, **date** (amendment **A4**) | default/hover/focus/disabled/readonly/invalid | `autocomplete` token required (1.3.5); readonly is active → ≥3:1 (1.4.11); `date` = `type="date"` + `min`/`max`, UTC day semantics, a11y label contract; `MaxLength` seeds `maxlength` from a server-side bound (B5's 64-rune passkey label), the server remaining the only authority |
| `a-password` (amendment **A7**: `Autofocus` field) | with reveal toggle + strength meter | as input + revealed | **paste + autofill allowed** (3.3.8); strength is advisory, not a block; `Autofocus` seeds `autofocus` on the server-opened step-up modal's password row (`033` D14) |
| `a-textarea` | — | as input | resize allowed; character count `aria-live` polite |
| `a-select` | native `<select>`, custom listbox | default/focus/open/disabled | native by default; custom = `role=listbox` + keyboard |
| `a-combobox` | searchable select | + filtered/empty | `role=combobox`, `aria-expanded`, `aria-activedescendant` |
| `a-checkbox` (amendment **A7**: `Value` + `Help` fields) | — | unchecked/checked/indeterminate/focus/disabled | real `input[type=checkbox]`; label click target; indeterminate via JS property; `Value` seeds `value` (the `033` A2/A4 remember opt-ins post `1`), `Help` renders an `.a-hint` under the control inside the new `.a-check-wrap` column wrapper |
| `a-radio-group` | — | — | `fieldset`+`legend`, arrow keys |
| `a-switch` | — | on/off/focus/disabled | `role=switch` `aria-checked`; 24×24 min |
| `a-fieldset` | — | — | `fieldset`/`legend` for groups |
| `a-form-summary` | — | hidden/shown | error summary at top, links to fields, `role=alert`, focus moved on submit error |
| `a-otp` | 6-digit | empty/filled/invalid | single input preferred (paste-friendly); if segmented, paste fills all (3.3.8) |
| `a-form` (amendment **A5**) | — | — | the form's layout wrapper (`display:flex; flex-direction:column; gap`); a field/button/summary stack spaces only its own children — `032c` D33, same shape as `.a-gallery__form` |
| `a-file-upload` | logo image | empty/selected/error/uploading | `accept="image/*"`, size/type errors textual |

#### 3.3 Display & data

| Component | Variants | States | Key a11y |
| --- | --- | --- | --- |
| `a-card` | plain, sectioned | — | `section`+heading landmark |
| `a-panel` | — | — | — |
| `a-table` | data, compact | sorted/selected/loading/empty | real `<table>`+`<caption>`+`<th scope>`; sortable header is a `<button>` with `aria-sort` |
| `a-table-toolbar` | — | — | filter/search controls; preserves focus across HTMX swap |
| `a-badge` | neutral, brand, success, warning, danger | — | colour not the only signal — text label always present (1.4.1) |
| `a-tag` | removable | — | remove button `aria-label="Remove <x>"` |
| `a-status-dot` | — | — | paired `sr-only` text |
| `a-empty-state` | — | — | heading + primary action |
| `a-skeleton` | text, block, row | — | `aria-busy` on container; `aria-hidden` on skeleton |
| `a-spinner` | sm/md | — | `role=status` + `sr-only` "Loading" |
| `a-progress` | bar | — | `role=progressbar` + `aria-valuenow` |
| `a-code` | inline, block, copy-chip | copied | copy button `aria-label`; reveals + announces "copied" |
| `a-secret` | reveal-once | hidden/revealed/copied | reveal is explicit; never auto-logged; copy clears after N s |
| `a-qr` | TOTP | — | `<img alt="QR code">` + manual key fallback (3.3.8) |
| `a-consent-scopes` | read-only list | — | definition list of scopes; each has plain-language text |
| `a-identity` (amendment **A6**) | — | — | the quiet "signed in as … [Not you?]" / "Signed in as … [Switch]" line (A2/A5, `021a`); secondary text + inline link, `flex-wrap` so it reflows at 320px (WCAG 1.4.10) — `032c` D33 |
| `a-session-row` | — | — | shows device/time/IP; revoke button labelled per session |
| `a-attribute-list` | profile | editable/readonly/redacted | redacted renders "[hidden]" not empty (M3.4) |

#### 3.4 Feedback & overlays

| Component | Variants | States | Key a11y |
| --- | --- | --- | --- |
| `a-alert` | inline banner info/success/warning/danger | — | `role=status` (polite) or `alert` (assertive) per severity; icon + text |
| `a-toast` | — | enter/exit/stacked | `role=status`; ≥5s or dismissible (2.2.1); pause on hover |
| `a-modal` (amendment **A7**: `Open` field) | dialog, confirm-destructive | open/closed | `role=dialog` `aria-modal`, focus trap, **Esc closes**, focus restored, labelled by heading; **`Open`** lets the server render it already open (`<dialog open>` — the step-up modal after a PRG redirect, `033` D14) |
| `a-confirm-dialog` (amendment **F4**, `.Form` field from amendment **A7**) | confirm, confirm-destructive | open/closed | named composition of `a-modal` + `a-button` (`022` §6.2); `role=alertdialog`, labelled by its heading, destructive button **never** the default focus (B5/B7/B9/B10 confirmation ladder); **`.Form`** names the form the dialog's buttons submit (`033` sign-out confirm → `POST /logout`) |
| `a-drawer` | right slide-over | open/closed | as modal; used for editors |
| `a-tooltip` | — | hidden/shown | `aria-describedby`; also on focus, not hover-only (1.4.13) |
| `a-inline-error` | 403/404/500/offline/**429** (amendment **A1**) | — | heading + recovery action (D family, `UX.5`); `429` = plain-language wait copy + optional retry, used by `025` D4 rate-limit/lockout |
| `a-help-slot` | — | — | one fixed slot in every shell, consistent order (**3.2.6 Consistent Help**) |

---

### 4. State matrices (interactive subset)

#### 4.1 `a-button`
| State | Trigger | Visual |
| --- | --- | --- |
| default | — | `--a-button-fill` bg, `--a-button-text` |
| hover | `:hover` | `--a-color-action-hover` |
| active | `:active` | `--a-color-action-active` |
| focus | `:focus-visible` | `--a-focus-ring` 2px + 2px offset (≥3:1) |
| disabled | `[disabled]` | 60% opacity, `cursor:not-allowed`, no pointer events |
| loading | `[aria-busy=true]` | inline spinner, label retained, pointer events off |

#### 4.2 `a-field` + `a-input`
| State | Trigger | Visual / semantics |
| --- | --- | --- |
| default | — | control border `--a-border-control` |
| hover | `:hover` | border `--a-border-strong` |
| focus | `:focus-visible` | ring + border `--a-color-action` |
| readonly | `[readonly]` | muted bg, **kept ≥3:1** — active |
| disabled | `[disabled]` | muted bg/text, exempt from 1.4.11 |
| invalid | `[aria-invalid=true]` | border `--a-state-danger`, error text + `role=alert`, icon |

#### 4.3 `a-table` row
| State | Trigger | Semantics |
| --- | --- | --- |
| default | — | — |
| hover | `:hover` | `--a-surface-hover` (pointer only) |
| selected | `[aria-selected=true]` | `--a-surface-selected` + checkbox checked |
| loading | container `[aria-busy]` | skeleton rows, live region announces count |
| empty | no rows | `a-empty-state` spanning table |

#### 4.4 `a-tabs`
| State | Trigger | Semantics |
| --- | --- | --- |
| selected | `[aria-selected=true]` | active underline; panel visible |
| focus | roving tabindex | arrow keys move; Home/End jump |
| disabled | `[aria-disabled]` | not focusable, skipped |

#### 4.5 `a-modal`
| State | Trigger | Behaviour |
| --- | --- | --- |
| opening | trigger | focus moves to first focusable / heading; `aria-modal`; scroll lock |
| open | — | focus trapped; background `inert` |
| closing | Esc / close / backdrop | focus returns to trigger; **always a keyboard escape (2.1.2)** |

**Amendment A7 — server-rendered open (amendment `Open` field):** a modal that must appear as the
*first* thing on a page after a PRG redirect (the `033` step-up dialog at
`GET <page>?stepup=<action>`) is rendered with `<dialog … open>` by the template, not opened by
script — so it exists without JS, and `ui.js` only adds the focus trap, `inert` background and Esc
handling. The same rule covers the `020b` §4 submit-opener: handlers call `preventDefault()` and
**enhance**; with JS absent the form posts normally.

#### 4.6 `a-menu` / `a-combobox`
Follow ARIA APG patterns: arrow navigation, typeahead, Esc closes, `aria-activedescendant` for
combobox, focus returns to trigger.

---

### 5. A11y contract (component → WCAG 2.2 criteria)

| Criterion | Components bound | Rule |
| --- | --- | --- |
| 1.4.1 use of colour | badges, alerts, status, errors, required marks | never colour-only; always text/icon |
| 1.4.3 contrast | all text | ≥4.5:1 (`020a` §5.1) |
| 1.4.11 non-text contrast | inputs, switches, checkboxes, focus ring, icons | ≥3:1; only truly-disabled exempt |
| 1.4.13 content on hover/focus | tooltip | dismissible, hoverable, persistent |
| 2.1.1/2.1.2 keyboard | all interactive | full keyboard; modals have an escape |
| 2.2.1/2.2.2 timing | toasts, session timeouts | adjustable/dismissible; >5s content pausable |
| 2.3.3 motion | transitions, spinner | honour `prefers-reduced-motion` |
| 2.4.7/2.4.11 focus | all | visible + not obscured |
| 2.5.7 dragging | reorder/slider (if any) | single-pointer alternative |
| 2.5.8 target size | buttons, icon buttons, menu items, checkboxes | ≥24×24 (2.25rem min height) |
| 3.2.6 consistent help | shells | one fixed help slot |
| 3.3.1/3.3.2/3.3.3 | forms | error text, labels, suggestion |
| 3.3.7 redundant entry | multi-step forms | don't re-ask; prefill known values |
| 3.3.8 accessible auth | password, OTP, autocomplete | allow paste + autofill; no cognitive test |
| 1.3.5 input purpose | login/registration | correct `autocomplete` tokens |

---

### 6. Focus & keyboard map
- **Focus order** = DOM order; shells provide one `<main id="main">`; skip-link first.
- **Roving tabindex** for tabs/menus/toolbars/listboxes; single tab stop per composite widget.
- **Focus on HTMX swap:** the swapped response may set `hx-focus`-equivalent via a `data-focus`
  attribute the base JS honours; focus is **not** lost on partial updates (2.4.3).
- **Escape** always closes the topmost overlay and restores focus to its trigger.

---

### 7. Standards adherence
ARIA Authoring Practices (patterns per widget), WCAG 2.2 AA, HTML5 semantics first (`button`,
`label`, `fieldset`, `table`), no ARIA where a native element suffices.

---

### 8. Attack vectors
See `020` §6. Component-relevant: (3) content injection — all dynamic text rendered via
`html/template` (escaped); `a-secret`/`a-code` never log values; copy-chip clears the clipboard
buffer client-side. Forms carry the `M1.5` idempotency contract and CSRF/`SameSite` cookie posture
(owned by `M2.5`/`M5.1`).

---

### 9. Test plan (enumerated)

| # | Test | Asserts |
| --- | --- | --- |
| C1 | every component renders in every state (golden HTML) | no undefined token (`var(--a-*)` all resolve) |
| C2 | keyboard-only walkthrough | all interactive reachable; overlays escapable; focus restored |
| C3 | target-size audit | every actionable target ≥24×24 CSS px |
| C4 | form a11y | label/description/error wiring; `autocomplete` present on auth fields |
| C5 | auth-fields paste/autofill | paste into password + OTP works (3.3.8) |
| C6 | reduced-motion | no transitions under `prefers-reduced-motion` |
| C7 | colour-independence | each status shows text/icon, not colour alone |
| C8 | contrast (component-level) | §5 pairs via `020a` T2/T3 |

Tools: an axe-core run against a rendered component gallery page (`libs/ui` test fixture) + manual
keyboard pass. **axe-core is a dev-only/CI dependency (Node runner), not a Go runtime dep** — it is
never added to `libs/ui/go.mod`. Automated a11y is a floor, not proof; the manual pass is required.

---

### 10. Open questions
| # | Question | Answer |
| --- | --- | --- |
| Q1 | **Component scope for v1** — is the §3 inventory right, or should any component be cut/deferred (e.g. `a-drawer`, `a-combobox`) to keep the first build small? (agent, 2026-10-16) | **Approved — adopt §3 as-is** (user, 2026-10-16); `a-drawer`/`a-combobox` are console-only, built with `M5.1`. |

### 11. Approval record
| Date | Who | Decision | Evidence |
| --- | --- | --- | --- |
| 2026-10-16 | user | **020b approved** — component scope (Q1, §3 inventory as-is) | C1–C8 contract; companion validated clean |

### 12. Consequences & rollback
- **Harder:** a wide component contract; adding a variant is cheap, renaming a block is breaking.
- **Revert:** components are additive; a page can use raw HTML with the base layer (loses contract).
- **Proof:** the component gallery renders all states under default + a branded tenant and passes
  C1–C8.
