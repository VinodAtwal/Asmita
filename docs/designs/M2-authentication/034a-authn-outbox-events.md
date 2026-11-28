# 034a — authN transactional outbox + the `authn.v1.*` event contract (M2.7 slice 1)

- **Status**: `APPROVED` — user decision 2026-11-25 (grill gate: rounds 12–13 clean; §8 Q-A1…Q-A9 + Q-A6b answered)
- **Parent**: [`034-m27-authn-events.md`](034-m27-authn-events.md) (umbrella: why, commitment
  inventory C1–C15, shared decisions SH-D1…D7) · **Task**: M2.7 (GH #84) · **Date**: 2026-11-21
- **Read-first**: umbrella §0/§2/§3 → research **`2026-11-21-technical-authn-events-taxonomy.md`**
  (F1–F6, R1–R3) → outbox primaries **`2026-10-09-technical-directory-events-outbox.md`** +
  **`013-events-outbox.md`** (mechanics frozen there) → `023c` §7.1–§7.4 (today's back-channel
  fan-out) → `025` §4b (payload keys).
- Covers umbrella commitments **C1, C3, C6 (events half), C7, C12, C13 (event-row half)**;
  declares (but does not emit)
  `authn.v1.login.succeeded` **and** `authn.v1.login.failed` for **`034b`** (Q-A6=B).

---

## 0. Why

### 0.1 Problem statement

Asmita's authN module writes in-tx audit rows but **emits no domain events at all**: `016` Q7
reserved `authn.v1.*` subjects without shipping them, `023` §5.5 "denominated" the
`session.*`/`token.*` event taxonomy to M2.7, `032d` deferred MFA outbox events, and `023c` §8 #2
chose **in-process, best-effort back-channel logout retries** — explicitly *because* no authn
outbox exists — to be reworked here. Without an outbox, (a) no downstream task (M4 provisioning,
M5 webhooks, M6 export) can consume authN facts without scraping tables, (b) back-channel logout
delivery **dies on restart** (the goroutine and its retry ladder live only in memory), and (c)
the audit row and the event row cannot share one `event_id` in one tx as STRUCTURE rule 3
requires for a business write.

### 0.2 Value

An `authn.outbox` built to the `013` template makes authN a contract-driven event source with
**zero** new mechanics (relay, dedupe, publisher seam all proven at M1.7) — the content work is
the subject catalog, the emission sites, and the durable back-channel delivery. Restart-safe
logout delivery converts a known durability hole into an at-least-once queue with bounded
attempts, fresh `logout_token`s per attempt (OIDC Back-Channel Logout §2.5/§4.1 — research F4),
and the existing audit trio as evidence.

### 0.3 Criticality & priority

Blast radius if absent: silent event loss for every future consumer + logout intents lost on
restart + a second contract invented ad-hoc later. Priority: M2.7 is the user-set active task
(umbrella §0.3); `034a` **builds before `034b`** (the login funnel event rides this substrate).

## 1. Scope

**In**: migration `000015_authn_outbox` (table + RLS + grants + partial index); subject catalog
+ payload specs; the in-tx emission helper + every emission site (§3.5); module relay with
subject routing for logout delivery (§3.6); lag checker + `cmd` wiring (§3.7); tests (§4).
**Out**: NATS/broker/consumers (M0.4); the `authn.login.*` **audit** family and ACR (**034b**);
`authn.v1.login.succeeded` **emission** (site lives in `034b` §3.1 — subject is declared here);
audit viewer/reader (M5.1); any event without a paired, already-shipping audit (options in §8).

## 2. Constraints (inherited, not re-litigated)

- STRUCTURE rules **1/2/3/4/6/11**: authn owns schema `authn`'s outbox; business write + outbox
  row + audit row in **ONE** `tenant_app` tx sharing one `event_id` (SH-D2); `tenant_id`+`region`
  on every row, RLS `FORCE`/`NOBYPASSRLS`, tenant context only from verified session/token;
  no new Go deps; every statement idempotent.
- SH-D1…D7 (umbrella): prefix `authn.v1.*`, metadata-only payloads (`025` §4b keys),
  `corr_id`/`op_id` from context, mechanics verbatim from `013`, `spi.Publisher` default =
  `audit.inbox`, no broker.
- `013` is the **template**: store/relay/checker/wiring signatures below mirror
  `modules/directory/internal/outbox/{store,relay,checker}.go` line-for-line except where §3.6
  routes logout delivery.
- Env-only config: `AUTHN_RELAY_POLL_MS`, `AUTHN_RELAY_BATCH` (defaults mirror directory's
  `AUDIT_RELAY_*` fallback chain).

## 3. Design

### 3.1 Subject catalog (`modules/authn/internal/outbox/subjects.go`)

```go
package outbox

// Source is the CloudEvents `source` value for authn events (mirrors
// directory's Source = "directory"; libs/evbus/event_test.go convention).
const Source = "authn"

// Subject catalog shipped at M2.7 (034a §3.1; declared by 016 Q7).
const (
	SubjectSessionCreated   = "authn.v1.session.created"
	SubjectSessionEnded     = "authn.v1.session.ended"
	SubjectSessionRevoked   = "authn.v1.session.revoked"
	SubjectGrantRevoked     = "authn.v1.grant.revoked"
	SubjectTokenIssued      = "authn.v1.token.issued"
	SubjectTokenRefreshed   = "authn.v1.token.refresh_rotated"
	SubjectTokenReuse       = "authn.v1.token.reuse_detected"
	SubjectTokenRevoked     = "authn.v1.token.revoked"
	SubjectMFAEnrolled      = "authn.v1.mfa.enrolled"
	SubjectMFAVerified      = "authn.v1.mfa.verified"
	SubjectMFARemoved       = "authn.v1.mfa.removed"
	SubjectLoginSucceeded   = "authn.v1.login.succeeded"    // emitted by 034b §3.1
	SubjectLoginFailed      = "authn.v1.login.failed"       // emitted by 034b §3.1 (Q-A6=B)
	SubjectLogoutDeliver    = "authn.v1.logout.deliver"     // work rows — never published
)
```

**Emission table** (every fact row pairs an existing audit row written in the *same* tx;
payload keys ⊆ SH-D3 allowlist; `entity` = the audit row's entity):

| # | Subject | Emission site (file:approx-line, verified 2026-11-21) | Paired audit action | Payload |
| --- | --- | --- | --- | --- |
| E1 | `session.created` | `internal/session/store.go:253` (`Create` via `newEntry`) | `authn.session.created` | `{client_id, amr, aal, acr}` |
| E2 | `session.ended` | `internal/session/store.go:504` (`End` — the audit sits in `End`; `EndSession` at `:425` is only the self-tx wrapper that delegates to it) | `authn.session.ended` | `{reason}` |
| E3 | `session.revoked` | `internal/session/store.go:569` (`auditEnded`, bulk end) | `authn.session.revoked` | `{count, reason}` (Q-A9a) |
| E4 | `grant.revoked` | `internal/session/grants.go:96` | `authn.grant.revoked` | `{}` (entity = client_id) |
| E5 | `token.issued` | `internal/opstorage/token.go:186` | `authn.token.issued` | `{scopes, amr, grant}` (`016` §7.11) |
| E6 | `token.refresh_rotated` | `internal/opstorage/rotate.go:500` | `authn.token.refresh_rotated` | reuse the audit payload already built there |
| E7 | `token.reuse_detected` | `internal/opstorage/rotate.go:252` | `authn.token.reuse_detected` | reuse audit payload |
| E8 | `token.revoked` | `internal/opstorage/token.go:419` | `authn.token.revoked` | `{}` |
| E9 | `mfa.enrolled` / `mfa.verified` / `mfa.removed` | **four** sites, two helpers: `mfa/postgres.go:95` (`enrolled`) and `:239` (`removed`) via `s.recordPayload` (`postgres.go:191`); `mfa/postgres.go:182` (backup-code verify) and `mfa/service.go:310` (TOTP verify) — both funnel into `recordAuditPayload` (`service.go:348`, the single choke point that mints the id) | matching `authn.mfa.*` | **byte-equal to the audit payload (SH-D3)**: `{method:"totp"}` for enrolled/removed, `{method:"totp"\|"backup"}` for verified (M2.7 critic correction — an earlier draft's "`{}` otherwise" contradicted SH-D3 and the shipped audit payloads) |
| E10 | `logout.deliver` | **seven sites** — every tx that ends sessions, appended **before `tx.Commit`** replacing the post-commit `notifySessionEnded` call: `opstorage/logout.go:173` (`TerminateSessionFromRequest`), `:207` (`TerminateSession`), `opstorage/rotate.go:437` (refresh-reuse eraser), `opstorage/sessionops.go:58/94/140/161` (`Revoke`/`RevokeAllOthers`/`RevokeGrant`/`RevokeAllForSubject`) — all via the new `appendLogoutDeliveries` helper (§3.6) | skip-leg audits `authn.logout.skipped` moved in-tx (§3.6) | `{session_id, client_id, subject, tenant_slug}` (work-row payload — never published) |
| E11 | `login.succeeded` | **`034b` §3.1** — funnel `SetAuthRequestAuthorized` (`opstorage/authrequest.go:287`) | `authn.login.succeeded` (034b) | `{client_id, amr, aal, acr}` |
| E12 | `login.failed` | **`034b` §3.1** — F1/F2 via `FailSignInAttempt` + F3/F4 via `RecordLoginFailure` (Q-A6=B, Q-A6b=A: the whole family, both seams) | `authn.login.failed` (034b) | `{reason, attempts?, identifier_fp?}` — byte-equal to the audit payload (SH-D3; `identifier_fp` per Q-B9=A, `""` ⇒ key omitted) |

**E1–E3 payload footnote (GRILL #2 C2a-1 → Q-A9):** those payloads are **not yet in the
rows** — today `Create` (`store.go:253-258`) and `End` (`:504-511`) write `newEntry`'s default
`{}` (`:708`, no enrichment) and `auditEnded` writes `{count}` (`:573`); §3.3's `appendEvent`
copies `entry.Payload`, so without Q-A9(a) the events would carry `{}`/`{count}` instead of the
keys above. Q-A9 recommends **(a) enriching `entry.Payload` before `RecordAudit` at the three
sites** (E1 four keys · E2 `reason` · E3 keep `count` + pass `reason` through): additive,
metadata-only, audit and event stay byte-identical per SH-D3, and no test asserts the current
`{}` (grep 2026-11-22). E11 needs no such footnote — `authn.login.succeeded` is a **new** audit
row whose payload `034b` §3.1's success hook defines.

**Non-emissions (explicit):** `authn.login.failed` **does** pair an outbox event as of
Q-A6=B / Q-A6b=A (E12 — both seams, the whole F1–F4 family). Every *other* failure fact stays
audit-only — their in-tx audit rows are written by `034b` F5–F7 (method twins:
`authn.saml.*`, `authn.webauthn.*`, `authn.recovery.*`), `authn.token.policy_clamped`,
`authn.session.step_up`,
**`authn.session.{create_failed,revoke_denied,logout}`, `authn.consent.denied`,
`authn.client.auth_failed`, `authn.account.*`, and the three non-event `authn.mfa.*` actions
(`backup_codes_issued`, `remember_device_issued`, `remember_device_used` — E9's events cover
only enrolled/verified/removed)**, passkey credential actions, `authn.logout.*` **outcome**
audits — audit-only, until a consumer needs them (§8 Q-A4/A5). Step transitions stay
unaudited (`032c` D31 re-affirmed). **Exhaustiveness pinned (GRILL #9 R9-1):** the E-table
∪ this list now covers every action in `034b` §3.2's inventory (grep-verified 2026-11-24 —
the eight bolded entries were missing before; an earlier draft's list was accurate but
incomplete, so a reader reconciling the two docs found actions with no disposition).

### 3.2 Schema — migration `000015_authn_outbox` (verbatim; idempotent per rule 11)

`modules/authn/migrations/000015_authn_outbox.up.sql`:

```sql
-- M2.7 (034a §3.2): authn-owned transactional outbox (034 §3 SH-D2/D6). The
-- business row, this outbox row and the audit row commit in ONE tenant_app tx
-- sharing one event_id; a module-internal relay drains it via libs/spi.Publisher
-- (default: audit.inbox), routing authn.v1.logout.deliver rows to the
-- back-channel executor instead (034a §3.6). Idempotent per rule 11.
-- Mechanics mirror directory.outbox (013 §3.2); next_attempt_at is the one
-- addition (per-row retry scheduling for logout delivery backoff).

CREATE TABLE IF NOT EXISTS authn.outbox (
    event_id        uuid PRIMARY KEY,
    tenant_id       text NOT NULL,
    region          text NOT NULL,
    subject         text NOT NULL,
    source          text NOT NULL,
    corr_id         text NOT NULL,
    op_id           text NOT NULL,
    payload         jsonb NOT NULL DEFAULT '{}'::jsonb,
    recorded_at     timestamptz NOT NULL DEFAULT now(),
    next_attempt_at timestamptz NOT NULL DEFAULT now(),
    attempts        integer NOT NULL DEFAULT 0,
    published_at    timestamptz
);

ALTER TABLE authn.outbox ENABLE ROW LEVEL SECURITY;
ALTER TABLE authn.outbox FORCE ROW LEVEL SECURITY;

DROP POLICY IF EXISTS outbox_tenant ON authn.outbox;
CREATE POLICY outbox_tenant ON authn.outbox
	FOR ALL
	USING (tenant_id = current_setting('app.tenant_id', true))
	WITH CHECK (tenant_id = current_setting('app.tenant_id', true));

CREATE INDEX IF NOT EXISTS authn_outbox_pending_idx
	ON authn.outbox (recorded_at, event_id)
	WHERE published_at IS NULL;

GRANT INSERT ON authn.outbox TO tenant_app;
GRANT SELECT, INSERT, UPDATE, DELETE ON authn.outbox TO system_batch;
```

Down file: `DROP TABLE IF EXISTS authn.outbox;`.

**Why RLS here but not on `audit_log`** (reconciles umbrella C9): this table is *written* per
tenant on live request paths today (rule 4 applies immediately); `audit.audit_log`'s RLS question
concerns the *read* side and carries the standing `012 §8 Q17` decision (`034b` §3.6/Q-B6).

### 3.3 Outbox store (`modules/authn/internal/outbox/store.go`) — mirrors directory's

```go
// Store owns authn.outbox. Append runs on the caller's tenant_app tx (same tx
// as the business + audit rows); drain/count methods use the system_batch pool
// (instance job; BYPASSRLS).
type Store struct{ system *pgxpool.Pool }

func NewStore(system *pgxpool.Pool) *Store

// Append writes one outbox row on the caller's tx; e.ID is the shared
// event_id with the paired audit row (034 §3 SH-D2).
func (s *Store) Append(ctx context.Context, tx pgx.Tx, e evbus.Event) error

func (s *Store) PendingCount(ctx context.Context) (int, error)      // published_at IS NULL
func (s *Store) DeadLetterCount(ctx context.Context) (int, error)   // attempts >= maxAttempts
```

`Append` INSERTs `(event_id, tenant_id, region, subject, source, corr_id, op_id, payload,
recorded_at, next_attempt_at)` — `next_attempt_at = now()` for fact rows (claim ≈ immediate).

**Emission helpers** (minimal-diff evolution of the existing per-package audit helpers):

```go
// opstorage (storage.go) — recordAudit gains an eventSubject-aware sibling;
// recordMutation mints ONE ids.New() event_id shared by the audit row and the
// outbox row; when eventSubject == "" it degrades to audit-only:
func (s *Storage) recordMutation(ctx context.Context, tx pgx.Tx, t tenancy.Tenant,
	action, actor, entity, eventSubject string, payload []byte) error
// existing recordAudit stays for audit-only sites (callers unchanged)

// session — newEntry unchanged; sites E1–E3/E4 call after RecordAudit:
func (s *Store) appendEvent(ctx context.Context, tx pgx.Tx, t tenancy.Tenant,
	entry auditcontract.Entry, subject string) error // uses entry.EventID

// mfa — no sibling: the existing shared helper recordAuditPayload
// (mfa/service.go:348) gains an eventSubject string param; postgres.go's
// recordPayload (postgres.go:191) delegates to it, so ALL FOUR E9 sites
// (postgres.go:95/182/239 + service.go:310) are covered by one edit.
// eventSubject == "" ⇒ audit-only (backup_codes_issued keeps its behavior).
```

**Dep plumbing** (pinned — `OPRoutes` builds the appender itself; cmd stays directory-shaped,
mirroring `directory.UserDeps` → `outbox.NewStore(d.SystemPool)` at `userwriter.go:39`):

- `authn.Deps` (`modules/authn/authn.go:79`) gains one field **`SystemPool *pgxpool.Pool`**;
  `cmd/asmita/authn.go` passes the `systemPool` it already holds.
- `OPRoutes` (`authn.go:136`) builds `appender := outbox.NewStore(deps.SystemPool)` (root may
  import `internal/*`) and threads it — as the `EventAppender` value — into **all three**
  constructors, whose signatures change exactly once:

```go
session.New(pool, audit, cfg, now, outbox EventAppender)                        // 5th param
mfa.NewPostgresStore(pool, audit, log, outbox EventAppender)                    // 4th param
opstorage.Deps.Outbox EventAppender                                             // new field
```

- **Nil posture (pinned):** a nil `EventAppender` ⇒ the event write is **skipped, the audit row
  still written** (mirrors the existing nil-audit no-op in `mfa/service.go`). Unit tests that
  construct stores directly pass `nil`; every path through `OPRoutes` passes a real store.
- `EventAppender` is the 1-method interface declared by the *consumer* package (rule 5):

```go
type EventAppender interface {
	Append(ctx context.Context, tx pgx.Tx, e evbus.Event) error
}
```

### 3.4 Relay (`modules/authn/internal/outbox/relay.go`) — mirror + subject routing

```go
const maxAttempts = 10 // dead-letter; no replay UI at M2.7 (mirror 013)

// LogoutDeliverer executes ONE logout-deliver row: resolve the member's target,
// mint a FRESH logout_token, POST, audit (034a §3.6). Declared by outbox
// (consumer, rule 5), implemented by the existing provider logoutFanout (023c
// §7.4), obtained from OPRoutes and passed to NewRelay as a constructor value —
// no package-global registry (multi-env tests build one OP per env; §8 Q-A8).
type LogoutDeliverer interface {
	DeliverLogout(ctx context.Context, e evbus.Event) error
}

type Relay struct {
	store     *Store
	publisher spi.Publisher // nil ⇒ fact rows wait (logged); deliveries still run
	deliverer LogoutDeliverer
	poll      time.Duration // default 500ms
	batch     int           // default 100
	log       *slog.Logger
}

func NewRelay(store *Store, publisher spi.Publisher, deliverer LogoutDeliverer,
	poll time.Duration, batch int, log *slog.Logger) *Relay

func (r *Relay) Run(ctx context.Context)  // pump-immediately loop, mirrors audit/directory Run
func (r *Relay) Pump(ctx context.Context) error
```

**Claim** (one queue, deterministic order, retry scheduling):

```sql
SELECT event_id, tenant_id, region, subject, source, corr_id, op_id, payload,
       recorded_at, attempts
FROM authn.outbox
WHERE published_at IS NULL AND attempts < $2 AND next_attempt_at <= now()
  AND ($4::boolean OR subject <> 'authn.v1.logout.deliver')  -- $4 = deliverer != nil
ORDER BY recorded_at, event_id
FOR UPDATE SKIP LOCKED
LIMIT $1;
-- claim tx also: UPDATE authn.outbox SET attempts = attempts + 1
--                WHERE event_id = ANY($3);  (attempts bumped at claim, mirror 013)
```

The `$4` filter is the **nil-deliverer guard**: a relay built without a deliverer never claims
deliver rows, so they can neither panic nor burn `attempts` (in production `wireAuthn` only
starts the relay after `OPRoutes` returned the deliverer — §3.7 — so this is test-only defense).

**Pump routing per row:**

- `subject != authn.v1.logout.deliver` → `publisher.Publish(ctx, e)`; on error log + leave
  pending (attempts already bumped); on success `markPublished(e.ID)`.
- `subject == authn.v1.logout.deliver` → `deliverer.DeliverLogout(ctx, e)`; on success
  `markPublished`; on error `UPDATE … SET next_attempt_at = now() + $backoff(attempts)` where
  backoff = `{30s, 2m, 10m, 1h, 1h…}` capped (research F4 practice ladder; fresh token per
  attempt happens inside `DeliverLogout` — the token is minted per call, never stored).
  **Two ladders, both kept — pinned (GRILL #5 R5-7):** the schedule above is the *outer*
  (relay) ladder; `deliver()` → `post()` keeps today's *inner* `{1s, 4s, 16s}` ladder
  (`logoutRetries = 3`, `logout.go:32/41-43`) — ≤4 POSTs per relay attempt on the same fresh
  token (21 s spread), so a transient blip resolves without waiting 30 s. Worst case total:
  10 × 4 = **40 POSTs** over ≈ 6 h 16 m (the §3.6 Σ ≈ 6 h 12 m is the outer ladder alone; the
  inner spread adds ≤ 3.5 min). An implementer must not "simplify" by stripping one ladder
  without recording that decision.
  **Audits stay per-attempt** (the existing `authn.logout.delivery_failed` written by
  `deliver()` on each failed `post()` — same row shape/action as today; the *count* grows to
  ≤10 because the relay retries — no new audit behavior). `attempts >= maxAttempts` ⇒ terminal: row stays unpublished (dead-letter ⇒ lag
  checker **Fail**) and the last `delivery_failed` row is the abandonment evidence.
- **Deliver rows are never published to the inbox** (they are internal work items; the durable
  *fact* for consumers is `session.ended` E2). Documented so nobody later "fixes" the routing.

### 3.5 Emission sites (exact edits; every row = rule 3 + SH-D2)

| Site | Edit |
| --- | --- |
| `session/store.go` E1–E3 | in the same tx as the existing `RecordAudit(entry)` → `appendEvent(ctx, tx, t, entry, outbox.SubjectSession…)` |
| `session/grants.go` E4 | same, `SubjectGrantRevoked` |
| `opstorage/token.go` E5/E8, `rotate.go` E6/E7 | replace `s.recordAudit(...)` at those four calls with `s.recordMutation(..., outbox.SubjectToken…, payload)` (helper mints once, writes audit + outbox) |
| `mfa/postgres.go` + `mfa/service.go` E9 | one edit: `recordAuditPayload` (`service.go:348`) gains the `eventSubject` param — all four sites flow through it (`recordPayload` delegates; `service.go:310` calls directly) |
| `opstorage/logout.go` + `sessionops.go` + `rotate.go` E10 | §3.6 — `appendLogoutDeliveries` at all **seven** end sites, before `tx.Commit` |
| `034b` §3.1 E11/E12 | slice-2 edits: the funnel hook and the F1–F4 failure seams call `s.recordMutation(..., outbox.SubjectLogin{Succeeded,Failed}, payload)` — both subjects declared in §3.1, exact call shapes in `034b` §3.1 |
| `authn.Deps` / `OPRoutes` | `Deps.SystemPool` + OPRoutes threads the appender into the three constructors (§3.3) |

Guard rails: no emission on **read** paths; no emission where no paired audit exists (§3.1
non-emissions); payload builders get a unit test that rejects keys outside SH-D3.

### 3.6 Back-channel logout rework (umbrella C7; `023c` §8 #2)

**Today**: the session-end **tx** writes its audits and commits, then (post-commit)
`notifySessionEnded` (`opstorage/session.go:23`) fans out from **seven call sites** —
`logout.go:173` (`TerminateSessionFromRequest`), `logout.go:207` (`TerminateSession`),
`rotate.go:437` (refresh-reuse eraser), `sessionops.go:58/94/140/161` (`Revoke`,
`RevokeAllOthers`, `RevokeGrant`, `RevokeAllForSubject`) — each spawning
`provider.logoutFanout.SessionEnded`: list members → per-member `run` with
`defaultLogoutBackoff()` retries + SSRF-guarded POST + trio audits. **Durable intent = none**
(restart ⇒ goroutine, ladder and every undelivered intent are gone; `023c` chose in-process
retries only because no outbox existed).

**Rework (option A of §8 Q-A3 — recommended):**

1. **In-tx member resolution** — two new `opstorage` methods (all seven sites already hold
   `tx`, `tenant`, the session-id list and the subject **before** `tx.Commit`):

```go
// logoutTargetsTx mirrors LogoutTargets (logout.go:244) on the caller's tx —
// the same session_clients ⋈ clients join, so in-tx resolution sees exactly
// what the post-commit lookup sees today (incl. RevokeGrant's just-deleted
// memberships: same rows, same semantics, same commit point).
func (s *Storage) logoutTargetsTx(ctx context.Context, tx pgx.Tx, sessionID string) ([]LogoutTarget, error)

// appendLogoutDeliveries replaces the post-commit notifySessionEnded call at
// all seven sites; it runs BEFORE tx.Commit. slug == "" (no issuer in ctx)
// ⇒ log + return nil — today's silent no-delivery, preserved.
func (s *Storage) appendLogoutDeliveries(ctx context.Context, tx pgx.Tx, t tenancy.Tenant,
	sessionIDs []string, subject string) error
```

   Per member:
   - **empty** `back_channel_logout_uri` → the existing `authn.logout.skipped{reason:"no_endpoint"}`
     audit, now written **in-tx** (was post-commit — a `023c` deviation, §5); **no** deliver row.
     (The `insecure_uri` leg stays in `deliver()` — the SSRF guard runs at delivery time.)
   - **non-empty** → one `appendEvent`-style outbox row `SubjectLogoutDeliver` with payload
     `{session_id, client_id, subject, tenant_slug}` (E10). `subject` and `tenant_slug` are what
     the relay-time executor needs: the relay has no request context, `tenancy.Tenant` carries
     only `{ID, Region}` (no slug — `libs/tenancy/tenancy.go:25`), and `mint()` requires the
     subject. `tenant_slug` is a tenant identifier, not user PII (SH-D3 unaffected), and deliver
     rows are **never published** — they are work items, so they pair no audit row of their own;
     the session-end *fact*'s audit + `session.ended` outbox row (E2) are already in this tx
     (SH-D2 applies to facts; noted so the asymmetry is not "fixed" later).
2. **Seam swap** — the seven post-commit `notifySessionEnded` calls are **removed**;
   `SessionEndNotifier` + `Storage.SetNotifier` (`session.go:16-18`) and the
   `provider.go:75` `storage.SetNotifier(p.logout)` wiring are **deleted** — and so are
   `logoutFanout.SessionEnded` (`provider/logout.go:94`) and its `run` loop (`:113`): their
   only caller is `notifySessionEnded` (`opstorage/session.go:28`), so they become dead code
   that `golangci-lint`'s `unused` cannot flag (exported method). Their work is superseded —
   member listing by the in-tx `logoutTargetsTx`, per-member execution by `DeliverLogout`
   (GRILL #5 R5-6). The seam is replaced by `LogoutDeliverer` (§3.4): `Provider.LogoutDeliverer()`
   exposes the fan-out and `wireAuthn` passes it to the relay as a constructor value (§3.7) — no
   package-global registry, because `cmd/asmita` tests build several OPs in one process and a
   process-global deliverer would cross-wire envs (§8 Q-A8).
3. **`DeliverLogout`** = `logoutFanout` methods re-composed for single-member execution:
   - unmarshal the payload and rebuild the context the request path used to provide:
     `ctx = issuer.WithTenant(ctx, tenancy.Tenant{ID: e.TenantID, Region: e.Region}, p.TenantSlug)`
     (`issuer.go:149`), then `iss := f.resolver.Issuer(p.TenantSlug)` — this also re-scopes
     `SigningKey(ctx)` (`keys.go:20` derives the tenant from ctx) and every audit write;
   - re-resolve the target on the pool: `LogoutTargets(ctx, p.SessionID)` filtered to
     `p.ClientID` — **not found** ⇒ `authn.logout.skipped{reason:"client_gone"}` + return nil
     (self-healing: markPublished); found ⇒ the existing `deliver()` (its `allowedURI` guard,
     `guardedDial`, fresh-`mint`-per-call and trio audits all reused — no duplicated delivery
     logic);
   - `deliver` gains an `error` return: mint/POST failure propagates to the relay → backoff;
     skip paths return nil → markPublished.
4. **Semantics**: at-least-once; `published_at` = delivered-or-skipped-or-abandoned; the queue
   survives restart (the point of the rework). A failing RP retries on the §3.4 ladder — the
   first three retries land within ≈ 12.5 min, Σ ≈ 6 h 12 m over all 10 attempts before the row
   dead-letters (lag **Fail**) — **not** "≈ 15 min" as an earlier draft said; a dead row stays
   until a replay UI exists (M5.1).

**Alternative shapes** in §8 Q-A3: (B) facts-only outbox, inline retries kept (no code; needs
`023c` wording waived); (C) dedicated `authn.logout_queue` table (cleanest separation of
event-vs-work, second migration + second drain loop).

### 3.7 Wiring (`modules/authn/outbox.go` + `cmd/asmita/authn.go`)

```go
// modules/authn/outbox.go (root wrapper — mirrors directory/outbox.go:19-25;
// root may import internal/*, cmd may not)
type OutboxRelay interface{ Run(ctx context.Context) }

// LogoutDeliverer is outbox.LogoutDeliverer, re-exported so cmd never names an
// internal package type (it only passes the value through).
type LogoutDeliverer = outbox.LogoutDeliverer

// NewOutboxRelay builds store + relay and returns the drain loop. The deliverer
// comes from OPRoutes (the provider that implements it), so every env/test
// process delivers through its own OP — no package-global registry (Q-A8).
// pub == nil ⇒ fact rows wait (logged); deliveries still run (§3.4).
func NewOutboxRelay(pool *pgxpool.Pool, pub spi.Publisher, deliverer LogoutDeliverer,
	poll time.Duration, batch int, log *slog.Logger) OutboxRelay

func NewOutboxLagChecker(pool *pgxpool.Pool) gwycontract.Checker // "authn.outbox.lag"
```

`OPRoutes` gains one return value (3 call sites — `cmd/asmita/authn.go:39` and the two
`cmd/asmita` integration tests — mechanical `_`):

```go
func OPRoutes(cfg Config, deps Deps) ([]gwycontract.Route, LogoutDeliverer, error)
// returns prov.LogoutDeliverer(); non-nil whenever err == nil (provider.New
// runs on every OPRoutes success path).
```

`cmd/asmita/authn.go` — the relay starts **inside `wireAuthn`, immediately after `OPRoutes`
succeeds**. Ordering is the point: the provider (and therefore the deliverer) exists before the
first claim, so deliver rows can never be claimed with a nil deliverer. This replaces the
originally-planned `wireAuthnRelay` next to `wireDirectoryRelay` (main.go:246) — which would
have run **before** `wireAuthn` (main.go:159) and burned deliver-row attempts against a not-yet
constructed provider:

```go
routes, deliverer, err := authn.OPRoutes(*cfg, authn.Deps{…, SystemPool: systemPool})
if err != nil { lookupPool.Close(); return nil, err }
// authn outbox relay (034a §3.7) — same shape as wireDirectoryRelay, but it
// must not precede OPRoutes: the deliverer comes from there.
checks.Register(authn.NewOutboxLagChecker(systemPool))
poll := time.Duration(envInt("AUTHN_RELAY_POLL_MS", envInt("AUDIT_RELAY_POLL_MS", 500))) * time.Millisecond
batch := envInt("AUTHN_RELAY_BATCH", envInt("AUDIT_RELAY_BATCH", 100))
pub, perr := spi.Default()
if perr != nil {
	log.Warn("no default publisher for authn relay; facts wait, deliveries run", "err", perr)
	pub = nil // §3.4: nil publisher ⇒ fact rows wait; deliver rows still drain
}
go func() {
	log.Info("authn relay started", "poll", poll.String(), "batch", batch)
	authn.NewOutboxRelay(systemPool, pub, deliverer, poll, batch, log).Run(ctx)
}()
return routes, nil
```

When `cfg == nil` (authn disabled) `wireAuthn` returns before this block — no relay, no lag
checker, and no sessions can be created ⇒ no *new* deliver rows. (Rows left over from a
previously-enabled run linger undrained while disabled — documented; re-enabling resumes them
and the lag checker sees them again.) The request-path `EventAppender` is built
inside `OPRoutes` from the same `deps.SystemPool` (§3.3). **No cross-module imports; no cmd
reach into `internal/`.**

### 3.8 Data flow / transaction (one login, end to end)

1. `POST /login` → `SetAuthRequestAuthorized` → tx: session row + device row +
   `audit(…session.created)` + `outbox(session.created)` — **one tx, one shared `event_id`**.
1b. A failed attempt (F1/F2) or throttle hit (F3/F4) → tx: attempt patch (when applicable) +
   `audit(authn.login.failed)` + `outbox(authn.v1.login.failed)` — **one tx, one shared
   `event_id`** (E12, Q-A6=B). The 429 itself is written to the client first and stands
   regardless — an audit/event-write failure is logged, never promoted (`034b` §3.1).
2. Token endpoint → tx: grant/token write + `audit(token.issued)` + `outbox(token.issued)`.
3. Later `/logout` → tx: session end + trio/`skipped` audits + N × `outbox(logout.deliver)`.
4. Relay (≤500 ms later): claims fact rows → `Publish` → `audit.inbox` (`event_id UNIQUE` =
   consumer dedupe; `Nats-Msg-Id` = `event_id` only if a broker is ever registered); claims
   deliver rows → fresh `logout_token` → POST → `markPublished` or backoff.
5. Readiness: `authn.outbox.lag` → Fail on dead-letter, Degraded > 1000 pending (mirror `013` §3.7).

## 4. Test plan (every assertion enumerated)

**Unit (`modules/authn/internal/outbox`, no DB):**
- **U1** every subject constant matches `^authn\.v1\.[a-z_]+\.[a-z_]+$` and is unique; deliver
  subject excluded from the publishable set.
- **U2** payload builders for **E1–E12 (incl. E10's `{session_id, client_id, subject,
  tenant_slug}` and E11/E12's `034b` §3.1 payloads `{client_id,amr,aal,acr}` /
  `{reason,attempts?,identifier_fp?}`)** produce only SH-D3-allowlisted keys (table of expected key sets; fail on
  `token`, `code`, `secret`, `password`, raw UA/IP/email; `subject`/`tenant_slug` are the two
  declared exceptions — id and tenant identifier, SH-D3; `identifier_fp` is allowlisted by
  SH-D3's fingerprint clause).
- **U3** `Pump` routing: fact row → `Publish` called once + `markPublished`; publish error → not
  marked, attempts already bumped; deliver row → `DeliverLogout` called, **never** `Publish`.
- **U4** deliver failure sets `next_attempt_at` per the backoff schedule (30s → 2m → 10m → 1h
  cap) and increments attempts; `attempts >= 10` excluded from claim.
- **U5** `DeliverLogout` mints a **fresh** token per invocation (counting fake mint; asserts no
  cached/replayed token — research F4).
- **U6** member with empty/gone target → `authn.logout.skipped` path (`no_endpoint` in-tx /
  `client_gone` at deliver), markPublished, no POST.
- **U7** `NewRelay` defaults (`poll<=0 → 500ms`, `batch<=0 → 100`) + lag checker statuses
  (dead>0 → Fail; pending>1000 → Degraded; else Pass).
- **U8** nil-deliverer guard: claim SQL with `$4=false` never selects `authn.v1.logout.deliver`
  rows (attempts untouched, no panic); with a fake deliverer the row routes to it. No registry
  exists to double-set (Q-A8 A).

**Integration (`-tags=integration`, real Postgres):**
- **I1** migration replay `000015` up → down → up (twice-through, rule 11) + `pg_policies`
  shows `outbox_tenant` + `relrowsecurity = t` + grants present.
- **I2** shared-id proof: one mutation tx → `audit_log` row and `authn.outbox` row with the
  **same `event_id`**; rollback drops both (no orphan).
- **I3** RLS: `tenant_app` INSERT with foreign `app.tenant_id` denied (`WITH CHECK`); drain on
  `system_batch` succeeds (rule 4 — mirrors `013` §4.2).
- **I4** claim concurrency: two concurrent `Pump`s over 50 rows → every row published (DB
  `published_at` = 50) and, driven through the **real** inbox publisher, **exactly 50
  `audit.inbox` rows** — at-least-once + `event_id` dedupe (Q-A10=a: the §3.4 claim carries no
  lease, so a double-publish in the claim→mark window is structural and must collapse at the
  consumer boundary).
- **I5** publish → `audit.inbox` row with `event_id UNIQUE`; re-publish attempt rejected
  (consumer dedupe).
- **I6** `appendLogoutDeliveries` in-tx (one session, two members — one with a URI, one empty):
  exactly one `authn.v1.logout.deliver` row + one `authn.logout.skipped{reason:"no_endpoint"}`
  audit + the session-end audit **in one tx** (rollback drops all three); a ctx without an
  issuer slug writes no deliver row; the seven-site conversion is proven by deletion itself —
  `notifySessionEnded`/`SetNotifier` are removed, so any missed caller fails `go build`.

**End-to-end (`cmd/asmita/events_integration_test.go`, mirror `013` §4.4):**
- **E1** password login via the **flows** `/login` path (`loginStub:false` — the production
  posture; the stub is a test shortcut) → outbox rows for `session.created` + `token.issued`
  + matching audit rows, shared ids, inbox delivery, second pump idempotent.
- **E2** logout with a fake RP (loopback `httptest`, `AUTHN_LOGOUT_ALLOW_INSECURE=1` per
  `023c` D5): deliver row → POST received (fresh token verified: signature valid, `typ=
  logout+jwt`, `aud`=client) → `published_at` set; fake RP returning 500 → attempts≥1 →
  `next_attempt_at` in future → still unpublished (restart-persistence: row queryable across
  relay restart = new `Relay` instance claims it).

## 5. Same-change docs

- `modules/authn/README.md`: new **Outbox** subsection (table, subjects, relay, env keys,
  deliver-row semantics, lag checker) + update the back-channel row (§3.6 semantics).
- Forward-ref updates (status notes, no rewrites): `016` Q7 ("emitted from M2.7 — landed, 034a"),
  `023` §5.5 (taxonomy landed; prefix deviation to `authn.v1.*` per SH-D1),
  `023c` §8 #2 (rework landed — shape A + the two deviations: in-tx `skipped`, notifier seam
  replaced), `032d` out-of-scope (MFA events landed, E9).
- `docs/research/2026-11-21-technical-authn-events-taxonomy.md` (already landed) linked from
  README.
- **No `docs/index.md` / `ARCHITECTURE.md` entry for the event contract** (GRILL #5 R5-2 — the
  umbrella §5 pointed at a decision this section didn't contain): its authority stays this doc +
  the authn README, the same posture `013` has for directory events; revisit when a consumer
  lands (M5 webhooks) and the contract needs a discoverable entry point.
- `MILESTONES.md` 2.7 note at close (umbrella §10 aggregate).

## 6. Rollback

Migration `000015 … down` (drop table; the relay block in `wireAuthn` then errors per pump →
logs an empty queue; safest order: stop the relay first — deploy note) + revert emission-site
edits (audit rows unaffected — they are independent inserts) + re-enable the `provider.go`
post-commit fan-out (one-line revert recorded in the §3.6 deviation note). No data-migration
risk: the table only ever holds pending/terminal queue rows.

## 7. Build order & dependencies

**First** of the two M2.7 slices; `034b` §3.1 depends on `Store.Append` + `recordMutation`
(declared subjects `SubjectLoginSucceeded` + `SubjectLoginFailed` — the latter under Q-A6=B).
`034a` requires nothing from `034b` — the dependency runs one way only.

## 8. Open questions (user decisions; one at a time, recommended answer first)

| Q | Question | Options → recommendation | Basis |
| --- | --- | --- | --- |
| **Q-A1** | Subject prefix — `023` §5.5 drafted `iam.v1.session.*`; `016` Q7 reserved `authn.v1.*`. | **(a) `authn.v1.*`** · (b) `iam.v1.*` for session/token facts. **(a)** — Q7 is the literal reservation; `iam.v1.*` = directory's live stream (11 subjects); one prefix per owning module. Records SH-D1 + the `023` spelling deviation. **Answered: (a) — 2026-11-24 (user).** | `016` Q7, research F2 |
| **Q-A2** | Outbox location — **(a)** authn-owned `authn.outbox` (migration + relay, mirror `013`) · **(b)** write the audit module's existing `audit.outbox` via `auditcontract.Store.Record` (M0 business seam — currently **zero callers**), no new table/relay. | **(a)** — `023` §5.5 says "any **authn** outbox"; directory already established per-module outbox (consistency); (b) puts logout **delivery execution** on the *audit* relay (wrong owner), folds authn traffic into the M0 proof table, and re-opens a dead seam instead of the proven `013` path. Cost of (a): one migration + one relay — mechanical. **Answered: (a) — 2026-11-24 (user).** | `023:244`, `013`, `modules/audit/README.md`, STRUCTURE rule 1/2 |
| **Q-A3** | Back-channel rework shape (§3.6): **(a)** subject-routed outbox (one table; deliver rows → executor; backoff column) · **(b)** outbox facts only, inline retries kept · **(c)** dedicated `authn.logout_queue`. | **(a)** — honors `023c` §8 #2 verbatim ("reuses them via the outbox"), restart-safe, one queue/one lag view, no second drain loop; cost = `next_attempt_at` column + routing branch. (b) waives the commitment; (c) is cleaner conceptually but is a second table + drain + migration against a promise that named *the outbox*. **Answered: (a) — 2026-11-24 (user).** | `023c:381`, research F4, `013` |
| **Q-A4** | Catalog breadth beyond the promised set: candidates `session.step_up`, `token.policy_clamped`, `credential.registered/removed` (webauthn), `recovery.*`, `mfa.backup_codes_issued`/`remember_device_*`. | **(a) ship the promised set only** (table §3.1) · (b) + `step_up` + `policy_clamped` (session/token compliance completeness) · (c) all candidates. **(a)** — STRUCTURE rule 6 (no speculative events; nothing downstream consumes them; adding a constant + one call site later needs no migration). (b) defensible if the user wants the session/token story "complete" now. **Answered: (a) — 2026-11-24 (user).** | STRUCTURE rule 6, survey (no consumers exist) |
| **Q-A5** | Method-twin events — emit `authn.v1.saml.*` / `authn.v1.webauthn.*` / `authn.v1.recovery.*`? | **No (audit-only)** — their *facts* are covered by `session.created` + `login.succeeded` (034b); twins stay audit rows. Options: (a) audit-only ✅ · (b) emit as events too. **Answered: (a) — 2026-11-24 (user).** | F1 pairing lesson is satisfied at the family level; minimal diff |
| **Q-A6** | `authn.v1.login.failed` — the attempt-patch tx (`signin.go` invalid-credentials branch) *could* carry an event. | **(a) audit-only** · (b) also emit. ~~(a)~~ **Answered: (b) — 2026-11-24 (user)** — the failure stream ships as an event too (real-time lockout / credential-stuffing consumers). The (a)-rationale stands as the rejected alternative: attempt counters are transient (purged with `auth_requests`), so E12's payload stays `{reason, attempts?, identifier_fp?}` (Q-B9=A) with entity = auth-request id — joinable only while that row lives; consumers needing durable joins key on `corr_id` (and the fingerprint survives the entity's purge). Applied as E12 + `SubjectLoginFailed` + the F1–F4 seam rework (`034b` §3.1). | research F3/F6, `032c` D31 spirit |
| **Q-A6b** | (follow-up to Q-A6=b) Which `authn.login.failed` sites emit: **(A)** the whole family — F1/F2 attempt patches **and** F3/F4 throttles (both seams pair the event) · **(B)** attempt patches only (F1+F2), throttles audit-only. | **(A)** — SH-D2's pairing then holds uniformly: every `authn.login.failed` audit row shares its `event_id` with an outbox row, and `rate_limited` is the highest-value real-time signal (credential-stuffing detection); cost = one `eventSubject` argument at `RecordLoginFailure`, identical mechanics to `FailSignInAttempt`. (B) would leave a hole the `034b` §3.2 taxonomy flags. **Answered: (A) — 2026-11-24 (user).** | Q-A6=b; `034b` §3.1 F1–F4 |
| **Q-A7** | `next_attempt_at` column — divergence from directory's schema. | **(a) include** ✅ (needed for F4-conformant backoff; harmless default `now()` for facts) · (b) omit (fixed 500 ms retry — too aggressive for a failing RP). **Answered: (a) — 2026-11-24 (user).** | research F4 |
| **Q-A8** | Deliverer flow: **(a)** `OPRoutes` returns the deliverer and `wireAuthn` starts the relay right after it (explicit constructor value, §3.7) · (b) process-global `outbox.SetDeliverer` registry with `wireAuthnRelay` as a separate main-level call. | **(a)** — `cmd/asmita` tests build several OPs per process; a process-global deliverer would make one env's relay deliver through *another* env's provider (wrong signing key/resolver/storage) or fail on double-set; (a) also fixes the ordering (provider exists before the first claim) by construction. Cost: `OPRoutes` gains one return (3 call sites, mechanical). **Answered: (a) — 2026-11-24 (user).** | §3.6/§3.7; `cmd/asmita/*_test.go` multi-env pattern; STRUCTURE rule 5 |
| **Q-A9** | E1–E3 payload reconciliation (GRILL #2 C2a-1): the emission table's keys vs today's audit payloads `{}`/`{}`/`{count}`. | **(a) enrich `entry.Payload` before `RecordAudit` at the three sites** (E1 `client_id`+`amr`+`aal`+`acr` · E2 `reason` · E3 keep `count`, pass `reason` through) so audit **and** event carry the table's keys · (b) events carry the keys, audits stay `{}` (breaks the E6/E7 "reuse the audit payload" pattern + SH-D3 byte-equality) · (c) events carry `{}`/`{count}` (consumers lose `reason`/`amr`; E1 stops matching E11). **(a)** — additive metadata-only keys (SH-D3), richer audit viewer rows for free, no schema change, no test asserts `{}` (grep 2026-11-22), and E1 then matches E11's `login.succeeded` keys. **Answered: (a) — 2026-11-24 (user).** | `session/store.go:708,253-258,504-511,573`; SH-D3; `025` §4b |
| **Q-A10** | I4 assertion vs the pinned claim SQL (build-time divergence): §4 I4 asserted "two concurrent `Pump`s → total published exactly 50", but the §3.4 claim carries **no lease** — its `FOR UPDATE` locks release at claim-commit, *before* `markPublished`, so a second `Pump` re-claims in that window (live run: every row published 2×). Directory's relay has the identical shape; production runs one relay goroutine per process; the contract is at-least-once + `event_id` dedupe. | **(a) weaken I4 to the at-least-once guarantee** — every row published (DB `published_at` = 50) + concurrent pumps through the **real** inbox publisher yield exactly 50 `audit.inbox` rows (consumer dedupe collapses doubles) · (b) lease in the claim SQL (`next_attempt_at = now() + poll`) making exactly-50 `Publish` calls true — amends the §3.4 pinned SQL and, to keep the mirror honest, directory's relay too · (c) replace I4 with a lock-hold SKIP-LOCKED test (drops concurrent-Pump coverage). **(a) — 2026-11-26 (user).** Pinned SQL untouched; the inbox assertion is the stronger end-to-end claim (consumers see each event once). | §3.4 SQL, §4 I4, `directory/internal/outbox/relay.go`, STRUCTURE rule 3 |
| **Q-A11** | E2's `typ=logout+jwt` assertion vs the shipped mint: §4 E2 asserts `typ=logout+jwt`, but the `023c`-shipped mint signs via `op.SignerFromKey`, which hardcodes `WithType("JWT")` — so today's header is `typ=JWT`. | **(a) fix the mint** — sign logout_tokens with our own jose signer `WithType("logout+jwt")` (`provider.logout.mint`; one mint site, jose already firewall-allowed in `internal/provider`), making E2 pass as written · (b) weaken E2 to `typ=JWT` and amend `023`'s "`logout+jwt`-style" wording · (c) assert only that a `typ` exists. **(a) — 2026-11-27 (user).** Back-Channel Logout 1.0 §2.1 **RECOMMENDS** `typ=logout+jwt` (RFC 8725 §3.11 cross-JWT confusion); `023` line 275 already says "`logout+jwt`-style"; no existing test asserts `typ=JWT`. **Changes shipped `023c` behavior — recorded here** (id_tokens unaffected; single mint site). | `provider/logout.go` `mint`, `zitadel/oidc` `op/signer.go` (`WithType("JWT")`), Back-Channel Logout 1.0 §2.1, `023` line 275, `scripts/check-boundaries.sh:113` |

## 9. Grills

- **9.1 Self-grill round 1** (`design-grill` 1–17 + §2b failure probes) — **run 2026-11-21
  against the DRAFT; verdict REWORK → all findings applied in this round; re-read of every
  changed section clean.** Findings (file:line evidence verified against the repo):

  | # | Sev | Finding → fix |
  | --- | --- | --- |
  | A1 | major | §3.1 E9 cited `internal/mfa/service.go` helper at `:364` — wrong. Actual: **four** sites, two helpers: `mfa/postgres.go:95` (`enrolled`) and `:239` (`removed`) via `recordPayload` (`postgres.go:191`), `postgres.go:182` (backup-code verify), `service.go:310` (TOTP verify), both funneling into `recordAuditPayload` (`service.go:348`) → table row + §3.5 row rewritten |
  | A2 | major | §3.1/§3.6 E10 covered only `logout.go` — `notifySessionEnded` (`session.go:23`) has **seven** post-commit sites (`logout.go:173/207`, `rotate.go:437`, `sessionops.go:58/94/140/161`), all with `tx`+`tenant`+ids in scope before `Commit` → §3.6 rewritten: `logoutTargetsTx` + `appendLogoutDeliveries` at all seven, before `Commit` |
  | A3 | major | Relay-time context gap: payload lacked `subject`/`tenant_slug`; `tenancy.Tenant` = `{ID, Region}` only (`libs/tenancy/tenancy.go:25`); `mint` needs subject; `SigningKey(ctx)` derives tenant from ctx → payload = `{session_id, client_id, subject, tenant_slug}`, `DeliverLogout` rebuilds ctx via `issuer.WithTenant` (`issuer.go:149`) |
  | A4 | major | Deliverer flow contradictory (§3.4 ctor param vs §3.7 registry) + wiring order defect: a `wireAuthnRelay` next to `wireDirectoryRelay` (main.go:246) would run **before** `wireAuthn` (main.go:159) and burn deliver-row attempts against a not-yet-built provider → relay folded **inside `wireAuthn` after `OPRoutes`**, `OPRoutes` gains the deliverer return, nil-deliverer claim filter `$4`, and the choice is surfaced as **Q-A8** |
  | A5 | major | Constructor signatures + nil posture unpinned → §3.3 pins `Deps.SystemPool`, `session.New` 5th param, `mfa.NewPostgresStore` 4th param, `opstorage.Deps.Outbox`, OPRoutes-built appender (mirrors `userwriter.go:39`), and **nil appender ⇒ event skipped, audit still written** |
  | A6 | med | §3.6 said Σ backoff ≈ 15 min — the ladder `{30s,2m,10m,1h…}` sums to **≈6 h 12 m** over 10 attempts (first three retries ≈ 12.5 min) → wording fixed |
  | A7 | med | U2 payload table excluded E10 → now E1–E11 incl. `{session_id,client_id,subject,tenant_slug}` with the two SH-D3 exceptions named |
  | A8 | med | E1 said "stub path" — production posture is the **flows** `/login` (`loginStub:false`) → fixed |
  | A9 | med | "`authn.go:79` `Deps`" ambiguous (cmd vs module) → `modules/authn/authn.go:79` spelled out |
  | A10 | med | §6 rollback referenced the removed `wireAuthnRelay` → points at the `wireAuthn` relay block |
  | A11 | med | §11 manifest listed `registry.go` (no registry now), `mount.go` (deps thread lives in `OPRoutes`), `main.go` (relay folded into `wireAuthn`) and missed `authn.go`/`session`/`mfa`/`provider`/cmd-test call sites → manifest rewritten |
  | A12 | low | §3.3 `recordMutation` comment "both mint ONE id" ambiguous → reworded (recordMutation mints one id shared by audit + outbox) |

- **9.2 Independent critic round 2** (`design-critic`, in-session — sub-agents unavailable,
  precedent `033` §12) — **run 2026-11-22 as a cold read of the whole doc after §9.1; verdict
  REWORK → all four findings applied in this round.** Evidence verified in-repo:

  | # | Sev | Finding → fix |
  | --- | --- | --- |
  | C2a-1 | major | E1/E2/E3 declared payloads don't exist in the rows: `newEntry` defaults `Payload: []byte("{}")` (`session/store.go:708`) and neither `Create` (`:253-258`) nor `End` (`:504-511`) enriches, while `auditEnded` writes `{count}` (`:573`) — so §3.3's `appendEvent` (copies `entry.Payload`) would emit `{}`/`{}`/`{count}`, contradicting the table and SH-D3's "event payload = audit payload" → **Q-A9** added (recommend (a): enrich `entry.Payload` before `RecordAudit` at the three sites), E-table footnote added, E3 row corrected to `{count, reason}`; grep proved no test asserts the current `{}` |
  | C2a-2 | med | §3.1 non-emissions parenthetical "`login.failed` on 429 — `signin.go:215` 'nothing is written'" becomes false once `034b` F3 lands (an audit row *is* written there) → reworded: failure facts get their in-tx audit rows from `034b` F1–F7 and **no outbox event** (Q-A6 still governs) — *superseded by the Q-A6=B decision 2026-11-24: `authn.login.failed` (F1–F4) now pairs an event (E12); F5–F7 method twins stay audit-only* |
  | C2a-3 | low-med | §3.7 "`cfg == nil` … no sessions ⇒ no deliver rows can exist" ignores stale rows from a previously-enabled run (no relay + no lag checker ⇒ invisible while disabled) → half-sentence added: they linger undrained, re-enabling resumes them |
  | C2a-4 | low | §10's first row "`go build …` per module (until `make check` covers)" is legacy wording — `make check` (M0.1) exists and covers build+vet → merged into the `make check` row |

  **Verified clean this round (no finding):** `authn.session.ended` has a single writer
  (`store.go:504`, `End` — `opstorage.endSessionTx` reaches it via `Sessions.End`) and
  `authn.session.revoked` a single writer (`:569` bulk `auditEnded`) so E2/E3 site lists are
  complete; E4's `{}` matches `grants.go:96` (`newEntry`, no enrichment); E6/E7 line cites exact
  (`rotate.go:500` / `:252`); E9's `{method:"totp"}` matches `mfa/postgres.go:95-97`.

- **9.3 Independent critic rounds 3–4** (round 3 = implementation-readiness lens; round 4 =
  cross-doc consistency lens) — **run 2026-11-22/23; verdict APPROVED WITH CHANGES → all
  findings applied.**

  | Round | # | Sev | Finding → fix |
  | --- | --- | --- | --- |
  | 3 | R3-1 | low | E1's site cell named the method `CreateSession` — the method is `Store.Create` (`session/store.go:202` decl, audit at `:253`; no `CreateSession` identifier exists) → cell fixed |
  | 3 | R3-2 | low | The E1–E3 footnote said "those three keys" — E1 alone carries four → "those payloads" |
  | 3 | R3-3 | med | The footnote credited E11's payload to "`034b` **F1**" — F1 defines `authn.login.failed`; the success payload is `034b` §3.1's success hook → cite fixed |
  | 4 | F-R4-1 | med | (cross-doc, umbrella-owned — recorded in umbrella §9.3) this doc's "Covers" line gained **C13 (event-row half)** |
  | 4 | — | — | otherwise clean: every body option-letter cite matches its §8 row (Q-A3/A4/A5/A6/A8/A9), no stale `pending` markers, §4 test ids I1–I6/E1–E2 all defined |

- **9.4 Independent critic round 5** (cold full re-read + in-repo verification of every
  load-bearing cite) — **run 2026-11-23; verdict APPROVED WITH CHANGES → all findings applied.**

  | Round | # | Sev | Finding → fix |
  | --- | --- | --- | --- |
  | 5 | R5-4 | med | E2's site cell named the method `EndSession` — `:504` sits inside **`End`** (`store.go:488`; `EndSession` at `:425` is only the self-tx wrapper that delegates to it; `auditEnded` confirmed = `authn.session.revoked`, so E2/E3's writer split holds) — the twin of R3-1, missed then → cell fixed |
  | 5 | R5-5 | low | R3-1's own record cited `Create` at `:207` — the decl is `:202` (audit call at `:253`) → cite corrected |
  | 5 | R5-6 | med | §3.6 deleted the seam but not `logoutFanout.SessionEnded` (`provider/logout.go:94`) and its `run` (`:113`) — their **only** caller is `notifySessionEnded` (`opstorage/session.go:28`), so they'd survive as dead code the `unused` linter cannot flag (exported method) → explicit removal added to §3.6 step 2 + §11 manifest |
  | 5 | R5-7 | med | The relay's outer `{30s,2m,10m,1h…}` ladder (§3.4) and `post()`'s **inner** `{1s,4s,16s}` ladder (`logoutRetries=3`, `logout.go:32/41-43`) both existed, but §3.6's "Σ ≈ 6 h 12 m" and "audits per attempt" never said which survives — an implementer could strip one silently → dual-ladder pin added to §3.4: both kept, ≤4 POSTs per relay attempt on one fresh token, ≤40 POSTs total, inner spread adds ≤3.5 min to the Σ |
  | 5 | — | — | otherwise clean: `OPRoutes` = exactly 3 callers ✓ · `checks`/`systemPool` already in `wireAuthn`'s signature (`cmd/asmita/authn.go:25`, `checks.Register` at `:34`) ✓ · E1 `:253`/E4 `:96`/E9 sites ✓ · migration SQL idempotent (rule 11) ✓ · manifest covers every `SetNotifier`/`notifySessionEnded` call site (grep — none in tests) ✓ |

- **9.5 Independent critic round 6** (fresh pass after the round-5 fixes; lens: E-table ↔
  §3.3/§3.5 emission-mechanics consistency + §3.7 wiring cites re-verified against
  `cmd/asmita`) — **run 2026-11-23/24; verdict APPROVED — clean, no findings.**

  | Round | # | Sev | Finding → fix |
  | --- | --- | --- | --- |
  | 6 | — | — | clean: E1–E3+E4 `appendEvent` after `RecordAudit` (shared `entry.EventID`) vs E5–E8 `recordMutation` replacing `recordAudit` (mints one id) vs E9 `eventSubject` param vs E10 `appendLogoutDeliveries` (own `ids.New()`) — all three renderings (E-table, §3.3, §3.5) agree ✓ · work-row/audit asymmetry explicitly noted so it is not "fixed" later (§3.6) ✓ · `lookupPool` error path (`cmd/asmita/authn.go:64-67`), `spi.Default` (`main.go:231`), `envInt` ladder mirror (`main.go:253`) all exact ✓ · `wireAuthn` call at `main.go:159` ✓ · `SetAuthRequestAuthorized` (`authrequest.go:287`) contains `Sessions.Create` (`:322`) between the UPDATE (`:339-350`) and `Commit` (`:351`) ⇒ §3.8 step 1's one-tx claim holds ✓ |

- **9.6 Independent critic round 7** (transaction-boundary/error-path audit + envelope audit
  for SH-D5) — **run 2026-11-24; verdict APPROVED — clean, no findings.**

  | Round | # | Sev | Finding → fix |
  | --- | --- | --- | --- |
  | 7 | — | — | clean: every emission helper returns `error` and every site propagates — Postgres aborts the tx on the failed statement anyway, so SH-D2's pairing cannot silently split ✓ · nil appender ⇒ event skipped, audit written (pinned) ✓ · relay publish error ⇒ log + stay pending; `markPublished`/ladder mechanics inherited verbatim (SH-D6) ✓ · lag checker nil pool ⇒ no goroutine, deny-closed ✓ · stale deliver rows when disabled linger undrained (C2a-3) ✓ · SH-D5 envelope confirmed at source: `opstorage/storage.go:142-143` and `session/store.go:706-707` both fill `corr_id`/`op_id` from context, so E1's outbox row (copies `entry.CorrID`) and the F1/F3 rows carry it ✓ |

- **9.7 Independent critic round 8** (security/PII adversarial lens + DDL practicality) —
  **run 2026-11-24; verdict APPROVED — clean, no findings.**

  | Round | # | Sev | Finding → fix |
  | --- | --- | --- | --- |
  | 8 | — | — | clean: migration `000015` is on a **new** table (no lock concern), RLS FORCE + grants + partial index all idempotent (rule 11, re-verified) ✓ · every E1–E11 payload is metadata-only (SH-D3 deny-set: no identifier values, no UA/IP, no token material) ✓ · work rows' `subject`/`tenant_slug` stay unpublished (§3.6 carve-out) ✓ · non-concurrent `CREATE INDEX` in `034b` §3.6 noted as a **runner constraint, not a choice** (golang-migrate runs each migration in a tx; `CONCURRENTLY` cannot run in one — repo-wide pattern; dev-scale table at M2.7) — SQL is verbatim there, so no improvisation point |

- **9.8 Independent critic round 9** (cold read of the lines truncated in round 6 —
  §3.1 catalog + the full E-table + §3.2 prose/migration — plus non-emissions ↔
  `034b` §3.2's action inventory) — **run 2026-11-24; verdict APPROVED WITH CHANGES → the
  one finding applied.**

  | Round | # | Sev | Finding → fix |
  | --- | --- | --- | --- |
  | 9 | R9-1 | low-med | **Non-emissions list incomplete.** Eight shipped actions had neither an E-row nor a non-emission entry, so a reader reconciling `034b` §3.2's full action inventory against this doc's E-table ∪ non-emissions found actions with no disposition — `authn.client.auth_failed` (`opstorage/client.go:185`), `authn.session.create_failed` (`authrequest.go:366`), `authn.session.revoke_denied` (`sessionops.go:222`), `authn.session.logout` (`logout.go:166,201`), `authn.consent.denied` (`signin.go:255`), `authn.account.*` (`recovery/service.go:362,437,482`), `authn.mfa.backup_codes_issued` (`mfa/postgres.go:123`), `authn.mfa.remember_device_{issued,used}` (`remember.go:45,82`) → all eight added to the §3.1 non-emissions list (bolded), plus an exhaustiveness pin: E-table ∪ list now covers every action in `034b` §3.2 (grep-verified 2026-11-24) |
  | 9 | — | — | otherwise clean: **E11 = `login.succeeded` (034b §3.1)** confirmed by the full E-table read (E1–E10 subjects all match the §3.1 catalog constants one-for-one) ✓ · policy without a `TO` clause = authn house style (`000001:150` builds every policy that way; `010:40` too) ⇒ not a divergence from `013` ✓ · `system_batch` = `NOLOGIN BYPASSRLS` (`000001:7`, `directory 000001:16`) ⇒ relay reads `authn.outbox` unfiltered ✓ · `CREATE POLICY` without `TO` still governs `tenant_app` under `FORCE ROW LEVEL SECURITY`, and `current_setting('app.tenant_id', true)` ⇒ NULL ⇒ fail-closed ✓ |

- **9.9 Independent critic round 10** (§8 question-readiness + manifest ↔ body completeness) —
  **run 2026-11-24; verdict APPROVED — clean, no findings.**

  | Round | # | Sev | Finding → fix |
  | --- | --- | --- | --- |
  | 10 | — | — | clean: **Q-A1…Q-A9 all carry explicit options + recommendation + basis** (Q-A1 (a)/(b) · Q-A2 (a)/(b) · Q-A3 (a)/(b)/(c) · Q-A4 (a)/(b)/(c) · Q-A5 (a)/(b) · Q-A6 (a)/(b) · Q-A7 (a)/(b) · Q-A8 (a)/(b) · Q-A9 (a)/(b)/(c)) ✓ · no two questions overlap (breadth vs twins vs failed-event are distinct axes) ✓ · §11 manifest accounts for every file the body touches — `cmd/asmita/authn.go` (relay block §3.7), `modules/authn/authn.go` (`Deps.SystemPool`, `OPRoutes` third return), the E1–E11 site files, compile-caught test call sites — and the **Not touched** list pre-empts the three tempting wrong turns (`registry.go`, `mount.go`, `main.go`) ✓ |

- **9.10 Independent critic round 11** (quantitative/figure verification + build-order
  dependency audit + §5 same-change docs) — **run 2026-11-24; verdict APPROVED WITH CHANGES →
  the one finding applied.**

  | Round | # | Sev | Finding → fix |
  | --- | --- | --- | --- |
  | 11 | R11-1 | low | §7's closing sentence read "**Requires nothing new beyond `034b`**" immediately after "`034b` §3.1 depends on `Store.Append` + `recordMutation`" — read literally it inverts the dependency (claims `034a` requires `034b`), contradicting the paragraph's own first sentence and the umbrella's build order → rewritten: "`034a` requires nothing from `034b` — the dependency runs one way only" |
  | 11 | — | — | otherwise clean: ladder figures verified (`{30s,2m,10m,1h…}` ⇒ ≈12.5 min first three, Σ ≈ 6 h 12 m over 10 attempts; inner `{1s,4s,16s}` ⇒ ≤40 POSTs ≈ 6 h 16 m) ✓ · §5 same-change docs all name existing files/sections (README outbox subsection, the four forward-ref status notes, R5-2's no-entry decision) ✓ · §6 rollback complete (migration `down` + relay stop + emission revert + fan-out one-liner) ✓ |

- **9.11 Independent critic rounds 12–13** (round 12 = numbering/link/status/table hygiene;
  round 13 = cross-doc payload + call-shape spot-checks against `034b`'s final text) —
  **run 2026-11-24; verdicts APPROVED — both clean, no findings (gate rounds).**

  | Round | # | Sev | Finding → fix |
  | --- | --- | --- | --- |
  | 12 | — | — | clean: §0–§11 contiguous (§3.1–§3.8 all present), Status `DRAFT`, `make docs-links` green (485 links, exit 0) · §9 sequence 9.1–9.10 ordered · new §9 tables well-formed (Python sweep: 0 issues) |
  | 13 | — | — | clean: E11's row payload `{client_id, amr, aal, acr}` byte-matches `034b` §3.1's funnel payload ✓ · E11's site (`authrequest.go:287`) + subject (`authn.login.succeeded`) match ✓ · `034b` §3.1's 8-arg `recordMutation(...)` call matches §3.3's pinned signature ✓ · header Covers (6 commitments incl. both split halves) matches the umbrella's dispositions ✓ |

## 10. Verify record

| Check | Result | When |
| --- | --- | --- |
| `make check` (build + vet + lint + boundary + unit; exit status) | **exit 0** — 0 lint issues, 0 `FAIL` | 2026-11-28 |
| `make test-integration` (exit status; I1–I6, E1–E2 green) | **exit 0** — 46 pkgs `ok`, 0 `FAIL` (`cmd/asmita` 71.303s incl. E1 + E2); `go vet -tags=integration ./...` clean in `cmd/asmita` | 2026-11-28 |
| `make docs-links` (exit status) | **exit 0** — 485 links (193 class L, 292 class C) | 2026-11-28 |
| Done-when half *"events audited in-tx"* — E1/E2 evidence (shared `event_id`, one tx) | **green.** E1 `TestE1LoginFactsFlowThroughOutbox`: real Flows `/login` (`loginStub:false`) → `session.created` + `token.issued` ≥ 1, every outbox row LEFT JOINs its audit row on the shared `event_id` (owner pool), loop-pump to `inbox == total`, second pump adds 0 (0.54s standalone 2026-11-27; green again in-suite 2026-11-28). E2 `TestE2LogoutDeliverOverRelay`, both subtests: success ⇒ exactly 1 deliver row + 1 RP POST with verified envelope (`typ=logout+jwt`, `aud=[webClientID]`, `sid`); RP-500 burns the pinned `{1s,4s,16s}` inner ladder → `attempts ≥ 1`, future `next_attempt_at`, `published_at` NULL, then post-dated requeue + recovered RP + a **fresh relay instance** ⇒ exactly +1 POST, fresh token ≠ first, published (restart persistence; 21.78s standalone 2026-11-27; green in-suite 2026-11-28) | 2026-11-27 + 2026-11-28 |
| Done-when half *"no token material in logs/audit"* | **green** — `TestAuditPayloadsCarryNoSecrets` + the I10 log-capture asserts pass in the same suite run | 2026-11-28 |

**Post-critic re-verify note (2026-11-28):** the first `make test-integration` after §12's F1
correction went red for a non-code reason — F1's new `validate` requirement made test envs fail at
`OPRoutes` **before** the env's tenant-delete cleanup was registered, leaking a tenant that owns
the shared `authn.SeedSubject`; every later process then took `ensureSignInFixture`'s
"sibling env" branch and seeded no credential (all sign-ins 303 back to `/login`). Reclaimed the
fixture (children-first delete) and moved both cleanups ahead of the failure points (**F4**);
all three gates were re-run to exit 0 on the final tree (this table).

## 11. File manifest (planned)

**New**: `modules/authn/migrations/000015_authn_outbox.{up,down}.sql` ·
`modules/authn/internal/outbox/{subjects,store,relay,checker}.go` (+ `_test.go`,
`store_integration_test.go`, `relay_integration_test.go`) · `modules/authn/outbox.go` ·
`cmd/asmita` events-login/logout integration test additions.
**Modified**: `internal/session/{store,grants}.go` (E1–E4 + `session.New` 5th param) ·
`internal/opstorage/{storage,token,rotate,logout,session,sessionops}.go` (`recordMutation`,
E5–E8, the seven E10 sites, `logoutTargetsTx`/`appendLogoutDeliveries`, **removal** of
`SetNotifier`/`SessionEndNotifier`/`notifySessionEnded`) · `internal/mfa/{postgres,service}.go`
(E9 choke point `recordAuditPayload` + `NewPostgresStore` 4th param) ·
`internal/provider/{provider,logout}.go` (seam swap §3.6: drop `SetNotifier` call, add
`LogoutDeliverer()` accessor + `DeliverLogout`, `deliver` error return, **remove
`SessionEnded`/`run`** — dead once `notifySessionEnded` goes) ·
`modules/authn/authn.go` (`Deps.SystemPool`, `OPRoutes` third return, appender threading) ·
`cmd/asmita/authn.go` (`SystemPool` into `Deps` + the relay block §3.7) ·
`cmd/asmita/{authn_integration_test,confres_integration_test}.go` (OPRoutes call sites) ·
existing unit tests touching `session.New`/`mfa.NewPostgresStore`/`opstorage.Deps` (new arg,
compile-caught) · `modules/authn/README.md` + forward-ref status notes (§5).
**Not touched** (vs. an earlier draft): `internal/outbox/registry.go` (no registry — Q-A8 A) ·
`internal/mount/mount.go` (the deps thread lives in `OPRoutes`, not mount) · `cmd/asmita/main.go`
(the relay folded into `wireAuthn`; main.go's `wireAuthn` call is unchanged).

## 12. Implementation critic (post-build — `implementation-critic`)

**Method.** The `implementation-critic` subagent was unavailable again (provider free-usage limit,
2026-11-27); following the `033` §12 / `032ea` / `032eb` / `032ed` precedent the review ran
**in-session against the diff**, on the two axes — (A) best practices (structure/boundaries, Go
quality, idempotent SQL, tx/audit/outbox, minimal code) and (B) integration/merge (contract and
event compatibility, no duplication of `libs/`/module logic, cross-module impact, same-change
docs, regressions). `file:line` evidence quoted below. **Caveat recorded honestly: the generator
ran its own review — weaker separation than an independent agent**, and the user reviews the verdict.

**Verdict: APPROVED WITH CHANGES** — 4 findings applied (F1–F4), 2 dispositions recorded (D1–D2);
`go build` + `go vet` (module + `cmd/asmita -tags=integration`) re-run green after the corrections,
then the full §10 gates.

### Findings

| # | Sev | Finding (file:line) | Disposition |
| --- | --- | --- | --- |
| F1 | blocker (latent) | `modules/authn/authn.go` `validate()` required only `TenantPool`, yet `OPRoutes` builds `appender := outbox.NewStore(deps.SystemPool)` (`authn.go:155`) unconditionally and threads it into `session.New` / `mfa.NewPostgresStore` / `opstorage.Deps.Outbox` — a nil pool defers a nil dereference from startup to the first emission instead of failing closed. The one test call site, `cmd/asmita/confres_integration_test.go:171`, constructed `authn.Deps` **without** `SystemPool` and passed only because nothing drained. | **Applied:** `validate()` now returns `authn: system pool is required` when `deps.SystemPool == nil` (comment cites `034a` §3.3, deny-closed); the confres test Deps literal gained `SystemPool: sys`. |
| F2 | docs | `docs/STRUCTURE.md` env inventory (§ "Environment variables") listed `AUDIT_RELAY_*` and `DIRECTORY_RELAY_*` rows but not the two keys this task adds: `AUTHN_RELAY_POLL_MS` / `AUTHN_RELAY_BATCH` (read in `cmd/asmita/authn.go:78-79` with the audit fallback ladder) — env-only config must be inventoried in the same change. | **Applied:** new row added after the directory-relay row (`034a` §3.7 reference, defaults = audit values). |
| F3 | docs (design/impl mismatch) | `034a` §3.1 E9's payload cell read "`{method:"totp"}` for enrolled; `{}` otherwise", contradicting **SH-D3** (`034` §3: "Event payload = audit payload") and the shipped audit payloads — all four sites pass one `map[string]any` to audit **and** event: `{method:"totp"}` (enrolled `postgres.go:95`, removed `:239`), `{method:"backup"}` (backup-code verify `:182`), `{method: method}` (TOTP verify `service.go:320`). The build is byte-equal by construction (SH-D3-correct); the cell was stale shorthand. | **Applied:** E9 cell rewritten to "**byte-equal to the audit payload (SH-D3)** … (M2.7 critic correction — an earlier draft's '`{}` otherwise' contradicted SH-D3 and the shipped audit payloads)". No code change. |
| F4 | test harness (exposed by F1) | `cmd/asmita/authn_integration_test.go`: the env's tenant-delete cleanup (`DELETE … directory.tenants`, old line 259) was registered **after** `authn.OPRoutes` (line 245), and `confres_integration_test.go` had the same shape (cleanup line 188 after `OPRoutes` line 171, with `EnsureSeedUser(authn.SeedSubject)` even earlier). F1 made `OPRoutes` fail there, so the cleanups never registered: the leaked tenant kept owning the shared `authn.SeedSubject`, and `ensureSignInFixture`'s "sibling env in the same test" branch (`authn_integration_test.go:348`) then saw a live tenant in **every later process** and skipped the fixture — all sign-ins 303'd back to `/login` (E1 + the whole account surface red regardless of any code change; confirmed by reverting F1 with the DB still poisoned, and by `directory.tenants` holding 197 leaked test tenants). | **Applied:** both `t.Cleanup` blocks moved to immediately after their seed steps (any failure past `EnsureTenant` now reclaims) + the stuck fixture reclaimed by the children-first delete replicating `clearSeedSubject`. All three gates re-run to exit 0 on the final tree (§10). |

### Reviewed clean (no finding)

Claim SQL gating (`($3 OR subject <> deliver) AND ($4 OR subject = deliver)` — deliverOK gates
work rows, factOK gates facts) · claim bumps `attempts` only, never `next_attempt_at`
(`relay.go:198-210`), so publish-failure facts retry on the poll interval while failed
deliveries take the `{30s,2m,10m,1h}` ladder (`reschedule`) with `attempts<10` dead-letter →
lag `Fail` · nil postures (nil publisher ⇒ facts wait / deliveries run; nil deliverer ⇒ work rows
wait; nil appender/`Outbox` ⇒ audit-only) · `recordMutation` audit-first, shared `event_id`,
`""`/nil ⇒ byte-identical to the old `recordAudit` · all **seven** E10 sites append before
`tx.Commit`, `notifySessionEnded`/`SetNotifier` fully removed (grep: only comments/test notes) ·
`RevokeGrant` in-tx `logoutTargetsTx` after the membership DELETE resolves the same (post-delete)
rows the old post-commit lookup saw — same semantics, same commit point (`sessionops.go:120-142`) ·
`authn.logout.skipped` payload byte-identical to shipped `023c` (`{client_id, sid, reason}`) ·
`DeliverLogout`: incomplete payload → error (→ ladder → dead-letter, visible), `client_gone`
self-healing → nil → publish, `no_endpoint`/`insecure_uri` skips in `deliver()` with in-tx audits ·
Q-A11 `typ=logout+jwt` signer in `mint()` (jose firewalled to `internal/provider`) · E9 +
`remember.go` audit-only `""` subjects · migration `000015` up/down idempotent (rule 11) ·
payloads/logs metadata-only — no token material, no identifiers beyond subject id (M2.7
Done-when) · no new Go deps · boundary firewall intact · Phase 6 docs (README §Outbox, forward
refs `016`/`023`/`023c`/`032d`) + HTML siblings.

### Dispositions (no change)

- **D1** — `LagChecker`/`Store` carry no nil-pool guard: the composition root always passes
  `systemPool` (`cmd/asmita/authn.go:77`), matching the `013` directory-lag precedent; a query
  error already returns `StatusFail`.
- **D2** — a fact-row publish error aborts the rest of the claimed batch early; claimed rows keep
  `attempts` inflated by ≤1 and retry next poll (at-least-once, no loss) — same shape as the
  `013` relay.
