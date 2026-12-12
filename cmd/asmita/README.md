# cmd/asmita — the composition root

> Per docs/templates/module-readme.md. `cmd/asmita` is the **only deployable** and the **only
> place that imports modules together** (`STRUCTURE.md` rule 1/§6). It holds no domain logic —
> only wiring, lifecycle, and the CLI subcommands.

## Role (one line)

Wires every module and lib into one process: pools, registries, relays, routes, and the
per-request tenant-config resolution owner.

## Responsibilities

- Parse env (`envOr`/`envInt`/`envDuration`), open pools (`DATABASE_URL`,
  `TENANT_DATABASE_URL` → `tenant_login`, `SYSTEM_DATABASE_URL` → `system_login`,
  `LOOKUP_DATABASE_URL` → `tenant_lookup`), build the gateway router, serve HTTP, and shut down
  cleanly.
- Wire modules: `wireAudit` (audit store + inbox publisher + relay), `wireDirectoryRelay`
  (directory outbox relay), `wireDirectory` (admin CRUD; deny-closed without
  `DIRECTORY_TENANT_ID`), `wireAuthn` (OIDC OP; deny-closed without `AUTHN_ISSUER_BASE`),
  `wireAuthz` + `wireAuthzChecker` (admin surface + `Check` seam/registry, deny-closed
  without `DIRECTORY_TENANT_ID`), and the **gateway PEP build block** (036c §3.10): after
  the checker registry, build `gateway.PEPConfig{Resolver: authn.NewPrincipalResolver(...),
  Checker: authz.Default(), Tenant: env-pair, Timeout: envDuration("AUTHZ_PEP_TIMEOUT",
  200ms), Log}` and pass it as the fixed `pepCfg` param of `gateway.NewRouter` — there is no
  bypass knob (deny-closed is structural).
- **Own the D4-A tenant-config resolution policy** (`internal/confres` + `confres.go`,
  018 §5): build `libs/cache` (`memory` default, `redis` when selected), build the resolver over
  `directory.ConfigReader` + the shared `tenantconfig.Registry` + `profiles.Lookup`, inject
  `res.Resolve` into authn and `res.Invalidate` as the directory write path's post-commit hook.
- CLI subcommands: `migrate`, `provision-logins`, `admin-prove`, `authz-grant`
  (privileged first-admin grant — `authz_grant.go`, 036c §3.9), `seed-oidc-conformance`,
  `rotate-signing-key` (`main.go`, `authn.go`, `provision_logins.go`).

## Non-goals

- No domain logic (it lives in `modules/*/internal/`); no SQL; no cache/resolution *algorithm*
  beyond the confres policy owner; no module-specific business rules.

## Schema / DB

None owned. It opens pools only (owner/superuser for migrate, `tenant_login`, `system_login`,
`tenant_lookup` for request/instance jobs).

## Contracts

- **Exposes**: nothing importable (a `main` package).
- **Consumes**: every module's `contract/` + public wiring surface; all libs (`cache`,
  `tenantconfig`, `tenancy`, `ids`, `spi`, `evbus`) and `plugins/cache-redis`.

## Events

None directly — it starts relays; events are written by modules.

## Dependencies

- `golang.org/x/sync` (singleflight — used by `internal/confres`), promoted to a direct dep in
  018. `libs/*`, `modules/*`, `plugins/*` via `go.work`. Inventory: `STRUCTURE.md` §5.

## Invariants

1. Deny-closed at boot: an invalid authn/config/provider selection exits rather than serving a
   partially wired process.
2. The resolver lives here (not in a module) because it is composition policy (D4-A; 018 §4).
3. The post-commit hook (`res.Invalidate`) is nil-guarded end to end: `directory` never hard-depends
   on the cache module, and nil is a no-op.
4. Cache lifecycle is owned here: `wireConfRes` returns the `cache.Cache`, and `run` defers its
   `Close`.

## Where things live

| Piece | Path |
| --- | --- |
| Boot + pool + route wiring + CLI | `main.go` |
| authn wiring + key CLI | `authn.go` |
| authz wiring (admin routes + `Check` seam) + PEP build block (036c) | `authz.go` |
| privileged first-admin grant CLI (036c §3.9) | `authz_grant.go` |
| cache + resolver wiring (D4-A) | `confres.go`, `internal/confres/` |
| migrations runner | `internal/migrate/` |
| OTel setup stub | `internal/otelx/` |
| login-role provisioning CLI | `provision_logins.go` |
| Integration tests (real composition) | `*_integration_test.go` |

## Milestones touched

M0.7 (dev loop), M1.5/M1.6 (admin CRUD, logins), M1.7 (relay), M2.1 (OIDC OP), G1 (018 —
tenant-config cache + resolver owner), M3.1/M3.2 (authz wiring + `Check` seam),
M3.3 (gateway PEP + `authz-grant` CLI; env `AUTHZ_PEP_TIMEOUT`, default `200ms` —
read in the PEP build block, `main.go`).
