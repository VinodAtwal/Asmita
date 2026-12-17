# 025 — Audit viewer & shared states (UX.5) — umbrella & shared contract

> **Status**: `APPROVED` (user approved 2026-10-20). Self-grill round 1 recorded in §7.1; independent `design-critic` round
> recorded 2026-10-19 in §7.2 (APPROVED WITH CHANGES, findings 1–9 applied); user approval
> pending (only the user flips this to `APPROVED`).
> **Task**: `UX.5` · *Depends* `UX.0` → *Done when* wireframes + states approved; feeds `5.1`.
> **Sub-designs**: [`025a-audit-viewer.md`](025a-audit-viewer.md) (page C13) ·
> [`025b-error-empty-loading-states.md`](025b-error-empty-loading-states.md) (Family D — D2–D8).
> **Read first**: `019` §5.1 (page inventory), §5.2 (tenant rules), §5.6 (page conventions) ·
> `020b` (component inventory) · `020c` (shells) · `021` §5 / `022` §5 (the state-triad precedent).

---

## 0. Why we're building this

### Problem statement

Two surfaces that every admin and every support engineer touches have no wireframe.

**C13 (audit log viewer)** is the only way to answer "who changed what, when, and was it allowed?"
— yet `019` §5.1 leaves it a bare `GET /t/{tenant}/admin/audit` row with no interaction model, no
column contract, no filter model and no state drawing. The data exists (`audit.audit_log`,
append-only, `M1.7` rows; `M2.7`/`M3.5` will add session and decision events), but **no read path
exists at all** today: `tenant_app` holds `INSERT` only (`modules/audit/migrations/000002`), the
table has no RLS policy and no query index — so the page would otherwise be designed by accident
against an API nobody specified.

**Family D (D2–D8)** — 403, 404, 429, 500, unknown-tenant, empty and loading — is the set of
states every page in every family falls into, and `019` §5.1 assigns **all seven** to `UX.5`.
`021`/`022` drew their auth/account state triads; the full-page error states and the *list* empty/
loading/error states (console lists C2/C5/C9/C13/C15 and beyond) were never drawn. Without a
shared contract, `M5.1` improvises seven different 404s and every list page ships a bare empty
table.

### Value

Fixes the audit **row render contract** (time · actor · action · resource · outcome · correlation
id) once, so C13, the C1 dashboard's "recent audit" widget and the compliance surface C16 all
render one append-only row the same way; pins the **outcome derivation rule** (how a row becomes
Success / Failed / Denied) before `M3.5` writes decision rows; and specifies the seven Family-D
states as *shared components* so `M5.1` (console), `M2.5` (auth) and `M5.5` (operator) render one
consistent, WCAG 2.2 AA, anti-enumeration error surface instead of seven. It is the design input
`M5.1` builds C13 and every list page against.

### Criticality & priority

*Product*, part of `UX.5`, **now** — the design gate for the console proof gate (`M5`'s "admin
manages users/groups/roles/attribute schema in the UI and sees it in the audit log"). Blast radius
if absent/wrong: an audit viewer is the surface a **compliance assessor and a breach investigator**
read first — a row that hides the correlation id or mislabels a denied decision is an
evidence-quality defect; an audit viewer without a deny-closed read contract is a **cross-tenant
data-exfil surface** (the table has no RLS today); and seven improvised error pages are the classic
enumeration + inconsistency defect class (404 must never reveal whether a tenant slug exists,
`019` §5.2). **Task id + Depends → Done when:** `UX.5` · `UX.0` → *wireframes + states approved;
feeds 5.1*. Design-only; parallel-safe with `UX.4` (`024*`) and the M1–M4 backend tracks.

---

## 1. Scope

### 1.1 In scope

- **`025a`** — page **C13 audit log viewer**: the audit row render contract, toolbar filters,
  pagination, the detail drawer, and its seven drawn states (default, drawer open, loading, empty
  (no data), empty (no results), region error, 403). Includes the shared-row contract that **C1**
  "recent audit" and **C16** compliance consume (their own wireframes belong to `UX.4`/`M6.1`).
- **`025b`** — **Family D, D2–D8**: full-page 403 / 404 / 429 / 500 / unknown-tenant, plus the
  shared **list states** D7 (empty, two variants) and D8 (loading + region error), drawn once with
  a binding copy + a11y contract and an application matrix across families.
- The **shared decisions** in §3 that both sub-designs are bound by, the audit **taxonomy** (§4)
  and the **D-family matrix** (§5).

### 1.2 Out of scope (explicitly deferred)

- **D1 (401 → redirect)** — no render by definition; owned by platform + `M2.5` (`019` §5.1);
  documented in §5 only.
- **C1 dashboard, C15 provisioning, C16 compliance** pages — `UX.4` / `M6.1` draw them; they
  consume §3/S1 (row contract) and `025b` states.
- **Any code, template, CSS, API or migration** — design-only (grill answer 14). The backend work
  C13 needs (reader seam, RLS, SELECT grant, index) is *specified* here as a contract-level gap
  (§3 S2, Q1) and owned by `M5.1` + the `audit` module task, not built by `UX.5`.
- **CSV export on C13** — v1 ships a **"Download CSV"** on C13's toolbar streaming from the **same `audit` reader seam** (S2), applying the **same RBAC/PEP and the same payload allowlist** (no redaction bypass), with the export action itself audited (Q5, changed 2026-10-20).
- **Custom date-range pickers** — v1 ships presets **plus a custom From/To range** (Q4, changed 2026-10-20); the range uses a new **`a-input` `date` variant**, recorded as **amendment A4** (§8), not invented inside the wireframe.

---

## 2. Constraints (inherited — none may be re-litigated here)

1. **Render stack** = server-rendered `html/template` + HTMX, strict CSP, no SPA/no build step
   (`020` S1/S6; ADR `003`). States swap as htmx fragments or plain GETs; **no JS is required for
   any state drawn here** (progressive enhancement — a no-JS request returns the complete page).
2. **Components exist or are amended on purpose.** Wireframes use `020b` §3 components as-is;
   every needed change is an explicit, recorded amendment (precedent: `a-confirm-dialog`, `022`
   §9.2 F4). Never invent a component inside a wireframe (020b constraint 4).
3. **Tokens only — no custom CSS** in any drawn state; tenant branding is the Layer-1 token swap
   proved at `020a`/`020c` (branding never restyles a security control, `019` §5.7).
4. **Shells are fixed** by `020c`: auth (A), account (B), console (C), operator (E). Family D is
   *rendered by whichever module serves the host page, in that host's shell* (`019` §5.1) — except
   D6, where the tenant is unknown **or suspended** and no tenant shell exists (§5); that one bare
   chrome is recorded as **amendment A3** (§8), not invented in a wireframe. **Suspended-tenant
   (Q7, changed 2026-10-20):** a distinct **"workspace suspended"** state is rendered *only* to a
   caller holding a **verified session bound to that tenant** (tenant id from the verified
   session/token, never request input — STRUCTURE rule 4); every other caller (unauthenticated or
   cross-tenant) still gets a **uniform 404**, so the page never confirms a tenant's existence
   (`019` §5.2 intact).
5. **Render-time RBAC** hides what a principal cannot use; the server re-checks on every request
   (`019` §5.6). A PDP that is down or times out ⇒ **deny** (STRUCTURE rule 7) ⇒ 403, never a
   degraded render.
6. **Errors are plain-language and actionable**, always offering the next step (retry / recovery /
   route back) — `019` §5.6. **Red is reserved for genuine faults** (`021` §5.3); a failed sign-in
   attempt is amber/neutral, an *expected* outcome.
7. **Anti-enumeration is binding**: a 404 never reveals whether a slug/route/resource exists
   (`019` §5.2); copy differs never between "unknown" and "forbidden-that-you-must-not-know".
8. **No PII in URLs/logs** beyond the tenant slug; fictional example data only in wireframes
   (STRUCTURE rule 7). `audit_log.payload` is metadata-only (`013` §3.5) — but the renderer does
   not *trust* that alone (§3 S1 payload rule).
9. **Audit rows are append-only forever** (trigger `audit_deny_mutation`, `audit` `000001`);
   C13 is strictly a read surface (grill answer 5).
10. **WCAG 2.2 AA** throughout (targets ≥24×24, focus visible and not obscured, status messages
    announced, colour never the only signal — `020b` §5).

---

## 3. Shared decisions (S1–S6 — binding on `025a`/`025b`)

### S1 — The audit row render contract (how one row renders)

Every audit row — C13's table, C1's *recent activity* widget, C16/E6's evidence rows — renders
**this same row contract**, read from the same `audit_log` row: C13 and C16 render **all six
fields**; C1's widget renders the sanctioned **subset** *time · actor · action* exactly as drawn in
`024a` C1 (a subset of this contract, never a different shape — reconciled with `024` §6.6's "never
a second audit query shape", which means one query shape, one reader):

| UI field | Column / source | Rendering rule |
| --- | --- | --- |
| **Time** | `occurred_at` | Primary cell is a **link** to the entry (`?entry=<id>`; opens the drawer — S4). Absolute UTC `2026-10-18 09:41:07 UTC` (`<time datetime>`); relative ("12 min ago") only as secondary muted text in the drawer. Sorting: newest-first default; the Time header is a `<button>` that toggles oldest-first (`?order=asc`) and back, with `aria-sort` tracking the current direction (`020b` `a-table`); the reader serves both directions (S2 `OldestFirst`) and a cursor encoded for the other direction is stale → first page (S3). |
| **Actor** | `actor` | Raw actor id, monospace (`a-code inline`), no name resolution in v1 (no cross-module lookup — Q6). Today literal `"admin"`; later a user/service id. Never an email (PII-free rows). |
| **Action** | `action` | Cell shows the **human label** ("User created"); the raw token (`user.create`) renders in the drawer as `a-code block`. Unknown/unmapped tokens render **verbatim** — the UI never blanks an action (forward-compat with `M2.7`/`M3.5` vocabulary, §4). |
| **Resource** | **type**: `payload.resource_type`, else §4's action-prefix map, else *unresolved*; **id**: `payload.resource_id`, else `audit_log.subject` | `type·id` pair, e.g. `user · 0193f2…`; when the type does not resolve the cell renders `—` (a bare id with no type is not a resource — the drawer still shows the full id); id is `a-code inline` truncated with full value in the drawer. When the type resolves to a console page the principal may read (user → C3, group → C6), the id is an `a-link` (render-time RBAC; server re-checks). **Amendment (`036e`):** `authz.decision.*` rows carry a **permission name** as `resource_id` (e.g. `user.write`) — an id no console page serves — so their Resource cell renders the type·id pair as **plain code, never an `a-link`** (otherwise S1's link rule would produce a dead link at `M5.1`). |
| **Outcome** | **derived** — see the rule below | `a-badge`: `Success` (neutral), `Failed` (danger), `Denied` (danger) — **text label always present** (1.4.1; `020b` `a-badge`). |
| **Correlation id** | `corr_id` | Compact truncated monospace (`0193f2…`) in a `Correlation` column; full value + copy-chip (`a-code copy-chip`) in the drawer, where it is also a **link** ("Show all 4 events for this request") that applies the corr-id filter. |

**Outcome derivation rule (binding; no schema change in UX.5):**

1. If `payload.outcome` is present and ∈ {`success`,`failure`,`denied`} → use it verbatim.
2. Else split `action` on `.` and take the last segment:
   - contains/equals a **failure token** ∈ {`failed`, `error`, `rejected`} → **Failed**;
   - contains/equals a **deny token** ∈ {`deny`, `denied`, `detected`, `blocked`} → **Denied**;
   - otherwise → **Success**.
3. The renderer **never** invents a fourth state and never shows a blank outcome.

> **M3.5 upgrade taken (`036e`, 2026-12-16 — Q2/Q4(a) of `036e`):** `audit_log.outcome` is now a
> **NOT NULL + CHECK column** (migration `000005_audit_outcome`, backfilled, indexed by
> `(tenant_id, outcome, occurred_at DESC)`). The reader (`AuditEntryView.Outcome`) **selects the
> column directly**; the three-step rule above remains the **write-time** derivation every store
> INSERT applies (`modules/audit` `insertAuditRow`/`deriveOutcome`), so rows written before the
> column and rows written by any module agree byte-for-byte. The renderer never re-derives.

*Options for how outcome is obtained* (grill answer 2):

| # | Option | Cost |
| --- | --- | --- |
| **A (recommended)** | **Derive by rule + payload override** (above) | Zero schema change; rule documented for every writer (`M2.7`, `M3.5` set `payload.outcome` when the token cannot carry it). Risk: a writer with an odd token renders Success — mitigated by the payload override and §4's writer note. |
| B | **`outcome` NOT NULL column** in `audit_log` + backfill + writer enforcement | Cleanest and indexable (filter cost in S3), but it is an `audit`-module migration + a writer-contract change across three modules *before* `UX.5` can be drawn against it — wrong task boundary. Recommended as the **`M3.5` upgrade** (Q2). |
| C | No outcome rendering at all (raw action only) | Rejects the `UX.5`/*Done-when* requirement ("outcome" is named in the task) and forces every reader to parse tokens. |

**Payload rendering (defense in depth).** The drawer renders payload as JSON using an
**allowlisted key set** — `action`, `resource_type`, `resource_id`, `outcome`, `reason`,
`policy_version`, **`session_id`**, **`withheld`** — escaped by `html/template`; any other key renders as `"…": "<redacted>"`.
*(`session_id` added deliberately by `036e` C7/Q8 = b: the optional live-session id on
`authz.decision.*` rows — a server-minted opaque id, never a credential in render, and the only
audit payload key that is a session identifier. `withheld` added deliberately by `036d` §5/Q2(a):
the attribute **names** a `user.read` row redacted — names only by contract, never values, so the
compliance screen shows exactly which fields were withheld without carrying the data itself.)*
*Rationale:* `013` §3.5 promises metadata-only payloads, but `M2.7`/`M3.5` writers are not shipped
yet; an allowlist keeps a future writer's stray PII from landing in a compliance screen (options:
allowlist vs trust-the-writer vs raw-for-privileged — Q3, recommended: allowlist). **Consequence
stated plainly (critic finding 8): today's live `authn.*` rows render their payload fully
redacted** — `authn.token.issued`'s `{scopes, amr, grant}` and `authn.client.auth_failed`'s `{}`
all fall outside the allowlist — and that is **deliberate in v1** (Q3 chose the allowlist over
trusting the writer); §4 records the payload keys each action actually carries, and a key starts
rendering only when it is deliberately added to the allowlist there.

### S2 — Where C13's data comes from (the read-path contract)

`019` §5.1: Family C pages are served by the **console surface (`M5.1`)**, which calls modules via
their `contract` interfaces and **never** their stores (module boundaries). So:

- **Consumer:** `M5.1` console surface, route `GET /t/{tenant}/admin/audit` (+ the HTMX fragment
  variant of the same path).
- **Provider:** the `audit` module, which owns `audit.*`. It must expose a **read seam** in
  `modules/audit/contract` (design-level, consumer-defined — signatures finalized by the owning
  backend task, precedent `022` N2):

```go
// modules/audit/contract — design-level contract (UX.5 §3/S2; built by M5.1 + audit task, Q1)
type AuditReader interface {
    // ListEntries returns one keyset page in the direction ListQuery asks for
    // (newest first by default, oldest first when OldestFirst is set), tenant-
    // scoped by the verified TenantCtx (never by request input — STRUCTURE rule 4).
    ListEntries(ctx context.Context, q ListQuery) (ListResult, error)
}
type ListQuery struct {
    TenantID     string    // from verified session/TenantCtx only
    Action       string    // "" = all; exact token match (select filter)
    Actor        string    // "" = all; case-insensitive substring
    ResourceType string    // "" = all; payload->>'resource_type' only (S3)
    Outcome      string    // "" = all; success|failure|denied (derived server-side)
    CorrID       string    // "" = all; exact match
    From, To     time.Time // zero From = no lower bound; zero To = no upper bound;
                           // From > To is swapped by the reader (grill F4 — no error)
    OldestFirst  bool      // false = newest first (keyset occurred_at DESC, id DESC),
                           // true = oldest first (occurred_at ASC, id ASC) — the ?order=asc
                           // toggle. The cursor encodes its direction; a cursor decoded
                           // against the current direction is stale → ignored → first page.
    Cursor       string    // opaque keyset; "" = first page of the current direction
    Limit        int       // default 50, max 100 (0 → 50, >100 → 100)
}
type ListResult struct {
    Entries    []AuditEntryView
    NextCursor string // "" = no further pages
    HasAny     bool   // true when the tenant's log holds ANY row — a tenant-bound
                      // SELECT EXISTS with no time or filter bound; gates the no-data
                      // empty state (025a W4) so a narrow range never lies (critic 3)
}
type AuditEntryView struct {
    ID           string
    OccurredAt   time.Time
    Actor        string
    Action       string
    ResourceType string // payload->>'resource_type', else S1's action-prefix fallback,
                         // else "" → the UI renders "—"
    ResourceID   string // payload.resource_id, else audit_log.subject, else ""
    CorrID       string
    OpID         string
    Outcome      string          // derived by S1 rule (server-side)
    Payload      json.RawMessage // stored bytes; UI renders the S1 allowlist
}
```

- **Backend gap (this is the finding to carry into `M5.1`/audit — Q1):** today there is **no**
  `SELECT` grant for `tenant_app` (`audit` migration `000002` grants `INSERT` only), **no RLS
  policy** on `audit.audit_log` (unlike every `directory`/`authn` table), and **no index** for
  `(tenant_id, occurred_at DESC)` or the filter columns. A read path therefore needs, in the same
  change: `ALTER TABLE audit.audit_log ENABLE/FORCE ROW LEVEL SECURITY` + a `tenant_app` policy,
  `GRANT SELECT`, the reader seam above, and `CREATE INDEX IF NOT EXISTS audit_log_tenant_time_idx
  ON audit_log (tenant_id, occurred_at DESC, id DESC)` (+ optional expression indexes for
  `resource_type`). **Deny-closed:** no policy/grant ⇒ no rows render (the viewer shows the D8
  region-error state, never an unscoped read).
- **Rejected alternative:** the console reading `audit.audit_log` directly ("it's just a table") —
  hard no (STRUCTURE rule 2, one owner per store).

### S3 — Pagination & filter model (deep audit lists are unbounded)

- **Keyset cursor, newest-first by default (`?order=asc` reverses it — S1/S2 `OldestFirst`), fixed
  page size 50 (max 100).** Footer shows
  `Older ▸` / `◂ Newer` (`a-pagination`, `nav[aria-label="Audit pages"]`) and a muted
  `Showing 50 most recent events` — **no total count** (a `COUNT(*)` over an append-only log grows
  without bound and answers a question nobody asks; `ListResult.HasAny` is a single tenant-bound
  `EXISTS` that gates the empty state instead — critic finding 3).
- **Alternatives:** offset page numbers (rejected: unstable under an append-only log that only
  grows — rows shift between requests; needs COUNT), infinite scroll (rejected: unreachable by
  keyboard/AT, no shareable position), load-more button (rejected: buries older evidence behind N
  clicks with no *Previous*).
- **Filters are URL-backed** (`?action=…&outcome=…&actor=…&corr=…&range=7d&cursor=…`): the toolbar
  is a plain **`GET` form**; control changes submit via `hx-get` on the results region with
  `hx-push-url`, so a filtered view is shareable, bookmarkable and back-button-correct without any
  client state. Changing any filter **resets the cursor** (a cursor from another filter set is
  ignored → first page of the new result), and a cursor encoded for the opposite order direction is
  ignored the same way (F4 — a stale cursor never errors, it lands on page 1).
- **Filter set (v1):** Action (grouped `a-select`: Directory / Authentication / Authorization /
  Settings, plus `All actions`), Outcome (`All / Success / Failed / Denied`), Resource type
  (`All / user / group / membership / attribute_schema / tenant / role / permission /
  assignment` — §4's display-label→token map;
  `session`/`token` appear only once `023` fixes their tokens, and `schema`/`settings` are dropped
  because no writer emits them), Actor (`a-input search`, "contains"), Correlation ID
  (`a-input search`, exact), Time range (**presets**: `Last 24 hours / 7 days / 30 days / 90 days /
  All time`, default **All time** — Q4, critic finding 3) **plus a custom range** in v1 (Q4,
  changed 2026-10-20): two `a-input date` fields **From / To** + an **Apply** button (amendment
  **A4**, `020b` §3.2), validated `From ≤ To` with future dates rejected; an invalid range fails
  closed with the S5 error channel, never a silently-empty list. + `Clear filters` (ghost button,
  visible only when a non-default filter is active). Active filters are visible in the controls
  themselves — no second chip row in v1. The Resource-type filter matches
  `payload->>'resource_type'` **only**: a row whose type came from §4's action-prefix fallback has
  no payload token and is therefore returned only under `All types` (documented v1 cost).
- **Cost note for the owning task:** `resource_type` lives in `payload` JSONB (unindexed) — v1
  accepts a sequential scan within the (tenant, time) index bounds; an expression index is the
  documented follow-up if the filter is hot.

### S4 — The detail surface: a deep-linkable drawer, not a page

The entry link (`?entry=<id>`) opens the entry in **`a-drawer`** (right slide-over, `020b` §3.4 —
already shipped for editors, used read-only here). The drawer is `role=dialog aria-modal`, focus
trapped, **Esc closes** and restores focus to the row link; closing (or a hard reload without
`?entry=`) returns to the identical list position because list state lives in the URL (S3), not in
JS.

*Alternatives:* (b) a separate detail page `…/audit/{id}` — fully linkable and no modal, but
duplicates the shell/chrome and loses list context on every back; (c) inline row expansion — no
URL, not linkable, keyboard-hostile. **Drawer chosen** — it preserves the list (the investigator's
context), shares one URL, and needs no new component.

The drawer's fields: Time (absolute UTC + relative) · Actor · Action (raw token `a-code` + label) ·
Resource (type/id, deep link) · Outcome badge · Correlation id (copy-chip + "show all events for
this request" link) · Op id (copy-chip) · Payload (S1 allowlist JSON, `a-code block`) · a plain
"Close" `a-button` (visible control — Esc alone is not discoverable).

### S5 — Three error channels, fixed once (`025b` §2, mirrored from `021` §5.3/`022` §5.3)

| Channel | Component | Used for |
| --- | --- | --- |
| **Page** (full-page, HTTP status rendered) | `a-inline-error` variants `403/404/500/offline` + **`429` (amendment A1)** | D2–D6 — heading + plain-language body + recovery actions (+ request-id chip where §5 allows). |
| **Region** (an HTMX-swapped area failed) | `a-alert danger` + a retry `a-button` that **re-issues the failed results URL** (`hx-get` to the same URL for htmx; for no-JS the control is a plain `GET` link to it — server-rendered either way, finding 6) | D8's error half — a table/filter fetch that failed *inside* a working page; the shell and nav stay usable; announced `role=alert`. |
| **Form** | `a-form-summary` | Auth/self-service form errors — **already drawn by `021`/`022`**; never redrawn here (cross-reference only). |

A full-page state is rendered **only when the request as a whole failed** (status code known); a
region failure never degrades to a full page (it would destroy the user's context and re-fetch the
shell).

**One exception to the region channel (finding 6): a malformed filter value** (a hand-edited or
stale URL — the plain GET, no-JS path) renders the **full-page 400 defensive branch** with its own
copy (`025b` §3: *That link isn't valid*), never the region error's connection words and never a
silently empty list (an empty result must mean "genuinely nothing matched"). UI-generated URLs
cannot produce it; it exists as the defensive branch for a URL someone edits by hand.

### S6 — Copy & safety rules for every drawn state

- **One sentence of what happened + one sentence of what to do** (`019` §5.6). Headings ≤ 6 words.
- **Red only for genuine faults** (`500`, region error); `403`/`429` are neutral/amber; `404` is
  neutral (a wrong address is not a system failure).
- **404 copy is uniform** — same heading/body whether a route, a tenant slug (D6) or a resource is
  unknown (anti-enumeration, §2.7). No "tenant", "slug" or resource names in 404/403 copy. **The
  one sanctioned exception is D6s** (suspended tenant, Q7): a distinct "workspace suspended"
  message **only** for a caller holding a verified session bound to that tenant — who already
  knows the tenant exists — so it is not an enumeration oracle; everyone else gets the uniform
  D6 404.
- **500 shows a Request ID** (`corr_id`, `a-code copy-chip`) with "quote this if you contact
  support" — the `D005` correlation contract made user-visible. **403 shows it too** (support
  investigates denials). 404/429/D6 do not (nothing to investigate).
- **500 never shows** stack traces, SQL, driver text, tenant internals or dependency names.
- `5xx` bodies are identical for the same failure class (no variance = no oracle).

---

## 4. Audit action taxonomy (what C13 will contain — the vocabulary the filters/labels bind to)

Writers today + approved upcoming vocabulary (current writers: `directory` `httpapi`,
`authn` `opstorage`, `authz` `httpapi` (M3.1), **`gateway` PEP since M3.5 `036e`**; upcoming:
`023` §5.5 sessions/tokens):

| Domain | Actions (raw token) | Human label | Derived outcome |
| --- | --- | --- | --- |
| Directory | `user.create` / `user.update` / `user.delete` | User created / updated / deleted | Success |
| | `user.read` (M3.4, `036d` §3.5) | User read | **Denied** (payload override `outcome:"denied"` — the row's evidence is the withheld attributes; one row per rendered user that withholds ≥1 key) |
| | `group.create` / `group.update` / `group.delete` | Group created / updated / deleted | Success |
| | `membership.add` / `membership.revoke` | Member added / removed | Success |
| Settings | `attribute_schema.publish` / `tenant_config.update` | Attribute schema published / Tenant settings updated | Success |
| AuthN (`M2.1` live) | `authn.token.issued` / `authn.token.revoked` | Access token issued / revoked | Success |
| | `authn.client.auth_failed` | Sign-in failed | **Failed** (token `failed`) |
| AuthN (`023`, upcoming) | `authn.session.created` / `.ended` / `.revoked` | Session created / ended / revoked | Success |
| | `authn.session.create_failed` | Sign-in attempt failed | **Failed** |
| | `authn.token.refresh_rotated` / `.policy_clamped` | Refresh token rotated / Token issued with clamped policy | Success |
| | `authn.token.reuse_detected` | Reused token detected | **Denied** (token `detected`) |
| | `authn.grant.revoked` / `authn.logout.delivered` / `.skipped{reason}` / `.delivery_failed` | App access revoked / Sign-out delivered / skipped / Sign-out delivery failed | Success / Success / **Failed** |
| AuthZ (`M3.1` live) | `authz.role.create` / `authz.role.update` / `authz.role.delete` | Role created / updated / deleted | Success |
| | `authz.permission.granted` / `authz.permission.revoked` | Permission granted / revoked | Success |
| | `authz.assignment.added` / `authz.assignment.removed` | Role assignment added / removed | Success |
| AuthZ (`M3.5` **finalized in `036e`**) | `authz.decision.allow` / `authz.decision.deny` (tokens fixed by `036e` §3.3, `036` Q-U3(b)) | Access allowed / Access denied | Success / **Denied** |

**Rules bound by this taxonomy:** (a) the label map is *display data* — an unmapped token renders
verbatim (S1); (b) **every new writer must follow `<domain>.<entity>.<event>` with a last segment
that falls out of the S1 rule**, or set `payload.outcome` explicitly — this note goes to `M2.7`
and `M3.5` writers (grill answer 4); (c) the Action filter's option list is generated from this
same map at render time (no second vocabulary); (d) **outcome is derived server-side** (the list
query filters on it) so the rule is implemented once, in the reader — not re-parsed per row by the
template. The `M2.7` login-taxonomy rows this snapshot predates live in **§4b** (design `034b`
§3.2 — they are part of the same map, not a second one).

### 4.1 Resource-type vocabulary (the `Resource` filter's options + S1's fallback)

**Display label → payload token** (the only vocabulary the Resource-type filter and the drawings
use — critic finding 2):

| Display label | `resource_type` token | Status |
| --- | --- | --- |
| User | `user` | live (`directory`) |
| Group | `group` | live (`directory`) |
| Membership | `membership` | live (`directory`) |
| Attribute schema | `attribute_schema` | live (`directory`) |
| Tenant | `tenant` | live (`directory` tenant config) |
| Role | `role` | live (`authz`, M3.1 `036a` §3.7) |
| Permission | `permission` | live (`authz`, M3.1) |
| Assignment | `assignment` | live (`authz`, M3.1 — `resource_id` is the **role** uuid; the principal is `principal_type`/`principal_id` metadata) |
| Session | `session` | **hidden from the filter until `023` fixes the token** |
| Token | `token` | **hidden until `023`** |

`schema` and `settings` are **not options** — no writer emits them (the real tokens are
`attribute_schema` and `tenant`); the filter options in S3 are generated from this table, and
drawings render these tokens (`025a` W1).

**S1's type fallback (when `payload.resource_type` is absent):** derive from the action prefix —
`user.*` → `user` · `group.*` → `group` · `membership.*` → `membership` · `attribute_schema.*` →
`attribute_schema` · `tenant_config.*` → `tenant`. Every other token (`authn.*`, `authz.*`,
unknown) derives **no** type → the Resource cell renders `—` (the drawer still shows the id).
The **id** itself is `payload.resource_id`, else `audit_log.subject`, else nothing.

### 4.2 Payload keys per action (what each writer actually stores)

| Action | Payload keys present today |
| --- | --- |
| `authn.token.issued` | `scopes`, `amr`, `grant` — metadata, no secrets |
| `authn.client.auth_failed` | none — the payload is `{}` |
| `authn.login.succeeded` | `client_id`, `amr`, `aal`, `acr` — metadata, no token or identifier (M2.7 `034b` §3.1) |
| `authn.login.failed` | `reason` (+ `attempts?`, `identifier_fp?` — a 12-hex fingerprint, allowlisted for render per §4b; `""` ⇒ the key is omitted) |
| directory / settings actions | `resource_type` (and the id in `payload.resource_id` or `audit_log.subject`, per S1) |
| `authz.*` catalog actions (M3.1, `036a` §3.7) | `resource_type` + `resource_id` (both mandatory — authz rows are audit-only with no `subject`) + per-action metadata: `name`, `description`, `permissions`, `old_name?`, `changed`, pre-delete counts / `role`, `permission` / `principal_type`, `principal_id` — ids, names and counts only, never PII |
| `authz.decision.allow` / `authz.decision.deny` (M3.5, `036e` §3.3) | `resource_type` + `resource_id` (**a permission name**, e.g. `user.write` — plain code in S1's Resource cell, never an `a-link`) + `reason` (PDP token: `granted` / `no_matching_grant` / `pdp_timeout` / …) + `policy_version?` (absent when the PDP did not read one) + `session_id?` (Q8 = b — only when the principal carries a live session id; **absent, never `""`**); `outcome` is the **column** (S1 note above), not a payload key. No principal PII, no permission descriptions, never the session cookie in any other field |
| `user.read` (M3.4, `036d` §3.5) | `resource_type` (`user`) + `resource_id` (the user id) + `outcome` (**`denied`** — here `outcome` IS a payload key: it is the S1 override the row's outcome derives from) + `withheld` (the redacted attribute **names**, sorted — names only, never values; allowlisted for render per S1). Actor = the resolved principal's subject. Fires only when ≥1 key was withheld; a nil Decider (every suite but the visibility proofs) writes nothing |

This table documents what is *stored*; S1's allowlist still governs what is *rendered*, so in v1
live `authn.*` drawers show `"…": "<redacted>"` for every key — deliberate (Q3). A key starts
rendering only by being deliberately added to S1's allowlist, and that decision is recorded in
this table (critic finding 8).

### 4b. `M2.7` login-taxonomy label amendment (design `034b` §3.2 — Q-B7)

§4's snapshot (2026-10-16) predates the `M2.7` authN writers. This appendix is the label +
outcome amendment `034b` §3.2 commits to (Q-B7=A): label rows for every action that snapshot
predates, bound by the **same four rules** as §4 — unmapped tokens still render verbatim (S1),
outcome is still derived by the last-segment rule unless `payload.outcome` overrides it, the
Action filter's option list is generated from §4 ∪ §4b, and outcome stays server-side. The three
sign-in failure rows are grouped under the human label **"Sign-in failed"** — the method detail
stays in `payload.reason`.

| Action | Human label | Derived outcome |
| --- | --- | --- |
| `authn.session.step_up` | Step-up verified | Success |
| `authn.session.logout` | Signed out | Success |
| `authn.session.revoke_denied` | Session revoke denied | **Denied** |
| `authn.consent.denied` | Consent denied | **Denied** |
| `authn.mfa.enrolled` / `.verified` / `.removed` | MFA enrolled / verified / removed | Success |
| `authn.mfa.backup_codes_issued` / `.remember_device_issued` / `.remember_device_used` | Backup codes issued / remember device issued / remember device used | Success |
| `authn.webauthn.registered` / `.authenticated` / `.removed` / `.renamed` | Passkey registered / used / removed / renamed | Success |
| `authn.webauthn.registration_failed` | Passkey registration failed | **Failed** |
| `authn.webauthn.clone_warning` | Passkey clone warning | Success — a *successful* auth carrying a security note (in `payload.reason`) |
| `authn.webauthn.authentication_failed` | **Sign-in failed** | **Failed** |
| `authn.saml.login_succeeded` / `.algorithm_opt_in` / `.idp_config_changed` | SAML sign-in succeeded / SAML algorithm opted in / SAML IdP config changed | Success |
| `authn.saml.login_failed` | **Sign-in failed** | **Failed** |
| `authn.saml.idp_initiated_denied` | IdP-initiated sign-in denied | **Denied** |
| `authn.saml.relay_state_replayed` | Relay state replayed | **Denied** (⚠️ `payload.outcome:"denied"` — Q-B10) |
| `authn.recovery.requested` | Recovery requested | **Failure** (⚠️ `payload.outcome:"failure"` — Q-B10) |
| `authn.recovery.code_issued` / `.reset` / `.revoked_all` | Recovery code issued / password reset / all sessions revoked | Success |
| `authn.recovery.code_rejected` | Recovery code rejected | **Failed** |
| `authn.recovery.reset_abandoned` | Password reset abandoned | Success — neutral/expected outcome (§2) |
| `authn.recovery.rate_limited` | Recovery rate limited | **Failure** (⚠️ `payload.outcome:"failure"` — Q-B10; new action) |
| `authn.account.identifier_added` / `.identifier_applied` / `.password_changed` | Identifier added / applied / password changed | Success |
| `authn.login.succeeded` | Sign-in succeeded | Success |
| `authn.login.failed` | **Sign-in failed** | **Failed** |

**Payload keys (§4.2 gains):** `authn.login.succeeded` → `client_id`, `amr`, `aal`, `acr`;
`authn.login.failed` → `reason`, `attempts?`, `identifier_fp?`. **Render-allowlist row
(Q-B9=A):** `identifier_fp` joins the allowlisted key set — a 12-hex `notify.Fingerprint` of the
submitted identifier, never the identifier itself (SH-D3) — so credential-stuffing runs stay
attributable in the viewer after `authn.auth_requests` purges; `""` ⇒ the key is omitted from
the payload entirely. **⚠️ rows are payload additions only** — no action renamed, no shipped
payload changed otherwise (Q-B10); each is recorded in `034b` §8.

---

## 5. Family D matrix (what `025b` draws, and where each state renders)

| # | State | Trigger | HTTP | Rendered by / shell | Drawn |
| --- | --- | --- | --- | --- | --- |
| D1 | Unauthenticated | any `yes`/`admin` page without a session | 303 → A1 (`login?next=…`) | no render (platform + `M2.5`) | no (documented) |
| D2 | Forbidden | admin route without permission; **PDP deny/down** | 403 | serving module, host shell (console for C-pages) | ✓ `025b` W1 |
| D3 | Not found | unknown route **on a resolved tenant** | 404 | serving module, host shell | ✓ `025b` W2 |
| D4 | Rate-limited / lockout | auth attempt throttling, gateway rate limit | 429 | auth surface: **in-flow panel** replacing the form (`a-inline-error 429`); API: JSON problem doc, not a page | ✓ `025b` W3 (auth-surface drawing) |
| D5 | Server error | unhandled failure | 500 | serving module; host shell if tenant resolved, else bare | ✓ `025b` W4 |
| D6 | Unknown tenant | `/t/{unknown}/…` | 404 | **no tenant shell exists** → bare chrome (§8 A3: default theme, product header only) (§3 S6 uniform copy) | ✓ `025b` W5 |
| D6s | **Suspended tenant** (Q7, changed 2026-10-20) | `/t/{suspended}/…` **with a verified session bound to that tenant** | 404 | bare chrome (A3); distinct **"workspace suspended"** message + a non-identifying support line, **no data/nav**; every other caller (unauthenticated / cross-tenant) → D6 uniform 404 | ✓ `025b` W5b |
| D7 | Empty list | list page, zero rows (two variants: *no data yet* / *no results*) | 200 | host shell; `a-empty-state` | ✓ `025b` W6–W7 |
| D8 | Loading / region error | HTMX fragment pending / failed | 200 / 5xx | host shell; `a-skeleton` rows / `a-alert` + retry | ✓ `025b` W8–W9 |

**D6 vs D3 (the distinction that matters):** `/t/{unknown}/…` → D6 404 rendered **without any
tenant shell or branding** (nothing is known about the tenant), whereas `/t/{known}/bogus` → D3 404
**inside the console shell** (tenant resolved, route unknown). Both show the *same uniform copy*
(§3 S6) — only the chrome differs. **D6 vs D6s (Q7, changed 2026-10-20):** an unknown slug is always
a uniform D6 404; a **suspended** slug is a distinct **D6s** page **only** for a caller holding a
verified session bound to that tenant — so the suspended page never confirms a tenant's existence
to anyone who isn't already inside it (`019` §5.2 upheld). Both D6 and D6s use the A3 bare chrome
and the same HTTP status; D6s offers no data/nav, only the message + a non-identifying support line.

---

## 6. Standards & attack vectors

### 6.1 Standards adherence (what the wireframes must satisfy)

| Standard | Requirement | Where it binds |
| --- | --- | --- |
| WCAG 2.2 AA 2.4.4 / 4.1.2 | link purpose in context; `a-link` on the Time cell carries an accessible name | `025a` W1/S1 |
| WCAG 2.2 AA 2.4.11 / 2.4.7 | focus not obscured by the drawer; focus visible on the `a-table-toolbar` across swaps | `025a` W2, S3/S4 |
| WCAG 2.2 AA 1.3.1 / 4.1.3 | `a-table` semantics (`caption`, `th scope`, `aria-sort`); filter result counts announced (`role=status`) | `025a`, `025b` W8 |
| WCAG 2.2 AA 3.3.1 / 4.1.3 | full-page errors: heading focused on arrival, `role=alert` | `025b` §3 |
| WCAG 2.2 AA 1.4.1 | outcome/`Failed`/`Denied` never colour-only (`a-badge` text) | S1 |
| WCAG 2.2 AA 2.5.8 | ≥24×24 for row links, pagination, retry buttons (`020b` §5) | both |
| WCAG 2.2 AA 1.4.3 / 1.4.11 | contrast of badge/ghost-button states at token level (`020a` §6.1) | both |
| OWASP ASVS 5.0 (logging / error handling) | no internals in 5xx; correlation id surfaced; no PII in payload render | §3 S1/S6 |
| `019` §5.2 tenant rules | path tenant ≠ session → 403; unknown slug → 404; no existence reveal | §5, `025b` |
| CSP Level 3 (strict, `020` S6) | drawer/HTMX fragments carry no inline script; copy uses the nonce'd helper | both |
| NIST SP 800-63-4 (audit evidence) | every row carries actor, action, target, time, correlation — the evidence unit | §3 S1 |

### 6.2 Attack vectors this design defends against

| # | Vector | Control in this design |
| --- | --- | --- |
| 1 | **Cross-tenant audit read** (the table has no RLS and no SELECT guard today) | §3 S2: reader goes through the `audit` contract with `TenantCtx`-bound `ListQuery`; RLS + policy + `NOBYPASSRLS` are a precondition of the backend task; no policy ⇒ no rows (deny-closed), rendered as the D8 region error |
| 2 | **Tenant-slug enumeration** via D6 copy or timing | §3 S6 + constraint 4: **unknown** slugs → uniform D6 404, default theme; the **suspended** D6s page is shown **only** to a caller with a verified session bound to that tenant, so no unauthenticated/cross-tenant caller can distinguish suspended from unknown (`019` §5.2) |
| 3 | **Error-detail oracles** (SQL/driver text/stack in 500) | §3 S6: fixed 500 body per failure class; only `corr_id` exposed |
| 4 | **XSS through audit rows** (a crafted actor/resource id, or a future writer's payload PII) | `html/template` escaping everywhere; S1 payload **allowlist** render; raw tokens shown as `a-code`, never as HTML |
| 5 | **Render ≠ enforcement** — a hidden control or a stale drawer URL | §2.5: server re-checks on every list/detail request; PDP deny/down ⇒ 403 (D2), never a partial list |
| 6 | **Evidence tampering expectations** — an admin expects "delete event" | C13 exposes **no** mutation affordance (append-only trigger is the backstop, grill answer 5) |
| 7 | **Leaking a correlation id into third-party requests** | the copy-chip clears to clipboard per `020b` `a-code`; no outbound link renders next to a full corr id |
| 8 | **Loading-state confusion** (announcing skeletons, blocking AT) | `025b` W8: skeletons `aria-hidden`, container `aria-busy`, results announced once after swap |

---

## 7. Grilling record

### 7.1 Self-grill (round 1 — `design-grill`, agent, 2026-10-18)

Run against the three-doc set as drafted (umbrella + `025a` + `025b`). Wireframe design-only, so
the DB/event/OpenAPI answers stay *none/contract-level*; the substance is §0 extensiveness,
§0b seams and the drawn states.

**Answers 0–17:**

| # | Answer |
| --- | --- |
| 0 | **Extensiveness.** Why-preamble ✓ (problem/value/criticality + task id/restated *Depends → Done when*). Every decision carries alternatives with cost (S1 outcome A/B/C, S3 pagination ×3, S4 detail ×3, `025b` D6 copy ×2, Q1–Q7). Contracts are design-level but exact (S2's full Go reader signature, index/RLS/grant list). Drawn: C13's 7 states (`025a` W1–W7), Family D's 9 drawings (`025b` W1–W9), binding copy tables, an application matrix, enumerated V1–V12 test plans. |
| 0b | **Seams.** One **new contract seam**: `audit.AuditReader` (consumer `M5.1`) — interface + module-provided default (the `audit` store), no registry needed (one provider, one consumer today — rule 10 satisfied by *not* building a registry; explicitly sealed). Everything else is **consumed**: components from `020b`, shells from `020c`, branding from `020a`, RBAC from `M3.3`, taxonomy writers from `M2.7`/`M3.5`. Amendments recorded, not invented in a wireframe: **A1** (`a-inline-error` + `429` variant) and **A2** (`a-empty-state` action optional). |
| 1 | **Restate.** Goal: approved wireframes for C13 + Family D states with the shared row/outcome/copy contracts. Non-goal: building any page, API, migration or component. Main interface: `025a` row contract (S1) + `audit.AuditReader` (S2, design-level). Touches: design docs only (+ recorded `020b` amendments). Extension surface: *writers* extend the taxonomy (§4 rule); the reader has one default (`audit` store); UI extension = new filters (URL-backed, additive). |
| 2 | **Alternatives.** Outcome: **A derive + payload override** (chosen) vs B outcome column (→ `M3.5` upgrade, Q2) vs C no outcome (rejects *Done when*). Pagination: **keyset cursor** vs offset+COUNT (unstable append-only) vs infinite scroll (AT-hostile). Detail: **drawer+URL** vs detail page (loses context) vs inline expand (unshareable). Layout of `025`: **umbrella + 2 sub-designs** (AGENTS/`020`/`022` precedent) vs monolith. Empty states: **two variants** (no-data vs no-results) vs one generic empty. |
| 3 | **10× break.** Audit rows grow without bound — keyset pagination + `(tenant_id, occurred_at DESC, id DESC)` index is the designed answer; the break point is the **Action/Actor filters at 10⁸ rows** (unindexed substring actor) — documented as a v1 accepted cost + follow-up index (S3 cost note). Template cost is 1 shell region + 9 drawings, not per-row state. |
| 4 | **Contracts.** Events: **none** (read-only). OpenAPI: **none** in UX.5 (the reader is Go-consumer-defined; `M5.2` may expose it later). DB: **none** in UX.5 — but S2 *specifies* the backend precondition (RLS policy + `GRANT SELECT` + index) as the owning task's change; §4 issues a **writer convention note** to `M2.7`/`M3.5` (last-segment rule or `payload.outcome`). Taxonomy tokens are display data, versioned by §4, not event subjects. |
| 5 | **Immutability.** Nothing non-append-only touched; C13 renders `audit_log` through a reader with **zero mutation affordances** (vector 6). `audit_deny_mutation` remains the backstop. |
| 6 | **New rows:** none (design-only). The reader's `ListQuery` carries `TenantID` from verified `TenantCtx` only (STRUCTURE rule 4), and S2 makes RLS a precondition — so future rows/queries are tenant-bound by construction. |
| 7 | **PEP/PDP.** Route guarded by the `M3.3` PEP; PDP decides `audit:read`-class permission per `D017`/RBAC; **deny or timeout ⇒ 403 (D2)**, never a partial list or an empty list that reads as "no events" (an empty list must not be forgeable by a deny — `025b` §4 binds this). Render-time nav hiding is display-only (§2.5). |
| 8 | **Secrets/PII.** Rows are metadata-only by contract (`013` §3.5) and the renderer adds an allowlist (S1); no tokens/secrets ever enter `payload` (writers' rule, `M2.7` §7.11 precedent). Fictional data only in drawings (no real tenant/PII anywhere — STRUCTURE rule 7). Actor ids are not resolved to emails (Q6). |
| 9 | **Other DBs:** no — C13 reads via `audit`'s own contract; the console never opens an `audit.*` query itself (S2). |
| 10 | **Tx + outbox:** n/a (read path). The rows being *read* were written in-tx by `M1.7`/`M2.7` — C13 shows committed, in-tx-consistent facts only (a row appears with its event, never half-written). |
| 11 | **`go.mod` layout:** no new module; the reader interface lands in the existing `modules/audit/contract`; templates (when built) go to the approved `libs/ui` (`020` §0c). |
| 12 | **SPI:** no registry (one provider, one consumer — explicitly not built, rule 10). The only seam is `AuditReader` (0b). Sealed: no pluggable per-tenant audit renderer, no configurable outcome taxonomy in v1 (§4 is fixed display data; a second consumer would justify extraction). |
| 13 | **Dependencies:** none (stdlib + `libs/ui` + existing components). |
| 14 | **Minimal diff:** three `.md` + three `.html` companions. No code, no CSS, no migration (grill answer 14). |
| 15 | **Verify/rollback.** V1–V12 test plan (§9-ish of each sub-design) + `UX.6` consolidates; rollback = docs only. The expensive-to-reverse commitments are the **URL-backed filter model** (S3), the **row contract** (S1) and the **uniform-404 copy** (S6) — they bind `M5.1`/`M2.5`/`M5.5`. |
| 16 | Serves **`UX.5`** — *wireframes + states approved; feeds 5.1*. |
| 17 | **Buildable from the doc alone?** Yes for the *design* deliverable (every state drawn, copy fixed, contracts signed). The `M5.1` implementer still needs their own task design for htmx wiring/i18n — correctly out of scope. Residual improvisation eliminated here: outcome derivation (S1), reader shape + backend precondition (S2), filter/pagination/URL semantics (S3), drawer focus contract (S4), which channel each failure uses (S5), copy per state (`025b` §3). |

**Findings (round 1) → applied in the same change:**

| ID | Finding | Fix |
| --- | --- | --- |
| **F1** | `020b` §3.4 lists `a-inline-error` variants as `403/404/500/offline` — **D4 (429) has no variant**, yet `025b` W3 draws it | **Amendment A1** recorded (§8): add `429` to `a-inline-error` variants; W3 annotated as an amendment consumer (same precedent as `a-confirm-dialog`) |
| **F2** | `a-empty-state` is specified as "heading + primary action" — **audit and some lists have no primary action** (D7 no-data variant) | **Amendment A2** recorded (§8): action is **optional**; no-data empty states render heading + body, and the no-results variant carries `Clear filters` |
| **F3** | S1 derives outcome from tokens, but **§4's future writers could silently break it** (e.g. `M3.5` choosing `decision.deny` vs `authz.decision.deny`) | §4 rule (b) now **binds writers**: last segment must fall out of S1 or set `payload.outcome`; note issued to `M2.7`/`M3.5` as a cross-task commitment (grill answer 4) |
| **F4** | S2 states the backend gap but the **default-value/edge cases of `ListQuery`** were unspecified (empty cursor, `Limit=0`, cursor from an old filter set, `To` < `From`) | S3/S2 now pin: `Limit` 0→50, >100→100; stale cursor ignored → first page (also a wrong-direction cursor, critic 4); `From > To` → swapped and zero-`To` = no upper bound (in S2's comments, critic 5); unknown filter value → **400 full-page defensive branch with its own copy (`025b` §3), not an empty list** (empty must never be forgeable, P7; channel corrected by critic 6) |
| **F5** | D4's API half was named ("JSON problem doc") but never specified — a spec without a shape invites improvisation | `025b` §3 W3 pins the response as `application/problem+json` (`type: about:blank`, `status: 429`, `title`, `Retry-After` echoed) — **no new OpenAPI in UX.5**, shape owned by `M5.2`/gateway |
| **F6** | The C1/C16 consumers of S1 were named in §1.1 but no hand-off was stated — `UX.4` might draw a *different* recent-activity row | §3 S1 now says explicitly: **C16/E6 render all six fields; C1 renders the sanctioned subset (time · actor · action) per `024a` C1** — a subset, never a divergent shape; `UX.4`/`M6.1` consume this contract |
| **F7** | S6 allows a request-id chip on 403 "support investigates denials" but §5's matrix and `025b` W1 must agree | `025b` W1 draws the chip; §5 D2 row links it; states with no investigative value (404/429/D6) explicitly excluded |

**Verdict (round 1): APPROVED WITH CHANGES** — F1–F7 required, all additive (two recorded
`020b` amendments, contract edge cases, copy/cross-ref alignment); no architectural change. The
changed parts re-grill; the independent `design-critic` round then runs before user review.

**Re-grill (round 1b, same session):** F1 (A1), F2 (A2), F3 (§4(b)), F4 (S2/S3 edge cases), F5
(`025b` W3 problem-doc shape), F6 (S1 consumer note), F7 (W1 chip) applied; re-checked against the
drawn wireframes — **no new findings** (two-round exit rule for the self pass is satisfied).

### 7.2 Independent critic (`design-critic`, generator ≠ evaluator)

**Independent design-critic round (2026-10-19): verdict APPROVED WITH CHANGES; findings 1–9
applied same day; Status stays DRAFT pending user review.**

Reviewed cold against `AGENTS.md`, `MILESTONES.md` (UX.5 row), `019` §5.1, `020b`/`020c`, the peer
`024*` set and the **live code** (`modules/audit/migrations`, `modules/audit/contract`,
`modules/authn/internal/opstorage/`); nine findings, quote-backed.

| # | Finding (severity) | Disposition |
| --- | --- | --- |
| **1** | Resource column had no defined source when the payload lacks `resource_type`/`resource_id` — which is every live `authn` row (`025a` drew `client·web`, a shape no writer produces) | **Applied** — S1 pins the fallback (type: payload → §4.1 action-prefix map → unresolved renders `—`; id: `payload.resource_id` → `audit_log.subject`); `AuditEntryView.ResourceType/ResourceID` comments state the source; `025a` W1 drawing corrected (`client·web` → `—`) |
| **2** | Resource-type filter vocabulary ≠ written tokens: `schema`/`settings` match nothing, `membership` had no option; drawings used `member·`/`setting·` | **Applied** — §4.1 gains the display-label→token map (User→`user`, Group→`group`, Membership→`membership`, Attribute schema→`attribute_schema`, Tenant→`tenant`; `session`/`token` hidden until `023`); S3's options rebound to it; W1 drawings use the tokens; the filter is documented as payload-only |
| **3** | Default `range=7d` let W4 render "No audit events yet" over a tenant whose newest event is 8 days old | **Applied** — default range is now **All time** (S3, Q4, `025a` W1 drawing); W4 additionally gated on the reader's `ListResult.HasAny` (S2, `025a` W4, `025b` §5.0) |
| **4** | Time header drawn as a working sort control `ListQuery` could not serve (no order parameter, no reversed-keyset semantics) | **Applied** — `ListQuery.OldestFirst` with pinned reversed keyset (`occurred_at ASC, id ASC`), direction-encoded cursor (wrong direction → page 1), header toggles `?order=asc` with `aria-sort` tracking it (S1/S2/S3, `025a` column contract) |
| **5** | F4 asserted `From > To` → swapped and zero-`To` semantics that S2 never stated | **Applied** — S2's `ListQuery` comments now state both edge cases (zero `To` = no upper bound; `From > To` swapped; `Limit` bounds restated), so F4's claim is true of the contract text |
| **6** | Retry mechanics unspecified, and the malformed-filter 400 borrowed W6's connection copy for a hand-edited URL | **Applied** — retry pinned as server-rendered `a-button` carrying `hx-get` to the same results URL (no-JS: plain GET link) in S5, `025a` W6, `025b` §3/W9; malformed filter is a documented **full-page 400 branch** with its own copy in `025b` §3/§4; F4's row corrected to name it |
| **7** | D6's bare chrome was a fifth shell not in `020c`'s inventory and not recorded as an amendment | **Applied** — **amendment A3** recorded (§8): bare default-theme chrome (product header + content, no nav, no tenant name/branding), used only by D6; referenced from constraint 4, §5 and `025b` |
| **8** | §4 listed no payload keys, so every live `authn.token.issued` drawer renders 100 % `<redacted>` unacknowledged | **Applied** — §4.2 records the per-action payload keys (`authn.token.issued` → `scopes`, `amr`, `grant`; `authn.client.auth_failed` → `{}`) and S1 states the fully-redacted v1 render is deliberate (Q3), naming where a key is deliberately allowlisted |
| **9** | The no-results template differed byte-wise between `025b` §3 and §5.0 ("clear the filters" vs "clear them") | **Applied** — §5.0's template is now byte-identical to §3's |

---

## 8. Open questions & recorded decisions

**Amendments recorded here (binding; landed in the owning doc's next edit):**

| ID | Amendment | Precedent |
| --- | --- | --- |
| **A1** | `020b` §3.4: `a-inline-error` gains a **`429`** variant (heading + plain-language wait copy + optional retry; used by D4) | `a-confirm-dialog` (`022` §9.2 F4) |
| **A2** | `020b` §3.3: `a-empty-state`'s primary action is **optional** (heading + body may stand alone — audit D7 no-data) | — |
| **A3** | `020c` §3: a **bare chrome** variant — default tokens, product header (logo + product name) only, no nav, no tenant name, no tenant branding — used by **D6** (unknown tenant) **and D6s** (suspended tenant), recorded here per critic finding 7 | — |
| **A4** | `020b` §3.2: `a-input` gains a **`date`** variant (`type="date"`; min/max; UTC day semantics; a11y label contract) — used by C13's custom From/To range (Q4, changed 2026-10-20) | `a-inline-error` + `429` (**A1**); `a-confirm-dialog` (`022` §9.2 F4) |

**Open questions for the user (each carries a recommended answer):**

| Q | Question | Recommended answer |
| --- | --- | --- |
| **Q1** | **Who builds the audit read path?** C13 cannot exist without reader + RLS + `GRANT SELECT` + index (§3 S2) — none exist today. Split as `M5.1` (page) consumes an `audit`-module contract task? Or fold the reader into `M5.1` (it owns the console, but the store is `audit`'s — STRUCTURE rule 2 says the store owner exposes the seam)? | **Store owner exposes**: add the reader seam + RLS/grant/index to the `audit` module under **`M5.1`'s design** (one owner per store; console stays a consumer). `UX.5` does not build it — recorded as a `M5.1` scope note. |
| **Q2** | **Outcome column now or derived?** S1 recommends derive + payload override (no migration in UX.5); an `outcome` column is cleaner but an `audit`-module migration + backfill + three writers. | **Derive now (S1-A)**; take the `outcome` column as an **`M3.5` upgrade** together with decision-audit rows (it becomes indexed + authoritative when allow/deny becomes evidence). |
| **Q3** | **Payload render:** allowlist keys (recommended, defense-in-depth) vs trust `013`'s metadata-only promise vs raw-for-privileged? | **Allowlist** (S1) — a future `M2.7`/`M3.5` writer cannot leak PII onto a compliance screen; cost = occasionally showing `"<redacted>"` for a useful debug key (add keys deliberately via §4.2 — which also records that live `authn.*` rows render redacted in v1, critic finding 8). |
| **Q4** | **Time-range control:** presets only (recommended — `a-input` has no `date` variant) vs presets + custom range (needs a new `a-input date` variant + `020b` amendment)? | **Changed (2026-10-20): presets + custom range.** v1 ships the presets (24h/7d/30d/90d/All time, **default All time** — unchanged, critic finding 3) **plus a custom From/To range** as **two `a-input date` fields + Apply** (amendment **A4**): validated `From ≤ To`, future dates rejected, invalid range fails closed via S5. |
| **Q5** | **Export on C13?** A "Download CSV" button is one line on the wireframe but the export API is `M6.1`/C16 territory. | **Changed (2026-10-20): "Download CSV" on C13 in v1.** It **streams from the same `audit` reader seam** (S2), applies the **same RBAC/PEP** as the page and the **same payload allowlist** (S1 — no redaction bypass), and the **export action is itself audited** (append-only). Recorded as an **`M5.1` scope note**: the reader gains a streaming CSV method. (C16/`M6.1` still owns the *evidence bundle*.) |
| **Q6** | **Actor display:** raw actor id (recommended — no cross-module lookup) vs resolve actor → display name via `directory` (extra contract + latency + a privacy question)? | **Raw id in v1** (`a-code`); name resolution is a `M5.1` enhancement if support tickets show it is needed — resolving would add a directory dependency to every audit row render. |
| **Q7** | **Suspended-tenant messaging on D6:** uniform 404 (recommended — `019` §5.2, zero enumeration) vs "this workspace is suspended" for a verified session of that tenant? | **Changed (2026-10-20): distinct "workspace suspended" page** — the **D6s** state — rendered **only** to a caller holding a **verified session bound to that tenant** (tenant id from the verified session/token, never request input); message + a **non-identifying support line**, **no data/nav**, A3 bare chrome. Every other caller (unauthenticated / cross-tenant) still gets the **uniform D6 404**, so `019` §5.2 (zero enumeration) is upheld. Sign-in copy for a suspended session stays `M2.5`'s; revisit with `M5.5`. |

**Decisions recorded from the self-grill:** F1→A1 · F2→A2 · F3→§4(b) writer rule · F4→S2/S3
edge cases · F5→`025b` W3 problem-doc shape · F6→S1 consumer note (C1/C16) · F7→W1 request-id
chip. **From the independent critic round (2026-10-19, §7.2):** findings 1→S1/§4.1 resource
fallback · 2→§4.1 label→token map + S3 options · 3→default `All time` + `HasAny` · 4→`OldestFirst`
+ `?order=asc` · 5→S2 edge-case comments · 6→retry mechanics + 400 branch · 7→amendment A3 ·
8→§4.2 payload keys · 9→byte-identical no-results template. Status stays `DRAFT` pending user
review (only the user flips it).

---

## 9. Test plan (how the user reviews this design)

| ID | Assertion |
| --- | --- |
| V1 | C13's **seven** states are drawn in `025a` (default, drawer open, loading, no-data, no-results, region error, 403) and Family D's **nine** drawings exist in `025b` (D2–D6 full-page/in-flow, D7 ×2, D8 ×2). |
| V2 | The audit row in every drawing shows **actor, action, resource, time, outcome, correlation id** (S1) — the *UX.5* *Done-when* fields. |
| V3 | Every component referenced exists in `020b` §3 **or** is a §8 amendment (A1/A2, plus `020c`'s A3 for D6's bare chrome) — nothing invented in a wireframe. |
| V4 | Every drawn state's copy matches `025b` §3's binding copy table; red appears only on 500/region-error drawings. |
| V5 | D6 and D3 render **identical body copy**, different chrome only; no drawing contains a real tenant/PII (STRUCTURE rule 7). |
| V6 | A11y assertions stated per drawing: focus moves to the error heading (full-page) / row link (drawer), `aria-busy`+`aria-hidden` on skeletons, `role=status` result counts, `aria-sort` on Time, Esc restores focus from the drawer. |
| V7 | A filtered URL (action+outcome+range+cursor) reproduces the same result set on reload and Back (S3), a stale **or wrong-direction** cursor never errors — it lands on page 1, and `?order=asc` reverses the page with `aria-sort` reflecting it (F4, findings 4/5). |
| V8 | The reader contract (S2) names every field/edge case an implementer needs (defaults, bounds, deny-closed behavior) — no guessing. |
| V9 | §4's label/outcome tables cover every current writer action **and** the `023`/`M3.5` upcoming tokens; unknown-token fallback is stated. |
| V10 | `019` §5.1 rows D2–D8 and C13 each map to a drawing here (matrix §5 + `025a`); D1 is documented as no-render. |
| V11 | Both sub-designs open with the why-preamble (problem/value/criticality + task id) and carry their own grilling record (AGENTS §0). |
| V12 | All three `.html` companions open standalone and validate clean (`htmlcheck.py` → `ERRORS: [] unclosed: []`). |
| V13 | Default time range is **All time** and the no-data state (W4) is gated on `ListResult.HasAny` — "No audit events yet" can never render over a tenant that has events (findings 3). |
| V14 | The Resource column, the Resource-type filter and the payload render need no improvisation: S1's type/id fallback, §4.1's label→token map (payload-only filter noted), §4.2's payload keys and the stated v1 redaction of live `authn.*` rows all agree with `025a`'s drawing (findings 1/2/8). |

---

## 10. Approval record

| Round | Who | Verdict | Date |
| --- | --- | --- | --- |
| 1 — self-grill (`design-grill`) | agent | **APPROVED WITH CHANGES** → F1–F7 applied, re-grill clean | 2026-10-18 |
| 2 — independent critic (`design-critic`) | agent (independent) | **APPROVED WITH CHANGES** → findings 1–9 applied same day (§7.2) | 2026-10-19 |
| User review (Status → `APPROVED`) | **user** | **APPROVED** | 2026-10-20 |

---

## 11. Consequences & rollback

**Consequences (what this design commits downstream):**
- `M5.1` inherits: the C13 route + toolbar/filter/URL model (S3, incl. the **custom From/To range**, Q4/A4), the **"Download CSV"** on C13 (Q5 — reader `AuditReader` gains a streaming CSV method; same RBAC/PEP + payload allowlist; the export action is audited), the drawer detail contract (S4),
  the row contract shared with C1/C16 (S1, F6), the seven list/page states from `025b`, and the
  **audit read-path preconditions** (S2: reader seam, RLS, grant, index — Q1's split).
- `M5.5` inherits the **D6s suspended-tenant state** (Q7): a session-bound "workspace suspended" page with the A3 bare chrome; unknown slugs stay a uniform D6 404 (`019` §5.2 upheld).
- `M2.7`/`M3.5` inherit the writer rule (§4(b)): last-segment convention or `payload.outcome`.
- `M2.5`/`M5.5` inherit `025b`'s full-page states and copy (no per-surface re-design).
- `020b` gains amendments A1 (`429` variant) and A2 (optional empty-state action); `020c` gains
  **A3** (bare chrome, D6 only).

**Rollback:** docs only — delete `025*` (and revert any `020b` amendment before it is built). No
data, migration, API or code exists at this stage; nothing is irreversible except the *decisions*
consumed by `M5.1`, which can only be revisited by the user (re-open Q1–Q7 in this file).

**Same-change docs:** `025a-audit-viewer.md` + `.html`, `025b-error-empty-loading-states.md` +
`.html`, `025-audit-and-states.html` (this file's companion), `020b-base-components.md` (amendments
A1/A2 — applied when UX.1's owning task next edits it), `020c-layout-shells.md` (amendment A3 —
same rule), `MILESTONES.md` UX.5 row (status note on approval only).
