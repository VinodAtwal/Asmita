# Pramanik — Form Building Platform for IAM

Enterprise form-building platform for IAM (identity & access management): admins author forms
declaratively (JSON), end users complete them, and the outcome produces identity attributes,
approvals, and consent — driven by policy and audit. Built as a distributed Go system with a
shared event backbone. Multi-tenant from day one, extensible via SPI without forking core.

## Repository layout

| Path | Contents |
| --- | --- |
| `MILESTONES.md` | Task milestones (M0–M8) with tasks, exit criteria, and status tracking |
| `docs/plan/` | The plan split into reviewable docs 00–07 (goals, roadmap, architecture, flows, engine, cross-cutting, decisions) |
| `docs/01-market-research-iam-form-builder.md` | Market research of Kratos / Keycloak / Casdoor / ZITADEL / Form.io / JSON Forms |
| `docs/02-distributed-build-plan.md` | Distributed build plan & operations (services, DB, events, SCIM, observability, phases) |
| `docs/03-design-review.md` | Design review of the distributed system (basis for joint review) |
| `services/` | Go services: `gateway`, `form-definition`, `submission`, `policy`, `audit`, `scim`, `notif`, `tenant` (built per milestone) |
| `libs/` | Shared Go modules: `engine`, `evbus`, `plugin`, etc. (built per milestone) |
| `deployments/` | Docker Compose dev env: Postgres 16 + NATS JetStream (built in M0) |

## Build order

Milestone 0 (foundation) → 8 (hardening), each independently reviewable, demo-able, and gated by
exit criteria. See `MILESTONES.md` for the full task breakdown.

## Key architectural rules

1. Every business change + outbox insert happens in ONE local transaction.
2. Events are at-least-once; consumers dedupe on `event_id`.
3. Each service owns exactly one database; services never touch another service's DB.
4. Gateway owns correlation (`X-Request-ID`); PEP sits in front of all data services; PDP (policy) is the only decision-maker.
5. Published form definitions are immutable; submissions pin versions.

> Status: docs are DRAFT, awaiting joint review; open decisions live in `docs/plan/07-open-decisions.md`.