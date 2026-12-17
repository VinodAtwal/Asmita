# modules/gateway

> Dossier per `docs/TEMPLATE`-style module README. Owner: platform.
> Layout/rules: `docs/STRUCTURE.md`. Design: `docs/designs/M0-foundation/004-gateway-module.md` (D004).

## Role (one line)

HTTP edge of the single `cmd/asmita` binary: chi router, correlation
(`X-Request-ID`), health/readiness surface, OTel `http.request` root span, the
**deny-closed policy enforcement point (PEP)** for classified routes (M3.3), and the
**decision-audit write** those gates emit (M3.5).

## Responsibilities

- Route registration: `gateway.NewRouter(log, registry, pepCfg *PEPConfig, routes ...contract.Route)`
  mounts every route through the PEP wrapper (`pep.go wrap`) via chi's `r.Method` — a route
  cannot be mounted unwrapped, so classification is structural (036c D1(a)); health routes
  are built-in and exempt. Domain routes are mounted by `cmd/` from M0.6 (demo probe) and
  M1+ on.
- **PEP enforcement** (036c): per request, in fixed order — classification rules →
  `tenancy.WithTenant` (the env-pair tenant, never request input) → principal from the
  `contract.PrincipalResolver` session carrier → `authz/contract.Checker.Check` under an
  outer `AUTHZ_PEP_TIMEOUT` budget. Deny split: no principal ⇒ **401** `unauthenticated`
  (+ `WWW-Authenticate: Bearer realm="asmita"`), Check deny/fault ⇒ **403** `access_denied`;
  never 5xx, never fail-open. The RFC 9457 problem body is gateway-owned and carries only
  `type/title/status/code` — one of five closed codes (`unauthenticated`, `access_denied`,
  `unclassified_route`, `ambiguous_route`, `pep_unavailable`) — never reason/permission/
  subject detail. Exempt routes (`Route.Exempt`) skip RBAC entirely; `Permission` and
  `Exempt` both set ⇒ 403 `ambiguous_route`, neither ⇒ 403 `unclassified_route`; a nil
  `*PEPConfig` is legal and fail-closed (gated ⇒ 403 `pep_unavailable`). Route → permission
  map + the exact exempt set: `docs/designs/M3-authorization/036c-gateway-pep.md` §3.4.
- **Decision audit** (036e M3.5): every `gate()` outcome **after a principal resolves** —
  allow, Check deny, Check error, nil checker — writes one `authz.decision.{allow,deny}` row
  through the injected `audit/contract.DecisionAuditor` (`PEPConfig.Auditor`; nil ⇒ rows
  skipped with a construction `Warn`, never a failed request). No rows for 401s (no principal
  to attribute), resolver faults, or classification denies (they run before principal
  resolution) — one row per **enforcement event**, cache hits included. The insert is bounded
  by `decisionAuditTimeout` (100ms) and a write error is logged and dropped: audit evidence
  must never become an availability lever. Payload = `{resource_type, resource_id, reason,
  policy_version?, session_id?}` — `session_id` only when the principal carries one (§8 Q8 =
  b) and **never into a log line** (C8). After resolution the PEP also seeds
  `contract.WithPrincipal` so handlers can read the subject (the mutation `Actor`, 036e §3.6).
- Correlation middleware: validate/accept `X-Request-ID` (≤128 printable ASCII, via
  `libs/ids.Valid`) or mint UUIDv7 (via `libs/ids.New`); echo header; attach request-scoped
  `slog` logger carrying `uuidv7` + `request_id`; seed the request context with both the
  correlation id and the operation id (uuidv7) via `contract.WithRequestIDs`, readable by
  any handler with `contract.RequestID(ctx)` / `contract.OpID(ctx)`; emit one `http.request`
  OTel root span per request (span/status/duration, attrs linked to log ids); one log line
  per request.
- Health endpoints:
  | Endpoint | Semantics | Auth |
  | --- | --- | --- |
  | `GET /healthz` | liveness, always 200 while process runs | none (M4 re-decision) |
  | `GET /readyz` | aggregates critical checks → 200/503, `{status}` | none (M4 re-decision) |
  | `GET /health/details` | full check matrix + `uptimeSeconds` → 200 (ok/degraded) / 503 (down) | none (M4 re-decision; production must gate — D004 Q4) |

## Non-goals

- No domain/data routes, no proxying, no DB, no events. The PEP does not authenticate
  credentials itself (it consumes the authn session resolver seam), does not evaluate
  policy (it consumes the authz `Checker`), and never writes business/audit rows for the
  handlers — its only writes are its own decision rows, through the injected
  `DecisionAuditor` seam (no shared tx, no schema access).

## Schema / DB

None — deliberate shape exception (no `migrations/`), per D004 §2.3.

## Contracts

- **Exposes** (`modules/gateway/contract`, the only import surface for other modules):
  - `Checker` interface (`Name`, `Kind` subsystem|dependency, `Critical`, `Check`),
    `Registry` (`Register`, `Run` → `Report{Status ok|degraded|down, UptimeSeconds, Checks[]}`),
    `Result`/`CheckResult`/`Status`/`Kind` types.
  - `gateway.NewRouter(log, registry, pepCfg *PEPConfig, routes ...contract.Route) http.Handler` +
    `gateway.SelfCheck()` (consumed by `cmd/`).
  - `gateway.PEPConfig{Resolver contract.PrincipalResolver, Checker authzcontract.Checker,
    Auditor auditcontract.DecisionAuditor, Tenant tenancy.Tenant, Timeout time.Duration,
    Log *slog.Logger}` (built by `cmd/`; nil `Auditor` ⇒ decision rows skipped with a
    construction `Warn`; nil cfg ⇒ fail-closed).
  - `contract.Route{Method, Path, Handler, Permission, Exempt}` (variadic mount argument;
    `Permission`/`Exempt` are the 036c classification contract), the `PrincipalResolver`
    seam (`ResolvePrincipal(*http.Request) (Principal, error)`), the widened
    `contract.Principal{Subject, SessionID}` (optional session id, payload-only downstream —
    never logged; `036e` §8 Q8 = b, the path the `036c` F4 comment pre-authorizes), the
    principal context accessors `contract.WithPrincipal(ctx, p)` / `contract.PrincipalFrom(ctx)`
    (the PEP seeds them; handlers read the mutation `Actor`), and the context
    accessors `contract.RequestID(ctx)` / `contract.OpID(ctx)` (consumed by audit demo
    handler at M0.6, domain handlers at M1+).
- **Consumes**: `modules/authz/contract` (`Checker`/`Principal`/`Resource`/`Decision` —
  contract-only edge), `modules/audit/contract` (`DecisionAuditor` — contract-only edge:
  `RecordDecision(ctx, Entry)`, injected from `cmd/`) and `libs/tenancy` (`Tenant`,
  `WithTenant`) for the PEP; nothing else.
- Checkers register from `cmd/`: gateway self now; `postgres`+`nats` (M0.5), outbox lag
  (M0.7), PDP reachability (M4).

## Events

None.

## Config (env-only)

| Var | Default | Meaning |
| --- | --- | --- |
| `HTTP_ADDR` | `:8080` | listen address |
| `AUTHZ_PEP_TIMEOUT` | `200ms` | the PEP's outer `Check` budget (envDuration; `<=0` ⇒ default). Deliberately > the PDP's `AUTHZ_CHECK_TIMEOUT` (100ms) so the PDP's deny-on-timeout fires first; the PEP budget is the outer belt for a wedged checker (036c §3.6) |

## Dependencies

`go-chi/chi/v5` (D004 §2.1), `google/uuid` (wrapped by `libs/ids`), `go.opentelemetry.io/otel`
(tracing API for the root span), contract edges `modules/authz/contract`,
`modules/audit/contract` (the `DecisionAuditor` seam, M3.5) + `libs/tenancy`
(the PEP) — inventory: `STRUCTURE.md` §5.

## Invariants

1. Every response carries `X-Request-ID` (echoed or generated).
2. `readyz`/`details` status is derived only from the checker registry — critical fail ⇒ `down` ⇒ 503; non-critical fail ⇒ `degraded` ⇒ 200.
3. Health checks are side-effect-free and finish within 1s each (registry timeout).
4. No request ever reaches a handler without a request id in context (`contract.WithRequestIDs`
   seeds both ids in the middleware); `contract.RequestID`/`OpID` return "" only when the
   context was forged (documented contract caveat).
5. Every request log line carries `uuidv7` + `request_id`; every request emits one
   `http.request` OTel span (no-op tracer unless export endpoint configured).
6. **Deny-closed PEP**: a classified route without principal/checker/allow never reaches
   its handler; the PEP answers 401/403 only (never 5xx) and never leaks
   reason/permission/subject into a response body (036c §3.6/§3.7).
7. **One decision row per enforcement event** (M3.5 `036e`): after a principal resolves,
   every gate outcome — allow, Check deny, Check error, nil checker — writes exactly one
   `authz.decision.{allow,deny}` row; a Check cache hit still counts (one row per request,
   not per PDP query). 401s, resolver faults and classification denies write none (they run
   before principal resolution). Nil `Auditor` is the only skip, and it Warns at
   construction.
8. **Audit evidence never becomes an availability lever**: the insert runs under its own
   100ms context; a failed insert is logged (correlation id, never the payload) and the
   request proceeds to its real answer.
9. **`session_id` is payload-only** (§8 Q8 = b): it reaches the decision row's JSON payload
   and nothing else — never a log attribute, error string or response field. The resolver
   copies it from the live session; a principal without one omits the key entirely
   (absent, not `""`).

## Paths

`/healthz`, `/readyz`, `/health/details` (root-level, not under `/v1` — ops endpoints).

## Milestones touched

M0.4 (this module), M0.5 (uuidv7+corr-id log attrs, OTel root span), M0.6 (variadic
`contract.Route` mounting + corr-id/op-id context accessors for the demo probe),
M1.0+ (definition routes mount here), M0.7 (outbox-lag checker joins registry),
M3.3 (deny-closed PEP — `pep.go`, `PEPConfig`, `Route.Permission`/`Exempt`,
`PrincipalResolver` seam; design `036c`),
M3.5 (decision audit — `PEPConfig.Auditor`, `decide()` write, `Principal.SessionID` +
context principal accessors; design `036e`).
