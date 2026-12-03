# 028 — Handoff spec (`spec.md`) — UX.6 design proposal

| | |
| --- | --- |
| **Status** | `APPROVED` (user approved 2026-10-21; §7 Q1–Q4 answered — recorded in §9) |
| **Part** | `UX` (`docs/designs/UX-design/`) |
| **Task** | `UX.6` — handoff spec: consolidated wireframe set + interaction notes, reviewable as one doc |
| **Depends** | `UX.2` (`021*`), `UX.3` (`022*`), `UX.4` (`024*`, approved `024` §11, 2026-10-20 — **note the `024`/`024a` header tail still reads "Not yet approved"; §11 and `MILESTONES.md` UX.4 `[x]` are binding**), `UX.5` (`025*`) — all `APPROVED` |
| **Done when** | `docs/designs/UX-design/spec.md` approved by user; build tasks `M2.5`/`M5.1` unblocked |
| **Feeds** | `M2.5` (auth + account builds), `M5.1` (admin console), `M5.5` (operator console) |
| **Research** | `docs/research/2026-10-21-technical-design-handoff-spec.md` (cited as `R`) |
| **Companion** | `028-handoff-spec.html` (same dir) at review time |
| **Related** | `019` (inventory), `020`/`020a`/`020b`/`020c` (foundation + ADR `003`), `021*`/`022*`/`024*`/`025*` (wireframes), `docs/index.md` (the index pattern `spec.md` mirrors), `docs/STRUCTURE.md` |

---

### Why We're Building This

#### Problem statement

The UX track produced **24 approved design docs** across five families (A auth-flow, B
self-service, C console, E operator, D error/state) plus a token/component/shell foundation —
each independently authoritative for its own concern, and each approved at a different time.
A build engineer picking up `M2.5` or `M5.1` today has no single entry point: no reading order,
no map from *"the page I must build"* to *"the doc + section that specifies it"*, no shared
acceptance test, and no consolidated accessibility gate. The tracker names this gap directly —
`M2.5` and `M5.1` both list **`UX.6`** in *Depends*, and `MILESTONES.md` records the intent:
*"the handoff spec is the 'design done' signal for 2.5 and 5.1."* Without it, each build task
re-derives which docs bind it, and the first engineer to do so silently becomes the de facto
consolidator.

#### Value

- **One entry point for two build tasks.** `spec.md` turns 24 approved docs into a walkable
  index: *page → owning doc § → acceptance test*, so `M2.5`/`M5.1`/`M5.5` never guess what
  binds them. It is the artifact the UX proof gate is walked against.
- **Makes the accessibility gate explicit and testable.** WCAG 2.2 AA currently lives as a
  property of the foundation (`020` standards table, `020b` a11y matrix) and per-page notes;
  the handoff carries the *acceptance* form — the criteria a reviewer checks, by number.
- **Protects the single-authority rule.** The repo forbids duplicate authorities. A handoff
  that *restates* tokens/components/wireframes would create a second source of truth for the
  whole UX track at once — the largest possible drift surface. Designing it as an **index +
  gate** (link, don't copy) is the only shape that adds a map without adding an authority
  (`R` Key Finding 2; the in-repo precedent is `docs/index.md`).

#### Criticality & priority

- **Blast radius if absent:** `M2.5`, `M5.1` and `M5.5` stay formally blocked; the two UI
  builds proceed on divergent assumptions about what the approved designs require.
  **If wrong:** a *restating* handoff is worse than none — it becomes a competing authority that
  drifts from the owner docs the moment one is amended (three have already been amended:
  `022*` grace/restore, `024*` onboarding picker, `025*` custom range/CSV/suspended-tenant).
  A handoff that misses the a11y gate lets WCAG failures reach build-freeze.
- **Priority:** **product** (it *is* the UX track's closing deliverable and the gate for two
  product builds), **now** — last UX task, immediately before the builds it unblocks. It creates
  no schema, no config, and exactly one line of code wiring (the `ENTRY_POINTS` addition, §1.1):
  otherwise docs-only. **Parallel-safe:** no (it depends on all four
  wireframe families, all `APPROVED`).
- **Task id + Depends → Done when:** `UX.6` · `UX.2`, `UX.3`, `UX.4`, `UX.5` → *`spec.md`
  approved by user; build tasks in 2.5/5.1 blocked until then*. Downstream: `M2.5`, `M5.1`, `M5.5`.

---

### 0. The central design decision — index+gate, not a consolidated copy

`UX.6`'s wording ("consolidated wireframe set … reviewable as one doc") can be read two ways,
and the choice determines whether the deliverable helps or harms the repo. This is the decision
the rest of the doc hangs on.

| Option | What it means | Why accepted / rejected |
| --- | --- | --- |
| **A — Index + gate (recommended)** | `spec.md` is an entry point: reading order, an ownership map (`page/family → owner doc §`), the normative acceptance checklist (build + WCAG 2.2 AA), and a precedence clause. It **links** to every owner doc and restates nothing that an owner already defines. | **Chosen.** `R` Key Findings 1–3, 6: handoffs link to the design system rather than reproduce it; a restating consolidation doc drifts (SSOT literature, Wikipedia Summary-style "synchronization" failure); index docs mark normative vs informative and state precedence (ISO/W3C). Mirrors the in-repo `docs/index.md` pattern. Adds a map, adds **no** authority. |
| **B — Self-contained consolidated spec** | `spec.md` re-states tokens, components, shells and every page's wireframe so a reader never opens another doc. | **Rejected.** It becomes a second authority for all 24 docs simultaneously — exactly the duplicate-authority risk the repo forbids and that `docs/index.md` was created to avoid. Three UX docs were amended *after* their neighbours were approved; a copy would already be stale. It also multiplies review cost: every future amendment would need a second edit, with drift undetectable. |
| **C — Two artifacts** (a handoff spec + a separate QA checklist) | Split the "build from this" doc from the "verify against this" doc. | **Rejected (v1).** `R` open question 1 notes the practitioner distinction is real, but the milestone names **one** path (`docs/designs/UX-design/spec.md`). Ship one doc with two clearly separated, labelled sections; split only if the checklist outgrows the doc (`R` Q1 recommendation). |

**Consequence (what `spec.md` therefore is *not*).** It does not define a token, a component, a
shell, a route, a page wireframe, a state, an audit row, or a guardrail. Every one of those has
an owner (§2). If `spec.md` ever needs to say *what* a token is, the answer is a link, not a
paragraph.

---

### 1. Scope

#### 1.1 In scope

- **The `spec.md` document itself** — its structure, its normative/informative split, its
  precedence clause, and its per-family ownership + traceability tables (§3).
- **The reading order** a build engineer follows: foundation → shell → family → page.
- **The ownership / traceability map** — every page A1–A16, B1–B10, C1–C16, E1–E6 and every
  Family-D state D1–D8 → owning doc § → the task that builds it → its acceptance test.
- **The normative acceptance checklist** — the build-side acceptance items and the WCAG 2.2 AA
  gate, keyed by success-criterion number (§5).
- **The cross-cutting constraints carried once** into the gate (tenant/route rules, step-up
  points, custom-CSS boundary, PII rule) — as *citations*, not restatements (§4).
- **The open-items register** — prerequisites and deferred items the builds inherit, each with
  its owning milestone (§6).
- **The HTML companion** `028-handoff-spec.html` (the design doc's companion per AGENTS.md);
  `spec.md` itself is Markdown-only, like every design doc, and gets its own companion when it
  is presented for review.
- **One wiring change:** add `docs/designs/UX-design/spec.md` to the `ENTRY_POINTS` list in
  `scripts/check-docs-links.sh` (§3), so the handoff's owner-doc links are actually link-checked
  by `make docs-links`. This is required for §12's freshness item to be achievable — see §3.

#### 1.2 Out of scope (explicitly deferred)

- **Any change to an owner doc** — `019`–`025**` are `APPROVED`; this design does not re-open,
  re-word or re-approve them. A gap found while indexing is recorded as an **open item** (§6),
  never fixed silently here.
- **The builds** — `M2.5`, `M5.1`, `M5.5` own implementation. `spec.md` gates them; it does not
  implement.
- **A generator/tooling** — the HTML companions stay ad-hoc (AGENTS.md). `spec.md` is
  hand-authored Markdown; no DTCG/Style-Dictionary adoption (that would be `020a`'s decision).
- **A new authority for anything.** If a fact has an owner, `spec.md` links; it never becomes
  the owner of that fact.
- **Versioning scheme changes to the owner docs** — the design may record owner-doc approval
  dates (§7 Q3) but does not introduce a new status/pin convention for them.

---

### 2. Constraints (inherited — none may be re-litigated here)

1. **One authority per kind of knowledge** (repo rule; `docs/index.md`). Owner docs are fixed:
   - Inventory, routes, page ids, owners → `019` §5.1–§5.2.
   - Tokens, palette, branding slots, custom-CSS control spec → `020a`.
   - Components + a11y state matrix → `020b`.
   - Shells, composition, focus order, asset/head contract → `020c`.
   - Render stack → ADR `003`.
   - Auth pages A1–A16 → `021` + `021a`/`021b`/`021c`.
   - Account pages B1–B10 → `022` + `022a`/`022b`/`022c`.
   - Console/operator pages C1–C16, E1–E6 → `024` + `024a`–`024g` (C13 → `025a`).
   - Audit row contract + Family D → `025` + `025a`/`025b`.
   - Tenant config registry (`ui.branding.*`, grace key, …) → `017`/`G1`.
2. **No code, schema, event or config change beyond one line** — the only code touch in UX.6 is
   adding `spec.md` to `ENTRY_POINTS` in `scripts/check-docs-links.sh` (§1.1, §3). Otherwise the
   same docs-only posture as `019`–`025`.
3. **No tenant/PII data in any artifact** (STRUCTURE rule 7). Every example in `spec.md` stays
   fictional on reserved TLDs (`.example`/`.test`).
4. **Small-libs / no-build policy** — no tool, generator or dependency is introduced. The only
   code touch is **one line added to `ENTRY_POINTS`** in the existing `scripts/check-docs-links.sh`
   (§1.1, §3) so `spec.md`'s links are link-checked; the checker itself is unchanged.
5. **WCAG 2.2 AA is already committed** (`020` standards table; `020b` a11y matrix). `spec.md`
   does not set a new a11y target — it carries the *acceptance* form of the existing one.
6. **`MILESTONES.md` and `docs/STRUCTURE.md` are updated in the same change** that creates
   `spec.md` (register the path; tick the `UX.6` row on approval). Only the user flips status.

---

### 3. The `spec.md` structure (what UX.6 produces)

`spec.md` is one Markdown doc under `docs/designs/UX-design/`, sibling to the owners it indexes.
Proposed table of contents (every section labelled **normative** or **informative**):

| § | Section | Kind | Content (and what it must NOT do) |
| --- | --- | --- | --- |
| 1 | **Purpose & precedence** | informative | States in ≤5 lines: this doc *indexes and gates*; **the owner doc is authoritative for its concern**; where `spec.md` and an owner disagree, **the owner wins** and `spec.md` is corrected. **Records one approval-date line per family** (Q3): `019` 2026-10-16 · `020*` 2026-10-16 · `021*` 2026-10-17 · `022*` 2026-10-20 · `024*` 2026-10-20 · `025*` 2026-10-20 — so a later amendment of an indexed doc is visibly a "re-check" signal. Must not restate a rule. |
| 2 | **Reading order** | informative | foundation (`020`/`020a`/`020b`/`020c`, ADR `003`) → shell for the family → family umbrella (`021`/`022`/`024`/`025`) → the page's sub-design. One line of *why* per hop. Links only. |
| 3 | **Ownership & traceability map** | informative | The core table: `page/family → owning doc § → building task → acceptance test`. Covers A1–A16, B1–B10, C1–C16, E1–E6, D1–D8. A link per row; **no wireframe content**. **Family D rows differ in shape** — D1–D8 have no page and no route (they are *triggers*, `019` §5.1 Family D), so their row is `trigger → owning doc § → observable assertion` (e.g. D7 empty-state → `025b` → "list renders `a-empty-state`"). |
| 4 | **Cross-cutting constraints (cited once)** | informative | The handful of rules that bind *every* page — tenant/route deny-closed rule (`019` §5.2), render-time RBAC (`019` §5.6), step-up moments (`019` §5.6 + `021`/`022`), custom-CSS boundary (`019` §5.7 + `020a` §9), PII rule (rule 7) — each a **citation with a one-line summary**, never the rule's text. |
| 5 | **Acceptance checklist — build** | **normative** | Per build task (`M2.5`, `M5.1`, `M5.5`): the items that must be demonstrated, each `item → owning doc § → test/verify command`. |
| 6 | **Acceptance checklist — WCAG 2.2 AA** | **normative** | The a11y gate: the AA success criteria a reviewer verifies, by number, scoped to whole flows (registration = one *complete process*). Names the four 2.2-new AA criteria + 3.3.8 (Q4 in §7). |
| 7 | **Open items the builds inherit** | informative | Prerequisites flagged by the wireframe docs, each with identity + owning milestone (§6 below). |
| 8 | **Decisions & change log** | informative | The user decisions taken while producing `spec.md` (§7/§9) and any future supersede note. |

**Traceability form (both checklists).** Every row is three columns — *acceptance item* →
*owning doc §* → *test / verify command* — i.e. a bidirectional requirements-traceability matrix
(`R` Key Finding 4). Its right-hand column names a concrete command (`make check`, a
`go test ./modules/...` target, the `020b` §9 axe-core/CI check once it lands); its middle column
is a Markdown link to the owner doc §.

**Freshness is CI-enforced — but only because UX.6 adds `spec.md` to the link checker.**
Two grill rounds established that this is **not** true today and cannot be assumed:
`scripts/check-docs-links.sh:31-40` checks a **fixed `ENTRY_POINTS` list** (root docs + the five
architecture docs + `security/threat-model.md`), and every check loop iterates only those files
(`:200`, `:207`, `:226`). **`docs/designs/UX-design/spec.md` is not an entry point, so no link in
it would be checked.** The research report (`R`:221) assumed the guard would catch a `spec.md`
link to a renamed owner doc; that assumption is wrong against the actual script. Therefore UX.6
**must, in the same change**, add `docs/designs/UX-design/spec.md` to `ENTRY_POINTS` — otherwise
the "a renamed owner doc fails CI" claim is false and the whole checklist-drift mitigation is
illusory. This is the one in-scope code change UX.6 makes (§1.1), and it is what makes §12's
"link guard green" item achievable.

**Precedence & normativity mechanics** (`R` Key Findings 3, 6):

- Section headings carry **(normative)** / **(informative)**, per ISO/W3C convention.
- RFC-2119 keywords ("MUST") appear **only** in the two normative checklists, and only where
  conformance genuinely needs tightening — not as general prose (`R` #3 caveat).
- `spec.md` is **superseded, not edited**, if the UX track re-opens materially (mirrors ADR
  practice, `R` Key Finding 6): a new note in §8 points at the replacement.

---

### 4. What the gate carries, and where each piece lives

The gate is useful only if a builder can go from *"I am building page B3"* to *"here is what
binds me and how I prove it"* without guessing. That path, and the owner of each hop:

| Hop | Comes from | `spec.md`'s role |
| --- | --- | --- |
| Which page, route, owner task | `019` §5.1–§5.2 | link (row in §3) |
| Shell + focus order + head/assets | `020c` §2–§6 | link (reading order §2) |
| Components used + their states | `020b` §3 | link |
| Tokens/branding the page may use | `020a` §4–§9 | link |
| The wireframe (layout, states, copy principles) | the family sub-design (`021*`/`022*`/`024*`/`025*`) | link (row in §3) |
| The shared contract every page obeys (render contract, state triad) | family umbrella (`021` §4–§5, `022` §4–§5, `024` §4–§5, `025` §3) | link (reading order §2) |
| Cross-cutting rules (tenant, RBAC, step-up, custom CSS, PII) | `019` §5.2/§5.6/§5.7, rule 7 | **one-line citation** in §4 |
| What "done" means | this doc §5/§6 | **normative** |

**Why only the cross-cutting rules get even a one-line summary** (`R` Key Finding 1): a handoff
legitimately carries *intent, constraints, and what a static frame cannot show* — which for
Asmita is precisely the set of rules that apply to **every** page and therefore have no single
per-page home. Everything with one obvious owner is a link.

---

### 5. Acceptance checklist (the normative core)

Two labelled, normative checklists. **Content of §5 is drafted from the owner docs at UX.6 build
time** — this design fixes its *shape*, its *scope*, its *granularity*, and the *criteria it must
cover*.

**Row granularity (fixed here, not improvised).** The minimum row set per build task is:

| Build task | Minimum rows | One row per … |
| --- | --- | --- |
| `M2.5` | one per **flow** | sign-in (A1–A3), MFA (A4), consent (A5), registration + attribute collection (A6–A7), enrolment (A8–A10), recovery (A11–A12), step-up (A13), logout (A14), error/expiry (A15–A16), account center (B1–B4), factors/sessions (B5–B9), danger zone (B10) |
| `M5.1` | one per **sub-design** | `024a`–`024g` (7) + `025a` (audit viewer C13) |
| `M5.5` | one per **operator page** | E1–E6 (6) |

#### 5.1 Build acceptance — per task

Scoped to the `Done when` of each build task (`MILESTONES.md`):

| Build task | Its `Done when` (from `MILESTONES.md`) | `spec.md` turns this into |
| --- | --- | --- |
| `M2.5` | flows collect profile attributes per schema; validation rejections are server-side and safe | per-flow items: sign-in/register/recovery/consent/step-up render per `021*`; attribute collection per `021b` + `M1.3`; account center per `022*`; server-side validation is the only authority |
| `M5.1` | admin completes the flows in the UI; audit viewer shows every mutation; SCIM + compliance consoles render | per-family items: C1–C16 render per `024*`/`025a`; render-time RBAC per `024` §6; audit viewer per `025a`; branding/custom-CSS per `024d` + `019` §5.7. **Carries the UI-vs-data split explicitly** (`019` §8 Q4 / `024` §8.1 S1): `M5.1` owns the **UI**; the **data/contracts** for C7/C8/C10/C11/C12/C14 are owned by `M3.1`/`M1.3`/`M2.8`/`M2.6`/`M2.1`/`G1` — the checklist must not imply `M5.1` builds the roles catalog |
| `M5.5` | operator completes tenant list/detail + onboarding; platform health + audit render; never reachable from a tenant session | per-page items: E1–E6 per `024g`; own-origin isolation; operator identity separate |

#### 5.2 Accessibility acceptance — WCAG 2.2 AA (normative)

Carried as the gate's own normative section (`R` Strategic Recommendation 4), scoped to
**complete processes** (WCAG conformance applies per complete process — registration is one):

- A blanket conformance row: **all WCAG 2.2 A + AA success criteria** apply to every page family —
  and it must be **auditable**, not a bare assertion: the blanket row points at **`020b` §9** (the
  a11y state matrix + the dev/CI **axe-core** run) as the *mechanical* check, with the named
  criteria below as the reviewer's *manual* pass. Mechanical coverage is therefore full; the manual
  checklist is targeted (Q4).
- The **four criteria new in WCAG 2.2 at AA** named explicitly, because they are the ones a
  team working from a pre-2.2 checklist misses: **2.4.11 Focus Not Obscured (Minimum)**,
  **2.5.7 Dragging Movements**, **2.5.8 Target Size (Minimum)**, **3.3.8 Accessible
  Authentication (Minimum)**.
- **3.3.8** called out as auth-specific (it governs A1–A16: no paste-blocking, no cognitive
  test, passkey/manager support).
- Cross-reference to `020b` §9 as the mechanism, not a restatement of it. The gate deliberately
  does **not** restate the ~50 AA criteria per family: conformance is assessed per *complete
  process*, and a restated copy would duplicate WCAG and drift (§0).

---

### 6. Open items the builds inherit (register)

The wireframe docs recorded prerequisites and **amendments to foundation docs** for their own
builds. `spec.md` §7 must carry them so no build task discovers a missing prerequisite mid-flight.
This is the set known today (each with its owning milestone — **all recorded in the owner docs,
none re-opened here**):

| Open item | Owner / where recorded | Blocks |
| --- | --- | --- |
| `M1.2` schema slice: pending-deletion state + `restore_until` column (+ purge marker) | `022c` / `022` §9.2 F13 (user decision 2026-10-20) | `M2.5` B10 |
| `D017`/G1 grace-length key (default 14 days, fail-closed) + purge job | `022c` / `022` §9.2 F13 | `M2.5` B10 |
| `ui.branding.*` keys registered via `Registry.RegisterPolicy` (fail-closed) | `019` §0b / `020a` **§8.1** | `M2.5`/`M5.1` rendering branded shells |
| `D017`/G1 config-driven onboarding picker keys | `024`/`024a` (UX.4 Q4) | `M5.1` C4 / `M5.5` E4 |
| `M5.1` audit read seam: RLS + `SELECT` grant + query index (no read path today) | `025a` / `025` §3 S2 | `M5.1` C13 |
| `M5.1` CSV export streaming for the audit viewer | `025` §8 Q5 / `025a` | `M5.1` C13 |
| Console-patterns deep-research pass before the `M5.1` build design | `024` §8.2 S2 | `M5.1` design |
| Keystore "one active key" invariant decision | `016` §13 #17 (carried) | ~~`M2.8` rotation DDL~~ → **decided 2026-12-01 — invariant A, `035` §3.1 (DDL `000016`)** |
| **`020b` amendment A1** — `a-inline-error` gains a `429` variant | `025` §8 (amendment table) → `020b` §3.4 | `M2.5`/`M5.1` (D4 render) |
| **`020b` amendment A2** — `a-empty-state` primary action optional | `025` §8 → `020b` §3.3 | `M5.1` (D7 no-data lists) |
| **`020b` amendment A4** — `a-input` gains a `date` variant | `025` §8 (Q4) → `020b` §3.2 | `M5.1` C13 custom range |
| **`020c` amendment A3** — bare-chrome variant for unknown/suspended tenant | `025` §8 → `020c` §3 | `M2.5`/`M5.1` (D6/D6s) |
| **`020b` amendment F4** — `alertdialog` role + named `a-confirm-dialog` composition | `022` §9.2 F4/F18 → `020b` | `M2.5` (B5/B7/B9/B10 confirmation ladder) |
| **A13 step-up set** extension (step-up policy set consumed by `022`/`021`) | `022` §9.2 F7/N1 | `M2.5` (step-up moments) |
| Stale header on `024`/`024a` — `Status` line says `APPROVED` then "user approval pending. **Not yet approved.**"; the binding approval is recorded in `024` §11 (user, 2026-10-20) and `MILESTONES.md` UX.4 `[x]`. A builder reading the dependency must read §11, not the header tail. | `024:3-5`, `024a:3-6` | (reader confusion only — no build block; owner-doc header fix is out of UX.6 scope) |

**Completion procedure (how the builder finishes this register).** §6 above is the set known at
design time; it is **informative** — the owning docs remain authoritative. At build time the
author completes/verifies it by running, over the whole UX track, a search for the amendment and
prerequisite markers the wireframe docs already use, and reconciling the result into `spec.md` §7:

```sh
grep -rn 'amendment\|Amendment\|prerequisite\|Prerequisite\|pending\|carried forward\|not yet landed\|must land' docs/designs/UX-design/*.md
```

Every hit that names a change to a foundation doc (`020b`/`020c`/`020a`) or to another module's
schema/config is a register row; rows already present are reconciled, not duplicated. This is the
one place `spec.md` carries *derived* content, and it is kept thin (identity + owner + blocker,
never the amendment's text).

---

### 7. Open questions (asked one at a time; recommended answers from `R`)

| # | Question | Recommended answer | Rationale |
| --- | --- | --- | --- |
| **Q1** | **One doc or two artifacts?** Ship one `spec.md` playing both "build from this" and "verify against this", or split into a handoff spec + a separate QA checklist? | **One doc, two labelled sections** (§5) | The milestone names one path (`docs/designs/UX-design/spec.md`); `R` Q1 notes the practitioner distinction is real but should be a section split until the checklist outgrows the doc. |
| **Q2** | **How normative is the checklist?** RFC-2119 "MUST" and treated as the `M2.5`/`M5.1` *Done when* test, or advisory only? | **Normative for §5 (build) + §6 (WCAG) only; informative everywhere else** | ISO/W3C normative-vs-informative convention (`R` #3); RFC-2119 keywords used sparingly (`R` #3 caveat). Keeps normativity where conformance actually needs tightening. |
| **Q3** | **Does the gate pin owner-doc versions?** Should `spec.md` §1 record the approval date/status of each owner doc it indexes? | **Yes — one line per family recording its approved date** | Makes drift visible without a new pin convention; mirrors the §10 verify-record habit (`R` Strategic Recommendation 5). |
| **Q4** | **Which WCAG 2.2 criteria does the gate enumerate?** The full AA set per family, or the 2.2-new AA criteria + 3.3.8 explicitly with a blanket conformance row? | **2.2-new AA criteria + 3.3.8 explicitly, plus a blanket "all A + AA" row** | The 2.2-new criteria are what teams working from an older checklist miss (`R` Strategic Recommendation 4); the blanket row keeps the gate honest without a 50-row restatement of WCAG. |

The user answers these in chat; answers/resulting changes are recorded in §9 in the same change.

---

### 8. Extensibility & seam check

| Question | Answer |
| --- | --- |
| Seam(s) introduced | **None.** `spec.md` is a document; it registers no SPI, no config key, no event (rule 10 not triggered — there is no runtime consumer to provide a second implementation for). |
| Default shipped | N/A (no code). |
| Contract check | The only "contract" is the doc's own precedence rule (owner doc wins). No event/OpenAPI/DB change in UX.6. |
| Data source (reuse, not new) | Reads the 24 approved owner docs; creates no store and no parallel mechanism. |
| Rule 10 deferrals | Unchanged from `019` (i18n/locale, notifications seams still not built). |
| Swappable | The doc can be replaced wholesale without touching code — nothing imports it. |

---

### 9. Counter-questions & corrections

_Open questions are asked one at a time in chat and recorded here (question, answer, resulting
change), per the repo's design-gate rule. §7 Q1–Q4 were answered by the user on 2026-10-21._

| # | Question (who, date) | Answer | Resulting change |
| --- | --- | --- | --- |
| Q1 | One doc or two artifacts? (user, 2026-10-21) | **One doc, two labelled sections** | No change to §0 Option C / §3 — `spec.md` ships as one file with the two normative checklists (§5 build, §6 WCAG). |
| Q2 | How normative is the checklist? (user, 2026-10-21) | **Normative for the two checklists only; informative everywhere else** | Locked in §3 (Kind column) + §12 (test plan): MUST/RFC-2119 keywords appear only in §5/§6 of `spec.md`. |
| Q3 | Does the gate pin owner-doc versions? (user, 2026-10-21) | **Yes — one approval-date line per family** | `spec.md` §1 must record each family's approved date (A `021*` 2026-10-17, B `022*` 2026-10-20, C/E `024*` 2026-10-20 per §11, D `025*` 2026-10-20, foundation `020*` 2026-10-16, inventory `019` 2026-10-16). Added to the §12 test plan. |
| Q4 | Which WCAG 2.2 criteria does the gate enumerate? (user, 2026-10-21) | **A: the four 2.2-new AA criteria + 3.3.8 explicitly, plus an _auditable_ blanket "all A + AA" row** | §5.2 now requires the blanket row to point at the `020b` §9 axe-core/CI run as the mechanical check, with the named criteria as the reviewer's manual pass. The user was shown the full-set-per-family trade-off (duplicates WCAG, drifts, mismatches per-complete-process conformance) and chose the targeted form. |

---

### 10. Approval record

| Date | Who | Decision | Evidence |
| --- | --- | --- | --- |
| 2026-10-21 | user | **APPROVED** | two grill rounds (§11.1 self + §11.2 independent critic, all findings applied); companion `028-handoff-spec.html`; §7 Q1–Q4 answered and recorded in §9; user flips `Status` |

---

### 11. Grill verdict

#### 11.1 Round 1 — self-grill (`design-grill`, agent, 2026-10-21)

**Restatement.** Goal: one handoff doc that a build engineer walks to know *what binds them and
how they prove it* for `M2.5`/`M5.1`/`M5.5`, without creating a second authority for anything.
Non-goal: building pages, changing owner docs, tooling. Contract impact: events none · OpenAPI
none · DB none · config none; one `ENTRY_POINTS` line (§1.1). **Extends through:** nothing (no seam).

| # | Question | Answer (quotes the doc/repo) |
| --- | --- | --- |
| 1 | Simplest shipping version? | Index + the two normative checklists (§0 Option A, §3, §5). No per-page redraw — that would be Option B, rejected. |
| 2 | Two alternatives? | §0: Option B (restating copy) rejected on duplicate-authority + drift; Option C (two artifacts) rejected on the single named path. **Accepted.** |
| 3 | Breaks first at 10×? | At ~10× pages the §3 map grows but stays a table; the drift risk scales with *restated* content, which is zero by design. The real 10× risk is the **checklist going stale** — mitigated by the `owning doc §` column being link-checked by `make docs-links` (§3). |
| 4 | Event/OpenAPI/env bump? | None (docs-only). |
| 5 | Anything made non-append-only? | No. |
| 6 | `tenant_id`/`region` on new rows? | No new rows. |
| 7 | PEP/PDP, deny-closed? | N/A — the doc *cites* the deny-closed rule (`019` §5.2) rather than implementing one; §4 row. |
| 8 | New secrets/PII? | None; §2 constraint 3 (no tenant/PII in any artifact). |
| 9 | Touches another service's DB? | No. |
| 10 | Write + outbox in one tx? | N/A. |
| 11 | `go.mod`/`go.work` layout? | N/A — no module. |
| 12 | Seam + default + proof? | None introduced (§8). |
| 13 | Dependencies justified? | None (no tool/generator, §1.2). The one code touch is a line in the existing checker's `ENTRY_POINTS`, no new dep. |
| 14 | Minimal diff? | One new doc (+ its HTML companion) + the `MILESTONES.md`/`STRUCTURE.md` same-change rows. No owner doc touched. |
| 15 | Demo/verify + rollback? | §12 test plan; rollback = revert two docs (git). Nothing in the codebase references `spec.md`. |
| 16 | Which task/criterion? | `UX.6` *Done when* (`spec.md` approved by user). |
| 17 | Buildable from the doc alone? | **Yes** — §3 fixes the TOC, §5 fixes the checklist shape and its scope, §4 fixes the traceability form, §6 lists the inherited items, §7 carries the four open questions with recommendations. The build step is *authoring `spec.md` from the owner docs*; no improvisation. |

**Findings applied this round:**
- **F1 (clarity) — the key risk was implicit.** Made §0 the central decision (index+gate vs
  restating copy) with the drift evidence, instead of burying it in §1. (§0.)
- **F2 (completeness) — the a11y gate had no home.** Added §5.2 as a labelled normative section
  naming 2.2-new AA criteria + 3.3.8. (§5.2.)
- **F3 (completeness) — inherited open items had no carrier.** Added §6 register built from the
  wireframe docs' recorded prerequisites. (§6.)
- **F4 (traceability) — the checklist's freshness story was unstated.** Added a traceability form
  with a link column. *(Superseded by round-2 finding A, which established the link column is
  **not** CI-checked until `spec.md` joins `ENTRY_POINTS`; corrected in §3.)*

**Verdict: APPROVED WITH CHANGES** — F1–F4 applied above.

#### 11.2 Round 2 — independent critic (`design-critic`, generator ≠ evaluator, 2026-10-21)

**Verdict: APPROVED WITH CHANGES** (3 blocking + 4 non-blocking findings, all quote-backed to
`file:line` by the read-only critic). All findings were applied; the changed sections were
re-grilled and surfaced nothing new (two consecutive clean rounds — gate met).

| # | Severity | Finding (quoted) | Fix applied |
| --- | --- | --- | --- |
| **A** | blocking | 028 claimed the traceability link column is "a link the existing `make docs-links` guard already resolves — a renamed owner doc fails CI", but `scripts/check-docs-links.sh:31-40` sets a **fixed `ENTRY_POINTS`** and loops only over it (`:200`,`:207`,`:226`); `docs/designs/UX-design/spec.md` is **not** an entry point, so no link in it is checked. `R`:221 made the same false assumption. | §3 rewritten: freshness is CI-enforced **only because UX.6 adds `spec.md` to `ENTRY_POINTS`**; §1.1 + §2.4 + §8 + §12 + §13 updated to state the one permitted code change and drop the "docs-only / applies like any doc" claims. |
| **B** | blocking | §6 said it "must carry" the inherited prerequisites, but omitted five recorded amendments the builds must land: `020b` A1 (`a-inline-error` +429), A2 (`a-empty-state` action optional), A4 (`a-input date` variant), `020c` A3 (bare chrome for D6/D6s), and the `a-confirm-dialog`/`alertdialog` F4 amendment — all in `025` §8 / `022` §9.2, none present in `020b` (verified: `grep` in `020b` finds no `429`/`a-confirm-dialog`). | §6 register expanded with the amendment rows + the stale-`024`-header row + an explicit, runnable **completion procedure** (`grep … amendment|prerequisite|…`); §6 re-labelled informative. |
| **C** | blocking (factual) | 028 declared `UX.4` (`024*`) `APPROVED` as a clean dependency, but `024:3-5` and `024a:3-6` self-contradict (`APPROVED` … "user approval pending. **Not yet approved.**"). | Header dependency line now cites `024` §11 (2026-10-20) as the binding approval and flags the stale header tail; §6 carries the reader-confusion note. |
| **D** | non-blocking | §3's TOC fixed section names but §5 deferred content without fixing **row granularity** — "a builder could produce 3 rows or 30". | §5 gains a fixed **minimum row set per task** (M2.5 per-flow, M5.1 per-sub-design, M5.5 per-page). |
| **E** | non-blocking | §1.1/§3 claimed D1–D8 coverage with a `page → doc → test` shape, but Family D states have no page/route (`019` §5.1 D-family are triggers). | §3 states the D-row shape explicitly: `trigger → owning doc § → observable assertion`. |
| **F** | non-blocking | §5.1's "C1–C16 render per `024*`" implies `M5.1` builds the roles catalog; `019` §8 Q4 / `024` §8.1 S1 split **data** ownership to `M3.1`/`M2.8`/`M2.6`/`M2.1`/`G1`. | §5.1 `M5.1` row carries the UI-vs-data split citation explicitly. |
| **G** | non-blocking | Imprecise anchors: "`020a` §8" (keys are in **§8.1** `020a:265`); "`025a (UX.5 Q5)`" (Q5 recorded in the **`025`** parent §8). | §6 anchors tightened to `020a` §8.1 and `025` §8 Q5 / `025a`. |

Re-grill of the changed sections (§1.1, §2, §3, §5, §6, §8, §12, §13, §15) surfaced **no new
finding** → two consecutive clean rounds.

> **User decisions still required:** §7 Q1–Q4 (recommended answers each). Only the user flips
> `Status` → `APPROVED`.

---

### 12. Test / acceptance plan (how UX.6 is "done")

- [ ] **Owner coverage:** every page id in `019` §5.1 (A1–A16, B1–B10, C1–C16, E1–E6, D1–D8)
      appears exactly once in `spec.md` §3, each linked to its owning doc §.
- [ ] **No restatement:** `spec.md` contains no token definition, component markup, shell
      composition, route string, wireframe drawing, audit-row field or guardrail text — every
      such fact is a link. (Review check against §0's consequence list.)
- [ ] **Normativity labelled:** every section heading in `spec.md` carries (normative) or
      (informative); RFC-2119 keywords appear only inside the two normative checklists.
- [ ] **Precedence stated:** `spec.md` §1 names the owner doc as authoritative and states the
      correction rule.
- [ ] **Owner dates recorded (Q3):** `spec.md` §1 carries one approval-date line per family
      (`019` 2026-10-16 · `020*` 2026-10-16 · `021*` 2026-10-17 · `022*` 2026-10-20 · `024*`
      2026-10-20 · `025*` 2026-10-20).
- [ ] **a11y gate present:** §5.2 names the four 2.2-new AA criteria + 3.3.8 + the blanket
      A+AA row, and the blanket row is **auditable** (points at the `020b` §9 axe-core/CI run).
- [ ] **Traceability:** every §5 acceptance row has all three columns filled (item → owner § →
      test command).
- [ ] **Open-items register:** §6 lists the prerequisites recorded in the owner docs with their
      owning milestones.
- [ ] **Link guard green:** `docs/designs/UX-design/spec.md` is added to `ENTRY_POINTS` in
      `scripts/check-docs-links.sh`, and `make docs-links` resolves every link in it (no dangling
      owner-doc reference). Prove both directions: green on the real file; a deliberately
      dangling owner-doc link fails.
- [ ] **HTML companion** produced + validated clean; presented with both grill verdicts.
- [ ] **Owner docs untouched:** `git diff --stat` shows no change under `019*`–`025*` (the one
      permitted edit is the `ENTRY_POINTS` line in `scripts/check-docs-links.sh`).
- [ ] **User approval** → `Status: APPROVED` + `UX.6` row ticked in `MILESTONES.md` (user only).

---

### 13. Verify & rollback

- **Verify:** `make docs-links` green with `spec.md` in `ENTRY_POINTS` (every owner-doc link
  resolves; negative test: a dangling link fails); `make check` green (the `ENTRY_POINTS` edit is
  the only code change); the §12 checklist walked end-to-end; `git diff --stat` confirms no owner
  doc was modified. Recorded in §14 on close.
- **Rollback:** docs only — revert `spec.md` + its companion + the two tracker rows (git).
  Nothing in the codebase imports or references `spec.md`, so reverting cannot break a build; it
  only re-blocks `M2.5`/`M5.1` (which is the state before UX.6).

---

### 14. Verify record

| Date | Command | Result | Notes |
| --- | --- | --- | --- |
| 2026-10-21 | `make docs-links` | `ok — 464 links checked (class L: 180, class C: 284)` (exit 0) | `spec.md` added to `ENTRY_POINTS`; ADR link corrected to `../../decisions/003-server-rendered-ui-stack.md`; negative test confirmed failure on dangling link |
| 2026-10-21 | `make check` | green (exit 0) | Full gate passes; `docs-links` included |
| 2026-10-21 | `implementation-critic` (diff review) | **APPROVED** | Docs-only, entry points wired, index+gate with no duplicate authority, link integrity verified, design consistent with `028` APPROVED |

---

### 15. Consequences & rollback

- **Harder:** a second document now exists that a reader might mistake for the spec — mitigated
  by the §1 precedence clause and the "owner wins" rule, and by the §12 *no restatement* check.
- **Watch:** the §§5–6 checklists are the drift-prone part (they carry derived content). They
  stay thin (acceptance items + links) and their link column is CI-gated; if they grow, split
  per `R` Q1.
- **Revert:** see §13.
- **Proof:** UX.6 is demonstrated when a build engineer can start from `spec.md`, walk to the
  owning doc for any page, and read the acceptance item they must prove — without opening a
  second index or guessing an owner.