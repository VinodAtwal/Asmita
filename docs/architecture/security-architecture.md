# Security architecture

> **New content (aggregate).** This page describes the trust boundaries and *where* controls live.
> It introduces **no new control claim**: each row names the document that owns the control, and
> where a control does not exist yet it says so. Threat *catalog* is separate —
> [`security/threat-model.md`](../../security/threat-model.md).

## Trust boundaries

| # | Boundary | Separates | Controls | Enforced by |
| --- | --- | --- | --- | --- |
| 1 | **Edge** | untrusted network ⇄ the process | correlation validation (`X-Request-ID` ≤128 printable ASCII), TLS at the ingress, health surface that must be gated in production | `modules/gateway/README.md`; `docs/designs/M0-foundation/004-gateway-module.md` (D004 §Q4) |
| 2 | **Tenant boundary** | tenant A's data ⇄ tenant B's data | pooled Postgres + RLS (`SET LOCAL` per tx, `FORCE RLS`, `NOBYPASSRLS`), `tenant_id`-leading composite FKs/indexes, no cross-module JOINs | `docs/STRUCTURE.md` §2 rules 2, 8; `docs/decisions/001-schema-per-tenant-escalation.md`; `docs/decisions/002-tenant-inclusive-foreign-keys.md`; `modules/directory/isolation_integration_test.go` |
| 3 | **Store** | application role ⇄ database | non-superuser login roles (`tenant_app`, `system_batch`, `tenant_lookup`), least privilege per role, migration-carried grants | `docs/STRUCTURE.md` §2 rule 8; `MILESTONES.md` (M1.6); `make test-integration` |
| 4 | **SPI seam** | core ⇄ third-party engine/provider | enforced import firewall (OIDC/JOSE/WebAuthn confined to allow-listed packages); provider seams behind registries | `scripts/check-boundaries.sh` (firewall section); `modules/authn/firewall_test.go`; `docs/STRUCTURE.md` §4 |
| 5 | **Agent** | repository content ⇄ agent behaviour | `AGENTS.md` is the only instruction authority; agent permissions enforced in `.opencode/agents/*.md` frontmatter (`edit: deny` on critics, scoped bash allow-lists); repo content is treated as untrusted input | `AGENTS.md`; `.opencode/agents/*.md`; [`security/threat-model.md`](../../security/threat-model.md) |
| 6 | **Secret & PII** | configuration ⇄ code / logs / events | env-only config and secrets (never in repo); authn events carry `event_id` + subject, never token payload; no tenant/PII data in any artifact | `docs/STRUCTURE.md` §2 rule 7; `docs/designs/00-global/007-iam-platform-architecture.md` §6 vectors 3, 8 |

## Where PEP / PDP sit

- **PEP** (policy enforcement point) sits at the **gateway**, in front of every data path; it is
  deny-closed — a PDP that is down or times out means **deny**. Owner: `docs/STRUCTURE.md` §2
  rule 9; `MILESTONES.md` M3.3.
- **PDP** (policy decision point) is the PG-backed permission catalog behind the narrow
  `Check(ctx, principal, action, resource)` seam, with a cache that denies on timeout. Owner:
  `docs/designs/00-global/007-iam-platform-architecture.md`; `MILESTONES.md` M3.2.
- **Status: not built yet.** Today the PEP slot exists but is not wired for all data paths (M3).
  Recorded here so no reader assumes a control that has not shipped.

## Where the decisions are

| Decision | ADR |
| --- | --- |
| Schema-per-tenant is an escalation path, not the default | `docs/decisions/001-schema-per-tenant-escalation.md` |
| Tenant-inclusive composite foreign keys | `docs/decisions/002-tenant-inclusive-foreign-keys.md` |
| Server-rendered UI stack (CSP posture) | `docs/decisions/003-server-rendered-ui-stack.md` |
| WebAuthn RP-ID on subdomain | `docs/decisions/004-webauthn-rp-id-subdomain.md` |

## Read next

- **[`security/threat-model.md`](../../security/threat-model.md)** — the threat catalog (asset, vector, mitigation, owner, residual risk)
- [`data-flow.md`](data-flow.md) — the flows these boundaries sit across
- `docs/designs/00-global/007-iam-platform-architecture.md` §6 — the owner of the product attack-vector table
