# Research — Cache seam, provider selection, and invalidation strategy (for `00-global/018`)

> **Date**: 2026-10-16 · **Type**: technical (architecture / technology evaluation) ·
> **Feeds**: `docs/designs/00-global/018-tenant-config-cache-and-resolution.md` (DRAFT) and
> `017-tenant-configuration-and-compliance.md` §5.5.
> **Status**: complete · **Read-only reference** (no code changes).

## 0. Why (problem → value → criticality)

**Problem.** The approved `017` parent design (§5.5) mandates *one* cached resolution path for
per-tenant `Effective` config, but `G1` ships none: `authn` reads `directory.tenant_config` on every
request through a per-request `ConfigReader`, and there is no reusable cache seam for `M3.2`'s
decision cache. The `018` addendum must choose (a) a cache seam shape, (b) a provider, and (c) an
invalidation strategy — with evidence, before any code.

**Value.** The choice determines whether the cache is a correctness hazard (stale / fail-open
values) or a safe optimization: the resolution path feeds token-policy enforcement, so a stale or
type-degraded value can *widen* what a tenant is allowed to do.

**Criticality & priority.** Performance + drift, not data loss; latent (no second consumer yet);
**off `G1`'s proof gate**. Per the priority/scope check this is a **slim** follow-on (destination: a
new `G<*>` row), user-directed 2026-10-16. The *research* is required now because the grill fails a
design that lacks it (design-grill §0).

---

## 1. Findings

### F1 — Cache seam shape: byte-oriented interface is the established pattern
Multiple maintained Go cache libraries converge on a **byte-in/byte-out** core interface with typed
ergonomics layered on top:
- `ubgo/cache` states its design explicitly: "`Cache` is the bytes-level contract every backend
  implements. It is intentionally untyped; typed ergonomics live in the generics layer" — and its
  core module has **zero third-party dependencies** (https://github.com/ubgo/cache).
- `PostScriptonLabs/go-cache` describes "`Driver[Value]` — the interface a storage backend
  implements" with a generic `Cache[Value]` wrapper; serialization is per-driver
  (https://github.com/PostScriptonLabs/go-cache).
- `elokanugrah/go-cacheflow` ADR-0001: "**Store operates on raw bytes** — Decouples data storage from
  serialization constraints"; ADR-0002: "TTL zero means no expiration"
  (https://pkg.go.dev/github.com/elokanugrah/go-cacheflow).

**Implication for Asmita.** A narrow byte-oriented `Cache` (Get/Set/Delete/Close) with a registry +
in-memory default is idiomatic; the typed `Effective` wrapper belongs *above* the seam. This matches
`018` D1-A — but see F4: the *value* stored must not be the already-resolved typed `Effective`.

### F2 — Provider: `redis/go-redis/v9` is BSD-2, actively maintained, production-shaped
- License **BSD-2-Clause**; latest line `v9.21.0` (Go 1.24 module), `v9.22.0` present
  (https://pkg.go.dev/github.com/redis/go-redis/v9@v9.21.0, https://github.com/go-Redis/redis).
- **Automatic connection pooling**, Pub/Sub, pipelines/transactions, Sentinel, Cluster
  (https://pkg.go.dev/github.com/redis/go-redis/v9).
- Dial retry/backoff knobs (`DialerRetries` default 5, `DialerRetryBackoff`) and **typed error
  predicates** (`redis.IsAuthError`, `IsOOMError`, `IsClusterDownError`) suitable for health checks
  and fail-closed classification (same source).
- `v9.16+` adds maintenance-notification/handoff support (RESP3)
  (https://github.com/redis/go-redis/commit/f1956565...).

**Implication.** Justifies `plugins/cache-redis` (own `go.mod`, SDK isolated from `libs/`) and a
`Ping`-based readiness hook. The other candidates (`ristretto`, `golang-lru`, `go-redis/cache`) are
in-memory-only or Redis-only and don't provide an interchangeable seam.

### F3 — Stampede: `golang.org/x/sync/singleflight` is the standard, per-process coalescer
- Package doc: "Do executes and returns the results of the given function, making sure that only one
  execution is in-flight for a given key at a time"; `shared` reports collapsing; `Forget(key)` drops
  an in-flight key; zero value is ready (https://pkg.go.dev/golang.org/x/sync/singleflight, BSD-3).
- Canonical cache-aside usage: cache first, wrap **only the miss path** in `Do`, re-check inside the
  closure, detach the shared load with `context.WithoutCancel` + its own timeout
  (https://rednafi.com/go/request-coalescing/, https://soundscode.com/go/go-cache-stampede).
- **Limitation:** singleflight is *per-process only* — "it can't coalesce across the fleet … each pod
  that takes the miss runs its own query" (rednafi.com). TTL **jitter** is the complementary defense
  for many keys expiring together (soundscode.com).

**Implication.** `018` must specify the mechanism (a `singleflight.Group` keyed by tenant) and its
per-process bound; TTL jitter is a cheap addition. Singleflight is *not* a cache — it only dedupes
overlapping misses.

### F4 — Storing resolved typed values through JSON is lossy (fail-open risk)
Go's `encoding/json` marshals `time.Duration` to a **number of nanoseconds** and `[]string` to a
JSON array; unmarshalling into `any` yields `float64` / `[]any`, so a subsequent `v.(time.Duration)`
or `v.([]string)` type assertion **fails**. (This is standard `encoding/json` behaviour; confirmed
against `017`'s `Effective.Policies map[Key]any` holding `time.Duration`/`[]string`/`string`/`int`/
`bool` and the consumers' assertions in `modules/authn/internal/token/policy.go`.) The safe pattern,
used by the byte-oriented APIs in F1, is to **cache the raw serialized config and resolve per
request** — never to round-trip an already-resolved `any` graph. `018` adopts this: cache
`contract.TenantConfig` (whose policies are already `json.RawMessage`) and call
`tenantconfig.Resolve` on read.

### F5 — Cache failure semantics: read-through, not fail-closed
`PostScriptonLabs/go-cache`: "Cache read error — treated like a miss, so a flaky cache backend
degrades to 'always fetch' instead of breaking the caller." `go-cacheflow`: "Graceful Degradation
(Fail-Safe): if your cache server is down and fails to write, [the loader] does not discard the
loaded data … returns the value to the caller."

**Implication.** A **cache** error must fall through to the authoritative read; only an
**authoritative** failure (reader error / unknown profile / decode error / resolve error) is
fail-closed. This is an explicit **interpretation/amendment of `017` §5.5's letter** ("read, cache,
or validation fails") and must be denominated as such (018 M4).

### F6 — Invalidation: delete-on-write alone is racy; fence the refill
The set-after-delete race is documented and named:
- Skein: "Deleting the cache key on write does not make it fresh — a concurrent reader can repopulate
  it with the stale value right after your delete" (https://fallowlone.com/en/learn/caching/02-
  invalidation/01-overview).
- Dreamtsoft: reproduces the *obsolete fill* schedule and fixes it with a **generation fence** —
  capture the cache generation when a load starts; reject the fill if the generation changed
  (https://dreamtsoft.com/blog/cache-aside-stale-write-race/).
- Azure Architecture Center (cache-aside): update the store **before** invalidating ("If you remove
  the cached item first, there's a small window … stale data in the cache"), and keep a TTL as the
  backstop (https://learn.microsoft.com/en-us/azure/architecture/patterns/cache-aside).
- Meta engineering ("Cache made consistent"): a cache fill can land *after* an invalidation with an
  older value; the fix is **version-based conflict resolution** — "older data should never overwrite
  newer data" (https://engineering.fb.com/2022/06/08/core-infra/cache-made-consistent/).
- `lakekeeper` #1843 is a production example: a read-through loader could re-insert a stale snapshot
  after a delete; fixed by routing invalidation through the **same per-key lock** as the loader
  (https://github.com/lakekeeper/lakekeeper/issues/1843).
- `utopia-php/cache` #76: fenced Redis fills with tombstones/tokens so a pre-purge miss token cannot
  repopulate a purged key (https://github.com/utopia-php/cache/pull/76).

**Implication.** `018` D3-A (TTL + delete-on-write) is a *floor*, not a correctness guarantee. The
resolution cache must **version-fence the `Put`** (reject a fill whose version is not newer than the
entry present / whose captured version precedes the last invalidation) — or route `Put` and
`Invalidate` through one per-key critical section (singleflight already gives a per-key lock to
serialize the load; invalidation must be ordered against it). TTL remains the backstop.

### F7 — Event-driven invalidation buys little now
Skein/F6: event-driven purge "cuts staleness to the write but introduces the **dual-write problem**"
and still needs a TTL backstop. With a single application process (no broker yet, per `STRUCTURE` /
M0.4 note "NATS out of compose until a consumer exists"), delete-on-write + TTL + version-fence
gives the same observable freshness at lower cost. Cross-process/pub-sub invalidation is only
required once a second instance exists → **defer** (matches 018 D3-A).

---

## 2. Evidence summary

| Question | Finding | Source | Confidence |
| --- | --- | --- | --- |
| Seam shape | byte-oriented interface + typed layer above | ubgo/cache; go-cache; cacheflow ADR-0001 | High |
| Provider | `go-redis/v9` BSD-2, pooling, maintained | pkg.go.dev; github.com/go-Redis/redis | High |
| Stampede | `x/sync/singleflight` (per-process; + TTL jitter) | pkg.go.dev/x/sync; rednafi; soundscode | High |
| Serialization | JSON is lossy for `time.Duration`/`[]string`; cache raw + resolve per read | encoding/json semantics; 017 types | High |
| Cache failure | read-through to authoritative, not deny | go-cache; go-cacheflow | High |
| Invalidation race | set-after-delete is real; version/generation fence + TTL backstop | Skein; Dreamtsoft; Azure; Meta; lakekeeper; utopia | High |
| Event invalidation | dual-write cost, no broker today → defer | Skein; STRUCTURE/M0.4 | Medium-High |

## 3. Open questions / gaps
- **Multi-instance timing** (when a second replica forces cross-process invalidation) is a deployment
  question, not answerable from source alone — tracked as a deferred trigger in 018 §8.
- **Jitter**: whether to add TTL jitter now (cheap) vs. leave constant TTL — recommend adding it when
  the key count grows; not required for per-tenant config (few keys).

## 4. References
- https://github.com/ubgo/cache · https://github.com/PostScriptonLabs/go-cache ·
  https://pkg.go.dev/github.com/elokanugrah/go-cacheflow
- https://pkg.go.dev/github.com/redis/go-redis/v9@v9.21.0 · https://github.com/go-Redis/redis
- https://pkg.go.dev/golang.org/x/sync/singleflight · https://rednafi.com/go/request-coalescing/ ·
  https://soundscode.com/go/go-cache-stampede
- https://fallowlone.com/en/learn/caching/02-invalidation/01-overview ·
  https://dreamtsoft.com/blog/cache-aside-stale-write-race/ ·
  https://learn.microsoft.com/en-us/azure/architecture/patterns/cache-aside ·
  https://engineering.fb.com/2022/06/08/core-infra/cache-made-consistent/ ·
  https://github.com/lakekeeper/lakekeeper/issues/1843 · https://github.com/utopia-php/cache/pull/76
