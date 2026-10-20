# 024f — Provisioning & compliance console wireframes (UX.4, pages C15–C16)

> **Status**: `APPROVED` (user approved 2026-10-20). Wireframes drawn (C15, C16); self-grill round 1 recorded
> in the parent (`024` §8.1); independent `design-critic` round recorded 2026-10-19 in the parent
> (`024` §8.2, APPROVED WITH CHANGES, findings applied); user approval pending.
> **Not yet approved.**
> **Parent**: [`024-console-wireframes.md`](024-console-wireframes.md) — read §0–§7 first (shared
> contract, patterns P1–P4, state triad, confirmation ladder, render-time RBAC, §6.4 secrets).
> **Pages**: C15, C16 · **Feeds**: `M5.1` (UI), **`M4` (SCIM jobs, sync history + reconciliation
> diff — data contract)**,
> **`M6.1` (evidence bundle — data contract)**, `G1`/`017` (compliance profile → `Effective`),
> `UX.6`.
> **Research**: `R`; `019` §8 Q7 (both consoles added to v1 by user decision 2026-10-16).

Drawn **inside the console shell** (`020c` §3.4); `020b` components by name only; fictional example
data on `.example` (parent constraints 4/9).

> **Contract caveats (parent §8.1 S7/S8, binding on the feeding tasks).** No `M4` or `M6.1` design
> exists yet. These wireframes pin the **UI-facing shape only** — job columns, states, the diff
> report's three buckets, the compliance summary — and each feeding design must satisfy it or raise
> a finding before `M5.1` builds. No database column or API is invented here.

---

## 0. Why we're building this

### Problem statement

The SCIM provisioning console (C15) and compliance evidence console (C16) are the two newest Family C
pages — added by user decision in `019` §8 Q7 — and neither has a wireframe, yet both are high-
consequence: C15 drives **bulk writes into the directory** (an import that skips dry-run or miscounts
partial progress corrupts trust in the whole sync), and it hosts the second reveal-once secret
surface (the SCIM bearer token). C16 is the **evidence surface for the `M6.1` proof gate**: it must
render the tenant's compliance posture from `Effective` and hand back a generated bundle — a long-
running job with latency honesty, not a spinner that lies.

### Value

Fixing the **job-list + job-detail pattern with dry-run as the default mode** (parent Q11, matching
`M4.3`'s dry-run-first Done-when) and the honest partial-progress copy ("213 users imported, stopped
at row 214") gives `M4` a concrete UI contract; fixing the compliance summary + framework/retention
mapping from the `017` profile gives `M6.1` one. Both pages then build as render decisions, and the
reveal-once SCIM token follows the same rule as the client secret in `024e`.

### Criticality & priority

*Product*, part of `UX.4`, **now** — C15/C16 are in `MILESTONES` M5.1's scope (provisioning +
compliance consoles) and in `019` §6's `UX.4` assignment. Blast radius if absent/wrong: an import UI
without dry-run-default is a **bulk data-corruption vector**; a SCIM token rendered twice is a
credential leak; a compliance screen that shows unverified "compliant" ticks without the bundle is an
audit-trust defect. **Task id + Depends → Done when:** `UX.4` · `UX.0`, `UX.1` → *wireframes
approved; feeds 5.1 + 5.5*. Design-only; parallel-safe with `UX.2`/`UX.3`/`UX.5`.

---

## C15 — Provisioning (SCIM import / sync / reconciliation)

`GET/POST /t/{tenant}/admin/provisioning` · `…/provisioning/{job}` · UI owner `M5.1` (data `M4`) ·
`019` §5.1 C15 · patterns **P1 (jobs) + P2 (job detail) + P3 (new import)**

**Purpose.** Three regions on the jobs view: (1) the **SCIM endpoint panel** — base URL
(`a-code` copy-chip) + bearer token as **`a-secret` reveal-once** with `Regenerate` behind a light
confirm that states the old token stops working (parent §6.4); (2) **New import** — `a-file-upload`
in its **document kind** (CSV/JSON — `024` §8.3 A1, per the `022` §9.2 precedent) with **mode radio:
Dry run (default, selected) / Live import**; live requires an explicit opt-in checkbox-confirmation
("I understand a live import writes to the directory") (parent Q11 — dry-run-first is `M4.3`'s
Done-when); (3) **jobs table** → job detail, with a **Kind** column separating `import` jobs from
`sync` runs (`M4.6`). An import job's detail carries progress and the honest failure copy from the
parent §5.3 taxonomy; a **sync run's** detail is the **reconciliation diff** — source ↔ destination
in three buckets (**added / changed / missing**) — and every run stays listed as sync history
(`M4.6`).

**Slots (jobs view).** `Title` "Provisioning" · `Panel` endpoint + `a-secret` token + `Regenerate` ·
`Forms` `a-file-upload` (document kind, CSV/JSON — A1) + mode radio + live opt-in + `Start import` ·
`Table` jobs: Kind (`a-badge` import/sync), Job, Mode (`a-badge` dry-run/live), State
(running/completed/failed/stopped), Progress (imported/total for import; compared/total for sync),
Started, action `View` · `a-pagination` · `LiveRegion` (polls running jobs — §5.1).

**Slots (import job detail).** summary strip (state, mode, counts) · `a-progress` while running ·
**Results** table · `Download error report` (`a-code`/link) when partial · `Notice`/`Error`
(job-failure copy: names job, failed step, recovery).

**Slots (sync run detail).** summary strip (state, ran-at, compared count) · **Reconciliation
diff**: `+N added` / `~N changed` / `!N missing` summary + bucket table (bucket, externalId, source,
destination, note) · `Download diff report` (`a-code`/link) · sync-history line (past runs stay
listed; select one to re-read its diff) · `Notice`/`Error` (job taxonomy).

**Wireframe (jobs view)**

```
+---------------------------------------------------------------------+
| ◧ Northwind IAM   ·   northwind.example                   admin ▾    |
+-------------------+-------------------------------------------------+
| Dashboard         |  ▼ Provisioning                                  |
| Users             |  ─────────────────────────────────────────────── |
| Groups            |  +-- SCIM endpoint ----------------------------+ |
| Roles & perm.     |  | URL  https://…/t/northwind.example/scim/v2   | |
| Attribute schema  |  | Token ●•••••••••• [ Reveal ] [ Copy ] ( Regen )| |
| Sessions          |  +--------------------------------------------+ |
| Security          |  ── New import ───────────────────────────────── |
|  Signing keys     |  | [ ▲ Upload CSV/JSON       ]                   | |
|  Id. providers    |  | (•) Dry run (default)  ( ) Live import        | |
|  Clients          |  |     [x] I understand a live import writes…   | |
| Audit log         |  |            [=== Start import ===]            | |
| Provisioning(here)|  ── Jobs ─────────────────────────────────────── |
| Compliance        |  | Kind Job      Mode State     Progress   View | |
| Settings          |  | imp  #184     dry  completed 213/213    View | |
|                   |  | imp  #183     live failed    213/400    View | |
|                   |  | sync #S-184   —    completed 418/418    View | |
|                   |  ─────────────────────────────────────────────── |
|                   |   Need help?  Console documentation             |
+-------------------+-------------------------------------------------+
```

**Wireframe (job detail — partial failure)**

```
+-------------------+-------------------------------------------------+
|  Provisioning / import #183                                          |
|  ▼ #183  live import   ● failed                                      |
|  ─────────────────────────────────────────────────────────────────── |
|  Started 2026-10-17 09:12 · stopped at row 214 · 213 imported        |
|  ─────────────────────────────────────────────────────────────────── |
|  Diff: +213 added   ~41 changed   ! 1 error                          |
|  | externalId     result                     note              |     |
|  | usr-00012      imported                   —                       |
|  | usr-00013      skipped (duplicate)        externalId exists        |
|  ⋯                                                                     |
|  ( Download error report )                                            |
|  ! Import stopped at row 214: duplicate externalId. 213 users were    |
|    imported. Download the error report.     ( Run as dry run )        |
+-------------------+-------------------------------------------------+
```

**Wireframe (sync run detail — reconciliation, `M4.6`)**

```
+-------------------+-------------------------------------------------+
|  Provisioning / sync run #S-184                                       |
|  ▼ #S-184   sync run   ● completed                                    |
|  ─────────────────────────────────────────────────────────────────── |
|  Ran 2026-10-18 02:00 · 418 records compared · source ← SCIM endpoint |
|  ─────────────────────────────────────────────────────────────────── |
|  Diff: +3 added   ~12 changed   ! 5 missing                           |
|  | bucket    externalId  source → destination  note             |     |
|  | added     usr-0421    present → absent      source only      |     |
|  | changed   usr-0007    J. Doe → Jane Doe     value differs    |     |
|  | missing   usr-0011    absent → present      destination only |     |
|  ⋯                                                                    |
|  ( Download diff report )                                             |
|  Sync history keeps every run — pick a past run to re-read its diff.  |
+-------------------+-------------------------------------------------+
```

**States (V2).** loading = table `a-skeleton`; running job shows `a-progress` + polite live-region
poll (latency honesty: "usually takes a few minutes for large files"). empty = `a-empty-state`
"No imports yet — upload a file to dry-run" (parent §5.2); a sync run with nothing to reconcile
says so plainly ("Everything matches — source and destination agree") instead of an empty table.
error = job failure uses the parent §5.3
**job copy** (job name, failed step, recovery, partial progress stated honestly — red is
legitimate); upload type/size errors are textual `a-file-upload` errors; regenerate-token failure
keeps the old token and says so. A live import with the opt-in unchecked disables `Start import`
**with a visible reason** (C5).

---

## C16 — Compliance (evidence export / audit pack builder)

`GET/POST /t/{tenant}/admin/compliance` · UI owner `M5.1` (data `M6.1`) · `019` §5.1 C16 ·
pattern **P2-lite + job action**

**Purpose.** Render the tenant's **compliance posture from `Effective`** (the `017` compliance
profile — parent Q12): a summary strip (profile, retention, last evidence build), the
**framework/retention mapping** as read-only tables (NIST SP 800-63-4 · ASVS 5.0 · GDPR-aligned
retention — rows: control area, mapped framework reference, coverage state), and a **Build evidence
bundle** action that POSTs, shows the build in its running state (§5.1 — never a blocking spinner),
then offers the generated bundle as a **download** (`M6.1` builds and owns the format; this page
never renders bundle contents). The mapping is read-only: changing it is a C14 compliance-policy
edit, linked.

**Slots.** `Title` "Compliance" · summary strip (`a-panel`: profile `eu-standard`, retention `730
days`, last build `2026-10-14`, status `ready|building`) · **Build** `Build evidence bundle` CTA +
status region (running: `a-progress`/status text + latency copy; done: `Download evidence bundle`) ·
**Mappings** `a-table`s per framework: Area, Reference, Coverage (`a-badge` mapped/partial) · link
`( Edit compliance policy → Settings )` · `Notice`/`Error` · `LiveRegion`.

**Wireframe**

```
+---------------------------------------------------------------------+
| ◧ Northwind IAM   ·   northwind.example                   admin ▾    |
+-------------------+-------------------------------------------------+
| Dashboard         |  ▼ Compliance                                     |
| Users             |  ─────────────────────────────────────────────── |
| Groups            |  Profile eu-standard · retention 730 days         |
| Roles & perm.     |  last evidence build 2026-10-14 · status ready     |
| Attribute schema  |  ─────────────────────────────────────────────── |
| Sessions          |  [=== Build evidence bundle ===] ( Download last )|
| Security          |  building → "Preparing the bundle — usually takes |
|  Signing keys     |          about a minute."  [██████░░░░]           |
|  Id. providers    |  ── Mapping (read-only, from effective config) ── |
|  Clients          |  | Area              Framework       Coverage     | |
| Audit log         |  | Authenticator     NIST 800-63-4   ● mapped     | |
| Provisioning      |  | Session mgmt      NIST 800-63-4   ● mapped     | |
| Compliance (here) |  | Secure dev        ASVS 5.0        ○ partial    | |
| Settings          |  | Data retention    GDPR Art.5      ● mapped     | |
|                   |  ( Edit compliance policy → Settings )             |
|                   |   Need help?  Console documentation              |
+-------------------+-------------------------------------------------+
   (mapping is read-only here — the source of truth is the 017 profile via Effective)
```

**States (V2).** loading = summary + mapping `a-skeleton`. empty = no profile configured → summary
shows the **built-in default** profile (never blank) + nudge link to C14; "no builds yet" disables
`Download last` **with a visible reason** (C5). error = build failure copy (job taxonomy: names the
build, the failed step, "No bundle was produced. Try again.") in red; a mapping row that fails to
resolve is `partial` with a reason, never a silent gap. RBAC: compliance · Read vs the build action
rendered separately (parent §6.3).

---

## C15–C16 cross-checks

| Check | C15 jobs | C15 detail | C16 |
| --- | :-: | :-: | :-: |
| V1 wireframe drawn (boxed, named slots, default state) | ✓ | ✓ | ✓ |
| V2a loading/running drawn (progress + latency honesty) | ✓ | ✓ | ✓ |
| V2b empty state drawn | ✓ | n/a | ✓ |
| V2c error channel drawn (job-failure taxonomy) | ✓ | ✓ | ✓ |
| V3 only `020b` §3 components (`a-file-upload` document kind per `024` §8.3 A1, `a-secret`, `a-progress`) | ✓ | ✓ | ✓ |
| V4 confirm ladder (token regenerate = light) | ✓ | n/a | n/a |
| V5 PRG + `M1.5` idempotency + only submit disables | ✓ | n/a | ✓ |
| V6 secret surface uses `a-secret` reveal-once (SCIM token) | ✓ | n/a | n/a |
| V7 render-time RBAC stated | ✓ | ✓ | ✓ |
| V8 no real tenant/PII — examples on `.example` | ✓ | ✓ | ✓ |
| Contract caveat: UI shape only, `M4`/`M6.1` own the data | ✓ | ✓ | ✓ |
| Dry-run default + explicit live opt-in (parent Q11 / `M4.3`) | ✓ | ✓ | n/a |
| Sync runs listed + reconciliation diff drawn (added/changed/missing, `M4.6`) | ✓ | ✓ | n/a |

---

## 13. Approval record

| Date | Who | Decision | Evidence |
| --- | --- | --- | --- |
| User review (Status → `APPROVED`) | **user** | **APPROVED** — all open questions answered 2026-10-20; deviations applied to md + HTML companions | chat, 2026-10-20 |

Grilling record lives in the parent: self-grill `024` §8.1, independent `design-critic` round
`024` §8.2 (2026-10-19, APPROVED WITH CHANGES — findings applied). Sub-design amendments are
recorded in `024` §8.3 (this doc: A1 `a-file-upload` document kind; sync-runs + reconciliation-diff
view per finding 2).
