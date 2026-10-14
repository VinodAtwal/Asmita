# Asmita — Enterprise IAM Platform

Asmita is an enterprise identity & access management platform in Go: **OIDC-Provider** single
sign-on with passkey-first MFA, a directory of users/groups/attributes, policy-driven
authorization, SCIM provisioning — plus a declarative, per-tenant **user-profile attribute
schema** (registration/account collection points), not a form-builder product. **Modular
monolith** in Go: one binary (`cmd/asmita`), bounded-context modules, one shared store rule,
audit append-only in-tx. Multi-tenant from day one (pooled Postgres + RLS), extensible via SPI
without forking core — built on **small, focused libraries only** (no product-scale deps).

Root architecture: `docs/research/2026-10-07-technical-iam-rearchitecture.md`.

## Repository layout

| Path | Contents |
| --- | --- |
| `MILESTONES.md` | Tasks M0–M6 as 7 development parts with proof gates, dependencies, status |
| `AGENTS.md` | Agent workflow: read-first order, task loop, rules digest, commands |
| `docs/STRUCTURE.md` | Source of truth: layout, hard rules, dependency inventory, checklists |
| `docs/designs/` | Design proposals per part (`00-global/`, `M0…M6/`), approved before code |
| `docs/decisions/` | One-page ADRs · `docs/openapi/` edge contracts · `docs/templates/` doc templates |
| `docs/research/` | Dated research reports (deep-research skill output) |
| `cmd/asmita/` | Composition root — the only deployable (wires all modules) |
| `modules/` | Bounded contexts: `gateway`, `audit` (M0.3/M0.6); M1–M4 module names per D007 |
| `libs/` | Shared modules: `evbus`, `spi` (pure logic, no side effects) |
| `plugins/` | SPI override demos (own `go.mod`; blank-imported by `cmd/`) only when a seam needs proving |
| `deployments/compose/` | Dev env: Postgres 16 (+ NATS only when a consumer exists) |
| `.opencode/` | Multi-agent setup: agents (`design-critic`, `implementation-critic`, `scaffolder`), skills, precedence rules |

## Build order

Milestone 0 (foundation) → 6 (assurance) as 7 development parts, each ending in a
demo-able proof gate. See `MILESTONES.md` for tasks, dependencies, and exit criteria.

## Key architectural rules

1. One `go.mod` per module/lib, glued by `go.work`; only `cmd/asmita` wires modules.
2. One owner per data store: schema-per-module (own DB on extraction); events are the only
   cross-module contract — never touch another module's schema.
3. Every business change + outbox insert + audit row happens in ONE local transaction;
   audit is append-only; events at-least-once; consumers dedupe on `event_id`.
4. Gateway owns correlation (`X-Request-ID`); PEP in front of all data paths; PDP decides
   (deny-closed — down or timeout ⇒ deny).
5. Every store is tenant-scoped (`tenant_id` + `region`), pooled Postgres + RLS by default.
6. **Small-libs policy** — stdlib-first; small focused libraries only; no product-scale deps.

Full rules, dependency inventory, and checklists: **`docs/STRUCTURE.md`**.

## Status

M0.0–0.3 **done** (2026-10-06/07); D004 (gateway) **APPROVED**. Form-premise docs (D001/D002/D003,
plan/00–07) removed 2026-10-07 by user decision. D007 (architecture) is the next design gate.
Design-first workflow: no code before the design for the task is `APPROVED` — see `AGENTS.md`.