---
topic: "PostgreSQL backup + PITR continuity for the directory store"
type: "technical"
goals: "Choose a backup/PITR approach for the directory store that fits the small-libs, self-hosted, Postgres-only posture; define how RPO/RTO are actually set; define how a restore is rehearsed and verified; decide retention/encryption/offsite; confirm the RLS/BYPASSRLS interaction."
date: "2026-10-14"
constraints: "PostgreSQL 16; self-hosted single instance; schema-per-module in one database with FORCE RLS + NOBYPASSRLS app role + BYPASSRLS system_batch; small-libs policy (stdlib-first, single-binary tools only); no managed cloud assumed; dev loop is Docker Compose; target RPO <= 5 min / RTO <= 30 min is the M6.2 headline but M1.8 is the per-store baseline."
methodology: "Parallel web research via 5 sub-agents (deep-research skill). Citations inline per references/citations.md. Confidence levels: High / Medium / Low. Source tiers: Primary / Established / Low. Dual output: flat report + per-axis notes in docs/research/2026-10-14-technical-postgres-backup-pitr/."
---

# Research Report — PostgreSQL Backup + PITR for the Directory Store

> **Type:** technical | **Date:** 2026-10-14 | **Constraints:** Postgres 16, self-hosted, single instance, schema-per-module + RLS, small-libs policy
>
> **Goals:**
> - Pick a backup/PITR approach that fits small-libs / self-hosted / Postgres-only.
> - Understand what actually sets RPO and RTO on a single node.
> - Define how a restore is rehearsed and verified (not assumed).
> - Decide retention, encryption, and offsite posture.
> - Confirm the RLS / `BYPASSRLS` role interaction for logical dump/restore.
>
> **Drives:** MILESTONES.md task **M1.8** ("Backup + PITR continuity for the directory store") and informs **M6.2** (DR drill, RPO ≤ 5 min / RTO ≤ 30 min). Per-axis notes: `docs/research/2026-10-14-technical-postgres-backup-pitr/`.

---

## Why We're Researching This

### Problem Statement

MILESTONES.md task **M1.8** requires the directory store — one Postgres 16 database holding the
`directory` schema, the system of record for every tenant's users, groups, and attributes — to be
backup- and PITR-capable, with a restore **rehearsed** and **RPO/RTO recorded**. Today **no backup
mechanism exists at all**: a lost or corrupted `directory` schema is unrecoverable, there is no
proven restore path, and no RPO/RTO has ever been measured. The concrete unknowns this research
must settle are: which backup/PITR approach fits the small-libs, self-hosted, Postgres-only posture;
what actually *sets* RPO and RTO on a single node (vs. what is commonly assumed); how a restore is
rehearsed and verified rather than assumed; the retention/encryption/offsite posture; and — the
trap most likely to bite a fresh implementer — how `FORCE` RLS plus the `NOBYPASSRLS` app role
interacts with logical dump/restore versus the `BYPASSRLS` `system_batch` principal.

### Value

This is the **last Part 2 task** and the **per-store continuity baseline** that Part 7's DR gate
(**M6.2**, regional failover, RPO ≤ 5 min / RTO ≤ 30 min) is built on. Answering the unknowns lets
M1.8 ship a *rehearsed, verified* restore instead of an *assumed* one, and lets every later part
that persists through the directory store (M2 authN, M3 authZ catalog, M5 console) inherit a
proven continuity posture rather than re-litigating it. It feeds the Part 2 proof gate ("two
tenants isolated …; directory schema versioned and validated; CRUD audited") and the M1.8
*Done when*: **"backup/restore rehearsed; RPO/RTO recorded."**

### Criticality & Priority

**Critical, but sequencing-late.** Blast radius if absent or wrong is near-maximal: the directory
store is the identity system of record for all tenants, and a backup that silently *cannot be
restored* (the RLS/`BYPASSRLS` trap) or an RTO that was never measured gives **false assurance —
worse than having no backup at all**, because it is trusted. Priority relative to sibling tasks:
M1.8 is the **only remaining Part 2 task**; it must land before Part 2 can close, and it *Depends*
on **M1.2** (`[x]`, the directory data model it protects) with *Done when* = "backup/restore
rehearsed; RPO/RTO recorded". The choice made here (native vs. tool; physical now, logical later)
sets the ceiling for the M6.2 DR work and must not pre-judge it.

---

## Technology Landscape

### Overview of Approaches

PostgreSQL supports three fundamentally different backup approaches, and the documentation states plainly that "each has its own strengths and weaknesses" — it is a deliberate architectural choice, not one recommendation ([PostgreSQL 16 — Backup and Restore](https://www.postgresql.org/docs/16/backup.html) (accessed 2026-10-14, confidence: High, tier: Primary)). The three are: SQL dump (logical), file-system-level backup, and continuous archiving (physical, which is what enables point-in-time recovery).

The single most consequential fact for this project is that **only the physical path supports PITR**. The continuous-archiving chapter is explicit that "`pg_dump` and `pg_dumpall` do not produce file-system-level backups and cannot be used as part of a continuous-archiving solution. Such dumps are *logical* and do not contain enough information to be used by WAL replay" ([PostgreSQL 16 — Continuous Archiving and PITR](https://www.postgresql.org/docs/16/continuous-archiving.html) (accessed 2026-10-14, confidence: High, tier: Primary)). PITR is built from a physical base backup (produced by `pg_basebackup` or a lower-level API) plus the stream of archived WAL replayed forward to a chosen recovery target — a date/time, a named restore point, an XID, or an LSN. High-reliability workloads are told continuous archiving is "the preferred backup technique in many situations where high reliability is needed" (same source, confidence: High, tier: Primary).

The native mechanism is well specified for Postgres 16. Continuous archiving requires `wal_level = replica` (or higher; `minimal` is insufficient for archiving/replication) and `archive_mode = on` (or `always` to also archive WAL produced during recovery on a standby) ([PostgreSQL 16 — WAL runtime config](https://www.postgresql.org/docs/16/runtime-config-wal.html) (accessed 2026-10-14, confidence: High, tier: Primary)). WAL segments are shipped either by a shell `archive_command` (receives `%p` path / `%f` filename; a non-zero exit means Postgres retries the same segment indefinitely) or, since Postgres 16, by a loadable module via `archive_library` — setting both is an error (same source, confidence: High, tier: Primary). Base backups are taken with `pg_basebackup` over the replication protocol (requires `REPLICATION`/superuser and an adequate `max_wal_senders`); it can include the WAL it needs (`-Xs`) to be self-contained and always writes a `backup_manifest` that `pg_verifybackup` consumes (see Rehearsal below) ([PostgreSQL 16 — pg_basebackup](https://www.postgresql.org/docs/16/app-pgbasebackup.html), [pg_verifybackup](https://www.postgresql.org/docs/16/app-pgverifybackup.html) (accessed 2026-10-14, confidence: High, tier: Primary)). Recovery is driven by `restore_command` plus a `recovery.signal` file, with `recovery_target_time`/`_name`/`_xid`/`_lsn` selecting the stop point and `recovery_target_action` (`pause` default, `promote`, `shutdown`) controlling what happens at the target (same source, confidence: High, tier: Primary). Timelines and `<timeline>.history` files handle branching across repeated recoveries, and `recovery_target_timeline` (`latest` default) chooses which branch to follow (same source, confidence: High, tier: Primary).

PostgreSQL 16 specifics relevant here: `archive_library` exists (C module alternative to `archive_command`); there is **no built-in incremental base backup** in 16 core (that arrives in 17 for some paths and is a tool feature in 16); and `pg_wal_summary` is a later-version utility, not a 16 core primitive ([PostgreSQL 16 — pg_basebackup](https://www.postgresql.org/docs/16/app-pgbasebackup.html), notes in `pitr-mechanics.md`). WAL lifecycle knobs include `archive_timeout` (forces a segment switch on a schedule even when idle), `wal_keep_size`, and `max_slot_wal_keep_size` ([PostgreSQL 16 — WAL runtime config](https://www.postgresql.org/docs/16/runtime-config-wal.html) (accessed 2026-10-14, confidence: High, tier: Primary)).

Every higher-level tool (pgBackRest, WAL-G, Barman, pg_probackup) is an orchestration layer over exactly this mechanism. The tool choice is therefore not "can we do PITR" but "which wrapper is worth its dependency and operational surface under small-libs".

### Performance and Benchmarks

No authoritative, reproducible benchmark from a Primary source compares these tools at small (single-digit GB) database sizes. The only comparative numbers found trace back to a single Low-tier blog benchmark and are not independently corroborated (flagged in `tool-comparison.md`). What is documented is mechanism, not throughput: pgBackRest supports parallel backup/restore and block-level incremental; WAL-G supports delta (file/page-diff) backups; both accept a local filesystem repo (hidden cost: more WAL retained in `pg_wal/` if the archive target is slow). No official pgBackRest/WAL-G figure quantifies the throughput penalty of synchronous (RPO=0) versus async archiving — only Low-tier claims exist. **Conclusion:** tool performance at this scale is a measurement task on Asmita's own data, not a literature decision.

### Community Health and Maturity

- **pgBackRest** — MIT, C, single binary (libpq/OpenSSL; optional libsystemd since 2.59.0). ~4.4k stars. Current stable **v2.59.3 (2026-10-04)** with a rapid 2026 cadence (2.59.0 July → 2.59.3 October) ([pgBackRest Releases](https://pgbackrest.org/release.html) (accessed 2026-10-14, confidence: High, tier: Primary)). **Important governance event:** on 2026-04-27 the maintainer announced the project "is no longer being maintained" (citing the Crunchy Data→Snowflake sale and failed fundraising); by 2026-05-18 a coalition — AWS, Supabase, pgEdge, Tiger Data, Percona, Eon.io — funded continued development, removing single-sponsor risk ([pgBackRest News](https://pgbackrest.org/news.html) (accessed 2026-10-14, confidence: High, tier: Primary); corroborated by [LWN](https://lwn.net/Articles/1069951/), [The Register](https://www.theregister.com/databases/2026/05/20/postgresql-backup-tool-gets-some-backup-of-its-own-after-sole-maintainer-sounds-alarm/), [heise](https://www.heise.de/en/news/Money-for-AI-instead-of-Open-Source-pgBackRest-project-gives-up-11277998.html) (confidence: High, tier: Established)). Three releases since July are evidence of recovery, though the episode is a reminder of single-maintainer concentration risk.
- **WAL-G** — Apache-2.0, Go, single static binary. ~4.2k stars. Current **v3.0.8 (2026-01-21)**; cadence is markedly slower (3.0.3 shipped 2024-08), but PR activity through Oct 2026 and a parallel PostgreSQL-focused fork (`postgresql-tools/wal-g`) exist ([wal-g/wal-g v3.0.8](https://github.com/wal-g/wal-g/releases/tag/v3.0.8) (accessed 2026-10-14, confidence: High, tier: Primary)). History includes **CVE-2021-38599** (High, 7.5): pre-v1.1 non-libsodium builds silently ignored the encryption key and uploaded **cleartext** backups — fixed in v1.1+ but a durable lesson about "least surprise" in encryption ([NVD CVE-2021-38599](https://nvd.nist.gov/vuln/detail/CVE-2021-38599) (accessed 2026-10-14, confidence: High, tier: Primary)).
- **Barman** — GPL-3.0, Python, maintained by EDB; **3.20.1 (2026-09-29)** (project website is stale at 3.19.1) ([GitHub EDB/barman releases](https://github.com/EnterpriseDB/barman/releases) (accessed 2026-10-14, confidence: High, tier: Primary)). Notable recent advisory **CVE-2026-93853** (cloud-snapshot deletion integrity; fixed 3.20.1) affects only cloud-snapshot features ([EDB advisory](https://www.enterprisedb.com/docs/security/advisories/cve202693853) (accessed 2026-10-14, confidence: High, tier: Primary)).
- **Native** `pg_basebackup` + `archive_command` — PostgreSQL License, ships with the server, no independent release cycle; no tool-specific CVEs, and PostgreSQL core CVEs are tracked centrally ([PostgreSQL Security](https://www.postgresql.org/support/security/) (accessed 2026-10-14, confidence: High, tier: Primary)).
- **pg_probackup** — PostgreSQL License, C, Postgres Professional; OSS **2.5.16 (2025-12-09)** vs commercial Postgres Pro Backup Enterprise **3.4.0 (2026-06-18)** — two product lines frequently conflated ([GitHub pg_probackup releases](https://github.com/postgrespro/pg_probackup/releases) (accessed 2026-10-14, confidence: High, tier: Primary)).

### Integration and Compatibility

pgBackRest integrates most tightly with Postgres WAL archiving — `archive_command = 'pgbackrest --stanza=demo archive-push %p'` — and supports local, S3/S3-compatible (MinIO documented), GCS, Azure, and SFTP repositories, with optional client-side `aes-256-cbc` encryption (default `none`) ([pgBackRest User Guide](https://pgbackrest.org/user-guide.html), [Configuration Reference](https://pgbackrest.org/configuration.html) (accessed 2026-10-14, confidence: High, tier: Primary)). WAL-G is object-storage-first with no server: S3, GCS, Azure, Swift, Alibaba OSS, OCI, SSH, and local, with MinIO configured natively via `AWS_ENDPOINT` + `AWS_S3_FORCE_PATH_STYLE=true` ([wal-g STORAGES](https://github.com/wal-g/wal-g/blob/master/docs/STORAGES.md) (accessed 2026-10-14, confidence: High, tier: Primary)). Barman is architecturally different: it expects a **dedicated backup server** pulling from one or more instances, with file/block incrementals, `barman cron` retention, GPG encryption, and the only RPO=0 claim (via synchronous streaming) of the five ([Barman backups docs](https://docs.pgbarman.org/release/3.19.1/user_guide/backup.html) (accessed 2026-10-14, confidence: High, tier: Primary)). Native depends only on the server + shell; pg_probackup's most attractive self-hosted features (S3/MinIO, CFS compression, TDE interplay) are Enterprise-gated ([Postgres Pro pg_probackup docs](https://postgrespro.com/docs/enterprise/current/app-pgprobackup) (accessed 2026-10-14, confidence: High, tier: Primary)).

## Comparative Analysis

### Top Options Head-to-Head

**pgBackRest** is the most complete and battle-tested: full/differential/file- and block-level incremental backups, parallel backup/restore, delta restore, multiple repositories, page checksums, failed-backup resume, backup-from-standby, and a clean one-line `archive_command`. Cost: a more involved INI + stanza configuration model, and a 2026 governance scare that has since resolved into multi-vendor stewardship.

**WAL-G** is the philosophical match for a Go, small-libs project: one static binary, no server, object-storage-native, delta backups, MinIO documented. Cost: slower release cadence, more manual PITR restore, a documented retention-ordering caveat (see Retention), and the historical cleartext-encryption CVE that mandates a libsodium/KMS build for any encrypted usage.

**Native** (`pg_basebackup` + `archive_command` + cron/systemd) is the purest minimal-dependency option (zero extra software, PostgreSQL License). Cost: on PG16 it provides **no** incremental/differential backups, no retention engine, no client-side encryption, no repository catalog, and no verification beyond `pg_verifybackup` — every surrounding concern becomes DIY, and the failure mode (a broken WAL chain or a stale replication slot that fills `pg_wal` and stops the primary) is exactly the silent-data-loss hazard a backup system must not have.

**Barman** is the weakest fit for a tiny single-deployment: Python runtime, GPL-3.0, and an extra host to provision/monitor/back up. Its RPO=0 synchronous capability is irrelevant at a single node without a second machine.

**pg_probackup** is capable (FULL/DELTA/PAGE/PTRACK page-level incrementals, incremental restore, merge) but its S3/MinIO and CFS-compression features are Enterprise-only and its ecosystem is smaller.

### Decision Matrix

| Option | License | Footprint | Storage targets | Incremental | Retention | Encryption | Complexity (self-host) | Small-libs fit |
| --- | --- | --- | --- | --- | --- | --- | --- | --- |
| **pgBackRest** v2.59.3 (2026-10-04) | MIT | C; single binary (libpq, OpenSSL) | Local, S3, GCS, Azure, SFTP (MinIO via S3) | Full + diff + file/block incremental | `repo-retention-full/diff`, count/time, `expire-auto` | Optional client-side `aes-256-cbc` (default none) | High (INI + stanza) | Good (single binary) |
| **WAL-G** v3.0.8 (2026-01-21) | Apache-2.0 | Go; single static binary | S3, GCS, Azure, Swift, OSS, OCI, SSH, local (MinIO) | Delta (file/page diff), `WALG_DELTA_MAX_STEPS` | CLI `delete retain/before/target`, `--permanent`; ordering caveat | libsodium / OpenPGP / KMS / S3 SSE (default none) | Low–Medium (env, no server) | Best (Go, single binary, no server) |
| **Barman** 3.20.1 (2026-09-29) | GPL-3.0 | Python; runtime deps; **dedicated backup server** | Local; `barman-cloud-*` for S3/GCS/Azure | File (rsync) or block; RPO=0 via sync streaming | `REDUNDANCY N` / `RECOVERY WINDOW OF N` via `barman cron` | GPG (`encryption = gpg`) | High (extra host) | Poor |
| **Native** `pg_basebackup` + `archive_command` | PostgreSQL License | Ships with server; zero install | Local, NFS, any script target (no native S3) | None on PG16 (full only) | None built-in (DIY) | None native (rely on FS/volume) | Low tooling, high DIY risk | Purest minimal-dep, highest error surface |
| **pg_probackup** OSS 2.5.16 / Pro 3.4.0 | PostgreSQL License | C; single binary (PTRACK needs extension) | Local, SSH; S3/MinIO **Enterprise-only** | FULL, DELTA, PAGE, PTRACK | Time/count/TTL; merge | Via Postgres Pro TDE (Enterprise) | Medium–High (gated features) | Fair |

### Migration and Lock-in Risks

Physical backups are inherently portable across tools: a base backup plus the WAL archive is a standard Postgres artifact, so switching between native/pgBackRest/WAL-G does not pin the data. The real lock-in is **operational** — the backup catalog format, retention configuration, and rehearsal runbook are tool-specific, so changing tool means re-establishing (and re-rehearsing) the restore path. Barman's separate server and pg_probackup's Enterprise gating are the strongest commitments. Client-side encryption (both pgBackRest and WAL-G) creates a **key portability** commitment: losing the passphrase makes the repository unrecoverable regardless of tool. Adopting the native path avoids tool lock-in entirely but transfers the correctness burden to the team.

## Implementation Considerations

### Recommended Architecture Patterns

**Two-tier backup, not one tool.** The evidence converges on physical PITR for disaster recovery and logical dump for portability/tenant export ([`logical-vs-physical-rls.md`](2026-10-14-technical-postgres-backup-pitr/logical-vs-physical-rls.md)).

1. **Physical base backup + continuous WAL archiving = the DR mechanism.** Only this yields PITR, and it is role- and RLS-agnostic because WAL replay operates below the SQL/RLS layer (PostgreSQL 16 Continuous Archiving, confidence: High, tier: Primary). Note the hard constraint that **physical PITR restores the entire cluster, never a subset** — acceptable here because the platform is one database holding all module schemas (restoring the whole cluster == restoring the whole app), but it rules out single-tenant physical restore.
2. **Logical dump remains valuable for two narrow jobs:** cross-version/architecture portability, and scoped per-tenant/per-schema export for data-subject/GDPR requests. It must run as a `BYPASSRLS` role (see RLS below), and its per-schema form is explicitly *not* guaranteed to restore standalone ([PostgreSQL 16 — pg_dump](https://www.postgresql.org/docs/16/app-pgdump.html) (accessed 2026-10-14, confidence: High, tier: Primary)).

**What sets the objectives.** RPO is set by **WAL ship lag, not base-backup cadence**: `archive_mode` only invokes the archive command for *completed* segments, so on a bursty/low-traffic identity store, committed data can sit unarchived for a long time. `archive_timeout` (docs: "a minute or so is usually reasonable") is the lever that bounds RPO; for a "RPO ≤ 5 min" target it must be set below the target (e.g. 60–120 s) or the promise is not enforced during idle periods ([PostgreSQL — archive_timeout](https://postgresqlco.nf/doc/en/param/archive_timeout) (accessed 2026-10-14, confidence: High, tier: Primary)). RTO is dominated by the restore path (copy base backup + replay WAL to target), and a layered-HA model places single-node WAL-archiving PITR at **RPO = minutes, RTO = hours** — so a sub-30-minute RTO is *not implied* by PITR and must be established by a measured drill (or bought with a warm standby) ([SREcon26 Americas — Layered HA for PostgreSQL on a Budget](https://www.usenix.org/system/files/sre26amer_slides_shahid.pdf) (accessed 2026-10-14, confidence: Medium, tier: Established — cells read from indexed slide snippets)). The honest single-node target is a **non-zero RPO in minutes**; zero RPO requires synchronous replication and should not be promised ([pgBackRest Backup Best Practices, PGConf Asia 2020](https://postgresconf.org/system/events/document/000/001/646/BackupBestPractices-PGConfAsia-2020.pdf) (accessed 2026-10-14, confidence: Medium, tier: Established)).

**Rehearsal and verification are two distinct activities.** Verification asks "is the artifact intact?" — `pg_verifybackup` checks a plain-format backup against its `backup_manifest` across four stages, and is documented as *not* a substitute for a test restore ([PostgreSQL 16 — pg_verifybackup](https://www.postgresql.org/docs/16/app-pgverifybackup.html) (accessed 2026-10-14, confidence: High, tier: Primary)). Rehearsal asks "can we actually restore within RTO, with real data volume?" — vendor guidance suggests a tiered cadence (weekly verify latest + WAL continuity; monthly full restore into an isolated environment; quarterly timed DR drill; re-test after version/storage/topology changes) and frames restore testing as "the real SLA" ([Vela — PostgreSQL DR Guide](https://vela.run/articles/postgresql-disaster-recovery-guide-rpo-rto-pitr-restore-testing) (accessed 2026-10-14, confidence: Medium, tier: Established)). For Asmita's Docker dev loop, the isolated restore target can be a throwaway Compose service, reusing the existing embedded-migration tooling so "backup → restore into a fresh service" is a single `make` target — and the migration down/up replay the structural rules already require gives a second, independent restore-integrity signal.

**Retention is where backups silently stop being restorable.** The trap: a retention policy can remove the WAL a *kept* base backup needs. pgBackRest ties WAL to retained backups via `repo-retention-archive`/`-archive-type` and warns "make sure you always have enough space for retention + 1 backups" ([pgBackrest Configuration Reference](https://pgbackrest.org/configuration.html) (accessed 2026-10-14, confidence: High, tier: Primary)). WAL-G's `delete retain/before/target` carries two documented hazards: after a major `pg_upgrade` the timeline resets and default ordering "may not be chronological and `retain` can remove new backups by mistake" (mitigate with `--use-sentinel-time`), and `retain N` can fail if the Nth is a delta ([wal-g/wal-g](https://github.com/wal-g/wal-g) (accessed 2026-10-14, confidence: High, tier: Primary)). The safe default for a small team is simple full-backup counts (or a tool that validates the window), not hand-maintained `pg_archivecleanup` scripts.

**Offsite + encryption + immutability.** A backup that lives only on the DB host has an *undefined* RPO (host loss takes the backup with it). Both tools target S3-compatible object storage; for self-hosted that means **MinIO (or any S3-compatible endpoint) in a separate failure domain**. The recommended combination is **client-side encryption + object-lock/WORM + a separate failure domain**, covering host loss, credential compromise, and ransomware ([wal-g STORAGES](https://github.com/wal-g/wal-g/blob/master/docs/STORAGES.md), [AWS S3 Object Lock](https://aws.amazon.com/s3/features/object-lock/) (accessed 2026-10-14, confidence: High/Medium, tier: Primary/Established)). Encryption must be client-side to protect against a compromised object store — pgBackRest performs encryption client-side even for S3 ([pgBackRest Configuration](https://pgbackrest.org/configuration.html) (accessed 2026-10-14, confidence: High, tier: Primary)); WAL-G offers libsodium/OpenPGP/KMS. The passphrase becomes a **new recovery-critical single point of failure** and must be injected from env (Asmita rule 7) and escrowed separately from the backups.

**RLS / role interaction (critical, confirmed).** `pg_dump` sets `row_security = off` to capture every row: "If the user does not have sufficient privileges to bypass row security, then an error is thrown" ([PostgreSQL 16 — pg_dump](https://www.postgresql.org/docs/16/app-pgdump.html) (accessed 2026-10-14, confidence: High, tier: Primary)). With **`FORCE ROW LEVEL SECURITY` + a `NOBYPASSRLS` owner**, the owner's automatic bypass is deliberately removed, so the dump fails with `INSUFFICIENT_PRIVILEGE` (SQLSTATE **42501**), message `query would be affected by row-level security policy for table "..."` ([PostgreSQL source — rls.c](https://doxygen.postgresql.org/rls_8c_source.html) (accessed 2026-10-14, confidence: High, tier: Primary); corroborated by [Supabase](https://supabase.com/docs/guides/troubleshooting/pg_dump-fails-with-query-would-be-affected-by-row-level-security-policy-1d5783) (confidence: Medium, tier: Established)). The fix is to run dump/restore as a **superuser or a `BYPASSRLS` role — i.e. Asmita's existing `system_batch`**, not the `NOBYPASSRLS` application role. `pg_restore` mirrors this (`row_security=off` by default with the same failure mode). RLS **policies survive** a logical dump by default (PG16 has no `--no-policies`; that flag appears only in PG18), and ACLs/ownership are dumped unless `--no-acl`/`--no-owner` ([PostgreSQL 16 — pg_dump](https://www.postgresql.org/docs/16/app-pgdump.html), [pg_policy catalog](https://www.postgresql.org/docs/current/catalog-pg-policy.html) (accessed 2026-10-14, confidence: High, tier: Primary)). `--enable-row-security` produces a *partial* dump and is not what a backup wants.

**SLO framing.** Published IAM availability floors span 99.9% (Google Cloud Identity, Verizon broker) to 99.99% (Entra ID, Azure AD B2C, WSO2), measured as *successful authentication*, not port uptime ([Google Cloud Identity SLA](https://cloud.google.com/terms/identity/sla), [Azure Entra SLA](https://www.azure.cn/en-us/support/sla/active-directory) (accessed 2026-10-14, confidence: High, tier: Primary)). Arithmetic: 99.9% ≈ 43 min/month, 99.95% ≈ 22 min/month, 99.99% ≈ 4.3 min/month. This exposes a tension in the M6.2 headline: **a single "RTO ≤ 30 min" disaster consumes most of a 99.9% monthly budget before any ordinary failure**, so the disaster RTO should be quoted separately from the routine availability SLO, and the single-node RTO must be measured empirically rather than inferred.

### Common Pitfalls and Gotchas

The dominant failure mode across every source is **untested backups** — GitLab's 2017 outage is the canonical case where artifacts existed but the restore procedure failed under pressure ([GitLab postmortem](https://about.gitlab.com/blog/postmortem-of-database-outage-of-january-31/) (accessed 2026-10-14, confidence: Medium, tier: Established)). Specific traps:

- **`archive_command`/`archive_library` failure silently fills `pg_wal`.** Successful archiving is required before segments are recycled, so a broken archive target causes WAL to accumulate until the volume fills and the primary stops accepting writes. Monitor `pg_stat_archiver` (`last_archived_time`, `last_failed_time`, `failed_count`: a `last_failed_time` newer than `last_archived_time` means archiving is currently failing) ([PostgreSQL 16 — Monitoring](https://www.postgresql.org/docs/16/monitoring-stats.html#MONITORING-PG-STAT-ARCHIVER) (accessed 2026-10-14, confidence: High, tier: Primary)).
- **Retention vs WAL ordering** (see Retention above) — the classic "backup exists but is not restorable" incident.
- **Recovery-target/timeline mistakes** — wrong timezone/format in `recovery_target_time`, or not following the correct `recovery_target_timeline` after a timeline switch, yields "file not found"/early stop ([PostgreSQL 16 — recovery target](https://www.postgresql.org/docs/16/runtime-config-wal.html#RUNTIME-CONFIG-WAL-RECOVERY-TARGET) (accessed 2026-10-14, confidence: High, tier: Primary)).
- **Config preconditions** — `wal_level < replica`, insufficient `max_wal_senders`, or `pg_hba.conf` not allowing replication breaks base backups ([PostgreSQL 16 — WAL runtime config](https://www.postgresql.org/docs/16/runtime-config-wal.html) (accessed 2026-10-14, confidence: High, tier: Primary)).
- **Restore ownership/permissions** — especially in containerized/Docker environments where PGDATA ownership differs; and tablespace path/`tablespace_map` handling on restores ([pagbackup docs](https://www.postgresql.org/docs/16/app-pgbasebackup.html), [docker-library/postgres#116](https://github.com/docker-library/postgres/issues/116) (accessed 2026-10-14, confidence: Medium, tier: Established)).
- **Migration/large-object gaps in scoped logical dumps** — `pg_dump -n` omits dependencies and large objects; standalone restore is not guaranteed ([PostgreSQL 16 — pg_dump](https://www.postgresql.org/docs/16/app-pgdump.html) (accessed 2026-10-14, confidence: High, tier: Primary)).
- **WAL-G encryption CVE** (`2021-38599`) — ensure a libsodium/KMS-enabled build if any encryption is used, or backups may be uploaded in cleartext.

### Security and Compliance

No recent high-severity CVE was found for pgBackRest core; WAL-G's notable advisory is the historical cleartext-encryption bug; Barman's recent CVE (`2026-93853`) affects cloud-snapshot deletion only; native has no tool-specific CVEs ([NVD](https://nvd.nist.gov/vuln/detail/CVE-2021-38599), [EDB advisory](https://www.enterprisedb.com/docs/security/advisories/cve202693853), [PostgreSQL Security](https://www.postgresql.org/support/security/) (accessed 2026-10-14)). The backup material contains the full identity store (tenant `tenant_id`, user/credential/group data), so it must be treated at the same classification as the directory: client-side encryption at rest, offsite in a separate failure domain, WORM/object-lock where available, and secrets injected from env — never stored with the artifact. Backups are also a GDPR erasure blind spot (a data-subject deletion does not reach an immutable backup archive); this is a retention-policy concern for the M6 assurance work, not M1.8, and should be recorded as a follow-up rather than solved here.

> **Conflicts noted:**
> - Barman current version: project website shows 3.19.1 (2026-05-26) while GitHub releases show 3.20.1 (2026-09-29); website is stale, GitHub used.
> - Barman encryption: one Low-tier comparison claims "via storage"; Barman's own docs specify GPG encryption. Primary docs used.
> - pgBackRest version: GitHub README trails at v2.59.1 while the release page shows v2.59.3; release page used.
> - pg_probackup "version": OSS (2.5.16) and Pro Enterprise (3.4.0) are different lines; reported separately.
> - IAM availability floors differ by an order of magnitude (99.9% vs 99.99%); attributed to architecture and metric definition, not disagreement.
> - SREcon layered-HA RPO/RTO cells are read from indexed slide snippets (PDF would not parse); treat as indicative.
>
> **Gaps (carried forward):**
> - No Primary-source benchmark comparing these tools at small DB sizes; all performance numbers are Low-tier.
> - No vendor-published RPO/RTO guarantee for Asmita's multi-tenant RLS schema; all PITR is cluster-wide.
> - No primary source states a *measured* single-node Postgres RTO for a small database — must be established by drill.
> - No worked storage-cost model; sizing must be measured on Asmita's own data.
> - pgBackRest encryption has no documented built-in key rotation; key escrow/rotation is uncovered.
> - No source prescribes a Docker Compose restore-rehearsal manifest; that design is engineering, not citation.

---

## Key Findings

- **Only physical base backup + continuous WAL archiving gives PITR.** `pg_dump`/`pg_dumpall` are logical and cannot be replayed from WAL ([PostgreSQL 16 — Continuous Archiving](https://www.postgresql.org/docs/16/continuous-archiving.html) (confidence: High, tier: Primary)).
- **RPO is set by WAL ship lag, not backup cadence.** Bound it with `archive_timeout` (≈60–120 s for a 5-min target) and monitor `pg_stat_archiver`; base-backup cadence mostly affects RTO and cost ([PostgreSQL — archive_timeout](https://postgresqlco.nf/doc/en/param/archive_timeout) (confidence: High, tier: Primary)).
- **A sub-30-minute RTO is not implied by single-node PITR** — the layered model puts it at hours, so it must be *measured* via a timed drill (or bought with a warm standby) ([SREcon26](https://www.usenix.org/system/files/sre26amer_slides_shahid.pdf) (confidence: Medium, tier: Established)).
- **`FORCE RLS` + `NOBYPASSRLS` breaks `pg_dump`** with SQLSTATE 42501; run logical dump/restore as `system_batch` (BYPASSRLS) or superuser. Physical PITR is unaffected (operates below SQL). Policies/ACLs survive a logical dump ([rls.c](https://doxygen.postgresql.org/rls_8c_source.html), [pg_dump](https://www.postgresql.org/docs/16/app-pgdump.html) (confidence: High, tier: Primary)).
- **Physical PITR is cluster-wide** — it cannot restore a subset; fine for a single-database schema-per-module design, but blocks single-tenant physical restore ([PostgreSQL 16 — Continuous Archiving](https://www.postgresql.org/docs/16/continuous-archiving.html) (confidence: High, tier: Primary)).
- **Verification ≠ rehearsal.** `pg_verifybackup` (plain format only) verifies integrity, not restoreability; a timed test-restore is the only proof ([pg_verifybackup](https://www.postgresql.org/docs/16/app-pgverifybackup.html) (confidence: High, tier: Primary)).
- **Retention is the silent-restorability trap** (WAL-gap, ordering caveats); keep it simple and validate it ([pgBackRest](https://pgbackrest.org/configuration.html), [wal-g](https://github.com/wal-g/wal-g) (confidence: High, tier: Primary)).
- **Client-side encryption + object-lock + separate failure domain** is the cheap strong guarantee; the passphrase becomes a new SPOF to escrow ([pgBackRest](https://pgbackrest.org/configuration.html), [AWS Object Lock](https://aws.amazon.com/s3/features/object-lock/) (confidence: High/Medium)).
- **Tool shortlist under small-libs:** WAL-G is the philosophical fit (Go, single static binary, no server); pgBackRest is the most complete/battle-tested (MIT, single C binary, MinIO) and its 2026 governance scare resolved into multi-vendor funding; native is the purest minimal-dep but highest DIY risk on PG16 (no incremental/retention/encryption/catalog); Barman (dedicated server) and pg_probackup (Enterprise-gated) are poor fits.

## Strategic Recommendations

1. **Adopt the two-tier model now (M1.8 baseline):** physical PITR for the directory store (base backup + WAL archiving + `pg_verifybackup` + a rehearsed, timed restore) **plus** a periodic logical dump executed as `system_batch`/superuser for portability. Record the measured RPO (from archive lag) and RTO (from the timed drill) in the design doc §10 — that is M1.8's *Done when*.
2. **Make the rehearsal executable, not prose.** Ship a `make` target that backs up the Compose Postgres and restores it into a throwaway service via the existing embedded-migration tooling; the down/up migration replay doubles as an integrity signal. This satisfies "backup/restore rehearsed" with proof.
3. **Report the tool-selection choice as an explicit option set for the design doc** (native-minimal vs WAL-G vs pgBackRest), with a recommendation. The research supports either WAL-G (small-libs fit) or native (zero-dep, smallest scope) for M1.8, deferring pgBackRest unless its feature set is wanted; the choice should be the user's, per the "designs are options" rule.
4. **Set RPO by policy, not by backup schedule:** `archive_timeout` below the target, `pg_stat_archiver` monitoring, and assert the RPO/RTO constants in the CI integration test and the drill rather than only in a milestone table.
5. **Defer the full DR runbook, regional failover, and compliance retention mapping to M6.2/M6.1** — M1.8 is the per-store baseline; do not duplicate the M6 assurance scope here.
6. **Record the GDPR-backup-erasure blind spot** as a named follow-up for M6, not an M1.8 deliverable.

## Risks and Uncertainties

- **Single-node RTO is unproven.** No source gives a measured number; if the drill shows a restore exceeding budget, a warm standby (L3) becomes necessary — a scope/cost increase.
- **`archive_timeout` cannot give zero RPO** and adds WAL/segment overhead at short intervals; the target is a bounded non-zero RPO.
- **Physical backups are cluster-wide**, so a corrupted single tenant cannot be partially restored from physical media — logical per-tenant export is the only scoped recovery, and it is not guaranteed standalone.
- **Encryption key custody** becomes a recovery-critical SPOF; no rotation story was found for pgBackRest's passphrase.
- **Tool governance** (pgBackRest's 2026 scare) and **CVE history** (WAL-G cleartext) mean the build/source and version must be pinned and reviewed.
- **No cost model** exists in the literature; storage sizing (retention + 1) must be measured.
- **M6.2 headline tension:** RTO ≤ 30 min vs a 99.9% availability budget must be reconciled before any SLO is published.

## Next Steps

1. Fold this into the M1.8 design doc `docs/designs/M1-identity-directory/015-backup-pitr.md` as **options + recommendation** (native-minimal vs WAL-G vs pgBackRest; RPO/RTO definition; rehearsal mechanism; retention/encryption/offsite), per the AGENTS workflow.
2. Self-grill (`design-grill`) then independent `design-critic`; apply corrections; present to the user and await `APPROVED` before any code.
3. On approval, decide whether the M1.8 baseline uses `docs/operations/` for the backup/restore runbook (a directory listed in the STRUCTURE tree but not yet created).
