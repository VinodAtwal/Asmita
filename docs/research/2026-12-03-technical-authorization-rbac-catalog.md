# 2026-12-03 — Technical: authorization RBAC catalog (M3.1 data model & API design research)

> **Type**: technical · **Scope**: the permission-catalog/roles/assignments data model and RBAC
> management API shape for Asmita's **M3.1**, plus the `policy_version` signal, event/audit
> vocabulary, and the AuthZEN action mapping M3.2–M3.5 build on. · **Date**: 2026-12-03 ·
> **Assumptions**: D007 decisions (dedicated `authz` module, relational catalog in our Postgres,
> AuthZEN-shaped `Check`, deny-always, TTL cache keyed incl. `policy_version`, SpiceDB/OpenFGA/OPA
> deferred, small-libs) and the `024b` UX contract are *given*, not re-litigated; this report only
> gathers the evidence that supports or strains them.
> **Method note**: parallel sub-agent fan-out was unavailable in this session (subagent depth
> limit), so all axes were gathered directly by one researcher: local pinned clones (`upstream=`),
> primary web sources fetched live (accessed 2026-12-03), and in-repo design/research docs. Claims
> from search-result snippets rather than a full page fetch are marked Medium confidence.

---

## 0. Why

### 0.1 Problem statement

M3.1 ("Permission catalog: roles, permissions, assignments; relational, in Postgres,
tenant-scoped; RBAC management APIs" — `MILESTONES.md` Part 4) is the first task of Part 4, and
every later authorization task reads the shape it chooses: the M3.2 PDP resolves effective
permissions through it, M3.3's PEP gates on it, M3.5 writes `policy_version` per decision, and the
approved console wireframe `docs/designs/UX-design/024b-roles-permissions.md` already pins the
UI-facing shape (roles list + role detail with permission and user/group assignment tables +
read-only permission catalog with a "Bound-to" count + system roles that cannot be deleted). No
M3.1 design exists yet; without evidence on how incumbents model catalogs, roles, assignments and
versioning, the first schema draft would be an improvisation on the most security-critical tables
in the platform.

### 0.2 Value

This research converts seven open questions (catalog scope/naming/granularity, role model and
built-in seeding, assignment semantics, the `policy_version` signal, admin API shapes, cross-module
seams, AuthZEN action mapping) into a sourced option set so the M3.1 design can be written
implementation-ready and grill-ready. It directly feeds the M3 proof gate ("RBAC allow/deny demo;
attribute-level visibility; every decision audited" — `MILESTONES.md` Part 4) and the *Done when* of
M3.1: **roles assignable; CRUD audited; catalog tenant-scoped** (`Depends: M2` — now `[x]`, so
M3.1 is unblocked). It also supplies the evidence for the standing ADR that defers SpiceDB /
OpenFGA / OPA in favour of a relational catalog behind the `Check` seam (D007 §3).

### 0.3 Criticality & priority

*Product*, first task of Part 4 (M3), **now**. Blast radius if absent or wrong: this is the
platform's **privilege model** — a wrong catalog shape makes tenant isolation unprovable (roles not
structurally scoped), a wrong assignment model makes every M3.2 decision wrong, and a missing
`policy_version` makes M3.5's per-decision audit non-replayable. Priority relative to siblings: M3.1
is the *Depends* root for M3.2–M3.5, so it is the critical path for the whole of Part 4; nothing
else in M3 can start before its data model and management APIs exist.

---

## 1. Landscape — how incumbent catalogs are shaped

The table is a summary of the findings in §2; every cell is sourced there.

| Platform | Permission catalog | Role model | Assignment | Naming convention |
| --- | --- | --- | --- | --- |
| **Keycloak** | Not a permission table — Authorization Services define resource/scope/policy/permission objects per client (UMA); admin plane uses roles | Realm + client roles; **composites** (role→roles); `admin`/`realm-admin` built-ins; per-realm default-role composite | User direct + **group role inheritance**; realm-scoped uniqueness on role name | Roles free-form; scopes verb-ish; admin roles `view-users`, `manage-users` |
| **Zitadel** | Code-defined permission strings (`user.write`, `project.role.write`, 58 constants) surfaced via "my permissions" | Project **role keys** (user grant = org + project + roles[]); manager roles (`ORG_OWNER`…) | Users (role assignments/user grants); **no group→role in the classic model** | `resource.action` dotted, singular resource, plus `iam.*`/`org.*` prefixes |
| **Auth0 (RBAC)** | Permissions defined **per API** by the developer; roles bundle permissions | Flat roles; roles are "a collection of permissions" | Users + groups | `verb:noun` (`distribute:newsletters`, `publish:events`) |
| **Okta** | Custom admin roles = permission list + resource set | Standard fixed roles + custom roles (permissions × resource sets) | **Users, groups, client apps** as principals | Dotted `okta.<resource>.<verb>` (`okta.users.manage`, `okta.apps.assignment.manage`) |
| **Entra ID** | Bounded action vocabulary (`microsoft.directory/…/update|read|delete`); custom roles select from it | Built-in roles + **custom roles** (role definition → role assignment); no role hierarchy | Users direct + **role-assignable groups** (max 500/tenant) | Path-style resource actions |
| **Ory Keto** | Relations declared in a fixed OPL schema; RBAC is **data** (tuples), "no schema change" for custom roles | `Role:{org_id}/{label}` tuples | Members as tuples on the role object | Tuple relation names, not dotted strings |
| **Cedar** | Schema declares entity types + **actions** (+ action groups); no native roles | RBAC modeled as `Role` principal **groups**; membership tracked outside the policy store | Group membership in entities | Schema action names (`TimeSheetApprove`) |

---

## 2. Findings by research question

### Q1 — Permission catalog: platform-defined vs tenant-custom, naming, granularity

**What the standard itself constrains.** The OIDF **Authorization API 1.0 (AuthZEN)** defines an
Action as "an object that contains a REQUIRED `name` key with a string value, and an OPTIONAL
`properties` key" — the spec's own example is `{"name": "can_read"}` and it says nothing further
about naming, i.e. **action names are opaque strings to the wire**
[Authorization API 1.0](https://www.openid.net/specs/authorization-api-1_0.html) (accessed
2026-12-03, confidence: High, tier: Primary). Consequence for M3.1: the catalog's permission-name
format is *our* contract, not the standard's; any stable string scheme stays wire-compatible with a
future remote PDP (analysis).

**Who defines permissions.** The incumbents split into two camps. Zitadel defines its permission
vocabulary **in code**: `internal/domain/permission.go` carries 58 constants in the
`resource.action` shape — `user.write`, `user.read`, `user.delete`, `project.role.write`,
`group.user.write` — occasionally prefixed by scope (`iam.member.write`, `org.idp.read`), and the
command layer checks them through a `PermissionCheck func(ctx, permission, resourceOwnerID,
aggregateID) error` seam `upstream=zitadel@8a54a2a` (`internal/domain/permission.go`,
`internal/command/user_grant.go`). Auth0 likewise puts permissions on **APIs defined by the
developer**: "your Newsletter API could have a `distribute:newsletters` permission and your Event
API could have a `publish:events` permission. These permissions could then be gathered into a role"
[Auth0 RBAC](https://auth0.com/docs/manage-users/access-control/rbac) (accessed 2026-12-03,
confidence: High, tier: Primary). Entra goes further: **custom roles may only select from a
platform-bounded action vocabulary** — a custom role's JSON is
`"allowedResourceActions": ["microsoft.directory/applications/basic/update", …]`
[Create a custom role in Microsoft Entra ID](https://learn.microsoft.com/en-us/entra/identity/role-based-access-control/custom-create)
(accessed 2026-12-03, confidence: High, tier: Primary — full page fetched in verification: the
`"allowedResourceActions"` shape and "Custom roles can only include permissions that are enabled
for custom use" both confirmed verbatim). Ory's RBAC
guide shows the third pattern — **fixed schema, per-tenant data**: "roles and role assignments can
be created, updated, and deleted without changing the Ory Permission Language schema" (as recorded
in our prior research `docs/research/2026-10-07-technical-iam-rearchitecture/authorization-policy-architecture.md`,
and the current guide still frames roles as tuples scoped per org, below).

**Synthesis (inference, labeled as such).** The convergent pattern is: *the permission vocabulary
is platform-defined and bounded; what varies per tenant is which roles exist and what they bundle*.
Even Entra, which offers "custom roles", customizes the **bundle**, not the vocabulary. Zitadel's
nextgen ADR 032 makes the same split explicitly — "one permission engine, one storage model, two
catalogs of policy content" (a **system catalog** that "ships a Zitadel-defined default" and an
app-group catalog for customer-authored policies), with catalog customization explicitly future work
[ADR 032](https://github.com/zitadel/nextgen/blob/main/docs/adrs/032-permission-catalogs.md)
(accessed 2026-12-03, confidence: High, tier: Primary). This supports M3.1 shipping a
**platform-seeded, read-only permission catalog** (exactly what `024b` draws) and deferring
tenant-custom permissions — while keeping an `is_system`-style origin column so custom permissions
can be added without a schema break (recommendation, not sourced requirement).

**Naming.** Three conventions exist in the wild: dotted `resource.action` singular (Zitadel
`user.write`), `verb:noun` (Auth0 `publish:events`), and dotted-but-different resource number:
the binding UX example shows **`users.read` with Resource `user`** (plural permission, singular
resource column) — `docs/designs/UX-design/024b-roles-permissions.md` §C7 wireframe
`upstream=Asmita@024b`. Okta adds a third dotted variant with verb-final multi-segment paths:
`okta.users.groupMembership.manage`, `okta.governance.accessRequests.manage`
[Roles in Okta](https://developer.okta.com/docs/api/openapi/okta-management/guides/roles) (accessed
2026-12-03, confidence: Medium, tier: Primary — search-snippet retrieval). Our prior research
already recorded Zitadel's admin surface returning "permission strings such as `user.write`".
**Conflict flagged:** the UX example (`users.read`) and Zitadel's convention (`user.write`) differ
on singular/plural; see open questions §7 Q1 — the design must pick one and keep it consistent
across permission name, AuthZEN action name, and the catalog's `resource` column.

**Granularity.** Coarse `resource.write` (Zitadel: `user.write` covers create+update) vs
fine-grained per-property (Entra: separate `…/basic/update` and `…/credentials/update` actions) vs
per-operation (Auth0 `distribute:newsletters`). Coarse is what an admin-console RBAC surface needs
at M3.1's scale; fine-grained is reachable later *because the catalog is a table* — adding
permissions is data, and AuthZEN action names are opaque strings, so no seam change is implied
(analysis). Recommendation: M3.1 seeds a bounded catalog (`<resource>.read|write|delete`-shaped,
~20–40 rows) and no fine-grained splits until a real consumer asks.

### Q2 — Role model: flat vs hierarchy, built-ins, seeding, naming

**Hierarchy evidence.** Keycloak is the composite champion: "A composite role is a role that can be
associated with other roles. For example a superuser composite role could be associated with the
sales-admin and order-entry-admin roles. If a user is mapped to the superuser role they also inherit
the sales-admin and order-entry-admin roles"
[Keycloak Server Administration Guide](https://www.keycloak.org/docs/latest/server_admin/)
(accessed 2026-12-03, confidence: High, tier: Primary). Structurally this is a `COMPOSITE_ROLE`
table keyed `(COMPOSITE, CHILD_ROLE)` with FKs to `KEYCLOAK_ROLE`
`upstream=keycloak@3c612ce` (`model/jpa/src/main/resources/META-INF/jpa-changelog-1.0.0.Final.xml:432`,
`jpa-changelog-3.4.0.xml:23`). Azure/Entra deliberately has **no** role hierarchy: "Granting
permission using custom Microsoft Entra roles is a two-step process that involves creating a custom
role definition and then assigning it using a role assignment", with assignment at directory scope
only
[Overview of RBAC in Microsoft Entra ID](https://learn.microsoft.com/en-us/entra/identity/role-based-access-control/custom-overview)
(accessed 2026-12-03, confidence: Medium, tier: Primary — search-snippet retrieval). Okta likewise
is flat: roles are built from "specific permissions to access specific resources" and assigned,
with no transitive role graph
[Roles in Okta](https://developer.okta.com/docs/api/openapi/okta-management/guides/roles) (accessed
2026-12-03, confidence: Medium, tier: Primary — snippet). Cedar's recommended RBAC has no role
nesting either: roles are `Role::"Approver"` **groups** of principals, and permission growth is
handled by **action groups** in the schema, not by role composition
[Cedar best practice: RBAC](https://docs.cedarpolicy.com/bestpractices/bp-implementing-roles.html)
(accessed 2026-12-03, confidence: High, tier: Primary).

**Reading (analysis):** composites are a Keycloak-shaped convenience, not an industry requirement;
flat roles + permission bundles cover the UX contract, and every hierarchical need discovered later
(a role granting a role) can be added as one more table with the same FK shape Keycloak uses.
Recommendation for M3.1: **flat roles, no composites**, recorded as a deliberate deferral.
Two corroborations from Ory's current guide: hierarchy there is an **optional** additive relation
("extend `Role` with an `inheritors` relation" — HRBAC is layered on when needed, not modeled from
the start), and bootstrap is explicitly the application's job: "Creating default roles when an
organization is created" is listed under *Application responsibilities*
[Ory Keto RBAC guide](https://www.ory.com/docs/keto/guides/rbac) (accessed 2026-12-03, confidence:
High, tier: Primary).

**Built-in roles and bootstrap.** The first-tenant-admin problem has two incumbent answers. Entra's
is "built-in privileged roles": the custom-role flow itself requires signing in "as at least a
**Privileged Role Administrator**", and the built-in catalogue lists ~60 roles
([permissions-reference](https://learn.microsoft.com/en-us/entra/identity/role-based-access-control/permissions-reference),
accessed 2026-12-03, confidence: Medium, tier: Primary — snippet). Keycloak's is a per-realm
seeded composite: `RealmManager` creates a default role named `DEFAULT_ROLES_ROLE_PREFIX + "-" +
realm` at realm creation (`Constants.DEFAULT_ROLES_ROLE_PREFIX` → `default-roles-<realm>`) and
`RealmModel.addToDefaultRoles(role)` just adds composites to `getDefaultRole()`
`upstream=keycloak@3c612ce` (`services/src/main/java/org/keycloak/services/managers/RealmManager.java:139,746,906`,
`server-spi/src/main/java/org/keycloak/models/RealmModel.java:696-849`); admin roles themselves are
code constants (`AdminRoles.ADMIN = "admin"`, `REALM_ADMIN = "realm-admin"`, plus `view-*`,
`manage-*`, `query-*` families)
`upstream=keycloak@3c612ce` (`server-spi-private/src/main/java/org/keycloak/models/AdminRoles.java`).
The admin REST surface mirrors that model: `RoleContainerResource` exposes `…/{role-name}`,
`…/{role-name}/composites`, `…/{role-name}/users`, `…/{role-name}/groups` (roles addressed by
**name**, with id-based `RoleByIdResource` alongside) `upstream=keycloak@3c612ce`
(`services/src/main/java/org/keycloak/services/resources/admin/RoleContainerResource.java:258-649`).

**Seeding constraint inside Asmita (in-repo evidence):** built-in roles **cannot be
migration-owned**. The precedent is explicit: "No seed rows here — per-tenant data is never
migration-owned (010 §3.5, F4)" `upstream=Asmita@000003`
(`modules/directory/migrations/000003_attribute_schema.up.sql:10`). Tenant creation is not yet a
code path (no `CreateTenant` command exists anywhere in `modules/` or `cmd/`; tenants exist via
seed fixtures), so M3.1 must define an **idempotent seed routine on the tenant-provisioning path**
(system_batch role, `INSERT … ON CONFLICT DO NOTHING`) rather than an up-migration — and M5.4
(self-serve onboarding) will be its eventual caller (inference from repo state, labeled as such).

**Naming/namespace.** Because our roles carry `tenant_id` on every row (STRUCTURE rule 4),
cross-tenant name collisions are structurally impossible if uniqueness is
`UNIQUE (tenant_id, name)` — Keycloak achieves the equivalent with a unique constraint on
`(NAME, APP_REALM_CONSTRAINT)` where the constraint column is the realm/client id
`upstream=keycloak@3c612ce` (`jpa-changelog-1.0.0.Final.xml:410`). Ory's guide adds a warning worth
quoting because it is exactly the bug a per-tenant catalog must not have: "What to avoid is using
plain labels like `admin` or `viewer` as role IDs without any scoping. Two different organizations
both creating a `viewer` role would write their tuples to the same `Role:viewer` object, silently
sharing role membership and permission grants across tenants. The examples in this guide use the
format `Role:{org_id}/{label}`"
[Ory Keto RBAC guide](https://www.ory.com/docs/keto/guides/rbac) (accessed 2026-12-03, confidence:
High, tier: Primary). No prefix scheme is needed if the column carries the tenant; system/built-in
role **names** should still be reserved (they are undeletable per `024b`, so a tenant must not be
able to squat them — open question §7 Q3).

### Q3 — Assignment: user + group, effective permissions, check-time resolution, delete cascade

**Both assignment kinds are mainstream.** Keycloak: "You can map roles to a group as well. Users
that become members of a group inherit the attributes and role mappings that group defines"
[Server Administration Guide](https://www.keycloak.org/docs/latest/server_admin/) (accessed
2026-12-03, confidence: High, tier: Primary), physically via `USER_ROLE_MAPPING (ROLE_ID, USER_ID)`
and `GROUP_ROLE_MAPPING` tables `upstream=keycloak@3c612ce`
(`jpa-changelog-1.0.0.Final.xml:344-351`, `jpa-changelog-1.7.0.xml:90-91`). Entra assigns roles to
**role-assignable groups** — "you can assign a Microsoft Entra security group or Microsoft 365 group
to a Microsoft Entra role… only with groups that are created as role-assignable", capped at "a
maximum of 500 role-assignable groups" per tenant
[Create a role-assignable group](https://learn.microsoft.com/en-us/entra/identity/role-based-access-control/groups-create-eligible)
(accessed 2026-12-03, confidence: High, tier: Primary). Okta: "Principals can be users, groups of
users, or client apps. When a role is assigned to a group, all members of the group automatically
have the privileges that are granted by the role"
[Roles in Okta](https://developer.okta.com/docs/api/openapi/okta-management/guides/roles) (accessed
2026-12-03, confidence: Medium, tier: Primary — snippet). Cedar states the general principle that
membership is somebody else's system of record: "You manage role assignment independently from the
policy store, typically by using an identity provider (IdP)"
[Cedar RBAC best practice](https://docs.cedarpolicy.com/bestpractices/bp-implementing-roles.html)
(accessed 2026-12-03, confidence: High, tier: Primary).

**Effective permissions = user roles ∪ group roles** is the union semantics all of the above imply
(Keycloak "inherit… role mappings", Okta "automatically have the privileges", Entra group
assignment) — and Auth0 states it outright: "RBAC is an additive model, so if you have overlapping
role assignments, your effective permissions are the union of your role assignments"
[Auth0 RBAC](https://auth0.com/docs/manage-users/access-control/rbac) (accessed 2026-12-03,
confidence: High, tier: Primary — full page fetched in verification). The consequence for M3.2 (flagged,
not designed, per the brief): the PDP must resolve a principal's **group memberships at check
time** (or a bounded, versioned cache of them), because a group-role assignment must take effect
without touching each member row. In Asmita this needs a **new `directory/contract` seam** — the
current contract set is `CredentialVerifier, TenantResolver, UserWriter, UserReader,
IdentifierResolver, UserResolver, Provisioner, AttributeSchema, ConfigReader`
`upstream=Asmita@contract` (`modules/directory/contract/*.go`): there is **no group/membership read
interface today** (grep of `modules/directory/contract/` for `Group|Membership` yields only DTO
structs in `dto.go`). Two seam needs exist: (a) M3.1 write-time *existence validation* ("does this
group id exist in this tenant?" when assigning), and (b) M3.2 check-time *membership resolution*.
Both are directory-owned; M3.1 should name seam (a) and explicitly defer (b) to M3.2's design.

**Delete-role cascade.** `024b`'s danger zone ("6 users and 1 group lose this access", typed-phrase
confirm) requires that deleting a role removes every assignment with it. Upstream evidence:
Keycloak's mapping tables are separate from `KEYCLOAK_ROLE` with FKs to role
(`GROUP_ROLE_MAPPING.ROLE_ID → KEYCLOAK_ROLE.ID`)
`upstream=keycloak@3c612ce` (`jpa-changelog-1.7.0.xml:91`), but I did **not** find an
`ON DELETE CASCADE` on those FKs in the changelogs (cleanup appears to be application-side —
unverified, see gaps). For Asmita the answer is cleaner because role + assignments live in *one*
schema: an in-schema `ON DELETE CASCADE` (or explicit deletes in the same tx) satisfies rule 8's
idempotency and the one-tx audit/outbox rule without any cross-schema FK (inference from STRUCTURE
rules 2/4/8). Note the inverse direction: assignment rows referencing **directory** users/groups
must be plain values, **not FKs** (no cross-schema FKs) — so a deleted directory user can leave an
orphaned assignment row unless the design filters on directory state or reacts to
`iam.v1.user.deleted`; see §7 Q6.

### Q4 — Policy version: versioning the catalog for the cache key and M3.5's audit

Two in-repo anchors already fix most of this. **D007 §8 Q5** pins the cache key:
"cached entries keyed by `tenant_id+principal+action+resource+policy_version`, per-check-type TTL,
invalidated on policy/schema change **and** on JWKS/cert refresh" `upstream=Asmita@007` — so M3.1's
catalog must expose a monotonically changing `policy_version` per tenant whenever the authorization
state changes. **D010's `schema_versions`** gives the storage pattern to copy: an append-only
version table with `UNIQUE (tenant_id, version)` and a pointer column
(`schema_config.active_version_id`) `upstream=Asmita@010`
(`docs/designs/M1-identity-directory/010-attribute-schema.md:84-101`, "D008 Q5 (append-only versions)
is honoured: `schema_versions` rows are immutable").

The external corroboration is Zitadel nextgen ADR 032, whose §5 says exactly what D007 already
assumes: "Permission decisions are cached only inside a request. Compiled policy metadata, permission
ids, and relation closure **by catalog version** may be cached across requests **because they are
immutable by version**. Cross-request decision caching requires an explicit invalidation design and
is out of scope for MVP."
[ADR 032](https://github.com/zitadel/nextgen/blob/main/docs/adrs/032-permission-catalogs.md)
(accessed 2026-12-03, confidence: High, tier: Primary). **Status update vs our October research:**
ADR 032 is now **`Status: Accepted — 2026-10-24 (originally Proposed 2026-07-09)`**, and the
amendment records that the core is *built* (OpenFGA parser/compiler #720, relational storage #677,
check/list oracle #801) — the "Proposed, not shipped" caveat in
`2026-10-07-technical-iam-rearchitecture/authorization-policy-architecture.md` §Gaps (e) is now stale
for 032. Its rejection of sidecars also stands: "external sidecars are not the implementation target.
They need their own tuple store and must learn about resource existence and attributes through
synchronization, which creates operational overhead and stale-decision risk" (same ADR) — this is
the strongest current evidence for the D007 deferral ADR.

**Design seeds (recommendations, §7 keeps the decision open).** (1) Version is **per-tenant** — a
global counter would make one tenant's write evict every other tenant's cache entries (violates the
tenant-scoped cache key D007 chose). (2) The counter bumps on **any authorization-state mutation**:
role create/update/delete, role↔permission add/remove, role↔user/group assign/unassign — assignment
included, because an assignment change alters exactly what the cached tuple
`(tenant, principal, action, resource, …)` denotes; a cheaper "graph-only bump + rely on TTL for
assignments" is the alternative to price (see §7 Q5). (3) No-op writes do **not** bump — D017
already set that precedent: "A write whose effective config is byte-identical… is idempotent:
`version` is **not** bumped and no history/outbox/audit rows are written"
`upstream=Asmita@017` (`007` §5.7 note; `017-tenant-configuration-and-compliance.md:441-446`).
(4) Storage: an append-only `authz` version row per tenant (D010 pattern) updated **in the same
transaction** as the catalog write (STRUCTURE rule 3), so the version a decision later audits
(M3.5) is exactly the version that was in force.

### Q5 — Admin API: shapes, pagination, idempotency, errors, audit actions, events

**The M1.5 precedent is the contract** (do not re-derive): `012` requires `Idempotency-Key` on every
POST/PATCH/DELETE on `/admin/v1` (absent ⇒ 400 `invalid_request`; same key + different body ⇒ 409
`idempotency_key_reuse`; replay returns stored status+body; key scoped to `(tenant, surface,
key)` with `surface` = route pattern and `region` a stored column, not part of the key) `upstream=Asmita@012`
(`docs/designs/M1-identity-directory/012-admin-crud.md:118,274-279,311-313,603`). Error shapes:
validation ⇒ 422 `unprocessable_entity` with `errors[].pointer`; uniqueness conflict ⇒ 409
`conflict`; audit row in the same tx on every mutation. The UX adds PRG on top (`024b` cross-check
V5). Nothing in that set needs to change for roles/assignments; the RBAC-specific additions are:
assignment conflict copy "That group already has this role." ⇒ 409 with that message, and
system-role delete ⇒ 409 (or 403) with a reason — the UX requires the control disabled with a
visible reason, so the API must refuse it regardless (`024b` §C7 detail states).

**Resource naming.** `024b`'s own routes are `…/admin/roles` and `…/admin/roles/{role}` (console
UI, owned by M5.1); the management API should follow `012`'s `/admin/v1/…` surface — the exact
path prefix and whether roles are addressed by name (Keycloak style `roles/{name}`) or id (Keycloak
also ships id-based `RoleByIdResource`) is a design choice; `024b` reads by role **name** in the URL,
which argues for name-addressed routes with `UNIQUE (tenant_id, name)` backing them
`upstream=Asmita@024b`.

**Audit action vocabulary.** `025` §4 is the authority: directory domain actions are unprefixed
(`user.create`, `group.update`, `membership.add`), authn is `authn.*`, and **the AuthZ row is already
reserved**: "`authz.decision.allow` / `authz.decision.deny` (final token from `M3.5`'s design)"
`upstream=Asmita@025` (`025-audit-and-states.md:337-350`). So M3.1 catalog mutations should live in
the `authz.` domain (`authz.role.create`, `authz.role.update`, `authz.role.delete`,
`authz.role.assign`… — exact tokens are the design's call, §7 Q7). Two same-change consequences the
design must record: (a) `025` §4.1's `resource_type` vocabulary (today `user`, `group`,
`membership`, `attribute_schema`, `tenant`, plus hidden `session`/`token`) has **no `role` /
`permission` / `assignment` tokens** — the audit viewer's filter and labels need those rows
`upstream=Asmita@025` (`025:361-378`); (b) the §4(b) writer rule (last-segment ⇒ outcome, or
`payload.outcome` explicit) binds every new action name `upstream=Asmita@025` (`025:401-406`).

**Outbox subjects.** The family `authz.v1.*` is reserved by D007 §7 (Q4: "New event subjects
`iam.v1.*, authn.v1.*, authz.v1.*…`") `upstream=Asmita@007`, and the authn taxonomy report confirms
the family separation rule: "keep auth events and admin events in separate families (already true:
`user.*`/`group.*` vs `authn.*`/`authz.*`)"
`upstream=Asmita@2026-11-21-taxonomy` (line 131). Subject naming convention follows the shipped
precedent `<domain>.v1.<entity>.<past-tense>` (`iam.v1.user.created`, `authn.session.created`).
Whether M3.1 emits anything at all is open: M1.7 deliberately deferred events to when a consumer
exists (`012` §8 Q16), and no `authz` event consumer exists yet (§7 Q8).

**Listing/pagination.** `024b` draws `a-pagination` with search + result count on both tables; the
admin CRUD precedent's pagination/research notes live in
`2026-10-09-technical-admin-crud-idempotency.md`. Keycloak's equivalents are offset-style
(`first`/`max` params on `getRoleComposites`) `upstream=keycloak@3c612ce`
(`RoleModel.getCompositesStream(search, first, max)`); Zitadel uses
`{offset, limit, asc}` query blocks (`/auth/v1/usergrants/me/_search`)
[Zitadel Retrieve User Roles](https://zitadel.com/docs/guides/integrate/retrieve-user-roles)
(accessed 2026-12-03, confidence: High, tier: Primary). Offset/limit over a tenant-scoped,
tenant_id-leading-indexed table is consistent with `012` — the design should state the shape once
and reuse it.

### Q6 — Cross-module: directory seams, tenant_config keys, event taxonomy

**Directory seams.** As established in Q3, no group/membership contract exists; M3.1 needs a narrow
read seam for assignment validation (and names the check-time seam M3.2 will widen). Precedents for
seam shape: `contract.UserResolver` (subject-key lookup built for SAML NameID,
`modules/directory/contract/resolver.go`) and `contract.AttributeSchema` — narrow interface in the
consumer-facing contract package, implementation `internal/` to directory, wired from `cmd/asmita`
(STRUCTURE rules 1/2/5).

**tenant_config.** D017's consumption map already books M3's row: "M3 (authZ) — consumes
`Effective` for policy bounds/scoping — provides `authz.*` capability/policy registrations"
`upstream=Asmita@017` (`017:489`), and §5.8 already names the PEP action string that will gate
tenant-config writes once M3 exists: "`authz.tenant_config.write`… until then an interim
admin-scope check" `upstream=Asmita@017` (`017:453`). Two candidate keys for M3.1's design to
propose (not to invent silently): a **default role on registration** key (who gets what when a user
is created — the Keycloak `default-roles-<realm>` analogue) and possibly a role-name-rule/reserved
names key; both belong in the `017` registry with validators, per the config-first principle
(D007 §4, Q11). Whether either is needed at M3.1 rather than at M5.1/M2.x is a user decision
(§7 Q3).

**Event taxonomy.** Covered in Q5: `authz.v1.*` reserved, family-separation rule cited, `025` §4
writer rule binding.

### Q7 — AuthZEN: evaluation shape and how permission names map onto it

Everything the seam must mirror, from the spec itself (all from
[Authorization API 1.0](https://www.openid.net/specs/authorization-api-1_0.html), accessed
2026-12-03, confidence: High, tier: Primary):

- **Information model (§5):** `Subject` = object with REQUIRED `type` + `id` strings and optional
  `properties`; `Resource` likewise (type/id/properties); `Action` = REQUIRED `name` string +
  optional `properties`; `Context` = optional environment object; `Decision` = REQUIRED boolean
  `decision` + optional `context` (a `false` decision "MUST NOT be permitted to go forward").
- **Single evaluation (§6):** POST with exactly four keys — `subject`, `action`, `resource`
  (required), `context` (optional) — to `…/access/v1/evaluation`; response is the Decision.
- **Batch (§7):** the `evaluations` array ("boxcarring") at `…/access/v1/evaluations`,
  with top-level subject/action/resource/context acting as defaults for array entries.
- **Search + discovery (§8/§9):** `/access/v1/search/{subject,resource,action}` for permissible-
  resource discovery; `/.well-known/authzen-configuration` for PDP metadata (multi-tenant example:
  `https://pdp.example.com/.well-known/authzen-configuration/tenant1`).
- **Versioning (§4):** "This document describes the API version 1.0… Endpoints for version 1.0
  SHOULD include `v1` in the endpoint identifier."
- **Caching (§11.9):** the spec's "Metadata Caching" section governs only PDP *metadata* HTTP
  caching — it says nothing about decision caching (decision-cache policy stays ours, D007 Q5).

Document header: "Authorization API 1.0", **`Status: Final`**, dated **11 January 2026** (verified in
the verification pass — the earlier draft/final doubt recorded in gap (a) is now closed). Ecosystem evidence that it is being
implemented: **Keycloak 26.7.0** ships it — "Applications that need fine-grained authorization
typically call Keycloak's proprietary authorization API… The OpenID AuthZEN Authorization API 1.0
defines a vendor-neutral protocol… Keycloak now implements the AuthZEN Evaluation API as a PDP…
Both single and batch evaluation endpoints are available. To enable AuthZen, start Keycloak with the
feature `authzen` enabled" (experimental, feature-flagged)
[Keycloak Release Notes](https://www.keycloak.org/docs/latest/release_notes/) (accessed 2026-12-03,
confidence: High, tier: Primary).

**Mapping (recommendation).** Our seam `Check(ctx, principal, action, resource)` maps 1:1:
principal → `subject {type:"user", id:principal}`; `action` string → `action.name` **is** the
permission name (`users.read`); `resource` → `{type: <resource type from the catalog row>, id:
<instance or collection id>}`; internal deny reasons stay local (the wire Decision is boolean; our
`allow/deny + reason` is a superset, so a future remote-PDP adapter is mechanical). The one mapping
decision the catalog must support is **who populates `resource.type`**: it should be the catalog's
own `resource` column (per `024b`, rows carry Resource `user`), so the same table drives both the
console's Bound-to column and the PEP's resource typing (inference from `024b` + spec §5).
Whether M3.1 publishes any HTTP surface at all stays with M3.2/M3.3 (seam first — D007 §5 row
"AuthZEN-shaped Check… narrow seam + relational catalog").

**Keto as the seam-shape reference** (per brief): its Check API is
`rpc Check(CheckRequest)` + `rpc BatchCheck(BatchCheckRequest)` where the request carries
`namespace`, `object`, `relation`, `subject` (v1alpha2)
`upstream=keto@f50b4892` (`proto/ory/keto/relation_tuples/v1alpha2/check_service.proto:13-31`) —
i.e. even the ReBAC incumbent's *decision* API is a flat tuple-shaped request with a batch twin,
matching AuthZEN's single+batch split. If the engine is ever swapped (SpiceDB/OpenFGA behind the
seam), the arguments stay structurally identical.

---

## 3. Synthesis — recommended shape for M3.1 (analysis)

*Everything in this section is my synthesis of §2, not a claim any single source makes; the
decisions stay with the user/design per the open questions in §7.*

1. **Module & tables.** `modules/authz` (new go.mod; schema `authz`) with four core tables, all
   carrying `tenant_id`+`region`, RLS FORCE, idempotent DDL (STRUCTURE rules 4/8):
   `permissions` (platform-seeded catalog: name, resource, description, `is_system`),
   `roles` (name unique per tenant, description, `is_system`, `updated_at`), `role_permissions`
   (role_id, permission_id), and **two** assignment tables — `role_user_assignments`,
   `role_group_assignments` (split because the UX renders two tables with different conflict copy
   and because directory user/group ids are plain values, not FKs — no cross-schema FKs).
   Counts the UX needs ("Permissions", "Assigned", Bound-to) are `COUNT` queries over those tables
   with tenant_id-leading indexes; denormalized counters are the alternative to price (§7 Q9).
2. **Flat roles, platform catalog, tenant-scoped names** — composites deferred (Q2), custom
   permissions deferred but origin-column-compatible (Q1), `UNIQUE(tenant_id, name)` (Q2).
3. **`policy_version`** — append-only per-tenant counter in the same tx as every catalog/assignment
   mutation; no-op writes don't bump (Q4, D010/D017 patterns).
4. **API** — `012` verbatim: Idempotency-Key everywhere, 400/409/422 mapping, in-tx audit, PRG at
   the console; role addressed by name (Q5); system-role delete refused server-side.
5. **Audit + events** — actions in the `authz.` domain with `025` §4(b) outcome rule; add `role` /
   `permission` / `assignment` to `025` §4.1 in the same change; `authz.v1.*` subjects **reserved**
   now, emitted only if a consumer is named (M1.7 precedent).
6. **Seams** — one new directory contract read seam for group/user existence at assignment time;
   check-time membership resolution explicitly flagged for M3.2's design; permission name ≡ AuthZEN
   action name so the seam is wire-compatible from day one.
7. **Deferral ADR evidence (updated)** — the D007 table row "SpiceDB/OpenFGA/OPA for authz →
   deferred" is now backed by: ADR 032 **Accepted and implemented** with the sidecar rejection
   quote + request-only decision caching (Q4); Ory's fixed-schema/data model (Q1); the AuthZEN
   standard making the *seam*, not the engine, the interoperability surface (Q7).

---

## 4. Adopt / adapt / reject

| # | Item | Source | Verdict | How (or why not) |
| --- | --- | --- | --- | --- |
| 1 | Relational catalog in own Postgres behind `Check` | ADR 032 (Accepted); prior research §Recommendation 1 | **adopt** | Already D007; ADR 032's "one engine, relational storage" + sidecar rejection is the ADR evidence |
| 2 | Action names as opaque dotted strings ≡ AuthZEN `action.name` | AuthZEN §5.3; Zitadel `user.write` | **adopt** | Permission name doubles as AuthZEN action — zero-cost wire compatibility |
| 3 | Platform-defined, bounded permission vocabulary | Auth0 (per-API permissions); Entra (built-in action vocabulary); ADR 032 (Zitadel-defined default scope) | **adopt** | Catalog seeded by us, read-only in UI (`024b`), `is_system` origin column kept for future custom permissions |
| 4 | Flat roles (no composites) | Entra (definition+assignment only); Okta (flat); Cedar (roles = groups) | **adopt** | Composites are Keycloak-specific; defer with a recorded rationale; ReBAC path remains open |
| 5 | `Role:{org_id}/{label}`-style structural tenant scoping | Ory RBAC guide (silent-sharing warning) | **adopt** | Our `tenant_id` column + `UNIQUE(tenant_id, name)` *is* the scoping; quote in design as rationale |
| 6 | Built-in/system roles, undeletable, seeded at tenant provisioning | Keycloak `default-roles-<realm>` + `AdminRoles`; Entra built-ins | **adapt** | Seed via idempotent routine on provisioning path (per-tenant data never migration-owned, `000003`); minimal built-in set TBD (§7 Q2) |
| 7 | Default-role-on-user-creation | Keycloak `addToDefaultRoles` | **defer** | Real, but needs a `tenant_config` key + registration-flow hook — propose the key now, implement when registration consumers exist (§7 Q3) |
| 8 | Group assignment with check-time membership resolution | Keycloak/Okta/Entra/Cedar | **adapt** | Store group assignments in M3.1; resolution seam = directory contract, **flagged for M3.2** (per brief) |
| 9 | Per-tenant append-only `policy_version` | D010 `schema_versions`; ADR 032 "immutable by version" | **adopt** | Same tx as mutation; no-op doesn't bump (D017 precedent) |
| 10 | Request-scoped decision caching only; TTL cache behind SPI | ADR 032 §5; D007 Q5 | **adopt** | Already decided; ADR 032 is the corroborating citation |
| 11 | `012` idempotency/error/audit API precedent | `012` §3/§8 | **adopt** | Verbatim for role/assignment mutations |
| 12 | Keycloak `roles/{name}` name-addressed admin routes | Keycloak `RoleContainerResource` | **adapt** | Match `024b`'s `roles/{role}` URL; backed by per-tenant unique name |
| 13 | Composite role table (`COMPOSITE_ROLE`) | Keycloak changelog | **reject (for now)** | Deferred with rationale (row 4); revisit only with a concrete consumer |
| 14 | SCIM `roles`/`entitlements` as the catalog source | RFC 7643 §4.1.2 | **reject** | Attribute has "no vocabulary or syntax… no canonical types"; Group semantics explicitly "out of scope" — too weak to model on; M4 mapping can read our roles later |
| 15 | Zitadel project-role token assertion as enforcement | Zitadel docs (assert roles in token) | **reject** | Server-side decision via `Check` is our model; token-asserted roles are an M2.x claim concern, not the PDP |
| 16 | Sidecar/embedded ReBAC engine now | ADR 032 rejection; SpiceDB embedded youth (prior research) | **reject** | Seam stays swap-ready; trigger to revisit = sharing-graph pattern appears (D007) |
| 17 | Cedar as policy layer for catalog | Cedar RBAC best practice | **defer** | Action groups are interesting for fine-grained later; `cedar-go` schema-validator gap stands (prior research) |

---

## 5. Gaps — what could not be verified

- **(a) AuthZEN spec status — RESOLVED in verification**: the document header states
  **`Status: Final`**, "Published: 11 January 2026" (full-page re-fetch, accessed 2026-12-03,
  High, tier: Primary). The earlier draft/final doubt is closed; certification-program details
  remain unexamined (not load-bearing).
- **(b) Keycloak role-deletion cascade**: no `ON DELETE CASCADE` found on
  `USER_ROLE_MAPPING`/`GROUP_ROLE_MAPPING` role FKs; whether `RoleAdapter` removes mappings
  application-side was not located in the time available. (Does not change the recommendation —
  our in-schema cascade is a design choice either way.)
- **(c) Zitadel default roles for new users / default-role seeding**: not verified; Zitadel's
  Actions example can *add* grants on user creation
  ([behavior docs snippet](https://zitadel.com/docs/guides/manage/customize/behavior), search
  snippet only) but I found no "default role" feature statement.
- **(d) Auth0 group-based role assignment + default role**: the Auth0 docs page rendered mostly
  client-side; I verified the permission/role model text but **not** group assignment or default
  roles from first-party text.
- **(e) Okta/Entra snippets**: several claims rest on search-result extracts of official pages
  (marked Medium); full-page fetch of Okta's permissions guide failed to render its body.
- **(f) SCIM role extension**: RFC 7643's `roles`/`entitlements` are unvocabulary'd (verified);
  a community "SCIM Roles and Entitlements Extension" exists on scim.cloud (snippet, Low-Medium)
  but no IETF-tracked role-provisioning extension was found — "no standard role extension beyond
  the bare attributes" is my Medium-confidence reading.
- **(g) `authz.v1.* subject list**: nothing in-repo prescribes specific subjects (only the family
  reservation); the taxonomy report deliberately covered `authn.*` only. The subject set is
  genuinely open design space.
- **(h) Sub-agent fan-out unavailable** this session (depth limit); all axes were gathered
  first-hand. No axis was dropped, but secondary/trade-press sources (e.g. practitioner write-ups
  comparing catalog designs) were skipped in favour of primary sources.

---

## 6. Conflicts between sources

1. **Permission-name number style**: UX example `users.read` (plural resource) vs Zitadel
   `user.write` (singular) vs Auth0 `publish:events` (verb-first) vs AuthZEN example `can_read`.
   Unresolved by evidence — the catalog format is our contract (Q1, §7 Q1).
2. **ADR 032 status**: our 2026-10-07 research records "Proposed, dated 2026-07-09"; the ADR today
   reads "Accepted — 2026-10-24" with implementation amendments. Not a contradiction — a
   *staleness* in the old report; this report supersedes that caveat. (Note: the ADR's internal
   links point at a `zitadel/oxidel` repo path while the file was fetched from `zitadel/nextgen` —
   possible repo rename, cosmetic only.)
3. **OWASP deny-by-default wording**: the 2026-10-07 report quotes "…the application cannot remain
   neutral…"; today's fetch shows the fuller current sentence "For security purposes an
   application should be configured to deny access by default." — consistent, superset.
4. **Role hierarchy**: Keycloak (composites are core) vs Entra/Okta/Cedar (flat) — not a factual
   conflict but a real design fork; resolved here as "flat now, composites deferred" (§7 Q4 keeps
   the user's call open).
5. **OWASP guidance vs the RBAC-first choice**: the current OWASP Authorization Cheat Sheet says
   "ABAC and ReBAC should typically be preferred for application development" and argues RBAC "is
   poorly suited for use cases where distinct organizations or customers will need access to the
   same set of protected resources" (i.e. multi-tenancy), while every incumbent admin console in
   §1 ships RBAC and D007 has already chosen relational RBAC behind the `Check` seam (not
   re-litigated here). Read as guidance tension, not a contradiction: OWASP's point is covered by
   deny-closed per-tenant scoping (rule 4) + the `Check` seam staying attribute-capable later;
   recorded so the M3.1 design can cite why RBAC-first is deliberate
   [OWASP Authorization Cheat Sheet](https://cheatsheetseries.owasp.org/cheatsheets/Authorization_Cheat_Sheet.html)
   (accessed 2026-12-03, confidence: High, tier: Primary).

---

## 7. Open questions for the design (user/design decisions only)

1. **Permission name format** — (a) plural `users.read` (matches the `024b` example literally) vs
   (b) singular `user.write` (matches Zitadel) vs (c) keep permission name ≠ wire action and map in
   the seam. Recommended: **(b) singular**, with `024b`'s `.example` tokens treated as fictional
   sample data (the doc itself says "fictional example data on `.example`" and "No database column,
   type or API is invented here") — but this must be an explicit user call because the wireframe
   shows it.
2. **Built-in role set** — which system roles ship at M3.1: (a) one `tenant-admin` (minimum for
   bootstrap + the UX system-role row) vs (b) `tenant-admin` + a read-only auditor role vs (c)
   Keycloak-style admin-per-subsystem set. Recommended: **(a) now, (b) when a consumer asks**.
3. **Default role on registration** — register a `tenant_config` key now (deferred
   implementation) vs implement the assignment in M3.1/M2.x registration flow. Recommended:
   **register key only** if the design touches config; the registration flow is `032ea`'s territory.
4. **Flat vs composite roles in v1** — recommend **flat** (Q2 evidence); composites rejected-with-
   rationale is a user-visible deferral per the AGENTS.md priority/scope rule.
5. **`policy_version` bump granularity** — (a) every authorization-state mutation incl.
   assignments (recommended) vs (b) role/permission-graph changes only + TTL handles assignment
   staleness. Also: does a *directory* group-membership change (outside `authz`) bump it? (It
   cannot from `authz` — flag for M3.2's cache design.)
6. **Assignment rows referencing directory users/groups** — no cross-schema FK is permitted, so:
   (a) validate existence at write via the new directory seam + tolerate/ignore orphans at read
   (filter through directory), vs (b) also react to `iam.v1.user.deleted`/`group.deleted` events to
   purge. Recommended: **(a) for M3.1, (b) as an event consumer later** — needs user confirmation.
7. **Audit action tokens + viewer vocabulary** — confirm `authz.role.*` (etc.) as the action
   domain, and the same-change additions of `role`/`permission`/`assignment` `resource_type` tokens
   to `025` §4.1.
8. **Outbox emission in M3.1** — emit `authz.v1.*` on catalog mutations now, or reserve the
   family and emit only when a consumer exists (M1.7/`012` Q16 precedent). Recommended: **reserve
   now**.
9. **Counts** — computed at query time (recommended: simplest, consistent) vs denormalized
   counters maintained in-tx (if the roles list proves hot under load).
10. **Role name normalization** — case-sensitive vs case-folded uniqueness, reserved names for
    system roles, and any character/length rules (Ory's `Role:{org_id}/{label}` shows labels get
    arbitrary; the UX types the role name as a delete confirmation phrase, so names must be
    reasonably short).

---

## Appendix — sources (all accessed **2026-12-03**)

**T1 — specifications / primary code**

- OpenID Foundation, Authorization API 1.0 (AuthZEN) — <https://www.openid.net/specs/authorization-api-1_0.html>
- RFC 7643 SCIM Core Schema (§4.1.2 `roles`/`entitlements`, §4.2 Group) — <https://www.rfc-editor.org/rfc/rfc7643.html>
- RFC 7644 SCIM Protocol — <https://datatracker.ietf.org/doc/html/rfc7644> (retrieved via search snippet)
- Zitadel nextgen ADR 032, *Permission Catalogs — A Portable Relational FGA Core* (Accepted
  2026-10-24) — <https://github.com/zitadel/nextgen/blob/main/docs/adrs/032-permission-catalogs.md>
- Pinned clones: `upstream=keycloak@3c612ce66a38840ca6707bf31f101fae58946f42`,
  `upstream=zitadel@8a54a2a0c611b244a282bab70060e6e9bc7cfce3`,
  `upstream=keto@f50b4892b31d01d736720c7ec358db9a1bd3e724` (file:line cited in §2)

**T2 — vendor-official documentation**

- Keycloak Server Administration Guide (roles/composites/groups/default roles) — <https://www.keycloak.org/docs/latest/server_admin/>
- Keycloak Release Notes (26.7.0 AuthZEN experimental) — <https://www.keycloak.org/docs/latest/release_notes/>
- ZITADEL Docs, Retrieve User Roles (roles, grants, `ListMyZitadelPermissions`) — <https://zitadel.com/docs/guides/integrate/retrieve-user-roles>
- ZITADEL Docs, Roles and Role Assignments — <https://zitadel.com/docs/guides/manage/console/roles> (search snippet)
- Auth0 Docs, Role-Based Access Control — <https://auth0.com/docs/manage-users/access-control/rbac>
- Okta Developer, Roles in Okta — <https://developer.okta.com/docs/api/openapi/okta-management/guides/roles> (search snippet)
- Okta Help, Standard administrator roles — <https://help.okta.com/en-us/content/topics/security/administrators-admin-comparison.htm> (snippet)
- Microsoft Learn, Create a custom role in Entra ID — <https://learn.microsoft.com/en-us/entra/identity/role-based-access-control/custom-create> (full page, verified in verification pass)
- Microsoft Learn, RBAC overview — <https://learn.microsoft.com/en-us/entra/identity/role-based-access-control/custom-overview> (snippet)
- Microsoft Learn, Create a role-assignable group — <https://learn.microsoft.com/en-us/entra/identity/role-based-access-control/groups-create-eligible>
- Microsoft Learn, Use Entra groups to manage role assignments — <https://learn.microsoft.com/en-us/entra/identity/role-based-access-control/groups-concept> (snippet)
- Microsoft Learn, Entra built-in roles — <https://learn.microsoft.com/en-us/entra/identity/role-based-access-control/permissions-reference> (snippet)
- Ory, Keto RBAC guide (`Role:{org_id}/{label}` scoping) — <https://www.ory.com/docs/keto/guides/rbac>
- OWASP Authorization Cheat Sheet — <https://cheatsheetseries.owasp.org/cheatsheets/Authorization_Cheat_Sheet.html>
- Cedar best practice, Using RBAC — <https://docs.cedarpolicy.com/bestpractices/bp-implementing-roles.html>

**T3 — in-repo primary sources**

- `docs/research/2026-10-07-technical-iam-rearchitecture/authorization-policy-architecture.md` (engine/model decision research)
- `docs/designs/00-global/007-iam-platform-architecture.md` (D007 §5 AuthZEN row, §8 Q4/Q5)
- `docs/designs/M1-identity-directory/012-admin-crud.md` (M1.5 API precedent)
- `docs/designs/M1-identity-directory/010-attribute-schema.md` (`schema_versions` pattern)
- `docs/designs/00-global/017-tenant-configuration-and-compliance.md` (D017, M3 consumption row, §5.8)
- `docs/designs/UX-design/024b-roles-permissions.md` (binding UX contract)
- `docs/designs/UX-design/025-audit-and-states.md` §4/§4.1/§4b (audit taxonomy + writer rule)
- `docs/research/2026-11-21-technical-authn-events-taxonomy.md` (family separation rule)
- `docs/STRUCTURE.md` §2/§5 (module/contract/dependency rules)
- `docs/research/2026-10-09-technical-admin-crud-idempotency.md`, `…-directory-events-outbox.md` (pagination/outbox precedent)
