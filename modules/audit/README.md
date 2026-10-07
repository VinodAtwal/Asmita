# modules/audit — module dossier

- **Milestone tasks** (MILESTONES.md): M0.6, M0.7 · **Status**: implemented (M0.6/M0.7)
- **Owner/domain**: the append-only audit trail + the transactional outbox (and, until M1,
  the inbox broker stand-in and the `demo_probes` proof scaffolding).

> Design: `docs/designs/M0-foundation/006-outbox-audit-demo.md` (D006, APPROVED).
> This module exists to prove the D004 promise: business write + outbox row + audit row in
> **one local transaction**, with a relay fanning out later without the producer knowing.

## Responsibilities & non-goals

- **Does**: own schema `audit`; record audit + outbox rows atomically with the caller's
  business write (same tx); drain outbox and deliver via the `libs/spi.Publisher` seam
  (default = the inbox table); expose `audit.outbox.lag` for readiness; host the M0 demo
  probe end-to-end proof (removed at M1).
- **Does not**: never opens its own connection for a *write* — the caller supplies the tx
  (`Store.Record(ctx, tx, …)`); no RLS of its own yet (rule 8 stand-in via env config);
  no broker, no consumers, no retention, no export API (M5+); no reading another module's
  schema.

## Schema & data

| | |
| --- | --- |
| Schema name | `audit` (one owner: this module; see D001/D006) |
| Tables | `audit_log` (append-only trail; immutable by trigger `audit_log_immutable`), `outbox` (pending events, `published_at` NULL until delivered), `inbox` (broker stand-in; `event_id` UNIQUE = consumer-side dedupe), `demo_probes` (M0 stand-in business record, removed M1). Every row carries `tenant_id` + `region`. |
| Migrations | `migrations/` (golang-migrate, per-schema via `make migrate schema=audit`); migrate.go enables server-side multi-statement (simple protocol) so `$$` trigger bodies work |
| Cross-module access | never — events only; `contract/` entry DTO for the recorder seam |

## Contracts

- **Exposes** (`contract/`): `Entry` (the one-fact record: event_id, subject, source, entity,
  action, actor, corr_id, op_id, tenant_id, region, payload). Written by any module that
  shares its transaction (M1.5+ true business modules; M0 only via demo).
- **Consumes** (other modules' `contract/`): `modules/gateway/contract` — `RequestID(ctx)` /
  `OpID(ctx)` in the demo handler; `Checker`/`Route` types for wiring from `cmd/`.

## Events (outbox = truth)

| Subject (`domain.vN.event`) | Direction | Payload gist |
| --- | --- | --- |
| `demo.v1.probe.hit` (M0 only) | published ▸ → inbox (default spi publisher) | none (`{}`) |
| `audit.outbox.*` (M1+) | from real modules via recorder seam | composed one fact |

## SPI seams used/implemented

- Implements `libs/spi.Publisher` → `audit.InboxPublisher` (default delivery = inbox table,
  `ON CONFLICT (event_id) DO NOTHING`). Registered + set default by `cmd/`.
- Consumes the seam only as `spi.Publisher` in `Relay` — the relay never names the inbox.
  (The M0.6 override test in `libs/spi` proves a replacement publisher swaps in without
  touching the relay — STRUCTURE §1 line 33.)

## Dependencies

`github.com/jackc/pgx/v5` (pool/tx) — already inventoried in `STRUCTURE.md` §5. All Pramanik
intra-workspace deps (`evbus`, `ids`, `spi`, `gateway/contract`) resolve via `go.work` and
are not `require`d. No new third-party deps.

## Key invariants & gotchas

- **One tx rule**: `Store.Probe` (demo) and any M1 recorder must do business-write + outbox +
  audit insert against the same `pgx.Tx`; the integration tests prove the atomicity contract.
- **Append-only**: `audit_log` rejects UPDATE/DELETE via `audit_deny_mutation()` — tests
  assert the rejection string contains `append-only`.
- **Dedupe**: outbox/audit `id`/`event_id` share the uuidv7; inbox dedupes on `event_id`
  (consumer-side, at-least-once). Relay mark-published is fire-and-forget; a crash between
  publish and mark just redelivers (inbox swallows the duplicate).
- **Migration runner gotcha**: golang-migrate's own `;` splitter cannot parse `$$` function
  bodies, so `cmd/pramanik/internal/migrate` runs files server-side via
  `default_query_exec_mode=simple_protocol`. Keep `;` out of `--` comment lines regardless.
- **No comments in code unless asked**; `payload` insert must be non-NULL `[]byte("{}")`
  (column is `NOT NULL`).
- `DemoConfig{TenantID, Region}` come from operator env (`AUDIT_TENANT_ID`/`AUDIT_REGION`),
  never request input — rule 8 pre-session stand-in; removed at M1.

## Where things live

| Piece | Path |
| --- | --- |
| Store (one-tx record, claims, counts) | `store.go` |
| Entry DTO (public contract) | `contract/entry.go` |
| Relay + inbox publisher | `relay.go`, `inbox_publisher.go` |
| Demo probe handler/route (M0) | `demo.go` |
| Outbox-lag checker | `checker.go` |
| Schema + trigger | `migrations/000001_audit_schema.up.sql` |
| Integration suite (`-tags=integration`) | `store_integration_test.go` |