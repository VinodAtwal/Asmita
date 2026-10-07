# D006 — Append-only audit + outbox in ONE tx (modules/audit), relay stub, `make demo` traced proof

| | |
| --- | --- |
| **Status** | `APPROVED` <!-- DRAFT · IN REVIEW · APPROVED · IMPLEMENTED · SUPERSEDED · REJECTED --> |
| **Task** | M0.6 (issue #67) + M0.7 (issue #68) |
| **Author / date** | opencode, 2026-10-07 |
| **Approved by / date** | — (user only) |
| **Supersedes / superseded by** | supersedes nothing; builds on D004 (gateway), D005 (ids/otel), D007 (architecture) |

## 1. Proposal

**Restatement (≤5 lines):** New module `modules/audit` owns schema `audit` with tables `audit_log`
(append-only, never mutated), `outbox` (pending events, `event_id` uuidv7), `inbox` (broker
stand-in), and `demo_probes` (the M0 stand-in "business record", removed at M1). A store method
writes the business record + outbox row + audit row in **ONE** caller-supplied tx; a background
relay drains `outbox` → `inbox` via the `libs/spi.Publisher` seam (default = inbox insert,
`ON CONFLICT (event_id) DO NOTHING`, so redelivery dedupes on `event_id`). Gateway gains
variadic route mounting + `contract.RequestID`/`OpID` ctx accessors; `make demo` curls
`POST /v1/demo/probe` and shows traced request → audited row → delivered inbox row. An
`audit.outbox.lag` checker (D004 §2.5, promised for M0.7) joins the health registry.

**Non-goal:** no broker, no authn/PEP (M1+), no real business module (M1 = directory), no webhook
consumers (M5.3), no RLS (M1.1). Outbox+audit mechanism is proven in one module; the
M1.5 "real business table + outbox + audit" composition (business row in `directory` schema,
audit row in `audit` schema, one local tx) is **enabled by the same contract shape but is
designed-and-unproven here** — labeled as such; it is proven when M1.5 lands.

## 2. Fit in the global picture

- Serves M0.6 (Task, `MILESTONES.md:82`): "Outbox table + append-only audit in one module
  (proof): business write + outbox + audit row in ONE tx" with *Done when* "relay stub publishes
  with **`Nats-Msg-Id` = `event_id`** (or just inbox when no broker); redelivery deduped on
  `event_id`; audit row never mutated" — and M0.7 (`:83`): Task "Makefile dev loop + integration
  test proving traced request → outbox → audit row", *Done when* "`make demo`: curl request →
  audited row, request traced; test green in CI".
- **"test green in CI" (R1, resolved):** today CI runs `make check` with **no Postgres
  service** and `go test ./...` passes no `-tags=integration` (`ci.yml`; `Makefile:26,28`), so
  the atomicity/dedupe/immutability integration tests would pass green only locally. **User
  decision (2026-10-07, §8 Q2): the full path is adopted** — add a `postgres:16` service
  container to `ci.yml` and a `make test-integration` target (`go test -tags=integration` with
  `DATABASE_URL`), wired into `check`/CI — mirroring the M0.4 integration pattern
  (`cmd/pramanik/internal/migrate/migrate_integration_test.go`). The stripped alternative
  (unit tests only in CI) was rejected by the user; the part DoD ("unit + integration
  (`make check`)", `MILESTONES.md:232`) holds in full.
- **The `modules/audit` row already exists in `STRUCTURE.md` §1**: `audit/ # M0.6 append-only
  audit trail + outbox proof [schema: audit]`; `libs/spi/ # M0.6 seam interfaces + registries
  (defaults live in modules)`. This doc fills both rows.
- Gateway gains the M1 mount affordance **now** (needed to serve the demo route): D004 §2.7
  decided the mounting API shape ("from M1, modules expose handlers through their `contract/`,
  `cmd/pramanik` mounts them on the gateway router"). D006 pulls **part** of that decision
  forward as an explicit override of an APPROVED doc: D004 §2.7 also says "nothing implemented
  until M1" and names a `Mount` method — D006 instead ships a minimal **variadic `routes`
  argument** to `NewRouter` so `make demo` has a real HTTP surface. No product routes; the
  variadic defaults to zero routes. Override cost: negligible (additive signature, no
  rework); recorded here so the D004 text is not silently contradicted.
- **Deliberately out of scope:** tenancy hardening (M1.1 RLS), directory/identity writes (M1),
  OIDC/session-derived tenant (M2). Until then the store fills `tenant_id`/`region` from
  **operator env config** (`AUDIT_TENANT_ID`/`AUDIT_REGION`), never from request input
  (STRUCTURE rule 8 — tenant context only from verified source; env is the only verified source
  pre-session).
- Nats-Msg-Id contract: when a broker exists the relay publishes with `Nats-Msg-Id =
  event_id` (SUBJECT change only, no code today); consumers dedupe on `event_id`. The inbox
  `ON CONFLICT (event_id) DO NOTHING` is that dedupe, broker-less, and stays the dev default.

## 3. Options considered

| Option | Why considered | Why accepted / rejected |
| --- | --- | --- |
| **Outbox+audit in `modules/audit`, own schema** | STRUCTURE §1 already lists it; schema-per-module (rule 2) | **accepted** — one owner, one tx scope; any module that later needs its own outbox (M1.7 events) replicates the pattern in its own schema |
| Write audit row in a *separate* tx from the business write | simpler store | rejected — breaks the M0.6 core assertion; atomicity is the point (STRUCTURE rule 3; research root, Strategic Recommendation 2, "state + same-tx audit + outbox") |
| Relay publishes to a real broker (NATS) in M0 | "relay stub" phrasing | rejected — no consumer exists (STRUCTURE §5 `nats-io/nats.go` deferred "until a consumer exists"); compose explicitly excludes NATS (M0.4). Inbox table is the dev stand-in |
| Publisher as concrete method on the store (no `libs/spi`) | rule 10 (no speculative abstraction) | **rejected / see §4 SPI bullet** — STRUCTURE §1 (`:33`) schedules `libs/spi` at M0.6; the seam keeps the broker option open without touching the relay. Honest note: D007 does **not** name a Publisher (its SPI list is credential-hasher/OIDC/Check/provisioning), so the second-real-use case is M5.3 webhooks by plan, not by approved-design citation. Rule-10-vs-§1 tension resolved by **user decision 2026-10-07 (§8 Q1): keep the seam** |
| Gateway routes added by a method call after `NewRouter` | D004 §2.7 "Mount" wording | rejected — variadic `routes` at construction keeps `NewRouter` the single entry point, no mutable router leaking out of the gateway, no API drift |
| Audit rows carry corr-id via a header read in the handler | zero gateway change | rejected — corr-id lives in the request **context** (D004 middleware); the demo handler must read the *effective* (possibly minted) corr-id, not trust an inbound header value |
| Block UPDATE/DELETE on `audit_log` only in app code | cheapest | rejected — structural trigger is 6 lines and makes "never mutated" provable by integration test even if a future path forgets the code rule |

## 4. Reasoning & best practices

- **Determinism / no-eval:** no DSL, no expression evaluation — the audit/outbox path is pure
  `INSERT ... SELECT` on trusted columns; `payload` is `jsonb` written as opaque bytes
  (envelope fields live as real columns; never as magic JSON keys).
- **Deny-closed / append-only:** the trigger `audit_deny_mutation` raises on
  `UPDATE`/`DELETE` of `audit_log`; no code path mutates it; RLS + FORCE/NOBYPASSRLS hardens at
  M1.1. Audit rows are never soft-deleted (GDPR erase-vs-retain is M6.1).
- **One tx:** `Entry`-shaped inserts (business record + outbox + audit) run on the caller's
  `pgx.Tx`; the store never opens its own connection for the write path. Atomicity is proven by
  a forced-error test asserting *none* of the three rows persist.
- **Redelivery dedupe:** outbox claims use `FOR UPDATE SKIP LOCKED` (crash-safe concurrent
  relays); delivery is a single idempotent `INSERT ... ON CONFLICT (event_id) DO NOTHING`; a
  crash between inbox-insert and outbox-update re-claims and hits the conflict → **exactly-once
  per `event_id` on the consumer side**. This **proves the consumer half** of STRUCTURE rule 3
  ("consumers dedupe on `event_id`, at-least-once") and of the M0.6 Done-when *"(or just inbox
  when no broker)"*. It does **not** prove `Nats-Msg-Id = event_id` (publish-side, window-bounded
  NATS dedupe) — that clause stays unproven until a broker exists (rule 3 conditions it "when a
  broker exists"); the two mechanisms are analogous, not verbatim-equivalent.
- **SPI seam (STRUCTURE rule 6, §1 `:33`):** relay depends on
  `spi.Publisher{Publish(context, evbus.Event) error}` + registry with a shipped default (inbox
  publisher, lives in `modules/audit`). A NATS publisher could later ship as another
  implementation without touching the relay. **Rule-10 tension (no abstraction with a single
  impl yet):** the second real use (webhooks, M5.3) is plan-deferred, not code-present; kept by
  **user decision 2026-10-07 (§8 Q1)** on the strength of STRUCTURE §1's explicit M0.6
  assignment — and therefore MUST ship the STRUCTURE §7 **override test** (prove a replacement
  implementation swaps in without touching the relay/core) plus a registry default, as its
  rule-10 proof.
- **Amplified tracing (D005):** the probe row, outbox row, and audit row all carry the request's
  corr-id **and** the minted uuidv7 (op-id); the relay forwards them; `make demo` links log line
  ↔ outbox ↔ audit ↔ Jaeger span by one id. Cross-module access: the gateway owns correlation
  (D005 §3 "middleware stays gateway-owned … it does not move or generalize that code"), so D006
  adds the **minimal accessor pair to `gateway/contract`** — `RequestID(ctx)`/`OpID(ctx)`, with
  the middleware seeding both values into ctx (today `correlation.go` puts only the corr-id in
  ctx; the op-id lives only in slog/span attrs). This is a deliberate, minimal generalization of
  the gateway-owned ctx key, forced by the demo handler needing the effective ids; the gateway
  remains the sole writer; audit consumes the gateway module's *contract*, never its internal.
  Setter-forgery exposure (a caller could seed its own ctx values) is accepted pre-M4 — no code
  trusts ctx ids as identity.
- Derived from research root recommendation 2 ("state + same-transaction audit + outbox; broker
  optional") and STRUCTURE rules 2, 3, 6, 8, 10. Matches ZITADEL's "relational core, same-tx
  audit events, queue table for fan-out" migration documented in the research corpus.

## 5. Standards adherence

| Standard / convention | How this design adheres | Where it applies later |
| --- | --- | --- |
| CloudEvents-shaped envelope (`libs/evbus` `Event`) | outbox/inbox rows map to `evbus.Event` (ID/Type/Source/Time/CorrID/TenantID/Region/Payload); relay hands `evbus.Event` to `spi.Publisher` | M1.7 `iam.v1.*` events, M5.3 webhooks |
| `domain.vN.event` subjects | probe subject `demo.v1.probe.hit` (clearly demo, dropped at M1); real subjects from M1.7 | M1.7 |
| Go idiom + `go vet` + golangci | same gates as every module; integration tests behind `-tags=integration` (M0.4 pattern) | all |
| Postgres (pgx) / golang-migrate | embed-based migrations owned by the module, run at deploy-time via the existing runner `make migrate schema=audit dir=modules/audit/migrations` | all |
| Nats-Msg-Id dedupe idiom | inbox `UNIQUE(event_id)` + `ON CONFLICT DO NOTHING` = the broker-less equivalent | M5.3 when NATS lands |

Honest gaps: real commercial compliance attestation for append-only immutability (M6); RLS
enforcement (M1.1); per-tenant export API (M6.1).

## 6. Attack vectors (design perspective)

| # | Vector / threat | Why it applies | Mitigation in this design | Residual risk |
| --- | --- | --- | --- | --- |
| 1 | Audit tampering (UPDATE/DELETE) | the whole point of append-only | `BEFORE UPDATE OR DELETE` trigger raises; no code path mutates; bedrock of D006 | A DBA with superuser bypasses; accepted trust boundary, documented |
| 2 | Relay double-delivery on crash | outbox is at-least-once by design | `FOR UPDATE SKIP LOCKED` claim + `ON CONFLICT (event_id) DO NOTHING` inbox insert; redelivery proven deduped by integration test | consumer-side dedupe is permanent; NATS publish-side dedupe (when it lands) is window-bounded — distinct mechanisms, both recorded |
| 3 | Client-supplied tenant context | rule 8: tenant only from verified source | demo store reads `AUDIT_TENANT_ID`/`AUDIT_REGION` from env; never from the request | pre-M1 stand-in; replaced by session/token-derived tenant (M2) + RLS (M1.1) |
| 4 | Unbounded payload into `jsonb`; unauthenticated write route | demo route is **unauth** pre-PEP — a rule-9 data path with a **defined end date** | payload is server-constructed (small, fixed shape); no client-controlled free-form input accepted; route is dev-only | route removed at M1 (tracked, §10); production write gating is the PEP at the gateway — **M3.3** (`MILESTONES.md:145`), not M4 |
| 5 | PII leakage into audit/outbox payloads | audit is forever (append-only) | payload contains ids/action only, no user data; DB write of PII classified at M1.3 sensitivity | M6.1 retention review |
| 6 | Outbox inbox growth unbounded | no consumer yet | outbox rows are marked published in place; inbox is dev stand-in; cleanup/retention is M5.3/M6.1 | dev-only footprint today, documented |

## 7. Grill verdict

Output of `design-grill` round 1 (self) — answers 1–16 against this draft:

1. **Simplest version shipping exit criteria?** `modules/audit` (schema, store, relay, demo
   handler, migration), `libs/spi.Publisher`, gateway variadic routes + contract accessors,
   `make demo` script + CI Postgres service, integration test. Deletable: nothing additive that
   isn't required by the M0.6/M0.7 Done-when, D004 §2.5's outbox-lag promise, or the HTTP
   surface `make demo` needs; the demo route and `demo_probes` business record are scaffolding,
   removed at M1 (tracked, §10).
2. **Alternatives?** (a) no seam, concrete publisher — see §4 SPI bullet (rule-10 vs §1 tension,
   user decision); (b) NATS now — rejected (no consumer, compose excludes it); (c) audit
   written in separate tx — rejected (breaks the M0.6 assertion); (d) demo business write owned
   by a separate "business" schema — rejected (no business module exists; scaffolding stays in
   the proof module, clearly named `demo_*`). Cost of rejected (d): the `demo_*` row is removed
   in M1, one reversible migration.
3. **Breaks first at 10x?** single outbox table at high event volume scans
   `WHERE published_at IS NULL` — mitigated by partial index on `(published_at, recorded_at)`;
   and outbox/inbox growth with no consumer — acknowledged, outbox rows stay in place (published
   marker), inbox is dev-only; per-module outboxes at M1.7 spread load; M6.1 introduces
   retention.
4. **Contract/version impact?** new subject `demo.v1.probe.hit` (demo-only, removed M1);
   `gateway/contract` grows `Route{Method, Path, Handler}` (variadic to `NewRouter`) and
   `RequestID(ctx)`/`OpID(ctx)` (+ middleware seeds ctx) — **additive**, no existing signature
   changes; overrides D004 §2.7's "nothing implemented until M1" + `Mount` shape, explicitly
   (§2). `libs/spi.Publisher` new seam with default; envelope unchanged. No OpenAPI (admin
   surfaces are M5).
5. **Anything becoming non-immutable?** No — `audit_log` gains a structural trigger; no existing
   table changes; no field is rewritten after insert.
6. **tenant_id + region on every row?** Yes — `audit_log`, `outbox`, `inbox`, `demo_probes` all
   carry both; source = env config stand-in until sessions exist.
7. **PEP/PDP?** n/a yet (no authn module). The demo route is an **unauthenticated write** — an
   explicit rule-9 deviation with a defined **end date (M1 removal)**; PEP at the gateway lands
   as the production gate at **M3.3** (`MILESTONES.md:145`). Dev-only, like the health read
   endpoints' pre-M4 auth exemption (D004 §2.5) — but writes are not covered by that precedent,
   recorded at §6 vector 4.
8. **New secrets/PII?** none. No new secret env; payloads are ids/actions, no user data.
9. **Another module's DB?** No — only schema `audit`, owned by `modules/audit`.
10. **Write + outbox + audit in ONE tx?** Yes — the store's `Record(ctx, tx, ...)` runs all
    three inserts on the caller's tx; forced-error integration test proves rollback of all three.
11. **Layout holds?** new `modules/audit` + `libs/spi` with own go.mod, added to `go.work`;
    `cmd/pramanik` wires everything; boundary test passes (audit imports only libs + gateway
    `contract/`).
12. **SPI seam where extensible?** relay publishes via `spi.Publisher` (interface + registry +
    default); overriding requires no core change (STRUCTURE **rule 6**). **Rule-10 tension kept
    visible**: single impl today; override test (§7 checklist) ships as the proof; **kept by
    user decision (§8 Q1)**.
13. **Deps justified, stdlib-first?** zero NEW third-party deps. Everything used is in
    STRUCTURE §5 (pgx, golang-migrate) or stdlib. This strengthens the small-libs story.
14. **Minimal diff / LOC?** module ≈ small; gateway gains ~15 LOC (variadic routes); one demo
    script; the whole demo scaffold is deleted at M1. No code is added anywhere else.
15. **Demo/verify + rollback?** unit tests in CI (`make check`); integration test
    (`-tags=integration`, needs `make dev` **or the new CI Postgres service**) for
    tx-atomicity, relay dedupe, immutability; `make demo` live proof (curl → outbox → audit →
    Jaeger). Rollback = remove module + gateway variadic + accessors + script; reversible
    migration (drop schema, proved via migrate up → down → up like M0.4).
16. **Serves which task?** M0.6 + M0.7 exactly; unblocks M1.5 (audited CRUD in-tx), M1.7 (events
    via outbox + `event_id` dedupe consumer), M5.3 (webhooks outbox-backed).

**Verdict (round 1):** `APPROVED WITH CHANGES` — pending round-2 independent critic; likely
required change: confirm gateway variadic-routes as the exact `contract.Route` shape and decide
the demo business-record table name/scope.

**Verdict (round 2, independent critic):** `APPROVED WITH CHANGES` — required changes R1–R9 all
**applied above** before user review: R1 CI integration path (§2); R2 stale/wrong citations
(D004 §2.2→§2.5, D005 §6→§3, D007-publisher removed, research §3→Strategic Rec 2, rule 5→6,
`make migrate` usage); R3 op-id-in-ctx gap → `contract.OpID` (§4, Q4); R4 SPI rule-10 tension as
user decision + override test (§4, Q12); R5 grill answer 1 wording; R6 demo-removal tracking +
harness links (§10); R7 M1.5 cross-schema case labeled unproven (Non-goal); R8 "mirrors verbatim"
→ consumer-side dedupe only (§4); R9 PEP M3.3 + rule-9 deviation end date (§6, Q7).

## 8. Counter-questions & corrections

> Record of the **user's** counter-questions and decisions. Agent confirmation questions are
> asked directly in chat, never planted here. *(empty until user review)*

| # | Question (who, date) | Answer | Resulting change to this doc |
| --- | --- | --- | --- |
| 1 | Keep `libs/spi.Publisher` at M0.6 or defer (agent-confirmed, 2026-10-07) | **Keep** — STRUCTURE §1 assigns `libs/spi` to M0.6; override test ships as the rule-10 proof | §3 options table, §4 SPI bullet, §7 Q12: seam kept, override test mandatory |
| 2 | How do integration tests reach CI ("test green in CI")? (agent-confirmed, 2026-10-07) | **Add Postgres to CI** — postgres:16 service + `make test-integration` wired into `check`/CI | §2 R1: full path adopted; part DoD `:232` holds |
| 3 | HLD/LLD reader aid for a non-Go reviewer (user request, 2026-10-07) | **Add §11** — a plain-language layering picture (HLD) + map of concrete files/functions/SQL/env (LLD) so the module is approachable to non-primary Go developers | §11 added after §10 |
| 4 | Add a hard rule: every SQL statement is idempotent (user request, 2026-10-07) | **Adopted as STRUCTURE rule 11** (`CREATE [OR REPLACE] IF [NOT] EXISTS` / drop-then-create for triggers); audit up-migration re-written to be re-runnable and double-applied verbatim to prove it | STRUCTURE §2 rule 11; `modules/audit/migrations/000001_audit_schema.up.sql` idempotent; AGENTS.md digest rule 8 |

## 9. Approval record

| Date | Who | Decision | Evidence |
| --- | --- | --- | --- |
| 2026-10-07 | user | **APPROVED** — both grill rounds (self + independent critic) converged `APPROVED WITH CHANGES`; corrections R1–R9 applied; user decisions on SPI seam (keep) and CI (Postgres in CI) recorded in §8 | this conversation |

## 10. Consequences & rollback

- **Becomes harder:** removing the outbox once consumers exist (M1.7+); changing `event_id`
  semantics after publishers rely on it. Watched via subject `vN` + boundary test.
- **To watch:** outbox tail latency (relay poll interval env), audit trigger stays in place
  through every migration. **`demo_*` removal must not silently vanish**: the demo route
  (`POST /v1/demo/probe`), `demo.v1.probe.hit` subject, `demo_probes` table, and the gateway
  accessor/variadic demo wiring are all scaffolding with an M1 end date — tracked by a note in
  the M1 milestone row + a GitHub issue (`demo_*` removal, created at M0.7 close). Anything
  `demo_*` still present at M1's proof gate is a failed gate.
- **Rollback:** everything is additive and reversible — `go.work` entries, gateway variadic
  routes default to zero routes, migration `down` drops schema `audit` (up→down→up proved, M0.4
  pattern), `make demo` and the CI service removed.
- **Proof links (build verification, 2026-10-07):**
  - M0.6 Done-when: `modules/audit/store_integration_test.go` green (`TestProbeOneTxWritesAllRows`,
    `TestProbeAuditAppendOnly`, `TestRelayPumpsOutboxToInbox`, `TestRelayDedupesOnRedelivery`,
    `TestConcurrentRelaysNoDoubleDelivery`); `libs/spi` override test green; gateway
    `TestRouteMountingExposesContractIDs` green.
  - M0.7 Done-when: `make demo` output — `demo_probes=1 audit_log=1 outbox=1 inbox=1
    outbox_pending=0 trace=demo-trace/<op-id>` then `OK` (live against compose Postgres).
  - `make check` green (fmt/build/vet/lint/boundary/test) across all 6 workspace modules
    (cmd/pramanik, libs+spi+evbus+ids, modules+audit+gateway).
  - CI (`.github/workflows/ci.yml`) now runs `make check` + `make test-integration` against a
    postgres:16 service.
  - Harness task files `.harness/tasks/m0-6-outbox-audit.json` / `m0-7-make-demo.json` created.
  - **Deviations logged for build decisions (thin out again if they don't prove out):**
    1. `pramanik demo-prove <event_id>` subcommand added in `cmd/pramanik` so `make demo`
       needs no `psql` client (pgx already a dep).
    2. `cmd/pramanik/internal/migrate` switched from golang-migrate's client-side `;` splitter
       (`x-multi-statement=true`, cannot parse `$$` bodies) to server-side multi-statement via
       `default_query_exec_mode=simple_protocol`; `migrate_test.go` updated to match.
    3. `libs/spi` accessor named `Default()` (not `Publisher()`) to avoid a Go name collision
       with the `Publisher` interface.
    4. `libs/evbus.Event` gained an `OpID` field (additive) so the relay forwards op-id to the
       inbox, as §4 promised.
    5. `demo_*` removal tracked on GitHub issue **#106** (created at M0.7 close).

## 11. HLD / LLD reader aid (for non-Go reviewers)

Plain-language pictures of what this module does and exactly where each piece lives.

### HLD — high-level data flow

```
client ──POST /v1/demo/probe (X-Request-ID: demo-trace)──▶ gateway
                                                             │
                      middleware assigns corr-id (from header) + op-id (new uuidv7)
                                                             ▼
                                              modules/audit DemoHandler
                                                             │
                                          ONE database transaction ──────────┐
                     ┌──────────────────────┬──────────────────┬──────────────┤
                     ▼                      ▼                  ▼              │
              demo_probes row         outbox row          audit_log row     commit
              ("business record")  (pending event,       (append-only,      (all three
                                    event_id = key)       immutable)          succeed or none)
                     │
                     ▼
              relay goroutine (polls every ~200ms)
                     │  claims oldest UNpublished outbox row (FOR UPDATE SKIP LOCKED)
                     ▼
              SPI seam: spi.Publisher  ──(default)──▶ InboxPublisher
                     ▼
              inbox row inserted ON CONFLICT (event_id) DO NOTHING   ← dedupe on redelivery
                     │
                     ▼
              outbox row marked published (published_at set)  → tail latency drops to ~0
```

Why the ONE-transaction shape matters (rule 3): if the business write, the outbox row,
or the audit row committed separately, a crash halfway would leave a "did it happen?" gap.
Because they commit together, we never audit an event that didn't happen, and we never lose
a recorded event on a crash — worst case the relay redelivers, and the inbox's
`event_id` primary key makes redelivery a harmless no-op (at-least-once delivery).

Layering (boundary-tested): `cmd/pramanik` (wiring only) → `modules/audit` (owns schema
`audit`) → `libs/spi` (seam, no DB) and `libs/evbus` (event envelope). `modules/audit`
imports the gateway `contract/` DTOs (RequestID/OpID accessors) but never another module's
`internal/` or schema.

### LLD — where each piece lives (file → role)

**`modules/audit/`** (schema owner, "auditor" module):
- `contract/entry.go` — `Entry` DTO: everything one audited event carries (`tenant_id`,
  `region`, `actor`, `action`, `subject`, `corr_id`, `op_id`, `payload`). Plain struct;
  no logic, no deps (rule 4: contract/ is zero-dependency).
- `store.go` — `Store` wraps the pgx pool. `NewStore(pool)`. `Record(ctx, tx, Entry)`
  inserts the outbox row + audit_log row **on the caller's tx**; `Probe(ctx, ProbeInput)`
  is the demo-specific three-insert-in-one-tx (demo_probes + outbox + audit_log) and is
  what `make demo` exercises. Also `PendingOutboxCount`, `UnpublishedOutbox`,
  `nextOutbox` (the `FOR UPDATE SKIP LOCKED` claim), `markPublished`.
- `relay.go` — `Relay{Store, Publisher, Poll, Retry, Batch}`. `Run(ctx)` loops:
  claim oldest unpublished row on a short read-tx → publish via the SPI seam → mark
  published on a fresh write-tx. Publishing *outside* the claim tx keeps the claimtx
  short (less lock contention); the inbox dedupe makes the exactly-what-failed window safe.
- `inbox_publisher.go` — `InboxPublisher`: the default `spi.Publisher`.
  `Publish(ctx, evbus.Event)` inserts the inbox row `ON CONFLICT (event_id) DO NOTHING`.
  This is the "broker stand-in" — later (M5.3) a real broker publisher implements the
  same `spi.Publisher` interface and is swapped in via the registry, no module change.
- `demo.go` — `DemoConfig{TenantID, Region}`, `ProbeInput`, `NewDemoProbeHandler` (an
  `http.Handler` reading `gatewaycontract.RequestID(ctx)`/`OpID(ctx)`), `Store.Probe`.
  Marked scaffolding — deleted at M1 (issue #106).
- `checker.go` — `OutboxLagChecker`: health-registry `Checker` reporting `audit.outbox.lag`
  (pending outbox rows), `KindSubsystem`, non-critical.
- `migrations/000001_audit_schema.up.sql` (+ `.down.sql`) — schema `audit`:
  tables `audit_log` (append-only, trigger-enforced), `outbox`, `inbox`, `demo_probes` +
  partial index `outbox_pending_idx`. **Every statement idempotent** (rule 11): tables
  `IF NOT EXISTS`, trigger drop-then-create, function `CREATE OR REPLACE`; proven by
  applying the file twice verbatim.
- `store_integration_test.go` — `//go:build integration`; needs a real Postgres
  (`make test-integration` / CI service). Proves one-tx atomicity, append-only rejection
  (`UPDATE` → error "append-only"), relay pump + lag, redelivery dedupe, concurrent relays
  deliver each event exactly once.

**`libs/spi/`** (no DB): `Publisher` interface (one method: `Publish(ctx, evbus.Event) error`),
`Register(name, Publisher)` / `SetDefault(name)` / `Default()` registry, mutex-guarded,
private `publisherKey` ctx. `DefaultPublisher = "inbox"`. Tests in `publisher_test.go`.

**`modules/gateway/`** (no DB): `contract/request.go` adds `WithRequestIDs(ctx, corrID, opID)`
and `RequestID(ctx)`/`OpID(ctx)` accessors (op-id minted once per request by the middleware);
`contract/route.go` adds `Route{Method, Path, Handler}`; `gateway.go` `NewRouter(log, checks,
routes ...contract.Route)` mounts demos next to built-ins; middleware `correlation.go` seeds
both ids and keeps them in the logger.

**`cmd/pramanik/`** (composition root): `main.go` `wireAudit` builds the store, registers the
lag checker + `spi.DefaultPublisher`, starts the relay goroutine, returns the demo route;
`migrate` subcommand (and `internal/migrate/migrate.go`) applies per-schema migrations with
server-side multi-statement parsing (`default_query_exec_mode=simple_protocol` — golang-migrate's
client-side `;` splitter cannot parse `$$` function bodies); `demo-prove` subcommand verifies
post-demo row counts and prints the trace link.

### SQL surface (schema `audit`, all idempotent by rule 11)

| Table | Written by | Read by | Notes |
| --- | --- | --- | --- |
| `audit_log` | `Store` (in caller tx) | — | append-only; `BEFORE UPDATE OR DELETE` trigger raises |
| `outbox` | `Store` (in caller tx) | relay `nextOutbox` | `published_at NULL` = pending; partial index for the scan |
| `inbox` | `InboxPublisher` (relay) | consumers (future) | `event_id` PK dedupes redelivery |
| `demo_probes` | `Store.Probe` (in caller tx) | `demo-prove` | removed at M1 (#106) |

### Config surface (env-only, rule 7)

| Env | Default | Meaning |
| --- | --- | --- |
| `AUDIT_TENANT_ID` | `system` | tenant recorded on demo rows (M0 stand-in; session-derived at M2) |
| `AUDIT_REGION` | `local` | region recorded on demo rows (M0 stand-in) |
| `AUDIT_RELAY_POLL_MS` | `500` | relay poll interval (`make demo` uses 200) |
| `AUDIT_RELAY_BATCH` | `100` | rows drained per poll |