# 015 — Backup + PITR continuity for the directory store (M1.8)

| | |
| --- | --- |
| **Status** | DEFERRED (moved to Part 7 → M6.2; user decision 2026-10-14) |
| **Task** | M1.8 — Backup + PITR continuity for the directory store |
| **Depends** | M1.2 `[x]` (`009-directory-data-model.md`; the directory schema to protect) |
| **Done when** | backup/restore rehearsed; RPO/RTO recorded |
| **Research** | `docs/research/2026-10-14-technical-postgres-backup-pitr.md` (root) + 5 dated axis notes in the sibling folder |
| **Upstream refs** | `008-identity-directory.md` §1 M1.8 / §6 row 7 (`system_batch` is the backup/PITR role); `014-isolation-matrix.md` §3.6 (login roles `tenant_login`/`system_login`, `system_batch` BYPASSRLS); `docs/STRUCTURE.md` §2 rules 2/7/8/10/11, §3, §5, §6; `deployments/compose/compose.yaml`; `Makefile`; `.github/workflows/ci.yml`; `scripts/demo.sh` (proof-script precedent) |
| **Grills** | self-grill §8; independent critic §9 (generator ≠ evaluator) |
| **GH issue** | #77 |

> **Gate**: DEFERRED. Not part of the initial Part 2 scope (user decision 2026-10-14). Backup + PITR
> is an infra/ops concern with no product capability and overlaps M6.2's DR drill; the task and this
> design moved to **Part 7 (M6.2)**. Retained as the design of record for that work. No code is built
> against it while it remains DEFERRED.

---

## Why this work (problem, value, criticality & priority)

### Problem statement

Task **M1.8** requires the directory store — the Postgres 16 `directory` schema holding every
tenant's users, groups and attributes — to be backed up, restorable to a chosen point in time, with
the restore **rehearsed** and **RPO/RTO recorded**. Today none of that exists: there is no base
backup, no WAL archiving, no tested restore path, and no measured RPO/RTO. In the system's own
terms: if the `directory` schema is lost or corrupted, it is **unrecoverable**, and the identity of
all tenants goes with it. The task is also, per the independent critic, *not yet implementable as
drafted* — the drill's execution model (container user, volume ownership, restore wiring) is
underspecified (see §9), so the doc itself is part of the problem to close.

### Value

This is the **last Part 2 task** and the **per-store continuity baseline** the Part 7 DR gate
(**M6.2**, RPO ≤ 5 min / RTO ≤ 30 min) builds on. Doing it properly turns "we hope there's a
backup" into a **proven** restore with **measured** RPO/RTO, and gives every later part that
persists through the directory store (M2 authN, M3 authZ catalog, M5 console) a continuity posture
it inherits instead of re-litigating. It feeds the Part 2 proof gate and the M1.8 *Done when*:
**"backup/restore rehearsed; RPO/RTO recorded."**

### Criticality & priority

**Critical, sequencing-late.** Blast radius if absent or wrong is near-maximal — it protects the
identity system of record for *all* tenants — and a backup that silently **cannot restore** (the
`FORCE` RLS / `NOBYPASSRLS` trap, or a drill that never actually runs) is **worse than none**, because
it is trusted. Priority: M1.8 is the **only remaining Part 2 task**; it *Depends* on **M1.2**
(`[x]`, the directory data model it protects) and *Done when* = "backup/restore rehearsed; RPO/RTO
recorded". The choice made here (native vs. tool; physical now, logical later) sets the ceiling for
M6.2 and must not pre-judge the M6.2 tool decision.

---

## 0. Read-first / preconditions (frozen facts this design builds on)

1. **The store to protect** is one Postgres 16 database (`asmita`) holding the `directory` schema
   (schema-per-module), RLS-forced with `tenant_id` on every tenant table
   (`009-directory-data-model.md`, `014` §0.2). Backup is therefore a **cluster/database-level**
   operation, not module code.
2. **`system_batch` (BYPASSRLS) is the designated backup/PITR principal** (`008` §1 M1.8, §6 row 7;
   `009` line 120 `system_batch` → `ALL`). The request-path role `tenant_app` is `NOBYPASSRLS` with
   `FORCE` RLS, so it **cannot** dump the tables (research `logical-vs-physical-rls.md`).
3. **Dev/tests DB**: Compose `postgres:16` (`deployments/compose/compose.yaml:5`), `POSTGRES_USER`
   superuser `asmita`/`asmita`, DB `asmita`; migrations run via `cmd/asmita migrate`; login roles via
   `cmd/asmita provision-logins` (Q2=C, `014` §3.6.1). Two DSNs: `TENANT_DATABASE_URL`
   (`tenant_login`→`tenant_app`), `SYSTEM_DATABASE_URL` (`system_login`→`system_batch`), plus the
   superuser `DATABASE_URL` (`Makefile:37-42`).
4. **CI runs on a postgres *service container*** (`.github/workflows/ci.yml:11-24`), not on Compose,
   and `services:` cannot easily pass server `-c` args. Any assertion about **`archive_mode`/WAL
   config must therefore live in the Compose-based drill**, not in a CI-only integration test.
5. **Proof-script precedent**: `scripts/demo.sh` (M1.5 `make demo`) is a `set -euo pipefail` bash
   proof driven from a `Makefile` target; integration tests are `//go:build integration` with
   `TestMain`; the `cmd/asmita` suite already has `adminEnv` (multi-pool: `sys`/`owner`) and both
   DSN logins wired (`admin_integration_test.go`).
6. **Postgres 16 baselines**: `wal_level=replica` and `max_wal_senders=10` are defaults; `archive_mode`
   defaults **off** and is a restart-requiring setting. Native PITR = `pg_basebackup` + `archive_command`
   (+ `pg_verifybackup`); **no built-in incremental, retention, encryption, or catalog** on 16, and
   physical recovery is **whole-cluster only** (research root §Technology Landscape; `pitr-mechanics.md`).
7. **Roles/ownership**: the app login roles are passwordless in migration `000008`; passwords are
   applied env-only by `provision-logins` (rule 7). Backup must not introduce a secret into the repo
   or a migration.
8. **`docs/operations/` is the designated home of runbooks/drills** (`docs/STRUCTURE.md:43`) and does
   not exist yet; M1.8 is the first task that needs it, so it is created here (per the "only on the
   task that needs them" rule).
9. **`system_batch` has no `audit`-schema grant** (014 §10); the drill must not assume it can read the
   audit schema — it verifies `directory` tables, which `system_batch` owns read/write on.
10. **`docker compose exec` runs as `root` in the postgres container** (the image sets
    `POSTGRES_USER` but not `PGUSER`), so every drill `psql`/`pg_basebackup` must pass `-U asmita`
    or it fails `FATAL: role "root" does not exist` (critic B3, verified live).
11. **Named volumes are created `root:root 0755`**, while the Postgres server (and therefore
    `archive_command`) runs as `postgres` (uid 999) — so a fresh `wal-archive`/`base-backup` volume
    is **not writable** by the archiver; it must be chowned before the server starts (critic B1).
12. **Compose prepends the project name** (`name: asmita-dev` → volumes are `asmita-dev_wal-archive`,
    `asmita-dev_base-backup`); the throwaway restore container must reference the **prefixed** names
    (critic B2).

---

## 1. Scope

### 1.1 In scope
- **WAL archiving enabled in the dev stack** (Compose): `wal_level=replica`, `archive_mode=on`,
  `archive_timeout` (bounded, default 60s), `archive_command` → an idempotent, fsync-safe helper
  script; a named `wal-archive` volume plus a `base-backup` volume.
- **A rehearsable backup + PITR restore drill**: `make backup-rehearse` →
  `scripts/backup-drill.sh` performs a `pg_basebackup`, writes a sentinel row, captures its LSN,
  forces + waits for WAL archiving, restores a throwaway Postgres from the base backup to **that LSN**
  via `restore_command`, and asserts (a) the sentinel is present, (b) a row written *after* the target
  LSN is **absent** (real point-in-time precision). It prints measured **RPO** and **RTO** seconds.
- **A CI-able integration test** proving the RLS/`BYPASSRLS` backup contract *without* needing archive
  config: as `tenant_app` with `row_security=off`, a full-table read fails `42501` (the `pg_dump`
  failure mode); as `system_batch`, the same read succeeds. (`cmd/asmita/backup_integration_test.go`.)
- **A runbook** `docs/operations/backup-restore.md`: the **effective dev config** (Compose command,
  volumes, helper), the RPO/RTO definitions and the **measured baseline** from the drill, the restore
  procedure, and the retention rule (`retention + 1`; WAL retained ≥ oldest base). Production
  encryption/offsite/retention is **not prescribed here** — noted as a **M6.2 decision** (critic m5).
- **Same-change docs**: `modules/directory/README.md` (backup posture + `system_batch` role),
  `docs/STRUCTURE.md` (env vars + `docs/operations/` now exists), `MILESTONES.md` 1.8 tick at verify,
  GH #77 close.

### 1.2 Out of scope (explicitly deferred)
- **Backup tool adoption** (WAL-G / pgBackRest) — the recommended production direction (research
  root §Strategic Recommendations) is a **follow-up decision**, cheapest to make at **M6.2**; M1.8
  proves the mechanism natively with zero new dependency (small-libs).
- **Offsite/object storage, client-side encryption, retention automation** — left entirely to the
  **M6.2 tool/posture decision** (no MinIO/S3 in Compose today); M1.8 records only the dev mechanism
  and the single-node RPO/RTO baseline (critic m5).
- **Per-tenant / per-schema logical export** (GDPR data-subject export) — belongs to M4 (interop) /
  M6 (assurance); M1.8 shows the mechanism (logical dump runs as `system_batch`) but does not build
  the export surface.
- **The full DR runbook, regional failover, RPO ≤ 5 min / RTO ≤ 30 min SLO, compliance retention
  mapping** — **M6.2/M6.1**; M1.8 records the single-node baseline only.
- **Replication / warm standby (L3)** — not needed until an RTO target cannot be met (research §2).
- **Audit-schema backup verification** — `system_batch` has no audit read grant; out of scope.

---

## 2. Constraints (inherited; not re-litigated)

- **STRUCTURE rule 2 (one owner per data store)**: backup is a cluster operation over the `directory`
  store; no module reads another's schema. No production Go logic changes.
- **STRUCTURE rule 7 (audit append-only, secrets env-only)**: no secret in the repo, images, or
  migrations; the archive password/encryption key (production) is env-only.
- **STRUCTURE rule 8 (tenancy systemic)**: the backup run connects as `system_batch` (BYPASSRLS), never
  the request-path role; it is plumbing, not a tenant context.
- **STRUCTURE rule 10 (minimal code)**: native mechanism, no new dependency; scripts + config + one
  integration test.
- **STRUCTURE rule 11 (idempotent SQL)**: the drill inserts a sentinel row with `ON CONFLICT DO
  NOTHING`-style idempotency; no migration is added.
- **STRUCTURE §5 (small-libs)**: **no new dependency** (native Postgres tools + shell only).
- **Hermetic `make check`**: the new integration test skips unless `DATABASE_URL`/`CI` is set
  (`adminEnv` convention); the drill is a separate target not run by `make check`.
- **No tenant/PII data in artifacts**: the drill's sentinel row uses a fixed synthetic id; runbook has
  no data (STRUCTURE rule 7).

---

## 3. Design

### 3.1 Backup engine — options (research root §Comparative Analysis)

The mechanism is fixed (physical base backup + continuous WAL → PITR); only the wrapper is chosen.

- **Option A (recommended for M1.8): native** `pg_basebackup` + `archive_command` + `pg_verifybackup`.
  Zero new dependency (PostgreSQL License), purest expression of small-libs, and fully sufficient for
  the M1.8 *Done when* (rehearse + record RPO/RTO). Cost: no built-in incremental/retention/encryption
  on 16 — deferred to the M6.2 tool decision and mitigated by the runbook.
- **Option B: WAL-G** (Go, single static binary, Apache-2.0) — best philosophical fit and the natural
  production upgrade, but adds a binary + object storage now, beyond M1.8's baseline.
- **Option C: pgBackRest** (MIT, single C binary) — most complete/battle-tested, but its INI/stanza
  config and feature set are more than the baseline needs.

**Recommendation: A.** M1.8's acceptance is "backup/restore rehearsed; RPO/RTO recorded"; native
achieves it with the smallest surface, and the tool decision is cheaper to take at M6.2 with real
retention/offsite requirements in hand. B/C remain documented upgrades.

### 3.2 Two-tier posture (physical + logical) — research `logical-vs-physical-rls.md`

Physical PITR is the DR mechanism; logical dump is a portability complement. M1.8 **implements**
physical (the drill) and **proves the logical path's role contract** (the `system_batch`-only RLS
test). A full logical-dump job is not wired now (deferred to M4/M6).

### 3.3 Compose change: continuous WAL archiving (`deployments/compose/compose.yaml`)

Add a server command, two volumes, a script mount, and a **one-shot volume-init service** (critic
B1: a fresh named volume is `root:root`, unwritable by the `postgres` uid that runs
`archive_command`). `archive_mode` is restart-scoped, set at startup:

```yaml
  # One-shot: give the archiver ownership of the two volumes before the server starts (B1).
  volumes-init:
    image: postgres:16
    user: root
    volumes:
      - wal-archive:/wal-archive
      - base-backup:/base
    entrypoint: ["/bin/sh", "-c", "install -d -o postgres -g postgres -m 0700 /wal-archive /base"]
    restart: "no"

  postgres:
    image: postgres:16
    depends_on:
      volumes-init:
        condition: service_completed_successfully
    command:
      - postgres
      - -c
      - wal_level=replica
      - -c
      - archive_mode=on
      - -c
      - archive_timeout=${WAL_ARCHIVE_TIMEOUT:-60s}
      - -c
      - archive_command=/bin/sh /usr/local/bin/archive-wal.sh %p %f
    environment: { ... unchanged ... }
    volumes:
      - postgres-data:/var/lib/postgresql/data
      - wal-archive:/wal-archive
      - base-backup:/base
      - ./archive-wal.sh:/usr/local/bin/archive-wal.sh:ro
    # healthcheck unchanged

volumes:
  postgres-data:
  wal-archive:      # archived WAL (rehearsal); prod uses object storage (runbook)
  base-backup:      # pg_basebackup target for the drill
```

Why `archive_command=/bin/sh /usr/local/bin/archive-wal.sh …` (not the bare script): **B1/m4** — the
script is mounted `:ro` from a host file that need not carry the exec bit; invoking it through
`/bin/sh` (Postgres already runs `archive_command` via the shell) removes that dependency. Why a
one-shot `volumes-init` service (not an entrypoint wrapper): it keeps the official postgres
entrypoint untouched, is idempotent (re-run on every `compose up`), and needs no custom image;
alternative (a bind-mount dir under `.tmp/` chowned on the host) is rejected for the uid-mapping
pitfall the research flags.

`archive-wal.sh` (**atomic** temp→`mv`; critic M1 — a plain `cp` + `test -f` can return success for
a *partial* segment, and the PG docs require a non-zero exit when a pre-existing file differs):

```sh
#!/bin/sh
# archive_command for M1.8 (dev/rehearsal). Idempotent + fsync-safe (STRUCTURE rule 11).
set -eu
src=$1 dest=/wal-archive/$2
[ -f "$dest" ] && exit 0
tmp=$dest.tmp.$$
cp "$src" "$tmp"
sync -f "$tmp" 2>/dev/null || sync
mv -f "$tmp" "$dest"
sync -f /wal-archive 2>/dev/null || true
```

`test -f "$dest"` is now legitimate: `$dest` only ever appears complete (atomic `mv`), so a retried
segment is a true no-op; a crashed partial write only ever leaves `$dest.tmp.<pid>`, which is ignored.

Rationale for a mounted script (not an inline `-c` string): avoids YAML/`%f` quoting hazards and keeps
the archive command reviewable.

`archive_timeout=60s` bounds RPO on an idle/bursty identity store (research §2): docs call "a minute or
so … usually reasonable"; 60s keeps RPO ≤ ~1 min at negligible WAL overhead.

### 3.4 The rehearsal — `scripts/backup-drill.sh` (`make backup-rehearse`)

`set -euo pipefail`. Uses `docker compose exec` (as **asmita**, critic B3) plus throwaway
`docker run`s. Compose project is `asmita-dev`, so volume names are **prefixed** (critic B2). Steps:

1. **Clean the base dir** (critic M3 — `pg_basebackup` refuses a non-empty target): 
   `docker compose exec -T postgres sh -c 'rm -rf /base/* /base/.[!.]* 2>/dev/null || true'`.
2. **Base backup**: `docker compose exec -T postgres pg_basebackup -U asmita -D /base -X none -c fast`
   (plain format; WAL comes from the archive). `-X none` is safe because archiving is continuous and
   step 4 forces switches. Then **`docker compose exec -T postgres pg_verifybackup -n /base`** →
   assert integrity. (`-n` = no-parse-wal, **required** for a `-X none` backup; without it
   `pg_verifybackup` errors "could not find any WAL file" — critic M2.)
3. **Sentinel row** (exact columns from `000002`, critic m1): insert as **superuser**
   `docker compose exec -T postgres psql -U asmita -d asmita -v ON_ERROR_STOP=1 -c "INSERT INTO
   directory.users (id,tenant_id,region,email,name) VALUES
   ('00000000-0000-7000-8000-0000000b8e10','drill-tenant','drill-region',
   'drill-sentinel@example.invalid','Drill Sentinel') ON CONFLICT (id) DO NOTHING"`. Capture
   `TARGET_LSN=$(docker compose exec -T postgres psql -U asmita -d asmita -Atc 'SELECT
   pg_current_wal_lsn()')`, then `SELECT pg_switch_wal()`.
4. **A "too-late" row**: insert a second synthetic row (`…0b8e11`) **after** `TARGET_LSN`, then
   `pg_switch_wal()` again. This row must be **excluded** by recovery (PITR precision proof).
5. **Wait for archiving + measure RPO**: poll `pg_stat_archiver` until `last_archived_lsn >=`
   `<switch LSN>` (cap the wait, e.g. `archive_timeout + 30s`); assert `failed_count = 0`
   (critic m3). Then `RPO = now() - last_archived_time` (the unarchived window at the "disaster"
   instant). LSN-based (not `recovery_target_time`) so timezone never bites (research pitfall).
6. **Restore prep** (critic B2): `T0` = now (critic m1: RTO start). A transient root container
   mounts the **prefixed** volumes, resets and populates a `drill-data` scratch volume, and writes
   the recovery config:
   `docker run --rm -v asmita-dev_base-backup:/base:ro -v asmita-dev_wal-archive:/wal-archive:ro
   -v asmita-dev_drill-data:/var/lib/postgresql/data --entrypoint /bin/sh postgres:16 -c 'rm -rf
   /var/lib/postgresql/data/*; cp -a /base/. /var/lib/postgresql/data/; chown -R
   postgres:postgres /var/lib/postgresql/data; printf "%s\n" "restore_command = '"'"'cp
   /wal-archive/%%f %%p'"'"'" "recovery_target_lsn = '"'"'$TARGET_LSN'"'"'"
   "recovery_target_inclusive = on" "recovery_target_action = '"'"'promote'"'"'" >>
   /var/lib/postgresql/data/postgresql.auto.conf; touch
   /var/lib/postgresql/data/recovery.signal'`.
7. **Restore + time RTO**: start the throwaway server
   `docker run --rm -d --name asmita-drill-restore -v asmita-dev_drill-data:/var/lib/postgresql/data
   -v asmita-dev_wal-archive:/wal-archive:ro postgres:16`, then poll `pg_is_in_recovery() = false`;
   `T1` = that instant. **`RTO = T1 − T0`**.
8. **Assertions** (read via `docker exec asmita-drill-restore psql -U asmita -d asmita`): sentinel
   present (`count=1`), too-late row absent (`count=0`), `directory.schema_migrations.version`
   equals the pre-backup version.
9. **Cleanup** (critic m2) — in a `trap` so it always runs: `docker rm -f asmita-drill-restore`,
   `docker volume rm asmita-dev_drill-data`, and **`DELETE FROM directory.users WHERE id IN
   (<sentinel>,<too-late>)`** on the live server (idempotent).
10. **Report**: print `RPO_SECONDS=<n>` and `RTO_SECONDS=<n>` (the *recorded* M1.8 numbers) and exit
    0 only if step 8's assertions pass.

Options considered:
- **A (recommended): full PITR drill to an LSN target** as above — proves *recovery*, not just artifact
  integrity (research §3: verification ≠ rehearsal).
- **B: base backup + `pg_verifybackup` only** — cheaper but proves nothing about restoreability;
  rejected as the sole proof (kept as step 2 sub-check).
- **C: fold it into `make test-integration`** — rejected: nested Postgres + a Compose-only archive
  config makes CI heavy and couples CI to Docker-in-Docker; the drill is a local, recorded proof.

### 3.5 CI integration test — `cmd/asmita/backup_integration_test.go`

Portable (works on the CI service container; needs no archive config): `//go:build integration`,
reusing the `adminEnv` DSN convention. **No superuser fallback** (critic M4 — `DATABASE_URL` is the
superuser, which bypasses RLS and would make the guard vacuous). Two tests:

- `TestRLSDumpGuard`: open the request-path pool with `tenancy.NewTenantPool(os.Getenv(
  "TENANT_DATABASE_URL"))` (pins `SET ROLE tenant_app`; `libs/tenancy/tenancy.go:53`), run
  `SET row_security = off; SELECT id FROM directory.users` ⇒ **error `42501`** with the RLS message;
  then the same via `tenancy.NewSystemPool(os.Getenv("SYSTEM_DATABASE_URL"))` (pins `system_batch`,
  `tenancy.go:60`) ⇒ **succeeds**. This is the exact `pg_dump` failure mode, made CI-portable. If
  `TENANT_DATABASE_URL` is unset the test **skips** (never falls back to the superuser).
- `TestLogicalDumpRoundTrip` *(optional, skip if `pg_dump` absent)*: run `pg_dump` as `system_login`
  (from `SYSTEM_DATABASE_URL`) against the directory schema; **restore with the owner/superuser
  connection (`DATABASE_URL`)** into a scratch schema in the same DB (critic M5 —
  `system_batch` holds `ALL` on the directory tables but **no `CREATE`** on the database, so the
  restore principal must be the owner), assert a seeded row round-trips, then `DROP SCHEMA` in a
  `defer`. Uses `os/exec`; `t.Skip` when `pg_dump` is not on `PATH` (keeps the suite hermetic).

`system_batch` must own `USAGE` on `directory` and `SELECT` on its tables (already granted, `009:120`),
so no migration is needed; the `directory.schema_migrations` read in the drill (§3.4 step 8) uses the
same `system_batch` grant — verify it in the drill, not in CI.

### 3.6 Data flow

No production Go changes: config (Compose) + a shell drill + a read-only integration test + docs. The
only "data" written is the drill's synthetic sentinel rows, cleaned up by the drill.

---

## 4. Test plan (every assertion enumerated)

### 4.1 Drill (`make backup-rehearse`, `scripts/backup-drill.sh`)
1. `pg_basebackup` completes (after `/base` reset); **`pg_verifybackup -n /base` exits 0** (artifact
   integrity).
2. WAL archiving advances: `pg_stat_archiver.last_archived_lsn` reaches the switch LSN within the cap,
   **and `pg_stat_archiver.failed_count = 0`** (critic m3 — catches an unwritable archive dir).
3. **RPO**: measured unarchived-window ≤ `WAL_ARCHIVE_TIMEOUT` + slack; printed as `RPO_SECONDS`.
4. Restore to `TARGET_LSN` promotes (`pg_is_in_recovery()=false`).
5. **Sentinel present**: `SELECT count(*) FROM directory.users WHERE id=<sentinel>` = 1.
6. **PITR precision**: `SELECT count(*) ... WHERE id=<too-late>` = 0 (post-target write excluded).
7. **Schema version**: restored `directory.schema_migrations.version` equals the pre-backup version.
8. **RTO**: printed as `RTO_SECONDS`; exit 0 only if 5–7 pass.
9. **Cleanup**: after the drill, both synthetic row ids are `count=0` on the **live** server
   (critic m2 — a crashed run must not leak rows), and `asmita-drill-restore` + `drill-data` are gone.

### 4.2 Integration (`make test-integration`, CI)
9. `TestRLSDumpGuard`: `tenant_app` + `row_security=off` ⇒ `42501`; `system_batch` ⇒ OK.
10. `TestLogicalDumpRoundTrip`: dump as `system_login` → restore → seeded row present (skip if no
    `pg_dump`).

### 4.3 Regression (unchanged suites must stay green)
11. `make check` (fmt/build/vet/lint/boundary/unit) and `make test-integration` (M1.1–M1.7 suites)
    remain green with archiving enabled.

Verification commands (recorded in §10):
```
make check
make dev
make test-integration
make backup-rehearse
```

---

## 5. Same-change docs
- `docs/operations/backup-restore.md` (new): effective dev config, RPO/RTO defs + measured baseline,
  retention (`retention + 1`; WAL retained ≥ oldest base; never expire WAL the base needs), the restore
  procedure, and the drill. Production encryption/offsite is recorded as a **M6.2 decision**, not
  prescribed (critic m5).
- `modules/directory/README.md`: backup posture; `system_batch` is the backup principal; pointer to
  the runbook.
- `docs/STRUCTURE.md`: register `WAL_ARCHIVE_TIMEOUT` (and any `BACKUP_DIR`) in the env inventory;
  note `docs/operations/` now exists.
- `MILESTONES.md` 1.8 tick (at verification); GH #77 close.

---

## 6. Rollback
- Config: revert the Compose `command:`/volumes; archiving off (a plain restart); volumes are dev-only.
- Scripts/tests/docs: delete the new files. No production logic, no migration → nothing irreversible.
- The drill writes only synthetic rows in a throwaway/its own DB; cleanup is idempotent.

---

## 7. Open questions (user decisions; each with a recommended answer + evidence)

| Q | Question | Recommendation | Evidence |
| --- | --- | --- | --- |
| 1 | Backup engine for M1.8: native, WAL-G, pgBackRest? | **A — native** (`pg_basebackup`+`archive_command`): smallest surface, zero dep; tool adoption deferred to M6.2 | research root §Comparative Analysis; STRUCTURE §5 small-libs |
| 2 | Posture: physical only, or physical **and** logical now? | **physical now + prove the logical role contract**; full logical job deferred to M4/M6 | `logical-vs-physical-rls.md` (two-tier) |
| 3 | Archive target in dev: named volumes vs bind dir? | **named volumes + a one-shot `volumes-init` service** (chowns them to `postgres` before start) — avoids the uid/host-permission pitfalls; prod = object storage (runbook) | research pitfalls; critic B1 |
| 4 | Rehearsal depth: full PITR drill vs verify-only vs in CI? | **full PITR drill to an LSN target, local & recorded** (`make backup-rehearse`) | research §3 (verification ≠ rehearsal) |
| 5 | CI: portable RLS test only, or also run the drill in CI? | **portable RLS test in CI**; drill is a recorded local proof (CI runs a service container, not Compose) | `.github/workflows/ci.yml:11-24` |
| 6 | RPO lever: `archive_timeout` value? | **60s** (bounds RPO ≤ ~1 min; "a minute or so … reasonable") | research §2; PG docs `archive_timeout` |
| 7 | Recovery target: LSN vs timestamp? | **LSN** (`recovery_target_lsn`) — exact, timezone-free | research pitfalls (`recovery_target_time` TZ) |
| 8 | New `docs/operations/` now, or defer? | **create now** — M1.8 is the first runbook task; STRUCTURE lists it | `docs/STRUCTURE.md:43` |

### 7.1 User decisions (recorded)

| Date | Question | User answer | Resulting change |
| --- | --- | --- | --- |
| 2026-10-14 | Is M1.8 (backup + PITR) the right priority, or an infra concern? | **Infra/ops concern; move it to a later milestone, not part of the initial scope** | M1.8 deferred out of Part 2 into **Part 7 (M6.2)**; Part 2 closes at M1.1–M1.7; `MILESTONES.md` updated (1.8 `[-]`, M6.2 absorbs the baseline); design Status → **DEFERRED**. Q1–Q8 remain the recorded option set for M6.2. |

---

## 8. Self-grill (design-grill 1–17)

1. **Restatement**: §3 sets the engine (native), the Compose WAL config + helper, the exact LSN-based
   PITR drill with assertions and RPO/RTO capture, the CI-portable RLS test, and the runbook; §4
   enumerates every assertion.
2. **Preconditions**: roles/DSNs, the Compose file, `Makefile`, CI, the `adminEnv` harness, and the
   PG16 native constraints were read (citations §0).
3. **Options**: §3.1 engine A/B/C; §3.4 drill depth A/B/C; §7 Q1–Q8 each recommendation-backed.
4. **Failure modes**: archive_command failure ⇒ WAL fills `pg_wal` (monitored via `pg_stat_archiver`;
   runbook); missing grant ⇒ `42501` (tested); wrong target ⇒ recovery stops early (LSN avoids this).
5. **Invariants**: backup uses `system_batch` (never the tenant context); no secret in repo; no schema
   change; request path untouched.
6. **Extension filter (design-grill §0b)**: **sealed** — backup is not a seam; no second consumer, no
   interface added. The `spi.Publisher`/`Check` seams are untouched.
7. **Concurrency**: the drill is single-writer; archiving is Postgres-owned; no new concurrency in app.
8. **Security**: `system_batch` only; env-only secrets; production encryption/offsite in the runbook;
   no PII in the artifact.
9. **Data ownership**: cluster-level over the `directory` store; no cross-module access, no audit read.
10. **Events**: none.
11. **Deps**: none new (native tools + shell) — satisfies small-libs.
12. **Testability**: §4 enumerated; drill assertions + CI test; commands listed.
13. **Docs**: §5.
14. **Rollback**: §6.
15. **Boundary**: the integration test lives in `cmd/asmita` (composition root); the drill is a shell
    script; no module-boundary change.
16. **Verification**: `make check` + `make test-integration` + `make backup-rehearse`; §10 records them.
17. **Open questions**: §7 (8 items), all recommendation-backed; Q1/Q4 carry three options.

Self-grill corrections applied: (a) moved the archive-config assertion out of CI into the Compose drill
(§0.4/§3.5) after noticing CI's service container cannot set `-c` args; (b) made the drill target an
**LSN** (not a timestamp) to sidestep the documented TZ pitfall; (c) chose named volumes over bind
mounts for the uid/permission pitfall; (d) scoped logical dump to a **role-contract test**, not a full
job, to respect minimal code; (e) added `pg_verifybackup` as step 1 (artifact integrity) *plus* the
restore (rehearsal) so §3 is explicitly both.

---

## 9. Independent critic (design-critic)

**Verdict: REWORK** (round 2, generator ≠ evaluator). The mechanism (native `pg_basebackup` +
`archive_command` + an LSN-targeted PITR drill) was judged sound and the doc thorough, but as first
drafted the drill **could not execute** and the helper could **silently corrupt** WAL. Thirteen
improvised points + 3 execution blockers. Findings and disposition:

| # | Sev | Finding (quote-backed) | Disposition |
| --- | --- | --- | --- |
| B1 | blocker | `archive_command` runs as `postgres` (999) but fresh named volumes are `root:root` → every archive fails; WAL fills `pg_wal` (§3.3 original) | **fixed** — one-shot `volumes-init` service chowns both volumes to `postgres` (§3.3) |
| B2 | blocker | restore container used unprefixed `wal-archive` + undefined `<restore>` (§3.4 original) | **fixed** — prefixed `asmita-dev_*` names, explicit `drill-data` scratch volume + prep container (§3.4 steps 6–7, §0.12) |
| B3 | blocker | drill `psql`/`pg_basebackup` ran as `root` → `FATAL: role "root" does not exist` | **fixed** — every command passes `-U asmita` (§0.10, §3.4) |
| M1 | major | helper `test -f` guard accepts a **partial** archive (PG requires non-zero on differing pre-existing file) | **fixed** — atomic `cp`→`tmp`→`fsync`→`mv` (§3.3) |
| M2 | major | `pg_verifybackup /base` fails on a `-X none` backup without `-n` | **fixed** — `pg_verifybackup -n` (§3.4 step 2, §4.1.1) |
| M3 | major | drill not re-runnable — `/base` never cleared | **fixed** — reset `/base` first (§3.4 step 1) |
| M4 | major | CI RLS test fell back to the superuser DSN → vacuous | **fixed** — `tenancy.NewTenantPool` only, skip if unset, no superuser fallback (§3.5) |
| M5 | major | logical restore principal unstated; `system_batch` lacks `CREATE` | **fixed** — restore via owner/superuser `DATABASE_URL` into a scratch schema, dropped in `defer` (§3.5) |
| m1 | minor | RTO T0/T1 undefined; sentinel INSERT columns unspecified | **fixed** — T0/T1 defined; exact 5-column INSERT from `000002` (§3.4 steps 3, 6, 7) |
| m2 | minor | synthetic rows not asserted-deleted | **fixed** — `trap` cleanup + assertion (§3.4 step 9, §4.1.9) |
| m3 | minor | archive failure not asserted | **fixed** — `failed_count = 0` assertion (§4.1.2) |
| m4 | minor | helper exec bit; `schema_migrations` read principal | **fixed** — invoke via `/bin/sh`; read uses `system_batch` grant (§3.3, §3.5) |
| m5 | minor | runbook scope crept into M6.2 (prescribing prod encryption/offsite) | **fixed** — runbook records dev config + M6.2 as a *decision*, not a posture (§1.1, §1.2, §5) |

Verified-true by the critic: dated research present; M1.8/#77 tie; `wal_level`/`max_wal_senders`
defaults + `archive_mode` off by default; `directory.schema_migrations(version,dirty)` is real;
Compose list-form `command:` preserves the argument; extension surface correctly sealed.

**Re-grill scope:** the changed parts (§3.3, §3.4, §3.5, §4, §7-Q3) only. The engine decision (Q1,
native) and the LSN-target choice (Q7) are unchanged and were not challenged.

---

## 10. Verify record

*(Filled at implementation: `make check`, `make test-integration`, `make backup-rehearse` results +
exit status, and the **recorded RPO/RTO seconds**.)*

---

## 11. File manifest (planned)

**New**
- `scripts/backup-drill.sh` (`make backup-rehearse` proof)
- `deployments/compose/archive-wal.sh` (`archive_command` helper)
- `cmd/asmita/backup_integration_test.go` (RLS dump guard + optional logical round-trip)
- `docs/operations/backup-restore.md` (runbook)

**Modified**
- `deployments/compose/compose.yaml` (postgres `command:`, `wal-archive`/`base-backup` volumes, script mount)
- `Makefile` (`backup-rehearse` target)
- `docs/STRUCTURE.md` (env inventory: `WAL_ARCHIVE_TIMEOUT`; `docs/operations/` noted)
- `modules/directory/README.md` (backup posture / `system_batch` role)
- `MILESTONES.md` (1.8 tick at verification)
