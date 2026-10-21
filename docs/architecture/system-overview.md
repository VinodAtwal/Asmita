# System overview

> **Pointer.** This page describes *what Asmita is* at the top level. Detail is owned by the
> architecture design `docs/designs/00-global/007-iam-platform-architecture.md` (D007) — this page
> does not replace it.

## What Asmita is

An enterprise IAM platform built as **one Go binary**: a modular monolith of bounded contexts
behind a single HTTP edge. It is multi-tenant, audit-first (append-only), and event-driven
internally — no module reaches into another's data store.

Owner: `docs/designs/00-global/007-iam-platform-architecture.md` §1.

## Deployment shape

| | |
| --- | --- |
| Deployable | **one** artifact: `cmd/asmita` (the composition root) |
| Data store | PostgreSQL 16 (one schema per module) |
| Broker | none today — the outbox delivers to an in-process inbox table; NATS only when a consumer requires it |
| Dev environment | `deployments/compose/compose.yaml` (`make dev`) |

Owner: `docs/STRUCTURE.md` §1 (`cmd/asmita` is the only deployable).

## The four planes

| Plane | Module | One line | Detail |
| --- | --- | --- | --- |
| Edge | `gateway` | HTTP routing, correlation, health, tenant resolution | `modules/gateway/README.md` |
| Identity | `directory` | Tenants, users, groups, attributes, credentials | `modules/directory/README.md` |
| Authentication | `authn` | OIDC provider: clients, sessions, tokens, keys, passkeys | `modules/authn/README.md` |
| Audit | `audit` | Append-only audit trail + transactional outbox | `modules/audit/README.md` |

Authorization (`authz`, M3), provisioning (M4) and the console (M5) are the remaining bounded
contexts — see `docs/designs/00-global/007-iam-platform-architecture.md` §1 and `MILESTONES.md`.

## Tenancy model

Every store carries `tenant_id` + `region`. Isolation is **pooled Postgres + row-level security**
(`SET LOCAL` per transaction, `FORCE RLS`, `NOBYPASSRLS` role), with schema-per-tenant only as a
documented escalation.

Owner: `docs/STRUCTURE.md` §2 rule 8 · `docs/decisions/001-schema-per-tenant-escalation.md`.

## Read next

- Component detail → [`component-model.md`](component-model.md)
- Allowed import edges + guards → [`dependency-rules.md`](dependency-rules.md)
- Cross-cutting flows → [`data-flow.md`](data-flow.md)
- Trust boundaries → [`security-architecture.md`](security-architecture.md)
