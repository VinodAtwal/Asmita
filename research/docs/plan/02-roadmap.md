# plan/02 — Roadmap (split into sections)

Each section is an independent, reviewable unit with its own exit criteria. Build order is
0 → 8; later sections may revisit earlier code but never change the contracts without a
versioned event/subject change.

```
0  FOUNDATION            go.work monorepo, chi gateway + form-def + audit services,
                         Postgres 16 + golang-migrate, NATS JetStream, correlation ids,
                         health checks, outbox publish proof, Makefile dev loop.
                         EXIT: curl create → publish → audited event end-to-end, with
                         a traced request; plugin-kit demo SPI compiles and runs.

1  DEFINITION ENGINE     OpenAPI contract for FormDefinition; JSON Schema (data) +
                         UI Schema (fields) + rule DSL + i18n; immutable published
                         versions; draft → published → archived lifecycle; version pin.
                         EXIT: full CRUD + publish + version retrieval replicates
                         published blob byte-identical.

2  VALIDATION & RENDER   Validation service (google/jsonschema-go); UI Schema → component
                         tree; rule evaluation → visible set; server-side preview API.
                         EXIT: preview endpoint renders a conditional form correctly
                         for sample data (visible/required gains from rules).

3  SUBMISSIONS           Submission service; draft/resume; definition version pinned at
                         submit; PII classification + consent fields; submission events.
                         EXIT: submit + resume workflow with PII flag shown in audit.

4  POLICY PLANE          PEP/PDP split; ReBAC (SpiceDB default, OpenFGA option) + OPA v1
                         bundles; attribute-release decisions; consent records.
                         EXIT: release decision gated by policy in a live demo;
                         deny path proves data never returned.

5  MULTI-TENANCY         Tenant catalog; bridge (RLS) + silo tiers; Okta-style cells;
                         gateway tenant routing; per-tenant keys/quotas.
                         EXIT: two tenants isolated on one deployment; a silo tenant
                         also works with identical API.

6  SCIM & MIGRATION      SCIM 2.0 service (Users/Groups/Schemas/Bulk); inbound import +
                         outbound provisioning; legacy importers via Mapper SPI.
                         EXIT: import from one legacy system and round-trip via SCIM.

7  BUILDER + SDKs        Admin console (form builder UI), client SDKs, webhooks + retries.
                         EXIT: an admin copies a form from scratch in the UI without
                         writing JSON.

8  HARDENING             DR runbook (RPO ≤ 5 min / RTO ≤ 30 min), load tests, pen-test
                         pass, compliance evidence (Kantara + NIST mapping), release
                         automation.
                         EXIT: compliance pack + DR drill report.
```

## Delivery rules

- One `go.mod` module per service + one shared `libs` module, glued by `go.work`.
- Each service owns exactly one database; migrations are `golang-migrate`, embedded.
- Every section ends with: docs updated, tests green, Makefile target runs cleanly.
- Section 0 is the only prerequisite; the rest can be re-sequenced by decision.

## Sequencing notes

- Engine model (S1) is reviewed before any rendering code (S2).
- PII/consent folds into S3 (my recommendation) unless you object to pull it earlier.
- Audit consumes all `*.v1.*` events from day one so later sections need no retrofit.