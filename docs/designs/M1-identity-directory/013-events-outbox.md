# 013 — Directory domain events via transactional outbox (`iam.v1.*`)

| | |
| --- | --- |
| **Status** | APPROVED (user, 2026-10-10: "do as recommended and continue working") |
| **Task** | M1.7 — Events `iam.v1.user.created/updated/…` via outbox; consumers dedupe on `event_id` |
| **Depends** | M1.5 `[x]` (`012-admin-crud.md`) |
| **Done when** | events published in-tx; stub consumer dedupes on `event_id` |
| **Research** | `docs/research/2026-10-09-technical-directory-events-outbox.md` (root) + 3 dated axis notes in the sibling folder |
| **Upstream refs** | `008-identity-directory.md` §3/§4/§7.2 Q4/Q9/Q10; `006-outbox-audit-demo.md` §2/§4; `STRUCTURE.md` §2 rule 3/4/8, §5, §6; D006 D008 |
| **Grills** | self-grill §8; independent critic §9 (generator ≠ evaluator) |
| **GH issue** | #76 |

> **Gate**: **APPROVED 2026-10-10** — the user accepted every §7 recommendation below and directed
> implementation to proceed. §7 decisions are frozen as recorded; any later change re-opens the doc.

---

## 0. Read-first / preconditions (frozen facts this design builds on)

1. **Directory schema** (migrations `000001`–`000005`, all `[x]`): `directory.users`, `groups`,
   `memberships`, `credentials`, `identifiers`, `schema_versions`, `schema_config`,
   `idempotency_keys`. Every table carries `tenant_id` + `region`, RLS `ENABLE`+`FORCE`, policy
   `tenant_id = current_setting('app.tenant_id', true)`; `tenant_app` (NOBYPASSRLS) serves the request
   path, `system_batch` (BYPASSRLS) serves instance jobs (`000001_directory_tenancy.up.sql`).
2. **Directory write path** (`012`): every mutation runs on ONE `tenant_app` tx —
   `Idem.Claim` → business write(s) → `recordAudit` → `Idem.Finish` → commit
   (`internal/httpapi/idempotency.go:72,104-108`). `recordAudit(ctx, tx, action, resourceType, resourceID)`
   mints a uuidv7 `eventID` and calls `h.deps.Audit.RecordAudit(ctx, tx, Entry{EventID, Entity,
   Action, Actor:"admin", CorrID:RequestID(ctx), OpID:OpID(ctx), TenantID:h.cfg.TenantID,
   Region:h.cfg.Region, Payload})` (`internal/httpapi/support.go:99-109`). It writes **only**
   `audit.audit_log` (no outbox) — the M1.5 audit-only seam.
3. **Nine mutation sites** call `recordAudit` today:
   `user.create` (users.go:89), `user.update` (:226), `user.delete` (:252),
   `group.create` (groups.go:49), `group.update` (:139), `group.delete` (:165),
   `membership.add` (memberships.go:46), `membership.revoke` (:104),
   `attribute_schema.publish` (schema.go:36).
4. **Audit module** (`006`, frozen): `audit.Store.Record(ctx, tx, Entry)` writes `audit.outbox` +
   `audit.audit_log` sharing `Entry.EventID`; `audit.Store.RecordAudit(ctx, tx, Entry)` writes only
   `audit_log` (`modules/audit/store.go:32-70`). `audit.NewInboxPublisher(store)` is the registered
   `spi.Publisher` default `"inbox"`; `Publish` does `INSERT INTO audit.inbox … ON CONFLICT (event_id)
   DO NOTHING` (`modules/audit/inbox_publisher.go:24-30`). `audit.Relay` claims via
   `nextOutbox` (`… FOR UPDATE SKIP LOCKED ORDER BY recorded_at`, `store.go:86-107`), publishes,
   `markPublished`, best-effort `bumpAttempts` (`modules/audit/relay.go`). `audit.NewOutboxLagChecker`
   reports pending count (`modules/audit/checker.go`).
5. **Envelope / seam** (frozen): `libs/evbus.Event{ID, Type, Source, Time, CorrID, OpID, TenantID,
   Region, Payload []byte}`; `NewEvent(type, source)` mints `ID` via `ids.New()` and sets `Time`
   (`libs/evbus/event.go`). `libs/spi.Publisher{Publish(ctx, evbus.Event) error}`; `DefaultPublisher =
   "inbox"`; `Register`/`SetDefault`/`Default` (`libs/spi/publisher.go`). The `libs/evbus/event_test.go`
   uses source `"directory"` for `iam.v1.user.created` — the source convention for this module.
6. **Composition root** (`cmd/asmita/main.go`): builds a raw `pgxpool.New(pool)` and a
   `tenancy.NewTenantPool(tenantPool)`; `wireAudit` registers the inbox publisher, starts the audit
   relay goroutine (`AUDIT_RELAY_POLL_MS`/`AUDIT_RELAY_BATCH`), registers the audit-lag checker;
   `wireDirectory` mounts routes only when `DIRECTORY_TENANT_ID` is set and calls
   `directory.AdminRoutes(cfg, tenantPool, audit, log)` (audit is `auditcontract.AuditRecorder`).
7. **Boundary law** (`scripts/check-boundaries.sh`): a module may import another module only via its
   `contract/`; `directory` imports only `modules/audit/contract` + `modules/gateway/contract`. A
   relay/store that lives in `modules/directory/internal/...` may import `libs/*` freely.
8. **`system_batch` pool does not exist in `cmd` yet** — only the raw pool and `tenantPool`. M1.7 adds
   `tenancy.NewSystemPool` (already implemented in `libs/tenancy`) to the composition root.

---

## 1. Scope

### 1.1 In scope
- `modules/directory` gains a **directory-owned transactional outbox** in schema `directory`
  (`directory.outbox`) written in the **same `tenant_app` tx** as the business row and the audit row
  (STRUCTURE rule 3; 008 §4; 006 §3).
- A **directory relay** (module-owned, mirroring `modules/audit/relay.go`) drains `directory.outbox`
  through the existing `libs/spi.Publisher` seam (default target `audit.inbox`, deduped on `event_id`).
- A **subject catalog** for `iam.v1.user.*` shipped now, with the reserved families
  `iam.v1.group.*` / `iam.v1.membership.*` / `iam.v1.attribute_schema.*` (§7 Q1 decides emit-now vs
  reserve-only).
- Mutation sites call a new `recordMutation(ctx, tx, action, subject, resourceType, resourceID)` that
  mints one `eventID`, writes the directory outbox row, and writes the `audit_log` row with the **same**
  `eventID` (shared correlation key; research root §7).
- New migration `000006_events_outbox` (`directory.outbox` + RLS + grants + partial pending index).
- `cmd/asmita`: build the `system_batch` pool; wire the directory relay + directory-outbox lag checker.
- Same-change docs: `modules/directory/README.md`, `modules/audit/README.md` (inbox now serves both
  modules' relays — no audit code change), `MILESTONES.md` 1.7 tick (at verification), GH #76.

### 1.2 Out of scope (explicitly deferred)
- **A real broker / NATS** → when a consumer exists (M5.3). M1.7 keeps the inbox default
  (`Nats-Msg-Id = event_id` is documented but not wired — no broker).
- **Global ordering** — M1.7 delivers **at-least-once, unordered** (research root §2). No per-aggregate
  ordering promise; a single relay instance yields approximate `recorded_at` order, best-effort only.
- **CloudEvents wire envelope, schema registry, event versioning tooling** → M5.3.
- **Dead-letter replay tooling / backoff column / `LISTEN/NOTIFY`** — M1.7 ships a `max_attempts`
  cutoff + a dead-letter count, no replay UI (research root §3/§8).
- **`audit.inbox` dedupe-ledger retention/purge + an `oldest-pending` age metric** — M1.7 writes the
  ledger (via audit's inbox publisher) but ships **no purge job** and reports only `count(*)`-based
  pending/dead-letter; both deferred to the D006/M5 broker-track work (research root §8; axis
  `dedupe-and-pii` §1; axis `outbox-relay-hardening` §4). Accepted trade-off: the inbox grows
  unbounded until then.
- **PII values in payloads** — never (research root §6).
- **`audit.outbox` hardening** (M0 relay's pre-publish lock release, no max-attempts on the audit
  path) — a separate D006 hardening; M1.7 hardens the **directory** relay only (§7 Q6).
- RBAC/PEP (M3), sessions (M2), SCIM/webhooks (M4/M5).

---

## 2. Constraints (inherited; not re-litigated)

- **STRUCTURE rule 3**: business write + outbox insert in ONE local tx; relay publishes; consumers
  dedupe on `event_id` (at-least-once).
- **STRUCTURE rule 4**: every store carries `tenant_id` + `region`; tenant context only from the
  verified session/token (M1 stand-in: operator env). `directory.outbox` obeys this (§3.2).
- **STRUCTURE rule 8**: every SQL statement idempotent (`CREATE … IF NOT EXISTS`, `DROP POLICY IF
  EXISTS` then `CREATE`).
- **STRUCTURE rule 2 / boundary test**: `directory` writes only its own schema; it reads/writes
  `audit` only through `modules/audit/contract` + the `spi.Publisher` seam (the inbox write is audit's
  code, not directory's).
- **STRUCTURE §5**: **no new dependencies** (stdlib, `pgx`, `libs/ids`, `libs/evbus`, `libs/spi`,
  `libs/tenancy`, existing `google/uuid`).
- **008 §4 / 006 §3**: per-module outbox — "any module that later needs its own outbox (M1.7 events)
  replicates the pattern in its own schema"; relay via `libs/spi.Publisher`, default inbox publisher
  lives in `modules/audit`.
- **Audit is append-only; payload metadata-only** (008 §6 row 4) — no password, hash, token, or PII
  value. Tests assert absence.
- **Events name facts, not data** (research root §6): ids + changed-field names; values are fetched
  from the owning module. No PII in the event payload.

---

## 3. Design

### 3.1 Subject catalog (`modules/directory/internal/outbox/subjects.go`)

Subject form is `domain.vN.event` (STRUCTURE rule 4). Source string is `"directory"` (matches
`libs/evbus/event_test.go`).

| Audit action | Subject (recommended, §7 Q2/Q3) | File:line |
| --- | --- | --- |
| `user.create` | `iam.v1.user.created` | users.go:89 |
| `user.update` | `iam.v1.user.updated` (or `iam.v1.user.status_changed` when the PATCH body carries `status`) | users.go:226 |
| `user.delete` | `iam.v1.user.deleted` | users.go:252 |
| `group.create` | `iam.v1.group.created` | groups.go:49 |
| `group.update` | `iam.v1.group.updated` | groups.go:139 |
| `group.delete` | `iam.v1.group.deleted` | groups.go:165 |
| `membership.add` | `iam.v1.membership.added` | memberships.go:46 |
| `membership.revoke` | `iam.v1.membership.revoked` | memberships.go:104 |
| `attribute_schema.publish` | `iam.v1.attribute_schema.published` | schema.go:36 |

`internal/outbox/subjects.go` holds these as `const` strings plus `Source = "directory"`:

```go
package outbox

// Source is the CloudEvents `source` value for directory events (matches
// libs/evbus/event_test.go).
const Source = "directory"

// Subject catalog shipped at M1.7. Reserved families are declared here whether
// or not they are emitted (see design 013 §7 Q1).
const (
    SubjectUserCreated   = "iam.v1.user.created"
    SubjectUserUpdated   = "iam.v1.user.updated"
    SubjectUserStatus    = "iam.v1.user.status_changed"
    SubjectUserDeleted   = "iam.v1.user.deleted"

    SubjectGroupCreated  = "iam.v1.group.created"
    SubjectGroupUpdated  = "iam.v1.group.updated"
    SubjectGroupDeleted  = "iam.v1.group.deleted"

    SubjectMembershipAdded   = "iam.v1.membership.added"
    SubjectMembershipRevoked = "iam.v1.membership.revoked"

    SubjectAttributeSchemaPublished = "iam.v1.attribute_schema.published"
)
```

**Alternatives** (research root §5): names aligned to the peer IAMs — ZITADEL/Keycloak
`created/updated/deleted` vs added/removed. Recommendation keeps `created/updated/deleted` for
resource lifecycle and `.added`/`.revoked` for memberships (matches the audit action names and the
membership state machine `active`→`revoked`).

### 3.2 Schema — `directory.outbox` (migration `000006_events_outbox`)

**New file `modules/directory/migrations/000006_events_outbox.up.sql`** (fully qualified; idempotent
per rule 8):

```sql
-- M1.7: directory-owned transactional outbox (D008 §4, D006 §3, STRUCTURE rule 3).
-- Business row + outbox row + audit row commit in ONE tenant_app tx; the relay
-- drains it via libs/spi.Publisher (default: audit.inbox). Idempotent (rule 8).

CREATE TABLE IF NOT EXISTS directory.outbox (
    event_id     uuid PRIMARY KEY,
    tenant_id    text NOT NULL,
    region       text NOT NULL,
    subject      text NOT NULL,
    source       text NOT NULL,
    corr_id      text NOT NULL,
    op_id        text NOT NULL,
    payload      jsonb NOT NULL DEFAULT '{}'::jsonb,
    recorded_at  timestamptz NOT NULL DEFAULT now(),
    attempts     integer NOT NULL DEFAULT 0,
    published_at timestamptz
);

-- RLS: like every directory table (rule 4). tenant_app writes only its own
-- tenant's events; system_batch (BYPASSRLS) drains the queue.
ALTER TABLE directory.outbox ENABLE ROW LEVEL SECURITY;
ALTER TABLE directory.outbox FORCE ROW LEVEL SECURITY;

DROP POLICY IF EXISTS outbox_tenant ON directory.outbox;
CREATE POLICY outbox_tenant ON directory.outbox
    FOR ALL
    USING (tenant_id = current_setting('app.tenant_id', true))
    WITH CHECK (tenant_id = current_setting('app.tenant_id', true));

-- Partial index: pending rows only (stays small forever); deterministic claim
-- order by (recorded_at, event_id).
CREATE INDEX IF NOT EXISTS directory_outbox_pending_idx
    ON directory.outbox (recorded_at, event_id)
    WHERE published_at IS NULL;

-- tenant_app: INSERT its own events (RLS WITH CHECK). system_batch: drain.
GRANT INSERT ON directory.outbox TO tenant_app;
GRANT SELECT, INSERT, UPDATE, DELETE ON directory.outbox TO system_batch;
```

`000006_events_outbox.down.sql`:

```sql
-- Reversible: drop the directory outbox. system_batch/tenant_app grants vanish
-- with the table.
DROP TABLE IF EXISTS directory.outbox;
```

Rationale (research root §8): `jsonb` payload mirrors `audit.outbox`; the partial index predicate
matches the relay query exactly; `attempts` already exists so `max_attempts` needs no schema change.

**Alternatives (offered, §7 Q4):**
- **A (recommended): RLS on `directory.outbox`, relay drains via `system_batch` (BYPASSRLS).**
  Consistent with rule 4 and the role matrix; no cross-schema special-case.
- **B: no RLS (mirror `audit.outbox`).** Fewer moving parts but repeats the pre-existing D006 gap
  (§8 Q17 in `012`) and violates rule 4 — rejected.

---

## 3.3 Directory outbox store (`modules/directory/internal/outbox/store.go`)

Module-owned, DB-bound (uses pgx); mirrors the outbox half of `modules/audit/store.go` but bound to
`directory.outbox`. Two pools by role: the **append** runs on the caller's `tenant_app` tx; the
**drain/read** methods run on the `system_batch` pool.

```go
package outbox

import (
    "context"

    "github.com/VinodAtwal/Asmita/libs/evbus"
    "github.com/jackc/pgx/v5"
    "github.com/jackc/pgx/v5/pgxpool"
)

// Store owns directory.outbox. Append is called on the caller's tenant_app tx
// (same tx as the business + audit rows); the drain methods use the system_batch
// pool (instance job; BYPASSRLS).
type Store struct {
    system *pgxpool.Pool
}

func NewStore(system *pgxpool.Pool) *Store { return &Store{system: system} }

// Append writes one outbox row on the caller's tx. event_id is the shared
// correlation key with the audit_log row (design 013 §3.5).
func (s *Store) Append(ctx context.Context, tx pgx.Tx, e evbus.Event) error {
    _, err := tx.Exec(ctx, `
        INSERT INTO directory.outbox
            (event_id, tenant_id, region, subject, source, corr_id, op_id, payload, recorded_at)
        VALUES ($1,$2,$3,$4,$5,$6,$7,$8,now())`,
        e.ID, e.TenantID, e.Region, e.Type, e.Source, e.CorrID, e.OpID, e.Payload)
    return err
}

// Drain/read helpers (claimNext, markPublished, bumpAttempts) live in relay.go and
// the count helpers in checker.go, exactly like modules/audit; all of them use the
// system_batch pool. Append always runs on the caller's tx.
```

Pending/dead-letter counts (health checker; §3.7):

```go
// PendingCount reports unpublished rows (lag sign).
func (s *Store) PendingCount(ctx context.Context) (int, error) {
    var n int
    err := s.system.QueryRow(ctx,
        `SELECT count(*) FROM directory.outbox WHERE published_at IS NULL`).Scan(&n)
    return n, err
}

// DeadLetterCount reports rows that exhausted max_attempts (never published).
func (s *Store) DeadLetterCount(ctx context.Context) (int, error) {
    var n int
    err := s.system.QueryRow(ctx,
        `SELECT count(*) FROM directory.outbox WHERE published_at IS NULL AND attempts >= $1`,
        maxAttempts).Scan(&n)
    return n, err
}
```

---

## 3.4 Directory relay (`modules/directory/internal/outbox/relay.go`)

Mirrors `modules/audit/relay.go` (008 §4 explicitly endorses "replicate the pattern in its own
schema"), with three research-derived hardenings: `Time` populated from `recorded_at`; a
`max_attempts` cutoff so a poison row cannot retry forever; a deterministic `ORDER BY (recorded_at,
event_id)`.

```go
package outbox

import (
    "context"
    "errors"
    "log/slog"
    "time"

    "github.com/VinodAtwal/Asmita/libs/evbus"
    "github.com/VinodAtwal/Asmita/libs/spi"
)

// maxAttempts dead-letters a row after this many failed deliveries (research
// root §3: 5-10 commonly cited; M1.7 picks 10). No replay UI at M1.7.
const maxAttempts = 10

type Relay struct {
    store     *Store
    publisher spi.Publisher
    poll      time.Duration
    batch     int
    log       *slog.Logger
}

func NewRelay(store *Store, publisher spi.Publisher, poll time.Duration, batch int, log *slog.Logger) *Relay {
    if poll <= 0 { poll = 500 * time.Millisecond }
    if batch <= 0 { batch = 100 }
    return &Relay{store: store, publisher: publisher, poll: poll, batch: batch, log: log}
}

// Run pumps immediately, then loops on the poll interval until ctx is cancelled
// (mirrors audit.Relay.Run so a backlog drains without waiting one interval).
func (r *Relay) Run(ctx context.Context) {
    t := time.NewTicker(r.poll)
    defer t.Stop()
    for {
        if err := r.Pump(ctx); err != nil && !errors.Is(err, context.Canceled) {
            r.log.Error("directory relay pump failed", "err", err)
        }
        select {
        case <-ctx.Done():
            return
        case <-t.C:
        }
    }
}

// Pump claims up to batch events and publishes each, marking it published. A
// publish failure leaves the row pending (attempts already bumped) for the next
// poll; redelivery is safe because the consumer dedupes on event_id.
func (r *Relay) Pump(ctx context.Context) error {
    events, err := r.store.claimNext(ctx, r.batch)
    if err != nil {
        return err
    }
    for _, e := range events {
        if err := r.publisher.Publish(ctx, e); err != nil {
            r.log.Error("directory relay publish failed",
                "event_id", e.ID, "subject", e.Type, "err", err)
            continue
        }
        if err := r.store.markPublished(ctx, e.ID); err != nil {
            r.log.Error("directory relay markPublished failed", "event_id", e.ID, "err", err)
        }
    }
    return nil
}

// claimNext: FOR UPDATE SKIP LOCKED with attempts < maxAttempts and a
// deterministic order.
func (s *Store) claimNext(ctx context.Context, batch int) ([]evbus.Event, error) {
    tx, err := s.system.Begin(ctx)
    if err != nil { return nil, err }
    defer func() { _ = tx.Rollback(ctx) }()

    rows, err := tx.Query(ctx, `
        SELECT event_id, tenant_id, region, subject, source, corr_id, op_id, payload, recorded_at
        FROM directory.outbox
        WHERE published_at IS NULL AND attempts < $2
        ORDER BY recorded_at, event_id
        FOR UPDATE SKIP LOCKED
        LIMIT $1`, batch, maxAttempts)
    if err != nil { return nil, err }

    events := []evbus.Event{}
    defer rows.Close()
    for rows.Next() {
        var e evbus.Event
        if err := rows.Scan(&e.ID, &e.TenantID, &e.Region, &e.Type, &e.Source,
            &e.CorrID, &e.OpID, &e.Payload, &e.Time); err != nil {
            return nil, err
        }
        events = append(events, e)
    }
    if err := rows.Err(); err != nil { return nil, err }
    if err := tx.Commit(ctx); err != nil { return nil, err }

    _ = s.bumpAttempts(ctx, events) // best-effort; redelivery is safe (inbox dedupes)
    return events, nil
}

func (s *Store) bumpAttempts(ctx context.Context, events []evbus.Event) error {
    if len(events) == 0 { return nil }
    _, err := s.system.Exec(ctx, `
        UPDATE directory.outbox SET attempts = attempts + 1 WHERE event_id = ANY($1)`,
        eventIDs(events))
    return err
}

func eventIDs(events []evbus.Event) []string {
    ids := make([]string, len(events))
    for i, e := range events { ids[i] = e.ID }
    return ids
}

func (s *Store) markPublished(ctx context.Context, eventID string) error {
    _, err := s.system.Exec(ctx,
        `UPDATE directory.outbox SET published_at = now() WHERE event_id = $1`, eventID)
    return err
}
```

Delivery contract (researched, documented in the module README): **at-least-once, unordered**. A
crash between `Publish` and `markPublished` re-claims on the next poll (`attempts` was already
incremented) and republishes; the inbox `ON CONFLICT (event_id) DO NOTHING` absorbs the duplicate.
The claim tx is READ COMMITTED (default) and short; `SKIP LOCKED` is safe only for a single relay
instance at M1.7 (documented).

---

## 3.5 In-tx write path (`internal/httpapi/support.go` + mutation call sites)

`recordAudit` becomes `recordMutation`, writing BOTH rows sharing one `eventID`:

```go
// recordMutation writes, on the caller's tenant_app tx: (1) a directory.outbox
// event row and (2) the append-only audit_log row, sharing event_id. Both commit
// or roll back with the business write (STRUCTURE rule 3). Subject is the
// iam.v1.* catalog constant; payload is metadata-only (no PII values).
func (h *handler) recordMutation(ctx context.Context, tx pgx.Tx,
    action, subject, resourceType, resourceID string) error {
    eventID, err := ids.New()
    if err != nil { return err }
    payload, err := json.Marshal(map[string]string{
        "action": action, "resource_type": resourceType, "resource_id": resourceID,
    })
    if err != nil { return err }

    if err := h.deps.Outbox.Append(ctx, tx, evbus.Event{
        ID:       eventID,
        Type:     subject,
        Source:   outbox.Source,
        CorrID:   gwycontract.RequestID(ctx),
        OpID:     gwycontract.OpID(ctx),
        TenantID: h.cfg.TenantID,
        Region:   h.cfg.Region,
        Payload:  payload,
    }); err != nil {
        return err
    }
    return h.deps.Audit.RecordAudit(ctx, tx, auditcontract.Entry{
        EventID: eventID, Entity: resourceID, Action: action, Actor: "admin",
        CorrID: gwycontract.RequestID(ctx), OpID: gwycontract.OpID(ctx),
        TenantID: h.cfg.TenantID, Region: h.cfg.Region, Payload: payload,
    })
}
```

- `Deps` gains `Outbox *outbox.Store` (`handler.go`), supplied by `AdminRoutes`.
- Eight call sites pass a constant subject; `updateUser` (users.go:226) is the ninth and, under §7
  Q2's recommended answer, computes the subject conditionally — `SubjectUserStatus` when the PATCH
  body carries `status`, else `SubjectUserUpdated` — so it is the **only** handler with a one-line
  subject expression rather than a constant. (If Q2 resolves to "always `updated`", all nine become
  constants.) No other handler logic changes.
- The old `recordAudit` is **removed** (no audit-only mutation remains; §7 Q1 recommends emitting all
  nine).
- Payload stays the compact `{action, resource_type, resource_id}` metadata (no PII, no values);
  §7 Q3 decides whether to add changed-field names.

**Event `Time`**: `Append` leaves `recorded_at = now()` in the row; the relay selects `recorded_at`
into `Event.Time`. The envelope `Time` is authoritative for the DB commit time, not the publish time.

---

## 3.6 Wiring (`modules/directory`, `cmd/asmita`)

**`modules/directory/outbox.go`** (new, module root — cmd may not import `internal/`):

```go
package directory

import (
    "context"
    "log/slog"
    "time"

    "github.com/VinodAtwal/Asmita/libs/spi"
    "github.com/VinodAtwal/Asmita/modules/directory/internal/outbox"
    gwycontract "github.com/VinodAtwal/Asmita/modules/gateway/contract"
    "github.com/jackc/pgx/v5/pgxpool"
)

// OutboxRelay is the exported lifecycle handle for the directory relay.
type OutboxRelay interface{ Run(ctx context.Context) }

// NewOutboxRelay builds the directory relay bound to directory.outbox. The pool
// MUST be the system_batch pool (BYPASSRLS instance job; see 013 §3.2).
func NewOutboxRelay(pool *pgxpool.Pool, pub spi.Publisher, poll time.Duration, batch int, log *slog.Logger) OutboxRelay {
    return outbox.NewRelay(outbox.NewStore(pool), pub, poll, batch, log)
}

// NewOutboxLagChecker reports directory-outbox pending + dead-letter counts.
func NewOutboxLagChecker(pool *pgxpool.Pool) gwycontract.Checker {
    return outbox.NewLagChecker(outbox.NewStore(pool))
}
```

`admin.go` `AdminRoutes` gains the outbox store dependency: the append path needs a `*outbox.Store`,
but the append runs on the **request** tx (tenant_app), so the store only needs the system pool for
its drain methods — one `Store` value can serve both (append uses the passed `tx`). `AdminRoutes`
constructs `outbox.NewStore(systemPool)` and passes it into `httpapi.Deps`.

The audit dependency stays the **contract interface** (`auditcontract.AuditRecorder`) — `admin.go`
already imports it (`admin.go:8`) and `cmd` passes the concrete `*audit.Store`, which satisfies it
structurally; the boundary test allows only `modules/audit/contract`. New signature:

```go
func AdminRoutes(cfg AdminConfig, tenantPool, systemPool *pgxpool.Pool,
    audit auditcontract.AuditRecorder, log *slog.Logger) []gwycontract.Route
```

(Alternative: `AdminConfig`/a `Deps` struct carries the pools; §7 Q5.)

**`cmd/asmita/main.go`**:
1. After `tenantPool`, build `systemPool, err := tenancy.NewSystemPool(ctx, dsn)` and `defer
   systemPool.Close()`.
2. In the `DATABASE_URL` block, after `wireAudit`, start the directory relay:
   `go directory.NewOutboxRelay(systemPool, pub, dirPoll, dirBatch, log).Run(ctx)` where `pub` is the
   same `spi.Default()` publisher the audit relay uses (`AUDIT_RELAY_POLL_MS`/`AUDIT_RELAY_BATCH`
   default 500/100; add `DIRECTORY_RELAY_POLL_MS`/`DIRECTORY_RELAY_BATCH` optional env, defaulting to
   the audit values).
3. Register `checks.Register(directory.NewOutboxLagChecker(systemPool))`.
4. `wireDirectory` passes `systemPool` to `directory.AdminRoutes`.
5. **Guard the publisher**: reuse the `spi.Default()` value that `wireAudit` already resolved and
   guarded (log + skip if error/nil, `main.go:149-157`); never start the relay with a nil publisher.

The relay starts whenever `DATABASE_URL` is set (independent of `DIRECTORY_TENANT_ID`), because it is
an instance job; the **routes** stay deny-closed behind `DIRECTORY_TENANT_ID` (unchanged).

---

## 3.7 Health checker (`modules/directory/internal/outbox/checker.go`)

Mirrors `modules/audit/checker.go` (`Name`/`Kind`/`Critical`/`Check`), reporting both pending and
dead-letter counts:

```go
package outbox

import (
    "context"
    "fmt"

    gwycontract "github.com/VinodAtwal/Asmita/modules/gateway/contract"
)

type LagChecker struct{ store *Store }

func NewLagChecker(store *Store) *LagChecker { return &LagChecker{store: store} }

func (*LagChecker) Name() string           { return "directory.outbox.lag" }
func (*LagChecker) Kind() gwycontract.Kind { return gwycontract.KindSubsystem }
func (*LagChecker) Critical() bool         { return false }

// Check is non-critical (a lagging relay delays fan-out but never loses data —
// the business + outbox rows are already durable in one tx). Thresholds (§7 Q7):
// any dead-lettered row => fail; pending > 1000 => degraded; else pass.
func (c *LagChecker) Check(ctx context.Context) gwycontract.Result {
    pending, err := c.store.PendingCount(ctx)
    if err != nil {
        return gwycontract.Result{Status: gwycontract.StatusFail,
            Detail: fmt.Sprintf("outbox query failed: %v", err)}
    }
    dead, err := c.store.DeadLetterCount(ctx)
    if err != nil {
        return gwycontract.Result{Status: gwycontract.StatusFail,
            Detail: fmt.Sprintf("outbox query failed: %v", err)}
    }
    if dead > 0 {
        return gwycontract.Result{Status: gwycontract.StatusFail,
            Detail: fmt.Sprintf("%d dead-lettered outbox rows", dead)}
    }
    if pending > 1000 {
        return gwycontract.Result{Status: gwycontract.StatusDegraded,
            Detail: fmt.Sprintf("%d unpublished outbox rows", pending)}
    }
    return gwycontract.Result{Status: gwycontract.StatusPass, Detail: "outbox drained"}
}
```

`Kind()` is `KindSubsystem` to mirror `modules/audit/checker.go:22`; `PendingCount`/`DeadLetterCount`
(§3.3) run on the system pool. There is no `StatusWarn` in `gateway/contract` — the enum is
`StatusPass/StatusDegraded/StatusFail/StatusOK/StatusDown` (`contract/health.go:18-24`).

---

## 3.8 Data flow / transaction

```
POST/PATCH/DELETE /admin/v1/... (mutation)
  └─ h.idempotent (idempotency.go:54)
       └─ tenancy.Begin(tenantPool, {TenantID,Region})            [tenant_app, RLS GUCs set]
            ├─ Idem.Claim(ctx, tx, tenant, surface, key)          [directory.idempotency_keys]
            ├─ business write(s)                                   [directory.users/groups/…]
            ├─ recordMutation(ctx, tx, action, subject, type, id):
            │     ├─ Outbox.Append(ctx, tx, evbus.Event{…})        [directory.outbox INSERT — RLS WITH CHECK]
            │     └─ Audit.RecordAudit(ctx, tx, Entry{same EventID}) [audit.audit_log INSERT]
            ├─ Idem.Finish(ctx, tx, …)
            └─ tx.Commit  →  business + outbox + audit + idempotency all-or-nothing
  (separate) directory relay (system_batch):
     claimNext (FOR UPDATE SKIP LOCKED, attempts<10, order recorded_at,event_id)
       → spi.Publisher.Publish → audit.inbox INSERT ON CONFLICT (event_id) DO NOTHING
       → markPublished
```

Duplicate redelivery (relay crash between publish and mark) re-inserts the same `event_id`; the
`audit.inbox` PK + `ON CONFLICT DO NOTHING` is the dedupe ledger (research root §4).

---

## 4. Test plan (every assertion enumerated)

### 4.1 Unit (`modules/directory/internal/outbox`)
1. `TestSubjectCatalog`: every shipped subject matches `^iam\.v1\.(user|group|membership|attribute_schema)\.[a-z_.]+$` and is unique.
2. `TestNewRelayDefaults`: poll ≤ 0 ⇒ 500 ms; batch ≤ 0 ⇒ 100.

### 4.2 Integration — store/relay (`modules/directory/internal/outbox/store_integration_test.go`, `-tags=integration`)
Tagged `integration`; run against compose Postgres (`make dev`). Uses the system pool for setup/asserts.
3. `TestAppendAndClaim`: append one event on a `tenant_app` tx; commit; `claimNext` returns it with `Type`, `Source="directory"`, `CorrID`, `OpID`, `TenantID`, `Region`, `Payload`, non-zero `Time`.
4. `TestClaimSkipLocked`: two concurrent `claimNext` calls never return the same `event_id`.
5. `TestClaimOrdersByRecordedAtEventID`: events inserted out of order come back in `(recorded_at, event_id)` order.
6. `TestMarkPublishedRemovesFromClaim`: after `markPublished`, `claimNext` no longer returns it; `PendingCount` decrements.
7. `TestMaxAttemptsDeadLetter`: `bumpAttempts` past `maxAttempts` excludes the row from `claimNext`; `DeadLetterCount` == 1; and `PendingCount` == 1 too (`WHERE published_at IS NULL` deliberately includes dead-lettered rows — assert exactly this).
8. `TestAppendRequiresTenantGUC`: `Append` on a tx with **no** `app.tenant_id` GUC is rejected by the RLS `WITH CHECK` (deny-closed).
9. `TestAppendCrossTenantRejected`: with GUC tenant A, appending a row whose `TenantID` is B fails the policy.
10. `TestSystemPoolSeesAllTenants` (BYPASSRLS): a row written under tenant A is claimable/countable via the system pool.
11. `TestInboxDedupeOnEventID`: publish the **same** `evbus.Event` twice through `audit.NewInboxPublisher`; exactly one `audit.inbox` row for that `event_id`.
11b. `TestLagCheckerThresholds`: drained ⇒ `StatusPass`; seed 1001 pending ⇒ `StatusDegraded`; seed one row at `attempts = maxAttempts` ⇒ `StatusFail`; assert `Name()=="directory.outbox.lag"`, `Kind()==contract.KindSubsystem`, `Critical()==false`.
11c. `TestMigrationIdempotentReplay`: apply `000006` up → down → up against a scratch schema; the second up succeeds and `directory.outbox`, policy `outbox_tenant`, and index `directory_outbox_pending_idx` each exist exactly once (rule 8).

### 4.3 Integration — relay (`relay_integration_test.go`)
12. `TestPumpPublishesAndMarks`: seed an event; a recording `spi.Publisher` captures it; `Pump` publishes once and marks published; second `Pump` publishes nothing.
13. `TestPumpPublishFailureKeepsPending`: a failing publisher ⇒ row stays unpublished and `attempts` increases; a later successful `Pump` publishes it.

### 4.4 End-to-end (`cmd/asmita/events_integration_test.go`, `-tags=integration`)
14. `TestUserCreateEmitsEventInTx`: POST `/admin/v1/users` ⇒ exactly one `directory.outbox` row with `subject='iam.v1.user.created'`, one `audit.audit_log` row with the **same** `id`, and the outbox row's `tenant_id`/`region` equal the config.
15. `TestEventRowCountOnFailure`: a mutation that violates a store invariant (e.g. duplicate group name) rolls back ⇒ **no** `directory.outbox` row and **no** `audit_log` row.
16. `TestRelayPublishesToInbox`: run `directory.NewOutboxRelay` (system pool + audit inbox publisher) until the row is delivered; `audit.inbox` has the event; `published_at` set.
17. `TestConsumerDedupeOnEventID`: deliver the same `event_id` twice (two relays / re-run `Pump` on a manually un-published row) ⇒ exactly one `audit.inbox` row (Done-when proof).
18. `TestNoPIIInPayload`: after user create with email/name/username/password, assert the outbox `payload::text` contains no email, name, password, or hash substring; only `{action,resource_type,resource_id}` (+ optional `fields` — §7 Q3).
18b. `TestDeleteEmitsStatusEvent`: DELETE user ⇒ subject per §7 Q2 mapping; re-DELETE (no audit) writes no new event.
18c. `TestReservedFamilies`: if §7 Q1 = emit-all, group/membership/attribute_schema mutations each emit their subject; if reserve-only, assert only `user.*` is emitted.

Verification commands (recorded in §10):
```
make check
make dev
make test-integration
```

---

## 5. Same-change docs
- `modules/directory/README.md`: outbox table, relay, subject catalog, `recordMutation`, tx flow,
  `system_batch` wiring, delivery contract (at-least-once, unordered).
- `modules/audit/README.md`: the default inbox publisher now serves both relays; no audit code change.
- `MILESTONES.md` 1.7 tick (at verification); GH #76 close.
- `docs/STRUCTURE.md`: only if the layout/dependency tables change (they do not — no new dep/lib).

---

## 6. Rollback

- Code: revert the M1.7 commit(s); no other module consumes directory events yet.
- DB: `000006_events_outbox.down.sql` drops `directory.outbox` (grants/RLS vanish). Business, audit,
   and idempotency rows are untouched. Events already in `audit.inbox` are additive.
- Irreversible: outbox/audit rows already written (append-only by design) — acceptable for M1.

---

## 7. Open questions (user decisions; each with a recommended answer + evidence)

**Resolved 2026-10-10 (user): all eight recommendations accepted; implementation proceeds as
specified.** Consequences locked in: emit all nine subjects (Q1); `updateUser` computes
`status_changed` vs `updated` (Q2); minimal metadata payload (Q3); RLS + `system_batch` drain (Q4);
extended `AdminRoutes` signature (Q5); directory relay only, audit hardening deferred (Q6);
`DIRECTORY_RELAY_*` + `StatusDegraded`/`StatusFail` checker (Q7); `maxAttempts = 10`, no backoff (Q8).

| Q | Question | Recommendation | Evidence |
| --- | --- | --- | --- |
| 1 | Emit **all** M1 mutation events (user/group/membership/attribute_schema) now, or only `iam.v1.user.*` and reserve the other families? | **emit all nine** — 008 §4's stated intent is "so every M1 mutation is both audited and evented"; the `recordMutation` helper is generic, so reserving the subjects while never emitting them leaves the stated goal unmet. Alternative: user-only now (closest to the task-row wording), reserve the rest. | 008 §1/§4; MILESTONES 1.7; 012 §1.2 (M1.5 deferred events) |
| 2 | User-lifecycle subject mapping: PATCH always `iam.v1.user.updated`, or `iam.v1.user.status_changed` when the body changes `status`? | use all four: create→`created`, PATCH(non-status)→`updated`, PATCH with `status` in body → `status_changed`, DELETE(soft) → `deleted` | 008 §7.2 Q4 lists all four subjects; research root §5 |
| 3 | Event payload fields | minimal `{action, resource_type, resource_id}` (no PII, no values) for M1.7; add changed-field **names** (`fields:["name","status"]`) as a later additive `v1` change | research root §6 (link-don't-embed); 012 §8 Q14 (audit payload is this same shape) |
| 4 | RLS on `directory.outbox` + drain via `system_batch`, or no RLS (mirror `audit.outbox`)? | RLS + `system_batch` drain (role matrix; rule 4) | STRUCTURE rule 4; 008 §4 role matrix; research root §8 |
| 5 | Relay/outbox wiring signature: extend `AdminRoutes(…, tenantPool, systemPool, audit, log)` vs a `deps` struct? | extend the signature (minimal, matches the existing `AdminRoutes` style) | `modules/directory/admin.go:12` |
| 6 | Harden the M0 `audit.outbox` relay too (lock-release-before-publish, no max-attempts), or directory only? | directory only at M1.7; file a separate D006 hardening item for the audit relay | research root §3 (Asmita M0 caution) |
| 7 | Relay poll/batch env names + checker thresholds | `DIRECTORY_RELAY_POLL_MS`/`DIRECTORY_RELAY_BATCH` default to audit's; checker: any dead-letter ⇒ `StatusFail` detail, pending > 1000 ⇒ `StatusDegraded`, else pass | `AUDIT_RELAY_*` precedent; research root §8; `contract/health.go:18-24` |
| 8 | `maxAttempts = 10` (no backoff column) — acceptable? | yes; add monotonic backoff (`next_attempt_at`) only if failures are observed | research root §3 |

---

## 8. Self-grill (design-grill 1–17)

1. **Restatement**: §1–§4 specify every file, signature, DDL, tx boundary, and assertion.
2. **Preconditions**: migrations `[x]`; `RecordAudit`, inbox publisher, `spi.Publisher`, `evbus.Event`,
   `tenancy.NewSystemPool` all exist and were read; `AdminRoutes` signature and handler deps verified.
3. **Options**: §7 Q1–Q8 each carry alternatives + a recommendation.
4. **Failure modes**: outbox row cannot exist without the business row (one tx); relay crash ⇒
   at-least-once, inbox dedupes; poison row dead-letters at `maxAttempts`.
5. **Invariants**: tenant from env only; RLS WITH CHECK on append; audit append-only; payload
   metadata-only; no cross-module schema access.
6. **Seams**: reuse `spi.Publisher` (no new seam); directory relay is a module-owned copy (008 §4).
7. **Concurrency**: `FOR UPDATE SKIP LOCKED`; `ORDER BY (recorded_at,event_id)`; single relay at M1.7
   (documented); `attempts<maxAttempts`.
8. **Security**: no request-derived tenant; no PII/secret in payload; system pool is an instance job,
   never request-scoped.
9. **Data ownership**: directory writes only `directory.*`; the inbox write is `modules/audit`'s
   publisher (not a directory cross-schema write); audit via `audit/contract`.
10. **Events**: `iam.v1.*` shipped here; envelope unchanged; reserved families decided by Q1.
11. **Deps**: none new.
12. **Testability**: §4 enumerated; commands given.
13. **Docs**: §1.1/§7.
14. **Rollback**: §7 (migration down + code revert).
15. **Boundary**: `directory` imports only `audit/contract` + `gateway/contract` + `libs/*`.
16. **Verification**: §4 commands; §10 records results.
17. **Open questions**: §7 (8 items), all recommendation-backed.

Corrections applied during self-grill: (a) `Event.Time` populated from `recorded_at` (M0 left it
zero); (b) `max_attempts` cutoff added (research gap); (c) `system_batch` pool added to `cmd`
(previously absent); (d) `Deps.Outbox` + `AdminRoutes` signature updated; (e) partial index keyed
`(recorded_at, event_id)` not `(published_at, recorded_at)`.

---

## 9. Independent critic (design-critic)

**Round 2 — independent critic** (generator ≠ evaluator; read-only agent, quote-backed findings,
each verified against the codebase).

**Verdict: APPROVED WITH CHANGES** — architecture sound (one tx, RLS, boundary, seam reuse all
confirmed against code), but the doc was not yet buildable-from-the-doc alone (findings 1–5) and had
minor gaps (6–11). All findings applied in this revision:

1. **[major]** §3.7 checker used a non-existent `StatusWarn` and had a comment-stub `Check` with no
   test. **Fixed**: real `Check` body on the real enum (`StatusPass/StatusDegraded/StatusFail`),
   `Kind()==KindSubsystem` (mirrors `audit/checker.go:22`), + integration test 11b.
2. **[major]** §3.5 promised "no other handler change" while §7 Q2 recommends a conditional
   `status_changed` subject. **Fixed**: §3.5 now states `updateUser` is the one handler that computes
   the subject (or stays constant if Q2 = always-`updated`).
3. **[major]** Verbatim Go didn't compile (unused `time`/`pgx` imports; `outbox.go` missing
   `"context"`). **Fixed**: import lists corrected in §§3.3/3.4/3.6.
4. **[major]** `eventIDs(events)` referenced but undefined. **Fixed**: defined in §3.4.
5. **[major]** Dedupe-ledger (`audit.inbox`) retention/purge and `oldest-pending` age dropped
   silently. **Fixed**: §1.2 now records both as explicit deferrals with the unbounded-growth
   trade-off.
6. **[minor]** Test 7 left dead-letter/`PendingCount` semantics open. **Fixed**: asserts
   `PendingCount == 1` (dead-lettered rows are still `published_at IS NULL`).
7. **[minor]** Nil/error `spi.Default()` unguarded. **Fixed**: §3.6 point 5 reuses `wireAudit`'s
   guard.
8. **[minor]** `Run` waited for the first tick (audit pumps immediately). **Fixed**: §3.4 `Run` pumps
   first, then ticks.
9. **[minor]** Cites off (`idempotency.go:54-73`; `store.go:44-70`). **Fixed**: `:72,104-108` and
   `:32-70`.
10. **[minor]** No up/down/up migration-replay proof. **Fixed**: test 11c.
11. **[minor]** Policy named `directory_outbox_isolation`; house convention is `<table>_tenant`.
    **Fixed**: `outbox_tenant`.

Critic-confirmed-against-code (no change): `AdminRoutes`/`audit/contract` import, `recordAudit` +
9 call-site lines, `handler.Deps`, `RecordAudit` audit-only, inbox `ON CONFLICT (event_id)`, audit
relay helpers, `NewOutboxLagChecker`, envelope/`spi`/`NewSystemPool`, absence of a `system_batch`
pool in `cmd`, boundary rule + legality of all proposed imports, latest migration `000005`, task row
1.7 / issue #76.

---

## 10. Verify record

**2026-10-12 — implementation of the approved 013 scope.**

| Command | Result | Exit |
| --- | --- | --- |
| `make check` | build + vet + lint + boundary + unit tests all green (incl. `modules/directory/internal/outbox` unit tests) | 0 |
| `make dev` | Compose Postgres 16 already up (healthy); migrations applied via the target below | 0 |
| `make test-integration` | migrations up (audit + directory through `000006`) + all `-tags=integration` suites green, **incl. `cmd/asmita`** (events e2e) and `modules/directory/internal/outbox` | 0 |

New e2e suite `cmd/asmita/events_integration_test.go` (013 §4.4) all pass:
`TestUserCreateEmitsEventInTx` (14), `TestEventRowCountOnFailure` (15),
`TestRelayPublishesToInbox` (16), `TestConsumerDedupeOnEventID` (17 — redelivery of the
same `event_id` yields exactly one `audit.inbox` row; the Done-when proof),
`TestInboxDedupeOnEventID` (11), `TestNoPIIInPayload` (18), `TestUserSubjectMapping`
(18b), `TestReservedFamiliesEmitted` (18c). `modules/directory/internal/outbox`
integration tests 3–11b (incl. migration up/down/up in `cmd/asmita/internal/migrate`)
all pass.

**Correction applied during implementation (recorded):** the `cmd/asmita`
integration test binary never registered the password hashers (`main.go:48` does it at
startup, which tests skip), so `TestCreateUserWithCredentials` (pre-existing, M1.5) and
the new `TestNoPIIInPayload` denied-closed with 500. A `TestMain` in
`cmd/asmita/admin_integration_test.go` now calls `directory.RegisterHashersFromEnv()`
once per test binary. This is a test-harness fix only — no production code changed.

---

## 11. File manifest (planned)

**New**
- `modules/directory/migrations/000006_events_outbox.up.sql` / `.down.sql`
- `modules/directory/internal/outbox/{store.go,relay.go,checker.go,subjects.go}` (+ tests)
- `modules/directory/outbox.go` (exported `NewOutboxRelay`/`NewOutboxLagChecker`)
- `cmd/asmita/events_integration_test.go`

**Modified**
- `modules/directory/internal/httpapi/support.go` (`recordAudit` → `recordMutation`; +`Outbox` append)
- `modules/directory/internal/httpapi/{handler.go,users.go,groups.go,memberships.go,schema.go}`
  (`Deps.Outbox`; 9 call sites gain a subject)
- `modules/directory/admin.go` (`AdminRoutes` gains `systemPool`; builds `outbox.Store`)
- `cmd/asmita/main.go` (`systemPool`; directory relay + checker; pass system pool)
- `modules/directory/README.md`, `modules/audit/README.md`
- `MILESTONES.md` 1.7 tick (verification)
