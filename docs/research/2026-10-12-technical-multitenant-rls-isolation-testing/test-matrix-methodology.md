## Test matrix methodology

This section synthesizes industry practices for structuring tenant-isolation tests so they are exhaustive, deterministic, and resilient to schema drift. The guidance below is tailored to a Go + PostgreSQL multi-tenant directory service using pooled tables with `tenant_id`, `FORCE RLS`, a `NOBYPASSRLS` application role, and a `BYPASSRLS` system role with transaction-local `SET LOCAL`.

### 1. Canonical tenant isolation test matrix

A mature approach to tenant isolation testing treats isolation as a property to be verified across every tenant-scoped table and every CRUD operation, for both the owning tenant and a foreign tenant. According to [PostgreSQL Row-Level Security documentation](https://www.postgresql.org/docs/current/ddl-rowsecurity.html) (accessed 2026-10-12, confidence: High, tier: Primary), RLS policies are applied per table and per command (`SELECT`, `INSERT`, `UPDATE`, `DELETE`) and can differ by `USING`/`WITH CHECK` clauses. The PostgreSQL regression suite for RLS ([`src/test/regress/sql/rowsecurity.sql`](https://github.com/postgres/postgres/blob/master/src/test/regress/sql/rowsecurity.sql)) (accessed 2026-10-12, confidence: High, tier: Primary) demonstrates this by exercising policies per command against controlled fixtures rather than a single ad-hoc check.

From this, the canonical structure is a Cartesian matrix:

```
Matrix = {Principal} × {Operation} × {Table}
where
  Principal ∈ {TenantA, TenantB, Anonymous/Unscoped, SystemRoleWithBypassContext (separately)}  (role + transaction context)
  Operation ∈ {List/Select, Read by key, Insert, Update, Delete, Upsert semantics if any}
  Table    ∈ {all tenant-scoped tables with RLS enabled}
```

To avoid hand-writing this per table (which rots as schema grows), mature teams generate the matrix from the database catalog. Tools such as [rlsgrid](https://github.com/matte97p/rlsgrid) (accessed 2026-10-12, confidence: Medium, tier: Established) generate a schema-driven test plan by introspecting tables, RLS state, and policies. Similarly, [rlsautotest](https://github.com/unitautogen/rlsautotest) (accessed 2026-10-12, confidence: Medium, tier: Established) auto-generates a pgTAP suite from catalog inspection. Supabase's testing guidance also recommends systematic policy coverage across tables and commands ([Supabase Database Testing Overview](https://supabase.com/docs/guides/database/testing)) (accessed 2026-10-12, confidence: High, tier: Established).

This suggests the maintenance strategy is: **introspect → plan → generate → assert**. The test harness should discover tenant-scoped tables at runtime (or generate SQL in CI), enumerate expected allow/deny cases per operation, and fail if any table appears without corresponding matrix entries. This prevents new tables from silently escaping coverage.

### 2. "Negative space" testing: deny (errors) vs zero rows

A critical distinction in multi-tenancy is that a cross-tenant query must be *denied*, not silently filtered to an empty result set. According to [PostgreSQL Row-Level Security documentation](https://www.postgresql.org/docs/current/ddl-rowsecurity.html#DDL-ROWSECURITY-POLICIES) (accessed 2026-10-12, confidence: High, tier: Primary), `USING` clauses filter visible rows for `SELECT/UPDATE/DELETE`, while `WITH CHECK` clauses control which new/modified rows are allowed for `INSERT/UPDATE`. If no policy matches or the expression evaluates to false in the right context, the row is not visible or the write is rejected. The expected behavior is a policy violation error for writes that fail `WITH CHECK`, and zero visible rows for reads when filtered by `USING`—these are different failure modes and must both be asserted correctly.

Testing guidance from [Flask-RLS Testing Guide](https://flask-rls.com/docs/guides/testing) (accessed 2026-10-12, confidence: Medium, tier: Established) explicitly recommends asserting: **isolation** (tenant A cannot see tenant B rows), **fail-closed** (no context returns zero rows), **WITH CHECK rejection** on cross-tenant inserts, and **no context leak** across transactions. [rlsautotest](https://github.com/unitautogen/rlsautotest) (accessed 2026-10-12, confidence: Medium, tier: Established) codifies this by generating tests that assert both directions and explicit deny cases, while the [PostgreSQL isolation test suite](https://github.com/postgres/postgres/blob/master/src/test/isolation/README) (accessed 2026-10-12, confidence: High, tier: Primary) demonstrates asserting outcomes (rows returned, errors raised) under concurrency.

Therefore, tests must distinguish:
- **Silent 0 rows (read path)**: With correct `USING` policies and a scoped principal, `SELECT`/`LIST` across tenant boundary should return 0 rows and **no error**. This is the expected filtered result.
- **Error on write (write path)**: `INSERT`/`UPDATE`/`DELETE` that would affect a foreign tenant must be rejected by `WITH CHECK`/policy and raise a "new row violates row-level security policy" (or equivalent) error. Asserting only row count is insufficient here; tests must assert the error is raised.

A common pitfall is testing reads only and concluding isolation holds, while missing `WITH CHECK` on `INSERT/UPDATE` (a write leak). Multiple sources flag this as a frequent error ([rlsgrid README](https://github.com/matte97p/rlsgrid) notes cross-tenant write leaks are often untested; [Supabase Testing Overview](https://supabase.com/docs/guides/database/testing) emphasizes negative cases). This suggests negative-space tests must include error-path assertions for mutating operations.

### 3. Proving RLS is the safety net (independent of app code)

To prove enforcement comes from PostgreSQL RLS—not from application `WHERE` clauses or repository filters—tests must exercise the database through the **application role** while bypassing the application layer.

According to [AWS Prescriptive Guidance on RLS for multi-tenant SaaS](https://docs.aws.amazon.com/prescriptive-guidance/latest/saas-multitenant-managed-postgresql/rls.html) (accessed 2026-10-12, confidence: High, tier: Established), the enforcement must hold regardless of the query source: policies are appended to every query executed under that role. [Flask-RLS Testing Guide](https://flask-rls.com/docs/guides/testing) (accessed 2026-10-12, confidence: Medium, tier: Established) recommends using direct SQL through the connection (not only the ORM) to verify isolation. [Neon guide on testing RLS](https://neon.tech/guides/test-rls-on-neon-branches) (accessed 2026-10-12, confidence: Medium, tier: Established) further states that the path proving enforcement is the one the app uses in production, executed as a role that cannot bypass RLS.

A rigorous methodology therefore includes:
- **Raw SQL path**: Execute `SELECT/INSERT/UPDATE/DELETE` via `database/sql` (or pgx) using the `NOBYPASSRLS` app role, setting transaction-local context via `SET LOCAL app.tenant_id = ...` (or equivalent GUC) without going through repository-layer helper methods that might add `WHERE` filters. This prevents the app from masking a missing policy.
- **Cross-check with owner/bypass context**: Run the same query as the table owner or with bypass semantics in a separate, explicitly marked test to show the difference (documented in §6). The [PostgreSQL RLS docs](https://www.postgresql.org/docs/current/ddl-rowsecurity.html#DDL-ROWSECURITY-PRIVILEGES) (accessed 2026-10-12, confidence: High, tier: Primary) state table owners bypass RLS by default unless `FORCE RLS` is applied.
- **Force RLS verification**: Assert `FORCE RLS` is enabled on all tenant tables (catalog check, §5) so the non-superuser table owner (if any) is still subject to RLS. This is emphasized in multiple guides ([Flask-RLS Testing Guide](https://flask-rls.com/docs/guides/testing), [rls-reference patterns](https://tessl.io/registry/testland/rls-reference/1.0.0/files/references/policy-and-bypass-patterns.md)) (accessed 2026-10-12, confidence: Medium, tier: Established).
- **Negative control tests**: Intentionally drop/relax a policy in a throwaway test (or generate a control suite) and assert the isolation test fails. [rls-policy-tester](https://pypi.org/project/rls-policy-tester) (accessed 2026-10-12, confidence: Medium, tier: Established) ships with control suites designed to fail if the detector is broken, proving the assertions are meaningful.

This combination demonstrates RLS is the enforcement boundary independent of application code.

### 4. Idempotence and isolation of test fixtures

Deterministic, parallel-safe isolation tests require careful fixture design. According to [PostgreSQL isolation test suite README](https://github.com/postgres/postgres/blob/master/src/test/isolation/README) (accessed 2026-10-12, confidence: High, tier: Primary), isolation tests manage multiple concurrent connections and rely on explicit setup/teardown to avoid cross-test contamination. General test hygiene principles ([testthat fixtures](https://testthat.r-lib.org/articles/test-fixtures.html)) (accessed 2026-10-12, confidence: Medium, tier: Established) call for leaving the world as found.

Key practices:
- **Transaction-scoped fixtures**: Run each test in a transaction and `ROLLBACK` at end (pgTAP pattern: `BEGIN; ... SELECT finish(); ROLLBACK;`). This ensures idempotence and allows parallel execution without persistent state ([Supabase Testing Overview](https://supabase.com/docs/guides/database/testing) shows using transactions; [rlsautotest](https://github.com/unitautogen/rlsautotest) uses SAVEPOINT isolation per test).
- **Seed with distinct principals**: Create `TenantA` and `TenantB` with disjoint identifiers (`tenant_id` values) and disjoint owned resources. Seed data as a privileged role (owner/system) outside the RLS path, then switch role/context to the app role for assertions ([Neon guide](https://neon.tech/guides/test-rls-on-neon-branches) recommends splitting migrations/seed as owner from request path as app role).
- **Unique constraints across tenants**: Email (or natural keys) must be unique in the global sense but ownership is by tenant. The schema should enforce global uniqueness where required (e.g. unique email across tenants, or unique (tenant_id, email) depending on product requirement). Test fixtures must generate tenant-scoped unique values (e.g. `alice@tenant-a.test`, `alice@tenant-b.test`) to avoid constraint collisions between tenants. This is a common modeling point in multi-tenant directories ([AWS Prescriptive Guidance](https://docs.aws.amazon.com/prescriptive-guidance/latest/saas-multitenant-managed-postgresql/rls.html) discusses tenant-scoped filtering; [OneUptime RLS guide](https://oneuptime.com/blog/post/2026-01-25-row-level-security-postgresql) (accessed 2026-10-12, confidence: Medium, tier: Established) shows per-tenant data setup).
- **No cross-contamination**: Explicitly assert that seeding for TenantA does not create visible rows for TenantB and vice versa. Include fixture verification tests as part of the suite.
- **Cleanup strategy**: Prefer rollback over DELETE for speed and safety. If not using transactions (e.g. some integration harnesses), use per-test schemas or unique prefixes and truncate tenant-scoped tables in a controlled way. Deterministic IDs (fixed UUIDs) aid reproducibility ([rls-policy-tester fixtures](https://pypi.org/project/rls-policy-tester) uses fixed seed identities).
- **Fail-closed on unscoped context**: Include a test that asserts zero rows/errors occur when no `tenant_id` is set in the session (fail-closed). ([Flask-RLS Testing Guide](https://flask-rls.com/docs/guides/testing) lists this explicitly.)

### 5. Schema-drift guard: discover RLS-enabled tables and fail CI on missing policy

To prevent a new tenant-scoped table from shipping without RLS coverage, the test harness must programmatically discover all tenant-scoped tables that should be RLS-protected and verify policy presence, `enable`/`force` state, and command coverage.

Catalog sources (PostgreSQL system catalogs):
- [`pg_class`](https://www.postgresql.org/docs/current/catalog-pg-class.html) (accessed 2026-10-12, confidence: High, tier: Primary) for relations (tables/views)
- [`pg_policy`](https://www.postgresql.org/docs/current/catalog-pg-policy.html) (accessed 2026-10-12, confidence: High, tier: Primary) for policies
- [`pg_namespace`](https://www.postgresql.org/docs/current/catalog-pg-namespace.html) (accessed 2026-10-12, confidence: High, tier: Primary) for schemas
- [`pg_tables`](https://www.postgresql.org/docs/current/view-pg-tables.html) (accessed 2026-10-12, confidence: High, tier: Primary) convenience view

#### Catalog query idea (detect tables missing required RLS coverage)
The following query (adapted from common practices in [rlsgrid](https://github.com/matte97p/rlsgrid) and [rls-reference](https://tessl.io/registry/testland/rls-reference)) returns tables that are tenant-scoped candidates but appear **not adequately covered** by RLS policies for expected commands. Adjust the schema filter (`sh_vip`, `public`, etc.) and the `tenant_id` column name to your model.

```sql
-- Find tables that should have RLS but lack policies covering key commands
SELECT
  n.nspname AS schema,
  c.relname AS table,
  c.relrowsecurity AS rls_enabled,
  c.relforcerowsecurity AS rls_forced,
  COALESCE(p.policycount, 0) AS policy_count,
  -- crude coverage flags (refine per requirements)
  EXISTS (
    SELECT 1 FROM pg_policy pp
    WHERE pp.polrelid = c.oid AND pp.polcmd IN ('r','a','w','d')  -- SELECT/INSERT/UPDATE/DELETE
  ) AS has_any_policy
FROM pg_class c
JOIN pg_namespace n ON n.oid = c.relnamespace
LEFT JOIN (
  SELECT polrelid, COUNT(*) AS policycount
  FROM pg_policy
  GROUP BY polrelid
) p ON p.polrelid = c.oid
WHERE c.relkind = 'r'                -- ordinary tables
  AND n.nspname NOT IN ('pg_catalog','information_schema')
  -- Heuristic: tables that are tenant-scoped (have tenant_id column)
  AND EXISTS (
       SELECT 1 FROM pg_attribute a
       WHERE a.attrelid = c.oid AND a.attname = 'tenant_id' AND a.attnum > 0 AND NOT a.attisdropped
     )
ORDER BY schema, table;
```

CI should fail if any returned row has `rls_enabled = false` or `rls_forced = false` (for tables owned by app roles) or `policy_count = 0` (no policies). This matches guidance from [Flask-RLS Testing Guide](https://flask-rls.com/docs/guides/testing) (assert FORCE on protected tables) and [rls-reference](https://tessl.io/registry/testland/rls-reference) (detect bypass categories). [rlsautotest](https://github.com/unitautogen/rlsautotest) also produces an audit view of schemas/policies to catch wide-open policies.

Additional schema-drift guards: verify no policy is “wide open” (e.g. `USING (true)` without tenant predicate) via static inspection of `pg_policy.polqual`/`pg_policy.polwithcheck` (treat as suspicious in CI), and assert all tenant tables are present in the generated matrix. This prevents rot as new tables are added.

### 6. Testing the BYPASSRLS system role's blast radius

The system role with `BYPASSRLS` is necessary for cross-tenant operational jobs (migrations, reporting, data repair) but must never be used by the request path. [PostgreSQL RLS documentation](https://www.postgresql.org/docs/current/ddl-rowsecurity.html#DDL-ROWSECURITY-PRIVILEGES) (accessed 2026-10-12, confidence: High, tier: Primary) is explicit: superusers and roles with `BYPASSRLS` bypass RLS by design. Therefore, enforcement must be via **code/config assertions and role controls**, not runtime policy behavior.

Recommended approach:
- **Role property assertions (config-time/CI)**: Verify role attributes in catalog. A simple check: the app role must have `rolbypassrls = false`, the system role must have `rolbypassrls = true`, and neither is a superuser (`rolsuper = false`). Query [`pg_roles`](https://www.postgresql.org/docs/current/view-pg-roles.html) (accessed 2026-10-12, confidence: High, tier: Primary):
  ```sql
  SELECT rolname, rolsuper, rolbypassrls
  FROM pg_roles
  WHERE rolname IN ('app_user','system_batch');
  -- Assert: app_user -> rolsuper=false, rolbypassrls=false
  --         system_batch -> rolsuper=false, rolbypassrls=true
  ```
- **Connection path guardrails (code assertions)**: The application must refuse to start or the request middleware must reject connections where `DATABASE_URL`/pool uses the `BYPASSRLS` role for user-facing requests. [Neon guide](https://neon.tech/guides/test-rls-on-neon-branches) shows a runtime guard that throws if the app connects as a privileged role. In a Go service, assert the role at initialization (query `current_user` or inspect connection config) and fail fast if request handlers would use the bypass role.
- **Environment separation**: Ensure request path uses a different connection pool/credentials than system jobs. CI can scan configuration (env vars, connection strings) to detect accidental reuse.
- **Operational audit (optional but recommended)**: Log which role/context was used for cross-tenant jobs (e.g. `system_batch` with `SET LOCAL` justifications) and alert on use of that role from request-serving services. While this is runtime, the assertion is that such usage is absent in request path metrics.
- **Negative test of blast radius**: Demonstrate that under the `BYPASSRLS` role, cross-tenant access is possible (as expected for ops), but under `NOBYPASSRLS` app role it is denied. This documents the boundary. ([rls-policy-tester](https://pypi.org/project/rls-policy-tester) includes service-role behavior checks to avoid vacuous denies.)

These are control assertions (catalog + config + code), not policy tests. As [PostgreSQL RLS docs](https://www.postgresql.org/docs/current/ddl-rowsecurity.html) make clear, the bypass is a role attribute, so only role governance prevents misuse.

### 7. Existing open-source examples

Several open-source projects provide reusable patterns and harnesses:
- [PostgreSQL source tests (rowsecurity & isolation)](https://github.com/postgres/postgres/tree/master/src/test) (accessed 2026-10-12, confidence: High, tier: Primary): canonical examples of policy coverage and concurrent isolation specs ([`rowsecurity.sql`](https://github.com/postgres/postgres/blob/master/src/test/regress/sql/rowsecurity.sql), [`isolation/specs/eval-plan-qual.spec`](https://github.com/postgres/postgres/blob/master/src/test/isolation/specs/eval-plan-qual.spec)).
- [rlsgrid](https://github.com/matte97p/rlsgrid) (accessed 2026-10-12, confidence: Medium, tier: Established): schema-driven matrix generator, fuzzer, and pgTAP emission for Postgres/Supabase. Explicitly surfaces “conditional” policies and generates cross-tenant probes.
- [rlsautotest](https://github.com/unitautogen/rlsautotest) (accessed 2026-10-12, confidence: Medium, tier: Established): auto-generates pgTAP test suite and seed data from catalog; produces a matrix view and audit of policies.
- [rls-policy-tester (PyPI)](https://pypi.org/project/rls-policy-tester) (accessed 2026-10-12, confidence: Medium, tier: Established): asserts negative cases including WITH CHECK, cross-tenant denies, and includes control suites that must fail if broken. Tests run in transactions and roll back.
- [gastonlopezl/supabase-rls-multi-tenant](https://github.com/gastonlopezl/supabase-rls-multi-tenant) (accessed 2026-10-12, confidence: Low, tier: Established): example with four-operation isolation tests and explicit WITH CHECK assertions.
- [neondatabase/website (guides/test-rls-on-neon-branches)](https://github.com/neondatabase/website/blob/main/content/guides/test-rls-on-neon-branches.md) (accessed 2026-10-12, confidence: Medium, tier: Established): documents production-shaped branch testing with restricted role separation.
- [Rochthii/postgres-rls-benchmark-harness](https://github.com/Rochthii/postgres-rls-benchmark-harness) (accessed 2026-10-12, confidence: Medium, tier: Established): useful for performance regression checks alongside correctness (latency under RLS).

**Gaps admitted:** Few public repos demonstrate the exact NOBYPASSRLS/BYPASSRLS split with code-level connection guards and catalog-based schema-drift gates in a single Go test harness. Most examples target Supabase/JWT contexts. Adapting these patterns to transaction-local `SET LOCAL` with pooled connections (and avoiding GUC leaks across pooled connections) requires custom harness code. This is a known integration detail (connection pooling with session variables) and should be explicitly tested via the “no leak” assertion across transactions on the same pooled connection ([Flask-RLS Testing Guide](https://flask-rls.com/docs/guides/testing) calls this out).

### Synthesis for Asmita (Go + pooled Postgres)

This suggests implementing: (a) catalog-driven matrix generation (tables × ops × principals), (b) raw SQL tests through pgx with `SET LOCAL tenant_id` under `NOBYPASSRLS` app role, (c) explicit error assertions for writes and zero-row assertions for reads, (d) transaction rollback per test, (e) CI catalog gate for RLS state and policy coverage, and (f) role/config assertions that the request path never uses `BYPASSRLS`. All of this aligns with the two-tenant isolation requirement and should be runnable via `make test-integration` as specified in the project workflow.
