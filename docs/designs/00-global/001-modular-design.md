# D001 — Modular design: one deployable, hard module boundaries, extractable later

| | |
| --- | --- |
| **Status** | `APPROVED` <!-- DRAFT · IN REVIEW · APPROVED · IMPLEMENTED · SUPERSEDED · REJECTED --> |
| **Task** | M0.0 (amends `research/docs/plan/03-architecture.md` deployment shape) |
| **Author / date** | opencode, 2026-10-06 |
| **Approved by / date** | user, 2026-10-06 |
| **Supersedes / superseded by** | Supersedes the *deployment shape* (service map/container diagram) of plan/03; ownership rules, events, and domain model of plan/03 stay in force |

## 1. Proposal

**Restatement**: build Pramanik as a **modular monolith** — one binary (`cmd/pramanik`)
composing eight bounded-context modules (`gateway`, `definitions`, `submissions`, `policy`,
`audit`, `scim`, `webhooks`, `tenancy`) — where each module is a **separate Go module in
`go.work` talking only through contract interfaces (in-process) and versioned events (async)**,
owns its own Postgres **schema** (`formdef`, `subms`, `policy`, …) with zero cross-schema
FK/JOIN, and is extracted into a standalone service **only when a documented trigger fires**.
The engine stays plug-and-play (SPI seams per `pramanik-structure`); its detailed design lands
with the M0.0 / M1 design gate.

- **Non-goal**: no rewrite of plan docs' domain model, event subjects, SPI table, or
  milestone exit criteria — only *where code runs and how it is wired* changes.
- **Contracts touched**: none (events/OpenAPI unchanged). DB rule changes from "one database
  per service" to "one **schema** per module, extracted to a database with the module".
- **Evidence**: `docs/research/2026-10-06-technical-modular-architecture.md` (§2, 18 sources).

## 2. Fit in the global picture

- **Serves**: M0.0 (structure blueprint), M0.1 (workspace: `cmd/` + module set instead of
  8 service dirs), and every later milestone — which are written against *modules and
  contracts*, not against processes.
- **Why now**: plan/02 risk #11 ("over-distributing early — start with Form Definition +
  Submission + Policy + Audit") and plan/03's own dev shape (one compose file, `go run`,
  services joined by `go.work`) already point here; ZITADEL — the closest Go IAM peer —
  ships one binary with modular internals.
- **What stays sacred** (already rules): events are the only cross-boundary contract;
  DB write + outbox in ONE transaction; consumers dedupe on `event_id`; published
  definitions immutable; deny-closed PEP/PDP; `tenant_id` + `region` on every row.
- **Downstream**: M5 tiering (bridge/pool/**silo**) becomes *extraction-ready* rather than
  built up front; silo = a module promoted to its own DB/process via config.

## 3. Options considered

| Option | Why considered | Why accepted / rejected |
| --- | --- | --- |
| **Modular monolith: 1 binary, N Go modules, contracts + events, schema-per-module** (chosen) | research consensus + ZITADEL precedent + plan/02 risk #11; fastest to demo; keeps extraction cheap | **accepted** — boundaries stay compiler-enforced (separate modules), integration stays evented, ops stays trivial |
| 8 services × 8 databases from day one (plan/03 as written) | original plan; strongest isolation | rejected for *now* — 8 deployables, 8 migration pipelines and network failure modes before a single form works; Ory does this, but with a large team |
| Single module (`one go.mod`) + package conventions | simplest | rejected — Go does **not** enforce sibling package boundaries; boundaries erode import by import (daveamit: nested `internal/` + `go list` test would be all we'd have) |
| Big-bang later migration to services | postpones decision | rejected — contracts/events now make extraction a diff in `cmd/` + transport, not a rewrite |

## 4. Reasoning & best practices

- **Compiler-enforced seams**: each module = its own `go.mod`; `contract` modules contain
  only interfaces/DTOs/errors (zero deps); modules cannot import each other's `internal/` —
  the boundary fails the build, not code review.
- **Composition root**: only `cmd/pramanik` wires modules (Supervisor/`errgroup`, shared
  fate — fail fast, let the orchestrator restart).
- **Consumer-side interfaces**: contracts are defined where they're consumed (Go review
  guidance); the module exports concrete types; `cmd/` adapts.
- **Schema is part of the boundary**: schema-per-module, no cross-schema FK/JOIN, no
  cross-schema queries — the single-transaction superpower is used *deliberately within one
  module*; across modules it's outbox + events (already our rule).
- **Extraction triggers (write them down)**: (1) a module needs independent scaling,
  (2) two+ teams collide on one module's cadence, (3) physical isolation demanded
  (compliance/silo tier), (4) a module's failure must not affect others. Then: move schema →
  own DB, contract impl → RPC client, `cmd/` wiring → service discovery. Diff concentrated
  in composition root; events (NATS) already cross process lines.
- **Vertical delivery**: parts of development (see this doc's companion milestone rewrite) end in
  proof-gate demos, not layer completion.

## 5. Standards adherence

| Standard / convention | How this design adheres | Where it applies later |
| --- | --- | --- |
| DDD bounded contexts | modules = contexts (definitions, submissions, policy, scim…) with own model + vocabulary | everywhere |
| Fowler "MonolithFirst" / industry guidance | monolith first, extract on trigger; documented in research report | M5 silo tier |
| Go project layout & `go.work` (committed architectural artifact) | module-per-context + contract modules; layout in `docs/STRUCTURE.md` | M0.1 |
| Event-driven contracts (plan/06 §6.2, CloudEvents-shaped) | unchanged: `domain.vN.event`, outbox, dedupe | M0.7+ |
| Outbox + NATS JetStream at-least-once (official patterns) | unchanged + `Nats-Msg-Id` = `event_id` added to relay | M0.7, M0.9 |
| ZITADEL-style operability | single binary, simple ops, audit-first | M8 |
| Plan/03 ownership rules (never touch another context's data) | kept verbatim — strengthened to schema-level enforcement | all |

## 6. Attack vectors (design perspective)

| # | Vector / threat | Why it applies | Mitigation in this design | Residual risk |
| --- | --- | --- | --- | --- |
| 1 | **Cross-module data leakage via shared DB** | one Postgres now | schema-per-module + per-module DB role/grants; no cross-schema FK/JOIN; `go list` boundary test in CI; RLS groundwork stays in M3.7/M5 | compromised app role sees all schemas in-process → mitigate with per-module roles at extraction, RLS at M5 |
| 2 | Shared-process **blast radius** (panic in one module) | single binary | supervision: recover in event handlers; `errgroup` fail-fast for critical paths; module boundaries keep panics local where recovered | background worker panic policy must be explicit per module |
| 3 | Boundary erosion ("just this one import") | module convenience | compiler (separate modules) + `go list` import-graph test in M0.2 CI | test must be maintained when adding modules |
| 4 | Hidden coupling via **shared tables/queries** | schema-per-module | no cross-schema access rule; violations caught in review + query linting; events only | ad-hoc analytics joins — route through audit/read models |
| 5 | In-process contracts creating **chatty sync calls** | easier to call than to emit | convention + review: sync contract calls only for request path; anything fire-and-forget → event; timeouts on contract calls | needs M8.2 latency tests to catch drift |
| 6 | Extraction day cost explosion | deferred migration | contracts + events from day one; schema ownership clean; extraction trigger documented | RPC serialization gaps surface only at extraction — covered by contract tests (M6/CI) |
| 7 | Event retry duplicates (dup window 2 min) | NATS default | `Nats-Msg-Id` = `event_id` in relay **and** consumer-side dedupe on `event_id` (already a global rule) | publisher must recompute stable id on retry — asserted in M0.7 test |

## 7. Grill verdict

Grill answers (compressed): 1 simplest = modules + contracts + schemas, one `cmd/` ✓ ·
2 alternatives = §3 ✓ · 3 breaks first at: hot contract call paths and shared-DB query load —
mitigated by events-first convention and M8.2 benchmarks · 4 no event/OpenAPI change ·
5 no published artifacts touched · 6 `tenant_id`+`region` still on every row, schema grants
add a second wall · 7 PEP/PDP unchanged (service-side, deny-closed) · 8 no new secrets/PII
paths · 9 "never touch another context's DB" → "never touch another context's **schema**",
enforced stronger than before · 10 outbox unchanged (one transaction per module) ✓ ·
11 layout: `cmd/` + module set + contract libs; `go.work` unchanged ✓ · 12 contracts are
interfaces + registries ✓ · 13 deps: none added (fewer: no per-service drivers/migrations
duplication — one pipeline) · 14 diff: mostly moves wiring; delete `services/*` mains →
`cmd/pramanik` · 15 proof = M0.9 demo unaffected; boundary test = M0.2 addition ·
16 serves M0.0; unblocks M5 silo-as-extraction instead of bespoke code.

**Verdict: `APPROVED WITH CHANGES` (self-grill)** — changes applied: (a) `Nats-Msg-Id`
assertion added to §5/attack-7, (b) boundary test added to M0.2 scope, (c) extraction
triggers written explicitly (§4), (d) plan/07 decision #1 (DB ownership) reframed —
see §8 counter-question 1.

## 8. Counter-questions & corrections

| # | Question (who, date) | Answer | Resulting change to this doc |
| --- | --- | --- | --- |
| 1 | Plan/07 #1 asks "one DB per service strictly?" — does this contradict it? | It *answers* it: strictly one owner per data store, starting schema-scoped and becoming DB-scoped on extraction. No shared tables either way. | §1/§2 clarifies schema → database promotion |
| 2 | | | |

## 9. Approval record

| Date | Who | Decision | Evidence |
| --- | --- | --- | --- |
| 2026-10-06 | user | **APPROVED** — modular monolith accepted as first design decision; plan/03 deployment shape superseded | this conversation |

## 10. Consequences & rollback

- **Harder**: discipline required (no cross-schema SQL, no cross-module imports) — the
  compiler catches imports but not SQL; boundary test must stay in CI.
- **Weaker isolation today**: no process/DB wall until extraction — accepted risk, mitigated
  by schema grants, RLS groundwork (M3.7), and the extraction plan.
- **Ops win**: one binary, one migration pipeline, one deploy until a trigger fires.
- **Rollback**: if the monolith proves wrong mid-build, each module already has its own
  `go.mod` + contract + schema — promoting it to a service is the extraction path in §4,
  not a redesign.
- **Proof (Done when)**: `docs/STRUCTURE.md` (M0.0) reflects this layout and the user
  approves D001; boundary test green in CI (M0.2); `make demo` unchanged (M0.9).
