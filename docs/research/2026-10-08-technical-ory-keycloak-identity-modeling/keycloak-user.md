# Keycloak — user entity, attributes, credentials, uniqueness, lifecycle, migrations

- **Date**: 2026-10-08 · **Axis**: Keycloak (Ory = the other axis report) · **Feed**: M1.2 directory data model (009-directory-data-model.md, DRAFT) — schema v1 for `users`/`groups`/`memberships`, RLS, lifecycle `status`, idempotent migrations.
- **Discipline**: read-only repo + one notes file; claims carry URL + access date + confidence. Tiers: **Primary** (changelog/source/doc, High/Medium), **Established** (official docs, Medium), **Low** (inference/blog).
- **Access date for every citation**: 2026-10-08.
- **Note on file layout**: the changelogs live at `model/jpa/src/main/resources/META-INF/jpa-changelog-*.xml` (a flat `META-INF/` folder — *not* a `jpa-changelogs/` subdirectory; that 404s on GitHub). Root of everything below: `jpa-changelog-master.xml` includes every versioned file in version order.

---

## 1. `USER_ENTITY` — columns, primary key, uniqueness

**No `ID CHAR(36)`.** The base table, defined in `jpa-changelog-1.0.0.Final.xml` (changeSet id `1.0.0.Final-KEYCLOAK-5461`, author `sthorger@redhat.com`), uses `VARCHAR(36)` for every id. The DDL is *the* reference — Keycloak ships no static DDL anywhere; the schema is generated from these Liquibase files at startup. Column set at birth:

```xml
<createTable tableName="USER_ENTITY">
    <column name="ID" type="VARCHAR(36)"><constraints nullable="false"/></column>
    <column name="EMAIL" type="VARCHAR(255)"/>
    <column name="EMAIL_CONSTRAINT" type="VARCHAR(255)"/>
    <column name="EMAIL_VERIFIED" type="BOOLEAN" defaultValueBoolean="false"><constraints nullable="false"/></column>
    <column name="ENABLED" type="BOOLEAN" defaultValueBoolean="false"><constraints nullable="false"/></column>
    <column name="FEDERATION_LINK" type="VARCHAR(255)"/>
    <column name="FIRST_NAME" type="VARCHAR(255)"/>
    <column name="LAST_NAME" type="VARCHAR(255)"/>
    <column name="REALM_ID" type="VARCHAR(255)"/>
    <column name="TOTP" type="BOOLEAN" defaultValueBoolean="false"><constraints nullable="false"/></column>
    <column name="USERNAME" type="VARCHAR(255)"/>
</createTable>
```

Constraints in the same changeSet: PK `CONSTRAINT_FB` on `ID` (`<addPrimaryKey columnNames="ID" constraintName="CONSTRAINT_FB" tableName="USER_ENTITY"/>`), plus the two unique constraints quoted verbatim below in §2. Source: `model/jpa/src/main/resources/META-INF/jpa-changelog-1.0.0.Final.xml` on GitHub `main` (https://github.com/keycloak/keycloak/tree/main/model/jpa/src/main/resources/META-INF/jpa-changelog-1.0.0.Final.xml). Confidence: **High** (Primary — the file itself).

### Evolution of the row (columns added after 1.0.0.Final)

- **`CREATED_TIMESTAMP BIGINT`** and **`SERVICE_ACCOUNT_CLIENT_LINK VARCHAR(36)`** added in `jpa-changelog-1.4.0.xml` (`<addColumn tableName="USER_ENTITY"><column name="CREATED_TIMESTAMP" type="BIGINT"/><column name="SERVICE_ACCOUNT_CLIENT_LINK" type="VARCHAR(36)"/></addColumn>`). High/Primary.
- **`NOT_BEFORE INT`** added in `jpa-changelog-3.3.0.xml` (`NOT_BEFORE` = seconds-since-epoch "not valid before" used to invalidate issued tokens per user):
```xml
<addColumn tableName="USER_ENTITY">
    <column name="NOT_BEFORE" type="INT" defaultValueNumeric="0"><constraints nullable="false"/></column>
</addColumn>
```
High/Primary.
- **`TOTP`** column *dropped* in `jpa-changelog-2.3.0.xml` (`<dropDefaultValue tableName="USER_ENTITY" columnName="TOTP"/>` + `<dropColumn tableName="USER_ENTITY" columnName="TOTP"/>`) — TOTP state moved into `CREDENTIAL` rows.
- **`LAST_MODIFIED_TIMESTAMP BIGINT`** added in `jpa-changelog-26.6.0.xml`, guarded by `<preConditions><not><columnExists tableName="USER_ENTITY" columnName="LAST_MODIFIED_TIMESTAMP"/></not></preConditions>` — an idempotency guard (see §7). Same file adds index `IDX_USER_CREATED_TIMESTAMP (REALM_ID, CREATED_TIMESTAMP)`.
- `FIRST_NAME`/`LAST_NAME`/`USERNAME` widened from `VARCHAR` to `NVARCHAR(255)` (nationalized/Unicode) in `jpa-changelog-2.5.0.xml`.
- Index `IDX_USER_EMAIL (EMAIL)` added in `jpa-changelog-1.9.2.xml` with the comment *"Optimized as lookup user by email is often operation"*; index `IDX_USER_SERVICE_ACCOUNT (REALM_ID, SERVICE_ACCOUNT_CLIENT_LINK)` added in `jpa-changelog-17.0.0.xml`.

The current JPA entity (`model/jpa/src/main/java/org/keycloak/models/jpa/entities/UserEntity.java`) confirms the living shape: `ID`, `USERNAME`, `FIRST_NAME`, `CREATED_TIMESTAMP`, `LAST_MODIFIED_TIMESTAMP`, `LAST_NAME`, `EMAIL`, `ENABLED`, `EMAIL_VERIFIED`, `EMAIL_CONSTRAINT`, `REALM_ID`, `FEDERATION_LINK`, `SERVICE_ACCOUNT_CLIENT_LINK`, `NOT_BEFORE`. Notably a **plain `status` column does not exist** — `ENABLED` (boolean) is the only lifecycle-ish flag on the row (§6).

### Nullability / uniqueness nuance — multiple NULL usernames

`USERNAME` is declared with no `nullable="false"`, so on PostgreSQL/MySQL/MariaDB it is nullable, and the unique index is on the composite `(REALM_ID, USERNAME)`. SQL NULL semantics make every `NULL` distinct, so **a realm can hold many users whose `USERNAME` is NULL under the same unique index** — uniqueness only bites between non-NULL usernames. The DB2 variant (`jpa-changelog-1.0.0.Final-db2.xml`) *does* mark `USERNAME` and `EMAIL_CONSTRAINT` `nullable="false"`, precisely because DB2's unique-index semantics reject NULLs (the same DB2 constraint is why `2.5.0-unique-group-names` is excluded for DB2: *"exclude DB2 as it requires all fields to be non-NULL for unique constraints"*). In practice Keycloak's app layer always writes a username (and lowercases it, §4) so the NULL lane is a schema-latent hole, not an observed state. Confidence **High** (Primary — both changelog variants).

---

## 2. Tenancy — realm discriminator + composite uniques, no row-level security

Keycloak does **not** use RLS, Postgres roles, or any per-realm DB object. There is exactly **one datasource user** for the whole server — the official "Configuring the database" guide shows `db-username=keycloak` as the single credentials (https://www.keycloak.org/server/db). A full-text scan of the ~80 changelog files finds zero `GRANT`/`REVOKE`/`POLICY`/`ROW LEVEL SECURITY` statements. Tenancy is a pure **discriminator column**: `REALM_ID` sits on virtually every top-level entity, and all querying is scoped in application code. The JPA `UserEntity` named queries are the evidence — every one pins `:realmId`:

```java
@NamedQuery(name="getRealmUserByUsername", query="select u from UserEntity u where u.username = :username and u.realmId = :realmId"),
@NamedQuery(name="getRealmUserByEmail",     query="select u from UserEntity u where u.email = :email and u.realmId = :realmId"),
```

Two consequences worth flagging for Asmita: (a) composite territory — the two unique constraints are realm-scoped, verbatim from `jpa-changelog-1.0.0.Final.xml`:

```xml
<addUniqueConstraint columnNames="REALM_ID,USERNAME"      constraintName="UK_RU8TT6T700S9V50BU18WS5HA6" tableName="USER_ENTITY"/>
<addUniqueConstraint columnNames="REALM_ID,EMAIL_CONSTRAINT" constraintName="UK_DYKN684SL8UP1CRFEI6ECKHD7" tableName="USER_ENTITY"/>
```

`KEYCLOAK_GROUP` follows the same pattern (rows carry `REALM_ID`; sibling-name uniqueness is `SIBLING_NAMES (REALM_ID, PARENT_GROUP, NAME)`, first added in 2.5.0, re-added in 9.0.1 after `PARENT_GROUP` was made NOT NULL). And (b) the **FK network is loose**: `USER_ENTITY.REALM_ID` has *no* FK to `REALM.ID` (no `addForeignKeyConstraint` in any changelog references it), and `USER_SESSION.USER_ID` has no FK either. Child tables do reference `USER_ENTITY.ID` by FK (§4, §6), but tenant correctness is enforced by the realm_id predicate in every JPQL query, not by the database. Confidence **High** (Primary — changelogs + entity source; the single-datasource claim is Established from official docs at https://www.keycloak.org/server/db). The "no RLS" finding is **High** even though absence-proof — it is what the docs and code show, and SIP of negation: the only DB-level isolation surfaces in the whole changelog set are the composite uniques and FKs.

---

## 3. Email uniqueness — the `EMAIL_CONSTRAINT` mechanism (the "duplicate email" toggle)

The premise "no unique on EMAIL" is **true at the column level but misleading at the schema level**. `EMAIL` itself is a bare nullable column with only a lookup index (`IDX_USER_EMAIL`, §1) and **no unique constraint on it**. Uniqueness is enforced through a second column, `EMAIL_CONSTRAINT`, which is the *lowercased, ready-to-compare* email — and the two realm flags drive which value lands in it.

The `UserEntity` field carries the key comment:

```java
// This is necessary to be able to dynamically switch unique email constraints on and off in the realm settings
@Column(name = "EMAIL_CONSTRAINT")
protected String emailConstraint = KeycloakModelUtils.generateId();
```

and the setter decides the value:

```java
public void setEmail(String email, boolean allowDuplicate) {
    this.email = email;
    this.emailConstraint = email == null || allowDuplicate ? KeycloakModelUtils.generateId() : email;
}
```

So when a realm **disallows** duplicates, `EMAIL_CONSTRAINT = email` and the `UK_DYKN684SL8UP1CRFEI6ECKHD7 (REALM_ID, EMAIL_CONSTRAINT)` unique index makes email unique per realm. When the realm **allows** duplicates — or email is NULL — the column holds a **random UUID** `KeycloakModelUtils.generateId()`, so every row is pairwise‑unique and the index never blocks. The adapter lowercases before persisting: `email = KeycloakModelUtils.toLowerCaseSafe(email); user.setEmail(email, realm.isDuplicateEmailsAllowed());` (`UserAdapter.setEmail`). There is no case-mangling at the SQL layer — the unique index is case-sensitive on the stored (lowercased) value.

The realm flags arrive in `jpa-changelog-2.5.0.xml`, changeSet id `2.5.0-duplicate-email-support`:

```xml
<addColumn tableName="REALM">
    <column name="LOGIN_WITH_EMAIL_ALLOWED" type="BOOLEAN" defaultValueBoolean="true"><constraints nullable="false"/></column>
    <column name="DUPLICATE_EMAILS_ALLOWED" type="BOOLEAN" defaultValueBoolean="false"><constraints nullable="false"/></column>
</addColumn>
```

`DUPLICATE_EMAILS_ALLOWED` defaults to **false**, i.e. **emails are unique per realm by default**, contradicting the common folklore that "Keycloak always allows duplicates" — it allows them only when the admin flips the toggle. When the toggle is flipped *back* to unique, `JpaUserProvider.ensureEmailConstraint` lazily rewrites `EMAIL_CONSTRAINT = EMAIL` on reads (it also throws `ModelDuplicateException` if pre-existing duplicates remain, *"Multiple users with email … exist in Keycloak"*). A second realm column, `REG_EMAIL_AS_USERNAME` (added in `jpa-changelog-1.2.0.Beta1.xml`), is the "Email as username" setting: the admin guide states *"When the realm setting Email as username is enabled, this validator is skipped to allow email values"* (Server Administration guide, `Managing user attributes`, https://www.keycloak.org/docs/latest/server_admin/). **No `keycloak.requireEmail` option exists anywhere in the Keycloak repo** — a global search of the source returns zero hits inside `keycloak/keycloak`, and a versioned `1.0.0.Final` `KEYCLOAK-5461` changeSet has no branch/flag; the closest real controls are `DUPLICATE_EMAILS_ALLOWED` and `REG_EMAIL_AS_USERNAME` (which makes username disabled/derived). Confidence **High** (Primary — changelog, entity source, `JpaUserProvider`; the "no `requireEmail`" pole is High from absence + global search; the "email unique by default" correction is High).

---

## 4. Attributes — column-per-row key/value, no JSON, schema-free values

Attributes are stored as **one row per (user, attribute-name, value)**, entirely unschemaed. `USER_ATTRIBUTE` is born in `jpa-changelog-1.0.0.Final.xml` with a composite PK `(NAME, USER_ID)` (`CONSTRAINT_6`), which is why multi-value attributes need multiple rows per name:

```xml
<createTable tableName="USER_ATTRIBUTE">
    <column name="NAME" type="VARCHAR(255)"><constraints nullable="false"/></column>
    <column name="VALUE" type="VARCHAR(255)"/>
    <column name="USER_ID" type="VARCHAR(36)"><constraints nullable="false"/></column>
</createTable>
...
<addPrimaryKey columnNames="NAME, USER_ID" constraintName="CONSTRAINT_6" tableName="USER_ATTRIBUTE"/>
<addForeignKeyConstraint baseColumnNames="USER_ID" baseTableName="USER_ATTRIBUTE" constraintName="FK_5HRM2VLF9QL5FU043KQEPOVBR" referencedColumnNames="ID" referencedTableName="USER_ENTITY"/>
```

Evolution worth noting: a surrogate `ID VARCHAR(36)` is added in `jpa-changelog-1.4.0.xml` (`defaultValue="sybase-needs-something-here"`) and the PK flipped to `ID` alone (`CONSTRAINT_USER_ATTRIBUTE_PK`), because the composite PK broke multi-value: the same name+user could appear twice for two values. So today the PK is `ID`, and nothing at the DB level stops `(USER_ID, NAME, VALUE)` colliding — `UserAdapter.setAttribute`/`persistAttributeValue` de-dupe in code (delete-then-insert whole name groups). In 24.0.0 three columns for long values arrive: `LONG_VALUE` (`NCLOB`), `LONG_VALUE_HASH`, `LONG_VALUE_HASH_LOWER_CASE`, with index `USER_ATTR_LONG_VALUES` — `UserAttributeEntity.setValue` routes values > 255 chars into `LONG_VALUE` with a hash for exact-match lookup (`JpaHashUtils.hashForAttributeValue`). So the mature shape is `USER_ATTRIBUTE (ID, USER_ID, NAME, VALUE, LONG_VALUE, LONG_VALUE_HASH, LONG_VALUE_HASH_LOWER_CASE)`.

**The Fed-era mapping tables.** `GROUP_ATTRIBUTE (ID, NAME, VALUE, GROUP_ID)` and `USER_GROUP_MEMBERSHIP (GROUP_ID, USER_ID)` with PK `(GROUP_ID, USER_ID)` are created in `jpa-changelog-1.7.0.xml` (groups landed Keycloak 1.7). `USER_SOCIAL_LINK (SOCIAL_PROVIDER, REALM_ID, SOCIAL_USER_ID, SOCIAL_USERNAME, USER_ID)` existed in 1.0 but was **dropped** in `jpa-changelog-1.2.0.Beta1.xml` (`<dropTable tableName="USER_SOCIAL_LINK" cascadeConstraints="true"/>`) and replaced by `FEDERATED_IDENTITY (IDENTITY_PROVIDER, REALM_ID, FEDERATED_USER_ID, FEDERATED_USERNAME, TOKEN TEXT, USER_ID)` with PK `(IDENTITY_PROVIDER, USER_ID)` and FK `FK404288B92EF007A6 USER_ID → USER_ENTITY.ID`. Same pattern: identity links are **rows**, not JSON inside the user row.

**Cascade relationship to `USER_ENTITY`.** The FKs are plain `addForeignKeyConstraint` with **no `onDelete`** anywhere in the pre-26.5 changelogs — deletion is orchestrated by the ORM, not the database (§6). On `UserEntity` the collections carry JPA `cascade = CascadeType.REMOVE` for `attributes` (with `orphanRemoval = false` and a comment: *"Explicitly not using OrphanRemoval as we're handling the removal manually through HQL …"*), `credentials` (`orphanRemoval = true`), `federatedIdentities` (`orphanRemoval = true`), `requiredActions` (`orphanRemoval = true`). Also new since 26.x: `USER_VER_CREDENTIAL`/`ISSUED_VER_CREDENTIAL` (verifiable credentials, 26.7.0) with FKs back to `USER_ENTITY`.

The docs-side frame is that application-level, schema-free attributes are exactly the intended surface: the Server Administration guide (https://www.keycloak.org/docs/latest/server_admin/) describes the **User Profile** as "a well-defined schema for representing user attributes" — i.e. Keycloak's *validation* layer (JSON-config user profile) is layered **on top of** the untyped `USER_ATTRIBUTE` rows, not reflected in the DDL. Confidence **High** (Primary — changelogs + entities).

---

## 5. Credentials — hashed secret material as JSON text in `CREDENTIAL`

`CREDENTIAL` starts in 1.0.0.Final with the old single-blob layout (`ID` PK, `DEVICE`, `HASH_ITERATIONS`, `SALT TINYBLOB(16)`, `TYPE`, `VALUE VARCHAR(255)`, `USER_ID` + FK `FK_PFYR0GLASQYL0DEI3KL69R6V0`), gains `CREATED_DATE BIGINT` (1.2.0.CR1), OTP columns (`COUNTER`, `DIGITS`, `PERIOD`, `ALGORITHM`, 1.5.0), and is re-shaped in 8.0.0 into its modern form:

```xml
<changeSet author="keycloak" id="8.0.0-adding-credential-columns">
    <addColumn tableName="CREDENTIAL">
        <column name="USER_LABEL" type="VARCHAR(255)"><constraints nullable="true"/></column>
        <column name="SECRET_DATA" type="CLOB"><constraints nullable="true"/></column>
        <column name="CREDENTIAL_DATA" type="CLOB"><constraints nullable="true"/></column>
        <column name="PRIORITY" type="INT"><constraints nullable="true"/></column>
    </addColumn>
</changeSet>
```

The same 8.0.0 file **data-migrates** old rows into JSON (the `<update valueComputed="CONCAT('{&quot;value&quot;:&quot;', REPLACE(VALUE, '&quot;', '\\&quot;'), '&quot;,&quot;salt&quot;:&quot;__SALT__&quot;}')"/>` for `TYPE='password'`) and then **drops** the obsoleted columns: `DEVICE`, `HASH_ITERATIONS`, `VALUE`, `COUNTER`, `DIGITS`, `PERIOD`, `ALGORITHM`, plus the `CREDENTIAL_ATTRIBUTE` table. 8.x era also adds `USER_LABEL`, and 26.2.0 adds `VERSION INT` (a Hibernate optimistic-lock column). The current `CredentialEntity` persists: `ID, TYPE, USER_LABEL, CREATED_DATE, USER_ID, SECRET_DATA, CREDENTIAL_DATA, PRIORITY, SALT` (the last marked `@Deprecated // Needed just for backwards compatibility when migrating old credentials`) plus `VERSION`.

Two precision notes for the research feed. **"jsonb/blob":** the changelog declares `CLOB`, which Liquibase renders as `text` on PostgreSQL (Keycloak ships no DDL to contradict this; the doc statement on the database guide that "Keycloak stores sensitive information in the database … hashed user passwords, client credentials and realm keys" and recommends **encryption at rest**/TDE confirms the columns are plain readable text to the DB). So: JSON-in-text-column, not jsonb, not blob. Medium confidence on the physical `text` mapping (Liquibase standard mapping; not verified against a shipped Keycloak DDL file). **"Encrypted secrets":** the secret material is *hashed*, not separately application-encrypted — `SECRET_DATA` holds JSON like `{"value":"<hash>","salt":"..."}` and `CREDENTIAL_DATA` holds `{"hashIterations":N,"algorithm":"..."}`; there is no app-level column encryption, which is precisely why the official DB guide pushes TDE at rest. And credentials are deliberately **not** in the user row — one `CREDENTIAL` row per credential (`TYPE` = `password`, `otp`, `webauthn-…`, `federated-…`), prioritized by `PRIORITY`, delete-cascaded via ORM. Confidence **High** (Primary — 8.0.0 changelog + `CredentialEntity`; TDE-from-docs is Established).

---

## 6. Lifecycle & deletion — boolean `ENABLED`, hard delete, no tombstone

There is **no lifecycle `status` column or soft-delete/tombstone** in Keycloak's user model. The row-level state is two booleans (`ENABLED`, `EMAIL_VERIFIED`) plus `NOT_BEFORE` (per-user token revocation) and `FEDERATION_LINK`/`SERVICE_ACCOUNT_CLIENT_LINK` (provenance). Brute-force lockout state lives in a separate `USERNAME_LOGIN_FAILURE` table (`REALM_ID, USERNAME` PK with `NUM_FAILURES`, `LAST_FAILURE`, `FAILED_LOGIN_NOT_BEFORE` …), not on `USER_ENTITY`.

Deleting a user is a **hard, application-orchestrated cascade** — `JpaUserProvider.removeUser` (https://github.com/keycloak/keycloak/blob/main/model/jpa/src/main/java/org/keycloak/models/jpa/JpaUserProvider.java):

```java
private void removeUser(UserEntity user) {
    em.createNamedQuery("deleteUserRoleMappingsByUser").setParameter("user", user).executeUpdate();
    em.createNamedQuery("deleteUserGroupMembershipsByUser").setParameter("user", user).executeUpdate();
    em.createNamedQuery("deleteUserConsentClientScopesByUser").setParameter("user", user).executeUpdate();
    em.createNamedQuery("deleteUserConsentsByUser").setParameter("user", user).executeUpdate();
    em.createNamedQuery("deleteIssuedVcsByUser").setParameter("userId", user.getId()).executeUpdate();
    em.createNamedQuery("deleteVerifiableCredentialsByUser").setParameter("user", user).executeUpdate();
    em.remove(user);
    em.flush();
}
```

Combined with the `CascadeType.REMOVE` collections (§4), the delete removes role mappings, group memberships, consents, verifiable credentials — all via **explicit HQL on named queries first** — then `em.remove(user)` which lets the ORM cascade the rest (attributes are deleted by a separate `deleteUserAttributesBy…` HQL path per the entity comment; credentials/federated identities/required actions cascade). Nothing is FK-`ON DELETE CASCADE` at the DB layer.

Sessions are *not* deleted by this code path at all — `USER_SESSION.USER_ID` has no FK and the row count is corrected **after** deletion by the application event: `UserManager.removeUser` publishes `UserModel.UserRemovedEvent`, and `InfinispanUserSessionProviderFactory` listens (line 174: `else if (event instanceof UserModel.UserRemovedEvent …)`), routing to `InfinispanUserSessionProvider.onUserRemoved`/`PersistentUserSessionProvider.onUserRemoved`, which walk online+offline sessions and evict them from cache plus `userSessionPersister.onUserRemoved`. Other listeners pull login-failure rows (`JpaUserLoginFailureProviderFactory`) and authorization-store artifacts (`UserSynchronizer`). The delete path is legacy stack only: new Keycloak **workflows** wrap user deletion as a `DeleteUserStep` (JPA `JpaWorkflowStateProviderFactory.onUserRemovedEvent` cleans pending workflow steps).

Because deletion is a hard row remove with no tombstone, a deleted username/email is **immediately reusable** — `USERNAME` carry no residual rows, so the same `(REALM_ID, USERNAME)` slot opens the moment the transaction commits (there is a brief window where the row still sits between `em.remove` and `flush` — the PESSIMISTIC_WRITE lock in `removeUser` prevents a race on the same row, but no tombstone preserves history anywhere). This is the sharpest contrast with Asmita M1.2's partial `UNIQUE (tenant_id, email) WHERE status <> 'deleted'`: Keycloak achieves "email reuse" by annihilation, Asmita by status. Confidence **High** (Primary — source + event listeners).

---

## 7. Migrations — forward-only Liquibase, versioned files, idempotency guards, and the "never drop" myth

**Layout.** `META-INF/jpa-changelog-master.xml` is the single entry `<databaseChangeLog>` that `<include>`s ~75 versioned files in strict version order, ending at `jpa-changelog-26.8.0.xml`. Two conventions: (a) naming is `jpa-changelog-<version>.xml`, including patch tiers (`18.0.15.xml`, `26.2.6.xml`) and a separate `-db2.xml` sibling per version when DB2 needs different DDL; (b) the authz schema is a parallel file set (`jpa-changelog-authz-master.xml` + `jpa-changelog-authz-*.xml`) included between the 1.9/2.1 files.

**Forward-only, structured (mostly) idempotent.** There are zero `<rollback>` elements in the whole tree (grep over all ~80 files: none) — Liquibase's `DATABASECHANGELOG` bookkeeping is the only "down" mechanism (you can drop to a prior tag, but nothing repairs the schema for it). Fresh databases are bootstrapped by the *same* long chain: since no `createTable` ever has `<preConditions>` saying "is a new DB", a new install runs all ~75 files in order and finishes at the current shape — there is no "schema-v1" single-file fresh baseline, which is Asmita's different (and arguably better-aligned) model of one idempotent migration per module. Keycloak's idempotency tools are of three kinds: (1) `<preConditions onFail="MARK_RAN">` with `<not><dbms type="db2"/></not>` to split dialect-specific work; (2) `<validCheckSum>` allowlists to let a pre-existing (formerly different) checksum pass — 1.0.0.Final uses this so early installs that predate file checksums don't block; (3) structural guards such as `<not><columnExists tableName="USER_ENTITY" columnName="LAST_MODIFIED_TIMESTAMP"/></not>` (26.6.0) or `<not><indexExists …/></not>`, so re-runs of a changeset on a partially-migrated DB become no-ops. This is the closest Keycloak analogue to Asmita's idempotent up/down/up rule, and it is worth copying the `columnExists`/`indexExists` guard idiom.

**"They never drop" is wrong as stated.** Keycloak absolutely **drops** in forward migrations — the `USER_SOCIAL_LINK` and `REALM_SOCIAL_CONFIG` tables were `dropTable`'d in 1.2.0.Beta1, the old `CREDENTIAL` columns and `CREDENTIAL_ATTRIBUTE` table in 8.0.0, `USER_ENTITY.TOTP` in 2.3.0, `AUTHENTICATOR`/`CLIENT_SESSION.ACTION` in 1.4.0. What they never do is provide **rollback** or keep multiple supported shapes: the schema always walks one direction, and dropping is only ever done when a feature is retired, with data-migrations run first (the 8.0.0 JSON rewrite is exactly that: add → backfill → drop). Versioned file naming + one-direction accumulation is the real story.

**Operational posture (docs).** The official Upgrading guide (https://www.keycloak.org/docs/latest/upgrading/#_migrate_db) says migration "starts automatically unless the database has too many records" — a `300000`-row threshold above which index creations are deferred (PostgreSQL/MySQL/… create them in the background with online DDL); migration timeouts are configured via `--transaction-setup-timeout` (default 30 min, from https://www.keycloak.org/server/db). And despite the "automatic" default, `--spi-connections-jpa--quarkus--migration-strategy=manual` exists to export only `keycloak-database-update.sql` for ops-reviews. Confidence **High** (Primary — changelog tree + upgrading guide).

---

## 8. What this means for the Asmita M1.2 decision (feed, not a restatement)

Prose summary to carry into the design doc's grill/open-questions, each tied to a source above:

- **Tenant discriminator vs RLS.** Keycloak solves "multi-tenant" with a `REALM_ID` column + composite uniques + app-code predicates and *no* DB security layer; Asmita's D008 already chose the *stronger* Postgres option (RLS `FORCE` + `current_setting('app.tenant_id')`), and Keycloak adds no argument for keeping the weaker one — but it does show the composite-unique pattern (`REALM_ID, USERNAME` / `REALM_ID, EMAIL_CONSTRAINT`) that Asmita's `UNIQUE (tenant_id, email)` mirrors one-to-one.
- **Email uniqueness nuance bolsters §8.1's "re-usable email" recommendation.** Keycloak proves the sensible design is "unique per tenant *by default*, re-usable after delete"; the mechanism it uses (a constraint column stuffed with a random UUID when uniqueness is off) is a workaround for one schema existing across all realms — Asmita's partial unique index `WHERE status <> 'deleted'` is cleaner because the tombstone already exists.
- **Status column: Asmita's `status` is the differentiator.** Keycloak's users have no status — `ENABLED` boolean, hard delete, no history at all. Asmita's `active/disabled/deleted` + append-only memberships history is strictly more auditable; the trade is that every future read must filter `status`, which Keycloak never has to do.
- **Attributes/credentials:** Keycloak's untyped one-row-per-value `USER_ATTRIBUTE` (composite PK → surrogate ID in 1.4.0, long-value columns in 24.0.0) is the cautionary tale behind Asmita's decision to put validated `user_metadata`/`app_metadata` jsonb on the users row and defer attribute CRUD to M1.3 — and its credentials-in-a-separate-table pattern (JSON text, per-credential rows, ORM cascade) matches Asmita's planned M1.4 `credentials` module rather than inline secret columns.
- **Migration convention:** Asmita's idempotent up→down→up per-module migration is *not* what Keycloak does (it is linear forward-only over a single master chain), but the `columnExists`/`indexExists`-guard idiom from 26.6.0/9.0.1 is a directly portable primitive; there is no good source in Keycloak for down-migration behavior because Keycloak has none.

## Sources index (all accessed 2026-10-08)

- `jpa-changelog-master.xml` and all `jpa-changelog-*.xml` — https://github.com/keycloak/keycloak/tree/main/model/jpa/src/main/resources/META-INF (file-level; raw at `raw.githubusercontent.com/keycloak/keycloak/main/model/…`). Tiers: Primary.
  - 1.0.0.Final (createTable USER_ENTITY/CREDENTIAL/USER_ATTRIBUTE/USER_SOCIAL_LINK, uniques UK_RU8TT…, UK_DYKN…, FKs) — Primary/High.
  - 1.2.0.Beta1 (FEDERATED_IDENTITY create; USER_SOCIAL_LINK dropTable; REG_EMAIL_AS_USERNAME) — Primary/High.
  - 1.4.0 (CREATED_TIMESTAMP/SERVICE_ACCOUNT_CLIENT_LINK; USER_ATTRIBUTE.ID + PK flip) — Primary/High.
  - 1.7.0 (KEYCLOAK_GROUP/GROUP_ATTRIBUTE/USER_GROUP_MEMBERSHIP) — Primary/High.
  - 2.3.0 (drop USER_ENTITY.TOTP) · 2.5.0 (DUPLICATE_EMAILS_ALLOWED/LOGIN_WITH_EMAIL_ALLOWED; SIBLING_NAMES; NVARCHAR) — Primary/High.
  - 3.3.0 (NOT_BEFORE) · 8.0.0 (SECRET_DATA/CREDENTIAL_DATA/CLOB + JSON backfill + drop old cols/table) · 9.0.1 (PARENT_GROUP NOT NULL; SIBLING_NAMES re-add) · 17.0.0 (IDX_USER_SERVICE_ACCOUNT) · 24.0.0 (LONG_VALUE*) · 26.2.0 (CREDENTIAL.VERSION) · 26.6.0 (LAST_MODIFIED_TIMESTAMP + columnExists guard) · 26.7.0/26.8.0 (verifiable credential tables; onDelete=CASCADE) — Primary/High.
- `UserEntity.java`, `UserAttributeEntity.java`, `CredentialEntity.java`, `UserAdapter.java`, `JpaUserProvider.java`, `UserManager.java`, `InfinispanUserSessionProviderFactory.java`, `PersistentUserSessionProvider.java` — https://github.com/keycloak/keycloak/tree/main/model/jpa/… + `services/src/main/java/org/keycloak/services/admin/UserResource.java`, `services/…/UserSessionProvider.java`. Primary/High.
- Configuring the database — https://www.keycloak.org/server/db (single `db-username`, `transaction-setup-timeout`, TDE guidance, Liquibase `migration-strategy`/`initialize-empty`). Established/High.
- Upgrading Keycloak → Migrating the database — https://www.keycloak.org/docs/latest/upgrading/#_migrate_db (automatic migration, 300000 threshold, `keycloak-database-update.sql`). Established/High.
- Server Administration → Managing user attributes / User profile — https://www.keycloak.org/docs/latest/server_admin/ (Email as username, validators, default profile attrs). Established/High.
- `keycloak.requireEmail`: **no source found** — absent from the entire `keycloak/keycloak` tree (global Sourcegraph search, 0 hits in-repo). Flagged as a premise to correct in the parent brief.

## Conflicts & corrections against the research brief

1. "ID char(36)" → `VARCHAR(36)` in all changelogs (Primary).
2. "no unique on EMAIL" true for `EMAIL`; but `(REALM_ID, EMAIL_CONSTRAINT)` unique exists, with `EMAIL_CONSTRAINT` = email when `DUPLICATE_EMAILS_ALLOWED=false` (default) → *unique by default*. (Primary; brief's framing slightly overstated).
3. "keycloak.requireEmail" — no such option; nearest controls `DUPLICATE_EMAILS_ALLOWED` / `REG_EMAIL_AS_USERNAME`. (No-source-flag on brief premise.)
4. "encrypted secrets as jsonb/blob" → JSON **text** (changelog `CLOB`; `text` on Postgres via standard Liquibase mapping, Medium/Primary-adjacent), and the secret material is **hashed**; TDE-at-rest is the docs-prescribed protection.
5. "never drop / upgrade-only migrations" → forward-only with no rollbacks, but column/table `drop`s are routine when features are retired (1.2.0, 2.3.0, 8.0.0). The "no down" part holds; "no drops" does not.
6. Multiplicity note: session cleanup on user delete happens **app-side via `UserRemovedEvent`**, not by FK or `em.remove` cascade — sessions were explicitly excluded from the JPA cascade and have no FK.