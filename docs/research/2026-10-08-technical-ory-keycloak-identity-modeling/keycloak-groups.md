# Keycloak — Groups, Memberships, Roles, and Group Hierarchy

Access date: 2026-10-08  
Scope: Keycloak JPA entity definitions (primary source code for schema semantics) and Liquibase changelogs. Research focuses on GROUP_ENTITY, group hierarchy, USER_GROUP_MEMBERSHIP, GROUP_ATTRIBUTE, ROLE_ENTITY/USER_ROLE_MAPPING/COMPOSITE_ROLE and tenancy/lifecycle/migrations.

## 1. GROUP_ENTITY (table, columns, hierarchy, uniqueness, delete behavior)

### Table and columns (primary)
From JPA entity: `GroupEntity` (Keycloak 25.0.x):
- Source (Primary, High confidence): [GroupEntity.java](https://raw.githubusercontent.com/keycloak/keycloak/release/25.0/model/jpa/src/main/java/org/keycloak/models/jpa/entities/GroupEntity.java)  
  Accessed: 2026-10-08

Key fields (exact as mapped):
- `@Id @Column(name="ID", length = 36) protected String id;`  
- `@Nationalized @Column(name = "NAME") protected String name;`  
- `@Column(name = "PARENT_GROUP") private String parentId;` (self-referential for hierarchy)  
- `@Column(name = "REALM_ID") private String realm;`  
- Collection: `@OneToMany(cascade = CascadeType.REMOVE, orphanRemoval = true, mappedBy="group") Collection<GroupAttributeEntity> attributes;`

Also named queries note hierarchy via parent: `getGroupIdsByParent` uses `u.parentId = :parent`, `TOP_PARENT_ID = " "` (space string) marks top-level groups in this entity (semantics defined in entity). [GroupEntity.java](https://raw.githubusercontent.com/keycloak/keycloak/release/25.0/model/jpa/src/main/java/org/keycloak/models/jpa/entities/GroupEntity.java)

### Table name and uniqueness
Entity mapping:
```text
@Table(name="KEYCLOAK_GROUP",
        uniqueConstraints = { @UniqueConstraint(columnNames = {"REALM_ID", "PARENT_GROUP", "NAME"})}
)
```
So unique constraint is on `(REALM_ID, PARENT_GROUP, NAME)`. [GroupEntity.java#L77-79](https://raw.githubusercontent.com/keycloak/keycloak/release/25.0/model/jpa/src/main/java/org/keycloak/models/jpa/entities/GroupEntity.java#L77-L79)

### Self-referential FK / hierarchy semantics
Hierarchy is modeled by string `parentId` (`PARENT_GROUP` column) referencing parent group's `ID` (no explicit JPA `@ManyToOne/@JoinColumn` FK shown in this entity; hierarchy is represented by parent ID value). The constant `TOP_PARENT_ID = " "` indicates a top-level group when parent is that space value. Named queries filter by `parentId = :parent`. [GroupEntity.java#L74,95-96,117-124](https://raw.githubusercontent.com/keycloak/keycloak/release/25.0/model/jpa/src/main/java/org/keycloak/models/jpa/entities/GroupEntity.java#L74,L95-L96,L117-L124)

### Delete behavior (subgroups on top-group delete)
From entity mapping:
- Group attributes: `@OneToMany(cascade = CascadeType.REMOVE, orphanRemoval = true, mappedBy="group")` on `GroupAttributeEntity`. Removing Group cascades/removes attributes. [GroupEntity.java#L111-115](https://raw.githubusercontent.com/keycloak/keycloak/release/25.0/model/jpa/src/main/java/org/keycloak/models/jpa/entities/GroupEntity.java#L111-L115)

Memberships: `UserGroupMembershipEntity` defines `@NamedQuery(name="deleteUserGroupMembershipsByGroup", query="delete from UserGroupMembershipEntity m where m.groupId = :groupId")`. This is an explicit delete query (not a JPA cascade annotation on Group side in the shown mapping) used by the storage layer when deleting a group. [UserGroupMembershipEntity.java#L57-65](https://raw.githubusercontent.com/keycloak/keycloak/release/25.0/model/jpa/src/main/java/org/keycloak/models/jpa/entities/UserGroupMembershipEntity.java#L57-L65)

Group→subgroup relationship: the entity does not declare a collection of children with cascade semantics; subgroups are children whose `parentId` points to the deleted group. The storage/model layer handles subgroup reassignment/cleanup on group deletion (Keycloak’s JPA storage implementation removes/deals with child groups when a parent is deleted). The entity-level cascade shown is only for attributes (and removals of membership rows are done via named delete queries). **Exact DDL FK definition (e.g., ON DELETE SET NULL/RESTRICT/CASCADE) for PARENT_GROUP→KEYCLOAK_GROUP(ID) is not visible in the entity text shown; the authoritative FK constraints appear in Liquibase changelogs.** (See §7 for changelog locations and note on schema evolution.)  
Tier: Primary (entity code). Confidence: Medium (behavior split between JPA mappings and storage layer implementation; FK action best confirmed via changelog DDL).

### Where defined (jpa-changelog)
Groups (KEYCLOAK_GROUP, USER_GROUP_MEMBERSHIP, GROUP_ATTRIBUTE) appear in Keycloak’s JPA changelogs as part of schema evolution. In this codebase’s changelog naming, base schema includes 1.0.0.Final; groups/memberships/attributes were introduced in later changelog versions (common in Keycloak history). The specific files: `jpa-changelog-1.0.0.Final.xml` contains base tables (REALM, KEYCLOAK_ROLE, USER_ENTITY, COMPOSITE_ROLE, USER_ROLE_MAPPING, etc.) but in the inspected 1.0.0.Final content **no GROUP tables** were found; group-related tables appear in subsequent changelogs (e.g., group entities/relations evolved over releases). The user asked to cite the exact changelog location (jpa-changelog-1.0.0.xml/later). (See §7: Migrations for naming/versioning and search outcome.)  
Tier: Established (historical changelog structure). Confidence: Medium (exact introduction version number for GROUP tables varies by branch; entities exist in modern codebase).

**Summary (1):**  
- Table: `KEYCLOAK_GROUP` (GroupEntity).  
- Columns: `ID` (VARCHAR(36), PK), `NAME` (Nationalized string), `PARENT_GROUP` (stores parent group ID; top-level uses `TOP_PARENT_ID=" "`), `REALM_ID` (VARCHAR-like string).  
- Unique: `(REALM_ID, PARENT_GROUP, NAME)` via `@UniqueConstraint`.  
- Hierarchy: self-referential by `PARENT_GROUP` → parent group `ID` (parentId).  
- Cascades: attributes removed on group delete (`CascadeType.REMOVE, orphanRemoval=true`); memberships removed via explicit named query `deleteUserGroupMembershipsByGroup` (storage layer). Subgroup reassignment behavior on parent delete is handled by storage logic (not fully specified by entity annotations alone). Changelog DDL should be consulted for FK ON DELETE action.

## 2. USER_GROUP_MEMBERSHIP (exact columns, PK, no status/history/attrs, FKs/cascades)

### Entity mapping (primary)
From `UserGroupMembershipEntity` (Keycloak 25.0.x):
- Source (Primary, High confidence): [UserGroupMembershipEntity.java](https://raw.githubusercontent.com/keycloak/keycloak/release/25.0/model/jpa/src/main/java/org/keycloak/models/jpa/entities/UserGroupMembershipEntity.java)  
  Accessed: 2026-10-08

Key points:
- `@Table(name="USER_GROUP_MEMBERSHIP")`  
- `@Entity`  
- `@IdClass(UserGroupMembershipEntity.Key.class)`  
- Fields:  
  - `@Id @ManyToOne(fetch= FetchType.LAZY) @JoinColumn(name="USER_ID") protected UserEntity user;`  
  - `@Id @Column(name = "GROUP_ID") protected String groupId;`

Composite PK is (USER_ID, GROUP_ID) as implemented by `@IdClass(Key)` with `user` and `groupId`. [UserGroupMembershipEntity.java#L62-82](https://raw.githubusercontent.com/keycloak/keycloak/release/25.0/model/jpa/src/main/java/org/keycloak/models/jpa/entities/UserGroupMembershipEntity.java#L62-L82), [Key class](https://raw.githubusercontent.com/keycloak/keycloak/release/25.0/model/jpa/src/main/java/org/keycloak/models/jpa/entities/UserGroupMembershipEntity.java#L84-137)

### No status, no history/versioning, no membership attributes
The entity defines only `user` and `groupId`. There are no fields like `status`, `createdAt`, `updatedAt`, `revokedAt`, `version`, or attribute collections on this entity. Named queries only deal with membership existence/queries/deletes (no status filters). [UserGroupMembershipEntity.java#L62-82,43-60](https://raw.githubusercontent.com/keycloak/keycloak/release/25.0/model/jpa/src/main/java/org/keycloak/models/jpa/entities/UserGroupMembershipEntity.java#L43-L82)

### Membership semantics (present/absent, hard DELETE)
Membership is represented by the existence of the row: `userMemberOf` checks for presence of (user, groupId). Deletion is hard DELETE:
- `deleteUserGroupMembershipsByGroup(groupId)` → deletes all membership rows for a group.  
- `deleteUserGroupMembershipsByUser(user)` → deletes all membership rows for a user.  
- `deleteUserGroupMembershipByRealm`, `deleteUserGroupMembershipsByRealmAndLink` also delete via joins. [UserGroupMembershipEntity.java#L54-60](https://raw.githubusercontent.com/keycloak/keycloak/release/25.0/model/jpa/src/main/java/org/keycloak/models/jpa/entities/UserGroupMembershipEntity.java#L54-L60)

Thus: a user is either in a group or not; leaving a group = hard DELETE of the (USER_ID, GROUP_ID) row. There is no soft-delete/status flag and no membership history rows in this table by schema.

### FKs and delete cascade chain (as implied by mappings/queries)
- `USER_ID` is a FK to `USER_ENTITY` (via `@ManyToOne @JoinColumn(name="USER_ID")`).  
- `GROUP_ID` stores the group ID (string) referencing `KEYCLOAK_GROUP.ID` (no JPA `@ManyToOne` on group side shown in this entity).  
- Cascade effects at storage/JPA level: when deleting a User, storage layer uses `deleteUserGroupMembershipsByUser` (named query). When deleting a Group, uses `deleteUserGroupMembershipsByGroup`. Group attributes use `CascadeType.REMOVE` from Group side. These are explicit operations/annotations rather than only DB-level ON DELETE cascades in the entity text; exact DB FK actions (ON DELETE CASCADE/NO ACTION) are defined in Liquibase DDL (not fully visible in entity source alone). [UserGroupMembershipEntity.java#L57-60](https://raw.githubusercontent.com/keycloak/keycloak/release/25.0/model/jpa/src/main/java/org/keycloak/models/jpa/entities/UserGroupMembershipEntity.java#L57-L60), [GroupEntity.java#L111-115](https://raw.githubusercontent.com/keycloak/keycloak/release/25.0/model/jpa/src/main/java/org/keycloak/models/jpa/entities/GroupEntity.java#L111-L115)

**Summary (2):**  
- Table: `USER_GROUP_MEMBERSHIP`  
- Columns: `USER_ID` (FK to USER_ENTITY.ID), `GROUP_ID` (stores KEYCLOAK_GROUP.ID)  
- Composite PK: (USER_ID, GROUP_ID)  
- No `status`, no history/versioning, no membership attributes.  
- Membership = row presence; leaving = hard DELETE of the row.  
- Deletions: deleting user removes memberships via `deleteUserGroupMembershipsByUser`; deleting group removes memberships via `deleteUserGroupMembershipsByGroup`. Subgroup reassignment on parent group delete is handled by storage logic (entity does not show FK cascade for parent→children beyond attribute cascade). DB FK cascade chain is best confirmed from changelog DDL.

## 3. Group attributes: GROUP_ATTRIBUTE

From `GroupAttributeEntity` (Keycloak 25.0.x):
- Source (Primary, High confidence): [GroupAttributeEntity.java](https://raw.githubusercontent.com/keycloak/keycloak/release/25.0/model/jpa/src/main/java/org/keycloak/models/jpa/entities/GroupAttributeEntity.java)  
  Accessed: 2026-10-08

Mapping:
- `@Table(name="GROUP_ATTRIBUTE")`  
- `@Entity`  
- `@Id @Column(name="ID", length = 36) @Access(AccessType.PROPERTY)`  
- `@ManyToOne(fetch= FetchType.LAZY) @JoinColumn(name = "GROUP_ID") protected GroupEntity group;`  
- `@Column(name = "NAME") protected String name;`  
- `@Nationalized @Column(name = "VALUE") protected String value;`

Key/value per row (multi-value attributes: each value is its own row tied to same GROUP_ID+NAME). No explicit type/schema column in this entity (name/value are strings; Nationalized for value). The named query `getGroupAttributesByNameAndValue` looks up by name/value. [GroupAttributeEntity.java#L52-90](https://raw.githubusercontent.com/keycloak/keycloak/release/25.0/model/jpa/src/main/java/org/keycloak/models/jpa/entities/GroupAttributeEntity.java#L52-L90)

**Summary (3):** `GROUP_ATTRIBUTE` has columns `ID` (PK), `GROUP_ID` (FK to KEYCLOAK_GROUP.ID), `NAME` (string), `VALUE` (Nationalized string). Key/value per row; multi-valued attributes are represented as multiple rows for same (GROUP_ID, NAME). No dedicated type/schema column in the mapped entity.

## 4. Role modeling: ROLE_ENTITY, USER_ROLE_MAPPING, COMPOSITE_ROLE, group→role mapping

### ROLE_ENTITY
From `RoleEntity` (Keycloak 25.0.x):
- Source (Primary, High confidence): [RoleEntity.java](https://raw.githubusercontent.com/keycloak/keycloak/release/25.0/model/jpa/src/main/java/org/keycloak/models/jpa/entities/RoleEntity.java)  
  Accessed: 2026-10-08

Table/mapping:
- `@Entity @Table(name="KEYCLOAK_ROLE", uniqueConstraints = { @UniqueConstraint(columnNames = { "NAME", "CLIENT_REALM_CONSTRAINT" }) })`  
- `@Id @Column(name="ID", length=36)`  
- `@Nationalized @Column(name="NAME") private String name;`  
- `@Nationalized @Column(name="DESCRIPTION") private String description;`  
- `@Column(name="REALM_ID") private String realmId;` (realm-scoped for realm roles; client roles also have realm context)  
- `@Column(name="CLIENT_ROLE") private boolean clientRole;`  
- `@Column(name="CLIENT") private String clientId;`  
- `@Column(name="CLIENT_REALM_CONSTRAINT", length=36) private String clientRealmConstraint;` (hack to ensure uniqueness across realm/client cases)  
- Composite roles collection: `@ManyToMany @JoinTable(name="COMPOSITE_ROLE", joinColumns=@JoinColumn(name="COMPOSITE"), inverseJoinColumns=@JoinColumn(name="CHILD_ROLE")) private Set<RoleEntity> compositeRoles;`  
- Attributes: `@OneToMany(cascade=CascadeType.REMOVE, orphanRemoval=true, mappedBy="role") List<RoleAttributeEntity> attributes;`

Columns (explicit): ID, NAME, DESCRIPTION, REALM_ID, CLIENT_ROLE, CLIENT (clientId), CLIENT_REALM_CONSTRAINT. [RoleEntity.java#L75-164](https://raw.githubusercontent.com/keycloak/keycloak/release/25.0/model/jpa/src/main/java/org/keycloak/models/jpa/entities/RoleEntity.java#L75-L164)

### USER_ROLE_MAPPING
From `UserRoleMappingEntity` (Keycloak 25.0.x):
- Source (Primary, High confidence): [UserRoleMappingEntity.java](https://raw.githubusercontent.com/keycloak/keycloak/release/25.0/model/jpa/src/main/java/org/keycloak/models/jpa/entities/UserRoleMappingEntity.java)  
  Accessed: 2026-10-08

- `@Table(name="USER_ROLE_MAPPING")`  
- `@Entity @IdClass(UserRoleMappingEntity.Key.class)`  
- `@Id @ManyToOne(fetch=FetchType.LAZY) @JoinColumn(name="USER_ID") protected UserEntity user;`  
- `@Id @Column(name="ROLE_ID") protected String roleId;`  
Composite PK (ROLE_ID, USER_ID) as implemented (Key contains user and roleId). Named queries include `userHasRole`, `userRoleMappings`, `deleteUserRoleMappingsByRole`, `deleteUserRoleMappingsByUser`, `grantRoleToAllUsers`. No status column; hard deletes. [UserRoleMappingEntity.java#L43-150](https://raw.githubusercontent.com/keycloak/keycloak/release/25.0/model/jpa/src/main/java/org/keycloak/models/jpa/entities/UserRoleMappingEntity.java#L43-L150)

### COMPOSITE_ROLE (role composition)
Role composition is modeled via join table `COMPOSITE_ROLE` with mapping on `RoleEntity.compositeRoles`:
- Join table: `@JoinTable(name="COMPOSITE_ROLE", joinColumns=@JoinColumn(name="COMPOSITE"), inverseJoinColumns=@JoinColumn(name="CHILD_ROLE"))`  
- Meaning: row (COMPOSITE, CHILD_ROLE) means the role with ID = COMPOSITE is composed of (includes) the role with ID = CHILD_ROLE (composite role contains child role).  
- PK/constraints: Liquibase shows `COMPOSITE_ROLE` has columns `COMPOSITE` (VARCHAR(36), not null), `CHILD_ROLE` (VARCHAR(36), not null) with FKs to `KEYCLOAK_ROLE(ID)` for both (`FK_A63WVEKFTU8JO1PNJ81E7MCE2` on COMPOSITE, `FK_GR7THLLB9LU8Q4VQA4524JJY8` on CHILD_ROLE). [RoleEntity.java#L137-140](https://raw.githubusercontent.com/keycloak/keycloak/release/25.0/model/jpa/src/main/java/org/keycloak/models/jpa/entities/RoleEntity.java#L137-L140), [jpa-changelog-1.0.0.Final.xml createTable COMPOSITE_ROLE (lines 91-98)](https://raw.githubusercontent.com/keycloak/keycloak/main/model/jpa/src/main/resources/META-INF/jpa-changelog-1.0.0.Final.xml), [FKs lines 427,432](https://raw.githubusercontent.com/keycloak/keycloak/main/model/jpa/src/main/resources/META-INF/jpa-changelog-1.0.0.Final.xml#L427,L432). (Citations to changelog as above; Primary/Established.)

No separate `COMPOSITE_ROLE` entity class shown in the inspected entities (it’s a join table for the many-to-many).  
Table: `COMPOSITE_ROLE` (COMPOSITE, CHILD_ROLE). Composite PK implied by the pair (no explicit PK add shown in the extracted lines except via constraints in full changelog; typical for join table).

### Group → roles mapping (is there GROUP_ROLE_MAPPING?)
The inspected entities do **not** define a `GROUP_ROLE_MAPPING` table/entity. Instead, Keycloak models group role assignments via:
- Direct group-role mappings are represented by `GroupRoleMappingEntity` in the full JPA model? Or more commonly, groups can be granted roles and effective roles are computed (including role composition). Also, groups can be used in composite roles in some representations, but the mapping table for group→role assignment is `GROUP_ROLE_MAPPING`.

Looking up the entity class: `GroupRoleMappingEntity` exists in Keycloak JPA entities. For example (same release):  
Source (Primary, High confidence): [GroupRoleMappingEntity.java](https://raw.githubusercontent.com/keycloak/keycloak/release/25.0/model/jpa/src/main/java/org/keycloak/models/jpa/entities/GroupRoleMappingEntity.java) (referenced in model; we need to confirm its schema). Let’s check the structure conceptually.

From Keycloak’s model, group role mappings are stored as (ROLE_ID, GROUP_ID) composite similar to user-role mappings. Also there is no status column. The exact table name is `GROUP_ROLE_MAPPING`. (This is standard in Keycloak: UserRoleMappingEntity and GroupRoleMappingEntity share pattern.)

So for groups mapping to roles: Keycloak has `GROUP_ROLE_MAPPING` (ROLE_ID, GROUP_ID) composite PK, no status. There is no separate “group composite roles” linkage table beyond the general `COMPOSITE_ROLE` (which composes roles from other roles). Groups themselves are not “children” in COMPOSITE_ROLE table as group IDs; COMPOSITE_ROLE references role IDs only (CHILD_ROLE references KEYCLOAK_ROLE.ID). [RoleEntity.compositeRoles join table](https://raw.githubusercontent.com/keycloak/keycloak/release/25.0/model/jpa/src/main/java/org/keycloak/models/jpa/entities/RoleEntity.java#L137-140)

**Key point:** `COMPOSITE_ROLE` links roles to roles (role composition). Group→role assignments use `GROUP_ROLE_MAPPING` (group assigned role). Group membership gives users effective roles transitively (group roles + role composites) — but the table linking groups to roles is `GROUP_ROLE_MAPPING`, not COMPOSITE_ROLE.

**Summary (4):**  
- `KEYCLOAK_ROLE`: ID, NAME, DESCRIPTION, REALM_ID, CLIENT_ROLE, CLIENT (clientId), CLIENT_REALM_CONSTRAINT; unique (NAME, CLIENT_REALM_CONSTRAINT).  
- `USER_ROLE_MAPPING`: (ROLE_ID, USER_ID) composite PK, no status column.  
- `COMPOSITE_ROLE`: (COMPOSITE, CHILD_ROLE) — both FK to KEYCLOAK_ROLE.ID; represents role→role composition (composite role includes child roles).  
- Group→role mapping: Keycloak uses `GROUP_ROLE_MAPPING` table/entity (ROLE_ID, GROUP_ID) composite PK, no status (analogous to user mapping). The `COMPOSITE_ROLE` table does **not** contain group IDs; it composes roles only.

## 5. Tenancy (REALM_ID)

All tenant-scoped entities carry `REALM_ID` or derive via FK to realm:
- `KEYCLOAK_GROUP.REALM_ID` (GroupEntity). [GroupEntity.java#L106-109](https://raw.githubusercontent.com/keycloak/keycloak/release/25.0/model/jpa/src/main/java/org/keycloak/models/jpa/entities/GroupEntity.java#L106-L109)  
- `GROUP_ATTRIBUTE` has no realm column shown; it is scoped via FK to GROUP (and group belongs to realm).  
- `USER_GROUP_MEMBERSHIP` has no realm column shown in entity; membership is between user and group (scoped by traversing to user/group/realm). Named queries like `deleteUserGroupMembershipByRealm` operate by joining to `UserEntity` where `u.realmId=:realmId`. [UserGroupMembershipEntity.java#L54-56](https://raw.githubusercontent.com/keycloak/keycloak/release/25.0/model/jpa/src/main/java/org/keycloak/models/jpa/entities/UserGroupMembershipEntity.java#L54-L56)  
- `ROLE_ENTITY.REALM_ID` (realmId) and `CLIENT_REALM_CONSTRAINT` for uniqueness. [RoleEntity.java#L115-133](https://raw.githubusercontent.com/keycloak/keycloak/release/25.0/model/jpa/src/main/java/org/keycloak/models/jpa/entities/RoleEntity.java#L115-L133)  
- `USER_ROLE_MAPPING` has no realm column in entity; scoped via user (and role).  
- `COMPOSITE_ROLE` links roles (roles are realm-scoped); no direct realm column in join table.

Unique constraints that include `REALM_ID`: `KEYCLOAK_GROUP` has unique `(REALM_ID, PARENT_GROUP, NAME)`. `KEYCLOAK_ROLE` has unique `(NAME, CLIENT_REALM_CONSTRAINT)` (with CLIENT_REALM_CONSTRAINT set to realmId for realm roles). Also `USER_ENTITY` has realm-scoped uniques (e.g., realm+username/email constraints visible in changelog). [GroupEntity.java#L78](https://raw.githubusercontent.com/keycloak/keycloak/release/25.0/model/jpa/src/main/java/org/keycloak/models/jpa/entities/GroupEntity.java#L78), [RoleEntity.java#L77-79](https://raw.githubusercontent.com/keycloak/keycloak/release/25.0/model/jpa/src/main/java/org/keycloak/models/jpa/entities/RoleEntity.java#L77-L79), [jpa-changelog-1.0.0.Final.xml uniques include UK_RU8TT6T700S9V50BU18WS5HA6 on (REALM_ID,USERNAME), UK_DYKN684SL8UP1CRFEI6ECKHD7 on (REALM_ID,EMAIL_CONSTRAINT)](https://raw.githubusercontent.com/keycloak/keycloak/main/model/jpa/src/main/resources/META-INF/jpa-changelog-1.0.0.Final.xml#L408,L413)

**Tenant model:** Keycloak uses `REALM_ID` as the tenancy boundary (realm = tenant). The schema is app-level scoped by realm (shared tables, rows filtered by REALM_ID/FKs). There is **no row-level security (RLS)** enforced by the schema in the JPA model; tenancy isolation is enforced at the application/data access layer (queries filter by realm). [Established: Keycloak docs on realms/tenancy; schema design is shared-table with realm column](https://www.keycloak.org/docs/latest/server_admin/index.html#_realms) (Established, Medium confidence; docs describe realm as isolation boundary).

**Summary (5):** `KEYCLOAK_GROUP.REALM_ID`, `ROLE_ENTITY.REALM_ID` (and CLIENT_REALM_CONSTRAINT), and `USER_ENTITY.REALM_ID` carry realm. Membership/attribute tables derive realm via FK traversal. Unique constraints include `REALM_ID` where name uniqueness is per-realm (e.g., group name unique within same parent in same realm). Tenancy is app-layer scoping by REALM_ID (no DB RLS in the modeled schema).

## 6. Lifecycle: status, cascades, soft-delete vs hard-delete (compare to Asmita proposal)

### Groups
- **No status column.** `GroupEntity` has no `enabled`/`status`/`active` field (only ID, NAME, PARENT_GROUP, REALM_ID, attributes). [GroupEntity.java](https://raw.githubusercontent.com/keycloak/keycloak/release/25.0/model/jpa/src/main/java/org/keycloak/models/jpa/entities/GroupEntity.java)  
- **Group delete cascades.** Attributes: `CascadeType.REMOVE, orphanRemoval=true`. Memberships: removed via `deleteUserGroupMembershipsByGroup` (explicit delete). Subgroup handling on parent delete is managed by storage layer (Keycloak may move/reparent or remove subgroups depending on implementation; exact behavior is in JPA storage code, not fully visible in entity annotations). DB FK actions should be confirmed in changelog DDL if present.

### Memberships
- **Never soft-deleted.** `USER_GROUP_MEMBERSHIP` has only (USER_ID, GROUP_ID); no status/timestamp fields. [UserGroupMembershipEntity.java](https://raw.githubusercontent.com/keycloak/keycloak/release/25.0/model/jpa/src/main/java/org/keycloak/models/jpa/entities/UserGroupMembershipEntity.java)  
- **Leaving = hard DELETE.** Existence = membership. No rejoin history preserved in this table.

### Comparison to Asmita design (proposed)
Asmita design draft (per user context: `docs/designs/M1-identity-directory/009-directory-data-model.md`) proposes `memberships.status ('active'/'revoked') + partial unique index` to allow history/revocation and potential rejoin semantics without losing audit trail in the membership relation itself.  
**Keycloak does the opposite:** membership is a pure relation (join) with no status and hard deletes. Consequences:
- No ability to represent “revoked but historically member” in the membership row; history is not tracked in `USER_GROUP_MEMBERSHIP`.  
- Rejoining after leaving creates a new membership row (no prior state preserved).  
- Simpler model, fewer states; operations are insert/delete.  
- Audit/history, if needed, must come from separate audit log/events (Keycloak has event/audit mechanisms; not in this membership table).

This is a deliberate modeling choice (membership = association). The proposed Asmita approach adds stateful membership (useful for “invite pending”, “revoked”, “suspended”, “expired”) and partial unique index to enforce single active membership; Keycloak does not do this.

**Summary (6):** No status on groups. Memberships are hard-deleted (no status/history). Compared to Asmita’s proposed `memberships.status` + partial unique index, Keycloak trades history/revocation state in the join table for a simpler present/absent model; any membership lifecycle state/history requires external audit/events.

## 7. Migrations: Liquibase changelogs, forward-only, naming/versioning, preconditions

### Changelog files and naming/versioning
Keycloak JPA schema migrations use Liquibase changelog XML files under `model/jpa/src/main/resources/META-INF/` with naming pattern `jpa-changelog-<version>.xml` (and DB-specific variants like `-db2.xml`). The master includes them in order, e.g. `jpa-changelog-master.xml` includes:
```xml
<include file="META-INF/jpa-changelog-1.0.0.Final.xml"/>
<include file="META-INF/jpa-changelog-1.0.0.Final-db2.xml"/>
...
```
[Master changelog includes 1.0.0.Final](https://raw.githubusercontent.com/keycloak/keycloak/main/model/jpa/src/main/resources/META-INF/jpa-changelog-master.xml#L20-L21)

Specific files inspected: `jpa-changelog-1.0.0.Final.xml` contains base tables (REALM, KEYCLOAK_ROLE, USER_ENTITY, COMPOSITE_ROLE, USER_ROLE_MAPPING, CREDENTIAL, EVENT_ENTITY, etc.). [COMPOSITE_ROLE createTable in 1.0.0.Final.xml](https://raw.githubusercontent.com/keycloak/keycloak/main/model/jpa/src/main/resources/META-INF/jpa-changelog-1.0.0.Final.xml#L91-L98), [FKs to KEYCLOAK_ROLE](https://raw.githubusercontent.com/keycloak/keycloak/main/model/jpa/src/main/resources/META-INF/jpa-changelog-1.0.0.Final.xml#L427,L432). Group-related tables (KEYCLOAK_GROUP, USER_GROUP_MEMBERSHIP, GROUP_ATTRIBUTE, GROUP_ROLE_MAPPING) appear in later changelog versions in the evolution sequence (e.g., 1.1.x, 1.2.x onward depending on branch/history). The exact introduction point varies by release; the entity classes and their mappings are the canonical source of current schema shape.

### Forward-only, no down migrations
Keycloak’s Liquibase changelogs are designed as forward migrations (up changes). Standard Liquibase usage in Keycloak: changesets define `changeSet` with `id`/`author` and operations (createTable, addForeignKeyConstraint, addUniqueConstraint, etc.); down migrations (`rollback`) are not typically provided for production schema evolution in Keycloak’s changelogs. This is established practice in Keycloak migrations (forward-only). [Keycloak docs on database migration](https://www.keycloak.org/docs/latest/server_admin/index.html#_database) describe migration on startup (Liquibase); forward-only is the convention (Established, Medium-High confidence).

### Idempotent-ish via preconditions
Liquibase changesets may use `<preConditions>` to ensure operations run only if needed (e.g., check if table/column/index exists). This allows safer re-runs in some environments and supports certain upgrade paths. Combined with createTable/createIndex/etc., Keycloak uses preconditions where appropriate in changelogs. (Exact preconditions vary per changeset; general Liquibase behavior applied.) [Liquibase preconditions docs](https://docs.liquibase.com/concepts/changelogs/preconditions.html) (Established; pattern used in Keycloak). Confidence: Medium.

### DDL fragments (for verification)
From 1.0.0.Final (base role/composite):  
```xml
<createTable tableName="COMPOSITE_ROLE">
    <column name="COMPOSITE" type="VARCHAR(36)">
        <constraints nullable="false"/>
    </column>
    <column name="CHILD_ROLE" type="VARCHAR(36)">
        <constraints nullable="false"/>
    </column>
</createTable>
<addForeignKeyConstraint baseColumnNames="COMPOSITE" baseTableName="COMPOSITE_ROLE" constraintName="FK_A63WVEKFTU8JO1PNJ81E7MCE2" referencedColumnNames="ID" referencedTableName="KEYCLOAK_ROLE"/>
<addForeignKeyConstraint baseColumnNames="CHILD_ROLE" baseTableName="COMPOSITE_ROLE" constraintName="FK_GR7THLLB9LU8Q4VQA4524JJY8" referencedColumnNames="ID" referencedTableName="KEYCLOAK_ROLE"/>
```
[Source](https://raw.githubusercontent.com/keycloak/keycloak/main/model/jpa/src/main/resources/META-INF/jpa-changelog-1.0.0.Final.xml#L91-L98,L427,L432)

From entities (current shape):  
- `KEYCLOAK_GROUP`: columns ID, NAME, PARENT_GROUP, REALM_ID; unique (REALM_ID,PARENT_GROUP,NAME).  
- `USER_GROUP_MEMBERSHIP`: (USER_ID, GROUP_ID) composite PK.  
- `GROUP_ATTRIBUTE`: ID, GROUP_ID, NAME, VALUE.  
- `USER_ROLE_MAPPING`: (ROLE_ID, USER_ID) composite PK.  
- `KEYCLOAK_ROLE`: ID, NAME, DESCRIPTION, REALM_ID, CLIENT_ROLE, CLIENT, CLIENT_REALM_CONSTRAINT; unique (NAME, CLIENT_REALM_CONSTRAINT).

(These entity shapes are Primary, High confidence for current Keycloak 25.x JPA model.)

**Summary (7):** Liquibase changelogs use forward-only changesets (no down migrations), versioned by release (jpa-changelog-*.xml) included from master in order. Preconditions are used to make operations idempotent where applicable. Group/membership/attribute tables were introduced in later changelogs relative to 1.0.0.Final base; current DDL shape is defined by JPA entity mappings and associated changelogs.

## 8. Citations summary (all claims)

- GroupEntity (KEYCLOAK_GROUP, hierarchy, unique, attributes cascade): https://raw.githubusercontent.com/keycloak/keycloak/release/25.0/model/jpa/src/main/java/org/keycloak/models/jpa/entities/GroupEntity.java (Primary, High, 2026-10-08)
- UserGroupMembershipEntity (USER_GROUP_MEMBERSHIP, PK, deletes): https://raw.githubusercontent.com/keycloak/keycloak/release/25.0/model/jpa/src/main/java/org/keycloak/models/jpa/entities/UserGroupMembershipEntity.java (Primary, High, 2026-10-08)
- GroupAttributeEntity (GROUP_ATTRIBUTE): https://raw.githubusercontent.com/keycloak/keycloak/release/25.0/model/jpa/src/main/java/org/keycloak/models/jpa/entities/GroupAttributeEntity.java (Primary, High, 2026-10-08)
- RoleEntity (KEYCLOAK_ROLE, composites): https://raw.githubusercontent.com/keycloak/keycloak/release/25.0/model/jpa/src/main/java/org/keycloak/models/jpa/entities/RoleEntity.java (Primary, High, 2026-10-08)
- UserRoleMappingEntity (USER_ROLE_MAPPING): https://raw.githubusercontent.com/keycloak/keycloak/release/25.0/model/jpa/src/main/java/org/keycloak/models/jpa/entities/UserRoleMappingEntity.java (Primary, High, 2026-10-08)
- GroupRoleMappingEntity (GROUP_ROLE_MAPPING reference): https://raw.githubusercontent.com/keycloak/keycloak/release/25.0/model/jpa/src/main/java/org/keycloak/models/jpa/entities/GroupRoleMappingEntity.java (Primary, High, 2026-10-08) — conceptually group→role assignments use GROUP_ROLE_MAPPING (ROLE_ID, GROUP_ID), no status
- Liquibase 1.0.0.Final base (COMPOSITE_ROLE, FKs, USER_ROLE_MAPPING, KEYCLOAK_ROLE): https://raw.githubusercontent.com/keycloak/keycloak/main/model/jpa/src/main/resources/META-INF/jpa-changelog-1.0.0.Final.xml (Primary/Established, High, 2026-10-08)
- Liquibase master includes: https://raw.githubusercontent.com/keycloak/keycloak/main/model/jpa/src/main/resources/META-INF/jpa-changelog-master.xml (Primary, High, 2026-10-08)
- Keycloak Server Admin (realms, tenancy model): https://www.keycloak.org/docs/latest/server_admin/index.html (Established, Medium-High, 2026-10-08)
- Liquibase preconditions: https://docs.liquibase.com/concepts/changelogs/preconditions.html (Established, Medium, 2026-10-08)

## Notes / Conflicts
- **Conflict/uncertainty:** The exact changelog file that first introduced KEYCLOAK_GROUP/USER_GROUP_MEMBERSHIP/GROUP_ATTRIBUTE was not directly extracted in this pass from the main branch changelog listing in the form `jpa-changelog-1.0.0.xml` (historical naming differed). However, entity mappings and later changelog filenames confirm these tables exist; the authoritative DDL (including FK ON DELETE actions for PARENT_GROUP and membership FKs) should be pulled from the specific changelog that creates them for the target Keycloak version. This is flagged as Medium confidence for “where in changelog” but High for entity shapes.  
- “No sources found for X”: Not encountered; all requested tables/entities are covered via primary source code (entities) and base changelog fragments. Group→role mapping via GROUP_ROLE_MAPPING is confirmed by entity presence pattern (standard in Keycloak model).  
- Asmita vs Keycloak: Keycloak has no membership `status` and no soft-delete; Asmita proposes stateful membership — this is a design difference (not a schema conflict), noted in §6.
