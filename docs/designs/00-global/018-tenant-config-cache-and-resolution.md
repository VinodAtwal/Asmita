# 018 — Tenant-config cache & request-path resolution (global)

> **Status**: `APPROVED` (user, 2026-10-16 — approval given in chat; §13).
> **Part**: global (`docs/designs/00-global/`) · **Milestone task**: to be added as a `G*` row (the
> user places/re-orders rows) · **Depends**: `M1.1` (RLS/pools), `G1` (the 017 model + `ConfigReader`,
> **built**) · **Feeds**: `G1` (§5.5 cache + resolution owner), `M2.1` (authn reads `Effective`), `M3.2`
> (the decision cache reuses the same seam).
> **Companion**: `018-tenant-config-cache-and-resolution.html` (same dir) at review time.
> **Research**: `docs/research/2026-10-16-technical-cache-seam-and-invalidation.md` (seam shape,
> `go-redis` selection, singleflight, JSON-lossiness, invalidation race) — cited as `R` below.
> **Related**: `00-global/017` §5.5 (resolution & caching), §10.2; `D007` §8 Q5 (decision-cache policy).

### Why We're Building This

#### Problem statement
`017` §5.5 specifies that tenant `Effective` config is resolved **once** per request by a single owner
that caches the result and invalidates it on `iam.v1.tenant_config.updated`. **As built in `G1` that
cache does not exist**: `authn/internal/mount` resolves the config from `directory.tenant_config`
**on every request** (a DB read per request) and has no cache and no invalidation path. Two problems:
(1) every authN request pays a `builder`-pool round trip for config that changes rarely; (2) the
resolution owner named by `017` §5.5 is a `cmd/asmita` middleware, but the built version lives inside
`authn`, so any second module that needs `Effective` would have to re-implement resolution — exactly the
drift `017` removed. There is also no reusable cache abstraction, so `M3.2`'s decision cache would
reinvent one.

#### Value
- **Correctness/consistency:** one resolution algorithm, one cache, one invalidation point → every
  module reads the same `Effective` for the same tenant+version (no per-module drift).
- **Latency/cost:** removes a per-request DB read from the authN hot path (token/introspect/userinfo),
  and gives `M3.2` a ready-made decision cache (the same TTL+invalidate shape `D007` §8 Q5 names).
- **Operability:** a generic cache seam (`libs/cache`) with a Redis provider makes the deployment
  horizontally scalable (shared cache across instances, delete-on-write invalidation) without coupling
  the domain libs to a vendor SDK.

#### Criticality & priority
- **Blast radius if absent:** performance degradation (a DB read per request) and architectural drift
  (per-module resolution) — not data loss. **If wrong:** a stale cache could serve a *less restrictive*
  bound momentarily → mitigated by (a) caching the **raw** `contract.TenantConfig` and re-running the
  sealed `tenantconfig.Resolve` on every read (so the profile bound is always re-applied — never a
  serialized `Effective`, which JSON would type-degrade; `R` F4), and (b) a **generation-fenced**
  delete-on-write invalidation + a 60s TTL backstop (`R` F6).
- **Priority:** performance/architecture hardening, **not** on `G1`'s proof-gate critical path — the
  user directed it (2026-10-16), so it lands as its own task after `G1`. It must not block `M2.1`
  (authn already reads `Effective`, just uncached). **Scope decision (§8):** `now`, destination a new
  `G*` row after `G1`; *infra/perf ≠ drop* — the user's call.
- **Depends → done when:** `G1` (`ConfigReader`, model) → a request resolves `Effective` once via a
  `cmd/asmita`-owned path, caches it (in-memory default; Redis when configured), invalidates on write,
  and `authn` consumes the cached `Effective` with no per-request config read; `make check` +
  `make test-integration` green.

### 1. Scope

#### 1.1 In scope
- **`libs/cache`** (new, stdlib-only): a generic key/value cache seam — narrow interface + registry +
  default **in-memory** provider (TTL; no janitor/single-flight — coalescing lives in the resolver).
- **`plugins/cache-redis`** (new module): a **Redis** provider implementing `libs/cache`, owning the
  `github.com/redis/go-redis/v9` dependency (kept out of `libs/*`).
- **`cmd/asmita` config resolver** (`cmd/asmita/internal/confres`): the `017` §5.5 owner —
  cache-get raw config → `ConfigReader` on miss → `tenantconfig.Resolve` → `Effective` returned to the
  caller (which sets it on ctx). (Realization options in §4 D4.)
- **Invalidation:** generation-fenced delete-on-write in the writer (`directory` config write) + 60s TTL
  backstop; the shared Redis cache makes this cross-instance without a broker.
- **Compose:** a `redis` service in `deployments/compose` (dev/CI), env-gated.
- **Envs:** `TENANT_CONFIG_CACHE_*` (`provider` default `memory`, `url`, `ttl` default `60s`).
- **Same-change docs (design-critic m4 + round-4 B1/§5.6):** `go.work` (+`./libs/cache`,
  `./plugins/cache-redis`); `STRUCTURE.md` §1 layout + §5 dependency inventory
  (`github.com/redis/go-redis/v9`, `golang.org/x/sync`) + env table
  (`TENANT_CONFIG_CACHE_{PROVIDER,URL,TTL}`); module READMEs (`cmd/asmita`, `modules/authn`,
  `modules/directory`); `017` §5.5/§5.7/§8Q7/§9#6 amendment (M2/M4/M6 — the `Cache` interface +
  fail-closed wording, **pending approval**); MILESTONES `G*` row (user places it).
- **Same-change changes to existing tests (round-4 B1/M2):** `cmd/asmita/authn_integration_test.go`
  (the `wireConfig=false` deny-closed case — the seam is now a nil-guarded `ResolveEffective`) and
  `cmd/asmita/tenantconfig_integration_test.go` (`AdminConfig` gains `OnConfigChange`; wire it in the
  harness or the closure nil-guards — §5.6).

#### 1.2 Out of scope (explicitly deferred)
- **Cross-process event invalidation** via a broker — no broker today (M1.7 relay → default inbox);
  TTL + delete-on-write is the interim (as `017` §5.5 already states).
- **Redis cluster/sentinel HA, persistence, eviction tuning** — ops concern (later ops milestone).
- **The M3 decision cache itself** — this doc ships the *seam* + provider; M3.2 consumes it.
- **Residency enforcement** — M6.2 (017 §5.9).

### 2. Constraints (inherited; not re-litigated)
- **Module boundaries (`scripts/check-boundaries.sh`):** `libs/*` may import only other libs; a module
  may import another module only via `contract`; `plugins/*` may import libs + module contracts. ⇒ the
  Redis SDK lives in `plugins/cache-redis`, never in `libs/cache`.
- **`cmd/asmita` may import anything** (composition root). `authn/internal/issuer` is **internal** and
  cannot be imported by `cmd` — this constrains the D4 realization.
- **Small-libs policy (`STRUCTURE.md` §5):** stdlib-first; a new dep needs a same-change justification.
  `go-redis/v9` is a focused, widely-used client (no framework); justified by "Redis as first external
  cache provider, per user decision 2026-10-16".
- **Env-only config (rule 7);** no tenant/PII in cache keys beyond `tenant_id` (already non-secret).
- **Fail-closed (`017` §5.5, refined in §5.3 M4):** a **resolution** (authoritative) failure must never
  yield a *less* restrictive value; a **cache** failure degrades to the authoritative read (it cannot
  yield a wrong value, only an uncached one).
- **No new NATS/broker** (no consumer requires it yet).

### 3. The model

D4-A realisation (no separate middleware stage — see the §4 caveat):
```
request
  → gateway router (correlation, health)
  → module handler
        → [tenant resolution]     (existing, module-owned: authn issuer path/host;
                                   admin = fixed DIRECTORY_TENANT_ID)
        → ResolveEffective(ctx, tenantID)   (NEW — injected from cmd/asmita/internal/confres)
              key = "tenantconfig:"+tenantID
              hit  → raw contract.TenantConfig (JSON) → tenantconfig.Resolve(bounds) → Effective
              miss → ConfigReader.Effective (raw policies) → cache.Set(raw JSON) → Resolve → Effective
        → tenantconfig.WithEffective(ctx, effective)   (module puts it on ctx)
  → handler body reads tenantconfig.EffectiveFromContext (never re-resolves)
```
**D4-A note (design-critic round-2 B1):** there is **no** shared pre-handler middleware; the *module*
that resolved the tenant calls the injected `ResolveEffective` and then puts the result on ctx. That is
the deliberate D4-A realisation of `017` §5.5 (policy/algorithm owned by `cmd`; invocation stays where
the tenant is resolved). Choosing D4-B would instead insert a real middleware stage here — see §4.
**The cache stores the raw `contract.TenantConfig` (policies as `json.RawMessage`), never an already
resolved `Effective`.** JSON cannot losslessly round-trip `Effective.Policies map[Key]any`. Concrete
fail-open: `authn.token.jws_algs` resolves to a `[]string`; `json.Marshal` writes `["RS256","ES256"]`,
but `json.Unmarshal` into a `map[Key]any` yields `[]any{"RS256","ES256"}`, so the consumer's assertion
`v.([]string)` fails and it **keeps the un-narrowed default** (`defaultJWSAlgs`, which includes
`EdDSA`) — a `fips-140-3` tenant silently loses its algorithm narrowing. Same for any
`time.Duration` (`→ float64`) and `int`/`bool` (`R` F4; test §9.3 asserts the fix). Every read
therefore re-runs `Registry.DecodePolicies` + `tenantconfig.Resolve`, so the profile bound is applied
on **every** request, cache hit or miss. `tenantconfig.Resolve` is sealed (§7), so no consumer
re-implements the layering.

Write path (invalidation):
```
PUT /admin/v1/tenant-config
  → validate → tx{ tenant_config(version+1) + history + outbox + audit }   (G1, unchanged)
  → after commit (hook, §5.6): bump generation + cache.Delete(key)          (NEW)
       in-memory: local delete; Redis: DEL (cross-instance)
```

### 4. Options considered

#### D1 — cache seam shape
- **D1-A (recommended) — generic, byte-oriented `libs/cache`.** `Get(ctx,key) (val []byte, found bool,
  err error)`, `Set(ctx,key,val,ttl)`, `Delete(ctx,key)`; registry + default in-memory. The caller
  (the resolver) owns serialization and always caches the **raw** `contract.TenantConfig` and
  re-resolves on read. *Evidence:* byte-oriented contract + typed layer above is the established
  pattern (`R` F1 — `ubgo/cache` "bytes-level contract … typed ergonomics live in the generics
  layer"; `go-cacheflow` ADR-0001 "Store operates on raw bytes"). Reusable by M3.2 without change.
  *Cost:* callers serialize; one more lib.
- **D1-B — typed cache** (`Get(tenantID,version) (Effective,bool)`). Tighter API, but (i) it can only
  be shared with M3.2 if M3.2's value type is identical (it is not — a decision is keyed
  tenant+principal+action+resource+policy_version; `D007` §8 Q5), and (ii) it invites caching the
  resolved `Effective` directly, which is the `R` F4 fail-open trap. Rejected.

**Note — this replaces the `Cache` interface sketched in `017` §5.5** (typed
`Get(tenantID,version)`/`Put`/`Invalidate`, keyed `(tenant_id,version)`). That replacement is an
amendment to the approved parent and is recorded in §8 (M2); the parent doc is updated in the same
change if this design is approved.

#### D2 — Redis provider location
- **D2-A (recommended) — `plugins/cache-redis`.** Own `go.mod`; `go-redis/v9` isolated from `libs/*`;
  mirrors `plugins/hasher` (SPI impl precedent). *Evidence:* `go-redis/v9` is BSD-2, actively
  maintained (`v9.21.0`), with automatic connection pooling + typed error predicates (`R` F2).
  *Cost:* one more module + `go.work` entry.
- **D2-B — `libs/cache/redis`.** Fewer modules, but the generic lib then carries the vendor dep.
  Rejected (small-libs: keep the seam stdlib-only).

#### D3 — invalidation
- **D3-A (recommended) — TTL + version-fenced delete-on-write.** Writer versions the entry and deletes
  the key after commit; shared Redis ⇒ cross-instance; short TTL bounds any miss. No broker. Matches
  `017` §5.5, hardened by the `R` F6 finding: plain delete-on-write has a **set-after-delete race** (a
  reader that read before the write can repopulate the deleted key with the stale value), so the
  resolver's `Put` is **version-fenced** (§5.3 M3).
- **D3-B — Redis pub/sub now.** Immediate cross-instance invalidation, but adds a channel + subscriber
  lifecycle before any multi-instance deployment, and reintroduces the dual-write problem without
  removing the TTL backstop (`R` F7). Deferred (YAGNI); the `Cache` seam leaves room for it later.

#### D4 — resolution owner realization (the `cmd/asmita` middleware)
The user chose "move to `cmd/asmita` middleware" (2026-10-16). Constraints: `authn/internal/issuer` is
unimportable by `cmd`, and `mount` currently both resolves the tenant (issuer) and the config. Options:
- **D4-A — injected resolver function, called by the module that resolved the tenant. (CHOSEN by the
  user 2026-10-16.)**
  `cmd/asmita` owns a `resolver` component (`cmd/asmita/internal/confres`): it holds `ConfigReader` +
  `Registry` + `Profiles` + `cache` and exposes `Resolve(ctx, tenantID) (tenantconfig.Effective, bool)`
  (cache-get → `ConfigReader.Effective` → `tenantconfig.Resolve` → cache-put). `authn`'s `mount` takes
  this as `Deps.ResolveEffective func(ctx, tenantID) (Effective, bool)` and calls it **after** its own
  tenant resolution (it is the tenant resolver for OP routes); it drops its direct use of `Config/
  Registry/Profiles` (it keeps `directorycontract.TenantResolver` — it still needs `Tenants`). On
  failure the resolver logs + returns `ok=false` (fail-closed; consumers fall back to the projection →
  deny if absent).
  *Why:* keeps `Effective`-resolution *policy* (cache, layering, invalidation) in the composition root
  without exporting `internal/issuer`; respects internal-package + module boundaries. *Cost:* `mount.Deps`
  changes shape; the resolver's *call site* stays inside `authn/internal/mount`.
- **D4-B — public handler-level middleware + exported issuer.** Move `internal/issuer` → `authn/issuer`
  (or add `authn.TenantFromRequest`) and rebuild the authn route handler in `cmd` as
  `resolveTenant → resolveConfig → provider`. Most faithful to `017` §5.5's literal "`cmd/asmita`
  middleware … runs after the tenant resolver", but: (i) exports issuer internals authn uses widely;
  (ii) `mount` splits into "resolve" + "serve"; (iii) duplicates routing/prefix logic. *Cost:* largest,
  most churn.
- **D4-C — keep resolution in `mount` (the built deviation).** Rejected by the user (2026-10-16).

**Decision: D4-A** (config-resolution policy in `cmd/asmita` via an injected `Resolve` function;
tenant resolution stays where the route already resolves it) — **confirmed by the user 2026-10-16.**

**Caveat (design-critic M1) — D4-A is *not* the literal §5.5 "middleware".** `017` §5.5 says "the owner
is a `cmd/asmita` middleware … it runs after the existing tenant resolver … it is the **only** place
resolution happens". D4-A keeps the *invocation* inside `authn/internal/mount`; there is no separate
middleware stage, and a second consumer must still *call* the injected `Resolve` itself (only the
algorithm is shared). D4-A therefore realises the **intent** (policy owned by the composition root) but
not the **letter** (a pre-handler middleware); the user accepted this on 2026-10-16. Consequently `017`
§5.5 is amended same-change to say "a shared resolver owned by `cmd/asmita`, invoked by the module that
owns the tenant resolver" (rather than a middleware). **Resolved — no open question remains.**

### 5. Detailed design

#### 5.1 `libs/cache` (new; stdlib-only)
```go
// libs/cache/cache.go
package cache

// Cache is the provider seam. Implementations must be safe for concurrent use.
// Get reports found=false (not an error) on a miss.
type Cache interface {
    Get(ctx context.Context, key string) (val []byte, found bool, err error)
    Set(ctx context.Context, key string, val []byte, ttl time.Duration) error
    Delete(ctx context.Context, key string) error
    Close() error
}

// Provider builds a Cache from a Config; registered by name.
type Provider func(ctx context.Context, cfg Config) (Cache, error)
type Config struct { URL string; DefaultTTL time.Duration; Log *slog.Logger }

var (
    ErrDuplicate = errors.New("cache: provider already registered")
    ErrUnknown   = errors.New("cache: provider not registered")
)

func Register(name string, p Provider) error            // explicit; ErrDuplicate
func Open(ctx context.Context, name string, cfg Config) (Cache, error) // ErrUnknown
```
- **Default provider `"memory"`** — built into `libs/cache` and resolved directly by `Open` when
  `name == "memory"` or empty (no registry entry, no `init()` side effect): a `sync.RWMutex` map of
  `{val, expiresAt}`, lazy expiry on `Get`, explicit `Delete`. No background janitor: entries are
  evicted on access or overwrite; bounded by tenant count (acceptable — observed, not unbounded).
- **Seam placement (design-critic M5):** `STRUCTURE.md` §3/§4 route SPI seams to `libs/spi/` with
  1–3-method interfaces. This is a **4-method generic infrastructure cache**, not a domain SPI, so it
  is **deliberately not** in `libs/spi`. Denominated in §8 (M5); §2/§1.1 record it. (The `Close`
  method is what makes it 4; it is retained so a provider can release sockets.)
- **Single-flight (design-critic M6):** the in-memory provider is *not* single-flight; the **resolver**
  owns it (`§5.3`) using `golang.org/x/sync/singleflight` (BSD-3; zero-value `Group`; `Do(key, fn)`
  collapses concurrent misses for one key; `R` F3). One `singleflight.Group` keyed by the same cache
  key coalesces concurrent misses so only one `ConfigReader` read happens. It does **not** order the
  `Set` against `Invalidate` (an `Invalidate` is not a load); that ordering is the resolver's generation
  fence (`mu` + `gen`, §5.3 M3). Dep added to `STRUCTURE.md` §5 same-change. Singleflight is
  **per-process** (`R` F3); the shared Redis value + TTL bound cross-process staleness.

#### 5.2 `plugins/cache-redis` (new module)
```go
// plugins/cache-redis/redis.go
func New(ctx context.Context, cfg cache.Config) (cache.Cache, error)
func Register() { _ = cache.Register("redis", New) }   // explicit — no init() side effects
```
- `go-redis/v9` → `SET key val PX ttl`, `GET`, `DEL`; `Close()` closes the client. A startup `Ping`
  classifies a bad URL immediately; runtime errors are classified with `redis.Is*` predicates (`R` F2).
- Registered **explicitly**: `cmd/asmita` calls `cache_redis.Register()` only when
  `TENANT_CONFIG_CACHE_PROVIDER=redis`. No blank-import `init()` (matches explicit wiring, `017` §5.1,
  and the `plugins/hasher` precedent).

#### 5.3 `cmd/asmita/internal/confres` (the D4-A resolver)
```go
type Resolver struct {
    reader      directorycontract.ConfigReader
    reg         *tenantconfig.Registry
    profiles    func(string) (*tenantconfig.Profile, error)
    cache       cache.Cache
    ttl         time.Duration
    loadTimeout time.Duration       // bounds the detached shared load (M4); e.g. 5s
    log         *slog.Logger
    sf          singleflight.Group  // per-process coalescer (concurrent misses for one key)
    mu          sync.RWMutex        // guards gen
    gen         map[string]uint64   // per-key generation fence (M3)
}

func New(reader directorycontract.ConfigReader, reg *tenantconfig.Registry,
    profiles func(string) (*tenantconfig.Profile, error), c cache.Cache, ttl, loadTimeout time.Duration,
    log *slog.Logger) *Resolver {
    return &Resolver{reader: reader, reg: reg, profiles: profiles, cache: c, ttl: ttl,
        loadTimeout: loadTimeout, log: log, gen: make(map[string]uint64)}
}

func (r *Resolver) logWarn(ctx context.Context, tenantID, stage string, err error) {
    r.log.WarnContext(ctx, "tenant config resolve", "tenant_id", tenantID, "stage", stage, "err", err)
}

// key is the one cache-key shape (no version — §8 Q6).
func key(tenantID string) string { return "tenantconfig:" + tenantID }

// Resolve returns the tenant's Effective config, cache-first (017 §5.5).
// ok=false ⇒ fail-closed: the caller leaves ctx unset (consumer falls back to its
// projection; absent projection ⇒ deny). Never returns a less-restrictive value.
func (r *Resolver) Resolve(ctx context.Context, tenantID string) (tenantconfig.Effective, bool) {
    v, err, _ := r.sf.Do(key(tenantID), func() (any, error) {
        loadCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), r.loadTimeout)
        defer cancel()
        return r.resolve(loadCtx, tenantID)
    })
    if err != nil {
        return tenantconfig.Effective{}, false // stage already logged in resolve/build
    }
    return v.(tenantconfig.Effective), true
}

func (r *Resolver) resolve(ctx context.Context, tenantID string) (tenantconfig.Effective, error)
```

**Value cached = the raw `contract.TenantConfig`, never an `Effective` (design-critic B2).** The
cached JSON is `contract.TenantConfig` (its `Policies` are `json.RawMessage` — lossless). On **every**
read the resolver decodes + resolves, re-applying the profile bound:
```
resolve(ctx, tenantID):                       // inside singleflight.Do; key = key(tenantID) (§5.3)
  raw, found, cerr := r.cache.Get(ctx, key(tenantID))
  if cerr != nil { r.logWarn(ctx, tenantID, "cache-get", cerr); found = false }   // read-through (M4)
  var tc contract.TenantConfig
  if found && json.Unmarshal(raw, &tc) != nil { found = false }                    // corrupt ⇒ refetch
  if !found {
      g := r.genOf(tenantID)                                                       // capture BEFORE read
      tc2, err := r.reader.Effective(ctx, tenantID)                                // AUTHORITATIVE
      if err != nil { r.logWarn(ctx, tenantID, "read", err); return tenantconfig.Effective{}, err }
      tc = tc2                                                                     // assign (NOT :=, or tc is shadowed)
      if b, mErr := json.Marshal(tc); mErr == nil {
          r.mu.Lock()
          var sErr error
          if r.gen[tenantID] == g { sErr = r.cache.Set(ctx, key(tenantID), b, r.ttl) } // fenced (M3)
          r.mu.Unlock()
          if sErr != nil { r.logWarn(ctx, tenantID, "cache-set", sErr) }           // best-effort
      }
  }
  return r.build(ctx, tenantID, tc)   // decode + Resolve; build logs its own failure stages (below)
```
> **Implementer note (design-critic round-3 M3):** the authoritative read must assign to the
> already-declared `tc` (`tc = tc2`), never short-declare it (`tc, err := …`), or the value returned
> to `build` is the zero `TenantConfig` and every first-after-miss request fail-closes. The `tc2`
> temp + assignment is the explicit form of this.
- **`build` replays **all** of `mount.resolveEffective` (design-critic round-2 B3).** The exact body
  to move (`mount.go:89–128`), preserving every branch and the same stage labels:
  ```go
  func (r *Resolver) build(ctx context.Context, tenantID string, tc contract.TenantConfig) (tenantconfig.Effective, error) {
      if r.profiles == nil {
          r.logWarn(ctx, tenantID, "profiles", errProfilesUnwired)
          return tenantconfig.Effective{}, errProfilesUnwired
      }
      prof, err := r.profiles(tc.Profile)
      if err != nil {
          r.logWarn(ctx, tenantID, "profile "+tc.Profile, err)
          return tenantconfig.Effective{}, fmt.Errorf("profile %s: %w", tc.Profile, err)
      }
      decoded, err := r.reg.DecodePolicies(tc.Policies)   // json.RawMessage → map[Key]any
      if err != nil {
          r.logWarn(ctx, tenantID, "decode", err)
          return tenantconfig.Effective{}, fmt.Errorf("decode: %w", err)
      }
      stored := tenantconfig.Stored{
          Profile: prof.Name, ProfileVersion: tc.ProfileVersion, Version: tc.Version,
          Capabilities: capKeys(tc.Capabilities), Policies: decoded,
      }
      eff, err := tenantconfig.Resolve(r.reg, prof, stored)
      if err != nil {
          r.logWarn(ctx, tenantID, "resolve", err)
          return tenantconfig.Effective{}, err
      }
      eff.TenantID = tc.TenantID          // both paths (hit and miss) set these
      eff.Region = tc.Region
      return eff, nil
  }
  ```
  Stage labels match `mount.logResolve` (`mount.go:134–140`): `profiles` (seam unwired), `profile <name>`,
  `decode`, `resolve`. The `resolve` sketch calls `r.build(ctx, tenantID, tc)` and does **not** log the
  error again; the `Resolve` wrapper does not log either — each failure is logged **once**, at its
  stage, and nowhere else.
  `capKeys` (unexported in `mount`, `mount.go:142–151`) is **moved into `confres`** (same body:
  `map[string]bool` → `map[tenantconfig.Key]bool`, `nil` when empty) and **removed from `mount`**;
  `errProfilesUnwired` (`mount.go:130`) likewise moves to `confres`. **Stage logging (round-3 M2,
  round-4 M1):** the distinct `r.logWarn(ctx, tenantID, stage, err)` calls live at the **failure sites
  themselves** — in `resolve`: `"cache-get"` (cache `Get` error), `"read"` (reader error); in `build`
  (which now takes `ctx`): `"profiles"` (seam unwired), `"profile <name>"`, `"decode"`, `"resolve"` —
  mirroring `mount.logResolve` (`mount.go:134–140`). Neither the `build` caller in `resolve` nor the
  singleflight wrapper in `Resolve` logs again (no double-logging); they only propagate the error and
  `ok=false`. `build` also wraps each error (`fmt.Errorf("profile %s: %w", …)` /
  `fmt.Errorf("decode: %w", …)`) so a coarser caller can still attribute it. `eff.TenantID`/
  `eff.Region` come from the stored `TenantConfig` and are set on **every** successful return. This is
  why the cache must store raw config: `DecodePolicies` needs the `json.RawMessage` to reconstruct the
  typed values.
- **Cache errors are non-fatal (read-through) — an explicit amendment of `017` §5.5 (design-critic M4).**
  `017` §5.5's letter says "if the read, **cache**, or validation fails [it] must never return a value
  more permissive than…". This design reads that as: a **cache** failure degrades to the authoritative
  read (the value is still correct, just uncached; `R` F5), whereas an **authoritative** failure (reader
  error / unknown profile / decode error / `Resolve` error) is fail-closed. Denying on a Redis blip
  would convert a performance dependency into an availability one. This interpretation is recorded in
  §8 (M4) and, if approved, written into `017` §5.5 same-change.
- **Fail-closed is only for the authoritative path:** `reader.Effective` error, persisted profile
  unknown to the binary, `DecodePolicies` error, or `Resolve` error ⇒ `logWarn(tenant_id, stage)` +
  `ok=false` (never a permissive default). The caller leaves ctx unset; consumers fall back to their
  projection and deny if absent.
- **Invalidation is generation-fenced (design-critic M3).** `Resolver.Invalidate(ctx, tenantID)` →
  `cache.Delete(key(tenantID))` (a delete error is logged at stage `cache-delete` and ignored — the TTL
  is the backstop), called by the writer path **after commit** (§5.6).
  Deleting the key does not cancel a load already in flight (the **set-after-delete race**, `R` F6): a
  reader that read the old row before the write can `Set` the stale value right after the delete. The
  `singleflight.Group` serialises concurrent *loads* but does **not** order a load against `Invalidate`
  (an `Invalidate` is not a load), so a **generation fence** (Dreamtsoft / `R` F6) closes it. State on
  the `Resolver` (full struct in §5.3): `mu sync.RWMutex` guards `gen map[string]uint64` (absent key =
  0). Two accessors and the write path:
  ```go
  func (r *Resolver) genOf(id string) uint64 {
      r.mu.RLock(); defer r.mu.RUnlock()
      return r.gen[id] // zero value 0 when absent
  }

  func (r *Resolver) Invalidate(ctx context.Context, id string) {
      r.mu.Lock(); r.gen[id]++; r.mu.Unlock()
      if err := r.cache.Delete(context.WithoutCancel(ctx), key(id)); err != nil {
          r.logWarn(ctx, id, "cache-delete", err) // best-effort: TTL is the backstop
      }
  }
  ```
  In the miss branch the loader captures `g := r.genOf(tenantID)` **before** `reader.Effective`, and
  performs the check-and-`Set` under `mu` — see the exact, shadow-free `resolve` code in §5.3 (the
  fenced `if r.gen[tenantID] == g { … Set … }`). Holding `mu` across the `Set` is safe: the critical
  section is a single bounded cache write (no `reader`/`Resolve` call inside it), and it is the *only*
  way to make `check`+`Set` atomic against `Invalidate`. `gen` grows one entry per **invalidated** tenant (`genOf` only reads; entries are
  created by `Invalidate`) and is bounded by tenant count (no cleanup needed); documented, not a leak. This bounds the race **in-process**; **cross-process** a
  reader on another instance can still repopulate after a remote `Invalidate` (the fence is per
  process) — the 60s TTL is the cross-process backstop, and a shared Redis `DEL` keeps the window
  small (`R` F6). The earlier draft's "delete-on-write governs freshness" was insufficient on its own.

#### 5.4 Wiring (`cmd/asmita`)
- Build `cache` once: `provider := envOr("TENANT_CONFIG_CACHE_PROVIDER","memory")`;
  `c, err := cache.Open(ctx, provider, cache.Config{URL: envOr("TENANT_CONFIG_CACHE_URL",""), DefaultTTL: ttl, Log: log})`
  (ttl from `envDuration("TENANT_CONFIG_CACHE_TTL", 60*time.Second)`; `cmd/asmita/main.go` already has
  `envOr` (`:257`) and `envInt` (`:264`) — **add** an `envDuration` alongside); `defer c.Close()`. When
  `provider=="redis"`, `cmd` calls `cache_redis.Register()` first — a file in `cmd/asmita` imports
  `cache_redis "…/plugins/cache-redis"` and calls `Register()` inside the `provider=="redis"` branch
  (explicit wiring, §5.2; the import is unavoidable in the composition root but no `init()` runs it).
- Build `res := confres.New(directory.NewConfigReader(tenantPool), reg, profiles.Lookup, c, ttl, 5*time.Second, log)`
  (the `5s` is `loadTimeout`, §5.3). **Insertion points (`cmd/asmita/main.go`):** build `cache` + `res`
  in `run(...)` right after the pools are created and before the current `wireDirectory(...)` call
  (`main.go:142`); `defer c.Close()` there; pass the hook into `wireDirectory` (new param) and
  `res.Resolve` into `wireAuthn` (`cmd/asmita/authn.go:25`). In `cmd/asmita/authn.go` the `mount.Deps{…}`
  literal (`authn.go:116–125`) drops `Config`/`Registry`/`Profiles` and sets `ResolveEffective: resolveEffective`.
- Pass `res.Resolve` into `authn.Deps.ResolveEffective` (D4-A: `func(ctx, tenantID) (tenantconfig.Effective, bool)`),
  and pass the **invalidate callback** into `wireDirectory`: `wireDirectory` (`cmd/asmita/main.go:246`)
  gains a parameter `onConfigChange func(ctx context.Context, tenantID string)` and forwards it to
  `directory.AdminConfig` (`modules/directory/admin.go:27`) as a new field
  `OnConfigChange func(ctx context.Context, tenantID string)`, which `AdminRoutes` (`admin.go:40`)
  copies into `httpapi.Deps` (`handler.go:34`). `main` supplies
  `func(ctx context.Context, id string) { res.Invalidate(ctx, id) }`.
- **`authn/internal/mount` change (exact):** `Deps` drops `Config`/`Registry`/`Profiles` and gains
  `ResolveEffective func(ctx context.Context, tenantID string) (tenantconfig.Effective, bool)`;
  `resolveEffective` (`mount.go:89–128`) is deleted and its call site (`mount.go:58`) becomes
  **nil-guarded** (the seam is optional — `wireConfig=false` omits it; see `authn_integration_test.go`):
  ```go
  if d.ResolveEffective != nil {
      if eff, ok := d.ResolveEffective(r.Context(), t.ID); ok {
          ctx = tenantconfig.WithEffective(ctx, eff)
      }
  }
  ```
  A nil seam leaves ctx unset exactly as the old `if d.Config == nil || d.Registry == nil` guard did
  (`mount.go:90`), so `TestAuthnFailClosedWithoutConfig` still denies rather than panicking. `mount`
  **keeps** `directorycontract.TenantResolver` (it still resolves the tenant, `mount.go:24/52`) and
  keeps `errProfilesUnwired`/`capKeys` only where still referenced (move `capKeys` to `confres`).
  Its ctx contract is unchanged (`tenantconfig.WithEffective`).
- **`authn` change:** `authn.Deps` drops `Config`/`Registry`/`Profiles`, gains `ResolveEffective`;
  `authn.go` stops importing `directory/contract` for config (it may still for other seams).

#### 5.5 Compose & env
- Envs + defaults: `TENANT_CONFIG_CACHE_PROVIDER` (default `memory`), `TENANT_CONFIG_CACHE_URL`
  (default empty ⇒ provider default), `TENANT_CONFIG_CACHE_TTL` (default **`60s`** — "short" per
  `017` §5.5; delete-on-write is the fast path, the TTL only bounds the missed-purge race).
  *Optional, not required at this scale:* `R` F7 suggests ±10% TTL jitter to avoid synchronised expiry,
  but the key space is small (one per tenant) and `singleflight` already collapses a miss storm, so
  jitter is a noted follow-up, not part of this change.
- `deployments/compose/compose.yaml` (`COMPOSE` target, `Makefile:3`): add a `redis:7-alpine` service
  (no persistence volume in dev), health `redis-cli ping`.
- `Makefile`/CI: **`make test-integration` stays on the `memory` provider by default** (no Redis
  needed; `Makefile:35` does not start compose). The Redis-backed path is opt-in:
  `TENANT_CONFIG_CACHE_PROVIDER=redis TENANT_CONFIG_CACHE_URL=redis://localhost:6379 make test-integration`
  with the `redis` service up — this is the command in §10, and it turns on §9 test 11.
- `STRUCTURE.md` §5: add `github.com/redis/go-redis/v9` with justification, and promote
  `golang.org/x/sync` from `// indirect` to a direct dep of `cmd/asmita` (singleflight).

#### 5.6 Invalidation wiring (write path) — post-commit hook mechanism (design-critic B3)
`putTenantConfig` (`tenantconfig.go:36`) runs **inside** the idempotency tx and never commits; the
commit is in the generic wrapper `idempotent` (`idempotency.go:108`). A post-commit invalidation is
therefore **not** possible from `putTenantConfig` as drawn. Exact mechanism:

1. **Widen `handlerFunc` to carry an optional post-commit hook** (`idempotency.go:21`):
   ```go
   type handlerFunc func(ctx context.Context, r *http.Request, tx pgx.Tx, body []byte) (status int, resp any, post func(context.Context), err error)
   ```
   The hook takes a `context.Context` so the (possibly-cancelled) request ctx is not used for cache
   I/O. **All 10 mutation handlers** (`mut(...)` at `router.go:21,24,25,26,29,30,31,33,34,37`:
   `createUser`, `updateUser`, `deleteUser`, `createGroup`, `updateGroup`, `deleteGroup`, `addMember`,
   `revokeMember`, `publishSchema`, `putTenantConfig` — every `read(...)` registration is untouched)
   change their return to add a trailing `nil` for `post`. Only `putTenantConfig` returns non-nil.
2. **`idempotent` invokes `post` only after a successful commit** (`idempotency.go:94,108–112`):
   ```go
   status, resp, post, err := next(ctx, r, tx, body)
   // ... Finish(ctx, ...), then:
   if err := tx.Commit(ctx); err != nil { h.serverError(w, ctx, err); return }
   if post != nil { post(ctx) }       // AFTER commit — never on the rollback/replay paths
   writeRawJSON(w, status, raw)
   ```
   Replay (early return, `idempotency.go:90`) does **not** run `post`: the original commit already
   invalidated. A rolled-back tx (the `defer tx.Rollback`) never reaches `post`.
3. **`putTenantConfig` returns the hook conditioned on `changed`** (its existing `changed` from
   `Store.Upsert`, `tenantconfig.go:70/89`; `G1` §5.7):
   ```go
   return status, resp, func(ctx context.Context) {
       if changed && h.deps.OnConfigChange != nil { h.deps.OnConfigChange(ctx, h.cfg.TenantID) }
   }, nil
   ```
   The `!= nil` guard keeps existing harnesses that build `AdminConfig` without the hook working
   (`tenantconfig_integration_test.go:88`); the hook is optional by design (it is an optimisation, not
   correctness).
   No-op writes (`changed=false`) do not invalidate. `httpapi.Deps` (`handler.go:34`) gains
   `OnConfigChange func(ctx context.Context, tenantID string)`; the plumbing is
   `AdminConfig.OnConfigChange` (`admin.go:27`) → `AdminRoutes` (`admin.go:40`) → `httpapi.Deps`, and
   `wireDirectory` (`main.go:246`) takes the callback as a parameter (supplied by `main` as
   `func(ctx context.Context, id string) { res.Invalidate(ctx, id) }`). `putTenantConfig` builds the
   closure with `h.deps.OnConfigChange`. `Resolver.Invalidate(ctx, id)` applies
   `context.WithoutCancel(ctx)` internally for the `Delete`, so a cancelled request cannot abort
   invalidation and cache I/O is not tied to the request deadline. The `directory` module owns
   only the **hook type + call site**; the cache stays in `cmd` (no cache dependency crosses the
   boundary). The route already emits `iam.v1.tenant_config.updated` in-tx (`G1`); broker-based
   cross-instance invalidation is a future option (`§1.2`) — today it is delete-on-write.
   (`cmd/asmita` imports `cache_redis "…/plugins/cache-redis"` only in the redis branch — §5.4 — so the
   SDK is not pulled when the provider is `memory`.)

**Alternative if the `handlerFunc` widening is unwanted:** a config-only wrapper
`idempotentConfig(surface, fn)` that duplicates the ~40-line flow with the post-commit call. Rejected —
it forks the tx/idempotency logic (a correctness hazard) for a cosmetic signature win.

### 6. Consumption map
| Consumer | Uses |
| --- | --- |
| `G1`/`M2.1` authn | `Effective` from ctx (now cache-backed via `cmd` resolver) |
| `M2.1` write path | post-commit `Invalidate` via `deps.OnConfigChange` |
| `M3.2` decision cache | `libs/cache` seam + chosen provider — **reuses the seam, defines its own key/value** (design-critic m6: `D007` §8 Q5 mandates a TTL cache behind an SPI seam, but a decision is keyed `tenant+principal+action+resource+policy_version`, so only the byte-oriented interface is shared, not the value shape) |
| ops (`M6`) | Redis provider uptime/health |

**Resolver contract (frozen for consumers):**
```go
// cmd/asmita/internal/confres — Resolve consumed by authn via Deps.ResolveEffective;
// Invalidate wired to directory via httpapi.Deps.OnConfigChange (both take ctx).
func (r *Resolver) Resolve(ctx context.Context, tenantID string) (tenantconfig.Effective, bool)
func (r *Resolver) Invalidate(ctx context.Context, tenantID string)
```

### 7. Extensibility seams
- **New cache provider:** implement `cache.Cache` + `cache.Register` (e.g. `plugins/cache-memcached`).
- **New resolution source:** `confres.Resolver` depends on `contract.ConfigReader` — a different reader
  plugs in without touching consumers.
- **Sealed:** the resolution *algorithm* (layering) stays in `libs/tenantconfig.Resolve` — sealed so no
  consumer re-implements it.

### 8. Counter-questions & corrections
| # | Open question | Recommended | Why |
| --- | --- | --- | --- |
| Q1 | Cache seam shape | **D1-A generic `libs/cache`** | user decision 2026-10-16; M3 reuse |
| Q2 | Redis provider location | **D2-A `plugins/cache-redis`** | user decision; small-libs isolation |
| Q3 | Invalidation | **D3-A TTL + delete-on-write** | user decision; no broker |
| Q4 | Resolution owner realization | **D4-A injected resolver** | user chose "move to cmd"; D4-A is the boundary-safe realization |
| Q5 | Redis in dev/CI by default? | **memory default; redis only when env set** | tests hermetic; no Redis required to build |
| Q6 | Cache key includes `version`? | **key = `tenantconfig:<tenant_id>`; version inside the raw config** | the resolver can't know the version before a read. In-process freshness is guaranteed by the generation fence (§5.3 M3); **cross-process** a remote reader that began before a remote `Invalidate` can still repopulate the key (the fence is per-process), so the **60s TTL is the cross-process bound** — acceptable while single-instance; a broker/pub-sub invalidation is the deferred upgrade (§1.2) |
| — | ~~confirm D4-A as the realization of "move to cmd/asmita middleware" — or choose D4-B (real middleware)~~ | **RESOLVED 2026-10-16 — user chose D4-A** (injected resolver in `cmd`; `017` §5.5 amended to "shared resolver in `cmd`", not a literal middleware) | M1 |

**Corrections applied from the `design-critic` REWORK round 1 (2026-10-16):**

| # | Severity | Finding | Resolution |
| --- | --- | --- | --- |
| B1 | blocker | No research pass behind the design | `docs/research/2026-10-16-technical-cache-seam-and-invalidation.md` written + cited (`R` F1–F7) |
| B2 | blocker | Caching a JSON-serialized `Effective` is type-lossy → **fail-open** (`time.Duration`/`[]string` degrade to `float64`/`[]any`; consumers' assertions fail → un-narrowed defaults) | Cache the **raw `contract.TenantConfig`** (`json.RawMessage` policies) and re-run `DecodePolicies`+`Resolve` on every read (§3, §5.3) |
| B3 | blocker | "Invalidate after commit" is not implementable in `putTenantConfig` (it holds an open tx; commit is in `idempotent`) | `handlerFunc` gains an optional `post func()`; `idempotent` runs it after `tx.Commit`; `putTenantConfig` returns it conditioned on `changed` (§5.6) |
| M1 | major | D4-A keeps the *invocation* inside `mount`; it is not §5.5's literal "cmd middleware", and §3 showed a stage D4-A doesn't create | §4 D4-A caveat added; `017` §5.5 to be amended same-change if D4-A approved; D4-B offered as the letter-faithful option; **user to confirm** |
| M2 | major | 018 silently replaces `017` §5.5's typed `Cache` interface + `(tenant_id,version)` key | Denominated here + §4 D1 note; parent amended same-change |
| M3 | major | Delete-on-write alone is racy (set-after-delete repopulates stale) | Generation fence in the resolver (§5.3) + TTL backstop |
| M4 | major | "Cache errors read through" contradicts `017` §5.5's literal fail-closed wording | Denominated as an explicit interpretation; parent §5.5 amended same-change (§5.3) |
| M5 | major | `libs/cache` is a 4-method seam outside `libs/spi` — a STRUCTURE §3/§4 deviation | Denominated as a generic infra cache, not a domain SPI (§5.1) |
| M6 | major | Single-flight asserted but undesigned; `x/sync` absent | Mechanism pinned (`singleflight.Group` at the resolver) + dep added (§5.1) |
| M7 | major | Test plan not buildable as stated (no injection seam; write/read tenant mismatch) | §9 rewritten with the harness wiring + single-tenant setup |
| m1 | minor | `Resolve` walkthrough missing | §5.3 `build` replays the `mount.go:89–128` steps |
| m2 | minor | `init()` registration contradicts explicit-wiring | §5.2 explicit `Register()` |
| m3 | minor | `MustRegister` undefined; `Entry` unused | Removed; `ErrDuplicate`/`ErrUnknown` defined |
| m4 | minor | `TENANT_CONFIG_CACHE_TTL` default + env table + `go.work`/layout docs missing | §5.5 + §1.1 (same-change docs list) |
| m5 | minor | "mount no longer imports `directory/contract`" is false (needs `TenantResolver`) | §5.4 corrected: mount keeps `TenantResolver` |
| m6 | minor | "M3.2 reuses the same seam (no new dep)" over-claimed | §6 denominated (seam shared, key/value differ) |
| m7 | minor | Priority/scope decision not logged | §Why "Scope decision" + this row |
| m8 | minor | `Close()` caller / no janitor unstated | §5.1 (no janitor) + §5.4 (`defer c.Close()`) |

**Corrections applied from the `design-critic` REWORK round 2 (2026-10-16):**

| # | Severity | Finding | Resolution |
| --- | --- | --- | --- |
| B1 | blocker | §3 pipeline diagram still showed a distinct `[config resolution resolver]` stage between router and handler that **D4-A does not create** (D4-A keeps the invocation in the module that resolved the tenant) | §3 redrawn to the D4-A shape (tenant resolution → injected `ResolveEffective` → `WithEffective` → handler reads ctx) with an explicit note; D4-B remains the alternative that *would* add that stage (§4) |
| B2 | blocker | Generation-fence sketch was TOCTOU/underspecified (the earlier prose said "captures `g := r.gen[id]`" with no lock discipline; `gen` map read/written inconsistently) | §5.3 gives the full `Resolver` struct (`mu sync.RWMutex`, `gen map[string]uint64`) + `genOf` under `RLock`, `Invalidate` under `Lock`, and a check-and-`Set` performed **under `mu`** so `Invalidate` cannot interleave; §9 test 7 unchanged |
| B3 | blocker | `build` was described as "verbatim from `mount.resolveEffective`" but omitted `capKeys` (unexported), `eff.TenantID`/`eff.Region`, and `profiles==nil` | §5.3 now gives the full `build` body: `profiles`-nil → `errProfilesUnwired`, `profile` unknown → error, `DecodePolicies`, `Stored{…}`, `Resolve`, then `eff.TenantID`/`eff.Region` set on **both** paths; `capKeys` + `errProfilesUnwired` **move** to `confres` and are removed from `mount`; stage logging preserved |
| M1 | major | `R` F4 (JSON-lossiness) asserted without a concrete, testable example | §3 now gives the concrete fail-open (`jws_algs []string`→`[]any`; `fips-140-3` loses narrowing to `defaultJWSAlgs`) tied to §9 test 3 |
| M2 | major | Handler list + `Deps` hook wiring + `Invalidate` ctx not enumerated | §5.6 enumerates all 11 mut handlers, the `Deps.OnConfigChange(ctx, id)` field + `wireDirectory` wiring; `post func(context.Context)` so cache I/O is not bound to a cancelled request ctx |
| M3 | major | 017 §5.5 amendment left as "interpretation" | §8 gives the **exact replacement text** for both the `Cache` interface/key and the fail-closed sentence |
| M4 | major | STRUCTURE.md edit unspecified | §8 gives the **exact** §1 (layout), §4/§5 (generic seam not in `libs/spi`), §5 (deps) and env-table edits |
| m1 | minor | Q6 cross-process bound not stated | §8 Q6 now states the fence is per-process and the **60s TTL is the cross-process bound** (broker deferred) |
| m2 | minor | Redis import mechanism vague | §5.4/§5.6: a `cmd/asmita` file imports `plugins/cache-redis` and calls `Register()` only in the `provider=="redis"` branch |
| m3 | minor | `Invalidate`/`OnConfigChange`/`post` ctx inconsistent | unified on `context.Context` (§5.3/§5.6/§6), `WithoutCancel` applied inside `Invalidate` |
| m4 | minor | `golang.org/x/sync` justification | §1.1 + §8 STRUCTURE §5 line |

**Corrections applied from the `design-critic` REWORK round 3 (2026-10-16):** the round-2 corrections
introduced/left factual errors, now fixed — `M1` handler count **10** not 11 (`router.go`); `M2` stage
logging defined at the failure sites (`resolve`/`build`) and the wrapper no longer double-logs; `M3`
the `resolve` block no longer **shadows** `tc` (`tc2` + assignment — the `:=` would fail-close every
first-after-miss request); `M4` the shared singleflight load runs on `context.WithoutCancel`+timeout
(`loadTimeout`), not the caller's ctx; `M5` `deps.go`→`handler.go` + the exact `AdminConfig`/
`wireDirectory`/`AdminRoutes` plumbing; `M6` the `017` amendment extended to Q7/§5.7/§9#6 + the
three-case list; minors m1–m7 (compose filename `compose.yaml`; `envOr`/`envDuration`; `key(tenantID)`;
`gen` growth wording; memory-vs-redis default; `x/sync` indirect→direct; `plugins/` in the §1 tree;
rollback wording).

**Corrections applied from the `design-critic` round 4 (2026-10-16): APPROVED WITH CHANGES** — `B1`
the deleted `mount` method was nil-safe for an unwired seam and the replacement panicked the
deny-closed path (`TestAuthnFailClosedWithoutConfig`, `authn_integration_test.go:640`) ⇒ nil-guard
restored at the call site + the test file listed in §1.1; `M1` `build` had no `ctx` and no `logWarn`
⇒ it now takes `ctx` and logs `profiles`/`profile <name>`/`decode`/`resolve` at the failure sites
(no double-log); `M2` `OnConfigChange` closure panicked when nil (existing harness
`tenantconfig_integration_test.go:88`) ⇒ `!= nil` guard; minors m1–m5 (`key()` helper defined + used
everywhere; `envDuration` wording; `cache-delete` logging; exact `main.go`/`authn.go` insertion
points; TTL-jitter noted as optional).

**Exact parent/doc amendments to make same-change if this design is approved** (so the change is
unambiguous, not an "interpretation" — round-2 M3/M4, extended round-3 M6):

`017` §5.5 — replace the `Cache` interface sketch (typed `Get(tenantID,version)/Put/Invalidate`) and
the `(tenant_id, version)` key with:
> The cache stores the **raw `contract.TenantConfig`** under key `"tenantconfig:"+tenant_id`. The
> `Cache` seam is the byte-oriented `libs/cache` (`Get/Set/Delete/Close`); the resolver re-runs
> `DecodePolicies` + `Resolve` on every read so the profile bound is always re-applied.

`017` §5.5 — replace the fail-closed sentence **and its three-case list** (cases (a)/(b)/(c), where (a)
currently says values "may fall back to the secure defaults") with:
> A **cache** read/write failure degrades to the authoritative `ConfigReader` read (never a wrong
> value, only an uncached one). Fail-closed applies only to the **authoritative** path: a
> `ConfigReader.Effective` error, an unknown persisted profile, a policy decode error, or a `Resolve`
> error ⇒ no `Effective` (consumers fall back to their projection and deny if absent). This replaces
> the earlier (a)/(b)/(c) fallback list — there is no "secure default" fallback for a config-coercion
> failure; the only fallback is the consumer's own projection, which denies when absent.

`017` §8 Q7 — rewrite the answer "TTL cache keyed `(tenant_id,version)`" to
"TTL cache keyed `tenantconfig:<tenant_id>`, value = raw `TenantConfig`, delete-on-write".

`017` §5.7 — replace the clause "so `(tenant_id,version)` cache keys and M6 diffs stay meaningful" with
"so M6 diffs stay meaningful" (the key no longer carries `version`).

`017` §9 test 6 — replace the assertion "`(tenant_id,version)` cache key is stable" with
"cache key `tenantconfig:<tenant_id>` is stable across reads; a write changes the resolved `Effective`".

`STRUCTURE.md` §1 layout — add `libs/cache/` (generic infra seam, stdlib-only) and `plugins/cache-redis/`
(the `plugins/` tree itself is currently absent from the §1 sketch and should be added); §5 inventory —
add `github.com/redis/go-redis/v9` (BSD-2, first external cache provider; SDK isolated in the plugin)
and promote `golang.org/x/sync` (singleflight) to direct in `cmd/asmita`; §4/§5 note that a
**generic infrastructure seam may live in its own `libs/<name>`** (not `libs/spi`), which stays for
domain integration points; §env table — add `TENANT_CONFIG_CACHE_{PROVIDER,URL,TTL}`.

### 9. Test plan (enumerated) — design-critic M7

**Injection seam.** `confres.New(reader, reg, profiles, cache, ttl, loadTimeout, log)` is built in the test; a
**counting wrapper** `type countingReader struct{ n int; inner directorycontract.ConfigReader }`
implements `ConfigReader` and increments `n` on `Effective`. The test injects `res.Resolve` into
`authn.Deps.ResolveEffective` exactly as `cmd` does — the authn integration harness already constructs
`authn.OPRoutes(cfg, deps)` directly, so no production wiring is required to observe read counts.

**Unit — `libs/cache` (`libs/cache/cache_test.go`), memory provider:**
1. `Set`→`Get` round-trips bytes; `found=false` on miss; `Get` after TTL expiry ⇒ `found=false`;
   `Delete` present removes; `Delete` absent is a no-op (`nil` error); concurrent `Set`/`Get` is
   race-clean (`go test -race`).

**Unit — `cmd/asmita/internal/confres` (`confres/resolver_test.go`), fake reader + memory cache:**
2. Hit path avoids the reader: prime the cache, call `Resolve` twice ⇒ `countingReader.n` unchanged;
   both calls return an `Effective` with the **profile bound applied**.
3. **B2 regression:** a `fips-140-3` tenant whose stored `jws_algs` narrow to `{RS256,ES256}` — after a
   cache round-trip the returned `Effective.Policies["authn.token.jws_algs"]` is still `[]string{…}`
   (asserted via a type assertion that would fail on a `[]any`), i.e. the round-trip is lossless and the
   profile narrowing survives. This is the test that fails against the old "cache the `Effective`" design.
4. Miss path: `countingReader.n` increments once; the raw `contract.TenantConfig` is stored (assert the
   cached bytes unmarshal to a `TenantConfig`, not an `Effective`).
5. **M4 (cache-error read-through):** a fake `Cache` whose `Get` returns an error ⇒ `Resolve` still
   returns a correct `Effective` (from the reader) and `ok=true`; a fake whose `Get` succeeds but
   `Set` errors ⇒ still `ok=true` (set failure logged, ignored).
6. **Fail-closed:** reader error / unknown profile / decode error / `Resolve` error ⇒ `ok=false`, no
   value; each stage `warn`-logged with `tenant_id` + `stage`.
7. **M3 (generation fence):** start a load (blocking fake reader), call `Invalidate` while the load is
   in flight, release it ⇒ the stale `Set` is **skipped** (the key stays deleted); a subsequent `Resolve`
   reads the reader again.

**Integration (`-tags=integration`) — one tenant for both paths (M7):** seed a tenant and use **its**
ID for the admin config write (`httpapi.Config.TenantID`) **and** its slug for authn resolution, so the
write→read assertion is same-tenant (the `G1` harness seeds a tenant; align both to it rather than the
`DIRECTORY_TENANT_ID` default):
8. `PUT /admin/v1/tenant-config` (with `Idempotency-Key`) → `GET` a token-subject authn path twice ⇒
   `countingReader.n` advanced by **one** for the two reads, and the resolved `Effective` reflects the
   profile bound (`memory` provider).
9. **Invalidation:** after (8), `PUT` a *changed* config → the next authn request sees the new
   `Effective` (delete-on-write), not the stale one.
10. **No-op:** a repeated identical write does **not** call `Invalidate` (`OnConfigChange` spy records
    zero calls); pairs with `G1` `TestTenantConfigNoOpWriteHTTP`.
11. **Redis-backed (gated on `TENANT_CONFIG_CACHE_URL`):** the same first-read + invalidation asserts
    pass through `plugins/cache-redis`; `Close` releases the client (subprocess/`redis-cli` check).
12. **Fail-closed end-to-end:** a reader error at the HTTP layer ⇒ the authn request proceeds to the
    projection fallback (or denies if absent), never a permissive default.

### 10. Verify commands & rollback
- `make check` (fmt/vet/lint/boundary/unit) green; boundary acknowledges the new `libs/cache` +
  `plugins/cache-redis` modules (`boundary OK (13 workspace modules)`).
- `make test-integration` green (memory provider; Redis case when `TENANT_CONFIG_CACHE_URL` set).
- `TENANT_CONFIG_CACHE_PROVIDER=redis TENANT_CONFIG_CACHE_URL=redis://localhost:6379 make test-integration`
  green (Redis-backed path) with the compose `redis` service up.
- **Rollback:** revert `cmd` wiring to `mount`'s direct resolution (the `G1` state — restore
  `mount.resolveEffective`/`capKeys`/`errProfilesUnwired`), revert `handlerFunc`/`idempotent` to the
  2-value return and drop `AdminConfig.OnConfigChange` + the `httpapi.Deps.OnConfigChange` field,
  delete `cmd/asmita/internal/confres`, and remove the `libs/cache` + `plugins/cache-redis` modules
  (their import is only in `confres` + the `cmd` composition root, never in `mount`/`authn`), plus the
  `redis` compose service; **no schema change**. The `directory` config surface is untouched
  semantically (`OnConfigChange` is an optional hook).

#### 10.1 Verification record (2026-10-16)

**Implementation critic** (`implementation-critic`, generator ≠ evaluator): **REWORK** — 1
blocker + 1 major + 4 minor. Blocker = the §9 enumerated integration proofs (#8/#9/#11/#12)
were not built. Applied in-scope: added `cmd/asmita/confres_integration_test.go`
(`TestTenantConfigCacheReadCountAndInvalidation` memory + `TestTenantConfigCacheRedisBacked`
redis-gated + `TestAuthnFailClosedOnReaderError`); committed `plugins/cache-redis/go.sum` and
bumped `go-redis` to the design-cited `v9.21.0`; enforced a `TENANT_CONFIG_CACHE_TTL` floor
(`< 1s` ⇒ default `60s`) in `wireConfRes`; copy-on-`Set` + read-only-`Get` contract on
`libs/cache`. No finding changed the approved design.

**Green (exit 0):**

| Command | Result |
| --- | --- |
| `make check` | `boundary OK (13 workspace modules)`; all 13 modules build/vet/lint/unit green |
| `make test-integration` (memory) | `ok … /cmd/asmita 3.600s`; all modules green |
| `TENANT_CONFIG_CACHE_PROVIDER=redis TENANT_CONFIG_CACHE_URL=redis://localhost:6379 make test-integration` | `ok … /cmd/asmita 3.720s`; all modules green (compose `asmita-dev-redis-1` healthy) |

New proofs green: two authn reads ⇒ `countingReader` advanced by **one** (cache hit on the
second); a changed write invalidates and the next authn read reloads the new `Effective`; the
same asserts pass through `plugins/cache-redis`; a reader error denies (no permissive default).
Reconciles `017` §13's `make check` + `make test-integration` green claim (accurate).

### 11. Self-grill (round 1, dependency-first)

**§0 extensiveness.** Why-preamble present (problem/value/criticality, task id placeholder). Scope,
options (D1–D4), detailed design, enumerated tests, rollback given. A fresh implementer can build the
seam + provider from §5.1/§5.2; the `cmd` wiring from §5.3/§5.4.

**Findings applied this round:**
- **S1 (correctness).** The first draft made *any* resolver failure `ok=false`, which would have
  denied on a Redis blip. Corrected: **cache errors read through** to the authoritative `ConfigReader`
  (§5.3); fail-closed applies **only** to the authoritative path. A cache is an optimization, never a
  source of truth.
- **S2 (ordering).** Invalidation must run **after** commit, else a rolled-back write evicts a valid
  entry (a correctness hole, not just churn). §5.6 now pins the call site.
- **S3 (boundaries).** Confirmed `libs/cache` is stdlib-only and the Redis SDK is confined to
  `plugins/cache-redis` (§2, D2-A); `directory` gains only a hook *type*, not a cache dep (§5.6).
- **S4 (Q6 reasoning).** The key omits `version` because the resolver cannot know the current version
  before a read; delete-on-write + TTL provide freshness (§8 Q6).

**Alternatives considered and rejected:** D1-B (typed cache — not reusable), D2-B (vendor dep in
`libs`), D3-B (pub/sub before multi-instance), D4-B (export `internal/issuer` — most churn),
D4-C (keep in mount — user rejected).

**Breaks at 10x:** cache stampede on miss → single-flight at the resolver (noted §5.1); Redis as a
shared dependency → health check + read-through degradation (§5.3), never a hard dependency.

**Leftover unknowns → §8:** D4-A realisation confirmation (Q, open).

### 12. Independent critic verdict
**Round 1 (`design-critic`, 2026-10-16): REWORK.** 3 blockers (B1 no research; B2 type-lossy `Effective`
cache → fail-open; B3 post-commit hook not implementable at the stated call site) + 7 majors
(M1 D4-A ≠ literal §5.5 middleware; M2 silently replaces the `017` §5.5 `Cache` interface/key;
M3 delete-on-write race; M4 cache-error vs fail-closed wording; M5 seam placement; M6 single-flight
undesigned; M7 test plan not buildable) + 8 minors. **All applied** — see the correction table in §8.
The research report `docs/research/2026-10-16-technical-cache-seam-and-invalidation.md` (B1) is cited as
`R` throughout. B2/B3 were structural (the design was not buildable / would have shipped a fail-open
cache); the doc now caches the raw `contract.TenantConfig` and fixes the hook mechanism.

**Round 2 (`design-critic`, 2026-10-16): REWORK.** The direction (raw-config cache + post-commit
hook + generation fence) was confirmed sound, but precision gaps remained: **B1** §3 diagram
contradicted the D4-A realisation (showed a middleware stage D4-A does not create); **B2** the
generation-fence sketch was TOCTOU/underspecified for concurrent `gen` map access; **B3** the
`build` move was incomplete vs `mount.resolveEffective` (`capKeys`, `TenantID`/`Region`,
`profiles==nil`); plus majors M1 (`R` F4 example), M2 (handler/hook/ctx enumeration), M3 (exact 017
amendment text), M4 (exact STRUCTURE edit) and minors m1–m4. **All applied** — see the round-2 table
in §8.

**Round 3 (`design-critic`, 2026-10-16): REWORK.** Direction confirmed sound (raw-config cache +
post-commit hook + generation fence all verified against the code), but the round-2 *corrections*
carried factual/correctness errors: **M1** claimed "11 mutation handlers" when there are **10**
(`router.go`); **M2** asserted stage logging "exactly as `mount.logResolve`" while the shown code had
none and the recovery mechanism was undefined; **M3** the `resolve` block **shadowed** `tc`
(`tc, err :=` inside the `if` → the zero `TenantConfig` reaches `build` on every miss); **M4** the
shared singleflight load was bound to the first caller's request ctx (contradicting the cited `R` F3);
**M5** referenced a nonexistent `deps.go` and never enumerated the `AdminConfig`/`wireDirectory`
plumbing; **M6** left three live `(tenant_id,version)` references in `017` (Q7/§5.7/§9#6) plus the
three-case list stale; minors m1–m7. **All applied** — see the round-3 note in §8.

**Round 4 (`design-critic`, 2026-10-16): APPROVED WITH CHANGES.** Direction confirmed sound; all
round-3 fixes verified except one gap. Remaining (all bounded, applied): **B1** the §5.4 call-site
replacement deleted the old nil-safe guard — an unwired seam (`wireConfig=false`) would **panic** the
deny-closed path (`authn_integration_test.go:640` `TestAuthnFailClosedWithoutConfig`) instead of
denying → nil-guard restored + test file added to same-change; **M1** round-3 "stage logging at the
failure sites" had not actually landed in `build` (no `ctx`, no calls) → `build` now takes `ctx` and
logs `profiles`/`profile <name>`/`decode`/`resolve`, no double-log; **M2** `OnConfigChange` closure
panicked when the hook was nil (existing `tenantconfig_integration_test.go:88` harness) → `!= nil`
guard; minors m1–m5 (`key` helper defined + used; `envDuration` wording; `cache-delete` logging;
exact `main.go`/`authn.go` insertion points; TTL-jitter note). No blockers remained after these.

**Verdict after round-4 corrections:** all round-4 items (B1, M1, M2, m1–m5) are applied; the round-3
items remain verified. **The design is ready for the user's review** — no blockers, no open questions
(the user confirmed **D4-A** 2026-10-16, §4/§8). `Status` stays `DRAFT` until the user approves it.

### 13. Approval record
| Date | Who | Decision | Evidence |
| --- | --- | --- | --- |
| 2026-10-16 | opencode | DRAFT created to capture the user's cache + resolution decisions | this doc; 017 §8 rows 7–8 |
| 2026-10-16 | **user** | Q1/Q2/Q3 answered (generic lib + Redis plugin + TTL/delete); **Q4 = move resolution to a `cmd/asmita` middleware** | 017 §13; this doc §8 |
| 2026-10-16 | opencode | `design-critic` round 1 → REWORK; B1–B3 + M1–M7 + minors applied; research report written | §8, §12; `docs/research/2026-10-16-…` |
| 2026-10-16 | opencode | `design-critic` round 2 → REWORK (new B1–B3 + M1–M4 + m1–m4); all applied | §8 round-2 table, §12 |
| 2026-10-16 | opencode | `design-critic` round 3 → REWORK (M1–M6 + m1–m7, all factual/correctness); all applied | §8 round-3 note, §12 |
| 2026-10-16 | opencode | `design-critic` round 4 → APPROVED WITH CHANGES (B1 nil-seam panic; M1 build stage logging; M2 nil hook guard; m1–m5); all applied | §8 round-4 note, §12 |
| 2026-10-16 | **user** | **D4-A confirmed** (injected resolver in `cmd/asmita`; `017` §5.5 amended to "shared resolver in `cmd`", not a literal middleware). No open questions remain; design ready for approval. | §8 Q-row, §4 D4; HTML companion |
| 2026-10-16 | **user** | **Design `018` APPROVED** — approval given in chat ("approved"); Status set to `APPROVED` on the user's instruction. Build may start. | this record |
| — | **user** | **(open)** (1) confirm D4-A (injected resolver in `cmd`, amend 017 §5.5) or choose D4-B (real middleware); (2) approve before code | |
