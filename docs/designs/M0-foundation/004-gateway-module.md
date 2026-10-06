# D004 — Gateway module: HTTP edge, correlation, health (modules/gateway)

| | |
| --- | --- |
| **Status** | `APPROVED` <!-- DRAFT · IN REVIEW · APPROVED · IMPLEMENTED · SUPERSEDED · REJECTED --> |
| **Task** | M0.4 — first module per D001/STRUCTURE checklist |
| **Author / date** | opencode, 2026-10-06 |
| **Approved by / date** | user, 2026-10-06 |
| **Supersedes / superseded by** | — |

## 1. Proposal (restate)

- **Goal**: new module `modules/gateway` — chi router exposing `/healthz` + `/readyz`
  **plus extended health `/health/details`** (per-subsystem/dependency check matrix),
  correlation middleware (`X-Request-ID` in → context + echoed out → present in every gateway
  log line), wired into `cmd/pramanik` which owns the listener + graceful shutdown on `:8080`
  (env `HTTP_ADDR`).
- **Non-goal**: no domain endpoints (definitions routes mount in M1 via their module's
  handler), no auth enforcement (M4), no rate limit/proxying, no DB.
- **Contracts touched**: events: none · openapi: none (health ops are ops endpoints, not
  product API — documented in the module README) · db: none.

## 2. Key decisions

1. **Router: `go-chi/chi/v5`** (STRUCTURE §5 left this open) — plan/03-aligned, middleware
   idioms, tiny; stdlib `net/http` mux would work but buys nothing here.
2. **Gateway is a library module, not a `main`**: it exports
   `gateway.NewRouter(log *slog.Logger) http.Handler`; **`cmd/pramanik` owns the process**
   (listener, `errgroup`, graceful shutdown on SIGINT/SIGTERM). Keeps D001's single binary —
   no `services/gateway` main ever exists.
3. **Shape deviation, deliberate**: no `contract/` (nothing consumes the gateway — it is the
   consumer edge) and no `migrations/` (no DB). README documents the exception; every other
   module keeps the full shape.
4. **Correlation**: middleware accepts inbound `X-Request-ID` (validated: ≤128 chars,
   printable ASCII, else replaced) or generates a UUIDv7 (`google/uuid`, already a dep);
   stores in `context`; echoes the header on the response; gateway handlers log via
   `slog` with that attribute.
5. **Health semantics — three endpoints**:
   - `/healthz` — liveness only: 200 while the process runs (k8s-style probe, no body detail).
   - `/readyz` — readiness: aggregates **critical** checks from the registry → 200 / 503,
     minimal body `{status}`.
   - `/health/details` — **extended health matrix** (user request, 2026-10-06): JSON listing
     every registered check with `name`, `kind` (`subsystem` | `dependency`), `status`
     (`pass` | `degraded` | `fail`), `critical` bool, `latencyMs`, `detail`, plus process
     `uptimeSeconds` and overall `status` (`ok` | `degraded` | `down`). HTTP 200 unless a
     critical check fails (then 503); a failing non-critical check ⇒ 200 + `degraded`.
   - **Check registry** (interface + registry, rule 6): `health.Checker` = `Name() string;
     Kind() CheckerKind; Check(ctx) Result`. Registry lives in the gateway; **cmd/ wires
     checkers in** as subsystems appear — M0.4 registers the gateway self-check only;
     M0.5 adds `postgres` + `nats` dependency checkers, M0.7 outbox-lag, M4 PDP reachability.
     `readyz` and `/health/details` consume the same registry (both have a real consumer now —
     not speculative).
   - All three endpoints **unauthenticated for now** — deny-closed applies to data routes only;
     exposing internal detail must be re-decided at M4 (and by infra in production) — README note.
6. **Split vs M0.6**: M0.4 delivers corr-id + JSON logging *inside the gateway* only;
   M0.6 later adds the OTel export stub + shared logging/ID conventions — no extraction or
   rework of M0.4 (gateway stays the owner of its middleware).
7. **Future mounting**: from M1, `modules/definitions` exposes its handler through its
   `contract/` and `cmd/pramanik` mounts it on the gateway router — decided now so the
   router API (`Mount`) is right; nothing implemented until M1.

## 3. Alternatives considered

| Alternative | Why rejected |
| --- | --- |
| stdlib `net/http` mux | viable (Go 1.26 patterns) — but chi is plan-endorsed, one small dep, middleware chain is the point of this task |
| `main.go` inside `modules/gateway` | contradicts D001: exactly one deployable in `cmd/pramanik` |
| Proxy to internal services (sidecar/edge pattern) | no other processes exist (D001) — mounting in-process is the whole idea |
| Reuse a shared `libs/httpx` middleware package now | one consumer; extract at second use (STRUCTURE rule 8) |
| Fold detail into `/readyz` (one endpoint, richer body) | probes need a cheap, stable answer; mixing detail in breaks k8s-style semantics and couples probe cost to matrix depth — three endpoints, one registry |

## 4. Grill answers (Q1–16)

1. **Simplest**: 1 router + 1 middleware + 2 health handlers + cmd wiring + 3 tests. Deletable: nothing — each piece is in the *Done when*.
2. **Alternatives**: §3 with costs stated. ✓
3. **Breaks at 10x**: single `net/http` listener is fine far past our load; extraction trigger (D001 §4) moves the whole module behind a process boundary unchanged.
4. **Events/OpenAPI**: untouched (§1). ✓
5. **Published blobs**: untouched. ✓
6. **Rows**: none (no DB). ✓
7. **PEP/PDP**: not yet; all three health endpoints exempted *for now* with README note —
   M4 review must re-decide (recorded as counter-question Q2). `/health/details` additionally
   surfaces internal topology to any caller — production must gate it (network policy or auth)
   before M4; recorded as Q4.
8. **Secrets/PII**: `X-Request-ID` values are logged — bounded/validated (§2.4), no new secret paths. ✓
9. **Other module's DB**: none. ✓
10. **One tx**: none. ✓
11. **Layout**: new module per STRUCTURE §7 checklist; `cmd/` wires; go.work + Makefile discovery automatic via `go list`. ✓
12. **SPI**: none. ✓
13. **Deps**: `chi/v5` (first needed now → STRUCTURE §5 row updated M0.4 → chosen); `google/uuid` already present.
14. **Minimal diff**: router + 1 middleware + 3 handlers + checker registry + tests + README
    + go.work entry. The registry ships with exactly one checker (gateway self) and the two
    consumers that need it — no speculative code.
15. **Proof**: `make check` green + live smoke: run `cmd/pramanik`; `curl /healthz` + `/readyz`
    → 200; `curl /health/details` → matrix with `gateway` check passing; request id echoed;
    rollback = revert (module not yet imported elsewhere).
16. **Serves**: M0.4 *Done when* exactly; unblocks M0.6 correlation conventions and M1 handler mounting. ✓

## 5. Verdict

**`APPROVED WITH CHANGES` (self-grill)** — applied: (a) inbound request-id validation + length cap (§2.4), (b) health-endpoint auth exemption marked as an M4 re-decision (§2.5), (c) future `Mount` API decided now (§2.7), (d) extended `/health/details` matrix + checker registry folded in per user request (§2.5).

## 6. Counter-questions & corrections

| # | Question (who, date) | Answer | Resulting change |
| --- | --- | --- | --- |
| 1 | Is the gateway a module or just part of `cmd/`? | Module: it has real behavior (routing, corr, later tenant resolution + PEP) and must be testable in isolation; `cmd/` only wires it. | §2.2 |
| 2 | Are `/healthz`+`/readyz` allowed unauthenticated under deny-closed? | Yes for liveness/readiness (no data exposed), but this must be revisited explicitly at M4. | §2.5 + this log |
| 3 | **add extended health which shows detailed matrix about internal sub systems and dependent systems** (user, 2026-10-06) | Added `/health/details` + shared `health.Checker` registry (subsystem/dependency kinds, critical flag, latency, pass/degraded/fail); readyz aggregates criticals; checkers join as subsystems land (M0.5 postgres/nats…). | §2.5, §4.14/15, §3 |
| 4 | Who may read `/health/details` (internal topology)? | Open at M0.4 (dev); production gating (network/auth) is an M4+ re-decision alongside Q2. | §2.5, §4.7 + this log |

## 7. Approval record

| Date | Who | Decision | Evidence |
| --- | --- | --- | --- |
| 2026-10-06 | user | **APPROVED** — chi router, library-module shape, correlation, three health endpoints + checker registry (incl. extended `/health/details` matrix) | this conversation |

## 8. Consequences & rollback

- chi joins the dependency inventory (§5 row flips "chosen").
- `modules/gateway` README dossier written from `docs/templates/module-readme.md` (required by STRUCTURE §7).
- Rollback: remove module + go.work entry — no consumers exist yet.
- **Done when**: user approves → module scaffolded + wired → `make check` green → live
  smoke (`/healthz` + `/readyz` → 200; `/health/details` shows the check matrix;
  `X-Request-ID` echoed + in logs) → M0.4 closed.
