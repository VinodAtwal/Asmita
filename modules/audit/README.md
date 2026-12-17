# modules/audit — module dossier

- **Milestone tasks** (MILESTONES.md): M0.6, M0.7, M1.5, M1.7 (consumer only), M3.5 (`036e`) · **Status**: implemented (M0.6/M0.7); M0 demo scaffolding removed + the business-recorder seam added at M1.5; from M1.7 the default inbox publisher also serves the directory relay (no audit code change); from M3.5 the decision-audit write path (`DecisionAuditor`/`RecordDecision`) + the `outcome` column
- **Owner/domain**: the append-only audit trail + the transactional outbox (and, until M1,
  the inbox broker stand-in).

> Design: `docs/designs/M0-foundation/006-outbox-audit-demo.md` (D006, APPROVED);
> the audit-only recorder seam + demo removal: `docs/designs/M1-identity-directory/012-admin-crud.md` (012, APPROVED).
> This module exists to prove the D004 promise: business write + outbox row + audit row in
> **one local transaction**, with a relay fanning out later without the producer knowing.

## Responsibilities & non-goals

- **Does**: own schema `audit`; record audit + outbox rows atomically with the caller's
  business write (same tx); expose the audit-only `RecordAudit` seam for mutations with no
  event subject (M1.5) and the self-contained `DecisionAuditor`/`RecordDecision` seam for
  enforcement points that hold no business tx (M3.5, `036e` §3.1–§3.2 — one INSERT, own
  implicit tx); derive `audit_log.outcome` at write time from `025` §3 S1 (Q4(a));
  drain outbox and deliver via the `libs/spi.Publisher` seam
  (default = the inbox table); expose `audit.outbox.lag` for readiness.
- **Does not**: never opens its own connection for a *transactional* write — the caller
  supplies the tx (`Store.Record`/`Store.RecordAudit(ctx, tx, …)`); the only self-owned
  connection is `RecordDecision`'s single statement (no caller tx exists there); no RLS of its own yet (rule 8 stand-in via
  env config; `tenant_app` gets INSERT-only on `audit_log`, 012 §8 Q17) — **disposition decided
  `034b` Q-B6=B: defer `audit_log` RLS to M5.1**, which owns the read seam (the index migration
  below is additive only: no data rewrite, no RLS/GRANT change); no broker, no
  consumers, no retention, no export API (M5+); no reading another module's schema.

## Schema & data

| | |
| --- | --- |
| Schema name | `audit` (one owner: this module; see D001/D006) |
| Tables | `audit_log` (append-only trail; immutable by trigger `audit_log_immutable`), `outbox` (pending events, `published_at` NULL until delivered), `inbox` (broker stand-in; `event_id` UNIQUE = consumer-side dedupe). Every row carries `tenant_id` + `region`. (`demo_probes` was the M0 stand-in, dropped at M1.5.) |
| Indexes | `ix_audit_log_tenant_occurred (tenant_id, occurred_at DESC)` + partial `ix_audit_log_tenant_corr (tenant_id, corr_id) WHERE corr_id IS NOT NULL AND corr_id <> ''` (migration `000003_audit_index`, M2.7 `034b` §3.6) — serves `025` §3's per-tenant viewer query (today only the PK existed ⇒ per-tenant seq scan) and the incident-response "all events for one request" lookup; `''`-when-unset corr_ids are not indexed (`016` §7.11); `ix_audit_log_tenant_outcome (tenant_id, outcome, occurred_at DESC)` (migration `000005_audit_outcome`, M3.5 `036e` §3.7) — serves the `025` §3 outcome-filtered viewer query |
| Columns | `audit_log.outcome` (`success`\|`failure`\|`denied`, NOT NULL + CHECK, migration `000005`) — the authoritative `025` §3 S1 token: written by the store's **one** shared INSERT (`insertAuditRow`), derived at write time from a set `Entry.Outcome` else the payload override else the action token's last segment (failure before deny); readers select the column directly, S1 stays the write-time rule (Q4(a)) |
| Migrations | `migrations/` (golang-migrate, per-schema via `make migrate schema=audit`); migrate.go enables server-side multi-statement (simple protocol) so `$$` trigger bodies work. `000001` schema → `000002` grants → `000003` viewer indexes → `000004` `system_batch` grant → `000005` `outcome` column (all idempotent; `000005` drop-then-recreates the append-only trigger around its backfill UPDATE, rule 8) |
| Cross-module access | never — events only; `contract/` entry DTO + recorder interface for the audit seam |

## Contracts

- **Exposes** (`contract/`): `Entry` (the one-fact record: event_id, subject, source, entity,
  action, actor, corr_id, op_id, tenant_id, region, payload, optional `Outcome`), `AuditRecorder`
  (`RecordAudit` — the M1.5 audit-only seam implemented by `*Store`) and `DecisionAuditor`
  (`RecordDecision(ctx, Entry) error` — M3.5 `036e`: no caller tx; the store owns the single
  INSERT, mints a uuidv7 EventID when empty, returns the insert error so the CALLER decides how
  to degrade; a nil auditor is legal for callers). Written by any module that shares its
  transaction (M1.5+ true business modules) or holds none (the gateway PEP, `036d` redaction).
- **Consumes** (other modules' `contract/`): `modules/gateway/contract` — `Route`/`Checker`
  types for wiring from `cmd/`.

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
- **M1.7**: the same registered default publisher is reused by the directory module's own
  relay (`directory.NewOutboxRelay`) — `audit.inbox` is the dedupe ledger for **both**
  relays. No audit code changed for this; the inbox write stays audit's code (directory
  never writes the `audit` schema).

## Dependencies

`github.com/jackc/pgx/v5` (pool/tx) — already inventoried in `STRUCTURE.md` §5. All Asmita
intra-workspace deps (`evbus`, `ids`, `spi`, `gateway/contract`) resolve via `go.work` and
are not `require`d. No new third-party deps.

## Key invariants & gotchas

- **One tx rule**: `Store.Record` (audit + outbox) and `Store.RecordAudit` (audit-only, M1.5)
  must insert against the caller's `pgx.Tx`; the integration tests prove the atomicity contract.
  The one deliberate exception is `Store.RecordDecision` (M3.5): an enforcement point has no
  business write to share, so its single INSERT **is** the atomic fact — one shared
  `insertAuditRow` serves all three paths, so the column set can never drift.
- **Outcome (M3.5 `036e` Q4(a))**: `Entry.Outcome` empty ⇒ derived once in `insertAuditRow`
  (payload `outcome` ∈ {success,failure,denied} wins, else the action token's last segment —
  failure before deny); the column is NOT NULL + CHECK, so every writer (old or new) populates
  it without changing its call sites. `deriveOutcome` is the write-time twin of `025` §3 S1.
- **Append-only**: `audit_log` rejects UPDATE/DELETE via `audit_deny_mutation()` — tests
  assert the rejection string contains `append-only`.
- **Dedupe**: outbox/audit `id`/`event_id` share the uuidv7; inbox dedupes on `event_id`
  (consumer-side, at-least-once). Relay mark-published is fire-and-forget; a crash between
  publish and mark just redelivers (inbox swallows the duplicate).
- **Grant (M1.5)**: the directory request path writes `audit_log` on its `tenant_app` tx, so
  migration `000002_admin_crud` does `GRANT INSERT ON audit.audit_log TO tenant_app` — INSERT
  only, no SELECT (the trail stays append-only from the request path; RLS is a separate D006 gap).
- **Grant (M2.8 `035` §3.5 / Q3=A)**: *instance* jobs — `asmita rotate-signing-key` /
  `rotate-saml-key` run on the **system** pool, not a tenant session — also write their in-tx
  audit row (`authn.signing_key.rotated`, actor `system`, entity `tenant/<id>`), so migration
  `000004_system_batch_audit` grants `system_batch` **`USAGE` on schema `audit` + `INSERT` on
  `audit.audit_log`** (both halves required; INSERT-only, no SELECT — same posture as
  `tenant_app`). The recorder still writes on the caller's tx: one rotation = one business write
  + one audit row, atomic.
- **Migration runner gotcha**: golang-migrate's own `;` splitter cannot parse `$$` function
  bodies, so `cmd/asmita/internal/migrate` runs files server-side via
  `default_query_exec_mode=simple_protocol`. Keep `;` out of `--` comment lines regardless.
- **No comments in code unless asked**; `payload` insert must be non-NULL `[]byte("{}")`
  (column is `NOT NULL`).
- `DemoConfig{TenantID, Region}` and the M0 demo probe were removed at M1.5; the append-only
  tests now build an `Entry` directly and call `Store.Record`/`Store.RecordAudit`.

## Where things live

| Piece | Path |
| --- | --- |
| Store (one-tx record + audit-only `RecordAudit`, decision `RecordDecision`, outcome derivation, claims, counts) | `store.go` |
| Entry DTO (public contract) | `contract/entry.go` |
| Audit-only recorder seam (M1.5) | `contract/recorder.go` |
| Decision-audit seam (M3.5 `036e`) | `contract/decision.go` |
| Outcome derivation table test (U11) | `outcome_test.go` |
| Relay + inbox publisher | `relay.go`, `inbox_publisher.go` |
| Outbox-lag checker | `checker.go` |
| Schema + trigger | `migrations/000001_audit_schema.up.sql` |
| Grant + demo removal (M1.5) | `migrations/000002_admin_crud.*` |
| Viewer indexes (M2.7 `034b` §3.6) | `migrations/000003_audit_index.{up,down}.sql` |
| `system_batch` audit grant (M2.8 `035` §3.5) | `migrations/000004_system_batch_audit.{up,down}.sql` |
| `outcome` column + backfill + viewer index (M3.5 `036e` §3.7) | `migrations/000005_audit_outcome.{up,down}.sql` |
| Integration suite (`-tags=integration`) | `store_integration_test.go` |