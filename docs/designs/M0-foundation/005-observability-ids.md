# D005 — Observability & distributed IDs: UUIDv7, correlation, slog JSON, OTel stub

| | |
| --- | --- |
| **Status** | `APPROVED` <!-- DRAFT · IN REVIEW · APPROVED · IMPLEMENTED · SUPERSEDED · REJECTED --> |
| **Task** | M0.5 — Distributed IDs (UUIDv7), correlation middleware, `slog` JSON logging, OTel export stub |
| **Author / date** | opencode, 2026-10-07 |
| **Approved by / date** | user, 2026-10-07 |
| **Supersedes / superseded by** | extends D004 (gateway correlation/health); nothing superseded — no gateway rework |

## 1. Proposal (restate)

- **Goal**: make every **request-scoped** log line carry a server-minted **`uuidv7`**
  (operation id) **and** a **`request_id`** (propagated correlation id, = the corr-id of the
  milestone wording), ship a **two-id convention** as `libs/ids`, and stand up an
  **OpenTelemetry export stub** (OTLP/HTTP exporter) that emits one root **`http.request`**
  span per request, visible in the dev collector (compose `otel` profile: Jaeger all-in-one).
  IDs and spans stay in the same request context so logs and traces link. Also: register a
  **Postgres dependency checker** in the health registry (promised by D004 §2.5, now that
  Postgres 16 is in compose).
- **Non-goal**: no traces into product business paths, no metrics/logs pipelines, no spans
  across module boundaries yet (M0.7 `make demo` proves the end-to-end trace through
  outbox→audit), no changes to event envelopes (`libs/evbus` fields stay), no extraction of
  OTel setup to a `libs/` until a second consumer exists (STRUCTURE rule 10).
- **Contracts touched**: events: none · openapi: none · db: none (health-check-only Ping —
  no rows, no schema).

## 2. Key decisions

1. **Two-id model (the core of this task)**. At an operation's entry edge:
   - Mint **`uuidv7`** — the server operation id, always UUIDv7 (sortable, RFC 9562);
     never derived from client input.
   - **`request_id`** (corr-id) — the *propagated* id: for HTTP, an inbound validated
     `X-Request-ID` (≤128 printable ASCII — D004 rule) if present, else the minted `uuidv7`.
     So `uuidv7 == request_id` when the client does not supply an id; they differ when it does.
- Both ride `context.Context`; a request-scoped `*slog.Logger` already carries
      `request_id` (D004) and now carries `uuidv7` too. Pre-existing gateway behavior is
      preserved (echo header, validation) — only the `uuidv7` attribute is added.
      The "every log line" exit criterion means **every request-scoped log line**: lifecycle
      logs (startup/shutdown, no request context) carry neither.
   - **Background/event work** (M0.6+): mint `uuidv7`; `request_id` = `Event.CorrID` when
      set. The convention is documentable now so M0.6 does not need a re-decision.
   Why two ids and not one: the corr id is a *propagation* contract a client may also use
   across our services; the operation id is ours (always sortable, unique). A single id would
   accept non-sortable/foreign values into the log's primary key column and blur
   audit/event linkage (D007 §7 Q4; STRUCTURE §6 "every line carries uuidv7 + request_id").
2. **`libs/ids` (new, tiny)** — `New() (string, error)` mints UUIDv7; `Valid(s string) bool`
   (the D004 validation predicate, moved). Two consumers already exist (gateway middleware
   and `evbus.NewEvent` both call `uuid.NewV7` today) — second-use extraction per STRUCTURE
   rule 10 is satisfied *now*, so the convention gets exactly one source. Wraps `google/uuid`
   (already adopted, §5 row flips **chosen (D005)**); no new external dep.
3. **OTel stub lives in `cmd/pramanik/internal/otelx`** — single consumer (composition root),
   so no `libs/` module yet (rule 10: extract at second consumer, e.g. when the M0.7 demo or
   a module needs its own tracer). It exposes `otelx.New(env) (*sdktrace.TracerProvider, error)`
   (+ shutdown func): endpoint from `OTEL_EXPORTER_OTLP_ENDPOINT`
   (default `http://localhost:4318`), **empty/`off`/`none` ⇒ no-op provider** (stub OFF by
   default, so unit tests and CI never touch the exporter). OTLP over HTTP/protobuf via
   `otlptracehttp`.
4. **Span source: gateway middleware** (D004 owner of the edge). The correlation middleware
   also `tracer.Start(ctx, "http.request")` a root span and records `request_id`/`uuidv7` as
   span attributes; request `method/path/status/duration_ms` copied onto the span. When the
   provider is a no-op, this path is negligible and produces no network writes. Span id and
   log ids are linked **by attribute**, not by forcing the OTel trace id to equal uuidv7
   (vendor-neutral, keeps ids readable in logs).
5. **Health: Postgres dependency checker.** `cmd/pramanik` creates a long-lived
   `pgxpool.Pool` from `DATABASE_URL` (same env the M0.4 migrate command uses; closed on
   shutdown) and registers a checker that calls `Pool.Ping` as a `contract.Checker`
   (kind `dependency`, critical, name `postgres`) in the existing registry (D004 §2.5 promised
   this at M0.5). The pool is created once at startup and reused by every probe — no per-probe
   connect; ping stays within the registry's 1s budget. No schema reads — no rows touched.
6. **Collector is optional, dev-only.** Compose file gains a `postgres` + `jaegertracing/all-in-one:1`
   service behind the **`otel` profile** (`docker compose --profile otel up -d`), exposing
   OTLP/HTTP `4318` and UI `16686`. `make dev` stays Postgres-only (CI/most devs never pull
   Jaeger); `make dev-otel` brings the full pair. Documented in the compose README table,
   wired to `OTEL_EXPORTER_OTLP_ENDPOINT` so the stub targets it in `make demo`.
7. **Config stays env-only** (rule 7): `HTTP_ADDR`, `DATABASE_URL`,
   `OTEL_EXPORTER_OTLP_ENDPOINT`. No new secrets/PII paths: ids are generated non-secret
   identifiers; Jaeger is dev-local.

## 3. Reasoning & best practices

- **Why OTLP/HTTP exporter in a stub now, not later**: confirming the export path early is
  the cheap way to retire "does tracing actually emit anywhere?" before M0.7 `make demo` and
  before any module writes business spans (D007 §7 Q1 lists "OTel exporter config" as
  deletable-now; we keep only the minimal stub, not exporter-complexity).
- **No-op default**: produces zero-write test purity and zero surprise network calls;
  the seam is a standard OTel provider swap, not a fork (small-libs, D007 §4).
- **Two-id over single-id** (see §2.1): keeps the log's primary id always-sortable/unique
  while honoring D004's existing client-supplied corr id; matches STRUCTURE §6 wording
  (uuidv7 + request_id) and evbus `CorrID` semantics so M0.6 linkage is unambiguous.
- **Middleware stays gateway-owned** (D004 §2.6 explicitly says "no extraction or rework of
  M0.4; gateway stays the owner of its middleware") — D005 adds attributes/span where the
  corr id already lives; it does not move or generalize that code.
- **Compose profile over always-on**: the dev loop must stay 10-second-cheap; observability
  is pulled only when proving traces (`make demo`, M0.7). Aligns with the "NATS optional
  fan-out" discipline (D007 §4) — dev-only Jaeger is the same "optional dependency" posture.
- **No new storage**: ids/logs/spans are emitted or ephemeral; the audit trail remains the
  only durable record (M0.6). Nothing here becomes a ledger.

## 4. Alternatives considered

| Alternative | Why rejected |
| --- | --- |
| Single id: reuse client `X-Request-ID` as the only log/event id, always | breaks sortability/uniqueness guarantees (client may send 42 or a long opaque token); muddies event/audit linkage keyed on OUR uuidv7 (evbus, M0.6) |
| OTel provider in `libs/otelx` now | one consumer (cmd). Rule 10: extract at second use. Kept in `cmd/internal`; to `libs/` when M0.7 demo or a module tracer appears |
| `otelhttp`/framework middleware instead of hand-rolled span in our middleware | extra dep + magic conventions we don't need yet; one root span per request is trivial to own (small-libs) |
| Prometheus/Grafana LGTM all-in-one as collector | much heavier pull + metrics surface we are not using yet; Jaeger all-in-one is the smallest thing that proves an OTLP-emitted span. LGTM is the M6.5 observability target, not M0.5 |
| Wire the exporter unconditionally in main | forces network write in unit tests and any dev run; env-gated no-op is the standard stub seam |
| Remove `libs/ids` (keep two `uuid.NewV7` call sites) | second use already exists; a shared convention is the entire point ("distributed IDs"); one source, one test file |

## 5. Grill answers (Q1–16) — round 1 self-grill

1. **Simplest shipping the exit criteria?** `libs/ids` (New+Valid, tests) · gateway middleware
   gains `uuidv7` attr + root span · `cmd/internal/otelx` (provider, no-op default) · postgres
   health checker · compose `otel` profile. Deletable: nothing but the regenerated group, no
   speculative metrics/span processors.
2. **Two alternatives + cost?** §4. Cost of rejected: (a) single-id = weeks of ambiguity at
   M0.6 and in audit linkage; (b) `libs/otelx` now = a module with one caller.
3. **Breaks at 10x?** Two places: (a) log volume — every line carrying both ids is fine, but
   span-per-request with full OTLP will add exporter load at very high RPS; bounded by no-op
   default + sampling/CPU when M6 tuning arrives; (b) Jaeger dev pull — dev-only, never in a
   prod path. No data-path impact.
4. **Events/OpenAPI?** Untouched. `libs/evbus` fields unchanged (`uuidv7` becomes the values
   `NewEvent` already mints; no shape change). No OpenAPI.
5. **Immutability?** Nothing recorded. No new durable rows.
6. **tenant_id+region on rows?** No rows. (Health registry stores nothing; spans are
   ephemeral.)
7. **PEP/PDP?** Out of scope — observability is not a data path; the three health endpoints
   keep their D004 §2.5 M4-auth re-decision note.
8. **Secrets/PII?** None new. Ids non-secret. Jaeger is dev-local (not production
   telemetry sink until M6 policies).
9. **Another module's DB?** No. Postgres checker only Pings `DATABASE_URL`.
10. **Write+outbox+audit in ONE tx?** None here — M0.6 owns that proof.
11. **Layout holds?** `libs/ids` (own go.mod, boundary: libs may import libs) · `cmd/internal`
    stays cmd. ✓
12. **SPI?** None new. Health registry continues to be the extension point (D004). OTel is a
    provider swap by config, not an SPI registry — adding a registry now would be speculative.
13. **Deps justified, stdlib-first?** New: OTel SDK family (`otel`, `otel/sdk`, `otel/trace`,
    `otlp/tracehttp`) — the tracing primitive; writing an OTLP exporter by hand is not our
    product (STRUCTURE §5 otel row already "adopted"; flips **chosen (D005)**). `google/uuid`
    row flips **chosen (D005)** (now a formal convention). No framework-scale dep.
14. **Minimal diff?** ids lib (~40 lines + test) · middleware: +3 attrs/+1 span · otelx
    (~50 lines) · health checker (~30) · compose profile (+8 lines) · Makefile `dev-otel`.
    Net addition small; no deletion of existing behavior.
15. **Demo/verify + rollback?** `make check` green; unit tests for ids/middleware attrs
    (no-op provider ⇒ zero writes asserted); integration: `make dev-otel` +
    `OTEL_EXPORTER_OTLP_ENDPOINT=http://localhost:4318` run binary, curl `/healthz`, assert a
    span lands in Jaeger (UI/`jaeger_v1`-trace query) and log lines carry both ids.
    Rollback = revert commit; no schema, no event, no API change.
16. **Which MILESTONES task?** M0.5 exactly. Unblocks M0.6 (`Event.CorrID` handling) and
    M0.7 (`make demo` traced request → outbox → audit). Without it, no OTel wiring exists and
    log linkage to traces is undefined.

## 6. Verdict

**Round 1 (self-grill):** `APPROVED WITH CHANGES` — apply: (a) make `libs/ids` validate the
D004 predicate verbatim (single source of truth for the 128-chars/printable rule);
(b) pin the OTel no-op default AND the compose `otel` profile endpoint in the same env table
§2.7; (c) state explicitly that `request_id` header semantics are unchanged (no renegotiation
of D004's inbound rule). → applied in §2/§5 above.

**Round 2 (independent critic, 2026-10-07):** `APPROVED WITH CHANGES` — findings quote-backed;
no hard-rule violations. Should-fixes applied: (a) Postgres checker uses a long-lived pool
created once in `cmd/pramanik`, closed on shutdown — no per-probe pool (#F5);
(b) "every log line" exit criterion tightened to **request-scoped** log lines; lifecycle logs
carry neither (#F7). Nits confirmed as-is: two-id model preserves D004 semantics (#F1);
`libs/ids` extraction valid at second real use (#F2); OTel placement in `cmd/internal`
(#F3); `libs/ids.Valid` must move the D004 predicate verbatim as single source of truth (#F8,
blocking only at implementation, not at design stage). Full critic report in §5-tagged notes.

## 7. Counter-questions & corrections (user log)

| # | Question (user, date) | Answer | Resulting change |
| --- | --- | --- | --- |
| 1 | "approved" (2026-10-07) | User approved D005 after both grill rounds | Status → `APPROVED`; §8 approval record filled |

## 8. Approval record

| Date | Who | Decision | Evidence |
| --- | --- | --- | --- |
| 2026-10-07 | user | `APPROVED` — both grill rounds (self + independent critic) converged `APPROVED WITH CHANGES`; corrections applied before approval | §6 verdicts; §7 Q1 |

## 9. Consequences & rollback

- `google/uuid` + `opentelemetry` rows flip to **chosen (D005)** in STRUCTURE §5; logging line
  in §6 updated to name both ids (uuidv7 = operation id, request_id = corr id).
- Gateway README deps/invariants updated (uuidv7 attribute, OTel span, postgres checker).
- Rollback: revert D005 commit — no schema, event, or API surface changed; ids middleware
  addition is additive to existing D004 behavior.
- **Done when (M0.5)**: every **request-scoped** log line carries `uuidv7` + `request_id`; a root
  `http.request` span is emitted and visible in the compose Jaeger under the `otel` profile;
  postgres checker reports `pass` in `/health/details`; `make check` green.