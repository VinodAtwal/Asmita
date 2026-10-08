# 001 — Schema-per-tenant escalation path

- **Status**: accepted (M1.1)
- **Date**: 2026-10-08
- **Owners**: architecture (D007), M1 tenancy design (D008 §1 M1.1)
- **Related**: `docs/STRUCTURE.md` §2 rule 8 (tenancy systemic; escalation only via ADR)

## Context

Asmita defaults to **pooled Postgres + RLS** (`tenant_id`+`region` on every row, `FORCE ROW
LEVEL SECURITY`, transaction-local `SET LOCAL` via the `TenantCtx` wrapper, `tenant_app`
(NOBYPASSRLS) / `system_batch` (BYPASSRLS) roles). That default was chosen explicitly
(D007, D008 §2) over schema-per-tenant for the general case. But it is not a ceiling:
a regulated tenant may need a stronger isolation boundary than Row-Level Security.

## Decision

Schema-per-tenant is an **escalation path, not a default** — exercised only for tenants that
comply or contractually require it. Per D007 §8 Q6 the trigger prioritisation is:

1. **Compliance / customer contract (primary trigger)** — data-residency mandate, security
   review finding, or a contract explicitly requiring separate physical/logical separation.
2. **Extreme scale (emergency path only)** — documented and agreed with ops; never a
   routine capacity knob (research: pg pooling + RLS handles normal scale; fan-out
   migrations and pooler `search_path` interaction are real costs).

Escalating is **per-tenant and explicit** — a curated allowlist, not an automatic policy.

## Mechanics (what must hold before any tenant gets its own schema)

- **Store must be schema-aware**: tenant-scoped queries resolve `search_path`/schema from the
  verified tenant context (never request input — STRUCTURE rule 4), same rule 8 discipline as
  RLS.
- **Migrations fan out per tenant** (golang-migrate per-schema run, idempotent by rule 11);
  the schema list lives in ops config; schema-per-tenant does not weaken `directory.tenants`
  — it is an override layer on top of it.
- **RLS is superseded by the schema boundary** for that tenant: the schema itself enforces
  isolation; RLS stays on for consistency, `tenant_app`/`system_batch` grants are scoped to
  the per-tenant schema.
- **Events/outbox/audit stay instance-level**: a per-tenant schema still publishes through
  `directory.outbox` / `audit` (events are the contract across tenants, STRUCTURE rule 2/4);
  no tenant gets its own queue.
- **Data backfill** for the migrating tenant, verified by the M1.6-style isolation proof run
  against the escalated schema before cutover.

## Consequences

- (+) Strongest logical isolation for the tenants that need it; audit/outbox contract unchanged.
- (+) Both D007 §2 alternatives (a)/(b) are preserved as the documented path — no design lock-in.
- (−) Migration fan-out, pooler `search_path` interaction, catalog clutter — why it is an
  escalation, not the default.
- (−) Deploy tooling that runs per-schema migrations / per-tenant DSNs must exist before the
  first escalation.

## Alternatives considered

- **Schema-per-tenant now** (rejected): fan-out migrations + catalog bloat for zero current
  compliance driver (D008 §2).
- **No escalation path at all** (rejected): would force a costly re-architecture the day a
  regulated tenant arrives.