# 036 — Authorization (Part 4): model, AuthZEN seam, shared decisions

- **Status**: `APPROVED` 2026-12-04 (user approval after2 grill rounds — self + independent `design-critic`; authorizes the **M3.1 build only**)
- **Part**: 4 — M3 AUTHORIZATION · **Design gate**: "authorization doc (AuthZEN seam ADR)"
  (`MILESTONES.md` Part 4) — this umbrella + [`docs/decisions/006-authzen-check-seam.md`](../../decisions/006-authzen-check-seam.md)
- **Tasks covered**: M3.1–M3.5 (`3.1`–`3.5`) · **Build order**: sub-design `036a` first; `036b`–`036e`
  designed when each task starts
- **Evidence**: [`docs/research/2026-12-03-technical-authorization-rbac-catalog.md`](../../research/2026-12-03-technical-authorization-rbac-catalog.md)
  (the M3 catalog/API/policy-version research) ·
  [`docs/research/2026-10-07-technical-iam-rearchitecture/authorization-policy-architecture.md`](../../research/2026-10-07-technical-iam-rearchitecture/authorization-policy-architecture.md)
  (the engine/model research D007 decided on)
- **Preceding decisions**: D007 (`007-iam-platform-architecture.md` §5 row, §8 Q4/Q5) — dedicated
  `authz` module, relational catalog behind an AuthZEN-shaped `Check`, deny-always, TTL cache behind
  SPI keyed incl. `policy_version`, SpiceDB/OpenFGA/OPA deferred.
- **Sub-designs**: [`036a-permission-catalog.md`](036a-permission-catalog.md) (M3.1, the only build
  this approval covers) · later `036b` (M3.2 Check seam + PDP + cache), `036c` (M3.3 PEP),
  `036d` (M3.4 attribute visibility), `036e` (M3.5 decision audit)
- **UX contracts**: `024b-roles-permissions.md` (C7 — binding on M3.1), `025` §4/§4.1/§4b (audit
  vocabulary), `025b` (decision tokens, final from M3.5)
- **Research**: 2026-12-03 catalog report (all accessed 2026-12-03)

## 0. Why

### 0.1 Problem statement

Asmita can authenticate users (M2 closed) but **cannot answer "may this principal perform this
action on this resource?"** — there is no permission catalog, no roles, no assignments, and no
decision path. Every admin surface is wide open: the directory's CRUD APIs and the future console
(`024b` C7) have nothing to gate on, and the platform's own posture (deny-closed PEP, rule 7) has
no engine behind it. The architecture already fixed the *shape* of the answer (D007: relational
catalog + AuthZEN-shaped `Check`), but Part 4's five tasks have never been designed.

### 0.2 Value

Part 4 turns Asmita into an *authorizing* system: an admin grants roles over a tenant-scoped
permission catalog (M3.1), every decision runs through a narrow deny-closed seam (M3.2), the
gateway enforces it on admin and citizen endpoints (M3.3), sensitive attributes render only per
policy (M3.4), and every allow/deny is audited with its policy version (M3.5). This is the
capability the Part 4 proof gate demos ("RBAC allow/deny demo; PDP-down ⇒ denied; every decision
audited") and the precondition for Part 5–6 product surfaces (console C7, provisioning).

### 0.3 Criticality & priority

**Critical**: an authorization bug is a privilege-escalation or data-exposure bug — the blast
radius is every tenant's data. Deny-closed is therefore non-negotiable (D007 Q4). **Priority**:
M3.1 is the Depends-root of M3.2–M3.5 (row 3.1 `Depends: M2` ✓ all `[x]`), so it is the first
task of Part 4; the part's design gate (this doc + ADR 006) must clear before any build. Task
**M3.1** · *Depends* M2 (`[x]`) → *Done when*: **roles assignable; CRUD audited; catalog
tenant-scoped**.

**Priority & scope check** (AGENTS §0.4): M3.1 is a **product/domain capability** (the privilege
model itself), required by the Part 4 proof gate and by the task's *Done when* → **now**. No
infra/ops/DX content is in scope. Deferrals this umbrella records: composite roles, tenant-custom
permissions, role inheritance, default-role-on-registration, `authz.v1.*` emission, check-time
membership seam (→ `036b`), orphan-purge consumer (→ later), SpiceDB/OpenFGA/OPA (ADR 006).

## 1. Scope of this umbrella

**Owns** (cross-task decisions each sub-design inherits): the authorization model overview; module
placement; the `Check` seam contract shape + deny-always + cache SPI contract (recorded as ADR 006,
sketched §5); `policy_version` semantics; audit/event taxonomy; permission naming convention;
task→sub-design map.

**Does not own**: any implementation detail — each sub-design carries its own DDL, signatures, test
plan, §8 questions and §9 grill record. `036a` (M3.1) is implementation-ready and is the only build
this approval covers; `036b`–`036e` are designed (and grilled) when their tasks start.

## 2. Inherited constraints

| # | Constraint | Source |
|---|---|---|
| C1 | **Deny-always**: every `Check` fails closed — timeout/down/missing context ⇒ deny. No fail-open path anywhere. | D007 §8 Q4; ADR 006 §Decision 2 |
| C2 | **TTL cache behind SPI**, keyed `(tenant_id, principal, action, resource, policy_version)`, short window; cache policy swappable without core change. | D007 §8 Q5; ADR 006 §Decision 3 |
| C3 | **Module boundaries are law**: `authz` never imports another module's code; cross-module = contract interfaces + events. No cross-schema FK/JOIN — directory ids referenced by `authz` are plain values. | STRUCTURE rules 1–2; research Q3/Q6 |
| C4 | **Every store carries `tenant_id` + `region`**; pooled Postgres + RLS (`FORCE`, `NOBYPASSRLS`); tenant context only from the verified session/token — never request input. | STRUCTURE rule 4 |
| C5 | **DB write + audit row in ONE tx**; audit append-only; outbox only when a consumer exists (`authz.v1.*` reserved, not emitted — `012` §8 Q16 precedent). | STRUCTURE rule 3; research Q8 |
| C6 | **Every SQL idempotent** (`IF NOT EXISTS` / `CREATE OR REPLACE` / drop-then-create for triggers); seed data is **code, never a migration** (`000003:10` ban). | STRUCTURE rule 8/11; research Q2 |
| C7 | **Admin API = `012` verbatim**: `Idempotency-Key` on every mutation, byte-identical replay, 400/409/422 taxonomy, in-tx audit, PRG. | `012` M1.5 contract |
| C8 | **Small-libs policy**: the catalog and PDP are pure Postgres — no policy-engine dependency (ADR 006). | STRUCTURE §5; ADR 006 |
| C9 | **UX contract `024b` is binding**: two-level roles list/detail, read-only permission catalog with bound-to counts, user **and** group assignments, system roles undeletable, typed-phrase delete, PRG + idempotency + render-time RBAC. | `024b` §C7 (contract caveat, binding on M3.1) |
| C10 | **Audit vocabulary `025`**: every action's last segment ⇒ outcome (or `payload.outcome` explicit); writer rule binds new names; `role`/`permission`/`assignment` tokens added to §4.1 same-change. | `025` §4/§4.1/§4b |

## 3. The authorization model

```
                    ┌─────────────────────────── cmd/asmita (composition root) ───────────────────────────┐
                    │  wireAuthz(...)  →  authz.AdminRoutes(...)  (dev gate: DIRECTORY_TENANT_ID)        │
                    │  seed-oidc-conformance → authz.SeedBuiltin(...)   (idempotent, M5.4 moves it)      │
                    └────────────────────────────────────────────────────────────────────────────────────┘
                                                     │
   admin /console (M5.1)      M3.1 catalog (036a)    ▼         M3.2 PDP (036b)          M3.3 PEP (036c)
  ┌──────────────────────┐   ┌────────────────────────────┐   ┌────────────────────┐   ┌──────────────────┐
  │ /admin/v1/roles*     │──▶│ authz schema (RLS, tenant) │◀──│ Checker seam       │◀──│ gateway middleware│
  │ /admin/v1/permissions│   │ permissions · roles ·      │   │ Check(ctx, p, a, r)│   │ admin only (Q-U2)│
  │  (012 CRUD contract) │   │ role_permissions ·          │   │ → Decision{Allow,  │   │ deny-closed      │
  └──────────────────────┘   │ user/group assignments ·   │   │  Reason, PolicyV}  │   └──────────────────┘
                             │ policy_state · idempotency │   │ + TTL cache SPI    │
                             └────────────────────────────┘   │ (036b: registry +  │
                                      ▲                       │  default PG PDP)   │
                                      │ in-tx                  └────────────────────┘
                             ┌────────┴──────────┐
                             │ audit (authz.*)   │  M3.5 (036e): decision audit rows
                             │ append-only       │  authz.decision.{allow,deny} + policy_version
                             └───────────────────┘  M3.4 (036d): attribute visibility redaction
```

**Model in one paragraph**: a tenant-scoped, platform-seeded **permission catalog**
(`<resource>.read|write|delete` rows, `is_system` origin) is granted to **flat roles**
(`UNIQUE(tenant_id,name)`, no composites v1); roles are assigned to **users and groups**
(split tables, effective = union); `policy_state` carries a per-tenant monotonic
`policy_version` bumped in the same tx as any catalog mutation. `Check` evaluates AuthZEN-shaped
requests against that graph deny-closed, behind a TTL cache keyed incl. `policy_version`; the PEP
enforces decisions at the gateway; every catalog mutation and every decision is audited in-tx.
(Adopt/adapt/reject evidence: research §4.)

## 4. Shared decisions (fixed here, inherited by every sub-design)

| # | Decision | Alternative(s) considered | Rationale |
|---|---|---|---|
| SD1 | **Module**: new `modules/authz` (own `go.mod`, schema `authz`, migrations from `000001`), wired only from `cmd/asmita`. | Put the catalog in `directory` (it already owns groups); a `libs/` package. | Rule 1/2: authorization is its own bounded context with its own store; D007's 7-module set names `authz`. Groups stay directory-owned — `authz` references ids as plain values (C3). |
| SD2 | **`policy_version`** = one mutable counter row per tenant (`authz.policy_state`), `UPDATE … SET version = version + 1 … RETURNING` inside the mutation tx (row lock ⇒ monotonic, race-free); **no-op writes do not bump** (D017 no-op precedent). History lives in append-only audit rows. | Append-only `policy_versions` rows (D010 `schema_versions` symmetry); per-action-type versions; directory-owned version. | Only the *number* matters for cache keys + M3.5 audit; a counter row is atomic in one statement; audit rows already record who/when/why — version rows would duplicate it and bloat (one row per assignment otherwise). Granularity of *what* bumps is `036a` §8 Q5. |
| SD3 | **Events**: family `authz.v1.*` **reserved, not emitted** (no consumer exists — `012` §8 Q16 rule). Subjects named per convention for when one does: `authz.v1.{role.created,role.updated,role.deleted,permission.granted,permission.revoked,assignment.added,assignment.removed}`. | Emit now (symmetry with directory/authn); never emit. | M1.7's rule: relay runs when a consumer exists. Emission is a small later increment (the `recordMutation` appender seam pattern). Recorded so `036b`+ don't invent different names. |
| SD4 | **Audit**: actions in the `authz.` domain, metadata-only payloads, in-tx with the mutation, `Actor: "admin"` (until PEP/session actor lands), `Entity: "<type>/<id>"`, `Source: "authz.<sub>"`, `Subject` omitted (audit-only rows — 035 `appendRotationAudit` precedent). `025` §4.1 gains tokens `role`, `permission`, `assignment` same-change. | Emit paired events so audit+event share `event_id` (M1.7 shape); put audit in a shared helper lib. | C5 + SD3: no event ⇒ audit-only entry; a lib now would be speculative (rule 10 at third use). |
| SD5 | **Permission naming** ≡ AuthZEN `action.name`: dotted strings `<resource>.<verb>` (`user.read`, `role.write`). Canonical style decided in `036a` §8 Q1 (singular vs plural resource) — whichever wins, **the string is the action name** and the seam is wire-compatible either way (ADR 006 §Decision 5). | Zitadel-style arbitrary RPC strings; coarse `api:*`. | Opaque-by-spec (AuthZEN §5.3) means no engine constrains us; resource+verb keeps the catalog legible and `024b`'s Resource column meaningful. |
| SD6 | **`Check` contract shape** (for `036b`): `Check(ctx, principal, action, resource) (Decision, error)` with `Decision{Allow bool, Reason string, PolicyVersion int64}`; registry + default; **any error ⇒ deny at the PEP** (the seam returns `Decision{Allow:false}` itself on internal failure — callers never see a distinguishable "error means deny" ambiguity). | `(bool, error)` with error⇒deny at each caller; `Decision` with `Status enum`. | Keeps deny-closed *inside* the seam (C1) so every caller inherits it; superset of AuthZEN's wire `Decision` (ADR 006 §Decision 1). |
| SD7 | **Cache SPI contract** (for `036b`): `Get/Set` keyed `(tenant, principal, action, resource, policyVersion)`, TTL-bounded, default in-process; any policy bump invalidates by key-version mismatch (never by scan). | Explicit invalidation hooks; Redis default. | D007 Q5 + ADR 006 §Decision 3; version-keyed lookup makes invalidation free. A Redis-backed default can be registered later (plugin precedent: `plugins/cache-redis`). |

## 5. The AuthZEN seam (contract level; implementation = `036b`; full ADR = [`006`](../../decisions/006-authzen-check-seam.md))

```go
// modules/authz/contract/check.go — the only cross-module surface of the PDP.
package contract

type Principal struct{ Type, ID string }          // AuthZEN subject {type,id}; e.g. {"user", uuid}
type Resource  struct{ Type, ID string }          // Type from the catalog's resource column

type Decision struct {
    Allow         bool   // false on deny AND on any internal failure (deny-always, C1)
    Reason        string // local only — never leaves the process (not on the wire)
    PolicyVersion int64  // the catalog version this decision was computed against (SD2)
}

type Checker interface {
    // Check answers one AuthZEN-shaped evaluation. It NEVER returns a non-nil
    // error for a deny; an error is reserved for caller misuse (empty args),
    // and even then the PEP treats it as deny.
    Check(ctx context.Context, principal Principal, action string, resource Resource) (Decision, error)
}
```

- **Registry + default** (STRUCTURE rule 5): `contract.Register(name, factory)` / `contract.Default()` —
  the default is the relational PG PDP over `authz` (ADR 006 §Decision 2). Core never hard-codes it.
- **Cache**: sits *inside* the default PDP implementation (or wraps it), behind the cache SPI (SD7) —
  not in front of `Check` in a way that could serve a stale decision after a version bump (key includes
  `policy_version`, so a bump changes the key).
- **Batch** (`CheckBatch`): AuthZEN §6 batch is a future convenience; `036b` ships single `Check` only
  unless a caller needs it (YAGNI; the seam shape allows adding it without breaking callers).

## 6. Task → sub-design map

| Task | GH | Sub-design | Owns | Depends |
|---|---|---|---|---|
| M3.1 permission catalog | #86 | [`036a-permission-catalog.md`](036a-permission-catalog.md) | `authz` schema, seed, CRUD APIs, audit rows, directory existence seam | M2 ✓ |
| M3.2 Check seam + PDP | #87 | [`036b-check-seam-pdp.md`](036b-check-seam-pdp.md) (APPROVED 2026-12-08) | `Checker` impl, registry, default PG PDP, TTL cache SPI, check-time membership reads | M3.1 ✓ |
| M3.3 PEP at gateway | #88 | [`036c-gateway-pep.md`](036c-gateway-pep.md) (APPROVED 2026-12-10) | gateway PEP over **admin-only** endpoints (Q-U2(a) — no citizen API exists yet), classification contract + exempt list, principal seam, `authz-grant` bootstrap CLI, PDP-down demo | M3.2 ✓ |
| M3.4 Attribute visibility | #89 | [`036d-attribute-visibility.md`](036d-attribute-visibility.md) (APPROVED 2026-12-15, **built**) | redaction at read paths per `025`/D017 sensitivity classes | M3.2, M1.3 |
| M3.5 Decision audit | #90 | [`036e-decision-audit.md`](036e-decision-audit.md) (APPROVED 2026-12-15, **built**) | `authz.decision.{allow,deny}` rows w/ policy_version, retention, `025` tokens (Q-U3(b) finalized there) | M3.2 |

**Approval scope of this umbrella**: approving `036` + `036a` + ADR `006` authorizes the **M3.1
build only**. Each later sub-design repeats this loop (self-grill → `design-critic` → user review).

## 7. Alternatives & deferrals (evidence: research §1/§3/§4)

| Alternative | Verdict | Why |
|---|---|---|
| SpiceDB / OpenFGA / OPA (embed or sidecar) | **Deferred** (ADR 006) | No sharing-graph/condition consumer exists; sidecars add a second source of truth + sync (Zitadel ADR 032 rejection); relational PDP is one engine + one store; revisit on concrete need. |
| Role hierarchy / composites (Keycloak) | **Deferred** | Keycloak-specific; Ory shows hierarchy is addable later as data; flat + group-assignment covers v1 (research Q2/Q3). |
| Tenant-custom permissions (editable catalog) | **Deferred** | `024b` draws a read-only catalog; `is_system` column keeps the schema ready for custom rows later (research Q1). |
| ReBAC / relationship tuples as the primary model | **Deferred** | OWASP's prefer-ABAC/ReBAC tension is recorded (ADR 006 evidence) — answered by deny-closed scoping + an attribute-capable seam, not by adopting a graph engine now. |
| Default-role-on-registration (D017 key) | **Deferred** (`036a` §8 Q3) | No consumer until registration wires it; the key registers only if the user opts in now. |
| `authz.v1.*` emission | **Reserved, not emitted** (SD3) | No consumer (M1.7 rule). |
| Check-time group-membership seam | **`036b`** | Not needed for M3.1 (assignment validates existence at write only). |
| Orphaned-assignment purge consumer | **Deferred** (research Q6) | Validate-on-write covers v1; purge runs when an event consumer exists. |

## 8. Open questions (cross-task; `036a`'s own §8 carries the M3.1-specific ones)

**All 3 questions below were answered by the user on 2026-12-04** (every one at its recommended
option) — rows marked ✅ carry the decision.

| # | Question | Options | Recommendation |
|---|---|---|---|
| Q-U1 ✅ **(b)** 2026-12-04 | When does `policy_state` first exist for a tenant — seed-only, or self-healing `INSERT … ON CONFLICT DO NOTHING` on first mutation? | (a) seed-only (mutations 500 on unseeded tenants); (b) self-healing insert-then-bump in the mutation tx. | **User picked (b)** — there is no tenant-provisioning path today (M5.4), so seed-only would 500 the first role create on any test tenant; self-healing stays one tx and is harmless when seeded. |
| Q-U2 ✅ **(a)** 2026-12-04 | Does the gateway PEP (M3.3) evaluate citizen-facing login/consent endpoints in M3's first ship, or admin-only first? | (a) admin-only in `036c`, citizen later; (b) both in `036c`. | **User picked (a)** — the Part 4 proof gate demos admin RBAC; citizen endpoints already have session-based gating; widening in `036c` is a scope call for that task's own grill. (Recorded now so `036c` doesn't assume.) |
| Q-U3 ✅ **(b)** 2026-12-04 | `025b` decision tokens (`authz.decision.allow/deny`) — finalize names in `036e` or now? | (a) now; (b) in `036e`. | **User picked (b)** — the tokens render M5.1's error/audit states; naming them before the audit rows exist would be speculative. `025b` already says "final token from M3.5's design". **Finalized in `036e` §3.3 (2026-12-16): the tokens are exactly `authz.decision.allow` / `authz.decision.deny`** — `025` §4/§4.2 updated in the same change. |

## 9. Grill record

- **Round 1 — self-grill (`design-grill`)**: this umbrella's findings U1–U6 below; `036a`'s
  own pass produced **F1–F9** (all local precision fixes — no SD1–SD7 change), recorded with
  dispositions in [`036a` §9](036a-permission-catalog.md).
  - **U1 (§0)** — Why-first preamble present with problem/value/criticality + task/Depends/Done-when
    restated ✓. Scope check: product, required by part gate → now ✓.
  - **U2 (split)** — Split decided *before* grilling (AGENTS): umbrella `036` + `036a` + ADR `006`,
    mirroring `023`/`032` precedent; later sub-designs per task. The critic reviews this split, not a
    monolith ✓.
  - **U3 (§4 SD2)** — `policy_state` single-row counter vs D010 append-only: alternatives tabled with
    rationale; user picks in `036a` §8 Q5's umbrella-side note (SD2 records the recommendation) ✓.
  - **U4 (§5)** — Seam sketch is contract-level only; implementation deferred to `036b` (no premature
    detail) but the *shape* (deny-inside-seam, version in Decision) is fixed so `036b` can't drift ✓.
  - **U5 (§3)** — Diagram shows ownership boundaries (cmd wires, authz owns schema, directory ids are
    plain values, audit in-tx) ✓.
  - **U6 (§8)** — Three cross-task questions carried with recommendations; M3.1-specific questions live
    in `036a` §8 (no duplication) ✓.
- **Round 2 — independent `design-critic` (2026-12-04)**: **VERDICT: APPROVED WITH CHANGES** —
  0 BLOCKER · 2 MAJOR · 6 MINOR · 2 NIT, **all in-scope `036a` doc corrections**; no finding
  touched SD1–SD7, ADR 006, or this umbrella's structure. Findings F1–F10 (canonical-JSON hash
  semantics; `resource_type`/`resource_id` mandatory on all seven audit payloads; four `012` §3.9
  → §3.5 re-cites; I14's non-existent wiring-test precedent; U10's DB-backed proofs moved to I17;
  `New(table)` signature + validation; achievable handler order for the assignment seam; `Location`
  header dropped; `contract/` shell deferred; §5 HTML-row wording → ad-hoc `html-artifact` skill
  (F10's *"script missing"* premise was later corrected — `.tmp/regen.py` exists; see `036a` §9))
  were **all applied**, with dispositions recorded in [`036a` §9](036a-permission-catalog.md). The
  critic also re-verified
  all round-1 F1–F9 applications, probed P1–P6 (P4 FAIL → now passes post-fix), and spot-checked
  14 evidence claims against the repo. The split is now grilled twice (self + independent) per
  AGENTS, and **all 10 split-wide §8 questions (7 in `036a` + 3 here) were answered by the user
  on 2026-12-04, every one at its recommended option**.

## 10. Verify record (umbrella)

Design-only: no build. Verification of this doc = the two grill rounds (§9) + user approval recorded
in §8/§11. The M3.1 build's verify record lives in `036a` §10 (`make check` + `make test-integration`
+ Done-when proof: roles assignable, CRUD audited, catalog tenant-scoped).

## 11. Manifest

| Field | Value |
|---|---|
| Design | `036` (this) + `036a` + [`docs/decisions/006`](../../decisions/006-authzen-check-seam.md) |
| Tasks | M3.1 (GH #86) — build authorized by this approval; M3.2–M3.5 each get their own sub-design |
| Evidence | research `2026-12-03-technical-authorization-rbac-catalog.md`; ADR 006 evidence list |
| Contract impact | new `authz` schema (7 tables, `036a` §3.2); audit tokens `authz.*` + `025` §4.1 additions; `authz.v1.*` reserved (SD3); one new `directory/contract` seam (`036a` §3.8); gateway routes `/admin/v1/roles*`, `/admin/v1/permissions` |
| Decisions recorded | SD1–SD7 (§4), deferrals (§7), Q-U1–Q-U3 (§8) |
| Status | `APPROVED` 2026-12-04 by the user (after 2 grill rounds + all §8 answered) — authorizes the M3.1 build only |
