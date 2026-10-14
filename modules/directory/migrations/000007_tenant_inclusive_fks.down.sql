-- M1.6 (014 §3.2): reverse 000007_tenant_inclusive_fks. Order matters: drop the
-- composite (tenant-inclusive) FKs BEFORE the parent UNIQUE (tenant_id, id)
-- constraints they depend on. Every re-added constraint is drop-then-create so a
-- partial/duplicate down re-run cannot abort on 42710 (rule 11).

DROP INDEX IF EXISTS directory.ix_identifiers_tenant_user;

ALTER TABLE directory.schema_config DROP CONSTRAINT IF EXISTS schema_config_active_version_tenant_fkey;
ALTER TABLE directory.schema_config DROP CONSTRAINT IF EXISTS schema_config_active_version_id_fkey;
ALTER TABLE directory.schema_config ADD  CONSTRAINT schema_config_active_version_id_fkey
    FOREIGN KEY (active_version_id) REFERENCES directory.schema_versions (id);
ALTER TABLE directory.identifiers DROP CONSTRAINT IF EXISTS identifiers_user_tenant_fkey;
ALTER TABLE directory.identifiers DROP CONSTRAINT IF EXISTS identifiers_user_id_fkey;
ALTER TABLE directory.identifiers ADD  CONSTRAINT identifiers_user_id_fkey
    FOREIGN KEY (user_id) REFERENCES directory.users (id);
ALTER TABLE directory.credentials DROP CONSTRAINT IF EXISTS credentials_user_tenant_fkey;
ALTER TABLE directory.credentials DROP CONSTRAINT IF EXISTS credentials_user_id_fkey;
ALTER TABLE directory.credentials ADD  CONSTRAINT credentials_user_id_fkey
    FOREIGN KEY (user_id) REFERENCES directory.users (id);
ALTER TABLE directory.memberships DROP CONSTRAINT IF EXISTS memberships_group_tenant_fkey;
ALTER TABLE directory.memberships DROP CONSTRAINT IF EXISTS memberships_group_id_fkey;
ALTER TABLE directory.memberships ADD  CONSTRAINT memberships_group_id_fkey
    FOREIGN KEY (group_id) REFERENCES directory.groups (id);
ALTER TABLE directory.memberships DROP CONSTRAINT IF EXISTS memberships_user_tenant_fkey;
ALTER TABLE directory.memberships DROP CONSTRAINT IF EXISTS memberships_user_id_fkey;
ALTER TABLE directory.memberships ADD  CONSTRAINT memberships_user_id_fkey
    FOREIGN KEY (user_id) REFERENCES directory.users (id);

ALTER TABLE directory.schema_versions DROP CONSTRAINT IF EXISTS schema_versions_tenant_id_id_key;
ALTER TABLE directory.groups          DROP CONSTRAINT IF EXISTS groups_tenant_id_id_key;
ALTER TABLE directory.users           DROP CONSTRAINT IF EXISTS users_tenant_id_id_key;
CREATE INDEX IF NOT EXISTS ix_users_tenant_id ON directory.users (tenant_id, id);
