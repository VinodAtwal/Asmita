# Pramanik — Form Building Platform for IAM

Enterprise form-building platform for IAM (identity & access management): admins author forms
declaratively (JSON), end users complete them, and the outcome produces identity attributes,
approvals, and consent — driven by policy and audit. **Modular monolith** in Go: one binary
(`cmd/pramanik`), eight bounded-context modules, shared event backbone. Multi-tenant from day
one, extensible via SPI without forking core.

## Repository layout

| Path | Contents |
| --- | --- |
| `MILESTONES.md` | Tasks M0–M8 as 9 development parts with proof gates, dependencies, status |
| `AGENTS.md` | Agent workflow: read-first order, task loop, rules digest, commands |
| `docs/STRUCTURE.md` | Source of truth: layout, hard rules, dependency inventory, checklists |
| `docs/designs/` | Design proposals per part (`00-global/`, `M0…M8/`), approved before code |
| `docs/decisions/` | One-page ADRs · `docs/openapi/` edge contracts · `docs/templates/` doc templates |
| `docs/research/` | Dated research reports (deep-research skill output) |
| `cmd/pramanik/` | Composition root — the only deployable (wires all modules) |
| `modules/` | Bounded contexts: `gateway`, `audit`, `definitions`, `submissions`, `policy`, `tenancy`, `scim`, `webhooks` (one `go.mod` + schema each) |
| `libs/` | Shared modules: `evbus`, `spi`, `engine`, `iam` (pure logic, no side effects) |
| `plugins/` | SPI override demos (own `go.mod`; blank-imported by `cmd/`) |
| `deployments/compose/` | Dev env: Postgres 16 + NATS JetStream |
| `research/` | **Read-only** source material: market research, distributed build plan, plan docs 00–07 |
| `.opencode/` | Multi-agent setup: agents (`design-critic`, `scaffolder`), skills, precedence rules |

## Build order

Milestone 0 (foundation) → 8 (hardening) as 9 development parts, each ending in a
demo-able proof gate. See `MILESTONES.md` for tasks, dependencies, and exit criteria.

## Key architectural rules

1. One `go.mod` per module/lib, glued by `go.work`; only `cmd/pramanik` wires modules.
2. One owner per data store: schema-per-module (own DB on extraction); events are the only
   cross-module contract — never touch another module's schema.
3. Every business change + outbox insert happens in ONE local transaction
   (`Nats-Msg-Id` = `event_id`); events at-least-once; consumers dedupe on `event_id`.
4. Gateway owns correlation (`X-Request-ID`); PEP in front of all data paths; PDP decides
   (deny-closed).
5. Published form definitions are immutable; submissions pin versions; every row
   `tenant_id` + `region`.

Full rules, dependency inventory, and checklists: **`docs/STRUCTURE.md`**.

## Status

D001 (modular design) **APPROVED**; D002 (structure blueprint) DRAFT awaiting review;
no code scaffolded yet (M0.1 next). Design-first workflow: no code before the design for the
task is `APPROVED` — see `AGENTS.md`.
