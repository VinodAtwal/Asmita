# 036d — Attribute-level visibility (M3.4)

- **Status**: `APPROVED` — user decision 2026-12-15 (grills: Round 1 self-grill + Round 2
  independent `design-critic`, both APPROVED WITH CHANGES → all findings applied → re-grills
  clean; §8 Q1/Q2/Q4 all at recommended options, Q3 delegates to `036e` Q7)
- **Task**: M3.4 (`MILESTONES.md` row 3.4, GH #89) — *Depends*: M3.2 ✓ (`036b` `APPROVED` +
  `[x]`; the admin routes sit behind the M3.3/`036c` PEP ✓) · M1.3 ✓ (`010` `APPROVED` + `[x]`)
  → *Done when*: **an unauthorized caller gets the redacted/excluded attribute; the authorized
  caller sees it**
- **Umbrella**: [`036-authorization.md`](036-authorization.md) (SD1–SD7; the M3.4 row in §6) ·
  **ADR**: [`006-authzen-check-seam.md`](../../decisions/006-authzen-check-seam.md)
- **Research**: [`2026-12-14-technical-attribute-visibility.md`](../../research/2026-12-14-technical-attribute-visibility.md)
  (this design's evidence: upstream practice, redaction semantics, enforcement-point options,
  policy-model fit, test strategy, grill questions Q1–Q11)
- **Sub-design of**: `036` (split decided before grilling, per AGENTS — the critic reviews this
  doc, not a monolith)
- **Companion design**: [`036e-decision-audit.md`](036e-decision-audit.md) (M3.5 — drafted in
  the same pass; §8 Q2 below consumes its seam, so the recommended build order is `036e` first
  — `036e` §8 Q7)

## 0. Why

### 0.1 Problem statement

The attribute schema already **declares** per-attribute visibility — `010` defines
`readable_by: self | admin | none` (defaulting to `writable_by`, which defaults to `admin`) as
the read-side half of the trust split, and explicitly deferred "redaction/visibility at M3.4".
The **self-service half is enforced**: `users.Service.Fields` and `Account` project stored bags
onto `readable_by == self` (`readmodel.go:26-30`, `selfReadableBag`), and undeclared keys are
dropped there. The **admin half is not**: the admin API renders both bags **raw** through
`userDTO` at six sites (`internal/httpapi/users.go:41,79,107,191,207,217`) — so any caller that
passes the object-level `user.read` gate sees *everything stored*, including attributes the
schema marks `readable_by=self` (meant only for the subject), attributes marked `none` (meant
for nobody), and keys the schema no longer declares. The `010` vocabulary's admin context is
unenforced, and the M3.4 *Done when* has no implementation to test.

### 0.2 Value

- **Completes the two-gate model**: the PEP (`036c`) is gate 1 (object-level: *may you read
  users*), this design is gate 2 (field-level: *which attributes of this user*). Together they
  make "authorized sees it, unauthorized gets redacted" true at both granularities.
- **Makes the M3.4 *Done when* demonstrable** — a paired differential: the same stored user,
  one attribute visible to the admin caller and not the self caller, another the exact reverse.
- **Hands M5.1 a correct console** — the admin console renders the same admin API, so the
  projection lands once, at the boundary, and every future consumer inherits it.
- **Data-minimization posture** (research §6): GDPR Art 5(1)(c)/Art 25 "accessibility and
  accuracy" and NIST 800-63-4's attribute-minimization are served by rendering only what the
  schema declares admin-visible — the schema becomes the single authority for read visibility
  on both sides of the fence.

### 0.3 Criticality & priority

**High** for privacy correctness. Blast radius *if absent*: every admin/API caller over-exposes
self-only and none attributes — the exact leak `010` declared the vocabulary to prevent, and a
compliance finding waiting to happen (research §6: field-level over-exposure is the classic
Art 5(1)(c) violation). Blast radius *if wrong*: admins lose visibility they need, or the
projection leaks on one path while blocking another — so the rule must be deny-closed and proven
in both directions. **Task M3.4 (GH #89)** — *Depends*: M3.2 ✓, M1.3 ✓ → *Done when*:
**unauthorized caller gets redacted/excluded attribute; authorized sees it**. Priority: pairs
with M3.5 (`036e`, GH #90); recommended as the **second** build (`036e` §8 Q7) so its optional
redaction audit (§8 Q2) reuses the `DecisionAuditor` seam instead of inventing a second write
path.

## 1. Scope

**In:**

1. **Admin-path projection** at the directory read boundary — the six `userDTO` sites render
   only schema-declared `readable_by == admin` keys in `user_metadata`/`app_metadata`; core
   columns untouched; withheld keys omitted (§3.1–§3.4).
2. **Deny-closed degradation rules** — no active schema ⇒ empty bags; undeclared stored keys
   dropped; schema faults ⇒ error, never exposure (§3.3).
3. **Redaction audit rows** (recommended, §8 Q2) — one metadata-only `user.read` row per
   rendered user whose bags had ≥1 key withheld, via `036e`'s `DecisionAuditor` (§3.5).
4. **Tests** — visibility matrix, the paired differential (the *Done-when*), canaries,
   deny-closed cases, oracle/no-signal probe, write-path regression probe (§4).

**Out:**

- **The self-service path** — already enforced (`Fields`/`Account`/`selfReadableBag`);
  regression-tested here, not re-implemented.
- **OIDC userinfo / ID-token claims** — there is **nothing to redact today**: `authn`'s
  `contract.UserInfo` (`modules/authn/contract/userclaims.go:9`) is
  `{Subject, Email, EmailVerified, Name}` only and `authn`'s `Deps.Claims` still serves
  `stubClaims` (`opstorage/storage.go:101`, `claims.go:16`) — no bag claims ever cross the OIDC
  boundary. The *whole-claim withholding* rule for when bags become claims is recorded, not
  built (§3.6).
- **SCIM (`M4.2`) and CSV export (`M5.1`)** — no filter/sort parameters exist on any directory
  endpoint today (verified: `pagination(r)` is the only query surface), so there is no
  filter-oracle to close yet; the caller-visible-attributes rule binds when filters arrive
  (§3.6).
- **Write-path changes** — none in this task; the probe test pins today's behavior only (§4 I5).
  The enforcement map, stated honestly: the **self** path enforces `writable_by` through the
  descriptor `ReadOnly` flag (`users/readmodel.go:41` → `authn/internal/flows/register.go:769-771`);
  the **admin** path enforces **no** `writable_by` check at all — `Schema.ValidateBag` takes no
  principal (`attributeschema/validate.go:30`) — so `writable_by:none` ("not settable by
  anyone", `010:187`) is writable by an admin today. That is a pre-existing M1.3 gap on the
  *write* path, out of scope for this read-path task; §8 Q4 decides its disposition.
- **New migration, new env, new dependency, new contract DTO** — none: the response *shape*
  (`contract.User`) is unchanged; only which bag keys appear.
- **Options B and C of the research (per-field PDP checks; `AttributeProjector` SPI)** — not
  built; C's seam is recorded for a future third use (§3.6).

## 2. Inherited constraints

| # | Constraint | Source |
|---|---|---|
| C1 | `readable_by ∈ {self, admin, none}` (compile-enforced); defaults: `writable_by`→`admin`, `readable_by`→`writable_by`. The enum is single-valued — a context is either the subject's or the admin's, never both. | `010` §3.2 |
| C2 | **Trust split (D-E4)**: the self path never returns `app_metadata` at all (`AccountProfile` carries none) — the admin projection is the only reader of the admin bag. | `010` §3.2, `032ea` D-E4 |
| C3 | **Self-path precedent**: `readable_by == self` is already the gate for returning a descriptor/value at all (`readmodel.go:26-30`); `ErrNoActiveSchema` ⇒ empty bags (deny-closed carve-out). This design mirrors both on the admin side. | `010` §3.5 F4, `032ea` |
| C4 | **Gate 1 already runs**: every admin route classifies with a permission and passes the PEP (`036c` route table: `user.read` etc.). This design is gate 2 only — it never re-checks permissions. | `036c` §3.3 |
| C5 | **`025` audit contract** (if §8 Q2(a)): metadata-only payload, S1 outcome (payload override), and the payload allowlist — `withheld` must be deliberately added there ("a key starts rendering only when it is added", `025` §4). | `025` §3/§4 |
| C6 | **`sensitive` is not a visibility gate**: it marks PII for never-log/no-signal duties; `readable_by` alone decides read visibility (research §5/§10: no new class). | `010` §3.2, research Q3 |
| C7 | **No schema/env/dep changes**; `contract.User` JSON shape unchanged (keys may be absent — absence is the redaction). | rule 6 |
| C8 | **PII**: redaction rows carry attribute *names* and the subject id only — never values. | rule 7; `034b` canary discipline |

## 3. Design

### 3.1 The projection rule (verbatim)

For each user rendered on an **admin API response** (list, get, and the create/update/delete
bodies — a response must equal what a subsequent GET would return):

1. `user_metadata` renders `{k: v}` for keys `k` such that: `k` is **declared in the tenant's
   active schema**, `schema[k].bag == user_metadata`, and `schema[k].readable_by == admin`.
2. `app_metadata` renders by the same rule with `bag == app_metadata`.
3. **Core columns pass through untouched**: `id`, `email`, `name`, `status`, timestamps — the
   identity line is never subject to attribute visibility (OIDC's "sub always returned"
   precedent; `010` treats fixed columns as outside the bag vocabulary).
4. **Withheld keys are omitted** — no `null` placeholders, no `_set`/presence keys, no length or
   ordering signals that reveal a withheld name exists (research §7 oracle probes; no
   existence signals in v1 — research Q2).
5. **Deny-closed degradation**: no active schema ⇒ both bags render `{}` (the self-path
   carve-out, C3). A schema **read or compile fault** propagates as an error (HTTP 500) — the
   same way the self-path treats non-"no-schema" schema errors — so a fault withholds by
   failing, never by exposing (both branches deny-closed).

Under §8 Q1(a) (recommended) the admin context renders **only** `readable_by == admin` keys;
`self` and `none` are hidden from admins exactly as `admin`/`none` are already hidden from the
self path — the two contexts are symmetric.

### 3.2 Where it lives — `modules/directory/internal/httpapi/visibility.go` (new file)

The projection is an **HTTP-response concern at the boundary the rule governs** (the admin API),
next to `userDTO`, using deps the handler already has (`Schema`, `Log`) — no new seam, no new
contract surface (rule 10: the `AttributeProjector` SPI is recorded in §3.6 for a third use).

```go
// projection is the compiled admin-read visibility rule (036d §3.1): the
// declared attribute names an admin API response may render, per bag.
type projection struct {
	userMeta map[string]struct{}
	appMeta  map[string]struct{}
}

// adminProjection compiles the tenant's active schema ONCE per request (the
// list endpoint must not compile per row). Returns (nil, nil) when no schema
// has been published yet — the deny-closed empty projection (§3.1 rule 5, the
// self-path carve-out). A read or compile fault returns (nil, err): callers
// propagate it (500) — a fault withholds by failing, never by exposing.
func (h *handler) adminProjection(ctx context.Context, tx pgx.Tx) (*projection, error) {
	row, ok, err := h.deps.Schema.GetActiveTx(ctx, tx, h.cfg.TenantID)
	if err != nil {
		return nil, fmt.Errorf("directory: read active schema: %w", err)
	}
	if !ok { // no schema published — deny-closed empty bags
		return nil, nil
	}
	schema, _, err := attributeschema.Compile(row.Spec, h.deps.Log)
	if err != nil {
		return nil, fmt.Errorf("directory: compile active schema: %w", err)
	}
	p := &projection{
		userMeta: make(map[string]struct{}),
		appMeta:  make(map[string]struct{}),
	}
	for _, a := range schema.Attributes {
		if a.ReadableBy != attributeschema.PrincipalAdmin {
			continue // self / none never render on the admin path (Q1(a))
		}
		if a.Bag == attributeschema.BagUserMetadata {
			p.userMeta[a.Name] = struct{}{}
		} else {
			p.appMeta[a.Name] = struct{}{}
		}
	}
	return p, nil
}

// apply filters u's bags onto the projection and reports the withheld
// attribute names (sorted, deduped across bags; nil when nothing was withheld
// — that nil IS the redaction-audit trigger, §3.5). Core columns pass through.
// A nil projection (no active schema) renders both bags empty (§3.1 rule 5).
// An unparseable stored bag renders empty too (deny-closed) — jsonb columns
// are valid by construction; this is belt, not branch. apply takes and returns
// a store.UserRow VALUE: the filtered bags never flow back into any store call
// (the idempotency wrapper stores the marshalled response bytes, not the row —
// idempotency.go:82-87; replay :65-74).
func (p *projection) apply(u store.UserRow) (store.UserRow, []string) {
	var userAllowed, appAllowed map[string]struct{}
	if p != nil {
		userAllowed, appAllowed = p.userMeta, p.appMeta
	}
	withheld := map[string]struct{}{}
	u.UserMetadata = filterBag(u.UserMetadata, userAllowed, withheld)
	u.AppMetadata = filterBag(u.AppMetadata, appAllowed, withheld)
	if len(withheld) == 0 {
		return u, nil
	}
	names := make([]string, 0, len(withheld))
	for n := range withheld {
		names = append(names, n)
	}
	sort.Strings(names)
	return u, names
}

// renderUserDeferred is the one call every userDTO site makes (§3.3): project
// the row for the response, then the pure DTO — and hand the redaction audit
// back as a post-commit hook (nil when nothing was withheld or Deps.Decider is
// nil). Mutation cores return it as handlerFunc's third result so it fires only
// after tx.Commit succeeds (idempotency.go:91-99): a rolled-back or failed
// mutation never leaves an orphan user.read row naming a user that was never
// written.
func (h *handler) renderUserDeferred(proj *projection, u store.UserRow) (contract.User, func(context.Context)) {
	row, withheld := proj.apply(u)
	if len(withheld) == 0 || h.deps.Decider == nil {
		return userDTO(row), nil
	}
	return userDTO(row), func(ctx context.Context) { h.auditRedaction(ctx, row, withheld) }
}

// renderUser = renderUserDeferred + INLINE fire, for READ handlers (getUser,
// listUsers): their tx never commits (defer tx.Rollback), so the audit fires
// here, self-contained (RecordDecision opens its own connection — 036e §3.1).
func (h *handler) renderUser(ctx context.Context, proj *projection, u store.UserRow) contract.User {
	body, post := h.renderUserDeferred(proj, u)
	if post != nil {
		post(ctx)
	}
	return body
}
```

- `filterBag(raw json.RawMessage, allowed map[string]struct{}, withheld map[string]struct{}) json.RawMessage`
  — unmarshal to `map[string]json.RawMessage`, record every dropped key into `withheld` (a key
  present in the bag but not in `allowed` — declared but not admin-readable, or undeclared),
  keep only allowed keys, re-marshal. **Order**: a Go map marshals with **sorted keys** (the
  `encoding/json` guarantee) — output is deterministic and byte-stable across renders, matching
  the self path's own map round-trip (`users/readmodel.go:232-242`); stored order is not
  recoverable through a map and is not claimed. Empty/nil `allowed` ⇒ `{}` (everything
  withheld); nil/empty/unparseable input ⇒ `{}` with nothing enumerable to report (a NULL
  column scans to a nil `json.RawMessage` and has no keys to report — belt; jsonb is valid by
  construction).
- Uses `attributeschema.Compile(spec, log)` — the exact call `publishSchema` already makes
  (`schema.go:26`); `GetActiveTx` on the request's tx keeps the read snapshot-consistent with
  the rows it projects (D008 §3).
- Cost: one schema read + compile **per request** (not per row); the list handler hoists it
  above the loop. No cache — schema publishes are rare and a cache would need invalidation
  plumbing for a sub-millisecond read (rule 6; revisit only if profiling says otherwise).

### 3.3 Call sites — `modules/directory/internal/httpapi/users.go` (six `userDTO` sites)

Every site loads the projection once and applies it before the DTO:

| Site | Handler | Change | Redaction audit fires |
| --- | --- | --- | --- |
| `:41` | `createUser` | `body, post := h.renderUserDeferred(proj, created)`; return `post` as the core's third result | **post-commit** |
| `:79` | `listUsers` | load `proj` once before the loop; `h.renderUser(ctx, proj, u)` per row | inline |
| `:107` | `getUser` | `h.renderUser(ctx, proj, u)` | inline |
| `:191` | `updateUser` | `renderUserDeferred` + `post` | **post-commit** |
| `:207`, `:217` | `deleteUser` (idempotent + real) | `renderUserDeferred` + `post` | **post-commit** |

- The three mutation cores currently return `nil` as their `handlerFunc` post hook (`users.go:41`
  etc. — `idempotency.go:24`); they now return the audit hook. The wrapper runs it after a
  successful commit and **before** the response write (`idempotency.go:91-100`), so its 100 ms
  bound adds to mutation latency — the same bounded-insert posture as the PEP (`036e` §3.4).
  A replay never reaches the core (`:65-74`) ⇒ no hook, no row (§3.5).
- `proj` is loaded with `h.adminProjection(ctx, tx)` **immediately before the response body is
  built** in each handler (one load per request; the list handler hoists it above the loop).
- `userDTO` stays a **pure function** (`support.go:129`) — `renderUser`/`renderUserDeferred`
  compose project → (audit) → DTO, so every DTO site is covered without changing the DTO's
  shape.
- On `adminProjection` error the handler returns its normal 500 (`h.serverError`/`err` return) —
  rule 5 of §3.1; on `(nil, nil)` the bags simply render `{}`.
- Mutation responses are included deliberately: the body of `POST/PUT/DELETE` must equal what a
  subsequent GET returns (otherwise the response itself would be the leak). Because the redacted
  DTO is what `idempotency.Finish` marshals and stores (`idempotency.go:82-87`), an idempotent
  replay returns the same stored (already-redacted) body (`:65-74`) — no bypass.

### 3.4 What is explicitly *not* filtered

- **Self-service**: `Fields`, `Account`, registration prefill, B2 profile — already project
  `readable_by == self` (C3); unchanged, regression-tested (§4 I1's other direction).
- **Fixed columns** (§3.1 rule 3): `email`/`name`/`status`/`id` are bag-independent.
- **Schema/config/other DTOs**: `attribute-schema`, `tenant-config`, groups, memberships carry
  no attribute bags — only `contract.User` is in scope.

### 3.5 Redaction audit — `Deps.Decider` (recommended, §8 Q2(a))

If Q2(a) is chosen, the directory handler gains one dependency and one fire point:

```go
// Deps addition (handler.go) — same *audit.Store object as Audit; nil ⇒ skip
// (identical contract to the PEP's Auditor, 036e §3.1).
Decider auditcontract.DecisionAuditor
```

Fired **per rendered user whose bags had ≥1 key withheld**, from the hook `renderUserDeferred`
returns (§3.2): **inline** for read handlers (`renderUser`), **post-commit** for mutation cores
(the `post` hook, `idempotency.go:91-99`). An **idempotent replay writes no row** — the replay
path returns the stored bytes without ever running the core (`idempotency.go:65-74`), so no
user is read, rendered, or audited; the trail covers exactly the responses this handler
produced:

```go
// auditRedaction records one user.read row when anything was withheld.
// No-op when withheld is nil or Deps.Decider is nil. Bounded insert, log and
// continue on failure (036e §3.4 posture): evidence, never an availability lever.
func (h *handler) auditRedaction(ctx context.Context, row store.UserRow, withheld []string) {
	if len(withheld) == 0 || h.deps.Decider == nil {
		return
	}
	actor := "admin" // ungated/test paths keep the literal
	if p, ok := gwycontract.PrincipalFrom(ctx); ok && p.Subject != "" {
		actor = p.Subject
	}
	payload, err := json.Marshal(map[string]any{
		"resource_type": "user",
		"resource_id":   row.ID.String(),
		"outcome":       "denied",
		"withheld":      withheld,
	})
	if err != nil {
		return // unreachable for strings/[]string — belt
	}
	// decisionAuditTimeout = 100ms, declared locally in httpapi (the gateway's
	// const is unexported — directory mirrors the value, 036e §3.4).
	actx, cancel := context.WithTimeout(ctx, decisionAuditTimeout)
	defer cancel()
	if err := h.deps.Decider.RecordDecision(actx, auditcontract.Entry{
		Source: "directory.httpapi", Entity: row.ID.String(), Action: "user.read",
		Actor: actor, CorrID: gwycontract.RequestID(ctx), OpID: gwycontract.OpID(ctx),
		TenantID: h.cfg.TenantID, Region: h.cfg.Region, Payload: payload,
	}); err != nil {
		h.deps.Log.Error("directory: redaction audit failed",
			"corr_id", gwycontract.RequestID(ctx), "err", err)
	}
}
```

| `Entry` field | Value |
| --- | --- |
| `Action` | `user.read` (new token — `025` §4 gains the row, §5) |
| `Entity` / `payload.resource_id` | the user's subject id |
| `Actor` | `gwycontract.PrincipalFrom(ctx)` subject; fallback `"admin"` (ungated/test paths) |
| `Source` | `"directory.httpapi"` |
| `TenantID`/`Region`, `CorrID`/`OpID` | handler cfg / ctx (existing helpers) |
| `Payload` | `{"resource_type":"user","resource_id":"<subject>","outcome":"denied","withheld":["<attr names>"]}` |

- `payload.outcome = "denied"` is the **S1 override** (rule 1): the row's evidence is the
  *withholding*, so it surfaces under Denied where an auditor looks for field-level denials;
  `withheld` carries names only (C8) and is added to the `025` allowlist same-change (§5).
- The insert is **self-contained** (`RecordDecision`, `036e` §3.1–§3.2) — deliberately *not*
  the tx-bound `AuditRecorder`: read handlers `defer tx.Rollback`, so committing a read tx to
  persist one audit row would be the wrong shape; mutation handlers have the *opposite*
  problem — an insert fired inside the mutation tx would survive a later rollback as an
  **orphan row** naming a user that was never written (e.g. a `Finish`/`Commit` failure at
  `idempotency.go:87-94` drops the response but not a pre-committed row), which is exactly why
  mutations fire from the post-commit hook instead (§3.3). This is why the build order
  recommends `036e` first (`036e` §8 Q7).
- **Production wiring**: `modules/directory/admin.go:46` `AdminRoutes` gains a
  `decider auditcontract.DecisionAuditor` parameter (the package is already imported for `audit`
  — no new edge) forwarded into `httpapi.Deps`; `cmd/asmita`'s `wireDirectory` (`main.go:320`)
  passes the **same `auditStore` object** it already passes as `audit`. The inner
  `httpapi.AdminRoutes(cfg, deps)` signature is unchanged (`router.go:13` — the `Deps{}` literal
  in `httpapi_test.go:19` still compiles).
- **Test wiring (existing suites unchanged)**: `admin_integration_test.go:115`,
  `confres_integration_test.go:212` and `tenantconfig_integration_test.go:97` pass `nil`; the
  oidc env passes `nil` unless a new **additive** `oidcEnvOpts.redactionAudit bool` (zero value
  = every existing caller) is set, in which case `newOIDCEnvOpts` passes `audit.NewStore(owner)`
  at `authn_integration_test.go:340-343`. Nil `Decider` ⇒ skip ⇒ **zero redaction rows in every
  existing suite** (§4 guard).
- The visibility tests build their env with `redactionAudit: true` (§4).

### 3.6 Recorded rules and the reserved seam (not built)

1. **Whole-claim withholding** (research Q6): when attribute bags ever feed userinfo/ID-token
   claims, a claim is withheld **whole** per `readable_by` — never partially redacted (a
   half-rendered claim is both a leak vector and a spec violation). Binding the day bags become
   claims; today there are none (§1 Out).
2. **M4.2 SCIM / future filters** (research Q8/Q9): filter and sort may only operate over the
   **caller-visible** attribute set — the same projection predicate — so a filter can never
   become an existence oracle for hidden attributes. No directory endpoint accepts filter/sort
   params today (`pagination(r)` only), so nothing to change now; the rule binds with SCIM.
3. **Reserved seam `AttributeProjector`** (research Option C): if a third consumer appears
   (SCIM mapping + console + claims all needing the same projection), the httpapi-local
   `projection` promotes to a directory `contract` seam with schema-driven and per-field-check
   implementations selectable per tenant — recorded, not built (rule 10: second use today,
   third use justifies the seam).
4. **`sensitive` stays a marking flag** (C6): no new visibility class; its never-log/no-signal
   duties are unchanged.
5. **Admin write-path `writable_by` gap** (§8 Q4): on the admin path `writable_by` is not
   enforced at all (`Schema.ValidateBag` takes no principal — `validate.go:30`); the self path
   enforces it via the descriptor `ReadOnly` flag (`readmodel.go:41`). Recorded here as a
   follow-up, not built in this read-path task — disposition per §8 Q4.
6. **Reserved seam: buffered redaction-audit writer** (build critic F3, user decision
   2026-12-17 — "record the design, build sync now"): the read path fires `auditRedaction`
   inline, serially, one insert per rendered row while the request's tenant connection is held
   (`renderUser` inside the `listUsers` loop; each insert bounded at `decisionAuditTimeout`
   = 100 ms). At `maxLimit = 200` a wedged `audit_log` insert path could add up to ~20 s to one
   admin list request. Accepted **today** (admin-only surface, human-driven volume, log-and-continue
   already bounds failure to evidence-not-enforcement, and a wedged `audit_log` already breaks
   every mutation path — reads join an existing dependency, they don't create one). The
   long-term design, built when a trigger fires (**M5.1 console bulk views · M4.x SCIM reads ·
   a measured list p99 regression**):
   - **In-process bounded queue, not a broker.** The sink is Postgres itself (the viewer reads
     `audit.audit_log`), so an external queue would deliver a row into the same database it came
     from — broker + consumer + dedupe for zero decoupling (small-libs policy). The queue is a
     bounded channel (e.g. 1024 entries) fed by `auditRedaction` **without blocking** the request.
   - **Background flusher, batched writes.** One goroutine drains the channel and issues
     **multi-row `INSERT … VALUES (…),(…)`** batches on a cadence (e.g. every 250 ms or K rows),
     on its own short txs — the request path never waits on `audit_log`.
   - **Backpressure = sync fallback, never dropped evidence.** Channel full ⇒ the caller falls
     back to the current inline `RecordDecision` (100 ms-bounded, log-and-continue). Evidence is
     never silently lost; the latency bound degrades to today's worst case only under saturation.
   - **Shutdown flush + ops signal.** The flusher drains on server shutdown (the graceful-
     shutdown path already exists); expose `audit.redaction.flush_lag` (gauge) and
     `audit.redaction.buffered` (gauge) so a stalled flusher is an ops alarm, not a silent loss.
   - **Cost accepted if built:** rows land within the flush interval instead of before the
     response — I6's "row exists before the response returns" becomes a bounded poll — and a
     crash loses at most one buffer's contents (bounded, measured by the gauges above).
   - **Fail-closed alternative rejected:** making a failed audit insert fail the read (500 ⇒ no
     render) is deny-closed-idiomatic (rule 7) but makes `audit_log` availability a hard
     dependency for admin reads; recorded here so the option isn't rediscovered.

### 3.7 Extensibility / rule-10 record

Single implementation, single consumer (the admin API), no registry, no SPI — deliberately
minimal. The promotion path is §3.6 item 3. The projection composes with `036e`'s seam (audit)
but introduces no cross-module edge of its own: `directory` already imports
`modules/audit/contract` (`handler.go:15`) — `Deps.Decider` reuses it.

### 3.8 Failure modes

| Case | Behavior |
| --- | --- |
| No active schema | Both bags `{}`; core columns render (deny-closed carve-out, C3) |
| Schema read/compile fault | Propagate → 500; nothing rendered (deny-closed by failure) |
| Stored bag unparseable | That bag renders `{}` (belt; jsonb is valid by construction) |
| Undeclared stored key (schema shrank) | Dropped (same as self-path today) |
| `Decider` nil | No audit row; response unaffected |
| `Decider` insert fails | Logged (`slog.Error`), response unaffected — evidence, not enforcement (`036e` §3.4 posture) |
| `Decider` insert path wedged during a **list** | Each row still bounded at 100 ms; worst case `maxLimit × 100 ms` (~20 s at 200) of held-connection latency with the response delayed — accepted today (admin-only, human volume, `audit_log` wedge already breaks mutations) with the buffered-writer remedy designed in §3.6 item 6 |
| Admin PATCH writes a `self`-read (or `none`) attribute | Write path unchanged — the admin path runs **no** `writable_by` check today (`Schema.ValidateBag` takes no principal — pre-existing M1.3 gap, §1 Out + §8 Q4); the response still redacts the attribute, and the stored value merges against the **stored** (unfiltered) bag |

## 4. Test plan

**Unit — `modules/directory/internal/httpapi/visibility_test.go` (pure, no DB):**

| # | Assertion |
| --- | --- |
| T1 | **Matrix**: declare attributes for all 9 combinations of `readable_by ∈ {self, admin, none}` × `bag ∈ {user_metadata, app_metadata}` (+ defaults) → the admin projection's sets contain exactly the `admin` keys, per bag |
| T2 | `nil` projection (no schema) → both bags `{}`; core columns byte-identical (a stored NULL bag also renders `{}`, never `null` — the `null`→`{}` rendering is intentional) |
| T3 | Undeclared stored key (schema shrank) → dropped |
| T4 | Unparseable stored bag → `{}`, no panic |
| T5 | **No signals**: withheld keys absent from the marshalled DTO — no `null`, no `*_set`, no extra keys (oracle probe) |
| T6 | `filterBag` output is deterministic: kept keys **sorted** (Go map-marshal order), byte-stable across renders (no diff noise) |

**Integration — `cmd/asmita/visibility_integration_test.go` (real admin API + PEP + real
Postgres). Env: `newOIDCEnvOpts(t, oidcEnvOpts{wireConfig: true, loginStub: false, admin: true,
redactionAudit: true})`, modelled on `centreEnv` (`account_centre_integration_test.go:32-38`) —
one env serves both directions of I1: the admin API (PEP = `testPEP`, principal
`testPEPSubject`) and a real login session for the self-service check:**

| # | Assertion |
| --- | --- |
| I1 | **Paired differential — the *Done when***: publish a schema declaring `attr_admin` (`readable_by=admin`), `attr_self` (`self`), `attr_none` (`none`); store a user with all three (distinct PII canary values). Admin `GET /admin/v1/users/{id}` (holds `user.read`) → body contains `attr_admin`'s value; **byte-grep proves `attr_self`/`attr_none` names and values appear nowhere**. Self-service `Account` for the same user → contains `attr_self`'s value; **not** `attr_admin`/`attr_none`. → *unauthorized caller gets redacted; authorized sees it*, both directions |
| I2 | **List**: `GET /admin/v1/users` applies the rule to every row on a mixed page |
| I3 | **Deny-closed**: tenant with no published schema → bags `{}` on admin GET, core columns present |
| I4 | **Mutation responses**: `POST`/`PUT`/`DELETE` bodies redact identically to `GET` (and an idempotent replay returns the same redacted body) |
| I5 | **Write-path probe (pins today's behavior)**: with a schema declaring `w_self` (`writable_by:self`) and `w_none` (`writable_by:none`), an admin `PATCH` writing **both** succeeds (200) — the admin path has no `writable_by` check (`Schema.ValidateBag` takes no principal) — and the subsequent admin GET redacts both per §3.1 (readable_by defaults to writable_by). No behavior change in this task; the gap itself is §8 Q4 |
| I6 | **Redaction audit** (Q2(a)) — `user.read` row-count **deltas** for I1's subject: create (bags with withheld keys) → **+1** (post-commit hook fired); admin GET → **+1** (inline); idempotent replay of the create → **+0** (§3.5); a GET of a user with nothing withheld → **+0**. Every row: `outcome` derives **Denied** (S1 override); `withheld` lists names only; `actor` = the resolved principal's subject (`testPEPSubject` — `pep_test_support_test.go:21`; the `"admin"` fallback only when no principal is on ctx); no canary values in payload |
| I7 | **Existence-signal probe**: comparing I1's response against a user with *no* withheld attributes shows no structural difference beyond the missing keys themselves (no nulls, no counts, no ordering tell) |

**Existing-suite guard** (verified against the repo — the projection changes *behavior* in
every env; the `Decider` only gates the row):

- **No existing test asserts attribute-bag contents on an admin GET**: the only
  `GET /admin/v1/users*` assertions are `admin_integration_test.go:317,328,421` (status +
  identity fields) and `pep_integration_test.go:193,220,236,251,280,305,391` (status codes) —
  neither reads `user_metadata`/`app_metadata` from a body.
- The tests that write non-empty bags (`register_integration_test.go:156,224,245-246,430,496,
  536,605`, `account_centre_integration_test.go:108`, `admin_integration_test.go:385,390`,
  `events_integration_test.go:284`) never admin-GET a user afterwards (grep
  `MethodGet, "/admin/v1/users` → only the two files above); register's bag assertions read
  **SQL** (`metadataOf`, `register_integration_test.go:113-118`) — render-time filtering never
  touches stored rows, and outbox/event payloads are untouched for the same reason.
- With `redactionAudit` false in every existing env (§3.5 wiring), no existing suite gains an
  audit row either.

**Migration replay**: none — this design ships no migration (§1 Out).

## 5. Same-change docs

| Doc | Change |
| --- | --- |
| `modules/directory/README.md` | Admin-path projection rule, deny-closed cases, redaction audit row (Q2(a)), `AdminRoutes` decider param |
| `docs/designs/M1-identity-directory/010-attribute-schema.md` §3.2 | Close the "redaction/visibility at M3.4" deferral: record the admin-context semantics chosen in §8 Q1 and that the read side is now enforced on both paths; note the admin write-path `writable_by` gap + its disposition (§8 Q4) |
| `docs/designs/M3-authorization/036-authorization.md` §6 | 036d row → built |
| `docs/designs/UX-design/025-audit-and-states.md` §4 (+§3 allowlist) | **Only if Q2(a)**: add the `user.read` taxonomy row (label "User read", outcome via payload override → Denied) and deliberately add `withheld` to the payload allowlist (`025` §4's own rule for new keys) |
| `security/threat-model.md` | Field-visibility threat row (if listed) → mitigated; conditional on grep at build |
| `036d-attribute-visibility.html` | HTML companion (ad-hoc `html-artifact`, same base name) |

No `docs/STRUCTURE.md` change: no new module edge, no new dependency, no env.

## 6. Rollback

- Revert the build commit(s): the six call sites return to raw `userDTO`, the `Decider` field
  and audit fires disappear — behavior returns to today's "admin sees everything stored".
- No migration, no data change: stored bags were never altered (projection is render-time only).
- Redaction rows (Q2(a)) stay — append-only history of reads that happened.

## 7. Dependencies & sequencing

- **Depends** (row): M3.2 ✓, M1.3 ✓. Practically also M3.3 ✓ (the PEP gates the routes) and —
  **if §8 Q2(a)** — `036e`'s `DecisionAuditor` + `WithPrincipal` (`036e` §3.1/§3.5).
- **Recommended second of the pair** (`036e` §8 Q7): build `036e` first so the redaction audit
  reuses the self-contained seam; under Q2(b)/Q2(c) the ordering is free and the row order
  (3.4 → 3.5) can stand.
- **Unblocks**: the M3.4 *Done when*; the Part 4 gate's "deny path proves data never returned"
  at field granularity; M5.1 console rendering.

## 8. Open questions

> Each carries its options and a recommendation; the user answers one at a time and the answers
> are recorded here (AGENTS: only the user approves).

**Q1 — What does `readable_by` mean on the *admin* path?** (the semantics question — `010`
declared the vocabulary but pinned only the self-service half)

- **(a) RECOMMENDED — strict contexts.** The admin path renders **only** `readable_by == admin`
  keys; `self` and `none` are hidden from admins, exactly mirroring how the self path already
  hides `admin` and `none`. Evidence: Keycloak's per-attribute view permissions hide
  user-visible attributes from administrators by design (research §2/§5 — "third-parties
  (including administrators)" cannot see them); the enum is single-valued, so `self` *means*
  "the subject's context only"; and it makes the *Done when* two-directional — `attr_self`:
  self sees it, admin doesn't; `attr_admin`: admin sees it, self doesn't. Zero new policy
  state: `010` already declares every attribute's context. Consequence stated plainly: an
  admin console user-detail page will not show `self`-read attributes (and a `POST` response
  won't echo one back) — the admin writes them through the validator but cannot read them back,
  which is the privacy model the vocabulary implies.
- (b) Admin sees everything except `none`. `readable_by` then only gates self-service; smaller
  behavior change (admins keep seeing user-editable profile fields), but the admin half of the
  enum collapses — the *Done when*'s "unauthorized caller" on the admin path exists only for
  `none` attributes (which *nobody* is authorized for, so the paired demo loses its authorized
  side), and `self` stops meaning "who" on one side of the fence. Research leans to (a).

**Q2 — Which redaction reads get audit rows?** (Part 4 reads "every decision audited"; the
*Done when* itself needs no rows)

- **(a) RECOMMENDED — one row per rendered user whose bags had ≥1 key withheld**, via
  `036e`'s `DecisionAuditor` (§3.5): action `user.read`, `payload.outcome=denied`,
  `withheld:[names]`, actor = session subject. Volume is admin-surface reads only *and* only
  when a tenant actually declares `self`/`none` attributes — low; metadata-only (names, never
  values); it closes the field-level deny trail for the Part 4 gate and gives compliance
  evidence of who was shown what. Cost: a list page where every row withholds N attributes
  writes one row per such user (admin-driven volume, not end-user driven), and `025` gains one
  taxonomy row + one allowlist key (§5).
- (b) **Sensitive-only** — audit only when a `sensitive:true` field was withheld. Lower volume,
  but an inconsistent trail (a withheld salary marked `sensitive` is evidence while a withheld
  `none` attribute is not?) and it couples two orthogonal flags — `sensitive` is the never-log
  mark (C6), `readable_by` is the visibility gate; evidence should follow the gate.
- (c) **None in v1** — smallest scope; the *Done when* is satisfied by the differential alone.
  But field-level denials then leave no evidence at all, and reads that already happened can
  never be backfilled — the Part 4 phrase "every decision audited" reads narrower than the
  research recommends (§10: "favors auditing field denials at minimum").

**Q3 — Build order** — not duplicated here: decided in `036e` §8 Q7 (recommended `036e` first
when Q2(a) is chosen; otherwise free).

**Q4 — The admin write path ignores `writable_by` — what do we do?** (found by the Round 2
critic; a **pre-existing M1.3 gap**, not introduced here — `010:187` says `none` = "not
settable by anyone", but `Schema.ValidateBag` takes no principal, so an admin PATCH can write
a `writable_by:none` attribute today)

- **(a) RECOMMENDED — record as an out-of-scope follow-up.** M3.4 is the *read* path;
  write-side enforcement is a separate change with its own design + grill (it alters admin
  behavior — enforcing `self` would stop admins editing profile fields — so it needs its own
  options and user decision, not a rider on this task). Recorded in §3.6 and noted in the
  `010` §3.2 update (§5).
- (b) **Fix it now inside `036d`.** Closes the hole in the same change but smuggles a behavior
  change into a read-path task: the validator/handler needs a principal parameter and a rule
  for what `self`/`none` mean to an *admin* writer — exactly the semantics question Q1 answers
  for reads, but for writes, and ungrilled here.
- (c) **Declare it by-design** (tenant admins are unconstrained writers). Contradicts `010:187`'s
  explicit `none` semantics; would need `010` amended instead.

> **Decisions (user review, 2026-12-15): Q1 = a · Q2 = a · Q3 = delegates to `036e` Q7 (= a,
> `036e` first) · Q4 = a.** All at the recommended options — strict admin contexts (admin renders
> only `readable_by == admin`, the two contexts symmetric with the self path), one redaction
> audit row per rendered user with ≥1 withheld key via `036e`'s `DecisionAuditor` (§3.5 builds),
> and the admin write-path `writable_by` gap recorded as an out-of-scope follow-up (§3.6 item 5,
> noted in the `010` §3.2 update at §5).

## 9. Grill records

### Round 1 — self-grill (`design-grill`), 2026-12-15

**Priority & scope**: product (a data-classification capability the *Done when* names — the
unauthorized caller gets redaction) → **now**; required by M3.4 and the Part 4 proof gate
("attribute-level visibility"); not infra.

**Restatement**: Goal — admin reads of users expose only attributes whose schema
`readable_by` allows the admin context; everything else is excluded, deny-closed. Non-goal —
no self-service paths, no OIDC claims (nothing to redact today), no writes/validation change,
no encryption, no per-attribute RBAC (deferred). Contract impact — events: none · openapi:
response shape is `contract.User`, unchanged (bags get *smaller*, never a new field) · db:
none · extension surface — the already-approved `readable_by` vocabulary (`010`) and the
already-named `sensitive` flag (`010:182-183`) are **consumed**, not extended.

**Grill answers (1–17)**:
1. Simplest version: one projection builder + one pure filter applied at the six `userDTO`
   sites + one audit hook; deletable vs the draft: the §3.5 redaction audit (Q2 decides), the
   §3.4 explicit-exclusions and §3.6 deferred lists are documentation.
2. Alternatives: §8 Q1 (strict vs lenient admin contexts), Q2 (audit scope) — rejected-option
   costs recorded there.
3. 10x: one schema read + compile per request, deliberately **uncached** (§3.2 — publishes are
   rare; a cache needs invalidation plumbing for a sub-millisecond read, rule 6); the filter is
   O(bag) map lookups. *(Round 1 said "memoised via `libs/confres` singleflight" — superseded
   by §3.2's no-cache decision; corrected in Round 2.)*
4. Contracts: no event/OpenAPI/subject change; response bags shrink — additive-safe for
   clients (§3.4).
5. Nothing mutable changes: no schema/column writes; `readable_by` stays the write-guard
   vocabulary `010` defined.
6. Rows carry `tenant_id` + `region` (§3.5 Entry from verified env) ✓; the projection reads
   only the tenant's own schema/rows (existing RLS) ✓.
7. PEP = unchanged (`036c` gates the routes; the filter runs *inside* the handler after the
   allow) ✓; deny-closed: nil schema ⇒ empty bags; compile error ⇒ 500 ✓.
8. Secrets: none; PII: withheld **names** only in the audit payload, never values (canary I6) ✓.
9. No other module's DB: directory reads `attribute-schema` through the **existing store seam**
   `internal/attributeschemastore` (same module) — no cross-schema access ✓.
10. No shared business tx — the filter is in-memory, read-only ✓.
11. Layout holds: `internal/httpapi` gains a file (`visibility.go`); no new `go.mod`, no new
    contract edge (the seam `036e` adds is consumed via `audit/contract` — already an edge) ✓.
12. SPI: not a new seam — `Decider` is `036e`'s; the projection is a plain internal type.
13. Deps: none new (stdlib `sort`/`encoding/json`) ✓.
14. Minimal diff: +1 file (`visibility.go`), ~6 site edits, 1 `Deps` field, `AdminRoutes` +1
    param (5 call sites: `main.go` + 4 test harnesses), 1 additive `oidcEnvOpts` flag; no
    deletions ✓.
15. Verify: `make check` + `make test-integration` + `make docs-links` + Done-when live walk
    (§10) ✓.
16. Serves `MILESTONES.md` row **3.4** (GH #89), *Depends* M3.2 ✓ / M1.3 ✓ → *Done when*
    unauthorized caller gets redacted/excluded attribute; authorized sees it ✓.
17. Extensiveness: after the Round 1 fixes below, every function is complete — signatures,
    body sketches, and the withheld channel all spell out what the implementer writes.

**Failure-mode probes**:
- **P1 tenancy/RLS — PASS**: the projection reads the schema from `attributeschemastore`
  (tenant-scoped, RLS) and filters rows already fetched under RLS; the §3.5 audit row goes to
  `audit_log` (no RLS, operator pool — `036e` P1) with tenant from verified env.
- **P2 branch-equivalence — PASS**: nil-projection / error / partial-schema branches all end
  in *empty or smaller* bags, never larger; mutation responses and GETs share `renderUser`
  (§3.3), so replay bodies equal fresh GETs.
- **P3 error taxonomy — PASS**: compile/lookup failure ⇒ `serverError` (opaque 500,
  `errors.go:99-105`); audit failure ⇒ log-and-continue (`036e` posture), never an HTTP change.
- **P4 call sites/tests — PASS (after fix)**: the §3.2 snippet previously referenced undefined
  `setFor`/`bagUser`/`bagApp` and had **no withheld channel** while §3.5 claimed `apply`
  reports withheld names — fixed: `apply` returns `(store.UserRow, []string)`, `filterBag`
  takes the `withheld` map, `renderUser` wraps project→audit→DTO for all six sites (§3.3).
- **P5 read/write symmetry — PASS (after fix)**: filtered bags are response-only — the
  idempotency wrapper stores the **marshalled response** (`idempotency.go:82-87`) and replays
  it (`:65-74`), so no store call ever receives a filtered bag; writes keep the raw bags
  (§3.3).
- **P6 reconciliation — PASS (after fixes)**: `contract.UserInfo` qualifier corrected to
  `authn/contract` (`userclaims.go:9`, `storage.go:101`); §3.3 now cites the idempotency
  lines; I6 names the harness principal (`testPEPSubject`, `pep_test_support_test.go:21`).

**Findings — 1 MAJOR + 4 MINOR, all applied**:
| # | Sev | Finding (evidence) | Disposition |
|---|-----|--------------------|-------------|
| 1 | **MAJOR** | §3.2 `apply` snippet called undefined `setFor`/`bagUser`/`bagApp` and claimed to report withheld names with **no return channel**; §3.5's `renderUser` didn't exist | **Applied** — `apply(u) (store.UserRow, []string)`, `filterBag(…, withheld)`, new `renderUser` helper, `auditRedaction` complete body, §3.3 table rewritten to `h.renderUser(...)` |
| 2 | MINOR | §1/§3.4 cited `contract.UserInfo` without the `authn` package | **Applied** — `authn/contract.UserInfo` (`userclaims.go:9`) + `stubClaims` (`storage.go:101`) |
| 3 | MINOR | §3.5's read-only invariant had no citation for the idempotency store/replay | **Applied** — `idempotency.go:82-87` / `:65-74` in `apply` comment + §3.3 |
| 4 | MINOR | I6 said "actor = the session subject" — the admin harness has no session; it resolves `testPEPSubject` | **Applied** — `pep_test_support_test.go:21` named, `"admin"` fallback explained |
| 5 | MINOR | `filterBag` had no rule for unparseable JSON (deny-closed) | **Applied** — empty bag + nothing enumerable to report |

**Targeted re-grill over the changed parts (Round 1b)**: re-ran P4/P5/P6 against §3.2/§3.3/
§3.5/§1 — every symbol in the snippet now exists or is defined in the snippet; the six sites
in §3.3 match `grep -n "userDTO(" users.go` exactly; `UserRow` fields used (`UserMetadata`,
`AppMetadata`) exist (`store.go:33-34`); no new member lacks a caller. **Nothing new surfaced.**

**Round 1 verdict: APPROVED WITH CHANGES → all 5 applied → follow-up clean.**

### Round 2 — independent `design-critic`, 2026-12-15

**Scope of the pass**: why-preamble, options rule, §8 openness, implementation-readiness,
every `file:line` citation re-verified (~35 citations), encoded positions, integration with
`010`/`032ea`/`025`/STRUCTURE, and probes P1–P6 — plus an empirical `json.Marshal` key-order
check against the live toolchain.

**Explicitly clean** (critic's own words): why-preamble PASS · options-with-recommendations
PASS (Q1/Q2 carry rejected-option costs; Q3 delegates) · research check PASS · milestone tie
PASS · architecture rules PASS (no cross-module DB, no new event/DTO/dep/go.mod, append-only
row via the existing `audit/contract` edge, deny-closed, no DDL) · extension filter §0b PASS
(sealed with rule-10 rationale, promotion path recorded) · citation sweep ~35 citations true
(six `userDTO` sites · `support.go:129/:130` · `idempotency.go:82/:87/:65-74` · `GetActiveTx`
`store.go:201` · `Compile` `compile.go:71` · self-path gate + `ErrNoActiveSchema` carve-out ·
`contract.User` `dto.go:12-21` · `user.read` in `036c:204-205` · `025` allowlist/S1 ·
`testPEPSubject:21` · `pagination(r)` sole query surface · `010` deferral `:38`/`:183` · D-E4 ·
`authn/contract.UserInfo` `userclaims.go:9`) **except** the one contradicted claim (F2).
P1/P2/P3/P5 PASS; P4 → F4; P6 → F5.

**Findings — 7 (0 BLOCKER, 4 MAJOR, 2 MINOR, 1 NIT); all applied**:
| # | Sev | Finding (evidence) | Disposition |
|---|-----|--------------------|-------------|
| F1 | **MAJOR** | `filterBag` claimed "keep allowed keys **in stored order**" but marshals through a map — `encoding/json` sorts keys (verified live: `zebra,alpha,mike` → `alpha,mike,zebra`); T6 asserted the impossible | **Applied** §3.2 — sorted, deterministic output matching the self path's map round-trip (`readmodel.go:232-242`); T6 rewritten to "deterministic, sorted, byte-stable" |
| F2 | **MAJOR** | §1/§3.8 claimed `writable_by` "already enforced by the `010` validator" — false on the admin path: `Schema.ValidateBag` takes no principal (`validate.go:30`), zero `WritableBy` checks; `writable_by:none` is admin-writable today (self path enforces via descriptor `ReadOnly`, `readmodel.go:41` → `register.go:769-771`) | **Applied** — §1 Out states the real enforcement map; §3.8 row + I5 rewritten to pin observed behavior; **§8 Q4 added** (a = record follow-up, recommended); §3.6 item 5; §5 `010` row notes the gap + disposition |
| F3 | **MAJOR** | `auditRedaction` fired inside the mutation tx window while §3.5's rationale covered only reads — a `Finish`/`Commit` failure (`idempotency.go:87-94`) drops the response but leaves an orphan `user.read` row naming a user that never existed; the correct hook already exists (`post`, `:91-99`) | **Applied** — `renderUserDeferred` returns the audit as `handlerFunc`'s post hook (mutations fire **post-commit**, before the response write); `renderUser` = deferred + inline for reads; §3.3 gains a fire-timing column; §3.5 rationale amended with the orphan-row consequence |
| F4 | **MAJOR** | `Deps.Decider` injection unspecified: `AdminRoutes` (`admin.go:46`) takes `AuditRecorder`, call sites `main.go:319` + 4 test harnesses; no file in the walkthrough named the mechanism; I6 unwritable | **Applied** §3.5 — `AdminRoutes` +1 `decider` param (same import), `main.go:319` passes `auditStore`, 3 harnesses pass `nil`, oidc env gated behind a new additive `oidcEnvOpts.redactionAudit` bool (`authn_integration_test.go:335-337`); §4 names the test file + env; grill answer 14's diff updated; §5 README row |
| F5 | MINOR | Round-1 grill answer 3 contradicted §3.2 (claimed `libs/confres` memoisation + "no new round trip" while §3.2 says no cache; `GetActiveTx` `store.go:201` is a new per-request read) | **Applied** — answer 3 rewritten to §3.2's no-cache decision, marked superseded |
| F6 | MINOR | §3.5 silent on idempotent replays (no row written — replay never runs the core) — an undecided gap | **Applied** — §3.5 states the replay case explicitly (+ I6 asserts the **+0** delta) |
| F7 | NIT | NULL stored bag hits the "unparseable" belt branch for a different reason (nil `json.RawMessage` from a NULL scan) and renders `null`→`{}`; rationale wording off (behavior correct) | **Applied** — §3.2 bullet names the NULL case; T2 notes the intentional `null`→`{}` rendering |

**Targeted re-grill over the changed parts (Round 2b)**: re-ran P4/P6 against §3.2/§3.3/§3.5/
§4/§8/§9 — every symbol in the restructured snippets exists (`handlerFunc` third result
`idempotency.go:24`, `post(ctx)` `:97-99`, `UserRow` fields `store.go:33-34`); the §4 env
claim matches `newOIDCEnvOpts`'s actual admin/PEP wiring (`authn_integration_test.go:332-337`,
`pepArg = testPEP` `:391-394`); the guard's grep holds (only `pep`/`admin` files admin-GET
users; register asserts via SQL `metadataOf`); Q4's citations verified (`validate.go:30`,
`readmodel.go:41`, `010:187`). **Nothing new surfaced.**

**Round 2 verdict: APPROVED WITH CHANGES → all 7 applied → follow-up clean.**

## 10. Verify record

_Filled at closeout 2026-12-17 (AGENTS: no close without proof):_

| Check | Command / proof | Result |
| --- | --- | --- |
| Build + unit + lint + boundary | `make check` | **exit 0** — 50 packages `ok`, 0 `FAIL`, 0 lint issues; unit **T1–T6** green (`TestProjectionMatrix`, `TestApplyNilProjection`, `TestApplyDropsUndeclared`, `TestApplyUnparseableBag`, `TestApplyNoSignals`, `TestApplyDeterministic`) |
| Integration (incl. I1–I7) | `make test-integration` | **exit 0** — 55 packages, 0 `FAIL`; `TestAttributeVisibility` **I1–I7 all PASS** (I3 no-schema deny-closed → I1 paired differential → I4 mutation responses → I6 redaction audit → I2 list projection → I7 no-existence-signal → I5 `writable_by` gap pinned) |
| Doc links | `make docs-links` | **exit 0** — 494 links checked (class L: 194, class C: 300) |
| Done-when live walk | real binary on `:8099` (`.tmp/walk-036d.sh`, output `.tmp/walk-036d.out`, **exit 0**): same stored user, both directions — admin `GET /admin/v1/users/{id}` shows `attr_admin` only (grep-proven absent: `attr_self`/`attr_none` **names and canary values**), self `GET /account/profile` after a real sign-in shows `attr_self` only (`attr_admin`/`attr_none` absent) → **unauthorized redacted, authorized sees it**, demonstrated both ways; create response redacted too; audit trail = 2 `user.read` rows (create + admin GET, self +0), `outcome=denied`, payload = sorted withheld **names** (`attr_none`,`attr_self`) with zero canary values, actor = resolved principal subject; server log 0 ERROR / 0 panic | **WALK OK** |

Post-critic corrections (§11 F1/F3) were docs-only; `make check` + `make docs-links` were
re-run green after them (numbers above are the post-correction run).

## 11. Build + implementation-critic record

**Built** 2026-12-17 (uncommitted → commit `M3.4: …`): `internal/httpapi/visibility.go`
(`projection`/`adminProjection`/`newProjection`, `filterBag`, `apply`, `renderUserDeferred`,
`renderUser`, `auditRedaction`, `decisionAuditTimeout=100ms`) + `visibility_test.go` (T1–T6);
`Deps.Decider` (`handler.go`); all six `userDTO` sites wrapped (`users.go`);
`AdminRoutes` +1 `decider` param (`admin.go:46`) wired in `cmd/asmita/main.go:320`
(`auditStore, auditStore`); 3 harnesses pass `nil`, oidc env gained the additive
`oidcEnvOpts.redactionAudit` (`authn_integration_test.go:340-343`); new
`cmd/asmita/visibility_integration_test.go` (I1–I7); §5 same-change docs (directory README,
`010` §3.2, `036` §6, `025` §3/§4; `security/threat-model.md` grep-conditional satisfied —
no field-visibility row exists, so unchanged). No migration, no env var, no new dependency,
no DTO-shape change.

**Independent `implementation-critic` (subagent, generator ≠ evaluator) — verdict:
APPROVED WITH CHANGES** (4 findings, 0 blockers; the critic independently re-verified that
**every design §4 assertion is genuinely asserted** across T1–T6 and I1–I7, that the nil-`Decider`
guard leaves zero `user.read` rows in every pre-existing suite (grepped all `audit.audit_log`
counters), that the idempotency wrapper can fire the post-commit hook only after a successful
`Commit` (replay/rollback write nothing), and that the list path hoists the projection once
per request):

| # | Sev | Finding (evidence) | Disposition |
|---|-----|--------------------|-------------|
| F1 | minor (docs) | §3.5 wiring citations drifted from the built code: `main.go:319` → actual `:320`; `authn_integration_test.go:335-337` → actual `:340-343` (shifted by the `redactionAudit` field the design adds) | **Applied** — both citations corrected in §3.5; §9 Round-2 records keep their pre-build line numbers as historical findings text |
| F2 | minor (process) | §10/§11 still `_pending` at review time; critic's own env lacked `golangci-lint` (environmental, not code) | **Applied** — §10 filled with real results from a full `make check` **with lint** (exit 0), `make test-integration` (I1–I7), `make docs-links`, and the live walk; this §11 record |
| F3 | design question → **user** | Read-path audit inserts are serial and per-row inside the held read tx (`visibility.go` `renderUser` in the `listUsers` loop), 100 ms each ⇒ up to ~20 s (200 rows) if the `audit_log` insert path wedges — design-prescribed (§3.5, Q2(a)) | **User decision 2026-12-17: "record the buffer design, build sync now."** Applied — §3.6 **item 6** records the full long-term design (in-process bounded queue + background multi-row batch flusher + sync-fallback backpressure + shutdown flush + `flush_lag`/`buffered` gauges; external broker rejected — the sink is the same Postgres; fail-closed alternative recorded as rejected) with explicit build triggers (M5.1 console bulk views / M4.x SCIM reads / measured p99 regression); §3.8 gains the accepted-worst-case row. No code change |
| F4 | nit (test) | I1–I7 share `u1`/`u2`/schema state across subtests — a single subtest run in isolation fails | **None** — acceptable as documented in the file header; consistent with the repo's state-machine integration style; no tautological assertion found |

**Post-critic re-verify (2026-12-17, after F1/F3 doc edits):** `make check` exit 0 (50 pkgs,
0 lint issues) · `make test-integration` exit 0 (55 pkgs, 0 `FAIL`) · `make docs-links` exit 0
(494 links) · live walk re-run **WALK OK** (§10). Corrections applied; no design change beyond
the §3.6 item-6 recording the user directed.
