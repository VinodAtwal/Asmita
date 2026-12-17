# 036c — Gateway PEP (M3.3)

- **Status**: `APPROVED` (user 2026-12-10 — after both grill rounds (§9: Round 1
  self-grill APPROVED WITH CHANGES, 11 findings F1–F11 applied · Round 2 independent
  `design-critic` APPROVED WITH CHANGES, 9 findings C1–C9 applied; gate met) **and** all
  §8 questions answered at their recommended options Q1–Q9 = A; authorizes the **M3.3
  build only**)
- **Task**: M3.3 (`MILESTONES.md` row 3.3, GH #88) — *Depends*: M3.2 ✓ (`036b`
  `APPROVED` + `[x]`) → *Done when*: **PEP in all data paths; PDP-down ⇒ denied shown live**
- **Umbrella**: [`036-authorization.md`](036-authorization.md) (SD1–SD7; **Q-U2(a)**, user
  2026-12-04: `036c` is **admin-only**) · **ADR**: [`006-authzen-check-seam.md`](../../decisions/006-authzen-check-seam.md)
- **Research**: [`2026-12-09-technical-gateway-pep.md`](../../research/2026-12-09-technical-gateway-pep.md)
  (+ 5 axis notes under `docs/research/2026-12-09-technical-gateway-pep/`) — this design's
  evidence (D1–D8 synthesis, §11)
- **Sub-design of**: `036` (split decided before grilling, per AGENTS — the critic reviews this
  doc, not a monolith)

## 0. Why

### 0.1 Problem statement

M3.2 shipped the `Check` seam and its deny-always PG PDP, but **nothing calls it**. The
`/admin/v1/*` surface — 31 routes across `directory` (19) and `authz` (12) — is served to
*any* caller who can reach the port: no principal is resolved, no permission is checked, no
session is consulted. A curl with no credentials can create users and roles today. The
Part 4 proof gate — *"PEP in all data paths; PDP-down ⇒ denied shown live"* — is therefore
undemonstrable, and the umbrella's SD5 (gateway enforcement) has no implementation. The
check path exists (M3.2) but the enforcement point at the HTTP edge does not.

### 0.2 Value

`036c` makes the gateway the PEP: every non-exempt route becomes
*deny-unless-an-authenticated-principal-holds-this-route's-catalog-action*, evaluated
through M3.2's `Check` seam with a fail-closed posture (no principal ⇒ 401; deny, PDP
error, PDP timeout, missing checker ⇒ 403 — never 503, never fail-open). It is the **first
production caller** of `Check`, of the registry's `Default()`, and of `tenancy.WithTenant`
(the tenant context `036b` §3.3 explicitly reserved for the PEP). It retires the Part 4
proof gate and makes the M3.1 catalog + M3.2 PDP mean something at request time.

### 0.3 Criticality & priority

**Critical, and a security defect if wrong**: a PEP that fails open (or a route that
silently escapes classification) turns a private admin API into an open one — unauthenticated
user/role/tenant-config mutation with in-tx audit trails written by an anonymous caller.
Priority & scope check (AGENTS §): **class = product** (an authorization-enforcement
capability the part's proof gate requires — not infra/DX); **required by M3.3's *Done when***
("PEP in all data paths; PDP-down ⇒ denied shown live") ⇒ **now**; blast radius is real
*now* (the routes are live on every dev/test boot); no later milestone owns the gateway PEP
(M3.4 = attribute visibility, M3.5 = decision audit — both *consume* enforcement, neither
builds it); no overlap. Decision: **now** — this design.

---

## 1. Scope

**In (M3.3)**:

1. `gateway/contract` route **classification**: `Route.Permission` + `Route.Exempt` with a
   deny-closed rule (unclassified or ambiguous ⇒ deny) + a chi-walk **coverage test** that
   fails the build when any route is unclassified, misclassified, or uses a permission
   outside the `036a` vocabulary.
2. The **PEP** in `modules/gateway`: a per-route wrapper in `NewRouter` that resolves a
   principal, seeds the tenant context, calls `Check` inside a budget, and answers
   401/403 (RFC 9457 problem bodies) — deny-closed at every step.
3. The **principal seam**: consumer-defined `PrincipalResolver` in `gateway/contract` +
   the authn implementation over the existing verified session cookie (`033`) + cmd wiring.
4. **Deny semantics**: 401 (no verified principal) vs 403 (deny / PDP failure / missing
   checker), problem+json bodies, `WWW-Authenticate` on 401 — no 5xx, no fail-open.
5. **First-admin bootstrap**: an idempotent, audited CLI (`asmita authz-grant`) so a
   deployment can grant `tenant-admin` out-of-band (Q1 recommendation) — required by the
   demo and by every "granted ⇒ 200" test.
6. **`scripts/demo.sh` update**: the M1.5 traced proof gains authz+authn migration, tenant
   seed, A6 registration (session cookie), the grant, and cookie-carrying admin calls —
   `make demo` must stay green *through* the PEP.
7. Tests: unit (classification matrix, gate branches, adapter) + integration (real
   resolver + real checker + real session: 401/403/200, PDP-down branches, cross-tenant
   isolation, coverage walk).

**Out (deferred, recorded in §7)**: decision audit rows + `Decision.Reason` on the wire
(M3.5/`036e` owns `authz.decision.*`; `036c` logs denies via slog only) · principal-on-ctx +
the real mutation `Actor` (M3.5 — Q8) · attribute-level visibility (M3.4/`036d`) · citizen/
self-service RBAC (Q-U2(a): admin-only; the flows surface is ownership-scoped) · mTLS/DPoP
principal carriers (M6) · instance-level (resource-ID) authorization (v1 is action-only,
`036b` B5) · bearer-token principal carrier (no admin API token exists — future public API).
*(Annotation, `036e` build 2026-12-16: of these, **decision audit rows and principal-on-ctx +
real actor are now built** (`036e`); **`Decision.Reason` on the wire remains deferred with no
owner** — `036e` C5 deliberately leaves it out of the gate response, recorded not dropped.
The rest stand as written.)*

**No migration**: no schema, no data change (rule 8 N/A — nothing to write).

## 2. Inherited constraints (fixed by `036`/`036a`/`036b`; not re-litigated here)

| # | Constraint | Source |
|---|---|---|
| I1 | `Check(ctx, principal, action, resource) (Decision, error)`; deny-always inside the seam; `Reason`/`PolicyVersion` are **local** (never on the wire) | `036` §5, ADR 006 D1/D2, `036b` §2 I1 |
| I2 | Action vocabulary = the 25 `036a` builtin permissions; `Resource.Type` = the permission's resource class; v1 evaluation action-only (`Resource.ID = ""`) | `036a` §3.3, `036b` B5 |
| I3 | **Admin-only**: `036c` gates the `/admin/v1` surface; self-service stays ownership-scoped; widening = a future task when a citizen API exists | `036` Q-U2(a), user 2026-12-04 |
| I4 | Tenant context only from a **verified source, never request input**; the PEP is the reserved first production caller of `tenancy.WithTenant` | rule 4, `036b` §3.3 |
| I5 | SPI seams = narrow interface + registry + default; the PEP consumes `Checker` through `authz/contract` only; cross-module edges are contract packages only | rule 5, `scripts/check-boundaries.sh` |
| I6 | Deny-closed: down/timeout/absent ⇒ deny (no fail-open path anywhere) | rule 7, ADR 006 D2 |
| I7 | Small-libs: stdlib-first; **no new dependency** in this design | rule 6 |
| I8 | Audit append-only; mutation audits keep actor `"admin"` until the PEP/session actor lands (**M3.5**, Q8) | `036a` §3.7, `036b` I4 |
| I9 | RFC 9457 `application/problem+json` is the house error envelope (module-owned copy per D-idem) | research D5, `012` §3.6, `036a` §3.6 |
| I10 | Session cookie = the verified browser carrier (`033` D2/D4); `Resolver.Resolve` ⇒ `(nil, nil)` = no live session, `(nil, err)` = store fault — callers deny on either | `033`, `session/resolver.go:30-34` |

---

## 3. Design

### 3.1 Package layout (files created / modified)

**Created**:

| File | Contents |
|---|---|
| `modules/gateway/contract/pep.go` | `Principal`, `PrincipalResolver` (§3.5) |
| `modules/gateway/pep.go` | `PEPConfig` (exported) + unexported `pep` type: `newPEP`/`wrap`/`gate`/`deny`/`denyHandler`/`denyReason` + the `problem` struct (§3.6–3.7) |
| `modules/authn/pep.go` | `NewPrincipalResolver(cfg, deps)` + `principalResolver` adapter (§3.5) |
| `cmd/asmita/authz_grant.go` | `runAuthzGrant` — the `authz-grant` CLI (§3.9) |
| `modules/gateway/pep_test.go` | U1–U12 |
| `modules/authn/pep_test.go` | U13–U16 (adapter, fake session resolver) |
| `cmd/asmita/pep_test_support_test.go` | shared test doubles: `testPEP` (fixed principal + allow-all checker), `allowAllChecker`, `fixedPrincipalResolver` |
| `cmd/asmita/pep_integration_test.go` | I1–I12 (real resolver + real checker + real session + coverage walk) |
| `docs/designs/M3-authorization/036c-gateway-pep.md` + `.html` | this doc + HTML companion (ad-hoc, `html-artifact`) |

**Modified**:

| File | Change |
|---|---|
| `modules/gateway/contract/route.go` | add `Permission string`, `Exempt bool` (§3.3) |
| `modules/gateway/gateway.go` | `NewRouter(log, checks, pep *PEPConfig, routes ...)` — wrap every route (§3.6, Q6) |
| `modules/gateway/gateway_test.go` | 3 call sites + probe routes gain `Exempt: true` |
| `modules/authn/internal/mount/mount.go` | the 2 wildcard routes gain `Exempt: true` (§3.4) |
| `cmd/asmita/ui.go` | the 2 asset routes gain `Exempt: true` (§3.4) |
| `modules/directory/internal/httpapi/router.go` | `mut`/`read` helpers take a `permission` arg; 19 routes classified (§3.4) |
| `modules/authz/internal/httpapi/router.go` | same helper change; 12 routes classified (§3.4) |
| `modules/authz/admin.go` | new exported `EnsureUserAssignment` (§3.9) |
| `modules/authz/seed.go` | new root alias `BuiltinPermissions = catalog.BuiltinPermissions` (§3.8) |
| `modules/authz/internal/catalog/store.go` | comment correction at `recordMutation` (`:894`): the session actor lands **M3.5/`036e`**, not M3.3/`036c` (Q8) |
| `cmd/asmita/authn.go` | `wireAuthn` returns `([]contract.Route, contract.PrincipalResolver, error)` (gateway contract is imported as `contract` in this file, `authn.go:23`); builds the resolver from the same `cfg` + `Deps` it hands `OPRoutes` when `cfg != nil`; **and** `runSeedOIDCConformance` prints `tenant_id=<uuid>` to **stderr** after `EnsureTenant` (demo parse; stderr keeps `scripts/oidc-conformance.sh`'s stdout contract untouched — verified: the seed call at `:98` captures nothing) |
| `cmd/asmita/main.go` | `authz-grant` dispatch; `wireAuthn` call site; PEP build block (§3.10); `NewRouter` call site |
| `cmd/asmita/authz.go` | `wireAuthz` log line (`:33`): "authz admin API enabled (dev-only until M3.3 PEP)" → **"authz admin API enabled (RBAC-enforced by the gateway PEP)"** |
| `cmd/asmita/*_test.go` | `NewRouter` call sites: `authn_integration_test.go:309`, `admin_integration_test.go:116`, `ui_test.go:93`, `confres_integration_test.go:216`, `tenantconfig_integration_test.go:101` — pass `testPEP(...)` (Q6 signature) |
| `scripts/demo.sh` | full flow update (§3.9) |

### 3.2 D1 — Where enforcement lives

- **(a) — RECOMMENDED: per-route wrapper inside `NewRouter`.** Every `Route` is mounted as
  `r.Method(rt.Method, rt.Path, p.wrap(rt))`. Rationale: `NewRouter` is the single choke
  point every route already passes through (9 call sites, 1 production) — enforcement is
  *structural*: a route cannot be mounted unwrapped, and classification sits next to the
  declaration. No per-request pattern lookup, no second table.
- (b) `r.Use(pepMiddleware)` + chi `RouteContext.RoutePattern()` → a pattern→classification
  map elsewhere: the map duplicates the route table (drift risk), the middleware must
  special-case health/anything registered directly, and a forgotten `Use` fails open.
  Rejected.
- (c) External PEP/sidecar (Envoy-style): rejected — second process, no access to the
  verified session cookie, ops burden; the research (D1) concluded an in-process gateway
  "behaves as the PEP" for a modular monolith (own deployment unit).

### 3.3 D2 — Route classification

- **(a) — RECOMMENDED: additive fields on `gateway/contract.Route`** (consumer-declared,
  next to the handler):

  ```go
  type Route struct {
      Method  string
      Path    string
      Handler http.Handler
      // Permission is the catalog action gating this route (e.g. "user.write";
      // §3.4). Empty with Exempt=false ⇒ unclassified ⇒ the PEP denies (403).
      Permission string
      // Exempt declares a route the PEP does not RBAC-gate (§3.4 exempt list).
      // Permission and Exempt are mutually exclusive: both set ⇒ deny (ambiguous
      // classification, 036c D2).
      Exempt bool
  }
  ```
- (b) Central `cmd` table (method+path → permission): drifts from declarations, cmd must
  know every module's routes. Rejected.
- (c) `Class` enum (`Gated|Exempt`) + separate permission: two fields anyway, more state.
  Rejected.

**Enforcement rules** (in `wrap`, order fixed):

1. `Permission != "" && Exempt` ⇒ **403** (`code=ambiguous_route`) — a route that claims
   both is a bug, and the bug fails closed.
2. `Exempt` ⇒ serve the handler untouched.
3. `Permission == ""` (unclassified) ⇒ **403** (`code=unclassified_route`) — the deny-closed
   default that makes rule coverage *structural*, not aspirational.
4. PEP config absent (`pep == nil` ⇒ `cfg == nil`) ⇒ **403** (`code=pep_unavailable`) for
   every gated route; exempt routes still serve (they are declared exempt regardless).
5. Otherwise ⇒ the gate (§3.6).

The three health routes are registered *inside* `NewRouter` (not via `Route`) and never
enter `wrap` — they are exempt by construction and enumerated in the coverage test (§3.8).

### 3.4 D3 — Route → permission map (the classification contract)

**Gated — directory (19)** (`internal/httpapi/router.go`; `mut`/`read` helpers gain a
`permission string` parameter):

| Route | Permission |
|---|---|
| `POST /admin/v1/users` | `user.write` |
| `GET /admin/v1/users` | `user.read` |
| `GET /admin/v1/users/{id}` | `user.read` |
| `PATCH /admin/v1/users/{id}` | `user.write` |
| `DELETE /admin/v1/users/{id}` | `user.delete` |
| `POST /admin/v1/groups` | `group.write` |
| `GET /admin/v1/groups` | `group.read` |
| `GET /admin/v1/groups/{id}` | `group.read` |
| `PATCH /admin/v1/groups/{id}` | `group.write` |
| `DELETE /admin/v1/groups/{id}` | `group.delete` |
| `POST /admin/v1/groups/{id}/members` | `group.write` |
| `GET /admin/v1/groups/{id}/members` | `group.read` |
| `DELETE /admin/v1/groups/{id}/members/{userID}` | `group.write` |
| `POST /admin/v1/attribute-schema` | `attribute_schema.write` |
| `GET /admin/v1/attribute-schema` | `attribute_schema.read` |
| `GET /admin/v1/attribute-schema/{version}` | `attribute_schema.read` |
| `PUT /admin/v1/tenant-config` | `tenant_config.write` |
| `GET /admin/v1/tenant-config` | `tenant_config.read` |
| `GET /admin/v1/tenant-config/export` | `tenant_config.read` |

Judgment calls: membership mutation is a **group** mutation (`group.write`, not
`user.write`); `DELETE /users/{id}` is deactivation ⇒ `user.delete` (the catalog's own
copy, `036a` §3.3); export is a read of config ⇒ `tenant_config.read`.

**Gated — authz (12)** (`internal/httpapi/router.go`):

| Route | Permission |
|---|---|
| `GET /admin/v1/roles` | `role.read` |
| `POST /admin/v1/roles` | `role.write` |
| `GET /admin/v1/roles/{role}` | `role.read` |
| `PATCH /admin/v1/roles/{role}` | `role.write` |
| `DELETE /admin/v1/roles/{role}` | `role.delete` |
| `POST /admin/v1/roles/{role}/permissions` | `role.write` (**Q5**) |
| `DELETE /admin/v1/roles/{role}/permissions/{name}` | `role.write` (**Q5**) |
| `POST /admin/v1/roles/{role}/users` | `role.write` |
| `DELETE /admin/v1/roles/{role}/users/{userID}` | `role.write` |
| `POST /admin/v1/roles/{role}/groups` | `role.write` |
| `DELETE /admin/v1/roles/{role}/groups/{groupID}` | `role.write` |
| `GET /admin/v1/permissions` | `permission.read` |

**Exempt (exactly this set — the coverage test asserts set equality):**

| Route | Why exempt |
|---|---|
| `GET /healthz`, `GET /readyz`, `GET /health/details` | ops probes registered inside `NewRouter` (`D004` §2.7): monitoring must reach them without identity. `D004` Q4's "production must gate `/health/details`" is an **ops-layer** question (network), not RBAC — carried in §7 |
| `GET|HEAD /assets/*` | tenant-independent hashed static assets (`032b` D4): there is no identity to authorize and nothing to protect |
| `GET|POST /t/{tenant}/*` (path mode, the test default) or `GET|POST /*` (host mode) | the authn surface (OP + flows): every entry carries its own gates (PKCE, credentials, session, step-up); self-service authorization is **ownership-scoped**, not RBAC (I3/Q-U2(a)) |

Everything else that ever registers — including M5's audit-viewer and console routes —
must classify or the build fails the coverage test.

### 3.5 D4 — The principal source

- **(a) — RECOMMENDED: the verified session cookie (`033`) behind a consumer-defined
  seam.** The session is the only browser-grade verified identity that exists today; its
  store is already tenant-scoped and its `Resolver` already encodes the live/ended/expired
  contract (I10). Zero new credential types, zero new secret material.
- (b) Bearer access tokens: the OP mints them, but no token is audience-bound to
  `/admin/v1`, introspection would be needed per request, and no public API exists to
  consume them — future public-API work, not this task. Rejected now.
- (c) mTLS client certificates / (d) static API keys: no ingress or key infrastructure
  exists (mTLS = M6; keys = new secret surface). Rejected.

**The seam** (rules-digest rule 5 — the *gateway* is the consumer, so the interface lives
in `gateway/contract`; `authn` implements it, `cmd` wires it — boundary-legal, only
`/contract/` packages cross modules):

```go
// modules/gateway/contract/pep.go
package contract

import "net/http"

// Principal is the verified identity the PEP authorizes (036c §3.5).
// v1 carries the subject only: the session id IS the session cookie value
// (resolver.go:36-43 → GetFresh(id)) — a live credential that must never be
// copied into logs or audit payloads. If M3.5's decision audit needs the sid,
// it widens this struct in its own design (rule 10: second use).
type Principal struct {
    Subject string // directory user id — the catalog's principal id
}

// PrincipalResolver turns a request's verified carrier into a Principal.
// Contract (deny-closed):
//   - (nil, nil) ⇒ no live principal      ⇒ the PEP answers 401
//   - (nil, err) ⇒ resolution fault       ⇒ the PEP answers 401 (logged; never fail-open)
//   - (p, nil)   ⇒ authenticated principal ⇒ the PEP proceeds to Check
type PrincipalResolver interface {
    ResolvePrincipal(r *http.Request) (*Principal, error)
}
```

**The authn implementation** — `modules/authn/pep.go` (new file; root package, so it may
use `internal/session`, `internal/issuer`, `internal/outbox`):

```go
// NewPrincipalResolver returns the gateway PEP's session-carrier seam (036c §3.5).
// It seeds the authn-internal context the session store reads (issuer tenant +
// tenantconfig Effective — mount does the same per request), resolves the cookie,
// and maps the live session to a gateway principal. Deny-closed: missing deps ⇒
// error ⇒ cmd leaves PEPConfig.Resolver nil ⇒ every gated route 401.
func NewPrincipalResolver(cfg Config, deps Deps) (gwycontract.PrincipalResolver, error) {
    if deps.TenantPool == nil || deps.SystemPool == nil || deps.Audit == nil || deps.Log == nil {
        return nil, errors.New("authn: principal resolver needs TenantPool, SystemPool, Audit and Log")
    }
    // Same store construction as OPRoutes (authn.go:156): a second *stateless*
    // instance over the same pools (StartSessionMaintenance precedent, :517).
    sessions := session.New(deps.TenantPool, deps.Audit, nil, nil, outbox.NewStore(deps.SystemPool))
    return &principalResolver{
        resolver: session.NewResolver(sessions, deps.Log, !cfg.Insecure), // D2 wiring shape
        eff:      deps.ResolveEffective, // optional; nil ⇒ store TTL fallbacks
        log:      deps.Log,
    }, nil
}

type principalResolver struct {
    // resolver is the narrow local seam (unit-test double; *session.Resolver
    // satisfies it in production).
    resolver interface {
        Resolve(r *http.Request) (*session.Session, error)
    }
    eff func(ctx context.Context, tenantID string) (tenantconfig.Effective, bool)
    log *slog.Logger
}

func (a *principalResolver) ResolvePrincipal(r *http.Request) (*gwycontract.Principal, error) {
    t, ok := tenancy.TenantFrom(r.Context()) // the PEP seeded it (§3.6 step 1)
    if !ok {
        return nil, nil // no tenant ⇒ no principal ⇒ 401
    }
    // The session store reads issuer.TenantFromContext (authn-internal) and
    // tenantconfig.EffectiveFromContext for policy TTLs. The slug argument is ""
    // deliberately: the session read path consults only TenantFromContext — the
    // slug is read solely by the OIDC/SAML/WebAuthn issuer-URL builders.
    ctx := issuer.WithTenant(r.Context(), t, "")
    if a.eff != nil {
        if eff, ok := a.eff(ctx, t.ID); ok {
            ctx = tenantconfig.WithEffective(ctx, eff)
        }
    }
    sess, err := a.resolver.Resolve(r.WithContext(ctx))
    if err != nil {
        return nil, err // store fault ⇒ 401 (logged by the PEP)
    }
    if sess == nil {
        return nil, nil // no/ended/expired/idle session ⇒ 401
    }
    return &gwycontract.Principal{Subject: sess.Subject}, nil
}
```

**Cookie-name/path mechanics (verified):** the resolver reads the primary name per D2 and
falls back to the sibling (`session/resolver.go:36-39`), so the path-mode plain-name cookie
is found even though the PEP context carries no path prefix. The **path-mode `Path=/t/{slug}`
cookie is not sent by browsers to `/admin/v1`** — fail-closed (401), never a bypass; scripts
attach the cookie header explicitly (§3.9), and browser delivery for the future console is
an M5.1 item (Q9).

**Adapter construction options** (sub-decision of D4):

- **(a) — RECOMMENDED: separate `authn.NewPrincipalResolver(cfg, deps)`** called from
  `wireAuthn`. A second stateless store instance over the same pools (precedent:
  `StartSessionMaintenance` builds its own `session.New`), zero churn to `OPRoutes`' 3-value
  return, one caller.
- (b) `OPRoutes` returns the resolver as a 4th value: breaks every `OPRoutes` caller
  (main + several cmd tests) for one extra value. Rejected.

### 3.6 D5 — The gate (exact flow)

**NewRouter signature (Q6):**

```go
// modules/gateway/gateway.go
func NewRouter(log *slog.Logger, checks *contract.Registry, pepCfg *PEPConfig, routes ...contract.Route) http.Handler {
    start := time.Now()
    r := chi.NewRouter()
    r.Use(middleware.Correlation(log)) // outer: request_id exists for PEP logs
    p := newPEP(pepCfg, log)           // never nil; cfg may be nil (deny for gated)
    for _, rt := range routes {
        r.Method(rt.Method, rt.Path, p.wrap(rt)) // D1(a): wrap at registration
    }
    // health routes unchanged: registered directly, exempt by construction
    ...
}
```

**PEPConfig + construction:**

```go
// modules/gateway/pep.go
const defaultPEPTimeout = 200 * time.Millisecond // outer budget > PDP's 100ms default (research D6/Envoy precedent)

// PEPConfig is what cmd builds and passes to NewRouter. A nil *PEPConfig is
// legal and fail-closed: every non-exempt route denies (pep_unavailable).
type PEPConfig struct {
    Resolver contract.PrincipalResolver // nil ⇒ gated routes 401 (authn disabled)
    Checker  authzcontract.Checker       // nil ⇒ gated routes 403 (pdp_failure)
    Tenant   tenancy.Tenant              // the admin tenant — DIRECTORY_TENANT_ID/REGION (verified env, never request input)
    Timeout  time.Duration               // <=0 ⇒ defaultPEPTimeout
    Log      *slog.Logger                // nil ⇒ slog.Default()
}
```

- `modules/gateway` gains two edges: `modules/authz/contract` (the `Checker` seam — its own
  consumer-side contract import, boundary-legal per `check-boundaries.sh`: *modules may
  import another module only via its contract package*) and `libs/tenancy`. Both are
  inventoried in `STRUCTURE.md` §5 same-change (I5/rule 6).
- **Checker acquisition (D5a):** *construction-time snapshot* — cmd calls
  `authzcontract.Default()` once while building `PEPConfig` (the checker is registered by
  `wireAuthzChecker` at `main.go:156`, before `NewRouter` at `:184`); a `Default()` error
  ⇒ `Checker = nil` + startup `Error` log. *Alternative rejected:* calling `Default()`
  per request (mutex per request, nondeterministic mid-run re-registration).

**`wrap` (D2 rules):**

```go
func (p *pep) wrap(rt contract.Route) http.Handler {
    switch {
    case rt.Permission != "" && rt.Exempt:
        return p.denyHandler(http.StatusForbidden, "ambiguous_route")
    case rt.Exempt:
        return rt.Handler
    case rt.Permission == "":
        return p.denyHandler(http.StatusForbidden, "unclassified_route")
    case p.cfg == nil:
        return p.denyHandler(http.StatusForbidden, "pep_unavailable")
    default:
        return p.gate(rt)
    }
}

// denyHandler serves a fixed classification deny (§3.7 body, no detail) and
// logs it — a misclassified route in production must be visible in slog.
func (p *pep) denyHandler(status int, code string) http.Handler {
    return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
        p.log.Warn("pep: deny", "code", code, "method", r.Method, "path", r.URL.Path,
            "request_id", contract.RequestID(r.Context()))
        p.deny(w, status, code)
    })
}

// deny writes the house problem body (§3.7): about:blank + http.StatusText
// title + a code from the CLOSED set {unauthenticated, access_denied,
// unclassified_route, ambiguous_route, pep_unavailable} — NO detail (Q4(a)):
// deny reasons and required permissions stay in slog, never on the wire.
func (p *pep) deny(w http.ResponseWriter, status int, code string) {
    w.Header().Set("Content-Type", "application/problem+json")
    if status == http.StatusUnauthorized {
        w.Header().Set("WWW-Authenticate", `Bearer realm="asmita"`)
    }
    w.WriteHeader(status)
    _ = json.NewEncoder(w).Encode(problem{
        Type: "about:blank", Title: http.StatusText(status), Status: status, Code: code,
    })
}
```

**`gate` (the request path):**

```go
func (p *pep) gate(rt contract.Route) http.Handler {
    return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
        // 1. Tenant context — the PEP is the FIRST production caller of
        //    tenancy.WithTenant (036b §3.3 reserved it; I4: the env pair is the
        //    verified source, never request input).
        ctx := tenancy.WithTenant(r.Context(), p.cfg.Tenant)
        r = r.WithContext(ctx)

        // 2. Principal from the verified carrier (§3.5).
        if p.cfg.Resolver == nil { // authn disabled — logged once at construction
            p.log.Warn("pep: deny (no principal resolver)", "request_id", contract.RequestID(ctx), "method", r.Method, "path", r.URL.Path)
            p.deny(w, http.StatusUnauthorized, "unauthenticated")
            return
        }
        principal, err := p.cfg.Resolver.ResolvePrincipal(r)
        if err != nil {
            p.log.Warn("pep: principal resolution failed", "request_id", contract.RequestID(ctx), "method", r.Method, "path", r.URL.Path, "err", err)
            p.deny(w, http.StatusUnauthorized, "unauthenticated")
            return
        }
        if principal == nil {
            p.deny(w, http.StatusUnauthorized, "unauthenticated")
            return
        }

        // 3. Check inside the PEP budget (outer belt over the PDP's own timeout).
        if p.cfg.Checker == nil { // no checker registered — logged once at construction
            p.log.Warn("pep: deny (checker unavailable)", "request_id", contract.RequestID(ctx), "permission", rt.Permission, "subject", principal.Subject)
            p.deny(w, http.StatusForbidden, "access_denied")
            return
        }
        cctx, cancel := context.WithTimeout(ctx, p.timeout())
        defer cancel()
        d, cerr := p.cfg.Checker.Check(cctx,
            authzcontract.Principal{Type: "user", ID: principal.Subject},
            rt.Permission,
            authzcontract.Resource{Type: resourceType(rt.Permission)}) // ID = "" (I2, action-only v1)
        if cerr != nil || !d.Allow {
            // Local-only fields (I1): slog carries them; the wire body does not.
            p.log.Warn("pep: deny",
                "request_id", contract.RequestID(ctx), "method", r.Method, "path", r.URL.Path,
                "permission", rt.Permission, "subject", principal.Subject,
                "reason", denyReason(cerr, d), "policy_version", d.PolicyVersion,
                "pdp_failure", cerr != nil)
            p.deny(w, http.StatusForbidden, "access_denied")
            return
        }

        // 4. Allow: no log line (noise); handler runs with the tenant ctx.
        rt.Handler.ServeHTTP(w, r)
    })
}

// resourceType is the permission's resource class — the name before its final
// dot ("user.write" ⇒ "user"; the 036a §3.3 resource column). No dot ⇒ the
// whole name (defensive; the §3.8 vocabulary test forbids dot-less actions).
func resourceType(permission string) string {
    if i := strings.LastIndex(permission, "."); i > 0 {
        return permission[:i]
    }
    return permission
}

// denyReason is the slog-only (never on the wire) reason label for a deny:
// a checker error/timeout outranks the decision, else the decision itself.
func denyReason(cerr error, d authzcontract.Decision) string {
    if cerr != nil {
        return "pdp_error"
    }
    return "not_permitted"
}
```

Ordering rationale: classification deny (cheap, no I/O) → tenant ctx → principal → check.
The idempotency claim lives *inside* `Route.Handler`, so a denied request never claims an
`Idempotency-Key` (no side effects on deny). Correlation middleware is outer, so every PEP
log line carries `request_id`.

### 3.7 D6 — Deny semantics (subject to Q2/Q4)

- **401** — no verified principal: absent cookie, dead session, resolver fault, resolver
  unwired. Body + `WWW-Authenticate: Bearer realm="asmita"` (RFC 9110 requires a challenge
  on 401; `Bearer` never triggers a browser basic-auth popup).
- **403** — authenticated but not permitted, **and** every PDP failure (deny decision,
  checker error, checker timeout via `Check` returning deny-always, missing checker) plus
  the classification denies (`unclassified_route`, `ambiguous_route`, `pep_unavailable`).
  Never 5xx — an internal failure must not be distinguishable as such, and never 503
  (research D5).
- **Body** (house `Problem` shape, gateway-owned copy per D-idem — I9), no `detail` by
  default (Q4):

  ```json
  {"type":"about:blank","title":"Unauthorized","status":401,"code":"unauthenticated"}
  {"type":"about:blank","title":"Forbidden","status":403,"code":"access_denied"}
  ```

  The struct (gateway-owned copy of the house `Problem` — D-idem; no `detail`/
  `errors` fields exist because §3.7 never emits them):

  ```go
  type problem struct {
      Type   string `json:"type"`   // always "about:blank"
      Title  string `json:"title"`  // http.StatusText(status)
      Status int    `json:"status"`
      Code   string `json:"code"`   // one of the five closed codes below
  }
  ```

  `Content-Type: application/problem+json`. **Closed** gateway code set (exactly five):
  `unauthenticated`, `access_denied` (gate denies) + `unclassified_route`,
  `ambiguous_route`, `pep_unavailable` (classification denies — all at 403). No `detail`
  field is ever emitted (Q4(a)); the deny reason, required permission and PDP failure flag
  live only in the slog line (I1: the body is byte-checked for their absence).

> **Recon note (correcting the axis-note draft):** research D5 sketched
> `urn:asmita:problem:*` types. The house envelope used by `/admin/v1` today (`012` §3.6,
> `036a` §3.6) is `about:blank` + a closed `code` set that clients already parse — Q4
> recommends staying with the house shape.

### 3.8 D7 — The coverage test (the "all data paths" proof)

**Approach options:** (a) **RECOMMENDED — chi-walk integration test**: build the
*production* route table exactly as `main` does (directory + authz + authn + ui + health),
type-assert the `NewRouter` result to `chi.Router`, enumerate `router.Routes()`, and assert
set equality against the classification contract. (b) Registration-time panic/assert inside
`NewRouter`: can't see the *whole* table (routes arrive incrementally) and mixes test
policy into prod code. (c) Lint/AST rule: can't see runtime wiring (cmd assembles routes).
A build that grows a route without classification fails (a) — that is the Done-when's
"all data paths" made mechanical.

**Assertions (I11 in §4):**

1. Every (method, pattern) ∈ (gated 31-row table ∪ exact exempt set of §3.4) — set equality
   both directions (no extra, none missing).
2. Every gated row's `Permission` equals the §3.4 table (a swapped permission fails even
   when still in the vocabulary).
3. Every table permission ∈ `authz.BuiltinPermissions` (new root alias in
   `modules/authz/seed.go`: `var BuiltinPermissions = catalog.BuiltinPermissions` — also
   the M5 console's copy source).
4. Dynamic walk: every gated row, no cookie, dummy path params ⇒ **401** (if the PEP were
   missing the walk would see 200/400/404 — anything but 401 fails); exempt rows reachable
   without a principal (`/healthz` ⇒ 200).
5. Health rows present in the walk as exempt (they never enter `wrap`).

Mode note: the exempt wildcard is mode-dependent (`/t/{tenant}/*` in path mode — the test
default; `/*` in host mode). The test asserts the path-mode patterns; host mode is the same
two registrations with a different pattern (recorded, not separately walked). If chi's
`Routes()` reports a synthesized `HEAD` variant for a registered `GET`, fold it onto its
`GET` sibling before the set comparison — `HEAD /assets/*` is a *real* registration (exempt
set) and must not be folded.

### 3.9 D8 — First-admin bootstrap + the demo

**The chicken-and-egg:** the first admin's session must be created *outside* the admin API
(registration, `032ea` A6, auto-sign-in), but the **grant** must come from a privileged
out-of-band path — self-registration must never grant privileges (deny-closed).

**Grant-mechanism options:**

- **(a) — RECOMMENDED: new CLI `asmita authz-grant`.** Narrow, explicit, local-privileged
  (needs `DATABASE_URL`), idempotent, audited through the *same store path* as the API.
  Precedent: the `provision-logins` / `rotate-signing-key` / `saml-sp-key` CLI family
  (`main.go:45-76`).
- (b) `AUTHZ_BOOTSTRAP_SUBJECTS` env read at seed: the subject must pre-exist, changing an
  admin means a restart, env sprawl (rule 7). Rejected.
- (c) SQL/psql fixture: crosses module ownership (rule 2 — cmd/psql writing
  `authz.role_user_assignments` directly), skips the audit + `policy_version` bump.
  Rejected.

**CLI contract:**

```
usage: asmita authz-grant -tenant <uuid> (-email <identifier> | -subject <uuid>)
                          [-role tenant-admin] [-region local]
```

- `cmd/asmita/authz_grant.go`: `flag.NewFlagSet("authz-grant", flag.ExitOnError)` (the
  `runSeedOIDCConformance` pattern); dispatch block in `main.go` after `saml-sp-key`
  (`:70-76`), before `addr := ...`.
- Requires `DATABASE_URL` (error otherwise, `admin-prove` pattern `:332-335`).
- `-email` resolves through
  `directory.NewIdentifierResolver(tenantPool).ResolveSubject(ctx, tenantID, ident)`
  (`directory/contract/identifiers.go:15` — cmd-level construction is boundary-legal; the
  same seam `wireAuthn` already uses at `authn.go:66`); `ErrUserNotFound` ⇒ exit 1 with a
  clear message. `-subject` takes a raw uuid (tests).
- Calls the new exported root function (the API's store path, minus HTTP idempotency —
  the CLI is not an HTTP surface):

  ```go
  // modules/authz/admin.go
  // EnsureUserAssignment grants role to subject in ONE transaction with the
  // policy_version bump and metadata-only audit — the same store path
  // POST /admin/v1/roles/{role}/users takes (036c §3.9). Idempotent for the
  // caller: an already-present assignment commits nothing and returns nil
  // (no second bump, no error).
  func EnsureUserAssignment(ctx context.Context, cfg AdminConfig, deps AdminDeps, role, subject string) error
  ```

  Semantics (implementation-ready): `tenancy.Begin(ctx, deps.TenantPool, tenant)` (the
  handler's own begin — `AdminDeps.TenantPool`, `admin.go:28`; `handler.go:60`) →
  existence/active validation through `deps.Principals.Users` (the F7 seam rule —
  unknown/inactive ⇒ error, never an orphan) → `catalog.NewStore(deps.TenantPool,
  deps.Audit, deps.Log).AssignUser(ctx, tx, tenant, role, subject)`: the `INSERT … ON
  CONFLICT DO NOTHING` (`store.go:735-738`), `RowsAffected()==0` ⇒ `ErrConflict` returned
  **before** any bump (`store.go:742-744`), else `bumpPolicyVersion(ActionAssignmentAdded)`
  + metadata-only `recordMutation` **inside that tx** (`store.go:745-756`) → on
  `ErrConflict` (already assigned): commit the unchanged tx and return nil → else commit.
  Audit actor stays `"admin"` (I8/Q8). Prints
  `role=<role> subject=<subject> tenant=<tenantID>` on success — identical on first run
  and idempotent re-run (no distinguishable output, P2).

  The CLI's exact deps (mirrors `wireAuthz`, `authz.go:34-39`): `AdminConfig{TenantID:
  <flag>, Region: <flag, default "local">}`; `AdminDeps{TenantPool: tenancy.NewTenantPool
  (ctx, os.Getenv("DATABASE_URL")) (the env-fallback pattern every pool uses — works for
  both the `tenantlogin` role and the dev superuser DSN), Audit: audit.NewStore(pool), Log:
  log, Principals: directory.NewPrincipalReader(pool)}`.

**`scripts/demo.sh` rewrite** (keeps the M1.5 proof: create → byte-identical replay → GET →
`admin-prove` lineage, now *through* the PEP):

1. **Migrate** four schemas: `audit`, `directory`, `authz` (new — the PDP reads it),
   `authn` (new — sessions) — same `go run ./cmd/asmita migrate -schema … -dir … up` lines.
2. **Authn env** (test keys, fixed — no `openssl` dependency):
   `AUTHN_ISSUER_BASE=http://$ADDR`, `AUTHN_TOKEN_CRYPTO_KEY` /
   `AUTHN_SIGNING_KEY_MASTER` = base64 of a fixed 32-byte literal (mirrors the test
   harness's key setup). Issuer mode stays the default **path** mode.
3. **Seed** tenant + authz catalog + signing key:
   `DATABASE_URL=$DSN … go run ./cmd/asmita seed-oidc-conformance -tenant $SLUG -region $REGION`
   — already runs `EnsureTenant` (idempotent by slug) + `authz.SeedBuiltin` +
   `EnsureSeedUser` + `authn.Seed` (`authn.go:92-134`); **gained line**: after
   `EnsureTenant`, `fmt.Fprintf(os.Stderr, "tenant_id=%s\n", tenant.ID)` — demo captures
   `2>&1` and greps `tenant_id=` (stdout contract of `oidc-conformance.sh` untouched;
   build check in §3.1).
4. **Start the gateway** with `DIRECTORY_TENANT_ID=$TENANT_ID` (the **uuid**, not the slug —
   the PDP/RLS/catalog all key on it), `DIRECTORY_REGION`, the authn env, `DATABASE_URL`
   (pools fall back to it: `envOr("TENANT_DATABASE_URL", dsn)` etc., `main.go:115/122`,
   `authn.go:33`).
5. **Register the demo admin** (A6 auto-sign-in, `032ea` §8 Q6=A — one POST, session cookie
   minted at `register.go:340/407`):
   `EMAIL="demo-$(date +%s)@example.com"` (bound here — step 6 consumes `$EMAIL`;
   unique per run, fresh-user path so the duplicate-response path is never relied on),
   then
   `curl -sS -D $HDRS -o /dev/null -H "Origin: http://$ADDR" --data-urlencode email="$EMAIL" --data-urlencode name="Demo Admin" --data-urlencode method=password --data-urlencode password='Demo-pass123!' --data-urlencode confirm='Demo-pass123!' http://$ADDR/t/$SLUG/register`
   — fields mirror the test `regForm` (`register_integration_test.go:61-74`);
   no attribute schema on a fresh `EnsureTenant` tenant ⇒ A7 skips
   (`register.go:87-88`), path mode ⇒ A8 skips.
   Extract `Set-Cookie: asmita_session=…` from `$HDRS` into `COOKIE`.
6. **Grant**: `DATABASE_URL=$DSN "$BIN" authz-grant -tenant "$TENANT_ID" -email "$EMAIL"`.
7. **Admin calls with an explicit cookie header** (the path-mode cookie has
   `Path=/t/{slug}` — a cookie *jar* would not send it to `/admin/v1`, so the demo passes
   `-H "Cookie: asmita_session=$COOKIE"` on the create, the byte-identical replay, and the
   GET — `demo.sh:41-43, 53-54, 63`). Idempotency keys, bodies, `cmp`, `admin-prove` and
   the log-grep tail are unchanged.

### 3.10 cmd wiring (exact)

```go
// cmd/asmita/main.go — ONLY pepCfg is hoisted: it must be declared next to
// `var routes` (main.go:105), BEFORE the `if dsn := os.Getenv("DATABASE_URL");
// dsn != ""` block (:106), because NewRouter consumes it at :184 — outside the
// block. principalResolver does NOT get an outer declaration: it is introduced
// inside the block by wireAuthn's short declaration (an outer-scope var would
// be shadowed by `:=`, silently leaving pepCfg.Resolver nil — see below).
var routes []contract.Route           // existing line 105
var pepCfg *gateway.PEPConfig         // nil ⇒ fail-closed: gated routes 403 pep_unavailable

// inside the dsn block — replacing main.go:167 (wireAuthn gains a middle return):
        authnRoutes, principalResolver, err := wireAuthn(ctx, log, checks, tenantPool,
            systemPool, envOr("TENANT_DATABASE_URL", dsn), auditStore, res.Resolve,
            cacheStore, authnCfg)
        if err != nil {
            log.Error("authn wiring failed", "err", err)
            os.Exit(1)
        }
        routes = append(routes, authnRoutes...)
        // ... StartSessionMaintenance as today (:173-175) ...

// still inside the dsn block — after wireAuthn, before the block closes (:176).
// (DIRECTORY_TENANT_ID gates wireAuthz/wireDirectory the same way.)
        if tenantID := os.Getenv("DIRECTORY_TENANT_ID"); tenantID != "" {
            pepCfg = &gateway.PEPConfig{
                Resolver: principalResolver, // nil when authn disabled ⇒ gated routes 401
                Tenant:   tenancy.Tenant{ID: tenantID, Region: envOr("DIRECTORY_REGION", "local")},
                Timeout:  envDuration("AUTHZ_PEP_TIMEOUT", 200*time.Millisecond),
                Log:      log,
            }
            if chk, err := authzcontract.Default(); err != nil {
                log.Error("pep: no checker registered; non-exempt routes deny (pdp_failure)", "err", err)
            } else {
                pepCfg.Checker = chk
            }
            if principalResolver == nil {
                log.Error("pep: authn disabled; non-exempt routes deny (401)")
            }
        }

// :184 (outside the block) — unchanged line, new argument:
        Handler: gateway.NewRouter(log, checks, pepCfg, routes...),
```

- `wireAuthn` (`cmd/asmita/authn.go:28`) grows a middle return:
  `([]contract.Route, contract.PrincipalResolver, error)` (gateway contract is this
  file's `contract` import, `authn.go:23` — no alias change) — when `cfg != nil` it also
  calls `authn.NewPrincipalResolver(*cfg, deps)` with the **same `deps` literal** it hands
  `OPRoutes` (hoist the literal to a local `deps := authn.Deps{…}` so both calls share it);
  a construction error is returned (main logs + exits — fail-closed at boot). When
  `authn.Enabled()` is false: the existing early return at `authn.go:29-32` becomes
  `(nil, nil, nil)`.
- `main.go` gains the import `authzcontract "github.com/VinodAtwal/Asmita/modules/authz/contract"`
  (main.go has no authz-contract import today — verified) for the `Default()` snapshot;
  `gateway`, `tenancy`, `time` are already imported.
- Ordering guarantee: `wireAuthzChecker` (`:156`) registers `DefaultChecker` **before** the
  `Default()` snapshot; `wireAuthn` (`:167`) provides the resolver before the PEP block.
- No bypass env exists anywhere (research D7): there is no "PEP off" switch — the only
  fail-open-looking knob (`DIRECTORY_TENANT_ID` unset) removes the admin routes entirely
  (`wireAuthz` returns nil, `wireDirectory` likewise), so there is nothing to bypass.

### 3.11 Configuration summary

| Env | Default | Meaning |
|---|---|---|
| `AUTHZ_PEP_TIMEOUT` | `200ms` | the PEP's outer `Check` budget (`envDuration`; `<=0` ⇒ default — the `wireAuthzChecker` clamp pattern). Deliberately **>** the PDP's `AUTHZ_CHECK_TIMEOUT` (100ms) so the PDP's own deny-on-timeout normally fires first; the PEP budget is the outer belt for a wedged checker |
| *(no other new env)* | — | no disable/bypass knob (research D7); `DIRECTORY_TENANT_ID` gates *routes*, not the PEP |

Existing knobs the PEP inherits: `AUTHZ_CHECK_TIMEOUT` / `AUTHZ_CHECK_CACHE_*` (M3.2),
`DIRECTORY_TENANT_ID` / `DIRECTORY_REGION` (the PEP tenant), `AUTHN_INSECURE` (cookie name
only), `AUTHN_ISSUER_MODE` (cookie path — §3.5).

### 3.12 Extensibility record (design-for-extensibility filter, §0b)

- **Seam 1 — `gateway/contract.PrincipalResolver`** (interface + shipped default): the
  default (and only) implementation is authn's session-cookie adapter (§3.5). **No registry
  today, explicitly sealed for now:** there is exactly one implementer and one consumer
  (rule 10 — extract at second use); the second carrier (bearer token for the M5.2 public
  API, mTLS at M6) arrives with its own design and may either be wired directly the same
  way or promote the seam to a `libs/spi`-style registry then. The interface itself is the
  extension surface — an org with an external IdP front-door can inject a resolver without
  touching gateway code.
- **Seam 2 — `authzcontract.Checker`** (existing): interface + named-factory registry +
  `DefaultChecker="postgres"` default (M3.2/`036b`); the PEP is a pure consumer through
  the contract. SpiceDB/OpenFGA-style alternatives remain a registry entry, not a PEP
  change.
- **Sealed (not seams, with reason):** route classification is *data* on `Route` (an
  organization extends by declaring a permission on its route — the coverage test forces
  the declaration — not by swapping the gate); the deny code set is closed (five codes,
  stable client contract); the gate's placement inside `NewRouter` is deliberate — a
  pluggable "PEP implementation" would create a second place to forget enforcement
  (fail-open), which is the exact defect D1(a) closes.
- **Swappable libs:** none new (stdlib + existing chi/pgx/tenantconfig; rule 6).
- **Contract stability:** no event subjects, no OpenAPI change; `contract.Principal` is a
  consumer-owned interface — widening it (e.g. `SessionID` for M3.5's decision audit) is a
  deliberate, reviewed change, not a silent one.

---

## 4. Test plan (enumerated — every assertion)

### Unit — `modules/gateway/pep_test.go`

- **U1 classification matrix** (table-driven, canned handler records invocation):
  exempt ⇒ handler served; `Permission` set ⇒ gate invoked (deny with no resolver — proves
  wrapping); neither ⇒ 403 `unclassified_route`, handler not served; both ⇒ 403
  `ambiguous_route`, handler not served; `pepCfg == nil` + gated ⇒ 403 `pep_unavailable`;
  `pepCfg == nil` + exempt ⇒ served.
- **U2 no principal** (resolver `(nil, nil)`) ⇒ 401; body byte-equals the Q4-default
  problem JSON; `Content-Type: application/problem+json`;
  `WWW-Authenticate: Bearer realm="asmita"`; handler not invoked.
- **U3 resolver fault** (resolver `(nil, err)`) ⇒ 401 + one `Warn` line containing
  `principal resolution failed` and `request_id`; never fail-open.
- **U4 checker nil** ⇒ 403 `access_denied` + `checker unavailable` warn; handler not
  invoked; no panic.
- **U5 checker error** ⇒ 403 + `pdp_failure=true` + `err` in the log line.
- **U6 checker deny** (`Allow=false, Reason="…", PolicyVersion=7`) ⇒ 403; log contains
  `reason`, `policy_version=7`, `permission`, `subject`; **response body contains none of
  reason/permission/subject** (byte assert — I1).
- **U7 allow** ⇒ handler invoked with a ctx where `tenancy.TenantFrom` = `PEPConfig.Tenant`
  (the first-production-caller proof, I4).
- **U8 PEP timeout** ⇒ blocking fake checker + `Timeout=5ms` ⇒ 403 within ~budget (elapsed
  assert), handler not invoked.
- **U9 problem shape**: `type/title/status/code` exact for both 401 and 403; no `detail`
  key present.
- **U10 `resourceType`**: `user.write`→`user`, `attribute_schema.read`→`attribute_schema`,
  `nodot`→`nodot`.
- **U11 classification denies never reach the resolver** (resolver spy: unclassified route
  ⇒ zero resolver calls).
- **U12 status split both directions**: principal present + deny ⇒ 403; principal absent ⇒
  401 (never one code for both).

### Unit — `modules/authn/pep_test.go` (fake `resolver` seam)

- **U13** no `tenancy` tenant on the request ctx ⇒ `(nil, nil)` (deny upstream).
- **U14** live session ⇒ `Principal{Subject: sess.Subject}` mapped exactly — and the
  session id is **not** copied into the struct (§3.5: it is the cookie value, a live
  credential).
- **U15** no cookie / dead session ⇒ `(nil, nil)`; store fault ⇒ `(nil, err)` propagated.
- **U16** ctx seeding: the fake captures its request ctx and asserts
  `issuer.TenantFromContext` returns the PEP tenant (ok) and, when `eff` is supplied,
  `tenantconfig.EffectiveFromContext` is present; `eff` nil ⇒ adapter still works (store
  TTL fallback).

### Unit — CLI (`cmd/asmita`)

- **U17** `runAuthzGrant` argument validation: missing `-tenant` / both-or-neither of
  `-email`/`-subject` / missing `DATABASE_URL` ⇒ usage error, exit path, no DB touch.

### Integration — `cmd/asmita/pep_integration_test.go`

**Environment (exact — no improvisation):** a new `oidcEnvOpts.pep bool` field on the
shared `newOIDCEnvOpts` env. When `o.pep` is set, the env does, in order (all inside
`newOIDCEnvOpts`, before the `gateway.NewRouter` call at `authn_integration_test.go:309`):

1. `t.Setenv("DIRECTORY_TENANT_ID", tnt.ID)` so `wireAuthz(...)` (which reads the env,
   `authz.go:27`) returns its 12 routes; append them to `routes` alongside the existing
   `directory.AdminRoutes` append (`:302-308`).
2. `authz.SeedBuiltin(ctx, sys, tenancy.Tenant{ID: tnt.ID, Region: tnt.Region})` — the
   25 permissions + `tenant-admin` role + `policy_state` v1 (idempotent).
3. Build the **real** checker **directly** — `checker, err := authz.NewPGChecker(
   authz.CheckerConfig{Timeout: envDuration("AUTHZ_CHECK_TIMEOUT", 100*time.Millisecond),
   CacheTTL: 30*time.Second}, authz.CheckerDeps{TenantPool: tenantPool, Audit:
   audit.NewStore(owner), Log: testLog(), Members: directory.NewMembershipReader
   (tenantPool), Cache: <fresh `libs/cache` memory instance>})` — the exact
   `wireAuthzChecker` construction at `authz.go:84-90` **without touching the named-factory
   registry**. This is deliberate (Round 2, C1): `036b` §4 I10 pins "no other test calls
   `wireAuthzChecker`" (single successful `Register`, `authz_integration_test.go:150`) and
   its `AUTHZ_CHECK_CACHE_TTL=100ms` vs default-30s pairing is `-shuffle`-order-sensitive;
   building the checker here keeps that invariant intact (no `036b` amendment) and pins an
   explicit `CacheTTL` so I10's cache-invalidation proof cannot be perturbed by this file.
   `authzcontract.Default()` is therefore **not** consulted by the test env; the production
   `Default()` snapshot path (§3.10) is covered by its own `036b`/registry tests plus the §10
   live walk.
4. Build the **real** resolver: `authn.NewPrincipalResolver(cfg, deps)` with the same `cfg`
   + `deps` locals the env already hands `OPRoutes` (`:263-298`).
5. Build the PEP: `&gateway.PEPConfig{Resolver: realResolver, Checker: checker, Tenant:
   tenancy.Tenant{ID: tnt.ID, Region: tnt.Region}, Log: testLog()}` and pass it to
   `NewRouter` instead of the default.
6. **After** the router exists: register the admin session — one A6 POST through the built
   router (`POST /t/{slug}/register`, `Origin: http://it.test`, the `regForm` fields +
   `regCookie` helper from `register_integration_test.go:61-74`, unique email), capture the
   session cookie; resolve the subject via `directory.NewIdentifierResolver(tenantPool).
   ResolveSubject(ctx, tnt.ID, email)`; then `authz.EnsureUserAssignment(ctx, AdminConfig
   {TenantID: tnt.ID, Region: tnt.Region}, AdminDeps{TenantPool: tenantPool, Audit:
   audit.NewStore(owner), Log: testLog(), Principals: directory.NewPrincipalReader
   (tenantPool)}, "tenant-admin", subject)`. Store the cookie on the returned env
   (`oidcEnv.adminCookie` — new field; helper `e.adminHeaders()` returns
   `http.Header{"Cookie": …, "Content-Type": …, "Idempotency-Key": …}`).

7. **Fixture routes (I7/I8 only):** the env accepts `oidcEnvOpts.extraRoutes
   []contract.Route`; they are appended to `routes` (after step 1's appends) before
   `NewRouter`, so a test can inject an *unclassified* route and a *both-fields* route into
   the production router without touching shared code. The pep env passes
   `extraRoutes: []contract.Route{{Method: "GET", Path: "/it/unclassified", Handler: …},
   {Method: "GET", Path: "/it/both", Permission: "user.read", Exempt: true, Handler: …}}`;
   every other env leaves the field nil.

Every **other** env (default `o.pep == false`) passes `testPEP(tnt)` to `NewRouter` —
test-only doubles (fixed principal + allow-all `authzcontract.Checker`) from
`pep_test_support_test.go`; they exist so the 31 classified routes stay callable in
register/confres/tenantconfig/admin/pii-canary tests without seeding roles. The doubles
are never shipped and never assert enforcement; enforcement is proven only by this file's
I1–I12 and by the gateway/authn unit tests.

- **I1 no cookie** ⇒ `GET /admin/v1/users` ⇒ 401 problem+json; body contains no user data;
  (contrast: the same request pre-PEP returned 200 — the walk *is* the regression proof).
- **I2 session without a role** ⇒ 403 `access_denied`; log carries the PDP's deny reason.
- **I3 `tenant-admin` session** ⇒ 200 + expected body (the allow path through the real
  catalog).
- **I4 PDP-down branches, each with a valid session, each asserting handler-not-reached:**
  (a) `PEPConfig.Checker = nil` ⇒ 403 + `checker unavailable`;
  (b) erroring fake checker ⇒ 403 + `pdp_failure`;
  (c) **real** `authz.NewPGChecker` with `Timeout: 1ns` ⇒ real PDP timeout ⇒ 403 (the
  deny-always path `036b` I7 proven through the HTTP stack).
- **I5 cross-tenant isolation**: session minted under tenant B, presented to tenant A's
  admin API ⇒ 401 (the session row is invisible under tenant A's ctx — rule 4 proof).
- **I6 exempt routes without a principal**: `GET /healthz` ⇒ 200; a static asset path ⇒
  not 401/403 (404 acceptable when the file is absent).
- **I7 unclassified route** (constructed in-test) ⇒ 403 even with a valid admin session.
- **I8 both-fields route** ⇒ 403 even with a valid admin session.
- **I9 bootstrap**: `EnsureUserAssignment` run twice ⇒ second run nil, `policy_version`
  bumped exactly once, audit row metadata-only (`action`, role/subject ids — no PII
  payload); then the granted session's request ⇒ 200 (I3's setup asserted standalone);
  CLI `-email` resolution path exercised through `runAuthzGrant`.
- **I10 idempotency under PEP**: `POST /admin/v1/users` ×2 same `Idempotency-Key` with the
  admin session ⇒ byte-identical replay preserved **and** a denied (no-session) POST with
  the same key ⇒ 401 with **no** `directory.idempotency_keys` row (deny claims nothing).
- **I11 coverage walk** (§3.8 assertions 1–5): production route table built as `main`
  builds it; `srv.(chi.Router).Routes()` set equality vs (31-row gated table ∪ exact
  exempt set); table ⇄ `authz.BuiltinPermissions` membership; dynamic 401 walk over every
  gated row (dummy params); `/healthz` 200.
- **I12 PDP-down, real store (Q3 recommendation, CI branch)**: build a **real**
  `authz.NewPGChecker(authz.CheckerConfig{Timeout: time.Nanosecond, CacheTTL: 0},
  authz.CheckerDeps{TenantPool: tenantPool, Audit: audit.NewStore(owner), Log: testLog(),
  Members: directory.NewMembershipReader(tenantPool), Cache: <fresh memory cache>})`
  directly — the exact `wireAuthzChecker` construction at `authz.go:84-90`, minus the
  registry (bypasses the once-per-binary registration race), inject it
  into a `PEPConfig` with the real admin session ⇒ `POST /admin/v1/users` ⇒ **403** — the
  deny-always timeout path proven through the HTTP stack. The *env-knob* variant
  (`AUTHZ_CHECK_TIMEOUT=1ns` against a running binary) is the manual live walk in §10.

### Existing tests updated (D7 impact — enumerated)

`modules/gateway/gateway_test.go` (3 `NewRouter` sites + probe routes gain `Exempt: true`)
· `cmd/asmita/authn_integration_test.go:309` (env passes `testPEP`) ·
`admin_integration_test.go:116`, `ui_test.go:93`, `confres_integration_test.go:216`,
`tenantconfig_integration_test.go:101` (pass `testPEP` or `nil` when only exempt routes are
mounted) · `main.go` call sites · any test constructing `contract.Route` literals directly
(gain `Exempt: true` where they are fixtures). Module tests that call handlers directly
(bypassing the router) are unaffected — the PEP is a router-level concern.

## 5. Same-change docs

1. `modules/gateway/README.md` — the "no auth enforcement" non-goal becomes the PEP
   description; `NewRouter` signature (both places, `:14`/`:45`); route classification
   contract + exempt table pointer.
2. `modules/authn/README.md` — new `NewPrincipalResolver` seam (exposed surface list).
3. `modules/authz/README.md` — `EnsureUserAssignment`, `BuiltinPermissions` export, the
   `authz-grant` CLI.
4. `cmd/asmita/README.md` — CLI list + `AUTHZ_PEP_TIMEOUT` + PEP wiring note.
5. `docs/STRUCTURE.md` §5 — dependency inventory: `modules/gateway` → `modules/authz/contract`
   + `libs/tenancy` (contract edges, justified: the PEP is the `Checker` consumer);
   **§6 `### Environment variables` table** — env row `AUTHZ_PEP_TIMEOUT`. (The CLI list
   lives in `cmd/asmita/README.md` — item 4 — not in STRUCTURE; STRUCTURE has no CLI list.)
6. `docs/designs/M3-authorization/036-authorization.md` — §6 SD row for `036c` updated at
   close (build commit, with the §10 record).
7. `modules/authz/internal/catalog/store.go:894` comment — actor lands M3.5/`036e` (Q8).
   *(Annotation, `036e` build 2026-12-16: **done** — both `recordMutation` sites now take the
   actor from `gateway/contract.PrincipalFrom(ctx)` with the `"admin"` fallback.)*
8. `MILESTONES.md` row 3.3 tick — **separate `MILESTONES:` commit** referencing the build
   hash (user directive).
9. HTML companion `036c-gateway-pep.html` (ad-hoc, `html-artifact`) — presented with this
   doc; `make docs-links` must stay green.

## 6. Rollback

Pure code revert — no migration, no schema, no data written by the PEP itself (audit rows
created by `authz-grant` are ordinary assignment rows; with the PEP reverted they are inert
grant data, harmless and re-usable). `git revert` of the build commit restores the open
admin API (the pre-M3.3 posture), the old `NewRouter` signature, and the old `demo.sh`.
Env addition (`AUTHZ_PEP_TIMEOUT`) is ignored by reverted code. No feature flag exists to
flip — the design deliberately has none (D7).

## 7. Dependencies & sequencing

- **Depends**: M3.2 ✓ (`036b` `APPROVED` + `[x]` — the `Check` seam, PDP, cache,
  `AUTHZ_CHECK_*`); `036a` catalog (permissions, `tenant-admin`, `policy_state`).
- **Consumes**: `033` session cookie/resolver (carrier), `032ea` A6 auto-sign-in (demo
  session), `012` idempotency contract (unchanged, runs inside the gate), G1 confres
  (`ResolveEffective` for session TTL policy).
- **Unblocks**: the Part 4 proof gate (M3.3 *Done when*); M3.4 (`036d`) and M3.5 (`036e`)
  both consume enforcement — M3.5 additionally needs the principal (Q8(a): it lands the
  ctx key + actor then). *(Annotation, `036e` build 2026-12-16: the ctx key
  (`WithPrincipal`/`PrincipalFrom`) + real actor **landed in `036e`**.)*
- **Carry-forwards (recorded, not done)**:
  1. **Path-mode cookie delivery** — a browser's `Path=/t/{slug}` session cookie never
     reaches `/admin/v1`; fail-closed 401 today; the M5.1 console must solve delivery
     (same-path API, `Path=/` variant, or host mode) — Q9.
  2. **`D004` Q4** — production gating of `/health/details` is an ops-layer question
     (network), not RBAC; untouched here.
  3. **Mutation `Actor`** — stays `"admin"` until the principal lands with M3.5 (Q8);
     `store.go:894` comment corrected same-change.
     *(Annotation, `036e` build 2026-12-16: **discharged** — the PEP seeds
     `contract.WithPrincipal` after principal resolution and both `recordMutation` sites read
     `PrincipalFrom(ctx)`; `"admin"` survives only as the no-principal (CLI/seed) fallback.)*
  4. **Citizen/self-service RBAC** — Q-U2(a): admin-only; a future task when a citizen API
     exists (the flows surface stays ownership-scoped).
  5. **Bearer/mTLS principal carriers** — reserved by the seam shape (any
     `PrincipalResolver` implementation), built when the public API (M5.2) / mTLS ingress
     (M6) exists.
  6. **Admin-API re-mount** — `019` §8 Q2 (2026-10-16) originally co-assigned the move of
     the admin API to `/t/{tenant}/admin/v1/*` (re-mount + remove root registration +
     test/script surface-string updates) to `M3.3`. **Not in this design's approved scope**
     (Q-U2 = admin-only PEP over the root registration; no namespace move was grilled or
     approved) — M3.3 delivers the deny-closed PEP gate (019 §5.2 item (b)) at the root
     paths only. **Deferred to `M5.1`/`M5.2`**, recorded in `019` §5.2 + §8 Q2 same-change
     (implementation critic F2, 2026-12-13) so the milestone record and `019` agree.

## 8. Open questions (one at a time in review; each carries its recommendation)

> **Decisions (user review, 2026-12-10): Q1=A · Q2=A · Q3=A · Q4=A · Q5=A · Q6=A ·
> Q7=A · Q8=A · Q9=A** — every question answered at its recommended option; no
> resulting changes beyond what the options already specify (the §9 Round-2 fixes and the
> carry-forwards in §7 stand as written). Recorded here per AGENTS (git-tracked so the
> answers survive the session).

**Q1 — How is the first admin granted?** ✅ **decided: (a)**
(a) **RECOMMENDED — `asmita authz-grant` CLI** (§3.9): narrow, idempotent, audited through
the store path, precedent-backed. (b) `AUTHZ_BOOTSTRAP_SUBJECTS` env at seed — restart to
change, subject must pre-exist. (c) SQL fixture — crosses module ownership, no audit/bump.

**Q2 — Deny status split?**
(a) **RECOMMENDED — 401 for "no verified principal" (absent/dead/faulted session), 403 for
"denied or PDP failure"**, with `WWW-Authenticate: Bearer realm="asmita"` on 401: matches
RFC 9110 semantics, tells a client whether to authenticate vs re-authorize, never 5xx.
(b) 403 for everything — simpler client logic but conflates the two, and drops the RFC's
401 challenge. (c) 401 for everything — misclassifies authenticated deny; browsers/clients
may loop on re-auth.

**Q3 — How is "PDP-down ⇒ denied shown live" demonstrated?**
(a) **RECOMMENDED — `AUTHZ_CHECK_TIMEOUT=1ns`**: zero new code, exercises the *real* PDP
deny-on-timeout path end-to-end (CI assertion I12 + a live walk against a running binary).
(b) a new `AUTHZ_CHECK_UNAVAILABLE=1` env that skips checker registration — exercises the
nil-checker branch but adds a prod knob whose only purpose is testing. (c) stop Postgres —
hits the *resolver* branch (401), which is a different failure than PDP-down and
invalidates the session path too. (All three branches are covered deterministically in I4
regardless of the live-demo choice.)

**Q4 — Deny body shape?**
(a) **RECOMMENDED — house `Problem` shape** (`about:blank` + closed code set
`unauthenticated`/`access_denied`), **no `detail`** (nothing to leak; reason stays local per
I1): consistent with what `/admin/v1` clients already parse. (b) `urn:asmita:problem:*`
types (research D5 draft) — more RFC-idiomatic `type`, but a second envelope dialect on the
same surface. (c) include a static `detail` ("a valid session with the required permission
is absent") — friendlier, still non-revealing. (d) `detail` naming the required
permission — best console UX, but discloses policy shape to any authenticated low-priv
caller; rejected.

**Q5 — Which action gates the grant/revoke-permission routes?**
(a) **RECOMMENDED — `role.write`**: granting a permission *is* a role mutation; no catalog
change. (b) new `permission.write` builtin — semantically finer, but changes the `036a`
25-row seed, its shape test, and the console copy (`024b`) — a catalog task, not a PEP
task.

**Q6 — `NewRouter` signature?**
(a) **RECOMMENDED — fixed `pep *PEPConfig` parameter** before the variadic routes:
enforcement sits *inside* the choke point (a route cannot be mounted unwrapped); breaking,
but all 9 call sites are in-repo and updated in the same change (nil is legal and
fail-closed). (b) `gateway.ApplyPEP(cfg, routes) []Route` helper in cmd — no signature
break, but a future caller can forget it (fails *open* — the exact defect this design
closes). (c) functional options — churn for one parameter.

**Q7 — What does "PEP in all data paths" cover?**
(a) **RECOMMENDED — the `/admin/v1` surface is the RBAC data path** (Q-U2(a)); every other
route is *explicitly* classified exempt with a written reason (§3.4) and locked by the
coverage test — "all data paths" = "no route escapes classification", which is exactly what
I11 enforces. (b) also gate the authn/self-service surface with RBAC — wrong model:
citizen flows are ownership-scoped and have no role assignments (would break login,
registration, account).

**Q8 — Does `036c` land principal-on-ctx + the real mutation `Actor`?**
(a) **RECOMMENDED — defer to M3.5** (no speculative ctx key; M3.5 defines the key shape it
needs for `authz.decision.*` anyway and flips `recordMutation`'s actor then; same-change
comment correction). (b) land both now — grows `036c` into the audit task and risks
re-defining the key when M3.5 designs decision rows.
*(Annotation, `036e` build 2026-12-16: **(a) executed** — `036e` §3.5 landed
`WithPrincipal`/`PrincipalFrom` and §3.6 flipped both `recordMutation` sites.)*

**Q9 — Path-mode session delivery to `/admin/v1` (browser)?**
(a) **RECOMMENDED — document + defer to M5.1**: the demo/tests attach the cookie header
explicitly (server-side verification is path-agnostic), a browser in path mode fails closed
(401), and the console's delivery mechanism (API under `/t/{slug}`, a `Path=/` cookie
variant, or host mode) is an M5.1 console decision with its own security review (033 D2
matrix). (b) mint a second `Path=/` session cookie now — widens cookie exposure to every
path and preempts the M5.1 review; rejected as out of scope.

## 9. Grill record

### Round 1 — self-grill (`design-grill`), 2026-12-10

**Priority & scope** (run before drafting): class = **product** (authorization-enforcement
capability the proof gate requires) → required by M3.3 *Done when* → **now**; blast radius
real now (admin routes live on every boot); no later milestone owns the gateway PEP →
decision **now** (recorded in §0.3).

**Restatement**: goal — make the gateway the deny-closed PEP for `/admin/v1` (classify
every route, resolve the session principal, seed tenant ctx, `Check` inside a budget,
answer 401/403) + bootstrap CLI + demo through the PEP. Non-goals — decision audit,
principal-on-ctx/actor, attribute visibility, citizen RBAC, bearer/mTLS carriers.
Contract impact: events none · openapi none · db none (no migration).
Extension surface: `gateway/contract.PrincipalResolver` (interface + session default,
registry sealed until second carrier) and the existing `authzcontract.Checker` registry
(§3.12).

**Grill answers 1–17** (compact): **1** simplest = classification + wrap + gate + wiring;
CLI/demo needed for the allow-path proof and the demo gate — nothing deletable without
losing the *Done when*. **2** alternatives given for every decision (D1 a/b/c, D2 a/b/c,
D4 a/b/c/d + adapter a/b, D5a, D6, D7 a/b/c, D8 a/b/c, Q1–Q9). **3** 10×: admin traffic is
low-QPS; per-request cost = cookie parse + one indexed session read (touch throttled 60 s)
+ one cached/singleflight `Check`; the coverage walk is O(31 routes) — no hot path. **4**
no event subject, no OpenAPI (M5.2 owns), no envelope change. **5** nothing immutable
touched: `EnsureUserAssignment` only appends audit rows; actor stays `"admin"`. **6** no
new rows (the existing assignment INSERT carries `tenant_id,region`, `store.go:736`). **7**
PEP = the `NewRouter` wrap/gate (§3.6); PDP = M3.2's PG checker; deny-closed on every
branch: no resolver / resolver fault / nil checker / checker error / checker timeout /
unclassified / ambiguous / pep-unavailable — all 401/403, never 5xx. **8** no new secrets;
`AUTHZ_PEP_TIMEOUT` env-only; no cookie/session-id in any log or body (F7). **9** gateway
touches no DB itself; the authn adapter and authz checker each use their own module's
store behind contracts; boundary = `modules/<a>` → `modules/<b>/contract` only
(`check-boundaries.sh:77`) — gateway → `authz/contract` + `tenancy` legal. **10** no PEP
writes; `EnsureUserAssignment` = one tx (insert+bump+audit), no outbox — exactly mirrors
the API path (authz emits no events). **11** no new `go.mod`; layout holds. **12** seams +
defaults + sealing recorded in §3.12 (§0b filter). **13** zero new dependencies. **14**
minimal diff: two module routers gain one field per route; the bulk is tests (required by
§4). **15** verify = §10 (`make check`/`make test-integration`/`make docs-links` + I11
coverage walk + I12/live PDP-down 403 + `make demo`); rollback = §6 pure revert. **16**
serves M3.3 row 3.3, *Depends* M3.2 ✓ → *Done when* "PEP in all data paths; PDP-down ⇒
denied shown live" — both sentences map to I11 and I12/live. **17** extensiveness: after
the F1–F8 fixes below, no remaining guess — every signature, file, wiring line, env step
and assertion is pinned (see dispositions).

**Failure-mode probes**: **P1** pass — no SQL in the PEP; `EnsureUserAssignment` runs only
inside `tenancy.Begin` (fixed `deps.Pool`→`deps.TenantPool`, F6). **P2** pass — deny
bodies are uniform per status (no reason field), 401 for every no-principal branch
(incl. store fault), CLI output identical on first and idempotent run. **P3** pass — no new
exported sentinels; every infra path resolves to deny; F7 removed the session-id credential
from log lines. **P4** fail → fixed: F1 (pepCfg scope/shadowing), F2 (env construction),
F3 (deny signature), F6 (AdminDeps field), F8 (checker construction), F10 (dead/duplicate
doc rows); after fixes every new member has ≥1 caller (`SessionID` removed for having
none). **P5** pass — no shared validation/normalizer touched. **P6** pass — stale artefacts
enumerated and corrected same-change: `store.go:894` actor comment (→ M3.5, §5.7), gateway
README "no auth enforcement" non-goal (§5.1), the §3.1 duplicate row (F10).

**Findings — 11 (0 BLOCKER, 4 MAJOR, 5 MINOR, 2 NIT), all applied before Round 2:**

| # | Sev | Finding (evidence) | Disposition |
|---|---|---|---|
| F1 | MAJOR | `pepCfg` declared *inside* the `dsn` block (closes `main.go:176`) but consumed by `NewRouter` at `:184` outside it — compile error / structural guess. Worse: hoisting *both* vars invites Go's `:=` outer-scope shadowing (an inner redeclare would silently leave `pepCfg.Resolver` nil = permanent 401) | **Applied** — §3.10 rewritten: only `pepCfg` hoisted next to `var routes` (`:105`); `principalResolver` stays block-local via `wireAuthn`'s short declaration; shadowing hazard documented in the snippet comment |
| F2 | MAJOR | pep-integration environment specified as "the shared env **plus**…" — the how (which option, what order, where the session comes from) was an implementer guess | **Applied** — §4 now enumerates the exact `oidcEnvOpts.pep` steps 1–6 (env set, `wireAuthz` append, `SeedBuiltin`, once-per-binary checker, real resolver, A6 + `EnsureUserAssignment`, `adminCookie` helper) and pins `testPEP` as the default for all other envs |
| F3 | MAJOR | `deny(...)` snippets passed human strings ("authentication is required") that read as `detail` — contradicting Q4(a) *no detail*; `problem` struct referenced but never defined | **Applied** — §3.6/§3.7: `deny(w, status, code)` + `denyHandler(status, code)` (strings moved to slog), `problem` struct defined, closed set pinned at five codes |
| F4 | MAJOR (security) | PEP warn line logged `session_id` — but the session id **is** the cookie value (`resolver.go:36-43` → `GetFresh(id)`): logging a live session credential (034b log-scrub discipline); it also left `Principal.SessionID` as the struct's only caller (P4) | **Applied** — `SessionID` removed from `contract.Principal` (§3.5, with the credential rationale + rule-10 note), removed from the gate log, U14 updated, §7 carry-forward: M3.5 may widen the struct in its own design |
| F5 | MINOR | `main.go` has no `authzcontract` import today — the §3.10 snippet would not compile as written | **Applied** — import noted in §3.10 bullets |
| F6 | MINOR | `EnsureUserAssignment` semantics cited `deps.Pool` (field is `TenantPool`, `admin.go:28`), omitted the CLI's exact deps (`NewTenantPool`/`audit.NewStore`/`NewPrincipalReader` per `authz.go:34-39`), and hand-waved the conflict path | **Applied** — §3.9 corrected with `store.go:735-744` mechanics (ON CONFLICT DO NOTHING → `RowsAffected==0` ⇒ `ErrConflict` *before* bump) + full CLI deps + P2 note (identical output on rerun) |
| F7 | MINOR | `wireAuthn` return type quoted as `gwycontract.PrincipalResolver` in a file that imports gateway contract as `contract` (`authn.go:23`) | **Applied** — §3.1/§3.10 corrected to `contract.PrincipalResolver` |
| F8 | MINOR | I12 routed the real-PDP timeout through `wireAuthzChecker` + env — races the once-per-binary registry the same file also depends on | **Applied** — I12 constructs `authz.NewPGChecker` directly (exact `authz.go:84-90` deps, field names verified); the env-knob live walk stays §10 |
| F9 | MINOR | §0b extensibility filter not recorded in the doc (seam/default/contract/when-not-to-seam) | **Applied** — new §3.12 |
| F10 | NIT | §3.1 listed `cmd/asmita/authn.go` twice (wireAuthn row + `runSeedOIDCConformance` row) | **Applied** — merged into one row (stderr print verified safe: `oidc-conformance.sh:98` captures nothing) |
| F11 | NIT | chi may report HEAD variants during the coverage walk; I11 had no fold rule | **Applied** — noted as a build-time fold rule in §3.8/§11 (HEAD on `/assets/*` is a real registration; synthesized HEAD-on-GET folds onto its GET sibling) |

**Verdict Round 1: APPROVED WITH CHANGES — all 11 findings applied above; changed parts
re-checked (F1 §3.10, F3 §3.6/§3.7, F4 §3.5, F6 §3.9, F2/F8 §4) and the re-check surfaced
nothing new.**

### Round 2 — independent `design-critic` (subagent `ses_da1911284ffezGbWZs7rzNOzDY`), 2026-12-10

**Verdict: APPROVED WITH CHANGES** — 9 findings (0 BLOCKER · 1 MAJOR · 3 MINOR · 5 NIT);
probes P1/P2/P3/P5 pass; P4/P6 failed as filed. All applied:

| # | Sev | Finding (evidence) | Disposition |
|---|---|---|---|
| C1 | MAJOR | The pep env's `sync.Once` + `wireAuthzChecker` call contradicts `036b:714` "No other test calls `wireAuthzChecker`" + `authz_integration_test.go:150` "SINGLE successful call"; duplicate `Register` errors, and TTL pairing (100 ms vs default 30 s) is `-shuffle`-order-dependent | **Applied** — §4 step 3 rewritten: the env builds its checker **directly** via `authz.NewPGChecker` (exact `authz.go:84-90` deps, explicit `CacheTTL`) — registry untouched, no `036b` amendment, shuffle hazard stated, `Default()` production path covered by `036b`'s own tests + the §10 live walk |
| C2 | MINOR | I7/I8 fixture routes had no specified injection path into the env's router | **Applied** — §4 new step 7: `oidcEnvOpts.extraRoutes []contract.Route` appended before `NewRouter`, with the exact two fixture routes named |
| C3 | MINOR | `denyReason(cerr, d)` called (`:502`) but defined nowhere | **Applied** — defined in §3.6 (`pdp_error` / `not_permitted`, slog-only) + added to the §3.1 inventory row |
| C4 | MINOR | §5 item 5 pointed at a STRUCTURE "CLI row" that does not exist and mislocated the env table (it is `### Environment variables` under §6, `STRUCTURE.md:312`) | **Applied** — §5 item 5 split: dep edges → §5, env row → §6 table, CLI list → `cmd/asmita/README.md` (item 4) |
| C5 | NIT | `authz.go:33` log-line update instruction gave no replacement string | **Applied** — pinned: old string + exact new string "authz admin API enabled (RBAC-enforced by the gateway PEP)" |
| C6 | NIT | "8 call sites" — actual is 9 (main + 8 test sites) | **Applied** — both occurrences (`§3.2 D1(a)`, `Q6`) now read "9 call sites, 1 production" |
| C7 | NIT | `noPrincipalResolver` double had no enumerated consumer | **Applied** — dropped from the §3.1 doubles list (`testPEP` = fixed principal + allow-all covers every env) |
| C8 | NIT | demo `$EMAIL` consumed at step 6 but never bound | **Applied** — step 5 pins `EMAIL="demo-$(date +%s)@example.com"` + concrete `name`/`method`/`password`/`confirm` values in the curl |
| C9 | NIT | manifest anchors clipped (`cookie.go:25-39` missed `siblingName` at `:45-52`; `register…:56-70` missed `regCookie` ending `:74`) | **Applied** — widened to `cookie.go:19-52` and `register_integration_test.go:61-74` (both §9 manifest + demo step 5) |

**Targeted re-grill of changed parts (§4 env steps, §3.6 `denyReason`, §5 docs list,
§3.1 inventory, §3.9 demo)**: the re-check surfaced nothing new — C1's direct-construction
choice keeps `036b` closed (no cross-doc amendment), every C-finding's fix is internally
consistent with Round 1's applied set (F8's I12 already used the same direct-construction
pattern; C1 now extends it to the env).

**Gate met (two consecutive rounds with no unapplied findings): doc is ready for user
review.**

## 10. Verify record (build)

**Verified 2026-12-12** (all exit statuses captured):

| Command | Result |
| --- | --- |
| `make check` | **exit 0** — gofmt clean (after `gofmt -w` on `cmd/asmita/pep_integration_test.go` + `modules/authn/pep.go`), lint, boundary, all unit suites green |
| `make test-integration` | **exit 0** — 55 packages `ok`, **0 `FAIL`** (`cmd/asmita` 137.679s incl. the PEP suite) |
| `make docs-links` | **exit 0** — 492 links (class L: 194, class C: 298); also runs inside `make check` |

**I1–I12 all PASS** (`cmd/asmita/pep_integration_test.go`; names mirror §4's plan):
`TestPEPGatewayEnforcement` — **I1 no principal** ⇒ 401 problem+json, no user data ·
**I2 session without a role** ⇒ 403 `access_denied`, log carries the PDP deny reason ·
**I3 tenant-admin session** ⇒ 200 allow path through the real catalog · **I4 PDP-down
branches** (nil checker ⇒ 403 `checker unavailable` · erroring fake ⇒ 403 `pdp_failure` ·
real `NewPGChecker` `Timeout: 1ns` ⇒ 403; handler-not-reached each time) · **I5
cross-tenant session** ⇒ 401 (session invisible under tenant A's ctx — rule 4) · **I6
exempt without a principal** ⇒ `/healthz` 200 + asset path not 401/403 · **I7 unclassified
route** ⇒ 403 with a valid session · **I8 both-fields route** ⇒ 403 with a valid session ·
**I9 bootstrap idempotent + CLI** (`EnsureUserAssignment` twice ⇒ one bump, metadata-only
audit; `-email` path through `runAuthzGrant`) · **I10 idempotency under PEP**
(byte-identical replay kept; denied POST claims no `idempotency_keys` row);
`TestPEPCoverageWalk` — **I11** chi route-set equality ⇄ (31-row gated table ∪ exact
exempt set), table ⇄ `authz.BuiltinPermissions` membership, dynamic 401 walk over every
gated row, `/healthz` 200; `TestPEPPDPTimeoutHTTP` — **I12** real 1ns checker ⇒ 403
`access_denied` through the HTTP stack, 0 rows written.
(Unit `U3 resolver fault` ⇒ **401** + one `Warn` line — §3.7/§4 U3, proven in
`modules/authn/pep_test.go`, not an I-case.)

**Live walks (Done-when, real binary + real Postgres, 2026-12-12):**

1. `make demo` green **through the PEP** — migrate ×4 → seed (`tenant_id=01a1eaa5-…`) →
   gateway up → A6 registration (`303` + `asmita_session` cookie) → `authz-grant`
   (`role=tenant-admin subject=… tenant=…`) → `POST /admin/v1/users` `201` → byte-identical
   replay → `GET /admin/v1/users/{id}` `200` → `admin-prove` OK
   (`users=1 audit_user_create=1 idempotency_rows=…`) → log tail.
2. **No session** ⇒ `HTTP 401`, `Content-Type: application/problem+json`,
   `{"type":"about:blank","title":"Unauthorized","status":401,"code":"unauthenticated"}`.
3. **Granted session** ⇒ `HTTP 200` with `{"items":[…]}`.
4. **PDP-down shown live** — `AUTHZ_CHECK_TIMEOUT=1ns` server + valid session ⇒
   `HTTP 403`, `application/problem+json`,
   `{"type":"about:blank","title":"Forbidden","status":403,"code":"access_denied"}`;
   POST body `timeout-user@…` written **0** times (grep count 0).

## 11. Manifest

- **Research inputs**: `docs/research/2026-12-09-technical-gateway-pep.md` (synthesis D1–D8:
  D1 in-process PEP · D2 permission-on-route + coverage test · D3 admin-only · D4 session
  carrier seam · D5 401/403 RFC 9457, never 503 · D6 explicit exempt list · D7 no bypass env
  · D8 CI failing-checker + live PDP-store-down 403) + 5 axis notes (placement, principal
  carriers, deny semantics, bootstrap, test strategy) in
  `docs/research/2026-12-09-technical-gateway-pep/`.
- **Recon evidence (file:line anchors used above)**: `gateway.go:29-57` (NewRouter,
  health), `contract/route.go` (Route), `directory/internal/httpapi/router.go:12-41`
  (19 routes), `authz/internal/httpapi/router.go:12-36` (12 routes),
  `authz/internal/catalog/seed.go:33-58` (25 permissions), `store.go:706-759`
  (assign+bump+audit in one tx), `handler.go:60,73-140` (tenancy.Begin + idempotent flow),
  `session/resolver.go:30-55` (Resolve contract), `session/cookie.go:19-52`
  (mode-aware names + sibling fallback), `session/store.go:213+`
  (`issuer.TenantFromContext` only), `mount.go:68,109-115,144-145` (tenant seeding, flows
  prefixes, wildcard routes), `authn.go:28,80-137,145,156` (wireAuthn, Deps, OPRoutes
  store), `authz.go:26-97` (wireAuthz/wireAuthzChecker), `main.go:31-76,106-184,327-372`
  (CLI dispatch, wiring order, admin-prove), `confres/resolver.go` (ResolveEffective),
  `directory/contract/identifiers.go:15` (ResolveSubject), `register_integration_test.go:61-74`
  (a6/regForm/regCookie), `register.go:87-88,340,407` (A6 session at registration, A7 skip),
  `scripts/demo.sh:1-69`, `scripts/check-boundaries.sh:66-78` (contract-only cross-module
  imports), `problems.go:14-37` (house Problem shape), `libs/ui/assets.go:14`
  (`MountPath = "/assets"`).
- **Decisions log (build-time additions land in §11 as they are made)**: D1 (a) placement ·
  D2 (a) route fields + deny-closed rules · D4 (a) session carrier + (a) separate adapter ·
  D5a construction-time checker snapshot · D7 (a) chi-walk coverage test · D8 (a)
  `authz-grant` CLI · Q1–Q9 answered **A** at review (2026-12-10, §8).

### Build-time decisions & deviations (recorded 2026-12-12)

Implementation-faithful choices that differ in letter (not in intent) from §3, plus test/demo
construction decisions — all enumerated so the diff review finds no silent improvisation:

**Production code**

1. `authn/pep.go` `principalResolver` dropped the design's unused `log` parameter/field (no log
   site uses it; a dead field is a lint finding).
2. `EnsureUserAssignment` uses plain `errors.New` validation strings (flag/lookup misuse) — no
   sentinel-error package needed for two static messages.
3. `denyReason` returns `d.Reason` when non-empty, else `not_permitted` — so a PDP that omits
   its reason still produces a non-empty logged reason (never an empty string in the deny log).
4. Gate deny log appends `"err", cerr` **conditionally** (only when the checker returned an
   error) — U5 asserts the field is absent on a clean deny, present on a fault.
5. Resolver-fault log/message text = `"pep: principal resolution failed"` (U3 asserts it).
6. `authz-grant`: diagnostics/audit JSON go to **stderr**, stdout carries exactly one line
   `role=… subject=… tenant=…` (machine-readable; `make demo` greps stdout).
7. `runAuthzGrant` pool = `tenancy.NewTenantPool(ctx, envOr("TENANT_DATABASE_URL", dsn))`
   (honours the split-DSN deployment; falls back to `DATABASE_URL` in dev).
8. Test PEP env sets **both** `DIRECTORY_TENANT_ID` and `DIRECTORY_REGION` (= the fixture
   tenant's `Region` = `"r1"`): `wireAuthz` defaults region `"local"` via `envOr`, and a
   region mismatch would break the RLS GUCs on the very first query.
9. PEP construction in tests passes `Log: logFor(o)` rather than the design's literal
   `testLog()` — identical when `logOut` is nil; I2/I4 log assertions capture through the same
   buffer.
10. Test `e.routes` stays clean (fixture-only extras go to a served-router **copy**) — I11's
    chi set-equality must compare the production route set, not the harness extras.
11. Test PEP env appends `uiRoutes()` — `main.go` mounts `uiRoutes()` unconditionally, so I6/I11
    need the exempt `/assets/*` routes present for a faithful walk.

**`scripts/demo.sh` (§3.9)**

12. The design's sample password `Demo-pass123!` is **13 chars** and 422s against the default
    policy (15/64 + deny-list, `passwordpolicy.Default`) → shipped `Demo-pass12345!` (15 chars,
    not on the deny-list).
13. Old single knob `DIRECTORY_TENANT_ID` (= slug) split: **`DIRECTORY_TENANT_SLUG`** (default
    `acme`, seeds the tenant) + `DIRECTORY_TENANT_ID` now carries the seeded **uuid** (the
    PDP/RLS/admin routes key on the uuid, never the slug); `DIRECTORY_REGION` (default `local`)
    stays the region override for both seed and gateway.
14. `authz-grant` in the demo passes explicit `-region "$REGION"` (the flag defaults to
    `local`, which matches the default `REGION`; explicit keeps an overridden region correct).
15. Fixed base64 32-byte test keys
    (`AUTHN_TOKEN_CRYPTO_KEY=MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY=`,
    `AUTHN_SIGNING_KEY_MASTER=REVNTy1ERU1PLURFTU8tREVNTy1ERU1PLURFTU8tREU=`) + `AUTHN_INSECURE=1`
    (http issuer in dev) — exported so both `seed-oidc-conformance` and the gateway inherit them.

**Tests**

16. C1: the test checker is built **directly** via `authz.NewPGChecker` (single return, no
    error) — never through `wireAuthzChecker`/the registry (construction-time snapshot D5a
    makes registry order irrelevant), and `cache.Open(ctx, DefaultName, cfg)` returns a
    **fresh** memory instance per call (no shared-cache bleed between subtests).
17. `gofmt -w` applied to `cmd/asmita/pep_integration_test.go` + `modules/authn/pep.go`
    (caught by `make check`'s fmt gate before the green run).

### Implementation-critic round (2026-12-13, after build; generator ≠ evaluator)

Independent `implementation-critic` subagent reviewed the full diff cold (best practices +
integration/merge). **Verdict: APPROVED WITH CHANGES** — no blocker, no missing-from-design
code, no extra-beyond-design code; 7 findings, all in-scope, applied:

| # | Sev | Finding | Disposition |
| --- | --- | --- | --- |
| F1 | MAJOR | §10's I1–I12 parenthetical named subtests that do not exist (and mis-stated the resolver fault as 403 — it is **401**, U3/§3.7) | **Applied** — §10 rewritten to the real subtest names (mirroring §4), resolver-fault 401 noted as a unit case; HTML mirrored |
| F2 | MAJOR | `019` §8 Q2 co-assigns the admin-API re-mount to M3.3; `036c` neither builds nor records it | **Applied as deferral** — new §7 carry-forward 6 + `019` §5.2/§8 Q2 narrowing notes: M3.3 ships the deny-closed PEP (item (b)) at the root paths; the re-mount (a)+(c) → `M5.1`/`M5.2`, (d) → `M5.2` OpenAPI. (Building the re-mount would be a design change — not done.) |
| F3 | minor | `main.go:318` stale log "dev-only until M2" | **Applied** — reworded to the PEP-gated posture |
| F4 | minor | `authn/pep.go` comment claimed a nil-Resolver failure path that is actually a boot exit | **Applied** — comment now states: missing deps ⇒ `wireAuthn` error ⇒ `os.Exit(1)`; nil Resolver only when authn disabled |
| F5 | minor | `security/threat-model.md` T2 "partial — PEP wiring is M3.3" + T5 "not built — M3.2/M3.5" stale | **Applied** — T2 ⇒ mitigated (M3.3), T5 ⇒ mitigated (M3.2 seam + M3.3 HTTP proof; decision audit M3.5) |
| F6 | minor | `EnsureUserAssignment` nil-deps panic risk (no fail-fast like `NewPrincipalResolver`) | **Applied** — guard + new unit test `TestEnsureUserAssignmentValidatesBeforeTouchingDeps` (`modules/authz/admin_test.go`) |
| F7 | minor (close-step) | `036` §6 SD row + `MILESTONES` row 3.3 said "admin + citizen" (contradicts Q-U2(a)) | **Applied** — `036` §6 row rewritten admin-only with the approved `036c` link; `MILESTONES` wording corrected **with the tick** (separate `MILESTONES:` commit) |

**Re-verify after corrections (2026-12-13):** `make check` **exit 0** ·
`make test-integration` **exit 0** (55 pkgs, 0 `FAIL`; `cmd/asmita` 89.948s) ·
`make docs-links` **exit 0** (492 links).
