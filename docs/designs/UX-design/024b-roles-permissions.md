# 024b — Roles & permissions wireframes (UX.4, page C7)

> **Status**: `APPROVED` (user approved 2026-10-20). Wireframe drawn (C7); self-grill round 1 recorded in
> the parent (`024` §8.1); independent `design-critic` round recorded 2026-10-19 in the parent
> (`024` §8.2, APPROVED WITH CHANGES, findings applied); user approval pending.
> **Not yet approved.**
> **Parent**: [`024-console-wireframes.md`](024-console-wireframes.md) — read §0–§7 first (shared
> contract, patterns P1–P4, state triad, confirmation ladder, render-time RBAC).
> **Pages**: C7 · **Feeds**: `M5.1` (UI), **`M3.1` (catalog + assignment data — contract caveat
> below)**, `M3.2`/`M3.3` (render-time RBAC reads this catalog), `UX.6`.
> **Research**: `R` (Keycloak/ZITADEL role management is two-level; flat pages do not scale).

Drawn **inside the console shell** (`020c` §3.4); `020b` components by name only; fictional
example data on `.example` (parent constraints 4/9).

> **Contract caveat (parent §8.1 S3, binding on `M3.1`).** No `M3.1` design exists yet. This doc
> pins the **UI-facing shape only** — the role list columns, the permission-catalog columns, the
> assignment relation and the states/actions. `M3.1`'s design must satisfy that shape or raise a
> finding against this doc before `M5.1` builds. No database column, type or API is invented here.
>
> **Resolved by `036a` (M3.1, APPROVED 2026-12-04).** The catalog design satisfies the pinned C7
> shape (role list/detail, permission columns, assignment relation, states/actions — 12
> `/admin/v1` routes) and raises **no finding** against this doc. Naming outcome (036a §8 Q1 = a):
> permission names are **singular** `user.read`, so this wireframe's `users.read` cell is
> confirmed fictional example data (parent constraint 4) — the singular form matches this doc's
> own *Resource* column, ZITADEL's shipped convention and AuthZEN's `<resource>.<action>` (SD5).
> The system-role rule the drawing only implies (delete disabled) is server-enforced by
> `036a` §8 Q-S1 = b: `tenant-admin` is `is_system` — rename ✗ · delete ✗ · permission
> grant/revoke ✗ · description ✓ · assignments ✓.

---

## 0. Why we're building this

### Problem statement

C7 is the console page where **privilege is defined**: roles, the permissions they carry, and the
users/groups they are assigned to — the data `M3.1` owns and every `M3.3` decision reads. It has no
wireframe, and it is the page most likely to be built badly: a flat, single-screen role editor
cannot scale past a handful of roles; inline permission "chips" invite accidental over-grant; and a
missing confirmation ladder on **Delete role** revokes access across every assigned principal at
once. The catalog shape is also a cross-task contract — `M3.2`/`M3.4`/`M5.1` all read it.

### Value

Fixing the **two-level structure** (roles list → role detail with permissions + assignments, plus a
read-only permission catalog) once matches how the upstream consoles (Keycloak, ZITADEL) organise
this surface, gives `M3.1` a concrete UI contract to design against, and bakes in the read-only
catalog, the assignment search and the destructive ladder before any of it exists in code.

### Criticality & priority

*Product*, part of `UX.4`, **now** — feeds the `M5.1` proof gate ("grant roles; a decision is
denied unless permitted" is `M3`'s, and the admin's way to it is C7). Blast radius if absent/wrong:
this is **privilege administration** — an improvised design risks an assignment control rendered
without a render-time RBAC check, permissions shown as freely editable rather than catalog-driven,
or a delete without confirmation. **Task id + Depends → Done when:** `UX.4` · `UX.0`, `UX.1` →
*wireframes approved; feeds 5.1 + 5.5*. Design-only; parallel-safe with `UX.2`/`UX.3`/`UX.5`.

---

## C7 — Roles list (route `GET/POST …/admin/roles`, list view)

`GET /t/{tenant}/admin/roles` · UI owner `M5.1` (data `M3.1`) · `019` §5.1 C7 · pattern **P1**

**Purpose.** Top level of the two-level structure (parent Q5): an `a-table` of roles with a
**permission catalog as a read-only anchored section below it** — the catalog is a second `<h2>`
on the same route (the `019` route set is sealed; no new URL), so a role admin can scan
"what exists" and "what is granted" on one page. `Create role` is the header CTA (render-time RBAC).

**Slots.** `Title` "Roles & permissions" + `Create role` CTA · `Toolbar` search + result count ·
`Table` columns: Role (name + description), Permissions, Assigned (principals count), Updated,
action `View` → role detail · `a-pagination` · **Permission catalog** section: read-only
`a-table` (Permission, Resource, Description, Bound to — count of roles) with its own search ·
`LiveRegion` · fixed help slot.

**Wireframe**

```
+---------------------------------------------------------------------+
| ◧ Northwind IAM   ·   northwind.example                   admin ▾    |
+-------------------+-------------------------------------------------+
| Dashboard         |  ▼ Roles & permissions                           |
| Users             |  ─────────────────────────────────────────────── |
| Groups            |  [ Search roles                       ] 12 roles |
| Roles & perm.(here)| ────────────────────────────────────────────── |
| Attribute schema  |  | Role                Perm. Assigned Updated  | |
| Sessions          |  | Engineering-lead    8    6       2026-09 View| |
| Security          |  | Support-agent       4    31      2026-08 View| |
|  Signing keys     |  | Billing-admin       6    2       2026-10 View| |
|  Id. providers    |  +-----------------------------------------------+ |
|  Clients          |  ‹ 1  2  ›                                           |
| Audit log         |  ── Permission catalog (read-only) ────────────── |
| Provisioning      |  | [ Search permissions            ]  37 total    | |
| Compliance        |  | users.read     user   List users           9  | |
| Settings          |  | users.write    user   Create/edit users    4  | |
|                   |  | roles.write    role   Create/edit roles    2  | |
|                   |  ⋯                                                   |
|                   |   Need help?  Console documentation               |
+-------------------+-------------------------------------------------+
   (catalog rows are read-only — permissions are granted *through* roles, never edited here)
```

**States (V2).** loading = rows `a-skeleton`. empty = `a-empty-state` "No roles yet" + primary
`Create role`; the catalog section renders its own empty note if the catalog is empty (a genuine
system fault for `M3.1` — alert, not silence). error = `a-alert` + retry above each table; never an
empty 200 (parent attack 10).

---

## C7 — Role detail (assignments + permissions)

`GET/POST …/admin/roles/{role}` rendered from the C7 route's detail view · UI owner `M5.1` (data
`M3.1`) · `019` §5.1 C7 · patterns **P2 + P4**

> **Route note (recorded as amendment R1, parent §8.3).** `019` §5.1 gives C7 one route
> (`…/admin/roles`). The detail view is that route's detail state — `…/admin/roles/{role}`, with the
> `{role}` segment conditional on the roles list existing — recorded here as a `019` §5.2 route-map
> refinement rather than a new page, because a role *cannot* be administered from a list row alone.

**Purpose.** Breadcrumb + `<h1>` (role name + assigned count) → summary strip → **Permissions
section** (the role's permissions as a read-only list with `Add permission` opening a picker over
the catalog; remove per row behind a light confirm — removing a permission *narrows* access and is
reversible) → **Assignments section** (users + groups holding this role, add via `a-combobox`,
remove per row, light confirm) → **danger zone**: `Delete role` behind the destructive ladder (typed
phrase: role name) because deleting a role revokes access for every assigned principal.

**Slots.** `Title` role name + badge (system role ⇒ no delete, disabled with reason — C5) ·
summary strip (permissions, assigned users/groups, updated) · **Permissions** list + `Add
permission` (`a-combobox` over the catalog) + per-row `Remove` · **Assignments** two tables (Users,
Groups) + add form · **Danger zone** `Delete role` (typed phrase) · `Notice` · `LiveRegion`.

**Wireframe**

```
+---------------------------------------------------------------------+
| ◧ Northwind IAM   ·   northwind.example                   admin ▾    |
+-------------------+-------------------------------------------------+
| Dashboard         |  Roles & permissions / Engineering-lead          |
| Users             |  ▼ Engineering-lead   8 permissions              |
| Groups            |  ─────────────────────────────────────────────── |
| Roles & perm.(here)| 8 perms · 6 users · 2 groups · updated 2026-09-18|
| Attribute schema  |  ─────────────────────────────────────────────── |
| Sessions          |  +-- Permissions -----------------------------+ |
| Security          |  | [ Search catalog to add     ] [ Add ]        | |
|  Signing keys     |  | users.read      user   ( Remove )            | |
|  Id. providers    |  | groups.write    group  ( Remove )            | |
|  Clients          |  | ⋯ 6 more                                     | |
| Audit log         |  +--------------------------------------------+ |
| Provisioning      |  +-- Assigned to -----------------------------+ |
| Compliance        |  | Users: Alice Anderson      ( Remove )         | |
| Settings          |  |        Bob Nakamura        ( Remove )         | |
|                   |  | Groups: Engineering         ( Remove )         | |
|                   |  ── Danger zone ─────────────────────────────── |
|                   |  ! 6 users and 1 group lose this access.         |
|                   |    ( Delete role )                               |
|                   |   Need help?  Console documentation             |
+-------------------+-------------------------------------------------+
   (Delete → a-confirm-dialog--danger + typed phrase "Engineering-lead"; Cancel default focus)
```

**States (V2).** loading = summary + sections `a-skeleton`. empty = inline `a-empty-state` on
Permissions ("No permissions yet — Add permission") and on Assignments ("Not assigned to anyone")
(parent §5.2). error = `a-form-summary` at top + field errors in `a-field`; assignment conflict
copy states the conflict plainly ("That group already has this role."). A system/built-in role
renders its destructive control **disabled with a visible reason** or omits it entirely under
render-time RBAC (parent C5/C6.3) — never silently inert.

---

## C7 cross-checks

| Check | C7 list | C7 detail |
| --- | :-: | :-: |
| V1 wireframe drawn (boxed, named slots, default state) | ✓ | ✓ |
| V2a loading state drawn/annotated | ✓ | ✓ |
| V2b empty state drawn where reachable (§5.2) | ✓ | ✓ |
| V2c error channel drawn | ✓ | ✓ |
| V3 only `020b` §3 components / `022` §9.2 `a-confirm-dialog` | ✓ | ✓ |
| V4 destructive ladder + typed phrase (Delete role) | n/a | ✓ |
| V5 PRG + `M1.5` idempotency + only submit disables | ✓ | ✓ |
| V7 render-time RBAC stated (forbidden control not rendered) | ✓ | ✓ |
| V8 no real tenant/PII — examples on `.example` | ✓ | ✓ |
| Contract caveat: UI shape only, `M3.1` owns the data | ✓ | ✓ |

---

## 13. Approval record

| Date | Who | Decision | Evidence |
| --- | --- | --- | --- |
| User review (Status → `APPROVED`) | **user** | **APPROVED** — all open questions answered 2026-10-20; deviations applied to md + HTML companions | chat, 2026-10-20 |

Grilling record lives in the parent: self-grill `024` §8.1, independent `design-critic` round
`024` §8.2 (2026-10-19, APPROVED WITH CHANGES — findings applied). Sub-design amendments are
recorded in `024` §8.3 (this doc: R1 role-detail route).
