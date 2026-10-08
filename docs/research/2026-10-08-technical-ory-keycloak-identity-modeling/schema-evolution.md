# ORY Kratos vs Keycloak — attribute modeling, schema evolution, email uniqueness, deletion, and history

**Axis of:** schema-evolution-and-patterns
**Research date:** 2026-10-08
**Access date for all citations:** 2026-10-08

**Source tiers used:** *Primary* — upstream source code (shallow clones of `github.com/ory/kratos` and
`github.com/keycloak/keycloak` at HEAD, both inspected in a temp dir this date) and official product docs
(`ory.com`, `keycloak.org`). *Established* — well-known secondary references (not needed for any load-bearing
claim below). *Low* — forums/blogs (not used). Every citation below carries path-or-URL, tier, and confidence
(H/M/L). Claims marked ⚠ are **conflicts with the task brief's premises** — the code said otherwise.

This note feeds design `docs/designs/M1-identity-directory/009-directory-data-model.md` open questions Q1–Q3
(email reuse after tombstone, status set, app-maintained `updated_at`) and the `memberships.status` model.

---

## 1. How each product models identity attributes — and where the "schema" actually lives

**Kratos keeps the logical schema outside the database entirely.** An identity is a row in `identities`
carrying `traits` as opaque `jsonb`, plus a `schema_id` foreign pointer; the base DDL has no columns for any
individual trait and no index or unique constraint over `traits`
([ory/kratos `persistence/sql/migrations/sql/20191100000001000000_identities.postgres.up.sql`](https://github.com/ory/kratos),
Primary, H). The schema document itself is registered in configuration as a list of `{id, url}` pairs, and the
`schema_url` an identity reports is **derived at read time** from that config, never stored
(`persistence/sql/identity/persister_identity.go:1326` and `:2103`, Primary, H). Alongside traits sit two
application-owned `jsonb` bags, `metadata_public` and `metadata_admin`, which Ory documents as the place for
data that must not be user-editable or user-visible
([ory.com/docs/kratos/concepts/identity-user-model](https://www.ory.com/docs/kratos/concepts/identity-user-model),
Primary, H). The practical consequence: **adding an attribute to a Kratos identity is a config/schema change, not
a DDL change** — no `ALTER TABLE`, no backfill column, no online migration of the physical table.

**Keycloak stores attributes as rows, but its schema lives in realm configuration.** User attributes are EAV
rows in `USER_ATTRIBUTE` — `NAME VARCHAR(255) NOT NULL`, `VALUE VARCHAR(255)`, `USER_ID` FK, primary key
`(NAME, USER_ID)`
([keycloak/keycloak `model/jpa/src/main/resources/META-INF/jpa-changelog-1.0.0.Final.xml:285+`](https://github.com/keycloak/keycloak),
Primary, H) — with the identical pattern for groups in `GROUP_ATTRIBUTE`
(`jpa-changelog-1.7.0.xml:38+`, Primary, H). Two hard facts follow: a value is capped at 255 characters at the
DB level, and one user can hold only one row per attribute name (the composite PK), i.e. multi-valued
attributes need repeated names only if the PK is relaxed (it is not). ⚠ **The "Keycloak has no schema" framing
in the task brief is wrong in the current product.** Since declarative user profile, Keycloak's admin guide
says plainly that "a user profile defines a well-defined schema for representing user attributes" and that
admins can "define a schema for user attributes", with per-attribute requiredness, view/edit permissions, and
validators, all expressed as JSON under Realm Settings → User Profile
([keycloak.org docs `server_admin/topics/users/user-profile.adoc:1-40`](https://www.keycloak.org/docs/latest/server_admin/),
Primary, H). The same page defines *managed* vs *unmanaged* attributes: by default "the server ignores any
other attribute not explicitly defined there" (`user-profile.adoc:76-110`, Primary, H). So the accurate contrast
is not *schema vs no schema* but **schema-in-config + fixed 255-char EAV storage (Keycloak) vs schema-in-config
+ schemaless `jsonb` storage (Kratos)**. Keycloak's physical storage is the less flexible of the two; Kratos's
is the more flexible of the two; both validate at write time from configuration.

## 2. How the schema evolves — logical versioning and physical migrations

**Kratos versions the logical schema by config id and leaves old identities alone.** Ory's own best-practices
page prescribes exactly this: "use versioning to keep track of changes to your identity schema … add another
version of the schema to the configuration and change the `default_schema_id`"; after the switch, "existing
identities work as expected and continue to use the `user_v0` identity schema. All newly created identities will
use `user_v1`"; and when ready, "use the REST API to list all identities using the old version and perform the
required data transformations"
([ory.com/docs/kratos/manage-identities/best-practices#updating-identity-schemas](https://www.ory.com/docs/kratos/manage-identities/best-practices),
Primary, H). Ory Network goes further and declares schemas **immutable**: "Identity schemas are immutable to
prevent inconsistencies in the data. This means, that you cannot update an existing schema" — you clone it as a
template into a new one
([ory.com/docs/identities/model/manage-identity-schema](https://www.ory.com/docs/identities/model/manage-identity-schema),
Primary, H). Row-level migration is then a per-identity JSON-Patch on `/schema_id` plus trait edits (same page,
Primary, H). This is **append-only, two-version-coexistence** evolution: no destructive in-place schema edit, no
automatic data rewrite, migration is an explicit application-level batch job.

**Keycloak's logical schema evolves the same way (edit the realm's user-profile JSON), but its physical schema
evolves through Liquibase changesets that are forward-only.** The upstream procedure is one changelog file per
release (`jpa-changelog-<version>.xml`), a single changeset whose `id` is the next version and `author` is
`keycloak`, all registered in `jpa-changelog-master.xml`
([keycloak/keycloak `docs/updating/database-schema.md`](https://github.com/keycloak/keycloak/blob/main/docs/updating-database-schema.md),
Primary, H). There are no `down` changesets anywhere in `model/jpa/src/main/resources/META-INF/` — rollback is
restore-from-backup, not `Liquibase.rollback` (verified by absence of `*/down*` changelog files, Primary, H).
Existing data is migrated inside the same changeset with `addColumn`/`update`/`dropColumn` steps guarded by
`preConditions` such as `columnExists` (e.g. `jpa-changelog-26.6.0.xml:103`, Primary, H).

**⚠ Re-run and drift detection: the two products are further apart than the brief assumed.** Kratos's runner
(`oryx/popx/migrator.go`, Primary, H) is *version-row based only*: it creates the migration table idempotently,
`SELECT`s already-applied versions and skips them, takes a lock around the run, and offers `up` / `down` /
`status` (`kratos migrate sql …`, `cmd/migrate/sql.go`, Primary, H). **There is no content checksum and no
schema-drift/bouncer check in Kratos** — a repo-wide grep for `checksum|bouncer|schema drift|dirty` over Go and
Markdown returns only an unrelated `configx` `DirtyPatch` (⚠ contradicts the brief, Primary, H). A hand-edited
migration file that keeps its version number is silently never re-applied; the only guard the runner has left is
the loud failure mode: "YOUR DATABASE MAY BE IN AN INCONSISTENT STATE! MANUAL INTERVENTION REQUIRED!"
(`oryx/popx/migrator.go`, Primary, H). What Kratos *does* have is a real up→down→up exercise: the migration test
suite re-runs every migration pair on Postgres, SQLite, MySQL, and Cockroach
(`persistence/sql/migratest/migration_test.go`, Primary, H), and the tree carries ~1,880 `.up.sql` and ~1,860
`.down.sql` files across dialect variants and a `legacy/` set (counted this date, Primary, H). Keycloak's
Liquibase, by contrast, records a **checksum per changeset in `DATABASECHANGELOG`** (the changelogs themselves
carry `<validCheckSum>` overrides, e.g. `jpa-changelog-1.9.2.xml`, Primary, H), so an edited already-applied
changeset fails validation at next startup rather than being skipped — drift detection by construction
(confidence **M** for the exact startup-error wording: mechanism confirmed from artifacts, error text not
directly observed, Primary, M). The direction is consistent with a long-lived commercial product: forward-only,
self-verifying, no down path; Kratos optimizes for reversible dev migrations with no tamper evidence.

## 3. Email uniqueness and normalization

**Neither product enforces email uniqueness with a plain `UNIQUE (email)` column — both enforce it on derived
surfaces, and both normalize in application code.**

**Kratos** has no unique constraint anywhere on `traits`. Uniqueness rides on two side tables. Credential
identifiers (for password login the identifier *is* the email taken from traits) are unique **per network and
per credential type**: the current index is `UNIQUE (nid, identity_credential_type_id, identifier)`, created by
`persistence/sql/migrations/sql/20210817181232000005_unique_credentials.postgres.up.sql` (Primary, H). That index
is itself a small history lesson in evolution: originally `UNIQUE (identifier)` (`20191100000001000005`), then
`UNIQUE (nid, identifier)` after multi-region (`20210410175418000046`), the old one dropped
(`20210817181232000000`), then the per-type form above — each step an idempotent pair of statements (Primary, H).
Verifiable addresses are unique per network per value: `UNIQUE (nid, via, value)`
(`20210410175418000078`, originally `(via, value)` in `20191100000008000003`, Primary, H). On top of the DB
backstop sits an application pre-check: `Manager.ConflictingIdentity` fans out parallel lookups over credential
identifiers, verifiable addresses, and recovery addresses and returns the first deterministic conflict
(`identity/manager.go:201-260`, bounded by `findFirstConflict` at `:146`), called from registration
(`selfservice/flow/registration/hook.go:182,377`) and OIDC login/account-linking
(`selfservice/strategy/oidc/strategy_login.go:149`) (Primary, H). So Kratos is **hybrid: app-level conflict
lookup for a friendly error + DB unique index as the race-condition backstop.**

On normalization, Kratos is deliberately asymmetric: **traits keep the case as submitted** — the validator
comments that "Email-channel identifiers preserve case per the regression test for
https://github.com/ory/kratos/issues/3187" (`identity/validator.go:81-86`, Primary, H) — while the *side tables*
are lowercased: the admin-create handler lowercases every verifiable and recovery address value "because the
schema extension will otherwise not find them" (`identity/handler.go:826-829`, Primary, H), and a one-shot
migration lowercased all existing rows: `UPDATE identity_verifiable_addresses SET value = LOWER(value) WHERE TRUE;`
(`20220610155809000000_identity_address_casing.postgres.up.sql`, Primary, H). Phone traits, by contrast, are
actively rewritten to E.164 (`identity/validator.go` `normalizePhoneTraits`, Primary, H), and the login code
strategy lowercases its input channel value (`selfservice/strategy/code/strategy_login.go:577`, Primary, H).
Because the unique indexes live on the side tables (which are normalized) and not on `traits` (which are not),
case-insensitive uniqueness is only as good as the normalization performed before insert — a race between two
registrations differing in case can only be stopped if both writes normalized first.

**Keycloak's email uniqueness is DB-level but conditional — the brief's "application-level only" premise is
wrong.** `USER_ENTITY` carries both `EMAIL` and a shadow column `EMAIL_CONSTRAINT`, and the changelog declares
`UNIQUE (REALM_ID, EMAIL_CONSTRAINT)` (`jpa-changelog-1.0.0.Final.xml:408`, alongside `UNIQUE (REALM_ID,
USERNAME)` at `:413`, Primary, H). The trick: when a realm has duplicate emails allowed, `UserEntity.setEmail`
stores a random UUID in `EMAIL_CONSTRAINT` instead of the email, which makes the unique index inert; when
duplicates are disallowed (the default), the constraint column *is* the normalized email
(`model/jpa/.../entities/UserEntity.java:63,93,184` — default `emailConstraint = generateId()`, comment
`email == null || allowDuplicate ? generateId() : email`, Primary, H). The realm switch is
`RealmModel.isDuplicateEmailsAllowed()` (`server-spi/.../RealmModel.java:203-205`, Primary, H), and flipping it
is reconciled at runtime by `ensureEmailConstraint`, which throws `ModelDuplicateException` if two users in a
realm share an email and repairs the shadow column (`model/jpa/.../JpaUserProvider.java:1213`, Primary, H).
Application validation runs in front of it: `DuplicateEmailValidator` raises `EMAIL_EXISTS` (the registration
form maps it to a 409-style duplicate error) (`services/.../userprofile/validator/DuplicateEmailValidator.java:74,80`
and `authentication/forms/RegistrationUserCreation.java:114-118`, Primary, H), and lookup goes through
`getUserByEmail`, which queries `u.email = :email AND u.realmId = :realmId` with a lowercased parameter
(`JpaUserProvider.java:729`, Primary, H). ⚠ **Conflict flag:** Keycloak = conditional DB uniqueness + app
validators; Kratos = unconditional (per-type) DB uniqueness + app conflict lookup. Neither is app-only.

Normalization in Keycloak is consistently lowercase at the write path: `addUser` does
`entity.setUsername(username.toLowerCase())` (`JpaUserProvider.java:134`, Primary, H) and `UserAdapter.setEmail`
runs the value through `KeycloakModelUtils.toLowerCaseSafe(...)` before persisting
(`model/jpa/.../UserAdapter.java:371-376`, Primary, H). Because uniqueness is on the *constraint column* rather
than on `EMAIL`, Keycloak can (and does) display/preserve a different byte sequence than the one it dedupes on —
though in practice both are lowercased.

## 4. Deletion, suspension, tombstones, and email re-registration

**Both upstreams hard-delete; neither has a tombstone.** Kratos's `DeleteIdentity` is a straight
`DELETE FROM identities WHERE id = ? AND nid = ?`
(`persistence/sql/identity/persister_identity.go:1799`, Primary, H), and the FKs on credentials, verifiable
addresses, and recovery addresses cascade — so after deletion the email is physically gone from every unique
index and **immediately re-registrable**, with no history row left behind (Primary, H). Kratos does have a
lifecycle flag, but it is a *suspend*, not a delete: identities carry `state` (`VARCHAR(255) NOT NULL DEFAULT
'active'`, migration `20210504121624000000_add_identity_states`, plus `state_changed_at` in `…0001`) with
constants `StateActive = "active"` / `StateInactive = "inactive"`
(`identity/identity.go`, Primary, H — ⚠ the brief's `STATE_ACTIVE` / `identity_state.go` / state-machine
premises do not exist in current master; and note **there is no `CHECK` constraint on the column** — allowed
values are enforced only in Go validation, `identity/handler.go`, Primary, H). Enforcement is at the session
boundary: `Session.IsActive()` requires `s.Identity.IsActive()` (`session/session.go:316-317`), and Ory's docs
say "Inactive identities can't log into the system"
([ory.com/docs/kratos/concepts/identity-user-model](https://www.ory.com/docs/kratos/concepts/identity-user-model),
Primary, H). A suspended Kratos identity therefore keeps its email slot occupied — it is a soft *lock*, and
re-registration with that address is blocked.

Keycloak is the same shape with a boolean: delete is `JpaUserProvider.removeUser` — explicit deletes of role
mappings, group memberships, consents, and user credentials followed by `em.remove(user)`
(`model/jpa/.../JpaUserProvider.java:159-176`, Primary, H), documented for admins as "If a user is deleted, the
user profile and data is also deleted"
([keycloak.org docs `server_admin/topics/users/proc-deleting-user.adoc`](https://www.keycloak.org/docs/latest/server_admin/),
Primary, H) — again, immediate email reuse. Suspension is `ENABLED BOOLEAN NOT NULL DEFAULT false` on
`USER_ENTITY` (`jpa-changelog-1.0.0.Final.xml:303`, Primary, H) surfaced as `UserModel.isEnabled()/setEnabled`
(`server-spi/.../UserModel.java:100-102`, Primary, H); a disabled user keeps the row, keeps the email
constraint occupied, and cannot log in.

**Read-across:** the partial-unique-index idea in 009 (`UNIQUE (tenant_id, email) WHERE status <> 'deleted'`,
009 §3) has *no direct precedent* in either product — both would answer the "reuse after delete" question with
"trivially yes, because delete means the row is gone." The closest upstream mechanism to 009's design is
Keycloak's `EMAIL_CONSTRAINT` shadow column: a **DB-level uniqueness key whose value the application swaps to
disable deduplication**, which is the same trick as a partial index predicate, just expressed as data instead of
`WHERE`. 009's design is strictly better-shaped (one index, no shadow column, no repair routine like
`ensureEmailConstraint`). Meanwhile Kratos's *suspend* state is the direct analog of 009's `disabled`, and its
behavior — suspended identity keeps its email, blocks re-registration — is exactly what a
`WHERE status <> 'deleted'` predicate gives 009 while `disabled` rows still occupy the address.

## 5. Events and history for directory entities

**Neither product has an outbox, an event table for entity changes, or any version history for directory rows.**
Kratos emits no durable domain events at all: a repo-wide grep for `outbox` finds nothing, there is no `events`
table among its migrations (only courier messages), and the `x/events` package's `NewIdentityDeleted` /
`NewIdentityUpdated` produce **OpenTelemetry span events**, i.e. trace annotations, not stored records
(`x/events/*.go`, Primary, H). A DELETE or PATCH on an identity overwrites or removes the row; the previous
traits value exists nowhere afterwards. Kratos also has **no audit table** in its migrations (grep for `audit`
over `*.up.sql` returns nothing, Primary, H), and `updated_at` is stamped by application code on write
(`persistence/sql/identity/persister_identity.go:1684`, Primary, H) — there are no `CREATE TRIGGER` statements
anywhere in its migration tree (Primary, H).

Keycloak records **operational events, not entity history.** Login/auth events land in `EVENT_ENTITY` (created
in `jpa-changelog-1.0.0.Final.xml:110`, indexed by `IDX_EVENT_TIME` and later `IDX_EVENT_ENTITY_USER_ID_TYPE`,
Primary, H) and admin actions in the admin-event tables, both written by `events/jpa/JpaEventStoreProvider`
(Primary, H). The admin guide describes it as auditing REST invocations: "The Admin Console performs
administrative actions by invoking the {project_name} REST interface and {project_name} audits these REST
invocations", with an **Include representation** switch that stores the JSON body of the change, a
`--spi-events-store--jpa--max-field-length` cap on that body, and a manual "Clear admin events" button
([keycloak.org docs `server_admin/topics/events/admin.adoc`](https://www.keycloak.org/docs/latest/server_admin/),
Primary, H). This is opt-in telemetry with operator-managed retention — not an append-only audit trail (an
operator can clear it), not transactional (there is no outbox; the event store is a synchronous side effect of
the request), and not a change history for attributes: editing a `USER_ATTRIBUTE` value overwrites the row.
Group/user membership is even thinner — `USER_GROUP_MEMBERSHIP` is a two-column table with primary key
`(GROUP_ID, USER_ID)` (`jpa-changelog-1.7.0.xml:50-57,86`, Primary, H), so a pair can have exactly one row:
leaving a group deletes it, and re-joining produces no trace of the earlier membership.

One useful detail for 009 §8 Q3: Keycloak's `USER_ENTITY` historically persisted only `CREATED_TIMESTAMP`
(`UserEntity.java:78`); the app-maintained `LAST_MODIFIED_TIMESTAMP` column exists only since the **26.6.0**
changelog (`jpa-changelog-26.6.0.xml:103-119`, guarded by `columnExists`, Primary, H), and it is written by
application code at create/update time (`JpaUserProvider.java:131-132`, `UserAdapter.java:128-129`,
`JpaRealmProvider.java:896` for groups, Primary, H) — no trigger, exactly the pattern 009 proposes.

## 6. Read-across to 009's open questions

**Q1 — email reuse after tombstone (`WHERE status <> 'deleted'`).** Neither upstream answers this, because both
hard-delete. Kratos's suspend state shows the *other* half of 009's predicate: `inactive` keeps the email
occupied and blocks re-registration, which is what 009 gets for `status = 'disabled'` by accident of the partial
predicate — worth stating explicitly in the design so the behavior is chosen, not stumbled into. Keycloak's
`EMAIL_CONSTRAINT` swap is prior art for "application decides whether the DB enforces dedupe for this row", with
the caveat that it needed a repair function (`ensureEmailConstraint`, §3) — evidence that data-encoded
predicates need a reconciliation path, which 009's static partial index does not (the predicate is evaluated by
the index itself, so no repair job exists to forget). Recommended answer in 009 (reuse = yes) is consistent with
both products' observable behavior after delete; nothing upstream argues for the "no" branch.

**Q2 — status set `active / disabled / deleted` for users, `active / deleted` for groups, `active / revoked`
for memberships.** Both upstreams are *less* expressive: Kratos has two states with **no DB CHECK**
(`20210504121624000000`, §4), Keycloak has one boolean plus physical deletion (§4), and Keycloak's
`USER_GROUP_MEMBERSHIP` has no status at all (§5). 009's CHECK sets are therefore already ahead of both; the
only upstream lesson that matters is Kratos's omission — a `VARCHAR` state column with app-only validation
means an out-of-band write can persist an illegal value with nothing to stop it. 009's `CHECK (status IN (…))`
closes that hole, and extending the set (e.g. M2's `suspended`) is a `DROP`+`CREATE OR REPLACE` of the CHECK,
idempotent under STRUCTURE rule 11 — cheaper than Keycloak's path of adding whole columns via changeset (§2).
`memberships.status active/revoked` + partial unique `(tenant_id, user_id, group_id) WHERE status = 'active'`
is a deliberate upgrade over Keycloak's delete-on-leave PK: it keeps re-join history, which
`USER_GROUP_MEMBERSHIP` provably cannot (§5).

**Q3 — app-maintained `updated_at`.** Directly corroborated twice: Kratos stamps it in the persister with no
triggers anywhere in ~1,880 up-migrations (§5), and Keycloak's recently added `LAST_MODIFIED_TIMESTAMP` is
written from Java, also with no trigger (§5). Neither product relies on a DB trigger for this, so 009's "app
maintains it, write path is the only writer" has both upstreams as precedent.

**Email normalization and uniqueness shape (009 §3, §4 rows).** 009's "app normalizes (lower+trim) at write" +
`UNIQUE (tenant_id, email)` is the same hybrid both products use — app normalization in front, DB unique as
race backstop — with the improvement that the uniqueness key is on the *normalized column itself* rather than
on a side table (Kratos, §3) or a shadow constraint column (Keycloak, §3). Two follow-throughs the upstreams
make visible: (a) normalization must happen **before** the racing insert on every write path, otherwise the
unique index dedupes on raw bytes (Kratos's traits-vs-side-table split is exactly this trap); and (b) since
Postgres unique indexes use collation-sensitive comparison, `lower(email)` normalization in the app plus a
plain `UNIQUE (tenant_id, email)` is coherent only while every writer normalizes — a `UNIQUE (tenant_id,
lower(email))`-style expression index would make the DB the single source of case-folding truth if 009 ever
widens the write surface (multiple writers, bulk import via `system_batch`).

**Events/history (§5).** 009's model — in-tx audit row + outbox with `Nats-Msg-Id = event_id`, reserved
`iam.v1.user/group/membership.*` subjects, memberships as immutable history — exceeds both upstreams on every
axis: neither has transactional outbox delivery, neither keeps append-only audit (Keycloak's admin-event store
is opt-in, synchronous, and operator-clearable), and neither versions entity rows. There is no upstream
convention to conform to here; the design stands on STRUCTURE §7/D006 instead.

---

### Open items for the user (not resolved by upstream evidence)

- Q1's "no" branch (hard block even for `deleted`) has no upstream precedent either — both products would
  reuse the mailbox after delete; the question is purely product policy, not technical risk.
- 009 §3 leaves `users.email` nullability implicit in the row definition; Keycloak's `EMAIL` column is nullable
  (`jpa-changelog-1.0.0.Final.xml:296`, no `nullable="false"`), Kratos's is schema-defined and often optional —
  neither forces NOT NULL, so 009 should pin it deliberately rather than by inheritance.
