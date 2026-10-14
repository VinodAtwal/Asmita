# RLS bypass / leak vectors — multi-tenant PostgreSQL isolation testing

**Axis:** every known way a low-privilege `NOBYPASSRLS` application role can read or
write another tenant's rows despite Row-Level Security, and whether each is a real
threat.

**Context (Asmita):** pooled tables carrying `tenant_id text NOT NULL`, `ENABLE` +
`FORCE ROW LEVEL SECURITY`, policy `tenant_id = current_setting('app.tenant_id', true)`,
request-path role `tenant_app NOLOGIN NOBYPASSRLS`, instance-job role
`system_batch NOLOGIN BYPASSRLS`, tenant context injected transaction-locally via
`SET LOCAL` (`libs/tenancy/tenancy.go`). Tables are owned by the migration/deploy DSN
user (superuser in dev), not by `tenant_app`.

**Method.** Claims below are sourced from PostgreSQL primary documentation, official
CVE advisories, and PostgreSQL mailing-list threads by core developers, and were
**empirically reproduced** against the Asmita dev container
(`PostgreSQL 16.15`, `postgres:16`, role `tenant_app`) using scratch schema `rsx`
(dropped after testing). Reproductions are labelled *"verified 2026-10-12 on PG 16.15"*
and are my own synthesis, not vendor statements. Confidence and tier are per claim.

**Tier legend.** Primary = PostgreSQL official docs / CVE advisory / core-dev mailing
list. Established = recognised practitioner sources (Crunchy Data, pganalyze, Neon,
PlanetScale, Heroku, PgBouncer project). Low = individual/company blogs — flagged
prominently where used.

---

## Summary table

| # | Vector | Exploitable by `tenant_app` (NOBYPASSRLS)? | Severity | Primary defensive control |
|---|--------|--------------------------------------------|----------|---------------------------|
| 1 | Referential-integrity (FK) check bypasses RLS | **Yes — cross-tenant write + existence oracle** | High | No FK whose parent/child can be cross-tenant; composite `(tenant_id, …)` FK + matching RLS; or no cross-table FKs on tenant data |
| 2 | `SECURITY DEFINER` function/view owned by a privileged or owner role | **Yes if the definer role is BYPASSRLS/superuser/owner** | High | No app-reachable definer objects owned by privileged/owner roles; `security_invoker` views; `SET search_path = pg_catalog, …` prevents *privilege escalation* but not *RLS bypass* |
| 2b | `search_path` hijack of a definer function | **No in Asmita** (app role has no `CREATE` on any schema) | Low here / High generally | `REVOKE CREATE ON SCHEMA public FROM PUBLIC`; `SET search_path` on every definer function; qualify names |
| 3 | Table owner bypasses RLS | **No** (`tenant_app` owns nothing); mitigated by `FORCE` | High if owner = app role | `FORCE ROW LEVEL SECURITY` on every tenant table; app role must not own tables; test as the app role, never as owner/superuser |
| 4 | `BYPASSRLS` / superuser / `SET ROLE` / membership escalation | **No** as written; **Yes** if granted membership in a BYPASSRLS/owner role | Critical if misconfigured | `tenant_app` must not be a member of any `BYPASSRLS`, superuser, or table-owning role; never grant it `SET` option chains to such roles |
| 5 | Missing / empty GUC (`current_setting(..., true)`) | **No — deny-closed**; footgun is the empty-string-after-`SET LOCAL` case | Medium (correctness) | Deny-closed policies; treat NULL/`''` as no tenant; server-side validation that a tenant is always set; never grant elevated access on "missing" |
| 6 | `row_security = off`, `COPY`, `pg_dump`, `TRUNCATE`, `REFERENCES` | **No** for `row_security`/`COPY`; `TRUNCATE`/`REFERENCES` are *not* RLS-subject if granted (they aren't) | Medium | Don't grant `TRUNCATE`/`REFERENCES` to the request role; `pg_dump` only as a bypass role or `--enable-row-security` per tenant |
| 7 | Constraint / error oracles (unique, FK) and planner-statistics leaks | **Yes — metadata/existence leakage** | Medium (info leak) | Avoid global unique constraints on tenant data (scope uniqueness to `(tenant_id, …)`); keep Postgres patched (CVE-2019-10130, CVE-2025-8713); accept/limit timing side channels |
| 8 | Connection-pool leakage (session `SET` vs `SET LOCAL`) | **Yes if session-level `SET` survives on a recycled connection** | High if present | Always `SET LOCAL` in the same tx; reset/prepare on checkout; transaction-pooling caveats; test with a deliberately stale session value |

---

## 1. Does referential-integrity (FK) checking bypass RLS?

**Yes — this is documented, intentional, and reproducible.** According to the
PostgreSQL documentation, *"Referential integrity checks, such as unique or primary key
constraints and foreign key references, always bypass row security to ensure that data
integrity is maintained. Care must be taken when developing schemas and row level
policies to avoid 'covert channel' leaks of information through such referential
integrity checks."* ([PostgreSQL 18, Row Security Policies §5.9](https://www.postgresql.org/docs/current/ddl-rowsecurity.html),
accessed 2026-10-12, confidence: High, tier: Primary). The same page notes that
*"Operations that apply to the whole table, such as `TRUNCATE` and `REFERENCES`, are not
subject to row security."* This matches the design decision recorded by PostgreSQL core
developers during the RLS implementation: Tom Lane argued that *"RLS checks are not
applied during FK trigger queries, ie the FK triggers can always see everything even
though they don't run as superuser,"* accepting that *"a poorly-chosen FK arrangement
will allow some leakage of row-existence info"*
([Tom Lane, pgsql-hackers, 2013-10-29](https://www.postgresql.org/message-id/32424.1383055314%40sss.pgh.pa.us),
accessed 2026-10-12, confidence: High, tier: Primary). The PostgreSQL wiki lists this
explicitly as *"The FOREIGN KEY side channel"* and recommends *"synthetic keys or no
foreign keys at all … between RS [row-security] tables"*
([PostgreSQL wiki, Row-security](https://wiki.postgresql.org/wiki/Row-security), accessed
2026-10-12, confidence: High, tier: Primary).

**Mechanism.** The RI trigger for an FK check runs with the effective user changed to the
*owner of the referenced (parent) table* and with row security disabled for the check
(`SECURITY_ROW_LEVEL_DISABLED` / local-userid change). Therefore a child row can be
inserted whose FK points at a parent row the inserting session cannot itself `SELECT`.
Because `WITH CHECK` is evaluated on the *child's own columns* only, a `WITH CHECK
(tenant_id = current_setting('app.tenant_id', true))` is perfectly satisfied while
`parent_id` points into another tenant.

**Minimal reproduction (verified 2026-10-12 on PG 16.15).**

```sql
-- parent owned by "B" is invisible to tenant "A"
CREATE TABLE rsx.parent (id int PRIMARY KEY, tenant_id text NOT NULL);
CREATE TABLE rsx.child  (id int PRIMARY KEY,
                         parent_id int REFERENCES rsx.parent(id),
                         tenant_id text NOT NULL);
ALTER TABLE rsx.parent ENABLE ROW LEVEL SECURITY;
ALTER TABLE rsx.parent FORCE  ROW LEVEL SECURITY;
ALTER TABLE rsx.child  ENABLE ROW LEVEL SECURITY;
ALTER TABLE rsx.child  FORCE  ROW LEVEL SECURITY;
CREATE POLICY p ON rsx.parent USING (tenant_id = current_setting('app.tenant_id', true))
                       WITH CHECK (tenant_id = current_setting('app.tenant_id', true));
CREATE POLICY p ON rsx.child  USING (tenant_id = current_setting('app.tenant_id', true))
                       WITH CHECK (tenant_id = current_setting('app.tenant_id', true));
INSERT INTO rsx.parent VALUES (1,'A'), (2,'B');

SET ROLE tenant_app;                 -- NOBYPASSRLS
SET app.tenant_id = 'A';
SELECT count(*) FROM rsx.parent;     -- => 1  (B's row hidden)
INSERT INTO rsx.child (id,parent_id,tenant_id) VALUES (200, 2, 'A');  -- INSERT 0 1 !!
```

The insert **succeeds**: a tenant-A child row now references tenant-B's parent. I also
repeated this with the tables owned by a **non-superuser, `NOBYPASSRLS`** role
(`rsx_owner`) and `FORCE ROW LEVEL SECURITY` re-applied after the ownership change — the
cross-tenant insert still succeeded. This proves the bypass is intrinsic to RI checking,
not an artefact of the owner being superuser. (Confidence: High — primary docs + core-dev
statement + independent reproduction.)

**Is it a real threat for a `tenant_app`-style role?** Yes for the *write* direction, and
yes for the *oracle* direction (see vector 7). In Asmita, `directory.memberships` carries
`user_id uuid REFERENCES directory.users(id)` and `group_id uuid REFERENCES
directory.groups(id)`, while `users`/`groups` are RLS-protected
(`modules/directory/migrations/000002_directory_data_model.up.sql:42-43,80-90`). A
tenant-A membership row could therefore be created pointing at a tenant-B user/group
unless the application never supplies a foreign `user_id`/`group_id` (it doesn't today,
but RLS will not stop it). This is a genuine gap the isolation matrix must test.

**Defensive control.** Because FK/RI checks can never be made RLS-aware in current
PostgreSQL, the only robust controls are schema-level: (a) do not place cross-tenant FKs
on RLS tables — use synthetic/business keys, or (b) make every FK **composite and
tenant-inclusive** (`UNIQUE (tenant_id, id)` on the parent, FK `(tenant_id, user_id)
REFERENCES … (tenant_id, id)`), so the RI check can only match a parent in the same
tenant; and (c) keep the RI parent tables under the same `FORCE ROW LEVEL SECURITY` +
policy so a non-FK `SELECT` still can't read them. Composite keys are what the wiki
recommends in spirit ("synthetic keys or no foreign keys at all"); the composite-FK form
is my synthesis and is the strongest available database-level fix. Note the PostgreSQL
docs also warn that policy sub-`SELECT`s against other tables create **race-condition
leakage** and suggest `SELECT … FOR SHARE` or `ACCESS EXCLUSIVE` locks when policies read
other tables ([PG 18 §5.9](https://www.postgresql.org/docs/current/ddl-rowsecurity.html),
Primary).

**Important related risk — FK cascades running operator triggers under an RLS-exempt
context.** Craig Ringer documented that an `ON DELETE/UPDATE CASCADE` RI trigger can
invoke user-defined triggers in a security context where RLS is disabled, letting a
low-privilege user exfiltrate an RLS table ([Craig Ringer, 2013-11-01](https://www.postgresql.org/message-id/52736D05.8020803%402ndquadrant.com),
accessed 2026-10-12, confidence: Medium, tier: Primary). Noah Misch later called the
`SECURITY_ROW_LEVEL_DISABLED` mode a *"security landmine"* and it was subsequently
removed/constrained ([Noah Misch, 2015-09-14](https://www.postgresql.org/message-id/20150914072916.GC3553126%40tornado.leadboat.com),
accessed 2026-10-12, confidence: Medium, tier: Primary). Practical rule: **avoid cascading
FKs between RLS tables**; if cascades are unavoidable, re-validate that no user-defined
trigger fires in the cascade path. (This is a legacy-hardening point; I did not reproduce
a working exploit on PG 16, and no source shows it unpatched on current versions — gap
noted below.)

---

## 2. `SECURITY DEFINER` functions + `search_path` hijacking

Two distinct problems are conflated in common advice: **privilege escalation via
`search_path` hijack** and **RLS bypass via definer privileges**. They have different
fixes, and the second survives the first's fix.

### 2a. RLS bypass via the definer's privileges

**Mechanism.** A `SECURITY DEFINER` function runs with the privileges of its owner; a
view (by default) is evaluated with the *view owner's* permissions and, per the
documentation, *"If any of the underlying base relations has row-level security enabled,
then by default, the row-level security policies of the view owner are applied … However,
if the view has `security_invoker` set to `true`, then the policies and permissions of the
invoking user are used instead"* ([PostgreSQL 18, CREATE VIEW](https://www.postgresql.org/docs/18/sql-createview.html),
accessed 2026-10-12, confidence: High, tier: Primary). If the definer/view owner is a
superuser or has `BYPASSRLS` (in Asmita: `system_batch`, and the deploy/migration role),
then a definer object exposes **all tenants' rows** to any role allowed to execute/select
it. pganalyze describes exactly this: *"when you use RLS together with a view … Views, by
default, are loading the whole data, not taking any RLS policies into account"*
([pganalyze, 5mins of Postgres E28](https://pganalyze.com/blog/5mins-postgres-row-level-security-bypassrls-security-invoker-views-leakproof-functions),
2022-07-28, accessed 2026-10-12, confidence: High, tier: Established).

**Minimal reproduction (verified 2026-10-12 on PG 16.15).** With a BYPASSRLS role
`system_batch` as the definer:

```sql
CREATE VIEW rsx.v_bypass AS SELECT * FROM rsx.parent;
ALTER VIEW rsx.v_bypass OWNER TO system_batch;   -- BYPASSRLS
GRANT SELECT ON rsx.v_bypass TO tenant_app;
SET ROLE tenant_app; SET app.tenant_id = 'A';
SELECT string_agg(id::text, ',') FROM rsx.v_bypass;   -- => "1,2"  (both tenants!)
```

The same happened for a `SECURITY DEFINER` SQL function owned by `system_batch` with a
hardened `SET search_path = pg_catalog, rsx`. This is the key finding: **`SET search_path`
prevents *privilege escalation* but does nothing to prevent the *RLS bypass* — the bypass
is the definer's `BYPASSRLS`, not the search path.**

**Counter-case I verified (important nuance).** When the definer/view owner is a
**non-superuser, non-`BYPASSRLS` table owner** and the table is under `FORCE ROW LEVEL
SECURITY`, the definer view did **not** leak: `security_invoker=false` view owned by
`rsx_owner` returned only tenant A's row, because `FORCE` makes the policy apply to the
owner too. So `FORCE RLS` neutralises the classic "definer view bypasses RLS" when the
definer is merely the table owner. It does **not** neutralise it when the definer is
`BYPASSRLS`/superuser. (Synthesis from my own test; consistent with the docs statement
that FORCE applies policies to the owner.)

**Defensive control.** (1) Do not expose **any** app-executable view/function owned by a
`BYPASSRLS`, superuser, or table-owning role on the request path; enumerate
`pg_proc`/`pg_class` by `proowner`/`relowner` and assert none are reachable by
`tenant_app`. (2) Prefer `WITH (security_invoker = true)` views (PG 15+;
[CREATE VIEW](https://www.postgresql.org/docs/18/sql-createview.html), Primary). (3) If a
definer function must expose tenant data, do the tenant filtering *inside* it explicitly
and check `pg_class.relrowsecurity`/`relforcerowsecurity` rather than trusting RLS, as
Bytebase advises ([Bytebase, Low tier](https://www.bytebase.com/blog/postgres-row-level-security-footguns/),
2025-09-05, accessed 2026-10-12, confidence: Low, tier: Low — independent corroboration
only). (4) Asmita's `system_batch` must never own schema objects reachable from the
request path; today its only objects are seeded via migrations, but the isolation matrix
should lock this in with a catalog assertion.

### 2b. `search_path` hijacking (privilege escalation within a definer function)

**Mechanism.** Because unqualified SQL object references in PL/pgSQL/SQL functions are
resolved at runtime using the *caller-controlled* `search_path`, a low-privilege user who
can create objects in a schema earlier in the path can shadow a function/operator/table
the definer intended, and have it executed with the definer's privileges. This is exactly
CVE-2018-1058: *"an attacker with a user account could use this flaw to execute code with
the permissions of superuser in the database"*
([PostgreSQL CVE-2018-1058](https://www.postgresql.org/support/security/CVE-2018-1058/),
2018-03-01, accessed 2026-10-12, confidence: High, tier: Primary). The official guide and
the `CREATE FUNCTION` docs state the hardening rule: set `search_path` to trusted schemas
only, with `pg_temp` last — e.g. `SET search_path = admin, pg_temp` — because *"the
temporary-table schema … is searched first by default, and is normally writable by
anyone"* ([PostgreSQL wiki, A Guide to CVE-2018-1058](https://wiki.postgresql.org/wiki/A_Guide_to_CVE-2018-1058:_Protect_Your_Search_Path),
accessed 2026-10-12, Primary; [PostgreSQL 18, CREATE FUNCTION §"Writing SECURITY DEFINER
Functions Safely"](https://www.postgresql.org/docs/18/sql-createfunction.html), accessed
2026-10-12, Primary). Note the docs show the secure pattern as
`SET search_path = admin, pg_temp` (trusted schema, then temp *last*), not
`pg_catalog, …`; in practice a common hardening is `SET search_path = pg_catalog, pg_temp`
or explicit schema-qualification of every referenced object. The `pg_catalog` schema is
always searched first unless explicitly placed later
([PostgreSQL 18, Schemas §5.10](https://www.postgresql.org/docs/current/ddl-schemas.html),
Primary). There is also an officially documented escalation route where a role that
*inherits* a role's privileges but cannot `SET ROLE` to it can still obtain full access by
redefining objects that role owns — a "Trojan horse"
([PostgreSQL 18, GRANT](https://www.postgresql.org/docs/current/sql-grant.html), Primary).

**Is it exploitable by `tenant_app`?** In Asmita, **no** in the current grants:
`tenant_app` holds only `USAGE` on the module schemas, never `CREATE`
(`modules/directory/migrations/000001_directory_tenancy.up.sql:36`), and PostgreSQL 15+
removes the default `CREATE` on `public` from `PUBLIC`. With no schema where it can
create objects, it cannot place a shadowing object in any definer's search path. The
vector becomes live the moment anyone grants the app role `CREATE` on any schema, or
deploys a definer function with an unhardened `search_path` reachable by a role that
*does* have `CREATE`. Note the deeper point: even a safe `SET search_path` does not fix
the RLS bypass in §2a — it only fixes the escalation.

**Defensive control.** `REVOKE CREATE ON SCHEMA public FROM PUBLIC` (default in PG 15+,
but re-check upgraded databases); ensure `tenant_app` has no `CREATE` on any schema;
attach `SET search_path = <trusted>, pg_temp` to **every** function (not only definers,
per the 2023–2024 mailing-list discussion that `search_path` is a correctness problem for
`SECURITY INVOKER` functions and expression indexes too
([Jeff Davis, 2023-08-12](https://www.postgresql.org/message-id/2710f56add351a1ed553efb677408e51b060e67c.camel@j-davis.com),
accessed 2026-10-12, confidence: Medium, tier: Primary)); `REVOKE EXECUTE … FROM PUBLIC`
on definer functions and grant selectively. The 2023 `SEARCH`-clause proposal shows
upstream is moving toward safe-by-default by having functions use
`pg_catalog, pg_temp` rather than the session path — worth tracking.

---

## 3. Table OWNER and `ALTER TABLE … FORCE ROW LEVEL SECURITY`

**When the owner bypasses.** *"the table's owner is typically not subject to row security
policies"* and *"[s]uperusers and roles with the `BYPASSRLS` attribute always bypass the
row security system … Table owners normally bypass row security as well, though a table
owner can choose to be subject to row security with `ALTER TABLE … FORCE ROW LEVEL
SECURITY`"* ([PG 18 §5.9](https://www.postgresql.org/docs/current/ddl-rowsecurity.html),
Primary). `FORCE`/`NO FORCE` *"control the application of row security policies belonging
to the table when the user is the table owner"*
([PG 18, ALTER TABLE](https://www.postgresql.org/docs/current/sql-altertable.html),
Primary). Also note "owner" includes **members of the owning role**: a session that
inherits the owner role's privileges (or is that role) counts as owner
(confirmed indirectly by [now-next.nl, Low](https://now-next.nl/en/insights/postgresql-debug-row-level-security-no-rows/),
2026-10-04, accessed 2026-10-12, confidence: Low, tier: Low; and by the GRANT docs'
inheritance rules, Primary).

**Does the app role own tables?** No. In Asmita, tables are created by the migration DSN
user (superuser `asmita` in dev; a deploy role in prod) and `tenant_app` is only granted
`USAGE`/DML. So the owner-bypass is not directly exploitable — **provided two conditions
hold, both of which the matrix must assert**: (a) `tenant_app` is not made an owner or
member of the owning role, and (b) every tenant table has `FORCE ROW LEVEL SECURITY`, not
just `ENABLE`. Condition (b) is the classic silent failure: *"If your application connects
as the owner, you've enabled RLS that does nothing"* ([Bytebase, Low](https://www.bytebase.com/blog/postgres-row-level-security-footguns/),
accessed 2026-10-12, tier: Low); pganalyze similarly warns people test as superuser and
misconclude RLS works ([pganalyze E28](https://pganalyze.com/blog/5mins-postgres-row-level-security-bypassrls-security-invoker-views-leakproof-functions),
Established).

**Verified 2026-10-12 on PG 16.15 (non-superuser, `NOBYPASSRLS` owner `rsx_owner`):**
- owner, `FORCE` table, `row_security=on` → **1 row** (RLS applied, `FORCE` works);
- owner, **unforced** table, `row_security=on` → **2 rows** (owner bypassed);
- owner, `FORCE` table, `row_security=off` → **ERROR** `query would be affected by
  row-level security policy for table "forced"` + `HINT: To disable the policy for the
  table's owner, use ALTER TABLE NO FORCE ROW LEVEL SECURITY.`.

**Defensive control.** `FORCE ROW LEVEL SECURITY` on every tenant table (Asmita does this
in migrations `000001`–`000006`), the app role owns nothing, and a CI assertion that no
`tenant_app`-reachable relation has `relrowsecurity = false OR relforcerowsecurity =
false` for tenant-scoped tables. Test **as** `tenant_app`, never as owner/superuser.

---

## 4. `BYPASSRLS` / superuser / `SET ROLE` escalation from a `NOBYPASSRLS` role

**Can a role `SET ROLE` to a role it isn't a member of? No.** *"The specified `role_name`
must be a role that the current session user is a member of. (If the session user is a
superuser, any role can be selected.)"* ([PG 15, SET ROLE](https://www.postgresql.org/docs/15/sql-set-role.html),
accessed 2026-10-12, confidence: High, tier: Primary). Membership is controlled by the
`SET` option on the grant, defaulting to true, and can be chained only through grants each
with `SET TRUE` ([PG 18, Role Membership §21.3](https://www.postgresql.org/docs/current/role-membership.html),
Primary; [PG 18, GRANT](https://www.postgresql.org/docs/current/sql-grant.html), Primary).

**Verified 2026-10-12 on PG 16.15.** `SET SESSION AUTHORIZATION tenant_app; SET ROLE
rsx_owner;` → `ERROR: permission denied to set role "rsx_owner"`. Confirms a
`NOBYPASSRLS` non-superuser cannot escape to an unrelated role.

**The real escalation risk is misconfigured membership.** If `tenant_app` is granted
membership in a `BYPASSRLS` or superuser or table-owning role, it can `SET ROLE` to it and
bypass RLS. I verified that **mere membership does *not* confer `BYPASSRLS`** —
`tenant_app` shown as `pg_has_role(current_user,'bypasser','usage') = t` still saw only
1 row under RLS. This is consistent with the docs' rule that the role attributes
`LOGIN`, `SUPERUSER`, `CREATEDB`, `CREATEROLE` *"are never inherited as ordinary
privileges"* and require an actual `SET ROLE`
([PG 18, Role Membership §21.3](https://www.postgresql.org/docs/current/role-membership.html),
Primary). (`BYPASSRLS` is not in that explicit enumeration, so its non-inheritance is
treated as **empirical on PG 16.15** plus inference from the attribute model, not a
verbatim doc statement — flagging this as a documentation gap; confidence: Medium.)

**Also note Asmita's pool design.** `libs/tenancy/tenancy.go` opens both pools with the
DSN login role and issues `SET ROLE tenant_app` / `SET ROLE system_batch` in
`AfterConnect`. If the DSN login user is a **superuser** (as in dev), then that session
retains the superuser's *set of allowable roles* — changing roles with `SET ROLE` does not
change the set allowed to a later `SET ROLE` (the allowable set is governed by the
*original* session user) ([PG 15, SET ROLE](https://www.postgresql.org/docs/15/sql-set-role.html),
Primary). A stray `RESET ROLE` or `SET ROLE <bypassrole>` on the request-path connection
would then be able to reach any role. The code doesn't do that, but the isolation matrix
should include a test that a tenant-pool connection cannot `RESET ROLE` into
`system_batch`/superuser (and a prod check that the DSN user is *not* superuser). This is
my synthesis; no direct failure was observed.

**Defensive control.** Keep `tenant_app` a `NOLOGIN NOBYPASSRLS` role that is **not a
member of anything privileged** (assert via `pg_auth_members`); ensure the pool DSN login
role is a non-superuser, non-`BYPASSRLS` role; use `pg_has_role(..., 'member')` in the
matrix to prove no transitively-privileged membership exists; prefer connecting directly
as `tenant_app` (with `LOGIN`) over `SET ROLE` from a superuser so the allowable-role set
is itself constrained.

---

## 5. Missing / empty GUC: `current_setting('app.tenant_id', true)` NULL vs `''` vs `RESET`

**Doc semantics.** `current_setting(name [, missing_ok])` *"throws an error unless
missing_ok … is true (in which case NULL is returned)"*; `set_config(name, value,
is_local)` applies *"only during the current transaction"* when `is_local` is true, and *"a
setting can never actually be NULL"* — passing NULL resets to default
([PG 18, System Administration Functions §9.28](https://www.postgresql.org/docs/current/functions-admin.html),
accessed 2026-10-12, confidence: High, tier: Primary). `SET LOCAL` lasts only to the end of
the transaction ([PG 18, SET](https://www.postgresql.org/docs/current/sql-set.html),
Primary).

**The footgun.** After a `SET LOCAL`/`set_config(..., true)` in a transaction ends on a
*reused session*, `current_setting('app.tenant_id', true)` returns the **empty string**,
**not NULL**. This is a long-standing, documented-by-mailing-list behaviour, filed as
PostgreSQL BUG #15646: *"current behavior returns empty string instead of NULL (the initial
value) after transaction is rolled back"*
([BUG #15646, 2019-02-20](https://www.postgresql.org/message-id/15646-0d3caee9f6266f60%40postgresql.org),
accessed 2026-10-12, confidence: High, tier: Primary); Tom Lane: *"The GUC infrastructure
doesn't recognize null as a value"*
([Ruslan Talpa / Tom Lane thread, 2023-01-11](https://www.postgresql.org/message-id/17634C6E-1208-4254-A82F-9B9AEEC2DCA9%40subzero.cloud),
accessed 2026-10-12, confidence: High, tier: Primary).

**Verified 2026-10-12 on PG 16.15.**
- Fresh session, never set: `current_setting('app.tenant_id', true) IS NULL` → **t**;
  policy `tenant_id = NULL` → **0 rows** (deny-closed).
- Same session after `BEGIN; set_config('app.tenant_id','A',true); COMMIT;`:
  `IS NULL` → **f**, `= ''` → **t**; policy `tenant_id = ''` → **0 rows** (deny-closed,
  because `tenant_id` has `CHECK (tenant_id <> '')` and no row can equal '').
- As `tenant_app` with the GUC explicitly set to `''`: count → **0** (deny-closed).

**Is it exploitable?** Not as a leak in Asmita's policy shape: both NULL and `''` yield
zero rows for a `text` column with a non-empty check. The genuine footgun is
**correctness/robustness**, not exposure:
- Policies that special-case NULL as an admin/service bypass (e.g.
  `USING (current_setting('app.tenant_id', true) IS NULL OR tenant_id = …)`) become a
  full cross-tenant hole after any `SET LOCAL` on the connection, because the value is
  `''`, not NULL — such a policy would silently see all rows for `''`? No: `'' IS NULL` is
  false, so it would *not* bypass; the dangerous inverse is a policy that treats a
  *missing* setting as privileged. Conversely a policy `USING (tenant_id =
  current_setting('app.tenant_id', true))` is safe either way.
- Type-mismatch hazard: I verified on PG 16.15 that `'…'::uuid =
  current_setting('app.tenant_id', true)` **fails** with `operator does not exist: uuid =
  text`. Asmita avoids this by storing `tenant_id` as **`text`** and comparing text =
  text (`000002…up.sql:9,70`), so the policy compiles and the `''` case is a clean
  no-match. If any future table stores `tenant_id uuid`, the policy must cast explicitly
  (`tenant_id = current_setting('app.tenant_id', true)::uuid`), which *then* raises
  `invalid input syntax for type uuid: ""` on the empty-string case — fail-loud, not
  fail-open, but a correctness sharp edge worth a test.
- The opposite footgun is omitting `missing_ok` (default false): `current_setting('app.
  tenant_id')` throws when unset. Asmita deliberately passes `true`.

**Defensive control.** Always use the `missing_ok = true` form *and* write the comparison
so NULL/`''` both yield zero rows; never grant elevated access on "setting absent";
normalize with `NULLIF(current_setting('app.tenant_id', true), '')` as Crunchy Data's
tenant pattern does ([Crunchy Data, RLS for Tenants in Postgres](https://www.crunchydata.com/blog/row-level-security-for-tenants-in-postgres),
2024-04-03, accessed 2026-10-12, confidence: High, tier: Established); assert the app
always sets a non-empty tenant before touching data; and add a regression test that runs a
query on a connection where the GUC was left as `''` by a prior transaction (the
connection-pool scenario in §8). Note also the documented sharp edge that a `SET` followed
by `SET LOCAL` in one transaction: after commit the `SET` value takes effect, and the
"initial" state is `''` for user-defined GUCs once touched
([PG 18, SET](https://www.postgresql.org/docs/current/sql-set.html), Primary).

---

## 6. `COPY`, `pg_dump`, views, and `SET row_security = off`

**`row_security` cannot be used by a normal role to turn RLS off.** *"This variable
controls whether to raise an error in lieu of applying a row security policy. … When set
to `off`, queries fail which would otherwise apply at least one policy. … This variable
has no effect on roles which bypass every row security policy, to wit, superusers and
roles with the `BYPASSRLS` attribute."*
([PG 18, Client Connection Defaults §19.11](https://www.postgresql.org/docs/current/runtime-config-client.html),
accessed 2026-10-12, confidence: High, tier: Primary). The §5.9 page reiterates: *"This
does not in itself bypass row security; what it does is throw an error if any query's
results would get filtered by a policy."*
([PG 18 §5.9](https://www.postgresql.org/docs/current/ddl-rowsecurity.html), Primary).
**Verified on PG 16.15:** as `tenant_app`, `SET row_security = off; SELECT …` →
`ERROR: query would be affected by row-level security policy for table "parent"`; for a
`FORCE`-table owner it errored too (hint: `ALTER TABLE NO FORCE`). A **superuser** is
unaffected. So the answer to "can a normal role turn RLS off?" is **no** — it can only
turn a quiet empty result into a loud error.

**`COPY`.** *"If row-level security is enabled for the table, the relevant `SELECT`
policies will apply to `COPY table TO` statements. Currently, `COPY FROM` is not supported
for tables with row-level security. Use equivalent `INSERT` statements instead."*
([PG 18, COPY](https://www.postgresql.org/docs/current/sql-copy.html), accessed
2026-10-12, confidence: High, tier: Primary). **Verified on PG 16.15:** `COPY rsx.parent
TO STDOUT` as tenant A returned only A's row; `COPY … FROM STDIN` →
`ERROR: COPY FROM not supported with row-level security`; with `row_security=off`,
`COPY TO` errored. So `COPY` is not a bypass for a `NOBYPASSRLS` role.

**`pg_dump`.** `pg_dump` sets `row_security = off` by default, and *"superusers and the
owner of the table being dumped always bypass RLS"*; if the dumping role is subject to RLS
and has no bypass, the dump **fails** rather than silently producing a partial backup
([PG 18, CREATE ROLE](https://www.postgresql.org/docs/current/sql-createrole.html),
accessed 2026-10-12, confidence: High, tier: Primary). `--enable-row-security` is the
explicit opt-in to dump only the rows the role can see (corroborated at Low tier by
[now-next.nl](https://now-next.nl/en/insights/postgresql-debug-row-level-security-no-rows/),
2026-10-04, confidence: Low, tier: Low). Implication: run backups as the system/bypass
role (Asmita's `system_batch`), never as `tenant_app`, and never rely on `row_security=off`
to widen visibility from the app role.

**`TRUNCATE` and `REFERENCES`.** *"Operations that apply to the whole table, such as
`TRUNCATE` and `REFERENCES`, are not subject to row security."*
([PG 18 §5.9](https://www.postgresql.org/docs/current/ddl-rowsecurity.html), Primary). A
role granted `TRUNCATE` on a tenant table can wipe **all** tenants' rows; a role granted
`REFERENCES` can create FKs into other tenants' rows (the §1 vector). Asmita grants
`tenant_app` only `SELECT, INSERT, UPDATE, DELETE` — never `TRUNCATE` or `REFERENCES`
(`000002…up.sql:89-90`, `000004…up.sql:76`) — but this is a **critical grant-invariant to
assert in CI**, because a stray `GRANT ALL` would silently break isolation.

**Views.** Covered in §2a: default views use the *owner's* policies; `security_invoker`
views use the *caller's* ([PG 18, CREATE VIEW](https://www.postgresql.org/docs/18/sql-createview.html),
Primary). Also note `security_barrier` should be used when a view is intended to enforce
RLS, to stop malicious operators/functions receiving rows before the view has filtered
them ([PG 18, Rules and Privileges §39.5](https://www.postgresql.org/docs/18/rules-privileges.html),
Primary).

**Defensive control.** Keep `row_security` at its default `on` on the app pool; never
grant `TRUNCATE`/`REFERENCES`/`TRIGGER` to the request role; use `security_invoker` views;
back up via the bypass role.

---

## 7. Constraint / index / error oracles and statistics leaks

RLS filters *rows*, not *existence signals*; errors and planner metadata leak
cross-tenant facts. The PostgreSQL wiki calls this out explicitly: *"[i]f we try to insert
a value which violates a PK constraint, we can assume existence of invisible PK from the
error. The same issue exists in a Foreign Key relationship situation"*
([PostgreSQL wiki, Row-security](https://wiki.postgresql.org/wiki/Row-security), accessed
2026-10-12, confidence: High, tier: Primary). The docs likewise warn to *"avoid 'covert
channel' leaks of information through such referential integrity checks"*
([PG 18 §5.9](https://www.postgresql.org/docs/current/ddl-rowsecurity.html), Primary).

**7a. Global unique-constraint oracle (verified 2026-10-12 on PG 16.15).** With a
*global* `UNIQUE(email)` on an RLS table, tenant A sees 0 rows but `INSERT` of an email
that tenant B already owns fails with `duplicate key value violates unique constraint
"acct_email_key"` — proving the value exists in another tenant. This is the same class
Bytebase lists as *"Unique Constraint Cross-Tenant Leakage"* ([Bytebase, Low](https://www.bytebase.com/blog/postgres-row-level-security-footguns/),
2025-09-05, confidence: Low, tier: Low). **Control:** scope uniqueness to
`(tenant_id, …)`; Asmita already does this for groups (`UNIQUE (tenant_id, name)`) and
memberships (partial unique on `(tenant_id, user_id, group_id)`), and enforces `users.email`
uniqueness in code rather than by a global DB constraint (decision A in D009) precisely
because a global email unique index would be both a cross-tenant oracle and a merge-key
problem (`000002…up.sql:6-7,32,56-57`).

**7b. FK-violation oracle (verified 2026-10-12 on PG 16.15).** As tenant A, inserting a
child row with a `parent_id` that *exists* under tenant B succeeds (no error), while a
non-existent `parent_id` fails with `insert or update on table "child" violates foreign
key constraint … Key is not present in table "parent"`. The success/failure binary is an
existence oracle for arbitrary parent ids. Note the error text itself did not echo the key
values in my PG 16.15 run, but the boolean outcome is enough. **Control:** same as §1
(no cross-tenant FKs / composite tenant-inclusive FKs); additionally, avoid exposing raw
constraint-violation errors to clients (map to a generic message).

**7c. Planner-statistics leaks (patched CVEs).** RLS is *not* consulted when the planner
reads `pg_statistic`/extended statistics, so a crafted leaky operator can read sampled
column values from rows RLS should hide. This is CVE-2019-10130 *"Selectivity estimators
bypass row security policies"* ([PostgreSQL CVE-2019-10130](https://www.postgresql.org/support/security/CVE-2019-10130/),
2019-05-06, accessed 2026-10-12, confidence: High, tier: Primary) and the earlier
CVE-2017-7484, and it *recurred* for partitioning/inheritance hierarchies in
**CVE-2025-8713** *"PostgreSQL optimizer statistics can expose sampled data within a view,
partition, or child table … statistics allow a user to read sampled data that a row
security policy intended to hide … Reachable statistics data notably included histograms
and most-common-values lists"*
([PostgreSQL CVE-2025-8713](https://www.postgresql.org/support/security/CVE-2025-8713/),
fixed 2025-08-14 in 17.6/16.10/15.14/14.19/13.22, accessed 2026-10-12, confidence: High,
tier: Primary). **Control:** keep the server patched (this is the dominant control — the
leak is memory/error-surface, not policy shape); if tenant tables are partitioned or use
inheritance, confirm the CVE-2025-8713 fix level; consider not granting broader `SELECT`
than necessary so the attack surface is small.

**7d. Timing side channels.** Even when rows are hidden, query timing can reveal whether
matching rows exist. This is asserted at Low tier by Bytebase (footgun #6) and now-next,
and is plausible but hard to quantify; **no primary PostgreSQL source establishes a
practical exploit** in the tenant-isolation setting. *No primary source found* for a
concrete cross-tenant timing attack on RLS. Treat as a residual risk; control via
constant-ish query plans is impractical, so accept and document. (Synthesis; flag gap.)

**Defensive control summary.** Scope all uniqueness to include `tenant_id`; avoid global
unique/FK constraints on tenant data or make FKs tenant-composite; patch PostgreSQL;
do not surface raw constraint errors to untrusted callers.

---

## 8. Connection-pool leakage: session `SET` vs `SET LOCAL`, PgBouncer

**Mechanism.** A session-level `SET app.tenant_id = <tenant>` persists across transactions
on a pooled connection; if that connection is recycled to a request for a different
tenant and the `SET LOCAL`/`set_config(..., true)` that should precede the work is missing
or fails, the next query runs under the *previous* tenant's GUC — a cross-tenant read/write.
The safe pattern is to set tenant context **transaction-locally** at the start of every
transaction, which is exactly what `libs/tenancy/tenancy.go:34-49` does (it also
overwrites any stale session value): *"SET LOCAL … the effects … last only till the end of
the current transaction"*
([PG 18, SET](https://www.postgresql.org/docs/current/sql-set.html), Primary).

**PgBouncer.** Under **transaction pooling**, *"the `server_reset_query` is not used,
because in that mode, clients must not use any session-based features, since each
transaction ends up in a different connection and thus gets a different session state"*
([PgBouncer config](https://www.pgbouncer.org/config), accessed 2026-10-12, confidence:
High, tier: Established). The project's own feature matrix marks `SET`/`RESET` as **Never**
compatible with transaction pooling ([PgBouncer features](https://www.pgbouncer.org/features),
accessed 2026-10-12, tier: Established). Heroku's guidance: *"You can only change the
session state via `SET` with `SET LOCAL` so that the changes are scoped only to the
currently executing transaction. Never use `SET SESSION` or `SET` alone, which defaults to
`SET SESSION` with transaction pooling."*
([Heroku, PgBouncer best practices](https://devcenter.heroku.com/articles/best-practices-pgbouncer-configuration),
accessed 2026-10-12, tier: Established). There is a documented security angle: PgBouncer
1.7 changed the `server_reset_query_always` default so the reset query no longer runs in
transaction-pooling mode, and a commenter argued this is *"a security risk since it could
be used by an untrusted client to affect the action of another more privileged client"*
([PgBouncer issue #110](https://github.com/pgbouncer/pgbouncer/issues/110), 2016-02-09,
accessed 2026-10-12, confidence: Medium, tier: Established). Conversely, the default
`server_reset_query = DISCARD ALL` in session pooling *"clean[s] any changes made to the
database session"* (PgBouncer config, Established).

**Asmita specifics.** The pool issues `SET ROLE tenant_app` **once per connection** in
`AfterConnect` (session-level by design, to pin the role). That is compatible only with
session-style reuse of the same pgx pool connection, where the role is intentionally
persistent and the *tenant* is re-set per transaction. The existing test
`modules/directory/tenancy_integration_test.go:187` already simulates the hazard by
issuing a session-level `set_config('app.tenant_id', <other tenant>, false)` and then
asserting the per-transaction `SET LOCAL` overrides it. This is the right regression test;
the matrix should broaden it to: (a) stale tenant left by a prior tx on the same pooled
connection; (b) stale tenant left by a *different* logical request; (c) empty-string
stale value (see §5); (d) after `RESET ROLE`/pool error paths.

**Defensive control.** Always `SET LOCAL` (or `set_config(..., true)`) inside the same
transaction; never rely on session state for tenant; if using PgBouncer, either use
session pooling with `DISCARD ALL`, or transaction pooling with the app guaranteed to use
only `SET LOCAL`; set `server_reset_query_always = 1` if any session state can leak;
for Asmita's own pgxpool, ensure the connection is never handed to request code without
`tenancy.Begin` having run, and add an assertion/guard that `app.tenant_id` is non-empty
before first query.

---

## Cross-cutting conflicts and documentation gaps

- **`row_security=off` vs `FORCE` — historical wording conflict.** A 2015 commit message
  states *"row_security=off overrides FORCE ROW LEVEL SECURITY, to ensure pg_dump output
  is complete"* ([Stephen Frost, 2015-10-05](https://www.postgresql.org/message-id/E1ZiuE0-0001YF-DV%40gemulon.postgresql.org),
  accessed 2026-10-12, tier: Primary). On **PG 16.15 I observed the opposite for a
  non-superuser `FORCE`-table owner**: `row_security=off` raised an error with a hint to
  use `ALTER TABLE NO FORCE`, rather than returning all rows. The resolution is that the
  2015 statement concerns the *bypassing* role (superuser `pg_dump`) and the current
  documented rule ("no effect on roles which bypass …") governs subject roles. **Practical
  takeaway: don't trust `row_security=off` to widen visibility; it only errors.** Flagged
  as a wording-level conflict, not a behavioural surprise on modern versions.
- **`BYPASSRLS` inheritance is under-documented.** The docs enumerate `LOGIN`,
  `SUPERUSER`, `CREATEDB`, `CREATEROLE` as never-inherited but do not explicitly cover
  `BYPASSRLS`; I empirically found `BYPASSRLS` is **not** conferred by mere membership
  (PG 16.15). Treat as Medium confidence and re-verify on the target version.
- **`COPY FROM` / `row_security` / `pg_dump` all produce *errors* (fail-loud), not silent
  leaks, for `NOBYPASSRLS` roles** — corroborated by two independent sources (PG docs +
  now-next, the latter Low tier).
- **Low-tier sources used only for corroboration.** Bytebase (footguns: definer views,
  CVE-2019-10130 recap, unique-constraint leakage, timing, materialized views, connection
  pooling) and now-next (debugging row level security) are useful but not authoritative;
  every substantive point they make here is independently backed by a Primary source
  except the timing side channel (7d), which has no Primary source.

## Explicit gaps (no source found)

- **No primary source** quantifying a practical **timing side channel** for RLS
  tenant isolation (7d); Bytebase/now-next assert it qualitatively.
- **No primary source** on the exact current behaviour of `row_security=off` for a
  `FORCE`-table owner across all supported majors; my PG 16.15 observation conflicts with
  the 2015 commit wording. Re-test on 15/17/18 before encoding an assertion.
- **No source found** for an unpatched exploit of the FK-cascade trigger abuse (Craig
  Ringer 2013) on PostgreSQL 16; it appears historical/hardened, but I did not prove a
  clean negative.
- **No source found** confirming whether `BYPASSRLS` is inheritance-exempt by design or
  by accident; only empirical PG 16.15 evidence.
- **`CREATE POLICY` / `pg_policies` leakage** (an unprivileged role reading other tenants'
  *policy* text) was not investigated; policies are per-table, not per-tenant, so likely
  not a cross-tenant oracle — but out of scope here.

## Isolation-test-matrix implications (synthesis for Asmita)

Each vector maps to a concrete, CI-runnable test against two tenants on one deployment:

1. **FK cross-tenant write** — as tenant A, attempt to insert `memberships(user_id = B's
   user)`, `memberships(group_id = B's group)`; assert **rejected** (currently the RI
   check would allow it unless the app withholds cross-tenant ids — this test will fail
   today and should drive a design decision: composite tenant-inclusive FKs or no FK).
2. **Definer reachability** — catalog assertion: no `pg_proc`/`pg_class` object with
   `proowner`/`relowner` in {superuser, `system_batch`, table-owner} is executable/
   selectable by `tenant_app`; assert all views used on the request path are
   `security_invoker` or owned by `tenant_app`.
3. **Owner/`FORCE`** — assert `relforcerowsecurity = true` on every tenant-scoped
   relation reachable by `tenant_app`; run the whole matrix **as `tenant_app`**, never as
   owner/superuser (regression: a test run as superuser passes vacuously).
4. **Privilege closure** — `assert NOT pg_has_role('tenant_app', r, 'member')` for every
   role `r` with `rolsuper` or `rolbypassrls`; assert `tenant_app` owns nothing.
5. **GUC fail-closed** — unset GUC → 0 rows; `''` GUC → 0 rows; after a prior
   transaction's `SET LOCAL` on the same connection → 0 rows until `tenancy.Begin` sets
   the real tenant; assert no policy treats missing/NULL as privileged.
6. **Whole-table ops** — assert `tenant_app` lacks `TRUNCATE` and `REFERENCES`; assert
   `COPY FROM`/`row_security=off`/`pg_dump` cannot widen the app role's visibility.
7. **Oracle hygiene** — assert no global unique constraint spans tenants (all uniqueness
   is `(tenant_id, …)` or code-enforced); error responses do not echo other-tenant keys;
   server is patched against CVE-2019-10130 / CVE-2025-8713.
8. **Pool leakage** — deliberately set a stale session tenant, then run a request and
   assert the per-transaction `SET LOCAL` wins (extend
   `modules/directory/tenancy_integration_test.go`); repeat with empty-string stale value.
