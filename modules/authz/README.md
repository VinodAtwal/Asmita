# `authz` — module dossier

- **Milestone tasks** (MILESTONES.md): `M3.1` (permission catalog + RBAC admin APIs) · `M3.2` (`036b`: AuthZEN `Check` seam + default PG PDP, membership seam, decision cache) · **Status**: implemented (M3.1 + M3.2); decision **audit** shipped with M3.5 (`036e` — written by the gateway PEP, not this module; the PEP is M3.3)
- **Owner/domain**: the tenant-scoped authorization catalog — roles, permissions, role↔permission grants, role↔user/group assignments, and the `policy_state` version every decision cache keys on — plus the **Check seam** (`contract.Checker`) and its default relational PDP.

> Design: `docs/designs/M3-authorization/036a-permission-catalog.md` (036a, APPROVED 2026-12-04)
> and `docs/designs/M3-authorization/036b-check-seam-pdp.md` (036b, APPROVED 2026-12-08) under
> the umbrella `036`; engine decision: ADR `docs/decisions/006-authzen-check-seam.md`.
> Research: `docs/research/2026-12-03-technical-authorization-rbac-catalog.md` +
> `docs/research/2026-12-07-technical-pdp-check-seam.md`.

## Responsibilities & non-goals

- **Does**: own schema `authz` (7 tables, RLS ENABLE+FORCE on every one); serve the 12-route
  `/admin/v1` RBAC admin API (roles CRUD, permission listing/grant/revoke, user/group assign +
  unassign) with idempotent mutations and metadata-only `authz.*` audit rows in the same tx;
  seed the 25 builtin permissions + the `tenant-admin` system role + `policy_state` v1
  (`SeedBuiltin`, idempotent, data-only — no audit row); bump `policy_state` monotonically on
  every catalog mutation inside the mutation tx. **M3.2 (`036b`)**: expose the AuthZEN-shaped
  `contract.Checker` seam (named registry + `DefaultChecker = "postgres"`) and ship the default
  PDP (`internal/pdp`) — tenant from ctx (`libs/tenancy`), one `AUTHZ_CHECK_TIMEOUT` deadline
  per check, a version-keyed decision cache (allow **and** deny) behind an in-module
  singleflight, the `Granted` eval read in `catalog.Store`, and deny-on-timeout /
  deny-on-every-internal-failure.
- **Does not**: no decision **audit** rows (they belong to the PEP that calls `Check` —
  `036e` M3.5, `authz.decision.{allow,deny}`); no
  events (`authz.v1.*` reserved, SD3 — no consumer exists); no OpenAPI (M5.2), no console UI
  (M5.1), no default-role-on-registration key (036a §8 Q3 deferred); no reads of another
  module's schema — principal labels resolve through `directory/contract.PrincipalReader` and
  check-time membership through `directory/contract.MembershipReader` (consumer-defined seams,
  wired by `cmd/asmita`).

## Schema & data

| | |
| --- | --- |
| Schema name | `authz` (one owner: this module; see D001) |
| Tables | `permissions` (25 builtin + tenant rows; `name` unique per tenant, case-insensitive) · `roles` (`tenant-admin` is `is_system`: no rename/delete/grant/revoke — 036a Q-S1) · `role_permissions` (grants; PK `(tenant_id, role_id, permission_id)`) · `role_user_assignments` / `role_group_assignments` (PK includes `tenant_id`; `ON DELETE CASCADE` on the tenant-inclusive composite FK, ADR 002) · `policy_state` (`tenant_id` PK, monotonic `version` + `reason`) · `idempotency_keys` (000005 verbatim, schema `authz`). Every row carries `tenant_id` + `region`. |
| Indexes | `ix_role_user_assignments_user` / `ix_role_group_assignments_group` / `ix_role_permissions_permission` + per-tenant unique `ux_permissions_tenant_name` / `ux_roles_tenant_name` — the user/group indexes pre-built for the M3.2 `Check` join (036a §3.2) |
| Migrations | `migrations/000001_authz_catalog` (golang-migrate, per-schema via `make migrate schema=authz`): 7 `CREATE TABLE IF NOT EXISTS`, RLS ENABLE+FORCE per table, `GRANT USAGE ON SCHEMA` + per-role grants, `GRANT USAGE` for `tenant_app`/`system_batch`; down = child→parent `DROP ... IF EXISTS ... CASCADE`. Runner pins `search_path`; **production SQL qualifies `authz.*` explicitly** (repo convention, same as `directory.`/`audit.`). |
| Cross-module access | never — contract interfaces for sync needs (`PrincipalReader` is read **from** directory, nothing reads `authz.*` from outside) |

## Contracts

- **Exposes** (`contract/`): the M3.1 root surface stays (`AdminRoutes(AdminConfig, AdminDeps)
  []gateway/contract.Route`, `SeedBuiltin`, `AdminConfig{TenantID, Region}`,
  `AdminDeps{TenantPool, Audit, Log, Principals}`). **M3.2 (`036b`)** adds
  `contract/{check,registry}.go`: `Principal{Type,ID}` · `Resource{Type,ID}` ·
  `Decision{Allow, Reason, PolicyVersion}` · `Checker` (one method; **deny is a nil-error
  `Decision`**, non-nil error is caller misuse only) · `Factory`/`Register`/`SetDefault`/
  `Default`/`DefaultChecker = "postgres"` (factory results memoised per name — one shared
  checker + cache; a lookup failure is not memoised). Root gains `CheckerConfig{Timeout,
  CacheTTL}` / `CheckerDeps{TenantPool, Audit, Log, Members, Cache}` and `NewPGChecker`
  (cmd never reaches `internal/`).
  **M3.3 (`036c`)** adds two exports to the root surface: `EnsureUserAssignment(ctx,
  AdminConfig, AdminDeps, role, subject) error` — one tx (role + user + assignment +
  `policy_version` bump + `authz.assignment.added` audit), the shared store path behind both
  `POST /admin/v1/roles/{role}/users` and the privileged `asmita authz-grant` CLI
  (`cmd/asmita/authz_grant.go`, §3.9: idempotent bootstrap so a self-registered first admin
  can be granted `tenant-admin` without a second operator session); and
  `BuiltinPermissions = catalog.BuiltinPermissions` — the re-exported 25-permission
  vocabulary (route-classification source of truth + PEP coverage test membership).
- **Consumes** (other modules' `contract/`): `directory/contract.PrincipalReader` — batch
  `Users(ctx, tenant, ids)` for write validation (unknown principal ⇒ 404) and read display
  (absent ⇒ `missing:true`, `name:""`). **M3.2** adds `directory/contract.MembershipReader`
  — `State(ctx, tenantID, userID) → {Active, GroupIDs}` (one round trip; unknown/disabled ⇒
  `{Active:false}` ⇒ deny; tombstoned groups excluded, `036b` §3.4 F2=a). Authz never
  imports `modules/directory` itself; the PDP also reads `libs/cache` (decision cache) and
  `libs/tenancy` (tenant-from-ctx).

## Events (outbox = truth)

| Subject (`domain.vN.event`) | Direction | Payload gist |
| --- | --- | --- |
| — (none in M3.1; `authz.v1.*` reserved) | — | SD3: no consumer exists, so no emission |

## SPI seams used/implemented

- **Implements**: the `Checker` registry — `contract.Register(name, Factory)` /
  `SetDefault` / `Default()` (memoised; `DefaultChecker = "postgres"` is the shipped
  default; duplicate `Register` ⇒ error). `cmd/asmita` wires the one implementation
  (`wireAuthzChecker` → `NewPGChecker`) and registers it; `cmd` is the only caller of
  `Default()` today (the M3.3 PEP is the next consumer).
- **Consumes**: `directory/contract.MembershipReader` (sealed — directory is the sole
  implementer, rule 2) and the existing `libs/cache` seam (provider chosen by
  `AUTHZ_CHECK_CACHE_PROVIDER`, default `memory`).
- M3.1's sealed `PrincipalReader` precedent unchanged; the M3.1 line "no registry" is
  superseded by the above.

## Dependencies

`jackc/pgx/v5`, `google/uuid` (both already in `STRUCTURE.md` §5); `go-chi/chi/v5` test-only
(integration-test router, same version as gateway/authn). **No new external dependency** (small-libs).
In-repo: `libs/tenancy`, `libs/idempotency` (D-idem), `libs/cache` (M3.2 decision cache),
`modules/audit` (recorder seam), `modules/directory/contract`, `modules/gateway/contract`.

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
  PII; `audit_log` has no `source` column (source is outbox-only). The `actor` column is the
  caller's subject from `gateway/contract.PrincipalFrom(ctx)` (the PEP seeds it after
  principal resolution), falling back to `"admin"` only when no principal is on the context
  (CLI/seed paths) — `036e` §3.6.
- **Idempotency**: `libs/idempotency` over `authz.idempotency_keys`, surface
  `METHOD /path`, canonical-JSON hash; replay ⇒ byte-identical 2xx body, no `Location` header.
- **Deny-closed wiring**: routes mount only when `DIRECTORY_TENANT_ID` is set (same env as the
  directory admin API); `cmd/asmita` is the only place that constructs `wireAuthz`.
- Rename maps Postgres 23505 → 409; create-payload unknown permission → 422 with
  `field:"permissions"`; grant/revoke of an unknown permission on an existing role → 404/409
  per the `mapErr` table (`internal/httpapi/problems.go`).

**Check seam (M3.2, `036b`)**:

- **Deny is a `Decision`, not an error** — `Check` returns a non-nil error only for caller
  misuse (empty principal id / action ⇒ `invalid_args`); the PEP treats even that as deny.
  Reason vocabulary (local only, never on the wire, feeds M3.5's audit mapping):
  `granted` · `no_matching_grant` · `unknown_action` · `unknown_principal` ·
  `unsupported_principal` (only `user` principals, B6) · `tenant_missing` (bare ctx — rule 4:
  tenant only from the verified carrier, `libs/tenancy`) · `invalid_args` ·
  `pdp_timeout` · `pdp_unavailable`.
- **Deny-closed everywhere**: per-check deadline (`AUTHZ_CHECK_TIMEOUT`) denies
  `pdp_timeout` at *every* step (version read, membership, eval, flight wait, pre-cancelled
  ctx); every collaborator failure denies `pdp_unavailable`. **Errors and timeouts are never
  cached**; decision denies are (version-locked, Q5).
- **Cache**: key = JSON array `[authz.dec, version, tenant, ptype, pid, action, rtype, rid]`
  — a `policy_state` bump makes old keys unreachable immediately (authz-side revocation is
  instant; directory-side flips wait ≤ `AUTHZ_CHECK_CACHE_TTL`, Q4). Memory provider is
  bounded by `AUTHZ_CHECK_CACHE_MAX` (expired-first eviction, Q6=a). An in-module
  singleflight dedupes concurrent identical misses (post-bump stampede).
- **Seam composition**: `Members.State` failing ⇒ deny without touching the eval;
  `!Active` ⇒ deny `unknown_principal` (cached **with the key's version** — critic F1);
  tombstoned groups never reach the PDP (`036b` §3.4 F2=a).

## Environment

Env-only (rule 7); read by `cmd/asmita/wireAuthzChecker`, which owns the wiring.

| Var | Required | Default | Notes |
| --- | --- | --- | --- |
| `AUTHZ_CHECK_TIMEOUT` | no | `100ms` | per-check deadline (Q2); `<= 0` clamped back to default (B12) |
| `AUTHZ_CHECK_CACHE_TTL` | no | `30s` | decision TTL (Q4); `<= 0` clamped — `0` would never expire in the memory provider |
| `AUTHZ_CHECK_CACHE_PROVIDER` | no | `memory` | `libs/cache` provider for decisions (B9); `redis` self-registers (`ErrDuplicate` tolerated) |
| `AUTHZ_CHECK_CACHE_URL` | no | `""` | provider dial URL, redis only; ignored by memory |
| `AUTHZ_CHECK_CACHE_MAX` | no | `10000` | `MaxEntries` bound on the memory provider (Q6=a); `<= 0` clamped back to default (critic F5) |

## Where things live

| Piece | Path |
| --- | --- |
| Module wiring (routes, env gate, seam construction) | `cmd/asmita/authz.go` (`wireAuthz`; **`wireAuthzChecker`** = M3.2 checker + cache + registry) |
| Route table / admin surface | `internal/httpapi/{router,handler,roles,permissions,problems}.go` |
| Domain logic + SQL (mutations, reads, bump) + the `Granted` eval read | `internal/catalog/store.go` |
| Builtin permission specs + `SeedBuiltinTx` | `internal/catalog/seed.go`; root `seed.go` (`SeedBuiltin`) |
| Root API (`AdminRoutes`, `AdminConfig`, `AdminDeps`, **`NewPGChecker`/`CheckerConfig`/`CheckerDeps`**) | `admin.go`, **`checker.go`** |
| Check contract + registry (`Principal`/`Resource`/`Decision`/`Checker`, `Register`/`Default`) | `contract/{check,registry}.go` |
| PDP orchestration, cache key, singleflight | `internal/pdp/{pdp,key,flight}.go` |
| Migration | `migrations/000001_authz_catalog.{up,down}.sql` |
| Tests | `catalog_test.go` (U1–U8 unit), `internal/httpapi/httpapi_test.go` (U3–U5, U8), `catalog_integration_test.go` (I2–I13, `-tags=integration`), `contract/registry_test.go` (U21), `internal/pdp/pdp_test.go` (U1–U20) + `pdp_integration_test.go` (I1–I9), `cmd/asmita/authz_integration_test.go` (I14–I15 + **I10/I12**), `cmd/asmita/internal/migrate/authz_migration_integration_test.go` (I1 replay) |

## Verify

```sh
make check            # build + vet + lint + boundary + unit (all modules)
make test-integration # migrates audit/directory/authn/authz, then runs every -tags=integration suite
make migrate schema=authz dir=modules/authz/migrations direction=down  # then =up → replay proof (I1)
```
