# 036a — M3.1 permission catalog: roles, permissions, assignments + RBAC admin APIs

- **Status**: `APPROVED` 2026-12-04 (user approval after2 grill rounds — self + independent `design-critic` — and all §8 questions answered; authorizes the **M3.1 build only**)
- **Parent**: [`036-authorization.md`](036-authorization.md) (Part 4 gate; shared decisions SD1–SD7,
  constraints C1–C10 live there and are inherited, not repeated) · **ADR**:
  [`docs/decisions/006-authzen-check-seam.md`](../../decisions/006-authzen-check-seam.md)
- **Task**: M3.1 (GH #86) · **Depends**: M2 (`[x]`, all 8 rows) · **Done when**: **roles assignable;
  CRUD audited; catalog tenant-scoped**
- **UX contract**: [`024b-roles-permissions.md`](../UX-design/024b-roles-permissions.md) §C7 —
  binding (roles list + detail, read-only catalog, user **and** group assignments, system roles
  undeletable, typed-phrase delete, PRG + `012` idempotency + render-time RBAC)
- **Evidence**: [`docs/research/2026-12-03-technical-authorization-rbac-catalog.md`](../../research/2026-12-03-technical-authorization-rbac-catalog.md)
  (all claims accessed 2026-12-03; adopt/adapt/reject §4, gaps §5, conflicts §6, open questions §7)
- **Precedents mirrored**: `012` (admin CRUD: idempotency + in-tx audit + RFC 9457 problems),
  `000005_admin_crud.up.sql` (idempotency DDL), ADR 002 (tenant-inclusive composite FKs),
  `035` `appendRotationAudit` (audit-only `Entry`), `internal/httpapi/router.go` (mut/read routes,
  `surface = method + " " + path`), `directory.NewSubjectResolver` (cmd-wired contract impl)

## 0. Why

### 0.1 Problem statement

Asmita authenticates (M2 closed) but **cannot express who may do what**: there is no permission
catalog, no roles, no assignments, and no audited way to grant them. The console's roles surface
(`024b` C7) has no data behind it, the future PEP (M3.3) has nothing to evaluate, and every admin
capability is currently all-or-nothing for anyone who can reach `/admin/v1`. M3.1 builds the
**data model and management APIs** that all of Part 4 stands on.

### 0.2 Value

M3.1 delivers the privilege graph itself: a tenant-scoped, platform-seeded permission catalog;
flat roles bound to permissions; assignments to users **and** groups; and audited, idempotent
management APIs under `/admin/v1`. Every later Part 4 task reads this graph (`036b` PDP,
`036c` PEP, `036d` visibility, `036e` decision audit), and M5.1's C7 console renders it verbatim.
It is the Depends-root of M3.2–M3.5.

### 0.3 Criticality & priority

**Critical**: this schema *is* the authorization truth — a defect here (cross-tenant row, wrong
grant, unaudited mutation) is a privilege-escalation bug with tenant-wide blast radius. Deny-closed
posture (C1) and RLS isolation (C4) are non-negotiable. **Priority**: first task of Part 4
(`MILESTONES.md` row 3.1), *Depends* M2 ✓ → **now**. Task **M3.1** · *Depends* M2 → *Done when*:
**roles assignable; CRUD audited; catalog tenant-scoped.**

**Priority & scope check** (AGENTS §0.4): **product/domain capability** (the privilege model),
required by the Part 4 proof gate and by the *Done when* → **now**. No infra/ops/DX content.
Deferrals inside this task's span (each with evidence): composite/hierarchy roles (research Q2 —
Keycloak-specific, addable later as data), tenant-custom permissions (research Q1 — `is_system`
column keeps the door open), default-role-on-registration (§8 Q3), `authz.v1.*` emission (SD3 —
no consumer), OpenAPI contract (M5.2 owns it), check-time membership resolution (→ `036b`),
orphan purge consumer (§8 Q6).

## 1. Scope

**Builds**: new `modules/authz` (own `go.mod`, schema `authz`, migration `000001_authz_catalog`);
7 tables (permissions, roles, role_permissions, role_user_assignments, role_group_assignments,
policy_state, idempotency_keys); the idempotent `SeedBuiltin` routine (25 system permissions +
`tenant-admin`); 12 gateway routes (`/admin/v1/roles*`, `/admin/v1/permissions`) under the `012`
mutation contract; 7 in-tx `authz.*` audit actions; one new directory contract seam
(`PrincipalReader`); `cmd/asmita` wiring (`wireAuthz` + seed hook); `libs/idempotency` extraction
(§3.6 D-idem).

**Non-goals** (owner in parentheses): the `Check` seam/PDP/cache (`036b`) · gateway PEP
(`036c`) · attribute visibility (`036d`) · decision-audit rows (`036e`) · role hierarchy/composites
(deferred, research Q2) · tenant-custom permission rows (deferred, research Q1) · default-role key
(§8 Q3) · `authz.v1.*` events (SD3, reserved) · OpenAPI/SDK (M5.2) · console UI (M5.1) ·
provisioning-time seed as the *supported* path (M5.4; the hook in §3.9 is a stopgap on the only
tenant-creation command that exists today).

**Contract impact** (parent §11): new `authz` schema (7 tables, §3.2) · 12 routes · audit actions
`authz.{role.create,role.update,role.delete,permission.granted,permission.revoked,assignment.added,assignment.removed}`
+ `025` §4.1 tokens `role`/`permission`/`assignment` (§5) · `authz.v1.*` reserved, not emitted (SD3) ·
new `directory/contract.PrincipalReader` seam (§3.8) · new internal lib `libs/idempotency` (D-idem) ·
**no new external dependency** · no OpenAPI (M5.2) · no cross-schema FK (plain uuid values, C3).

## 2. Inherited constraints

From parent `036` §2 (C1–C10): deny-always · TTL cache keyed incl. `policy_version` · module
boundaries (no cross-schema FK/JOIN) · `tenant_id`+`region`+RLS `FORCE` everywhere · one-tx
write+audit, audit append-only, outbox only with a consumer · idempotent SQL, seed = code never a
migration · `012` API contract verbatim · small-libs (pure Postgres) · `024b` binding · `025`
vocabulary rules.

Task-specific:

| # | Constraint | Source |
|---|---|---|
| C11 | Roles are **name-addressed** in routes (`/admin/v1/roles/{role}`); names are display-ish, so uniqueness is **case-insensitive per tenant** and lookups are `lower(name)`-based while display preserves typed case. | `024b` C7 (detail route `…/roles/{role}`); research Q10 |
| C12 | Directory ids referenced by `authz` (`user_id`, `group_id`) are **plain `uuid` values with no FK**; existence is validated at write through the §3.8 seam; display names resolve through the same seam at read time. | C3; research Q3/Q6; ADR 002 applies only inside `authz` |
| C13 | Mutations run on the **tenant pool** through `tenancy.Begin` (RLS enforced path — `handler.go:74` precedent); seed runs on the **system_batch** pool. | M1.1/M1.6 posture |
| C14 | Every read response carries `policy_version` (SD2) so `036b`'s cache and `036e`'s audit can be tested from day one. | D007 Q5; research Q4 |

## 3. Design

### 3.1 Module layout

```
modules/authz/
├── go.mod                    # module github.com/VinodAtwal/Asmita/modules/authz (glued by go.work)
├── README.md                 # dossier per docs/templates/module-readme.md (§5)
├── doc.go                    # package doc: catalog ownership, deny-closed future, SD pointers
├── admin.go                  # AdminConfig/AdminDeps + AdminRoutes(cfg, deps) []gwycontract.Route
├── seed.go                   # SeedBuiltin(ctx, systemPool, t) — exported, idempotent (§3.3)
├── internal/
│   ├── catalog/              # store: all SQL, tx spine, bump, audit (§3.5)
│   │   ├── store.go
│   │   ├── seed.go           # the 25-permission table + tenant-admin binding (§3.3)
│   │   └── catalog_test.go   # unit (U1–U8)
│   └── httpapi/              # handlers, router, DTOs, problems, idempotency glue (§3.6)
│       ├── router.go
│       ├── handler.go
│       ├── roles.go
│       ├── permissions.go
│       ├── problems.go       # RFC 9457 writer (directory errors.go shape)
│       └── httpapi_test.go   # unit (U3–U8)
├── catalog_integration_test.go      # module-root integration (I2–I13, -tags=integration)
└── migrations/
    ├── 000001_authz_catalog.up.sql   # §3.2 verbatim
    └── 000001_authz_catalog.down.sql # §6
```

Wiring (§3.9): `cmd/asmita/authz.go` (`wireAuthz`) + one append in `main.go` + seed hook in
`runSeedOIDCConformance` + one Makefile line. `go.work` gains the module. Only `cmd/asmita` wires
modules (rule 1); `authz` imports `directory/contract` (consumer of the §3.8 seam) and
`libs/{ids,tenancy,idempotency}` + `modules/{audit,gateway}/contract` — no other module imports.

A `contract/` DTO package is **deliberately not built** in M3.1 (F9): no consumer exists until the
PEP reads cross-boundary DTOs (`036c`; rule 10 — no speculative shell). `authz`'s exported surface
is the root package: `AdminRoutes`, `AdminConfig`/`AdminDeps`, `SeedBuiltin`.

### 3.2 DDL — migration `000001_authz_catalog.up.sql` (verbatim)

Runner context: `cmd/asmita/internal/migrate` pins `search_path` to `authz` via the scoped DSN, so
objects are unqualified; every statement is idempotent (rule 8): `IF NOT EXISTS`, `DROP POLICY IF
 EXISTS` before `CREATE POLICY`, `GRANT`s re-run unconditionally.

```sql
-- M3.1 (036a §3.2): the tenant-scoped permission catalog + policy version +
-- idempotency records. One owner: the authz module (STRUCTURE rule 2). FKs are
-- tenant-inclusive composites per ADR 002 (they defeat RI's RLS bypass); ids are
-- uuid PRIMARY KEY set by the app (ids.New, directory 000002 pattern).

CREATE TABLE IF NOT EXISTS permissions (
    id          uuid        PRIMARY KEY,
    tenant_id   text        NOT NULL,
    region      text        NOT NULL,
    name        text        NOT NULL,              -- action name: <resource>.<verb> (SD5)
    resource    text        NOT NULL,              -- AuthZEN resource type
    description text        NOT NULL DEFAULT '',
    is_system   boolean     NOT NULL DEFAULT true, -- platform-seeded origin flag (research Q1)
    created_at  timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT permissions_tenant_id_id_key   UNIQUE (tenant_id, id),
    CONSTRAINT permissions_tenant_not_empty   CHECK (tenant_id <> ''),
    CONSTRAINT permissions_name_not_empty     CHECK (name <> ''),
    CONSTRAINT permissions_resource_not_empty CHECK (resource <> '')
);
CREATE UNIQUE INDEX IF NOT EXISTS ux_permissions_tenant_name
    ON permissions (tenant_id, lower(name));

CREATE TABLE IF NOT EXISTS roles (
    id          uuid        PRIMARY KEY,
    tenant_id   text        NOT NULL,
    region      text        NOT NULL,
    name        text        NOT NULL,              -- display name, <=64, [A-Za-z0-9._-] (Q10)
    description text        NOT NULL DEFAULT '',
    is_system   boolean     NOT NULL DEFAULT false,
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now(),-- app-set on UPDATE (no trigger)
    CONSTRAINT roles_tenant_id_id_key UNIQUE (tenant_id, id),
    CONSTRAINT roles_tenant_not_empty CHECK (tenant_id <> ''),
    CONSTRAINT roles_name_not_empty   CHECK (name <> ''),
    CONSTRAINT roles_name_length      CHECK (length(name) <= 64)
);
CREATE UNIQUE INDEX IF NOT EXISTS ux_roles_tenant_name
    ON roles (tenant_id, lower(name));

CREATE TABLE IF NOT EXISTS role_permissions (
    tenant_id     text        NOT NULL,
    region        text        NOT NULL,
    role_id       uuid        NOT NULL,
    permission_id uuid        NOT NULL,
    granted_at    timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT role_permissions_pkey PRIMARY KEY (tenant_id, role_id, permission_id),
    CONSTRAINT role_permissions_tenant_not_empty CHECK (tenant_id <> ''),
    CONSTRAINT role_permissions_role_fk
        FOREIGN KEY (tenant_id, role_id) REFERENCES roles (tenant_id, id) ON DELETE CASCADE,
    CONSTRAINT role_permissions_permission_fk
        FOREIGN KEY (tenant_id, permission_id) REFERENCES permissions (tenant_id, id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS ix_role_permissions_permission
    ON role_permissions (tenant_id, permission_id);   -- bound-to counts (research Q9)

CREATE TABLE IF NOT EXISTS role_user_assignments (
    tenant_id   text        NOT NULL,
    region      text        NOT NULL,
    role_id     uuid        NOT NULL,
    user_id     uuid        NOT NULL,               -- directory.users id; NO cross-schema FK (C12)
    assigned_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT role_user_assignments_pkey PRIMARY KEY (tenant_id, role_id, user_id),
    CONSTRAINT role_user_assignments_tenant_not_empty CHECK (tenant_id <> ''),
    CONSTRAINT role_user_assignments_role_fk
        FOREIGN KEY (tenant_id, role_id) REFERENCES roles (tenant_id, id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS ix_role_user_assignments_user
    ON role_user_assignments (tenant_id, user_id);  -- a principal's roles (036b reads this)

CREATE TABLE IF NOT EXISTS role_group_assignments (
    tenant_id   text        NOT NULL,
    region      text        NOT NULL,
    role_id     uuid        NOT NULL,
    group_id    uuid        NOT NULL,               -- directory.groups id; NO cross-schema FK (C12)
    assigned_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT role_group_assignments_pkey PRIMARY KEY (tenant_id, role_id, group_id),
    CONSTRAINT role_group_assignments_tenant_not_empty CHECK (tenant_id <> ''),
    CONSTRAINT role_group_assignments_role_fk
        FOREIGN KEY (tenant_id, role_id) REFERENCES roles (tenant_id, id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS ix_role_group_assignments_group
    ON role_group_assignments (tenant_id, group_id);

CREATE TABLE IF NOT EXISTS policy_state (
    tenant_id  text        PRIMARY KEY,             -- one mutable counter row per tenant (SD2)
    region     text        NOT NULL,
    version    bigint      NOT NULL DEFAULT 1,
    bumped_at  timestamptz NOT NULL DEFAULT now(),
    reason     text        NOT NULL DEFAULT '',     -- last bump reason (debug; history = audit)
    CONSTRAINT policy_state_tenant_not_empty  CHECK (tenant_id <> ''),
    CONSTRAINT policy_state_version_positive  CHECK (version > 0)
);

CREATE TABLE IF NOT EXISTS idempotency_keys (       -- 000005_admin_crud verbatim, schema authz
    tenant_id       text        NOT NULL,
    region          text        NOT NULL,
    surface         text        NOT NULL,            -- "<METHOD> <path>" (router.go:15)
    key             text        NOT NULL,
    request_hash    text        NOT NULL,
    response_status integer,
    response_body   bytea,                          -- bytea: byte-identical replay (012 §3.9.1)
    created_at      timestamptz NOT NULL DEFAULT now(),
    updated_at      timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT idempotency_keys_pkey PRIMARY KEY (tenant_id, surface, key),
    CONSTRAINT idempotency_keys_tenant_not_empty CHECK (tenant_id <> ''),
    CONSTRAINT idempotency_keys_surface_not_empty CHECK (surface <> ''),
    CONSTRAINT idempotency_keys_key_not_empty     CHECK (key <> ''),
    CONSTRAINT idempotency_keys_status_check
        CHECK (response_status IS NULL OR (response_status >= 200 AND response_status < 300))
);

-- RLS: ENABLE + FORCE + tenant GUC predicate on every table (C4, M1.1 posture).
ALTER TABLE permissions ENABLE ROW LEVEL SECURITY;
ALTER TABLE permissions FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS permissions_tenant ON permissions;
CREATE POLICY permissions_tenant ON permissions
    USING (tenant_id = current_setting('app.tenant_id', true))
    WITH CHECK (tenant_id = current_setting('app.tenant_id', true));

ALTER TABLE roles ENABLE ROW LEVEL SECURITY;
ALTER TABLE roles FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS roles_tenant ON roles;
CREATE POLICY roles_tenant ON roles
    USING (tenant_id = current_setting('app.tenant_id', true))
    WITH CHECK (tenant_id = current_setting('app.tenant_id', true));

ALTER TABLE role_permissions ENABLE ROW LEVEL SECURITY;
ALTER TABLE role_permissions FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS role_permissions_tenant ON role_permissions;
CREATE POLICY role_permissions_tenant ON role_permissions
    USING (tenant_id = current_setting('app.tenant_id', true))
    WITH CHECK (tenant_id = current_setting('app.tenant_id', true));

ALTER TABLE role_user_assignments ENABLE ROW LEVEL SECURITY;
ALTER TABLE role_user_assignments FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS role_user_assignments_tenant ON role_user_assignments;
CREATE POLICY role_user_assignments_tenant ON role_user_assignments
    USING (tenant_id = current_setting('app.tenant_id', true))
    WITH CHECK (tenant_id = current_setting('app.tenant_id', true));

ALTER TABLE role_group_assignments ENABLE ROW LEVEL SECURITY;
ALTER TABLE role_group_assignments FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS role_group_assignments_tenant ON role_group_assignments;
CREATE POLICY role_group_assignments_tenant ON role_group_assignments
    USING (tenant_id = current_setting('app.tenant_id', true))
    WITH CHECK (tenant_id = current_setting('app.tenant_id', true));

ALTER TABLE policy_state ENABLE ROW LEVEL SECURITY;
ALTER TABLE policy_state FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS policy_state_tenant ON policy_state;
CREATE POLICY policy_state_tenant ON policy_state
    USING (tenant_id = current_setting('app.tenant_id', true))
    WITH CHECK (tenant_id = current_setting('app.tenant_id', true));

ALTER TABLE idempotency_keys ENABLE ROW LEVEL SECURITY;
ALTER TABLE idempotency_keys FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS idempotency_keys_tenant ON idempotency_keys;
CREATE POLICY idempotency_keys_tenant ON idempotency_keys
    USING (tenant_id = current_setting('app.tenant_id', true))
    WITH CHECK (tenant_id = current_setting('app.tenant_id', true));

-- Grants (C13): tenant_app gets exactly the DML the admin APIs perform (RLS
-- still bounds every row); system_batch gets ALL (seed + maintenance).
GRANT SELECT ON permissions TO tenant_app;
GRANT SELECT, INSERT, UPDATE, DELETE ON roles TO tenant_app;
GRANT SELECT, INSERT, DELETE ON role_permissions TO tenant_app;
GRANT SELECT, INSERT, DELETE ON role_user_assignments TO tenant_app;
GRANT SELECT, INSERT, DELETE ON role_group_assignments TO tenant_app;
GRANT SELECT, INSERT, UPDATE ON policy_state TO tenant_app;
GRANT SELECT, INSERT, UPDATE ON idempotency_keys TO tenant_app;

GRANT ALL ON permissions TO system_batch;
GRANT ALL ON roles TO system_batch;
GRANT ALL ON role_permissions TO system_batch;
GRANT ALL ON role_user_assignments TO system_batch;
GRANT ALL ON role_group_assignments TO system_batch;
GRANT ALL ON policy_state TO system_batch;
GRANT ALL ON idempotency_keys TO system_batch;
```

Design notes (each an alternative resolved):

| Choice | Alternative | Why this |
|---|---|---|
| `uuid PRIMARY KEY`, app-set (`ids.New()` uuidv7) | `DEFAULT gen_random_uuid()` | Directory `000002` precedent; uuidv7 keeps id order time-sortable (D005 two-id model). |
| Tenant-inclusive composite FKs **inside** `authz` (ADR 002) | plain single-column FK | RI checks bypass RLS (ADR 002 context); `roles`/`permissions` carry `UNIQUE (tenant_id, id)` targets. |
| `user_id`/`group_id` plain `uuid`, **no** FK to `directory` | cross-schema FK (forbidden) / `text` | Rule 2 forbids cross-schema RI; `uuid` type still rejects garbage at insert (defensive), format-validated at the API (422) first. |
| `lower(name)` unique index (case-insensitive, C11) | case-sensitive `UNIQUE (tenant_id, name)` | `Admin`/`admin` as distinct roles is a footgun; display keeps typed case; URL lookup uses `lower(name)=lower($1)`. |
| Single mutable `policy_state` row (SD2) | append-only `policy_versions` rows (D010 symmetry) | Only the number is consumed (cache key, audit); audit rows already hold who/when/why; a row per mutation would bloat. |
| `updated_at` app-set (no trigger) | `now()` trigger (drop-then-create) | Fewer moving parts; every UPDATE already builds its SET list; rule 8 prefers no trigger unless needed. |
| Counts computed with `COUNT` subqueries (research Q9) | stored counters + triggers | Tens of rows per tenant at v1 ⇒ COUNT is cheap and can never drift; denormalize later only if profiling says so (none exists yet). |
| 7 tables incl. `idempotency_keys` in `authz` | share `directory.idempotency_keys` | Rule 2 (one owner per store); C7 contract is shared via `libs/idempotency` (§3.6 D-idem), storage is not. |

### 3.3 Seed routine — `SeedBuiltin`

```go
// modules/authz/seed.go (module root, exported; cmd/asmita is the only caller)
// SeedBuiltin idempotently provisions the platform catalog for one tenant on the
// system_batch pool: the 25 system permissions (§3.3 table), the `tenant-admin`
// role bound to all of them, and policy_state at version 1. Every write is
// ON CONFLICT DO NOTHING, so re-runs are no-ops that change nothing, bump
// nothing and audit nothing (SD2 no-op rule). Data-only: no audit row — tenant
// provisioning audit belongs to M5.4's audited-onboarding task (§7).
func SeedBuiltin(ctx context.Context, systemPool *pgxpool.Pool, t tenancy.Tenant) error
```

One tx (`tenancy.Begin` on `systemPool`; `system_batch` is `BYPASSRLS` but the GUC keeps row
writes tenant-tagged): (1) insert the 25 permissions `ON CONFLICT (tenant_id, lower(name)) DO
NOTHING`; (2) insert `tenant-admin` the same way, then `SELECT` its id by `(tenant_id, lower(name))`
(the generated id differs on re-runs — always re-read); (3) insert its 25 `role_permissions`
`ON CONFLICT DO NOTHING`; (4) `INSERT policy_state (…, version 1) ON CONFLICT (tenant_id) DO
NOTHING`. Commit.

**The 25 system permissions** (`is_system = true`, all bound to `tenant-admin`; descriptions are
the console copy `024b`'s catalog column renders):

| # | name | resource | description |
|---|---|---|---|
| 1 | `user.read` | `user` | List and view users |
| 2 | `user.write` | `user` | Create and update users |
| 3 | `user.delete` | `user` | Deactivate users |
| 4 | `group.read` | `group` | List and view groups |
| 5 | `group.write` | `group` | Create and update groups |
| 6 | `group.delete` | `group` | Delete groups |
| 7 | `role.read` | `role` | List and view roles |
| 8 | `role.write` | `role` | Create and update roles |
| 9 | `role.delete` | `role` | Delete roles |
| 10 | `permission.read` | `permission` | View the permission catalog |
| 11 | `session.read` | `session` | List sessions |
| 12 | `session.delete` | `session` | Revoke sessions |
| 13 | `client.read` | `client` | List OIDC clients |
| 14 | `client.write` | `client` | Create and update OIDC clients |
| 15 | `identity_provider.read` | `identity_provider` | List identity providers |
| 16 | `identity_provider.write` | `identity_provider` | Create and update identity providers |
| 17 | `signing_key.read` | `signing_key` | View signing keys |
| 18 | `signing_key.write` | `signing_key` | Rotate signing keys |
| 19 | `attribute_schema.read` | `attribute_schema` | View the attribute schema |
| 20 | `attribute_schema.write` | `attribute_schema` | Publish the attribute schema |
| 21 | `tenant_config.read` | `tenant_config` | View tenant configuration |
| 22 | `tenant_config.write` | `tenant_config` | Update tenant configuration |
| 23 | `audit.read` | `audit` | View the audit log |
| 24 | `provisioning.read` | `provisioning` | View provisioning status |
| 25 | `provisioning.write` | `provisioning` | Run provisioning operations |

Naming: **singular** resource, dotted `<resource>.<verb>` (§8 Q1 recommendation — the table above
uses it; if the user answers plural, only these 25 `name` values change, and `resource` stays
singular per `024b`'s Resource column; structure is fixed). The table lives in
`internal/catalog/seed.go` as a `[]PermissionSpec` literal; `resource` is derived as the name's
prefix before the last dot (unit-tested: `strings.TrimSuffix(name, "."+verb)` == resource).

### 3.4 `policy_version` semantics (SD2)

```go
// internal/catalog/store.go — runs on the CALLER's mutation tx (C13), never alone.
func bumpPolicyVersion(ctx context.Context, tx pgx.Tx, t tenancy.Tenant, reason string) (int64, error)
// SQL, both statements in the caller's tx:
//   INSERT INTO policy_state (tenant_id, region, version, reason)
//     VALUES ($1, $2, 1, $3) ON CONFLICT (tenant_id) DO NOTHING;
//   UPDATE policy_state SET version = version + 1, bumped_at = now(), reason = $3
//     WHERE tenant_id = $1 RETURNING version;
```

- **Bumps**: role create/update (real change)/delete, permission grant/revoke, assignment
  add/remove. `reason` ∈ `{role.create, role.update, role.delete, permission.granted,
  permission.revoked, assignment.added, assignment.removed}`.
- **Does not bump**: reads; idempotent replays (the tx never re-runs); **no-op PATCH** (no column
  changes ⇒ no `UPDATE roles` ⇒ no bump and no audit row — D017 no-op precedent; alternative
  "audit every attempt" rejected: an audit row for a change that did not happen misleads forensics).
- **Concurrency**: the `UPDATE` takes the row lock, so concurrent mutations serialize and versions
  are distinct and monotonic (I6 proves it).
- **Unseeded tenant**: the self-healing `INSERT` (parent §8 Q-U1 = b) guarantees the row exists
  before the `UPDATE`; after seed version = 1, after any mutation ≥ 2. An absent row on a pure read
  returns version **0** (never seeded, never bumped) — `036b` treats 0 as "no cache entries yet".
- **What does NOT bump** (recorded limit, §8 Q5): directory-side group-membership changes. `authz`
  cannot write `directory` (rule 2), so an effective-permission change via group membership is
  stale for at most the D007 Q5 TTL window; `036b` may later key on a directory-side counter.

### 3.5 Store signatures — `internal/catalog`

```go
package catalog

type Store struct { /* pool *pgxpool.Pool; audit auditcontract.AuditRecorder; log *slog.Logger */ }
func NewStore(pool *pgxpool.Pool, audit auditcontract.AuditRecorder, log *slog.Logger) *Store

type Role struct {
    ID, Name, Description string          // ID is the uuid as string (JSON-ready)
    IsSystem              bool
    CreatedAt, UpdatedAt  time.Time
    PermissionCount       int64           // computed (research Q9)
    UserCount, GroupCount int64
}
type RoleDetail struct {
    Role        Role
    Permissions []Permission             // bound rows (name/resource/description)
    Users       []AssignmentRef          // {ID, Missing bool} — display resolved in httpapi (§3.8)
    Groups      []AssignmentRef
}
type Permission struct {
    ID, Name, Resource, Description string
    IsSystem                        bool
    BoundTo                         int64   // roles granting it (024b catalog column)
}
type ListQuery struct { Search string; Limit, Offset int }

// errors (httpapi maps them; §3.6 table): ErrNotFound, ErrConflict, ErrSystemRole,
// ErrInvalid (name/description/format — includes an unknown permission *inside* a
// create payload, as a field error), ErrUnknownPermission (only for an addressed
// sub-resource path segment). One sentinel ⇒ one status (P3).

// Reads (RLS-scoped via tenancy.Begin on the tenant pool):
func (s *Store) ListRoles(ctx context.Context, t tenancy.Tenant, q ListQuery) ([]Role, int64, error)
func (s *Store) GetRole(ctx context.Context, t tenancy.Tenant, name string) (RoleDetail, error)
func (s *Store) ListPermissions(ctx context.Context, t tenancy.Tenant, q ListQuery) ([]Permission, int64, error)
func (s *Store) PolicyVersion(ctx context.Context, t tenancy.Tenant) (int64, error) // 0 when absent

// Mutations — ONE tx each: begin(tenancy.Begin) → write → bumpPolicyVersion →
// RecordAudit (in-tx, §3.7) → commit. Actor is the fixed "admin" until PEP/session
// actor lands (M3.3/036c; directory httpapi precedent Actor: "admin").
//
// Duplicate-race rule (F1): every INSERT into a unique-keyed table uses
// `ON CONFLICT DO NOTHING`; `RowsAffected == 0` ⇒ ErrConflict. Never
// SELECT-then-INSERT (a concurrent twin would surface 23505 as a 500). Any
// 23505 that still escapes is mapped to ErrConflict, never 500.
func (s *Store) CreateRole(ctx context.Context, t tenancy.Tenant, in CreateRoleInput) (Role, error)
   // in: Name, Description, Permissions []string (deduped; unknown → ErrInvalid field "permissions")
   // system names rejected (ErrConflict, §8 Q10 reserved set); one bump, one audit row
func (s *Store) UpdateRole(ctx context.Context, t tenancy.Tenant, name string, in UpdateRoleInput) (Role, error)
   // in: Name *string, Description *string (nil = unchanged; JSON null ⇒ 400, §3.6 edge table);
   // system rename → ErrSystemRole; real change only ⇒ bump+audit; no-op ⇒ 200, no bump, no audit
func (s *Store) DeleteRole(ctx context.Context, t tenancy.Tenant, name string) error
   // system → ErrSystemRole; permission/user/group counts are captured INSIDE this
   // method (pre-delete SELECTs) for the §3.7 audit payload — no return value needed;
   // ON DELETE CASCADE clears bindings+assignments in the same tx
func (s *Store) GrantPermission(ctx, t, roleName, permissionName string) error   // dup → ErrConflict (ON CONFLICT); unknown → ErrNotFound
func (s *Store) RevokePermission(ctx, t, roleName, permissionName string) error  // unbound → ErrNotFound
func (s *Store) AssignUser(ctx, t, roleName string, userID uuid.UUID) error      // dup → ErrConflict (ON CONFLICT)
func (s *Store) UnassignUser(ctx, t, roleName string, userID uuid.UUID) error    // unassigned → ErrNotFound
func (s *Store) AssignGroup(ctx, t, roleName string, groupID uuid.UUID) error    // symmetric
func (s *Store) UnassignGroup(ctx, t, roleName string, groupID uuid.UUID) error  // symmetric
```

Role lookups inside mutations resolve by `(tenant_id, lower(name))` (C11) and return `ErrNotFound`
with no existence signal difference between "no such role" and "other tenant's role" (404 either
way — enumeration-safe).

**Handler flow for assignments (F7)**: the httpapi handler calls `Principals.Users/Groups` **first**
— the seam opens its own directory tx (§3.8), existence miss ⇒ 404 — and only then invokes the
store mutation, whose single tx does role-resolve → `ON CONFLICT` insert → bump → audit. The seam
never runs inside the store's tx (different pools/schemas); both possible orders are 404-equivalent
(P2), but this is the specified one.

**Counts (F6)**: `permission_count`/`user_count`/`group_count` on list rows and `bound_to` on
catalog rows are **correlated `COUNT` subqueries** in the one list query — each served by a PK or
index prefix (`role_permissions (tenant_id, role_id, …)`, `ix_role_permissions_permission`), never a
4-way `JOIN` (which would multiply rows across the three independent dimensions). One row per role
out; N counts in, no fan-out.

### 3.6 HTTP API contract — `internal/httpapi`

Router mirrors `directory/internal/httpapi/router.go` exactly: `mut(method, path, fn)` wraps the
handler in the idempotency flow with `surface = method + " " + path`; `read(method, path, fn)` is
plain. **12 routes**:

| # | Method | Path | Handler | Idempotency-Key |
|---|---|---|---|---|
| 1 | GET | `/admin/v1/roles` | listRoles | — |
| 2 | POST | `/admin/v1/roles` | createRole | **required** |
| 3 | GET | `/admin/v1/roles/{role}` | getRole | — |
| 4 | PATCH | `/admin/v1/roles/{role}` | updateRole | **required** |
| 5 | DELETE | `/admin/v1/roles/{role}` | deleteRole | **required** |
| 6 | POST | `/admin/v1/roles/{role}/permissions` | grantPermission | **required** |
| 7 | DELETE | `/admin/v1/roles/{role}/permissions/{name}` | revokePermission | **required** |
| 8 | POST | `/admin/v1/roles/{role}/users` | assignUser | **required** |
| 9 | DELETE | `/admin/v1/roles/{role}/users/{userID}` | unassignUser | **required** |
| 10 | POST | `/admin/v1/roles/{role}/groups` | assignGroup | **required** |
| 11 | DELETE | `/admin/v1/roles/{role}/groups/{groupID}` | unassignGroup | **required** |
| 12 | GET | `/admin/v1/permissions` | listPermissions | — |

**Idempotency (C7, `012` §3.5 verbatim)**: absent `Idempotency-Key` on any mutation ⇒ **400
`invalid_request`**. Claim of `(tenant_id, surface, key)` runs **in the same tx** as the business
write (`012` §3.5): committed row ⇒ replay stores the byte-identical 2xx body+status; a replay with
a **different** request hash ⇒ **409 `idempotency_key_reuse`**; only 2xx responses are cached
(claim row rolls back with any 4xx/5xx, so a retry re-executes). Request hash =
`method + "\n" + path + "\n" + canonicalJSON(body)` — **canonical JSON**: key order and whitespace
do NOT change it (directory `idempotency.go:27-32`, `012` §3.5), any *value* change does ⇒ a
reordered-but-identical replay is accepted as a replay, a changed value ⇒ 409.

**D-idem — idempotency extraction (rule 10: extract at second use).** The *store* + hash + sentinel
move to a new internal lib `libs/idempotency`; the per-module HTTP glue stays (problem mapping is
module-owned):

```go
package idempotency
// New validates `table` (must match ^[a-z][a-z0-9_]*\.[a-z][a-z0-9_]*$ — an
// error is returned and the value is never interpolated unvalidated) and returns
// the store; directory's original New() took no args (fixed table), the lib
// parameterises it for per-schema reuse.
func New(table string) (*Store, error)                          // table = "<schema>.idempotency_keys"
func (s *Store) Claim(ctx context.Context, tx pgx.Tx, tenantID, region, surface, key, hash string) (replay *Replay, claimed bool, err error)
func (s *Store) Finish(ctx context.Context, tx pgx.Tx, tenantID, surface, key string, status int, body []byte) error
func RequestHash(method, path string, body []byte) string      // canonical-JSON body (012 §3.5)
var ErrKeyReuse = errors.New("idempotency key reused with a different request")
type Replay struct{ Status int; Body []byte }
```

Directory's `internal/idempotencystore` moves here (its `httpapi` switches import — **behavior-
preserving**; directory's existing idempotency tests are the safety net and must stay green),
authz's `httpapi` uses it directly with `table = "authz.idempotency_keys"`. Alternative rejected:
duplicating the store in `authz/internal` (~100 lines of correctness-critical claim/replay logic
twice — the implementation-critic's no-duplication axis, and rule 10 governs over minimal-diff here).
If the user rejects the extraction at review, the fallback is the duplicate — the authz-side
behaviour in this section is identical either way.

**DTOs** (JSON; `policy_version` on every read — C14):

```jsonc
// GET /admin/v1/roles?q=&limit=50&offset=0   → 200
{ "roles": [ { "id": "…uuid…", "name": "engineering-lead", "description": "…",
    "is_system": false, "permission_count": 8, "user_count": 6, "group_count": 2,
    "created_at": "…", "updated_at": "…" } ],
  "total": 42, "policy_version": 7 }

// POST /admin/v1/roles  {"name":"engineering-lead","description":"…","permissions":["user.read"]}
//   → 201  {"role": {…same shape…}}          (no Location header — F8, `012` parity)
// GET /admin/v1/roles/{role}  → 200
{ "role": {…}, "policy_version": 7,
  "permissions": [ { "name": "user.read", "resource": "user", "description": "List and view users" } ],
  "users":  [ { "id": "…uuid…", "name": "Alice Anderson", "missing": false } ],
  "groups": [ { "id": "…uuid…", "name": "Engineering",    "missing": false } ] }
// PATCH /admin/v1/roles/{role}  {"name"?: "…", "description"?: "…"} → 200 {"role": {…}}
// DELETE /admin/v1/roles/{role} → 204
// POST /admin/v1/roles/{role}/permissions  {"name":"user.read"}            → 204
// DELETE /admin/v1/roles/{role}/permissions/{name}                          → 204
// POST /admin/v1/roles/{role}/users  {"user_id":"…uuid…"}                   → 204
// DELETE /admin/v1/roles/{role}/users/{userID}                              → 204
// POST /admin/v1/roles/{role}/groups {"group_id":"…uuid…"}                  → 204
// DELETE /admin/v1/roles/{role}/groups/{groupID}                            → 204
// GET /admin/v1/permissions?q=&limit=&offset=  → 200
{ "permissions": [ { "name": "user.read", "resource": "user", "description": "…",
    "is_system": true, "bound_to": 9 } ], "total": 25, "policy_version": 7 }
```

**Validation**: `name` `^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$` (C11/Q10); reserved = `tenant-admin`
case-insensitive (§8 Q2) ⇒ create/rename **409 `conflict`**; `description` ≤ 512 chars; `q` matches
`lower(name) LIKE '%'||lower($q)||'%'` (roles) / `lower(name)` (permissions). Paging verbatim from
directory `support.go:40-60`: `limit` absent ⇒ 50; present but non-integer or `< 1` ⇒ **400**
*"limit must be a positive integer"*; `> 200` ⇒ **clamped to 200** (not an error); `offset` absent ⇒
0, non-integer or `< 0` ⇒ **400** *"offset must be a non-negative integer"*. Path-segment uuids
parse via the `pathUUID` pattern ⇒ **400** *"invalid <name>"*; body-field uuids ⇒ **422** field
error — both before the seam is called (directory's own path/body split).

**Edge cases (F2 — complete enumeration; the implementer does not improvise these)**:

| Class | Case | Behaviour |
|---|---|---|
| Body | unreadable or > `maxBodyBytes` (`http.MaxBytesReader`, directory `idempotency.go:62-64` value verbatim) | **400** `invalid_request`, *"request body is unreadable or too large"* |
| Body | malformed JSON / wrong types / trailing garbage | **400** `invalid_request` |
| Body | PATCH field present but `null` (`"name": null`) | **400** `invalid_request` — `null` ≠ absent; absent = unchanged (JSON `omitempty`-style pointers) |
| Body | PATCH `{}` (both fields absent) | **200**, no-op: no write, no audit, no bump (§3.4) |
| Body | create with `permissions: []` | allowed (role with zero grants) |
| Body | create with duplicate entries in `permissions` | deduped silently (set semantics) |
| Input | `q` empty or absent | no filter (all rows) |
| Input | `q` > 256 chars | **400** `invalid_request` (bounds the `LIKE` pattern) |
| Input | `limit` non-integer or `< 1` | **400** *"limit must be a positive integer"* |
| Input | `limit` > 200 | **clamped to 200** (not an error — `support.go:48-50`) |
| Input | `offset` non-integer or `< 0` | **400** *"offset must be a non-negative integer"* |
| Input | name length 64 ✓ / 65 ✗; description 512 ✓ / 513 ✗ | boundary rows of U1 |
| Input | `{role}`/`{name}` name-addressed segment malformed/over-long | **404** (lookup misses — no format check on read) |
| Input | `{userID}`/`{groupID}` uuid segment malformed | **400** *"invalid <name>"* (`pathUUID` precedent); body-field uuid ⇒ **422** |
| Concurrency | two same-name creates / same grant / same assignment racing | `ON CONFLICT DO NOTHING` ⇒ one 2xx, one 409 — never 500 (F1 rule) |
| Concurrency | two different mutations bumping `policy_version` | row lock ⇒ distinct monotonic versions (I6) |
| Context | no `app.tenant_id` GUC (store called outside `tenancy.Begin`) | RLS predicate is `NULL` ⇒ reads return 0 rows, `WITH CHECK` rejects writes — **deny-closed**, no cross-tenant leak (never a 500 that leaks) |
| Out-of-band | another module writing `authz.*` tables | impossible by rule 2 (only `authz` touches its schema); `system_batch` maintenance writes go through `SeedBuiltin`-style idempotent paths |
| Orphan | assigned user/group later deleted/inactive | read path marks `missing:true` (§3.8); no FK exists to cascade (C12) |
| Replay | idempotency replay after a 4xx | claim row rolled back with the 4xx ⇒ retry re-executes (`012` §3.5) |

**Problems** (RFC 9457, directory `errors.go` shape — `writeProblem(w, status, code, detail,
fields…)`): `invalid_request` 400 · `not_found` 404 · `conflict` 409 (name taken, already granted,
already assigned, reserved/system name, system rename/delete/refused-permission-edit,
`idempotency_key_reuse`) · `unprocessable_entity` 422 (format/length/field errors incl. an unknown
permission **inside a create payload** — `ErrInvalid` with `field:"permissions"` — and bad **body**
uuids) · `internal` 500. Malformed **path** uuids are 400 `invalid_request` (`pathUUID`). Assignment
conflict detail carries `024b`'s copy: *"That group already has this
role."* (`users`: *"That user already has this role."*). Sub-resource addressing unknown role/
permission/principal ⇒ **404** (`ErrNotFound` / `ErrUnknownPermission`). Sentinel split (F3):
`ErrUnknownPermission` maps **only** to 404 (addressed path segment); an unknown permission in a
create payload is `ErrInvalid` ⇒ 422 — one sentinel, one status (U5 pins both rows).

**System-role mutation matrix** (§8 Q-S1 recommendation (b)): rename **409** · delete **409** ·
description **200** · permission grant/revoke **409** (fixed at seed — also removes the
self-lockout vector of stripping `role.write` from `tenant-admin`) · assignments **204** (the
admin bootstrap must work). `024b` only pins "no delete"; this is stricter and lockout-free.

**PRG**: the API returns **201 + the new row's contract shape** or **204** (JSON) — **no
`Location` header** (grep-verified: none exists in `012`, `024b` or directory's httpapi; adding one
would also break byte-identical replay, since the stored record is status+body only). M5.1's
console derives the detail URL from the returned `name` for its 303 redirect + typed-phrase
dialog (`024b` note). No HTML here.

### 3.7 Audit rows (in-tx, SD4, `035 appendRotationAudit` template)

One `auditcontract.Entry` per mutation, written **on the mutation tx** after the business write +
bump, `EventID: ids.New()` (uuidv7), `Actor: "admin"`, `Source: "authz.catalog"`,
`CorrID/OpID: gwycontract.RequestID/OpID(ctx)`, `Subject` omitted (audit-only), `Payload` metadata-
only (ids + names + counts — **never** PII beyond identifiers, `025` §4b outcome rule):

| Action | Entity | Payload |
|---|---|---|
| `authz.role.create` | `role/<id>` | `{resource_type:"role", resource_id:<role uuid>, name, description, permissions:[…]}` |
| `authz.role.update` | `role/<id>` | `{resource_type:"role", resource_id:<role uuid>, name, old_name?, changed:[…]}` (`changed` ⊆ {name, description}) |
| `authz.role.delete` | `role/<id>` | `{resource_type:"role", resource_id:<role uuid>, name, permission_count, user_count, group_count}` (pre-delete capture) |
| `authz.permission.granted` | `role/<id>` | `{resource_type:"permission", resource_id:<permission uuid>, role, permission}` |
| `authz.permission.revoked` | `role/<id>` | `{resource_type:"permission", resource_id:<permission uuid>, role, permission}` |
| `authz.assignment.added` | `role/<id>` | `{resource_type:"assignment", resource_id:<role uuid>, role, principal_type:"user"\|"group", principal_id}` |
| `authz.assignment.removed` | `role/<id>` | `{resource_type:"assignment", resource_id:<role uuid>, role, principal_type, principal_id}` |

**`resource_type`/`resource_id` are mandatory on every row (F2)** — two independent reasons:
(1) `025` S1 resolves the Resource cell's **type** from `payload.resource_type` (the action-prefix
map derives **nothing** for `authz.*` ⇒ `—`) and its **id** from `payload.resource_id` else
`audit_log.subject` — and authz entries are audit-only with `Subject` omitted (SD4), so without
`resource_id` the id would not render either; (2) the three §4.1 tokens this design adds
(`role`/`permission`/`assignment`) generate S3's filter options, which read
`payload->>'resource_type'` only — one writer family per token, matching directory's
`recordMutation` shape (`support.go:81-85`). `assignment` rows carry the **role** uuid as
`resource_id` (an assignment's home is the role; the principal is `principal_type`/`principal_id`
metadata), so the drawer still resolves `assignment · <role-uuid>` to a real row. Key names match
`025` §4.2's directory row (`resource_type` + `resource_id`).

No event subject is paired (SD3) — these are audit-only facts. `025` §4.1 gains tokens `role`,
`permission`, `assignment` and the seven action rows join its action registry + §4.2 payload-keys
table (§5) — all with live writers.

### 3.8 Directory seam — `PrincipalReader`

```go
// modules/directory/contract/principal.go (new file; consumer-facing read model, S1a precedent)
package contract

type PrincipalRef struct {
    ID   string
    Name string // user display name / group name; "" ⇒ caller renders a fallback
}
type PrincipalReader interface {
    // Users resolves the tenant's ACTIVE user ids; missing key = unknown OR not
    // active (deleted/disabled/pending-deletion) — callers map that to 404 at
    // write time and to Missing:true at read time. Malformed ids parse-fail to
    // missing (defensive; the API validates format with 422 before calling).
    Users(ctx context.Context, tenantID string, ids []string) (map[string]PrincipalRef, error)
    Groups(ctx context.Context, tenantID string, ids []string) (map[string]PrincipalRef, error)
}
```

- **Impl**: `modules/directory/internal/principals` — two batched queries
  (`WHERE tenant_id=$1 AND id = ANY($2::uuid[]) AND status/ deleted-predicate`), tx via
  `tenancy.Begin` on the pool with the **passed** `tenantID` (never ambient request input — C4).
  Root constructor `directory.NewPrincipalReader(pool *pgxpool.Pool) contract.PrincipalReader`
  (mirrors `directory.NewSubjectResolver`).
- **Sealed by design (§0b)**: `PrincipalReader` is a *consumer-side cross-module contract*, not an
  extension point — the directory is the **sole legitimate implementer** (it owns `users`/`groups`;
  rule 2 forbids anyone else reading that schema), so it gets **no registry and no default-factory**
  (STRUCTURE rule 5's registry pattern applies to swappable seams — hashers, `Check`, `Publisher` —
  not to ownership seams; precedent: `UserResolver`, `VerifyPasswordForSubject`, `UserReader` all
  ship without registries). M3.1 builds **no SPI registry of any kind**; the only registry in Part 4
  is `contract.Register/Default` for the `Check` seam, which arrives in `036b` (parent §5).
- **Why a new seam instead of `UserReader.Account`** (alternatives): `Account` is single-subject
  and profile-heavy (email + attributes — more than the console needs, N+1 for the assignment
  table); a denormalized `label` column on assignment rows would drift on rename with no event
  consumer to fix it (SD3). One batch seam = fresh names, one round trip, existence and display
  from the same source of truth.
- **Used by**: write validation (assign ⇒ `Users(ctx,t,[id])`, key absent ⇒ **404**) and read
  display (detail ⇒ batch resolve; absent key ⇒ `Missing: true`, `name:""` — M5.1 renders
  "(removed user)"; this is also the read-time answer to orphaned assignments, §8 Q6).
- **`authz` imports `directory/contract` only** (rule 1); cmd wires the impl (§3.9).

### 3.9 `cmd/asmita` wiring + Makefile

```go
// cmd/asmita/authz.go (new) — mirrors wireDirectory (main.go:270)
// wireAuthz mounts the authz admin routes on the SAME dev-admin tenant as the
// directory admin API (DIRECTORY_TENANT_ID — one env for the whole /admin/v1
// surface; deny-closed when unset). The PrincipalReader impl is constructed here:
// only cmd wires modules (rule 1).
func wireAuthz(log *slog.Logger, tenantPool *pgxpool.Pool, auditStore *audit.Store) []contract.Route {
    tenantID := os.Getenv("DIRECTORY_TENANT_ID")
    if tenantID == "" {
        log.Warn("authz admin API disabled: DIRECTORY_TENANT_ID unset")
        return nil
    }
    region := envOr("DIRECTORY_REGION", "local")
    log.Warn("authz admin API enabled (dev-only until M3.3 PEP)", "tenant_id", tenantID, "region", region)
    return authz.AdminRoutes(authz.AdminConfig{TenantID: tenantID, Region: region}, authz.AdminDeps{
        TenantPool: tenantPool, Audit: auditStore, Log: log,
        Principals: directory.NewPrincipalReader(tenantPool),
    })
}
```

- `main.go`: after line 157, `routes = append(routes, wireAuthz(log, tenantPool, auditStore)...)`
  (env gate ⇒ zero behaviour change when unset; PEP gating arrives with `036c`).
- **Seed hook**: in `runSeedOIDCConformance` (`authn.go:122-135`), after `EnsureTenant`:
  `if err := authz.SeedBuiltin(ctx, pool, tenancy.Tenant{ID: tenant.ID, Region: tenant.Region}); err != nil { return err }`
  — the only tenant-creation command that exists today; M5.4 moves seeding to real provisioning
  (§1 non-goal). The seed command has no audit store (data-only seed, §3.3).
- **Makefile**: add `go run ./cmd/asmita migrate -schema authz -dir modules/authz/migrations up; \`
  to the `test-integration` migrate block (Makefile:47-49). `go.work` gains `modules/authz`.
- **Env**: no new variable (reuses `DIRECTORY_TENANT_ID`/`DIRECTORY_REGION` — one dev-admin tenant
  for the whole console surface; alternative `AUTHZ_TENANT_ID` rejected: two gates can disagree and
  the console needs both APIs on one tenant anyway).

### 3.10 Behaviour changes

New surface only: 12 routes (when `DIRECTORY_TENANT_ID` is set), one seed hook, one Makefile line.
Existing behaviour changes **only** if D-idem is accepted: directory's idempotency store moves to
`libs/idempotency` (import swap, byte-identical behaviour, its tests stay green). Nothing else in
`directory`/`authn`/`gateway` changes; when the env gate is unset the binary is byte-for-byte
equivalent in behaviour to HEAD.

## 4. Test plan (enumerated)

**Unit** (`internal/catalog/catalog_test.go`, `internal/httpapi/httpapi_test.go` — no DB):

1. **U1** validation boundary table: `engineering-lead`, `a`, `A.b_9`, **64 chars** ⇒ accept;
   `-x`, `x y`, `x/y`, **65 chars**, empty, `tenant.Admin`-with-space ⇒ reject with the right field
   error; description **512 chars** ⇒ accept, **513** ⇒ reject.
2. **U2** reserved names case-insensitive: `tenant-admin`, `Tenant-Admin` ⇒ reserved (409 path);
   `admin`, `tenant-admin2` ⇒ not reserved.
3. **U3** `RequestHash` (canonical-JSON, `012` §3.5): same method+path+body ⇒ equal; **reordered
   keys / whitespace-only body ⇒ equal** (`idempotency.go:27-32` semantics); a changed *value* ⇒
   different hash; different method ⇒ different.
4. **U4** DTO golden marshalling: list/detail/permission/problem JSON field sets exactly as §3.6.
5. **U5** error→problem mapping table (one row per sentinel): `ErrNotFound`→404, `ErrConflict`→409,
   `ErrSystemRole`→409 (+detail), `ErrInvalid`→422 field (incl. unknown permission **in payload**,
   `field:"permissions"`), `ErrUnknownPermission`→**404 only** (addressed sub-resource), missing
   key→400, path-uuid→400, `ErrKeyReuse`→409 `idempotency_key_reuse` (F3 split pinned).
6. **U6** seed spec shape: exactly 25 entries; all `is_system`; every `resource` == name prefix
   before the last dot; every description non-empty; every name matches `^[a-z_]+\.[a-z]+$`.
7. **U7** bump `reason` constants == the seven audit actions (compile-time table test).
8. **U8** list query parsing: `limit` absent→50; `limit=0`/`abc`→400 *"positive integer"*;
   `limit=999`→clamped 200; `offset=-1`→400 *"non-negative integer"*; bad path uuid→400
   *"invalid"*; bad body uuid→422; `q` empty→no filter; `q` 257 chars→400.
9. **U9** `principals` seam unit (directory): malformed id ⇒ missing (no error); duplicate ids ⇒
   deduped map keys.

*(Unit list ends at U9 — F5: `Claim`/`Finish` need a real tx and moved to I17.)*

**Integration** (`catalog_integration_test.go` + `cmd/asmita` wiring tests, `-tags=integration`,
real Postgres, two tenants `t1`/`t2`):

11. **I1** migration replay: `000001` up ⇒ 7 tables exist; down ⇒ all gone; up again ⇒ clean
    (runner test in `cmd/asmita/internal/migrate/authz_migration_integration_test.go`, authn
    replay pattern incl. `schema_migrations` bookkeeping).
12. **I2** tenant scoping: `t1` creates a role; `t2` list ⇒ empty; `t2` GET/PATCH/DELETE `t1`'s
    role name ⇒ 404; direct cross-tenant INSERT under `t2`'s GUC ⇒ `WITH CHECK` rejects; with no
    GUC under `tenant_app` ⇒ 0 rows read (RLS `FORCE` proof, M1.6 style).
13. **I3** seed idempotency: `SeedBuiltin` twice ⇒ 25 permissions + `tenant-admin`
    (`is_system`, `bound_to=25`) + 25 bindings + `policy_state` v1 both times; second run inserts
    nothing (row counts unchanged, no dup on `lower(name)`).
14. **I4** role CRUD + idempotency: create ⇒ 201 + row body (no `Location` header — F8) + one
    `authz.role.create` audit row (metadata-only — assert exact payload keys incl.
    `resource_type`/`resource_id`); replay same key + same values (whitespace/key-order may
    differ — canonical hash) ⇒ **byte-identical** status+body, **no** second audit, **no** bump;
    replay different values ⇒ 409 `idempotency_key_reuse`; missing key ⇒ 400; PATCH ⇒ 200 + audit +
    bump; DELETE ⇒ 204 + audit with pre-delete counts.
15. **I5** no-op PATCH (identical description) ⇒ 200, **zero** audit rows, **zero** bump.
16. **I6** bump monotonic: after seed v1; +1 per mutation; two concurrent creates ⇒ two distinct
    consecutive versions (no lost update — goroutines on separate txs).
17. **I7** system role matrix: DELETE⇒409 · rename⇒409 · description⇒200 · grant/revoke
    permission⇒409 · assign user⇒204 (Q-S1(b) enforced server-side, not just UI-disabled).
18. **I8** name rules: duplicate different-case ⇒ 409; invalid charset ⇒ 422; reserved
    `Tenant-Admin` create ⇒ 409; rename onto existing ⇒ 409; rename system ⇒ 409.
19. **I9** assignments: assign unknown-but-valid uuid ⇒ 404 (seam miss); invalid uuid ⇒ 422;
    duplicate ⇒ 409 (copy *"already has this role."*); unassign ⇒ 204 + audit; unassign missing ⇒
    404; DELETE role ⇒ all its user+group assignment rows gone (cascade) and the audit payload
    carried the pre-delete counts.
20. **I10** grants: unknown permission sub-resource ⇒ 404; unknown in create payload ⇒ 422;
    duplicate grant ⇒ 409; revoke ⇒ 204 + audit + bump; revoke unbound ⇒ 404.
21. **I11** counts: list `permission_count`/`user_count`/`group_count` and catalog `bound_to`
    match the graph after seed + one grant + one assign (computed-count proof, research Q9).
22. **I12** `policy_version` present on all three read endpoints and == `policy_state.version`.
23. **I13** seam through the API: assign an **inactive/deleted** `t1` user ⇒ 404; detail of an
    assigned-then-deactivated user ⇒ `missing:true`, `name:""`; assigned active user/group ⇒
    display names resolve (batch, one round trip).
24. **I14** wiring (`cmd/asmita/authz_integration_test.go`): `DIRECTORY_TENANT_ID` set ⇒ route
    table contains exactly the 12 authz routes; unset ⇒ zero (deny-closed; this test is the
    gate's **first** coverage — no directory wiring-test precedent exists, F4; `t.Setenv` works
    because `wireAuthz` reads the env at call time).
25. **I15** seed hook: `runSeedOIDCConformance` path leaves `tenant-admin` + 25 permissions on a
    migrated schema (integration test invoking the command function, not the binary).
26. **I16** directory-seam isolation: `t2`'s `Users(ctx,"t2", t1-user-id)` ⇒ missing key (RLS
    bounds the seam itself).
27. **I17** `libs/idempotency` relocated store proofs (real Postgres, `-tags=integration` — moved
    from `directory/internal/idempotencystore/store_integration_test.go`, which travels with the
    store): `Claim` fresh ⇒ `claimed=true`; second claim same values ⇒ `Replay` with stored
    status/body; different hash ⇒ `ErrKeyReuse`; `Finish` writes status+body; a rolled-back tx
    (the 4xx path) leaves no row.

**Done-when proof** (recorded in §10 at build): a live walk — seed tenant ⇒ create role ⇒ grant
2 permissions ⇒ assign 1 user + 1 group ⇒ read back counts + names ⇒ replay an idempotent create ⇒
inspect audit rows (`authz.*`, metadata-only) ⇒ cross-tenant probe ⇒ `policy_version` moved per
mutation — plus `make check`, `make test-integration`, `make docs-links`.

## 5. Same-change docs

| Doc | Change |
|---|---|
| `modules/authz/README.md` | new dossier (template `docs/templates/module-readme.md`): ownership, schema, routes, seed, seam, verify commands |
| `docs/STRUCTURE.md` | §2 module inventory + `authz` schema/migrations row; §2.6 per-schema runner note; `libs/idempotency` row + `directory`/`authz` edges (D-idem); §5 no new *external* dep |
| `docs/designs/M1-identity-directory/012-admin-crud.md` | §3.5 note: idempotency store now `libs/idempotency` (moved, behaviour identical; hash stays canonical-JSON per §3.5) — only if D-idem accepted |
| `docs/designs/UX-design/025-audit-and-states.md` | §4.1 resource-type rows `role`/`permission`/`assignment` (all **live** — every one has a writer, §3.7); §4 action registry + human labels for the seven `authz.*` actions; §4.2 payload-keys row (`resource_type` + `resource_id` + per-action metadata keys, per §3.7) |
| `docs/designs/UX-design/024b-roles-permissions.md` | contract-caveat resolution note: `036a` §3.6 serves the pinned C7 shape; record the §8 Q1 naming outcome if it differs from the fictional `users.read` example (parent constraint 4: example data is fictional) |
| `ARCHITECTURE.md` | component row already says "relational permission catalog … (M3)" — no change (it describes Part 4 as a whole); verify `make docs-links` still green |
| `docs/index.md` / ADR index | register ADR `006` wherever ADRs are indexed (check `docs/decisions/` + `docs/index.md` conventions at build — G2 "one authority per kind") |
| HTML companions | `036` + `036a` siblings produced **ad-hoc with the `html-artifact` skill** when presented for review (AGENTS rule — no committed generator; Markdown stays the source of truth); `025`/`024b` if amended; ADR `006` stays Markdown-only |
| `go.work` | add `modules/authz` |

## 6. Rollback

- **Migration**: `make migrate schema=authz dir=modules/authz/migrations direction=down` runs
  `000001_authz_catalog.down.sql` (drops the 7 tables in child→parent order; policies die with
  their tables; no other schema references `authz` — C3 guarantees zero external FK).
- **Code**: revert the commit. With `DIRECTORY_TENANT_ID` unset the routes never register, so a
  half-reverted deploy is behaviour-neutral. The directory seam (`PrincipalReader`) is additive
  read-only — removing it is an import swap back.
- **Data**: the catalog is entirely re-seedable (`SeedBuiltin` is idempotent); role data is
  tenant-authored and would be lost on down — accepted (v1, no production tenants yet).

## 7. Dependencies & sequencing

Depends M2 ✓ (all `[x]`) · directory groups/memberships (M1.2 ✓) · audit `RecordAudit` (M0.6 ✓) ·
`tenancy.Begin` (M1.1 ✓) · gateway `Route` (M0.3 ✓). No new external dependency (small-libs;
`libs/idempotency` is internal). Sequences: **M3.1 → M3.2** (`036b` reads this schema: `Check`
evaluates over `role_permissions` + both assignment tables + `policy_state`; the `ix_*_user/_group`
indexes exist for it). M5.4 later moves `SeedBuiltin` to provisioning and owns provisioning audit;
M5.2 owns OpenAPI; M5.1 owns the console + PRG.

## 8. Open questions (user decisions; each carries a recommendation)

**All 7 questions below were answered by the user on 2026-12-04** (every one at its recommended
option) — rows marked ✅ carry the decision.

| # | Question | Options | Recommendation |
|---|---|---|---|
| Q1 ✅ **(a)** 2026-12-04 | **Permission naming style** — singular `user.read` (Zitadel style, `024b`'s Resource column is singular) vs plural `users.read` (the `024b` wireframe's *fictional* example)? The strings become AuthZEN `action.name` (SD5), so this is semi-permanent. | (a) singular `user.read`; (b) plural `users.read`; (c) Zitadel-style RPC `user.write` is (a) — same thing. | **User picked (a) singular** — matches `024b`'s own Resource column, Zitadel's shipped convention, and AuthZEN's `<resource>.<action>` legibility; the wireframe's `users.read` is explicitly fictional example data (parent constraint 4). One-line seed-table change if overridden. |
| Q2 ✅ **(a)** 2026-12-04 | **Built-in role set** — what ships seeded? | (a) one `tenant-admin` bound to all 25; (b) none (empty catalog until admins make roles); (c) a starter set (`tenant-admin` + e.g. `auditor` bound to `*.read`). | **User picked (a)** — `024b` needs *a* system role to prove the undeletable path, and the tenant needs an admin bootstrap; a starter set invents product policy (defer until a customer asks). |
| Q3 ✅ **(a)** 2026-12-04 | **Default-role-on-registration** — register `authn.registration.default_role` in the `017` registry now, or defer? | (a) defer (no consumer until registration wires it); (b) register now with empty default. | **User picked (a) defer** — registry keys exist to be *consumed* (G1 proof pattern); an unconsumed key is speculative. Revisit when registration (M2.5 carry-forward) or M5.4 asks. |
| Q5 ✅ **(a)** 2026-12-04 | **Bump granularity + membership staleness** — confirm: every authz catalog mutation bumps `policy_state`, and directory-side group-membership changes do **not** (authz cannot write `directory`), so group-derived effective perms are stale for at most the D007 Q5 TTL? | (a) as stated, staleness bounded by TTL, seam noted for `036b`; (b) directory emits membership events → authz bumps (needs a consumer — SD3 says none exists). | **User picked (a)** — no cross-module write, no speculative events; the TTL already bounds decision staleness by design (D007 Q5). Record the limit in `036b`'s cache design. |
| Q6 ✅ **(a)** 2026-12-04 | **Orphaned assignments** — user/group deleted after assignment: validate-on-write only, or also purge? | (a) validate-on-write now + read-time `missing:true` marker (§3.8); event purge when a consumer exists (M5.3+); (b) synchronous cross-module check at delete time (forbidden — rule 2). | **User picked (a)** — rule 2 blocks (b); the read-time marker means the UI never shows phantom principals; purge is an event consumer (none exists, SD3). |
| Q10 ✅ **(a)** 2026-12-04 | **Role-name rules** — charset, length, uniqueness, reserved set? | (a) `^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`, case-insensitive unique per tenant, display preserves case, `tenant-admin` reserved; (b) allow spaces/UTF-8 display names. | **User picked (a)** — name-addressed routes stay URL-clean without encoding games; (b) buys prettier names at the cost of percent-encoding in every route + uniqueness edge cases. Reserved set = the seeded system names (grows with Q2 if overridden). |
| Q-S1 ✅ **(b)** 2026-12-04 | **System-role mutation scope** — what may an admin do to `tenant-admin`? | (b) rename ✗ · delete ✗ · description ✓ · permission grant/revoke ✗ (fixed at seed) · assignments ✓; (a) permissions also editable (self-lockout vector: stripping `role.write` bricks role admin); (c) fully read-only except assignments. | **User picked (b)** — v1 has exactly one system role already bound to *all* 25 permissions, so "editable" would only ever mean *removing* access (the lockout); (c) also forbids nothing extra today. UI already disables delete (`024b`); this makes the server enforce the whole matrix. |

Not asked (already decided, listed for the record): flat roles + no composites (parent §7,
research Q2/Q4) · computed counts (§3.2 note, research Q9) · `authz.*` audit tokens (SD4) ·
`authz.v1.*` reserved-not-emitted (SD3) · self-healing `policy_state` (parent Q-U1 = b) ·
idempotency extraction (§3.6 D-idem, rule 10) · env reuse (§3.9).

## 9. Grill record

### Round 1 — self-grill (`design-grill` answers 1–17 + §2b probes P1–P6) — 2026-12-03

**Answers 1–17** (each against `036a` + parent `036`):

1. *Restate + extension surface* — §0/§1 state goal, non-goals, contract impact, Done-when in
   ≤5 lines; extension surface = sealed `PrincipalReader` (§3.8) + the `Check`/cache registries
   deferred to `036b` (parent §5). ✓ *(F7 tightened the "sealed" statement.)*
2. *Simplest version / deletable* — non-goals list (§1) + deferral table (parent §7) enumerate
   what is NOT built; this pass deleted an unused index (F5) and an unused return type (F4). ✓
3. *Alternatives per decision* — §3.2 notes table, D-idem (§3.6), §8 all carry ≥2 options with
   reasoning. ✓
4. *10x break* — correlated-COUNT counts instead of join fan-out (F6), `ON CONFLICT` under
   concurrent grants/creates (F1), bounded `q` (F2). ✓ *(fixed)*
5. *Contracts/versioning* — no event subject, no OpenAPI (M5.2), audit action names additive;
   no `authz/contract` DTOs in M3.1 (round-2 F9 deferred them to `036c`). ✓
6. *tenant_id+region every row* — all 7 tables carry both (+RLS `FORCE`), verified in §3.2. ✓
7. *PEP/PDP deny-closed* — no PDP in M3.1; the routes are env-gated and explicitly marked
   "until M3.3 PEP" (§3.9); C1 binds `036b`. ✓
8. *Secrets/PII* — no secrets; audit payloads metadata-only; display names render only through
   the authorized read path (`024b`). ✓
9. *Touch another service's DB* — never: plain uuid values + §3.8 seam; composite FKs exist only
   inside `authz`. ✓
10. *DB write + outbox one tx* — write+bump+audit one tx; no outbox (SD3, reserved). ✓
11. *Layout* — one `go.mod`, `go.work` entry, `libs/idempotency` per small-libs. ✓
12. *SPI seam + default* — `PrincipalReader` explicitly sealed with rationale; no registry in
    M3.1; `Check` registry+default specified in parent §5. ✓ *(F7)*
13. *Dependencies* — zero external; `libs/idempotency` justified by rule 10 (D-idem). ✓
14. *Minimal diff* — D-idem touches `directory` (import swap, behavior-preserving, its tests are
    the safety net) vs duplicating correctness-critical claim/replay logic; rule 10 governs. ✓
15. *Verify + rollback* — §4 enumerated tests, §10 commands, §6 down-migration + code revert. ✓
16. *MILESTONES task* — M3.1 id/Depends/Done-when restated in §0.3. ✓
17. *Fresh implementer improvise?* — the gaps this pass found and closed: body cap/null/`q`/
    branch-order edge table (F2), duplicate-race mechanism (F1), sentinel split (F3),
    `DeleteOutcome` (F4), count query shape (F6). ✓ *(all applied)*

**§2b probes P1–P6**:

- **P1 tenancy/RLS trace** — every store method opens `tenancy.Begin` (reads AND mutations);
  seed runs on `system_batch` with the GUC set; idempotency `Claim`/`Finish`, `bumpPolicyVersion`
  and `RecordAudit` all ride the caller's tx; the seam impl begins its own tx with the *passed*
  `tenantID`. No statement executes outside a tenant context. **PASS**
- **P2 branch-equivalence (oracle audit)** — own-tenant vs other-tenant role lookup is one
  identical query (RLS filters the row ⇒ same miss ⇒ same 404, no existence signal difference,
  stated in §3.5); 404-vs-409 splits on permission/principal existence leak nothing new because
  both catalogs are already readable within the tenant (`GET /admin/v1/permissions`, directory
  user list); replay-same vs replay-different differs *by idempotency contract* (the key holder
  already knows both). Branch order: the handler calls the seam first (existence ⇒ 404), then the
  store tx (role-resolve ⇒ `ON CONFLICT` insert) — the seam cannot run inside the store's tx
  (F7 corrected this row; both orders are 404-equivalent, so no oracle difference). **PASS**
- **P3 error taxonomy** — after F3 every sentinel maps to exactly one status; 23505 ⇒
  `ErrConflict` (F1) so no unique-race escapes as 500; unexpected driver errors ⇒ 500 `internal`;
  problem details carry identifiers (role names), never PII; U5 pins every row. **PASS**
- **P4 call-site & test feasibility** — `DeleteOutcome` removed (F4); `PolicyVersion` has three
  read callers (C14); every sentinel appears in U5; I14 calls `wireAuthz` directly with the env
  set/unset; I15 invokes `runSeedOIDCConformance` from a `package main` test; I6's concurrent
  creates run on separate txs against real Postgres; U10 leans on the relocated directory store
  tests. No orphan symbols; every test asserts a member that exists. **PASS** *(after F4/F9)*
- **P5 read/write validation symmetry** — writes validate row shape (name/description/uuid);
  reads never re-validate stored rows (name-addressed lookup by `lower(name)` just misses ⇒ 404);
  request *inputs* (`q`, paging, uuids) are validated on read paths too; the seam's active-user
  filter is symmetric (write ⇒ 404, read ⇒ `missing:true`). **PASS**
- **P6 reconciliation sweep** — grep-verified after fixes: no `DeleteOutcome`, no
  `ix_permissions_tenant_resource`, no `§3.6a`, no stale `ErrUnknownPermission` mappings, no
  `builtin.seeded` anywhere (seed is data-only), `role.write` description no longer overlaps
  `role.delete` (F8), U1/U5/U8/U10 wording corrected against `support.go:40-60` + `pathUUID`
  (F9 + a self-found pagination contradiction: `limit>200` **clamps**, it is not a 400). **PASS**

**Findings F1–F9 (all applied to this doc in the same pass):**

| # | Sev | Finding | Disposition |
|---|---|---|---|
| F1 | MAJOR | §3.5 said only "dup → ErrConflict" — a SELECT-then-INSERT race surfaces 23505 as 500 under concurrent grant/assign/create | **Applied** — `ON CONFLICT DO NOTHING` + `RowsAffected==0 ⇒ ErrConflict`, 23505 fallback, stated as a standing rule in §3.5 |
| F2 | MAJOR | §0's edge-case enumeration incomplete (body cap, PATCH null-vs-absent, `q` bounds, branch order, no-GUC posture) | **Applied** — full edge-case table added to §3.6 (14 rows) + paging/uuid semantics corrected verbatim from `support.go:40-60`/`pathUUID` |
| F3 | MINOR | `ErrUnknownPermission` mapped to both 422 and 404 (§3.5/§3.6/§4) | **Applied** — split: payload-unknown ⇒ `ErrInvalid` (422), addressed-sub-resource ⇒ `ErrUnknownPermission` (404 only); U5 pins both |
| F4 | MINOR | `DeleteOutcome` return type undefined | **Applied** — `DeleteRole(...) error`; counts captured internally for the audit payload |
| F5 | MINOR | `ix_permissions_tenant_resource` had no query caller (dead index) | **Applied** — removed from §3.2 DDL |
| F6 | MINOR | Count query shape unspecified (fan-out risk at 10x) | **Applied** — correlated `COUNT` subqueries specified in §3.5 with index-prefix justification |
| F7 | MINOR | §0b: `PrincipalReader` not explicitly marked sealed; M3.1's no-registry posture unstated | **Applied** — sealed-rationale bullet added to §3.8 (sole implementer = data owner; rule-5 registries are for swappable seams; precedent `UserResolver`) |
| F8 | NIT | `role.write` description overlapped separate `role.delete` | **Applied** — "Create and update roles" |
| F9 | NIT | U1 lacked 64/512 boundary accepts; U10 wording vague; U8's `limit` semantics muddled | **Applied** — boundaries added, U10 reworded to "the relocated directory store tests", U8 rewritten verbatim from `support.go` |

No finding changed an approved parent decision (SD1–SD7 untouched) — all were local precision
fixes, so no re-grill of the split was needed for round 1.

### Round 2 — independent `design-critic` — 2026-12-04

**Verdict: APPROVED WITH CHANGES** (0 BLOCKER · 2 MAJOR · 6 MINOR · 2 NIT). No finding touched
SD1–SD7 or ADR 006; all were in-scope `036a` doc corrections. The critic also re-verified all
round-1 F1–F9 applications, probed P1–P6 (P1/P2/P3/P5/P6 PASS, P4 FAIL on four call-site gaps),
and spot-checked 14 evidence claims against the repo (why-preamble/Done-when verbatim, §0b
sealing, `024b` C7/V5, `000005` DDL parity, `035` Subject-omitted audit template, `support.go`
pagination verbatim, seed-never-a-migration, `012:228-254` idempotency DDL, wiring/seed-hook/
Makefile lines, architecture rules, MILESTONES tie, §8 recommendations).

| # | Sev | Finding (critic quote) | Disposition |
|---|---|---|---|
| F1 | MAJOR | §3.6 claimed "raw method+path+body bytes (no JSON canonicalisation — `httpapi_test.go:14-24`)" — the cited test asserts the **opposite**; repo code is `method+"\n"+path+"\n"+canonicalJSON(body)` (`idempotency.go:27-32`, `012` §3.5) | **Applied** — §3.6 hash sentence rewritten to canonical-JSON (key order/whitespace ⇒ equal, value change ⇒ 409); D-idem `RequestHash` comment; U3 oracle flipped; I4 now proves canonical-replay acceptance |
| F2 | MAJOR | All seven §3.7 payloads omitted `resource_type`/`resource_id`, so the committed `025` §4.1 tokens would be dead filter options and every Resource cell would render `—` (authz omits `Subject`, so S1's id fallback is empty too) | **Applied** — both keys on all seven rows (family-matched: `role`→role uuid, `permission`→permission uuid, `assignment`→role uuid, documented), mandatory-key rationale paragraph, §5 `025` row now names §4.1+§4+§4.2 with "every token has a writer" |
| F3 | MINOR | Four citations of "`012` §3.9" pointed at the audit-migration section; idempotency lives at `012` §3.5 | **Applied** — §3.6 idempotency para, edge-table replay row, §5 `012` row, §11 manifest all re-cited to §3.5 (`012` §3.9.1 demo-proof citation at the DDL comment kept, critic-approved) |
| F4 | MINOR | I14's "mirrors directory's wiring test" — no such test exists (grep `DIRECTORY_TENANT_ID` in `*_test.go` = 0) | **Applied** — reworded: I14 is the gate's first coverage; `t.Setenv` works because `wireAuthz` reads env at call time |
| F5 | MINOR | U10 (`Claim`/`Finish`) sat under "Unit … no DB" but the proofs build real pools/txs | **Applied** — U10 removed (unit list ends at U9), proofs re-homed as **I17** in the integration section |
| F6 | MINOR | D-idem `New(pool, table)` — `pool` dead (directory's store is stateless, methods take `tx`), `table` validation unspecified though interpolated | **Applied** — `New(table) (*Store, error)` with `^[a-z][a-z0-9_]*\.[a-z][a-z0-9_]*$` validation + error path, `pool` dropped |
| F7 | MINOR | P2's "branch order fixed: resolve role → seam → insert" impossible — the seam runs handler-side in its own directory tx, the store tx does resolve→insert | **Applied** — P2 row reworded to the achievable order; explicit "Handler flow for assignments" paragraph added to §3.5 |
| F8 | MINOR | `Location` header invented (0 matches in `012`/`024b`/directory); replay couldn't restore it, muddying I4's "byte-identical" | **Applied** — `Location` dropped everywhere (3 sites); PRG paragraph now explains why (replay stores status+body only); I4 pins status+body |
| F9 | NIT | `modules/authz/contract/` shell had zero M3.1 consumers (speculative, rules 6/10) | **Applied** — package removed from §3.1 with a deferral note (`036c` when the PEP needs DTOs) |
| F10 | NIT | §5 referenced `python3 .tmp/regen.py`; AGENTS mandates the `html-artifact` skill ad-hoc ("No generator tool") | **Applied — evidence corrected** — the critic's premise *"script doesn't exist"* was **false** (its glob missed the hidden `.tmp/` dir; `.tmp/regen.py` exists and rendered `035`'s companion on 2026-12-03). The disposition still stands on the AGENTS rule (no *committed* generator): §5 now says ad-hoc via `html-artifact`, matching `032d`/`033` precedent |

**Post-fix probe re-run**: P4 now passes (every token has a writer · I14 precedent removed · I17
re-homes DB tests · `New` fully specified); P6 re-grep clean (no `Location`, no `012 §3.9`
mis-cites, no live `regen.py` §5 reference, no raw-bytes oracle, no `U10`, no `contract/` shell).
Round 2's own
greps re-verified round-1's F1–F9 applications intact.

**Standing**: the split is now grilled twice (self + independent), and **all 7 §8 questions were
answered by the user on 2026-12-04, every one at its recommended option**. Approval of `036` +
`036a` + ADR `006` authorizes the M3.1 build only.

## 10. Verify record (filled at build)

| Step | Command / proof | Result |
|---|---|---|
| build/vet/lint/unit | `make check` | **exit 0** — 0 FAILs across all modules, golangci-lint clean (2026-12-05, log `/tmp/m31-check.log`) |
| integration + migration replay | `make test-integration` | **exit 0** — 51 pkgs, 0 FAILs (2026-12-05, log `/tmp/m31-integ2.log`); includes authz I1–I13 (`TestI12PolicyVersionOnReads`, `TestTenantReadIsolation`), cmd I14/I15, migration replay I1 (up→down→up, RLS FORCE ×7, `USAGE` grant, composite FK). **Environment incident:** the first full run failed only `TestE2LogoutDeliverOverRelay` (M2.7 relay test) — root-caused to a leftover M2.8 live-walk process (`.tmp/asmita-walk035`, started 2026-12-03) polling the shared dev DB's `authn.outbox` every 500 ms and stealing E2's deliver rows; the same failure reproduced at HEAD `d0a71d4` with **zero** M3.1 changes, and E2 passed standalone after `kill` — environmental, not an M3.1 regression (debug instrumentation fully reverted, `git status` clean) |
| docs links | `make docs-links` | **exit 0** — 488 links (class L: 194, class C: 294), 2026-12-05 |
| Done-when live walk | §4 "Done-when proof" (seed → CRUD → grants → assignments → audit → cross-tenant probe → version movement) — real binary on `:8099`, fresh tenants `walk31a<ts>`/`walk31b<ts>` (script `.tmp/m31-walk.log`) | **ALL STEPS OK** (2026-12-05): seed → 25 builtin permissions + `tenant-admin`, `policy_version=1` · create role **201, no `Location` header, pv 1→2** · 2 grants **204, pv 2→4** (one bump per mutation) · group+user created via directory admin API · user+group assigned **204, pv 4→6** · detail+list reads **counts 2/1/1, permission names, principal display names, pv=6 on both** · idempotent replay **byte-identical 201, no bump; same key + different values → 409, no bump** · **6 `authz.*` audit rows** (`role.create`×2, `permission.granted`×2, `assignment.added`×2), every one carries `resource_type`+`resource_id`, **zero PII-shaped keys/values** · cross-tenant probe: tenant B gets **404** on A's role, **empty** list, own `policy_version=1` (fully isolated) · pv trail `1→2→4→6→7 \| B=1` |

## 11. Manifest

| Field | Value |
|---|---|
| Design | `036a` (this) · parent `036` · ADR `006` · research `2026-12-03-technical-authorization-rbac-catalog.md` |
| Task | M3.1 (GH #86) — build authorized by user approval of `036`+`036a`+`006` |
| Files created | `modules/authz/**` (§3.1), `modules/directory/contract/principal.go`, `modules/directory/internal/principals/**`, `libs/idempotency/**` (D-idem), `cmd/asmita/authz.go` + wiring, `cmd/asmita/internal/migrate/authz_migration_integration_test.go` |
| Files modified | `cmd/asmita/main.go` (1 append), `cmd/asmita/authn.go` (seed hook), `go.work`, `Makefile` (migrate line), `docs/STRUCTURE.md`, `012` (§3.5 note, D-idem), `025` (§4.1+§4+§4.2), `024b` (caveat note), directory idempotency import site (D-idem), docs/index + ADR index (check) |
| Contract impact | §1 · 7 tables · 12 routes · 7 audit actions · 1 directory seam · 1 internal lib · 0 external deps · 0 events emitted |
| Decisions | D-idem (§3.6) · seed data-only (§3.3) · system matrix (§3.6, **Q-S1 = b**) · naming (**Q1 = singular**, **Q10 = URL-safe ASCII**) · built-ins (**Q2 = one `tenant-admin`**) · all §8 answered 2026-12-04 |
| Status | `APPROVED` 2026-12-04 by the user (after 2 grill rounds + all §8 answered) — build authorized |

### 11.1 Build decisions (recorded at closeout, 2026-12-05)

| # | Decision | Rationale |
|---|---|---|
| B1 | **Store mutations take the caller's `pgx.Tx`** (handler opens `tenancy.Begin`, passes the tx into `...Tx`-shaped store methods) instead of each store method opening its own tx as §3.5's prose says | Directory §3.4 precedent; **one tx still holds write + bump + audit + idempotency claim** — §3.6's atomicity is unchanged. Recorded per implementation-critic F3 (the §3.5 prose is the design's shorthand; README now cites this row) |
| B2 | §3.4's bump `UPDATE` snippet renumbers `$3` → `$2` | The approved snippet used `$1`+`$3` with two bound args and no `$2` (typo copied from the INSERT); semantics identical |
| B3 | Migration adds `GRANT USAGE ON SCHEMA authz TO tenant_app, system_batch;` | Not in the §3.2 DDL but required at runtime (schema-level privilege); mirrors `directory` 000001:36; proven by I1 (`has_schema_privilege`) |
| B4 | All production store/seed SQL is schema-qualified (`authz.*`) | §3 snippets are unqualified shorthand; only the migration runner pins `search_path`; repo convention is `directory.`/`audit.` qualification |
| B5 | `Entry.Source = "authz.catalog"` is set but **not persisted** — `audit_log` has no `source` column (source is outbox-only) | `audit.store.RecordAudit`'s column list is authoritative; tests assert actor/subject/payload |
| B6 | Integration tests do **not** delete `audit_log` rows | D006 append-only trigger blocks DELETE even for the owner role; isolation is natural via fresh per-run tenant uuids |
| B7 | Directory's swapped idempotency wrapper keeps the **deny-closed** error path (store failure ⇒ request fails, never bypasses the check) | Rule 9 posture; behaviour identical to the pre-move store |
| B8 | `TestRequestHashStable` dropped with the move | Canonical-hash stability is covered by U3 (unit) + I17/I4 (byte-identical replay); the test asserted an implementation detail of the deleted package |
| B9 | PATCH decodes into `map[string]json.RawMessage`: explicit `null` ⇒ 400, **unknown fields ignored**, `{}` ⇒ 200 no-op | §3.6's no-op contract (D017 precedent) with forward-compatible ignores; `null` is never a valid value type here |
| B10 | Rename unique violation: pgconn `23505` ⇒ 409 `ErrConflict` | Maps the case-insensitive `lower(name)` unique index to the documented conflict code |
| B11 | Grant/revoke with an empty role name ⇒ 400 `name is required` | Path-var validation before any lookup (no empty-string catalog query) |
