# 024d — Tenant settings & branding wireframes (UX.4, page C14)

> **Status**: `APPROVED` (user approved 2026-10-20). Wireframe drawn (C14: settings + branding surfaces);
> self-grill round 1 recorded in the parent (`024` §8.1); independent `design-critic` round
> recorded 2026-10-19 in the parent (`024` §8.2, APPROVED WITH CHANGES, findings applied); user
> approval pending. **Not yet approved.**
> **Parent**: [`024-console-wireframes.md`](024-console-wireframes.md) — read §0–§7 first (shared
> contract, patterns P1–P4, state triad, confirmation ladder, render-time RBAC, §6.5 branding).
> **Pages**: C14 (two surfaces on the `019` route pair) · **Feeds**: `M5.1` (UI + custom-CSS
> sanitizer build), **`G1`/`017` (`tenant_config` + `Effective` — data)**, `020a` (token slots,
> custom-CSS guardrails), `UX.6`.
> **Research**: `R`; `019` §5.7 (branding/custom-CSS security — binding-status precondition
> recorded there: the sanitizer allowlist is a bounded research pass before `M5.1` treats §5.7 as a
> build spec).

Drawn **inside the console shell** (`020c` §3.4) — the only tenant surface where Layer-2 custom CSS
may apply; the **operator shell never emits it** (`020c` §3.5, parent §6.5). `020b` components by
name only; fictional example data on `.example` (parent constraints 4/9).

---

## 0. Why we're building this

### Problem statement

C14 is where a tenant admin edits the configuration `017`'s registry defines (capabilities, policies,
compliance profile — resolved through `Effective`, fail-closed) **and** where the SaaS branding
capability is authored: token-slot knobs plus, opt-in, **custom CSS on a shared origin** — the single
most dangerous input field in the console (parent attack 4: an overlay that hides an authorization
control). Neither surface has a wireframe. Without one, `M5.1` ships either a raw key/value dump of
`tenant_config` (unusable and error-prone) or a CSS box with no sanitizer feedback loop, and the
"never on login/MFA/consent/recovery/step-up pages or the operator console" rule has nowhere
visible to live.

### Value

Two deliberate surfaces — a **grouped settings form over the effective config** (with profile vs
tenant override shown, so an admin can see *why* a value is what it is) and a **guarded branding
editor** (token slots first, custom CSS behind an explicit enable toggle with accepted/rejected
sanitizer states and the scope note on screen) — turn `017`'s fail-closed model and `019` §5.7's
guardrails into reviewable UI instead of implicit server behaviour. The sanitizer states drawn here
are the contract the `M5.1` build must satisfy.

### Criticality & priority

*Product*, part of `UX.4`, **now** — feeds the `M5.1` proof gate (tenant settings + branding/
custom-CSS flows are named in `MILESTONES` M5.1) and closes the `019` §8 Q8 user directive
("UX is configurable — this is SaaS"). Blast radius if absent/wrong: a settings UI that writes
outside the registry bypasses fail-closed validation, and a branding UI without the drawn guardrails
is a **credential-harvesting / control-hiding vector** on the shared origin. **Task id + Depends →
Done when:** `UX.4` · `UX.0`, `UX.1` → *wireframes approved; feeds 5.1 + 5.5*. Design-only;
parallel-safe with `UX.2`/`UX.3`/`UX.5`.

---

## C14 — Settings (tenant config: capabilities / policies / compliance)

`GET/POST /t/{tenant}/admin/settings` · UI owner `M5.1` (data `G1`/`017`) · `019` §5.1 C14 ·
pattern **P3 (grouped forms)**

**Purpose.** Read **Effective** config, grouped by `017`'s key families (capabilities, policies,
compliance) — each row shows the **effective value and its source** (default / profile / tenant
override), because `017` resolves defaults ⊂ profile ⊂ tenant and an admin must know which layer
they are about to override. Editing a row writes a `tenant_config` override through the registry
(fail-closed validation; unknown keys cannot exist here by construction). Each group is its own
`<form>` (PRG/fragment + `M1.5` idempotency). **No free-text key input** — the registry is closed.

**Slots.** `Title` "Settings" · nav tabs-as-links to the sibling surface: **General · Capabilities ·
Policies · Compliance · ( Branding & appearance → `…/settings/branding` )** · per-group `a-panel`
sections of key/value rows (label, effective value, source chip `default|profile|tenant`, `Edit`) ·
inline edit form per row (`a-field` + `a-select`/`a-input` per the registry's value type) with
`Save override` + `Reset to inherited` · `Notice` + `Error` · `LiveRegion` · fixed help slot.

**Wireframe**

```
+---------------------------------------------------------------------+
| ◧ Northwind IAM   ·   northwind.example                   admin ▾    |
+-------------------+-------------------------------------------------+
| Dashboard         |  ▼ Settings                                      |
| Users             |  ─────────────────────────────────────────────── |
| Groups            |  General · Capabilities · Policies · Compliance   |
| Roles & perm.     |            · ( Branding & appearance → )          |
| Attribute schema  |  ─────────────────────────────────────────────── |
| Sessions          |  +-- Capabilities ----------------------------+ |
| Security          |  | self_registration   [on ▾]  source: profile  | |
|  Signing keys     |  |   ( Save override )  ( Reset to inherited )   | |
|  Id. providers    |  | passkeys            [on ▾]  source: tenant    | |
|  Clients          |  | scim_provisioning   [off ▾] source: default    | |
| Audit log         |  +--------------------------------------------+ |
| Provisioning      |  +-- Compliance --------------------------------+ |
| Compliance        |  | profile  [ eu-standard ▾ ]  source: tenant     | |
| Settings (here)   |  | retention_days  [ 730 ]     source: default    | |
|                   |  +--------------------------------------------+ |
|                   |   Need help?  Console documentation              |
+-------------------+-------------------------------------------------+
   (row edit opens inline a-field; registry value types drive select vs input; unknown key ⇒ n/a)
```

**States (V2).** loading = panels `a-skeleton`. empty = every group renders with its effective
values (defaults are never absent — an empty panel is a fault, alert + retry). error =
`a-form-summary` + field error: validation copy names the key and the allowed values ("retention_days
must be a whole number of days."); deny-closed registry failure is red and states that **nothing was
changed** (parent §5.3). A control the principal's RBAC does not cover is not rendered (parent §6.3).

---

## C14 — Branding & appearance (token slots + custom CSS)

`GET/POST /t/{tenant}/admin/settings/branding` · UI owner `M5.1` (data `G1`/`017` `ui.branding.*`) ·
`019` §5.1 C14 + §5.7 · pattern **P3** + **light confirm** on reset

**Purpose.** The SaaS branding authoring surface, **token slots first** (logo upload via
`a-file-upload`, product/tenant name, favicon, primary + accent colour, light/dark mode, optional
brand font) with a **live preview region** of the console shell chrome (branded), then the
**opt-in custom CSS** block: an explicit enable toggle (off by default), a `a-textarea` editor, and
the **sanitizer result states** — *accepted* (applied to preview) or *rejected with the reason*
("position: fixed is not allowed") — per `019` §5.7 (rejection is explicit, never silently applied).
The scope note is on screen, not in docs only: **"Custom CSS never applies to login, MFA,
consent, recovery or step-up pages, or the operator console."** (exact `019` §5.7 enumeration).
`Reset to defaults` sits in the danger zone as a
**light confirm** (reversible — parent §6.2).

**Slots.** `Title` "Branding & appearance" + link back to General · **Token slots** form (logo
upload with alt-text field, name, favicon, two colour inputs with hex, mode select, font select) ·
**Preview** (`a-panel` showing top-bar + nav chrome with the current/effective values) · **Custom
CSS** (`a-switch` "Enable custom CSS" default off → enables `a-textarea` + `Apply & preview`;
result `a-alert` success "Accepted — applied to the console and account shells." or danger "Rejected:
`display: none` on `.a-nav` is not allowed." with the offending rule quoted) · scope note (static
text) · **Danger zone**: `Reset branding to defaults` (light confirm) · `Notice` · `LiveRegion`.

**Wireframe**

```
+---------------------------------------------------------------------+
| ◧ Northwind IAM   ·   northwind.example                   admin ▾    |
+-------------------+-------------------------------------------------+
| Dashboard         |  Settings / Branding & appearance                |
| Users             |  ▼ Branding & appearance                         |
| Groups            |  ─────────────────────────────────────────────── |
| Roles & perm.     |  +-- Token slots ------------------------------+ |
| Attribute schema  |  | Logo [ ▲ upload ]  Favicon [ ▲ upload ]      | |
| Sessions          |  | Product name [ Northwind Workspace         ] | |
| Security          |  | Primary [#1F6F5C ] Accent [#E4B341 ]         | |
|  Signing keys     |  | Mode [ light ▾ ]   Font [ system ▾ ]         | |
|  Id. providers    |  +--------------------------------------------+ |
|  Clients          |  +-- Preview ------------------+                  |
| Audit log         |  | ▣ Northwind  nav │ content   │  (chrome only)  |
| Provisioning      |  +----------------------------+                  |
| Compliance        |  ── Custom CSS (opt-in) ──────────────────────── |
| Settings (here)   |  [ ] Enable custom CSS                            |
|                   |  ! Never applies to login, MFA, consent, recovery,|
|                   |    step-up pages, or the operator console.       |
|                   |  ── Danger zone ─────────────────────────────── |
|                   |  ( Reset branding to defaults )                   |
|                   |   Need help?  Console documentation               |
+-------------------+-------------------------------------------------+
   enabled → [ textarea: .a-shell__header { border-bottom: … } ] [ Apply & preview ]
             → ✓ Accepted …   or   ✗ Rejected: position:fixed is not allowed
```

**States (V2).** loading = preview `a-skeleton`; upload shows `a-file-upload` uploading state.
empty = no branding configured → the **default theme** renders in the preview (that *is* the empty
state, with "Using built-in defaults" copy). error = sanitizer rejection (danger, quoted rule +
reason — the CSS is not stored/applied), file-type/size errors as textual `a-file-upload` errors,
and `a-form-summary` + field errors for token fields. `Reset` failure restores and alerts; success
announces via `LiveRegion` and re-renders the preview with defaults.

---

## C14 cross-checks

| Check | Settings | Branding |
| --- | :-: | :-: |
| V1 wireframe drawn (boxed, named slots, default state) | ✓ | ✓ |
| V2a loading state drawn/annotated | ✓ | ✓ |
| V2b empty state drawn where reachable | ✓ | ✓ (defaults) |
| V2c error channel drawn (field + deny-closed / sanitizer) | ✓ | ✓ |
| V3 only `020b` §3 components (`a-switch`, `a-file-upload`, `a-textarea`, `a-alert`) | ✓ | ✓ |
| V4 reset uses **light** confirm (reversible) | n/a | ✓ |
| V5 PRG + `M1.5` idempotency + only submit disables | ✓ | ✓ |
| V7 render-time RBAC stated; registry closed (no free-text keys) | ✓ | ✓ |
| V8 no real tenant/PII — examples on `.example` | ✓ | ✓ |
| §5.7 guardrails on screen (scope note, sanitizer states, off by default) | n/a | ✓ |
| Operator shell never receives this surface / custom CSS | ✓ | ✓ |

---

## 13. Approval record

| Date | Who | Decision | Evidence |
| --- | --- | --- | --- |
| User review (Status → `APPROVED`) | **user** | **APPROVED** — all open questions answered 2026-10-20; deviations applied to md + HTML companions | chat, 2026-10-20 |

Grilling record lives in the parent: self-grill `024` §8.1, independent `design-critic` round
`024` §8.2 (2026-10-19, APPROVED WITH CHANGES — findings applied). Sub-design amendments are
recorded in `024` §8.3 (this doc: R4 settings-tab sub-routes).
