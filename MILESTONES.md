# Pramanik — Task Milestones

> **Project**: Pramanik — enterprise form-building platform for IAM (Go, distributed).
> **Sources of truth**: this file for tasks/status · `research/docs/` for plan/design (docs 00–07)
> · `docs/designs/` for approved design proposals (status field must be `APPROVED` before build)
> · `docs/STRUCTURE.md` for layout & libs (M0.0) · `.harness/tasks/*.json` per-task acceptance.
> **Status**: M0.0 **done** (2026-10-06, GH #59). D001 + D002 `APPROVED`. Next: M0.1 scaffold.
> **Design approvals**: **D001 (modular design)** and **D002 (structure blueprint)** — `APPROVED` 2026-10-06. Engine design lands at the M0.0/M1 gate.

## GitHub tracking

- **Milestones**: M0–M8 = GitHub milestones #1–#9; every task is an issue in its milestone.
- **Project board**: [Pramanik Build](https://github.com/users/VinodAtwal/projects/2).
- Issue title = table id (`M0.1 Go workspace…`) — **table id, issue title and harness task id stay in sync**.
- Labels: `Task` always; category labels (`SPI/Extension`, `Events`, `DB/Migrations`, `Security/PII`, `CI/DX`) where relevant.

## How to work a task (skills & agents)

1. **Read** — task row (*Depends* → *Done when*) + the part's proof gate (+ `.harness/tasks/<id>.json` if present).
2. **Design** — grill with **`design-grill`** (or `design-critic`), write/update the proposal in
   `docs/designs/<part-folder>/NNN-*.md`, present the verdict and **wait for the user's approval**
   (status → `APPROVED`). Tech/market/unknowns → **`deep-research`** first (report → `docs/research/`).
3. **Build** — `scaffolder` agent implements only the agreed scope, per **`pramanik-structure`** +
   `docs/STRUCTURE.md`, minimal code; Go quality via **`go-ultimate`** / **`golang-*`**;
   architecture via **`software-architecture`** / **`microservices-architect`**.
4. **Verify** — `make check` green **and** the row's *Done when* proof demonstrated.
5. **Close** — tick the row, close the GitHub issue with evidence, log counter-questions/corrections
   in the design doc (**`milestone-workflow`** holds the checklist).

**Status legend**: `[ ]` todo · `[~]` in progress · `[x]` done & verified · `[-]` dropped/deferred by user decision

**Reading the Depends column**: `—` = no predecessor, **parallel-safe** (multiple agents can take
these at once); `M0.1` = blocked until that task is `[x]`.

---

## Development parts (stages of delivery)

Delivery is sliced into **parts that end in proof gates (demos)**, not layers. A part is done
only when its proof has been shown to the human. Design docs for a part must be `APPROVED`
before its build tasks start.

| Stage | Part | Milestones | Goal (user story) | Proof gate (demo) | Retires risk | Design gate |
| --- | --- | --- | --- | --- | --- | --- |
| **A. Foundation** | 1 — Skeleton & e2e proof | M0 | As a dev: `make demo` shows create → event → audit, traced; engine seams pluggable | traced curl create → publish → audited row; sample plugin runs | workspace, event backbone, SPI seam, ops loop | D001 ✓ + D002 ✓, STRUCTURE.md ✓ |
| **B. Authoring core** | 2 — Author & version | M1 | As an admin: author, publish, version forms; published blobs immutable | byte-identical version fetch + audit of every mutation | data model, immutability, metaschema | definition-model doc + **human review gate before Part 3** |
| | 3 — Validate & render | M2 | As an admin: preview a conditional form server-side | preview endpoint renders rules-driven visibility/required correctly | validation & render contract | render-contract doc |
| **C. Capture & governance** | 4 — Submit & consent | M3 | As a user: submit/resume with PII + consent; tenants isolated | two tenants submit; reject returns per-field errors; PII in audit | PII/consent semantics, tenant isolation | PII & consent doc |
| | 5 — Policy plane | M4 | As an owner: releases gated by policy; deny path never leaks | live gated release + deny demo; every decision audited | authz correctness, fail-closed | engine-choice ADR (4.1) |
| | 6 — Tenancy tiers | M5 | As a premium tenant: silo via config, identical API | isolation matrix green; silo switch = config only | tiering/cells | tenancy & tiering doc |
| **D. Interop & product** | 7 — Interoperate | M6 | As an integrator: import legacy users + SCIM round-trip | dry-run → live import; `/Users` mapped read-back | SCIM/importer mapping | SCIM mapping doc |
| | 8 — Build & integrate | M7 | As an admin: build a form in the UI, publish, integrate via SDK/webhook | no-JSON form built, previewed, published, audited; SDK example runs | console/SDK contracts | console & SDK doc |
| **E. Assurance** | 9 — Assure | M8 | As an operator: evidence pack, DR drill, SLOs under load | compliance pack + DR drill report + SLO met | production/compliance | — |

Cross-part dependency spine: **Part 1 → 2 → 3 → 4 → 5 → 6 → 7 → 8 → 9** (M0 is the only hard
prerequisite; within-part parallelism per *Depends*; later re-ordering only by user decision —
plan `07-open-decisions.md`).

---

## Part 1 — M0 FOUNDATION (skeleton & e2e proof)

**Purpose**: repo + dev loop + one end-to-end traced request through the event backbone, and the
plug-and-play engine skeleton (`libs/spi`, `libs/engine`, `libs/iam`).

| # | Task | Depends | Done when | Status |
|---|------|---------|-----------|--------|
| 0.0 | Structure & extensibility blueprint: directory layout, libs inventory (every dep justified), SPI seams, conventions → `docs/STRUCTURE.md` | — | `docs/STRUCTURE.md` written and **user-approved** (D001 + D002 approved 2026-10-06); matches `pramanik-structure` | [x] |
| 0.1 | Go workspace: `go.work` + `cmd/pramanik` + `libs/evbus` (one `go.mod` per module) | 0.0 | every module `go build ./...` + `go vet ./...` clean; `libs/evbus` `Event`/`NewEvent` test green; `cmd/` compiles; `make check` runs build+vet+test | [x] |
| 0.2 | Lint/format/pre-commit CI **+ module-boundary test (`go list` import-graph guard)** | 0.1 | golangci-lint + gofmt + boundary test run in CI; violations fail the build | [x] |
| 0.3 | OpenAPI contract for FormDefinition CRUD (minimum) | 0.1 | `docs/openapi/form-definition.yaml` validates; CRUD + schemas defined | [x] |
| 0.4 | Gateway skeleton (chi): routing, corr-id injection, health checks (incl. extended matrix) | 0.1 | gateway starts; `/healthz` + `/readyz` + `/health/details`; `X-Request-ID` injected, echoed, in every log line | [x] |
| 0.5 | Postgres 16 + golang-migrate (embedded) + docker-compose dev env (Postgres + NATS JetStream) | 0.1 | `make dev` brings env up; migrate up → down → up reproducible per schema | [ ] |
| 0.6 | Distributed IDs (UUIDv7), correlation middleware, `slog` JSON logging, OTel export stub | 0.4, 0.5 | every log line carries uuidv7 + corr-id; OTel stub emits a span visible in the local collector | [ ] |
| 0.7 | Outbox table + relay in one module (proof, e.g. Audit) | 0.5, 0.6 | business write + outbox row in ONE tx; relay publishes with **`Nats-Msg-Id` = `event_id`**; redelivery deduped on `event_id` | [ ] |
| 0.8 | Plugin-kit demo: an SPI seam compiles and runs (sample plugin) | 0.1 | `plugins/sample` registers a field type + validator; core resolves it via registry without importing the sample | [ ] |
| 0.9 | Makefile dev loop + integration test proving curl create → publish → audited event | 0.3, 0.4, 0.6, 0.7, 0.8 | `make demo`: curl create → event published → audit row, request traced; test green in CI | [ ] |

**Proof gate**: curl create → publish → audited event end-to-end, traced; plugin-kit demo runs;
`make check` green. **Parallel-safe**: {0.2, 0.3, 0.4, 0.5, 0.8} after 0.1.

---

## Part 2 — M1 DEFINITION ENGINE (author & version)

**Purpose**: declarative form definitions as versioned, immutable, published blobs.

| # | Task | Depends | Done when | Status |
|---|------|---------|-----------|--------|
| 1.1 | OpenAPI contract for FormDefinition (`meta`, `dataSchema`, `uiSchema`, `policy`, `i18n`) | M0 | contract validates; matches `libs/engine` model structs | [ ] |
| 1.2 | Schema-of-schemas validation on ingest (metaschema) | 1.1 | invalid definition shapes rejected with field-pointer errors; fixtures green | [ ] |
| 1.3 | Lifecycle: draft → published → archived; editing a published form forks a draft | 1.2 | transitions enforced; fork produces new draft id, original untouched | [ ] |
| 1.4 | Version pin + immutable published blobs | 1.3 | `GET /v1/definitions/:id/versions/N` byte-identical forever (hash-checked test) | [ ] |
| 1.5 | Rule DSL (closed `if/then`, no JS) + dependency graph in `libs/engine` | 1.1 | evaluation deterministic; graph built; no expression eval anywhere | [ ] |
| 1.6 | SPI scaffold: `FieldDefiner`, `Validator`, `ValueTransformer`, `PolicyGate`, `Mapper`, `Notifier` registries with defaults | M0.8 | registries install defaults; override test proves replace-without-fork | [ ] |
| 1.7 | Events `forms.v1.definition.published/versioned/archived` via outbox + audit entries on every mutation | 1.3 | events emitted in-tx with outbox (`Nats-Msg-Id` = `event_id`); audit row per mutation | [ ] |
| 1.8 | Migrations for schema v1 + continuity (backup) of definitions | 1.3 | migrate up/down/up green; backup/restore demonstrated | [ ] |

**Proof gate**: full CRUD + publish + version byte-identical; invalid schema rejected; audit shows
who/what/when. **Human review gate**: engine model approved before Part 3.
**Parallel-safe**: {1.5, 1.6, 1.8} after 1.1.

---

## Part 3 — M2 VALIDATION & RENDER (validate & render)

**Purpose**: server-side validation + render contract from definition to typed form nodes.

| # | Task | Depends | Done when | Status |
|---|------|---------|-----------|--------|
| 2.1 | Wrap `google/jsonschema-go` (draft-2020-12); pointer-to-field errors | 1.2 | errors carry JSON pointers to fields; fixture set green | [ ] |
| 2.2 | Per-field i18n message resolution (labels/help/validation) from `i18n` block | 1.1 | missing translation falls back to default language; test per message kind | [ ] |
| 2.3 | Rule evaluation → visible set + merged required (schema + rule-driven) | 1.5 | conditional visibility/required correct for fixture forms | [ ] |
| 2.4 | Render contract: `(dataSchema, uiSchema, ctx) → typed node tree` JSON | 2.1, 2.2, 2.3 | contract documented + golden-file test; deterministic output | [ ] |
| 2.5 | Server-side preview API for a definition with sample data | 2.4 | preview endpoint returns rendered tree for sample data | [ ] |
| 2.6 | PII classification pass (prepares M3) | 1.6 | PII tags computed from `security.pii` + policy; consumed by M3.4 | [ ] |
| 2.7 | Tests: draft-07 + 2020-12 fixtures, cross-field validation, conditional visibility | 2.1, 2.3 | full fixture suite green in CI | [ ] |

**Proof gate**: preview endpoint renders a conditional form correctly for sample data; suite green.
**Parallel-safe**: {2.2, 2.6} early; 2.7 tracks 2.1/2.3.

---

## Part 4 — M3 SUBMISSIONS (submit & consent)

**Purpose**: end-user capture, version pinning, PII + consent, rejection semantics.

| # | Task | Depends | Done when | Status |
|---|------|---------|-----------|--------|
| 3.1 | Submission CRUD (tenant-scoped, pinned to form version); `Idempotency-Key` semantics | 1.4 | replayed `Idempotency-Key` returns same result; row pinned to version | [ ] |
| 3.2 | Draft / resume workflow | 3.1 | save → resume → submit round-trip; partial data preserved | [ ] |
| 3.3 | Submit → validate → accept/reject; reject events with failed field IDs + localized per-field errors | 2.1, 3.2 | reject payload lists per-field localized errors; accept stores typed data | [ ] |
| 3.4 | PII classification on fields + consent fields/records (Kantara Consent Receipt model) | 2.6, 3.1 | consent record stored with submission; PII flags visible in audit | [ ] |
| 3.5 | Read APIs: list by form/tenant; integrity report grouped by pinned version | 3.3 | report groups by pinned version; tenant-scoped reads only | [ ] |
| 3.6 | Outbox publish `submissions.v1.submitted/rejected`; notification/hook stub consumes + logs | 3.3 | events published in-tx; stub dedupes on `event_id` | [ ] |
| 3.7 | Backup + pool/RLS groundwork; cross-tenant isolation test in CI | 3.1 | cross-tenant read fails in CI test; backup/restore rehearsed | [ ] |

**Proof gate**: submit + resume with PII flag in audit; two tenants submit against the same form
and cross-tenant read fails; reject path returns per-field errors.
**Parallel-safe**: {3.4, 3.7} after 3.1.

---

## Part 5 — M4 POLICY PLANE (policy-gated everything)

**Purpose**: named authorization plane — PEP everywhere, PDP decides (ReBAC + OPA).

| # | Task | Depends | Done when | Status |
|---|------|---------|-----------|--------|
| 4.1 | Choose engine (default: SpiceDB); schema for form-definition, submission, tenant, region, cell, user | M3 | engine chosen (ADR in `docs/decisions/`); relationships covered | [ ] |
| 4.2 | Tuples written on tenant provisioning + member assignment + publish; `Check`/`ListObjects` behind cache + timeout | 4.1 | tuples written in-tx; cache + timeout wrapper; **deny on timeout** | [ ] |
| 4.3 | OPA v1 (Rego) bundles: region gates, publish-approval, field visibility, compliance; versioned + signed; in-process SDK or sidecar | 4.1 | bundle loads, verifies signature, version recorded on every decision | [ ] |
| 4.4 | PEP wrapper in gateway, definitions, submission; deny-closed default | 4.2, 4.3 | deny-closed test: PDP down ⇒ denied; wrapper in all three paths | [ ] |
| 4.5 | Field-level PEP: sensitive (SSN-like) fields render only per policy | 4.4, 2.4 | sensitive field absent for unauthorized caller; present for authorized | [ ] |
| 4.6 | Decision logging → audit trail (input + policy version) | 4.4 | every allow/deny in audit with input + policy version | [ ] |

**Proof gate**: release decision gated by policy in a live demo; deny path proves data never
returned; non-member cannot edit; every allow/deny audited with policy version.
**Parallel-safe**: {4.2, 4.3} after 4.1.

---

## Part 6 — M5 MULTI-TENANCY & CONTROL PLANE (tenancy tiers)

**Purpose**: tenant isolation by tier (bridge/pool/silo) + Okta-style cells.

| # | Task | Depends | Done when | Status |
|---|------|---------|-----------|--------|
| 5.1 | Tenant/region/cell model + inheritance resolution (global → region → org) | 4.1 | resolution tests for all precedence orders | [ ] |
| 5.2 | Tenant provisioning API: catalog (bridge), cell assignment, seed templates, write ReBAC tuples | 5.1, 4.2 | provision → usable tenant with tuples + seeds in one call | [ ] |
| 5.3 | Bridge (schema/RLS) + pool defaults; silo flag for premium tenants (single code path, storage interface) | 5.2 | same code path serves bridge and silo; silo via config, zero code change | [ ] |
| 5.4 | Gateway tenant routing; per-tenant keys/quotas | 5.3 | request routed to correct tenant; quota breach rejected clearly | [ ] |
| 5.5 | Isolation matrix tests: two tenants isolated; silo tenant works with identical API | 5.4 | isolation matrix green in CI | [ ] |

**Proof gate**: two tenants isolated on one deployment; silo via config with identical API;
isolation tests green.

---

## Part 7 — M6 SCIM & MIGRATION (interoperate)

**Purpose**: SCIM 2.0 interop + legacy importers via Mapper SPI.

| # | Task | Depends | Done when | Status |
|---|------|---------|-----------|--------|
| 6.1 | SCIM 2.0 service: `/Users`, `/Groups`, `/Schemas`, `/ServiceProviderConfig`, `/ResourceTypes`, `/Bulk` (RFC 7643/7644) | M5 | conformance fixtures green; endpoints validate against schemas | [ ] |
| 6.2 | Schema-driven attribute mapping: dataSchema ↔ SCIM attrs; custom extensions per form/tenant | 1.4 | mapping generated from definition; round-trip test | [ ] |
| 6.3 | Outbound provisioning (idempotent upsert by externalId) + webhook on failure | 6.2 | re-run creates no duplicates; failure fires webhook + audit entry | [ ] |
| 6.4 | Inbound import jobs: chunked, resumable, dry-run first, audited | 6.2 | kill → resume at chunk boundary; dry-run writes nothing | [ ] |
| 6.5 | Legacy importers via Mapper SPI: Kratos, Keycloak user-profile, Casdoor, ZITADEL | 6.2 | at least one importer runs dry-run → live against fixture data | [ ] |
| 6.6 | Sync history + reconciliation (diff report source ↔ destination) | 6.3, 6.4 | diff lists added/changed/missing; stored in sync history | [ ] |

**Proof gate**: import from one legacy system (dry-run → live) and SCIM round-trip; `/Users`
read-back mapped; outbound provisioned to mock target; failure paths logged.
**Parallel-safe**: {6.3, 6.4, 6.5} after 6.2.

---

## Part 8 — M7 BUILDER + SDKs (build & integrate)

**Purpose**: the no-code console + client SDKs + webhooks.

| # | Task | Depends | Done when | Status |
|---|------|---------|-----------|--------|
| 7.1 | Admin console: list / preview / publish / version / per-tenant view; audit viewer | 2.5 | admin completes all five flows in the UI | [ ] |
| 7.2 | Region override editor (global → region → org inheritance) | 5.1 | override saved, resolved, visible in preview | [ ] |
| 7.3 | Drag-drop builder surfaces UI-schema primitives (schema-first; writes the same JSON contracts) | 7.1 | builder output byte-matches hand-authored JSON contract | [ ] |
| 7.4 | OpenAPI-generated client SDKs + getting-started docs + examples | 1.1 | SDK generated from contract; example app runs against dev env | [ ] |
| 7.5 | Webhooks + retries + dedupe (notif/hook service backed by outbox) | 3.6 | delivery retried with backoff; duplicate suppressed by `event_id` | [ ] |

**Proof gate**: an admin copies a form from scratch in the UI without writing JSON, previews it,
publishes to one region, sees it in the audit log — through console and SDK.
**Parallel-safe**: {7.2, 7.4, 7.5} after their deps; 7.3 last.

---

## Part 9 — M8 HARDENING (assure)

**Purpose**: DR, load, security, compliance evidence, release automation.

| # | Task | Depends | Done when | Status |
|---|------|---------|-----------|--------|
| 8.1 | DR runbook + drills (regional failover, PITR restore) vs RPO ≤ 5 min / RTO ≤ 30 min | M7 | drill executed end-to-end; measured RPO/RTO recorded | [ ] |
| 8.2 | Load/perf tests (submission p99, PDP latency with cache); circuit breakers / bulkheads tuned | M7 | p99 targets met; breaker thresholds documented from results | [ ] |
| 8.3 | Security review: RLS, deny-closed PDP, idempotency, secret handling, OWASP in CI | 8.2 | findings triaged; OWASP checks green; no secrets in repo | [ ] |
| 8.4 | Compliance evidence: audit export API, consent receipts sample, Kantara IAF + NIST 800-63 mapping, WCAG audit | 8.3 | evidence bundle produced; export API + consent sample demonstrated | [ ] |
| 8.5 | Observability dashboards + SLOs finalized; error-budget alerting; release automation | 8.4 | dashboards live; SLO alerts fire in test; release pipeline automated | [ ] |

**Proof gate**: compliance pack + DR drill report; failover runbook executed end-to-end; SLOs met
under load; assessment-ready evidence bundle produced.

---

## Sequencing & delivery rules

Enforced by the `pramanik-structure` skill and checked at every task closeout:

- One `go.mod` per bounded-context module + per shared lib, glued by `go.work` (`go.work` is a
  committed architectural artifact, not a convenience).
- **Module boundaries are law**: no module imports another module's code; integration = contract
  interfaces (in-process, consumer-defined) or versioned events — enforced by the CI boundary test.
- One owner per data store (schema-per-module today → database on extraction, D001); never
  read another module's tables; no cross-schema FK/JOIN.
- DB change + outbox insert happen in ONE local transaction; relay publishes with
  `Nats-Msg-Id` = `event_id`; delivery at-least-once; consumers dedupe on `event_id`.
- Gateway owns correlation (`X-Request-ID)`; services log and store it; audit appends every envelope.
- Events are the contract — never call another module's data store.
- M0 is the only hard prerequisite; later re-ordering only by user decision
  (`research/docs/plan/07-open-decisions.md`).
- Every milestone ends with: docs updated, tests green, Makefile target runs cleanly.

## Definitions of Done (global, per part)

- [ ] All tasks in the part checked `[x]` here **and** issues closed on GitHub
- [ ] Part design docs in `docs/designs/` are `APPROVED`; counter-questions logged
- [ ] Proof gate demonstrated (demo-able to a human, approved by the user)
- [ ] CI green: build, lint, boundary test, unit + integration (`make check`)
- [ ] Docs updated; audit/event contracts versioned; no secrets in the repo
