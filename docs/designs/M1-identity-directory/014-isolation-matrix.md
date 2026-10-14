# 014 — Tenant isolation matrix + RLS-bypass hardening (M1.6)

| | |
| --- | --- |
| **Status** | APPROVED (user, 2026-10-13: "approved") |
| **Task** | M1.6 — Isolation matrix tests: two tenants isolated on one deployment incl. RLS-bypass attempts |
| **Depends** | M1.1 `[x]` (`001-schema-per-tenant-escalation.md`; tenancy/RLS foundation) |
| **Done when** | cross-tenant read/write fails in CI; bypass attempts denied |
| **Research** | `docs/research/2026-10-12-technical-multitenant-rls-isolation-testing.md` (root) + 4 dated axis notes in the sibling folder |
| **Upstream refs** | `008-identity-directory.md` §2/§6 (attack vectors) §10; `009` (decision D2 dropped `UNIQUE (tenant_id,id)`); `docs/decisions/001`; `STRUCTURE.md` §2 rules 2/4/7/8/11, §5; migrations `000001`–`000006` |
| **Grills** | self-grill §8; independent critic §9 (generator ≠ evaluator) |
| **GH issue** | #75 |

> **Gate**: **APPROVED 2026-10-13** — the user accepted the design (all §7 recommendations) and
> directed the build. Q2 = A (§7.1), **revised to C same day** (login-role passwords from env via
> `provision-logins`; A's loopback-`trust` premise was falsified at build time); migrations
> `000007`/`000008` and the isolation suite are in scope.

> **Note on the critic rounds (2026-10-12):** round 2 (independent critic) returned **REWORK** with
> 16 findings (F1–F16); round 3 (re-check) returned **APPROVED WITH CHANGES** with 7 further findings
> (NEW-1–NEW-7, one withdrawn). All are applied in this revision and recorded in §9.

---

## 0. Read-first / preconditions (frozen facts this design builds on)

1. **Tenancy/RLS foundation** (`000001`, M1.1 `[x]`): roles `tenant_app` (NOLOGIN, `NOBYPASSRLS`)
   and `system_batch` (NOLOGIN, `BYPASSRLS`); `tenancy.NewTenantPool` / `tenancy.NewSystemPool`
   (`libs/tenancy/tenancy.go:53-62`) open pools that `SET ROLE` the role in `AfterConnect`
   (`tenancy.go:77-80`); `tenancy.Begin(ctx, pool, tenancy.Tenant{ID,Region})` opens a tx and
   `set_config('app.tenant_id'/'app.region', …, is_local=true)` at tx start (`tenancy.go:34-49`).
   `directory.tenants` policy is **`tenants_self`** `USING (id::text = current_setting('app.tenant_id',
   true))` (`000001_directory_tenancy.up.sql:46-49`; down `:3`).
2. **Directory tables + RLS** (`000002`–`000006`): `users`, `groups`, `memberships`,
   `schema_versions`, `schema_config`, `credentials`, `identifiers`, `idempotency_keys`, `outbox`.
   Every table `ENABLE`+`FORCE ROW LEVEL SECURITY` with policy `<table>_tenant`
   `USING/WITH CHECK (tenant_id = current_setting('app.tenant_id', true))`; `tenant_id text`.
3. **Per-table `tenant_app` grants differ** (this drives the matrix, critic F2): `users/groups/
   memberships/credentials/identifiers` = SELECT,INSERT,UPDATE,DELETE (`000002:89-90`, `000004:75-76`);
   `schema_versions` = SELECT,INSERT only (`000003:59`); `schema_config` = SELECT,INSERT,UPDATE
   (`000003:60`); `idempotency_keys` = SELECT,INSERT,UPDATE (`000005:35`); `outbox` = **INSERT only**
   (`000006:39`). An operation the role is not granted fails with `42501` *before* RLS runs.
4. **Existing single-column FKs into RLS parents** (the gap this task closes):
   `memberships.user_id REFERENCES users(id)` / `memberships.group_id REFERENCES groups(id)`
   (`000002:42-43`); `credentials.user_id REFERENCES users(id)` (`000004:27`);
   `identifiers.user_id REFERENCES users(id)` (`000004:44`);
   `schema_config.active_version_id REFERENCES schema_versions(id)` (`000003:31`).
5. **Decision D2** (`000002:50-54`, design 009) dropped `UNIQUE (tenant_id,id)` as
   "redundant — the id is the PK, predicate + RLS already scope it". Research (2026-10-12 §1)
   shows it is **not** redundant with respect to FK/RI checks, which bypass RLS.
6. **The dev/tests DSN logs in as a Postgres superuser** (`deployments/compose/compose.yaml:7-8`,
   `POSTGRES_USER: asmita`), and the pools only `SET ROLE` on top of it (`tenancy.go:77-80`).
   Therefore, on the dev DSN, `session_user` stays superuser: `SET ROLE system_batch` **succeeds**
   and `RESET ROLE` returns to the superuser (a BYPASSRLS escape). This is a **dev-only** posture,
   but it means "SET ROLE must fail" / "RESET ROLE safe" cannot be asserted unless the request-path
   pool connects as a **non-superuser login** (critic F6; §7 Q2).
7. **pgxpool does not reset session state on release in the pinned version** (critic F1; F12):
   `jackc/pgx v5.9.2` (`modules/directory/go.mod:6`) has no per-release `DISCARD ALL`; `AfterRelease`
   is nil by default and only `Pool.Reset()` closes connections. The recycled-session *leak is real*
   and the existing test asserts it (`tenancy_integration_test.go:187-196`); the mitigation is the
   `TenantCtx` tx-start `SET LOCAL`, not pool hygiene.
8. **Existing isolation tests to extend (not replace)**: `tenancy_integration_test.go` (M1.1),
   `data_model_integration_test.go` (M1.2), `internal/outbox/outbox_integration_test.go` (M1.7),
   `cmd/asmita/admin_integration_test.go` (`TestCrossTenantInvisible`), and the migration replay
   test `cmd/asmita/internal/migrate/migrate_integration_test.go:77-203` (which **must be updated**
   when `000007` is added — critic F3/F4).
9. **Reusable test helpers** (package `directory`, tag `integration`): `testDSN`, `seed`,
   `seedName`, `beginTenant`, `idsMust`, `querier`, `tenantIDs`.
10. **No new dependencies** (research uses only stdlib + `pgx` + existing `libs/*`).

---

## 1. Scope

### 1.1 In scope
- A **catalog-driven isolation matrix** integration suite
  (`modules/directory/isolation_integration_test.go`) that (a) discovers every RLS-protected table
  and proves it is `ENABLE`+`FORCE`d with a tenant policy, and (b) exercises the matrix
  `{tenant A, tenant B, unscoped} × {list, read, insert, update, delete} × {every tenant-scoped
  table}`, **grant-aware** per §3.3 (critic F2).
- A **bypass-attempt suite**: missing/wrong GUC, recycled-session `SET`, `SET ROLE`/`RESET ROLE`,
  `ALTER TABLE … DISABLE ROW LEVEL SECURITY`, and the **cross-tenant FK** vector — run under a
  **non-superuser request-path login** so the denials are real (critic F6; §7 Q2).
- A **hardening migration `000007_tenant_inclusive_fks`** making every FK tenant-inclusive
  (composite `(tenant_id, …)` FK + parent `UNIQUE (tenant_id, id)`), with a **dirty-data preflight**
  (critic F9).
- A **catalog role-matrix guard**: assert role attributes, membership isolation, and that the
  request-path pool's effective role is `tenant_app` (critic F16).
- **HTTP-level** header-spoof test in `cmd/asmita` (critic F14).
- **Update** the migration-replay test for `000007` and **move** the `000007` up/down/up assertion
  there (critic F3/F4).
- Same-change docs: `modules/directory/README.md`; `MILESTONES.md` 1.6 tick (at verification);
  ADR `002-tenant-inclusive-foreign-keys.md`; supersession note in design 009 §8 (critic F11).

### 1.2 Out of scope (explicitly deferred)
- **`SECURITY DEFINER` / view / `search_path` hardening** — no definer objects exist; a catalog
  scan guard is added but no mitigation needed until M2/M3 (research §2).
- **Cascading FKs** (`ON DELETE/UPDATE CASCADE`) — not used; default `NO ACTION` kept (research §1).
- **Region routing / multi-region** — single region today (D008 §8 Q6 track).
- **Per-tenant schema escalation** (ADR 001) — re-run this proof against an escalated schema *when*
  one exists.
- **Authorisation/RBAC (M3)**; **load/perf (M6.3)**.

---

## 2. Constraints (inherited; not re-litigated)

- **STRUCTURE rule 8 (tenancy is systemic)**: tenant context only from verified session/env, never
  request input (`docs/STRUCTURE.md` §2).
- **STRUCTURE rule 11 (every SQL statement idempotent)**: `IF [NOT] EXISTS`, drop-then-create for
  policies *and* constraints.
- **STRUCTURE rule 2 (one owner per data store)** and the boundary test: the suite lives in
  `modules/directory` (package `directory`, tag `integration`) and imports only `libs/*`.
- **STRUCTURE rule 4 (events are the contract)** and **rule 7 (audit append-only)**: unchanged;
  this task writes no production rows.
- **STRUCTURE §5**: no new dependencies.
- **Hermetic `make check`**: integration tests skip unless `DATABASE_URL`/`CI` is set (`testDSN`).
- **No secrets in migrations** (rule 7): any login-role provisioning keeps passwords env-only.

---

## 3. Design

### 3.1 Dirty-data preflight (critic F9)

`ALTER TABLE … ADD CONSTRAINT … FOREIGN KEY` **validates existing rows** and aborts the whole
migration on any violation. The vector this closes (research §1) means cross-tenant child rows are
*possible*, so `000007` must first prove none exist. Before the constraint swap, run (read-only;
aborts with a clear error if any count > 0):

```sql
-- Any child row referencing a parent in a different tenant must be remediated
-- before composite FKs can be added. Expect 0 on a healthy deployment.
SELECT 'memberships.user_id' AS fk, count(*) FROM directory.memberships m
  JOIN directory.users  u ON u.id = m.user_id  WHERE u.tenant_id <> m.tenant_id
UNION ALL
SELECT 'memberships.group_id', count(*) FROM directory.memberships m
  JOIN directory.groups g ON g.id = m.group_id WHERE g.tenant_id <> m.tenant_id
UNION ALL
SELECT 'credentials.user_id', count(*) FROM directory.credentials c
  JOIN directory.users  u ON u.id = c.user_id  WHERE u.tenant_id <> c.tenant_id
UNION ALL
SELECT 'identifiers.user_id', count(*) FROM directory.identifiers i
  JOIN directory.users  u ON u.id = i.user_id  WHERE u.tenant_id <> i.tenant_id
UNION ALL
SELECT 'schema_config.active_version_id', count(*) FROM directory.schema_config sc
  JOIN directory.schema_versions v ON v.id = sc.active_version_id
  WHERE v.tenant_id <> sc.tenant_id;
```

This preflight is implemented as (a) a read-only assertion the migration executes first via a
`DO $$ … RAISE EXCEPTION` guard, and (b) a **preflight-negative** migration-replay case in
`cmd/asmita/internal/migrate` (§4.4 #22): with `000007` down, inject a cross-tenant child row, then
re-apply up and assert the `RAISE` fires (critic NEW-4). Lock cost: `ADD
CONSTRAINT` takes a `SHARE ROW EXCLUSIVE` lock and scans both tables; acceptable at M1 volume
(documented in the README).

### 3.2 Migration `000007_tenant_inclusive_fks` (the FK-bypass fix)

Research §1 proves RI checks bypass RLS: tenant A can insert a child row (its own `tenant_id`
satisfies `WITH CHECK`) whose FK points at tenant B's parent, because the RI trigger runs with
`SECURITY_ROW_LEVEL_DISABLED`. The database-level fix is a tenant-inclusive key so the RI check can
never match another tenant's row. Pure constraint/index change — no data rewrite.

**`modules/directory/migrations/000007_tenant_inclusive_fks.up.sql`** (idempotent, rule 11):

```sql
-- M1.6: tenant-inclusive referential integrity. PostgreSQL FK/RI checks always
-- bypass RLS (documented), so a single-column FK lets tenant A reference tenant
-- B's row (existence oracle + mixed-tenant write). Make every parent expose a
-- tenant-inclusive unique key and every FK composite (tenant_id, ...) so an RI
-- check can only match a same-tenant parent. Idempotent (rule 11).

-- (a) Preflight: abort before touching constraints if any cross-tenant child row
-- already exists (see design 014 §3.1). No rows is the expected, app-enforced state.
DO $$
DECLARE bad bigint;
BEGIN
  SELECT
    (SELECT count(*) FROM directory.memberships m JOIN directory.users  u ON u.id=m.user_id  WHERE u.tenant_id<>m.tenant_id)
  + (SELECT count(*) FROM directory.memberships m JOIN directory.groups g ON g.id=m.group_id WHERE g.tenant_id<>m.tenant_id)
  + (SELECT count(*) FROM directory.credentials c JOIN directory.users  u ON u.id=c.user_id  WHERE u.tenant_id<>c.tenant_id)
  + (SELECT count(*) FROM directory.identifiers i JOIN directory.users  u ON u.id=i.user_id  WHERE u.tenant_id<>i.tenant_id)
  + (SELECT count(*) FROM directory.schema_config sc JOIN directory.schema_versions v ON v.id=sc.active_version_id WHERE v.tenant_id<>sc.tenant_id)
  INTO bad;
  IF bad > 0 THEN
    RAISE EXCEPTION 'M1.6 000007: % cross-tenant child rows exist; remediate before composite FKs', bad;
  END IF;
END $$;

-- (b) Parents: a UNIQUE key the composite FK can target. (users: replace the
-- non-unique tenant-leading index from 000002 with a constraint the FK can use.)
DROP INDEX IF EXISTS directory.ix_users_tenant_id;
ALTER TABLE directory.users           DROP CONSTRAINT IF EXISTS users_tenant_id_id_key;
ALTER TABLE directory.users           ADD  CONSTRAINT users_tenant_id_id_key           UNIQUE (tenant_id, id);
ALTER TABLE directory.groups          DROP CONSTRAINT IF EXISTS groups_tenant_id_id_key;
ALTER TABLE directory.groups          ADD  CONSTRAINT groups_tenant_id_id_key          UNIQUE (tenant_id, id);
ALTER TABLE directory.schema_versions DROP CONSTRAINT IF EXISTS schema_versions_tenant_id_id_key;
ALTER TABLE directory.schema_versions ADD  CONSTRAINT schema_versions_tenant_id_id_key UNIQUE (tenant_id, id);

-- (c) Children: swap each single-column FK for its composite, tenant-inclusive form.
ALTER TABLE directory.memberships DROP CONSTRAINT IF EXISTS memberships_user_id_fkey;
ALTER TABLE directory.memberships ADD  CONSTRAINT memberships_user_tenant_fkey
    FOREIGN KEY (tenant_id, user_id) REFERENCES directory.users (tenant_id, id);
ALTER TABLE directory.memberships DROP CONSTRAINT IF EXISTS memberships_group_id_fkey;
ALTER TABLE directory.memberships ADD  CONSTRAINT memberships_group_tenant_fkey
    FOREIGN KEY (tenant_id, group_id) REFERENCES directory.groups (tenant_id, id);

ALTER TABLE directory.credentials DROP CONSTRAINT IF EXISTS credentials_user_id_fkey;
ALTER TABLE directory.credentials ADD  CONSTRAINT credentials_user_tenant_fkey
    FOREIGN KEY (tenant_id, user_id) REFERENCES directory.users (tenant_id, id);

ALTER TABLE directory.identifiers DROP CONSTRAINT IF EXISTS identifiers_user_id_fkey;
ALTER TABLE directory.identifiers ADD  CONSTRAINT identifiers_user_tenant_fkey
    FOREIGN KEY (tenant_id, user_id) REFERENCES directory.users (tenant_id, id);

ALTER TABLE directory.schema_config DROP CONSTRAINT IF EXISTS schema_config_active_version_id_fkey;
ALTER TABLE directory.schema_config ADD  CONSTRAINT schema_config_active_version_tenant_fkey
    FOREIGN KEY (tenant_id, active_version_id) REFERENCES directory.schema_versions (tenant_id, id);

-- (d) Child-side covering index for the identifiers FK (its unique is partial on type=username).
CREATE INDEX IF NOT EXISTS ix_identifiers_tenant_user
    ON directory.identifiers (tenant_id, user_id);
```

`000007_tenant_inclusive_fks.down.sql` reverses (c) then (b), drops the covering index, and
recreates the non-unique `ix_users_tenant_id`. **Order matters** (critic F2-check): the composite
FKs must be dropped *before* the parent `UNIQUE (tenant_id, id)` constraints they depend on.
Rule 11 (idempotent SQL): every re-added constraint is **drop-then-create** — the forward file
dropped the original name when it installed the composite form; a partial/duplicate down re-run must
not abort on `42710` (critic NEW-3, reproduced live).

```sql
DROP INDEX IF EXISTS directory.ix_identifiers_tenant_user;

ALTER TABLE directory.schema_config DROP CONSTRAINT IF EXISTS schema_config_active_version_tenant_fkey;
ALTER TABLE directory.schema_config DROP CONSTRAINT IF EXISTS schema_config_active_version_id_fkey;
ALTER TABLE directory.schema_config ADD  CONSTRAINT schema_config_active_version_id_fkey
    FOREIGN KEY (active_version_id) REFERENCES directory.schema_versions (id);
ALTER TABLE directory.identifiers DROP CONSTRAINT IF EXISTS identifiers_user_tenant_fkey;
ALTER TABLE directory.identifiers DROP CONSTRAINT IF EXISTS identifiers_user_id_fkey;
ALTER TABLE directory.identifiers ADD  CONSTRAINT identifiers_user_id_fkey
    FOREIGN KEY (user_id) REFERENCES directory.users (id);
ALTER TABLE directory.credentials DROP CONSTRAINT IF EXISTS credentials_user_tenant_fkey;
ALTER TABLE directory.credentials DROP CONSTRAINT IF EXISTS credentials_user_id_fkey;
ALTER TABLE directory.credentials ADD  CONSTRAINT credentials_user_id_fkey
    FOREIGN KEY (user_id) REFERENCES directory.users (id);
ALTER TABLE directory.memberships DROP CONSTRAINT IF EXISTS memberships_group_tenant_fkey;
ALTER TABLE directory.memberships DROP CONSTRAINT IF EXISTS memberships_group_id_fkey;
ALTER TABLE directory.memberships ADD  CONSTRAINT memberships_group_id_fkey
    FOREIGN KEY (group_id) REFERENCES directory.groups (id);
ALTER TABLE directory.memberships DROP CONSTRAINT IF EXISTS memberships_user_tenant_fkey;
ALTER TABLE directory.memberships DROP CONSTRAINT IF EXISTS memberships_user_id_fkey;
ALTER TABLE directory.memberships ADD  CONSTRAINT memberships_user_id_fkey
    FOREIGN KEY (user_id) REFERENCES directory.users (id);

ALTER TABLE directory.schema_versions DROP CONSTRAINT IF EXISTS schema_versions_tenant_id_id_key;
ALTER TABLE directory.groups          DROP CONSTRAINT IF EXISTS groups_tenant_id_id_key;
ALTER TABLE directory.users           DROP CONSTRAINT IF EXISTS users_tenant_id_id_key;
CREATE INDEX IF NOT EXISTS ix_users_tenant_id ON directory.users (tenant_id, id);
```

**Alternatives (offered, §7 Q1):**
- **A (recommended): composite tenant-inclusive FKs** — closes the vector at the DB level; keeps
  referential integrity; no app change. Cost: small migration; `system_batch` can no longer create
  *cross-tenant* references (never valid — §3.5) and existing data must pass the preflight.
- **B: accept the residual risk** — keep single-column FKs, document the existence oracle, assert
  the (leaky) behaviour. Rejected for a `[x]` "bypass denied" task, but recorded.
- **C: drop the FKs entirely (synthetic keys)** — the wiki's literal advice. Rejected: the directory
  genuinely wants referential integrity.

### 3.3 Isolation matrix (grant-aware; critic F2/F7)

A table-driven suite. Per table, seed rows owned by tenant A and tenant B through the `system_batch`
pool (`system_batch` keeps ALL — `000002:91`). Then, on a `tenant_app` tx scoped to A, assert the
**operation-appropriate** outcome. The expected result depends on whether `tenant_app` holds the
grant for that operation (§0.3): an ungranted op fails `42501` (a denial) *before* RLS.

Per-table INSERT (seed) column list — seed insert SQL is the only hand-written detail here; every
other op's target column / `WHERE` key shape is fixed per table below and asserted per §4.2
(critic NEW-7):

| table | INSERT columns (region/tenant from fixture) |
| --- | --- |
| `users` | `id, tenant_id, region, email, name` |
| `groups` | `id, tenant_id, region, name` |
| `memberships` | `id, tenant_id, region, user_id, group_id` |
| `credentials` | `id, tenant_id, region, user_id, kind, phc_hash` |
| `identifiers` | `id, tenant_id, region, user_id, type, value, normalized_value` |
| `schema_versions` | `id, tenant_id, region, version, spec, spec_hash, compiled_hash` |
| `schema_config` | `tenant_id, region, active_version_id` (PK is `tenant_id`) |
| `idempotency_keys` | `tenant_id, region, surface, key, request_hash` (PK `(tenant_id,surface,key)`) |
| `outbox` | `event_id, tenant_id, region, subject, source, corr_id, op_id, payload` |

Matrix (per table, tenant A attacking B):

| Op | Granted ops | Expected when granted | Expected when NOT granted |
| --- | --- | --- | --- |
| list (SELECT all) | all except `outbox` | only A's rows | `42501` |
| read B by key | all except `outbox` | 0 rows, no error | `42501` |
| insert with `tenant_id=B` | all tables (`outbox`: INSERT only) | RLS `WITH CHECK` error (`42501`/policy) | n/a |
| update B by key | `users/groups/memberships/credentials/identifiers/schema_config/idempotency_keys` | 0 rows affected | `42501` (`schema_versions`,`outbox`) |
| delete B by key | `users/groups/memberships/credentials/identifiers` | 0 rows affected | `42501` (others) |
| move own row to `tenant_id=B` | update-granted tables | RLS `WITH CHECK` error | `42501` |
| unscoped read | all except `outbox` | 0 rows | `42501` |

Update/delete assertions use `pgconn.CommandTag.RowsAffected() == 0` (not an error) for granted ops.
`schema_config` is keyed by `tenant_id`; `idempotency_keys` by `(tenant_id, surface, key)`;
`outbox` by `event_id`. The set of tables is enforced by §3.4(a), so a new table without a case
fails.

**Failure-class mapping** (critic NEW-7): every case asserts the exact `pgconn.PgError.Code` —
`42501` for ungranted ops *and* for RLS `WITH CHECK` violations on insert/update/move;
`23503` for the post-`000007` cross-tenant FK insertion (and cross-tenant
`schema_config.active_version_id`); 0 rows via `RowsAffected()==0` — never an error — for granted
update/delete that match nothing. Each case fixes its target: `UPDATE <t> SET <one mutable column>
= '…' WHERE <key>` and `DELETE FROM <t> WHERE <key>`, with `<key>` = `id` for the id-keyed tables
(`users, groups, memberships, credentials, identifiers, schema_versions, outbox`), `tenant_id` for
`schema_config`, `(tenant_id, surface, key)` for `idempotency_keys`. Fixtures seeded through the
`system_batch` pool are removed in `t.Cleanup` so the suite re-runs cleanly.

**Unscoped mechanism** (critic F13): use a **fresh connection from the tenant pool** with a
session-level `SELECT set_config('app.tenant_id', NULL, false)` before reading (mirrors
`tenancy_integration_test.go:242`), *not* a `TenantCtx` tx — a tx-start `SET LOCAL` would re-assert
the tenant.

### 3.4 Catalog-driven drift guard (critic F10)

Isolation coverage rots the moment a table is added. Two catalog queries make that fail CI.

**(a) Every tenant-scoped table is RLS-forced with a tenant policy.**

```sql
SELECT c.relname, c.relrowsecurity, c.relforcerowsecurity,
       (SELECT count(*) FROM pg_policy p WHERE p.polrelid = c.oid) AS policies
FROM pg_class c
JOIN pg_namespace n ON n.oid = c.relnamespace
WHERE n.nspname = 'directory' AND c.relkind = 'r'
  AND EXISTS (SELECT 1 FROM pg_attribute a
              WHERE a.attrelid = c.oid AND a.attname = 'tenant_id'
                AND a.attnum > 0 AND NOT a.attisdropped)
ORDER BY c.relname
```

The suite compares this set against a Go `var tenantTables = []string{...}` list and fails **both
ways** (DB table missing from the list; list entry missing from the DB). `directory.tenants` is
asserted separately: RLS-forced with policy **`tenants_self`** (critic F5). Policy predicate check
uses `pg_get_expr(polqual, polrelid)` and asserts it contains `current_setting` (critic F10).

`tenantTables` = `users, groups, memberships, credentials, identifiers, schema_versions,
schema_config, idempotency_keys, outbox`.

**(b) Role matrix + wiring.**

```sql
SELECT rolname, rolsuper, rolbypassrls FROM pg_roles WHERE rolname IN ('tenant_app','system_batch');
-- plus pg_auth_members: tenant_app must NOT be a member of system_batch.
```

Assert `tenant_app` → `rolsuper=false, rolbypassrls=false`; `system_batch` → `rolsuper=false,
rolbypassrls=true`; no membership edge; and (critic F16) the **request-path pool's** `current_user`
is `tenant_app` and the **system pool's** is `system_batch` (extends the existing
`TestRoleSeamPoolsRunAsMatrixRoles`).

### 3.5 Boundary of the system role

`system_batch` (BYPASSRLS) deliberates across tenants (relay/migrate/backup/fixtures). After
`000007`, even `system_batch` cannot create a **cross-tenant reference** — correct and intended (a
cross-tenant reference is never meaningful). The suite asserts both: `system_batch` reads across
tenants, and `system_batch` cross-tenant *reference* is rejected. Existing fixtures already seed
same-tenant parent/child pairs (`data_model_integration_test.go:202-235`), so nothing breaks.

### 3.6 Bypass attempts — under a non-superuser request-path login (critic F6)

The dev DSN's login is a superuser (§0.6), so `SET ROLE system_batch` succeeds and `RESET ROLE`
escapes to BYPASSRLS. To make "bypass denied" true and testable, the suite runs the request path
through a **non-superuser login role** (per §7 Q2). Recommended provisioning: two login roles
`tenant_login` (member of `tenant_app`) and `system_login` (member of `system_batch`), created with
`LOGIN` and **no password** by migration `000008_app_login_roles`, passwords applied env-only by the
deploy path; pools take optional `TENANT_DATABASE_URL`/`SYSTEM_DATABASE_URL` (fallback
`DATABASE_URL`).
> **Env plumbing (critic NEW-2; §7 Q2 = A decided 2026-10-13, revised to C 2026-10-13):** the suite
> connects as the non-superuser logins, so the "denials" are real, not vacuous. Concretely:
> `make test-integration` and CI export `TENANT_DATABASE_URL`/`SYSTEM_DATABASE_URL` alongside
> `DATABASE_URL` (Makefile test target + the CI workflow step); the directory suites' `testDSN`
> switches to the tenant DSN for the request-path pool and the system DSN for the seeding/owner
> pool, falling back to `DATABASE_URL` when unset (so unit-only runs stay hermetically skippable).
> The login roles authenticate with **env-provided passwords** (revised Q2=C, §7.1): the original
> "loopback `trust`" premise was **empirically falsified** — a host→Docker connection (and a CI
> service container) arrives at Postgres from the Docker gateway (observed `inet_client_addr()` =
> `192.168.65.1/32`), so it never matches `::1/128 trust` and falls through to
> `host all all all scram-sha-256`, requiring a password. Passwords are applied post-migration by
> `asmita provision-logins` from `TENANT_LOGIN_PASSWORD`/`SYSTEM_LOGIN_PASSWORD` (§3.6.1); no
> password lives in any migration (rule 7). §11 manifest carries the Makefile/CI/`docs/STRUCTURE.md`
> touch points.

Deny proofs:

1. **Missing GUC** — `set_config('app.tenant_id', NULL, false)` then read ⇒ 0 rows each table
   (`42501` for `outbox` — no SELECT grant).
2. **Recycled-session `SET`** — a session-level `set_config('app.tenant_id', B, false)` on a
   connection **persists** after release (pgx v5.9.2 does not reset — F1); the leak is real
   (asserted), and a fresh `tenancy.Begin` for A overrides it via tx-start `SET LOCAL` ⇒ A sees A.
   The test documents that the guarantee is `TenantCtx`, **not** pool hygiene.
3. **`SET ROLE system_batch` from the tenant login** ⇒ error (not a member).
4. **`RESET ROLE` from the tenant login** ⇒ stays `tenant_login`/`tenant_app`, never superuser;
   RLS still enforced.
5. **`ALTER TABLE directory.users DISABLE ROW LEVEL SECURITY`** ⇒ error (not the owner).
6. **Cross-tenant FK insert** ⇒ after `000007`, membership/credential/identifier with a foreign
   `user_id` fails `23503`.
7. **`schema_config.active_version_id`** ⇒ foreign pointer fails `23503`.
8. **No definer leakage** — catalog scan asserts no `SECURITY DEFINER` function/view in schema
   `directory`.

### 3.6.1 Migration `000008_app_login_roles` (Q2=A, revised Q2=C)

Two non-superuser login roles whose only privilege is membership in the corresponding app role; the
pools still `SET ROLE` the app role in `AfterConnect`, so `RESET ROLE` lands on the **non-superuser
login**, never the superuser. Neither login is a member of the other app role, so `tenant_login`
cannot `SET ROLE system_batch`. **No password in the migration** (rule 7): the migration creates the
roles passwordless; their passwords are applied **env-only** by the deploy path. Per revised Q2=C
(§7.1), the dev/CI path applies them with a small `asmita provision-logins` subcommand:

```
asmita provision-logins    # DATABASE_URL (superuser) + TENANT_LOGIN_PASSWORD + SYSTEM_LOGIN_PASSWORD
```

which runs `ALTER ROLE tenant_login WITH LOGIN PASSWORD …` / `system_login …` using
`format('ALTER ROLE %I PASSWORD %L', $1, $2)` (safe quoting, no string interpolation). `make
test-integration` runs it after `migrate up` (the roles only exist once `000008` has applied) and
exports `TENANT_DATABASE_URL`/`SYSTEM_DATABASE_URL` built from the same password env
(`TENANT_LOGIN_PASSWORD`/`SYSTEM_LOGIN_PASSWORD`, dev defaults in the Makefile).

**`modules/directory/migrations/000008_app_login_roles.up.sql`** (idempotent, rule 11):

```sql
-- Q2=A (2026-10-13): request-path and system-path logins are distinct non-superuser roles.
-- Membership only; the pools SET ROLE tenant_app/system_batch. No password here (rule 7).
DO $$
BEGIN
  IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'tenant_login') THEN
    CREATE ROLE tenant_login LOGIN;
  END IF;
  IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'system_login') THEN
    CREATE ROLE system_login LOGIN;
  END IF;
END $$;

GRANT tenant_app   TO tenant_login;   -- tenant_login is NOT a member of system_batch
GRANT system_batch TO system_login;
```

**`000008_app_login_roles.down.sql`:**

```sql
DROP ROLE IF EXISTS tenant_login;
DROP ROLE IF EXISTS system_login;
```

Wiring (Q2=A, revised Q2=C): `cmd/asmita/main.go` opens the request-path pool from
`TENANT_DATABASE_URL` (login `tenant_login`) and the system pool from `SYSTEM_DATABASE_URL` (login
`system_login`), each falling back to `DATABASE_URL`; `Makefile`/CI export both DSNs **and** the
password env (`TENANT_LOGIN_PASSWORD`/`SYSTEM_LOGIN_PASSWORD`) consumed by `provision-logins`.
`testDSN` likewise selects the env per pool.

### 3.7 HTTP-level spoof test (critic F14)

Extend the `adminEnv.do` helper (`admin_integration_test.go:106-121`) to accept headers, then POST
`/admin/v1/users` with `X-Tenant-ID: <foreign>`, `tenant: <foreign>`, and `?tenant_id=<foreign>`;
assert the created row's `tenant_id` equals the env tenant (`adminEnv.tid`), proving the server
ignores client-supplied tenant identity (D008 §6 row 2). (The handler already takes the tenant only
from `AdminConfig`; the test guards that wiring against regression.)

### 3.8 Data flow (why this is test-only + DDL)

No production Go changes besides the login-role/DSN wiring (§3.6.1, Q2=A): the matrix and guards are
integration tests; the artifacts outside tests are migration `000007` and `000008` and the updated
replay test.

---

## 4. Test plan (every assertion enumerated)

### 4.1 Catalog guards (`modules/directory/isolation_integration_test.go`)
1. `TestCatalogTenantTablesForcedRLS`: discovered `tenant_id` table set == `tenantTables`; each has
   `relrowsecurity` and `relforcerowsecurity` true, ≥1 policy; policy name `<table>_tenant` and
   `pg_get_expr(polqual, polrelid)` contains `current_setting`.
2. `TestCatalogTenantsRootRLS`: `directory.tenants` RLS-forced with policy **`tenants_self`** whose
   predicate references `current_setting`.
3. `TestCatalogRoleMatrixAndWiring`: role attributes (F16): `tenant_app` not superuser/not bypass;
   `system_batch` bypass, not superuser; no membership edge; request pool `current_user` ==
   `tenant_app`, system pool `current_user` == `system_batch`.
4. `TestCatalogNoSecurityDefinerObjects`: none in schema `directory`.

### 4.2 Matrix (`TestIsolationMatrix`, table-driven over `tenantTables`, grant-aware §3.3)
For each table/case:
5. `A lists` → only A's rows (or `42501` for `outbox`).
6. `A reads B by key` → 0 rows no error (or `42501` for `outbox`).
7. `A updates B by key` → `RowsAffected()==0` for update-granted tables; `42501` otherwise.
8. `A deletes B by key` → `RowsAffected()==0` for delete-granted tables; `42501` otherwise.
9. `A inserts with tenant_id=B` → RLS `WITH CHECK` error.
10. `A moves own row to tenant_id=B` → RLS `WITH CHECK` error (update-granted tables).
11. `unscoped read` → 0 rows (fresh conn + session-level NULL, §3.3); **`42501` for `outbox`**
    (no SELECT grant — NEW-5).

### 4.3 Bypass (`TestRLSBypassAttempts`, under non-superuser login §3.6)
12. missing GUC ⇒ 0 rows each table (`42501` for `outbox` — no SELECT grant, NEW-5).
13. recycled-session `SET` persists (leak asserted) and `tenancy.Begin` overrides ⇒ A sees A.
14. `SET ROLE system_batch` from tenant login ⇒ error.
15. `RESET ROLE` from tenant login ⇒ effective role remains `tenant_app` (no superuser escape).
16. disable-RLS on `tenant_app` ⇒ error.
17. cross-tenant FK (`memberships`/`credentials`/`identifiers`) ⇒ `23503`; same-tenant insert OK.
18. cross-tenant `schema_config.active_version_id` ⇒ `23503`.
19. `system_batch` cross-tenant reference rejected, cross-tenant read allowed.

### 4.4 Migration replay (`cmd/asmita/internal/migrate/migrate_integration_test.go`; critic F3/F4 + NEW-1)
20. Update `TestDirectoryMigrationUpDownUp`. **§7 Q2 = A decided (2026-10-13), so `000008` is the
    newest migration** and `migrate.Down` steps exactly one version per call; the down sequence is:
    `down #1` reverts `000008` (login roles gone); `down #2` reverts `000007` — assert
    `memberships_user_tenant_fkey` gone and single-column `memberships_user_id_fkey` restored, and
    `outbox`/`idempotency_keys` still present; `down #3` reverts `000006` (outbox gone); `down #4`
    reverts `000005` (idempotency_keys gone). Then **up** replays all and asserts the three parent
    uniques + five composite FKs exist exactly once and the two login roles exist; leave the schema
    up. *(If Q2 had been deferred there would be no `000008` and the sequence would start at
    `000007`; that branch is moot.)*
21. Add a `000007`-specific up/down/up idempotency assertion here (the replay test's home), **not** in
    `modules/directory` (boundary rule — that package cannot import `cmd/asmita/internal/migrate`).
22. **Preflight-negative case** (critic NEW-4): with `000007` **down**, insert a cross-tenant child
    row via a BYPASSRLS connection (`memberships` row `tenant_id=A, user_id=` a tenant-B user; the
    single-column FK does not check tenant), commit, then re-apply `000007` **up**; assert the
    migration fails with the preflight `RAISE EXCEPTION` message and the schema/constraints are
    unchanged (composite FKs still absent); delete the injected row via the BYPASSRLS connection
    before the next replay step. This is what makes the §3.1 preflight claim testable on a DB that
    starts healthy.

### 4.5 HTTP (`cmd/asmita/admin_integration_test.go`)
23. `TestHeaderTenantSpoofIgnored` (§3.7): created row's `tenant_id` == env tenant despite foreign
    headers/query.

Verification commands (recorded in §10):
```
make check
make dev
make test-integration
```

---

## 5. Same-change docs
- `modules/directory/README.md`: matrix + bypass coverage; `000007` tenant-inclusive FKs, the
  RLS/RI bypass rationale, the dirty-data preflight, and the `tenantTables` maintenance point.
- `docs/decisions/002-tenant-inclusive-foreign-keys.md`: ADR recording the D2 reversal
  (`UNIQUE (tenant_id,id)` is **not** redundant — required for composite FKs).
- `docs/designs/M1-identity-directory/009-directory-data-model.md` §8: note the D2 supersession
  (critic F11).
- `MILESTONES.md` 1.6 tick (at verification); GH #75 close.
- `docs/STRUCTURE.md`: register the new env names in the config/env inventory (Q2=A revised to C):
  `TENANT_DATABASE_URL`, `SYSTEM_DATABASE_URL`, `TENANT_LOGIN_PASSWORD`, `SYSTEM_LOGIN_PASSWORD`.

---

## 6. Rollback
- Code/tests: revert the test files; no production logic changes.
- DB: `000007_tenant_inclusive_fks.down.sql` restores the 000002–000004 single-column FKs and the
  non-unique `ix_users_tenant_id`; `000008` (if added) drops the login roles. Constraint-only; no
  row data touched.
- Irreversible: none.

---

## 7. Open questions (user decisions; each with a recommended answer + evidence)

| Q | Question | Recommendation | Evidence |
| --- | --- | --- | --- |
| 1 | Cross-tenant FK vector: composite tenant-inclusive FKs, accept the risk, or drop FKs? | **composite FKs (`000007`)** — a `[x]` "bypass denied" task must not ship a known cross-tenant write; record the D2 reversal in ADR `002` | research root §1 (documented + reproduced); `000002:50-54`; wiki "synthetic keys or no FKs" |
| 2 | Dev DSN logs in as superuser, so `SET ROLE system_batch` succeeds and `RESET ROLE` escapes (F6). Add non-superuser login roles + per-pool DSNs now (`000008` + `TENANT_DATABASE_URL`/`SYSTEM_DATABASE_URL` + Makefile/CI env plumbing), or defer and have tests create a throwaway login role? **This answer gates NEW-1 and NEW-2 (§9).** | **DECIDED 2026-10-13: option A** — add login roles now; otherwise "bypass attempts denied" is only true in a test harness, not the real deployment. **Revised 2026-10-13 to option C** — login-role passwords come from env via `provision-logins` (A's passwordless/loopback-`trust` premise was falsified; see §7.1). | `compose.yaml:7-8`; `tenancy.go:77-80`; `Makefile:33,35`; research `rls-bypass-vectors.md` §4 |
| 3 | Matrix maintenance: catalog-driven drift guard + explicit Go table list, or hand-written per-table tests? | **catalog-driven guard + explicit list** (both-direction failure) | methodology §5; `pg_class`/`pg_policy` |
| 4 | New `isolation_integration_test.go` vs extending `tenancy_integration_test.go`? | **new file** — the matrix is a distinct, large suite | repo test layout |
| 5 | Include the HTTP-level header-spoof test at `cmd/asmita`? | **yes** — proves D008 §6 row 2 end-to-end | `admin_integration_test.go:106-121` |
| 6 | Assert `system_batch` cannot cross-reference after `000007`? | **yes** — a cross-tenant reference is never valid | research §1; §3.5 |
| 7 | Compliance mapping (ASVS V8.4.1 / OWASP A01 / NIST AC-3) in the README? | **yes, brief** — audit-ready evidence at negligible cost | standards §1/§2 |
| 8 | D2 reversal as a new ADR vs an amendment in 009? | **new ADR `002`** + supersession note in 009 §8 | `docs/decisions/` convention |
| 9 | Scope of "bypass attempts" — is the §3.6 list complete? | **yes** for M1.6; add search_path/definer vectors only when definer objects exist (M2/M3) | research §1–§4 |

### 7.1 User decisions (recorded)

| Date | Question | User answer | Resulting change |
| --- | --- | --- | --- |
| 2026-10-13 | Design 014 as a whole | **approved** — accept all §7 recommendations | Status → APPROVED; build authorised (migrations `000007`/`000008`, isolation suite, wiring, docs). |
| 2026-10-13 | §7 Q2 — superuser login posture | **Option A** — add non-superuser login roles now | `000008_app_login_roles` + per-pool DSN env + Makefile/CI/`STRUCTURE.md` plumbing are **in scope**; critic NEW-1/NEW-2 become required (§9) and are applied; §4.4 #20 locked to the 4-down sequence; §11 conditional entries activated; §1.2 out-of-scope bullet for login-role wiring removed; §5 STRUCTURE env-inventory update now expected. |
| 2026-10-13 | §7 Q2 — how the login roles authenticate (follow-up) | **Option C** — login-role passwords come from env (revised from A's passwordless/loopback-`trust`) | Build verification falsified A's premise: host→Docker/CI connections arrive from the Docker gateway (`inet_client_addr()` = `192.168.65.1/32`), so `::1/128 trust` never matches and `scram-sha-256` demands a password. New `asmita provision-logins` subcommand applies `ALTER ROLE … PASSWORD` from `TENANT_LOGIN_PASSWORD`/`SYSTEM_LOGIN_PASSWORD` after `migrate up`; Makefile/CI export both passwords + both DSNs; migration stays passwordless (rule 7); §3.6/§3.6.1/§3.6.1-wiring corrected. |

---

## 8. Self-grill (design-grill 1–17)

1. **Restatement**: §3 specifies the migration DDL + preflight, catalog queries, the grant-aware
   matrix, every bypass test, the replay-test update, and the HTTP test; §4 enumerates assertions.
2. **Preconditions**: roles/`tenancy` API, all table DDL + grants, existing FKs, the superuser dev
   DSN, and test helpers were read (citations §0).
3. **Options**: §7 Q1–Q9 carry alternatives + recommendations; Q1/Q2 carry three/two options.
4. **Failure modes**: reads filtered (0 rows); writes rejected (`WITH CHECK`); ungranted ops
   `42501`; cross-tenant FK `23503` after `000007`; unscoped deny-closed.
5. **Invariants**: tenant context env/session-only; RLS is the safety net independent of app code;
   system role never on the request path.
6. **Extension filter (design-grill §0b)**: the FK strategy / harness surface is **sealed** — it has
   no second consumer (only the directory schema owns these FKs); the `spi.Publisher`/`Check` seams
   remain the real extension points and are untouched, so no seam is added here.
7. **Concurrency**: not the target (RLS visibility is per-tx); no new concurrency.
8. **Security**: closes the RI bypass; corrects the superuser-login escape (F6); adds role/definer
   guards.
9. **Data ownership**: only `directory`; no cross-module access.
10. **Events**: none.
11. **Deps**: none new (Q2 reuses `pgx`/env).
12. **Testability**: §4 enumerated with commands.
13. **Docs**: §5.
14. **Rollback**: §6.
15. **Boundary**: package `directory` imports only `libs/*`; the migration-replay change lives in
    `cmd/asmita/internal/migrate` (F4).
16. **Verification**: `make check` + `make test-integration`; §10 records results.
17. **Open questions**: §7 (9 items), all recommendation-backed.

Self-grill corrections applied: (a) preflight before FK swap (F9); (b) grant-aware matrix (F2);
(c) replay-test update + placement (F3/F4); (d) `tenants_self` (F5); (e) non-superuser login posture
(F6); (f) full per-table INSERT columns + RowsAffected (F7); (g) STRUCTURE rule numbering (F8);
(h) polqual via `pg_get_expr` (F10); (i) 009 supersession doc (F11); (j) research erratum (F12);
(k) unscoped mechanism (F13); (l) helper-based HTTP test (F14); (m) explicit extension filter §0b
(F15); (n) role-wiring assertion (F16).

---

## 9. Independent critic (design-critic)

**Round 2 — independent critic** (generator ≠ evaluator; read-only). Verdict: **REWORK** on the
first draft; all findings below were applied in this revision.

| # | Sev | Finding (critic, quote-backed) | Resolution |
| --- | --- | --- | --- |
| F1 | blocker | §3.4 item 2 / §4.3 #13 claimed pgxpool clears session state on release. `jackc/pgx v5.9.2` does not (`AfterRelease` nil; only `Pool.Reset()` closes conns); the recycled-`SET` leak is real. | Corrected §0.7/§3.6.2: assert the leak and that `TenantCtx` overrides; research erratum added (F12). |
| F2 | blocker | Uniform matrix contradicts per-table grants (`outbox` INSERT-only, `schema_versions` S/I, `schema_config`/`idempotency_keys` no DELETE); expected results wrong for 4 tables. | §3.3 rewritten grant-aware; §4.2 split by granted ops with `42501` semantics. |
| F3 | blocker | Adding `000007` breaks `TestDirectoryMigrationUpDownUp` (`down #1` asserts outbox dropped), and the file manifest omitted it → red CI. | §4.4 #20 updates the replay test; §11 manifest now lists it. |
| F4 | blocker | Test 19 (000007 replay) was placed in `modules/directory` which cannot import `cmd/asmita/internal/migrate`. | Moved to `cmd/asmita/internal/migrate` (§4.4 #21); removed from the directory suite. |
| F5 | major | `directory.tenants` policy is `tenants_self`, not `tenants_tenant`. | Corrected §0.1/§3.4(a)/§4.1 #2. |
| F6 | major | `SET ROLE system_batch`/`RESET ROLE` are not denied under the dev superuser DSN. | §0.6 + §3.6 rewrite; non-superuser login posture; §7 Q2. |
| F7 | major | Per-table INSERT column lists missing/wrong; update/delete SQL not enumerated. | §3.3 full INSERT table + `RowsAffected()` SQL. |
| F8 | major | STRUCTURE rule numbers mislabeled (AGENTS digest vs STRUCTURE §2). | §2 renumbered (rules 2/4/7/8/11 per `docs/STRUCTURE.md`). |
| F9 | major | No dirty-data preflight before composite FK validation. | §3.1 preflight + migration `DO` guard. |
| F10 | minor | `polqual` inspection not specified as SQL. | §3.4(a) uses `pg_get_expr(polqual, polrelid)`. |
| F11 | minor | §7 Q8 mandated a 009 supersession note not listed in §5/§11. | Added to §5; ADR 002 added to §11. |
| F12 | minor | Research's "default DISCARD ALL" claim unverified vs pinned pgx. | Erratum added to the research note + root report. |
| F13 | minor | "unscoped" mechanism unspecified. | §3.3 specifies fresh conn + session-level NULL. |
| F14 | minor | HTTP test under-specified/near-tautological; helper lacks header support. | §3.7 specifies helper extension + endpoint + row assertion. |
| F15 | minor | Extension filter §0b not explicitly answered. | §8 #6 states "sealed" + rationale. |
| F16 | minor | Request-path role-wiring assertion absent. | §3.4(b) + §4.1 #3 assert pool effective roles. |

Critic-confirmed TRUE (no change needed): FK/RI bypass mechanism and the composite-FK fix direction;
`admin_integration_test.go` helper shape; `data_model_integration_test.go` same-tenant fixtures;
`idempotency_keys` has no record-lifecycle `status` column (migration `000005` header; nullable
`response_status`/`response_body` carry the cached 2xx); boundary rule restricts the directory package.

**Round 3 — independent critic (re-check after F1–F16).** Verdict: **APPROVED WITH CHANGES** —
all 16 prior findings confirmed resolved; 7 new findings raised, all applied here (1 withdrawn by the
critic on re-check).

| # | Sev | Finding | Resolution |
| --- | --- | --- | --- |
| NEW-1 | blocker (if Q2=A) | §4.4 #20's down-sequence said `down #1` reverts `000007`, but with `000008` applied `migrate.Down` (one version per call) reverts `000008` first. | §4.4 #20 locked to the Q2=A 4-down sequence (FK assertions at `down #2`). |
| NEW-2 | major (if Q2=A) | Under Q2=A nothing set/consumed `TENANT_DATABASE_URL`/`SYSTEM_DATABASE_URL` (`Makefile:33,35`, `testDSN` read only `DATABASE_URL`), so the bypass suite would still run as superuser → vacuous. | §3.6 env-plumbing block + §3.6.1 migrated DDL/wiring; §11 Makefile/CI/`STRUCTURE.md` entries activated (Q2=A). |
| NEW-3 | major | 000007 down re-added original constraints without a preceding `DROP … IF EXISTS` → duplicate re-run aborts `42710` (reproduced live), violating rule 11. | Down DDL now drop-then-create for every re-added constraint. |
| NEW-4 | minor | §3.1 claimed the replay test covers the preflight, but the replay only runs on a healthy DB → never exercises the `RAISE`. | Added preflight-negative case §4.4 #22; §3.1 claim updated. |
| NEW-5 | minor | §4.3 #12 / §4.2 #11 said "0 rows each table", but `outbox` has no SELECT grant → `42501`. | Both now "(or `42501` for `outbox`)". |
| NEW-6 | minor → withdrawn | Claimed the §9 "no `status` column" line was false; on re-check it matches migration `000005`'s own header (no record-lifecycle status). | No change (wording already accurate). |
| NEW-7 | minor | §3.3 said the INSERT list is "the only hand-written SQL", contradicted by §4.2 #7/#8 update/delete cases; target columns/keys/error codes not enumerated. | Added failure-class mapping (§3.3) + per-case targets; phrase corrected. |

Dropped (verified unfounded, live-reproduced on PG 16.15): the concern that "move own row to
`tenant_id=B`" on PK-tenant tables (`schema_config`, `idempotency_keys`) might raise `23505`; RLS
`WITH CHECK` is evaluated first and returns the asserted policy error.

---

## 10. Verify record

*(Filled at implementation: `make check`, `make dev`, `make test-integration` results + exit status.)*

**Environment**: macOS (darwin), Go 1.26, Postgres 16.15 in Docker (`asmita-dev-postgres-1`,
Compose `deployments/compose/compose.yaml`), DB `asmita` migrated to schema version **8** (clean).
`golangci-lint v2.14.0` on `PATH`. Verified **2026-10-13**.

| Command | Result | Exit | Evidence |
| --- | --- | --- | --- |
| `make dev` | green | 0 | Postgres 16 healthy; `directory`/`audit` schemas at version 8 |
| `make check` | green | **0** | `gofmt` clean (after formatting `isolation_integration_test.go`); build+vet all 9 workspace modules; `golangci-lint` **0 issues**; boundary OK (9 workspace modules); all unit tests `ok` |
| `make test-integration` | green | **0** | audit+directory migrate up → `provisioned tenant_login` / `provisioned system_login` → all module integration tests `ok` (serial `-p 1`) |

**Key assertions exercised (all PASS, uncached `-count=1` runs):**

- `modules/directory` — `TestCatalogTenantTablesForcedRLS`, `TestCatalogTenantsRootRLS`,
  `TestCatalogRoleMatrixAndWiring`, `TestCatalogNoSecurityDefinerObjects` (§4.1 #1–#3, #15):
  every `directory` table has RLS enabled+`FORCE`+a tenant policy; `tenants_self` on the root;
  pool effective roles + grants; no `SECURITY DEFINER` objects.
- `modules/directory` — `TestIsolationMatrix` (9 subtables: users/groups/memberships/credentials/
  identifiers/schema_versions/schema_config/idempotency_keys/outbox; §4.2 #5–#11): grant-aware
  cross-tenant read=0 rows (`outbox` ⇒ `42501`), cross-tenant write/update/delete rejected
  (`42501`/`23503`), unscoped deny-closed.
- `modules/directory` — `TestRLSBypassAttempts` (8 subtests; §4.3 #12–#14, #16, #19):
  `missing-guc-zero-rows`, `recycled-session-set-is-overridden`, `set-role-system-batch-denied`,
  `reset-role-stays-non-superuser`, `disable-rls-denied`, `cross-tenant-fk-rejected`,
  `cross-tenant-schema-config-pointer-rejected`,
  `system-batch-cross-tenant-read-ok-reference-denied` — run under the **non-superuser**
  `tenant_login`/`system_login` roles (Q2=C).
- `cmd/asmita/internal/migrate` — `TestDirectoryMigrationUpDownUp` (§4.4 #20–#22): 4-down sequence
  (`000008`→`000007`→`000006`→`000005`), `down #2` asserts composite FKs gone / single-column FKs
  restored / `ix_users_tenant_id` restored; **preflight-negative** injects a cross-tenant membership
  at v6, `Up` aborts (`version=7 dirty=true`), recovered, final up asserts 3 parent uniques + 5
  composite FKs present, 5 single-column FKs absent, login roles present; restores env passwords.
- `cmd/asmita` — `TestHeaderTenantSpoofIgnored` (§4.5 #23): `X-Tenant-ID`/`tenant` headers +
  `?tenant_id=` query ignored; created row's `tenant_id` == env tenant. `TestCrossTenantInvisible`
  still PASS.

**Falsified premise (recorded — Q2 A→C):** original Q2=A assumed login roles could authenticate
passwordless via loopback `trust`. Live reproduction proved host→Docker/CI connections arrive from
the Docker gateway (`inet_client_addr()` = `192.168.65.1/32`), never loopback, so `scram-sha-256`
demanded a password (`28P01`). Revised to **Q2=C** (env passwords via `provision-logins`); see §7.1.

---


## 11. File manifest (planned)

**New**
- `modules/directory/migrations/000007_tenant_inclusive_fks.up.sql` / `.down.sql`
- `modules/directory/migrations/000008_app_login_roles.up.sql` / `.down.sql` *(Q2=A decided)*
- `modules/directory/isolation_integration_test.go`
- `docs/decisions/002-tenant-inclusive-foreign-keys.md`
- `asmita provision-logins` subcommand (`cmd/asmita/provision_logins.go`; revised Q2=C)

**Modified**
- `cmd/asmita/internal/migrate/migrate_integration_test.go` (000008/000007 replay + preflight-negative; critic F3/F4, NEW-1/NEW-4)
- `cmd/asmita/admin_integration_test.go` (header-spoof test + header-capable helper; F14)
- `cmd/asmita/main.go` *(Q2=A revised C: per-pool DSN wiring from `TENANT_DATABASE_URL`/`SYSTEM_DATABASE_URL`)*
- `Makefile` test target + CI workflow step *(Q2=A revised C: `provision-logins` step; export 2 DSNs + `TENANT_LOGIN_PASSWORD`/`SYSTEM_LOGIN_PASSWORD`; `-p 1`)*
- `docs/STRUCTURE.md` config/env inventory *(Q2=A revised C: register the four env names; NEW-2)*
- `modules/directory/README.md`
- `docs/designs/M1-identity-directory/009-directory-data-model.md` (§8 supersession note; F11)
- `docs/research/2026-10-12-technical-multitenant-rls-isolation-testing.md` + `.../go-pgx-pooling.md` (pgx-reset erratum; F12 — already applied)
- `MILESTONES.md` 1.6 tick (verification)
