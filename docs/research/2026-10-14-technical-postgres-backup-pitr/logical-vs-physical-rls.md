# Backup & PITR — Logical vs Physical, and RLS/Role Interaction

**Research date:** 2026-10-14
**Domain:** Technical — PostgreSQL 16 backup/restore for a self-hosted, multi-tenant IAM platform
**Scope:** One axis of the larger study: how logical backup (`pg_dump`/`pg_restore`) and physical
backup/PITR differ, and how each interacts with Row-Level Security (RLS) and database roles.

**Assumed setup under study (from the platform's structure):** PostgreSQL 16, a single database
holding one schema per module, tables carrying `tenant_id`, RLS enabled with `FORCE ROW LEVEL
SECURITY` on tenant tables, an application role with `NOBYPASSRLS` that owns the tables, and a
separate `system_batch` role with `BYPASSRLS` for cross-tenant maintenance.

## Logical vs Physical Backup, and RLS/Role Interaction

PostgreSQL documents three fundamentally different backup approaches: SQL dump (logical), file
system level backup, and continuous archiving (physical, which enables point-in-time recovery).
The official chapter states plainly that "each has its own strengths and weaknesses" and that this
is a deliberate architectural choice rather than a single recommended one [PostgreSQL 16 —
Backup and Restore](https://www.postgresql.org/docs/16/backup.html) (accessed 2026-10-14,
confidence: High, tier: Primary). The most consequential difference for a multi-tenant IAM store is
that logical dumps are portable and selective but lossy relative to the live cluster, while physical
backups are complete and support PITR but are all-or-nothing: "this method can only support
restoration of an entire database cluster, not a subset" [PostgreSQL 16 — Continuous Archiving and
Point-in-Time Recovery](https://www.postgresql.org/docs/16/continuous-archiving.html) (accessed
2026-10-14, confidence: High, tier: Primary).

The logical/physical split is not merely a matter of file format. The documentation is explicit
that the two are not interchangeable for recovery tooling: "pg_dump and pg_dumpall do not produce
file-system-level backups and cannot be used as part of a continuous-archiving solution. Such dumps
are *logical* and do not contain enough information to be used by WAL replay" [Continuous Archiving
and PITR](https://www.postgresql.org/docs/16/continuous-archiving.html) (accessed 2026-10-14,
confidence: High, tier: Primary). Consequently a logical dump cannot be rolled forward with WAL;
only a physical base backup plus archived WAL gives point-in-time recovery. For high-reliability
workloads the docs call continuous archiving (physical + WAL) "the preferred backup technique in
many situations where high reliability is needed" [Continuous Archiving and
PITR](https://www.postgresql.org/docs/16/continuous-archiving.html) (accessed 2026-10-14,
confidence: High, tier: Primary). PITR works by restoring a base backup (produced with
`pg_basebackup` or the low-level API) and replaying archived WAL up to a chosen recovery target —
a date/time, a named restore point, or a transaction ID [Continuous Archiving and
PITR](https://www.postgresql.org/docs/16/continuous-archiving.html) (accessed 2026-10-14,
confidence: High, tier: Primary). A physical backup must, however, include all files under the
cluster data directory and any external tablespaces, and cannot recover to a point *inside* the base
backup itself [Continuous Archiving and PITR](https://www.postgresql.org/docs/16/continuous-archiving.html)
(accessed 2026-10-14, confidence: High, tier: Primary).

The interaction with RLS is where the logical path is most likely to surprise an operator. By
design, `pg_dump` disables row security for its session so that it can capture every row: "By
default, pg_dump will set row_security to off, to ensure that all data is dumped from the table. If
the user does not have sufficient privileges to bypass row security, then an error is thrown"
[PostgreSQL 16 — pg_dump](https://www.postgresql.org/docs/16/app-pgdump.html) (accessed 2026-10-14,
confidence: High, tier: Primary). The `CREATE ROLE` documentation restates the same rule and adds
the crucial escape hatch: "superusers and the owner of the table being dumped always bypass RLS"
[PostgreSQL 16 — CREATE ROLE](https://www.postgresql.org/docs/16/sql-createrole.html) (accessed
2026-10-14, confidence: High, tier: Primary). This is a genuine conflict in a `FORCE ROW LEVEL
SECURITY` setup: `FORCE` deliberately removes the owner's automatic bypass, so an owner role *with*
`NOBYPASSRLS` cannot dump its own table when `row_security=off` — the very configuration this
platform uses for its application role.

The precise failure is an `INSUFFICIENT_PRIVILEGE` error. The server-side check lives in
`src/backend/utils/misc/rls.c` (`check_enable_rls`): when RLS would apply and `row_security` is off,
the backend raises `ERRCODE_INSUFFICIENT_PRIVILEGE` with the message `query would be affected by
row-level security policy for table "%s"`, and — if the current user is the table owner — attaches
the hint `To disable the policy for the table's owner, use ALTER TABLE NO FORCE ROW LEVEL SECURITY.`
[PostgreSQL source — rls.c](https://doxygen.postgresql.org/rls_8c_source.html) (accessed 2026-10-14,
confidence: High, tier: Primary). `ERRCODE_INSUFFICIENT_PRIVILEGE` corresponds to SQLSTATE `42501`
[PostgreSQL — Error Codes appendix](https://www.postgresql.org/docs/8.4/errcodes-appendix.html)
(accessed 2026-10-14, confidence: High, tier: Primary). The behavior is corroborated in the wild by a
hosted-Postgres operator, which documents the identical message and states the cause directly: "A
role without the `bypassrls` attribute can't read every row, so the export fails" [Supabase —
pg_dump fails with 'query would be affected by row-level security policy'](https://supabase.com/docs/guides/troubleshooting/pg_dump-fails-with-query-would-be-affected-by-row-level-security-policy-1d5783)
(accessed 2026-10-14, confidence: Medium, tier: Established). The fix that both the docs and this
practitioner source converge on is to run the dump as a role that bypasses RLS — a superuser, or a
dedicated login role carrying `BYPASSRLS` — which maps cleanly onto the platform's existing
`system_batch` design; Supabase's recommended backup role is literally `create role ... bypassrls;`
plus a read-only grant [Supabase troubleshooting guide](https://supabase.com/docs/guides/troubleshooting/pg_dump-fails-with-query-would-be-affected-by-row-level-security-policy-1d5783)
(accessed 2026-10-14, confidence: Medium, tier: Established). The alternative the docs offer,
`--enable-row-security`, is almost never what you want for a backup: it "instructs pg_dump to set
row_security to on instead, allowing the user to dump the parts of the contents of the table that
they have access to" — i.e. a partial dump — and the docs warn that you "probably also want the dump
be in INSERT format, as the COPY FROM during restore does not support row security" [PostgreSQL 16 —
pg_dump](https://www.postgresql.org/docs/16/app-pgdump.html) (accessed 2026-10-14, confidence: High,
tier: Primary).

The `row_security` GUC underpins all of this and defines the "fail rather than silently truncate"
semantics: "When set to `off`, queries fail which would otherwise apply at least one policy. … This
variable has no effect on roles which bypass every row security policy, to wit, superusers and roles
with the `BYPASSRLS` attribute" [PostgreSQL 16 — Client Connection Defaults](https://www.postgresql.org/docs/16/runtime-config-client.html)
(accessed 2026-10-14, confidence: High, tier: Primary).

Restore behaviour mirrors dump behaviour, which matters if you restore as a non-bypassing role.
`pg_restore` also disables RLS by default: "By default, pg_restore will set row_security to off, to
ensure that all data is restored in[sic] to the table. If the user does not have sufficient
privileges to bypass row security, then an error is thrown." Its `--enable-row-security` flag has
the analogous warning that it "might still fail if the user does not have the right to insert the
rows from the dump into the table" [PostgreSQL 16 — pg_restore](https://www.postgresql.org/docs/16/app-pgrestore.html)
(accessed 2026-10-14, confidence: High, tier: Primary). In practice the restore must therefore also
run as a superuser or a `BYPASSRLS` role whenever `WITH CHECK` policies would otherwise reject rows.

On the question of whether policies themselves are preserved by a logical dump, the default answer
is yes. Policies are stored in the system catalog `pg_policy` and are only honoured when the
table's `relrowsecurity` flag is set [PostgreSQL — pg_policy catalog](https://www.postgresql.org/docs/current/catalog-pg-policy.html)
(accessed 2026-10-14, confidence: High, tier: Primary). `pg_dump` dumps policies by default — this is
proven by the inverse flag, which exists only from PostgreSQL 18 onward: `--no-policies Do not dump
row security policies.` [PostgreSQL — pg_dump (current/18)](https://www.postgresql.org/docs/current/app-pgdump.html)
(accessed 2026-10-14, confidence: High, tier: Primary). The PostgreSQL 16 `pg_dump` manual that this
platform targets contains no such flag, so on PG16 policies are unconditionally included in the dump
[PostgreSQL 16 — pg_dump](https://www.postgresql.org/docs/16/app-pgdump.html) (accessed 2026-10-14,
confidence: High, tier: Primary). Grants/ACLs are likewise dumped unless `--no-acl` (`-x`) is given,
and object ownership is emitted as `ALTER OWNER`/`SET SESSION AUTHORIZATION` by default unless the
`-O`/`--no-owner` option is used — meaning a full-fidelity dump/restore normally requires either
superuser capability or a role that owns everything [PostgreSQL 16 — pg_dump](https://www.postgresql.org/docs/16/app-pgdump.html)
(accessed 2026-10-14, confidence: High, tier: Primary).

For per-tenant or per-schema export (the GDPR/portability use case), the logical dump is the only
mechanism of the three that can be scoped below cluster level, but the docs are blunt about its
limits. Selecting schemas with `-n/--schema` "makes no attempt to dump any other database objects
that the selected schema(s) might depend upon. Therefore, there is no guarantee that the results of
a specific-schema dump can be successfully restored by themselves into a clean database", and
non-schema objects such as large objects are omitted unless `--large-objects` is added [PostgreSQL 16
— pg_dump](https://www.postgresql.org/docs/16/app-pgdump.html) (accessed 2026-10-14, confidence: High,
tier: Primary). Cluster-wide or shared objects — roles, tablespaces, per-database settings — live
outside any single database and are not captured by a single-database dump; that is precisely what
`pg_dumpall` exists for [PostgreSQL 16 — pg_dump](https://www.postgresql.org/docs/16/app-pgdump.html)
(accessed 2026-10-14, confidence: High, tier: Primary). A sub-schema-level export is therefore a
portability facility, not a complete, self-healing backup: it must be paired with the cluster-level
objects if it is ever to be restored in isolation.

Consistency of a logical dump under concurrent writes is a distinct axis from RLS. The docs open
with the guarantee that "pg_dump makes consistent backups even if the database is being used
concurrently" and that "pg_dump does not block other users accessing the database (readers or
writers)" [PostgreSQL 16 — pg_dump](https://www.postgresql.org/docs/16/app-pgdump.html) (accessed
2026-10-14, confidence: High, tier: Primary). For transactionally-consistent snapshots relative to a
serial order, `--serializable-deferrable` uses a serializable transaction at the cost of an
indeterminate startup delay; the docs explicitly say this "is not beneficial for a dump which is
intended only for disaster recovery" and is instead aimed at load-sharing/reporting copies
[PostgreSQL 16 — pg_dump](https://www.postgresql.org/docs/16/app-pgdump.html) (accessed 2026-10-14,
confidence: High, tier: Primary). `--snapshot` reuses a pre-exported synchronized snapshot, useful
for syncing a dump with a logical replication slot or another session [PostgreSQL 16 — pg_dump](https://www.postgresql.org/docs/16/app-pgdump.html)
(accessed 2026-10-14, confidence: High, tier: Primary). Parallel dumps (`-j`) rely on synchronized
snapshots (available on primaries since PG 9.2) so all worker connections see one data set, and they
require the directory format [PostgreSQL 16 — pg_dump](https://www.postgresql.org/docs/16/app-pgdump.html)
(accessed 2026-10-14, confidence: High, tier: Primary). All of these are snapshot-consistency tools
within the logical world; none of them give PITR, because a logical dump still cannot be replayed
from WAL [Continuous Archiving and PITR](https://www.postgresql.org/docs/16/continuous-archiving.html)
(accessed 2026-10-14, confidence: High, tier: Primary).

The two approaches also diverge on large-database handling, compression, and idempotency of
re-runs. For big databases the custom (`-Fc`) and directory (`-Fd`) formats are recommended because
they "allow for selection and reordering of all archived items, support parallel restoration, and
are compressed by default"; only the directory format supports parallel *dumps*, and it uses `gzip`
by default [PostgreSQL 16 — pg_dump](https://www.postgresql.org/docs/16/app-pgdump.html) (accessed
2026-10-14, confidence: High, tier: Primary). Compression can be selected with `--compress`
(`gzip`/`lz4`/`zstd`/`none`), and the tar format cannot be compressed at all [PostgreSQL 16 — pg_dump](https://www.postgresql.org/docs/16/app-pgdump.html)
(accessed 2026-10-14, confidence: High, tier: Primary). For repeatable, idempotent restores onto an
existing database, `--clean` emits `DROP` commands before recreating objects, and `--if-exists`
upgrades those to `DROP ... IF EXISTS` to suppress "does not exist" errors — but `--if-exists` is
only valid together with `--clean`, and for the archive formats the cleanup is chosen at restore
time via `pg_restore` [PostgreSQL 16 — pg_dump](https://www.postgresql.org/docs/16/app-pgdump.html)
(accessed 2026-10-14, confidence: High, tier: Primary). `pg_restore --single-transaction`
(`-1`) wraps the whole restore in `BEGIN`/`COMMIT` for all-or-nothing application [PostgreSQL 16 —
pg_restore](https://www.postgresql.org/docs/16/app-pgrestore.html) (accessed 2026-10-14, confidence:
High, tier: Primary). Physical backups have no equivalent "re-run idempotently" story: PITR is
restore-to-a-new-cluster-and-replay, and it always restores the entire cluster [Continuous
Archiving and PITR](https://www.postgresql.org/docs/16/continuous-archiving.html) (accessed
2026-10-14, confidence: High, tier: Primary).

Taken together for this platform, the evidence points to a two-tier strategy rather than a choice of
one. Physical base backups plus WAL archiving are the mechanism that satisfies a real disaster-
recovery RPO/RTO (only physical supports PITR, only physical is "the preferred backup technique
… where high reliability is needed"), and they are inherently role- and RLS-agnostic because WAL
replay operates below the SQL/RLS layer [Continuous Archiving and PITR](https://www.postgresql.org/docs/16/continuous-archiving.html)
(accessed 2026-10-14, confidence: High, tier: Primary). Logical dumps remain valuable for two
narrower jobs: cross-version/cross-platform portability ("Script files can be used to reconstruct
the database even on other machines and other architectures") and scoped per-tenant export for
data-subject/portability requests — but their per-schema form is explicitly not guaranteed to
restore standalone, and they require a `BYPASSRLS` (or superuser) execution role whenever `FORCE
ROW LEVEL SECURITY` is in play [PostgreSQL 16 — pg_dump](https://www.postgresql.org/docs/16/app-pgdump.html)
(accessed 2026-10-14, confidence: High, tier: Primary). The concrete implication for the existing
role design is that the `system_batch` `BYPASSRLS` role — not the `NOBYPASSRLS` application role —
is the correct principal for both logical dump and logical restore, and that any future move to
`--no-policies` (PG18+) or `--enable-row-security` would need data-completeness review because both
change what data ends up in the artifact.

> **Conflicts noted:** No conflicting claims were found across sources. The PostgreSQL 16 manuals,
> the server source (`rls.c`), and an independent practitioner guide (Supabase) agree on the
> `row_security=off` default, the `42501 INSUFFICIENT_PRIVILEGE` failure mode, and the
> superuser/`BYPASSRLS` remedy. One apparent inconsistency is version-scoped rather than factual:
> the `--no-policies` flag and the "logical dump is not the right choice for regular production
> backups" guidance appear only in the PostgreSQL 18 (current) `pg_dump` manual, not in the
> PostgreSQL 16 manual this platform targets; PG16 therefore always dumps RLS policies and its
> manual carries no such warning. The Dalibo training handout (Low, cited below) reports that the
> `pg_restore`-generated script contains `SET row_security = off;`, consistent with the PG16
> `pg_restore` manual and therefore treated as corroboration rather than a conflict.
>
> **Gaps:** (1) No primary source was found that enumerates the exact TOC section (`pre-data` vs
> `post-data`) in which `CREATE POLICY` / `ENABLE|FORCE ROW LEVEL SECURITY` statements are emitted —
> the docs only describe sections generically ("Pre-data items include all other data definition
> items"), so section placement is inferred, not stated (confidence: Low). (2) The `rls.c` source
> confirms the `ERRCODE_INSUFFICIENT_PRIVILEGE` *name* but does not print the numeric SQLSTATE 42501
> in the fetched excerpt; the mapping to 42501 rests on the error-codes appendix (a very old, PG 8.4
> page) plus secondary sources, so it is High by convention but not single-source-proven here.
> (3) No source was found that quantifies the RPO/RTO or consistency difference between
> `--serializable-deferrable` and default logical dumps for this workload — the manual makes a
> directional claim ("not beneficial for DR") without numbers. (4) Large-object handling under
> `-n/--schema` and its interaction with RLS was only partially covered (omission is documented; the
> RLS implication is not).

## Sources

- [PostgreSQL 16 — Backup and Restore (Ch. 26)](https://www.postgresql.org/docs/16/backup.html) — Primary
- [PostgreSQL 16 — pg_dump](https://www.postgresql.org/docs/16/app-pgdump.html) — Primary
- [PostgreSQL 16 — pg_restore](https://www.postgresql.org/docs/16/app-pgrestore.html) — Primary
- [PostgreSQL 16 — CREATE ROLE](https://www.postgresql.org/docs/16/sql-createrole.html) — Primary
- [PostgreSQL 16 — CREATE POLICY](https://www.postgresql.org/docs/16/sql-createpolicy.html) — Primary
- [PostgreSQL 16 — Client Connection Defaults (`row_security` GUC)](https://www.postgresql.org/docs/16/runtime-config-client.html) — Primary
- [PostgreSQL 16 — Continuous Archiving and PITR](https://www.postgresql.org/docs/16/continuous-archiving.html) — Primary
- [PostgreSQL source — `src/backend/utils/misc/rls.c` (doxygen)](https://doxygen.postgresql.org/rls_8c_source.html) — Primary
- [PostgreSQL — Error Codes appendix (42501)](https://www.postgresql.org/docs/8.4/errcodes-appendix.html) — Primary
- [PostgreSQL — pg_policy catalog](https://www.postgresql.org/docs/current/catalog-pg-policy.html) — Primary
- [PostgreSQL — pg_dump (18, for `--no-policies` baseline)](https://www.postgresql.org/docs/current/app-pgdump.html) — Primary
- [Supabase — pg_dump fails with RLS policy error (troubleshooting)](https://supabase.com/docs/guides/troubleshooting/pg_dump-fails-with-query-would-be-affected-by-row-level-security-policy-1d5783) — Established
- [pganalyze — SQLSTATE 42501](https://pganalyze.com/docs/log-insights/errors/42501) — Established
- [Percona — pgBackRest restoration scenarios](https://www.percona.com/blog/pgbackrest-restoration-scenarios/) — Established
- [Dalibo — PostgreSQL backup/restore training handout](https://public.dalibo.com/exports/formation/manuels/modules/b2/b2-2-up-handout.html) — Low
