# 036b — Check seam + default PG-backed PDP (M3.2)

- **Status**: `APPROVED` 2026-12-08 (user approval after 2 grill rounds — self + independent `design-critic` — and all §8 questions answered at their recommended options; authorizes the **M3.2 build only**)
- **Task**: M3.2 (`MILESTONES.md` row 3.2, GH #87) — *Depends*: M3.1 ✓ (`036a` `APPROVED` + `[x]`) →
  *Done when*: **all checks deny on timeout; cache invalidation test**
- **Umbrella**: [`036-authorization.md`](036-authorization.md) (SD1–SD7, §5 seam sketch) ·
  **ADR**: [`006-authzen-check-seam.md`](../../decisions/006-authzen-check-seam.md)
- **Research**: [`2026-12-07-technical-pdp-check-seam.md`](../../research/2026-12-07-technical-pdp-check-seam.md)
  (this design's evidence; the `036` umbrella deliberately deferred evaluation SQL, check-time
  membership resolution, cache mechanics, and timeout values to this sub-design)
- **Sub-design of**: `036` (split decided before grilling, per AGENTS — critic reviews this doc, not a monolith)

## 0. Why

### 0.1 Problem statement

M3.1 shipped the permission catalog (tables, seed, CRUD, `policy_version`), but nothing yet
answers the only question that matters at request time: **may this principal perform this action
on this resource?** The `Check` seam, its default relational PDP, the decision cache, and the
deny-on-timeout posture do not exist. Without them M3.3's gateway PEP has nothing to call, M3.5's
decision audit has no decision to record, and the Part 4 proof gate — *"PDP-down ⇒ denied shown
live"* — is undemonstrable. The umbrella (`036` §5) fixed the contract *shape* (`Check(ctx,
principal, action, resource) → Decision`, deny inside the seam, cache keyed by `policy_version`)
but explicitly deferred the implementation questions to this sub-design: how a check evaluates in
SQL, how group-derived grants resolve at check time, what TTL/stampede posture the cache takes,
and what timeout turns a slow PDP into a deny.

### 0.2 Value

`036b` makes the authorization decision path real: one tenant-scoped evaluation over the M3.1
catalog, consuming directory group memberships through a sealed seam at check time, behind a
version-locked TTL cache, denying (never erroring, never failing open) on timeout and on any
internal failure. It retires the PDP-down risk (the Part 4 proof gate) and unblocks the three
dependent tasks (M3.3 PEP #88, M3.4 visibility #89, M3.5 decision audit #90).

### 0.3 Criticality & priority

**High blast radius if wrong**: a check path that fails open, or a cache that survives a policy
bump, is a **security defect**, not a performance bug — it silently grants revoked access. The
task is the *Depends*-root of M3.3–M3.5 (three blocked issues), so it is next by the milestone's
own ordering. Priority & scope check (AGENTS §): **class = product** (an authorization decision
capability the PEP and audit consume — not infra/DX); **required by the Part 4 proof gate**
("PDP-down ⇒ denied") ⇒ **now**; blast radius real *now* (every admin data path will route
through it in M3.3); no later milestone owns it (M6.3 measures latency, does not build the PDP);
no overlap. Decision: **now** — this design.

---

## 1. Scope

**In (M3.2)**:

1. `modules/authz/contract` — `Principal`/`Resource`/`Decision`/`Checker` (verbatim from `036` §5)
   + registry (`Register`/`SetDefault`/`Default`).
2. Default PG-backed PDP (`internal/pdp`): tenant-scoped evaluation SQL over `036a`'s tables,
   deny-always on timeout/any internal failure, local `Reason` vocabulary.
3. Check-time **membership seam**: new sealed `directory/contract` reader + directory impl +
   root constructor (group ids + principal-active state resolved per check).
4. Decision cache inside the default PDP: `libs/cache` seam, key includes `policy_version`
   (SD7), TTL-bounded, both outcomes cacheable, errors never cached, in-module singleflight.
5. `cmd/asmita` wiring: env-only config (`AUTHZ_CHECK_*`), cache lifecycle, registry
   registration — checker registered **regardless of `DIRECTORY_TENANT_ID`** (it is
   tenant-from-ctx, not dev-tenant-bound).
6. Tests: unit (U-series) + integration (I-series) proving **Done-when**:
   *all checks deny on timeout* and *cache invalidation*.

**Out (deferred, recorded in §7)**: PEP enforcement (M3.3/`036c`) · decision audit rows
(M3.5/`036e`) · attribute visibility (M3.4/`036d`) · `CheckBatch` (AuthZEN §6, YAGNI per `036` §5)
· instance-level (resource-ID) ACLs · nested groups (no schema edge exists) · Redis decision
cache provider (SD7: registerable later) · remote AuthZEN PDP adapter (ADR 006 §1).

**No migration**: every read targets tables + indexes `036a` `000001` already created (§3.2);
rules-digest rule 8 (idempotent SQL — numbering = `AGENTS.md` rules digest, which this doc
uses throughout) is therefore N/A — nothing to write.

## 2. Inherited constraints (fixed by `036`/ADR 006; not re-litigated here)

| # | Constraint | Source |
|---|---|---|
| I1 | `Check(ctx, principal, action, resource) (Decision, error)`; `Decision{Allow, Reason, PolicyVersion}`; **deny inside the seam**; error only for caller misuse (empty args) even then PEP denies | `036` §5, SD6, ADR 006 D1 |
| I2 | Cache keyed `(tenant, principal, action, resource, policyVersion)`; **invalidate by key mismatch, never scan**; TTL-bounded; behind `libs/cache` | SD7, ADR 006 D3 |
| I3 | Registry = narrow interface + `Register`/`SetDefault`/`Default`; core never hard-codes the PDP | rules-digest rule 5 (SPI), `036` §5 (`Register`/`Default`), `libs/spi` precedent (`SetDefault`) |
| I4 | Flat roles; **no events** (`authz.v1.*` reserved, SD3); **no decision audit yet** (M3.5/`036e` owns `authz.decision.*`) | SD3/SD4 |
| I5 | One owner per store: `authz` never reads `directory` tables — membership arrives through a **sealed consumer-defined contract** | rules-digest rule 2, `036a` §3.8 precedent |
| I6 | Tenant context only from verified session/token, **never request input**; every read RLS-scoped via `tenancy.Begin` with explicit `tenant_id` (double scoping) | rule 4, `036a` C4 |
| I7 | Deny-always (no fail-open path exists anywhere in the seam) | ADR 006 D2 |
| I8 | Small-libs: stdlib-first; any new dep justified in `STRUCTURE.md` §5 same change | rule 6 |

---

## 3. Design

### 3.1 Package layout (files created / modified)

**Created**:

| File | Contents |
|---|---|
| `modules/authz/contract/check.go` | `Principal`, `Resource`, `Decision`, `Checker` (verbatim `036` §5) |
| `modules/authz/contract/registry.go` | `Factory`, `Register`, `SetDefault`, `Default`, `DefaultChecker` |
| `modules/authz/internal/pdp/pdp.go` | `PDP` struct + `Check` orchestration (§3.6) |
| `modules/authz/internal/pdp/key.go` | cache key build/encode + `Decision` value codec |
| `modules/authz/internal/pdp/flight.go` | in-module singleflight primitive (§3.8, Q3) |
| `modules/authz/internal/pdp/pdp_test.go` | U1–U20 unit tests (fake `Store`/`Members`/`Cache`) |
| `modules/authz/internal/pdp/pdp_integration_test.go` | I1–I9 (`//go:build integration`) |
| `modules/authz/contract/registry_test.go` | U21 registry tests (white-box: save/restore `current` + memo, `libs/spi` `publisher_test.go` precedent) |
| `modules/authz/checker.go` | root: `CheckerConfig`, `CheckerDeps`, `NewPGChecker` (§3.9) |
| `modules/directory/contract/membership.go` | sealed `MembershipReader` + `MembershipState` (§3.4) |
| `modules/directory/internal/memberships/memberships.go` | directory impl (one RLS-scoped query) |
| `modules/directory/internal/memberships/membership_test.go` | seam unit tests (malformed/empty id) |
| `modules/directory/internal/memberships/membership_integration_test.go` | real-seam SQL proofs (`//go:build integration`) |
| `modules/directory/membership.go` | root constructor `NewMembershipReader(pool)` |
| `libs/tenancy/context.go` | `WithTenant(ctx, Tenant)` / `TenantFrom(ctx) (Tenant, bool)` ctx helpers (Q1) |
| `libs/tenancy/context_test.go` | ctx helper tests |

**Modified**:

| File | Change |
|---|---|
| `modules/authz/internal/catalog/store.go` | add `Granted(...)` eval read (§3.5) — all authz SQL stays in one package |
| `cmd/asmita/authz.go` | add `wireAuthzChecker(...)` (§3.9) |
| `cmd/asmita/main.go` | call `wireAuthzChecker` after `wireConfRes`; defer cache close |
| `cmd/asmita/authz_integration_test.go` | add I10 (checker wiring) + I12 (live seam E2E) |
| `libs/cache/cache.go` + `libs/cache/memory.go` + `libs/cache/memory_test.go` | **only if Q6=a**: optional `Config.MaxEntries` field (`cache.go`) + expired-first eviction on `Set` in the memory provider (default `0` = current behaviour) |
| `docs/STRUCTURE.md` | env-inventory rows for `AUTHZ_CHECK_*` (§3.8) |
| `modules/authz/README.md` | Check seam + PDP + cache section |
| `modules/directory/README.md` | `MembershipReader` seam row |
| `036-authorization.md` | §6 task-map row → link `036b` (§5 already says "implementation = `036b`") |

**Not modified**: migrations (none); **`modules/authz/go.mod`** — importing `libs/cache` needs
no require: `go.work` resolves in-repo modules (verified at grill: `go list -deps ./...` in
`modules/authz` already returns `libs/tenancy` with no require in its go.mod, and M3.1 is
green on that basis — `modules/authn`'s require+replace pair is its own tidy hygiene, not a
build requirement); `libs/cache` (unless Q6 picks the bound option — then `cache.go` + `memory.go` +
`memory_test.go` join Modified); `libs/spi`; ADR 006 (its five decisions are *implemented*
here, unchanged); `036a`.

### 3.2 Contract (verbatim — `036` §5 is the source of truth)

```go
// modules/authz/contract/check.go — the only cross-module surface of the PDP.
package contract

import "context"

type Principal struct{ Type, ID string } // AuthZEN subject {type,id}; e.g. {"user", uuid}
type Resource  struct{ Type, ID string } // Type from the catalog's resource column

type Decision struct {
    Allow         bool   // false on deny AND on any internal failure (deny-always, I7)
    Reason        string // local only — never leaves the process (not on the wire)
    PolicyVersion int64  // catalog version this decision was computed against (SD2)
}

type Checker interface {
    // Check answers one AuthZEN-shaped evaluation. It NEVER returns a non-nil
    // error for a deny; an error is reserved for caller misuse (empty args),
    // and even then the PEP treats it as deny.
    Check(ctx context.Context, principal Principal, action string, resource Resource) (Decision, error)
}
```

```go
// modules/authz/contract/registry.go
package contract

// Factory builds a Checker. cmd closes over its wired deps (pool, membership
// seam, cache, config). Default invokes the default factory at most once per
// name: the first result (value or error) is memoised, so every consumer
// shares one Checker and one decision cache — a factory that rebuilds per call
// would reset singleflight state and split the cache. Register/SetDefault/Default
// are guarded by one sync.Mutex (the registry + memo maps are read/written
// under it; Default double-checks the memo under the lock before invoking the
// factory, so concurrent first calls still invoke it exactly once).
type Factory func() (Checker, error)

// DefaultChecker is the shipped default (the relational PG PDP; ADR 006 D2).
const DefaultChecker = "postgres"

// Register adds a named implementation. Registering a name twice is an error
// (fail loudly on ambiguity — libs/spi precedent).
func Register(name string, f Factory) error

// SetDefault makes the named implementation the active one (must be registered).
func SetDefault(name string) error

// Default returns the default Checker, invoking + memoising its factory.
// Unregistered ⇒ error (PEP denies — I7).
func Default() (Checker, error)
```

> **B1 (registry shape)** — `036` §5 literally says `Register(name, factory)`; implemented as
> above with **per-name memoisation**. Alternative: `libs/spi`-style instance registration
> (`Register(name, Checker)`). Chosen factory-with-memo because the umbrella wording is fixed
> and a future adapter (remote AuthZEN, ADR 006 §1) may need fallible lazy construction;
> memoisation restores the instance semantics where it matters (shared cache + flight state).
> `current = DefaultChecker` pre-set, mirroring `spi.current = DefaultPublisher`.

### 3.3 Tenant source for `Check` (Q1 — user question)

SD6 fixes the signature: no tenant parameter. The tenant must arrive on `ctx` (rule 4: verified
session/token, never request input).

- **(a) — RECOMMENDED**: new ctx helpers in `libs/tenancy`:
  `func WithTenant(ctx context.Context, t Tenant) context.Context` and
  `func TenantFrom(ctx context.Context) (Tenant, bool)` (unexported key type, mirroring
  `libs/tenantconfig/context.go`). Missing ⇒ `(zero, false)` ⇒ PDP denies reason
  `tenant_missing`. `authn/internal/issuer.WithTenant` already stores a `tenancy.Tenant`
  (plus slug) in an authn-internal key — left untouched (different concern: issuer slug);
  it *could* delegate to the new helpers later (recorded, not done — minimal diff).
- (b) tenant field on `Principal` — deviates from AuthZEN subject shape (ADR 006 wire compat).
- (c) per-tenant Checker bound at construction — breaks M3.3's gateway PEP, which serves many
  tenants per process (path-mode `/t/{tenant}` precedent in authn).

M3.3's PEP middleware will call `tenancy.WithTenant` after resolving the tenant; M3.2's tests
call it directly. `MembershipReader` and the eval keep taking `tenantID` as an explicit
parameter (seams never read ambient ctx tenant — `036a` C4 posture); only `Check` itself reads
ctx, then passes `t.ID` down.

### 3.4 Membership seam (directory side)

```go
// modules/directory/contract/membership.go — sealed: directory is the sole implementer.
package contract

// MembershipState is the check-time view of one tenant user (036b §3.4).
type MembershipState struct {
    Active   bool     // user exists AND status = 'active'
    GroupIDs []string // ACTIVE memberships of LIVE groups (tombstoned groups excluded); always empty when !Active
}

type MembershipReader interface {
    // State resolves the tenant's user in ONE round trip. Unknown id, malformed
    // id, or status != 'active' ⇒ {Active:false}, nil error — missing means
    // "unknown OR not active" (PrincipalReader convention; callers MUST deny).
    // A non-nil error is an infrastructure failure (PDP maps it to pdp_unavailable).
    State(ctx context.Context, tenantID, userID string) (MembershipState, error)
}
```

**Impl** (`internal/memberships`, root ctor `directory.NewMembershipReader(pool)` — mirrors
`NewPrincipalReader`): defensive guards **before any DB call** — `tenantID == ""` OR
`uuid.Parse(userID)` failure (malformed ⇒
`MembershipState{Active:false}, nil error` — `principals.parseIDs` precedent; an empty
tenant id short-circuits the same way so the seam unit test's *empty tenant id ⇒ same,
never a panic* holds without a pool), then one query
on a `tenancy.Begin` tx (RLS GUCs + explicit `tenant_id`):

```sql
SELECT u.status = 'active' AS active,
       m.group_id::text    AS group_id
  FROM directory.users u
  LEFT JOIN directory.memberships m
         ON m.tenant_id = u.tenant_id
        AND m.user_id   = u.id
        AND m.status    = 'active'
        AND EXISTS (SELECT 1
                      FROM directory.groups g
                     WHERE g.tenant_id = m.tenant_id
                       AND g.id        = m.group_id
                       AND g.status    = 'active')
 WHERE u.tenant_id = $1
   AND u.id        = $2
```

- **The `groups` EXISTS is a post-build amendment (F2=a, user-answered 2026-12-09)**: group
  delete is a soft-delete that touches only `groups.status='deleted'` — memberships stay
  `active` (`000002:44-45` allows `active|revoked` only) and `role_group_assignments` rows
  persist with no cross-schema cascade (`httpapi/groups.go` `DeleteGroup` ⇒
  `UpdateGroup{Status:"deleted"}`). Without the predicate the seam hands tombstoned group ids
  to the PDP, whose grants then survive the tombstone **unboundedly** — no `policy_version`
  bump ever keys them out, breaking Q4's "directory-side changes stop granting ≤30s"
  objective (the same hole B2 names for *users*, applied to groups). The predicate lives in
  the seam (one round trip, directory owns both tables, rule 2). Alternatives: (i) seam-side
  `status='active'` EXISTS (**chosen** — one predicate + one integration case, deny-closed,
  group-delete semantics untouched); (ii) `DeleteGroup` revokes memberships in the same tx
  (bigger blast radius, loses restore-with-memberships, directory M1-scope change, needs its
  own audit/outbox consideration); (iii) accept as a known limitation (leaves a live
  authorization-correctness gap for M3.3's PEP). Rejected: (ii) over-reach for M3.2, (iii)
  unbounded staleness.
- **0 rows** ⇒ unknown user ⇒ `{Active:false}` (never an error).
- **Rows with NULL `group_id`** ⇒ active user, no live groups (no membership matched the ON
  predicate — none at all, or only tombstoned/revoked ones).
- **`!Active` ⇒ `GroupIDs` must be `nil`** (contract invariant): a disabled user may retain
  active membership rows — the impl discards them when `active = false` so the PDP never
  evaluates a disabled user's groups.
- Index coverage: `users` PK on `id` (tenant filter is residual + RLS);
  `ix_memberships_tenant_user (tenant_id, user_id)` + partial
  `ux_memberships_active ... WHERE status='active'` cover the join (M1.2 DDL).
- **Why Active in the seam (B2)**: a disabled/deleted user may retain assignment rows
  (validate-on-write prevents orphans at *grant* time, not *disable* time). Deny-closed ⇒ the
  PDP must know. Alternatives: (i) seam returns Active+groups in one query (chosen — one round
  trip, one owner); (ii) groups-only seam + PDP relies on session-layer containment (B10
  disables revoke sessions) — weaker, two layers must both be right; (iii) two seam methods —
  two round trips. Chosen (i).
- **One hop by construction**: `memberships` has no group↔group edge, so "user's active groups"
  is the full closure today; the seam widens later behind the same signature if a hierarchy
  arrives (research §2).

### 3.5 Evaluation (authz side) — one tenant-scoped `EXISTS`

Lives on `catalog.Store` (B3: **all authz SQL in one package**; alternatives: SQL inside
`internal/pdp` — splits schema knowledge across packages; separate reader type — second owner
of the same tables). Signature:

```go
// EvalResult is the outcome of one catalog evaluation.
type EvalResult struct {
    Known   bool // a permission row exists for the action (else unknown_action)
    Granted bool // an assignment path exists (meaningless when !Known)
}

// Granted evaluates whether the tenant user holds the named permission.
// userID must be a parsed uuid (PDP parses first); groupIDs may be empty.
// Own tx via tenancy.Begin (`036a` §3.5 read pattern — `PolicyVersion`
// precedent); RLS + explicit tenant_id (I6).
func (s *Store) Granted(ctx context.Context, t tenancy.Tenant, action string,
    userID uuid.UUID, groupIDs []uuid.UUID) (EvalResult, error)
```

Verbatim SQL (single statement; the action name matches **case-insensitively** via
`lower(name) = lower($2)` — this is exactly the predicate `resolvePermission` uses on the
write path (`store.go:768`), and it is the expression-index predicate of
`ux_permissions_tenant_name (tenant_id, lower(name))`; an exact `name = $2` would both miss
that index **and** disagree with the write path — an admin creating `User.Read` then checking
`user.read` would deny a granted permission):

```sql
WITH perm AS (
    SELECT id
      FROM authz.permissions
     WHERE tenant_id = $1
       AND lower(name) = lower($2)
)
SELECT EXISTS (SELECT 1 FROM perm) AS known,
       COALESCE((
           SELECT EXISTS (
               SELECT 1
                 FROM perm p
                 JOIN authz.role_permissions rp
                   ON rp.tenant_id    = $1
                  AND rp.permission_id = p.id
                WHERE EXISTS (
                          SELECT 1 FROM authz.role_user_assignments rua
                           WHERE rua.tenant_id = rp.tenant_id
                             AND rua.role_id   = rp.role_id
                             AND rua.user_id   = $3
                      )
                   OR EXISTS (
                          SELECT 1 FROM authz.role_group_assignments rga
                           WHERE rga.tenant_id = rp.tenant_id
                             AND rga.role_id   = rp.role_id
                             AND rga.group_id  = ANY($4::uuid[])
                      )
           )
       ), false) AS granted
```

- Params: `$1` tenant text · `$2` action · `$3` `uuid.UUID` · `$4` `[]uuid.UUID` (empty ⇒
  `ANY('{}')` matches nothing; **nil** — the no-groups case the seam can return — encodes as
  `NULL`, so the predicate is `ANY(NULL)` ⇒ `NULL` ⇒ false; both encodings close the group
  path and leave the direct path unaffected — same result either way).
- Index path: `ux_permissions_tenant_name` → `ix_role_permissions_permission
  (tenant_id, permission_id)` → `role_user_assignments_pkey (tenant_id, role_id, user_id)` /
  `role_group_assignments_pkey (tenant_id, role_id, group_id)` — all `000001` indexes; **no
  new index, no migration**.
- **B4 — `known` vs `granted`**: one extra bool from the same CTE distinguishes
  `unknown_action` (PEP misconfiguration signal — route names a permission that does not exist)
  from `no_matching_grant` (legitimate deny). Alternative: fold both into `no_matching_grant`
  (one fewer reason, but M3.5's audit then cannot tell a wiring bug from a policy deny). Chosen:
  keep both — cost is the CTE, which the grant EXISTS needed anyway.
- **B5 — resource handling**: evaluation is **action-only** in v1 (flat RBAC has no
  instance-level scope; `Resource.ID` never consulted). `Resource` still enters the cache key
  per SD7, so instance-scope work later does not redesign keys. Alternative (validate
  `resource.Type == perm.Resource` when both non-empty) deferred — no consumer passes a
  contradictory resource yet, and a deny reason for it would be dead vocabulary (rules-digest
  rule 6: no speculative code).

### 3.6 PDP orchestration (`internal/pdp`)

```go
type Config struct {
    Timeout  time.Duration // per-check deadline (Q2; env AUTHZ_CHECK_TIMEOUT)
    CacheTTL time.Duration // decision TTL   (Q4; env AUTHZ_CHECK_CACHE_TTL)
}

// Store is the PDP's narrow view of the catalog — the consumer-side seam over
// `*catalog.Store` (which the root `NewPGChecker` constructs with pool+audit;
// the PDP never sees the AuditRecorder, so B7's dep concern is solved by
// indirection rather than by duplicating SQL). Unit tests fake this interface;
// integration tests pass the real `*catalog.Store`.
type Store interface {
    // PolicyVersion returns the tenant's authz.policy_state.version
    // (ErrNoRows ⇒ 0, nil; own tx via tenancy.Begin).
    PolicyVersion(ctx context.Context, t tenancy.Tenant) (int64, error)
    // Granted is the evaluation read (§3.5).
    Granted(ctx context.Context, t tenancy.Tenant, action string,
        userID uuid.UUID, groupIDs []uuid.UUID) (EvalResult, error)
}

type Deps struct {
    Store   Store                             // narrow catalog seam (above)
    Members directorycontract.MembershipReader // sealed seam (§3.4)
    Cache   cache.Cache                       // libs/cache instance (cmd opens, owns lifecycle)
    Log     *slog.Logger
}
func New(cfg Config, deps Deps) *PDP // *PDP satisfies contract.Checker
```

**`Check` algorithm** (every early-exit returns `Decision{Allow:false, Reason:...}` with
`nil` error, per I1 — except step 1):

1. **Misuse**: empty `principal.ID` or empty `action` ⇒
   `return Decision{Allow:false, Reason:"invalid_args"}, errMisuse` (the *only* non-nil error,
   package-level `var errMisuse = errors.New("authz: empty principal id or action")` in
   `pdp.go`; PEP treats it as deny per I1; message carries no values — no PII in errors).
   Non-`"user"` `principal.Type` ⇒ deny
   `unsupported_principal` (B6: v1 supports user principals only; alternative — also
   `group` principals evaluating group-assignment rows directly — no consumer passes one;
   deny-closed). `userID, err := uuid.Parse(principal.ID)` — malformed ⇒ deny
   `unknown_principal` (no DB call); the parsed `userID` feeds steps 6a/6b.
2. **Tenant**: `tenancy.TenantFrom(ctx)` missing ⇒ deny `tenant_missing` (no DB call).
3. **Deadline**: `ctx, cancel := context.WithTimeout(ctx, cfg.Timeout); defer cancel()` —
   wraps *everything* below (version read, cache get, flight wait, membership, eval).
   Then **`ctx.Err() != nil` ⇒ deny `pdp_timeout` immediately — no Store call, no cache
   call, no flight** (a parent ctx already cancelled/expired at entry must deny before any
   collaborator is touched; this is what makes U9's *no DB call* assertion writable — an
   already-cancelled parent would otherwise reach `Store.PolicyVersion`, where a fake
   *would* count the call).
4. **Version**: `deps.Store.PolicyVersion(ctx, t)` (B7 **revised in grill** — the PDP reads
   the cache-*key* protocol version through the narrow `Store` seam rather than owning a
   duplicate `SELECT`: the original B7 concern was dragging an `AuditRecorder` into `Deps`,
   which interface indirection solves — `NewPGChecker` constructs the audited
   `*catalog.Store` and passes only the two-method view in; the SQL stays in one package
   with the rest of the catalog reads). `0` (unseeded tenant, `ErrNoRows` mapped inside the
   store) is a normal key component — a later seed bumps to `1`, orphaning `0`-keys by
   mismatch (SD7; `036a` §3.4 version-0 note). Any error ⇒ deny `pdp_unavailable`;
   `ctx` deadline ⇒ deny `pdp_timeout`.
5. **Cache get**: `key = encodeKey(...)` (§3.7); `Cache.Get` ⇒ hit ⇒ decode; decode failure
   **or** `PolicyVersion != version` ⇒ treat as miss (never fail a check on a corrupt entry);
   `Get` error ⇒ log **tenant + err only (never the key — it embeds the principal id)** +
   treat as miss (**cache failure never denies** — the eval is the
   source of truth; a dead cache degrades to always-evaluate, never to deny).
6. **Miss ⇒ singleflight** on `key` (§3.8): leader runs, waiters wait with `select` on
   `done`/`ctx.Done()` (waiter deadline ⇒ deny `pdp_timeout`; leader keeps computing).
   Inside the flight:
   a. `Members.State(ctx, t.ID, principal.ID)` — error ⇒ deny `pdp_unavailable` (**not cached**);
      `!Active` ⇒ deny `unknown_principal` (cacheable — version-locked; directory-side
      staleness bounded by TTL, Q4 framing). Parse each returned `GroupID` with `uuid.Parse`
      (seam contract returns DB text; malformed ⇒ deny `pdp_unavailable`, **not cached** —
      a corrupt group id must not silently drop a grant path *or* crash the check).
   b. `deps.Store.Granted(ctx, t, action, userID, groupIDs)` — error ⇒ deny `pdp_unavailable`
      (**not cached**); map `EvalResult` → `granted` / `unknown_action` /
      `no_matching_grant`.
   c. Build `Decision{Allow, Reason, PolicyVersion: version}`.
   d. `Cache.Set(key, encode(decision), cfg.CacheTTL)` — Set error ⇒ log only; the
      Decision still returns.
7. Return the (leader's) Decision, `nil`.

**Deny-reason vocabulary** (local only; feeds M3.5 — `036e` maps these to audit reasons):

| Reason | Cause | Cached? |
|---|---|---|
| `granted` | allow | **yes** |
| `no_matching_grant` | permission exists, no assignment path | **yes** |
| `unknown_action` | no permission row for `action` | **yes** |
| `unknown_principal` | user unknown / not active / malformed id | **yes** (TTL-bounded vs directory) |
| `unsupported_principal` | `principal.Type != "user"` | no (caller bug, ctx-shaped) |
| `tenant_missing` | no tenant on ctx | no |
| `invalid_args` | empty action/principal ID (+ non-nil error) | no |
| `pdp_timeout` | per-check deadline exceeded (any step) | **never** (OPA rule) |
| `pdp_unavailable` | store or membership infrastructure error (**not** cache-get — those are treated as miss, never deny) | **never** (OPA rule) |

**Errors/timeouts are never cached** (OPA `pendingGet`: "errors are not cached; the pending
entry is simply removed") — a transient failure must not pin a deny for the TTL window.

**B8 — timeout classification**: any `errors.Is(err, context.DeadlineExceeded)` (or
`ctx.Err() != nil` after a step) ⇒ `pdp_timeout`; every other error ⇒ `pdp_unavailable`. Both
are `nil`-error denies (I1/I7).

**Transactions/concurrency**: one tx per DB read (`tenancy.Begin`, GUCs die at commit —
recycled conns never carry tenant state). No tx is held across the cache get or a flight wait
(waiters holding txs while a leader computes would exhaust the pool — the version read commits
*before* the cache lookup). `PDP` is safe for concurrent use: the flight map is mutex-guarded,
`cache.Cache` is concurrent-safe by contract, store calls are per-tx. Per-check PG cost:
**hit = 1 tx** (version), **miss = 3 tx** (version + membership + eval) + cache ops.

### 3.7 Cache key & value (SD7, verbatim)

```go
// key.go — unambiguous composite; JSON array of strings (deterministic order,
// no delimiter-collision with arbitrary Resource.ID values).
// ["authz.dec", version, tenantID, principal.Type, principal.ID, action,
//  resource.Type, resource.ID]
key, _ := json.Marshal([]string{"authz.dec", strconv.FormatInt(version, 10),
    t.ID, principal.Type, principal.ID, action, resource.Type, resource.ID})

// value = JSON-encoded Decision (Allow/Reason/PolicyVersion) — opaque bytes to
// libs/cache; callers own serialisation (cache.go doc).
```

`key` is a `[]byte` from `json.Marshal`, while `cache.Cache.Get/Set` take a `string`
(`cache.go` seam) — the PDP converts at the seam (`Cache.Get(ctx, string(key))`,
`Cache.Set(ctx, string(key), ...)`); one conversion, no re-encoding ambiguity.

A bump changes `version` ⇒ every prior key is unreachable (**never scanned**, SD7) and ages
out by TTL *only if re-read* — see Q6 (memory provider has no janitor).

### 3.8 singleflight (Q3 — user question) & stampede posture

- **(a) — RECOMMENDED**: in-module ~40-line primitive (`flight.go`): `map[string]*call` +
  `sync.Mutex`, `call{done chan struct{}, dec Decision}`; leader computes, waiters share the
  leader's Decision (including error-denies — shared but **not cached**); entry removed on
  completion (OPA `pendingGet` semantics). Small-libs default (rule 6), zero new deps.
- (b) `golang.org/x/sync/singleflight` as a **direct** dep — already *indirect* in
  `modules/authz/go.mod` (via puddle), so zero new modules in the graph, but needs a
  `STRUCTURE.md` §5 justification row; battle-tested vs ~40 lines to test ourselves.
- (c) none in v1 — one indexed `EXISTS` is cheap; but a `policy_version` bump changes *every*
  key simultaneously, producing exactly the stampede the research flags (OPA `pendingGet`),
  at the worst moment. Rejected.

Why it matters: without it, N concurrent identical misses ⇒ N identical membership+eval
round trips right after every catalog mutation.

### 3.9 Wiring (`cmd/asmita`)

```go
// modules/authz/checker.go (root) — the cmd-facing constructors, verbatim:
type CheckerConfig struct {
    Timeout  time.Duration // per-check deadline (Q2)
    CacheTTL time.Duration // decision TTL      (Q4)
}
type CheckerDeps struct {
    TenantPool *pgxpool.Pool                   // RLS tenant pool (builds the catalog store)
    Audit      auditcontract.AuditRecorder     // into catalog.NewStore; PDP never sees it (B7)
    Log        *slog.Logger
    Members    directorycontract.MembershipReader
    Cache      cache.Cache
}

// NewPGChecker builds the default relational PDP: it constructs
// catalog.NewStore(deps.TenantPool, deps.Audit, deps.Log) + pdp.New(cfg,
// pdp.Deps{Store: store, Members: deps.Members, Cache: deps.Cache, Log: deps.Log})
// and returns the contract.Checker. cmd never imports internal/ (Go `internal/`
// visibility; NewPrincipalReader precedent).
func NewPGChecker(cfg CheckerConfig, deps CheckerDeps) contract.Checker
```

```go
// cmd/asmita/authz.go — added alongside wireAuthz. NOT gated on DIRECTORY_TENANT_ID
// (that env scopes the dev-admin *routes*; the checker is tenant-from-ctx).
// Opens the decision cache (confres pattern), builds the PDP, registers it.
// Returns the cache so the caller owns its lifecycle (wireConfRes precedent).
//
// IMPORT ALIAS: this file already imports gateway/contract as `contract`
// (authz.go:12), so modules/authz/contract MUST be aliased — as written below
// the presented wiring compiles (grill-2 F1).
func wireAuthzChecker(ctx context.Context, log *slog.Logger, tenantPool *pgxpool.Pool,
    auditStore *audit.Store) (cache.Cache, error) {
    timeout := envDuration("AUTHZ_CHECK_TIMEOUT", 100*time.Millisecond) // Q2
    ttl     := envDuration("AUTHZ_CHECK_CACHE_TTL", 30*time.Second)     // Q4
    // Clamp: ttl <= 0 would make the memory provider store entries that NEVER
    // expire (memory.go: expiresAt stays 0) — silently breaking Q4's
    // directory-staleness bound. Deny-closed default back to 30s.
    if ttl <= 0 { ttl = 30 * time.Second }
    if timeout <= 0 { timeout = 100 * time.Millisecond }
    provider := envOr("AUTHZ_CHECK_CACHE_PROVIDER", "memory")           // B9
    // B9 must register the selected provider itself: wireConfRes only
    // registers redis when TENANT_CONFIG_CACHE_PROVIDER=redis (confres.go:37-41),
    // so AUTHZ_CHECK_CACHE_PROVIDER=redis alone would otherwise boot-fatal at
    // cache.Open (grill-2 F5). ErrDuplicate = wireConfRes already registered it.
    if provider == rediscache.Name {
        if err := rediscache.Register(); err != nil && !errors.Is(err, cache.ErrDuplicate) {
            return nil, fmt.Errorf("authz check cache: register redis: %w", err)
        }
    }
    // Clamp: max <= 0 would silently disable the Q6=a bound (memory.go only
    // enforces max > 0) — same footgun class as the TTL clamp above (B12).
    maxEntries := envInt("AUTHZ_CHECK_CACHE_MAX", 10000)
    if maxEntries <= 0 { maxEntries = 10000 }
    c, err := cache.Open(ctx, provider, cache.Config{
        URL:        envOr("AUTHZ_CHECK_CACHE_URL", ""), // redis only (redis.go:27)
        DefaultTTL: ttl,
        MaxEntries: maxEntries, // Q6=a: bound orphaned version-keys
        Log:        log,
    })
    if err != nil { return nil, fmt.Errorf("authz check cache: %w", err) }
    chk := authz.NewPGChecker(authz.CheckerConfig{Timeout: timeout, CacheTTL: ttl},
        authz.CheckerDeps{TenantPool: tenantPool, Audit: auditStore, Log: log,
            Members: directory.NewMembershipReader(tenantPool), Cache: c})
    if err := authzcontract.Register(authzcontract.DefaultChecker,
            func() (authzcontract.Checker, error) { return chk, nil }); err != nil {
        _ = c.Close(); return nil, err
    }
    return c, nil
}
```

New imports for this block: `errors`, `fmt`, `time`, `rediscache "github.com/VinodAtwal/Asmita/plugins/cache-redis"`,
`authzcontract "github.com/VinodAtwal/Asmita/modules/authz/contract"` (the alias — never bare `contract`,
which stays bound to `gateway/contract`). `cache`, `authz`, `directory` are already imported or added normally.

`main.go` (after `wireConfRes`, ~line 158):

```go
chkCache, err := wireAuthzChecker(ctx, log, tenantPool, auditStore)
if err != nil { log.Error("authz checker wiring failed", "err", err); os.Exit(1) }
defer func() { _ = chkCache.Close() }()
```

- **B9 — provider env**: `AUTHZ_CHECK_CACHE_PROVIDER` mirrors `TENANT_CONFIG_CACHE_PROVIDER`
  (1 line, established pattern, SD7 explicitly anticipates a later Redis default).
  `wireAuthzChecker` registers the redis provider itself when selected, mirroring
  `confres.go:37-41` (`ErrDuplicate` tolerated — `wireConfRes` may already have
  registered it), and reads `AUTHZ_CHECK_CACHE_URL` for the redis dial URL
  (`redis.go:27` `goredis.ParseURL(cfg.URL)`); without both, `AUTHZ_CHECK_CACHE_PROVIDER=redis`
  would boot-fatal at `cache.Open` (grill-2 F5). Alternative: memory
  only, no env (rules-digest rule 6 purism) — rejected: the seam exists, the env is the repo's
  composition idiom, and multi-replica PEP (M5+) will need it.
- **B10 — `Deps.Audit`**: `catalog.NewStore(pool, audit, log)` requires an `AuditRecorder`;
  cmd passes the `auditStore` it already has. PDP only calls read methods (audit unused);
  passing the real recorder avoids a nil landmine if a mutation method is ever reached.
- **Env clamp (Round-1 F4)**: `ttl <= 0` / `timeout <= 0` are clamped back to the defaults in
  `wireAuthzChecker` — the memory provider treats `ttl <= 0` as *never expires*
  (`expiresAt` stays 0), which would silently void Q4's directory-staleness bound; a
  non-positive timeout would deny every check. Alternative: let operators opt into
  never-expire — rejected: a knob that voids a security bound by accident is a footgun;
  a Redis provider can be configured directly if unbounded entries are ever wanted.

**Environment variables** (env-only, rule 7; `STRUCTURE.md` env-inventory rows added same
change):

| Var | Purpose | Default |
|---|---|---|
| `AUTHZ_CHECK_TIMEOUT` | per-check deadline (`envDuration`) | `100ms` (Q2) |
| `AUTHZ_CHECK_CACHE_TTL` | decision-cache TTL (`envDuration`) | `30s` (Q4) |
| `AUTHZ_CHECK_CACHE_PROVIDER` | `libs/cache` provider name for decisions | `memory` (B9) |
| `AUTHZ_CHECK_CACHE_URL` | provider dial URL, redis only (`envOr`) | `""` (B9; ignored by memory) |
| `AUTHZ_CHECK_CACHE_MAX` | `MaxEntries` bound on the memory provider (Q6=a); `<= 0` clamped back to the default (build critic F5) | `10000` (Q6) |

### 3.10 Defaults summary (option sets live in §8)

| Knob | Value | Set by |
|---|---|---|
| Timeout | `100ms` | Q2 (env-overridable) |
| TTL | `30s` | Q4 (env-overridable) |
| singleflight | in-module primitive | Q3 |
| Cache outcomes | allow **and** deny | Q5 |
| Cache bound | see Q6 | Q6 |
| Principal types | `user` only | B6 |
| Resource in eval | ignored (key only) | B5 |
| Registry | factory + per-name memo | B1 |
| Version read | via narrow `Store.PolicyVersion` seam | B7 (revised at grill) |

---

## 4. Test plan (enumerated — every assertion)

### Unit — `modules/authz/internal/pdp/pdp_test.go` (fakes for the `Store` + `Members` + `Cache` seams — no `Pool` in `Deps`, so every collaborator is fakeable)

| # | Assertion |
|---|---|
| U1 | Key build: identical inputs ⇒ byte-identical key; changing **each** of tenant/principal/action/resource/version ⇒ different key; `Resource.ID` containing `"`/`\`/unicode still yields a stable, distinct key (JSON codec) |
| U2 | Allow path: fake store `Granted=true` ⇒ `{true, "granted", v}` |
| U3 | Deny path: `Granted=false, Known=true` ⇒ `{false, "no_matching_grant", v}` |
| U4 | `Known=false` ⇒ `{false, "unknown_action", v}` |
| U5 | `Members.State → !Active` ⇒ `{false, "unknown_principal"}` **and `deps.Store.Granted` never called** |
| U6 | `principal.Type="service"` ⇒ `{false, "unsupported_principal"}`, no DB call |
| U7 | Empty action or empty principal ID ⇒ **non-nil error** matching `errMisuse` (`errors.Is`) + `{false, "invalid_args"}` (I1); error string contains no principal/action values (no PII) |
| U8 | **Timeout ⇒ deny (Done-when #1)** — table-driven over *every* step: fake blocks on `ctx.Done()` at (a) version read, (b) `Members.State`, (c) `deps.Store.Granted`, (d) flight wait (waiter ctx expires while leader blocks) ⇒ each returns `{false, "pdp_timeout"}` with **nil error** |
| U9 | Pre-cancelled parent ctx ⇒ `pdp_timeout` deny (no DB call) |
| U10 | Store error (non-ctx) ⇒ `{false, "pdp_unavailable"}`, nil error, **`Cache.Set` never called** |
| U11 | Members error ⇒ `{false, "pdp_unavailable"}`, **`deps.Store.Granted` never called**, not cached |
| U12 | Cache hit: second identical Check ⇒ same Decision, **`deps.Store.Granted` call count unchanged** |
| U13 | **Cache invalidation (Done-when #2)**: fake version `1`+grant ⇒ allow; bump fake version to `2`+revoke ⇒ next Check **re-evaluates** (call count +1) and returns `{false, ..., PolicyVersion:2}` — no TTL wait involved |
| U14 | TTL expiry: tiny TTL + sleep ⇒ re-evaluates (call count +1) |
| U15 | Both outcomes cached: second identical **deny** does not re-call `deps.Store.Granted` (Q5) |
| U16 | Errors/timeouts never cached: after U10's deny, fix the fake ⇒ next Check evaluates and allows |
| U17 | Corrupt cache value ⇒ treated as miss (re-evaluates), check still succeeds |
| U18 | `Cache.Get` error ⇒ check still evaluates and returns the real Decision (cache failure ≠ deny) |
| U19 | Singleflight: N=8 concurrent identical Checks on a blocking fake ⇒ `deps.Store.Granted` called **once**; all 8 get the same Decision |
| U20 | Leader fails (`pdp_unavailable`) ⇒ waiters get the leader's deny; **nothing cached**; subsequent Check re-evaluates |
| U21 | Registry (lives in `modules/authz/contract/registry_test.go`, white-box — same-package save/restore of `current`+memo, `libs/spi` `publisher_test.go` precedent): duplicate `Register` ⇒ error; `Default()` before register ⇒ error; `SetDefault` unknown ⇒ error; factory invoked **once** across two `Default()` calls (memoisation); **N=8 concurrent `Default()` calls ⇒ factory invoked exactly once** (mutex/double-check proof); `Default()` returns the registered fake |

Unit — `libs/tenancy/context_test.go`: `TenantFrom(WithTenant(ctx,t))` round-trip; bare ctx ⇒
`(zero,false)`; values from two different parent contexts don't collide.

Unit — `modules/directory/internal/memberships/membership_test.go`: malformed id ⇒
`{Active:false}, nil error`; empty tenant id ⇒ same (never a panic).

### Integration — `//go:build integration` (real Postgres; env per MILESTONES test env)

**Seam faking (F3/boundary)**: `scripts/check-boundaries.sh` runs `go list -deps -test` — a
module test may import another module **only via its `contract` package**, never its root
(`036a` `fakePrincipals` precedent, `catalog_integration_test.go:33`). These authz tests
therefore wire a **fake `MembershipReader`**; the real query is proven directory-side (below)
and the live composition — real directory rows → real `MembershipReader` → real PDP — is proven
cmd-side (I12).

`modules/authz/internal/pdp/pdp_integration_test.go` (I1–I9; fake `Members`, real
`*catalog.Store`):

| # | Assertion |
|---|---|
| I1 | Seed (tenant, permission `user.read`, role+binding, direct user assignment) with fake `Members` returning `{Active:true}` ⇒ `Check` ⇒ `{true,"granted",v}` with `v = policy_state.version` |
| I2 | No assignment ⇒ `{false,"no_matching_grant"}` |
| I3 | **Group path**: fake `Members` returns group ids + a seeded `role_group_assignments` row ⇒ `{true,"granted"}` **and `Members.State` called on this check** (call-count ≥1 — the seam is consulted *at check time*, not captured at construction); real group SQL proven directory-side, full composition in I12 |
| I4 | **Cache invalidation E2E (Done-when #2)**: allow (warm cache) → revoke assignment via `store.UnassignUser` (bumps `policy_version` in-tx) → **immediate** deny with new `PolicyVersion` — no TTL sleep (proves version-keyed invalidation, not expiry) |
| I5 | Directory-side staleness bound: `Config{CacheTTL: 100ms}` (env parsing is I10's job) → warm allow → flip fake `Active=false` (models a directory-side disable — **no version bump**) ⇒ allow persists <100ms, then `{false,"unknown_principal"}` (documents the Q4/Q5a window as a test) |
| I6 | `unknown_action` for a never-seeded action name |
| I7 | **Timeout E2E (Done-when #1)**: `Timeout=1ns` (and separately a pre-cancelled ctx) ⇒ every Check ⇒ `{false,"pdp_timeout"}`, nil error, against the *real* store |
| I8 | Cross-tenant: permission seeded **in tenant A as well** (so `Known=true` there) while the identical role + binding + user assignment exist **only in tenant B** ⇒ tenant A's check ⇒ `{false,"no_matching_grant"}` — **not** `unknown_action`: B's role/assignment rows are invisible to A (RLS + explicit `tenant_id`); had the permission also been absent in A the reason would be `unknown_action` and the isolation proof would be weaker |
| I9 | Unseeded tenant: version `0` path works (deny **`unknown_action`** — no permission rows exist to be `Known`, `PolicyVersion:0`, cached under `0`-keys) |
| I10 | `cmd/asmita` wiring (`cmd/asmita/authz_integration_test.go`): **the single successful `wireAuthzChecker` call in the whole package** — the registry is process-global and a duplicate `Register` fails loudly. Structure: one test function that sets `t.Setenv("AUTHZ_CHECK_CACHE_TTL","100ms")` **at the top** (so the constructed checker carries a 100 ms TTL for I12) **and `t.Setenv("AUTHZ_CHECK_TIMEOUT","2s")`** (build decision D5: the live E2E runs up to 3 tx per miss — the shipped 100 ms default is a production latency budget, not a test constraint; the env knob is the sanctioned override) with two ordered subtests: (1) invalid `AUTHZ_CHECK_CACHE_PROVIDER` ⇒ wiring error (it fails at `cache.Open` **before** `Register`), then (2) valid wiring ⇒ registers `DefaultChecker`, `contract.Default()` non-nil. **No other test calls `wireAuthzChecker`.** |
| I11 | *(relocated — was here)* the `libs/cache` Q6=a bound is a **unit** test in `libs/cache/memory_test.go` (no PG): over-cap Sets evict expired-first and hold ≤ `MaxEntries` |
| I12 | **Live seam E2E (cmd, real directory + real PDP)**: seeded as I10's wiring test runs first in the same file (source order) — **no second `wireAuthzChecker` call; reuses `contract.Default()`**, which I10 constructed with `AUTHZ_CHECK_CACHE_TTL=100ms`. Seed directory user + group + active membership + authz permission/role/`role_group_assignments` ⇒ wired `contract.Default().Check` ⇒ `{true,"granted"}` through the **real** `MembershipReader` (catches a nil/mis-wired `Members`); then `UPDATE directory.users SET status='disabled'` ⇒ allow persists <TTL then `{false,"unknown_principal"}` (real disable → deny composition) |

`modules/directory/internal/memberships/membership_integration_test.go` (real SQL, no fake):
active user + 2 active + 1 revoked membership ⇒ `{true, [2 ids]}`; **tombstoned group
(`groups.status='deleted'`) with a still-active membership ⇒ its id excluded from
`GroupIDs`** (F2=a amendment, §3.4 — explicit subtest + the `[g1,g2]` want-list); disabled
user ⇒ `{false, []}` (contract invariant: `GroupIDs` empty when `!Active`); unknown id ⇒
`{false, []}`; cross-tenant user ⇒ `{false, []}` (RLS, with an own-tenant control proving
the row exists); empty tenant id ⇒ `{false, []}`.

**Done-when mapping**: #1 ⇒ **U8/U9 + I7** (all steps + E2E) · #2 ⇒ **U13/U14 + I4**
(unit + E2E, no-TTL-wait proof).

## 5. Same-change docs

1. `modules/authz/README.md` — Check seam, registry, PDP flow diagram, deny-reason table,
   `AUTHZ_CHECK_*` env rows.
2. `modules/directory/README.md` — `MembershipReader` contract row (interface inventory table).
3. `docs/STRUCTURE.md` — env-inventory rows (`AUTHZ_CHECK_TIMEOUT`/`_CACHE_TTL`/
   `_CACHE_PROVIDER`/`_CACHE_URL`); `§5` dep row for `libs/cache`→`authz` if §5 inventories module deps
   (verify at build); Q3(b) ⇒ x/sync §5 justification row **only if** that option is picked.
4. `036-authorization.md` §6 — task-map row links `036b` (implementation now exists).
5. `docs/research/2026-12-07-technical-pdp-check-seam.md` — linked from this doc's header
   (inbound link for `make docs-links`); `docs/index.md` needs no per-report entry (it indexes
   the *directory*, per G2 — verify at build; add only if the checker fails).
6. HTML sibling `036b-check-seam-pdp.html` — ad-hoc via `html-artifact` at presentation
   (AGENTS: every `docs/designs/**` doc gets one; no generator).
7. `MILESTONES.md` — row 3.2 tick + Status note **at close** (not with the design commit).

## 6. Rollback

No migration, no data, no event subjects. Revert the build commit; the registry simply has no
`postgres` factory ⇒ `contract.Default()` errors ⇒ any future PEP denies (nothing consumes it
until M3.3). `libs/tenancy` ctx helpers are additive. Env vars unused after revert. Cache is
in-process state only.

## 7. Dependencies & sequencing

Depends: **M3.1 ✓** (`036a` build closed). Blocks: **M3.3 (#88)**, **M3.4 (#89)**, **M3.5
(#90)** — all three *Depends* on 3.2. Research gate: ✓ (§header). Design gate: this doc,
2 grill rounds, then user approval. No cross-part dependency (Part 4 internal).

## 8. Open questions (one at a time in review; each carries its recommendation)

| # | Question | Options | Recommendation |
|---|---|---|---|
| **Q1** | Where does `Check` get the tenant (SD6 has no param)? | (a) new `libs/tenancy` ctx helpers `WithTenant`/`TenantFrom`, deny `tenant_missing` when absent; (b) tenant field on `Principal` (AuthZEN shape deviation); (c) per-tenant Checker instance at wiring. | **(a)** — rule 4 (verified-session carrier), `issuer.WithTenant` precedent generalised; (b) breaks wire compat; (c) breaks M3.3's multi-tenant gateway PEP. |
| **Q2** | Per-check deadline default? | (a) **`100ms`** env `AUTHZ_CHECK_TIMEOUT`; (b) `50ms`; (c) `200ms` (Envoy `ext_authz` remote default). | **(a)** — research §4: Envoy's 200ms brackets *remote* calls; our check is 1–3 local transactions — each `tenancy.Begin` runs two `set_config` statements, so a miss ≈ 3 tx ≈ 9 statements and a hit ≈ 1 tx ≈ 3 statements, all indexed and sub-ms locally; 100ms sits mid-bracket, env-tunable. No spec number exists (research §6). |
| **Q3** | Stampede control? | (a) **in-module ~40-line singleflight**; (b) `golang.org/x/sync/singleflight` direct dep (STRUCTURE §5 row); (c) none in v1. | **(a)** — small-libs default (rule 6); (b) is defensible (already indirect, zero new modules) but buys 40 lines of test surface we must write anyway; (c) misses exactly the post-bump stampede. |
| **Q4** | Decision-cache TTL? | (a) **`30s`** env `AUTHZ_CHECK_CACHE_TTL`; (b) `60s`; (c) request-scope only (no cross-request cache). | **(a)** — revocation-objective framing (research §3): *directory-side* membership/disable changes stop granting ≤30s (authz-side changes are **immediate** via the version key — Q5a: directory does not bump `policy_version`); (c) contradicts D007 Q5, which already chose a cache. |
| **Q5** | Cache allow, deny, or both? | (a) **both** under version-locked keys; (b) allow-only. | **(a)** — research §3 synthesis: a stale *deny* is fail-closed anyway; allow-only re-queries on every denied request (deny-heavy traffic ⇒ PG amplification). Errors/timeouts stay uncached either way. |
| **Q6** | Cache bound — `libs/cache` memory provider has **no janitor** (lazy expiry on access only), and version-keyed keys are *never re-read* after a bump ⇒ orphaned entries accumulate until restart (research §3 sizing gap). | (a) add optional `MaxEntries` + expired-first eviction on `Set` to `libs/cache` memory (default `0` = current unbounded ⇒ confres/authn unaffected; `AUTHZ_CHECK_CACHE_MAX`, default `10000`); (b) TTL-only + document the boundless assumption (OPA ships an LRU; Zitadel ships *no* cross-request cache); (c) authz-local bounded map bypassing `libs/cache` (violates SD7's single cache seam). | **(a)** — fixes the orphan leak for *every* memory-cache consumer with ~15 additive lines and a default that changes no existing behaviour; (b) leaks per bump × principal; (c) forks the seam. |
| **Q7** | Membership seam shape? | (a) **new sealed `directory/contract.MembershipReader`** with one `State(ctx,tenantID,userID) → {Active, GroupIDs}` round trip; (b) widen `PrincipalReader` with a groups method; (c) authz reads `directory` tables directly. | **(a)** — rule 2 + Cedar "membership is the IdP's" + `036a` §3.8 consumer-defined-seam precedent; check-path needs Active+groups atomically (B2) which the display-oriented `PrincipalReader` does not model; (c) is forbidden. |
| **Q8** | *(post-build, critic F2)* A soft-deleted group keeps granting: `DeleteGroup` only sets `groups.status='deleted'` (`httpapi/groups.go`), memberships stay `active`, and the §3.4 seam SQL never consults `directory.groups` ⇒ tombstoned groups' grants survive **unboundedly** (no version bump keys them out — breaks Q4's ≤30s objective). The build reproduced the approved SQL verbatim, so the fix changes the design. | (a) **seam SQL adds a `directory.groups ... status='active'` EXISTS** + one integration case; (b) `DeleteGroup` revokes memberships in the same tx (directory-side write change); (c) accept as a known limitation until M3.3. | **(a)** — one predicate in the one place that reads memberships for authz (rule 2, same schema), deny-closed, group-delete semantics untouched; (b) over-reach for M3.2 (blast radius, loses restore-with-memberships, own audit/outbox); (c) leaves a live authorization-correctness gap for the PEP to enforce. **Answered by the user 2026-12-09 = (a)**; §3.4/§4 amended accordingly. |

**Answered by the user 2026-12-08 — Q1–Q7 all = (a)** (ctx helpers · `100ms` · in-module
singleflight · `30s` TTL · both outcomes cached · `MaxEntries` bound · sealed
`MembershipReader`); no option deviated from its recommendation, so §3/§3.9/§3.10 defaults
stand as written. **Status → `APPROVED` flipped by the user 2026-12-08** (build authorized).

**Build decisions (alternatives recorded, not user questions)**: B1 registry factory+memo ·
B2 Active-in-seam · B3 SQL in `catalog.Store` · B4 `known`/`granted` split · B5 action-only
eval · B6 user principals only · B7 version read via the narrow `Store` seam (revised at
grill: raw-SQL-in-PDP duplicated catalog SQL and was un-fakeable for U8/U13; the original
`AuditRecorder` concern is solved by interface indirection — the audited concrete store is
built in `NewPGChecker`, pdp sees two methods) · B8 timeout classification ·
B9 provider env · B10 real `AuditRecorder` in deps · B11 cmd registers the factory directly
(`spi.Register` main.go:226 precedent; no `RegisterPGChecker` wrapper) · B12 env clamp
(`timeout <= 0` / `ttl <= 0` ⇒ defaults — TTL `0` would never expire in the memory provider,
voiding Q4's bound).

**Post-build implementation-critic (independent `implementation-critic`, 2026-12-09) —
verdict APPROVED WITH CHANGES; dispositions:**

- **F2 → Q8 (user-answered, option (a))**: the tombstoned-group grant hole above — §3.4/§4
  amended, seam SQL + integration case built.
- **F1 (applied)**: the `unknown_principal` deny was cached via `deny(...)` with
  `PolicyVersion: 0`, so the §3.6 read gate (`d.PolicyVersion == version`) dropped it on
  every re-read for tenants at version ≥1 — a written-but-dead entry (2 tx per re-check, no
  singleflight dedupe, bound occupied). Fixed: the cached deny now carries the key's
  `version`; regression added to U5 (two identical inactive-principal checks ⇒
  `Members.State` called once).
- **F5 (applied)**: `AUTHZ_CHECK_CACHE_MAX <= 0` silently disabled the Q6=a bound (memory
  provider only enforces `max > 0`) — clamped back to `10000` in `wireAuthzChecker`, same
  footgun class as B12.
- **F6 (applied)**: `ReasonUnsupportedPrinc` → `ReasonUnsupportedPrincipal` (naming).
- **F4 (accepted, not a defect)**: I5/I12's 100 ms TTL windows are timing-sensitive by
  construction (the §4 spec fixes `100ms` literally); realistic cost is milliseconds, so the
  tests stand as written rather than widening the window and deviating from §4.
- **F3 (docs)**: the §5 same-change docs + §10 verify record — tracked at close.

## 9. Grill record

### Round 1 — self-grill (`design-grill`, answers 1–17 + §2b probes P1–P6), 2026-12-07

**Answers 1–17**:

1. **Simplest version / deletions** — the milestone's exit criteria need exactly: contract +
   registry, one tenant-scoped eval, version-keyed TTL cache, deny-on-timeout, membership seam.
   Already cut (§1 Out): `CheckBatch`, instance ACLs, nested groups, Redis provider, remote
   adapter, decision audit. Deletable-but-kept with cost: singleflight (Q3c — post-bump
   stampede), cache bound (Q6 — orphaned keys). Scope is minimal; nothing further to delete
   without breaking Done-when or the group path M3.3 needs.
2. **Alternatives** — every decision carries ≥2 options with rejected-cost stated: Q1–Q7
   (§8), B1–B12 (§3 + build-decisions list). No single prescribed answer.
3. **10x break** — 10× throughput: hit path = 1 indexed PK tx (version), eval = 4 indexed
   joins; singleflight bounds the post-bump burst (§3.8). 10× tenants/principals: cache-key
   cardinality grows and orphaned post-bump keys accumulate in the unbounded memory provider
   → Q6 (`MaxEntries`) is the named answer; 10× roles per tenant widens the eval join but
   stays index-covered (§3.5 index path).
4. **Contracts** — events: **none** (SD3, `authz.v1.*` reserved); OpenAPI: **none** (Check is
   an in-process seam, not an edge); db: **none** (reads only, no migration).
5. **Immutability** — no writes at all; `audit_log`/`policy_state` untouched (bumps happen in
   M3.1 mutations, not here). Pass.
6. **tenant_id + region** — no new rows; every read carries explicit `tenant_id` **and** runs
   under `tenancy.Begin` GUCs (P1). `region` is not an authz RLS predicate (M1.1: RLS is
   tenant-scoped; residency is a directory concern) — consistent with `036a` and
   `principals.resolve`. Pass.
7. **PEP/PDP** — PEP is M3.3 (out of scope); the PDP denies on timeout **and** on every
   internal failure (B8, I7, constraint I7 deny-always); no fail-open path exists in §3.6.
   Pass.
8. **Secrets/PII** — no secrets; `Reason` strings are static (no values); `errMisuse` carries
   no values (§3.6 step 1); cache keys embed principal ids but live in-process only and are
   **never logged** (step 5: log tenant + err only — applied at grill); no PII in any error
   string. Pass.
9. **Another service's DB** — none; membership arrives via the sealed `MembershipReader`
   (rule 2, I5). Pass.
10. **Write + outbox** — no DB write in this task. N/A.
11. **go.mod layout** — one go.mod per module holds; `libs/cache` import needs **no** go.mod
    change (verified: workspace resolves `libs/tenancy` today with no require —
    `go list -deps ./...` in `modules/authz`). Pass (go.mod row removed from Modified).
12. **SPI seam** — `Checker` = interface + `Register`/`SetDefault`/`Default` + shipped default
    `DefaultChecker = "postgres"` (I3 ✓); **override proof = U21** (register a fake, `Default`
    returns it). `MembershipReader` is **explicitly sealed** (directory is the sole implementer
    — rule 2, reason recorded in §3.4/Q7). When-NOT-to-seam stated: singleflight is an
    in-module primitive, **not** a seam (one impl, no consumer choice — Q3 rationale); the
    decision cache sits behind the *existing* `libs/cache` seam rather than a new one. Pass.
13. **Deps** — no new external deps (stdlib + existing `uuid`/`pgx`; `libs/cache` in-repo;
    x/sync only if Q3=b, not recommended). Pass.
14. **Minimal diff** — 16 created / 8(+2) modified; dead members **removed** at grill rather
    than shipped (`EvalResult.Resource`, `RegisterPGChecker`, `Deps.Pool`); `flight.go`/`key.go`
    kept separate for targeted tests. Pass.
15. **Demo/verify** — §4 enumerates every assertion; §10 records `make check` +
    `make test-integration` + `make docs-links`; Done-when proofs = U8/I7 (timeout deny) and
    U13/I4 (cache invalidation); rollback = §6 (revert, registry has no factory ⇒ PEP denies).
    Pass.
16. **Milestone task** — M3.2, `MILESTONES.md` row 3.2, GH #87; *Depends* M3.1 ✓; *Done when*
    = the two proofs above. Pass.
17. **Extensiveness** — after the fixes below, the doc carries verbatim: contract + registry
    signatures, `Store`/`Config`/`Deps`, `CheckerConfig`/`CheckerDeps`/`NewPGChecker`,
    `wireAuthzChecker` + `main.go` call site, ctx helpers, `MembershipReader` + its SQL,
    the eval SQL + params + index path, cache key/value, the 7-step algorithm with every
    deny reason and cacheability, and U1–U21/I1–I12 assertions. Remaining implementation
    latitude is mechanical only (flight/map internals, fake scaffolding, seeding SQL follows
    the `cmd/asmita` precedent). No structural guess remains.

**§2b probes**:

- **P1 (tenancy/RLS trace) — PASS** (after F2): all three statements run under `tenancy.Begin`
  with explicit `tenant_id` — version via `store.PolicyVersion` (own tx, `store.go:333`),
  eval via `Granted` (own tx, §3.5), membership via `Members.State` (own tx, §3.4). None runs
  on a bare pool. *(Draft failure: the version read was PDP-owned raw SQL — moved onto the
  `Store` seam, which documents its own `tenancy.Begin`.)*
- **P2 (branch-equivalence) — PASS**: one eval SQL returns `known`+`granted` (no
  branch-dependent query count); `unknown_action` vs `no_matching_grant` differ only in a
  returned bool. Timing (1 tx unknown-principal vs 2 tx grant) is observable only to a caller
  that already knows the principal — `principal` comes from the verified session (rule 4) and
  `action` from route config, never attacker input. `Reason` never leaves the process; the
  recorded M3.3 constraint is that the PEP maps **all** denies to one uniform response.
- **P3 (error taxonomy) — PASS** (after F5): exactly one non-nil error, `errMisuse`, defined
  with a value-free message and pinned by U7 (`errors.Is` + no-values assertion);
  `pdp_timeout`/`pdp_unavailable` are nil-error denies; every infrastructure path resolves to
  deny (U10/U11/U16); cache-get errors are miss-not-deny (U18) and are logged without the key.
- **P4 (call sites / test feasibility) — PASS** (after F2/F3/F5): dead members dropped
  (`EvalResult.Resource`, `RegisterPGChecker`, `Deps.Pool`, `authz.DefaultCheckerName` →
  `contract.DefaultChecker`); `CheckerConfig`/`CheckerDeps`/`NewPGChecker` now verbatim
  (§3.9); `errMisuse` defined; U-series fakes are all interface-based (writable); I3/I5 use a
  fake `MembershipReader` (boundary: `go list -deps -test`, `036a` `fakePrincipals` precedent)
  with the real seam split to directory-side + cmd-side I12; U21 moved to
  `contract/registry_test.go` (white-box state save/restore); I11 relocated to
  `libs/cache/memory_test.go`.
- **P5 (read/write validation symmetry) — PASS** (after F1): the eval resolves the action
  name with `lower(name) = lower($2)` — byte-identical to the write path's
  `resolvePermission` (`store.go:768`) and to the `ux_permissions_tenant_name` expression
  index. *(Draft BLOCKER: exact `name = $2` both missed the index and disagreed with the
  write path — an admin-created `User.Read` would deny a `user.read` check.)*
- **P6 (reconciliation) — PASS** (after F6): Q6/Q7 refs corrected in §3.1/§3.7/§3.10/I11;
  version-0 citation corrected to `036a` §3.4; `B1 read pattern` → `036a` §3.5;
  `flight.go` ref §3.7 → §3.8; I9 reason corrected (`unseeded ⇒ unknown_action`, not
  `no_matching_grant`); manifest recounted (16/8+2 — now 8+3 after Round-2 F8 added `libs/cache/cache.go`); `unsupported_principal_type` →
  `unsupported_principal` (table match); `userID` parse now defined in step 1;
  `pdp_unavailable` cause no longer lists cache-get (those are miss-not-deny);
  `!Active ⇒ GroupIDs nil` invariant added to §3.4; B7 text + §3.10 row updated to the
  revised seam read; B11/B12 added.

**Findings**: 7 (1 BLOCKER, 3 MAJOR, 3 MINOR) — **all applied** before Round 2:

| # | Sev | Finding (evidence) | Disposition |
|---|---|---|---|
| F1 | **BLOCKER** (P5) | §3.5 eval SQL used exact `name = $2` while the index is `(tenant_id, lower(name))` and `resolvePermission` (`store.go:768`) resolves `lower(name) = lower($2)` — deny-on-case-mismatch + missed index | ✅ SQL + prose rewritten (§3.5) |
| F2 | **MAJOR** (P4/P1) | §3.6 `Deps` had no `Store` yet step 6b called `store.Granted`; U8/U13 un-writable against `*pgxpool.Pool`; version read was raw SQL (P1 risk, SQL duplication) | ✅ narrow `Store` interface (`PolicyVersion`+`Granted`), `Deps.Pool` dropped, B7 revised (§3.6, §3.10) |
| F3 | **MAJOR** (P4) | I3/I5/I10 implied a real `MembershipReader` inside `modules/authz` tests — forbidden by `check-boundaries.sh` (`go list -deps -test`; only `.../contract` importable) | ✅ fake-Members authz tests + directory-side real SQL + cmd-side live composition I12 (§4) |
| F4 | **MAJOR** (P4) | `AUTHZ_CHECK_CACHE_TTL=0` ⇒ memory provider never expires ⇒ Q4's directory-staleness bound silently voided | ✅ clamp `<=0` → defaults in `wireAuthzChecker` + B12 (§3.9) |
| F5 | MINOR (P4) | Dead/undefined members: `RegisterPGChecker`, `authz.DefaultCheckerName`, `EvalResult.Resource`, `errMisuse`; `CheckerConfig`/`CheckerDeps` not verbatim | ✅ all removed/defined/verbatim (§3.1, §3.5, §3.6, §3.9) |
| F6 | MINOR (P6) | Stale refs: Q6 called "Q7" ×3, `036a §3.8` for version-0 (actually §3.4), `B1 read pattern` wrong, `flight.go §3.7` (actually §3.8), I9 wrong reason, manifest counts | ✅ all corrected |
| F7 | MINOR | Coherence: `unsupported_principal_type` vs table's `unsupported_principal`; `userID` never defined; `pdp_unavailable` cause wrongly included cache-get; `!Active ⇒ GroupIDs nil` invariant unstated; cache-error log line could leak the key; go.mod row contradicted the no-require workspace evidence | ✅ all corrected (§3.4, §3.5, §3.6, §3.9, §3.1) |

**Verdict (Round 1)**: **APPROVED** (post-correction) — no open BLOCKER/MAJOR; the changed
parts were re-grilled in a targeted pass (re-read §3.4–§3.9 + §4 + §11 and re-ran P1/P4/P6
against the edits) and surfaced nothing new.

### Round 2 — independent `design-critic`

Run 2026-12-08 (subagent `design-critic`, fresh session — generator ≠ evaluator; it
verified every code claim against the repo). **Verdict: `APPROVED WITH CHANGES`** — no
BLOCKER; 14 findings (5 MAJOR, 4 MINOR, 5 NIT); **all 14 applied** before presentation.

**Probes**: P1 (tenancy/RLS trace) **PASS** · P2 (branch-equivalence) **PASS** ·
P3 (error taxonomy) **PASS** · P4 (call-site/test feasibility) **FAIL** (F1–F4, F6) ·
P5 (read/write symmetry) **PASS** · P6 (reconciliation) **minor FAIL** (F5, F7, F8, F13, F14).
**Answers 1–17**: all PASS except **17** (six mechanical improvise-bits — the F1–F5 class).

**Findings — all applied**:

| # | Sev | Finding (evidence) | Disposition |
|---|---|---|---|
| F1 | **MAJOR** (P4) | §3.9 snippet called `contract.Register` as if `modules/authz/contract` were importable bare — `cmd/asmita/authz.go:12` already binds `contract` to `gateway/contract` (used at `:19`/`:27`); presented wiring would not compile | ✅ snippet rewritten with `authzcontract` alias + new-imports note (§3.9) |
| F2 | **MAJOR** (P4) | I10 and I12 both required a *successful* `wireAuthzChecker` — duplicate `Register` fails loudly, so one of them was unwritable as written | ✅ I10 = the single successful wiring (TTL=100ms set at top; invalid-provider subtest first, fails before `Register`); I12 reuses `contract.Default()` in source order, no second wiring (§4) |
| F3 | **MAJOR** (P4) | I8 seeded permission+role+assignment *only* in B ⇒ tenant A would see `unknown_action` (no permission row in A), not `no_matching_grant` — the stated reason was unreachable and the RLS proof weaker | ✅ permission also seeded in A (role+assignment stay B-only) ⇒ `no_matching_grant` proves B's grant rows invisible while A's perm row is `Known` (§4) |
| F4 | **MAJOR** (P4) | U9 asserted *pre-cancelled ctx ⇒ deny with no DB call*, but the §3.6 algorithm's first collaborator touch (`Store.PolicyVersion`) happens with the cancelled ctx — a counting fake *would* see the call | ✅ explicit step-3 tail: `ctx.Err() != nil ⇒ deny pdp_timeout` before any Store/cache/flight call (§3.6) |
| F5 | **MAJOR** (P4) | B9 prose claimed redis registration "already happens in `wireConfRes`" — `confres.go:37-41` registers only when `TENANT_CONFIG_CACHE_PROVIDER=redis`; `AUTHZ_CHECK_CACHE_PROVIDER=redis` alone would boot-fatal at `cache.Open`, and `Config.URL` was never passed (`redis.go:27` `ParseURL(cfg.URL)`) | ✅ `wireAuthzChecker` now mirrors the conditional `rediscache.Register()` (`ErrDuplicate` tolerated) + passes `AUTHZ_CHECK_CACHE_URL`; B9 rewritten; env table + §5 + manifest updated (§3.9) |
| F6 | MINOR (P4) | Seam unit test asserted *empty tenant id ⇒ `{Active:false}`* but §3.4's impl spec only guarded `uuid.Parse(userID)` | ✅ impl now short-circuits `tenantID == ""` before any DB call (§3.4) |
| F7 | MINOR (P6) | Rule numbering mixed schemes — "STRUCTURE rule 8" was the AGENTS-digest idempotent-SQL rule (STRUCTURE §2 rule 8 = tenancy; §2 rule 11 = idempotent SQL), "STRUCTURE rule 5" was digest SPI (§2 rule 6), bare "rule 10" existed only in §2 | ✅ one scheme declared (rules-digest numbering, stated at first use); mislabeled cites corrected; the `cmd never imports internal/` cite replaced by the Go visibility rule (§1, §2, §3.9) |
| F8 | MINOR (P6) | Q6=a would add `Config.MaxEntries` — but `libs/cache/cache.go` was absent from the conditional Modified rows, and the default read "e.g. 10000" (unpinned) | ✅ `cache.go` + `memory.go` + `memory_test.go` row (§3.1); default pinned `10000` (§8 Q6) |
| F9 | MINOR | Q2 rationale said "1–3 local indexed round trips" — `tenancy.Begin` costs two `set_config` per tx, so miss ≈ 3 tx ≈ 9 statements, hit ≈ 1 tx ≈ 3 | ✅ Q2 rationale restated in tx/statement terms (§8) |
| F10 | NIT | Registry memo presented without a concurrency guard (`Default()` is called from request paths) | ✅ one-`sync.Mutex` + double-check documented in the contract comment; N=8 concurrent `Default()` ⇒ factory-once added to U21 (§3.2, §4) |
| F11 | NIT | §3.7 `key` is `[]byte` but `cache.Cache.Get/Set` take `string` — conversion unspecified | ✅ explicit `string(key)` conversion note (§3.7) |
| F12 | NIT | Params bullet said nil/empty ⇒ `ANY('{}')` — a nil `[]uuid.UUID` encodes as `NULL`, so the mechanism stated was wrong (result identical) | ✅ both encodings stated (`ANY('{}')` and `ANY(NULL)` ⇒ false) (§3.5) |
| F13 | NIT | §9 P1 cited `store.go:334` — `PolicyVersion` is at `store.go:333` | ✅ cite corrected |
| F14 | NIT | I3 row attributed `SetDefault` to `036` §5, which names only `Register`/`Default` | ✅ source cell now cites `libs/spi` precedent for `SetDefault` (§2) |

**Verdict (Round 2)**: **APPROVED WITH CHANGES** — all 14 changes applied (§3.1–§3.9, §4,
§5, §8, §11); no design decision altered (F1/F2/F4/F5 are mechanical wiring/test-structure
fixes, F3 a strictly stronger test, F6–F14 prose/coherence). The changed parts were
re-checked in a targeted follow-up pass (re-read §3.4–§3.9 + §4 + §11) — surfaced nothing
new. §8 Q1–Q7 remain the user's decision.

## 10. Verify record (build)

Recorded **2026-12-09**, after the implementation-critic round (F1/F5/F6 applied, F2=a
amendment built, F4 accepted) — logs `.tmp/m32-{check,integration}.log`:

| Command | Result |
|---|---|
| `make check` (build + vet + lint + boundary + unit, all modules) | **exit 0** — 0 `FAIL` lines, golangci-lint **0 issues**, gofmt clean |
| `make test-integration` (`-tags=integration`, real Postgres per MILESTONES env) | **exit 0** — **55 pkgs `ok`**, 0 `FAIL` |
| `make docs-links` | **exit 0** — 490 links checked (class L: 194, class C: 296) |

**Done-when #1 — all checks deny on timeout** (named runs, all PASS):

- **U8** `TestCheckTimeoutEveryStep` — every step (version read / `Members.State` /
  `Granted` / flight wait) denies `pdp_timeout`.
- **U9** `TestCheckPreCancelledContextDeniesWithoutStoreCall` — pre-cancelled parent ⇒
  deny, zero DB calls.
- **I7** `TestTimeoutAgainstRealStore` — subtests `1ns deadline` + `pre-cancelled parent`
  ⇒ `{false,"pdp_timeout"}`, nil error, against the **real** store.

**Done-when #2 — cache invalidation** (named runs, all PASS):

- **U13** `TestVersionBumpInvalidatesCache` — version bump ⇒ re-evaluates, new
  `PolicyVersion`, no TTL wait. **U14** `TestTTLExpiryReEvaluates` — TTL backstop.
- **I4** `TestVersionBumpInvalidatesLiveCache` — live: warm allow → `store.UnassignUser`
  (in-tx `policy_state` bump) → **immediate** deny, no TTL sleep.
- **I5** `TestDirectoryStalenessBoundedByTTL` — directory-side flip (no version bump) stops
  granting < 100 ms.

**Live composition (`cmd/asmita`, real directory → real seam → real PDP)**: **I10**
`TestWireAuthzCheckerRegistersDefault` (invalid provider fails before register; valid wiring
registers `DefaultChecker`) · **I12** `TestCheckerLiveSeamE2E` (0.20 s, seeded rows +
`contract.Default()` reuse) — both PASS.

Unit suites green across `libs/tenancy`, `libs/cache`, `modules/authz/contract`,
`modules/authz/internal/{pdp,catalog,httpapi}`, `modules/directory` (membership guards +
seam integration incl. the F2=a tombstoned-group case), `cmd/asmita`.

## 11. Manifest

- **Files created**: 16 (§3.1) · **Files modified**: 8 + 3 conditional on Q6=a (§3.1) ·
  **Migrations**: none ·
  **New external deps**: none (`libs/cache` is in-repo; x/sync only if Q3=b) ·
  **New env**: `AUTHZ_CHECK_TIMEOUT`, `AUTHZ_CHECK_CACHE_TTL`, `AUTHZ_CHECK_CACHE_PROVIDER`,
  `AUTHZ_CHECK_CACHE_URL`, `AUTHZ_CHECK_CACHE_MAX` (all five shipped) · **Events**: none (SD3) ·
  **Audit rows**: none (M3.5).
- **Tests**: U1–U21 (U21 in `contract/registry_test.go`) + tenancy/membership units ·
  I1–I12 + membership integration · Done-when mapped (§4).
- **Build decisions (recorded, not user questions)**: D1 registry **lookup** failure NOT
  memoised — only factory results are (a later `Register` must still make `Default()` work) ·
  D2 `newMemory(defaultTTL, maxEntries)` signature change (`cache_test.go` caller updated to
  `newMemory(time.Minute, 0)`) · D3 evict-before-insert in the memory provider so the
  incoming key survives the Q6=a bound · D4 the pdp integration fixture uses a local
  `nopAudit` implementing `auditcontract.AuditRecorder` (one method) instead of importing
  `modules/audit` root (F3 boundary rule) · D5 I10 also sets
  `AUTHZ_CHECK_TIMEOUT=2s` for test determinism over the 100 ms prod default (§4 I10) · D6
  I10's pools + cache are intentionally unclosed (I12 reuses `contract.Default()`) and the
  unit-test fakes live in untagged `pdp_test.go`, shared by the integration file (same
  package) · post-build critic **F1/F5/F6 applied, F4 accepted** (§8).
- Note: `libs/cache/memory_test.go` is **created** (§3.1 lists it under Modified — the file
  did not exist at design time; I11 requires it).
- **Status**: `APPROVED` 2026-12-08 by the user (after 2 grill rounds + all §8 answered at recommended options) — **M3.2 build authorized**.
