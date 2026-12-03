# Asmita UX — Design handoff spec (`UX.6`)

> **Kind:** index + gate over the approved UX design set. **This document is not an authority for
> anything it links to.** Every fact below belongs to an owner doc (§1.2); where this doc and an
> owner disagree, **the owner wins** and this doc is corrected.
>
> **Owner:** `docs/designs/UX-design/spec.md` (deliverable of task `UX.6`).
> **Unblocks:** `M2.5` (registration / login / account flows), `M5.1` (admin console),
> `M5.5` (operator console) — all three list `UX.6` in *Depends*.
> **Built against (approval dates — Q3):** `019` 2026-10-16 · `020`/`020a`/`020b`/`020c` 2026-10-16 ·
> `020d` 2026-10-26 (amends `020a` §4–§5 and `020c` §3.1/§6 — palette + glass) ·
> `021*` 2026-10-17 · `022*` 2026-10-20 · `024*` 2026-10-20 · `025*` 2026-10-20. A later amendment of
> an indexed doc is a signal to **re-check this map**, not to trust it.
> **Design:** `028-handoff-spec.md` (`APPROVED` 2026-10-21) · **Research:**
> `docs/research/2026-10-21-technical-design-handoff-spec.md`.

**How to read this document.** §2 gives the order to read the design set. §3 maps every page and
state to the doc § that specifies it and the task that builds it. §4 is the short list of rules that
bind *every* page (cited, not restated). **§5 and §6 are normative** — they are the acceptance test a
build task must satisfy. §7 lists the prerequisites the builds inherit. Everything else is
informative.

---

## 1. Purpose & precedence (informative)

1. This document **indexes and gates** the UX design set. It adds exactly two things that had no
   home: the **reading order + ownership map** (§2/§3), and the **acceptance checklists** (§5/§6).
2. **The owner doc is authoritative for its concern** (§1.2). Nothing here defines a token, a
   component, a shell, a route, a wireframe, a state, an audit row, or a guardrail — each is a link.
3. **Precedence.** Where this document and an owner doc disagree, **the owner doc wins**; this
   document is corrected in the same change. The normative checklists (§5/§6) bind the *build tasks*;
   they do not override an owner doc — an acceptance item that conflicts with an owner is a defect
   in this document.
4. **Supersede, don't edit.** If the UX track re-opens materially, this document is superseded by a
   replacement note recorded in §8, not silently edited (§8).
5. **Normativity.** Only §5 and §6 are normative. RFC-2119 keywords (MUST / MUST NOT / SHOULD) appear
   **only** in those two sections.

### 1.2 Owner docs (one authority per concern)

| Concern | Owner |
| --- | --- |
| Page inventory, ids, routes, UI owners, page conventions, branding/custom-CSS scope | `019` §5.1–§5.7 |
| Design tokens, palette, per-tenant branding seam, custom-CSS control spec | `020a` |
| Base components (`a-*`) + per-component a11y matrix | `020b` |
| Layout shells, composition contract, focus order, asset/base-head contract | `020c` |
| Apple-standard palette (ramp/radii/semantics) + the Liquid Glass material tokens and sticky header | `020d` (amends `020a` §4–§5, `020c` §3.1/§6) |
| Render stack (server-rendered `html/template` + htmx + strict CSP) | ADR `003` |
| Foundation split + shared decisions S1–S7 | `020` |
| Auth pages A1–A16 | `021` (umbrella) + `021a`/`021b`/`021c` |
| Self-service pages B1–B10 | `022` (umbrella) + `022a`/`022b`/`022c` |
| Console pages C1–C16 + operator pages E1–E6 | `024` (umbrella) + `024a`–`024g` |
| Audit row contract, Family D matrix, audit viewer C13 | `025` + `025a` + `025b` |
| Tenant config registry (`ui.branding.*`, grace key, …) | `00-global/017` / `G1` |

---

## 2. Reading order (informative)

Read in this order; each hop has one reason.

1. **Foundation** — [`020-design-foundation.md`](020-design-foundation.md) (shared decisions S1–S7),
   then [`020a-design-tokens.md`](020a-design-tokens.md) §4–§9 (tokens + branding seam),
   [`020b-base-components.md`](020b-base-components.md) §3 (the `a-*` inventory),
   [`020c-layout-shells.md`](020c-layout-shells.md) §2–§6 (one shell per family),
   [`020d-apple-theme-and-material.md`](020d-apple-theme-and-material.md) §4–§5 (the palette and
   material actually shipped — read it when a colour, radius or glass value surprises you),
   [ADR `003`](../../decisions/003-server-rendered-ui-stack.md). *Why:* everything else is composed from these.
2. **Inventory & IA** — [`019-page-inventory-and-ia.md`](019-page-inventory-and-ia.md) §5.1–§5.7.
   *Why:* it fixes which page exists, its route, its owner, and the rules that bind every page (§4).
3. **The family umbrella for what you are building** — [`021`](021-auth-flow-wireframes.md) §4–§5
   (auth: render contract + state triad) · [`022`](022-auth-self-service-wireframes.md) §4–§6
   (account: render contract, state triad, cross-cutting behaviours) ·
   [`024`](024-console-wireframes.md) §4–§6 (console: `ConsolePageData`, four page patterns,
   RBAC/confirmation/secrets posture) · [`025`](025-audit-and-states.md) §3–§5 (audit row contract,
   Family D matrix). *Why:* the umbrella fixes the shared contract so each page doc only draws.
4. **The page's sub-design** — the row for your page in §3 below. *Why:* the layout, slots, states
   and copy principles for the exact page.

---

## 3. Ownership & traceability map (informative)

Every page in [`019` §5.1](019-page-inventory-and-ia.md) appears exactly once. `UI task` = who builds
the page (data/contract ownership may be an earlier task — see §5.1's UI-vs-data note).

### Family A — Auth flow (umbrella [`021`](021-auth-flow-wireframes.md))

| # | Page | Wireframe | UI task |
| --- | --- | --- | --- |
| A1 | Sign-in (identifier) | [`021a`](021a-signin-consent.md) §A1 | `M2.5` |
| A2 | Password step | [`021a`](021a-signin-consent.md) §A2 | `M2.5` |
| A3 | Passkey sign-in | [`021a`](021a-signin-consent.md) §A3 | `M2.3` |
| A4 | MFA challenge (TOTP / backup code) | [`021a`](021a-signin-consent.md) §A4 | `M2.4` |
| A5 | Consent / authorize screen | [`021a`](021a-signin-consent.md) §A5 | `M2.5` |
| A6 | Registration start | [`021b`](021b-registration-enrolment.md) §A6 | `M2.5` |
| A7 | Attribute collection | [`021b`](021b-registration-enrolment.md) §A7 | `M2.5` + `M1.3` |
| A8 | Passkey enrolment | [`021b`](021b-registration-enrolment.md) §A8 | `M2.3` |
| A9 | TOTP enrolment | [`021b`](021b-registration-enrolment.md) §A9 | `M2.4` |
| A10 | Backup codes (generate/ack) | [`021b`](021b-registration-enrolment.md) §A10 | `M2.4` |
| A11 | Recovery request | [`021c`](021c-recovery-lifecycle.md) §A11 | `M2.5` |
| A12 | Recovery verify + reset | [`021c`](021c-recovery-lifecycle.md) §A12 | `M2.5` |
| A13 | Step-up / re-auth | [`021c`](021c-recovery-lifecycle.md) §A13 | `M2.5` |
| A14 | Logout / end-session | [`021c`](021c-recovery-lifecycle.md) §A14 | `M2.2`/`M2.5` |
| A15 | Auth error | [`021c`](021c-recovery-lifecycle.md) §A15 | `M2.5` |
| A16 | Session-expired / continue | [`021c`](021c-recovery-lifecycle.md) §A16 | `M2.5` |

### Family B — Self-service account center (umbrella [`022`](022-auth-self-service-wireframes.md))

| # | Page | Wireframe | UI task |
| --- | --- | --- | --- |
| B1 | Account overview / security hub | [`022a`](022a-overview-profile.md) §B1 | `M2.5` |
| B2 | Profile (attributes per schema) | [`022a`](022a-overview-profile.md) §B2 | `M2.5` + `M1.3`/`M3.4` |
| B3 | Password change | [`022a`](022a-overview-profile.md) §B3 | `M2.5` + `M1.4` |
| B4 | Identifiers (email / phone / username) | [`022a`](022a-overview-profile.md) §B4 | `M2.5` |
| B5 | Passkeys (list/add/remove) | [`022b`](022b-factors-sessions.md) §B5 | `M2.3` |
| B6 | Authenticator app (TOTP setup/replace) | [`022b`](022b-factors-sessions.md) §B6 | `M2.4` |
| B7 | Backup codes (view/regenerate) | [`022b`](022b-factors-sessions.md) §B7 | `M2.4` |
| B8 | Sessions (list / revoke / revoke-all) | [`022b`](022b-factors-sessions.md) §B8 | `M2.2` |
| B9 | Connected / authorized apps (OIDC grants) | [`022b`](022b-factors-sessions.md) §B9 | `M2.1`/`M2.2` |
| B10 | Danger zone (deactivate / delete account) | [`022c`](022c-danger-zone.md) §B10 | `M1.2` + `M2.5` |

### Family C — Tenant admin console (umbrella [`024`](024-console-wireframes.md))

| # | Page | Wireframe | UI task (data owner) |
| --- | --- | --- | --- |
| C1 | Dashboard (counts + recent audit) | [`024a`](024a-users-groups-memberships.md) §C1 | `M5.1` |
| C2 | Users list | [`024a`](024a-users-groups-memberships.md) §C2 | `M5.1` |
| C3 | User detail / edit | [`024a`](024a-users-groups-memberships.md) §C3 | `M5.1` |
| C4 | Create user | [`024a`](024a-users-groups-memberships.md) §C4 | `M5.1` |
| C5 | Groups list | [`024a`](024a-users-groups-memberships.md) §C5 | `M5.1` |
| C6 | Group detail / members | [`024a`](024a-users-groups-memberships.md) §C6 | `M5.1` |
| C7 | Roles & permissions (catalog + assignment) | [`024b`](024b-roles-permissions.md) §C7 | `M5.1` (data `M3.1`) |
| C8 | Attribute schema (versions / publish) | [`024c`](024c-attribute-schema-config.md) §C8 | `M5.1` (data `M1.3`) |
| C9 | Sessions (tenant-wide / revoke) | [`024e`](024e-security-sessions-console.md) §C9 | `M5.1` (data `M2.2`) |
| C10 | Security — signing keys / token policy | [`024e`](024e-security-sessions-console.md) §C10 | `M5.1` (data `M2.8`/`G1`) |
| C11 | Security — identity providers | [`024e`](024e-security-sessions-console.md) §C11 | `M5.1` (data `M2.6`) |
| C12 | Security — clients (OIDC apps) | [`024e`](024e-security-sessions-console.md) §C12 | `M5.1` (data `M2.1`) |
| C13 | Audit log viewer | [`025a`](025a-audit-viewer.md) §C13 | `M5.1` (data `M1.7`) |
| C14 | Settings — config + branding / custom CSS | [`024d`](024d-tenant-settings-branding.md) §C14 | `M5.1` (data `G1`/`017`) |
| C15 | Provisioning — SCIM import / sync / diff | [`024f`](024f-provisioning-compliance.md) §C15 | `M5.1` (data `M4`) |
| C16 | Compliance — evidence export / audit pack | [`024f`](024f-provisioning-compliance.md) §C16 | `M5.1` (data `M6.1`) |

### Family E — Operator / platform console (own origin `ops.{host}/platform/*`)

| # | Page | Wireframe | UI task (data owner) |
| --- | --- | --- | --- |
| E1 | Operator sign-in | [`024g`](024g-operator-console.md) §E1 | `M5.5` |
| E2 | Tenants list | [`024g`](024g-operator-console.md) §E2 | `M5.5` |
| E3 | Tenant detail / status | [`024g`](024g-operator-console.md) §E3 | `M5.5` |
| E4 | Create / onboard tenant | [`024g`](024g-operator-console.md) §E4 | `M5.5` (data `M5.4`) |
| E5 | Platform health | [`024g`](024g-operator-console.md) §E5 | `M5.5` |
| E6 | Platform audit (cross-tenant) | [`024g`](024g-operator-console.md) §E6 | `M5.5` |

### Family D — Error / edge states (triggers, not pages)

D1–D8 have **no page and no route** — they are triggers rendered by whichever surface hosts them
([`019` §5.1](019-page-inventory-and-ia.md) Family D; matrix in
[`025` §5](025-audit-and-states.md), drawings in [`025b`](025b-error-empty-loading-states.md)).

| # | Trigger | Wireframe | Observable assertion |
| --- | --- | --- | --- |
| D1 | 401 unauthenticated → redirect | [`025b`](025b-error-empty-loading-states.md) §4 | `yes`/`admin` request redirects `302` to `/t/{tenant}/login?next=…` |
| D2 | 403 forbidden | [`025b`](025b-error-empty-loading-states.md) §W1 | forbidden render, no data, PDP deny/down ⇒ this |
| D3 | 404 not found | [`025b`](025b-error-empty-loading-states.md) §W2 | unknown route → not-found render |
| D4 | 429 rate-limited / lockout | [`025b`](025b-error-empty-loading-states.md) §W3 | auth+API: rate-limit render (`a-inline-error` `429`) |
| D5 | 500 server error | [`025b`](025b-error-empty-loading-states.md) §W4 | host shell if tenant resolved, bare otherwise |
| D6 | Unknown / suspended tenant | [`025b`](025b-error-empty-loading-states.md) §W5, §W5b | `/t/{unknown}/…` → bare-chrome render; no existence disclosure |
| D7 | Empty states (no users/groups/sessions/audit) | [`025b`](025b-error-empty-loading-states.md) §W6, §W7 | list renders `a-empty-state` (no-data vs no-results) |
| D8 | Loading / pending (HTMX swap) | [`025b`](025b-error-empty-loading-states.md) §W8, §W9 | async region renders `a-loading` / region-error |

---

## 4. Cross-cutting constraints (informative — cited once, never restated)

These rules bind **every** page, so they have no single per-page home. Each is a **citation**; the
owner text is authoritative.

| Rule | Owner | One-line summary |
| --- | --- | --- |
| Deny-closed tenant rule | [`019` §5.2](019-page-inventory-and-ia.md) | `{tenant}` path segment is a routing hint, **never** an authority; verified against the session/token tenant (mismatch → no data; unknown → D6). |
| Render-time RBAC | [`019` §5.6](019-page-inventory-and-ia.md), `M3.3` | A control the principal cannot use is **not rendered**; the server re-checks on submit; PDP down/timeout ⇒ deny (D2). |
| Step-up moments | [`019` §5.6](019-page-inventory-and-ia.md), [`021` §A13](021c-recovery-lifecycle.md), [`022` §6.1](022-auth-self-service-wireframes.md) | Re-auth (A13) before sensitive actions (password, email/phone change, passkey add/remove, MFA disable, account delete). Reuse A13 — never redraw. |
| Custom-CSS boundary | [`019` §5.7](019-page-inventory-and-ia.md), [`020a` §9](020a-design-tokens.md) | Custom CSS is **never** on auth pages (A1–A16), **never** on the operator shell; scoped + sanitized; shared strict CSP. Sanitizer allowlist is `M5.1`'s build. |
| Per-tenant branding | [`019` §5.7](019-page-inventory-and-ia.md), [`020a` §8.1](020a-design-tokens.md) | Layer-1 token slots (logo, name, favicon, colors, mode, font) resolved via `Effective`; `ui.branding.*` keys fail-closed. |
| Identity/PII rule | `STRUCTURE.md` §2 rule 7 | No tenant/PII data in any artifact; secrets never rendered; no PII in URLs/logs beyond the tenant slug. |
| Audit in-tx | [`019` §5.6](019-page-inventory-and-ia.md), `M1.7` | Every mutation is audited append-only in the same tx; wireframes assume the row, C13/C16/E6 read it back. |
| Server render stack | ADR `003`, [`020`](020-design-foundation.md) S1/S6 | Server-rendered `html/template` + htmx; real `<form>`/`<a>`; no inline `style=`; no `hx-on:`/`js:`; HTMX swaps announce via a live region (WCAG 4.1.3). |

---

## 5. Acceptance checklist — build (NORMATIVE)

**Scope.** These items MUST be demonstrated for the named build task. Every item is
`item → owning doc § → test / verify command`.

**Row granularity.** One row per **flow** (`M2.5`), per **sub-design** (`M5.1`), per **operator
page** (`M5.5`).

**Two normative rules that override convenience:**

1. **Server-side validation is the only authority** for attribute collection (`M2.5`) — the render
   contract is consumed by our UI, but a rejection MUST come from the server and be safe
   (non-enumerating).
2. **`M5.1` owns the UI; earlier tasks own the data/contracts.** C7 (`M3.1`), C8 (`M1.3`), C9/C10/C11
   (`M2.2`/`M2.8`/`M2.6`), C12 (`M2.1`), C14 (`G1`/`017`), C15 (`M4`), C16 (`M6.1`). The checklist
   MUST NOT be read as "`M5.1` builds the roles catalog".

### 5.1 `M2.5` — registration / login / account flows

*Done when:* flows collect profile attributes per schema; validation rejections are server-side and safe.

| # | Acceptance item (MUST) | Owning doc § | Test / verify |
| --- | --- | --- | --- |
| A-signin | Sign-in identifier → credential renders per A1/A2 (policy-driven credential step) | [`021a`](021a-signin-consent.md) §A1–§A2 · [`021` §4–§5](021-auth-flow-wireframes.md) | render test + `a-form-summary`/field errors; state triad drawn |
| A-mfa | MFA challenge (TOTP / backup code) renders per A4; policy enforced by tenant config | [`021a`](021a-signin-consent.md) §A4 | `M2.4` policy test; A4 states |
| A-consent | Consent renders as our custom branded page per A5; `prompt=consent`/`none` handled | [`021a`](021a-signin-consent.md) §A5 · [`016` §7.6a](../M2-authentication/016-oidc-op-core.md) | consent round-trip test |
| A-register | Registration start + enrolment (A6, A8–A10) render; passkey/TOTP/backup codes work | [`021b`](021b-registration-enrolment.md) §A6, §A8–§A10 | enrol→login round-trip |
| **A-attr** | **Attribute collection (A7) collects per `M1.3` schema; server-side validation is the only authority; rejection is safe (no enumeration)** | [`021b`](021b-registration-enrolment.md) §A7 · `M1.3` | server rejects invalid per schema; no client-only path; error copy non-enumerating |
| A-recovery | Recovery request + verify/reset (A11–A12) render and complete | [`021c`](021c-recovery-lifecycle.md) §A11–§A12 | recovery round-trip; uniform advance + duration floor ([`021` §6.4](021-auth-flow-wireframes.md)) |
| A-stepup | Step-up (A13) reuses the one A13 contract; wired to the step-up set | [`021c`](021c-recovery-lifecycle.md) §A13 · [`022` §6.1](022-auth-self-service-wireframes.md) | each sensitive action triggers A13 |
| A-logout | Logout (A14) ends the session; denylist-first | [`021c`](021c-recovery-lifecycle.md) §A14 · `M2.2` | logout test |
| A-err | Auth error + session-expired (A15–A16) preserve destination (`next`) | [`021c`](021c-recovery-lifecycle.md) §A15–§A16 | `next` preserved; D1 redirect |
| B-overview | Account hub (B1) renders state summary; status before controls | [`022a`](022a-overview-profile.md) §B1 | render test |
| B-profile | Profile (B2) view/edit per schema; sensitive attrs per `M3.4` policy | [`022a`](022a-overview-profile.md) §B2 | schema-driven render + redaction test |
| B-cred | Password change (B3) + identifiers (B4) with verify-before-change | [`022a`](022a-overview-profile.md) §B3–§B4 · [`022` §6.3](022-auth-self-service-wireframes.md) | change round-trip |
| B-factors | Passkeys/authenticator/backup codes (B5–B7) list/add/remove per `022b` | [`022b`](022b-factors-sessions.md) §B5–§B7 | factor management round-trip |
| B-sessions | Sessions (B8) list/revoke/revoke-all; connected apps (B9) show grants | [`022b`](022b-factors-sessions.md) §B8–§B9 | revoke test; grant list — **demonstrated** (`032ed` I1–I6 + I16, S4d 2026-11-19) |
| B-danger | Danger zone (B10) uses the confirmation ladder + grace/restore | [`022c`](022c-danger-zone.md) §B10 | delete/deactivate flow; §7 pending-deletion prerequisite — **unmet**: v1 ships Deactivate only (`032ed` I7–I9, `032e` §8 Q4 = D); Delete/`restore_until`/grace stay blocked on §7 |

### 5.2 `M5.1` — admin console

*Done when:* admin completes the flows in the UI; audit viewer shows every mutation; SCIM +
compliance consoles render.

| # | Acceptance item (MUST) | Owning doc § | Test / verify |
| --- | --- | --- | --- |
| C-users | Dashboard, users, groups, memberships (C1–C6) render; list pattern + state triad | [`024a`](024a-users-groups-memberships.md) §C1–§C6 · [`024` §4–§6](024-console-wireframes.md) | render tests; empty/loading/error |
| C-roles | Roles & permissions (C7) render the catalog + assignment (catalog data from `M3.1`) | [`024b`](024b-roles-permissions.md) §C7 | render test; assignment round-trip |
| C-schema | Attribute schema (C8) versions / editor / publish (schema from `M1.3`) | [`024c`](024c-attribute-schema-config.md) §C8 | publish round-trip |
| C-settings | Settings + branding + custom-CSS authoring (C14) — sanitizer per §5.7/`020a` §9 | [`024d`](024d-tenant-settings-branding.md) §C14 · [`019` §5.7](019-page-inventory-and-ia.md) · [`020a` §9](020a-design-tokens.md) | branding applied; custom CSS rejected when unsanitizable; **never on auth pages** |
| C-security | Sessions / keys / idp / clients (C9–C12) render (data from `M2.2`/`M2.8`/`M2.6`/`M2.1`) | [`024e`](024e-security-sessions-console.md) §C9–§C12 | render tests; secrets reveal-once |
| **C-rbac** | **Render-time RBAC on every console page: an unusable control is not rendered; server re-checks; PDP down ⇒ D2** | [`024` §6.3](024-console-wireframes.md) · [`019` §5.6](019-page-inventory-and-ia.md) · `M3.3` | unauthorized control absent from DOM; submit still rejected; PDP-down test |
| C-provision | SCIM provisioning console (C15) renders import/sync/diff (data from `M4`) | [`024f`](024f-provisioning-compliance.md) §C15 | render test; dry-run diff |
| C-compliance | Compliance console (C16) renders evidence export (data from `M6.1`) | [`024f`](024f-provisioning-compliance.md) §C16 | render test; export path |
| **C-audit** | **C13 audit viewer renders; shows every mutation; reads via the audit read seam** | [`025a`](025a-audit-viewer.md) §C13 · [`025` §3 S1/S2](025-audit-and-states.md) | a mutation appears in C13; pagination/filter; §7 read-seam prerequisite |

### 5.3 `M5.5` — operator console

*Done when:* operator completes tenant list/detail + onboarding; platform health + audit render;
never reachable from a tenant session.

| # | Acceptance item (MUST) | Owning doc § | Test / verify |
| --- | --- | --- | --- |
| E-login | Operator sign-in (E1) uses a separate, stronger operator identity | [`024g`](024g-operator-console.md) §E1 · [`019` §5.1](019-page-inventory-and-ia.md) | operator login test |
| E-tenants | Tenants list + detail (E2–E3) render across tenants | [`024g`](024g-operator-console.md) §E2–§E3 | render tests |
| E-onboard | Create / onboard tenant (E4) completes (data from `M5.4`) | [`024g`](024g-operator-console.md) §E4 | onboard → usable tenant |
| E-health | Platform health (E5) + platform audit (E6) render | [`024g`](024g-operator-console.md) §E5–§E6 | render tests |
| **E-isolation** | **The operator shell is on its own origin and is NEVER reachable from a tenant session; custom CSS does not apply** | [`019` §5.1/§5.7](019-page-inventory-and-ia.md) · [`020c` §3.5](020c-layout-shells.md) | tenant session cannot reach `ops.{host}`; no tenant branding emitted |

---

## 6. Acceptance checklist — WCAG 2.2 AA (NORMATIVE)

**Scope.** Conformance applies per **complete process** (WCAG "Conformance Requirements"), not per
page — e.g. registration (A6→A7→A8) is **one** complete process. Review MUST be done at that grain.

| # | Acceptance item (MUST) | Owning doc § | Test / verify |
| --- | --- | --- | --- |
| **A11Y-all** | **All WCAG 2.2 level A + AA success criteria are met for every complete process** across Families A–E — this blanket row is **audited mechanically**, not asserted: run the axe-core check wired by `020b` §9 | [`020b` §9](020b-base-components.md) · [`020b` §5](020b-base-components.md) | axe-core in CI (dev + build); zero A/AA violations on built pages |
| A11Y-2.4.11 | **2.4.11 Focus Not Obscured (Minimum)** — focused element is not entirely hidden by sticky headers/drawers | [`020c` §6](020c-layout-shells.md) · [`020b` §6](020b-base-components.md) | keyboard walk: focus visible under header; drawer/dialog focus not obscured |
| A11Y-2.5.7 | **2.5.7 Dragging Movements** — no interaction requires dragging (or a single-pointer alternative exists) | [`020b` §3/§4](020b-base-components.md) | no drag-only control; alternative present where a slider/reorder exists |
| A11Y-2.5.8 | **2.5.8 Target Size (Minimum)** — pointer targets ≥ 24×24 CSS px (or sufficient spacing) | [`020b` §3](020b-base-components.md) | target-size audit on tables/icon buttons/badges |
| **A11Y-3.3.8** | **3.3.8 Accessible Authentication (Minimum)** — auth must not require a cognitive test; no paste-blocking on codes/passwords; password managers supported. **Governs A1–A16** | [`021` §6.1](021-auth-flow-wireframes.md) · [`021a`/`021b`/`021c`](021a-signin-consent.md) | paste allowed on OTP/password; no CAPTCHA/puzzle required; passkey + manager path works |
| A11Y-1.4.1 | No colour-only signal (status always carries text/icon) | [`020b` §3.3](020b-base-components.md) | status badges/dots have text or `sr-only` text |
| A11Y-form | Errors in two places (summary `role="alert"` + field `aria-describedby`/`aria-invalid`); visible `<label for>`; one `<h1>` | [`021` §5.3](021-auth-flow-wireframes.md) · [`024` §5.3](024-console-wireframes.md) | form a11y audit |
| A11Y-htmx | HTMX swaps announce via live region and move focus deterministically | [`024` §4 C4](024-console-wireframes.md) · [`020c` §6](020c-layout-shells.md) | live-region assertion on partial update |

**Mechanism, not restatement.** The component→criterion matrix and the dev/CI axe-core run live in
[`020b` §5 and §9](020b-base-components.md); this checklist does not restate WCAG.

---

## 7. Open items the builds inherit (informative)

Prerequisites and **amendments to foundation docs** recorded by the wireframe docs. Each is owned
elsewhere; none is re-opened here. A build task MUST confirm its prerequisites before starting.

| Open item | Owner / where recorded | Blocks |
| --- | --- | --- |
| `M1.2` schema slice: pending-deletion state + `restore_until` column (+ purge marker) | [`022c`](022c-danger-zone.md) / [`022` §9.2 F13](022-auth-self-service-wireframes.md) | `M2.5` B10 |
| `D017`/`G1` grace-length key (default 14 days, fail-closed) + purge job | [`022c`](022c-danger-zone.md) / [`022` §9.2 F13](022-auth-self-service-wireframes.md) | `M2.5` B10 |
| `ui.branding.*` keys registered via `Registry.RegisterPolicy` (fail-closed) | [`019` §0b](019-page-inventory-and-ia.md) / [`020a` §8.1](020a-design-tokens.md) | ~~`M2.5`/`M5.1` branded shells~~ → **landed in S1b** ([`032b`](../M2-authentication/032b-ui-foundation.md), all 9 keys incl. `custom_css`) |
| `D017`/`G1` config-driven onboarding picker keys | [`024`/`024a`](024a-users-groups-memberships.md) (UX.4 Q4) | `M5.1` C4 / `M5.5` E4 |
| `M5.1` audit read seam: RLS + `SELECT` grant + query index (no read path today) | [`025a`](025a-audit-viewer.md) / [`025` §3 S2](025-audit-and-states.md) | `M5.1` C13 |
| `M5.1` CSV export streaming for the audit viewer | [`025` §8 Q5](025-audit-and-states.md) / [`025a`](025a-audit-viewer.md) | `M5.1` C13 |
| Console-patterns deep-research pass before the `M5.1` build design | [`024` §8.2 S2](024-console-wireframes.md) | `M5.1` design |
| Keystore "one active key" invariant decision | [`016` §13 #17](../M2-authentication/016-oidc-op-core.md) | ~~`M2.8` rotation DDL~~ → **decided 2026-12-01 — invariant A, [`035` §3.1](../M2-authentication/035-token-jwks-security-review.md) (DDL `000016`)** |
| `020b` amendment **A1** — `a-inline-error` gains a `429` variant | [`025` §8](025-audit-and-states.md) → [`020b` §3.4](020b-base-components.md) | ~~`M2.5`/`M5.1` (D4 render)~~ → **landed in S1b** ([`032b`](../M2-authentication/032b-ui-foundation.md)) |
| `020b` amendment **A2** — `a-empty-state` primary action optional | [`025` §8](025-audit-and-states.md) → [`020b` §3.3](020b-base-components.md) | `M5.1` (D7 no-data lists) |
| `020b` amendment **A4** — `a-input` gains a `date` variant | [`025` §8](025-audit-and-states.md) → [`020b` §3.2](020b-base-components.md) | ~~`M5.1` C13 custom range~~ → **landed in S1b** ([`032b`](../M2-authentication/032b-ui-foundation.md)) (amended once at the source) |
| `020c` amendment **A3** — bare-chrome variant for unknown/suspended tenant | [`025` §8](025-audit-and-states.md) → [`020c` §3](020c-layout-shells.md) | ~~`M2.5`/`M5.1` (D6/D6s)~~ → **landed in S1b** (`shell-bare`, [`032b`](../M2-authentication/032b-ui-foundation.md)) |
| `020b` amendment **F4** — `alertdialog` role + named `a-confirm-dialog` composition | [`022` §9.2 F4](022-auth-self-service-wireframes.md) → [`020b`](020b-base-components.md) | ~~`M2.5` (B5/B7/B9/B10 confirmation ladder)~~ → **landed in S1b** ([`032b`](../M2-authentication/032b-ui-foundation.md)) |
| **A13 step-up set** extension (step-up policy set consumed by `022`/`021`) | [`022` §9.2 F7](022-auth-self-service-wireframes.md) | `M2.5` (step-up moments) |
| `020a`/`020c` amendment **020d** — ramp hue 264→257, radii 2/4/6→4/8/12, light page `n-3`, dark surface ladder, `--a-glass-*` material, ≥48rem sticky glass header | [`020d`](020d-apple-theme-and-material.md) §4–§5 → [`020a`](020a-design-tokens.md) · [`020c`](020c-layout-shells.md) | **landed 2026-10-26** (UX.1 amended in place; no new row) |
| **`025b` D2/D3/D4 deviation** — the flows terminal-error page is a bare `error.html` (exit line, explicit 404/403/429/500), **not** the `025b` full-page `a-inline-error` in the auth shell; the live-aware exit link is the §8 Q7 amendment | [`032c` §2 D15](../M2-authentication/032c-signin.md) / [`025b`](025b-error-empty-loading-states.md) | `M5.1` (port the D2/D3/D4 family onto `error.html`) |
| **`021a` A1/A2 S2 omissions** — no SSO/passkey/Create-account/Forgot-password links (Q3), fixed `"Email or username"` label (Q4), no "Stay signed in" checkbox (Q5) | [`032c` §8 Q3–Q5](../M2-authentication/032c-signin.md) / [`021a` S2 build note](021a-signin-consent.md) | `032d`/`032e` (links), M5.1 (`identifier_label` key), session-cookie slice (checkbox) |

---

## 8. Decisions & change log (informative)

| Date | Decision | Source |
| --- | --- | --- |
| 2026-10-21 | `spec.md` is an **index + gate** (link, never restate) — adds a map, adds no authority | `028` §0 (Option A; B/C rejected) |
| 2026-10-21 | **One doc, two labelled sections** (Q1) | `028` §9 |
| 2026-10-21 | **Normative for §5/§6 only; informative elsewhere** (Q2) | `028` §9 |
| 2026-10-21 | **Owner-doc approval dates recorded** (Q3) | `028` §9 |
| 2026-10-21 | **WCAG gate = 2.2-new AA + 3.3.8 explicit + auditable blanket row** (Q4) | `028` §9 |

**Supersede note.** If the UX track re-opens materially, this document is superseded by a
replacement note recorded here — it is not edited in place.

---

## 9. Verify

- `make docs-links` — resolves every link in this file (`spec.md` is an entry point; §3 rows and
  §1.2/§4/§7 links are link-checked).
- `make check` — full gate green.
- Walk §5/§6 against the owner docs to confirm each item points at a real section.
- `git diff --stat` — no owner doc (`019*`–`025*`) modified.
