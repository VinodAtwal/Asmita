# Asmita — Architecture

> **This is a pointer layer.** It tells you where each part of the architecture is defined and
> authoritative. It **owns no rule** — where a table below paraphrases a rule, it cites the owner
> and the owner wins on any disagreement. Keep it to pointers: add detail to the owner document,
> not here.
>
> **Read next:** `docs/STRUCTURE.md` (where code lives) · `MILESTONES.md` (what is being built) ·
> `docs/index.md` (which document is authoritative for what) · `docs/decisions/` (ADRs) ·
> the architecture design `docs/designs/00-global/007-iam-platform-architecture.md` (D007).

## What Asmita is

Asmita is an enterprise IAM platform: **one Go binary** — a modular monolith with bounded
contexts behind a single HTTP edge. Tenancy is systemic (pooled `tenant_id` + `region` with
Postgres RLS), audit is append-only, and every mutation writes its event and audit row in **one
local transaction**.

- Full architecture: `docs/designs/00-global/007-iam-platform-architecture.md` §1
- System overview: [`docs/architecture/system-overview.md`](docs/architecture/system-overview.md)

## Component map

| Component | Role | Source |
| --- | --- | --- |
| **gateway** | HTTP edge: routing, correlation, health, tenant resolution | `modules/gateway/README.md`, D004 |
| **directory** | Identity directory: tenants, users, groups, attributes, credentials; namespace root of tenancy | `modules/directory/README.md` |
| **authn** | OIDC provider (OP / OAuth 2.1 AS): clients, sessions, tokens, keys, passkeys | `modules/authn/README.md` |
| **audit** | Append-only audit trail + transactional outbox | `modules/audit/README.md` |
| **authz** | Relational permission catalog behind an AuthZEN-shaped `Check` seam (M3) | `docs/designs/00-global/007-iam-platform-architecture.md` §1 |
| **provisioning** | SCIM / import / outbound provisioning (M4) | `docs/designs/00-global/007-iam-platform-architecture.md` §1 |
| **console** | Admin + operator UI and API (M5) | `docs/designs/UX-design/`, `MILESTONES.md` |
| **cmd/asmita** | The composition root — the only deployable; the only place that wires modules | `docs/STRUCTURE.md` §1 |

Detail: [`docs/architecture/component-model.md`](docs/architecture/component-model.md)

## Boundaries & dependency direction

Modules are independent: no module imports another module's code — integration is via `contract/`
interfaces (in-process) or versioned events. The allowed import edges and, per rule, the
**executable guard** that enforces them:

- [`docs/architecture/dependency-rules.md`](docs/architecture/dependency-rules.md)
- Authority for the rules themselves: `docs/STRUCTURE.md` §2 (hard rules 1–10)

## Storage, events & tenancy

| Concern | Model | Source |
| --- | --- | --- |
| Data ownership | One owner per schema; never read/write another module's schema; no cross-schema FK/JOIN | `docs/STRUCTURE.md` §2 rule 2 |
| Mutations | Business write + outbox insert in ONE local transaction | `docs/STRUCTURE.md` §2 rule 3 |
| Events | Subject `domain.vN.event`, envelope in `libs/evbus`; at-least-once; consumers dedupe on `event_id` | `docs/STRUCTURE.md` §2 rule 4 |
| Audit | Append-only, written in the mutation tx, never updated | `docs/STRUCTURE.md` §2 rule 7 |
| Tenancy | Every store carries `tenant_id` + `region`; pooled Postgres + RLS by default | `docs/STRUCTURE.md` §2 rule 8 |

## Config-first principle

Per-tenant capability, policy and compliance settings resolve through one model: **defaults ⊂
profile ⊂ tenant ⊂ client**, resolved fail-closed. The registry lives in `libs/tenantconfig`; the
persistence owner is `modules/directory`; the resolver owner is `cmd/asmita`.

- Design: `docs/designs/00-global/017-tenant-configuration-and-compliance.md`
- Cache & resolution: `docs/designs/00-global/018-tenant-config-cache-and-resolution.md`

## Data flows

The five cross-cutting flows — request → gateway → tenant resolution → module; mutation → one
transaction; outbox → relay → consumer; OIDC login → token → session; tenant-config resolution:

- [`docs/architecture/data-flow.md`](docs/architecture/data-flow.md)

## Security architecture

Trust boundaries, where PEP/PDP sit, secret & PII handling, and the agent trust boundary:

- [`docs/architecture/security-architecture.md`](docs/architecture/security-architecture.md)
- Threat catalog: [`security/threat-model.md`](security/threat-model.md)

## Read next

| Need | File |
| --- | --- |
| Where code lives and what rules it obeys | `docs/STRUCTURE.md` |
| Which document is authoritative for what | `docs/index.md` |
| What is being built, in what order, and its status | `MILESTONES.md` |
| One-page architecture decisions | `docs/decisions/NNN-<slug>.md` |
| Approved designs (before code) | `docs/designs/<part>/NNN-<slug>.md` |
| Module dossiers for agents | `modules/<name>/README.md` |
| Research background | `docs/research/` |
| Agent workflow & guard rails | `AGENTS.md` |

