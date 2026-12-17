# 036e — Decision audit (M3.5)

- **Status**: `APPROVED` — user decision 2026-12-15 (grills: Round 1 self-grill + Round 2
  independent `design-critic`, both APPROVED WITH CHANGES → all findings applied → re-grills
  clean; §8 Q1–Q8 answered, Q8 = b with C8 amended)
- **Task**: M3.5 (`MILESTONES.md` row 3.5, GH #90) — *Depends*: M3.2 ✓ (`036b` `APPROVED` +
  `[x]`; the PEP itself landed with M3.3/`036c` ✓) → *Done when*: **audit shows allow/deny with
  policy version; replay safe**
- **Umbrella**: [`036-authorization.md`](036-authorization.md) (SD4, **Q-U3(b)**: the
  `025` decision tokens are finalized here) · **ADR**: [`006-authzen-check-seam.md`](../../decisions/006-authzen-check-seam.md)
- **Research**: [`2026-12-14-technical-decision-audit.md`](../../research/2026-12-14-technical-decision-audit.md)
  (this design's evidence: field-set synthesis, Options A/B/C, Q1–Q14)
- **Sub-design of**: `036` (split decided before grilling, per AGENTS — the critic reviews this
  doc, not a monolith)
- **Companion design**: [`036d-attribute-visibility.md`](036d-attribute-visibility.md) (M3.4 —
  drafted in the same pass; recommended build order in §8 Q7)

## 0. Why

### 0.1 Problem statement

The gateway PEP (`036c`) now decides every admin request — allow, 403, or 401 — but the only
trace of those decisions is **ephemeral slog lines**. The append-only `audit_log`
(`modules/audit/migrations/000001`, enforced by the `audit_log_immutable` trigger) carries no
decision rows: `authz.*` rows exist only for catalog *mutations* (`036a`). The audit viewer was
deliberately drawn against this gap — `025` §3 S1's outcome-derivation rule "explicitly
anticipates M3.5's rows", `025` §4 reserves `authz.decision.allow` / `authz.decision.deny` as
"final token from M3.5's design" (`036` Q-U3(b): finalize here), and `025` §3 option B names the
`outcome` column as "the recommended `M3.5` upgrade (Q2)". Without this design there is no
answer to *who was denied what, against which policy version, and can we prove it?* — and the
M3.5 *Done when* ("audit shows allow/deny w/ policy version; replay safe") is untestable.

Two related gaps ride along because `036c` explicitly deferred them here (Q8(a), §7): the PEP
resolves the real principal but never seeds it downstream, so every mutation audit row still
carries the literal actor `"admin"` — evidence that cannot name who acted.

### 0.2 Value

- **Closes the Part 4 proof gate** — "every decision audited": every allow and deny the PEP
  serves becomes a durable, append-only row with `policy_version`.
- **Makes "replay safe" demonstrable** — rows are immutable (R1, trigger-proven) and carry the
  inputs + version to recompute the decision (R2, test-proven): a replay either reproduces the
  recorded outcome at the recorded version or explicitly detects version drift.
- **Feeds `025`/M5.1** — the viewer's Access-allowed/Access-denied rows, `?outcome=` filter and
  drawer payload (`reason`, `policy_version`) get their writer.
- **Retires the `"admin"` actor placeholder** — mutation rows name the verified principal
  (subject), falling back to `"admin"` only where no principal exists (CLI, seeds).

### 0.3 Criticality & priority

**High** for assurance. Blast radius *if absent*: authorization is unauditable — incident review
and compliance (Part 7 evidence) cannot reconstruct denies, and the viewer draws blanks.
Blast radius *if wrong*: mislabeled outcomes or lost deny rows are worse than none — evidence
that lies poisons an investigation, so the writer must be as deny-closed about *truth* as the PDP
is about *access*. **Task M3.5 (GH #90)** — *Depends*: M3.2 ✓ → *Done when*: **audit shows
allow/deny w/ policy version; replay safe**. Priority: pairs with M3.4 (`036d`, GH #89);
recommended as the **first** of the two builds (§8 Q7) because `036d`'s redaction audit consumes
the seam designed here.

## 1. Scope

**In:**

1. **`DecisionAuditor` seam** in `modules/audit/contract` + `(*audit.Store).RecordDecision` — a
   self-contained (own single-INSERT tx) write path for enforcement points that hold no business
   transaction (§3.1–§3.2).
2. **PEP decision rows** — every `gate()` outcome *after a principal resolves* is audited:
   allow + deny (Check deny, Check error, nil checker). **No sampling** (research Option B;
   options in §8 Q1). Row shape + token finalization per `036` Q-U3(b) (§3.3–§3.4).
3. **Principal-on-ctx** — `gateway/contract.WithPrincipal`/`PrincipalFrom`, seeded by the PEP
   (§3.5). This is the `036c` Q8(a) deferral landing here.
4. **Real mutation `Actor`** — the two `recordMutation` sites (directory httpapi + authz
   catalog) read the principal off the ctx; fallback `"admin"` where none (§3.6).
5. **`outcome` column** (recommended, §8 Q4) — migration `000005_audit_outcome`, S1 backfill
   behind a trigger drop/recreate, `Entry.Outcome` optional with store-side derivation, reader
   index (§3.7).
6. **Optional `session_id` on decision rows** (user decision, §8 Q8 = **b**) —
   `contract.Principal` widens with `SessionID` (the path `pep.go:8-9` pre-authorizes: "if
   M3.5's decision audit needs the sid, it widens this struct in its own design"), set by
   authn's resolver from the live session; the decision payload carries it when present —
   payload-only metadata, **never logged** (C8 amended, §3.3/§3.5).

**Out:**

- **Outbox/event emission for decisions** — audit-only rows; the `authz.v1.*` event family stays
  *reserved, not emitted* (SD3, no consumer — 012 §8 Q16). Recorded as a build decision with its
  alternative in §3.9.
- **401 / classification / resolver-fault rows** — no resolved principal to attribute (§8 Q2).
- **Retention/partitioning schema work** — mechanism recorded now, schema deferred (§8 Q5).
- **Replay CLI / export tooling (R3)** — tests prove R1+R2; tooling waits for M6.1 (§8 Q6).
- **The M5.1 audit viewer build** — consumes these rows later (`025a`/`025b`).
- **authn-owned audit rows' actor conventions** — untouched; only the two `recordMutation` sites
  named by `036c` Q8 are in scope.

## 2. Inherited constraints

| # | Constraint | Source |
|---|---|---|
| C1 | **Rule 3 shape, honestly applied**: business write + outbox + audit share one tx *when a business write exists*. A decision **is** the whole fact — no business row to join — so the sanctioned shape here is one self-contained INSERT (single statement = single implicit tx, atomic). `AuditRecorder` (tx-bound) is untouched for mutation paths. | STRUCTURE rule 3; D006 §4 |
| C2 | **Module boundaries**: the gateway never touches the audit schema — only `modules/audit/contract` (a **new edge**, §5). The seam is injected via `PEPConfig`; the PEP core hard-codes no audit implementation (rule 5). | STRUCTURE rules 2/5 |
| C3 | **Append-only**: `audit_log` rejects UPDATE/DELETE via `audit_log_immutable`. Any backfill must drop-then-recreate the trigger **in the same migration** (rule-8 trigger pattern). | rule 8/11; `000001:64-77` |
| C4 | **Idempotent SQL** — every statement `IF NOT EXISTS` / `IF EXISTS` / `WHERE outcome IS NULL` / guarded `DO` block; replay up/down/up must stay green. | rule 8 |
| C5 | **Wire body unchanged** — the PEP's closed problem codes and "no detail on the wire" (`036c` §3.7) stay; deny reasons live in slog **and now in the row** (same vocabulary, one helper). | `036c` Q4(a) |
| C6 | **Static deny vocabulary** — `036b` §3.6 reasons (`no_matching_grant`, `unknown_action`, `pdp_timeout`, `pdp_unavailable`, …) are static labels, never DB-derived; `denyReason(cerr, d)` already produces `pdp_error` / `d.Reason` / `not_permitted`. | `036b` §3.6 |
| C7 | **`025` contract**: S1 outcome rule (payload override → token last segment: failure `{failed,error,rejected}` before deny `{deny,denied,detected,blocked}` → else Success); payload **allowlist** `{action, resource_type, resource_id, outcome, reason, policy_version}` — the decision payload is a subset **plus `session_id`** (Q8 = b), which is deliberately added to the `025` §4 allowlist same-change ("a key starts rendering only when it is added", §5). | `025` §3 S1, §4 |
| C8 | **F4 / rule 10 — amended by §8 Q8 = b (user, 2026-12-15)**: `contract.Principal` widens with an **optional `SessionID`** — the `036c` F4 comment itself pre-authorizes M3.5 widening this struct. The session id *is* the cookie value (a live credential), so it is **payload-only metadata on decision rows and never in logs** — the `decide` error line and every PEP slog line exclude it (§3.4). Precedent that this is not a new exposure class: `authn.session.created` already stores the session id as its audit **entity** (`session/store.go:263`) and the logout outbox event E10 carries `session_id` in its payload (`outbox_test.go:170`). | `036c` §3.5, F4; §8 Q8 = b |
| C9 | **Q8(a) deferral**: principal-on-ctx + the real mutation `Actor` were deferred **to this design** by `036c` (Q8(a), §7, `store.go:894` comment). | `036c` Q8(a) |
| C10 | **No new env/secrets** — the insert bound is a constant (precedent `defaultPEPTimeout`); config stays env-only where it exists at all. | rule 7 |
| C11 | **PII**: payloads metadata-only; `actor` = subject uuid (pseudonymous); no attribute values; `session_id` payload-only when present (C8 — never logged). Canary-proven (§4 I8). | rule 7; `034b` canary pattern |

## 3. Design

### 3.1 The seam — `modules/audit/contract/decision.go` (new file)

```go
package contract

import "context"

// DecisionAuditor records one authorization-decision fact (036e §3.3) with NO
// caller transaction: enforcement points (the gateway PEP; directory read-path
// redaction in 036d) run on requests that hold no business write, so unlike
// AuditRecorder the store owns the whole insert — one statement, one implicit
// tx (STRUCTURE rule 3's atomicity goal, satisfied by the statement itself).
// It is satisfied by *audit.Store. Consumers inject it; the audit schema never
// crosses the boundary (STRUCTURE rule 2).
//
// Contract (deny-closed on the WRITE, never on the REQUEST):
//   - the implementation returns any insert error to the caller;
//   - the caller decides how to degrade — the PEP logs and continues (§3.4);
//   - a nil DecisionAuditor is legal: the caller skips the row (wiring gaps
//     are caught by the integration proof, not by failing requests).
type DecisionAuditor interface {
	RecordDecision(ctx context.Context, e Entry) error
}
```

Why provider-side (in `audit/contract`, like `authz/contract.Checker`) rather than a
consumer-defined gateway interface: the `Entry` DTO already lives here, the audit module owns
the write and its invariants (EventID minting, outcome derivation), and the second consumer
(`036d`) is a different module than the gateway — one seam, both consume. Sealed: one
implementation, no registry (precedent `PrincipalResolver`, rule 10 — second use confirmed by
`036d`, no third use yet).

### 3.2 Store implementation — `modules/audit/store.go`

```go
// RecordDecision writes ONE audit-only decision row in its OWN transaction
// (036e §3.2): a decision has no business write to share a tx with, so the
// single INSERT is the whole atomic fact. EventID mints a uuidv7 when the
// caller leaves it empty (decision rows have no outbox twin — §1). The ctx is
// the caller's budget (the PEP bounds it at 100ms, §3.4): a hung audit store
// must surface as an error to the caller, never as a wedged request.
func (s *Store) RecordDecision(ctx context.Context, e contract.Entry) error {
	if e.EventID == "" {
		id, err := ids.New()
		if err != nil {
			return fmt.Errorf("audit: mint decision event id: %w", err)
		}
		e.EventID = id
	}
	return s.insertAuditRow(ctx, s.pool, e) // own connection: no caller tx exists
}
```

- **`insertAuditRow(ctx, q, e)`** — one shared INSERT definition with an **explicit querier**,
  because the three entry paths execute in different contexts (STRUCTURE rule 3 / D006 §4: the
  write path never opens its own connection when the caller has a tx):

  ```go
  // querier is everything insertAuditRow needs: a pgx.Tx for Record/RecordAudit
  // (the caller's business tx) or *pgxpool.Pool for RecordDecision (no caller tx
  // exists — the single INSERT is the whole atomic fact).
  type querier interface {
  	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
  }

  // insertAuditRow is THE audit_log INSERT — three entry paths, no drift.
  // Q4(a): derive the outcome here, once, so EVERY path populates the NOT NULL
  // column (Q4(b): this block, Entry.Outcome and the column do not exist; the
  // INSERT reverts to exactly today's column list, store.go:64-66).
  func (s *Store) insertAuditRow(ctx context.Context, q querier, e contract.Entry) error {
  	if e.Outcome == "" {
  		e.Outcome = deriveOutcome(e.Action, e.Payload)
  	}
  	_, err := q.Exec(ctx, `
  		INSERT INTO audit.audit_log
  			(id, tenant_id, region, actor, action, subject, corr_id, op_id, occurred_at, payload, outcome)
  		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)`,
  		e.EventID, e.TenantID, e.Region, e.Actor, e.Action, e.Entity, e.CorrID, e.OpID,
  		time.Now().UTC(), e.Payload, e.Outcome)
  	return err
  }
  ```

  Call sites (all three, replacing each inline INSERT):
  - `Record` (`store.go:32`): replace its inline audit INSERT (`:44-47`) with
    `insertAuditRow(ctx, tx, e)` — the outbox INSERT (`:37-43`) is untouched (no `outcome`
    column there).
  - `RecordAudit` (`store.go:58`): `return s.insertAuditRow(ctx, tx, e)` (replaces `:63-68`).
  - `RecordDecision` (above): `return s.insertAuditRow(ctx, s.pool, e)`.

  New imports: `github.com/VinodAtwal/Asmita/libs/ids` (`ids.New() (string, error)`, uuidv7) and
  `github.com/jackc/pgx/v5/pgconn` (the `Exec` return type). Derivation runs **inside the
  shared helper**, so `Record` and `RecordAudit` derive exactly like `RecordDecision` — after
  `000005` lands, no writer anywhere can insert without `outcome` (this is what makes the
  NOT NULL column safe system-wide, not just for decision rows).

### 3.3 Row shape + token finalization (`036` Q-U3(b))

**Tokens finalized**: `authz.decision.allow` / `authz.decision.deny` — exactly the names
`025` §4 already reserves ("Access allowed" / "Access denied"), confirmed here because they
fall cleanly out of S1 without a `payload.outcome` override:

- last segment `allow` ∉ {failure} ∪ {deny} tokens → **Success**;
- last segment `deny` ∈ {`deny`} → **Denied**.

**Entry → column mapping** (one row per enforcement event):

| `Entry` field | Decision-row value |
| --- | --- |
| `EventID` | uuidv7 minted by `RecordDecision` (audit row id; no outbox twin) |
| `Subject` | `""` — audit-only rows carry no event subject (`036` SD4 precedent; `Entity` fills `audit_log.subject`) |
| `Source` | `"gateway.pep"` — set on the Entry but **not persisted**: `audit_log` has no `source` column (`000001_audit_schema.up.sql:5-16`; the INSERT never carries it). `Source` is an outbox-only field (`store.go:39-41`) and decision rows have no outbox twin; every audit-only row today drops it the same way. No new column here (that would be a schema change needing its own user call) |
| `Entity` | the permission, e.g. `user.write` → `audit_log.subject` |
| `Action` | `authz.decision.allow` \| `authz.decision.deny` |
| `Actor` | `principal.Subject` (§3.5) — never `"admin"` on a gated path |
| `CorrID` / `OpID` | `gwycontract.RequestID(ctx)` / `gwycontract.OpID(ctx)` (native in the PEP) |
| `TenantID` / `Region` | `p.cfg.Tenant` (verified env, never request input) |
| `Payload` | see below — strict subset of the `025` §3 allowlist |

**Payload** (allow):

```json
{"resource_type": "user", "resource_id": "user.read", "reason": "granted", "policy_version": 7, "session_id": "<live session id>"}
```

**Payload** (deny — Check deny/error):

```json
{"resource_type": "user", "resource_id": "user.write", "reason": "no_matching_grant", "policy_version": 7, "session_id": "<live session id>"}
```

Rules:

- `resource_type` = the permission's resource class (`resourceType()` — `user`, `role`, …);
  `resource_id` = the permission name. S1 renders the Resource cell as `user · user.write`.
  **Viewer consequence (M5.1)**: `025` §3 S1 turns a resolving resource id into an `a-link`
  to that console page (`user → C3`) — so a decision row would link `C3` with id `user.write`
  (a permission name, not a uuid) → dead link. The `025` amendment (§5) records that
  **decision-row resources render as plain code, never a page link** (their `resource_id` is a
  permission, not an entity id); alternatively the row could use `resource_type=permission`
  (`025` §4.1 already carries a `permission` token) — noted for the M5.1 reader build, no
  change to what is stored.
- `reason` = `denyReason(cerr, d)` on deny (identical to the slog line — **one vocabulary**);
  `"granted"` on allow (or `d.Reason` when the PDP sets one); `"pep_unavailable"` for the
  nil-checker path.
- `policy_version` = `d.PolicyVersion` **iff > 0** — omitted on error-path rows where no
  Decision exists (nil checker) or the version never resolved. Omitted key, not `0` (the
  drawer renders only present keys).
- `session_id` = `principal.SessionID` **iff non-empty** (§8 Q8 = b) — set by authn's resolver
  from the live session (`pep.go:67`); omitted when no session carrier supplied one (future
  bearer/mTLS principals, M5.2/M6). Payload-only metadata: it is **never written to a log
  line** (C8); the `025` §4 allowlist gains the key same-change (C7, §5).
- **No `payload.action`** — the column carries the action; `resource_id` already names the
  permission (`036a` catalog rows follow the same convention).

### 3.4 PEP gate changes — `modules/gateway/pep.go`

**Config** (new field):

```go
type PEPConfig struct {
	Resolver contract.PrincipalResolver // unchanged
	Checker  authzcontract.Checker      // unchanged
	Auditor  auditcontract.DecisionAuditor // nil ⇒ decision rows skipped (§3.1); construction-time Warn
	Tenant   tenancy.Tenant             // unchanged
	Timeout  time.Duration              // unchanged (Check budget)
	Log      *slog.Logger               // unchanged
}
```

New import: `auditcontract "github.com/VinodAtwal/Asmita/modules/audit/contract"` — the new
gateway → `audit/contract` edge (§5, STRUCTURE §5 row).

**Constant**: `decisionAuditTimeout = 100 * time.Millisecond` — the outer bound for one insert
(constant, precedent `defaultPEPTimeout`; §8 Q3).

**Construction** (`newPEP`): when `cfg != nil && cfg.Auditor == nil`, log **once**
`Warn("pep: no decision auditor; decision rows will be skipped")`. Nil auditor = skip rows, never
fail requests (§3.1); the wiring proof is I1, not a startup failure — existing tests build
`PEPConfig` doubles without an auditor and must stay green unchanged.

**The `decide` helper**:

```go
// decide records one decision row (036e §3.4). It never fails the request:
// the insert runs on a bounded ctx and a write error is logged and dropped
// (§8 Q3(a)) — audit evidence must not become an availability lever.
func (p *pep) decide(ctx context.Context, rt contract.Route, principal contract.Principal,
	action, reason string, policyVersion int64) {
	if p.cfg == nil || p.cfg.Auditor == nil {
		return
	}
	payload := map[string]any{
		"resource_type": resourceType(rt.Permission),
		"resource_id":   rt.Permission,
		"reason":        reason,
	}
	if policyVersion > 0 {
		payload["policy_version"] = policyVersion
	}
	if principal.SessionID != "" { // §8 Q8 = b — payload-only, never logged (C8)
		payload["session_id"] = principal.SessionID
	}
	body, err := json.Marshal(payload)
	if err != nil { // map[string]any of strings/ints — unreachable in practice
		p.log.Error("pep: decision payload marshal failed", "err", err)
		return
	}
	actx, cancel := context.WithTimeout(ctx, decisionAuditTimeout)
	defer cancel()
	if err := p.cfg.Auditor.RecordDecision(actx, auditcontract.Entry{
		Source:   "gateway.pep",
		Entity:   rt.Permission,
		Action:   action,
		Actor:    principal.Subject,
		CorrID:   contract.RequestID(ctx),
		OpID:     contract.OpID(ctx),
		TenantID: p.cfg.Tenant.ID,
		Region:   p.cfg.Tenant.Region,
		Payload:  body,
	}); err != nil {
		p.log.Error("pep: decision audit failed",
			"request_id", contract.RequestID(ctx), "permission", rt.Permission,
			"action", action, "err", err)
	}
}
```

**Gate flow** (`gate`, diff against `036c` §3.6 — steps 1–2 and the deny bodies are unchanged):

```go
// 2. principal resolution (unchanged: 401 paths emit NO rows — §8 Q2(a)) …
ctx = contract.WithPrincipal(ctx, *principal) // NEW §3.5 — real actor downstream
r = r.WithContext(ctx)

// 3. nil checker:
p.decide(ctx, rt, *principal, "authz.decision.deny", "pep_unavailable", 0) // NEW
p.deny(w, http.StatusForbidden, "access_denied")                          // unchanged

// Check → deny/error:
reason := denyReason(cerr, d)                                             // existing helper
p.decide(ctx, rt, *principal, "authz.decision.deny", reason, d.PolicyVersion) // NEW
p.log.Warn("pep: deny", attrs...)                                         // unchanged (belt)
p.deny(w, http.StatusForbidden, "access_denied")                          // unchanged

// allow:
allowReason := "granted"
if d.Reason != "" { allowReason = d.Reason }
p.decide(ctx, rt, *principal, "authz.decision.allow", allowReason, d.PolicyVersion) // NEW
rt.Handler.ServeHTTP(w, r)                                               // unchanged
```

**Deny-set scope** (recommended §8 Q2(a)): rows are written for **every `gate()` outcome after a
principal resolves** — allow, Check deny (incl. `pdp_timeout`/`pdp_unavailable` reasons from
`036b`), Check error (`pdp_error`), nil checker (`pep_unavailable`). **No rows** for: plain 401s
(no principal to attribute), resolver faults (the existing Warn line carries them), and
classification denies (`unclassified_route`/`ambiguous_route`/cfg-nil — construction bugs, CI
coverage test, and they run before principal resolution). Cache hits still produce a row: one
row per **enforcement event**, not per policy evaluation (research Q3).

### 3.5 Principal-on-ctx — `modules/gateway/contract/pep.go` (additions)

```go
// Principal widening (§8 Q8 = b, the path F4 pre-authorizes): SessionID is
// optional and payload-only on decision rows — NEVER logged (C8). authn's
// resolver sets it from the live session (pep.go:67).
type Principal struct {
	Subject   string // directory user id — the catalog's principal id
	SessionID string // optional live session id; "" for non-session carriers
}

type principalCtxKey struct{}

// WithPrincipal seeds the verified principal for downstream consumers: the
// PEP's own decision row (§3.3) and the handlers' mutation Actor (§3.6 — the
// 036c Q8(a) deferral landing here). Subject and the optional SessionID both
// travel; the session id is a live credential and reaches only the decision
// payload, never a log line (036c F4, annotated §8 Q8 = b).
func WithPrincipal(ctx context.Context, p Principal) context.Context {
	return context.WithValue(ctx, principalCtxKey{}, p)
}

// PrincipalFrom returns the seeded principal; ok=false outside a gated route
// (CLI, seeds, exempt routes) — callers keep their existing fallback.
func PrincipalFrom(ctx context.Context) (Principal, bool) {
	p, ok := ctx.Value(principalCtxKey{}).(Principal)
	return p, ok
}
```

Gateway-owned key type (unexported struct key — collision-free, precedent `RequestID`/`OpID` in
`contract/request.go`).

**Producer side**: `modules/authn/pep.go:67` returns
`&gwycontract.Principal{Subject: sess.Subject, SessionID: sess.ID}` — the only production
resolver today; every other (future) resolver leaves `SessionID` empty and the key is simply
omitted from the payload (§3.3).

### 3.6 Real mutation `Actor` — the two `recordMutation` sites

Both sites already import `gwycontract`. The change is identical:

```go
actor := "admin" // CLI, seeds, and non-gated flows keep today's behavior
if p, ok := gwycontract.PrincipalFrom(ctx); ok && p.Subject != "" {
	actor = p.Subject
}
```

| Site | File | Note |
| --- | --- | --- |
| authz catalog mutations | `modules/authz/internal/catalog/store.go` `recordMutation` (`:899`; Actor literal `:912`) | Also update the `:893-898` comment block that `036c` marked "actor fixed \"admin\" until … (M3.5/`036e` — Q8)". |
| directory admin mutations | `modules/directory/internal/httpapi/support.go` `recordMutation` (`:76`; Actor literal `:105`) | The PEP seeds the principal before the handler runs, so `ctx` carries it on every gated mutation. |

Scope guard: only these two sites (the `036c` Q8 deferral). authn-owned audit rows keep their
existing actor conventions. Tests pinning `actor == "admin"` on **gated** paths are updated to
the principal; CLI/seed-path assertions stay `"admin"`.

### 3.7 `outcome` column — `modules/audit/migrations/000005_audit_outcome.{up,down}.sql`

Recommended (§8 Q4(a)) — `025` §3 option B named M3.5 as the upgrade moment, and the backfill
is cheapest while the table is small. Under Q4(b) this whole subsection is dropped.

**Writer contract**: `Entry` gains `Outcome string` — **optional**; empty ⇒ the store derives it
with the S1 rule (§3.2), so **no existing writer changes** (directory/authn/authz pass nothing).
Decision rows don't set it either — `allow`/`deny` tokens derive correctly (§3.3).

**Shared derivation** (one implementation, write side; the reader then just selects the column):

```go
// deriveOutcome implements 025 §3 S1 at write time: payload override first,
// then the action token's last segment — failure before deny, else success.
func deriveOutcome(action string, payload []byte) string {
	var p struct {
		Outcome string `json:"outcome"`
	}
	_ = json.Unmarshal(payload, &p)
	switch p.Outcome {
	case "success", "failure", "denied":
		return p.Outcome
	}
	last := action
	if i := strings.LastIndex(action, "."); i >= 0 {
		last = action[i+1:]
	}
	for _, t := range []string{"failed", "error", "rejected"} {
		if strings.Contains(last, t) {
			return "failure"
		}
	}
	for _, t := range []string{"deny", "denied", "detected", "blocked"} {
		if strings.Contains(last, t) {
			return "denied"
		}
	}
	return "success"
}
```

**`000005_audit_outcome.up.sql`** (verbatim; idempotent per rule 8; the append-only trigger
blocks the backfill UPDATE, so drop-then-recreate it in the same file — rule-8 trigger
pattern; the file is written so a partially applied run is **self-healing on replay**: every
statement is `IF [NOT] EXISTS`/`WHERE outcome IS NULL`/guarded, and the trigger is recreated as
the last statement):

```sql
-- 036e §3.7 (025 §3 option B / Q2's named M3.5 upgrade): the authoritative
-- outcome column. Idempotent by rule 8; the append-only trigger (000001)
-- blocks the backfill UPDATE, so drop-then-recreate it in the SAME file.

DROP TRIGGER IF EXISTS audit_log_immutable ON audit_log;

ALTER TABLE audit_log ADD COLUMN IF NOT EXISTS outcome text;

-- Backfill by 025 §3 S1 exactly as the reader derives it: payload override
-- first, then the action token's last segment (failure before deny).
UPDATE audit_log
SET outcome = COALESCE(
    CASE WHEN payload ->> 'outcome' IN ('success', 'failure', 'denied')
         THEN payload ->> 'outcome' END,
    CASE
        WHEN split_part(action, '.', -1) ~ '(failed|error|rejected)' THEN 'failure'
        WHEN split_part(action, '.', -1) ~ '(deny|denied|detected|blocked)' THEN 'denied'
        ELSE 'success'
    END)
WHERE outcome IS NULL;

ALTER TABLE audit_log ALTER COLUMN outcome SET NOT NULL;

DO $$ BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM pg_constraint
        WHERE conname = 'audit_log_outcome_check'
          AND conrelid = 'audit_log'::regclass
    ) THEN
        ALTER TABLE audit_log ADD CONSTRAINT audit_log_outcome_check
            CHECK (outcome IN ('success', 'failure', 'denied'));
    END IF;
END $$;

CREATE INDEX IF NOT EXISTS ix_audit_log_tenant_outcome
    ON audit_log (tenant_id, outcome, occurred_at DESC);

-- Recreate the append-only guarantee (drop-then-create, rule 8).
DROP TRIGGER IF EXISTS audit_log_immutable ON audit_log;
CREATE TRIGGER audit_log_immutable
    BEFORE UPDATE OR DELETE ON audit_log
    FOR EACH ROW EXECUTE FUNCTION audit_deny_mutation();
```

**`000005_audit_outcome.down.sql`**:

```sql
DROP INDEX IF EXISTS ix_audit_log_tenant_outcome;
ALTER TABLE audit_log DROP CONSTRAINT IF EXISTS audit_log_outcome_check;
ALTER TABLE audit_log DROP COLUMN IF EXISTS outcome;
```

(The trigger is untouched by `down` — it exists throughout; `up` drops and recreates it.)

**Reader note** (§5): with the column present, the `025a` reader selects `outcome` directly;
S1 stays the documented write-time derivation rule for any writer predating the column.

**Deploy-order note (recorded assumption)**: the runner is golang-migrate's **pgx/v5** driver
(`cmd/asmita/internal/migrate/migrate.go:20`) and is a **deploy-time CLI — never invoked from
app bootstrap** (`migrate.go:7-8`), so ordering is a property of the rollout, not of the
binary. **Required deploy order: stop old → `asmita migrate up` → start new** (the normal
single-binary stop-the-world rollout). Under that order the window where an old live binary
inserts without `outcome` against the NOT NULL column does not exist; a migrate-while-old-
binary-serves rollout **would** break old-binary audit writes until restart — recorded here so
M6.5 release automation keeps the order (this is the assumption, not a guarantee the code
enforces). If the runner were interrupted mid-file, re-running `up` repairs every step (all
statements idempotent; the append-only trigger is restored by the final drop-then-create
pair) — the append-only guarantee is only ever absent *during* the migration, never at rest.

### 3.8 Wiring — `cmd/asmita/main.go`

```go
pepCfg = &gateway.PEPConfig{
	Resolver: principalResolver,
	Auditor:  auditStore,          // NEW — in scope at main.go:141, same block as :194
	Tenant:   tenancy.Tenant{...},
	Timeout:  envDuration("AUTHZ_PEP_TIMEOUT", 200*time.Millisecond),
	Log:      log,
}
```

No new env. `wireAudit`'s store (pool = the operator DSN pool) is the same `*audit.Store` every
other consumer uses — `RecordDecision` rides the same pool/role as `RecordAudit` today.

### 3.9 Extensibility record (rule 10)

- **Seam**: narrow interface (`RecordDecision`), single sealed implementation, injected at the
  composition root — no registry (one provider; `036d` is the second consumer, which is the
  rule-10 confirmation). A third use would justify widening `Entry` or adding a provider.
- **Events**: `authz.v1.*` stays reserved-not-emitted (SD3). If a consumer ever appears, the
  outbox twin joins by extending `RecordDecision` to `Record`-shape — not built speculatively.
- **Not built, recorded**: an async/buffered audit writer (§8 Q3(c)) and per-route sampling
  (explicitly rejected — Part 4 needs *every* decision).

### 3.10 Failure modes, concurrency, PII

| Concern | Behavior |
| --- | --- |
| Audit insert fails/times out (100ms bound) | `slog.Error` + continue; the request's allow/deny is unaffected (§8 Q3(a)). The error line carries request_id + permission for correlation. |
| Auditor nil (mis-wiring) | Rows skipped + one construction `Warn`; caught by I1 (production wiring proves a row lands). |
| Auditor panics | Not recovered here — the seam is our own code, not a plugin; a panic is a bug the tests catch. |
| Concurrent instances | uuidv7 PK, single INSERT, no contention; no relay involvement (no outbox row). |
| PII | Payload ⊆ allowlist (+ `session_id`, C7); `actor` = subject uuid; `session_id` payload-only, never in a log line (C8); no attribute values. Canary I8. |
| Existing tests | All `PEPConfig` doubles lack `Auditor` ⇒ nil ⇒ skip ⇒ behavior and audit counts unchanged. |

## 4. Test plan

**Unit — `modules/gateway/pep_test.go` (fake `DecisionAuditor` capturing entries):**

| # | Assertion |
| --- | --- |
| U1 | Allow → exactly **one** `RecordDecision` call: `Action=authz.decision.allow`, `Actor=subject`, `Entity=permission`, `Source=gateway.pep`, `TenantID/Region` from cfg, `CorrID/OpID` from ctx, payload `{resource_type, resource_id, reason=granted, policy_version>0, session_id}` |
| U15 | `session_id` optionality (Q8 = b): principal with `SessionID` set → payload carries it verbatim; `SessionID == ""` → key **absent** (not `""`); the `decide` failure `Error` log line contains **no** session id (never logged, C8) |
| U2 | Check deny → one `authz.decision.deny` row, `reason` = `d.Reason` (e.g. `no_matching_grant`), `policy_version` carried |
| U3 | Check error → deny row `reason=pdp_error`; `policy_version` **omitted** when the Decision's version is 0 |
| U4 | Nil `Checker` → deny row `reason=pep_unavailable`, no `policy_version`; 403 still served |
| U5 | 401 paths (nil Resolver / nil principal / resolver error) → **zero** auditor calls |
| U6 | Classification denies (`unclassified_route`, `ambiguous_route`, cfg-nil `pep_unavailable`) → **zero** auditor calls |
| U7 | Auditor returns error → response byte-identical to before (200/403) + one `Error` log |
| U8 | Nil `Auditor` → construction `Warn` once; gate behavior identical; zero calls |
| U9 | `WithPrincipal`/`PrincipalFrom` round-trip; unseeded ctx → `ok=false` |
| U10 | `decide` bounds the insert: fake auditor observes `ctx.Deadline()` ≤ 100ms |
| U11 | `deriveOutcome` table: payload override verbatim; `authn.login.failed`→failure; `authz.decision.deny`→denied; `authz.decision.allow`→success; unknown token→success; failure-before-deny precedence (`x.error_denied`→failure) |
| U12 | `recordMutation` actor (authz **and** directory): principal on ctx → `actor=subject`; absent → `actor="admin"` |

**Unit — `modules/audit` (if Q4(a)):**

| # | Assertion |
| --- | --- |
| U13 | `RecordDecision` mints a uuidv7 `EventID` when empty; a caller-set `EventID` is preserved; `Record`/`RecordAudit` reject empty as today |
| U14 | `Entry.Outcome` set → honored; empty → derived (both paths land the same value for the same action/payload) |

**Integration — `cmd/asmita` (real PEP + real audit store) / `modules/audit`:**

| # | Assertion |
| --- | --- |
| I1 | **Wiring + allow**: a granted admin request → exactly one `authz.decision.allow` row with `policy_version ≥ 1`, payload keys `{resource_type, resource_id, reason, policy_version, session_id}` (`session_id` = the harness session's id — Q8 = b); S1 derives **Success** (via `outcome` column under Q4(a), via the S1 rule in-test under Q4(b)) |
| I2 | **Deny**: an ungranted admin request → 403 + one `authz.decision.deny` row, `reason=no_matching_grant`, `policy_version ≥ 1`, S1 → **Denied** |
| I3 | **PDP deny posture** (timeout/denied check, the `036b` mechanism) → deny row carries the PDP's static reason (`pdp_timeout`) and the version when present |
| I4 | **Unauthenticated** request to a gated route → **zero** decision rows (Q2(a)) |
| I5 | **Replay R1**: `UPDATE` **and** `DELETE` on a decision row are both rejected by `audit_log_immutable` |
| I6 | **Replay R2**: read a recorded row → re-run `Check` with its principal/permission/resource → same `policy_version` and same allow/deny; then bump `policy_state` (role/permission change) → recompute yields a **newer** version ⇒ the replay detects version drift instead of comparing at the wrong version |
| I7 | **Actor**: an admin-API mutation through the PEP → audit row `actor` = the session subject (not `"admin"`); the `asmita authz-grant` CLI path → `actor="admin"` |
| I8 | **PII canary** (extends the `034b` K-pattern): planted email/phone/name canaries appear in **no** decision payload, actor, or reason |
| I9 | **Migration replay** (Q4(a)): `000005` up → down → up green; a fixture row inserted *without* `outcome` (post-down) backfills to exactly the S1-derived value for its action token; **and** the existing `audit_migration_integration_test.go` suite is updated in the same change (guard below) |

**Existing-suite guard** (verified against the repo — every existing `audit_log` count
assertion stays green because **no test env builds an Auditor except the new I1/I2**):

- `testPEP` (`cmd/asmita/pep_test_support_test.go:40-47`) builds `PEPConfig` **without** an
  `Auditor` → nil ⇒ skip. It serves the admin harness (`admin_integration_test.go:116`) and the
  tenantconfig harness (`tenantconfig_integration_test.go:101`), whose exact-count assertions
  (`admin_integration_test.go:188,281,308,323` count by subject-UUID; decision rows carry a
  permission as `Entity`, never a UUID) therefore see zero new rows.
- The oidc env's `pepCfg` (`authn_integration_test.go:379`) sets no `Auditor` field; `pepCfgCopy`
  (`pep_integration_test.go:78`) is a **struct copy**, so I1/I2 set
  `cfg.Auditor = audit.NewStore(pool)` (`modules/audit/store.go:25`) on their own copy only —
  every other test keeps nil.
- The tenant-wide count assertions (`register_integration_test.go:308,326`,
  `events_integration_test.go:97-106`) have **no PEP/Auditor in the path at all**
  (`register_integration_test.go:311` calls `writer.CreateSelf` directly — no HTTP) → unchanged.
- `catalog_integration_test.go:498` asserts `actor == "admin"` and still passes: the request
  runs through a **local chi router with no PEP** (`catalog_integration_test.go:245-247`), so
  no principal lands on ctx ⇒ the `§3.6` fallback keeps `"admin"`.
- **`cmd/asmita/internal/migrate/audit_migration_integration_test.go:193-200` breaks without
  an update**: one `migrate.Down` from HEAD then asserts `version() == 3` and
  `assertBoth("down", false)` (the `000004` grant pair revoked). With `000005` as HEAD the
  first Down lands on **4**, and `000005.down` revokes no grants. Required change (same
  build): walk `Down` until `version() == 3` before those two assertions (or re-assert
  `version()==4` + `outcome` dropped after the first Down), then continue — I9 covers the new
  migration's own replay; this bullet covers the *existing* suite's fix.

## 5. Same-change docs

| Doc | Change |
| --- | --- |
| `docs/STRUCTURE.md` §5 | New edge row: `modules/gateway → modules/audit/contract` (DecisionAuditor); note audit gains `libs/ids` if not inventoried |
| `modules/audit/README.md` | `DecisionAuditor` seam + `RecordDecision` self-contained write; `outcome` column + S1 write-time derivation (Q4(a)) |
| `modules/gateway/README.md` | PEP `Auditor` field, deny-set scope (§3.4), principal ctx + `Principal.SessionID` widening (Q8 = b), `decisionAuditTimeout` |
| `modules/authn/README.md` | `NewPrincipalResolver` sets `Principal.SessionID` from the live session (`pep.go:67`) — payload-only downstream, never logged (C8) |
| `modules/authz/README.md`, `modules/directory/README.md` | Real actor behavior: gated path = principal subject, CLI/seed = `"admin"` |
| `docs/designs/UX-design/025-audit-and-states.md` §4 (+§3) | **Q-U3(b) finalization**: `authz.decision.allow`/`deny` move from "upcoming" to finalized; record their payload keys (`resource_type`, `resource_id`, `reason`, `policy_version`, **`session_id`** — Q8 = b); **allowlist**: deliberately add `session_id` to the §4 payload allowlist (C7); Q4(a): §3 note that `outcome` is now a column the reader selects directly (S1 remains the write-time rule); **S1 render amendment**: decision rows' `resource_id` is a *permission* name, so their Resource cell renders as plain code — never the `a-link` S1 grants entity ids (otherwise `C3` would link with id `user.write` → dead link at M5.1) |
| `docs/designs/M3-authorization/036-authorization.md` §6/§8 | 036e row → built; Q-U3(b) note "finalized in 036e" |
| `docs/designs/M3-authorization/036c-gateway-pep.md` §5.7/Q8 **and §7** | Cross-ref annotations (closed doc — annotation only, precedent `021a`/`032c` build notes): §5.7/Q8 — principal-on-ctx + real actor landed in `036e`; §7 — of the two deferred items, **decision audit rows are now built** (`036e`), while **`Decision.Reason` on the wire remains deferred with no owner** (C5 deliberately leaves it out — recorded, not dropped) |
| `modules/gateway/contract/pep.go` | F4 comment annotation: `036e` §8 Q8 = **b** widened `Principal` with an **optional `SessionID`** — exactly the "widens this struct in its own design" path the F4 comment pre-authorizes; payload-only on decision rows, never logged (C8 amended) |
| `security/threat-model.md` | Decision-audit threat row → mitigated (evidence exists; T5 wording per `036c` F5 precedent) |
| `036e-decision-audit.html` | HTML companion (ad-hoc `html-artifact`, same base name) |

## 6. Rollback

- Revert the build commit(s): gate calls, principal ctx, actor switch, wiring, seam — all
  behavior-preserving in reverse (rows simply stop being written; the PEP's slog belt was
  always there).
- `000005_audit_outcome.down.sql` drops index + constraint + column; the append-only trigger is
  never absent at rest.
- **Written rows stay** — append-only history; decision rows are valid evidence of the period
  they cover (no data migration either direction).

## 7. Dependencies & sequencing

- **Depends**: M3.2 ✓ (`036b` approved + built) — and practically M3.3 ✓ (`036c` gate, which
  this design extends). No dependency on `036d`.
- **Recommended first of the pair** (§8 Q7): `036e` → `036d`, because `036d`'s redaction audit
  (its §8 Q2) consumes `DecisionAuditor` + `WithPrincipal` — building the seam first avoids a
  second, temporary write mechanism in directory.
- **Unblocks**: the Part 4 proof gate phrase "every decision audited"; M5.1's viewer evidence
  rows; `036d`'s audit option.

## 8. Open questions

> Each carries its options and a recommendation; the user answers one at a time and the answers
> are recorded here (AGENTS: only the user approves).

**Q1 — Where is the decision write placed?**
- **(a) RECOMMENDED — at the PEP, one row per enforcement event, no sampling.** Single choke
  point where the decision is final (post-`Check`, post-classification); `Check` stays pure and
  cacheable — a write inside `Check` would fire on internal/cache evaluations that never gated a
  request, and cache hits would need dedupe the caller can't do; *every* decision is required by
  the Part 4 gate, so sampling is out (research Option B).
- (b) Inside `Check` — closer to the truth of the evaluation, but audits checks that never
  touched a request, muddies cache-hit semantics, and couples the PDP to the audit store.
- (c) Async batch — best latency, loses rows in the crash window exactly when incidents happen.

**Q2 — Which denials get rows?**
- **(a) RECOMMENDED — every `gate()` outcome after a principal resolves** (allow, Check deny
  incl. `pdp_timeout`/`pdp_unavailable`, Check error `pdp_error`, nil checker `pep_unavailable`).
  Every row has an actor + permission + (where a Decision exists) a policy version — a
  homogeneous, canary-clean evidence set. 401s have no principal to attribute; classification
  denies are construction bugs already caught by the `036c` coverage test and logged; resolver
  faults keep their Warn line.
- (b) Research Q4's full set — additionally rows for unauthenticated 401s
  (`principal_unresolved`, `unauthenticated`) and classification denials. Complete "every PEP
  denial" trail, but those rows lack principal/policy_version (mixed semantics), and every
  unauthenticated probe would cost an INSERT — the audit table becomes a flood target for
  scanners.

**Q3 — What happens when the audit insert fails?**
- **(a) RECOMMENDED — continue + `slog.Error` + a bounded 100 ms insert.** Audit is evidence,
  not enforcement: an audit-store outage must not become an authz outage. Lost rows surface as
  error logs (detectable), requests keep their correct answer.
- (b) Strict — fail the request when the insert fails. Zero row loss, but couples authorization
  availability to the audit store: an INSERT failure turns a legitimate admin's 200 into a 5xx.
- (c) Async in-memory queue — best of both, but a second mechanism (buffer sizing, shutdown
  flush, loss on crash) for an admin-surface volume that doesn't justify it.

**Q4 — Adopt the `outcome` column now?**
- **(a) RECOMMENDED — yes**: migration `000005` (ADD COLUMN IF NOT EXISTS → S1 backfill behind
  trigger drop/recreate → NOT NULL → CHECK → index), `Entry.Outcome` optional with store-side
  derivation (**zero writer churn**), reader selects the column. `025` §3 option B named M3.5
  as the upgrade; the backfill is cheapest while the table is small; the index powers `025a`'s
  `?outcome=` filter.
- (b) Defer — S1 already derives both decision tokens correctly (`allow`→Success,
  `deny`→Denied) and the payload override covers everything else, so rendering works with no
  migration; the cost is a later backfill over a much larger table and a second trigger dance.

**Q5 — Retention/partitioning: decide the mechanism now, or change schema now?**
- **(a) RECOMMENDED — record the mechanism, change no schema**: monthly RANGE partitioning on
  `occurred_at` with detach → `DROP` for expiry (dropping a detached partition does not fire row
  triggers, so the append-only guarantee survives); the retention job itself belongs to M6.1
  (evidence retention is its row; no production volume exists yet — minimal-diff, rule 6).
- (b) Partition `audit_log` now — the cheapest moment is before volume, but it is a
  PK-shaping migration (the PK must include the partition key) touching the trigger and every
  writer's expectations, with no consumer of expiry yet.
- (c) Don't decide — rejected: retrofitting partitioning over a large populated table is the
  expensive path (research §8 explicitly warns against deferring the *decision*).

**Q6 — What proves "replay safe"?**
- **(a) RECOMMENDED — R1 + R2, test-proven**: R1 = the append-only trigger rejects UPDATE/DELETE
  (I5); R2 = recompute-and-compare at the recorded `policy_version`, with version drift
  explicitly detected (I6). R3 (an export/replay CLI) stays out of scope — no consumer exists
  before M6.1 evidence work.
- (b) Also build a replay CLI now — an operator tool before there are operators; speculative
  (rule 6).

**Q7 — Build order: `036e` first or `036d` first?**
- **(a) RECOMMENDED — `036e` (M3.5, #90) first, then `036d` (M3.4, #89).** `036d`'s redaction
  audit (its §8 Q2) consumes `DecisionAuditor` + `WithPrincipal`; building the seam first means
  directory reuses it instead of inventing a committed-read-tx write path that `036e` would then
  replace. GH numbering is cosmetic — issues close in whichever order they finish.
- (b) `036d` first — follows the row order 3.4 → 3.5 and delivers the smaller task sooner;
  `036d` would then use an in-tx insert (committing the read tx after the audit row) that this
  design later supersedes — two mechanisms, one throwaway.

**Q8 — Widen `contract.Principal` with the session id?**
- **(a) RECOMMENDED — no.** Decision rows need actor + permission + version + correlation;
  `corr_id` already links a row to its request. The session id *is* the cookie value — a live
  credential `036c` F4 deliberately removed from this struct and from log lines; re-adding it
  reopens credential-handling questions with no consumer asking.
- (b) Widen now for session-scoped decision evidence — only if a concrete consumer needs
  "which session was denied"; requires its own redaction design (never in payloads/logs).

> **Decisions (user review, 2026-12-15): Q1 = a · Q2 = a · Q3 = a · Q4 = a · Q5 = a · Q6 = a ·
> Q7 = a · Q8 = b.** Q8 is the one deviation from the recommendations: after the conflict with
> C8/F4 was surfaced (session id = live cookie credential), the user confirmed **(b)** on the
> follow-up with C8 amended — `contract.Principal` widens with an optional `SessionID`, the key
> rides the decision payload only, and it is never logged (§1 In item 6, C7/C8/C11, §3.3–§3.5,
> §3.10, U1/U15/I1, §5). This also supersedes the Round-1 §9 restatement's "no `Principal`
> widening" non-goal, recorded here so the historical grill record stays honest.

## 9. Grill records

### Round 1 — self-grill (`design-grill`), 2026-12-14

**Priority & scope**: product (evidence for authorization decisions) → **now** — required by the
M3.5 *Done when* and the Part 4 proof gate ("every decision audited"); not infra.

**Restatement**: Goal — every PEP allow/deny becomes an append-only `audit_log` row carrying
`policy_version`, written through a self-contained `DecisionAuditor` seam, with the real
principal as actor. Non-goal — no outbox events, no 401/classification rows, no retention
schema, no replay CLI, no `Principal` widening. Contract impact — events: none (`authz.v1.*`
stays reserved) · openapi: none · db: `audit_log` gains `outcome` (Q4(a)). Extension surface —
`audit/contract.DecisionAuditor` (interface, single sealed impl `*audit.Store`, injected via
`PEPConfig`); sealed because one provider today, second consumer `036d` confirms.

**Grill answers (1–17)**:
1. Simplest version: seam + `gate()` calls + wiring (rows, no column); deletable vs the draft:
   the `outcome` column (Q4) and principal ctx are separable slices — kept because Q4 is `025`'s
   named upgrade and Q8(a) is `036c`'s explicit deferral here.
2. Alternatives: placement (§8 Q1: PEP / inside Check / async), deny-set (Q2), failure mode
   (Q3), column (Q4) — all carry costs of the rejected option in §8.
3. 10x: one INSERT per admin request — volume scales with admin traffic only; no per-tenant
   hot row (uuidv7 PK, no contention); the insert is bounded (100 ms) so a slow audit store
   cannot stack up request latency beyond the bound.
4. Contracts: no event subject/envelope/OpenAPI change; tokens `authz.decision.{allow,deny}`
   are `025`'s reserved names, finalized here (Q-U3(b)) — no version bump.
5. Nothing becomes mutable: the append-only trigger is preserved through the backfill
   (drop-then-recreate, §3.7); rows are write-once.
6. Rows carry `tenant_id` + `region` (from verified env, `p.cfg.Tenant`) ✓.
7. PEP = `modules/gateway.pep.gate`; PDP = `authzcontract.Checker` unchanged; deny-closed
   preserved — audit failure never flips an answer (§3.4), checker nil still 403.
8. Secrets: none; PII: metadata-only payload + subject-uuid actor (C11, canary I8).
9. No other module's DB: the gateway calls `audit/contract` only (new contract edge, C2).
10. No business write shares this tx — the single INSERT **is** the fact (C1, §3.2).
11. Layout holds: no new `go.mod`; gateway gains an import of an existing module's contract
    package (precedent: `authz/contract`).
12. SPI: seam = interface + single impl + injection, no registry — explicitly sealed (§3.9);
    default = `*audit.Store` wired in `cmd` (§3.8), proved by I1.
13. Deps: none new (stdlib `encoding/json`, existing `libs/ids`).
14. Minimal diff: ~1 file seam + 1 store method + 1 gate helper + 2 actor switches + 1 wiring
    line + optional migration; no deletions available.
15. Verify: `make check` + `make test-integration` + `make docs-links` + Done-when live walk
    (§10); rollback = revert + `000005.down.sql` (§6).
16. Serves `MILESTONES.md` row **3.5** (GH #90), *Depends* M3.2 ✓ → *Done when* audit shows
    allow/deny w/ policy version; replay safe ✓.
17. Extensiveness: every file, signature, DDL, and test assertion is in §3–§4 — no improvisation
    left after the Round 1 fixes below.

**Failure-mode probes**:
- **P1 tenancy/RLS — PASS**: the single INSERT targets `audit_log`, which has **no RLS**
  (grep of `modules/audit/migrations` — zero `ROW LEVEL` hits) and runs on the operator pool
  (`s.pool`, same role `RecordAudit`'s pool side uses); no `SET LOCAL` needed. `Entity`/tenant
  come from env, never request input.
- **P2 branch-equivalence — PASS**: allow / Check-deny / Check-error / nil-checker each write
  exactly one row of identical shape; the zero-row branches (401, classification) are not
  caller-observable (audit is not a response channel); auditor success vs failure produces
  byte-identical HTTP (U7).
- **P3 error taxonomy — PASS**: `RecordDecision` errors → `slog.Error` only, never a new
  sentinel, never a different HTTP status; no PII in error strings (permission + err only);
  marshal failure → log, no row (spec'd).
- **P4 call sites/tests — PASS (after fixes)**: every new member has ≥1 caller (`decide` →
  gate; `WithPrincipal` → gate + two `recordMutation`; `PrincipalFrom` → two `recordMutation`;
  `Auditor` → cmd + tests); all test assertions reference helpers that exist (`resourceType`
  `pep.go:175`, `denyReason` `:186`, `RequestID/OpID` `request.go:25,30`, `NewStore`
  `store.go:25`); I9's backfill fixture is writable via down→insert→up.
- **P5 read/write symmetry — PASS**: `deriveOutcome` is write-side only; existing writers pass
  nothing (`Outcome` optional); readers change only under Q4(a) and only by selecting a column
  that is always populated (backfill + NOT NULL in the same migration).
- **P6 reconciliation — PASS (after fixes)**: the `:893-898` catalog comment is updated in the
  same change (§3.6); `036c` §5.7/Q8 and `contract/pep.go` F4 get annotations (§5); the
  existing-suite guard now names every affected harness (§4).

**Findings — 6, all MINOR, all applied** (no BLOCKER/MAJOR):
| # | Sev | Finding (evidence) | Disposition |
|---|-----|--------------------|-------------|
| 1 | MINOR | `support.go` `recordMutation` cited `(~:89)`; actual `:76`, Actor literal `:105` | **Applied** §3.6 |
| 2 | MINOR | `RecordAudit` INSERT cited `store.go:63-68`; actual func `:58`, INSERT `:64-68` | **Applied** §3.2 |
| 3 | MINOR | Catalog comment cited `:894`; actual block `:893-898` | **Applied** §3.6 |
| 4 | MINOR | §4 guard asserted "existing counts stay valid" without naming the doubles | **Applied** — `testPEP:40`, harnesses `admin:116`/`tenantconfig:101`, `authn:379`, `pepCfgCopy:78`, `NewStore:25`, `catalog_integration_test.go:498` all cited |
| 5 | MINOR | §3.7 claimed "one statement batch ⇒ atomic"; runner is the golang-migrate **pgx/v5** driver (`migrate.go:20`) — protocol atomicity not established | **Applied** — rest on idempotent self-healing ordering + trigger-last |
| 6 | MINOR | §5 omitted the `contract/pep.go` F4 comment (references M3.5 sid widening that Q8(a) declines) | **Applied** — §5 row added |

**Targeted re-grill over the changed parts (Round 1b)**: re-ran P4/P6 against §3.2/§3.6/§3.7/§4/§5 —
line citations re-verified against the repo; the guard names only doubles that exist; the
migration claim no longer asserts driver behavior; no new member or stale artefact introduced.
**Nothing new surfaced.**

**Round 1 verdict: APPROVED WITH CHANGES → all 6 applied → follow-up clean.**

### Round 2 — independent `design-critic`, 2026-12-15

**Scope of the pass**: why-preamble, options rule, §8 openness, implementation-readiness,
every `file:line` citation re-verified against the repo (incl. a live `split_part` check
against the dev Postgres 16), encoded positions, STRUCTURE rules, and probes P1–P6.

**Explicitly clean** (critic's own words): why-preamble PASS · options rule PASS · §8 open
questions PASS · research check PASS · milestone tie PASS · all spot-checked citations correct
(`pep.go:47/:175/:186`, `store.go:25/:58/:64-68`, `entry.go:14-26`, `support.go:76/:105`,
`catalog/store.go:899/:912/:893-898`, `migrate.go:20`, `main.go:141/:194/:262`,
`pep_test_support_test.go:40-47`, `testPEPSubject:21`, admin/tenantconfig/authn harness lines,
`events:97-106`, `request.go:25/:30`, `036c` Q8/§5.7/§7, `025` S1/allowlist/option-B/reserved
tokens, `036` Q-U3(b), `036b` vocabulary, `contract/pep.go:5-9` F4) · encoded positions sound
(gate order vs `pep.go:110-170`, provider-side seam, 100 ms continue-on-error, deny-set after
principal resolution `pep.go:119-136`, `split_part` last-segment semantics verified live,
trigger drop-then-recreate vs `000001:74-77`, `WithPrincipal` key collision-free, both
`recordMutation` sites already import `gwycontract` — `support.go:19`, `store.go:914`, tokens
fall out of S1, boundary test rule-based at `scripts/check-boundaries.sh:76-79` — no script
edit, cross-module `go.mod` workspace-resolved) · STRUCTURE rules clean (no new env, idempotent
SQL, append-only through backfill, small-libs, contract-only edge, honest one-tx argument) ·
no conflict with `036c`'s APPROVED gate order or `025`'s S1 allowlist (payload a strict
subset). P1/P2/P3 PASS; P4 → F1/F3; P5 → F2; P6 → F3/F6.

**Findings — 11 (3 MAJOR, 5 MINOR, 3 NIT), no BLOCKER; all applied**:
| # | Sev | Finding (evidence) | Disposition |
|---|-----|--------------------|-------------|
| F1 | **MAJOR** | `insertAuditRow(ctx, e)` cannot serve all three paths: `Record`/`RecordAudit` must exec on the caller's `tx` (rule 3 / D006 §4), `RecordDecision` has no tx — the querier plumbing was unspecified | **Applied** §3.2 — `querier` interface (`pgconn.CommandTag`), `insertAuditRow(ctx, q, e)`, three call sites spelled out (`Record` `:44-47` replaced, `RecordAudit` `:63-68`, `RecordDecision` → `s.pool`) |
| F2 | **MAJOR** | The shared INSERT was "the existing" one (no `outcome` column) while `000005` makes it NOT NULL **without DEFAULT** → literal implementation breaks every audit write system-wide; derivation placement ambiguous | **Applied** §3.2 — verbatim Q4(a) INSERT with the `outcome` parameter; `deriveOutcome` pinned **inside** `insertAuditRow` so `Record`/`RecordAudit`/`RecordDecision` all derive; Q4(b) revert stated |
| F3 | **MAJOR** | `audit_migration_integration_test.go:193-200` asserts `version()==3` + grants revoked after one Down → breaks at HEAD=5 (P4/P6) | **Applied** §4 guard names it with the required update (walk Down to 3 / re-assert 4+column dropped); I9 extended to cover the existing suite's fix |
| F4 | MINOR | Entry→column table listed `Source`, but `audit_log` has no `source` column — value never persists | **Applied** — row annotated: outbox-only field (`store.go:39-41`), no column (`000001:5-16`), no new column without a user call |
| F5 | MINOR | S1's blessed `user · user.write` Resource cell becomes an `a-link` to C3 with id `user.write` → dead link at M5.1, unflagged | **Applied** §3.3 note + §5 `025` row: decision-row resources render as plain code, never a page link (`resource_type=permission` alternative recorded) |
| F6 | MINOR | `036c` §7 defers **two** items; §5 annotation covered only §5.7/Q8 | **Applied** §5 row now annotates §7: rows built, `Decision.Reason` on the wire remains deferred (no owner) |
| F7 | MINOR | Deploy-order claim assumed migration-before-binary, but the runner is a deploy-time CLI (`migrate.go:7-8`) — old-binary window unaddressed | **Applied** §3.7 — explicit required order (stop old → migrate → start new) + recorded assumption owned by M6.5 release automation |
| F8 | MINOR | HTML companion listed in §5 but missing at review time | **Applied** — generated ad-hoc for this presentation (both docs) |
| F9 | NIT | Guard said `register:308,326` "run through nil-Auditor PEPs" — they call `writer.CreateSelf` directly, no PEP | **Applied** — "no PEP/Auditor in the path at all" |
| F10 | NIT | Index name `audit_log_tenant_outcome_idx` breaks the module's `ix_audit_log_*` convention (`000003:9-12`) | **Applied** — renamed `ix_audit_log_tenant_outcome` in up + down |
| F11 | NIT | `catalog_integration_test.go:498` "calls the store directly" — it runs through a local chi router with no PEP (`:245-247`) | **Applied** — wording corrected; conclusion unchanged |

**Targeted re-grill over the changed parts (Round 2b)**: re-ran P4/P5/P6 against §3.2/§3.3/
§3.7/§4/§5 — the helper's three call sites match the repo's actual signatures
(`Record(ctx, tx, e)` `store.go:32`, `RecordAudit(ctx, tx, e)` `:58`, `Store.pool` `:22`);
the Q4(a) INSERT's column list matches `000005`'s DDL exactly (11 params); derivation is on
every path; the migration-test guard names a real test with the real assertions (`:197-200`);
index name matches `000003`'s convention; deploy order no longer claims code-enforced
ordering. **Nothing new surfaced.**

**Round 2 verdict: APPROVED WITH CHANGES → all 11 applied → follow-up clean.**

## 10. Verify record

_Build record (AGENTS: no close without proof) — 2026-12-16, **re-run post-critic 2026-12-17**
(findings 1–4 applied; the re-run is finding 5):_

| Check | Command / proof | Result |
| --- | --- | --- |
| Build + unit + lint + boundary | `make check` | **exit 0 (2026-12-17, post-correction)** — build + vet + golangci-lint (0 issues) + boundary test + unit tests all green, incl. `pep_decision_test.go` (U1–U10/U15), `outcome_test.go` (U11), `actor_test.go` U12 on **both** sides (authz + the new `directory/httpapi/actor_test.go`) |
| Integration (incl. I1–I9) | `make test-integration` | **exit 0 (2026-12-17, post-correction)** — 55 packages `ok`, no `FAIL`: `TestDecisionAudit` (I1 allow · I2 deny · I3 `pdp_timeout` · I4 zero rows on 401 · I6 replay R2 · I7 real actor · I8 PII canary), audit-store U13/U14/I5 (**U14 now exercises both `RecordAudit` and `RecordDecision`**; fixture ids minted per run — `audit_log` is append-only, a fixed id collides on the second run against the same DB), `TestAuditOutcomeMigrationReplay` (I9) + the `000004` down-walk; existing audit-count suites green (nil-Auditor guard) |
| Doc links | `make docs-links` | **exit 0** — 494 links checked (class L 194, class C 300) |
| Done-when live walk | real binary `:8099` (`.tmp/walk-036e.sh`, log `.tmp/walk-036e-server.log`) | **ALL STEPS OK** (2026-12-16): granted admin session → `GET /admin/v1/users` **200** → exactly **1** `authz.decision.allow` row, `outcome=success`, payload `{resource_type:user, resource_id:user.read, reason:granted, policy_version:2, session_id:<live cookie>}` · ungranted session → **403** → exactly **1** `authz.decision.deny` row, `outcome=denied`, `reason=no_matching_grant`, `policy_version:2` · `POST /admin/v1/roles` **201** bumps the catalog → next allow row carries **`policy_version:3`** ⇒ version drift visible to a replay checker (I5/I6's property, demonstrated live) · payload key set exact (`policy_version,reason,resource_id,resource_type,session_id`) · **C8**: cookie A/B values and any `session_id=` attribute appear **0 times** in the server log · 0 `ERROR`/`panic` lines |

## 11. Build + implementation-critic record

**Build** — 2026-12-16 (uncommitted working tree, reviewed cold): the §3 design landed as
written (audit seam `contract/decision.go`, `RecordDecision` + shared `insertAuditRow` +
`deriveOutcome`, migration `000005_audit_outcome`, gateway `Principal.SessionID` +
`WithPrincipal`/`PrincipalFrom`, `pep.decide()` with the 100 ms bound, actor sites in
`authn/pep.go` + `authz/catalog/store.go` + `directory/httpapi/support.go`, `cmd` Auditor
wiring), tests U1–U14 + I1–I9 green, §5 docs + HTML siblings synced, §10 verify record
filled, live walk ALL STEPS OK.

**Independent `implementation-critic` (generator ≠ evaluator) — 2026-12-16: verdict
`APPROVED WITH CHANGES`** (5 minor findings, no blockers; contract/duplication/regression/
scope axes all clean — no outbox payload change, one `audit_log` INSERT site, no `go.mod`
diff, nothing missing or extra vs the approved design):

| # | Sev | Finding (file:line) | Disposition |
| --- | --- | --- | --- |
| 1 | minor | `036e-decision-audit.html` stale — still renders 4 `pending` §10 rows while the `.md` §10 is filled (§5 row 16 + AGENTS sibling-HTML rule unmet) | **Applied** — HTML regenerated from the final `.md` (§10 + §11) in the same change |
| 2 | minor | U12 approved test says "authz **and** directory" (`036e` §4) but only `authz/internal/catalog/actor_test.go` exists; `directory/httpapi/support.go`'s identical actor switch had no unit test | **Applied** — new `modules/directory/internal/httpapi/actor_test.go` `TestRecordMutationActor` (3 cases: principal wins / no principal → `admin` / empty subject → `admin`; `stubTx.Exec` no-op + fake recorder, `outbox.NewStore(nil)` — `Append` only forwards the tx) |
| 3 | minor | U14 comment claims "both the `RecordAudit` and `RecordDecision` paths" but the helper only exercised `RecordDecision` | **Applied** — `TestOutcomeSetAndDerived` gains a `RecordAudit` table (explicit `success` + derived-from-payload), both sharing `insertAuditRow` |
| 4 | minor | `modules/authz/admin.go:65-66` stale forward reference — "actor stays `admin` … lands with M3.5's decision audit" although M3.5 landed the actor change (§3.6), not the decision rows | **Applied** — comment reworded present-tense: the privileged CLI/seed path carries no gateway principal ⇒ `"admin"`; request-path sites read `PrincipalFrom(ctx)` (`036e` §3.6) |
| 5 | minor (process) | §10 was filled before the critic ran; AGENTS order is build → critic → apply → VERIFY | **Applied** — after findings 1–4, `make check` + `make test-integration` re-run and §10 refreshed with the post-correction results; this §11 records the verdict |

No finding changed the approved design — all five were test/doc deliverables or comment
fixes, so no §8 update was needed.
