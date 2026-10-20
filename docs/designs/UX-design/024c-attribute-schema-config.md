# 024c — Attribute schema wireframes (UX.4, page C8)

> **Status**: `APPROVED` (user approved 2026-10-20). Wireframe drawn (C8); self-grill round 1 recorded in
> the parent (`024` §8.1); independent `design-critic` round recorded 2026-10-19 in the parent
> (`024` §8.2, APPROVED WITH CHANGES, findings applied); user approval pending.
> **Not yet approved.**
> **Parent**: [`024-console-wireframes.md`](024-console-wireframes.md) — read §0–§7 first (shared
> contract, patterns P1–P4, state triad, confirmation ladder, render-time RBAC).
> **Pages**: C8 · **Feeds**: `M5.1` (UI), **`M1.3` (compiled schema + versions + publish — data
> contract)**, `M3.4` (sensitivity drives redaction elsewhere), `UX.6`.
> **Research**: `R` (schema/version admin patterns), `M1.3` design (`010`) for the store semantics.

Drawn **inside the console shell** (`020c` §3.4); `020b` components by name only — the attribute
editor uses **`a-drawer`** (console-only, `020b` Q1); fictional example data on `.example`
(parent constraints 4/9).

---

## 0. Why we're building this

### Problem statement

C8 is the admin surface for the per-tenant declarative user-profile schema that `M1.3` compiles —
the contract that decides which attributes registration (`021`/`022` B2) and the profile page
collect, validate and redact. It has no wireframe. It is also the one console page whose writes are
**versioned and immutable**: editing does not mutate a published version, it drafts one, and
**Publish** is an integrity-checked commit that must fail closed and say so. An improvised design
would put a raw JSON box on screen (inviting paste-borne schema errors with no server-side field
validation), hide the version story entirely, or render a publish failure as a generic 500 — on the
page where a bad schema silently breaks every profile form in the tenant.

### Value

A **form-based attribute table + drawer editor + explicit versions/publish model** (parent Q6) keeps
server-side validation as the only authority (`019` §5.6), makes the draft→publish ladder visible,
and gives `M1.3`'s store (row-lock publish, integrity/drift deny-closed) a UI contract to satisfy.
`M5.1` builds a render decision; the sensitivity vocabulary drawn here is the same one `M3.4` reads.

### Criticality & priority

*Product*, part of `UX.4`, **now** — feeds the `M5.1` proof gate ("attribute schema versioned and
validated" proven in `M1.3`, admin-visible here). Blast radius if absent/wrong: the schema drives
registration/profile validation for the whole tenant; a wrong publish UI (silent overwrite, no
integrity feedback) is a data-integrity defect, and a missing sensitivity control mis-grades PII
handling. **Task id + Depends → Done when:** `UX.4` · `UX.0`, `UX.1` → *wireframes approved; feeds
5.1 + 5.5*. Design-only; parallel-safe with `UX.2`/`UX.3`/`UX.5`.

---

## C8 — Attribute schema (versions / attribute editor / publish)

`GET/POST /t/{tenant}/admin/attribute-schema` · UI owner `M5.1` (data `M1.3`) · `019` §5.1 C8 ·
patterns **P2 (detail) + P3 (editors) + confirmed Publish**

**Purpose.** One page, three regions: (1) **schema status strip** — current published version,
draft status, attribute count against the 2048 hard ceiling (`M1.3` Q13), last published;
(2) **attribute table** — form-based, one row per attribute, each row editable via **`a-drawer`**
(parent Q6: no raw-JSON mode in v1) and addable via the same drawer; (3) **versions + publish
bar** — published history (append-only) and, when a draft exists, `Publish version` behind a
**light confirm** with the integrity-check failure path drawn as a genuine red error (parent §5.3).
Edits are **draft-only** until publish: the strip always says which version is live.

**Slots.** `Title` "Attribute schema" · status strip (`a-panel`: live version `v4`, draft `v5
(draft, 2 edits)`, attributes `48 / 2048`, published 2026-10-12) · `Table` columns: Attribute
(name, key), Type, Required, Sensitivity (`a-badge`: none/normal/sensitive), Store
(`user_metadata` | `app_metadata` trust split), editable state, action `Edit` → `a-drawer` ·
header actions: `Add attribute` (drawer) + `Publish version` (only when a draft exists) ·
**Versions** table (version, published, attributes, status: published/superseded) · `a-drawer`
form: name, key (immutable once published — readonly with reason), type, required checkbox,
sensitivity select, trust split select, description + `Save` / `Remove from draft` · `Error`
summary + field errors (drawer) · `Notice` · `LiveRegion`.

**Wireframe**

```
+---------------------------------------------------------------------+
| ◧ Northwind IAM   ·   northwind.example                   admin ▾    |
+-------------------+-------------------------------------------------+
| Dashboard         |  ▼ Attribute schema                              |
| Users             |  ─────────────────────────────────────────────── |
| Groups            |  Live v4 · draft v5 (2 edits) · 48/2048 attrs    |
| Roles & perm.     |  last published 2026-10-12 by admin@northwind     |
| Attribute sch.(here) ───────────────────────────────────────────── |
| Sessions          |  [=== Publish version ===]  ( Discard draft )     |
| Security          |  ─────────────────────────────────────────────── |
|  Signing keys     |  | Attribute     Type      Req  Sens.  Store     | |
|  Id. providers    |  | displayName   string    ✓    normal user_meta  | |
|  Clients          |  | employeeId    string    ✓    sensitive app_meta | |
| Audit log         |  | department    string    –    none    user_meta  | |
| Provisioning      |  | ⋯ 45 more                       ( Edit )       | |
| Compliance        |  +-----------------------------------------------+ |
| Settings          |  ── Versions (append-only) ────────────────────── |
|                   |  | v4  published 2026-10-12  48 attrs   current   | |
|                   |  | v3  published 2026-09-01  45 attrs             | |
|                   |   Need help?  Console documentation               |
+-------------------+-------------------------------------------------+
   Add/Edit → a-drawer: | Attribute key [ employeeId   ] (readonly if published)
                       | Type [string ▾] [x] Required  Sens. [sensitive ▾]
                       | Store [ app_metadata ▾ ]   [ Save ] ( Cancel )
```

**States (V2).** loading = strip + table `a-skeleton`; drawer body `a-skeleton` while loading.
empty = brand-new tenant: `a-empty-state` "No attributes defined — Add attribute" with the defaults
note (core fields still exist; the drawer explains what `user_metadata` vs `app_metadata` means).
error = **two channels in the drawer and on the page** (C3): duplicate key "An attribute with that
key already exists." (amber conflict); **publish integrity failure** (red, genuine fault):
"Publishing failed a schema integrity check. No version was changed. Review the draft and try
again." (parent §5.3) — the live version must be untouched and the strip must still show it.
Publishing with no draft disables the button **with a visible reason** (C5).

---

## C8 cross-checks

| Check | C8 |
| --- | :-: |
| V1 wireframe drawn (boxed, named slots, default state) | ✓ |
| V2a loading state drawn/annotated (incl. drawer) | ✓ |
| V2b empty state drawn (new tenant) | ✓ |
| V2c error channel drawn (field + publish integrity failure) | ✓ |
| V3 only `020b` §3 components (`a-drawer`, `a-badge`, `a-panel`) | ✓ |
| V4 publish uses light confirm; no typed-phrase ladder (reversible until publish) | ✓ |
| V5 draft edits are `<form>` + PRG/`200` fragment + `M1.5` idempotency | ✓ |
| V7 render-time RBAC stated (schema · Write not rendered otherwise) | ✓ |
| V8 no real tenant/PII — examples on `.example` | ✓ |
| Versions immutable / publish append-only matches `M1.3` | ✓ |

---

## 13. Approval record

| Date | Who | Decision | Evidence |
| --- | --- | --- | --- |
| User review (Status → `APPROVED`) | **user** | **APPROVED** — all open questions answered 2026-10-20; deviations applied to md + HTML companions | chat, 2026-10-20 |

Grilling record lives in the parent: self-grill `024` §8.1, independent `design-critic` round
`024` §8.2 (2026-10-19, APPROVED WITH CHANGES — findings applied). Sub-design amendments are
recorded in `024` §8.3 (none bind this doc).
