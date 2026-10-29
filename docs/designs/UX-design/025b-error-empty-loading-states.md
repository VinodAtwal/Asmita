# 025b — Error, empty & loading states wireframes (UX.5, Family D — D2–D8)

> **Status**: `APPROVED` (user approved 2026-10-20). Self-grill recorded in §7; independent `design-critic` round applied 2026-10-19.
> **Parent**: [`025-audit-and-states.md`](025-audit-and-states.md) — read §2, §3 (S5 error channels,
> S6 copy rules), §5 (the D-family matrix) and §6 first.
> **Pages**: D2 403 · D3 404 · D4 429 · D5 500 · D6 unknown tenant · **D6s suspended tenant (Q7,
> session-bound)** · D7 empty · D8 loading/
> region error · **D1 documented, not drawn** (redirect, no render — `019` §5.1).
> **Feeds**: `M5.1` (console lists + error pages), `M2.5` (D4 auth surface), `M5.5` (operator reuses
> every state), `UX.4`/`UX.6` (list pages drawn by UX.4 must consume these states).
> **Research**: `R` = `docs/research/2026-10-16-technical-iam-ui-ia-and-rendering.md`,
> `2026-10-17-product-authn-flow-ux-patterns.md` (§ accessible error/throttle states).

Drawings use tokens only; chrome per `020c` (console / auth shell noted per drawing). Convention
same as `025a`: `+--+` edges, `[ ]` control, `[====]` primary, `▼` `<h1>`.

---

## 0. Why we're building this

### Problem statement

`019` §5.1 assigns **all seven** error/edge states — 403, 404, 429, 500, unknown tenant, empty
lists, loading — to `UX.5`, and none of them exists anywhere in the design set: `021`/`022` drew
their auth/account *form* state triads, but the **full-page** states and the **list** states (every
console page C2/C5/C9/C13/C15, and later the operator pages E1–E6) were never drawn or given copy.
Meanwhile two of these states are *security-bearing*: the 404 family is the platform's
anti-enumeration surface (`019` §5.2 — an unknown tenant must not be distinguishable from a
suspended one by anyone outside it; the **D6s** suspended page is therefore shown only to a
verified session bound to that tenant, Q7) and
the 403 is where a **PDP deny or outage must surface** instead of a forgeable empty list
(STRUCTURE rule 7). Seven improvised 404s and a bare `<table>` at zero rows is the default outcome
without this design.

### Value

Specifies the seven states **once** — one binding copy table, one channel model (full-page vs
region vs form, parent S5), one shell-placement rule — so `M5.1`, `M2.5` and `M5.5` render the same
words in the same tones, with the a11y behaviors (focus-to-heading, `aria-busy`, announced result
counts) fixed before any page is built. Gives every list page its two distinguishable empty states
(*no data yet* vs *no results for these filters*) so an outage, a fresh tenant and an over-tight
filter are never the same screen. It is the "states approved" half of `UX.5`'s *Done when*.

### Criticality & priority

*Product*, part of `UX.5`, **now** — design gate for `M5.1` (*Depends* `UX.0` → *Done when*
wireframes + states approved; feeds `5.1`). Blast radius if absent/wrong: a 404 that says "tenant
not found" is a **tenant-existence oracle**; a 500 that renders SQL is an **information-disclosure
defect**; a "no events match" screen rendered during a PDP outage is a **deny-closed violation
that looks like data**. These states appear on *every* page, so getting them wrong is a
platform-wide consistency and security defect, cheap to fix now and expensive to retrofit across
three surfaces. Design-only; parallel-safe with `UX.4`.

---

## 1. Scope

In: D2–D8 as nine drawings (W1–W9) + the binding copy table (§3) + the status/tenant decision
table (§4) + the list-state application matrix (§5). **Peer alignment:** the `024*` console set
(DRAFT, `UX.4`) fixed per-page console empty/loading instances (its §5.1/§5.2) while deferring C13
and the D-family here (`024` Q2) — §5.0 and §3's boundary note record the split so neither set
specifies the same copy twice. Out: D1 (redirect — documented, `M2.5` owns
the `next=` validation, `021` I4), auth/form loading states (already drawn in `021` §5.1/`022` §5.1 —
cross-referenced, never redrawn), any backend retry/rate-limit implementation (`M2.5`/gateway own
the mechanism; this design owns the *rendering*).

---

## 2. The channel & placement model (one rule set for all seven)

| State | Channel (parent S5) | Shell / chrome | Why |
| --- | --- | --- | --- |
| D2 403 | **Page** — `a-inline-error 403` | host shell (console/auth/account as served); nav still rendered, target item not marked readable | tenant + route resolved; the user is *somewhere* they're allowed to be — keep context, deny the resource |
| D3 404 | **Page** — `a-inline-error 404` | host shell (known tenant, unknown route) | route-level miss inside a known context |
| D4 429 | **In-flow panel** — `a-inline-error 429` (amendment A1) above the still-visible, submit-disabled form | auth shell (surface it interrupted) | the retry happens *right here*; a full page would discard what the user typed. API half = JSON problem doc, no page |
| D5 500 | **Page** — `a-inline-error 500` | host shell if tenant resolved, else bare (same rule as D6) | the request itself failed; nothing to preserve |
| D6 unknown tenant | **Page** — `a-inline-error 404`, **bare chrome** | **no tenant shell exists** — default tokens, product header (logo + product name) only, no nav, no tenant name | nothing is known about the slug; branding it would confirm existence |
| D6s suspended tenant (Q7) | **Page** — distinct "workspace suspended" copy, **bare chrome (A3)** | same bare chrome; no data/nav | a **verified session bound to that tenant** already proves the tenant exists, so informative copy leaks nothing; everyone else gets D6 |
| D7 empty | **Region** — `a-empty-state` inside the page's content region | host shell | a successful page whose list has zero rows — never an error page |
| D8 loading / region error | **Region** — `a-skeleton` rows / `a-alert danger` + retry | host shell; shell and nav never swap | a fragment-level event; a full page would destroy context (parent S5) |

**A full-page state is rendered only when the request as a whole failed.** A region failure never
degrades to a full page; a successful page never promotes an empty list to an error page.

---

## 3. Binding copy table (the words each state renders — one source, two families)

Tone: **red only for genuine faults** (500, region error); 403 neutral; 429 amber/expected; 404
neutral. Every body is one sentence of *what happened* + one of *what to do* (`019` §5.6). No state
names another tenant, a resource's existence, an internal system, or a count of attempts.

| State | HTTP | Heading (`<h1>`, focus target) | Body | Actions | Request-ID chip | Role |
| --- | --- | --- | --- | --- | --- | --- |
| **D2 403** | 403 | You don't have access to this page | Your account can't view this area. Ask a tenant administrator to grant you access, or go back where you came from. | primary = shell home (`Go to dashboard` in console · `Go to your account` in account · `Go to sign-in` on auth-adjacent surfaces); no destructive actions | **yes** (`corr_id`, copy-chip — parent S6/F7) | `alert`, focus heading |
| **D3 404** | 404 | Page not found | The page you're looking for doesn't exist or may have moved. Check the address, or start from your home page. | primary = shell home | no | `alert`, focus heading |
| **D4 429** | 429 | Too many attempts | Too many attempts. Try again in a few minutes, or reset your password if you need to get back in. (+ `You can try again in about {n} seconds.` when `Retry-After` is known — static text, no countdown JS) | in-flow: form stays visible with submit disabled; secondary link `Reset your password` → A11 recovery when on an auth flow | no | `alert` in form flow |
| **D5 500** | 500 | Something went wrong on our end | We've logged the problem. Try again — and include this request ID if you contact support. | primary `Try again` (same URL), secondary shell home | **yes** | `alert`, focus heading |
| **D6 unknown tenant** | 404 | Page not found | **byte-identical to D3's body** | **none** (no known-good destination exists when the slug is unknown) | no | `alert`, focus heading |
| **D6s suspended tenant** | 404 | This workspace is suspended | Your organisation's workspace has been suspended by the platform operator. You've been signed out. | **none** — the only affordance is a non-identifying support line (*Need help? Contact your workspace administrator, or your platform support contact.*); no data, no nav, no "reactivate" | no | `alert`, focus heading |
| **D7 no data** | 200 | per list (§5 matrix): `No groups yet` / `No audit events yet` … (no-data is per-instance; C2 users has no no-data variant — §5.0) | *…Create the first group to organize who can access what.* / *Events appear here as soon as someone changes this tenant.* | primary CTA **only where one genuinely exists** (Groups → `Create group`; audit → **none**, amendment A2) | no | `status` region |
| **D7 no results** | 200 | `No {noun plural} match these filters` (users/groups/audit events/…) — the copy already drawn by `024` §5.2 for C2 | Widen the range or clear the filters to see everything. | primary `Clear filters` | no | `status` region (expected outcome, not a fault — G1) |
| **D8 loading** | 200 | — (page heading unchanged) | — | — | no | container `aria-busy`, skeleton `aria-hidden`, result announced once after swap |
| **D8 region error** | 4xx/5xx fragment | — (inline, not a heading) | We couldn't load *(events / users / …)*. Check your connection and try again — your filters are kept. | `Try again` retry `a-button` | no (inline) | `alert` (assertive) |

**Copy rules bound by this table:** headings ≤ 6 words; "Not found" never qualifies *why*
(no "tenant", "slug", "user", "row"); 403s are uniform regardless of *which* permission or tenant
mismatch caused them; the 5xx body is identical for a given failure class (§3 S6); placeholders in
`{}` are filled from the *surface noun*, never from internal identifiers.

**Channel boundary with `024` §5.3 (peer set, DRAFT):** `024`'s authorization and rate-limit copy
classes are the **inline/form channels** (an action or form failed — `a-form-summary`/`a-alert`
rendered in flow: "You don't have permission to do this. Ask a tenant admin for the Users · Write
permission.", "Too many attempts. Try again in a few minutes."). This table owns the **full-page
and form-flow D-family renders** of the same events. One copy per channel, never two copies in one
channel: a denied *page view* is the neutral 403 above; a denied *mutation attempt* is `024`'s
inline danger alert; a throttled *auth flow* is W3's panel, a throttled *console action* is `024`'s
inline class with the same words.

---

## 4. Status / tenant decision table (what the serving module renders — the deny-closed spine)

| Scenario | Result | Drawing |
| --- | --- | --- |
| No session on a `yes`/`admin` page | **D1**: 303 → `…/login?next=<same-host path>` (`021` I4 validates `next`) | no render (documented) |
| Session exists, principal lacks permission **or** PDP denies **or** PDP times out | **403** — W1. *Never* an empty or partial list (an outage must not look like "no data") | W1 |
| Known tenant, unknown route | **404** — W2, in host shell | W2 |
| Unknown slug | **404** — W5, bare chrome (nothing known about the slug) | W5 |
| Suspended slug **+ a verified session bound to that tenant** | **404** — **W5b (D6s)**, bare chrome, distinct "workspace suspended" copy (Q7) | W5b |
| Suspended slug, **any other caller** (unauthenticated / cross-tenant) | **404** — W5, byte-identical to the unknown case (no enumeration, `019` §5.2) | W5 |
| Path tenant ≠ session/token tenant | **403** — W1, uniform copy (no cross-tenant hint) | W1 |
| Auth attempt throttled / account lockout | **429** — W3 in-flow panel | W3 |
| Gateway/API rate limit | **429** `application/problem+json` — `{"type":"about:blank","title":"Too many requests","status":429,"detail":"Rate limit exceeded. Retry after 30 seconds."}` + `Retry-After: 30` header. **No page**; shape owned by gateway/`M5.2` (parent F5) | — |
| Unhandled failure (route or fragment) | **500** — W4 full page / W9 region, per §2 | W4/W9 |
| Data fetch failed on an **initial** load (no rows yet) | **W9 variant (b)** — alert + retry, empty region: *never* rendered as "no results" (an outage must not speak for the data) | W9b |
| Filter/search fetch failed, previous rows on screen | **W9 variant (a)** — alert above the retained rows; filters kept | W9a |
| List loaded, zero rows | **D7** — W6 or W7 depending on whether filters are at defaults | W6/W7 |

---

## 5. The drawings

### 5.0 Application matrix — where each D7/D8 instance is fixed

D7/D8 are **one contract with per-list instances**. To avoid two designs specifying the same
heading, the instance is fixed by exactly one doc — this matrix records which:

| Surface | D7 no-data instance | D7 no-results instance | D8 |
| --- | --- | --- | --- |
| **C13 Audit** | `No audit events yet` / **no CTA** (A2) — **fixed here** (+ `025a` W4/W5) | `No audit events match these filters` — **fixed here** | W8/W9 (`025a` W3/W6) |
| C1 Dashboard recent-activity widget | `024a` C1: panel shows the empty note (a 3-field widget, not a page) — `024` §5.2 | n/a (no filters) | count/audit fragment skeleton (`024a`) |
| C2 Users | **no no-data variant** — a tenant always has ≥1 user (creator); only the filter-result empty exists, drawn as `No users match these filters` | `024` §5.2 (already drawn) | W8/W9 shape (loaded per `024` §5.1) |
| C5, C7, C9, C11, C12, C15 lists | `024` §5.2 instances (`No groups yet — Create group`, …) with their creation CTAs | `024` §5.2 instances | `024` §5.1 + W8/W9 |
| C16 compliance / C15 import sections | `024f` drawn instances (`No imports yet — upload a file to dry-run`, …) | `024` §5.2 instances | `024f` V2 + W8/W9 |
| C6/C3 relation lists (members, redirect URIs, assigned roles) | `024` §5.2 inline instances (inside the section, not the page) | as `024` | W8/W9 region shape |
| B5–B9 account lists | `022` §5.2 instances (`No apps have access to your account`, …) | as `022` | `022` §5.1 owns form loading; list skeleton = W8 shape |
| E1–E6 operator pages (`M5.5`) | inherit the templates below; tenant list = `No tenants yet` / `Create tenant` | template below | W8/W9 |

**Templates bound here (the only two, ever):**

- no-data → **`No {noun} yet`** + one body sentence + primary CTA **only if** a create-type action
  exists **and** render-RBAC allows it (else no CTA — amendment A2);
- no-results → **`No {noun plural} match these filters`** + `Widen the range or clear them to see
  everything.` + primary `Clear filters` — the noun comes from the page's own title, never from an
  internal table name;
- any future list (`UX.4` additions, `M5.5` operator pages) **inherits these templates by default**
  — recording the instance here (or in `024`'s matrix) is the design act; inventing a heading on
  the page is a defect against both sets.

### W1 — D2 · Forbidden (console shell example)

```
+---------------------------+------------------------------------------------------------+
| ◧ Acme Corp    Alice R. ▾ |                                                            |
+---------------------------+------------------------------------------------------------+
| Dashboard                 | ▼ You don't have access to this page                       |
| Users                     |                                                            |
| Groups                    | Your account can't view this area. Ask a tenant            |
| Roles & permissions       | administrator to grant you access, or go back where        |
| Attribute schema          | you came from.                                             |
| Sessions                  |                                                            |
| Security                  | [==== Go to dashboard ====]   [ Go to your account ]       |
| ▸ Audit  (not marked —    |                                                            |
|    render-time RBAC)      | Request ID  0193f2a1-88ab-10c4-…  [copy]                   |
| Settings                  |                                                            |
+---------------------------+------------------------------------------------------------+
```

Neutral tone (**not** red — being denied is not a system fault); rendered inside the served shell;
`a-inline-error 403` component; focus moves to the `<h1>`; request-id chip per parent S6. Also the
rendering for tenant mismatch and PDP deny/timeout (§4).

### W2 — D3 · Not found (known tenant, unknown route)

```
+---------------------------+------------------------------------------------------------+
| ◧ Acme Corp    Alice R. ▾ | Home › …                                                    |
+---------------------------+------------------------------------------------------------+
| Dashboard                 | ▼ Page not found                                           |
| …nav as resolved…         |                                                            |
|                           | The page you're looking for doesn't exist or may have      |
|                           | moved. Check the address, or start from your home page.   |
|                           |                                                            |
|                           | [==== Go to dashboard ====]                                |
+---------------------------+------------------------------------------------------------+
```

Neutral tone; chrome proves the tenant is known (existence of a *known* slug is observable on any
route — the rule that binds is unknown ≡ suspended, §4).

### W3 — D4 · Rate-limited (auth surface, in-flow — auth shell)

```
+----------------------------------------------------------+
| ◧ logo   Acme IAM                                       |
|                                                          |
|                 ▼ Sign in                                |
|                                                          |
|  ⚠ Too many attempts.                    (a-inline-error |
|     Try again in a few minutes, or reset your  429, A1)  |
|     password if you need to get back in.                 |
|     You can try again in about 45 seconds.               |
|     [ Reset your password ]                              |
|                                                          |
|   Email                                                  |
|   [ alice@acme.example________________________ ]         |
|   [======== Continue ========]  ← disabled (not removed)│
+----------------------------------------------------------+
```

Amber/neutral tone (expected, protective outcome — §3). The form stays visible with values kept and
**submit disabled** so the retry is one action; no countdown JS (static `Retry-After` text);
`role=alert` announced once. `a-inline-error 429` = **amendment A1** (parent §8).

### W4 — D5 · Server error (host shell if tenant resolved; bare otherwise)

```
+---------------------------+------------------------------------------------------------+
| ◧ Acme Corp    Alice R. ▾ |                                                            |
+---------------------------+------------------------------------------------------------+
| Dashboard                 | ▼ Something went wrong on our end                          |
| …                         |                                                            |
|                           | We've logged the problem. Try again — and include this     |
|                           | request ID if you contact support.                         |
|                           |                                                            |
|                           | [==== Try again ====]   [ Go to dashboard ]               |
|                           |                                                            |
|                           | Request ID  0193f2a1-88ab-10c4-…  [copy]                   |
+---------------------------+------------------------------------------------------------+
```

**Red** (genuine fault); body identical for a given failure class; never renders stack, SQL, driver
text, tenant internals or dependency names (parent §3 S6); focus to `<h1>`.

### W5 — D6 · Unknown tenant (bare chrome)

```
+--------------------------------------------------------------+
|  ◧  Asmita                                   (default tokens)|  ← product header only:
|                                                              |     no tenant name, no nav,
|                 ▼ Page not found                             |     no tenant branding
|                                                              |
|  The page you're looking for doesn't exist or may have       |
|  moved. Check the address, or start from your home page.     |
|                                                              |  ← byte-identical to W2's body,
|                                                              |     no actions
+--------------------------------------------------------------+
```

Rendered by whichever module owns the path prefix **before** tenant resolution succeeds. An
**unknown** slug always produces this exact response (status, body, chrome, timing class) — neutral
tone, focus to `<h1>`.

### W5b — D6s · Suspended tenant (Q7, changed 2026-10-20; bare chrome)

Shown **only** when the request carries a **verified session bound to that tenant** (tenant id from
the verified session/token, never request input — STRUCTURE rule 4). Every other caller
(unauthenticated / cross-tenant) still gets the uniform **W5 D6** response, so a suspended page is
never an enumeration oracle for someone outside the tenant (`019` §5.2 upheld).

```
+--------------------------------------------------------------+
|  ◧  Asmita                                   (default tokens)|  ← same A3 bare chrome
|                                                              |     (default theme, product
|            ▼ This workspace is suspended                     |      header only)
|                                                              |
|  Your organisation's workspace has been suspended by the     |
|  platform operator. You've been signed out.                  |
|                                                              |
|  Need help? Contact your workspace administrator, or your    |  ← non-identifying support line
|  platform support contact.                                   |     (no tenant id, no data, no nav)
+--------------------------------------------------------------+
```

No data, no navigation and no tenant-identifying detail beyond what the session already proves. No
"reactivate" actions (that is `M5.5` operator territory). Sign-in copy for a suspended session
remains `M2.5`'s.

### W6 — D7 · Empty, no data yet (console list example: groups)

```
| Dashboard › Groups                                              |
| ▼ Groups                                                       |
| [Search________]                          [==== Create group]  |
|                                                                |
|         ┌───────────────────────────────────────┐              |
|         │        ▣ (empty-state mark)          │              |
|         │         No groups yet                │              |
|         │   Create the first group to organize │              |
|         │   who can access what.               │              |
|         │        [==== Create group ====]      │              |  ← CTA only where one
|         └───────────────────────────────────────┘              |     exists (A2: audit has none)
```

Filters at defaults (no `Clear filters` renders — W7's trigger rule). Heading per list (§5 matrix);
the CTA is hidden when render-RBAC forbids the action **or** when no create action exists (audit).
`a-empty-state`; region announced `role=status`.

### W7 — D7 · Empty, no results after filtering

```
| [Search "zzz" ________]  [ Status [Disabled ▾] ] [Clear filters] |
|                                                                |
|         ┌───────────────────────────────────────┐              |
|         │   No users match these filters        │              |
|         │   Widen the range or clear the        │              |
|         │   filters to see everything.          │              |
|         │        [==== Clear filters ====]     │              |
|         └───────────────────────────────────────┘              |
```

Distinct heading from W6 — the count line reads `0 users match your filters`. Same region box and
position as W6 so the swap does not jump (W6/W7 are layout-stable variants).

### W8 — D8 · Loading (list region)

```
| Search [____________]  [Status ▾]                    (toolbar stays live)|
|                                                                |
|  Name              Email               Status    Last active            |
|  ▓▓▓▓▓▓▓▓▓▓        ▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓    ▓▓▓▓▓     ▓▓▓▓▓▓▓▓  |  ← a-skeleton rows,
|  ▓▓▓▓▓▓▓▓▓▓        ▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓    ▓▓▓▓▓     ▓▓▓▓▓▓▓▓  |     aria-hidden, inside
|  ▓▓▓▓▓▓▓▓▓▓        ▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓    ▓▓▓▓▓     ▓▓▓▓▓▓▓▓  |     aria-busy container
|  ⋯                                                             |
```

Skeleton mirrors the target table's **column rhythm** (not a spinner, not a blank flash); count line
is replaced by a muted `Loading…` (not announced); on swap the new count is announced once via the
polite live region. Form/submit loading states are **not drawn here** — `021` §5.1/`022` §5.1 own
them (busy button keeps its label; only the submit button disables).

### W9 — D8 · Region error (two variants, one component)

```
(a) filter/search swap failed, rows retained:                        (b) initial load failed:
| [Search "zzz" ______]  [Clear filters]                     |  |  [Search____]  [Status ▾]          |
| ┌────────────────────────────────────────────────────┐     |  | ┌──────────────────────────────────┐|
| │ ⚠ We couldn't load users.  [Try again]             │     |  | │ ⚠ We couldn't load users. [Retry] │|
| │   Check your connection and try again — your       │     |  | │   Check your connection and try   │
| │   filters are kept.                                │     |  | │   again. Your filters are kept.   │|
| └────────────────────────────────────────────────────┘     |  | └──────────────────────────────────┘|
| Name      Email      Status        (previous rows stay)    |  |                                    |
| Alice     a@ex.      active                                          (empty region — table NOT
| Bob        b@ex.      active                                          rendered; never W7's copy)
```

`a-alert danger` + retry `a-button`, `role=alert` (assertive — a fault). **Variant (b) is the
deny-closed rendering**: a first-load failure (including a PDP/storage outage) shows an alert and
**no table at all** — it must never render "No users match these filters" (that would speak for
data the
server could not read, parent P7/§4).

---

## 6. Standards & attack vectors

See parent §6. Page/state-level bindings: **3.3.1/4.1.3** focus-to-heading on every full-page state
and `role=alert` per §3; **1.4.3** neutral/amber tones held at token contrast (`020a` §6.1);
**2.5.8** retry/CTA targets; **2.4.11** the in-flow 429 panel does not obscure the field being
retried; **1.3.1** D7 regions announced as status, D8 skeleton never announced. Vectors: 2 (D6
enumeration — uniform copy + bare chrome + unknown≡suspended), 3 (500 detail oracle — fixed body,
request-id only), 5 (render ≠ enforcement — §4's deny-closed rows, W9b), 8 (loading confusion —
W8/W9 announcements).

---

## 7. Grilling record

### 7.1 Self-grill (round 1 — `design-grill`, agent, 2026-10-18)

| # | Answer |
| --- | --- |
| 0 | Extensiveness: 9 drawings, a binding copy table (heading/body/actions/tone/role per state), the status/tenant decision table (§4), the channel model (§2), an application matrix (§5), V-plan (§9). |
| 0b | Seams: consumes `020b` components + shells; amendments A1 (`429` variant), A2 (optional empty-state action) and A3 (bare chrome, reused by D6s) recorded in parent §8. **Sealed:** no per-surface copy overrides (one copy table), no countdown JS, no new component. **Q7 changed 2026-10-20:** a session-bound **D6s** suspended page is in v1 (W5b); the D6 uniform 404 is unchanged for everyone else. |
| 1 | Goal: approved D2–D8 wireframes + copy/a11y contract. Non-goal: any rate-limit/retry/PDP implementation (owned by `M2.5`/gateway/`M3.2`). Interface: §3 copy table + §2 channel model (consumed by every page design). Touches: this doc only. |
| 2 | Alternatives: D4 as full page vs in-flow panel (chosen: panel — retries in context, values kept; full page discards input); D6 suspended copy vs uniform 404 (**changed 2026-10-20: distinct session-bound D6s page** — Q7; unknown stays uniform D6, `019` §5.2 upheld because D6s is only shown inside the tenant); one generic empty vs two variants (chosen: two — an outage/fresh-tenant/filter miss must be distinguishable); request-id on all states vs only investigative ones (chosen: 403/500 only — F7). |
| 3 | 10×: states don't scale with data; the scaling risk is *copy drift* across three surfaces — mitigated by one table + generated surface nouns, and by `UX.6` handoff carrying it verbatim. |
| 4 | Contracts: **none** new — the 429 problem-doc shape is pinned (parent F5) but owned by gateway/`M5.2`; no OpenAPI/event change in UX.5. |
| 5 | Nothing immutable touched; states read no data themselves. |
| 6 | No new rows/tables. |
| 7 | PEP/PDP: §4 is the deny-closed surface — deny/timeout ⇒ W1 403, fetch failure ⇒ W9b alert with no rows; **a deny never renders as D7 empty** (forgeability rule). |
| 8 | PII/secrets: no state renders stack/SQL/ids beyond the user's own request-id; copy never embeds slugs/resources; fictional data in drawings. |
| 9 | No other module's DB — states are rendered by the serving module (`019` §5.1). |
| 10 | n/a (no writes). |
| 11 | No new `go.mod`; state templates live in `libs/ui` when built (`020` §0c). |
| 12 | SPI: none — explicitly sealed (one copy table, one channel model; a second consumer would be a copy-table *reuse*, not a seam). |
| 13 | No dependencies. |
| 14 | Minimal diff: this doc + `.html`. |
| 15 | Verify: §9 V1–V8 + parent V-suite; rollback = docs only. |
| 16 | Serves `UX.5` (*wireframes + states approved; feeds 5.1*). |
| 17 | Buildable from doc alone: yes — every state's channel, shell, copy, tone, actions and a11y behavior is fixed; the serving module's task design only wires status codes to these renderings. |

**Findings (round 1):**

| ID | Finding | Fix |
| --- | --- | --- |
| **G1** | §3 D7 *no results* tone said "`alert`? no — status" — the question mark reads as undecided in a binding table | Resolved: `status` region, expected outcome not a fault (red reserved, parent §2.6); table cell rewritten flat |
| **G2** | W9 has two variants but §2's channel row named only "region error" generally — an implementer could ship (b) as an empty table | §4 gained the explicit initial-load-failure row (never W7's copy) and W9(b) states "table NOT rendered" |
| **G3** | D3's secondary recovery ("start from your home page") presumes a shell home exists — true in console/account, false on bare chrome | Split per chrome: shell-home primary where a shell exists; **D6 has no actions** (Q7 recommendation) — §3 D6 row made explicit |
| **G4** | 429 copy offers `Reset your password` unconditionally, but lockout also happens on non-password surfaces | Action annotated *when on an auth flow with recovery enabled* (tenant policy `login_policy` may disable self-recovery) — body copy unchanged, link conditional |

**Verdict (round 1): APPROVED WITH CHANGES (applied)** — G1–G4 all additive wording/row fixes; the
drawings stand. Independent critic + user review pending.

### 7.2 Independent critic (`design-critic`)

> **Pending** — umbrella §7.2 round covers the set.

---

## 8. Open questions & recorded decisions

Inherits parent §8 (Q1–Q7, A1/A2 — **Q7 changed 2026-10-20**: a distinct session-bound "workspace
suspended" page (**D6s/W5b**) replaces the uniform-404-only stance; unknown slugs stay byte-identical
D6/W5). Page-local decisions: **D-b1** D4 renders in-flow, never as a separate page (§3 alt #1) ·
**D-b2** request-id chip only on 403/500 (parent F7) · **D-b3** W9 two variants with (b) table-less
· **D-b4** no countdown JS on 429 (static `Retry-After` text) · **D-b5** D6s ships with no actions
beyond the non-identifying support line (no data/nav/reactivate) · **D-b6** API 429 = pinned `problem+json` shape, implementation
owned by gateway/`M5.2` (parent F5) · **D-b7** the no-results template is **reconciled with the
peer `024` set** (DRAFT, 2026-10-17): `No {noun plural} match these filters` adopts `024` §5.2's
already-drawn C2 wording as the single template, and §5.0 defers each console/account instance to
the doc that drew it (no double specification); C2's no-data exception (≥1 user always exists)
adopted · **D-b8** channel split vs `024` §5.3 pinned (§3 boundary note): inline action
denial/throttle copy stays `024`'s, full-page/in-flow D-family copy stays this doc's — one copy per
channel · **D-b9** C1's recent-activity widget renders the S1 **subset** (time · actor · action) per
`024a` C1 — parent S1/F6 updated to say exactly that · **D-b10 (build deviation, recorded
2026-10-29)** the authn flows' terminal errors (404 unknown/expired request, 403 bad origin, 429
throttle, 500 fault) ship in slice S2 as the bare `flows/templates/error.html` with an explicit
status and a live-aware `Back to sign in` exit line — **not** the D2/D3/D4 full-page
`a-inline-error`-in-shell treatment this doc specifies; `032c` §2 D15 records the deviation and
`M5.1` owns porting D2/D3/D4 onto `error.html` (see [`spec.md` §7](spec.md)).

---

## 9. Test plan (how the user reviews this design)

| ID | Assertion |
| --- | --- |
| V1 | W1–W9 exist as boxed drawings; D1 documented as no-render (§2/§4). |
| V2 | §3 covers every drawn state with heading + body + actions + tone + role — no drawing contradicts the table (spot-check W1/W2/W5 bodies). |
| V3 | D3 and D6 bodies are byte-identical; D6 chrome contains no tenant name/nav/branding (V5 of parent). D6s (W5b) is shown only for a verified session bound to that tenant and carries no data/nav; unknown and suspended are indistinguishable to every other caller. |
| V4 | Red appears only in W4/W9 drawings; W1/W2/W3/W5 are neutral/amber (§3 tone rule). |
| V5 | §4 resolves every listed scenario to exactly one drawing/state, incl. PDP deny/timeout → W1 and initial-load failure → W9b. |
| V6 | W6 vs W7 headings are distinct and each list in §5 has both variants + CTA rules (incl. audit's no-CTA via A2). |
| V7 | a11y assertions stated per drawing: focus-to-heading, `aria-busy`/`aria-hidden`, announced counts, `role=alert` vs `status` split. |
| V8 | Only `020b` components or amendments A1/A2 referenced; `021`/`022` form states are cross-referenced, not redrawn. |

---

## 10. Approval record

| Round | Who | Verdict | Date |
| --- | --- | --- | --- |
| 1 — self-grill | agent | APPROVED WITH CHANGES (G1–G4 applied) | 2026-10-18 |
| 2 — independent critic | pending | — | — |
| User review (Status → `APPROVED`) | **user** | **APPROVED** | 2026-10-20 |

---

## 11. Consequences & rollback

Docs-only (parent §11): this file + `025b.html`. Downstream commitments: every surface designed
later (`UX.4` console pages, `M5.1`, `M5.5` operator pages) consumes §3 copy verbatim — divergent
copy is a defect against this doc; `020b` gains A1/A2; the 429 problem-doc shape is queued for
gateway/`M5.2`. Rollback = delete the file (and A1/A2 before build); decisions revisited only via
parent Q1–Q7.
