# plan/01 — Goals & Scope

## Goals

- **Extensible form-builder for IAM.** Admin-defined forms (declarative JSON) that produce
  identity attributes, approvals, and consent. Extending behaviour must not require forking core.
- **Distributed by default.** Independent Go services, each with its own database, coordinated
  through events (outbox + bus). No shared DB, no synchronous service-to-service DB pokes.
- **Multi-tenant from day one.** `tenant_id` + `region` on every row; Owens/Okta patterns
  (control plane, cells, silo/pool/bridge) designed in, enforced gradually.
- **Policy-driven.** Authorization and attribute-release decisions go through a real policy
  plane (ReBAC tuples via SpiceDB/OpenFGA + OPA v1), never hardcoded `if`s.
- **Standards-aligned.** JSON Schema (draft-2020-12) for data, UI Schema lineage for
  presentation, OIDC/SCIM 2.0/WebAuthn interop, Kantara IAF + NIST 800-63 mapping for trust.
- **Observable & auditable.** Correlation IDs on every request, append-only audit of every
  event, OpenTelemetry export.

## Non-goals (for the whole build, ordered by "later")

- No UI builder console initially — API + machine-readable definitions first, Console in Section 7.
- No real enforcement of tenant isolation yet — columns from day one; RLS + cells in Section 5.
- No policy engine initially — only interface seams (PEP/PDP contracts), engine in Section 4.
- No legacy migrators (Kratos/Keycloak/Casdoor/ZITADEL) initially — Mapper SPI in Section 6.
- No JS evaluation inside the rule engine — we use a closed, deterministic rule DSL.

## Guiding principles

1. **Reuse, don't reinvent.** Reuse `google/jsonschema-go` for validation; reuse NATS
   JetStream, Postgres, chi. Only build what IS the product (engine, SPI, multi-tenancy).
2. **Extensible via SPI seams, not flags.** Every "AI what if" capability gets an interface
   with a working default implementation (see doc 05 §SPI).
3. **Version everything, mutate nothing published.** Published forms are immutable; version
   bumps create frozen blobs; submissions pin versions.
4. **Events are the contract.** Never call another service's DB. All cross-service effects go
   through the event backbone.
5. **Small steps, demo-able exits.** Every roadmap section ships with exit criteria that show
   a working thing to a human.
6. **Boring tech.** Go 1.26, Postgres 16, NATS JetStream, chi, Docker Compose for dev. No
   exotic infra until a section's problem requires it.

## Success criteria (product-level)

- Admin publishes a multi-version, localized form with conditional fields and PII-tagged
  attributes in under 10 minutes using only the API.
- An end user completes the form; the release decision comes from policy (ReBAC + OPA), not
  form code; the whole thing is reconstructible from the audit trail.
- A new field type or validation rule can be added with a plugin (SPI) without changing core.
- A migration from a legacy IAM (Kratos/Keycloak/Casdoor/ZITADEL) is a config-mapping exercise.