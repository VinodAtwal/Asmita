# 024 — Console wireframes (UX.4) — umbrella & shared contract

> **Status**: `APPROVED` (user approved 2026-10-20). Self-grill round 1 recorded (§8.1); independent
> `design-critic` round recorded 2026-10-19 — APPROVED WITH CHANGES, findings 1–13 applied (§8.2);
> user approval pending. **Not yet approved.**
> **Part**: `UX` · **Task**: `UX.4` · **Depends**: `UX.0` (`019`), `UX.1` (`020`/`020a`/`020b`/`020c`)
> **Feeds**: `M5.1` (admin console, C1–C16 minus C13), `M5.5` (operator console, E1–E6), `M3.1`
> (roles/permissions contract), `M1.3` (attribute schema admin), `G1`/`017` (tenant settings,
> branding), `M4` (SCIM console), `M6.1` (compliance console), and `UX.6` (handoff spec).
> **Research**: `R` = `docs/research/2026-10-16-technical-iam-ui-ia-and-rendering.md` (upstream
> console IA — ZITADEL/Keycloak feature areas, group-by-consequence, render-time authz). *Gap: no
> dedicated console-patterns deep-research report exists yet (`UX.2`/`UX.3` each had one) — flagged
> in §8.1 S2 and §9 Q-review; the design is grounded in `R`, the `019`/`020` contracts and upstream
> knowledge.*

**This doc is the deliverable for `UX.4`: the wireframe set for Family C (admin console, pages
C1–C16) and Family E (operator/platform console, pages E1–E6).** It is split into an umbrella (here —
the shared contract every console/operator page obeys) plus seven grouping sub-designs, each
independently reviewable and approvable:

| Sub-design | Pages | Covers |
| --- | --- | --- |
| [`024a-users-groups-memberships.md`](024a-users-groups-memberships.md) | C1–C6 | Dashboard, users list/detail/create, groups list/detail + memberships |
| [`024b-roles-permissions.md`](024b-roles-permissions.md) | C7 | Roles & permissions — catalog, role detail, assignments |
| [`024c-attribute-schema-config.md`](024c-attribute-schema-config.md) | C8 | Attribute schema — versions, attribute editor, publish |
| [`024d-tenant-settings-branding.md`](024d-tenant-settings-branding.md) | C14 | Tenant settings — config, policies, branding & appearance (+ custom CSS) |
| [`024e-security-sessions-console.md`](024e-security-sessions-console.md) | C9–C12 | Tenant sessions, signing keys/token policy, identity providers, OIDC clients |
| [`024f-provisioning-compliance.md`](024f-provisioning-compliance.md) | C15–C16 | SCIM provisioning console, compliance evidence console |
| [`024g-operator-console.md`](024g-operator-console.md) | E1–E6 | Operator/platform console (own origin `ops.{host}/platform/*`) |

**C13 (audit log viewer)** is in the `019` inventory as Family C but its wireframe belongs to
**`UX.5`** (audit viewer + error/empty/loading states — `MILESTONES.md` UX.5 row); this set
cross-references it and does not redraw it.

---

## 0. Why we're building this

### Problem statement

Family C (the tenant admin console, C1–C16) and Family E (the operator/platform console, E1–E6) are
the largest surface in the product and have **no wireframe at all**. `M5.1` (admin console) and
`M5.5` (operator console) must render user/group/membership CRUD, the roles/permission catalog
(`M3.1`), the attribute-schema editor (`M1.3`), tenant settings + per-tenant branding including
custom CSS (`G1`/`017`, `019` §5.7), the SCIM provisioning console (`M4`) and the compliance evidence
console (`M6.1`) — plus the cross-tenant operator console. Without a designed set, every page's
list/detail/form shape, every destructive-confirmation ladder, every RBAC-gated control and every
empty/error state is improvised by whichever engineer builds it first, on the two surfaces where a
wrong default is a **security defect** (privilege escalation via a rendered-but-unauthorised control,
a tenant cross-over reachable from the operator shell, a custom-CSS box that sanitises nothing) as
much as a cosmetic one.

### Value

A single, evidence-based wireframe set turns the Family C/E inventory in `019` §5.1 into concrete,
reviewable screens on the approved `020` token/component/shell contract. It settles the console
architecture once — **one list-page pattern, one detail-page pattern, one confirmation ladder,
render-time RBAC with no optimistic defaults, secrets behind reveal-once** — so that `M5.1`/`M5.5`
build *render decisions* rather than re-architectures, and it bakes in the WCAG 2.2 AA, deny-closed
and PII requirements that are expensive to retrofit. It is the "design done" input that unblocks
`UX.6` and, with it, the `M5.1`/`M5.5` builds.

### Criticality & priority

*Product*, part of `UX.4`, **now** — it is the design gate for the `M5` console proof gate ("an
admin manages a tenant's users/groups/roles/attribute schema in the UI and sees it in the audit
log — through console and SDK; an operator manages tenants across the platform in the `ops`
console"). Blast radius if absent/wrong: the console is where **privilege is granted and revoked**
and where tenant branding/custom CSS is authored, so a weak design is an authorization, isolation
and injection defect at the same time (controls rendered without a render-time RBAC check, the
operator shell visually confused with a tenant console, custom CSS with no sanitizer affordance),
and a late change to the list/detail/confirmation architecture re-ripples through all sixteen
console pages and six operator pages. **Task id + Depends → Done when:** `UX.4` · `UX.0`, `UX.1` →
*wireframes approved; feeds 5.1 + 5.5*. Design-only; parallel-safe with `UX.2`/`UX.3`/`UX.5`.

---

## 1. Scope

**In scope:** the wireframe (layout, slots, states, copy principles, component/token usage) for every
Family C page C1–C16 **except C13** (→ `UX.5`) and every Family E page E1–E6, plus the shared
console contract they all obey (§3–§7 below) — the IA→sub-design map, the `ConsolePageData` payload,
the four page patterns (list/detail/form/danger), the state triad, the RBAC/deny-closed posture, the
custom-CSS rendering posture, and the standards/attack contract.

**Out of scope (deferred):** the *implementation* of any page (`M5.1`/`M5.5` own that); Family A/B
wireframes (`UX.2`/`021`, `UX.3`/`022` — referenced, never redrawn); the C13 audit viewer and the
D-family error/empty/loading wireframes (`UX.5`); the consolidated handoff spec (`UX.6`); the
custom-CSS **sanitizer implementation** (`M5.1`, spec bound by `019` §5.7 + `020a` §9); the admin-API
re-mount under `/t/{tenant}/admin/v1/*` (`019` §5.2, owned by `M5.1`/`M5.2`/`M3.3`); and any data
contract not yet designed (`M3.1` catalog, `M4` SCIM, `M6.1` export, `M5.4` onboarding — drawn at
design level, flagged where they bind).

---

## 2. Constraints (inherited — none may be re-litigated here)

1. **`019` §5.1 owns the page inventory, ids, routes and owner.** This doc does not add, remove,
   rename or re-parent any page; it draws them. Where a wireframe needs a **detail-route or copy
   refinement** the `019` §5.2 index-level route map does not spell out (e.g. `…/users/{user}` vs
   `…/admin/users/{id}`), it is recorded as an amendment in §8.3 rather than applied silently. UI
   ownership follows `019` §5.4: `M5.1` renders
   C1–C16 (minus C13 → `UX.5`); `M5.5` renders E1–E6 — all through the shells `020c` owns and the
   shared contract defined in §4. Data/contract ownership stays with the earlier task (`019` §8 Q4):
   `M3.1` owns C7's catalog, `M1.3` owns C8's schema, `M2.x` own C9–C12, `G1`/`017` own C14,
   `M4` owns C15's jobs, `M6.1` owns C16's export, `M5.4` owns E4's onboarding.
2. **`020c` §3.4 owns the console shell** (top bar tenant+user menu · persistent left nav · breadcrumb
   page header · content region) and **`020c` §3.5 owns the operator shell** (own origin, default
   theme, platform mark, three-item nav). Every wireframe below is drawn *inside* one of those two
   shells and does not re-specify it.
3. **The console/operator nav lists are frozen by `019` §3.3/§5.3 and `020c` §3.4/§3.5** — quoted,
   not re-invented; this doc may not silently rename or drop an item (nav *grouping* is raised as a
   question, §9 Q2-adjacent, not applied).
4. **`020b` owns the component inventory.** Wireframes reference `a-*` components by name; they do not
   invent new ones. A page that appears to need a component that does not exist is a finding to
   raise — never a component invented here. Reusable compositions named by `022` (`a-confirm-dialog`)
   are referenced as-is.
5. **Branding is Layer 1 tokens + opt-in Layer 2 custom CSS** (`019` §5.7, `020c` §3.4, `020` S5). On
   Family C this means a tenant stylesheet may restyle console chrome but is **scoped, sanitised and
   never able to hide, move or disguise an authorization control**; on Family E custom CSS is
   **never emitted** (operator shell is not tenant-branded, `020c` §3.5). The C14 wireframe
   (`024d`) draws the authoring surface; the sanitizer itself is `M5.1`'s build.
6. **Server-rendered `html/template` + htmx 4 + strict CSP** (ADR `003`, `020` S1/S6). No inline
   `style=`; no `hx-on:`/`js:`; every interactive behaviour is a real `<form>`/`<a>` upgraded by
   htmx; content swaps announce via live regions (WCAG 4.1.3).
7. **Render-time RBAC + deny-closed** (`019` §5.6, `M3.3`): a control the principal cannot use is
   **not rendered**; the server re-checks on submit regardless (render ≠ enforcement); a PDP outage
   yields the D2 403, never an optimistic default. Every page is also tenant-verified (`019` §5.2):
   the `{tenant}` path segment is a routing hint, never an authority.
8. **Every mutation is audited append-only in-tx** (`M1.7`, STRUCTURE rule 7) and most writes carry
   the `M1.5` idempotency-key contract; the wireframes do not draw the audit row but assume it, and
   C13/C16/E6 read it back.
9. **No tenant/PII data in any artifact** (STRUCTURE rule 7). Every name, slug, email, hostname and
   URL shown in the wireframes is a **fictional example** on a reserved example TLD (`.example`).
   Real tenant data never appears in a design doc or its HTML companion.

---

## 3. IA mapping (inventory → sub-design)

Quoted from `019` §5.1; owner = UI owner (`019` §5.4/Q4). No page is invented here — every
wireframe below maps to an inventory row.

| # | Page | Route (path mode) | Sub-design | UI owner |
| --- | --- | --- | --- | --- |
| C1 | Dashboard (counts + recent audit) | `GET /t/{tenant}/admin` | 024a | `M5.1` |
| C2 | Users list (+ search/filter) | `GET /t/{tenant}/admin/users` | 024a | `M5.1` |
| C3 | User detail / edit | `GET/POST …/admin/users/{id}` | 024a | `M5.1` |
| C4 | Create user | `GET/POST …/admin/users/new` | 024a | `M5.1` |
| C5 | Groups list | `GET …/admin/groups` | 024a | `M5.1` |
| C6 | Group detail / members | `GET/POST …/admin/groups/{id}` | 024a | `M5.1` |
| C7 | Roles & permissions (catalog + assignment) | `GET/POST …/admin/roles` | 024b | `M5.1` (data `M3.1`) |
| C8 | Attribute schema (versions / publish) | `GET/POST …/admin/attribute-schema` | 024c | `M5.1` (data `M1.3`) |
| C9 | Sessions (tenant-wide / revoke) | `GET/POST …/admin/sessions` | 024e | `M5.1` (data `M2.2`) |
| C10 | Security — signing keys / token policy | `GET/POST …/admin/security/keys` | 024e | `M5.1` (data `M2.8`/`G1`) |
| C11 | Security — identity providers | `GET/POST …/admin/security/idp` | 024e | `M5.1` (data `M2.6`) |
| C12 | Security — clients (OIDC apps) | `GET/POST …/admin/security/clients` | 024e | `M5.1` (data `M2.1`) |
| C13 | Audit log viewer | `GET …/admin/audit` | **`UX.5`** | `UX.5` + `M5.1` |
| C14 | Settings — tenant config + branding | `GET/POST …/admin/settings[ /branding ]` | 024d | `M5.1` (data `G1`/`017`) |
| C15 | Provisioning — SCIM import / sync / diff | `GET/POST …/admin/provisioning[/{job}]` | 024f | `M5.1` (data `M4`) |
| C16 | Compliance — evidence export / audit pack | `GET/POST …/admin/compliance` | 024f | `M5.1` (data `M6.1`) |
| E1 | Operator sign-in | `GET/POST /platform/login` (`ops.{host}`) | 024g | `M5.5` |
| E2 | Tenants list | `GET /platform/tenants` | 024g | `M5.5` |
| E3 | Tenant detail / status | `GET /platform/tenants/{id}` | 024g | `M5.5` |
| E4 | Create / onboard tenant | `GET/POST /platform/tenants/new` | 024g | `M5.5` (data `M5.4`) |
| E5 | Platform health | `GET /platform/health` | 024g | `M5.5` |
| E6 | Platform audit (cross-tenant) | `GET /platform/audit` | 024g | `M5.5` |

**Scope decision recorded (§8.1 S1, open as Q1):** the `MILESTONES.md` UX.4 row enumerates a
*subset* of Family C (users/groups/memberships, roles, schema, settings/branding, SCIM,
compliance + operator), while `019` §6 assigns the **whole** Family C + E set to `UX.4`. This set
follows `019` and also draws **C1** (dashboard) and **C9–C12** (sessions/security) as sub-design
`024e`; C13 stays with `UX.5`. The user may trim `024a`'s C1 or `024e` (C9–C12) at review (§9 Q1/Q2) — trimming leaves
those pages undesigned and must be logged as a `019`/`UX.6` gap.

---

## 4. Shared console render contract (what every C/E page receives)

Each page is one template over a **single, shared `ConsolePageData`**, which — exactly as `022` §4
fixed for Family B — **is the `Page.Data` payload** (`020c` §4 `Page{Title,Branding,Nonce,Data,Nav}`);
page title, branding, nonce and nav live on `Page`, **not** here. Defining the payload once keeps
`024a`–`024g` short: each sub-design only specifies the slots a page fills and the states it draws.

```
ConsolePageData {                 // == 020c §4 Page.Data — used by BOTH shells (C and E)
    ID          : PageID          // C1..C16 / E1..E6 — drives analytics, focus target
    Breadcrumb  : []Crumb         // console-shell page header (020c §3.4); operator shell omits
    Toolbar     : *ToolbarSpec    // list pages: search, filters, result count, bulk slots
    Table       : *TableSpec      // list pages: a-table columns/rows/pagination/caption
    Forms       : []FormSpec      // form pages: per-group {name, action, method, fields, submit}
    Panels      : []PanelSpec     // detail pages: summary strips, key/value cards, editors
    Notice      : *NoticeSpec     // success/neutral banner after a mutation (a-alert)
    Error       : *ErrorSpec      // { summary?, field errors, role } — §5.3
    State       : LoadingState    // idle | submitting | done — §5
    LiveRegion  : *LiveRegionSpec // always-present role="status" region for HTMX swaps (C5)
    Danger      : *DangerState    // separated danger zone (delete/suspend/revoke-ladder stage)
    Secrets     : []SecretSpec    // reveal-once values (SCIM token, client secret) — a-secret
    Help        : LinkSpec        // fixed help slot (WCAG 3.2.6), same position in both shells
}
```

**Contract rules (binding on every C/E template):**

- **C1 — fields are real `<input>`/`<select>`/`<textarea>` with visible, `<label for>`-associated
  labels** (WCAG 3.3.2); placeholder text is never the only label. Search inputs use
  `type="search"`; filter dropdowns are native `<select>` unless `a-combobox` is named.
- **C2 — one `<h1>` per page**, in the page header next to the breadcrumb; heading order never
  skips; shell chrome is not a heading.
- **C3 — errors render in two places, always both** (WCAG 3.3.1 + 3.3.3): a page-level
  `a-form-summary` at the top (`role="alert"`, receives focus) **and** a field-level error inside
  the `a-field` wrapper (`aria-describedby`/`aria-invalid`).
- **C4 — HTMX swaps announce.** Any partial update (filter, row revoke, member add, publish) writes
  into the always-present `LiveRegion` (`aria-live="polite"`, `aria-atomic="true"`) and moves focus
  per `020c` §6 (`data-focus`).
- **C5 — no control is disabled without a visible reason.** A disabled action ships an adjacent
  `role="status"` explaining why — or is removed from the DOM when policy forbids it (render-time
  RBAC). During submit, **only the submit button** disables (022 F19); value-bearing inputs stay
  enabled and serialise.
- **C6 — no colour-only signal.** Status (`active`/`disabled`/`pending`, job state, key state)
  always carries text or an icon label, not colour alone (WCAG 1.4.1) — `a-badge`/`a-status-dot`
  always include visible or `sr-only` text.
- **C7 — tables are real `<table>` with `<caption>` (visually hidden is fine) and `<th scope>`**;
  sortable headers are `<button>`s with `aria-sort`; numerals right-aligned with
  `font-variant-numeric: tabular-nums`; text left-aligned (`020b` §3.3).
- **C8 — help slot fixed** in the same screen position on all pages of a shell (WCAG 3.2.6).
- **C9 — no PII in URLs/logs beyond the tenant slug and the resource id** (constraint 9); secrets
  are never placed in a query string, notice text or live region.

**i18n (as `021` §4 / `022` §4).** Every copy string in `024a`–`024g` is **illustrative English
source text**, not a literal requirement. `M5.1`/`M5.5` own the string catalogues; this doc fixes
the *phrasing principles* (plain-language consequences, honest latency, non-enumerating conflicts),
not exact wording.

**Data-contract caveat.** Several pages render contracts whose designs do not exist yet (`M3.1`
catalog, `M4` SCIM jobs, `M6.1` export, `M5.4` onboarding). The wireframes name the **shape** the UI
needs (columns, states, actions); each feeding task's design must satisfy it or raise a finding
against this set before `M5.1`/`M5.5` build. Nothing here invents a database column.

---

## 5. The state triad every page must draw

Every wireframe in `024a`–`024g` explicitly draws **three non-happy states** in addition to the
default (`019` §5.6 requires empty + loading on every list page).

### 5.1 Loading (`State: submitting` / fragment swap)

- A submitting form's button becomes `a-button` in its busy state — **label stays visible** with an
  `a-spinner`; only the submit button disables (C5).
- Table/panel regions loaded by htmx use `a-skeleton` with `aria-busy` on the container and
  `aria-hidden` on the skeleton — skeletons are never announced.
- Long server-side jobs (schema publish, SCIM import, tenant onboarding, evidence build) never block
  the page: the action POSTs, the page shows the job in its **running** state, and htmx polls the
  status region (announced politely, C4). Latency honesty copy is mandatory ("usually takes about a
  minute") — never a bare spinner for a job that can outlive the request.

### 5.2 Empty (`State: done`, nothing to show)

Console empty states, which are genuinely reachable:

- **C2/C5/C7/C9/C11/C12/C15 "nothing yet"** — an `a-empty-state` with the primary creation CTA
  ("No groups yet — Create group"), never a bare empty table. C2's users table is the exception: a
  tenant always has at least the creator, so its empty state is a *filter-result* empty ("No users
  match these filters — Clear filters").
- **C1 dashboard at zero** — stat cards render `0` (not hidden); the recent-audit panel shows the
  empty note.
- **C6/C3 relation lists (members, redirect URIs, assigned roles)** — inline `a-empty-state` with
  the add CTA, inside the section.

### 5.3 Error (`Error: ErrorSpec`)

Two error *channels*, both always drawn (C3):

1. **Page summary** — `a-form-summary` at the top, `role="alert"`, focused after the swap: form-level
   failures (validation, conflict, publish integrity failure, job rejected).
2. **Field inline** — inside the `a-field` wrapper for field-at-fault errors. **Not `a-inline-error`**
   (that is the D-family error-page component, `020b` §3.4).

**Copy taxonomy (binding, drawn per page):**

| Class | Copy rule | Example |
| --- | --- | --- |
| Validation | names the field + the rule, so the admin can self-fix | "Redirect URI must be an absolute https:// URL." |
| Conflict (uniqueness) | states the conflict plainly, offers the next step | "A group with that name already exists." |
| Authorization (D2) | never implies the resource's existence beyond need; always offers a way back | "You don't have permission to do this. Ask a tenant admin for the Users · Write permission." |
| Integrity/deny-closed failure (C8 publish, C10 rotate) | red is legitimate here — a genuine system fault or a deny | "Publishing failed a schema integrity check. No version was changed. Review the schema and try again." |
| Job failure (C15 import, E4 onboarding, C16 build) | names the job, the failed step and the recovery path; partial progress is stated honestly | "Import stopped at row 214: duplicate externalId. 213 users were imported. Download the error report." |
| Rate-limited / locked | coarse, human, no retry-count leak | "Too many attempts. Try again in a few minutes." |

**Red is reserved for genuine faults and denials.** Expected admin outcomes (unique-constraint on a
name the admin can change, a filter that matches nothing) are amber/neutral. This keeps red
meaningful on the pages where it matters.

---

## 6. Cross-cutting behaviours (fixed here, reused by every sub-design)

### 6.1 The four page patterns

Every C/E page is one of four shapes; naming them once is what keeps the sub-designs short.

- **P1 — List page** (C2, C5, C7-roles, C9, C11, C12, C15-jobs, C13→`UX.5`, E2, E6):
  page header (`<h1>` + primary action) → `a-table-toolbar` (search + filters + result count) →
  `a-table` with per-row actions → `a-pagination`. Empty/loading/error per §5.
- **P2 — Detail page** (C3, C6, C7-role, C8, C10, C12-client, C15-job, E3): breadcrumb + `<h1>`
  (resource name + `a-badge` status) → summary strip (`a-panel` key/value) → sections (relation
  tables, editors) → **separated danger zone** (`Danger`). `019` §3.2: state before controls.
- **P3 — Form page / drawer** (C4, C14, C11-editor, C12-editor, E4, plus inline editors): real
  `<form>` → PRG (303 redirect on full-page POST, htmx `200` fragment for partials — `019` §5.2) →
  the `M1.5` idempotency key on every mutating submit. Editors for a sub-resource of a detail page
  render as a **full page** in v1; `a-drawer` is reserved for the attribute editor (C8) and may be
  adopted by later editors without a redesign (020b Q1: `a-drawer` is console-only).
- **P4 — Danger zone** (C3, C6, C7-role, C12, C14-reset, E3, E4-cancel): visually separated
  section at the bottom of a detail page; destructive verbs only; each action goes through the
  confirmation ladder (§6.2). Never rendered at the same weight as routine actions (`R` pitfalls).

### 6.2 Confirmation ladder (reuse `a-confirm-dialog` from `022` §6.2 — never redraw it)

- **Light confirm** (`a-confirm-dialog`): reversible or targeted actions — remove member, revoke
  session, deactivate user, suspend tenant, publish schema version, rotate signing key.
- **Destructive ladder** (`a-confirm-dialog--danger` + typed phrase): irreversible data loss —
  delete user, delete group, delete role, delete client, delete IdP, reset branding to defaults is
  *light* (reversible). Consequences → typed phrase → destructive button (not default focus); Cancel
  is prominent and distinct from close; initial focus on Cancel (WCAG 2.4.7/2.4.11, `022` §6.2).
- **Buttons are specific verbs** ("Delete group", "Suspend tenant"), never "OK/Cancel" ambiguity.
- **No step-up (A13) in v1 for admin actions.** Step-up gates *self-service* (Family B) mutations
  (`022` §6.1). Admin mutations are instead gated by **render-time RBAC + server re-check +
  confirmation + append-only audit**; a future `D017` key may add admin step-up without redesigning
  these pages (flagged §9 Q8-adjacent). An unset policy key resolves **fail-closed to "no admin
  step-up" only because the v1 baseline is confirmation+RBAC**, never to "no confirmation".

### 6.3 Render-time RBAC posture (deny-closed)

- The **PDP** is the `M3.2` `Check` seam; the **PEP** is the `M3.3` route/handler guard. A page (or
  a control on a page) the principal cannot use is **not rendered**; a direct POST is rejected
  server-side; a PDP outage yields **D2 403** — never an optimistic default and never a
  "shown-then-rejected" button (`R`: render-time authorization is a security property).
- Permission *names* appearing in copy ("ask for Users · Write") are **illustrative**; the real
  catalog is `M3.1`'s and this doc never hard-codes one.
- The operator console (Family E) has its **own, separate operator identity and permission set**
  (`019` §8 Q11) — a tenant admin session can never render it, and vice versa.

### 6.4 Secrets & reveal-once

The two places the console shows a secret — the **SCIM bearer token** (C15) and the **OIDC client
secret** (C12) — use `a-secret` (reveal-once, explicit reveal, copy-chip that clears, never logged,
never in the URL) exactly as `020b` §3.3 specifies. A regenerated secret invalidates the old one and
says so before the confirm.

### 6.5 Branding & custom CSS on these surfaces

- The **console shell** is branded (Layer 1 tokens always; Layer 2 custom CSS only when the tenant
  enabled it — `019` §5.7, `020c` §3.4). The C14 authoring surface (`024d`) draws the token-slot
  fields, the custom-CSS textarea with its enable toggle, the sanitizer result states
  (accepted / rejected-with-reason) and the **"never applies to login, MFA, consent, recovery or
  step-up pages, or the operator console"** note (exact `019` §5.7 enumeration).
- The **operator shell** never emits `ui.branding.*` and never honours custom CSS (`020c` §3.5,
  `020c` test S5) — no C14 surface exists on `ops.{host}`.

### 6.6 Audit visibility

Every mutation on C/E is audited append-only in-tx (`M1.7`); the UI does not draw the audit row,
but C13 (`UX.5`) and E6 (`024g`) read it back, and job pages (C15, E4, C16) surface the job's own
history. A "recent activity" affordance on C1 links to C13 — it never renders a second audit query
shape.

---

## 7. Standards & attack vectors

### 7.1 Standards adherence (what the wireframes must satisfy)

| Standard | Requirement | Where it binds |
| --- | --- | --- |
| **WCAG 2.2 AA** 3.3.1 / 3.3.2 / 3.3.3 | error id, visible labels, suggestion | §5.3, C1–C3 |
| **WCAG 2.2 AA** 3.2.3 / 3.2.6 | consistent navigation + help | §4 C8, frozen nav |
| **WCAG 2.2 AA** 4.1.3 | status messages on HTMX swaps / long jobs | §4 C4, §5.1 |
| **WCAG 2.2 AA** 1.4.1 / 1.4.3 / 1.4.11 | not colour-only; contrast on controls/tables | §4 C6, `020a` §6.1 |
| **WCAG 2.2 AA** 2.4.7 / 2.4.11 | focus visible + not obscured (dialogs, drawers) | §6.2 |
| **WCAG 2.2 AA** 2.5.8 | target size ≥24×24 on row actions, nav, buttons | `020b` §5 |
| **OWASP** (authz, CSRF, XSS) | render-time RBAC + server re-check; same-origin CSRF posture; auto-escaped templates | §6.3, attacks 1/6/7 |
| **CSP Level 3** (strict, `020` S6) | no `unsafe-inline`/`unsafe-eval`; nonce'd style only | constraint 6, attack 8 |
| **NIST SP 800-63-4** (admin surfaces) | re-auth considered for privilege grants (deferred, §6.2) | §9 Q8 |
| **GDPR / `M1.3` sensitivity** | redacted attributes render `[hidden]`, never blank (`020b` `a-attribute-list`) | C2/C3 (`M3.4`) |

### 7.2 Attack vectors this design defends against

| # | Vector | Control in this design |
| --- | --- | --- |
| 1 | **Privilege escalation via UI-only gating** — a rendered button the principal should not have | §6.3: render-time RBAC (not rendered) + server re-check on submit; direct POST rejected; PDP-down ⇒ D2 |
| 2 | **Cross-tenant access via path tampering** (IDOR on `/users/{id}`) | `019` §5.2 deny-closed tenant rule; query tenant from verified `TenantCtx`, never the path segment |
| 3 | **Operator/tenant confusion** — an operator acting on the wrong surface, or a tenant session reaching `ops.{host}` | distinct operator shell (own origin, default theme, platform mark, 3-item nav); separate identity; cross-tenant pages label the tenant explicitly in the page header |
| 4 | **Custom-CSS overlay / control-hiding on the console** | C14 draws the guarded authoring surface; scoped + sanitised per `019` §5.7; authorization controls are never inside the custom-CSS wrapper's restyleable set without the sanitizer guarantee (spec bound by `M5.1`/`020a` §9) |
| 5 | **Irreversible accidental deletion** (user/group/role/client/tenant) | §6.2 destructive ladder with typed phrase; suspend/deactivate preferred and reversible where the model allows |
| 6 | **CSRF on state-changing POSTs** | same-origin + `SameSite`/CSRF posture owned by `M5.1`/`M5.5` (`020b` §8); every mutation a real `<form>` |
| 7 | **XSS via reflected admin-entered values** (names, redirect URIs, schema fields, CSS) | all dynamic text via `html/template` auto-escaping; no `style=`/`hx-on:`; custom CSS sanitised before storage/render |
| 8 | **Secret leakage** — SCIM token / client secret in URLs, logs, live regions, or persistent DOM | §6.4 `a-secret` reveal-once; never in URL/log/notice; copy-chip clears |
| 9 | **Clickjacking of destructive dialogs** | `frame-ancestors 'none'` (`020` S6) |
| 10 | **Silent deny** — a PDP/DB outage rendering an empty-but-200 page that reads as "no data" | §6.3: outage ⇒ D2/`a-inline-error`, never an empty success state; list pages distinguish *error* from *empty* |

---

## 8. Grilling record

*(self-grill round 1 is §8.1; the independent `design-critic` round is §8.2 — recorded 2026-10-19)*

### 8.1 Self-grill (design-grill answers 0–17)

Run 2026-10-17 with the `design-grill` skill against the eight-doc draft. Wireframe design-only, so
the DB/event/OpenAPI answers are legitimately *none*; the substance sits in the extensiveness (§0)
and seam (§0b) checks. The grill surfaced eleven findings (**S1–S11**), all applied before this
record.

| # | Answer |
| --- | --- |
| 0 | **Extensiveness.** Per-page boxed wireframes exist for all 21 pages (C1–C12, C14–C16, E1–E6; C13 → `UX.5`), and the umbrella fixes the `ConsolePageData` payload, four page patterns, state triad, RBAC/confirmation/secret postures and a review checklist V1–V8. A fresh `M5.1`/`M5.5` implementer would still have to invent: (a) the C7 data shape (no `M3.1` design yet), (b) the C15 job/diff data shape (no `M4` design yet), (c) the E4 onboarding step model (no `M5.4` design yet), (d) admin step-up policy. **S3/S6/S7/S8 + Q3–Q8 close the design-level contract**; the residue is each feeding task's own design, correctly out of scope for a wireframe set. |
| 0b | **Seams (consumed, not invented).** (i) RBAC decisions from the `M3.2` `Check` seam; (ii) attribute render/schema from `M1.3` compiled schema + `M3.4` redaction; (iii) tenant config/branding from `tenant_config` + `Effective` (`G1`/`017`); (iv) sessions/keys/clients/IdPs from `M2.x` contracts; (v) SCIM jobs from `M4`; (vi) evidence from `M6.1`; (vii) onboarding from `M5.4`. No *new* SPI seam. **Sealed:** no pluggable console page-registration (the `019` route set is the v1 contract — sealed because it is the URL/bookmark contract, not a runtime provider set); the operator shell is deliberately not brandable (isolation cue). |
| 1 | Goal: approved wireframes for C1–C16 (minus C13) + E1–E6 + the shared console contract. Non-goal: implementing any page or data contract. Interface: `ConsolePageData` (§4). Touches: design docs only. Extension surface: branding (`019` §5.7), schema attributes (`M1.3`), RBAC catalog (`M3.1`) — all consumed seams. |
| 2 | **Alternatives.** (a) *Four named page patterns P1–P4* (chosen) vs *page-by-page bespoke layouts* (rejected: drift, 21 pages of inconsistency). (b) *Single `ConsolePageData` for both shells* (chosen) vs separate C and E payloads (rejected: E has five pages, the struct is `Page.Data`-shaped already; extract at second real divergence, rule 10). (c) *Anchored sections on C3* (chosen, Q3) vs tabs (rejected for v1: more moving parts, print/AT-hostile; `a-tabs` remains available without redesign). (d) *Form-based schema editor* (chosen, Q6) vs raw JSON textarea (rejected: loses server-side field validation affordances, invites paste-borne errors). (e) *Include C1/C9–C12* per `019` §6 (chosen, S1) vs milestone-row subset (rejected: leaves Family C undesigned and `UX.6` incomplete; the user may trim — Q1). |
| 3 | **10× break.** Not throughput-bound. The scale limit is **page count × pattern variance**: at ~12+ nav items the frozen flat nav (`019` D4) becomes cramped (already flagged in `019` self-grill #3 — revisit Keycloak-style tiers); at many concurrent admin users, list pages need server-side pagination from the first ship (designed: `a-pagination` is mandatory on P1, not an afterthought). Both flagged, not solved now. |
| 4 | **Contracts.** Events: none. OpenAPI: none. DB: none. Cross-task commitments: C7/C8/C15/C16/E4 wireframes pin the **UI-facing shape** each feeding design must satisfy (columns/states/actions) — flagged to `M3.1`/`M1.3`/`M4`/`M6.1`/`M5.4`; C14 pins the `ui.branding.*` authoring surface already declared in `019` §0b; C10 pins the keystore state vocabulary (`active`/`next`/`retiring`/`retired`) already shipped in `M2.1`. |
| 5 | Nothing becoming non-immutable. All C/E mutations are audited append-only (`M1.7`); C8 publish writes a new immutable schema version (never edits one); suspend/deactivate are status flips, not row drops. |
| 6 | No rows — design only. Every rendered resource is tenant-scoped (`tenant_id`+`region`) in the feeding modules; E pages are cross-tenant by design and carry the operator's separate identity. |
| 7 | **PEP/PDP.** §6.3 pins PEP = `M3.3` guard on every C route + the operator guard on E routes; PDP = `M3.2` `Check`; deny-closed on timeout/error (D2); render ≠ enforce; no optimistic defaults. Admin step-up deferred with rationale (§6.2, Q8). |
| 8 | **Secrets/PII.** Fictional example data only (constraint 9). The two secret surfaces (C12 client secret, C15 SCIM token) are `a-secret` reveal-once (§6.4). Session lists (C9) default to device + last-active, IP only per tenant policy (consistent with `022` F12). Attribute values on C2/C3 obey `M3.4` redaction (`[hidden]`, never blank). |
| 9 | No other service's DB — pages are served by the `M5.1`/`M5.5` surfaces through `contract` interfaces, never a cross-schema read (`019` §5.1 serving-modules note). |
| 10 | No DB write / outbox in UX.4; the feeding tasks' in-tx audit+outbox rules are assumed, not restated. |
| 11 | No new `go.mod`; templates live in the already-approved `libs/ui` (`020` §0c, `020c`). |
| 12 | Seams: see 0b — consume, don't invent; explicitly no page-registration seam (sealed, URL-contract rationale); operator shell non-brandable by design. |
| 13 | No new dependency (stdlib + `libs/ui` + existing seams). |
| 14 | No code — minimal diff is the eight docs. |
| 15 | **Verify/rollback.** V1–V8 checklist is the review proof; `UX.6` renders the set. Rollback: docs only — nothing in the codebase breaks. The expensive-to-reverse commitments are architectural (four patterns, confirmation ladder, `a-secret` on the two secret surfaces) and bind `M5.1`/`M5.5`. |
| 16 | Serves **`UX.4`** (*wireframes approved; feeds 5.1 + 5.5*). |
| 17 | **Buildable from the doc alone?** For the pages whose data already exists (C1–C6, C8, C9–C12, C14): yes. For C7/C15/C16/E4: the *page* is fully specified, but the feeding contract design (`M3.1`/`M4`/`M6.1`/`M5.4`) must still land and satisfy the named shape — flagged, not improvised (S3/S6/S7/S8). Residual improvisation after that is `M5.1`/`M5.5`'s own task design (template wiring, htmx endpoints, i18n keys) — correctly out of scope. |

**Findings (all applied before this record):**

| ID | Finding | Fix |
| --- | --- | --- |
| **S1** | Scope conflict: `MILESTONES` UX.4 row enumerates a Family C *subset*; `019` §6 assigns **all** of C1–C16 + E1–E6 to `UX.4` | Follow `019`: C1 + C9–C12 drawn as `024e`; C13 stays `UX.5`; the conflict is surfaced as **Q1/Q2** for the user to confirm or trim |
| **S2** | No dedicated console-patterns deep-research report (`UX.2`/`UX.3` each had one) | Design grounded in `R` (upstream console IA) + `019`/`020`/`021`/`022` contracts + upstream knowledge; gap recorded in the header — **tracked action: the bounded console-patterns research pass must run before the `M5.1` build design, result appended to §8.2** |
| **S3** | C7 drawn against an `M3.1` design that does not exist | C7 wireframes name the **UI-facing shape only** (role list, permission catalog, assignment); a "contract caveat" note binds `M3.1` to satisfy it or raise a finding; no column/type invented |
| **S4** | C3 could be tabs or sections; not decided | **Q3** — recommended anchored sections; `a-tabs` stays available |
| **S5** | C4 initial credential: admin-set password vs invite — but the email/notification seam is deferred (`019` §5.5.4) | **Config-driven onboarding-flow picker (Q4, changed 2026-10-20):** offered set = org/tenant default narrowed by an optional client override (`017` §4 D5), fail-closed; each flow renders only where its capability exists (temp password now; invite once the delivery seam ships — substrate **built in S4b**, `034b` §3.7 C11; passkey-first at `M2.3`) — never an unusable option; needs a new `D017` key (G1) |
| **S6** | C10 draws key rotation; the `016` §13 "one active key" invariant ambiguity **is decided (2026-12-01 — `035` §3.1, invariant A)** | C10 draws the shipped keystore vocabulary (active/next/retiring/retired) with **promote-next** and **generate-next** as distinct confirmed actions; the semantics annotation is **closed** — invariant A (`035` §3.1) keeps the four-state model and adds one active key per `(tenant, algorithm)` family (DDL `000016`) |
| **S7** | C15 import input mechanism unspecified (file / paste / URL) | `a-file-upload` (CSV/JSON) with **dry-run as the default mode** (**Q11**); paste/URL deferred |
| **S8** | C16 framework/retention mapping has no data source named | Mapping rendered from the tenant's `017` compliance profile via `Effective`; export bundle is `M6.1`'s; **Q12** |
| **S9** | Admin session revoke (C9) vs `022` §6.1 self-service step-up rules — would an admin need step-up? | §6.2: **no admin step-up in v1**; confirmation + RBAC + audit instead; future `D017` key may add it without redesign |
| **S10** | `ConsolePageData` risked duplicating the `020c` `Page` struct (the `022` F2/F17 mistake) | §4 written as the **`Page.Data` payload**; `Shell`/`Title`/`Nav` deliberately absent |
| **S11** | Fictional-data / no-PII rule needed restating for a doc full of example tenants | Constraint 9 + every example on `.example`; operator examples use a fictional "Asmita Platform" mark, never a real brand |

**Verdict (round 1): APPROVED WITH CHANGES** — the eleven findings above; all applied; the changed
sections re-grilled clean. The independent `design-critic` round (§8.2) runs before user review.

### 8.2 Independent critic round (`design-critic`)

Independent design-critic round (2026-10-19): verdict **APPROVED WITH CHANGES**; findings 1–13
applied same day; Status stays `DRAFT` pending user review. The grilling record lives here; the
sub-designs carry only a pointer (§13 of each).

| # | Finding (critic) | Disposition |
| --- | --- | --- |
| 1 | Detail routes for sub-resources (role detail, C11/C12 editors, C14 tabs) were drawn but never recorded as amendments against the `019` §5.2 index-level route map; §2 constraint 1 claimed no re-routing | **Applied** — new §8.3 amendment table (R1–R4) records each detail route; constraint 1 rewritten to acknowledge recorded refinements |
| 2 | C15 has no sync-history/diff view despite `M4.6`'s "sync history + reconciliation" Done-when and C15's own title ("import / sync / diff") | **Applied** — `024f` gains a sync-runs list + reconciliation-diff detail view (added/changed/missing per `M4.6`); decision recorded §8.3 |
| 3 | C15's import uses `a-file-upload`, but `020b` §3 `a-file-upload` is specced for a logo (`accept="image/*"`) — CSV/JSON upload needed an amendment | **Applied** — amendment A1 (`024` §8.3, per the `022` §9.2 precedent) extends `a-file-upload` to a document kind; `024f` V3 row + import slot updated |
| 4 | The `019` §5.7 custom-CSS exclusion was quoted inconsistently ("sign-in, MFA, consent or the operator console" vs the `019` enumeration) | **Applied** — the exact `019` §5.7 enumeration is now used in §6.5, `024d`'s purpose text and `024d`'s drawing |
| 5 | E1 (operator sign-in) was drawn as a bare page with no shell; `020c` §3.5 pins the operator shell — and login is the one page inside it that is *not* chrome-framed | **Applied** — E1 drawn in the operator shell's sign-in variant (amendment A2, §8.3); `024g` updated |
| 6 | E1 showed no MFA step despite the operator console having its own authN; and E1/E5 were assigned to page patterns loosely | **Applied** — `024g` adds a real MFA step-2 frame for E1; E1 → P3 (form), E5 → P2-lite (single-panel view) recorded |
| 7 | C10's **Promote next** / **Generate next** had two placements (keys table row actions *and* a danger-zone block) — double affordance for the same confirmed action | **Applied** — one placement: below the keys table with the consequence sentence; C10's danger-zone block removed from `024e`, C10 dropped from the §6.1 P4 list and §10 V4 list |
| 8 | §6.5/`024d` paraphrased the `019` §5.7 exclusion list | **Applied** — exact enumeration quoted (see #4) |
| 9 | §8.1 S2 recorded the missing console-patterns research pass as a note; it should be a tracked action | **Applied** — S2 now states the pass **must run before the `M5.1` build design**, result appended to §8.2 |
| 10 | Sub-designs had no approval-record section while AGENTS.md requires one per design doc | **Applied** — each of `024a`–`024g` gained a minimal §13 approval record pointing at this umbrella's §8.2/§11 |
| 11 | §10 V3 referenced only `022` §9.2 component amendments; A1/A2 now also exist | **Applied** — V3 row updated to include this set's §8.3 amendments |
| 12 | C1 ownership was ambiguous in the scope note (§3 says "trim `024e`/C1" but C1 is `024a`) | **Applied** — scope note corrected |
| 13 | Header promised the critic round as "pending" | **Applied** — header line updated |

### 8.3 Amendments recorded against inherited contracts (`019`/`020b`/`020c`)

Every refinement this set needs against the frozen `019`/`020` contracts, recorded here rather than
applied silently (precedent: `022` §9.2). Each is additive — no page, nav item or shell is added,
removed or re-parented.

| ID | Contract | Amendment | Where it binds |
| --- | --- | --- | --- |
| R1 | `019` §5.2 route map (C7) | Role detail = `GET/POST …/admin/roles/{role}` (list stays `…/admin/roles`), with the `{role}` segment conditional on the roles list existing | `024b` |
| R2 | `019` §5.2 route map (C11) | IdP editor = `…/admin/security/idp/{id}` | `024e` |
| R3 | `019` §5.2 route map (C12) | Client editor = `…/admin/security/clients/{id}` | `024e` |
| R4 | `019` §5.2 route map (C14) | Settings tabs = sub-routes of `…/admin/settings` (e.g. `…/settings/branding`, already in `019`) | `024d` |
| A1 | `020b` §3 `a-file-upload` (logo, `accept="image/*"`) | Extended to a **document kind** for C15 import: `accept=".csv,.json"`, no image preview, filename + size + replace/remove affordance only | `024f` |
| A2 | `020c` §3.5 operator shell | E1 renders in the operator shell's **sign-in variant**: platform mark + centered card, no left nav/top bar (the one operator page without chrome) | `024g` |

**Cross-design reconciliation with `UX.5` (2026-10-19).** §6.6 binds C1's recent-activity affordance
and E6's platform-audit rows to the **`025` §3 S1 audit row contract** ("never a second audit query
shape"). Reviewing the two sets together (integration pass after both critic rounds) surfaced three
drawings that had not been reconciled to S1: `024a` C1's recent-activity rows rendered the actor as
an **email** (`admin@northwind.example`) and the action as a **raw token** (`user.updated`), and
`024g` E6 rendered the actor as `admin@…` and the action as a resource word (`user`/`role`). All
three were corrected to S1's rules — actor is the **raw actor id** (never an email; PII-free rows),
action is the **human label** — in `024a` + `024g` (and their companions); the corrections are also
recorded in each sub-design's §13. No shape, route or component changed. This is a *reconciliation*,
not a new amendment against `019`/`020b`/`020c`.

---

## 9. Open questions

Asked one at a time to the user; each with a recommended answer.

| # | Question | Recommended |
| --- | --- | --- |
| Q1 | **Scope of UX.4** — draw the full Family C set per `019` §6 (incl. C1 dashboard + C9–C12 sessions/security, sub-design `024e`), or trim to the `MILESTONES` UX.4 row subset and leave C1/C9–C12 undesigned? | **Full set per `019`** — otherwise `UX.6`/`M5.1` inherit a documented hole on four built pages; trimming must be logged as a `019` amendment |
| Q2 | **C13 audit viewer** — confirm it belongs to `UX.5` (per the UX.5 milestone row), not this set? | **Yes, `UX.5`** — `024e`/`024f` cross-reference it; `UX.5` draws it with the D-family states |
| Q3 | **C3 user detail** — anchored sections on one page, or `a-tabs` panels? | **Anchored sections** — simpler, print/AT-friendly, one request; `a-tabs` remains an allowed later upgrade without redesign |
| Q4 | **C4 create-user initial credential** — admin-set temporary password + force-change flag (v1), with invite-email as a later flow once the deferred email seam exists? | **Changed (2026-10-20): a config-driven onboarding-flow picker.** The UI lets the admin choose the onboarding flow; the **offered set is resolved from config** — an **org/tenant default** narrowed by an optional **client-level override** (subset-only, `017` §4 D5 / §5 nesting rule), **fail-closed** to the safe default. Each flow renders only where its backing capability exists in v1: **admin-set temporary password now**, **invite email once the delivery seam ships** (substrate **built in S4b** — `034b` §3.7 C11; the invite *flow* stays M5.1's onboarding-picker surface), **passkey-first once `M2.3`** — the UI never offers a flow it cannot complete (a disabled option carries the reason). Needs a new registered **`D017` key** (onboarding-flow set) + the existing `ClientResolve` narrowing helper; recorded as a **G1** dependency. |
| Q5 | **C7 structure** — two-level (roles list → role detail with permissions + assignments, permission catalog as a read-only table), or one flat page? | **Two-level** — matches Keycloak/ZITADEL consoles; a flat page cannot scale past ~20 roles |
| Q6 | **C8 schema editing** — form-based attribute table editor (+ `a-drawer` per attribute), no raw-JSON mode in v1? | **Form-based only** — server-side validation is the only authority (`019` §5.6); a raw JSON box invites paste-borne schema errors |
| Q7 | **C12 client secret** — shown once at creation via `a-secret` (reveal-once), with no secret list afterwards and rotation as a later action? | **Yes** — matches `020b` `a-secret` and OWASP; storing a viewable secret would be the defect |
| Q8 | **C10 rotation semantics** — two separate confirmed actions: **Generate next** (create a staged key) and **Promote next** (make it active, retire the old), pending the `016` §13 active-key invariant decision? | **Yes** — it draws the shipped four-state keystore without pre-empting the decision; the `016` §13 invariant is since **decided (2026-12-01 — `035` §3.1, invariant A)** and the four-state model stands |
| Q9 | **E3 operator tenant actions in v1** — Suspend (reversible) + Activate + view config; **no** delete-tenant in v1? | **Yes** — delete is irreversible cross-tenant data loss; the ladder can add it later without redesign |
| Q10 | **E4 onboarding** — one audited `M5.4` call rendered as a staged progress page (provision → RLS → seeds) with a result summary (slug, region, console URL)? | **Yes** — matches `M5.4`'s "one audited call" Done-when; staged display gives latency honesty (§5.1) |
| Q11 | **C15 import input** — file upload (`a-file-upload`, CSV/JSON), dry-run as the default mode with an explicit opt-in to live? | **Yes** — dry-run-first is `M4.3`'s Done-when; upload is the only v1 input (paste/URL later) |
| Q12 | **C16 evidence bundle** — on-screen summary + framework/retention mapping from the tenant's `017` compliance profile, with the generated bundle offered as a download (`M6.1` builds it)? | **Yes** — the console renders `Effective` compliance config + export status; the bundle format is `M6.1`'s |

*(Each is presented with a recommendation per the design-as-options rule; the user's answers are
recorded here in the same change.)*

---

## 10. Test plan (how the user reviews this design)

There is no code to test; the "done when" is user approval of each wireframe. The review checklist
below makes that approval evidence-based rather than a glance.

| # | Check | Applies to |
| --- | --- | --- |
| V1 | Every page C1–C12, C14–C16 and E1–E6 has a drawn wireframe with named slots and a default state (C13 → `UX.5`) | `024a`–`024g` |
| V2a | Every page draws a **loading** state | all |
| V2b | Every **list** page draws an **empty** state; every page draws an **error** state | §5, all |
| V3 | Every page references only `a-*` components that exist in `020b` §3 **or** the amendments recorded in `022` §9.2 (`a-confirm-dialog`) and §8.3 above (A1 file-upload, A2 operator sign-in variant) | §4, all |
| V4 | Every destructive action uses the §6.2 ladder (typed phrase on irreversible deletes); no destructive button is default-focused | C3, C6, C7, C12, C14, E3 |
| V5 | Every mutating page shows PRG + the `M1.5` idempotency contract and disables **only** the submit button on submit | P3, C5 |
| V6 | The two secret surfaces (C12, C15) use `a-secret` reveal-once and never show a persisted secret | §6.4 |
| V7 | Render-time RBAC posture is stated on every page with controls (forbidden control not rendered; direct POST rejected; PDP-down ⇒ D2) | §6.3 |
| V8 | No wireframe shows real tenant/PII data; all examples on `.example`; no custom-CSS-dependent style on Family E; no step-up modal redrawn | constraint 9, §6.5, §6.2 |

---

## 11. Approval record

| Date | Who | Decision | Evidence |
| --- | --- | --- | --- |
| User review (Status → `APPROVED`) | **user** | **APPROVED** — all open questions answered 2026-10-20; deviations applied to md + HTML companions | chat, 2026-10-20 |

---

## 12. Consequences & rollback

- **Harder:** committing to four shared patterns (P1–P4) means a page that fits none is a finding,
  not a freehand layout — that is the point, but it makes genuinely novel pages (E4's staged
  onboarding, C8's publish flow) carry more up-front specification than a static mockup would.
- **Watch:** the C7/C15/C16/E4 wireframes bind designs that do not exist yet (`M3.1`/`M4`/`M6.1`/
  `M5.4`); if a feeding design lands with a different shape, this set must be amended in the same
  change or `M5.1`/`M5.5` will improvise — the contract-caveat notes are the tripwire.
- **Revert:** wireframes are documentation — nothing in the codebase breaks if a page is redrawn.
  The expensive-to-reverse commitments are the architectural ones (the confirmation ladder, the
  reveal-once rule on the two secret surfaces, the operator-shell isolation posture), which bind
  `M5.1`/`M5.5`.
- **Proof:** realised when `M5.1` renders a console an admin can walk (users → groups → roles →
  schema publish → branding → SCIM dry-run → compliance pack) and `M5.5` renders an operator console
  an operator can walk (tenants → onboarding → health → audit) on the token contract, and the `UX.6`
  handoff spec renders the set without a missing screen.
