# plugins/cache-redis — Redis provider for libs/cache

> Per docs/templates/module-readme.md. Provider plugin: own `go.mod`, carries the third-party
> dependency, registers a `libs/cache` provider; imported only by `cmd/asmita` when the Redis
> provider is selected.

## Role (one line)

The shipped `libs/cache` provider backed by Redis, used when the operator wants a **shared**
cache (multi-replica invalidation) instead of the per-process in-memory default.

## Responsibilities

- `Name = "redis"`.
- `New(ctx, cache.Config) (cache.Cache, error)`: parses `Config.URL` (`goredis.ParseURL`), builds
  a client, and **`Ping`s at construction** so a bad URL / unreachable server fails fast at boot
  rather than on first use (018 §5.2).
- Implements `Get` (maps `redis.Nil` → miss, `found=false`), `Set`, `Delete`, `Close`.
- `Register()` installs the provider under `Name` via `cache.Register`; re-register returns
  `cache.ErrDuplicate` (the caller may treat it as already-registered).

## Non-goals

- No cluster/sentinel/failover config, no persistence/eviction tuning — ops concern (later).
- No health check here: `libs/cache` failures **degrade to a read-through** in the consumer
  (018 §5.3), so a Redis blip never becomes a hard dependency of the request path.

## Schema / DB

None.

## Contracts

- **Exposes**: `Name`, `New`, `Register`.
- **Consumes**: `libs/cache` (`Cache`, `Config`, `Provider`) — resolved via `go.work`, not a
  `require` (workspace modules do not `require` workspace libs).

## Events

None.

## Dependencies

- `github.com/redis/go-redis/v9` (BSD-2-Clause) — the Redis client. Isolated here so `libs/*`
  stays stdlib-only and the SDK is pulled only when Redis is chosen (018 §5.2).
- `libs/cache` (workspace).

## Invariants

1. Missing key is a **miss** (`found=false`), never an error.
2. Construction `Ping`s — a misconfigured URL is fatal at boot, not deferred.
3. `Register` is idempotent-safe: a second call returns `cache.ErrDuplicate`.

## Paths

`plugins/cache-redis/redis.go`.

## Milestones touched

G1 (D018 §5.2 — shared cache provider).
