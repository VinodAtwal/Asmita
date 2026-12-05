# `authz` — module dossier

- **Milestone tasks** (MILESTONES.md): `M3.1` (permission catalog + RBAC admin APIs) · **Status**: implemented (M3.1); `contract/Check` PDP seam, cache and decision audit are **not** here yet (M3.2–M3.5)
- **Owner/domain**: the tenant-scoped authorization catalog — roles, permissions, role↔permission grants, role↔user/group assignments, and the `policy_state` version every decision cache keys on.

> Design: `docs/designs/M3-authorization/036a-permission-catalog.md` (036a, APPROVED 2026-12-04)
> under the umbrella `036`; engine decision: ADR `docs/decisions/006-authzen-check-seam.md`.
> Research: `docs/research/2026-12-03-technical-authorization-rbac-catalog.md`.

## Responsibilities & non-goals

- **Does**: own schema `authz` (7 tables, RLS ENABLE+FORCE on every one); serve the 12-route
  `/admin/v1` RBAC admin API (roles CRUD, permission listing/grant/revoke, user/group assign +
  unassign) with idempotent mutations and metadata-only `authz.*` audit rows in the same tx;
  seed the 25 builtin permissions + the `tenant-admin` system role + `policy_state` v1
  (`SeedBuiltin`, idempotent, data-only — no audit row); bump `policy_state` monotonically on
  every catalog mutation inside the mutation tx.
- **Does not**: no `Check`/PDP evaluation, no cache, no decision audit (M3.2–M3.5, `036b`+); no
  `contract/` package at all in M3.1 (nothing outside may consume it yet — rule 1 keeps the
  module sealed); no events (`authz.v1.*` reserved, SD3 — no consumer exists); no OpenAPI
  (M5.2), no console UI (M5.1), no default-role-on-registration key (036a §8 Q3 deferred); no
  reads of another module's schema — principal labels resolve through
  `directory/contract.PrincipalReader` (consumer-defined seam, wired by `cmd/asmita`).

## Schema & data

| | |
| --- | --- |
| Schema name | `authz` (one owner: this module; see D001) |
| Tables | `permissions` (25 builtin + tenant rows; `name` unique per tenant, case-insensitive) · `roles` (`tenant-admin` is `is_system`: no rename/delete/grant/revoke — 036a Q-S1) · `role_permissions` (grants; PK `(tenant_id, role_id, permission_id)`) · `role_user_assignments` / `role_group_assignments` (PK includes `tenant_id`; `ON DELETE CASCADE` on the tenant-inclusive composite FK, ADR 002) · `policy_state` (`tenant_id` PK, monotonic `version` + `reason`) · `idempotency_keys` (000005 verbatim, schema `authz`). Every row carries `tenant_id` + `region`. |
| Indexes | `ix_role_user_assignments_user` / `ix_role_group_assignments_group` / `ix_role_permissions_permission` + per-tenant unique `ux_permissions_tenant_name` / `ux_roles_tenant_name` — the user/group indexes pre-built for the M3.2 `Check` join (036a §3.2) |
| Migrations | `migrations/000001_authz_catalog` (golang-migrate, per-schema via `make migrate schema=authz`): 7 `CREATE TABLE IF NOT EXISTS`, RLS ENABLE+FORCE per table, `GRANT USAGE ON SCHEMA` + per-role grants, `GRANT USAGE` for `tenant_app`/`system_batch`; down = child→parent `DROP ... IF EXISTS ... CASCADE`. Runner pins `search_path`; **production SQL qualifies `authz.*` explicitly** (repo convention, same as `directory.`/`audit.`). |
| Cross-module access | never — contract interfaces for sync needs (`PrincipalReader` is read **from** directory, nothing reads `authz.*` from outside) |

## Contracts

- **Exposes** (`contract/`): **nothing in M3.1** — the module's public surface is the root
  package: `AdminRoutes(AdminConfig, AdminDeps) []gateway/contract.Route`, `SeedBuiltin`,
  `AdminConfig{TenantID, Region}`, `AdminDeps{TenantPool, Audit, Log, Principals}`.
  `authz/contract` (the `Check` seam) arrives at M3.2 (`036b`).
- **Consumes** (other modules' `contract/`): `directory/contract.PrincipalReader` — batch
  `Users(ctx, tenant, ids)` for write validation (unknown principal ⇒ 404) and read display
  (absent ⇒ `missing:true`, `name:""`). Authz never imports `modules/directory` itself.

## Events (outbox = truth)

| Subject (`domain.vN.event`) | Direction | Payload gist |
| --- | --- | --- |
| — (none in M3.1; `authz.v1.*` reserved) | — | SD3: no consumer exists, so no emission |

## SPI seams used/implemented

n/a — M3.1 builds no registry (sealed `PrincipalReader`, precedent `UserResolver` /
`VerifyPasswordForSubject`); the `Check` registry (`contract.Register/Default`) is M3.2.

## Dependencies

`jackc/pgx/v5`, `google/uuid` (both already in `STRUCTURE.md` §5); `go-chi/chi/v5` test-only
(integration-test router, same version as gateway/authn). **No new external dependency** (small-libs).
In-repo: `libs/tenancy`, `libs/idempotency` (D-idem), `modules/audit` (recorder seam),
`modules/directory/contract`, `modules/gateway/contract`.

## Key invariants & gotchas

- **Tenant-scoped end to end**: RLS FORCE on every table, tenant-inclusive composite FKs, and
  `tenancy.Begin` GUCs on every tx — a fabricated/foreign `tenant_id` sees nothing (I2).
- **One tx per mutation**: business write + `policy_state` bump + `authz.*` audit row commit or
  roll back together; reads open their own tx via `tenancy.Begin` on the tenant pool, mutations
  take the caller's `pgx.Tx` (build decision B1, `036a` §11.1 — handler opens the tx, one tx
  still holds write+bump+audit+idempotency claim).
- **`policy_state.version` is monotonic** and bumps only on real change (no-op PATCH ⇒ 200, no
  bump, no audit); `reason` is the audit action itself (one set of 7 `authz.*` constants).
- **System-role matrix (Q-S1=b)**: `tenant-admin` — rename ✗ · delete ✗ · description ✓ ·
  permission grant/revoke ✗ · assignments ✓. Server-enforced, not just UI.
- **Name rules (Q10)**: `^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`, case-insensitive unique per tenant,
  display preserves case; `tenant-admin` reserved.
- **Audit is metadata-only**: payload keys `{resource_type, resource_id, …}` — never principal
  PII; `audit_log` has no `source` column (source is outbox-only).
- **Idempotency**: `libs/idempotency` over `authz.idempotency_keys`, surface
  `METHOD /path`, canonical-JSON hash; replay ⇒ byte-identical 2xx body, no `Location` header.
- **Deny-closed wiring**: routes mount only when `DIRECTORY_TENANT_ID` is set (same env as the
  directory admin API); `cmd/asmita` is the only place that constructs `wireAuthz`.
- Rename maps Postgres 23505 → 409; create-payload unknown permission → 422 with
  `field:"permissions"`; grant/revoke of an unknown permission on an existing role → 404/409
  per the `mapErr` table (`internal/httpapi/problems.go`).

## Where things live

| Piece | Path |
| --- | --- |
| Module wiring (routes, env gate, seam construction) | `cmd/asmita/authz.go` (`wireAuthz`) |
| Route table / admin surface | `internal/httpapi/{router,handler,roles,permissions,problems}.go` |
| Domain logic + SQL (mutations, reads, bump) | `internal/catalog/store.go` |
| Builtin permission specs + `SeedBuiltinTx` | `internal/catalog/seed.go`; root `seed.go` (`SeedBuiltin`) |
| Root API (`AdminRoutes`, `AdminConfig`, `AdminDeps`) | `admin.go` |
| Migration | `migrations/000001_authz_catalog.{up,down}.sql` |
| Tests | `catalog_test.go` (U1–U8 unit), `internal/httpapi/httpapi_test.go` (U3–U5, U8), `catalog_integration_test.go` (I2–I13, `-tags=integration`), `cmd/asmita/authz_integration_test.go` (I14–I15), `cmd/asmita/internal/migrate/authz_migration_integration_test.go` (I1 replay) |

## Verify

```sh
make check            # build + vet + lint + boundary + unit (all modules)
make test-integration # migrates audit/directory/authn/authz, then runs every -tags=integration suite
make migrate schema=authz dir=modules/authz/migrations direction=down  # then =up → replay proof (I1)
```
