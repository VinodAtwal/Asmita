# 025a — Audit log viewer wireframes (UX.5, page C13)

> **Status**: `APPROVED` (user approved 2026-10-20). Self-grill recorded in §7.1; independent `design-critic` round recorded
> 2026-10-19 in the parent (`025` §7.2, APPROVED WITH CHANGES, findings applied); user approval
> pending (only the user flips this).
> **Parent**: [`025-audit-and-states.md`](025-audit-and-states.md) — read §2–§6 first (constraints,
> the shared decisions **S1 row contract · S2 reader · S3 pagination/filters · S4 drawer · S5 error
> channels · S6 copy rules**, the action taxonomy and the attack vectors all live there).
> **Page**: C13 · **Route**: `GET /t/{tenant}/admin/audit` · **Owner**: `M5.1` (data: `M1.7`/`M2.7`/`M3.5`) ·
> **Feeds**: `M5.1`, `M6.1` (C16 consumes the row contract), `UX.4` (C1 consumes it).
> **Research**: `R` = `docs/research/2026-10-16-technical-iam-ui-ia-and-rendering.md` (§8: audit
> logging is a console feature area in ZITADEL-class consoles), `2026-10-17-product-self-service-ux-patterns.md`.

All wireframes are drawn **inside the console shell** (`020c` §3.4: top bar tenant · user menu;
left nav with **Audit** marked current; breadcrumb; content column) and use **tokens only**.
Convention: `+--+` edges, `[ ]` control, `[====]` primary button, `▼` page `<h1>`, `⋯` repeated
row. States are annotations unless the state changes the layout materially (then its own drawing).

---

## 0. Why we're building this

### Problem statement

`019` §5.1 gives C13 a route and nothing else — no columns, no filters, no detail view, no states.
Yet C13 is the surface the `M5` proof gate ends on ("admin … sees it in the audit log") and the
surface a compliance assessor reads first (`NIST 800-63-4` evidence = actor, action, target, time,
correlation — the exact fields nobody has specified how to render). The rows already exist
(`audit.audit_log`, append-only, `M1.7` live; `M2.7`/`M3.5` add session and decision events), but
the *viewer* — and even the read path it stands on (`INSERT`-only grants, no RLS, no index, §3 S2
parent) — has no design, so `M5.1` would improvise the product's most scrutinized screen.

### Value

Freezes the **one row contract** every audit surface renders (C13 list · C1 widget · C16 evidence)
and the **outcome derivation** that turns a raw token into Success/Failed/Denied *before* `M3.5`
decision rows land; fixes a filter model that is **URL-backed and shareable** (an investigator sends
a link, not a screenshot); and specifies all seven of C13's states so a deny, an empty tenant and a
failed fetch each have one correct, accessible rendering. It is the design `M5.1` builds against.

### Criticality & priority

*Product*, part of `UX.5`, **now** — design gate for `M5.1`'s console proof (*Depends* `UX.0` →
*Done when* wireframes + states approved; feeds `5.1`). Blast radius if absent/wrong: audit rows
are **evidence** — a mislabeled outcome or a hidden correlation id weakens every incident review;
a viewer that renders rows without the S2 deny-closed read contract would be the platform's
largest data-exfil surface. Re-litigating columns after `M5.1` ships means re-pointing dashboards,
exports and support tooling. Design-only; parallel-safe with `UX.4`.

---

## C13 — Audit log viewer

`GET /t/{tenant}/admin/audit` · owner `M5.1` · `019` §5.1 C13 · data via `audit.AuditReader` (parent §3 S2)

**Purpose.** One list answering *who changed what, when, was it allowed, and which request did it
belong to* — filterable, deep-linkable, read-only. Deliberately **no mutation affordances anywhere**
(append-only evidence; parent §6.2 vector 6).

### W1 — Default list (toolbar + table + pagination)

```
+---------------------------+------------------------------------------------------------+
| ◧ Acme Corp    Alice R. ▾ | Home › Audit log                                            |
+---------------------------+------------------------------------------------------------+
| Dashboard                 | ▼ Audit log                                                 |
| Users                     | Every change in this tenant — who made it, and when.        |
| Groups                    |                                                            |
| Roles & permissions       | Action [ All actions    ▾ ] Outcome [ All           ▾ ]    |
| Attribute schema          | Resource [ All types    ▾ ] Range [ All time        ▾ ]    |
| Sessions                  | From [ 2026-09-01 ] To [ 2026-10-18 ] [ Apply ]           |
| Security                  | Actor [ contains…________ ] Correlation ID [ exact…______ ] |
| ▸ Audit  (current)        |                                              [Clear filters]|
| Settings                  |                                   [ Download CSV ]         |
| ▸ Audit  (current)        |                                                            |
| Settings                  | Showing 50 most recent events                              |
|                           |                                                            |
|                           | Time             Actor   Action           Resource  Outcome Corr  |
|                           | 2026-10-18 09:41 admin   User created     user·0193… ●Success 0193f2…|
|                           | 2026-10-18 09:38 admin   Member removed   membership·71c… ●Success 5aa40d…|
|                           | 2026-10-18 09:30 web-app Sign-in failed   —          ●Failed  88ab10…|
|                           | 2026-10-17 22:14 admin   Tenant settings updated tenant·… ●Success 7f02aa…|
|                           | ⋯                                                           |
|                           |                                                   ◂  Older ▸ |
+---------------------------+------------------------------------------------------------+
```

**Slots.** `Title` "Audit log" + support line · `Toolbar` (`a-table-toolbar`, a **GET form**, parent
S3: Action grouped `a-select` · Outcome `a-select` · Resource type `a-select` · Range presets
`a-select` (**default All time**) · **custom From/To range** — two `a-input date` fields
(amendment **A4**) + `Apply`, validated `From ≤ To` with future dates rejected · Actor `a-input
search` · Correlation ID `a-input search` · `Download CSV` secondary `a-button` (parent S3/Q5:
streams the filtered set from the audit reader; same RBAC/PEP + payload allowlist; the export is
itself audited) · `Clear filters` ghost
`a-button`, rendered only when a non-default filter is active) · `CountLine` (`role=status`,
"Showing 50 most recent events" / "12 events match your filters") · `Table` (`a-table` data
variant, `<caption>Read-only audit events, newest first</caption>`) · `Pager` (`a-pagination`
`◂ Newer` / `Older ▸`, `nav[aria-label="Audit pages"]`) · `LiveRegion` (always-present polite
`role=status`, parent `022` C5 precedent).

**Column contract (parent §3 S1 — binding, also rendered by C1's widget and C16).**

| Column | Source | Rendering |
| --- | --- | --- |
| **Time** | `occurred_at` | `<a>` → `?entry=<id>` (opens W2's drawer; works with JS off as the same drawer-on-load). UTC absolute, `<time datetime>`; header is a sort `<button>` with `aria-sort` (newest-first default). |
| **Actor** | `actor` | raw id, `a-code inline` (today `admin` / `web-app`) — no name resolution (parent Q6). |
| **Action** | `action` | human label ("User created"); raw token shown in the drawer; **unknown tokens render verbatim** (parent §4). |
| **Resource** | `payload.resource_type` + `payload.resource_id` | `type·short-id`; full id in drawer; links to C3/C6 only when render-RBAC allows. |
| **Outcome** | derived (parent S1 rule) | `a-badge` with text — `Success` neutral · `Failed` danger · `Denied` danger (colour never alone, 1.4.1). |
| **Corr** | `corr_id` | truncated monospace (`0193f2…`), full value + copy in the drawer. |

**Machine behaviour.** Any toolbar change → `hx-get` the results region with the serialized filter
set, `hx-push-url` (URL = shareable state, parent S3); server derives outcome **once** in the
reader, tenant-binds `ListQuery` from verified `TenantCtx`, and returns `NextCursor`. A malformed
filter value (e.g. `outcome=maybe`) → **400 region error (W6)**, never a silently empty list (an
empty result must mean "genuinely nothing matched", parent F4). `Limit` defaults 50, caps 100; a
cursor from a different filter set is ignored → page 1.

**States (V1).**

| State | Drawing |
| --- | --- |
| loading | **W3** — `a-skeleton` rows, `aria-busy` on the region, skeleton `aria-hidden`; results announced once on swap (parent §3 S5, D8). |
| empty (no data) | **W4** — fresh tenant, zero rows ever: `a-empty-state`, heading + body, **no CTA** (amendment A2). |
| empty (no results) | **W5** — filters matched nothing: distinct heading + `Clear filters` primary. |
| error | **W6** — region error: `a-alert danger` + `Retry`, shell/nav stay usable (parent §3 S5). |
| forbidden | **W7** — direct URL without permission (or PDP deny/down): full-page `a-inline-error 403` (parent S6; `025b` owns the copy table, W1 there). |

**Accessibility.** One `<h1>`; `caption` + `th scope` + `aria-sort`; Time link's accessible name is
"Entry: User created, 09:41 UTC" (link purpose in context, 2.4.4); toolbar keeps focus across the
swap (`020b` `a-table-toolbar`); ≥24×24 row links and pager targets (2.5.8); result count and
"Entry opened/closed" announced politely; outcome text always present (1.4.1); no horizontal scroll
at 48rem (Corr column drops below Time into the drawer — hidden columns are drawer-only, not lost).

**Notes.** No export button (parent Q5 — C16 owns evidence export). No live auto-refresh in v1
(audit tailing implies a push channel that does not exist; refresh = reload, which preserves URL
state). No column chooser (fixed six-field contract; a chooser is UI debt before the second
consumer exists).

---

### W2 — Detail drawer open (`?entry=<id>`)

```
+---------------------------+------------------------------------------------------------+
| ◧ Acme Corp    Alice R. ▾ | Home › Audit log                                    [scrim]|
+---------------------------+---------------------------------------+--------------------+
| …toolbar (dimmed)…        | Time  Actor  Action  Resource  Outcome | Entry details [Close]|
|                           | 2026-10-18 09:41 admin  User created… |                    |
| 2026-10-18 09:41 ▸ (here) | 2026-10-18 09:38 admin  Member removed | 18 Oct 2026 09:41:07|
| 2026-10-18 09:38          | 2026-10-18 09:30 web-app Sign-in failed|  UTC (12 min ago)  |
| 2026-10-18 09:30          | ⋯                                     |                    |
|                           |                                       | Actor     admin     |
|                           |                                       | Action    User created
|                           |                                       |           user.create|
|                           |                                       | Resource  user       |
|                           |                                       |           0193f2a1-… |
|                           |                                       |           (open → C3)|
|                           |                                       | Outcome   ● Success  |
|                           |                                       | Correlation          |
|                           |                                       | 0193f2a1… [copy]     |
|                           |                                       | Show all 4 events for |
|                           |                                       |  this request →       |
|                           |                                       | Operation 88ab10…[copy]|
|                           |                                       | Payload               |
|                           |                                       | { "action":           |
|                           |                                       |   "user.create", … }  |
|                           |                                       |          [Close]      |
+---------------------------+---------------------------------------+--------------------+
```

**Drawer contract (parent §3 S4).** `a-drawer` right slide-over, `role=dialog aria-modal`, focus
trapped, **Esc closes**, focus returns to the originating Time link; visible **Close** `a-button`
in the header *and* footer (Esc alone is not discoverable). Fields, in order: Time (absolute UTC +
muted relative) · Actor (`a-code`) · Action (label + raw token `a-code block`) · Resource
(`type` + full id + `a-link` to C3/C6 when permitted) · Outcome (`a-badge`) · Correlation id
(`a-code copy-chip` + link that applies the corr filter → W1 with `?corr=…`, "Show all N events for
this request") · Operation id (`a-code copy-chip`) · Payload (allowlisted JSON only, `a-code block`;
non-allowlisted keys render `"<redacted>"` — parent S1). Deep-link load: `GET …/audit?entry=<id>`
server-renders list + open drawer (no JS required).

---

### W3 — Loading (region swap)

```
| Time             Actor   Action        Resource  Outcome Corr  |
| ▓▓▓▓▓▓▓▓▓▓▓▓    ▓▓▓▓    ▓▓▓▓▓▓▓▓▓▓    ▓▓▓▓▓▓    ▓▓▓▓    ▓▓▓▓  |  ← a-skeleton rows (aria-hidden)
| ▓▓▓▓▓▓▓▓▓▓▓▓    ▓▓▓▓    ▓▓▓▓▓▓▓▓▓▓    ▓▓▓▓▓▓    ▓▓▓▓    ▓▓▓▓  |     container aria-busy="true"
| ▓▓▓▓▓▓▓▓▓▓▓▓    ▓▓▓▓    ▓▓▓▓▓▓▓▓▓▓    ▓▓▓▓▓▓    ▓▓▓▓    ▓▓▓▓  |     6 rows ≈ page size rhythm
| …                                                             |
```

Skeleton mirrors the **column rhythm** (6 rows), lives inside the table container, and is never
announced; the polite `LiveRegion` announces "Loading events…" once and "50 events, newest first"
after the swap (parent §3 S5/D8; full-page first paint needs no skeleton — server render returns
complete HTML, parent constraint 1).

---

### W4 — Empty, no data yet (fresh tenant)

```
|                                                            |
|         ┌─────────────────────────────────────┐            |
|         │      ▣  (empty-state mark)         │            |
|         │   No audit events yet              │            |
|         │   Events appear here as soon as    │            |
|         │   someone changes this tenant.     │            |
|         └─────────────────────────────────────┘            |
|         (no primary action — amendment A2)                 |
```

`a-empty-state` heading "No audit events yet" + body; **no CTA** (nothing the admin can do *here*
creates an audit row meaningfully — amendment A2, parent §8). Toolbar stays visible but **disabled
only for `Clear filters` absence** — filters are at defaults, so no `Clear` renders (W1 rule).

---

### W5 — Empty, no results after filtering

```
| Action [ user.delete  ▾ ] Outcome [ Denied ▾ ] [Clear filters] |
|                                                            |
|         ┌─────────────────────────────────────┐            |
|         │ No audit events match these filters │            |
|         │ Widen the range or clear the        │            |
|         │ filters to see everything.          │            |
|         │              [==== Clear filters ==] │            |
|         └─────────────────────────────────────┘            |
```

Distinct heading from W4 (**never** "No audit events yet" when rows exist — that lies to an
investigator); heading/body follow `025b` §3's no-results template verbatim (one copy, two
renderings); `Clear filters` is the primary action; count line reads "0 events match your
filters". Layout identical to W4 otherwise (same `a-empty-state`, same region) so the swap does not
jump.

---

### W6 — Region error (the fetch failed inside a working page)

```
| Action [ …▾ ] …                                   [Clear filters]|
| ┌──────────────────────────────────────────────────────────┐    |
| │ ⚠  We couldn't load events.        [Try again]           │    |  ← a-alert danger, role=alert
| │    Check your connection and try again. Your filters are  │    |
| │    kept.                                                  │    |
| └──────────────────────────────────────────────────────────┘    |
| Time  Actor  Action …   (previous rows remain visible)          |
```

`a-alert danger` + retry `a-button` (parent §3 S5 — the **region** channel; never a full page,
which would destroy context); filters and prior rows stay in place; announced assertively
(`role=alert`). Trigger class: reader error, 5xx from the fragment endpoint, network failure.

---

### W7 — Forbidden (403: direct URL, no permission, or PDP deny/down)

```
+---------------------------+------------------------------------------------------------+
| ◧ Acme Corp    Alice R. ▾ |                                                            |
+---------------------------+------------------------------------------------------------+
| ▼ You don't have access to this page                                   |
|                                                                       |
| Your account can't view audit events. Ask a tenant administrator      |
| to grant you access, or go back where you came from.                  |
|                                                                       |
| [==== Go to dashboard ====]   [ Go to your account ]                  |
|                                                                       |
| Request ID  0193f2a1-88ab-10c4-…  [copy]                              |
+---------------------------+------------------------------------------------------------+
```

Renders **inside the console shell** (tenant resolved; nav still shows, Audit not marked as
readable — render-time RBAC). Copy is `025b` §3's binding 403 table; Request-ID chip per parent
S6/F7. A PDP deny **and** a PDP timeout both land here — a deny must never render as W4/W5
(an empty list would be forgeable by an outage; parent P7, `025b` §4).

---

## 6. Standards & attack vectors

See parent §6 — this page binds: **2.4.4/4.1.2** (Time link accessible name), **2.4.11** (drawer
does not obscure the focused row; focus returns on close), **1.3.1/4.1.3** (`caption`/`th`/
`aria-sort`/`role=status` counts), **1.4.1** (badge text), **2.5.8** (row/pager targets), **1.4.3**
(contrast at token level). Vectors 1 (cross-tenant read → S2 deny-closed reader), 4 (XSS via rows →
escaping + payload allowlist), 5 (render ≠ enforcement → server re-check per request), 6 (no
mutation affordance) are the page-level manifestations; W7 is where vector 5 becomes visible.

---

## 7. Grilling record

### 7.1 Self-grill (round 1 — `design-grill`, agent, 2026-10-18)

| # | Answer |
| --- | --- |
| 0 | Extensiveness: 7 drawn states, exact column/filter/pager/drawer contracts, S2 reader signature referenced with defaults pinned (parent F4), binding copy cross-refed to `025b` §3, V-plan below. |
| 0b | Seams: consumes `audit.AuditReader` (parent S2) + `020b` components; **sealed**: no column chooser, no live tail, no actor-name resolver (each rejected with cost in the notes — Q6). Export (Q5) and custom dates (Q4) **are** in v1 per the 2026-10-20 user decisions (reader streaming method + `a-input date` amendment A4). |
| 1 | Goal: approved C13 wireframes + contracts. Non-goal: any code/API. Interface: row contract (parent S1) + `AuditReader`. Touches: this doc only. |
| 2 | Alternatives: drawer vs detail page vs inline expand (parent S4); presets vs custom dates (Q4 **→ presets + custom range**, 2026-10-20; `a-input date` amendment A4); verbatim+label vs label-only action display (chosen: label primary, token in drawer — a support engineer greps tokens, an admin reads labels); no-export vs CSV (Q5 **→ Download CSV on C13**, 2026-10-20, streaming the reader with the same allowlist). |
| 3 | 10×: unbounded rows → keyset + (tenant,time) index (parent S3); unindexed `actor` substring is the documented v1 cost (parent S3 cost note). |
| 4 | Contracts: none new in UX.5 (reader is design-level Go; OpenAPI is `M5.2`'s later call). |
| 5 | Nothing immutable touched; zero mutation UI (drawings show none). |
| 6 | No new rows; `ListQuery.TenantID` from verified `TenantCtx` only. |
| 7 | PEP = `M3.3` route guard; PDP deny/timeout ⇒ W7 403, never W4/W5 empty (forgeability rule). |
| 8 | PII: allowlisted payload render; raw actor ids; fictional data in all drawings. |
| 9 | No other module's DB — reader is `audit`'s own seam. |
| 10 | n/a read path; rows shown were written in-tx (M1.7). |
| 11 | No new `go.mod`; templates → `libs/ui` when built. |
| 12 | SPI: one-provider reader, registry explicitly not built (rule 10). |
| 13 | No dependencies. |
| 14 | Minimal diff: this doc + its `.html`. |
| 15 | Verify: V1–V7 below + parent V-suite; rollback = docs only. |
| 16 | Serves `UX.5` (*wireframes approved; feeds 5.1*). |
| 17 | Buildable from doc alone: yes — columns, filter semantics, URL model, drawer focus contract, all 7 states and their copy are fixed; `M5.1`'s own task design covers htmx/i18n wiring. |

**Findings (round 1):** none blocking. Two notes applied while drawing: (n1) the horizontal-scroll
rule for narrow viewports (Corr column collapses to drawer-only) added to W1 a11y; (n2) malformed-
filter → 400 region error pinned in W1 machine behaviour (parent F4's list-error edge).

**Verdict (round 1): APPROVED WITH CHANGES (applied)** — the drawing pass satisfied V1/V2; no
further self-findings. Independent critic + user review pending.

### 7.2 Independent critic (`design-critic`)

> **Pending** — umbrella §7.2 round covers the set.

---

## 8. Open questions & recorded decisions

Inherits parent §8 (Q1–Q7, amendments A1/A2) — none reopened here. Page-local decisions recorded:
**D-a1** action cell = human label with raw token drawer-side · **D-a2** no export/refresh/column
chooser in v1 (costs stated in Notes; Q5 covers export) · **D-a3** corr column truncates in the
list, full value + copy + filter-link only in the drawer · **D-a4** narrow-viewport behavior: Corr
(and then Resource) move into the drawer before the table scrolls horizontally.

---

## 9. Test plan (how the user reviews this design)

| ID | Assertion |
| --- | --- |
| V1 | W1–W7 exist and each is a **boxed console-shell drawing** (not a bullet list). |
| V2 | W1's columns = the six S1 fields, in order (Time · Actor · Action · Resource · Outcome · Corr). |
| V3 | W3/W4/W5/W6 each state a distinct, non-interchangeable heading (no-data ≠ no-results; W6 ≠ W7). |
| V4 | Every component named exists in `020b` §3 (or amendment A2); no component invented. |
| V5 | W2's drawer lists all eight field groups incl. allowlisted payload + both copy-chips + the corr filter link. |
| V6 | Filter change → URL change → Back restores the exact result set (S3), stated in W1. |
| V7 | W7's 403 copy is byte-identical to `025b` §3's 403 row (one copy table, two renderings). |
| V8 | No mutation control appears in any drawing; no real tenant/PII in any example value. |

---

## 10. Approval record

| Round | Who | Verdict | Date |
| --- | --- | --- | --- |
| 1 — self-grill | agent | APPROVED WITH CHANGES (n1/n2 applied) | 2026-10-18 |
| 2 — independent critic | pending | — | — |
| User review (Status → `APPROVED`) | **user** | **APPROVED** | 2026-10-20 |

---

## 11. Consequences & rollback

Docs-only (parent §11): this file + `025a.html`. Downstream commitments: `M5.1` builds exactly
this page (route, toolbar, URL model, drawer, states); C1/C16 consume S1 unvaried (parent F6);
rollback = delete the file; decisions revisited only through parent Q1–Q7.
