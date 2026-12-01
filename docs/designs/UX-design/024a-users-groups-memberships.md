# 024a — Dashboard, users & groups wireframes (UX.4, pages C1–C6)

> **Status**: `APPROVED` (user approved 2026-10-20). Wireframes drawn (C1–C6); self-grill round 1 recorded
> in the parent (`024` §8.1); independent `design-critic` round recorded 2026-10-19 in the parent
> (`024` §8.2, APPROVED WITH CHANGES, findings applied); user approval pending.
> **Not yet approved.**
> **Parent**: [`024-console-wireframes.md`](024-console-wireframes.md) — read §0–§7 first (the
> shared `ConsolePageData` contract, four page patterns, state triad, confirmation ladder,
> render-time RBAC posture and standards all live there).
> **Pages**: C1, C2, C3, C4, C5, C6 · **Feeds**: `M5.1` (all), `M1.2`/`M1.5` (directory CRUD),
> `M1.3` (profile attributes on C3/C4), `M3.1`/`M3.4` (role + attribute visibility), `UX.6`.
> **Research**: `R` (upstream console IA — list/detail/danger grouping, render-time authz).

All wireframes are drawn **inside the console shell** (`020c` §3.4: top bar tenant + user menu ·
persistent left nav · breadcrumb page header · content region · fixed help slot) and use
**`020b` components by name only** — no component is invented here (parent constraint 4). All
example data is fictional on `.example` (parent constraint 9).

Convention: `+--+` card/panel edges, `[ ]` input, `[====]` primary button, `( )` secondary/link
button, `▼` the page `<h1>`, `⋯` repeated rows, `→` annotation. Layout changes per state are drawn;
transient states are annotated. Frames are 84 columns (nav 23 · content 57).

---

## 0. Why we're building this

### Problem statement

The dashboard and the users/groups surfaces (C1–C6) are the console's front door and its most-used
CRUD — and they have no wireframe. `M5.1` must render list/search/filter, detail/edit, create and
membership flows for the two resources every other console page references (roles assign users,
sessions belong to users, provisioning imports users), plus the dashboard counts and the audit
teaser. Without a design, each page's table shape, filter model, relation-list layout and
destructive ladder is improvised on the surface where **a wrong default is an authorization defect**
(a rendered-but-unauthorised "Create user" button, a redacted attribute shown blank, a delete
without the typed-phrase ladder).

### Value

Fixing the **list-page pattern (P1), detail-page pattern (P2), form pattern (P3) and danger zone
(P4)** once on these six pages gives the remaining eleven console pages (`024b`–`024f`) a proven
template, and bakes in render-time RBAC, `M3.4` redaction, PRG + idempotency, and the empty/loading/
error triad where reviewers look first. `M5.1` then builds *render decisions* instead of
re-architecting the CRUD shape mid-build.

### Criticality & priority

*Product*, part of `UX.4`, **now** — these pages are the C-family core of the `M5.1` proof gate
("an admin manages a tenant's users/groups/roles/attribute schema in the UI and sees it in the
audit log"). Blast radius if absent/wrong: users/groups CRUD is where **privilege is granted and
revoked** (memberships feed role assignment), so an improvised design risks unauthorised controls,
missing confirmation ladders on irreversible deletes, and a filter/table shape that cannot carry
`M3.4` redaction. **Task id + Depends → Done when:** `UX.4` · `UX.0`, `UX.1` → *wireframes approved;
feeds 5.1 + 5.5*. Design-only; parallel-safe with `UX.2`/`UX.3`/`UX.5`.

---

## C1 — Dashboard (counts + recent audit)

`GET /t/{tenant}/admin` · UI owner `M5.1` · `019` §5.1 C1 · pattern P1-lite

**Purpose.** Landing page after sign-in: four count cards (from directory contracts), a **recent
activity** panel that **links to C13** (never a second audit query shape — parent §6.6), and two
primary creation shortcuts. Counts are honest: a failed count renders an alert + retry, **never
zeros** (parent attack 10).

**Slots.** `Title` "Dashboard" · four `a-card` stat tiles (Users, Groups, Active sessions, Roles) ·
"Recent activity" panel (last 5 audit rows rendering the sanctioned `025` §3 S1 subset
**time · actor · action** — actor as the **raw actor id**, never an email; action as the **human
label**, per the same row contract C13 uses; link "View audit log" → C13) · quick actions
`Create user` / `Create group` (render-time RBAC: not rendered without Users/Groups · Write) ·
`LiveRegion` for the count/audit fragment swap · fixed help slot.

**Wireframe**

```
+---------------------------------------------------------------------+
| ◧ Northwind IAM   ·   northwind.example                   admin ▾    |
+-------------------+-------------------------------------------------+
| Dashboard (here)  |  ▼ Dashboard                                     |
| Users             |  ─────────────────────────────────────────────── |
| Groups            |  +-- Users ---------+ +-- Groups --------------+ |
| Roles & perm.     |  | 2,418            | | 64                    | |
| Attribute schema  |  | 12 disabled      | | 892 members            | |
| Sessions          |  +------------------+ +-------------------------+ |
| Security          |  +-- Active sessions+ +-- Roles ---------------+ |
|  Signing keys     |  | 312              | | 12 · 37 permissions    | |
|  Id. providers    |  | across 214 users | +-------------------------+ |
|  Clients          |  +------------------+                             |
| Audit log         |  ─────────────────────────────────────────────── |
| Provisioning      |  Recent activity                     (View all →) |
| Compliance        |  | 12:04  admin   User updated    | |
| Settings          |  | 11:58  admin   Member added    | |
|                   |  | 11:31  ops     User created    | |
|                   |  [=== Create user ===]  ( Create group )          |
|                   |   Need help?  Console documentation               |
+-------------------+-------------------------------------------------+
   (cards at zero render "0", never hidden; audit panel empty → "No activity yet")
```

**States (V2).** loading = cards + panel `a-skeleton` (`aria-busy`, skeleton `aria-hidden`).
empty = counts render `0`; recent-audit panel shows the empty note. error = count failure renders
`a-alert` danger + "Retry" (a genuine fault — red is legitimate, parent §5.3); a whole-page failure
is the D5 surface (`UX.5`), not an empty 200.

---

## C2 — Users list (+ search/filter)

`GET /t/{tenant}/admin/users` · UI owner `M5.1` · `019` §5.1 C2 · pattern **P1**

**Purpose.** The canonical list page: `a-table-toolbar` (search `type="search"` + status filter +
group filter + result count) over an `a-table` with server-side pagination (`a-pagination`
mandatory from the first ship — parent §8.1 S3) and a **Create user** primary action in the page
header (render-time RBAC). Row action is **View** (→ C3); destructive row actions live on the
detail page (one danger zone per resource, P4), not scattered in rows.

**Slots.** `Title` "Users" + `Create user` CTA · `Toolbar` search ("Search name or email"),
`Status` select (all/active/disabled/pending), `Group` select, result count "248 users" ·
`Table` columns: User (name + email), Status (`a-badge` — always with text, C6), MFA, Created,
Last active, action `View` · `a-pagination` · `LiveRegion` announces the filtered count on each
htmx swap · fixed help slot.

**Wireframe**

```
+---------------------------------------------------------------------+
| ◧ Northwind IAM   ·   northwind.example                   admin ▾    |
+-------------------+-------------------------------------------------+
| Dashboard         |  ▼ Users                                         |
| Users (here)      |  ─────────────────────────────────────────────── |
| Groups            |  [ Search name or email          ] [ Status ▾ ]  |
| Roles & perm.     |  [ Group ▾                     ]   248 users     |
| Attribute schema  |  ─────────────────────────────────────────────── |
| Sessions          |  | User              Status   MFA  Created  Act | |
| Security          |  | Alice Anderson     ● active  ✓   2026-08  now | |
|  Signing keys     |  |   alice@northwind.example     [ View ]        | |
|  Id. providers    |  | Bob Nakamura      ● disabl   ✓   2026-07  2d  | |
|  Clients          |  |   bob@northwind.example       [ View ]        | |
| Audit log         |  | Carmen Ruiz       ● pend.    –   2026-10  –   | |
| Provisioning      |  |   carmen@northwind.example    [ View ]        | |
| Compliance        |  +-----------------------------------------------+ |
| Settings          |  ‹ 1  2  3 … 13  ›                                 |
|                   |   Need help?  Console documentation               |
+-------------------+-------------------------------------------------+
   ([ Create user ] only if Users·Write renders — parent §6.3)
```

**States (V2).** loading = toolbar kept, rows `a-skeleton`. empty = **filter-result** empty:
`a-empty-state` "No users match these filters" + `( Clear filters )` (parent §5.2 — the users
table is never truly empty). error = toolbar + `a-form-summary`/`a-alert` above the table, table
area not rendered as empty success (parent attack 10). Row-status is text + dot, never colour-only
(C6).

---

## C3 — User detail / edit

`GET/POST /t/{tenant}/admin/users/{id}` · UI owner `M5.1` · `019` §5.1 C3 · patterns **P2 + P4**

**Purpose.** One page, **anchored sections** (parent §8.1 S4 / Q3 — not tabs in v1): breadcrumb +
`<h1>` (name + `a-badge` status) → **summary strip first** (`019` §3.2: state before controls) →
anchor row (Profile · Credentials · Roles · Groups · Sessions — the danger zone is deliberately
**not** an anchor target; it is the separated final section, P4) → sections →
**separated danger zone**. Profile attributes render per the compiled `M1.3` schema through
`a-attribute-list`; sensitive values redacted as `[hidden]`, never blank (`M3.4`, parent §7.1).
Edit is inline per section (each section is its own `<form>` → htmx fragment → PRG/`200`).

**Slots.** `Title` name + status badge · summary strip (`a-panel` key/value: status, email, MFA,
created, last active) · anchor nav · **Profile** (`a-attribute-list`, editable per schema +
read-only system fields) · **Credentials** (`Reset password` → sends user to recovery — no plaintext
ever; `Require change at next sign-in` checkbox; `Deactivate`/`Reactivate`) · **Roles** (assigned
roles list + `Add role` → `a-combobox`; remove per row) · **Groups** (membership list + add/remove) ·
**Sessions** (count + link to C9 filtered by this user) · **Danger zone** (`Delete user` —
destructive ladder, typed phrase `alice@northwind.example`) · `Notice` after mutation · `LiveRegion`.

**Wireframe**

```
+---------------------------------------------------------------------+
| ◧ Northwind IAM   ·   northwind.example                   admin ▾    |
+-------------------+-------------------------------------------------+
| Dashboard         |  Users / Alice Anderson                          |
| Users (here)      |  ▼ Alice Anderson  [● active]                     |
| Groups            |  ─────────────────────────────────────────────── |
| Roles & perm.     |  Status active · MFA on · created 2026-08-14     |
| Attribute schema  |  last active 2 min ago · 3 sessions              |
| Sessions          |  ─────────────────────────────────────────────── |
| Security          |  Profile · Credentials · Roles · Groups · Sessions|
|  Signing keys     |  ─────────────────────────────────────────────── |
|  Id. providers    |  +-- Profile ---------------------------------+ |
|  Clients          |  | Display name   [ Alice Anderson          ] | |
| Audit log         |  | Email          alice@northwind.example      | |
| Provisioning      |  | Department     [ Engineering              ] | |
| Compliance        |  | Employee ID    [hidden]        (M3.4)        | |
| Settings          |  +-- Credentials ----------------------------+ |
|                   |  | MFA: on (authenticator app)                 | |
|                   |  | ( Reset password )  [x] Require change next  | |
|                   |  +-- Roles ----------------------------------+ |
|                   |  | Engineering-lead   ( Remove )               | |
|                   |  | ( + Add role [combobox] )                   | |
|                   |  ── Danger zone ─────────────────────────────── |
|                   |  ! Delete permanently removes Alice and her     |
|                   |    sessions.  ( Delete user )                   |
|                   |   Need help?  Console documentation             |
+-------------------+------------------------------------------------─+
   (Delete → a-confirm-dialog--danger + typed phrase; Cancel is default focus)
```

**States (V2).** loading = summary + sections `a-skeleton`. empty = relation lists (Roles, Groups)
show inline `a-empty-state` "No roles assigned" + add CTA (parent §5.2). error = `a-form-summary`
at top (focused) **and** field error inside `a-field` (C3); a redacted attribute renders `[hidden]`
never an empty cell. A user id from another tenant → D2/D404 (`019` §5.2), never a partial render.

---

## C4 — Create user

`GET/POST /t/{tenant}/admin/users/new` · UI owner `M5.1` · `019` §5.1 C4 · pattern **P3**

**Purpose.** Full-page `<form>` → **PRG** (303 to C3 on success) with the `M1.5` idempotency key on
submit. **Onboarding flow (parent S5 / Q4, user decision 2026-10-20):** v1 offers an explicit
**onboarding-flow picker** — the admin chooses *how* the account is onboarded. Which flows are
**offered is resolved from config** (`017` `Effective`, client-narrowed): the **org/tenant default**
is the base set, and a **client-level override** may narrow it further (subset-only — a client can
never enable a flow the tenant disallowed, per `017` §4 D5 / §5 nesting rule); resolution is
**fail-closed** to the safe default. Each offered flow renders **only where its backing capability
exists in v1** — **admin-set temporary password** is available now; **invite email** once the
delivery seam ships (substrate **built in S4b** — `034b` §3.7 C11; the invite *flow* stays M5.1's
onboarding-picker surface); **passkey-first / passwordless** only once passkeys exist (`M2.3`); the
UI never offers a flow it cannot complete. Required profile attributes render from the compiled
`M1.3` schema (server-side validation is the only authority — `019` §5.6).

**Slots.** `Title` "Create user" · `Forms` grouped: **Account** (email, username, display name) ·
**Onboarding** (flow picker — `a-radio`/`a-select` of the **resolved** flow set, pre-selected to the
org default; each option shows a one-line description; flows whose capability is absent render
disabled with a reason, not hidden) · **Initial credential** (rendered for the
*temporary-password* flow: temporary password with `Generate` secondary button + strength hint,
`Require change at first sign-in` checkbox, on by default) · **Profile** (required schema
attributes; optional behind a disclosure) · **Username helper text** (user decision 2026-10-22,
`032a` §8 Q3): the username input renders a persistent hint explaining the rule —
*"Can't contain @ — @ is reserved for email addresses (you can sign in with either your username
or your email)"* — so the restriction is visible **before** submit, not only as the server-side
422 (`identifiers.ErrUsernameAtSign`); the server stays the only authority. · `Submit` `Create user`
+ `( Cancel )` · `Error`
summary + field errors · `LiveRegion`.

**Wireframe**

```
+---------------------------------------------------------------------+
| ◧ Northwind IAM   ·   northwind.example                   admin ▾    |
+-------------------+-------------------------------------------------+
| Dashboard         |  Users / Create user                             |
| Users (here)      |  ▼ Create user                                   |
| Groups            |  ─────────────────────────────────────────────── |
| Roles & perm.     |  +-- Account ---------------------------------+ |
| Attribute schema  |  | Email *     [ alice@northwind.example     ] | |
| Sessions          |  | Username    [ alice.anderson              ] | |
|                   |  |  ↳ Can't contain @ — @ is reserved for      | |
|                   |  |    email addresses (sign-in must tell       | |
|                   |  |    username from email)                     | |
| Security          |  | Display *   [ Alice Anderson              ] | |
|  Signing keys     |  +-- Onboarding ------------------------------+ |
|  Id. providers    |  | How should this user start?                   | |
|  Clients          |  | (•) Set a temporary password    [default]     | |
| Audit log         |  | ( ) Send an invite link         (unavailable:  | |
| Provisioning      |  |      email delivery not configured)          | |
| Compliance        |  +-- Initial credential ---------------------+ |
| Settings          |  | Temporary password [ ••••••••  ] ( Generate ) | |
|                   |  | [x] Require change at first sign-in          | |
|                   |  +-- Profile (required by schema) ------------+ |
|                   |  | Department * [ Engineering ▾ ]                | |
|                   |  +--------------------------------------------+ |
|                   |  [=== Create user ===]  ( Cancel )               |
|                   |   Need help?  Console documentation               |
+-------------------+-------------------------------------------------+
   (success → 303 → C3 + a-alert "User created"; submit button busy, inputs stay enabled)
   (flow options + default come from Effective config; a client may narrow the set only)
```

**States (V2).** loading = button `a-button` busy (label + spinner; only submit disables — C5).
empty = n/a (form). error = `a-form-summary` at top (`role="alert"`, focused) + inline field
errors; conflict copy "A user with that email already exists." (amber/neutral, parent §5.3 —
red is reserved for faults); validation copy names field + rule — for the username field the rule
is the `@` restriction (`032a` §8 Q3): inline error *"Usernames can't contain @ — @ is reserved
for email addresses."* mirroring the persistent hint above. A duplicate submit with the same
idempotency key returns the same result (`M1.5`), never a second user. A flow whose capability is
absent is **disabled with a reason** (never hidden) so the admin understands why it is unavailable;
selecting a flow whose backing capability later disappears fails closed to the safe default.

---

## C5 — Groups list

`GET /t/{tenant}/admin/groups` · UI owner `M5.1` · `019` §5.1 C5 · pattern **P1**

**Purpose.** Same list pattern as C2 (proving P1 is a pattern, not a page): search + member-count
column, `Create group` in the header, **View** per row → C6. Groups are the membership unit roles
and policies attach to, so the list stays scan-first: name, description, members, created.

**Slots.** `Title` "Groups" + `Create group` CTA · `Toolbar` search + result count · `Table`
columns: Group (name + description), Members, Created, action `View` · `a-pagination` ·
`LiveRegion` · fixed help slot.

**Wireframe**

```
+---------------------------------------------------------------------+
| ◧ Northwind IAM   ·   northwind.example                   admin ▾    |
+-------------------+-------------------------------------------------+
| Dashboard         |  ▼ Groups                                        |
| Users             |  ─────────────────────────────────────────────── |
| Groups (here)     |  [ Search groups                     ]  64 groups |
| Roles & perm.     |  ─────────────────────────────────────────────── |
| Attribute schema  |  | Group                Members  Created   Act   | |
| Sessions          |  | Engineering          142      2026-08  View   | |
| Security          |  | Platform ops          31      2026-08  View   | |
|  Signing keys     |  | Contractors           17      2026-09  View   | |
|  Id. providers    |  +-----------------------------------------------+ |
|  Clients          |  ‹ 1  2  3  ›                                       |
| Audit log         |                                                     |
| Provisioning      |  (first run / new tenant → a-empty-state:          |
| Compliance        |   "No groups yet" + [=== Create group ===])         |
| Settings          |   Need help?  Console documentation               |
+-------------------+-------------------------------------------------+
```

**States (V2).** loading = rows `a-skeleton`. empty = `a-empty-state` "No groups yet" + primary
`Create group` CTA (parent §5.2). error = `a-alert` + retry above the table; never an empty 200
(parent attack 10).

---

## C6 — Group detail / members

`GET/POST /t/{tenant}/admin/groups/{id}` · UI owner `M5.1` · `019` §5.1 C6 · patterns **P2 + P4**

**Purpose.** Detail with the **members relation table** as the primary section: add member via
`a-combobox` (search users), remove per row behind a **light confirm** (`a-confirm-dialog` —
removing a member is reversible). Rename/description is its own section `<form>`. **Delete group**
sits in the separated danger zone behind the **destructive ladder** (typed phrase: group name) —
deleting a group is irreversible membership loss (parent §6.2).

**Slots.** `Title` group name + member count · summary strip (members, created, description) ·
**Members** `a-table` (User, Added, per-row `Remove`) + add-member form (`a-combobox` +
`Add member`) · **Details** form (name, description) · **Danger zone** `Delete group` (typed
phrase) · `Notice` · `LiveRegion` announces "Member removed".

**Wireframe**

```
+---------------------------------------------------------------------+
| ◧ Northwind IAM   ·   northwind.example                   admin ▾    |
+-------------------+-------------------------------------------------+
| Dashboard         |  Groups / Engineering                            |
| Users             |  ▼ Engineering   142 members                     |
| Groups (here)     |  ─────────────────────────────────────────────── |
| Roles & perm.     |  142 members · created 2026-08-14                |
| Attribute schema  |  ─────────────────────────────────────────────── |
| Sessions          |  +-- Members ----------------------------------+ |
| Security          |  | [ Search users to add        ] [ Add ]       | |
|  Signing keys     |  | Alice Anderson    added 2026-08   ( Remove )  | |
|  Id. providers    |  | Bob Nakamura      added 2026-08   ( Remove )  | |
|  Clients          |  | ⋯ 140 more  ( Show all )                      | |
| Audit log         |  +--------------------------------------------+ |
| Provisioning      |  +-- Details ---------------------------------+ |
| Compliance        |  | Name  [ Engineering                       ] | |
| Settings          |  | Desc  [ Product engineering teams          ] | |
|                   |  |                ( Save details )              | |
|                   |  ── Danger zone ─────────────────────────────── |
|                   |  ! Deleting removes 142 memberships at once.     |
|                   |    ( Delete group )                              |
|                   |   Need help?  Console documentation             |
+-------------------+-------------------------------------------------+
   (Remove → light confirm; Delete → typed phrase "Engineering", Cancel default focus)
```

**States (V2).** loading = members table `a-skeleton`. empty = inline `a-empty-state` "No members
yet" + the add form (parent §5.2). error = add/remove failure restores the row + `a-alert`; name
conflict "A group with that name already exists." (amber). A group id from another tenant →
D2/D404, never a partial render.

---

## C1–C6 cross-checks

| Check | C1 | C2 | C3 | C4 | C5 | C6 |
| --- | :-: | :-: | :-: | :-: | :-: | :-: |
| V1 wireframe drawn (boxed, named slots, default state) | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ |
| V2a loading state drawn/annotated | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ |
| V2b empty state drawn where reachable (§5.2) | ✓ | ✓ | ✓ | n/a | ✓ | ✓ |
| V2c error channel (summary + field) drawn | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ |
| V3 only `020b` §3 components / `022` §9.2 `a-confirm-dialog` | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ |
| V4 destructive ladder + typed phrase (C3, C6) | n/a | n/a | ✓ | n/a | n/a | ✓ |
| V5 PRG + `M1.5` idempotency + only submit disables | n/a | n/a | ✓ | ✓ | n/a | ✓ |
| V7 render-time RBAC stated (forbidden control not rendered) | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ |
| V8 no real tenant/PII — all examples on `.example` | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ |
| Help slot fixed in the same position | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ |

---

## 13. Approval record

| Date | Who | Decision | Evidence |
| --- | --- | --- | --- |
| 2026-10-20 | **user** | **APPROVED** — all open questions answered; deviations applied to md + HTML companions | chat; parent `024` §11 |

Grilling record lives in the parent: self-grill `024` §8.1, independent `design-critic` round
`024` §8.2 (2026-10-19, APPROVED WITH CHANGES — findings applied). Sub-design amendments are
recorded in `024` §8.3.

**Cross-design reconciliation (2026-10-19, `UX.4`⇄`UX.5`):** C1's recent-activity rows were
reconciled to the `025` §3 S1 audit row contract that `024` §6.6 binds them to — the actor cell now
renders the **raw actor id** (never an email, per S1) and the action cell the **human label** (raw
token in the drawer), replacing the earlier `admin@northwind.example` / `user.updated` example
values. No shape changed; the widget remains the sanctioned *time · actor · action* subset.

**Q4 amendment (2026-10-20, `UX.4` user decision):** C4's initial-credential block became a
config-driven **onboarding-flow picker** — offered set = **org/tenant default narrowed by an
optional client override** (`017` §4 D5 / §5 nesting rule; **fail-closed**), each flow rendering
**only where its backing capability exists** (temp password now; invite once the delivery seam
ships — substrate **built in S4b**, `034b` §3.7 C11; passkey-first at
`M2.3`; an unavailable flow is **disabled with a reason**, never hidden). Recorded in parent `024`
§9 Q4/§8.1 S5; needs a new registered **`D017` key** (onboarding-flow set) — a **G1** dependency.

**Username `@` amendment (2026-10-22, user decision — `032a` §8 Q3):** C4's `Username` input
gains a persistent **helper text** explaining *why* the rule exists ("Can't contain @ — @ is
reserved for email addresses (you can sign in with either your username or your email)") plus the
matching inline validation copy; the server enforces it via `identifiers.ErrUsernameAtSign` (422,
write-path guard). Wireframe + Slots + States updated in md + HTML. No other shape changed; this
is the UI half of the `032a` Q3 decision — the console remains server-authoritative (the hint
advises, the API decides). Self-service B4 needs no hint (its username field is read-only).
