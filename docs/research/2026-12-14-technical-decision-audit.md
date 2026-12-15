# Technical research — decision audit for M3.5 / `036e`: what to log, where, and how to replay it

- **Type**: technical (architecture decision input for design `036e`)
- **Task**: M3.5 — *Decision audit: every allow/deny logged with principal, resource, action,
  policy version* (`MILESTONES.md` row 3.5, GH #90) — *Depends*: M3.2 (`036b`, ✓ done) →
  *Done when*: **audit shows allow/deny w/ policy version; replay safe**
- **Date**: 2026-12-14 · **Status**: final
- **Follow-up**: this report is research only — design `docs/designs/M3-authorization/036e-*.md`
  is written afterwards (and research docs stay Markdown-only, no HTML sibling).

## Why we're researching this

**Problem statement.** M3.2 shipped the `Check` seam and M3.3 shipped the gateway PEP, but
authorization decisions currently leave **no durable record**: the PEP logs denies to `slog`
only and deliberately logs *nothing* on allow (`036c` §3.7, "Allow: no log line (noise)"),
`Decision.Reason` never leaves the process (`036b` §3.2), and no `audit.audit_log` row is
written for any decision. The audit table exists and is append-only-by-trigger
(`modules/audit/migrations/000001`), but it has no decision rows, no outcome column, and its
viewer (`025a`, C13) was drawn against an outcome-derivation rule that explicitly anticipates
M3.5's rows. Without a decision-audit design we cannot answer "who was denied what, against
which policy version, and can we prove it?" — and the M3.5 *Done when* ("audit shows
allow/deny w/ policy version; replay safe") is untestable.

**Value.** This research feeds the M3.5 design directly: it fixes (a) the field set for
`authz.decision.{allow,deny}` rows (whose tokens are *finalized in `036e`* per `036` §8 Q-U3(b)),
(b) the write placement (inside `Check` vs at the PEP vs async), (c) the cache-hit posture, (d)
the replay mechanism that makes "replay safe" demonstrable, and (e) retention/PII/index
implications for the `025` audit-viewer contract and the Part 4 proof gate ("every decision
audited").

**Criticality & priority.** High: a decision log that loses denies, mislabels outcomes, or
cannot be replayed against the pinned `policy_version` is a compliance-evidence defect
(`025a` §1: "they are *evidence* — a mislabeled outcome or a hidden correlation id weakens
every incident review"). Placement mistakes cut both ways: an audit write inside `Check` adds
latency to **every** gated request (including cache hits), while PEP-only placement silently
misses any future non-HTTP `Check` caller. M3.5 *Depends* only on M3.2 (✓) so it is
schedulable now; siblings M3.4 (`036d`) is independent. Priority: required by the Part 4 proof
gate — **now**.

**Assumptions** (brief was specific; stated rather than interviewed): type = technical;
scope = Asmita M3.5 design input only (no market/product angle); sources = primary upstream
docs/specs + this repo's approved designs; today = 2026-12-14.

## 1. Repo ground (constraints verified in this repo, 2026-12-14)

These are facts read from the repo, not web findings; they frame every web answer below.

1. **The seam.** `Check(ctx, principal, action, resource) (Decision, error)` with
   `Decision{Allow bool, Reason string, PolicyVersion int64}`; deny is inside the seam, error
   only for caller misuse; `Reason` is "local only — never leaves the process (not on the wire)"
   (`036b` §3.2, contract verbatim). Reason vocabulary is static strings (`granted`,
   `not_granted`, `unknown_principal`, `tenant_missing`, `invalid_args`, …) with no interpolated
   values (`036b` §3.6 table, §10 F-1 "Reason strings are static (no values)").
2. **The cache.** Key = `(tenant, principal, action, resource, policyVersion)`, TTL default
   30 s (`AUTHZ_CHECK_CACHE_TTL`), **both** allow and deny outcomes are cached, errors never
   cached, in-module singleflight on miss (`036b` §3.6–§3.8). A cache hit therefore returns a
   full `Decision` (including `PolicyVersion` = the key's version) **without** touching the
   store — the natural moment an audit-at-Check writer would either double-write or skip.
3. **The PEP.** Wraps *every* route at registration; gate order classify → tenant ctx →
   principal → `Check` under `AUTHZ_PEP_TIMEOUT` (200 ms); deny → `slog.Warn("pep: deny", …
   "reason", denyReason(...), "policy_version", d.PolicyVersion)`; **allow → no log line at
   all** (`036c` §3.7). 401 vs 403, RFC 9457 problem bodies, never fail-open. `036c` §7
   explicitly defers: "decision audit rows + `Decision.Reason` on the wire (M3.5/`036e` owns
   `authz.decision.*`; `036c` logs denies via slog only)".
4. **The audit store.** `audit.audit_log(id uuid PK, tenant_id, region, actor, action, subject,
   corr_id, op_id, occurred_at, payload jsonb)` — append-only enforced by a
   `BEFORE UPDATE OR DELETE` trigger that raises (`000001_audit_schema.up.sql:66-77`).
   **`audit_log.id` *is* the shared `event_id`** — outbox rows reference it (`audit/README.md`
   "outbox/audit `id`/`event_id` share the uuidv7"; `JOIN audit.audit_log a ON a.id = o.event_id`
   in integration tests). Audit-only rows (no event) mint the uuidv7 with no outbox row — the
   authz `SD4` precedent ("no event ⇒ audit-only entry"). Indexes today: `(tenant_id,
   occurred_at DESC)` + partial `(tenant_id, corr_id)` (`000003_audit_index.up.sql`).
5. **Tx rule.** STRUCTURE rules 3/4/7: one tx = business write + outbox + audit; audit
   append-only; `tenant_id`+`region` on every row; PII only where classified; deny-closed
   PEP/PDP. Authz catalog mutations already do write + `policy_state` bump + audit in one tx
   (`036a` §3.4/§3.10).
6. **`policy_version`.** Single mutable `policy_state` row per tenant, bumped in-tx by every
   catalog mutation; directory-side membership changes do **not** bump it (staleness bounded by
   the 30 s cache TTL) — so a decision's `PolicyVersion` pins *catalog* state, not group
   membership (`036a` Q5a).
7. **Viewer contract.** `025a`/`025`: outcome is *derived* from the action token's last segment
   (or explicit `payload.outcome`); payload drawer renders an **allowlisted key set**
   (`action, resource_type, resource_id, outcome, reason, policy_version`); `025` §4 binds the
   writer rule for `M3.5` (last segment must fall out of the S1 rule or set `payload.outcome`);
   `025` Q2 recommends the `outcome` NOT NULL **column** as an M3.5 upgrade; `036` §8 Q-U3(b)
   = the tokens `authz.decision.allow`/`authz.decision.deny` are finalized in `036e`.
8. **PII precedent.** `034b`: metadata-only audit payloads + stdlog scrub + a live **PII canary
   test** over slog sink / `audit.audit_log` / outbox (`cmd/asmita/pii_canary_integration_test.go`);
   actor today is the literal `"admin"` until the session actor lands — and `036c` Q8 defers the
   real actor to **M3.5/`036e`**.
9. **Standing ADR fact.** ADR 006 consequences: "Decision logging is ours to build (M3.5): no
   engine provides an entitlement-history API." [R8]

## 2. Landscape — decision-log mechanisms in the wild

Ten primary sources were read (2026-12-14; citations in order of first use). The headline:
**almost nobody logs authorization decisions inside the PDP.** Decision logging exists as (a) an
opt-in PDP-side pipeline (OPA), (b) an integrator-side access log (SpiceDB's documented
recommendation), or (c) a managed add-on (AuthZed Cloud). Everything else logs *state changes*
(grants, admin actions) or *aggregate counters*, not per-request allow/deny rows.

### 2.1 Landscape table

| System | Decision-log mechanism | Key fields | Sync / async | Sampling & drop controls |
|---|---|---|---|---|
| **OPA** | Opt-in decision-log events, **one event per decision**, shipped as gzip JSON batches to an HTTP endpoint, console, or custom plugin [1] | `decision_id`, `labels`, `trace_id`/`span_id`, `bundles.revision` (policy version), `path`, `input`, `result`, `requested_by`, `timestamp`, `metrics`, `erased`/`masked`, `nd_builtin_cache`, `req_id`, `ids`, `rule_labels` | **Async**, periodic batched upload; non-2xx ⇒ requeue the chunk + exponential backoff [1] | `system.log.drop` rules (doc example drops `result == true` **allows**); `max_decisions_per_second` ⇒ "OPA will drop events if the rate limit is exceeded"; oversized events lose `nd_builtin_cache` first [1] |
| **AuthZEN (spec)** | **Nothing.** Zero audit/log/telemetry/`decision_id` obligations in Authorization API 1.0 (verified by exhaustive grep of the rendered spec) [2] | `Decision{decision: bool, context: object}`; `context` MAY carry `reason_admin` / `reason_user` (non-normative) [2] | n/a | n/a |
| **AWS Verified Permissions** | No decision log in the `IsAuthorized` contract: response = `decision` (ALLOW\|DENY) + `determiningPolicies[]` + `errors[]` — **no policy revision echoed** [3] | as left | n/a | n/a |
| **SpiceDB (open source)** | **No decision audit at all.** "SpiceDB does not offer an API to determine what API calls it has received" — recommended alternatives: custom middleware, a wrapper service that is the single access point, gRPC request logs, or the managed audit product [8] | — (Watch API streams *relationship/grant* changes only; 24 h default history, GC'd; "the application developer is responsible for persisting the audit history") [8] | Watch = near-real-time stream (async) [8] | n/a |
| **AuthZed Cloud (managed audit)** | Full **request + response bodies per API op** (incl. `CheckPermission`) as CloudEvents JSON to a log sink [9] | CloudEvents envelope + `data.request`/`data.response` (incl. `checkedAt` token + `permissionship`), `metadata.token_hash` (SHA-256 of token, never the raw token), `x-request-id`, user-agent [9] | **Async** buffered: buffer 1,000,000 events / 1 s window / batch ≤10,000 / 5 workers, retry backoff 1 s→30 s [9] | `--extender-audit-disabled-on-methods` (per-method off switch; Watch always excluded) [9] |
| **OpenFGA** | No decision-log feature; structured server logs + **Read Changes API** (append-only *tuple* change history) — audits grants, not checks [11] | — | — | `--log-level` only [11] |
| **Keycloak** | Realm **events** (login/OAuth/account/brute-force/brokering) + **admin events** (audited Admin-REST invocations, per-realm "Save events" + "Include representation" toggles, clearable); logging listener writes *error* events to a log file [6] | sample log line: `type, realmId, clientId, userId, ipAddress, error, auth_method, auth_type, redirect_uri, code_id, username` [6] | Stored in the realm DB via listeners (per-event; async listeners not verified — **medium confidence**) | per-realm enable + representation toggle [6] |
| **Kubernetes audit** | Per-request audit events filtered by policy (first matching rule wins): `None` / `Metadata` / `RequestResponse`; backends = log file + webhook [5] | user, timestamp, resource, verb, request/response body per level [5] | Webhook backend **`batch` by default**: buffer 10,000 then **drop on overflow**, batch ≤400; `blocking` / `blocking-strict` modes available (strict ⇒ request *fails* if audit write fails) [5] | policy levels (volume control) + batch overflow drop [5] |
| **Google Cloud Audit Logs** | 4 streams: Admin Activity (**always on**, cannot be disabled), Data Access (**disabled by default except BigQuery** — "because they can generate large volumes of data"), System Event (always on), Policy Denied (default on, excludable) [7] | `protoPayload` `AuditLog` with `AuthenticationInfo`, `RequestMetadata.callerIp`, etc.; entries are **immutable** [7] | Async, service-side [7] | default-off for high-volume reads; exclusion filters; principal redaction for failed read-only calls [7] |
| **Envoy ext_authz (PEP side)** | No per-decision records — **counters + access logs**: `ok`, `denied`, `error`, `failure_mode_allowed`, `disabled`; `ext_authz_duration` dynamic metadata; tracing inherits parent sampling [12] | — | — | runtime `fractional_percent` sampling of the *filter* (not of logging) [12] |
| **AWS CloudTrail** (integrity only) | Not a decision logger; **log-file integrity validation**: SHA-256 hash per delivered file + hourly **digest files signed with RSA** (per-region key pairs); each digest also carries the **signature of the previous digest** → a hash chain [4] | — | Async delivery [4] | n/a |

### 2.2 Findings

- **F2.1 (high).** OPA is the closest engineering exemplar: a decision event carries **who**
  (`requested_by`), **what** (`input` + `result`), **against which policy** (`bundles.revision`),
  **where in policy** (`path`, `ids`, `rule_labels`), **when** (`timestamp`), and **correlation**
  (`decision_id`, `trace_id`, `span_id`, `req_id`) — i.e. roughly AU-3's six elements [1][14].
  It is explicitly "for auditing and offline debugging of policy decisions" and is **async with
  bounded loss** (requeue on 2xx-failure, but outright drops at the rate limit) [1].
- **F2.2 (high).** The AuthZEN standard imposes **no decision-logging duty whatsoever** — the PEP
  or the integrator owns it. Interoperability compliance ≠ audit compliance [2].
- **F2.3 (high).** Zanzibar-family systems (SpiceDB, OpenFGA) audit **grants** (relationship /
  tuple changes), not **decisions**; SpiceDB documents that auditing API access requires wrapping
  the PDP in "another service that acts as the single access point … and thus can audit all
  access" [8][11]. ADR 006's "decision logging is ours to build" is confirmed by the upstream
  ecosystem [R8].
- **F2.4 (high).** When systems *do* log decisions at scale they **batch asynchronously and
  accept explicit loss/drop knobs** (OPA requeue/drop [1]; K8s batch-buffer overflow drop [5];
  AuthZed 1 s/10 k buffering [9]). No source found does a synchronous in-transaction audit write
  on the decision path — that is *our* house style (STRUCTURE rule 3), not an industry norm.
- **F2.5 (high).** Volume control in the wild is **policy-driven inclusion, not sampling of a
  fixed stream**: GCP turns the high-volume read class **off by default** [7]; K8s chooses the
  per-rule level [5]; OPA drops whole classes via `drop` rules [1]; AuthZed disables per method
  [9]. Envoy shows the other pattern — aggregate counters instead of rows [12].
- **F2.6 (medium).** Keycloak's documented event taxonomy contains **no per-request
  authorization-decision event type** (its events are authN/account/admin) — based on the
  enumerated lists in the server-admin guide, not a source-code audit [6].
- **F2.7 (medium).** AWS Verified Permissions echoes `determiningPolicies` but **no policy
  revision**, so "which policy version decided" is not a field the market standardizes on — we
  would be ahead of it by pinning `policy_version` [3][14]. Whether VP decisions appear in
  CloudTrail was **not verified** (open question Q13).

## 3. AuthZEN spec: decision-logging obligations

**Finding F3.1 (high): the spec has none.** Authorization API 1.0 (OpenID AuthZEN workgroup,
published 2026-12-03, Gazitt/Brossard/Tulshibagwale eds.) was grepped end-to-end: zero matches
for `audit`, `telemetry`, `decision_id`, or any logging requirement (the three occurrences of
"log" are unrelated) [2]. The only decision-*adjacent* provisions are:

1. **`Decision{decision, context}`** — `context` MAY carry reasons, illustrated non-normatively
   as a two-audience split (Figure 11): `reason_admin` → `"Request failed policy C076E82F"`,
   `reason_user` → `"Insufficient privileges. Contact your administrator"` [2]. This is the
   spec's own acknowledgment that reason granularity is an **audience-dependent** choice.
2. **Optional response signing** (§11.6): the PEP can verify a signed decision — signatures give
   "non-repudiation, allowing verification that the response genuinely originated from the PDP"
   plus integrity of the response [2]. This is *evidence of what the PDP said*, not a log; it is
   the only non-repudiation mechanism the spec offers.

**Consequence for `036e`:** AuthZEN gives us no field vocabulary and no obligations to satisfy —
the field set must come from AU-3/ASVS (§4) and our own `025` contract, and nothing in the spec
constrains where we write [2][13][14].

## 4. Field set: minimum viable vs compliance-grade

### 4.1 What the standards actually require

- **NIST SP 800-53 Rev.5 AU-3 (Content of Audit Records)** — every record must say: **what** type
  of event, **when**, **where**, **source**, **outcome**, and the **identity** of individuals /
  subjects / objects associated with the event [14]. AU-2 requires a documented, reviewed event
  list with a rationale; AU-9 requires audit data be protected against unauthorized access,
  **modification and deletion** with alerting; AU-11 requires a retention period (an
  organization-defined parameter) [14].
- **OWASP ASVS 5.0** (May 2025) [13]:
  - **V16.3.2** — "Verify that **failed authorization attempts are logged**. For **L3**, this
    must include **logging all authorization decisions**, including logging when sensitive data
    is accessed (**without logging the sensitive data itself**)." → the standard's own
    two-tier answer to the all-denies-vs-all-decisions question (§9).
  - **V16.2.1** — each entry carries "when, where, who, what"; **V16.2.2** — synchronized clocks,
    UTC or explicit offset; **V16.2.5** — log by protection level: never credentials, hash/mask
    session tokens; **V16.1.1** — a logging inventory including retention; **V16.4.2/3** — logs
    protected from modification and shipped to a logically separate system [13].
  - **V8.3.2** — authorization-decision changes must apply immediately or be alerted — decision
    freshness is itself a compliance concern [13].

### 4.2 Minimum vs compliance-grade for Asmita (mapped to the real schema)

`audit_log` columns are fixed by `000001` (`id, tenant_id, region, actor, action, subject,
corr_id, op_id, occurred_at, payload`) [R1]; `contract.Entry` maps onto them exactly
(`Entity`→`subject`, `Action`, `Actor`, `CorrID`, `OpID`, `Payload`) [R10].

| Element | Minimum (a defensible deny-only log) | Compliance-grade (recommended) | Lands in |
|---|---|---|---|
| Row id | uuidv7 = `event_id` (shared with outbox when an event exists) | same + shared with `corr_id` chain | `id` [R1] |
| When | `now()` UTC (timestamptz) | same (ASVS V16.2.2) [13] | `occurred_at` |
| Who (source) | principal id | principal + how resolved (session/token/service) — **no raw token** (AuthZed hashes tokens [9]) | `actor` (+ payload key if needed) |
| Who (tenant) | `tenant_id` + `region` | same (STRUCTURE rule 4) [R9] | `tenant_id`, `region` |
| What action | `authz.decision.deny` | both tokens `authz.decision.{allow,deny}` (finalized here per `036` §8 Q-U3(b)) [R6] | `action` |
| Outcome | derived from token last segment (S1) | explicit `outcome` **column** — the `025` Q2 option-B upgrade [R6] | new column or payload |
| Resource | resource id | `resource_type` + `resource_id` (both already in the `025` payload allowlist) [R6] | `payload` |
| Reason | coarse static code (`not_granted`, `pdp_timeout`, …) | same **static, non-interpolated** vocabulary as `036b` §3.6 (F4.4) | `payload.reason` |
| Policy version | `policy_version` (int64) | same — the replay anchor (§6) | `payload.policy_version` (or column) |
| Correlation | `corr_id`, `op_id` (gateway-owned) | same + route/PEP classification for "where" (AU-3) | `corr_id`, `op_id`, payload |
| Decision source | — | optional `cache_hit` marker (see Q3 — needs a `Decision` field ⇒ deferred) | payload |

**Compliance-grade = minimum + `policy_version` + explicit `outcome` + both tokens.** Everything
in the compliance column is already anticipated by the `025` payload allowlist
(`action, resource_type, resource_id, outcome, reason, policy_version`) [R6] — no viewer change
is needed for the payload drawer; only the token registry and (optionally) the `outcome` column.

### 4.3 Reason-code oracle risk

- **The spec's own answer is audience-splitting**: `reason_admin` (specific: "failed policy
  C076E82F") vs `reason_user` (generic) [2]. Audit rows are the *admin* audience, so
  admin-grade reasons belong in the payload — the oracle risk is about **what returns to the
  client**, not what is stored.
- `036b` already guarantees the safe shape: `Reason` is "local only — never leaves the process",
  and the vocabulary is **static strings with no interpolated values** [R3]. So a decision row
  can safely carry `reason=pdp_timeout` without leaking resource existence.
- ASVS V6.3.8 (valid users must not be deducible from responses/timings) is the authN analogue;
  the authZ analogue is the PEP's 403 body, which `036c` already keeps to RFC 9457 type/title/
  status/code [R4]. **Nothing new must be invented — but the design must state that decision
  reasons are never echoed to the client** (they are audit-only).

### 4.4 `025b` / `025` token implications

1. **Token names to finalize in `036e`:** `authz.decision.allow` / `authz.decision.deny`
   (user decision Q-U3(b): names land when the rows exist) [R6]. `025` already drew the expected
   rendering: "Access allowed / Access denied", outcome "Success / Denied" [R6].
2. **S1 writer rule binds us:** the last segment must fall out of `025` §3's S1 outcome-derivation
   rule *or* the writer must set `payload.outcome` — flagged in `025` F3 as a cross-task
   commitment to M3.5 [R6]. `allow`/`deny` are the natural last segments, but the design must
   **verify S1's mapping table accepts them** (Q7).
3. **`outcome` column upgrade:** `025` Q2 option B explicitly recommends the `outcome NOT NULL`
   column as "the `M3.5` upgrade" (cleanest + indexable, but an audit-module migration + writer
   contract change across three modules) [R6]. Decision: adopt or defer → Q6.
4. **Volume effect on the viewer:** `authz.decision.*` rows will likely dominate `audit_log`
   (§8) — the viewer's action-token filter becomes load-bearing, and the payload allowlist means
   the drawer can never leak a non-allowlisted decision field [R6].

## 5. Where to write: placement, performance, sampling, cache hits

### 5.1 Industry placement (from §2)

| Placement | Practiced by | Cost profile |
|---|---|---|
| Inside the decision service, async | OPA (event per eval, batched upload, drop knobs) [1] | zero decision-path latency; bounded loss under pressure |
| Not at all; audit at the wrapper/access point | SpiceDB's documented recommendation [8]; OpenFGA (app-side) [11] | decision path untouched; integrator owns completeness |
| At the enforcement point, batched | K8s apiserver (policy-filtered per request, batch buffer with overflow drop; `blocking`/`blocking-strict` if you want zero loss) [5]; Envoy counters/access logs [12] | configurable: async≈ free, blocking = strict but adds a write per request |
| Managed, per API call, buffered | AuthZed Cloud (1 s window, ≤10 k batch, retry) [9] | near-zero latency, seconds of lag |

**No primary source documents a synchronous, in-transaction audit write inside `Check`.** The
nearest strict mode is Kubernetes `blocking-strict` (request fails if the audit write fails) [5]
— i.e. the industry treats "fail the request" and "buffer and maybe drop" as the two ends of a
spectrum, and both have named precedents.

### 5.2 What this repo constrains (verified)

1. **`AuditRecorder` is tx-bound**: `RecordAudit(ctx, tx, Entry)` — "the recorder never opens its
   own connection for the write path (D006 §4)" [R10]. Any option must either run inside a
   caller-owned tx or add a new self-contained write entry point (design decision → Q9).
2. **The PDP deliberately never sees the audit recorder** (`036b` B7: `Audit … into
   catalog.NewStore; PDP never sees it`), solved by interface indirection [R3]. Audit-at-Check
   would revisit a decision the design already made (grill-revised B7) — worth surfacing, not
   silently reversing.
3. **The gateway PEP has no DB dependency** — `modules/gateway.NewRouter(log, checks, pepCfg,
   routes...)` [R11] — so audit-at-PEP means wiring an auditor seam into the gateway via
   `cmd/asmita` (cmd already wires cross-module seams: `wireAuthz`, `wireAuthzChecker`).
4. **Correlation ids are gateway-owned** (STRUCTURE: "Gateway owns correlation; audit appends
   every envelope") [R9] — the PEP is where `corr_id`/`op_id`/route are native; inside `Check`
   they would have to be threaded through ctx (available, but route classification is not).
5. **Denies that never become a `Decision` exist at the PEP**: PEP timeout (`AUTHZ_PEP_TIMEOUT`),
   `pep_unavailable` (nil checker), principal-resolution failure — `036c` maps these to 403
   itself [R4]. Audit-at-Check would **miss** them; audit-at-PEP catches every 403 the user
   actually saw.

### 5.3 The cache-hit question

`036b` caches **both** outcomes, TTL 30 s, key includes `policyVersion` — a hit returns a full
`Decision` without touching the store [R3]. Three positions:

- **(a) Log every enforcement event (recommended).** ASVS V16.3.2's L3 wording is per *decision*,
  and a request served from cache is still a decision that allowed/denied that request [13].
  OPA emits an event per eval regardless of internal caching [1]. Consequence: **one row per
  gated request**, cache hit or miss — this is the honest "every decision audited" reading that
  the M3.5 *Done when* ("audit shows allow/deny") implies.
- **(b) Log only cache misses** (unique policy evaluations): ~lower volume, but the viewer can no
  longer answer "was *this* request allowed?" — breaks `025`'s incident-review purpose [R6], and
  a deny served from cache would vanish from the deny trail. **Reject.**
- **(c) Log both but mark the source** (`cache_hit=true`): diagnostically nice, but `Decision`
  has no such field (`036b` §3.2: `Allow`, `Reason`, `PolicyVersion` only) [R3] — it is a contract
  change for marginal value. Defer (Q3).

### 5.4 Performance & failure-mode evidence

- A single-row insert on a local Postgres is sub-millisecond to low-millisecond — **inference, not
  measured**; it is ~0.5–5 % of the PEP's 200 ms budget [R4]. It *is* on the p99 path of every
  gated request, which M6.3 will measure.
- The strict-vs-lossy choice has named precedents: K8s `blocking-strict` (fail the request) vs
  K8s `batch` (buffer 10 k, **drop on overflow**) vs OPA (requeue, then drop at the rate limit)
  [5][1]. Our design must pick one and say what happens when the audit write fails (Q5).
- Masking/redaction cost is paid **per logged decision** in OPA — "be mindful of performance when
  performing complex operations in the mask body" [1] — a reason to keep payload shaping trivial
  (static keys, no crypto).

## 6. Replay safety

"Replay safe" (the M3.5 *Done when*) can mean four different things; the design must say which
one it proves:

| Meaning | Mechanism | Evidence |
|---|---|---|
| **R1. Tamper-evidence** — the row can't be silently altered/deleted | append-only trigger (`audit_deny_mutation`) [R1]; CloudTrail-style hash chain / signed hourly digests as the strong version [4]; GCP: "log entries … are immutable" [7]; ASVS V16.4.2 [13] | trigger already exists **(high)**; no chain today — gap (§7) |
| **R2. Recompute-and-compare** — re-run `Check(principal, action, resource)` and get the same outcome | record `principal, action, resource, outcome, policy_version`; re-evaluation succeeds only while the policy state is unchanged — `policy_version` mismatch ⇒ **replay refused, not silently wrong** | OPA records `input`+`result`+`bundles.revision` for exactly this [1]; our `policy_version` pins catalog state [R5] |
| **R3. Point-in-time replay** — re-evaluate against the *historical* policy | needs retained old policy rows or snapshots; SpiceDB offers `at_exact_snapshot` via ZedToken (bounded by the GC window) [10]; Google Zanzibar's Zookie is the same idea | **not possible in Asmita today**: `policy_state` is a single mutable row and `036a` does not retain old catalog versions [R5] — Q9/Q10 |
| **R4. Stream replay** — re-deliver events without double-counting | `event_id` dedupe, outbox/inbox, `Nats-Msg-Id` = `event_id` | STRUCTURE rule 3 already [R9] |

**Recommended framing for `036e`:** R1 (append-only + `event_id`) and R2 (recorded inputs +
`policy_version` guard) are achievable now; R3 is explicitly out of scope unless the catalog
keeps versioned rows (open question — it changes what "replay safe" can be proven as in the
proof gate). Note that OPA's replay aid (`nd_builtin_cache`) exists because *non-deterministic
builtins* break re-evaluation [1] — our PDP is deterministic SQL evaluation, so R2 is materially
easier for us than for OPA.

## 7. Retention, PII, tamper-evidence

**Retention.** AU-11 makes retention an explicit, documented parameter [14]; ASVS V16.1.1
requires the logging inventory to record "for how long logs are kept" [13]; GDPR Art. 5(1)(e)
(storage limitation) and 5(1)(c) (data minimisation) require keeping identifiable data "no longer
than is necessary" [15] (text read via a mirror; EUR-Lex fetch failed — confidence high on the
text, medium on the citation form). **Conflict to resolve:** `audit_log` is append-only by
row-level trigger [R1] — `DELETE`/`UPDATE` raise. A retention job therefore cannot delete rows
as-is; the realistic mechanisms are partition-level operations (detach/drop a partition never
fires row triggers — *inference*, needs verification in the design) or an archive-then-… story.
This is a **schema-shape decision that is cheap now and expensive later** (retrofitting
partitioning onto a populated table) → Q10.

**PII.** The repo precedent is strong and should be extended, not reinvented: metadata-only
payloads (`013` §3.5), the `034b` scrub + live **PII canary** over slog/`audit_log`/outbox
[R7], and the `025` payload allowlist [R6]. External mirrors of the same instinct: OPA records
which JSON pointers it **erased/masked** on the event itself [1]; AuthZed stores `token_hash`
(SHA-256) instead of the token [9]; GCP redacts the principal's email for *failed read-only*
calls [7]; ASVS V16.2.5 forbids logging credentials and requires hashing/masking session tokens
[13]. Decision rows add two new PII-ish fields to police: `actor` (user id — pseudonymous, but
identifying in combination) and `resource_id` (may embed an email/username). The canary should
gain decision-row fixtures (Q11).

**Tamper-evidence.** Three tiers observed: (i) *row immutability* — our trigger [R1], GCP
immutable entries [7]; (ii) *chain integrity* — CloudTrail's SHA-256 file hashes + hourly
RSA-signed digests where "each digest file also contains the digital signature of the previous
digest file" [4]; (iii) *separation* — ASVS V16.4.3: ship logs "to a logically separate system
… if the application is breached, the logs are not compromised" [13]. We have (i) only; (ii) is a
possible M6.1 hardening; (iii) conflicts with same-DB audit and is best answered by an export
path (outbox/sink) later. AU-9 also wants *alerting* on unauthorized modification/deletion [14] —
nothing in the repo does that today (gap, M6 scope).

## 8. Volume & viewer index implications

**Precedent for when volume hurts:** GCP disabled Data Access audit logs by default "because they
can generate large volumes of data" (and warns they cost money) [7]; OPA rate-limits and drops
[1]; K8s buffers then drops [5]; AuthZed lets you switch whole methods off [9]. Every one of
these is a **class-level** control applied *before* the rows exist — none retro-filter.

**Estimated growth (inference, no traffic data in repo):** one row per gated request (§5.3a). At
600 B/row: 1 rps sustained ≈ 86 k rows/day ≈ 50 MB/day; 10 rps ≈ 500 MB/day; a bursty 100 rps
peak hour ≈ 216 M bytes/day worst case. The `025` viewer's keyset pagination (no `COUNT(*)`,
page 50) was designed for an append-only log that "grows without bound" [R6] — decision rows
accelerate that growth but do not invalidate the design.

**Index impact (verified):** the viewer's primary query is
`tenant_id = $1 AND occurred_at BETWEEN … ORDER BY occurred_at DESC`, served by
`ix_audit_log_tenant_occurred (tenant_id, occurred_at DESC)` plus the partial
`(tenant_id, corr_id)` incident index [R2]. Decision rows are ordinary `audit_log` rows, so
**both indexes serve them unchanged**. Additions worth costing in the design:

1. If the `outcome` column lands (Q6), consider `(tenant_id, outcome, occurred_at DESC)` for the
   viewer's allow/deny filter — only if filtering by outcome is a real `025` control (today the
   filter is by action token, which the existing index + filter covers).
2. Action-prefix filtering (`action LIKE 'authz.decision.%'`) has no index — acceptable while
   the tenant+time index bounds the scan; revisit with real numbers.
3. **Reader-side gaps are not M3.5's to fix but bound the proof:** `025` records that
   `audit.audit_log` has **no `SELECT` grant for `tenant_app` and no RLS policy** (migration
   `000002` grants INSERT only) — owned by M5.1/audit-module, noted so the design doesn't assume
   the viewer can already read decision rows [R6].

**Sampling decision (carried to §9):** ASVS L3 requires *all* decisions [13] and the M3.5
*Done when* names both allow and deny [R6] — so the default is **no sampling**, with an
OPA-style class-level drop rule documented as the future escape hatch (and explicitly flagged as
an ASVS L3 regression if ever used for allows).

## 9. Synthesis: options for Asmita

Three options (the brief's framing), each with mechanics, trade-offs, evidence, and a verdict.
All three assume the **compliance-grade field set of §4.2** and the **token pair**
`authz.decision.{allow,deny}` (finalized here, `036` §8 Q-U3(b)) [R6].

### Option A — audit inside `Check` (audit-at-PDP)

**Mechanics.** After the `Decision` is computed (miss *and* hit), `Check` writes one
audit-only row. Plumbing exists: `catalog.Store` already holds the `AuditRecorder` [R10], but the
recorder is tx-bound [R10], so this needs either a small self-contained write entry point or a
dedicated tx per decision.

- **Pros.** One choke point covers *every* `Check` caller — the PEP today, M3.4's in-process
  visibility checks, any future CLI/job. `reason` + `policy_version` are native (no threading).
  No gateway change. Matches OPA's "log at the decision service" shape [1].
- **Cons.** (i) It reverses a decision the design already made — `036b` B7 keeps the
  `AuditRecorder` out of the PDP by indirection [R3]; (ii) it puts a **write on the read path**
  (including cache hits) inside the PEP's 200 ms budget; (iii) it **misses PEP-level denials that
  never become a `Decision`** — `pep_unavailable`, principal-resolution failure, PEP timeout
  (`036c` maps these to 403 itself) [R4] — so a second write site at the PEP is still required,
  i.e. two sites instead of one; (iv) no route classification ("where", AU-3) without extra
  threading [14]; (v) an audit failure inside `Check` couples logging availability to the
  deny-closed authorization path.
- **Evidence.** OPA logs at the PDP but **asynchronously with drop knobs** [1]; no source
  documents a synchronous in-tx write inside a Check API (§2.2 F2.4).
- **Verdict:** workable, but strictly dominated — it adds a second write site (for PEP-level
  denials) while inheriting B7 reversal + read-path writes.

### Option B — audit at the PEP (enforcement point) — **recommended**

**Mechanics.** A narrow `DecisionAuditor` seam (wired by `cmd/asmita`, like `wireAuthzChecker`)
writes exactly one audit-only row per gate outcome — allow, `Decision` deny, *and* error-path
deny — before the PEP returns. The gateway gains no SQL: it consumes a contract interface
(consumer-defined, STRUCTURE-legal) [R9][R10].

- **Pros.** (i) **Enforcement truth** — one row per request the user actually got, which is what
  `025`'s incident review asks for [R6]; (ii) native `corr_id`/`op_id`/route/401-vs-403 context —
  the gateway owns correlation [R9]; (iii) **catches every denial, including the ones that never
  reach a `Decision`** [R4]; (iv) leaves `036b`'s B7 purity untouched [R3]; (v) one write site for
  all HTTP traffic (today, all traffic); (vi) this is precisely the pattern SpiceDB documents —
  "wrapping [the PDP] into another service that acts as the single access point … and thus can
  audit all access" [8] — with K8s/Envoy showing enforcement-point recording as the norm [5][12].
- **Cons.** (i) Non-HTTP `Check` callers are not audited — mitigated by an explicit rule (Q8):
  *every enforcement point must call the auditor*; (ii) the gateway module gains a dependency
  wired through `cmd` (it has none today) [R11]; (iii) any future second PEP must remember to
  audit — mitigated by putting the call in the shared router constructor `036c` already uses
  (`NewRouter`) [R11] so it is structurally hard to skip.
- **Evidence:** §2.1 rows for SpiceDB/K8s/Envoy [8][5][12]; repo facts §5.2.
- **Verdict:** **recommended.**

### Option C — async outbox/buffered writer

**Mechanics.** The PEP/Check appends to a buffer (in-process channel or staging table); a
background flusher inserts in batches with idempotent `event_id` dedupe.

- **Pros.** Near-zero decision-path latency; batch throughput with real precedent (OPA gzip
  batches [1]; AuthZed 1 s window / ≤10 k batch [9]; K8s batch mode [5]); the right long-term
  shape if allow-volume explodes.
- **Cons.** (i) **A crash window loses rows** — directly at odds with a proof gate that says
  *every* decision audited; K8s accepts exactly this (buffer 10 k then **drop**) [5]; (ii) new
  machinery (buffer, flusher, retry, tests) against the minimal-diff/small-libs rules [R9];
  (iii) there is no business write to join, so STRUCTURE rule 3's atomicity buys nothing [R9];
  (iv) lag between decision and viewer visibility complicates demo/test assertions.
- **Verdict:** **defer** — but build Option B behind an auditor seam so the *write
  implementation* can be swapped to buffered/batched later (M6.3 numbers) without changing rows,
  fields, or the viewer.

### Cross-cutting: all-denies vs all-decisions

| Stance | Supporting evidence | Against |
|---|---|---|
| **All denies only** (cheapest) | ASVS V16.3.2 baseline: "failed authorization attempts are logged" [13] | M3.5 *Done when* literally requires "audit shows **allow/deny**" and `025` drew **both** tokens [R6]; deny-only cannot show "was this request allowed?" |
| **All decisions** (recommended) | ASVS V16.3.2 **L3**: "logging all authorization decisions, including logging when sensitive data is accessed (without logging the sensitive data itself)" [13]; milestone wording [R6] | volume = 1 row/gated request (§8) — acceptable at current scale |
| **Sampled / allows dropped under load** | GCP turns a whole high-volume class off by default [7]; OPA `drop` rules drop allows by example [1] | silently regresses ASVS L3; breaks per-request review; must be an explicit, documented, class-level switch — never a silent knob |

**Recommendation (one line):** **Option B + all-decisions + no sampling now**, one synchronous
audit-only row per enforcement outcome, written through a `DecisionAuditor` seam, with the write
implementation swappable to buffered batching later, `outcome` adopted as a real column (Q6), and
replay proven as R1+R2 (append-only + recompute with `policy_version` guard), R3 explicitly out
of scope unless the catalog retains version history.

## 10. Open questions for the design grill

Each carries a recommended answer (codebase-first; the user decides).

1. **Q1 — Placement.** Option A or B? → **B** (§9: single write site, catches PEP-level
   denials, leaves B7 intact).
2. **Q2 — Scope of rows.** All decisions vs denies-only vs sampled? → **all decisions, no
   sampling** (ASVS L3 + the milestone's own allow/deny wording) [13][R6]; document an
   OPA-style class-level drop rule as the future escape hatch, flagged as an L3 regression.
3. **Q3 — Cache hits.** One row per enforcement event even on a 30 s cache hit? → **yes**
   (§5.3a); do **not** add a `cache_hit` field to `Decision` in v1 (contract change for marginal
   value) — revisit only if M6.3 numbers hurt.
4. **Q4 — Error-path denials.** Audit PEP timeout / `pep_unavailable` / principal-resolution
   failure as `outcome=deny` rows? → **yes**, coarse static reasons (`pdp_timeout`,
   `pep_unavailable`, `principal_unresolved`); otherwise the deny trail has holes exactly where
   an incident starts [R4].
5. **Q5 — Write-failure mode.** If the audit insert fails: continue + alert, or fail the request
   (K8s `blocking-strict` [5])? → **continue + `slog.Error` + metric**, so an audit outage never
   becomes a total authorization outage; record the accepted gap semantics in the design (this is
   a genuine user call — compliance teams sometimes prefer strict).
6. **Q6 — `outcome` column.** Adopt `025` Q2 option B (`outcome NOT NULL` + backfill derived by
   the S1 rule) as the reserved "M3.5 upgrade"? → **yes** — it is the named upgrade, it is
   indexable, and doing it later means a second backfill over a much larger table [R6].
7. **Q7 — Tokens + S1.** Finalize `authz.decision.allow` / `authz.decision.deny` and **verify
   `025` §3's S1 derivation maps `allow`→Success and `deny`→Denied** (or set
   `payload.outcome` per §4 rule (b))? → finalize the names; run the S1 mapping check as a design
   assertion (F3 flagged this as a cross-task commitment) [R6].
8. **Q8 — Which `Check` callers must audit.** → rule: **every enforcement point** (anything that
   gates a request *or* a field's visibility) calls the auditor; internal probes/warmups do not.
   Concretely: PEP (Option B) + M3.4's attribute-redaction decisions when they land — decide now
   so `036d` inherits the rule.
9. **Q9 — Auditor plumbing.** `AuditRecorder` is tx-bound ("never opens its own connection")
   [R10], but the gateway has no tx/pool [R11] → add a self-contained entry point (e.g.
   `RecordDecision(ctx, Entry) error` that begins its own short tx) vs passing a pool into the
   gateway? → **self-contained entry point in `audit/contract`**, keeping SQL in the audit module
   (one owner per store) [R9].
10. **Q10 — Retention vs append-only (schema shape, cheap now / expensive later).** The
    trigger blocks `DELETE` [R1]; GDPR storage limitation + AU-11 require eventual retention
    limits [15][14] → partition-based retention (drop/detach never fires row triggers — verify)
    must start with the first rows if chosen → **decide the mechanism in `036e`** even if the
    job itself is deferred to M6.1; retrofitting partitioning onto a populated `audit_log` is
    the expensive path.
11. **Q11 — PII canary.** Extend `034b`'s canary with decision-row fixtures (`actor`,
    `resource_id` may embed an email/username)? → **yes** (§7).
12. **Q12 — Replay definition.** Which of R1–R4 does the *Done when* prove? → **R1 + R2**
    (append-only + recompute-guarded by `policy_version`); state explicitly that R3
    point-in-time replay is out of scope unless the catalog retains historical versions [R5].
13. **Q13 — Actor.** `036c` Q8 defers the real actor to M3.5 [R4] → decision rows must carry the
    **resolved principal**, not the literal `"admin"` placeholder [R7]; confirm this is in M3.5's
    scope (it changes `actor` for *new* rows only).
14. **Q14 — Events or audit-only?** `036b` I4 reserves `authz.v1.*` and ships "no events" [R3] →
    decision rows are **audit-only** (no outbox) in v1; if M5.3 webhooks later need decision
    events, that is a separate emission design, not a retrofit of these rows.

### Gaps & confidence (what would change the conclusion)

- **High confidence:** AuthZEN's zero logging obligations [2]; OPA's field/drop/requeue model
  [1]; ASVS V16.3.2's two-tier rule [13]; NIST AU-3 elements [14]; K8s batching/strict modes
  [5]; GCP default-off volume control [7]; SpiceDB's no-audit + wrapper recommendation [8]; all
  repo facts (read directly).
- **Medium:** Keycloak's lack of a decision event type (doc lists, not code) [6]; OpenFGA's lack
  of decision logging (docs search, not exhaustive) [11]; GDPR text via mirror (EUR-Lex fetch
  failed) [15]; "no synchronous in-tx PDP audit anywhere" is a *negative* claim over the systems
  surveyed — more systems could exist (e.g. commercial PDPs).
- **Not researched (would not change the recommendation):** whether AWS VP `IsAuthorized` calls
  land in CloudTrail (landscape detail only); exact per-row byte sizes and real Asmita traffic
  (§8 math is explicitly inferred); partition-drop-doesn't-fire-row-triggers needs a design-time
  verification.

## Citations

**Web sources** (all fetched 2026-12-14; primary = vendor/spec/standards documentation):

1. Open Policy Agent docs — *Decision Logs*. https://www.openpolicyagent.org/docs/latest/management-decision-logs/ (primary, CNCF project docs)
2. OpenID Foundation / AuthZEN — *Authorization API 1.0*, Gazitt, Brossard, Tulshibagwale (eds.), published 2026-12-03. https://github.com/openid/authzen (spec source `api/authorization-api-1_0.md`; rendered https://openid.github.io/authzen/) (primary, standards-track spec)
3. AWS — *Verified Permissions API Reference: IsAuthorized*. https://docs.aws.amazon.com/verifiedpermissions/latest/apireference/API_IsAuthorized.html (primary, vendor API reference)
4. AWS — *Validating CloudTrail log file integrity*. https://docs.aws.amazon.com/awscloudtrail/latest/userguide/cloudtrail-log-file-validation-intro.html (primary, vendor docs)
5. Kubernetes — *Auditing*. https://kubernetes.io/docs/tasks/debug/debug-cluster/audit/ (primary, project docs)
6. Keycloak — *Server Administration Guide* v26.8.2, "Configuring auditing to track events" / "Event types" / "Auditing admin events". https://www.keycloak.org/docs/latest/server_admin/ (primary, vendor docs)
7. Google Cloud — *Cloud Audit Logs*. https://cloud.google.com/logging/docs/audit (primary, vendor docs)
8. AuthZed — *SpiceDB Docs: Access Control Audit*. https://authzed.com/docs/spicedb/modeling/access-control-audit (primary, vendor docs)
9. AuthZed — *Managed SpiceDB: Audit Logging*. https://authzed.com/docs/authzed/concepts/audit-logging (primary, vendor docs)
10. AuthZed — *SpiceDB Docs: Consistency (ZedTokens)*. https://authzed.com/docs/spicedb/concepts/consistency (primary, vendor docs)
11. OpenFGA (CNCF) — *Documentation index / Introduction* and *Industries: Healthcare (compliance posture, Read Changes)*. https://openfga.dev/docs (primary, project docs)
12. Envoy Proxy — *External Authorization filter*. https://www.envoyproxy.io/docs/envoy/latest/configuration/http/http_filters/ext_authz_filter (primary, project docs)
13. OWASP — *Application Security Verification Standard 5.0.0* (May 2025), requirements CSV (V16 Security Logging and Error Handling; V8 Authorization). https://github.com/OWASP/ASVS/raw/v5.0.0/5.0/docs_en/OWASP_Application_Security_Verification_Standard_5.0.0_en.csv (primary, standard)
14. NIST — *SP 800-53 Rev. 5* control catalog (AU-2, AU-3, AU-9, AU-11), OSCAL JSON. https://github.com/usnistgov/oscal-content (file `nist.gov/SP800-53/rev5/json/NIST_SP-800-53_rev5_catalog-min.json`) (primary, standard)
15. *Regulation (EU) 2016/679 (GDPR)* Art. 5(1)(c)/(e). Text read at https://gdpr-info.eu/art-5-gdpr/ (unofficial mirror of CELEX 32016R0679; the official https://eur-lex.europa.eu/eli/reg/2016/679/eng did not return content to the fetcher — cite the EUR-Lex URL in the design doc, text verified via mirror).

**Repo sources** (read 2026-12-14):

- **R1** `modules/audit/migrations/000001_audit_schema.up.sql` — `audit_log` columns + `audit_deny_mutation` append-only trigger (lines 5–16, 66–77).
- **R2** `modules/audit/migrations/000003_audit_index.up.sql` — viewer indexes `ix_audit_log_tenant_occurred`, `ix_audit_log_tenant_corr`.
- **R3** `docs/designs/M3-authorization/036b-check-seam-pdp.md` — `Decision`/`Reason` contract (§3.2), cache (§3.6–§3.8), B7 / `CheckerDeps.Audit`, `Store` seam.
- **R4** `docs/designs/M3-authorization/036c-gateway-pep.md` — PEP gate order, deny slog, allow-no-log, `authz.decision.*` deferral (§7), Q8 actor deferral.
- **R5** `docs/designs/M3-authorization/036a-*.md` — `policy_state` bump semantics (Q5a) and catalog mutation tx.
- **R6** `docs/designs/UX-design/025-audit-and-states.md` (S1 row contract, payload allowlist, Q2 outcome-column options, F3 writer rule, token table), `025b-*`, and `docs/designs/M3-authorization/036-authorization.md` §8 Q-U3(b) + M3.5 row (`authz.decision.{allow,deny}`).
- **R7** `034b` design + `cmd/asmita/pii_canary_integration_test.go` — metadata-only payloads, log scrub, PII canary; actor placeholder.
- **R8** `docs/decisions/006-*.md` (ADR 006) — "Decision logging is ours to build (M3.5)".
- **R9** `docs/STRUCTURE.md` §2 rules 3/4/6/7 (one-tx audit+outbox, tenant+region, small-libs, deny-closed) and the correlation-ownership rule.
- **R10** `modules/audit/contract/entry.go` + `modules/audit/contract/recorder.go` — `Entry` shape; `AuditRecorder.RecordAudit(ctx, tx, Entry)` (caller-owned tx, D006 §4).
- **R11** `modules/gateway/gateway.go` — `NewRouter(log, checks, pepCfg, routes...)`, no DB dependency.
