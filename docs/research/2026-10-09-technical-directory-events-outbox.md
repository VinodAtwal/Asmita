# Directory domain events via transactional outbox (M1.7)

> Synthesized 2026-10-09 from three axis notes in
> `docs/research/2026-10-09-technical-directory-events-outbox/`:
> `outbox-relay-hardening.md`, `event-contract-taxonomy.md`, `dedupe-and-pii.md`.
> Feeds the M1.7 design doc (`docs/designs/M1-identity-directory/013-*.md`).
> Primary sources preferred: Microservices.io pattern catalog, PostgreSQL 16/18 docs,
> Debezium, NATS JetStream docs, Microsoft Azure Architecture Center, CloudEvents v1.0.2
> spec, ICO/European Commission GDPR guidance, and the repo's own `M0-foundation/006`
> and `2026-10-07-technical-iam-rearchitecture`/`security-compliance` studies.
> Sources accessed 2026-10-09 unless noted; confidence/tier tags follow the deep-research citation rules.

## Scope

M1.7 (`MILESTONES.md:124`): *"Events `iam.v1.user.created/updated/…` via outbox; consumers dedupe on
`event_id`."* **Done when:** events published in-tx; stub consumer dedupes on `event_id`. Dep 1.5
(admin CRUD) is done — every directory mutation already writes an `audit_log` row in the business
transaction; M1.7 adds the parallel **domain event** through a directory-owned outbox. Approved
upstream anchors (do not re-litigate): `008-identity-directory.md` §3/§4 owns a `directory.outbox`;
`STRUCTURE.md` rule 3 = business write + outbox row in ONE local tx, relay sets `Nats-Msg-Id =
event_id` once a broker exists (none today); rule 4 = subject `domain.vN.event`; the envelope lives in
`libs/evbus`. No broker exists yet, so the default publisher is an `inbox` table (`libs/spi.Publisher`,
`DefaultPublisher = "inbox"`).

## One-paragraph recommendation

Ship a **directory-owned `directory.outbox`** written in the same local transaction as the business
row and the existing `audit_log` row, drained by a per-module relay through the existing
`spi.Publisher` seam (default = `audit.inbox`). Emit `iam.v1.user.created/updated/…` now and **reserve**
`iam.v1.group.*`, `iam.v1.membership.*`, `iam.v1.attribute_schema.*` in the subject catalog. Events
carry **ids + changed-field names, not values** ("link, don't embed"), with the audit row and the
delivered event kept as **separate rows sharing `event_id`/`corr_id`**. Delivery is **at-least-once and
unordered** — do not promise global ordering (per-aggregate, single-relay best-effort only). The
consumer-side `inbox` `event_id` unique constraint with `ON CONFLICT DO NOTHING`, committed in the same
transaction as the consumer effect, is the sole dedupe guarantee. Reuse the M0 relay shape but fix its
three hardening gaps before M1.7: a deterministic claim order + reordered partial index, an atomic
claim/visibility state (or an explicit single-relay constraint), and a `max_attempts`/dead-letter
surface. Keep everything at `READ COMMITTED`; no broker, no schema registry, no CloudEvents wire
rewrite at this milestone (defer all three to M5.3).

---

## 1. Outbox write path and relay loop

- **Write path (settled).** Business row + outbox row **in one local transaction**; a separate relay
  reads and delivers. DB and broker cannot share a tx, so `save→publish` always has a dual-write gap;
  the outbox removes it by making the two DB writes commit atomically (Microservices.io Transactional
  outbox, Primary; Debezium blog, Primary). Asmita already does this for audit (`audit.Store.Record`
  writes `outbox` + `audit_log` on the caller's tx); M1.7 mirrors it in `directory.outbox`.
- **Canonical claim loop:** `SELECT … WHERE published_at IS NULL ORDER BY … LIMIT n FOR UPDATE SKIP
  LOCKED`, optionally combined with a state flip in the same statement (PostgreSQL 16 SELECT;
  Microservices.io polling publisher). The repo's M0 relay (`modules/audit/relay.go`) already does this
  (`claimNext` → publish → `markPublished`/`bumpAttempts`), with partial index
  `outbox_pending_idx (published_at, recorded_at) WHERE published_at IS NULL`.
- **Why `SKIP LOCKED`:** PG docs: skipping locked rows "can be used to avoid lock contention with
  multiple consumers accessing a queue-like table" [PostgreSQL 16, SELECT]. Without it, a second relay
  waits and N workers deliver at the throughput of one. The row-level `SKIP LOCKED` still takes the
  normal `ROW SHARE` table lock, and `ORDER BY` + locking clause can return rows out of order after
  unblocking (documented; use a subquery if strictness is needed).
- **Alternatives considered:** advisory locks (leader election, not row-claim — orthogonal);
  logical CDC/WAL tailing via Debezium (near-realtime but adds a replication slot + external service +
  its own duplicate-publishing caveat — overkill for a Postgres-only, no-broker M1.7); `LISTEN/NOTIFY`
  (latency optimization only; notifications are non-durable, payload ≤8000 B, queue behind long
  transactions — keep the poll as source of truth). Keep the M0 500 ms poll (`AUDIT_RELAY_POLL_MS`).

## 2. Ordering

- The outbox *pattern* advertises ordered publication, but its common *polling-publisher* implementation
  is documented as "tricky to publish events in order" [Microservices.io, Polling publisher] — a genuine
  primary-source conflict. **Global order and horizontal relay concurrency are in direct conflict.**
- What breaks order: concurrent relays claiming disjoint subsets via `SKIP LOCKED` interleave
  non-deterministically; retried failures jump behind newer rows; visibility-timeout re-claims reorder.
- Achievable middle ground is **per-aggregate** order keyed by the aggregate id (Debezium uses
  `aggregateid` as the Kafka message key so a partition preserves per-aggregate order). In a bare inbox
  with no partition key there is **no** ordering guarantee.
- **Recommendation:** M1.7 does **not** promise global ordering. Honest contract = at-least-once
  *unordered*; consumers must tolerate `user.updated` arriving before `user.created`. If anything is
  promised, it is per-aggregate under a **single** relay instance, documented best-effort.

## 3. Failure handling, backoff, dead-letter

- Standard schema carries `attempts integer NOT NULL DEFAULT 0` (Asmita's exists). On failure the relay
  increments `attempts` per row and continues (healthy rows proceed). Backoff uses an
  `available_at`/`next_attempt_at` timestamp (`now() + 2^attempts`).
- **Asmita M0 caveat:** `claimNext` commits the claim tx (releasing locks) *before* publish and
  `bumpAttempts` is a best-effort separate statement. Safe for a **single** relay (inbox dedupes
  duplicates) but two concurrent relay instances could re-select and double-publish (duplicates absorbed
  by the inbox, but publish load doubles).
- **Gap to close:** M1.7 defines **no `max_attempts`** and **no dead-letter**. Recommend `max_attempts`
  5–10, a dead-letter surface (view or `status`, or excluded by `AND attempts < max_attempts`), and an
  alert on dead-letter count.
- Mark-published race is unavoidable: crash after publish, before `published_at` ⇒ republish ⇒
  **at-least-once** by construction. Consumers MUST be idempotent. `Nats-Msg-Id = event_id` (when a
  broker exists) is only a window-bounded (default 2 min) publish-side complement, never a replacement
  for the consumer ledger.

## 4. Consumer dedupe (the inbox)

- Canonical shape = **durable dedupe store keyed on the producer-assigned event id**, checked and
  written **in the same transaction as the business side effect** ("inbox pattern" = consume-side
  companion to outbox) [Azure Architecture Center, Idempotent Consumer].
- Mechanic Asmita already ships: `INSERT … ON CONFLICT (event_id) DO NOTHING`; zero row-count ⇒
  duplicate ⇒ ack/skip. **The unique index, not application logic, is the arbiter.** Check-then-act is
  the anti-pattern (races on rebalance/concurrent redelivery); `ON CONFLICT` is atomic.
- Key choice = the producer event id (`event_id`), not a broker coordinate and not `corr_id`. CloudEvents:
  `source` + `id` uniquely identify an event and are stable across redeliveries. This is why
  `Nats-Msg-Id = event_id` and the broker-less inbox both key on `event_id`.
- **"Exactly-once delivery" is unattainable across a DB boundary**; what is achieved is exactly-once
  *effect* = at-least-once delivery + idempotent consumer. Kafka EOS (KIP-129) is real but scoped
  *inside* Kafka — a DB `INSERT` inside `process()` is not in the Kafka transaction and re-runs on
  reprocess.
- **Retention of dedupe keys** has no primary/established source for an IAM context. Principle =
  "outlive the max redelivery window" (hours, not days); vendor figures are 7–30 days or 24 h (different
  mechanisms). The design must justify its own number; a bounded purge job is required to avoid unbounded
  growth. **Open gap.**

## 5. Event contract & taxonomy

- **CloudEvents v1.0.2 required** = `id` + `source` + `specversion` + `type`; `subject`/`time` optional
  (the brief's "time required" is stale). Keep the internal `libs/evbus.Event`
  (`{ID,Type,Source,Time,CorrID,OpID,TenantID,Region,Payload}`); add the CloudEvents **wire envelope at
  the M5.3 webhook edge**, not now (only consumer at M1.7 is the stub; no intermediary exists). YAGNI.
- **Subject naming:** repo rule `domain.vN.event` (`STRUCTURE.md`) → `iam.v1.user.created`. `v2` =
  breaking; additive stays `v1`. Reserve `iam.v1.{group,membership,attribute_schema}.*` now.
- **Peer gaps to note** (not in M1.7 scope): credential/password events, identifier verification, role
  assignment, authN events (M2.7). ZITADEL embeds PII and makes the eventstore the audit trail; Keycloak
  separates user vs admin events; Asmita diverges by keeping minimal payloads.
- **No schema registry** — Postgres-only, no broker, and it would be a new heavy dep. Enforce
  additive-only evolution by convention + code review. `jsonb` is fine for payloads; note it does not
  preserve key order (D012 F13 already observed this) — if byte-exact signatures are ever needed, use
  `bytea`.

## 6. PII boundary

- IAM user-lifecycle events are personal data under GDPR (Art. 5 minimisation/storage, Art. 17 erasure,
  Art. 30 records, Art. 32 security). Pseudonymised/hashed data remains personal data if re-identifiable
  [European Commission]. So "just hash it" does not escape scope.
- Copying PII into events replicates it into queues/logs/retries/analytics layers, making erasure
  operationally hard. CloudEvents: "keep events compact … link to rather than embed"; "sensitive
  information SHOULD NOT be carried in context attributes."
- **Leading OSS IAMs generally DO embed PII in events** (ZITADEL carries `username`/`email`; Keycloak
  `EVENT_ENTITY` has user id/IP/client/session; admin events may carry full representation). Asmita
  **diverges** by design: minimal payloads, "link, don't embed".
- **Decision:** user events carry **ids + changed-field names**, not values; consumers that need values
  fetch them via the owning module's read API under its access control (simplest option, no second
  payload store). Note pointer-events are not foolproof (consumers may cache), so a deletion-propagation
  event is a future M6.1 obligation.

## 7. Audit log vs domain event

- Different products of the same occurrence; different consumers (auditor/SIEM vs downstream service),
  access controls, and **retention horizons** (audit long/justified; events short/operational). Keep
  them as **separate rows**, sharing `event_id`/`corr_id` for correlation — not one physical row (would
  force one retention policy on both).
- `event_id` = event identity (dedupe key); `corr_id` groups a logical operation; `causation_id` links a
  resulting event to its cause. Microsoft: do **not** use a shared correlation context as the dedupe key.

## 8. Postgres specifics & observability

- **Payload column:** `jsonb` (built for processing/indexing) vs `bytea` (byte-exact). M1.7 uses `jsonb`,
  consistent with `audit.outbox`; document the key-order caveat.
- **Isolation:** keep the claim at `READ COMMITTED`. `ON CONFLICT DO NOTHING` at READ COMMITTED correctly
  dedupes under concurrency. Do **not** raise to REPEATABLE READ/SERIALIZABLE — `SELECT FOR UPDATE` on a
  concurrently updated row raises `40001`.
- **Index:** partial `(recorded_at, event_id) WHERE published_at IS NULL` (reorder the M0 index: leading
  `published_at` is redundant under the predicate; add a monotonic tiebreaker for deterministic claim
  order).
- **Health:** expose pending count, oldest-pending age, dead-letter count for `directory.outbox`
  (mirror `audit/checker.go`). Alerts: pending > 1000 for > 2 min; monotonically growing pending;
  dead-letter > 0; batch p95 > few seconds.

## Conflicts & gaps

- **Ordering:** pattern promises order; polling relay does not deliver it globally (primary-source
  conflict). Resolution: unordered by default; per-aggregate best-effort under one relay.
- **Lock-release timing:** M0 relay releases claim locks before publish (safe only single-relay);
  hardening item if >1 relay.
- **Exactly-once:** impossible across an external boundary; achievable only as exactly-once *effect*.
- **PII in events:** leading IAMs embed PII; Asmita's ids-only rule is a deliberate divergence.
- **Gaps:** no primary source for consumer dedupe-ledger retention; no canonical ZITADEL erasure-doc
  confirmation; `Nats-Msg-Id = event_id` is a natural application, not a cited convention; no
  regulator guidance naming event-payload minimization directly; no Asmita-scale throughput figures; no
  prescribed `max_attempts` beyond a 5–10 range; `jsonb` byte-exactness is an Asmita-specific decision.

## Recommended M1.7 defaults (derived, subject to user approval)

1. Ship `directory.outbox` written in the **same tx** as the business + audit rows.
2. At-least-once, **unordered** delivery documented; consumers tolerate out-of-order.
3. Keep `READ COMMITTED`; partial index `(recorded_at, event_id) WHERE published_at IS NULL`.
4. Add `max_attempts` (5–10) + dead-letter surface + monotonic backoff (`next_attempt_at`), closing M0 gaps.
5. `inbox` `ON CONFLICT (event_id) DO NOTHING` in the consumer's effect transaction is the only dedupe
   guarantee; bounded dedupe-retention purge.
6. Minimal payloads: ids + changed-field names; no PII values; shared `event_id`/`corr_id` with audit.
7. Subject catalog `iam.v1.*` with reserved families; additive-only evolution; no CloudEvents/registry now.
8. Expose `directory.outbox` lag + dead-letter in the health checker; single-relay (or atomic claim if
   more than one).
