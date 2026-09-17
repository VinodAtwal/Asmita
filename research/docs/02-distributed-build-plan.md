# Distributed Build Plan & Operations — Form Builder for IAM (Go)

Date: 2026-09-13
Prereq: `01-market-research-iam-form-builder.md` (architecture, extensibility, multi-tenancy, policy plane, standards)

---

## 1. Goals & non-functional requirements

Build the product **part by part**, each part runnable and testable on its own, converging
on a **distributed system of services** (not a monolith, not premature microservices).

| NFR | Target |
|---|---|
| Shape | Multiple deployable services; API-first; event-driven integration |
| Availability | 99.95%+ (multi-AZ; Okta-style cells per region later) |
| Recovery | RPO ≤ 5 min (PITR), RTO ≤ 30 min (region) for form definitions + submissions |
| Multi-tenant | AWS silo/pool/bridge + Okta control/data plane + cells (§8 of doc 01) |
| Policy | PDP = ReBAC (Zanzibar engine) + OPA (Rego) at every PEP (§9 of doc 01) |
| Interop | SCIM 2.0 (RFC 7643/7644), OIDC/OAuth 2.0, WebAuthn, audit exportable |
| Schema change | Zero-downtime DB migrations (expand → migrate → contract) |
| Extensibility | SPI registries; no code change for new fields/validators/conditions (§7 of doc 01) |

---

## 2. Distributed-architecture principles (apply to every part)

1. **One service per bounded context; no shared DB between services.** Owned data only via each service's API/events.
2. **Events for integration, not synchronous calls**, for anything that can be understood as "something happened":
   events carry intent, are durable, replayable, versioned. Command/query stays synchronous (GET/POST).
3. **Outbox pattern**: every service writes its DB row + event in one local transaction; a relay publishes to the broker.
   No dual-write bugs, no lost events.
4. **Idempotency everywhere**: every write endpoint accepts an `Idempotency-Key`; every consumer dedupes by event ID.
5. **Versioned contracts**: REST/OpenAPI for external; internal events have schema version + `vN` topic naming; additive-only changes.
6. **Fail soft, degrade explicitly**: PDP/ReBAC/OPA have timeouts + cached decisions; on unavailable PDP, deny-closed for security,
   cached-allow for non-critical read gating only if policy allows.
7. **One identity model**: distributed IDs (`UUIDv7` for time-ordering) + correlation/trace propagation end-to-end.
8. **Keep it Go-idiomatic and boring**: stdlib-first, few deps; every dependency justified (see tooling stack).

---

## 3. Service decomposition

```
                         ┌──────────────────────────────┐
   External (REST/SDK)  │   Edge Gateway (OIDC verify,  │
   ───────────────────▶ │   rate limit, tenant routing, │
                         │   → cells)                   │
                         └──────────────────────────────┘
                                            │
   ┌──────────────┬──────────────┬──────────┼──────────┬───────────────┐
   ▼              ▼              ▼          ▼          ▼               ▼
 ┌────────┐   ┌─────────┐   ┌─────────┐  ┌─────────┐  ┌──────────┐  ┌───────────┐
 │ Form    │   │ Submission│  │ Identity │ │ Policy   │ │ Tenant /  │  │ Audit     │
 │ Defined │   │ Service   │  │ Binding  │ │ Service  │ │ Control  │  │ Service   │
 │ (auth,  │   │ (capture,  │ │ (flows,   │ │ (PDP:    │ │ plane    │  │ (immutable│
 │ version, │   │ pin-to-    │ │ SCIM map) │ │ ReBAC+   │ │ cells/    │ │ event log)│
 │ publish) │   │ version)   │ │          │ │ OPA)     │ │ tenants)  │ │           │
 └────┬─────┘   └────┬──────┘  └────┬─────┘  └────┬─────┘  └────┬─────┘  └─────┬─────┘
     │ DB(owner)     │ DB(owner)    │ DB(owner)   │ DB(owner)   │ DB(owner)    │ DB(owner)
     ▼               ▼              ▼             ▼             ▼               ▼
  ┌──────────────────────────────────────────────────────────────────────────┐
  │ Event bus (NATS JetStream / Kafka): `forms.v1.*`, `submissions.v1.*`,      │
  │ `policy.v1.*`, `identity.v1.*`, `scim.v1.*`, `tenant.v1.*`, `audit.v1.*`   │
  └──────────────────────────────────────────────────────────────────────────┘
                                      │
         ┌────────────────────────────┼────────────────────────────┐
         ▼                            ▼                            ▼
   ┌───────────────┐          ┌───────────────┐            ┌───────────────┐
   │ SCIM Sync svc │          │ Notification / │           │ Read model    │
   │ (import/export│          │ Hook service    │           │ / Search svc  │
   │  provisoning) │          │ (webhooks)      │           │ (projections) │
   └───────────────┘          └───────────────┘            └───────────────┘
```

### Service responsibilities & DB ownership
| Service | Owns (DB) | Publishes | Consumes |
|---|---|---|---|
| **Form Definition** | form_definitions (+ versions, meta/policy/i18n schemas) | `forms.v1.definition.published/versioned/archived` | `tenant.v1.tenant.provisioned` (seed base templates) |
| **Submission** | submissions (pooled RLS / silo per tenant), pinned by form version | `submissions.v1.submitted/validated/rejected` | `forms.v1.*`, `policy.v1.decision.events` (rejected) |
| **Identity Binding** | flow attempts, identity→SCIM attribute mapping cache | `identity.v1.flow.*`, `identity.v1.assured.*` | `submissions.v1.submitted` |
| **Policy** | ReBAC tuples (SpiceDB store), OPA bundles+data, decision log index | `policy.v1.decision.logged`, `policy.v1.bundle.activated` | `tenant.v1.*`, `forms.v1.published` (recompile gates) |
| **Tenant / Control plane** | tenants, regions, cells/placement, entitlements (bridge catalog schema) | `tenant.v1.tenant.provisioned/region.assigned/cell.assigned` | — |
| **Audit** | immutable audit entries (append-only, retention) | `audit.v1.entry.appended` | everything (via `audit.v1.*`) |
| **SCIM Sync** | SCIM users/groups + mapping tables + sync history | `scim.v1.user.synced`, `scim.v1.error` | `identity.v1.assured.*`, `forms.v1.published` (schema→SCIM ext) |
| **Notification / Hook** | webhook endpoints, delivery queue | — | `*.v1.*` (filters) |
| **Read/Search** | projections denormalized for admin lists, integrity/version reports | — | `forms.v1.*`, `submissions.v1.*`, `policy.v1.*` |

Each service exposes: REST/OpenAPI (through gateway), internal gRPC/connect if needed, and consumes events.

---

## 4. Database design, migrations, and RLS

### 4.1 Stack & layout
- **PostgreSQL 16+** per service (pgx driver). JSONB for form definitions (schema), submissions (data), uiSchema, policy.
- **Row-level security (RLS)** on pooled data: `SET LOCAL app.tenant_id = $1` per request context; WHERE is enforced by Postgres (defense in depth even if a query forgets the filter).
- **IDs**: `UUIDv7` primary keys (time-ordered, index-friendly, no coordination); ULID for event streams.

### 4.2 Migration tooling & rules
- Tool: **golang-migrate** (or goose) — versioned SQL per service, embedded via `embed.FS`, run at deploy in a dedicated step (not application bootstrap).
- **Expand → migrate → contract** (zero-downtime), never destructive-first:
  1. Additive change (new column/table nullable) + deploy new code reading/writing both.
  2. Backfill/dual-write if needed (background job or statement).
  3. Switch read/write paths to the new shape; validate.
  4. Contract: drop the old column/table in a later migration.
- Rules: migrations are append-only files (never edit a merged migration); each migration gets a hash checksum; `down` migrations kept for local/dev only; production uses forward-fix not rollback.
- Cross-service ordering is by deployment pipeline (service A migration+deploy before service B that depends on the new event/field).

### 4.3 Schema registry
- The **form-definition JSON schema-of-schemas** is versioned and validated on ingest (metaschema). Adding a field type/validator = registering metadata + renderer, not a migration.
- UI-schema vocabulary, policy attribute names, and SCIM extensions are versioned contracts with additive-only evolution (semver), validated against meta-schemas in CI.

### 4.4 Continuity (migration → continuity → DR)
- **Backups**: WAL archiving (PITR) + nightly full + periodic delta; encrypted, stored cross-region; retention policy per tenant tier.
- **Replication**: sync replication within cell/AZ (committed only on ≥2 nodes), streaming async replica cross-region (~1s lag); read replicas for read model/search.
- **Connection pool**: PgBouncer/RDS Proxy in front; per-service pool sizing; request-level timeouts so a slow DB doesn't stall the plane.
- **DR runbook (regional)**: promote cross-region replica → repoint gateway/traffic → replay outbox relays from event broker (which is replicated). Target **RPO ≤ 5 min, RTO ≤ 30 min** for definitions+submissions.
- **Data residency**: keep service code DB-agnostic to location so a cell (Okta model, §8 doc 01) can be deployed per region; backups never cross region without policy approval.
- **Integrity**: submission's form version pinned; read-side "integrity report" (Form.io-style) + audit gives full provenance.

---

## 5. Eventing & integration essentials

- **Outbox table** `(id, event_id, source, topic, payload, published_at)` in each service's DB; relay (transactional listener or poller) → broker. Publish is exactly-once-ish; consumption is at-least-once with dedupe.
- **Broker**: NATS JetStream default (simple, Kubernetes-friendly) or Redpanda/Kafka if throughput/multi-region needs grow; all code behind a `Bus` interface (swap later).
- **Event catalog** (versioned, additive): name, schema, produced-by, consumed-by, idempotency key, examples — maintained under `docs/events/`.
- **Retries & backoff** on consumers; dead-letter topic + alerting.
- Published-event vs private-event discipline: private events stay in the service's outbox pattern too but only to its own projections.

---

## 6. SCIM 2.0 & identity migration

### 6.1 SCIM server surface (RFC 7643/7644)
Endpoints on SCIM Sync service (via gateway): `/Users`, `/Groups`, `/Schemas`, `/ServiceProviderConfig`, `/ResourceTypes`, `/Bulk`.
- **Schema mapping is schema-driven**: our JSON-schema `dataSchema` ↔ SCIM attributes; core schema + enterprise extension + **custom SCIM extensions** published per form/tenant (`/Schemas` returns them).
- Spec-compliant behaviors: pagination `startIndex/count`, `filter`/`sort` basics, `ETag`/version change tracking, `meta.lastModified`, `externalId`, patch semantics, bulk upsert, 409/412 on version conflict.

### 6.2 Inbound/outbound sync engine
- **Outbound provisioning**: on `identity.v1.assured.*` / `forms.v1.published`, transform submission → SCIM user; idempotent upsert by `externalId`/mapping table; sync status column + webhook on failure.
- **Inbound import**: map legacy user records → our form payload + SCIM; create identities, dedupe, audit.
- **Sync history & reconciliation**: per-identity sync log; scheduled reconciliation pass comparing source ↔ destination with diff report.

### 6.3 Migration tooling (legacy → us)
- **Importers**: CSV/JSON adapters and **adapters for the cloned ecosystems** (Kratos identities, Keycloak `kc.user.profile.config`, Casdoor `User`, ZITADEL schema-users) — each is a `Mapper`/adapter SPI extension (§7 doc 01).
- **Schema translation**: legacy attribute → our dataSchema → SCIM attrs: a declarative mapping file validated in CI before mass import; trial import on a preview tenant.
- **Chunked, resumable, audited**: runs as a job with checkpoint/resume, change-list report, and full audit; dry-run mode first.

---

## 7. Observability & operations

- **Tracing**: OpenTelemetry (OTLP) with `traceparent` propagation from gateway through services → broker → consumers.
- **Metrics**: RED per service/endpoint, PDP decision latency/cache-hit, outbox lag, broker lag, RLS/connection counts, SCIM sync errors.
- **Logs**: structured (JSON), correlation `request_id`/`trace_id`, tenant/region/principal attributes (no PII values).
- **Dashboards + SLOs**: availability 99.95%, PDP p99 < 10 ms (cached) / < 50 ms (cold), submission write p99 < 150 ms, sync freshness.
- **DR drills**: quarterly regional failover drill; backup restore drill; measured RPO/RTO recorded.

---

## 8. Phased build plan (part by part)

> Every phase ships something runnable and demo-able. Exit criteria must pass before the next phase.

### Phase 0 — Repo & foundation skeleton
Steps:
1. Go workspace + directory layout (services/, libs/, deployments/, docs/), lint/format/lint CI, pre-commit.
2. OpenAPI first contract for Form Definition CRUD (minimum) + gateway skeleton (chi/stdlib, OIDC verify stub, rate limit).
3. Postgres per-service bootstrap + golang-migrate wiring + `docker-compose`/kind dev env (postgres, NATS).
4. Distributed IDs (UUIDv7), correlation middleware, structured logging, OTel export stub.
5. Outbox table + relay skeleton in one service (proof, e.g. Audit).
Exit: two services talk through the broker; a migration runs; a traced request is visible in the tracing UI.

### Phase 1 — Form Definition Service (core domain)
Steps:
1. Definition model: `meta`, `dataSchema`, `uiSchema`, `policy`, `i18n`; version-based model (draft → published → archived).
2. Meta-schema validation on ingest (schema-of-schemas); duplicate detection; idempotent writes.
3. CRUD + publish API (REST via gateway); immutable published versions; submissions NOT yet.
4. SPI scaffold: field-type, validator, condition registries with empty + example registrations.
5. Events `forms.v1.definition.published/versioned`; audit entries on every mutation.
6. Migrations for schema v1 + continuity backup of definitions.
Exit: multi-step test: author draft → preview → publish → version; curveball: invalid schema rejected, publish is immutable; audit shows who/what.

### Phase 2 — Validation engine & rendering contract
Steps:
1. Wrap `google/jsonschema-go`; pointer-to-field errors; Kratos-style localized messages; `iam:` extension keywords.
2. Per-field i18n message resolution (labels/help/validation) from the `i18n` block.
3. Rendering contract: `(schema, uiSchema, ctx) → typed nodes` JSON; server-rendered fallback template.
4. Integrate with policy plane OUTPUTS (field gates) — but plane itself is Phase 4; stub decision provider now (`PolicyClient` interface).
5. Tests: schema fixtures (draft-07 + 2020-12), cross-field validation, conditional visibility.
Exit: a registration form renders from a definition in React with working per-field errors (English + one other locale) against real validation.

### Phase 3 — Submission Service & events
Steps:
1. Submissions table (tenant-scoped, pinned to form version), RLS enabled; `Idempotency-Key` semantics.
2. Submit + validate + accept/reject flow; reject events with failed field IDs.
3. Read APIs: list by form/tenant, integrity report (submissions grouped by pinned version).
4. Outbox publish `submissions.v1.submitted/rejected`; Notification/Hook service stub receives and logs.
5. Backup + pool/RLS test (cross-tenant isolation test in CI).
Exit: two tenants submit against the same published form; cross-tenant read fails; integrity report groups by version; reject path returns per-field localized errors.

### Phase 4 — Policy plane (ReBAC + OPA)
Steps:
1. Choose engine (decision in §13 doc 01: default SpiceDB); schema for `form-definition`, `submission`, `tenant`, `region`, `cell`, `user`.
2. Tuples written on tenant provisioning + member assignment + publish; `Check`/`ListObjects` service behind cache + timeout.
3. OPA bundles (Rego v1): region gates, publish-approval, field visibility, compliance rules; signed + versioned bundles via HTTP/S3; in-process SDK or sidecar (decision).
4. PEP wrapper in Form Definition, Submission, Gateway; deny-closed default; decision logging to Audit.
5. Field-level PEP: SSN-like fields render only when role=admin.
Exit: a non-member cannot edit a definition; a region-gated field renders/validates per OPA rule; every allow/deny is in the audit trail with policy version.

### Phase 5 — Multi-tenancy & control plane
Steps:
1. Tenant/region/cell model + inheritance resolution (global → region → org) implementation.
2. Tenant provisioning API: creates catalog schema (bridge), assigns cell, seeds base templates, writes ReBAC tuples.
3. Isolation matrix tests: bridge/RLS defaults, silo flag for premium tenants (single code path, storage interface).
4. Cross-cell routing: tenant registry maps tenant → cell → service URL/config (control-plane, Okta model).
Exit: provision an org under a region; overrides resolve correctly; premium tenant moves to silo via config with zero code change; isolation tests green.

### Phase 6 — SCIM 2.0 & migration
Steps:
1. SCIM endpoints (Users/Groups/Schemas/…) on SCIM Sync service; schema-driven attribute mapping; `/Schemas` exposes extensions.
2. Outbound provisioning + inbound import jobs (chunked, resume, dry-run); mapping tables + sync history.
3. Kratos/Keycloak/Casdoor/ZITADEL importers as `Mapper` SPI adapters; legacy schema translation files + CI validation.
4. Reconciliation + change-list reporting; audit of all sync/migration operations.
Exit: import a legacy user dump on a preview tenant (dry-run → live), SCIM `/Users` reads back mapped attributes, outbound user provisioned to a mock SCIM target, failure paths logged.

### Phase 7 — Console & builder UX + externalization
Steps:
1. Console: list/preview/publish/version/per-tenant view; region override editor; audit viewer.
2. Drag-drop builder surfaces UI-schema primitives (schema-first; builder writes the same JSON contracts).
3. SDKs (OpenAPI-generated client) + getting-started docs + examples; publish as internal package; externalization hooks.
Exit: an admin (no code) creates a field, previews it, publishes to one region, sees it in the audit log — through console and SDK.

### Phase 8 — Hardening & continuity
Steps:
1. DR drills (regional failover, PITR restore) measured against RPO/RTO; backups verified.
2. Load/perf test (submission p99, PDP latency with cache), circuit breakers/bulkheads tuned.
3. Security review: RLS, deny-closed PDP, idempotency, secret handling, OWASP in CI.
4. Compliance evidence: audit export API; consent receipts sample; WCAG audit of renderer.
5. Observability dashboards/SLOs finalized; error-budget alerting.
Exit: failover runbook executed end-to-end; SLOs met under load; assessment-ready evidence bundle produced.

---

## 9. Verification strategy per phase
- Every phase: unit + integration tests in CI; contract tests (OpenAPI/pact-style) at service boundaries;
  migration tests (migrate a fixture DB from N to N+1 both directions, checksum mismatch detect);
  isolation tests in every phase after RLS lands; seed/fixture definitions committed under `testdata/`.

## 10. Tooling stack (draft; every dep justified)
- Go 1.26+, pgx, golang-migrate, sqlc or sqlc-lite (typed queries), chi or stdlib router
- NATS JetStream (default bus) behind a `Bus` interface
- SpiceDB (default ReBAC) or OpenFGA; OPA v1 (`opa/v1/rego`, bundles)
- OpenTelemetry SDK + OTLP collector; Prometheus/Grafana (or hosted)
- Testcontainers for Postgres/NATS/OPA in tests

## 11. Risks to watch
- PDP latency/cost at render-time: mitigate with cached/stale-tolerant decisions (§9 doc 01).
- Migration complexity across many services: keep contracts additive; one migration/deploy pipeline per service.
- SCIM mapping drift when form schemas evolve: only published versions mapped; change requires new SCIM extension version.
- Over-distributing early: gate each new service on a real bounded-context owner; start with Form Definition + Submission + Policy + Audit, add others when justified.

## 12. Suggested first concrete step
Phase 0 scaffolding: Go workspace, OpenAPI skeleton for `Form>Definition` CRUD, Postgres + golang-migrate,
NATS dev bus, outbox+relay proof, OTel stub, UUIDv7 + correlation. ~1 week, fully demo-able.