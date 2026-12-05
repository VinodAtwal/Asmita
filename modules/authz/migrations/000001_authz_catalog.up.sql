-- M3.1 (036a §3.2): the tenant-scoped permission catalog + policy version +
-- idempotency records. One owner: the authz module (STRUCTURE rule 2). FKs are
-- tenant-inclusive composites per ADR 002 (they defeat RI's RLS bypass); ids are
-- uuid PRIMARY KEY set by the app (ids.New, directory 000002 pattern).
-- Runner context: cmd/asmita/internal/migrate pins search_path to authz via the
-- scoped DSN, so objects are unqualified; every statement is idempotent (rule 8).
-- Production SQL in internal/catalog qualifies authz.* explicitly (repo
-- convention — directory./audit. are schema-qualified too).

GRANT USAGE ON SCHEMA authz TO tenant_app, system_batch;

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
