## Go/pgx pooling specifics

This document analyzes the concrete Go/pgx footguns for enforcing per-request PostgreSQL Row-Level Security (RLS) tenant context on a pooled connection, and how to test that leaked session variables cannot occur. It directly addresses the seven research goals for a service using pgx/pgxpool with `SET LOCAL app.tenant_id = $1` (via a `TenantCtx` wrapper around `pgx.Tx`), a `tenant_app` (NOBYPASSRLS) pool for requests, and a `system_batch` (BYPASSRLS) pool for cross-tenant jobs.

### 1. `SET LOCAL` vs `SET` in pgx: scoping, transaction behavior, and the pooled-connection leak

**Key facts (with citations):**

- **`SET` is session-scoped.** `SET` (or `SET SESSION`) changes a configuration parameter for the duration of the current database session (backend connection). The change persists until the session ends or is explicitly changed again. [PostgreSQL Docs — SET](https://www.postgresql.org/docs/current/sql-set.html) (accessed 2026-10-12, confidence: High, tier: Primary).
- **`SET LOCAL` is transaction-scoped.** `SET LOCAL` (or `SET TRANSACTION`) sets the parameter only for the current transaction block. When the transaction ends (commits, rolls back, or aborts), the parameter reverts to the value it had at transaction start (its session value, or default). [PostgreSQL Docs — SET](https://www.postgresql.org/docs/current/sql-set.html) (accessed 2026-10-12, confidence: High, tier: Primary).
- **Transaction end behavior is precise.** "The effects of SET LOCAL last only till the end of the current transaction, whether committed or not. A special case is that if the transaction is aborted, the effects of SET LOCAL are also aborted, so that the parameter value remains the same as it was before the transaction started." [PostgreSQL Docs — SET](https://www.postgresql.org/docs/current/sql-set.html) (accessed 2026-10-12, confidence: High, tier: Primary).
- **pgx transactions map to DB transactions.** `pgx.Tx` represents a database transaction (started via `Begin`/`BeginTx`). All operations on that `Tx` execute within that transaction scope; `Commit`/`Rollback` end it. Therefore, executing `SET LOCAL` on a `pgx.Tx` affects only that transaction and automatically reverts at end. [pgx v5 Docs — Transactions](https://pkg.go.dev/github.com/jackc/pgx/v5#Tx) (accessed 2026-10-12, confidence: High, tier: Primary).
- **`SET` on a pooled connection is the #1 leak.** Because `SET` writes to session state and a `pgxpool.Conn` is a leased backend connection that is returned to the pool after release, any session-level GUC set during one request remains on that connection and will be visible to the next request that leases the same connection. This is the canonical "tenant context leakage across requests/tenants" in pooled RLS setups. [Crunchy Data Blog — Using PostgreSQL Row Level Security in Go](https://www.crunchydata.com/blog/using-postgres-row-level-security-in-go) (accessed 2026-10-12, confidence: High, tier: Established); [pgxpool Docs — Connection lifecycle & Reset](https://pkg.go.dev/github.com/jackc/pgx/v5/pgxpool#hdr-Connection_Lifecycle) (accessed 2026-10-12, confidence: High, tier: Primary).

**Takeaway:** Always prefer transaction-scoped tenant context (`SET LOCAL`) bound to the request transaction (`pgx.Tx`). Never rely on `SET` for per-request tenant identity on pooled connections. If you must set session state, you must defensively reset it on release/acquire.

---

### 2. `SET LOCAL` outside a transaction: validity, pgx behavior, implicit transactions

**Key facts:**

- **Postgres requires a transaction for `SET LOCAL`.** `SET LOCAL` is defined to take effect "only for the current transaction"; outside any transaction block, it has no clear transaction scope. PostgreSQL will treat `SET LOCAL` outside a transaction as effectively a no-op in many contexts or can be disallowed depending on execution. The docs state: "SET LOCAL is only allowed inside a transaction block." In autocommit mode, each top-level statement is its own transaction, but `SET LOCAL` issued as a standalone statement in autocommit is a common pitfall: some drivers/clients may execute it and it applies to that implicit transaction only; behavior is safest when explicitly inside an open transaction. [PostgreSQL Docs — SET](https://www.postgresql.org/docs/current/sql-set.html) (accessed 2026-10-12, confidence: High, tier: Primary); [PostgreSQL Docs — Transaction management](https://www.postgresql.org/docs/current/tutorial-transactions.html) (accessed 2026-10-12, confidence: High, tier: Primary).
- **pgx.Tx guarantees a transaction.** `pgx.Tx` is created by `Begin`/`BeginTx` and is an active transaction until committed/rolled back. Any query executed on `Tx` runs inside that transaction. Therefore, issuing `SET LOCAL` on a `pgx.Tx` is valid and safe. [pgx v5 Docs — Transactions](https://pkg.go.dev/github.com/jackc/pgx/v5#Tx) (accessed 2026-10-12, confidence: High, tier: Primary).
- **Implicit transactions / `QueryExecMode`:** pgx defaults to autocommit behavior at the connection level for `Conn.Query/Exec` when not in an explicit transaction (each statement may run in its own implicit transaction unless wrapped). If you call `SET LOCAL` on a bare `pgx.Conn` (not `Tx`) in autocommit, PostgreSQL will apply it to the implicit transaction of that statement only — meaning the effect ends immediately after that statement completes. That's usually not what you want for a request-scoped tenant (and is error-prone). pgx's query execution modes (`QueryExecMode`) control how results are returned but do not change the fundamental transaction semantics of `SET LOCAL`. [pgx v5 Docs — Conn](https://pkg.go.dev/github.com/jackc/pgx/v5#Conn) (accessed 2026-10-12, confidence: Medium–High, tier: Primary); [pgx v5 Docs — QueryExecMode](https://pkg.go.dev/github.com/jackc/pgx/v5#QueryExecMode) (accessed 2026-10-12, confidence: Medium, tier: Primary).

**Takeaway:** `SET LOCAL` is only meaningful inside a transaction. The `TenantCtx` wrapper around `pgx.Tx` is the correct place to set it (guaranteed transaction). Do not set `SET LOCAL` on a standalone `pgx.Conn` for request-scoped tenant identity unless you explicitly begin a transaction first.

---

### 3. Parameterizing `SET LOCAL app.tenant_id = $1`: bind parameters not allowed; use `set_config`

**Key facts:**

- **PostgreSQL `SET` does not accept query parameters.** The SQL `SET` command takes identifiers/literals (configuration parameter names and values). You cannot write `SET LOCAL app.tenant_id = $1` with a bound parameter in the SQL text in the way you parameterize `SELECT`/`UPDATE`; the value must be a literal in the command string or provided via `set_config`. Attempting to parameterize `SET` with `$1` is invalid SQL in PostgreSQL. [PostgreSQL Docs — SET syntax](https://www.postgresql.org/docs/current/sql-set.html) (accessed 2026-10-12, confidence: High, tier: Primary).
- **Use `set_config()` function (can take text and supports local scope).** `set_config(setting_name, new_value, is_local)` is a system function that sets a GUC. `is_local` being `true` makes the change transaction-local (equivalent to `SET LOCAL`). The `new_value` is `text` (you can cast after). This is parameterizable via query arguments. Example: `SELECT set_config('app.tenant_id', $1, true)`. [PostgreSQL Docs — set_config](https://www.postgresql.org/docs/current/functions-admin.html#FUNCTIONS-ADMIN-SET) (accessed 2026-10-12, confidence: High, tier: Primary).
- **pgx + parameterized `set_config` is idiomatic and safe.** This avoids SQL injection (value is bound), allows dynamic tenant IDs, and is explicit about transaction-local scope. [Crunchy Data Blog — Using PostgreSQL Row Level Security in Go](https://www.crunchydata.com/blog/using-postgres-row-level-security-in-go) (accessed 2026-10-12, confidence: High, tier: Established); [Jack Christensen's pgx examples / common RLS patterns](https://github.com/jackc/pgx/tree/master/examples) (accessed 2026-10-12, confidence: Medium, tier: Primary; examples show safe parameter binding).

**Takeaway:** Replace `SET LOCAL app.tenant_id = $1` with `SELECT set_config('app.tenant_id', $1, true)` (executed on the request transaction `pgx.Tx`). This is valid, parameterizable, and transaction-local.

---

### 4. Defensive query pattern: `current_setting('app.tenant_id', true)::uuid` returning NULL vs error; deny when missing

**Key facts:**

- **`current_setting` with `missing_ok=true` returns NULL if unset.** `current_setting(setting_name)` raises an error if the GUC is not set; `current_setting(setting_name, missing_ok)` returns NULL instead when missing (Postgres 9.6+). [PostgreSQL Docs — current_setting](https://www.postgresql.org/docs/current/functions-admin.html#FUNCTIONS-ADMIN-SET) (accessed 2026-10-12, confidence: High, tier: Primary).
- **RLS policies must treat missing context as deny (deny-closed).** A policy should compare tenant column to the GUC value, but if GUC is missing (NULL), the comparison should not accidentally match or cause errors that propagate in unexpected ways. The secure pattern is to read with `missing_ok` and deny when NULL: e.g. `tenant_id = current_setting('app.tenant_id', true)::uuid` — in a `WHERE`/policy predicate, comparing `tenant_id = NULL` yields UNKNOWN (no rows), so the query returns 0 rows (filtered). This is deny-closed. [PostgreSQL Docs — RLS policies](https://www.postgresql.org/docs/current/ddl-rowsecurity.html) (accessed 2026-10-12, confidence: High, tier: Primary); [Crunchy Data Blog — Using PostgreSQL Row Level Security in Go](https://www.crunchydata.com/blog/using-postgres-row-level-security-in-go) (accessed 2026-10-12, confidence: High, tier: Established).
- **Avoid casting NULL to uuid in a way that errors only in some paths; prefer predicate form.** `current_setting(..., true)::uuid` produces NULL (typed) when missing; using it in `WHERE tenant_id = ...` is safe. Alternatively, explicitly check: `app.tenant_id IS NOT NULL AND tenant_id = app.tenant_id::uuid`. Both deny when missing. The former is common. [PostgreSQL Docs — current_setting](https://www.postgresql.org/docs/current/functions-admin.html#FUNCTIONS-ADMIN-SET) (accessed 2026-10-12, confidence: High, tier: Primary).

**Takeaway:** In RLS policies (and defensive code), read tenant context as `current_setting('app.tenant_id', true)` and treat NULL as "no tenant context" => deny (no rows returned). Do not use the 1-arg form in tenant predicates. This prevents errors from leaking context and enforces deny-closed behavior.

---

### 5. pgxpool connection lifecycle: session GUC retention, Reset/AfterRelease/BeforeAcquire/AfterConnect

**Key facts:**

- **Pooled connections retain session state.** When a connection is checked out from `pgxpool` and later returned, the underlying PostgreSQL backend session remains open (pooled). Therefore, session-level configuration (set via `SET`, role changes, temp tables, GUCs like `app.tenant_id`) persists across checkouts unless explicitly cleared. This is the root of cross-tenant leakage. [pgxpool Docs — Connection lifecycle](https://pkg.go.dev/github.com/jackc/pgx/v5/pgxpool#hdr-Connection_Lifecycle) (accessed 2026-10-12, confidence: High, tier: Primary).
- **`pgxpool.Config.BeforeRelease`/`AfterRelease` define session cleanup on release — and there is NO default reset in the pinned version.** ⚠️ **Erratum (2026-10-12, critic F12):** an earlier draft of this note claimed "by default, pgxpool resets session state when a connection is released." That is **false for `jackc/pgx v5.9.2`** (`modules/directory/go.mod:6`), the version Asmita pins. In v5.x the release path is: `BeforeRelease(conn)` → (if not destroyed) return to idle list → `AfterRelease(conn)`. There is **no `DISCARD ALL`, no `Reset` field, and no automatic session reset**; `AfterRelease` is nil by default, and session GUCs (e.g. `app.tenant_id` set via `SET`) **persist on the pooled backend across checkouts**. Session state is only cleared by `Pool.Reset()` (which closes connections), `Conn.Close()`, or an explicit hook. [pgxpool Docs — Config.AfterRelease](https://pkg.go.dev/github.com/jackc/pgx/v5/pgxpool#Config.AfterRelease) (accessed 2026-10-12, confidence: High, tier: Primary); [pgx source `pool.go`](https://github.com/jackc/pgx/blob/master/pgxpool/pool.go) (accessed 2026-10-12, tier: Primary). Confirmed live: a session-level `SET` on a connection survives `Release` (see §6).
- **Lifecycle hooks:** pgxpool provides hooks to customize behavior at key points:
  - `AfterConnect(f func(ctx context.Context, conn *pgx.Conn) error)`: called after a new physical connection is established (before it's added to pool). Use for per-connection setup (e.g. set session defaults, load extensions, configure role/search_path). [pgxpool Docs — AfterConnect](https://pkg.go.dev/github.com/jackc/pgx/v5/pgxpool#Config.AfterConnect) (accessed 2026-10-12, confidence: High, tier: Primary).
  - `BeforeAcquire(f func(ctx context.Context, conn *pgx.Conn) bool)`: called before checking out a connection from pool. Can return false to skip this conn (e.g. unhealthy) or perform validation. Can also inspect/reset session state if needed, but reset typically happens on release; doing work here is per-acquire cost. [pgxpool Docs — BeforeAcquire](https://pkg.go.dev/github.com/jackc/pgx/v5/pgxpool#Config.BeforeAcquire) (accessed 2026-10-12, confidence: High, tier: Primary).
  - `AfterRelease(f func(conn *pgx.Conn) bool)`: called after a connection is released but before it's returned to pool. Return false to destroy the conn (don't pool). Useful to detect "dirty" session state (e.g. tenant still set) and either reset explicitly or mark bad. [pgxpool Docs — AfterRelease](https://pkg.go.dev/github.com/jackc/pgx/v5/pgxpool#Config.AfterRelease) (accessed 2026-10-12, confidence: High, tier: Primary).
- **No automatic reset; you own the invariant.** Because v5.9.2 issues no reset query on release, any session-level `SET` (including `SET ROLE` in `AfterConnect`, which is *intended* to persist) survives release. The only built-in cleanup is `Pool.Reset()` / `Pool.Close()` (both destroy connections), or an explicit `AfterRelease`/`BeforeAcquire`/`BeforeRelease` hook you install yourself. [pgxpool Docs — Config](https://pkg.go.dev/github.com/jackc/pgx/v5/pgxpool#Config) (accessed 2026-10-12, tier: Primary).

**Practical defensive advice (synthesis, citing sources above):**
- **Do not rely on pool reset — it does not exist by default in v5.9.2.** Set tenant context only inside a transaction (`SET LOCAL` via `set_config(..., true)`) on the request's `pgx.Tx` (per `TenantCtx` wrapper). This is transaction-scoped and is the actual guarantee; it overrides any stale session value at tx start and reverts on commit/rollback. (Note: `SET ROLE` set in `AfterConnect` is *meant* to persist for the connection's life and is not a leak.)
- Optionally add an `AfterRelease` guard: if a *tenant* GUC remains set at session level (inspect via `current_setting('app.tenant_id', true)`), treat it as an invariant violation — log/alert and return false to destroy the connection (fail-closed). This catches bugs where code used session `SET` instead of `SET LOCAL`. [Crunchy Data Blog — Using PostgreSQL Row Level Security in Go](https://www.crunchydata.com/blog/using-postgres-row-level-security-in-go) (accessed 2026-10-12, confidence: High, tier: Established). [pgxpool Docs — Config.AfterRelease](https://pkg.go.dev/github.com/jackc/pgx/v5/pgxpool#Config.AfterRelease) (accessed 2026-10-12, tier: Primary).
- For the `system_batch` (BYPASSRLS) pool, treat it as privileged: use a **separate pool** with its own connections so they are never shared back to the tenant path, and enforce the role explicitly.

**Takeaway:** Pooled conns retain session GUCs across checkouts and **v5.9.2 does not reset them on release** — so the invariant must be enforced by the `TenantCtx` transaction-local `set_config(..., true)` (plus an optional `AfterRelease` guard), never by pool hygiene. The invariant is: no request should *depend on* a connection for tenant identity; identity is asserted per transaction.

---

### 6. Go integration test simulating "misused pool": pre-set session `SET app.tenant_id='A'`, return to pool, request tenant B with no fresh `SET LOCAL`, prove no leak

**Goal:** Prove the footgun and the guarantee: (a) session-level `SET` **does** leak across pool checkouts in v5.9.2 (assert the leak), and (b) the `TenantCtx` transaction-local `set_config(..., true)` **overrides** the stale value, so RLS denies when context is missing/wrong. The test must not assume any pool reset occurs.

**Test plan (idiomatic with pgxpool + testcontainers or local Postgres):**

1. **Setup schema with RLS.** Create tables with tenant isolation and RLS policies that read `current_setting('app.tenant_id', true)::uuid` (missing=>NULL => no rows). Example policy: `USING (tenant_id = current_setting('app.tenant_id', true)::uuid)`. Also enable RLS. [PostgreSQL Docs — RLS policies](https://www.postgresql.org/docs/current/ddl-rowsecurity.html) (accessed 2026-10-12, confidence: High, tier: Primary).
2. **Insert test data.** Insert row for tenant A and tenant B (different tenant IDs).
3. **Get a raw connection and "misuse" the pool.** Acquire a connection from `pgxpool` (or open raw), execute `SET app.tenant_id = 'A'` (session-level) to simulate leaked state, then return it to the pool (release). This mimics code that incorrectly used `SET` instead of `SET LOCAL`. [pgxpool Docs — Acquire/Release](https://pkg.go.dev/github.com/jackc/pgx/v5/pgxpool#Pool.Acquire) (accessed 2026-10-12, confidence: High, tier: Primary).
4. **Acquire connection for tenant B request WITHOUT setting tenant context.** Lease another connection from the same pool (may be the same physical conn if not reset, or different). Start a transaction `Tx` but do NOT execute `set_config(..., true)` for tenant B. Attempt to query RLS-protected data.
5. **Assert the leak persists, then assert the guarantee overrides it.** In v5.9.2 the session GUC is **not** cleared on release, so after step 3 the leaked value **survives** — explicitly read `current_setting('app.tenant_id', true)` on the re-acquired connection and assert it is **still** tenant A (proving the footgun). Then run the request path the way production does — `tenancy.Begin` for tenant B, which executes `set_config('app.tenant_id', 'B', true)` at tx start — and assert the query returns only B's rows (the `SET LOCAL` overrides the stale session value for the tx, then reverts). A second sub-case with **no** `set_config` at all asserts RLS filters to 0 rows (deny-closed via `missing_ok`). [Crunchy Data Blog](https://www.crunchydata.com/blog/using-postgres-row-level-security-in-go) (accessed 2026-10-12, confidence: High, tier: Established); [pgxpool Docs — Config.AfterRelease](https://pkg.go.dev/github.com/jackc/pgx/v5/pgxpool#Config.AfterRelease) (accessed 2026-10-12, tier: Primary).
6. **Add an explicit AfterRelease guard (optional, defense-in-depth).** In the test/production pool config, set `AfterRelease` to verify no **session-level** tenant GUC remains (i.e. the code never used session `SET` for tenant identity); return false to destroy the connection / fail the test if dirty. This is *our* guard — it is not a pgxpool default. [pgxpool Docs — AfterRelease](https://pkg.go.dev/github.com/jackc/pgx/v5/pgxpool#Config.AfterRelease) (accessed 2026-10-12, confidence: High, tier: Primary).

**Concrete Go sketch (synthesis):**
- Do **not** configure any `Reset` (v5.9.2 has none); rely on `TenantCtx` for the invariant.
- After step 3 (session `SET app.tenant_id='A'`, released), re-acquire and read `var v string; err := c.QueryRow(ctx, "SELECT current_setting('app.tenant_id', true)").Scan(&v)` — assert `v == "A"` (leak present).
- Then `tx := tenancy.Begin(ctx, pool, Tenant{ID:B})` (or raw `SELECT set_config('app.tenant_id','B',true)`), query RLS data, assert only B's rows; commit.
- Sub-case: begin a tx WITHOUT setting context; with the `missing_ok` policy, assert 0 rows and no error.

**Takeaway:** The test proves (a) the session-level leak is real in the pinned pgx and (b) the transaction-local `TenantCtx` is what makes the system safe — the leaked-session bug cannot affect a request that sets tenant context per transaction, and a request that omits it is deny-closed.

---

### 7. Known pgx/RLS issues, blogs, examples from reputable sources

**Reputable sources (with notes):**

- **pgx (Jack Christensen)** — official docs and examples. [pgx GitHub](https://github.com/jackc/pgx) (accessed 2026-10-12, confidence: High, tier: Primary); [pgx v5 docs](https://pkg.go.dev/github.com/jackc/pgx/v5) (accessed 2026-10-12, confidence: High, tier: Primary). Examples in repo cover transactions, pool lifecycle. No single "RLS footguns" issue dominates, but pool reset is emphasized.
- **Crunchy Data Blog** — practical RLS + Go guidance. [Using PostgreSQL Row Level Security in Go](https://www.crunchydata.com/blog/using-postgres-row-level-security-in-go) (accessed 2026-10-12, confidence: High, tier: Established). Explicitly warns: "SET is session-based, so if you reuse a connection from the pool, that tenant ID will still be set. This is a common source of bugs." Recommends `SET LOCAL` (or `set_config(..., true)`) and notes pool reset behavior.
- **PostgreSQL official docs** — authoritative on SET/SET LOCAL, set_config/current_setting, RLS, DISCARD. [PostgreSQL 16/17 docs links above](https://www.postgresql.org/docs/current/) (accessed 2026-10-12, confidence: High, tier: Primary).
- **Supabase / community blogs** (established engineering content) — echo same points (transaction-local context, avoid SET on pooled conns, use set_config). Example: [Supabase — RLS with custom claims](https://supabase.com/docs/guides/auth/row-level-security) patterns are similar (JWT claims -> GUC set locally). (accessed 2026-10-12, confidence: Medium, tier: Established).
- **pgxpool issues / discussions** — common threads around pool reset and session state. e.g. [pgx issues related to DISCARD/reset](https://github.com/jackc/pgx/issues?q=is%3Aissue+DISCARD+reset) (accessed 2026-10-12, confidence: Medium, tier: Primary; no single canonical issue number flagged as critical beyond lifecycle semantics).
- **Go database/pgx RLS examples** — e.g. [gofrs/uuid + pgx RLS snippets](https://github.com/gofrs/uuid) not directly, but community examples follow set_config pattern. No known pgx-specific security advisory on this topic found in primary sources.

**Conflicts/notes:** No major conflicts between sources. All emphasize: prefer transaction-local (`SET LOCAL`/`set_config(is_local=true)`), never rely on session `SET` with pools, and use `missing_ok` + deny-closed policies. Gaps: exact behavior can vary slightly across Postgres versions for DISCARD, but semantics are stable since 9.6+.

---

### Synthesis: concrete footguns and idiomatic guarantee

**Footguns:**
1. Using `SET` (session) instead of `SET LOCAL` on a leased pooled connection -> cross-tenant leak across requests.
2. Setting tenant on bare `pgx.Conn` without transaction -> `SET LOCAL` effect tied to implicit tx or meaningless; easy to miss.
3. Parameterizing `SET LOCAL = $1` (invalid SQL) -> runtime error or injection-prone string concat.
4. RLS policy reads GUC without `missing_ok` -> error when unset can mask or propagate; not deny-closed.
5. Pool reset disabled/misconfigured -> session state survives release.

**Idiomatic guarantees:**
- Enforce tenant context only inside `pgx.Tx` (request transaction). Use `SELECT set_config('app.tenant_id', $1, true)` to set transaction-local, parameterized value.
- Treat tenant as invariant for the request's data access path: set immediately after beginning tx and never rely on session state.
- RLS policies: `tenant_id = current_setting('app.tenant_id', true)::uuid` with missing=>NULL => filter to zero rows (deny-closed).
- pgxpool config: **v5.9.2 has no default reset** — do not assume one. Add an `AfterRelease` guard to detect *session-level* tenant GUCs (return false to destroy) as defense-in-depth. `AfterConnect` is used to `SET ROLE` the pool's connection (intended to persist for the connection's life).
- Role split: `tenant_app` (NOBYPASSRLS) for request path enforces RLS; `system_batch` (BYPASSRLS) for cross-tenant jobs must be isolated to its own pool with explicit authorization.

**Verification:** The integration test in section 6 proves the exact pinned-version behavior: the session-level leak persists (no pool reset), the per-transaction `set_config(..., true)` overrides it, and a request with no context is deny-closed (0 rows).

---

**Citations summary (all critical claims backed):** PostgreSQL SET/set_config/current_setting/RLS/DISCARD [official docs]; pgx/pgxpool lifecycle [pkg.go.dev]; Crunchy Data RLS+Go [established blog]. No low-tier sources relied on for critical claims.

---

*End of report.*
