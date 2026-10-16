# libs/cache — generic key/value cache seam

> Per docs/templates/module-readme.md. Small cross-cutting lib: no `migrations/`, no events.
> Rule: consumers depend on the `Cache` interface here, never on a concrete provider; the
> default (in-memory) ships here, other providers live in `plugins/<name>`; `cmd/asmita`
> registers + opens the provider it needs.

## Role (one line)

A byte-oriented cache seam (narrow interface + named registry + default in-memory provider) so
a caller can cache opaque values without depending on Redis, memcached, or any concrete backend.

## Responsibilities

- `Cache`: `Get(ctx,key) ([]byte, bool, error)`, `Set(ctx,key,val,ttl) error`,
  `Delete(ctx,key) error`, `Close() error`. Values are opaque bytes — **callers own their
  serialisation** (the tenant-config resolver stores the raw `contract.TenantConfig` JSON, never
  a resolved `Effective`; 018 §5.1).
- `Provider` (`func(ctx, Config) (Cache, error)`) + `Register(name, Provider)` +
  `Open(ctx, name, Config)`: thread-safe registry; an unknown name is deny-closed
  (`ErrUnknown`); a duplicate register fails loudly (`ErrDuplicate`).
- Built-in `memory` provider (`DefaultName = "memory"`): mutex-guarded map with lazy expiry,
  no background janitor (a per-process cache; TTL is read-side). `Open` with an empty name
  resolves to it without registration.

## Non-goals

- **Not** in `libs/spi`: it is infrastructure (a provider seam), not a domain SPI, and it must
  not drag a backend dependency into the domain seam registry (018 §5.1).
- No eviction policy, no metrics, no janitor, no cluster/sentinel handling — the shipped
  providers are deliberately minimal; HA/persistence/eviction is an ops concern.
- No serialisation helpers — values are `[]byte`.

## Schema / DB

None — intentional shape exception (lib, not data-owning module).

## Contracts

- **Exposes**: `Cache`, `Config`, `Provider`, `Register`, `Open`, `DefaultName`, `ErrDuplicate`,
  `ErrUnknown`.
- **Consumes**: stdlib only (via `go.work`, no `require`).

## Events

None.

## Dependencies

None externally (stdlib-only). The `redis` provider is in `plugins/cache-redis`, not here.
Inventory: `STRUCTURE.md` §5.

## Invariants

1. `Get` reports `found=false` (not an error) on a miss; a misconfigured/expired key is not an
   error.
2. Registry is guarded; duplicate register = error; unknown provider = deny-closed error.
3. The seam is byte-oriented: it never interprets values — no policy lives here.
4. In-memory provider is safe for concurrent use; `nowFn` is a test-only time hook.

## Paths

`libs/cache/cache.go` (seam + registry), `libs/cache/memory.go` (default provider),
`libs/cache/cache_test.go`.

## Milestones touched

G1 (D018 §5.1 — cache seam + in-memory default; first consumer: the tenant-config resolver).
