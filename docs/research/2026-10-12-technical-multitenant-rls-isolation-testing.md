# Multi-tenant Postgres RLS isolation testing — research report

- **Date:** 2026-10-12
- **Type:** technical
- **Task:** M1.6 (isolation matrix tests incl. RLS-bypass attempts), issue #75
- **Scope:** how to certify two-tenant isolation for the Asmita pooled directory
  (`tenant_id`+`region` on every row, `FORCE ROW LEVEL SECURITY`, `tenant_app`
  NOBYPASSRLS request role + `system_batch` BYPASSRLS job role, transaction-local
  `SET LOCAL app.tenant_id`), exhaustively and reproducibly in CI.
- **Assumptions:** type=technical; target = current Asmita schema (migrations 000001–000006);
  horizon = PostgreSQL 16/18; goals = (1) enumerate RLS bypass/leak vectors a
  `tenant_app` role could exploit, (2) derive a maintainable test-matrix method,
  (3) map to recognized standards, (4) pin Go/pgx pooling footguns.
- **Methodology:** four parallel research axes, each with citations and tier tags:
  [RLS bypass vectors](2026-10-12-technical-multitenant-rls-isolation-testing/rls-bypass-vectors.md) ·
  [test-matrix methodology](2026-10-12-technical-multitenant-rls-isolation-testing/test-matrix-methodology.md) ·
  [Go/pgx pooling](2026-10-12-technical-multitenant-rls-isolation-testing/go-pgx-pooling.md) ·
  [standards & peers](2026-10-12-technical-multitenant-rls-isolation-testing/standards-and-peers.md).
  The FK vector (#1) was **independently reproduced on the project's live PG 16.15** container.

## Key Findings

**1. PostgreSQL referential-integrity checks deliberately bypass RLS — and Asmita's schema is exposed.**
The PostgreSQL documentation states plainly that *"Referential integrity checks, such as
unique or primary key constraints and foreign key references, always bypass row security
to ensure that data integrity is maintained. Care must be taken when developing schemas and
row level policies to avoid 'covert channel' leaks of information through such referential
integrity checks"* ([PostgreSQL 18 §5.9](https://www.postgresql.org/docs/current/ddl-rowsecurity.html),
accessed 2026-10-12, confidence: High, tier: Primary; corroborated by
[Tom Lane, pgsql-hackers 2013](https://www.postgresql.org/message-id/32424.1383055314%40sss.pgh.pa.us)
and the [PostgreSQL wiki](https://wiki.postgresql.org/wiki/Row-security)). This is not a bug —
it is intentional — so it can never be "fixed" from the application. The axis report
**reproduced** a cross-tenant `INSERT` succeeding under `FORCE RLS` with a `NOBYPASSRLS`
role: a tenant-A child row was created referencing a tenant-B parent that tenant A cannot
`SELECT`. Asmita carries exactly this shape:
`directory.memberships.user_id/group_id`, `directory.credentials.user_id`,
`directory.identifiers.user_id`, and `directory.schema_config.active_version_id` are all
plain single-column FKs into RLS-protected parent tables
(`modules/directory/migrations/000002_directory_data_model.up.sql:42-43`,
`000004_credentials.up.sql:27,44`, `000003_attribute_schema.up.sql:31`). The prior design
rationale that `UNIQUE (tenant_id, id)` was "redundant — predicate + RLS already scope it"
(`000002_directory_data_model.up.sql:51-54`) does not account for the RI bypass. This is a
genuine gap M1.6 must test and either fix (composite tenant-inclusive FKs) or explicitly
accept.

**2. The strongest available database-level fix is composite, tenant-inclusive FKs.**
Because RI checks cannot be made RLS-aware, the recommended control is schema-level: add
`UNIQUE (tenant_id, id)` on each parent and make each FK composite —
`(tenant_id, user_id) REFERENCES directory.users (tenant_id, id)` — so an RI check can only
match a parent in the *same* tenant. The alternative is to avoid cross-table FKs on RLS
tables entirely (synthetic keys), as the Postgres wiki recommends
([wiki](https://wiki.postgresql.org/wiki/Row-security), Primary). Composite FKs are the
strongest available fix that keeps referential integrity; they conflict with decision D2 in
design 009, which dropped `UNIQUE (tenant_id, id)` as redundant — that decision needs
revisiting (§8 of the design).

**3. Isolation must be tested as *negative space*: three distinct assertions per (table, op, principal).**
The matrix is `{principal} × {operation} × {table}` (methodology report §1). Critically,
the failure modes differ and must each be asserted: cross-tenant **reads** must return
**0 rows with no error** (`USING` filter), cross-tenant **writes** must **raise a policy
violation** (`WITH CHECK`), and an **unscoped** principal (no `app.tenant_id`) must be
**deny-closed** (0 rows). Asserting only row counts on reads is the common pitfall that
misses write leaks ([Flask-RLS testing guide](https://flask-rls.com/docs/guides/testing),
[Supabase testing](https://supabase.com/docs/guides/database/testing), Medium/Established).

**4. Coverage must be generated from the catalog, not hand-written, or it rots.**
Because new tables are added every milestone, the matrix should be *discovered* from
`pg_class`/`pg_policy`/`pg_attribute`: enumerate every ordinary table that has a `tenant_id`
column and assert it has RLS enabled, `relforcerowsecurity = true`, and ≥1 policy with a
tenant predicate — failing CI otherwise ([`pg_class`](https://www.postgresql.org/docs/current/catalog-pg-class.html),
[`pg_policy`](https://www.postgresql.org/docs/current/catalog-pg-policy.html), Primary). This
is the "introspect → plan → generate → assert" pattern (methodology report §5), and it is
the only way an isolation suite stays honest past M1.

**5. The pooled-connection footgun is real and NOT mitigated by pgxpool in the pinned version; it deserves an explicit regression test.**
`SET` (session) on a pooled connection leaks tenant context to the next borrower; `SET LOCAL`
(via `set_config(..., true)`) is transaction-scoped and safe
([PostgreSQL SET](https://www.postgresql.org/docs/current/sql-set.html),
[pgx docs](https://pkg.go.dev/github.com/jackc/pgx/v5#Tx),
[Crunchy Data](https://www.crunchydata.com/blog/using-postgres-row-level-security-in-go)).
> **Erratum (2026-10-12, critic F12):** an earlier draft claimed "pgxpool resets session state on
> release (`DISCARD ALL`), so the leak should not manifest." This is **wrong for the pinned
> `jackc/pgx v5.9.2`** (`modules/directory/go.mod:6`). That version does **not** run a per-release
> reset: `pgxpool.Config.AfterRelease` is nil by default, no `DISCARD ALL` is issued on release,
> and only `Pool.Reset()` closes connections. The session-level leak therefore *does* manifest on
> a recycled connection. The real guarantee is the `libs/tenancy` transaction-local
> `set_config(..., true)` at tx start, not pool hygiene. The test must assert the leak (to prove
> the footgun) and assert that a fresh `tenancy.Begin` overrides the stale value via `SET LOCAL`.

The schedule-5 test that *proves* the invariant (pre-set session-level `SET app.tenant_id` on a
conn, return it to the pool, borrow it for another tenant **without** a fresh `SET LOCAL`, observe
the stale value, then re-run under `tenancy.Begin` and assert the value is overridden and the read
denies) is exactly the "misused pooler" proof M1.1 claims. The RLS policies already read the GUC
with `missing_ok` and are deny-closed when absent (`000001`…`000006`), which is correct.

## Strategic Recommendations

1. **M1.6 should test the FK bypass as a first-class case and force an explicit decision.**
   Encode a test that attempts a cross-tenant `INSERT` into `memberships` (and
   `credentials`/`identifiers`) referencing a foreign parent. If it succeeds (it will today),
   the design must either (a) add a hardening migration `000007` with composite tenant-
   inclusive FKs + `UNIQUE (tenant_id, id)`, or (b) record an explicit accepted-risk entry
   (uuidv7 is non-sequential; the write direction creates a mixed-tenant row but does not let
   A *read* B's data — the residual leak is an existence oracle). Recommended: **(a)**, as a
   bounded addition to M1.6, because the platform is pre-M2 and the schema is still cheap to
   change. Evidence: axis report §1; docs quote above.

2. **Build the matrix catalog-driven with an explicit expected-coverage list.**
   A test (or the M1.6 harness) queries the catalog for every `tenant_id` table and asserts
   RLS-forced + policy present; a second table enumerates the (table × op) cases actually
   exercised and fails if a newly-added table is uncovered. Evidence: methodology §5.

3. **Assert deny semantics precisely per operation.** Reads → 0 rows; writes → error;
   unscoped → 0 rows; `system_batch` → cross-tenant visible (documenting the boundary).
   Evidence: methodology §2/§6, standards §1.

4. **Certify to a named checklist, not to a vibe.** Map the matrix to ASVS 5.0 multi-tenant
   requirement V8.4.1, OWASP Top 10:2025 A01 (deny-by-default), and NIST SP 800-53 AC-3/
   AC-3(13); record the mapping in the design so the evidence is audit-ready. Evidence:
   standards §1/§2.

5. **Keep `system_batch` blast radius under a code/config assertion**, not only a runtime
   test: assert `tenant_app.rolbypassrls = false`, `system_batch.rolbypassrls = true`,
   neither is superuser, and that the request path never wires the `system_batch` pool.
   Evidence: methodology §6.

## Risks and Uncertainties

- **FK bypass is confirmed High confidence** (primary docs + core-dev statement + local
  reproduction). No uncertainty about the mechanism; the only open question is Asmita's
  policy response (fix vs accept).
- **Cascade trigger exfiltration** (Craig Ringer) is Medium confidence and was *not*
  reproduced on PG 16; the design should avoid cascading FKs between RLS tables as
  defense-in-depth rather than rely on it being exploitable today.
- **No published, runnable "tenant isolation test plan"** from a standards body was found
  (standards §6) — the matrix structure is synthesized from the framework requirements plus
  the peer/tooling landscape, not quoted from a single authority.
- **Peer implementations don't use RLS the same way**: Keycloak isolates by realm/schema,
  ZITADEL by eventstore/instance, Auth0 by private cloud — so there is no drop-in test
  suite to borrow; Asmita's approach is closer to AWS's pooled-RLS guidance (standards §3/§4).
- **Schema-drift guard** is only as good as the heuristic "has a `tenant_id` column"; tables
  that are tenant-scoped without that column (or the namespace root `directory.tenants`)
  must be listed explicitly.

## Next Steps

- Feed this report into the M1.6 design doc (`docs/designs/M1-identity-directory/014-*.md`):
  the FK finding becomes a decision (composite FK migration vs accepted risk); the matrix and
  catalog guard become the test plan.
- If the composite-FK option is chosen, it is a small schema change (migration `000007`) that
  must be added to the design's file list and re-verified with `make check` +
  `make test-integration`.
- Decisions this research enables: (a) fix-or-accept the FK vector; (b) catalog-driven vs
  hand-written matrix; (c) whether M1.6 also asserts the compliance mapping.
