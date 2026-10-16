## RPO/RTO, Rehearsal/Verification, Retention, Encryption

_Research axis for: PostgreSQL backup + PITR for a small self-hosted, multi-tenant IAM platform (Go, Postgres 16, Docker)._
_Researcher: opencode deep-research (researcher.md protocol). Access date: 2026-10-14._

This section covers five tightly coupled decisions an operator of a small self-hosted PostgreSQL 16
IAM store must make together, because they trade against each other: the recovery objectives (RPO/RTO),
how restores are **proved** rather than assumed, how much backup/WAL history is kept, how the backup
material is encrypted, and where it is stored off-host. It is written against Asmita's concrete
context — a pooled, tenant-isolated `directory` schema (RLS, `tenant_id`) on single-node Postgres 16,
with an open milestone (**M1.8**) for "Backup + PITR continuity for the directory store" and a later
assurance milestone (**M6.2**) that names a headline target of **RPO ≤ 5 min / RTO ≤ 30 min**. The
central finding of this axis is that those headline numbers are achievable on a single Postgres node,
but only by combining continuous WAL archiving with a **tested** restore path — base backups or
`pg_dump` alone cannot meet them, and no target is real until a timed drill has measured it.

**Tier legend** (consistent with the sibling sections): Primary = official documentation (PostgreSQL,
pgBackRest, WAL-G, NIST, cloud provider SLA terms). Established = vendor/product guidance and
conference material with an editorial or program-committee process. Low = individual/company blogs —
flagged where used.

---

### 1. RPO and RTO: definitions, measurement, and realistic targets

The two objectives are orthogonal and must be defined separately before any tooling is chosen. NIST's
glossary of the term defines the **Recovery Point Objective (RPO)** as "the maximum amount of data that
may be lost as a result of an incident" ([NIST CSRC Glossary — RPO](https://csrc.nist.gov/glossary/term/recovery_point_objective),
accessed 2026-10-14, confidence: High, tier: Primary), i.e. how far back in time recovery lands. Its
counterpart, the **Recovery Time Objective (RTO)**, is the maximum tolerable time to restore service.
Practical guidance frames both as business decisions rather than infrastructure defaults: workloads
are commonly tiered, with Tier 1 wanting "RPO in minutes, RTO in minutes", Tier 2 "RPO in tens of
minutes, RTO in under an hour", and Tier 3 accepting "relaxed targets, lower cost profile"
([Vela — PostgreSQL Disaster Recovery Guide](https://vela.run/articles/postgresql-disaster-recovery-guide-rpo-rto-pitr-restore-testing)
(accessed 2026-10-14, confidence: Medium, tier: Established)). For an identity provider this mapping
matters because the directory is a Tier 1 dependency for every login: losing even a few minutes of
user/credential/group changes is a visible data-loss event, so Asmita's instinct to put the directory
store at the tight end of the scale (minutes, not hours) is consistent with how the guidance tiers
work.

The most directly useful artifact found for choosing an architecture is a USENIX SREcon Americas talk
that maps recovery objectives onto a **layered HA model for PostgreSQL "on a budget"** — structured,
incremental assurance levels, each with a characteristic RPO/RTO:

| Layer | Mechanism | RPO | RTO |
| --- | --- | --- | --- |
| L0 | Single node, no offsite | undefined | hours+ |
| L1 | Offsite backups (periodic dumps/base backups) | hours | hours |
| L2 | WAL archiving + PITR | minutes | hours |
| L3 | Hot standby, async streaming replication | seconds | seconds |
| L4 | Synchronous replication | zero | seconds |
| L5 | Cross-region warm standby | minutes | minutes |

([SREcon26 Americas — "Designing Layered High-Availability Architectures for PostgreSQL on a Budget"](https://www.usenix.org/system/files/sre26amer_slides_shahid.pdf)
(accessed 2026-10-14, confidence: Medium, tier: Established) — figures read from the talk's model
slide; the PDF itself could not be parsed and these values are derived from the indexed slide content,
so treat the exact cells as indicative rather than quoted). Two conclusions follow from this table.
First, the "RPO ≤ 5 min" half of Asmita's target is reachable at **L2** (WAL archiving + PITR) without
paying for replication — the RPO is bounded by archiving, not by the base-backup cadence. Second, the
"RTO ≤ 30 min" half is *not* implied by L2, which the table places at "hours"; hitting a sub-30-minute
RTO requires either a warm standby or, more cheaply for a small deployment, a rehearsed and automated
single-node PITR runbook whose restore time has actually been measured (see §2–3). This is the single
most important architectural nuance in this axis: **PITR fixes RPO cheaply and RTO only if you have
practised it.**

Vendor best-practice material corroborates the RPO half from the opposite direction: a **zero** RPO
"requires synchronous replication" because any archiving or async-replication path is inherently
asynchronous, while non-zero RPO can be met with archiving plus monitoring of replication/archive lag
([pgBackRest — Backup Best Practices, PGConf Asia 2020](https://postgresconf.org/system/events/document/000/001/646/BackupBestPractices-PGConfAsia-2020.pdf)
(accessed 2026-10-14, confidence: Medium, tier: Established) — PDF content taken from indexed snippet).
This confirms that the honest target for a single-node Asmita deployment is a *non-zero* RPO measured
in minutes, and that "zero data loss" should not be promised unless synchronous replication is added.

### 2. What actually sets RPO and RTO on a single Postgres node

On a single node, the RPO is not the backup interval — it is governed by how quickly WAL reaches
durable storage after each transaction commits. PostgreSQL only invokes `archive_command`/
`archive_library` "for completed WAL segments", so a low-traffic identity store (which is typical —
logins and admin CRUD are bursty) can otherwise leave committed data unarchived for a long time. The
`archive_timeout` parameter exists precisely to bound this: "To limit how old unarchived data can be,
you can set `archive_timeout` to force the server to switch to a new WAL segment file periodically,"
and the docs advise that "`archive_timeout` settings of a minute or so are usually reasonable" while
warning that a very short value bloats archive storage because an early-switched segment is still
full-length ([PostgreSQL 16 — `archive_timeout`](https://postgresqlco.nf/doc/en/param/archive_timeout)
(accessed 2026-10-14, confidence: High, tier: Primary); original parameter wording in
[PostgreSQL docs — WAL runtime config](https://www.postgresql.org/docs/17/static/runtime-config-wal.html#GUC-ARCHIVE-TIMEOUT)).
The direct implication for Asmita's "RPO ≤ 5 min" target is that `archive_timeout` must be set below
the target (e.g. 60–120 s) or the advertised RPO is not actually enforced during idle periods — the
WAL ship lag, not the nightly backup, is the real RPO. For more aggressive RPO, PostgreSQL's own
guidance is to prefer streaming replication over archiving.

RTO on a single node is dominated by the restore path, and the single most important conceptual
distinction is that **logical dumps cannot do point-in-time recovery**. The continuous-archiving
documentation is explicit that `pg_dump`/`pg_dumpall` produce logical snapshots that "cannot be used
as part of a continuous-archiving solution," because the archive/recovery machinery replays physical
WAL against a physical base backup ([PostgreSQL 16 — Continuous Archiving and Point-in-Time Recovery](https://www.postgresql.org/docs/16/continuous-archiving.html)
(accessed 2026-10-14, confidence: High, tier: Primary)). Therefore a `pg_dump`-only strategy pins RPO
to the dump interval (hours) and RTO to dump-reload time (which grows with directory size), and cannot
meet either of Asmita's headline numbers. The base + continuous-WAL model is mandatory; the base
backup can be a physical backup taken by a tool (pgBackRest/WAL-G/Barman — "the best tool is the one
your team can operate consistently: clear retention policy, encrypted archives, monitored backup
jobs, and tested restore paths", [Vela](https://vela.run/articles/postgresql-disaster-recovery-guide-rpo-rto-pitr-restore-testing)
(accessed 2026-10-14, confidence: Medium, tier: Established)).

One correction to a common framing: the base-backup *cadence* mostly affects RTO and storage cost, not
RPO, once WAL archiving is continuous — because recovery replays archived WAL forward from the last
base backup, so a sparse base cadence lengthens restore time but does not widen the data-loss window.
This suggests the tuning lever order for Asmita is: (1) continuous WAL archiving with a bounded
`archive_timeout` to set RPO; (2) a base-backup cadence chosen for RTO and storage budget; and only
then (3) replication if the RTO target still cannot be met.

### 3. Rehearsal and verification — proving the plan works

The literature is unanimous that unimplemented/unrehearsed backups are the dominant failure mode, and
that *verification* and *rehearsal* are two distinct activities. Verification asks "is this backup
artifact structurally intact?"; rehearsal asks "can we actually restore within RTO, with real data
volume?" PostgreSQL ships a tool for the first: **`pg_verifybackup`** checks a backup against its
`backup_manifest`, performing a four-stage check (manifest parse, extra/missing file detection,
metadata comparison, checksum recomputation), supports only the plain (`-Fp`) format, and — critically
— is documented as *not* a substitute for a test restore ([PostgreSQL 16 — `pg_verifybackup`](https://www.postgresql.org/docs/16/app-pgverifybackup.html)
(accessed 2026-10-14, confidence: High, tier: Primary)). The pgBackRest documentation reinforces the
same discipline in reverse, warning pointedly around its `--exclude` option: "it is very easy to
exclude something critical that will make the backup inconsistent. Be sure to test your restores!"
([pgBackRest — Configuration Reference](https://pgbackrest.org/configuration.html)
(accessed 2026-10-14, confidence: High, tier: Primary)).

For the second activity — rehearsal — the practical cadence suggested by vendor guidance is a tiered
drill schedule: weekly "verify latest backup + WAL continuity"; monthly "full restore into isolated
environment"; quarterly a "timed DR drill against RTO target"; and re-running restore tests "after
version, storage, or topology changes" ([Vela](https://vela.run/articles/postgresql-disaster-recovery-guide-rpo-rto-pitr-restore-testing)
(accessed 2026-10-14, confidence: Medium, tier: Established)). The same source frames restore testing
as "the real SLA" and warns that "if measured RTO is higher [than promised], your current plan is
underpowered" — a reminder that Asmita's M6.2 "RPO ≤ 5 min / RTO ≤ 30 min" is a *claim to be validated
by a timed drill*, not a design attribute. The tooling is also beginning to encode these objectives as
first-class, auditable config rather than tribal knowledge: a maintained WAL-G successor advertises a
`retention-validate` command that "checks that the retention policy you run delivers the RPO and
retention window you declare, by running the real policy through the real delete handler", a
`doctor` preflight, and `WALG_RPO`/`WALG_RTO`/`WALG_RETENTION_WINDOW` environment variables "so a cron
job and a CI gate are judged against the same numbers" ([postgresql-tools/wal-g](https://github.com/postgresql-tools/wal-g)
(accessed 2026-10-14, confidence: Medium, tier: Established)). This pattern — objectives declared next
to the backup job and checked automatically — is directly transferable to Asmita: the M1.8/M6.2 targets
should live as asserted constants exercised by the CI integration test and the drill, not only as prose
in a milestone table.

A frequently-cited failure list sharpens where rehearsals should focus: "WAL gaps caused by retention
misconfiguration" (see §4), "restore scripts tied to outdated hostnames or credentials", "backups
completed but not restorable due to missing dependencies" (extensions, versions), "RTO targets based
on old data sizes", and "no isolated environment for rehearsal, forcing risky production
improvisation" ([Vela](https://vela.run/articles/postgresql-disaster-recovery-guide-rpo-rto-pitr-restore-testing)
(accessed 2026-10-14, confidence: Medium, tier: Established)). For Asmita's Docker-based dev loop this
maps naturally onto §7: the isolated restore target should be a throwaway Compose service, which makes
the monthly rehearsal nearly free.

### 4. Retention, expiry, and the WAL-gap trap

Retention is where backup tooling and disaster recovery most often diverge in practice, because a
retention policy can silently remove the WAL that a *kept* base backup needs. pgBackRest's documented
semantics are precise and worth internalising: the `repo-retention-*` options "define how long backups
will be retained" and "expiration only occurs when the count of complete backups exceeds the allowed
retention" — with `repo1-retention-full=2` in `count` mode, "there must be 3 complete backups before
the oldest will be expired"; in `time` mode the value is days; and the docs add the blunt capacity
rule "make sure you always have enough space for retention + 1 backups" ([pgBackRest — Configuration
Reference](https://pgbackrest.org/configuration.html) (accessed 2026-10-14, confidence: High, tier:
Primary)). Expiry runs automatically after a successful backup via `expire-auto` (default `y`), whose
own documentation warns that disabling it "will result in retaining all backups and archives
indefinitely" — the opposite failure of the WAL-gap one. The `repo-retention-archive` and
`repo-retention-archive-type` options are what tie WAL retention to the retained base backups, and are
the settings to get right so that every retained base backup remains recoverable.

WAL-G exposes retention as explicit delete modes: `delete retain [FULL|FIND_FULL] N`, `delete before`,
`delete everything`, and `delete target`, with "delete by default performs dry run" requiring
`--confirm` to execute, and a `--after` modifier to keep a minimum count regardless of age
([wal-g/wal-g](https://github.com/wal-g/wal-g) (accessed 2026-10-14, confidence: High, tier: Primary)).
Two concrete hazards are documented by the project itself: after a major `pg_upgrade` the timeline
resets while old backups remain, so WAL-G's default timeline/WAL-segment ordering "may not be
chronological and `retain` can remove new backups by mistake", mitigated by `--use-sentinel-time`; and
`retain 5 will fail if 5th is delta` because retention can otherwise strand the delta chain it needs
([wal-g/wal-g](https://github.com/wal-g/wal-g) (accessed 2026-10-14, confidence: High, tier: Primary)).
This is the classic "retention broke restorability" class of incident in miniature, and argues for
either keeping retention simple (counts of full backups) or using a tool that validates the window
(§3).

For a bare-archiving setup (no backup tool), PostgreSQL ships `pg_archivecleanup`, which "can be used
as an `archive_cleanup_command` to keep the archive tidy", removes "all files logically preceding the
`oldestkeptwalfile`", and — importantly for safety — is told which files are safe to remove from the
`.backup` history file ([PostgreSQL 16 — `pg_archivecleanup`](https://www.postgresql.org/docs/16/pgarchivecleanup.html)
(accessed 2026-10-14, confidence: High, tier: Primary)). Using it is a lower-level alternative to a
tool's retention engine and shifts the correctness burden onto the operator, so for a small team the
`repo-retention-*`/`delete retain` surfaces are safer defaults.

On the storage-cost side, no vendor publishes a general "N days costs X" figure (it is data- and
compression-dependent), so this axis records the qualitative levers rather than a number: retention
window in days, full-vs-differential/incremental mix, compression type (pgBackRest supports `none`/
`bz2`/`gz`/`lz4`/`zst`, [pgBackRest](https://pgbackrest.org/configuration.html) (accessed 2026-10-14,
confidence: High, tier: Primary)), and block-incremental backups. Gaps are noted at the end.

### 5. Encryption at rest and key handling

Two independent layers matter, and the important finding is that **client-side encryption is the one
that protects the backup against a compromised object store**. pgBackRest states this explicitly: it
supports `repo-cipher-type=none|aes-256-cbc` and notes "encryption is always performed client-side even
if the repository type (e.g. S3) supports encryption", with the passphrase supplied via
`repo-cipher-pass` ([pgBackRest — Configuration Reference](https://pgbackrest.org/configuration.html)
(accessed 2026-10-14, confidence: High, tier: Primary)). This means a self-hosted Asmita deployment can
trust an untrusted or shared S3-compatible bucket with the ciphertext, because the key never leaves the
backup client — provided the passphrase is handled as a secret. That "provided" is the whole risk: the
docs' config example shows the passphrase inline, so operational discipline is to inject it from the
environment/a secret file (consistent with Asmita's env-only-secrets rule) and to treat the passphrase
itself as a recovery-critical asset — losing it makes the repository unrecoverable, which is a *new*
single point of failure that must be included in the DR runbook and escrowed separately from the
backups.

WAL-G offers a broader set of key-management integrations than a static passphrase: "Encryption: AWS
KMS, Yandex Cloud KMS, OpenPGP, and libsodium" ([postgresql-tools/wal-g](https://github.com/postgresql-tools/wal-g)
(accessed 2026-10-14, confidence: Medium, tier: Established)). The KMS options centralise key custody
and rotation (useful if Asmita ever runs in a cloud), whereas passphrase/OpenPGP keep the trust anchor
on-premises (useful for the self-hosted case). At the storage layer, object stores add
server-side encryption and — more interestingly for tamper-resistance — **immutability**: AWS S3 Object
Lock provides WORM (write-once-read-many) protection so that "objects ... can't be deleted or
overwritten for a defined period of time", which the vendor positions against accidental deletion and
ransomware ([AWS — S3 Object Lock](https://aws.amazon.com/s3/features/object-lock/) (accessed
2026-10-14, confidence: Medium, tier: Established)). WAL-G exposes this directly as `S3_RETENTION_PERIOD`
(seconds) and `S3_RETENTION_MODE` (`GOVERNANCE`, where privileged users can still delete, vs
`COMPLIANCE`, which "prohibits deletion for everyone before retention period is over")
([wal-g — STORAGES.md](https://github.com/wal-g/wal-g/blob/master/docs/STORAGES.md) (accessed
2026-10-14, confidence: High, tier: Primary)). For an IAM operator this is significant: the identity
store is exactly the kind of target an attacker would encrypt-and-ransom, so an immutable, client-side-
encrypted offsite copy is the strongest cheap guarantee against both classes of loss.

### 6. Off-host / object-storage targets for a self-hosted deployment

A backup that lives only on the database host is not a disaster-recovery backup — the SREcon table's
L0 ("single node, no offsite") assigns it an *undefined* RPO and hours+ RTO precisely because the loss
of the host takes the backup with it. Both major tools are designed around S3-compatible object
storage as the offsite target: pgBackRest supports S3, S3-compatible, GCS, Azure, SFTP and local repos
via `repo-s3-*` options (endpoint, bucket, region, key/secret, SSE customer key, KMS key id)
([pgBackRest — Configuration Reference](https://pgbackrest.org/configuration.html) (accessed
2026-10-14, confidence: High, tier: Primary)), and WAL-G lists "S3, Google Cloud Storage, Azure,
Alibaba OSS, Swift, SSH, and local filesystem" ([postgresql-tools/wal-g](https://github.com/postgresql-tools/wal-g)
(accessed 2026-10-14, confidence: Medium, tier: Established)). The practical self-hosted pattern this
suggests for Asmita is MinIO (or any S3-compatible endpoint) on separate hardware/a separate failure
domain from Postgres — which keeps the deployment self-contained while still satisfying the "offsite"
characteristic that separates L1 from L0. The combination recommended by the evidence is: client-side
encryption (§5) + object-lock/immutability (§5) + a separate failure domain (§6), which together cover
host loss, credential compromise, and ransomware.

### 7. Local/dev round-trip in Docker Compose and CI

The rehearsal guarantee (§3) is only as good as its ability to run in the dev loop. PostgreSQL's own
official container makes a throwaway restore target trivial, and a widely used community image,
`Martlark/pg_dump`, packages scheduled `pg_dump` execution inside Docker — useful for the *dev/CI*
copy, though not a PITR strategy (§2) ([Martlark/pg_dump](https://github.com/Martlark/pg_dump)
(accessed 2026-10-14, confidence: Low, tier: Low) — community image, flagged). The important design
point for Asmita is narrower than any single image: the restore rehearsal should reuse the **same
embedded-migration tooling** the project already uses so that "backup then restore into a fresh
Compose service" is a single `make` target, and the migration down/up replay already required by Asmita
structural rules gives a second, independent restore-integrity signal. No source found prescribes an
exact Compose manifest for a pgBackRest/WAL-G restore; this is assembled from the tools' local-repo
support (both accept a local filesystem repo, so a Compose volume can act as the "object store" in
CI), and should be treated as an engineering task rather than a cited finding.

### 8. Framing the IAM availability SLO against provider benchmarks

The motive for a tight RPO/RTO is that identity is a shared dependency, and the market's published
availability commitments give a defensible reference band. Microsoft's Entra ID carries a **99.99%**
availability SLA (`<99.99%` triggers credits, down to full refund `<95%`), and Microsoft publishes
monthly attainment in the 99.99–99.999% range, measured not on port reachability but on whether "users
can authenticate" and tokens are issued — a user-experience metric, not a connectivity one
([Azure — SLA for Entra ID](https://www.azure.cn/en-us/support/sla/active-directory) and
[MicrosoftDocs — Entra SLA performance](https://github.com/MicrosoftDocs/entra-docs/blob/main/docs/identity/monitoring-health/reference-sla-performance.md)
(accessed 2026-10-14, confidence: High, tier: Primary)). Google sets a lower bar for its identity
products: **Identity Platform** commits to a 99.95% monthly uptime for "email and password-based
sign-ins" and JWT refresh, and **Cloud Identity** to 99.9% ([Google Cloud — Identity Platform SLA](https://cloud.google.com/identity-platform/sla)
and [Google Cloud — Cloud Identity SLA](https://cloud.google.com/terms/identity/sla) (accessed
2026-10-14, confidence: High, tier: Primary)). Azure AD B2C was raised to 99.99% for user
authentication, and WSO2's Identity Platform commits to 99.99% monthly uptime ([Microsoft — 99.99% for
Azure AD B2C](https://techcommunity.microsoft.com/blog/microsoft-entra-blog/99-99-uptime-for-azure-active-directory-b2c/2147049)
and [WSO2 — Service Uptime Policy](https://wso2.com/identity-platform/service-uptimes) (accessed
2026-10-14, confidence: High, tier: Primary)). Older/telecom-oriented providers sit lower and split the
metric: Verizon's ID SLA was **99.9%** for identity-broker authentication availability and **99.5%** for
credential issuance ([Verizon — Identity Service SLA](https://www.verizon.com/business/service_guide/reg/verizon_id_sla.pdf)
(accessed 2026-10-14, confidence: Medium, tier: Primary)).

Converting these to downtime makes the Asmita targets legible (arithmetic on the cited percentages):
99.9% ≈ 43 min/month, 99.95% ≈ 22 min/month, and 99.99% ≈ 4.3 min/month. The pattern across sources is
that serious identity providers publicly commit at **99.9–99.99%** and *measure it as successful
authentication*, not uptime of a port. The tension this exposes for Asmita is that an "RTO ≤ 30 min"
promise consumes most of a 99.9% monthly budget in a *single* disaster, before counting any ordinary
failures — so if the milestone couples a 99.9%-style availability SLO with RTO ≤ 30 min, the two
should be reconciled explicitly, or RTO quoted for the *rare* disaster separately from the routine
availability SLO. This axis offers no source that measures what a *single-node* Postgres-backed IAM
can actually sustain, so the single-node RTO must be established empirically by the §3 drill rather
than inferred from the vendor numbers.

> Conflicts noted: Published IAM availability floors disagree by a full order of magnitude — Google
> Cloud Identity 99.9%, Identity Platform 99.95%, Verizon broker 99.9%, versus Entra ID / Azure AD B2C
> / WSO2 at 99.99% ([Google Cloud Identity SLA](https://cloud.google.com/terms/identity/sla);
> [Google Cloud Identity Platform SLA](https://cloud.google.com/identity-platform/sla);
> [Azure Entra SLA](https://www.azure.cn/en-us/support/sla/active-directory);
> [WSO2](https://wso2.com/identity-platform/service-uptimes)). Likely difference: architecture and
> metric definition (multi-region active-active and user-minute success counting at the 99.99% tier vs
> simpler service-API uptime at 99.9%), not a disagreement about what is achievable. For a single-node
> self-hosted deployment, the conservative floor (99.9% ≈ 43 min/month) is the honest reference; the
> 99.99% figures are reached with redundancy Asmita does not currently have.
>
> Gaps: (a) No source found giving a **postgresql-co.nf/AWS/Google-documented storage-cost formula**
> for X days of WAL+base retention at a given database size — vendor docs give the *mechanisms*
> (retention counts/days, compression, block-incremental) but not a worked cost model, so sizing must
> be measured on Asmita's own data. (b) No primary source found that states a *measured* single-node
> PostgreSQL RTO for a small database; the SREcon L2 "hours" RTO is model-level, and the only
> prescriptive cadence (weekly/monthly/quarterly) is vendor blog guidance (Medium tier) — Asmita must
> derive its own number from a timed drill. (c) The SREcon layered-HA RPO/RTO cells are read from
> indexed slide snippets because the PDF would not parse; treat as indicative. (d) pgBackRest
> encryption uses a single symmetric passphrase (`aes-256-cbc`) with no documented built-in key
> rotation in the fetched reference; rotation strategy (and key escrow) is not covered by the sources
> reviewed here. (e) No source found prescribing a Docker Compose restore-rehearsal manifest; §7 is
> synthesis, not a cited finding.
