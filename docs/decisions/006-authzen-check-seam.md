# 006 — AuthZEN-shaped `Check` seam with a relational Postgres PDP

- **Status**: `ACCEPTED` 2026-12-04 (approved by the user with design `036` after 2 grill rounds — the named design gate for Part 4)
- **Date**: 2026-12-03
- **Owners**: Part 4 design gate (`MILESTONES.md`: "authorization doc (AuthZEN seam ADR)")
- **Supersedes/extends**: D007 §5 row "AuthZEN-shaped Check → narrow seam + relational catalog" and
  §8 Q4/Q5 (deny-always; TTL cache behind SPI) — this ADR records the *engine* decision with the
  evidence that was missing when D007 was approved (2026-10-07).
- **Related**: `docs/research/2026-12-03-technical-authorization-rbac-catalog.md` (the evidence),
  `docs/research/2026-10-07-technical-iam-rearchitecture/authorization-policy-architecture.md`
  (the original model research), designs `036`/`036a`.

## Context

D007 chose an AuthZEN-shaped `Check` seam with a relational catalog in our own Postgres, and
*deferred* SpiceDB / OpenFGA / OPA without a standing ADR. Three things were open when that was
decided: the AuthZEN specification was still a draft; Zitadel's relational-FGA ADR (032) was
`Proposed`; and no evidence existed for *why* an embedded/sidecar engine is the wrong default here.
The 2026-12-03 research pass closes all three.

## Decision

1. **Seam** — a narrow in-process `Check(ctx, principal, action, resource) → Decision` interface in
   `modules/authz/contract` (interface + registry + default, STRUCTURE rule 5), shaped to AuthZEN
   §5/§6's evaluation model: `principal` → `subject {type, id}`; `action` **is** the catalog's
   permission name (`action.name`, an opaque string per §5.3); `resource` → `{type, id}` where
   `type` comes from the catalog's own `resource` column; `Decision{Allow, Reason, PolicyVersion}`
   is a superset of the wire `Decision{decision, context}` (the reason and version stay local), so
   a future remote-PDP adapter is mechanical.
2. **Default PDP** — relational queries over the `authz` schema in our own Postgres, evaluated
   inside the request path. **Deny-always** (D007 Q4): any error, timeout, or missing context ⇒
   `Allow=false`; there is no fail-open path anywhere.
3. **Cache** — a TTL decision cache behind its own SPI seam (interface + registry + default),
   keyed `(tenant_id, principal, action, resource, policy_version)` (D007 Q5). The cache policy
   itself is swappable (event-invalidated, embedded engine, sidecar PDP) without a core change.
4. **Deferred engines** — SpiceDB, OpenFGA and OPA remain **deferred**: no dependency, no sidecar,
   no embed. Revisit only on a concrete consumer that needs sharing graphs, runtime conditions, or
   list-permissible queries at scale — then embed SpiceDB's `pkg/embedded` or run a sidecar behind
   the *same* seam (the arguments do not change).
5. **Wire compatibility** — permission names are stable dotted strings that double as AuthZEN
   `action.name`; nothing about the catalog format is engine-specific.

## Evidence (all accessed 2026-12-03; full sourcing in the research report)

- **AuthZEN is real and Final**: OIDF *Authorization API 1.0*, `Status: Final`, published
  2026-01-11; single evaluation (`/access/v1/evaluation`), batch (`/access/v1/evaluations`),
  search/discovery endpoints, `v1` in endpoint identifiers. Keycloak 26.7.0 ships the Evaluation
  API as an experimental, feature-flagged PDP — the standard is being implemented, not debated.
- **Zitadel nextgen ADR 032 is now `Accepted` (2026-10-24) and implemented** (parser/compiler,
  relational storage, check oracle shipped): "one permission engine, one storage model" with a
  relational FGA core. It **rejects sidecars** — "external sidecars … need their own tuple store
  and must learn about resource existence and attributes through synchronization, which creates
  operational overhead and stale-decision risk" — and caps caching at request scope plus
  immutable-by-version compiled metadata ("Cross-request decision caching requires an explicit
  invalidation design and is out of scope for MVP"). The strongest current evidence for both the
  relational choice and the cache posture.
- **Ory's RBAC guide** shows RBAC as *data* on a fixed schema ("roles and role assignments can be
  created, updated, and deleted without changing the … schema"), scoping every check to the tenant
  object — the multi-tenant shape without an engine dependency.
- **Keto's Check API** (`Check` + `BatchCheck` over a flat tuple request) matches AuthZEN's
  single+batch split: even the ReBAC incumbent's decision API is structurally identical to what
  our seam exposes, so a future engine swap keeps the arguments.
- **OWASP tension (recorded, not re-litigated)**: the current Authorization Cheat Sheet prefers
  ABAC/ReBAC and calls RBAC "poorly suited" for multi-tenancy. Our answer: deny-closed per-tenant
  scoping (rule 4) plus a seam that stays attribute-capable — RBAC-first is the *shipped default*,
  not a ceiling. Every incumbent admin console (Keycloak, Zitadel, Okta, Entra) ships RBAC.

## Consequences

- **+** One engine, one store, zero new runtime dependencies (small-libs policy); revocation cannot
  race a synchronizer because catalog writes and `policy_version` bumps share one transaction.
- **+** The standard wire shape is the *interoperability surface*: a remote PDP or an embedded
  engine plugs in behind `Check` without touching callers.
- **−** No built-in relationship traversal or list-permissible queries; sharing graphs need the
  deferred engines (revisit trigger above).
- **−** Decision logging is ours to build (M3.5): no engine provides an entitlement-history API.

## Revisit trigger

A concrete consumer needs (a) sharing/delegation graphs, (b) runtime attribute conditions in
policy, or (c) list-everything-a-principal-may-touch at scale. Until then the seam, the catalog,
and the deny-always posture stand as decided.
