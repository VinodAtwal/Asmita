# 009 — M1.2 Directory data model (users, groups, memberships)

- **Status**: APPROVED (2026-10-08, user)
- **Depends**: M1.1 `[x]` (tenancy/RLS foundation, ADR 001) · **Approval of this doc before any code** (AGENTS gate)
- **Upstream**: D008 (identity & directory, `APPROVED`) — this doc fixes only the data-model detail D008 §1 M1.2 left open: the exact `users` / `groups` / `memberships` schema, lifecycle statuses, and per-table RLS/grants.
- **Research track**: `docs/research/2026-10-08-technical-ory-keycloak-identity-modeling.md` (ORY Kratos + Keycloak, deep-research) — every option in §7.4 cites it.

## 1. Restatement

**Goal** — schema v1 for `directory`: three tenant-scoped business tables (`users`, `groups`,
`memberships`) with account-lifecycle `status`, fully RLS-enforced for the `tenant_app` role
and privileged for `system_batch`, tenant_id-leading indexes, idempotent migration
up→down→up. Every constraint D008 already fixed is inherited verbatim.

**Non-goals** — attribute schema/validation (M1.3), credentials + `Hasher` seam (M1.4), admin CRUD
API + idempotency + audit/outbox (M1.5), events outbox (M1.7), RBAC/groups-as-roles (M3,
D008 §10 "groups stay affiliation"), hard-delete/erasure paths (status field only, no hard-delete
paths yet — D008 §4), SCIM/LDAP/provisioning.

**Contract impact** — db: `users`, `groups`, `memberships` + indexes + RLS policies + grants ·
events: none shipped (subjects `iam.v1.user/group/membership.*` already reserved, D008 §1 M1.7)
· openapi: none.

**Extension surface (design-grill §0)** — *no new SPI seam*; the swappable things born later
(credential `Hasher` M1.4, authZ `Check` M3) are D008/D007 seams, not schema. **Explicitly sealed**
with reason:
- Attribute validation stays **compiled, not a pluggable DSL** (D008 §4: "compiled, not eval'd… no
  DSL eval" — a validator seam would be a second implementer with no consumer yet; extract at M1.3
  second use, rule 10).
- Membership semantics (a `memberships` row, not arrays/roles) is **sealed as affinity**: M3 turns
  groups into roles/BF-roles without re-shaping this table (D008 §10).
- The RLS-per-table policy block is defensive depth on top of the real boundary — **the tenancy
  boundary is the schema's `tenant_id` column + per-tenant queries through TenantCtx**; RLS is the
  second gate, and the escalation/emergency path is ADR 001 (tenant-per-pool), not policy edits
  (round-2 F9). Policy changes remain migration-owned SQL.

## 2. Constraints inherited from D008 (quotes)

- §1 M1.2 — "directory data model: `users`, `groups`, `memberships`, account lifecycle/status, migrations schema v1".
- §4 — "**Tenancy first**… Every directory table carries `tenant_id` + `region`"; "no hard-delete paths — status field only".
- §3 / §6 row 1 — RLS `FORCE` + `NOBYPASSRLS` tenant_app role + tx-local `SET LOCAL`; **a missing `SET` ⇒ `current_setting` NULL ⇒ 0 rows**.
- §1 M1.1 / §3 / §6 row 7 — `system_batch` (BYPASSRLS) is plumbing for relay/migrate/seed/backup/fixtures, never the request path.
- §7.2 Q3 — "tenant_id-leading composite indexes on all directory tables".
- §3 — jsonb envelope: "`user_metadata` + `app_metadata` jsonb columns; validation from per-tenant schema compiled server-side".
- STRUCTURE rule 11 — idempotent SQL, drop-then-create for policies.

## 3. Schema v1 (migration `000002_directory_data_model`)

All: `id uuid PK` (UUIDv7, minted by `libs/ids`), `tenant_id text NOT NULL`, `region text NOT NULL`,
`created_at timestamptz NOT NULL DEFAULT now()`, `updated_at timestamptz NOT NULL DEFAULT now()`
(app-maintained: the M1.5 write path stamps it, like Kratos/Keycloak.26.6 — no trigger object,
rule 10).
`FORCE ROW LEVEL SECURITY` on every table; policy `<t>_tenant` on the `tenant_id` predicate
(`USING` + `WITH CHECK`), drop-then-created. `tenant_id`-leading index on every table (isolation
scans, D008 §7.2 Q3): a plain `(tenant_id, id)` UNIQUE is redundant with the PK + tenant predicate
on tables that already carry a tenant-leading unique/index (round-2 F8) — see §7.4 decision D.

### `users`
| column | notes |
| --- | --- |
| `id` | uuidv7 |
| `tenant_id`, `region` | rows under TenantCtx |
| `email` | `text NOT NULL` — canonical contact + **merge key** (decision F/F3); **uniqueness is code-enforced** at the M1.5 write path, *no DB constraint* (decision A) — the Kratos pattern: app conflict-check in-tx, DB uniqueness comes with the typed `identifiers` table at M1.4 |
| `name` | display name, `text NOT NULL` |
| `status` | `CHECK (status IN ('active','disabled','deleted'))`, `NOT NULL DEFAULT 'active'` |
| `user_metadata` | `jsonb NOT NULL DEFAULT '{}'` — user-writable, non-sensitive (D008 §3/§4 trust split) |
| `app_metadata` | `jsonb NOT NULL DEFAULT '{}'` — admin/application-writable, may be access-impacting |
| timestamps | `created_at`, `updated_at` |

Unique-email nuance: **uniqueness is a code concern, not a schema object** (decision A) — the M1.5
write path normalizes (lower+trim) and conflict-checks live rows in the same tx, Kratos
`ConflictingIdentity` style; **no DB unique constraint or index on `users.email` in M1.2**. DB-level
uniqueness arrives where it belongs at M1.4, on the typed `identifiers` table
`UNIQUE (tenant_id, type, normalized_value)` (decision G). Consequence: reuse-after-tombstone is
free at the DB layer (the app just skips rows with `status='deleted'`), and there is no shadow
column/no `ensureEmailConstraint`-style repair path (research report §3–§4 round-2 F1).

### `groups`
| column | notes |
| --- | --- |
| `id` | uuidv7 |
| `tenant_id`, `region` | |
| `name` | `UNIQUE (tenant_id, name)`; mutable (rename allowed) |
| `description` | `text NOT NULL DEFAULT ''` |
| `status` | `CHECK (status IN ('active','deleted'))`, `NOT NULL DEFAULT 'active'` |
| timestamps | |

### `memberships`
| column | notes |
| --- | --- |
| `id` | uuidv7 (first-class entity → `iam.v1.membership.*` subject, D008 §1 M1.7) |
| `tenant_id`, `region` | |
| `user_id` | `uuid NOT NULL REFERENCES users(id)` |
| `group_id` | `uuid NOT NULL REFERENCES groups(id)` |
| `status` | `CHECK (status IN ('active','revoked'))`, `NOT NULL DEFAULT 'active'` |
| timestamps | |

- **Unique**: partial `UNIQUE (tenant_id, user_id, group_id) WHERE status = 'active'` — the
  only model compatible with it is **revoke = UPDATE the active row to `'revoked'` (one rewrite,
  audited at M1.5), re-join = INSERT a fresh active row** (round-2 F2). This keeps every state
  row as history (D008 §4 "no hard-delete paths"); "immutable" here means profile columns are
  never rewritten and a re-join is a new row, not that the revoke transition never happens.
  Keycloak's `USER_GROUP_MEMBERSHIP` is the opposite pole — hard DELETE on leave, zero history
  (research report §5).
- **Indexes**: `(tenant_id, group_id)` (group roster) + `(tenant_id, user_id)` (user's groups).
- Same-schema FKs only (STRUCTURE rule 2 — no cross-schema FK). Under `tenant_app`, RLS
  guarantees a tenant only ever references its own `users`/`groups` (WITH CHECK on writes; SELECT
  policy on read of parents during implicit FK checks). `system_batch` is BYPASSRLS trusted
  plumbing (D008 §6 row 7) — a fixture/seed intentionally may reference across tenants (round-2
  F11).

### RLS + grants (per table)
- `ALTER TABLE … ENABLE/FORCE ROW LEVEL SECURITY`.
- `DROP POLICY IF EXISTS <t>_tenant ON <t>;` then `CREATE POLICY <t>_tenant USING
  (tenant_id = current_setting('app.tenant_id', true)) WITH CHECK (tenant_id =
  current_setting('app.tenant_id', true))` — statement-level idempotent, 000001 style (round-2 F5).
- Every `CREATE TABLE` / `CREATE UNIQUE INDEX` / `CREATE INDEX` carries `IF [NOT] EXISTS`
  (rule 11); `tenant_app` grant is re-run unconditionally (idempotent by nature).
- Grants: `tenant_app` → `SELECT, INSERT, UPDATE, DELETE` (M1.5 CRUD needs the write set; RLS is
  the only gate); `system_batch` → `ALL` (seed/backup/fixtures). `GRANT USAGE ON SCHEMA
  directory` already exists from 000001 (idempotent re-grant is harmless).
- Down migration: `DROP TABLE IF EXISTS directory.memberships, directory.users, directory.groups
  CASCADE` in that order — policies, indexes, RLS `FORCE`, and grants die with the tables (no
  guardable pre-state to un-guard; round-2 F5). Roles untouched (000001 owns them).

## 4. Alternatives considered

| Option | Why considered | Verdict |
| --- | --- | --- |
| `groups` as an array column on `users` | fewest tables | **rejected** — memberships are a real subject (`iam.v1.membership.*`), normalization keeps roster scans + eventual role data separable, and re-join history is impossible in an array |
| Membership = hard DELETE row | simplest; **this is exactly Keycloak's `USER_GROUP_MEMBERSHIP`** | **rejected** — D008 §4 "no hard-delete paths"; revocation must be auditable history (M1.7 event); Keycloak provably cannot answer "was user X in group G historically" (research report §5) |
| Membership = no transition ever (add-only) | auditable | **rejected** — status exists, so the only real question is the transition; revoke = UPDATE, re-join = INSERT is the design (§3) |
| Email uniqueness = full `UNIQUE (tenant_id, email)` + partial index | belt-and-braces | **rejected** — contradictory: the full constraint silently defeats the partial index; Postgres UNIQUE constraints cannot be partial, only an index (round-2 F1) |
| Email uniqueness mechanism = partial index vs Keycloak-style shadow column vs Kratos side-table identifiers vs **code-enforced** | see §7.4 decision A | **code-enforced** — no DB constraint in M1.2 (`users.email` is contact + merge key, not a login boundary); DB uniqueness comes with the M1.4 typed `identifiers` table. Not "DB has no answers" — the DB still owns tenancy isolation (RLS), membership invariants (C), and the M1.4 identifier uniqueness; identity policy (which fields unique) is code/config because the enabled set is per-tenant and plug-and-play (research §3) |
| Email case policy = app-only normalize vs `CHECK (email = lower(email))` vs `UNIQUE (tenant_id, lower(email))` | see §7.4 decision B | **app-only normalize (B1)** — `lower()`+`trim()` at write in the M1.5 path; no CHECK. Matches both upstreams (Kratos/Keycloak are app-normalize-only); the CHECK was the DB owning case-folding for `system_batch` too, but per decision A email stays code-owned (research report §3) |
| Global unique email | false uniqueness | **rejected** — multi-tenant: two tenants legitimately share `a@b`; `UNIQUE (tenant_id, email)` is the tenant-scoped truth |
| Postgres `ENUM` for `status` | strict typing | **rejected** — `ALTER TYPE … ADD VALUE` in a running cluster is heavier than a `CHECK` + migration; statuses are few and app-enforced (directory/contract constants); CHECK is trivially idempotent and re-runnable (rule 11) — and both upstreams prove a status column without a CHECK lets out-of-band writers persist junk (Kratos `state` has no CHECK, research report §7) |
| `(tenant_id, id)` UNIQUE on every table | tenant-leading composite (D008 §7.2 Q3) | **dropped** — redundant with PK + tenant predicate on tables that already have a tenant-leading unique/index; id lookups use the PK (round-2 F8; see §7.4 decision D) |
| No jsonb columns until M1.3 | defer | **rejected** — the trust-split columns are *part of* the users shape (D008 §3), M1.3 adds what *validates* them |

## 5. Security posture (extends D008 §6)

- RLS rows 1/3/7 inherited: every row bound by `tenant_id = app.tenant_id` (missing ⇒ NULL ⇒ 0
  rows / failed `WITH CHECK` ⇒ deny); uuidv7 ids (no IDOR); tenant_id always in INSERT filters.
- New-member-specific: under `tenant_app`, `memberships` FKs cannot cross tenants because every
  insert is tenant-bound by `WITH CHECK` and the parent SELECTs are policy-filtered — a cross-tenant
  membership is a direct `WITH CHECK` violation. (`system_batch` is BYPASSRLS and may seed
  cross-tenant fixtures by design — trusted plumbing, D008 §6 row 7.)
- `updated_at` is the only mutable column surface on users/groups (app-maintained); the sole
  membership mutation is the active→revoked `status` transition (one UPDATE per row; re-join is a
  fresh INSERT), audited at M1.5. Nothing in §5 reaches another module's DB.

## 6. Extensibility (design-grill §0 answers)

- **Seam check**: nothing swappable here — schema + RLS are the substrate; the seams land at
  M1.4 (`Hasher`) and M3 (`Check`), already designed, with registry + default + override proof.
- **Default check**: n/a for schema.
- **Swappable-libs check**: no new libraries (sql only).
- **Contract check**: no event/OpenAPI change; `iam.v1.*` reservations are unchanged.
- **When NOT to build a seam**: validator-as-seam explicitly sealed now — one implementer
  (compiled validator) + zero consumers until M1.3 (rule 10). Stated, not silently skipped.

## 7. Grill

### 7.1 Restate
As §1 — three RLS-bound tenant-scoped tables + lifecycle status + grants + indexes; no seams, no
events, no API; idempotent up/down/up; inherited = all D008 constraints.

### 7.2 Self-grill (round 1)
1. **Simplest shipping exit criteria?** One migration `000002` (up+down) + one integration test
   proving the three tables isolate under `tenant_app` and seed under `system_batch`. Deletable:
   no extra indexes beyond §3; no triggers (updated_at stays app-maintained).
2. **Two alternatives + cost?** (a) array-column groups — rejected above; cost: cobbling a fake
   membership subject later for M1.7 events. (b) status as enum-type — rejected; cost: heavier
   ALTER TYPE at M2 if a status lands. Rejection costs are schema-only, no product risk.
3. **Breaks first at 10x?** (a) member count under one group: `groups`-roster scans covered by
   `(tenant_id, group_id)`; (b) RLS policy scan on wide tenant lists: tenant_id-leading composites
   (D008 §7.2 Q3); (c) email uniqueness is code-enforced (decision A), so the 10x risk is the
   M1.4 `identifiers` unique index, not `users.email` — revisit at M3/M5.4.
4. **Contract/version?** None — no subjects/OpenAPI touched; reservations unchanged.
5. **Immutability?** Memberships are status-transition history: the only mutation is
   active→revoked UPDATE, a re-join is a fresh INSERT (round-2 F2); users/groups mutable surface =
   profile/name/status (audited at M1.5); tombstones via status never hard-delete.
6. **Every row `tenant_id`+`region`?** Yes — all three tables; only `directory.tenants` keeps the
   documented root exception (D008 §3/§7.2 Q6).
7. **PEP/PDP deny-closed?** M1 PDP = RLS absent-context (0 rows / failed WITH CHECK on write ⇒
   deny, D008 §6 rows 1/2). M3 PEP is the future gate. Residual edge: `app.tenant_id=''` would
   act as a tenant — mitigated by `CHECK (tenant_id <> '')` (round-2 F12).
8. **Secrets/PII?** No secrets. PII: `email`; metadata columns will carry schema-marked
   sensitivity at M1.3 — classification machinery is M1.3's job, not this migration.
9. **Another module's DB?** No — schema `directory` only.
10. **Write+outbox+audit in ONE tx?** Outbox/audit wiring is M1.5; this migration adds no object
    that conflicts with a single local tx (all writes happen on `pgx.Tx` from `TenantCtx`).
11. **Layout?** Holds — same module/Libs/go.work already wired by M1.1; only migration files +
    the M1.2 test file + Makefile `migrate` direction param added (round-2 F3).
12. **SPI seams?** None new; validator seam explicitly sealed (§6, rule 10). Meets §0.
13. **Deps?** None new (SQL only).
14. **LOC?** ~110 SQL lines (up+down) + ~140 test lines + the `migrate` direction param; no code
    in `internal/`, no handlers.
15. **Verify/rollback?** Verify: real up/down/up exercised **inside** `make test-integration`
    (migrate up → data-model assertions → migrate down → migrate up → assertions green) — the
    `make migrate schema=directory up` target hardcodes `up` only (round-2 F3), so the test itself
    replays the cycle (mirrors `migrate_integration_test.go`). Rollback: `down` restores schema to
    M1.1 state; no consumers yet.
16. **Which task?** M1.2 (issue #71) — Milestones row "1.2 Directory data model … migrations
    schema v1 [Depends 1.1]".

### 7.3 Round-2 independent critic

Run by the `design-critic` agent (generator ≠ evaluator) after the original draft. Every finding
quotes the doc; corrections are applied in §3–§6 above. Full reasoning in the research report +
this table.

| # | Severity | Finding (quote) | Applied as |
| --- | --- | --- | --- |
| F1 | major | Email uniqueness self-contradictory: `UNIQUE (tenant_id, email)` + partial index `WHERE status <> 'deleted'` — the full constraint defeats the partial index; Postgres UNIQUE constraints cannot be partial (009:56,63-64) | §3 `users.email` — resolved by decision A (2026-10-08): **no DB unique at all**, uniqueness code-enforced; NOT NULL |
| F2 | major | Three "no row is ever rewritten" claims incoherent with `UNIQUE … WHERE status='active'`: revoke must be UPDATE active→revoked, re-join = INSERT (009:111,124-126,155-156) | §3 memberships, §5, §7.2#5 — status-flip model stated once |
| F3 | major | Done-when proof command `make migrate … up→down→up` doesn't exist: Makefile hardcodes `up` (009:171-173) | §7.2#15 — real up/down/up replayed **inside** `make test-integration` (mirrors `migrate_integration_test.go`); optional `direction` param on the `migrate` target |
| F4 | major | Test plan doesn't prove "model matches identity directory doc": no assertions for status CHECK rejection, email reuse, duplicate-active-membership, cross-tenant FK, without-WITH-CHECK deny, grants (009:145-146) | §7.2#15 → assertion list promised in the M1.2 test § (below) |
| F5 | minor | Idempotency asserted but not statement-level; down not re-run-safe (009:41,97-98,102-103) | §3 RLS — `DROP POLICY IF EXISTS` + `IF [NOT] EXISTS` everywhere; down = `DROP TABLE IF EXISTS … CASCADE` |
| F6 | minor | `email` nullability + case normalization unspecified (009:56) | §3 `email text NOT NULL`; case policy = §7.4 decision B (app-normalize only, per decision A) |
| F7 | minor | `updated_at NOT NULL` no default — every insert must supply it (009:46) | §3 `DEFAULT now()` (app still overwrites) |
| F8 | minor | `(tenant_id, id)` UNIQUE redundant with PK + tenant predicate; cost = one index per write (009:48-49) | §3 — dropped; tenant-leading comes from the business unique/index; §7.4 decision D |
| F9 | minor | §0 "RLS policy block *is* the org extension surface" contradicts ADR 001:37 ("RLS superseded by schema boundary") | §6 — reworded: RLS = defensive second gate; boundary = tenant_id column |
| F10 | minor | Citation hygiene: D008 §10 not §4 for "groups stay affiliation"; "BF-roles" undefined; README lines contradict no-code scope (009:16,30,167) | §7.1 wording; doc §1 fixed; README left for the M1.2 change (documented in §10) |
| F11 | minor | "FKs cannot cross tenants" true only for tenant_app; system_batch is BYPASSRLS (009:121-123) | §3 + §5 — qualified to `tenant_app` |
| F12 | low | Empty-string `app.tenant_id` acts as a tenant (policy + no guard in `tenancy.Begin`) (009:97-98) | §7.2#7 — `CHECK (tenant_id <> '')` on all three tables |

**Verdict (round 2):** `APPROVED WITH CHANGES` — architecture sound, parent-consistent, defects
internal-consistency + proof-plan; all F1–F12 applied above. Re-grill deltas folded in (email
uniqueness, membership model, migration verification); no new open risks.

#### M1.2 test — schema-conformance assertions (from round-2 F4)
`data_model_integration_test.go` (two tenants A/B, `tenant_app` via TenantCtx, `system_batch` via
SystemPool) asserts: (1) isolation sameness check (A cannot read/write B's rows, 0-row deny-closed
on missing context); (2) `INSERT` wrong `tenant_id` rejected by `WITH CHECK`; (3) `status` CHECK
rejects an illegal value; (4) schema-conformance for the code-enforced email rule (decision A): no
DB unique index exists on `users(email)`, so duplicates are insertable at SQL level — the *policy*
assertions (case folding, live-row conflict, reuse-after-tombstone) live in the later M1.5 write-path
test, not here; (5) duplicate `active` membership pair rejected, revoke→re-join OK (revoke UPDATE +
fresh INSERT); (6) `system_batch` seeds all three tables cross-tenant; (7) grant matrix (tenant_app
write set, system_batch ALL). Then migrate `down`→`up` re-run green.

### 7.4 Research read-across (deep-research 2026-10-08)

Dated report: `docs/research/2026-10-08-technical-ory-keycloak-identity-modeling.md` (per-axis
notes in the sibling folder). Every decision lists the options with evidence; recommendations are
the defaults the user picked on 2026-10-08 (where marked "user: recommended", the user accepted the
recommendation as-is, applying a code-over-DB principle to A/B/G).

| # | Decision | Options + reasoning | Recommendation |
| --- | --- | --- | --- |
| **A** | Email uniqueness mechanism | **(A1)** static partial unique index `(tenant_id, email) WHERE status <> 'deleted'` — one statement, reuse-after-delete built in, no repair path. **(A2)** Keycloak `EMAIL_CONSTRAINT` shadow column: app writes email-or-UUID into the unique key column; needs a lazy reconciliation pass (`ensureEmailConstraint`) when toggling — prior art that shows data-encoded predicates accumulate repair code. **(A3)** Kratos side-table: uniqueness on `identity_credential_identifiers (nid, type, identifier)`, email in `traits jsonb` — decouples email from identity but adds a table + normalization symmetry problem (traits keep case, side table lowercased). **(A4)** code-enforced: normalize + conflict-check in the write path, no DB constraint. | **A4 — decided 2026-10-08 (user): code-enforced.** Email is the M1.2 contact + merge key, not a login boundary; identity policy (which fields are unique) is plug-and-play per tenant (decision G) so it's code/config, not schema. DB uniqueness comes with the M1.4 `identifiers` table (A3's shape, where it belongs). Rounds 1–2 recommended A1; user replaced it — record stands (research §3–§4) |
| **B** | Email case policy | **(B1)** app normalizes (lower+trim) at write; DB trusts writers. **(B2)** + `CHECK (email = lower(email))` — DB rejects a non-lowercased write from ANY writer incl. `system_batch` seeds; both upstreams are app-normalize-only and share the resulting bypass trap. **(B3)** `UNIQUE (tenant_id, lower(email))` expression index — DB case-folds inside the index but stores raw case; subtle because Postgres unique-index comparison follows collation and the partial predicate must match the expression. | **B1 — decided 2026-10-08 (user): app-normalize only.** Matches Kratos/Keycloak; keep the write path as the single normalizer (decision A's code-owned email); the DB CHECK was dropped with the constraint (research report §3) |
| **C** | Membership revoke/re-join | **(C1)** revoke = UPDATE `status='revoked'`, re-join = INSERT (history + partial-index-compatible). **(C2)** hard DELETE (Keycloak) — no history, 2-column table. **(C3)** add-only never-revoke — can't express removal. | **C1 — decided 2026-10-08 (user: recommended)** — already fixed in §3; the membership partial unique IS a genuine cross-row invariant (unlike email policy), so the DB keeps it by design; C2/C3 recorded as rejected options |
| **D** | Tenant-leading index shape | **(D1)** `UNIQUE (tenant_id, id)` on every table (original draft) — redundant, one extra index per write. **(D2)** tenant-leading business unique/index only (`(tenant_id,name)`, `(tenant_id,user_id,group_id)`, `(tenant_id,user_id)`, `(tenant_id,group_id)`). **(D3)** nothing extra (PK-only) — violates D008 §7.2 Q3's isolation-scan intent. | **D2 — decided 2026-10-08 (user: recommended)** — D008 §7.2 Q3 means *tenant-leading composites*, which the business keys already provide; PK serves id lookups (round-2 F8) |
| **E** | `users.updated_at` | **(E1)** app-maintained, `DEFAULT now()` (Kratos stamps in persister, zero triggers; Keycloak writes `LAST_MODIFIED_TIMESTAMP` since 26.6 in Java, no trigger). **(E2)** DB trigger — adds an object; rule 10 points to app-maintained. | **E1 — decided 2026-10-08 (user: recommended)** — app-maintained; corroborated by both upstreams (research §5) |
| **F** | Cross-tenant identity: one human in many tenants | **(F1)** per-tenant personas only — Keycloak/Kratos default; "merge" happens at the edge (identity brokering, tenant-picker middleware), never in the DB. **(F2)** Auth0/WorkOS shared identity — one global `people` row + per-tenant memberships with per-membership roles; needs a **second D008 root exception** (a tenantless table, like `directory.tenants`) + RLS/allocation design; Keycloak's `FEDERATED_IDENTITY` merge bug shows the failure mode (research report §8). **(F3)** personas now + **reserve the merge key**: lowercased `email NOT NULL` (decision B) is the cross-tenant key; `idp_subject`/external-subject column + `identity_links` (tenant user → canonical subject) only when a real consumer appears (M2 tenant switcher / cross-tenant SSO session). | **F3 — decided 2026-10-08 (user)** — nothing in M1.2 forecloses shared identity; research-backed gap-fill §8 in the report |
| **G** | Login identifiers + per-tenant login policy | **(G1)** email column only — simplest, Keycloak-email-channel-shaped; username/phone become jsonb attributes; "login with username" needs an identifiers table later anyway. **(G2)** generic `identifiers` table now (Kratos-native): `identifiers (user_id, type CHECK (username|email|phone), value, normalized_value, verified)` + `UNIQUE (tenant_id, type, normalized_value)`; `users.email` replaced by a row — one model, all types, multi-email; cost is a bigger M1.2 + heavier M1.5 write path. **(G3)** hybrid: keep `users.email NOT NULL` as canonical contact + **merge key**; add the typed `identifiers` table + per-tenant login policy at **M1.4** (credential seam). The *enabled set* of unique identifiers is tenant-config (code — Keycloak `LOGIN_WITH_EMAIL_ALLOWED`, Kratos trait-identifier schema); the DB index is static per type (race backstop) and `username` is always-on (default, non-removable); email reuse-after-tombstone handled in code (decision A). | **G3 — decided 2026-10-08 (user)** — "not everything DB-controlled": email/username/phone plug-and-play = code/config policy at M1.4; **username definitely unique** (always-enabled type); M1.2 unchanged by it (email column stands) |

Evidence anchors (research report): tenancy §2 (both discriminator-column, no RLS → Asmita keeps
RLS as the stronger option), email §3–§4, groups/membership §5, migrations §6, status caveat §7.

## 8. Open questions (for user review)

Each question carries the recommended answer; research evidence (report §§3–7) + round-2 critic
findings are inline.

| # | Question | Recommended answer (evidence) |
| --- | --- | --- |
| 1 | Email reuse after account tombstone: may a **deleted** user's email be re-registered? | **Yes** — decided with decision A (code-enforced): the M1.5 write path conflict-checks live rows only, so a tombstoned (`status='deleted'`) email is re-registrable in code. No DB constraint blocks it either way (M1.2 ships none); the "No" option (hard-block forever) was dropped as a policy with no upstream precedent (research §4). |
| 2 | User status set for M1: `active / disabled / deleted` — OK as the lifecycle surface? | **Yes** — richer than both upstreams (Kratos `active/inactive` with no DB CHECK; Keycloak `ENABLED` boolean only). `disabled` = admin-suspended (matches Kratos `inactive` behavior: keeps email, no login). M2 authN may add `suspended` (adds a CHECK value, cheap with rule 11). |
| 3 | `updated_at` maintained by the app (M1.5) rather than a DB trigger — OK? | **Yes** — decision E1: corroborated by both upstreams (Kratos stamps in the persister, zero triggers; Keycloak's `LAST_MODIFIED_TIMESTAMP` is Java-written since 26.6). `DEFAULT now()` covers inserts. |
| 4 | Email NULL-ability (round-2 F6) — `email text NOT NULL` OK? case policy settled by decision B. | **Yes** — NOT NULL (bonus: enables `system_batch` conform tests). Case: **B1**, app-only lower+trim at write, no DB CHECK (2026-10-08, user) — matches both upstreams (research report §3). |
| 5 | Drop `(tenant_id, id)` UNIQUE per table (round-2 F8)? | **Yes** — redundant with PK + tenant predicate; tenant-leading business composites already cover isolation scans (decision D2). |
| 6 | Empty-string tenant context guard (round-2 F12) — `CHECK (tenant_id <> '')` on all three tables? | **Yes** — rejects `''`-scoped rows so a misconfigured env can't mint a real tenant. |
| 7 | Up/down/up proof runs inside `make test-integration` (round-2 F3) — OK? | **Yes** — the migration test replays Up→Down→Up (mirrors `migrate_integration_test.go`) since the `migrate` target hardcodes `up`; add an optional `direction` param for local use. |

> **Supersession (2026-10-13, M1.6 / design 014).** **Decision D2 is reversed.** Q5 (above) and
> §7 D2 dropped `UNIQUE (tenant_id, id)` as "redundant". That reasoning holds for *lookups* but not
> for *referential integrity*: Postgres RI checks bypass RLS, so a plain single-column FK permits a
> child row in tenant A to reference a parent owned by tenant B. Migration `000007` re-adds the
> parent `UNIQUE (tenant_id, id)` on `users`/`groups`/`schema_versions` and swaps each child FK to
> the composite `(tenant_id, <parent>_id)`. See **ADR `docs/decisions/002-tenant-inclusive-foreign-keys.md`**
> and design `014` §3.1–§3.2. No other part of this design changes.

## 9. Approval record

| Date | Who | Decision | Evidence |
| --- | --- | --- | --- |
| 2026-10-08 | user | **APPROVED** — flip to approved, proceed to M1.2 implementation | decisions A4/B1 (code-enforced email), F3, G3; C1/D2/E1 + Q1–Q7 accepted (chat, one-at-a-time) |

## 10. Consequences & rollback

- **Becomes harder after M3**: memberships-as-affinity cannot be silently re-purposed into roles —
  that's a designed M3 extension, not a reshape (D008 §10).
- **Rollback**: `down` drops the three tables + policies, leaving M1.1 schema intact; nothing
  outside `directory` references the tables. No events, no API — no replay/consumer risk.
- **Same-change docs (STRUCTURE §7)**: the M1.2 change updates `modules/directory/README.md` —
  its current "user/group DTOs land at M1.2" / "first emitted at M1.2/M1.3" lines contradict this
  no-code-API scope (round-2 F10e); README reconciled to "schema in place at M1.2, DTOs/events at
  M1.5/M1.7".
- **Proof**: up→down→up migration + two-tenant schema-conformance assertions green
  (`make test-integration`); `make check` green. Research + this doc are the design record;
  both grills and §8 decisions logged above.