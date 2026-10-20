# 024g — Operator (platform) console wireframes (UX.4, pages E1–E6)

> **Status**: `APPROVED` (user approved 2026-10-20). Wireframes drawn (E1–E6); self-grill round 1 recorded in
> the parent (`024` §8.1); independent `design-critic` round recorded 2026-10-19 in the parent
> (`024` §8.2, APPROVED WITH CHANGES, findings applied); user approval pending.
> **Not yet approved.**
> **Parent**: [`024-console-wireframes.md`](024-console-wireframes.md) — read §0–§7 first (shared
> contract, patterns P1–P4, state triad, confirmation ladder, render-time RBAC, §6.3 operator
> identity separation).
> **Pages**: E1–E6 · **Feeds**: `M5.5` (all, new task approved `019` §8 Q10), `M5.4` (E4 onboarding
> data), `directory`/`authn` contracts (E2/E3 tenant rows), `UX.6`.
> **Research**: `R` (cross-tenant operator IA), `019` §5.1/§5.2 Family E notes (own origin,
> `/platform/*`, separate operator identity — §8 Q9/Q11).

All wireframes are drawn **inside the operator shell** (`020c` §3.5: own origin `ops.{host}`,
platform mark + operator menu top bar, three-item nav **Tenants · Platform health · Platform
audit**, **default theme — never tenant-branded, no custom CSS**) — except **E1**, which renders
the shell's **sign-in variant**: platform mark + centered card, no left nav/top bar, the one
operator page without chrome (`024` §8.3 A2). `020b` components by name only;
fictional example data on `.example` and a fictional "Asmita Platform" mark, never a real brand
(parent constraints 4/9, S11).

---

## 0. Why we're building this

### Problem statement

Family E — the cross-tenant operator console on its own origin — has no wireframes, and it is the
surface where **one identity acts on every tenant**: list and inspect tenants, onboard a new one
through `M5.4`'s single audited call, watch platform health, read platform-wide audit. Six pages
built without a design is where the isolation cues break (an operator screen that looks like a
tenant console, a tenant cross-over with no explicit tenant label), where the onboarding call gets
rendered as a blocking spinner over a multi-step operation, and where "Delete tenant" gets shipped
by default because no one drew the reversible path first.

### Value

Drawing E1–E6 on the shared patterns with the **operator-specific amendments** — visually distinct
shell (own origin, default theme, platform mark), **tenant labelled explicitly in every cross-
tenant page header**, staged onboarding progress with result summary (parent Q10), **suspend
instead of delete in v1** (parent Q9) — gives `M5.5` a complete render contract and keeps the
operator/tenant confusion attack (parent §6.3 attack 3) out of the UI by construction.

### Criticality & priority

*Product*, part of `UX.4`, **now** — `M5.5`'s proof gate is "an operator manages tenants across the
platform in the `ops` console", and `019` §6 assigns E1–E6 to `UX.4`. Blast radius if absent/wrong:
cross-tenant actions designed casually are an **isolation defect** (wrong-tenant suspend), a
misrendered onboarding hides a partial provision (tenant usable but unprotected), and health without
text status invites colour-only reading. **Task id + Depends → Done when:** `UX.4` · `UX.0`,
`UX.1` → *wireframes approved; feeds 5.1 + 5.5*. Design-only; parallel-safe with `UX.2`/`UX.3`/
`UX.5`.

---

## E1 — Operator sign-in

`GET/POST /platform/login` (`ops.{host}`) · UI owner `M5.5` · `019` §5.1 E1 · pattern **P3 (form)**

**Purpose.** The **separate operator identity's** entry (parent §6.3, `019` §8 Q11): the operator
shell's **sign-in variant** (`024` §8.3 A2) — platform mark + centered card, **no left nav/top bar**
(the one operator page without chrome, `020c` §3.5) — identifier + password, and an on-screen
statement that **MFA is required** for operators (stronger-MFA posture). Sign-in is a two-step flow:
after the credentials step, step 2 is a **real MFA frame** (TOTP code or passkey), drawn below —
not an annotation. Rendered in the shell's default theme, **no tenant branding anywhere** (this
origin never emits `ui.branding.*`, `020c` §3.5). A tenant admin session cookie on this origin is
simply not accepted (origin-scoped separately) — the UI never offers "sign in with your tenant
account".

**Slots.** `Title` "Platform sign-in" · form: operator identifier, password (`a-password` —
paste/autofill allowed, `020b` §5), `Sign in` · required-MFA note · error summary + field (generic
credential error — no enumeration) · help slot (platform docs).

**Slots (step 2 — MFA).** `Title` "Verify it's you" · one-time code field + `Verify` ·
`Use a passkey` secondary · carried identity (`alex@ops.example`) + `Back to sign-in` · error
summary (wrong/expired code — generic, no enumeration).

**Wireframe (credentials step)**

```
+---------------------------------------------------------------------+
| ◧ Asmita Platform                                                    |
|                                    +----------------------------+    |
|                                    | Platform sign-in           |    |
|                                    | ─────────────────────────  |    |
|                                    | Operator [ alex@ops.example]|    |
|                                    | Password [ ••••••••  ]      |    |
|                                    | [=== Sign in ===]          |    |
|                                    | MFA is required for all    |    |
|                                    | platform operators.        |    |
|                                    +----------------------------+    |
+---------------------------------------------------------------------+
   (operator-shell sign-in variant: platform mark + centered card, no chrome — 024 §8.3 A2)
```

**Wireframe (step 2 — MFA challenge)**

```
+---------------------------------------------------------------------+
| ◧ Asmita Platform                                                    |
|                                    +----------------------------+    |
|                                    | Verify it's you            |    |
|                                    | ─────────────────────────  |    |
|                                    | Code [ •••••• ]            |    |
|                                    | [=== Verify ===]           |    |
|                                    | ( Use a passkey )          |    |
|                                    | alex@ops.example           |    |
|                                    | ( Back to sign-in )        |    |
|                                    +----------------------------+    |
+---------------------------------------------------------------------+
   (wrong/expired code → generic a-form-summary, no account enumeration)
```

**States (V2).** loading = submit button busy. empty = n/a. error = `a-form-summary` + field, copy
coarse and non-enumerating ("Sign-in failed. Check your details and try again."); lockout uses the
rate-limited row of the parent §5.3 taxonomy. Step 2 errors use the same summary pattern: a wrong or
expired code is amber and generic ("That code isn't valid. Try again."), never an account hint. This
page is Family E but is drawn in the operator shell's **sign-in variant** (platform mark + centered
card, no chrome — `024` §8.3 A2); the D-family error treatment for it comes from `UX.5`.

---

## E2 — Tenants list

`GET /platform/tenants` · UI owner `M5.5` · `019` §5.1 E2 · pattern **P1**

**Purpose.** Cross-tenant list: slug, name, region, status, created — the operator's landing page
after E1. `Create tenant` → E4. Because every row is a different tenant, the **slug column is the
primary key visually** (it is what the operator says out loud), and status is text+dot, never
colour-only (C6).

**Slots.** `Title` "Tenants" + `Create tenant` CTA · `Toolbar` search (slug/name) + status filter +
count · `Table`: Tenant (slug + name), Region, Status (`a-badge` active/suspended/provisioning),
Created, action `View` → E3 · `a-pagination` · `LiveRegion` · fixed help slot.

**Wireframe**

```
+---------------------------------------------------------------------+
| ◧ Asmita Platform                                  alex ▾    Help    |
+-------------------+-------------------------------------------------+
| Tenants (here)    |  ▼ Tenants                      [ + Create tenant]|
| Platform health   |  ─────────────────────────────────────────────── |
| Platform audit    |  [ Search slug or name        ] [ status ▾ ] 24  |
|                   |  ─────────────────────────────────────────────── |
|                   |  | Tenant (slug)     Region   Status     Act    | |
|                   |  | northwind  Northwind    eu-1  ● active  View | |
|                   |  | contoso    Contoso      us-1  ● active  View | |
|                   |  | fabrikam   Fabrikam     eu-1  ○ susp.   View | |
|                   |  | acme-labs  Acme Labs    ap-1  ○ prov.   View | |
|                   |  +-----------------------------------------------+ |
|                   |  ‹ 1  2 ›                                           |
|                   |   Need help?  Platform operations guide            |
+-------------------+-------------------------------------------------+
   (every row's View opens E3 with that slug as the explicit tenant label)
```

**States (V2).** loading = rows `a-skeleton`. empty = `a-empty-state` "No tenants yet" + primary
`Create tenant`. error = alert + retry above the table; never an empty 200 (parent attack 10).
Status badges carry visible text (`active`/`suspended`/`provisioning`) alongside the dot (C6).

---

## E3 — Tenant detail / status

`GET /platform/tenants/{id}` · UI owner `M5.5` · `019` §5.1 E3 · patterns **P2 + P4**

**Purpose.** The cross-tenant detail: **the tenant is named in the page header** on every view
(parent §6.3 attack 3 — an operator must never wonder which tenant they are looking at). Summary
strip (region, config profile, users/groups counts, created, status) → read-only **effective
config** glance (grouped key/value, same source chips as C14 — view here, edit goes to the tenant's
own C14 by the tenant admin, not the operator) → actions: **Suspend** (light confirm, reversible —
parent Q9) / **Activate** → **danger zone**: `Cancel onboarding` only while `provisioning`
(light confirm); **no delete-tenant in v1** (parent Q9 — the ladder may add it later without
redesign).

**Slots.** `Title` "northwind (eu-1)" + status badge + "Platform view" chip (shell cue) · summary
strip · **Configuration** read-only panels (profile, capabilities on/off) · **Console URL**
(`a-code` copy-chip — where this tenant's admins sign in) · actions `Suspend`/`Activate` · danger
zone (cancel provisioning only) · `Notice` · `LiveRegion`.

**Wireframe**

```
+---------------------------------------------------------------------+
| ◧ Asmita Platform                                  alex ▾    Help    |
+-------------------+-------------------------------------------------+
| Tenants           |  Tenants / northwind                             |
| Platform health   |  ▼ northwind  eu-1  [● active]  [ Platform view ] |
| Platform audit    |  ─────────────────────────────────────────────── |
|                   |  4,102 users · 88 groups · profile eu-standard   |
|                   |  created 2026-06-02 · console:                   |
|                   |  https://app.example/t/northwind (copy)           |
|                   |  ─────────────────────────────────────────────── |
|                   |  +-- Effective configuration (read-only) -------+ |
|                   |  | self_registration  on      source: profile   | |
|                   |  | scim_provisioning  off     source: default   | |
|                   |  +--------------------------------------------+ |
|                   |  ( Suspend )   ( Activate )                       |
|                   |  ── Danger zone ─────────────────────────────── |
|                   |  ( Cancel onboarding )   [only while provisioning] |
|                   |   Need help?  Platform operations guide           |
+-------------------+-------------------------------------------------+
   (Suspend → a-confirm-dialog "Suspend northwind? Its users cannot sign in until reactivated.")
```

**States (V2).** loading = summary + config `a-skeleton`. empty = unknown slug → the D6 surface
(`UX.5`), not an empty tenant card. error = suspend/activate failure restores status + `a-alert`;
status shown is always the server's latest after a swap (`LiveRegion` announces). A tenant in
`provisioning` shows the staged state and only the cancel action (parent §5.2 relation-style empty
for config: "Configuration loads when onboarding completes").

---

## E4 — Create / onboard tenant

`GET/POST /platform/tenants/new` · UI owner `M5.5` (data `M5.4`) · `019` §5.1 E4 ·
pattern **P3 + staged job (parent Q10)**

**Purpose.** Form (slug, display name, region select, config profile select) → submit performs
`M5.4`'s **one audited call**, and the page becomes a **staged progress view** — the three stages
`M5.4`'s Done-when names (**provision → RLS → seeds**) render as they complete (§5.1: honest latency,
never a blocking spinner that can outlive the request; htmx polls the status region) → **result
summary**: slug, region, console URL (copy-chip). Failure names the failed stage and what was/was
not created (job-failure taxonomy).

**Slots.** `Title` "Create tenant" · `Forms`: slug (pattern hint, immutable after create), display
name, region select, profile select · `Submit` `Create tenant` · **progress region** (`a-progress`
+ stage list with per-stage `a-badge` pending/running/done) · **result** `a-panel` (slug, region,
console URL, "View tenant →" to E3) · `Error` summary + field + stage-failure copy · `LiveRegion`.

**Wireframe**

```
+---------------------------------------------------------------------+
| ◧ Asmita Platform                                  alex ▾    Help    |
+-------------------+-------------------------------------------------+
| Tenants           |  Tenants / Create tenant                         |
| Platform health   |  ▼ Create tenant                                 |
| Platform audit    |  ─────────────────────────────────────────────── |
|                   |  Slug *      [ contoso-electric               ] |
|                   |  Display *   [ Contoso Electric               ] |
|                   |  Region *    [ eu-1 ▾ ]   Profile [ default ▾ ]  |
|                   |  [=== Create tenant ===]  ( Cancel )              |
|                   |  ── Onboarding (after submit) ────────────────── |
|                   |  1. Provision schema      ● done                 |
|                   |  2. Apply RLS policies    ● done                 |
|                   |  3. Seed defaults         ◐ running              |
|                   |  Usually takes under a minute.                   |
|                   |  ── Result (on success) ─────────────────────── |
|                   |  contoso-electric · eu-1                         |
|                   |  https://app.example/t/contoso-electric (copy)   |
|                   |  ( View tenant → )                               |
|                   |   Need help?  Platform operations guide          |
+-------------------+-------------------------------------------------+
   (success → audited one-call done; result panel + LiveRegion "Tenant created")
```

**States (V2).** loading = button busy + stage list in progress (poll announced politely). empty =
n/a (form). error = field validation (slug pattern/duplicate — amber conflict: "A tenant with that
slug already exists."); **stage failure** is red and states exactly which stage stopped, that earlier
stages completed, and the recovery path ("Seeding failed after the schema was provisioned. Retry
seeding, or contact platform engineering." — never "something went wrong"); submit disabled during
submit with reason-free busy state, inputs stay enabled (C5).

---

## E5 — Platform health

`GET /platform/health` · UI owner `M5.5` · `019` §5.1 E5 · pattern **P2-lite (single-panel view)**

**Purpose.** Operator-facing render of the platform health matrix (the gateway's extended
`/health/details` data, surfaced as HTML here): one card per component (gateway, Postgres, migration
version, outbox relay, cache) with **text status + detail** — never colour alone (C6) — plus a
last-checked timestamp and manual `Refresh`. This is the page an operator loads *before* E4 on a
flaky morning.

**Slots.** `Title` "Platform health" · `Refresh` secondary + last-checked time · `a-card` grid:
component name, status text (`ok`/`degraded`/`down` as `a-badge` + word), one detail line (version,
latency, migration count), optional `a-alert` banner when anything is degraded · `LiveRegion`
announces refresh results.

**Wireframe**

```
+---------------------------------------------------------------------+
| ◧ Asmita Platform                                  alex ▾    Help    |
+-------------------+-------------------------------------------------+
| Tenants           |  ▼ Platform health        checked 12:04 (Refresh)|
| Platform health   |  ─────────────────────────────────────────────── |
| Platform audit    |  ! Relay lag 42s (degraded) — still within SLO.   |
|                   |  +-- Gateway ----+ +-- Postgres ----------+ +-- |
|                   |  | ● ok          | | ● ok   16 · 3.1 ms    | | |
|                   |  | v0.8.4        | | migrations 000010     | | |
|                   |  +---------------+ +-----------------------+ | |
|                   |  +-- Outbox relay+ +-- Cache --------------+     |
|                   |  | ● degraded    | | ● ok                  |     |
|                   |  | lag 42s       | | hit 96%               |     |
|                   |  +---------------+ +-----------------------+     |
|                   |   Need help?  Platform operations guide           |
+-------------------+-------------------------------------------------+
```

**States (V2).** loading = cards `a-skeleton` with `aria-busy`. empty = n/a (health always has
components); a missing component row is `unknown` with text, never an absent card. error = if the
health query itself fails: `a-alert` danger "Health data unavailable" + Refresh — **never** a grid
of implied-OK cards (parent attack 10: silent deny reads as healthy).

---

## E6 — Platform audit (cross-tenant)

`GET /platform/audit` · UI owner `M5.5` · `019` §5.1 E6 · pattern **P1**

**Purpose.** The cross-tenant read of the append-only audit log (`M1.7`): same row vocabulary and
filters as the tenant's C13 viewer — which lives in **`UX.5`** (parent §3: C13 is not redrawn
here) — plus the **Tenant column and tenant filter**, because every row on this page belongs to
*some* tenant. It is a P1 list: time, tenant, actor, action, result, pagination; `Export` mirrors
`UX.5`'s export affordance if/when C13 defines one (contract cross-reference, not a new query shape).

**Slots.** `Title` "Platform audit" · `Toolbar` tenant select (all/one), action-class filter, date
range, count · `Table`: Time, Tenant (slug), Actor (**raw actor id**, never an email — `UX.5` §3 S1),
Action (**human label**, raw token in the row's detail), Result (`a-badge` allow/deny) ·
`a-pagination` · `LiveRegion` · fixed help slot.

**Wireframe**

```
+---------------------------------------------------------------------+
| ◧ Asmita Platform                                  alex ▾    Help    |
+-------------------+-------------------------------------------------+
| Tenants           |  ▼ Platform audit                                |
| Platform health   |  ─────────────────────────────────────────────── |
| Platform audit    |  [ Tenant ▾ ] [ action ▾ ] [ from ▾ to ▾ ]  1.2k |
| (here)            |  ─────────────────────────────────────────────── |
|                   |  | Time     Tenant      Actor        Act   Res  | |
|                   |  | 12:04    northwind   admin      User created  allow| |
|                   |  | 11:58    contoso     admin      Role updated  allow| |
|                   |  | 11:52    fabrikam    svc-provisioner  User updated deny | |
|                   |  +-----------------------------------------------+ |
|                   |  ‹ 1  2  3 … 41  ›                                  |
|                   |   Need help?  Platform operations guide           |
+-------------------+-------------------------------------------------+
   (row vocabulary, filters and copy follow UX.5's C13 contract — same audit table, tenant-scoped view)
```

**States (V2).** loading = rows `a-skeleton`. empty = filter-result empty ("No audit entries match
these filters" + Clear filters); a true global empty (fresh platform) shows the empty note — both
distinguished from error (parent §5.2/attack 10). error = alert + retry, table not rendered as empty
success. `deny` rows are text + badge (C6); no PII beyond actor id and resource id per rule 9.

---

## E1–E6 cross-checks

| Check | E1 | E2 | E3 | E4 | E5 | E6 |
| --- | :-: | :-: | :-: | :-: | :-: | :-: |
| V1 wireframe drawn (boxed, named slots, default state) | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ |
| V2a loading/running drawn | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ |
| V2b empty state drawn where reachable | n/a | ✓ | ✓ | n/a | ✓ | ✓ |
| V2c error channel drawn | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ |
| V3 only `020b` §3 components | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ |
| V4 ladder: light confirm (suspend/cancel); **no delete in v1** (Q9) | n/a | n/a | ✓ | ✓ | n/a | n/a |
| V5 PRG + `M1.5` idempotency + only submit disables | ✓ | n/a | ✓ | ✓ | n/a | n/a |
| V7 render-time RBAC + separate operator identity stated | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ |
| V8 no real tenant/PII; fictional platform mark; `.example` everywhere | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ |
| Operator shell: default theme, no custom CSS, 3-item nav | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ |
| Cross-tenant header labels the tenant (attack 3) | n/a | ✓ | ✓ | ✓ | n/a | ✓ |
| E1 in operator-shell sign-in variant + real MFA step-2 frame (`024` §8.3 A2) | ✓ | n/a | n/a | n/a | n/a | n/a |
| Patterns recorded: E1 = P3, E5 = P2-lite (`024` §8.2 finding 6) | ✓ | n/a | n/a | n/a | ✓ | n/a |

---

## 13. Approval record

| Date | Who | Decision | Evidence |
| --- | --- | --- | --- |
| User review (Status → `APPROVED`) | **user** | **APPROVED** — all open questions answered 2026-10-20; deviations applied to md + HTML companions | chat, 2026-10-20 |

Grilling record lives in the parent: self-grill `024` §8.1, independent `design-critic` round
`024` §8.2 (2026-10-19, APPROVED WITH CHANGES — findings applied). Sub-design amendments are
recorded in `024` §8.3 (this doc: A2 operator-shell sign-in variant).

**Cross-design reconciliation (2026-10-19, `UX.4`⇄`UX.5`):** E6's audit rows were reconciled to
the `025` §3 S1 audit row contract its own purpose text adopts ("same row vocabulary … as C13") —
the actor cell now renders the **raw actor id** (never an email) and the action cell the **human
label**, replacing the earlier `admin@…` / `user` example values. The Actor/Action slot text names
both rules explicitly.
