-- D008 M1.2 (009 APPROVED): directory data model — users, groups, memberships.
-- Idempotent by rule 11 (STRUCTURE): IF [NOT] EXISTS everywhere, policies are
-- drop-then-create, grants re-run unconditionally. search_path pins `directory`.

-- users: account lifecycle status; email is the canonical contact + merge key
-- (decision A/F3) — uniqueness is CODE-enforced at M1.5, NO DB unique here.
CREATE TABLE IF NOT EXISTS directory.users (
    id            uuid PRIMARY KEY,
    tenant_id     text NOT NULL CHECK (tenant_id <> ''),
    region        text NOT NULL,
    email         text NOT NULL,
    name          text NOT NULL,
    status        text NOT NULL DEFAULT 'active'
                  CHECK (status IN ('active','disabled','deleted')),
    user_metadata jsonb NOT NULL DEFAULT '{}',
    app_metadata  jsonb NOT NULL DEFAULT '{}',
    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now()
);

-- groups: tenant-scoped, mutable name, no hard-delete.
CREATE TABLE IF NOT EXISTS directory.groups (
    id          uuid PRIMARY KEY,
    tenant_id   text NOT NULL CHECK (tenant_id <> ''),
    region      text NOT NULL,
    name        text NOT NULL,
    description text NOT NULL DEFAULT '',
    status      text NOT NULL DEFAULT 'active'
                CHECK (status IN ('active','deleted')),
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, name)
);

-- memberships: first-class entity (iam.v1.membership.* subject). revoke = UPDATE
-- active->revoked, re-join = INSERT (decision C1); the partial unique index
-- (genuine cross-row invariant, decision C) is the race backstop.
CREATE TABLE IF NOT EXISTS directory.memberships (
    id         uuid PRIMARY KEY,
    tenant_id  text NOT NULL CHECK (tenant_id <> ''),
    region     text NOT NULL,
    user_id    uuid NOT NULL REFERENCES directory.users(id),
    group_id   uuid NOT NULL REFERENCES directory.groups(id),
    status     text NOT NULL DEFAULT 'active'
               CHECK (status IN ('active','revoked')),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

-- Tenant-leading composites (D008 §7.2 Q3): decision D2 drops the redundant
-- UNIQUE (tenant_id,id) — the id is the PK, predicate + RLS already scope it —
-- but users still needs an isolation-scan index now that email is code-enforced
-- (decision A) and carries no DB index. groups(name) uniqueness is the inline
-- UNIQUE (tenant_id, name); memberships active-pair uniqueness is the partial
-- index below.
CREATE UNIQUE INDEX IF NOT EXISTS ux_memberships_active
    ON directory.memberships (tenant_id, user_id, group_id) WHERE status = 'active';
CREATE INDEX IF NOT EXISTS ix_users_tenant_id
    ON directory.users (tenant_id, id);
CREATE INDEX IF NOT EXISTS ix_memberships_tenant_group
    ON directory.memberships (tenant_id, group_id);
CREATE INDEX IF NOT EXISTS ix_memberships_tenant_user
    ON directory.memberships (tenant_id, user_id);

-- RLS: FORCE + a tenant boundary policy per table (900001 style: drop-then-create).
ALTER TABLE directory.users ENABLE ROW LEVEL SECURITY;
ALTER TABLE directory.users FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS users_tenant ON directory.users;
CREATE POLICY users_tenant ON directory.users
    USING (tenant_id = current_setting('app.tenant_id', true))
    WITH CHECK (tenant_id = current_setting('app.tenant_id', true));

ALTER TABLE directory.groups ENABLE ROW LEVEL SECURITY;
ALTER TABLE directory.groups FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS groups_tenant ON directory.groups;
CREATE POLICY groups_tenant ON directory.groups
    USING (tenant_id = current_setting('app.tenant_id', true))
    WITH CHECK (tenant_id = current_setting('app.tenant_id', true));

ALTER TABLE directory.memberships ENABLE ROW LEVEL SECURITY;
ALTER TABLE directory.memberships FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS memberships_tenant ON directory.memberships;
CREATE POLICY memberships_tenant ON directory.memberships
    USING (tenant_id = current_setting('app.tenant_id', true))
    WITH CHECK (tenant_id = current_setting('app.tenant_id', true));

-- Grants: tenant_app = request path write set (RLS is the only gate); system_batch
-- = instance-level jobs (seed/backup/fixtures). Schema USAGE already granted by 000001.
GRANT SELECT, INSERT, UPDATE, DELETE ON
    directory.users, directory.groups, directory.memberships TO tenant_app;
GRANT ALL ON
    directory.users, directory.groups, directory.memberships TO system_batch;