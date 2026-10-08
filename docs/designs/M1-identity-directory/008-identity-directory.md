# D008 — Identity & Directory (tenancy, users/groups, attributes, credentials)

| | |
| --- | --- |
| **Status** | `APPROVED` <!-- DRAFT · IN REVIEW · APPROVED · IMPLEMENTED · SUPERSEDED · REJECTED --> |
| **Task** | Part 2 — M1.1–M1.8 (issue #70–#77); design gate for Part 2 per MILESTONES |
| **Author / date** | opencode, 2026-10-07 |
| **Approved by / date** | user, 2026-10-08 |
| **Supersedes / superseded by** | builds on D007 (approved); derives from D006 (audit store/tx shape) |

## 1. Proposal

**Restatement (≤5 lines):** A new `modules/directory` bounded context
(`github.com/VinodAtwal/Asmita/modules/directory`) owns the identity **directory**:
tenants, users, groups, memberships, per-tenant attribute schema, and credential
hashes — behind the gateway's admin CRUD surface, with every graph row tenant-isolated
via pooled `tenant_id`+`region` + Postgres RLS (`SET LOCAL` / `FORCE` / `NOBYPASSRLS`),
and every mutation written DB-write + outbox + audit in ONE local tx (STRUCTURE rule 3).
Provides the factual store M2 (authn) and M5 (console) build on.

**Non-goal (this part):** authentication/sessions (M2 consumes directory data), RBAC/permission
catalog (M3), SCIM / provisioning (M4), self-serve onboarding (M5.4). Credential **hashing** is
here (M1.4, incl. a verify-after-create test on the hash); the credential **verification/login
flow** is M2.

**Deliverables (task → scope):**
- **M1.1** tenancy & isolation foundation: pooled + RLS mechanics, `SET LOCAL` wrapper,
  **explicit role/policy matrix** — `tenant_app` (NOBYPASSRLS, FORCE, tx-local `SET LOCAL`) for
  the request path and a **separate `system_batch` role (BYPASSRLS, own pool)** for instance-
  level cross-tenant jobs (outbox relay, migration/seed, audit-lag checker, backup/PITR, test
  fixtures), schema-per-tenant escalation **ADR** in `docs/decisions/`; tenant context shape
  defined now (`tenant_id, region, client_id, user_id` + membership), filled from the verified
  session/token at M2, **env-config stand-in before that** (D006 §2 precedent);
- **M1.2** directory data model: `users`, `groups`, `memberships`, account lifecycle/status,
  migrations schema v1;
- **M1.3** per-tenant attribute schema (validation/requiredness/sensitivity/read-only,
  `user_metadata` vs `app_metadata` trust split) as **append-only immutable published versions**
  (`schema_version` rows); M3.4 visibility / M4.2 SCIM bind to stable versions;
- **M1.4** credentials: argon2id (via `golang.org/x/crypto`) behind the directory **`Hasher`
  SPI seam** (narrow interface + registry + default, per D007 §7.12), per-tenant password
  policy, plaintext never stored/logged beyond entry, override test proves a plugin can swap
  the KDF without touching core;
- **M1.5** admin CRUD API through the gateway + contract interface, idempotency, audit on every
  mutation (in-tx) via the audit contract seam — **audit-only path** added to `modules/audit/contract`
  for mutations without an event subject (tenant provisioning, policy change); **directory-owned
  outbox** (own `directory.outbox` table, STRUCTURE §7 / D006 §3);
- **M1.6** isolation matrix tests (two tenants, RLS-bypass attempts denied, incl. a misused
  pooler session `SET` not leaking);
- **M1.7** events `iam.v1.user.created/updated/…` shipped via the directory-owned outbox; **the
  `iam.v1.group.*`, `iam.v1.membership.*`, `iam.v1.attribute_schema.*` subjects are reserved in
  the event catalog now** so every M1 mutation is both audited and evented; consumers dedupe on
  `event_id`;
- **M1.8** backup + PITR continuity for the directory store (rehearsal RPO/RTO).

Design decisions in this doc **finalize the module name** (`directory`) that D007 §7.11 left
"final at M1 design approval".

## 2. Fit in the global picture

- Serves Part 2's *proof gate* (two tenants isolated incl. RLS bypass denied; attribute schema
  versioned + validated; CRUD audited) and the *human review gate* (directory data model
  approved before Part 3). Unblocks M2 (authn), M4.2 (SCIM mapping), M5 (console).
- Extends the D006 `audit` module as its **`audit_log` owner + contract seam** (`modules/audit/contract.Entry`
  + `RecordAudit(ctx, tx, entry)` / `Record(ctx, tx, entry)` on the caller's tx) — directory
  reuses that for append-only audit but **owns its own outbox** in schema `directory`
  (STRUCTURE §7 / D006 §3: the M1.7 per-module outbox was anticipated there). The M0
  `demo_probes` stand-in (audit schema, D006 §10 / issue #106) is removed by M1.5 when real
  directory mutations replace it.
- Fits STRUCTURE §1: one `go.mod` per module, schema `directory` owned by this module, no
  cross-schema FK/JOIN, events the only cross-module contract, only `cmd/asmita` wires it.
- Deliberately NOT here: tenant settings hierarchy (instance→tenant overrides, research
  inherit-down) is **deferred** to M5.4 onboarding work — M1 seeds tenants as plain rows via an
  admin test/seed path; password policy is a per-tenant column (JSON) in `directory.tenants`, NOT a
  settings engine.

## 3. Options considered

| Option | Why considered | Why accepted / rejected |
| --- | --- | --- |
| **Pooled + RLS as the M1 default (chosen)** | consensus default; D007 already approved it | **accepted** — lowest ops cost, matches research (§1/§4); escalation path documented as ADR |
| Schema-per-tenant immediately | strongest logical separation | rejected as default (D007/adr): migration fan-out + catalog bloat + pooler `search_path` interaction; kept as the **regulated-tenant** escalation (ADR in M1.1) |
| DB-per-tenant (silo) | strongest physical isolation | rejected as default — reserved for (rare) compliance cases; document + never build now (ADR) |
| Directory in a generic "identity" module | name DRY | rejected (D007 §7.11 candidates listed `directory`; RESEARCH root uses "identity/directory") — `directory` chosen and hereby finalized |
| `database/sql`-style wrapper vs pgx `Tx/BeginFunc` for the tx wrapper | plumbing style | accepted: use `pgx.Tx` + a `TenantCtx`-style wrapper in the directory module that runs `SELECT set_config('app.tenant_id', $1, true)` + `set_config('app.region',$2,true)` — transaction-local, pooled-safe; a session-level `SET` elsewhere cannot leak because every query path shares the wrapper |
| **Directory-owned outbox (chosen)** vs shared `audit.outbox` | each event-publishing module owns its outbox in its own schema (STRUCTURE §7 / D006 §3, which said "any module that later needs its own outbox (M1.7 events) replicates the pattern in its own schema") | **accepted — directory-owned**, in schema `directory`, drained by the M1.7 relay using the same `libs/spi.Publisher` seam (default inbox publisher lives in `modules/audit`); keeps every module's publish story self-contained (D006 §7 Q3: per-module outboxes at M1.7 spread load), matches the approved D006 text |
| **RLS role matrix (chosen): `tenant_app` + `system_batch`** vs single app role | cross-tenant jobs (outbox relay, migrator/seed, audit-lag checker, backup, test fixtures) need to see rows across all tenants — a single NOBYPASSRLS role would silently return 0 rows for every one of them (research §9 footgun, critic blocker T1) | **accepted** — `tenant_app` = normal request path (`NOBYPASSRLS` + `FORCE`, `SET LOCAL` per tx); `system_batch` = `BYPASSRLS`, **separate pool**, never used on the request path (STRUCTURE rule 8 stays intact: tenant context only from session; system role is plumbing, not a tenant); documented in §4 + M1.1 |
| **jsonb envelope for user attributes (chosen)** | research: fluid custom attributes in a fixed jsonb envelope; queried/filtered fields as real columns | accepted — `user_metadata` + `app_metadata` jsonb columns; validation from per-tenant schema compiled server-side; sensitivity/requiredness/read-only metadata drives read/write + M3.4 visibility |
| Relational EAV/1-table-per-attribute | strict typing per tenant | rejected — proliferation of schema objects per tenant, migration wave, no benefit at M1 scale; jsonb + server-side validation is the small-libs answer |
| Argon2id default vs PBKDF2/other KDFs | password hashing | **default argon2id** via `/x/crypto` (already adopted for M1.4) — memory-hard, PHC winner, OWASP/NIST-800-63B-aligned; **PBKDF2 (NIST SP 800-132, FIPS-friendly) and scrypt are registered alternatives behind the `Hasher` seam** for orgs whose compliance posture (e.g. FIPS-validated KDF) requires them — at most a plugin, zero core change |
| Credential hash embedded in `users.id` vs separate `credentials` table | minimal tables | separate table accepted — one user can later hold multiple verifiers (M1.4 verify path + rotation, M2 enrollment types live in authn); single-column `hash` on the user row would not survive M1.4's verify/rotation requirement |

## 4. Reasoning & best practices

- **Tenancy first, data second (M1.1 before M1.2).** Every directory table carries
  `tenant_id` + `region` (STRUCTURE rule 8 / D007 §7.6). RLS `FORCE ROW LEVEL SECURITY` with a
  `NOBYPASSRLS` app role + transaction-local `SET LOCAL app.tenant_id/app.region` means a
  missing or stalled `SET` yields zero rows, not a leak; tenant context derives from the
  verified session/token at the gateway (M2) — never request input (deny-closed, D007 §6.2,
  research §4: dominant breach pattern). **Two roles, two pools** (§3): `tenant_app`
  (NOBYPASSRLS, FORCE) for every request-path query via the `TenantCtx` tx wrapper; a separate
  `system_batch` (BYPASSRLS, own pool) for instance-level cross-tenant jobs — outbox relay,
  migrations/seeds, audit-lag checker, backup/PITR, test fixtures — that must legitimately read
  across tenants; the system role is plumbing, never a tenant (rule 8). Before M2 the store
  fills tenant_id/region from **operator env** (D006 §2 precedent, `AUDIT_TENANT_ID`/`REGION`
  family) — still not request input.
- **Audit through the seam, outbox owned here (D006 contract + STRUCTURE §7).** Directory
  mutations run on their own local `pgx.Tx`: business row + `directory.outbox` row (+ audit
  `audit_log` row via `audit/contract`) — one tx, any failure rolls back all rows. `event_id`
  (uuidv7) = the dedupe key, exactly as M0.6 proved. **`RecordAudit(ctx, tx, entry)`** is added
  to `modules/audit/contract` for mutations with no event subject (tenant provisioning, policy
  change) — every mutation is still audited in-tx; the outbox row is written by directory when a
  subject fires (M1.7). The M1.7 relay drains `directory.outbox` through `libs/spi.Publisher`
  (default = audit's inbox publisher; real broker at M5.3) with a short read-tx claim +
  `ON CONFLICT (event_id) DO NOTHING` consumer-side dedupe.
- **Attribute schema compiled, not eval'd.** The per-tenant schema is stored as rows/JSON
  (name, kind, required, sensitive, read-only, rules), compiled into typed validators at load;
  no DSL eval, no JS (D007 §4 determinism / no-eval). `user_metadata`(user-writable,
  non-sensitive) vs `app_metadata`(admin/application-writable, may be access-impacting) is the
  trust split (research §8.1, Auth0-style).
- **Credential hygiene (SPI seam, D007 §7.12).** A narrow `Hasher` interface + registry + default
  lands here (M1.4): default argon2id; PBKDF2 (NIST SP 800-132) and scrypt are documented
  registered alternatives — an org drops in a `plugins/` hasher (FIPS/HSM/legacy-compat) with no
  core change, and the override test proves it. never log hash/plaintext; password policy applied
  server-side at set-time; policy is per-tenant (JSON on `directory.tenants`), enforced here,
  consumed by M2 verify. Verify-after-create unit tests. Hashes are secrets: a rotated hash row
  is deleted/cleared, not retained.
- **Extensible-by-design (enterprise open source).** Asmita is a platform *different kinds of
  organizations* ship and extend; the extension surface is folded in from the start
  (design-grill §0 filter): the credential `Hasher` is the first user-visible seam proven by a
  `plugins/` override test; authZ `Check`, OIDC/SAML wrappers, and provisioning Mapper follow at
  their parts (D007 §7.12). Everything swappable sits behind **interface + registry + default**;
  anything deliberately sealed (attribute validators stay compiled, not a pluggable DSL) says so
  explicitly with the reason.
- **Idempotency (M1.5).** Admin mutations accept a client-supplied idempotency key
  (uuidv7, gateway-carried); in-tx lookup/insert in an `directory.idempotency_keys` table keyed
  (tenant_id, key) so a replays returns the same result/audit without double-write — same
  pattern M0.6 used for event dedupe, now on the write path.
- **Small footprint.** Only new modules/lib: `modules/directory` (+ a tiny `TenantCtx` helper
  inside it, or `libs/` if the gateway needs it before M2 — decide at M1.1 build; default
  module-internal). No new external deps beyond already-adopted `golang.org/x/crypto` argon2id.
- **What was deliberately left out:** tenant settings hierarchy/overrides (M5.4), group
  membership roles vs RBAC groups (M3), SCIM (M4), LDAP (M2.x), soft-delete/erasure policy
  automation (M6.1) — status field only, no hard-delete paths yet.

## 5. Standards adherence

| Standard / convention | How this design adheres | Where it applies later |
| --- | --- | --- |
| NIST 800-63B / ASVS 5.0 | **argon2id default**, PBKDF2 (SP 800-132) as registered seam alternative for FIPS-bound orgs, default password policy target 15 chars (per-tenant config), deny-closed absent-context RLS | M2, M6.1 |
| STRUCTURE rules 4/7/8/11 | events-only cross-module contract; audit append-only (audit-only seam keeps the invariant for non-event mutations); tenant_id+region on every row; RLS role split (tenant_app vs system_batch pools); idempotent SQL (incl. `DROP POLICY IF EXISTS`+`CREATE` for RLS policies — rule 11 drop-then-create) | everywhere |
| D007 / research | pooled tenancy + `SET LOCAL` + `FORCE` + `NOBYPASSRLS`; events `iam.v1.*`; audit metadata-only | M2–M6 |
| GDPR-aligned | sensitivity classifications on attributes (PII); metadata-only audit (no credential material) | M6.1 erase-vs-retain |
| Go idiom / small-libs | stdlib + `x/crypto` only; pgx Tx for atomicity; no framework | all |
| Open-source extensibility | seam-first posture (interface + registry + default, `plugins/` override proof); small-libs policy so a swapped lib stays contained; stable `iam.v1.*` + `contract/` surface | M2/M3/M4 seams (D007 §7.12) |

Honest gaps: no data-residency/region-routing automation yet (single region; `region` column
present), no RBAC on the admin API until M3 (admin CRUD is trusted-path/dev until then,
documented in §6/§8).

## 6. Attack vectors (design perspective)

| # | Vector / threat | Why it applies | Mitigation in this design | Residual risk |
| --- | --- | --- | --- | --- |
| 1 | Pooled-connection tenant leak (`SET` not local on a recycled conn) | the #1 Go+pgx RLS footgun | every query path through `TenantCtx` wrapping `pgx.Tx` + `SET LOCAL` **at tx start, on every tx** (overwrites any stale value from a recycled conn); `FORCE ROW LEVEL SECURITY` + `NOBYPASSRLS` tenant_app role; a missing `SET` ⇒ `current_setting` NULL ⇒ 0 rows; M1.6 misused-pooler test (pre-set `SET` on a conn, then a request that never gets a fresh `SET LOCAL`) | Low (wrapper discipline; single internal path) |
| 2 | Client-supplied tenant context (header/query) | dominant IAM breach pattern | tenant resolved at gateway from verified session/token only (M2); M1 admin path is internal/env-stubbed dev-only (D006 precedent, audited); no `X-Tenant-ID` anywhere | Low (until M2, the admin API is dev-only) |
| 3 | IDOR: foreign user/group by id within same tenant request stream | business table PKs guessable | tenant_id always in WHERE/INSERT; RLS second net; non-sequential (uuidv7) ids; M1.6 cross-tenant tests | Low |
| 4 | Password/credential leak into logs/audit | hashes/secrets must never appear | audit payload = metadata only (subject/action/resource); never hash or plaintext; test asserts absence | Low |
| 5 | Unbounded input into attribute jsonb | sizes/depth/aliasing | server-side validation by schema kind + max lengths + rejected deep nesting; validation compiled, no eval | Low |
| 6 | Schema tampering (changes bypassing requiredness/sensitivity) | attribute schema is trust-bearing | published as **append-only immutable versions** (no in-place overwrite of history), changes audited in-tx; sensitivity/read-only server-enforced at read/write | Low–Med until M3 visibility |
| 7 | `system_batch` role escaping its plumbing (misused on request path / bad pool config) | BYPASSRLS is a powerful capability | system role + pool are wired only for the mapped instance-level jobs (relay, migrate/seed, checker, backup, fixtures); never passed tenant context to it; one pool per role, verifiable by role name in connection config; boundary test asserts request path uses `tenant_app` only | Low (config + code-review surface) |

## 7. Grill verdict

*(Round 1 self-grill and Round 2 independent critic run here against this draft, per
`design-grill` skill; filled in below — see §7.x.)*

### 7.1 Restatement

As §1: new `modules/directory` owning tenants/users/groups/memberships/attribute
schema/credential hashes, tenant-isolated by pooled RLS, mutations atomic with outbox+audit,
admin CRUD via gateway+contract, argon2id credentials, isolation matrix + backup/PITR proof.

### 7.2 Self-grill answers (Round 1)

1. **Simplest version shipping exit criteria?** One new module + schema `directory` (incl.
   directory-owned outbox); reuse D006 audit record seam (append-only + `RecordAudit`); admin
   CRUD behind gateway contract; isolation matrix + `make check`.
   Deletable: nothing yet in module — keep tables to the M1 scope; no settings engine, no
   cascade/provisioning side-effects.
2. **Two alternatives + cost?** (a) schema-per-tenant now — rejected: fan-out migrations,
   catalog bloat, search_path/pooler interactions, no regulated tenant demands it at this stage
   (ADR documents trigger); (b) silo/DB-per-tenant now — rejected: N-deployment ops burden with
   no compliance driver; both remain the documented escalation path. Cost of (a)/(b): if a
   regulated tenant appears early, we retrofit — the ADR spells the retrofit trigger so it is
   decision-ready, not code.
3. **Breaks first at 10x?** Single-table write contention on `directory.users`/`directory.memberships` under
   one tenant; outbox relay throughput (per-module outbox at M1.7 spreads load, D006 §7 Q3);
   RLS policy scan on wide tenant lists → tenant_id-leading composite indexes on all directory
   tables (M1.2); decision/cache is M3.
4. **Contract/version impact?** New subjects `iam.v1.user.created/updated/status_changed/
   deleted` shipped at M1.7, plus **`iam.v1.group.*`, `iam.v1.membership.*`,
   `iam.v1.attribute_schema.*` reserved in the event catalog now** (so no M1 mutation is
   audit/event-less); envelope unchanged (`libs/evbus`); **`modules/audit/contract` gains
   `RecordAudit(ctx, tx, entry)`** (audit-only path; additive, `Record` untouched); no OpenAPI until
   M5.2; `modules/directory/contract` introduces admin DTO interfaces (zero deps).
5. **Immutability?** Everything recorded stays append-only: audit rows (existing guarantee),
    attribute-schema **published versions are append-only immutable rows** (no in-place overwrite
    of history), credential verifier rows are per-change records (a rotated hash is
    active-row-replaced; superseded rows are deleted/cleared — hashes are secrets, not history),
    no soft-delete toggle on audit. Idempotency rows are state (may be updated to "replayed"),
    never audit.
6. **Every row `tenant_id`+`region`?** Yes on all business tables (`directory.users/groups/
   memberships/credentials/attribute_schema/idempotency_keys`); `directory.tenants` carries `region`
   and is itself the namespace root (no tenant_id — it *is* the name), documented exception.
7. **PEP/PDP deney-closed?** M1 admin path gated dev-only (documented); tenant bound by gateway
   verified identity from M2; PDP/Ckz is M3 — for M1 the "PDP" is RLS absent-context ⇒ deny.
8. **Secrets/PII?** Credential hashes env-stored only in DB with no logging; attribute schema
   marks sensitivity (PII); no new secrets; no secrets in repo.
9. **Another module's DB?** No. Directory reads/writes only schema `directory` (incl. its own
   `directory.outbox`); append-only audit written via `modules/audit/contract` seam on the shared
   local tx (that is the D006-approved design, not a cross-schema query).
10. **Write+outbox+audit in ONE tx?** Yes — mandatory: business row + `directory.outbox` row in
    the directory-local tx, audit log via the D006 recorder seam on that same tx. Mutations
    without an event subject still audit in-tx via `RecordAudit`.
11. **Layout holds?** Yes: new module go.mod + go.work; `libs/` only if the tx wrapper is shared
    before M2 (default: keep the wrapper inside the module; extract to `libs/` at second user).
12. **SPI seams where extensible?** Yes — the directory **`Hasher` seam** ships at M1.4
    (interface + registry + default argon2id + PBKDF2/scrypt as registered alternatives +
    override test), fulfilling D007 §7.12 without preempting extent elsewhere. Attribute
    validators stay compiled, not a pluggable DSL — deliberate.
13. **Deps justified?** `golang.org/x/crypto` argon2id only (already in STRUCTURE §5); pgx/chi/
    migrate/uuid all adopted. stdlib covers the rest (json, crypto/rand for keys).
14. **LOC?** Minimal: 1 module + 6–8 tables, one migration set, gateway admin routes over
    contract interfaces; reuse D006 recorder. No scaffolding of M2/M3 shapes.
15. **Demo/verify + rollback?** `make check` + M1.6 isolation matrix printed in CI; demo:
    seeded two tenants, admin CRUD round-trip audited, cross-tenant denied; `make demo`
    extended when M1.5 lands. Rollback: drop module (no consumers yet) or keep schema unused;
    RLS is additive to the existing schema.
16. **Which MILESTONES task?** Part 2 M1.1–M1.8 (issues #70–#77) — the exact rows above
    (§1 deliverables); without it there is no M2 store.

### 7.3 Round-2 independent critic

*Ran via the `design-critic` agent (generator ≠ evaluator) against drafts; findings quoted from
this doc, all applied above; the two-remaining open items (T3 tenant context, C1/C2/C4 shape)
were settled by the user (§8 Q2–Q5).*

| # | Severity | Finding (quote) | Applied as |
| --- | --- | --- | --- |
| T1 | **blocker** | cross-tenant jobs (outbox relay drain, audit-lag checker, migrator/seed, backup, test fixtures) have no tenant context — a single NOBYPASSRLS role makes them silently see 0 rows; role/policy design absent from §5/§1 | §1 M1.1, §3 (role matrix row), §4 (two roles/two pools), §6 row 7 |
| T2 | blocker (wording) | "stale/missing `SET` ⇒ 0 rows" was imprecise — a *stale-but-valid* `SET` yields that tenant's rows; the guarantee is *missing* config ⇒ NULL ⇒ 0 rows + every tx re-runs `SET LOCAL` | §4, §6 row 1 reworded |
| T3 | question | how does M1 derive per-tenant context pre-M2 (session)? | **user decision (§8 Q2)** — operator-env stand-in (D006 precedent) + store-level isolation matrix; token/session binding at M2 |
| C1 | major | "No new outbox machinery in this module" contradicted STRUCTURE §7 / D006 §3 (per-module outbox) | **user decision (§8 Q3)** — directory-owned outbox adopted, §2/§3/§4 updated |
| C2 | major | `Record(tx, entry)` always pairs outbox+audit; audit-only mutations have no path | **user decision (§8 Q4)** — `RecordAudit` added to audit/contract + subjects reserved |
| C3 | major | D007 §7.12 hasher seam silently missing from grill answer 12 | applied (§1 M1.4, §3, §4, §5, Q12) |
| C4 | major | §1 "row-versioned" vs §7.2-Q5 "no in-place overwrite of history" contradicted | **user decision (§8 Q5)** — append-only immutable published versions |
| C5 | minor | schema-name drift `id.` vs `directory` in early draft | applied — all `directory.*` |
| O-pool | minor | system-role pool did not exist as a concept | §1 M1.1 + §4 + §6 row 7 now name it |

**Verdict (round 2):** `APPROVED WITH CHANGES` — pending user review (§9); user decisions Q2–Q5
in §8 are the settlement record for the open items.

## 8. Counter-questions & corrections

> Record of the **user's** counter-questions and decisions (each with the resulting change).
> The agent's own confirmation questions are asked in chat directly — never planted here.

| # | Question (user, date) | Answer | Resulting change to this doc |
| --- | --- | --- | --- |
| 1 | Extensibility/seams: has Asmita considered plug-and-play so orgs can extend, and is argon2 the right top hash choice vs PBKDF2? (2026-10-07) | **Ship the `Hasher` SPI seam at M1.4 (recommended)**; **argon2id is the consensus top default (PHC winner, memory-hard, OWASP/NIST-aligned)**; **PBKDF2 (NIST SP 800-132 / FIPS-friendly) + scrypt kept as registered alternatives behind the seam** so an org plugs in its compliance-preferred KDF with zero core change; enterprise open-source posture adopted into the design process (extension filter added to `design-grill` §0) | §1 M1.4 scope, §3 options (KDF row + credential table rationale), §4 (SPI seam bullet + extensible-by-design bullet), §5 (NIST/PBKDF2 + extensibility rows), §7.2 #12; skills updated |
| 2 | Pre-M2 tenant context: M1.5 CRUD + M1.6 isolation run per-tenant before any session exists — how? (2026-10-07) | Tenant context in M1 comes from **operator env config** (D006 §2 precedent, `AUDIT_TENANT_ID`/`REGION` family), never request input; the two-tenant isolation matrix is proven at **store/service level**, not the HTTP wire. Session/token-derived tenant (M2) stays the binding gate. M1 admin path is dev-only + audited | §1 M1.1, §4 (env stand-in), §6 rows 1/2 |
| 3 | Outbox ownership: reuse `audit.outbox` or own outbox per module? (2026-10-07) | **Directory-owned outbox** — STRUCTURE §7 / D006 §3 "any module that later needs its own outbox (M1.7 events) replicates the pattern in its own schema"; relay via `libs/spi.Publisher`, default inbox publisher in audit | §1 M1.5/M1.7, §2, §3 (row), §4, §7.2 Q9/Q10 |
| 4 | Audit-only mutations: every M1.5 mutation is audited, but only user-lifecycle events ship by default (C2) (2026-10-07) | **Add `RecordAudit(ctx, tx, entry)` to `modules/audit/contract`** (audit-only path; audit/event-less mutations still audited in-tx) **and reserve `iam.v1.group.*`, `iam.v1.membership.*`, `iam.v1.attribute_schema.*` in the catalog now** — every M1 mutation is both audited and evented; no fake "deferred" gap | §1 M1.5/M1.7, §7.2 Q4/Q10 |
| 5 | Attribute-schema history: in-place row-version vs append-only versions (C4) (2026-10-07) | **Append-only immutable versions table** — each published schema version is an immutable row (version + compiled-validator hash + policy); M3.4 visibility + M4.2 SCIM mapping bind to stable versions; no in-place overwrite of history (matches D007) | §1 M1.3, §4 Q5 wording, §6 row 6 |

| # | Question (user, date) | Answer | Resulting change to this doc |
| --- | --- | --- | --- |
| 6 | Region as data-residency/GDPR/PII lever, extensible registration, region-scoped clients and auth flows (2026-10-08) | **Approved as a research track, not M1 scope.** The `region` column is the future data-residency/PII/GDPR lever (single region today, no routing automation — honest gap, §5); registration/extensibility and region-scoped clients/auth flows are deferred design input captured in a dated research note (2026-10-08) so M1 does not front-run them | §9 approval; research note `docs/research/2026-10-08-region-gdpr-residency-registration.md`; feeds M2 (OIDC doc), M5.4, M6.1 |

## 9. Approval record

| Date | Who | Decision | Evidence |
| --- | --- | --- | --- |
| 2026-10-08 | user | Status → `APPROVED` — both grill rounds (self + independent critic) done, all critic findings applied or settled by user decisions §8 Q1–Q5; future research track (region/GDPR/registration extensibility) logged as §8 Q6 | chat |

## 10. Consequences & rollback

- **Becomes harder:** adding RBAC/groups-as-roles semantics after M3 (groups stay affiliation
  until then — cheap to extend, not to re-shape); renaming the `directory` module after M2
  consumers exist. Watched via CI boundary test + event `v1` subjects.
- **Rollback:** remove `modules/directory` from `go.work` + `cmd/asmita`, drop schema (or keep
  unused); events `iam.v1.*` unused on the outbox by any consumer until M2 — no replay risk.
- **Proof:** M1.6 isolation matrix (Deny: cross-tenant via pooler `SET`, client header, missing
  context) · M1.5 CRUD round-trip + replayed idempotency · M1.7 event in-tx + dedupe · M1.8
  PITR rehearsal RPO/RTO log · `make check` green.