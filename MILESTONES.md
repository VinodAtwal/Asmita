# Pramanik — Task Milestones

> **Project**: Pramanik — enterprise form-building platform for IAM (Go, distributed).
> **Source of truth**: research in `docs/` (market research, build plan, design review, plan/ 0–7).
> **Status**: Milestone 0 not started. Documents are DRAFT awaiting review.

## GitHub tracking

- **Milestones**: M0–M8 created as GitHub milestones #1–#9 (each task is an issue assigned to its milestone).
- **Project board**: [Pramanik Build](https://github.com/users/VinodAtwal/projects/2) tracks all task issues with status.
- Issue titles use the `M<x>.<n>` id from the tables below (e.g. `M0.1 Go workspace…`).
- Labels: `Task` on every issue; category labels (`SPI/Extension`, `Events`, `DB/Migrations`, `Security/PII`, `CI/DX`) on relevant items.

Build order is M0 → M8. Later milestones may revisit earlier code but never change contracts
without a versioned event/subject change. Every milestone ships something runnable and
demo-able and ends with: **docs updated, tests green, Makefile target runs cleanly.**

---

## M0 — FOUNDATION

**Purpose**: repo + dev loop + one end-to-end traced request through the event backbone.

| # | Task | Status |
|---|------|--------|
| 0.1 | Go workspace: `go.work` + `services/`, `libs/`, `deployments/`, `docs/`; one `go.mod` per service + shared `libs` module | [ ] |
| 0.2 | Lint/format/pre-commit CI | [ ] |
| 0.3 | OpenAPI contract for FormDefinition CRUD (minimum) | [ ] |
| 0.4 | Gateway skeleton (chi): routing, corr-id injection, health checks | [ ] |
| 0.5 | Postgres 16 (per service) + golang-migrate (embedded) + docker-compose dev env (Postgres + NATS JetStream) | [ ] |
| 0.6 | Distributed IDs (UUIDv7), correlation middleware, `slog` JSON logging, OTel export stub | [ ] |
| 0.7 | Outbox table + relay in one service (proof, e.g. Audit) | [ ] |
| 0.8 | Plugin-kit demo: an SPI seam compiles and runs (sample plugin) | [ ] |
| 0.9 | Makefile dev loop + integration test proving curl create → publish → audited event | [ ] |

**Exit criteria**: curl create → publish → audited event end-to-end, with a traced request
visible in the tracing UI; plugin-kit demo SPI compiles and runs.

---

## M1 — DEFINITION ENGINE

**Purpose**: the core data model — declarative form definitions as versioned, immutable, published blobs.

| # | Task | Status |
|---|------|--------|
| 1.1 | OpenAPI contract for FormDefinition (`meta`, `dataSchema`, `uiSchema`, `policy`, `i18n`) | [ ] |
| 1.2 | Schema-of-schemas validation on ingest (metaschema); reject invalid definition shapes | [ ] |
| 1.3 | Lifecycle: draft → published → archived; editing a published form forks a draft | [ ] |
| 1.4 | Version pin + immutable published blobs; `GET /v1/definitions/:id/versions/N` byte-identical forever | [ ] |
| 1.5 | Rule DSL (closed `if/then`, no JS) + dependency graph in `libs/engine` | [ ] |
| 1.6 | SPI scaffold: `FieldDefiner`, `Validator`, `ValueTransformer`, `PolicyGate`, `Mapper`, `Notifier` registries with defaults | [ ] |
| 1.7 | Events `forms.v1.definition.published/versioned/archived` via outbox + audit entries on every mutation | [ ] |
| 1.8 | Migrations for schema v1 + continuity (backup) of definitions | [ ] |

**Exit criteria**: full CRUD + publish + version retrieval replicates published blob byte-identical;
invalid schema rejected at ingest; publish is immutable; audit shows who/what/when.

**Review gate**: engine model (M1) is reviewed by humans **before** any rendering code (M2).

---

## M2 — VALIDATION & RENDER

**Purpose**: server-side validation + render contract from definition to typed form nodes.

| # | Task | Status |
|---|------|--------|
| 2.1 | Wrap `google/jsonschema-go` (draft-2020-12); pointer-to-field errors | [ ] |
| 2.2 | Per-field i18n message resolution (labels/help/validation) from `i18n` block | [ ] |
| 2.3 | Rule evaluation → visible set + merged required (schema + rule-driven) | [ ] |
| 2.4 | Render contract: `(dataSchema, uiSchema, ctx) → typed node tree` JSON | [ ] |
| 2.5 | Server-side preview API for a definition with sample data | [ ] |
| 2.6 | PII classification pass (prepares M3) | [ ] |
| 2.7 | Tests: draft-07 + 2020-12 fixtures, cross-field validation, conditional visibility | [ ] |

**Exit criteria**: preview endpoint renders a conditional form correctly for sample data
(visible/required gains from rules); scheme of tests green.

---

## M3 — SUBMISSIONS

**Purpose**: end-user capture, version pinning, PII + consent, rejection semantics.

| # | Task | Status |
|---|------|--------|
| 3.1 | Submission service CRUD (tenant-scoped, pinned to form version); `Idempotency-Key` semantics | [ ] |
| 3.2 | Draft / resume workflow | [ ] |
| 3.3 | Submit → validate → accept/reject; reject events with failed field IDs + localized per-field errors | [ ] |
| 3.4 | PII classification on fields + consent fields/records (Kantara Consent Receipt model) | [ ] |
| 3.5 | Read APIs: list by form/tenant; integrity report grouped by pinned version | [ ] |
| 3.6 | Outbox publish `submissions.v1.submitted/rejected`; notification/hook stub consumes + logs | [ ] |
| 3.7 | Backup + pool/RLS groundwork; cross-tenant isolation test in CI | [ ] |

**Exit criteria**: submit + resume workflow with PII flag shown in audit; two tenants submit
against the same published form and cross-tenant read fails; reject path returns per-field errors.

---

## M4 — POLICY PLANE

**Purpose**: named authorization plane — PEP everywhere, PDP decides (ReBAC + OPA).

| # | Task | Status |
|---|------|--------|
| 4.1 | Choose engine (default: SpiceDB); schema for form-definition, submission, tenant, region, cell, user | [ ] |
| 4.2 | Tuples written on tenant provisioning + member assignment + publish; `Check`/`ListObjects` behind cache + timeout | [ ] |
| 4.3 | OPA v1 (Rego) bundles: region gates, publish-approval, field visibility, compliance; versioned + signed; in-process SDK or sidecar | [ ] |
| 4.4 | PEP wrapper in gateway, form-definition, submission; deny-closed default | [ ] |
| 4.5 | Field-level PEP: sensitive (SSN-like) fields render only per policy | [ ] |
| 4.6 | Decision logging → audit trail (input + policy version) | [ ] |

**Exit criteria**: release decision gated by policy in a live demo; deny path proves data never
returned; non-member cannot edit a definition; every allow/deny is in the audit trail with
policy version.

---

## M5 — MULTI-TENANCY & CONTROL PLANE

**Purpose**: tenant isolation by tier (bridge/pool/silo) + Okta-style cells.

| # | Task | Status |
|---|------|--------|
| 5.1 | Tenant/region/cell model + inheritance resolution (global → region → org) | [ ] |
| 5.2 | Tenant provisioning API: catalog schema (bridge), cell assignment, seed base templates, write ReBAC tuples | [ ] |
| 5.3 | Bridge (RLS) + pool defaults; silo flag for premium tenants (single code path, storage interface) | [ ] |
| 5.4 | Gateway tenant routing; per-tenant keys/quotas | [ ] |
| 5.5 | Isolation matrix tests: two tenants isolated on one deployment; silo tenant works with identical API | [ ] |

**Exit criteria**: two tenants isolated on one deployment; a silo tenant also works with
identical API; premium tenant moves to silo via config with zero code change; isolation tests green.

---

## M6 — SCIM & MIGRATION

**Purpose**: SCIM 2.0 interop + legacy importers via Mapper SPI.

| # | Task | Status |
|---|------|--------|
| 6.1 | SCIM 2.0 service: `/Users`, `/Groups`, `/Schemas`, `/ServiceProviderConfig`, `/ResourceTypes`, `/Bulk` (RFC 7643/7644) | [ ] |
| 6.2 | Schema-driven attribute mapping: dataSchema ↔ SCIM attrs; custom SCIM extensions per form/tenant | [ ] |
| 6.3 | Outbound provisioning (idempotent upsert by externalId) + webhook on failure | [ ] |
| 6.4 | Inbound import jobs: chunked, resumable, dry-run first, audited | [ ] |
| 6.5 | Legacy importers via Mapper SPI: Kratos, Keycloak user-profile config, Casdoor, ZITADEL | [ ] |
| 6.6 | Sync history + reconciliation (diff report source ↔ destination) | [ ] |

**Exit criteria**: import from one legacy system (dry-run → live) and round-trip via SCIM;
`/Users` reads back mapped attributes; outbound provisioned to a mock SCIM target; failure paths logged.

---

## M7 — BUILDER + SDKs

**Purpose**: the no-code console + client SDKs + webhooks.

| # | Task | Status |
|---|------|--------|
| 7.1 | Admin console: list / preview / publish / version / per-tenant view; audit viewer | [ ] |
| 7.2 | Region override editor (global → region → org inheritance) | [ ] |
| 7.3 | Drag-drop builder surfaces UI-schema primitives (schema-first; writes the same JSON contracts) | [ ] |
| 7.4 | OpenAPI-generated client SDKs + getting-started docs + examples | [ ] |
| 7.5 | Webhooks + retries + dedupe (notif/hook service backed by outbox) | [ ] |

**Exit criteria**: an admin copies a form from scratch in the UI without writing JSON, previews
it, publishes to one region, sees it in the audit log — through console and SDK.

---

## M8 — HARDENING

**Purpose**: DR, load, security, compliance evidence, release automation.

| # | Task | Status |
|---|------|--------|
| 8.1 | DR runbook + drills (regional failover, PITR restore) measured vs RPO ≤ 5 min / RTO ≤ 30 min | [ ] |
| 8.2 | Load/perf tests (submission p99, PDP latency with cache); circuit breakers / bulkheads tuned | [ ] |
| 8.3 | Security review: RLS, deny-closed PDP, idempotency, secret handling, OWASP in CI | [ ] |
| 8.4 | Compliance evidence: audit export API, consent receipts sample, Kantara IAF + NIST 800-63 mapping, WCAG audit | [ ] |
| 8.5 | Observability dashboards + SLOs finalized; error-budget alerting; release automation | [ ] |

**Exit criteria**: compliance pack + DR drill report; failover runbook executed end-to-end;
SLOs met under load; assessment-ready evidence bundle produced.

---

## Sequencing & delivery rules

- One `go.mod` module per service + one shared `libs` module, glued by `go.work`.
- Each service owns exactly one database; migrations are `golang-migrate`, embedded.
- DB change + outbox insert happen in ONE local transaction; delivery at-least-once, consumers dedupe on `event_id`.
- Gateway owns correlation (`X-Request-ID`); services log and store it; audit appends every envelope.
- Events are the contract — never call another service's DB.
- M0 is the only prerequisite; the rest can be re-sequenced by decision (open decisions in `docs/plan/07-open-decisions.md`).
- Every milestone ends with: docs updated, tests green, Makefile target runs cleanly.

## Definitions of Done (global)

- [ ] All tasks in the milestone checked off.
- [ ] Exit criteria demonstrated (demo-able to a human).
- [ ] CI green: build, lint, unit + integration tests.
- [ ] Docs updated (`docs/`), audit/event contracts versioned.
- [ ] No secrets in the repo; secrets via environment only.