# modules/gateway

> Dossier per `docs/TEMPLATE`-style module README. Owner: platform.
> Layout/rules: `docs/STRUCTURE.md`. Design: `docs/designs/M0-foundation/004-gateway-module.md` (D004).

## Role (one line)

HTTP edge of the single `cmd/pramanik` binary: chi router, correlation
(`X-Request-ID`), health/readiness surface, OTel `http.request` root span, later tenant
resolution + PEP.

## Responsibilities

- Route registration: `gateway.NewRouter(log, registry, routes ...contract.Route)` mounts
  registered handlers via chi's `r.Method`; health routes are built-in. Domain routes are
  mounted by `cmd/` from M0.6 (demo probe) and M1+ on.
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

- No domain/data routes, no auth enforcement, no proxying, no DB, no events.

## Schema / DB

None — deliberate shape exception (no `migrations/`), per D004 §2.3.

## Contracts

- **Exposes** (`modules/gateway/contract`, the only import surface for other modules):
  - `Checker` interface (`Name`, `Kind` subsystem|dependency, `Critical`, `Check`),
    `Registry` (`Register`, `Run` → `Report{Status ok|degraded|down, UptimeSeconds, Checks[]}`),
    `Result`/`CheckResult`/`Status`/`Kind` types.
  - `gateway.NewRouter(log, registry, routes ...contract.Route) http.Handler` +
    `gateway.SelfCheck()` (consumed by `cmd/`).
  - `contract.Route{Method, Path, Handler}` (variadic mount argument) and the context
    accessors `contract.RequestID(ctx)` / `contract.OpID(ctx)` (consumed by audit demo
    handler at M0.6, domain handlers at M1+).
- **Consumes**: nothing.
- Checkers register from `cmd/`: gateway self now; `postgres`+`nats` (M0.5), outbox lag
  (M0.7), PDP reachability (M4).

## Events

None.

## Config (env-only)

| Var | Default | Meaning |
| --- | --- | --- |
| `HTTP_ADDR` | `:8080` | listen address |

## Dependencies

`go-chi/chi/v5` (D004 §2.1), `google/uuid` (wrapped by `libs/ids`), `go.opentelemetry.io/otel`
(tracing API for the root span) — inventory: `STRUCTURE.md` §5.

## Invariants

1. Every response carries `X-Request-ID` (echoed or generated).
2. `readyz`/`details` status is derived only from the checker registry — critical fail ⇒ `down` ⇒ 503; non-critical fail ⇒ `degraded` ⇒ 200.
3. Health checks are side-effect-free and finish within 1s each (registry timeout).
4. No request ever reaches a handler without a request id in context (`contract.WithRequestIDs`
   seeds both ids in the middleware); `contract.RequestID`/`OpID` return "" only when the
   context was forged (documented contract caveat).
5. Every request log line carries `uuidv7` + `request_id`; every request emits one
   `http.request` OTel span (no-op tracer unless export endpoint configured).

## Paths

`/healthz`, `/readyz`, `/health/details` (root-level, not under `/v1` — ops endpoints).

## Milestones touched

M0.4 (this module), M0.5 (uuidv7+corr-id log attrs, OTel root span), M0.6 (variadic
`contract.Route` mounting + corr-id/op-id context accessors for the demo probe),
M1.0+ (definition routes mount here), M0.7 (outbox-lag checker joins registry).
