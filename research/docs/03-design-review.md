# 03 — Design Review: forma (form-building platform for IAM)

> **Status: FOR REVIEW.** This document is the basis for the joint review before any further
> coding. Code written so far (`forma/` workspace skeleton: go.work, Makefile, docker-compose,
> libs stubs) is scaffolding ONLY and will not be extended until you approve this design.

---

## 1. Document split (for review in sections)

1. Goals & non-goals — what we are building, what we are explicitly not building yet.
2. Roadmap — the whole build split into sections/workstreams you can review independently.
3. Architecture diagram — container diagram of the distributed system.
4. Flow diagrams — definition lifecycle, submission lifecycle, event pipeline.
5. Engine details — the form engine itself (definition model, validation, conditional logic,
   rendering chain, policy hooks, extension SPI points).
6. Cross-cutting concerns — multi-tenancy, event contracts, telemetry, security.
7. Open questions — decisions I need from you before coding resumes.

---

## 2. Goals & non-goals

### Goals
- A distributed, extensible form-builder for IAM: admins define forms declaratively (JSON), end
  users fill them, identities/attributes get produced, and teams can extend behaviour without
  forking core.
- Multi-tenant from day one (Okta/AWS patterns: control plane + cells, silo/pool/bridge).
- Policy-driven: attribute/release approval goes through a real policy plane (ReBAC via
  SpiceDB/OpenFGA + OPA) — not hardcoded `if`s.
- Standards-aligned: JSON Schema data model, UI Schema presentation (JSON Forms lineage),
  OIDC/SCIM/WebAuthn interop, Kantara IA-level mapping.
- Incremental: each section ships as a small, demo-able step (build-plan doc 02).

### Non-goals (Phase 0, explicitly deferred)
- No real tenant isolation yet (columns exist, RLS/cells come in a later section).
- No policy engine yet (interface seams only).
- No UI builder console (API + machine-readable output first; SDKs later).
- No legacy migrators (Kratos/Keycloak/Casdoor/ZITADEL adapters later).

---

## 3. Roadmap — the build, split into sections

```
SECTION 0  FOUNDATION
           go.work monorepo, chi gateway + two services, Postgres 16 + golang-migrate,
           NATS JetStream, correlation IDs, health checks, Makefile dev loop.
           EXIT: curl create->publish->audit pipeline end-to-end with a traced request.

SECTION 1  DEFINITION ENGINE (core data model)
           OpenAPI contract for FormDefinition; JSON Schema (data) + UI Schema (fields)
           + rule tree (visibility/conditionals) + i18n blocks; immutable published
           versions; draft->published->archived lifecycle.

SECTION 2  VALIDATION & RENDERING
           Validation service on top of google/jsonschema-go (reuse, don't reinvent);
           UI Schema -> component tree; rule evaluation -> visible fields; live
           pre-submission preview API.

SECTION 3  SUBMISSIONS
           Submission service; drafts/resume; version-pinned definition at submit time;
           PII-classification on fields; submission -> event pipeline -> notifications.

SECTION 4  POLICY PLANE
           PEP/PDP split: ReBAC (SpiceDB default / OpenFGA option) + OPA v1 bundles;
           attribute-release approval; consent records (Kantara Consent Receipt).

SECTION 5  MULTI-TENANCY
           Tenant catalogs; bridge (RLS) + silo tiers; Okta-style cells per region;
           routing via gateway; per-tenant keys + quotas.

SECTION 6  SCIM & MIGRATION
           SCIM 2.0 service (Users/Groups/Schemas/Bulk); inbound import + outbound
           provisioning; legacy importers via Mapper SPI (Kratos/Keycloak/Casdoor/ZITADEL);
           reconciliation + audit.

SECTION 7  BUILDER + SDKs
           Admin console (form builder UI), client SDKs, webhooks + retries, docs.

SECTION 8  HARDENING
           DR runbook (RPO<=5min/RTO<=30min), load tests, pen-test pass, compliance
           evidence (Kantara IAF + NIST 800-63 mapping), release automation.
```

Each section = small PR-able increments with exit criteria (see doc 02 for detail).

---

## 4. Architecture diagram

```
                              ┌──────────────────────────────────────────────────────────┐
                              │                       control plane                       │
                              │                                                            │
     admins                   │  ┌────────────────┐   ┌────────────────┐   ┌────────────┐  │
     ──────────────── HTTP ─┐ │  │  TENANT SVC    │   │  POLICY ENTRY  │   │  CATALOG    │  │
                             │ │  (tenants, keys,│   │  (ReBAC+OPA)   │   │  (federated  │  │
                             │ │   quotas, cells)│   │   PDP         │   │   config)   │  │
                             │ └────────────────┘   └────────────────┘   └────────────┘  │
                             │                                                            │
     ┌──────────────┐        │  ┌─────────────────────────────────────────────────────┐   │
     │ tenant N     │────────┼─▶│                   CELL (region)                      │   │
     │ end users    │ HTTP   │  │    ┌─────────────┬───────────────┬───────────────┐   │   │
     └──────────────┘        │  │    │ GATEWAY     │  PEP          │  AUTH(Z)       │   │  │
                             │  │    │ (chi, route,│  (policy      │  (identify      │  │ │
                             │  │    │  corr-id)   │   guard)      │   caller)       │  │ │
                             │  │    └─────┬───────┴──────┬────────┴───────┬────────┘  │ │
                             │  │          │              │                │            │ │
                             │  │   ┌──────▼──────┐ ┌─────▼──────┐  ┌─────▼──────┐      │ │
                             │  │   │  FORM-DEF    │ │ SUBMISSION │  │   POLICY   │      │ │
                             │  │   │  engine      │ │  svc       │  │  PDP/OPA   │      │ │
                             │  │   │  (SRV-1)     │ │  (SRV-3)   │  │  (SRV-4)   │      │ │
                             │  │   │  DB: formdef │ │ DB: subms  │  │ DB: policy │      │ │
                             │  │   └──────┬───────┘ └─────┬──────┘  └─────┬──────┘      │ │
                             │  │          │                │                │            │ │
                             │  │   ┌──────▼──────┐        │                │            │ │
                             │  │   │  AUDIT       │        │                │            │ │
                             │  │   │  (append-only)│       │                │            │ │
                             │  │   └────────────┐ │        │                │            │ │
                             │  │                │ │        │                │            │ │
                             │  │     ╔══════════▼═▼════════▼════════════════▼══════╗     │ │
                             │  │     ║   EVENT BUS  (NATS JetStream, stream FORMA)  ║     │ │
                             │  │     ║  forms.v1.>  submissions.v1.>  policy.v1.>   ║     │ │
                             │  │     ╚═════════════════════════════════════════════╝     │ │
                             │  │            │            │          │          │         │ │
                             │  │   ┌────────▼──┐  ┌──────▼────┐ ┌──▼───────┐  │         │ │
                             │  │   │ SCIM 2.0  │  │ NOTIF/    │ │  WEBHOOK │  │         │ │
                             │  │   │ svc       │  │ HOOK      │ │  Relay   │  │         │ │
                             │  │   └───────────┘  └───────────┘ └──────────┘  │         │ │
                             │  └──────────────────────────────────────────────────────┐  │
                             │                                                            │
                             └────────────────────────────────────────────────────────────┘
      DIRECT storage rules:
      • each service owns exactly ONE DB — services never touch another's tables
      • all cross-service effects go through the event bus (outbox pattern)
      • gateway owns tenant routing + correlation; PEP owns authorization fast-path
      • PDP (policy) is shared logically, run per-cell for residency later
```

### Service responsibilities (all Go, so far confirmed)
| Service         | Owns                                                   | DB            |
| --------------- | ------------------------------------------------------ | ------------- |
| `gateway`       | routing, corr-id, tenant resolution                     | — (stateless) |
| `form-definition` | definitions, versions, publish (Engine owner S1–2)    | `formdef`     |
| `submission`    | submissions, drafts, version pinning, PII flags        | `subms`       |
| `policy`        | ReBAC tuples + OPA bundles, decisions                  | `policy`      |
| `audit`         | append-only ledger of all events                       | `audit`       |
| `scim`          | SCIM 2.0 + importers/provisioners                       | `scim`        |
| `notify`/`hook` | outbound webhooks, retries                             | `webhook`     |
| `tenant`        | tenants, cells, quotas, keys (control plane)           | `control`     |

---

## 5. Flow diagrams

### 5.1 Definition lifecycle (buy/approve/publish)

```
 admin                    gateway              form-definition        DB(formdef)      outbox→BU
   │  POST /v1/definitions  │                        │                    │              │
   │──────────────────────▶ │  (corr-id injected)    │                    │              │
   │                        │──────────────────────▶ │ INSERT draft       │              │
   │                        │                        │───────────────────▶│              │
   │                        │                        │ ◀──────────────────| id           │
   │                        │ ◀── 201 {id,status:draft}                   │              │
   │  POST .../{id}/publish │                        │                    │              │
   │──────────────────────▶ │──────────────────────▶ │ BEGIN tx           │              │
   │                        │                        │  UPDATE status     │              │
   │                        │                        │    published, ver++│              │
   │                        │                        │  INSERT outbox "forms.v1.           │
   │                        │                        │    definition.published"  ──────▶   │
   │                        │                        │ COMMIT tx          │              │
   │ ◀── 200 {version:N}    │────────────────────────│                    │ RELAY polls  │
   │                        │                        │                    │  pending rows │
   │                        │                        │                    │  publish → BU │
```

Key rule: **business change + outbox insert in the SAME local transaction**. The event cannot
be emitted without the DB change; consumers can't miss it. Exactly-once is NOT guaranteed;
consumers dedupe via `event_id`.

### 5.2 Submission lifecycle (end user)

```
 user                 gateway         PEP            submission svc      policy PDP
   │  GET /v1/forms/:id  │               │                  │               │
   │────────────────────▶│  resolve tenant + caller        │               │
   │                     │─────────────▶│  can(user,read,  │               │
   │                     │              │   form/def-123)  │──┐ ReBAC+OPA  │
   │                     │              │◀──────────────────── decision    │
   │                     │              │ allow+scope      │               │
   │                     │─────────────▶│                  │  GET definition version V  │
   │                     │              │◀─────────────────│               │
   │ ◀─ 200 {definition, version V, uiSchema, rules}        │               │
   │  POST /v1/submissions              │                  │               │
   │────────────────────▶│─────────────▶│  validate vs schema V             │
   │                     │              │  evaluate rules → final fields    │
   │                     │              │  classify PII + consent           │
   │                     │              │  WRITE submission (DB)            │
   │                     │              │  outbox: submissions.v1.submitted  │
   │ ◀─ 202 {submission_id}             │                  │               │
   │  POST .../approve   │              │  approval → policy.release.decide │
   │────────────────────▶│─────────────▶│── request release decision ──────▶│
   │                     │              │◀──────── allow? + constraints ────│
   │                     │              │  attribute release / writeback    │
   │ ◀─ 200 {decision, consent_id}      │                                  │
```

### 5.3 Event pipeline (outbox → bus → consumers)

```
  Service A                           NATS JetStream                          Service N
 ┌─────────────────┐    outbox    ┌──────────────────────────┐    consume   ┌────────────────┐
 │  local tx       │   ─────────▶ │  stream FORMA             │   ─────────▶ │ durable consumer│
 │  • update table │ rowexists*   │  subjects: forms.v1.>     │  (fetch+ack) │  dedupe on      │
 │  • insert outbox│              │           submissions.v1.>│              │  event_id       │
 └─────────────────┘              │           policy.v1.> ... │              └────────────────┘
        ▲                         └──────────────────────────┘
        │ relay: poll pending, publish, mark published
      *consumer sees msg after relay marks it; at-least-once delivery
```

Failure handling: relay keeps a row `pending` on publish error and retries next tick; a dead-letter
subject (`forma.dlq`) accumulates poison messages from consumers after N nacks.

### 5.4 Correlation & audit

Every HTTP request gets `X-Request-ID` (generated/forwarded at gateway). The id propagates:
HTTP headers into service, into DB rows (`request_id`), into outbox/envelope (`event_id`),
and into log lines. Audit service copies every envelope to an append-only table keyed by
`event_id` (unique), so a full request→event trail is reconstructible.

---

## 6. Engine details

### 6.1 Definition model (what an admin authors)

```jsonc
{
  "id": "019...uuid7", "tenant_id": "acme", "region": "global",
  "slug": "employee-onboarding", "name": "Employee Onboarding",
  "status": "published", "version": 3,
  "definition": {
    "meta": { "category": "profile", "targets": ["user.attributes"],
              "access": {"groups": ["hr-admin"], "policy": "policy/hr:release"},
              "language": "en", "i18n": {"de": {}} },
    "dataSchema": {                     // JSON Schema draft-2020-12
      "type": "object",
      "properties": {
        "displayName":     {"type": "string", "minLength": 1, "title": "Display name"},
        "department":      {"type": "string", "enum": ["eng","hr"]},
        "manager":         {"type": "string", "format": "email"},
        "startDate":       {"type": "string", "format": "date"},
        "badgeAccess":     {"type": "boolean"}
      },
      "required": ["displayName", "department"],
      "dependentRequired": {"badgeAccess": ["badgeZones?"]}
    },
    "uiSchema": [                       // declarative UI tree (JSON Forms lineage)
      {"id": "f1", "type": "text",     "path": "displayName",  "labelKey": "lbl.name"},
      {"id": "f2", "type": "select",   "path": "department",   "optionsKey": "opt.departments"},
      {"id": "f3", "type": "email",    "path": "manager"},
      {"id": "f4", "type": "date",     "path": "startDate",    "when": {"f2": "eng"}},
      {"id": "f5", "type": "checkbox", "path": "badgeAccess",  "when": {"f2": ["eng","hr"]}},
      {"id": "f6", "type": "group",    "labelKey": "grp.identity", "children": ["f2","f3","f4"]}
    ],
    "rules": [                          // conditional engine, evaluation order
      {"if": {"path": "department", "eq": "eng"}, "then": {"show": ["f4"], "require": ["f4"]}},
      {"if": {"path": "badgeAccess", "eq": true},  "then": {"show": ["badgeZones"]}}
    ],
    "security": { "pii": ["manager"], "fields": {"badgeZones.free": true} },
    "policy":   { "release": "policy/release/v1", "approval": ["manager"] }
  }
}
```

### 6.2 Engine pipeline (single form render)

```
 dataSchema ──────▶ VALIDATE schema shape (schema-of-schema)
 uiSchema  ──────▶ parse to component tree  (typed nodes, groups)
 rules     ──────▶ build dependency graph (path → visible/required)
                   │
  inputs (draft) ──┴─▶ 1. evaluate rules  → visible set + field-level errors
                      2. validate data against dataSchema (google/jsonschema-go)
                      3. compute required-by-layout  (merge schema + rule requirements)
                      4. classify PII / consent-relevant fields
                      5. produce normalized submission model (+ versions pinned)
```

Components: `libs/engine` owned by `form-definition` service, published as Go package so
Console/SDK reuse the same pipeline. No orphan UI logic: **serve-only, validate-server-side**.

### 6.3 Extension model (SPI points — the "highly extensible" requirement)

Extension SPI lives in `libs/plugin`; each is an interface, core ships with default impls and a
registry keyed by type. Third parties supply registees. Seams (mapped to doc 01 §7):

| SPI                    | What it extends                                        | Default |
| ---------------------- | ------------------------------------------------------ | ------- |
| `FieldDefiner`         | new UI field types (captcha, rich text, upload…)       | core set |
| `Validator`            | custom data validators beyond JSON Schema              | schema + built-ins |
| `ValueTransformer`     | normalize values pre-store (SSN, phone, dates)         | identity |
| `PolicyGate`           | custom release/approval gates                          | PEP/OPA |
| `EventFilter`/`Handler`| react to lifecycle events                              | built-in list |
| `RenderHook`           | custom rendering for headless/SDK output               | JSON tree |
| `Mapper`               | legacy import/export mapping (SCIM, ldap, CSV, Kratos) | SCIM 2.0 |
| `Notifier`            | delivery channels (webhook, email)                     | webhook |

Rule: **defaults work out of the box; any SPI can be overridden without forking core.**
Extensibility is verified by a "plugin kit" example in Section 0 exit criteria.

### 6.4 Versioning & immutability

- Editing a published definition creates a new draft (branch). Publishing bumps `version` and
  freezes the JSON blob. Submissions pin `version` at submit → replay-safe.
- Never mutate a published blob: new versions always. `GET /v1/definitions/:id/versions/N`
  returns byte-identical blob forever.

### 6.5 Validation engine choice (reuse, don't reinvent)

- Core: `google/jsonschema-go` (already researched) for draft-2020-12.
- UI/rule layer: our own `libs/engine` rule evaluator (small DAG, deterministic order).
- No embedded JS engines in the critical path; rules are a closed expression language.

---

## 7. Cross-cutting

- **Multi-tenancy**: `tenant_id` + `region` on every row from day 1; ownership enforced in
  service layer now, RLS + silo cells in Section 5. Gateway resolves tenant from token/host.
- **Event contracts**: envelope in `libs/evbus`; subjects `domain.vN.event`; consumers dedupe;
  schema registry for envelopes (Section 2).
- **Security**: OIDC caller-identity (Section 4), PEP before any data access, consent records,
  API keys per tenant in Section 5. Secrets only via env.
- **Telemetry**: correlation id + `slog` JSON now; OTel exports (traces→metrics) in Section 0 exit.

---

## 8. Open questions for you

1. **DB naming/ownership** — keep one gateway DB? Confirm each service owns exactly one DB
   (I recommended yes).
2. **Engine reuse** — OK to put engine in `libs/engine` so Console + SDK share it in-process?
3. **Rules language** — acceptable to start with the declarative `if/then` DSL above
   (no JS eval), or do you want expression strings (e.g. `jq`-style)?
4. **Audit scope** — audit consumes ALL `*:v1.*` events from day one (my rec), or only
   form/submission events in the beginning?
5. **Section order swap?** — I recommended publishing/versioning (S1) before validation
   rendering (S2). OK?
6. **PII/consent** — defer to Section 3 (my rec) or pull earlier?
7. **Plugin kit sample** — add a demo SPI plugin as a Phase 0 exit criterion (my rec: yes)?

---

## 9. What you are NOT asked to review yet

The specific service files under `forma/` (scaffolding only). Section-by-section semantics will
come after you sign off on this design and the open questions get answers.

## 10. Suggested next action

- You review sections 1–7 and answer §8.
- I lock decisions into a `docs/decisions/` ADR set (one page per decision).
- Then Section 0 coding: go.work + gateway + form-definition + audit + outbox proof
  (validated against the exit criteria + plugin-kit sample).