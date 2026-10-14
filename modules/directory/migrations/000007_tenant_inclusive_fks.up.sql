-- M1.6 (014 §3.2): tenant-inclusive referential integrity. PostgreSQL FK/RI
-- checks always bypass RLS (documented), so a single-column FK lets tenant A
-- reference tenant B's row (existence oracle + mixed-tenant write). Make every
-- parent expose a tenant-inclusive unique key and every FK composite
-- (tenant_id, ...) so an RI check can only match a same-tenant parent.
-- Idempotent by rule 11 (STRUCTURE): drop-then-create for constraints/indexes.

-- (a) Preflight: abort before touching constraints if any cross-tenant child row
-- already exists (014 §3.1). No rows is the expected, app-enforced state.
DO $$
DECLARE bad bigint;
BEGIN
  SELECT
    (SELECT count(*) FROM directory.memberships m JOIN directory.users  u ON u.id=m.user_id  WHERE u.tenant_id<>m.tenant_id)
  + (SELECT count(*) FROM directory.memberships m JOIN directory.groups g ON g.id=m.group_id WHERE g.tenant_id<>m.tenant_id)
  + (SELECT count(*) FROM directory.credentials c JOIN directory.users  u ON u.id=c.user_id  WHERE u.tenant_id<>c.tenant_id)
  + (SELECT count(*) FROM directory.identifiers i JOIN directory.users  u ON u.id=i.user_id  WHERE u.tenant_id<>i.tenant_id)
  + (SELECT count(*) FROM directory.schema_config sc JOIN directory.schema_versions v ON v.id=sc.active_version_id WHERE v.tenant_id<>sc.tenant_id)
  INTO bad;
  IF bad > 0 THEN
    RAISE EXCEPTION 'M1.6 000007: % cross-tenant child rows exist; remediate before composite FKs', bad;
  END IF;
END $$;

-- (b) Parents: a UNIQUE key the composite FK can target. (users: replace the
-- non-unique tenant-leading index from 000002 with a constraint the FK can use.)
DROP INDEX IF EXISTS directory.ix_users_tenant_id;
ALTER TABLE directory.users           DROP CONSTRAINT IF EXISTS users_tenant_id_id_key;
ALTER TABLE directory.users           ADD  CONSTRAINT users_tenant_id_id_key           UNIQUE (tenant_id, id);
ALTER TABLE directory.groups          DROP CONSTRAINT IF EXISTS groups_tenant_id_id_key;
ALTER TABLE directory.groups          ADD  CONSTRAINT groups_tenant_id_id_key          UNIQUE (tenant_id, id);
ALTER TABLE directory.schema_versions DROP CONSTRAINT IF EXISTS schema_versions_tenant_id_id_key;
ALTER TABLE directory.schema_versions ADD  CONSTRAINT schema_versions_tenant_id_id_key UNIQUE (tenant_id, id);

-- (c) Children: swap each single-column FK for its composite, tenant-inclusive form.
ALTER TABLE directory.memberships DROP CONSTRAINT IF EXISTS memberships_user_id_fkey;
ALTER TABLE directory.memberships ADD  CONSTRAINT memberships_user_tenant_fkey
    FOREIGN KEY (tenant_id, user_id) REFERENCES directory.users (tenant_id, id);
ALTER TABLE directory.memberships DROP CONSTRAINT IF EXISTS memberships_group_id_fkey;
ALTER TABLE directory.memberships ADD  CONSTRAINT memberships_group_tenant_fkey
    FOREIGN KEY (tenant_id, group_id) REFERENCES directory.groups (tenant_id, id);

ALTER TABLE directory.credentials DROP CONSTRAINT IF EXISTS credentials_user_id_fkey;
ALTER TABLE directory.credentials ADD  CONSTRAINT credentials_user_tenant_fkey
    FOREIGN KEY (tenant_id, user_id) REFERENCES directory.users (tenant_id, id);

ALTER TABLE directory.identifiers DROP CONSTRAINT IF EXISTS identifiers_user_id_fkey;
ALTER TABLE directory.identifiers ADD  CONSTRAINT identifiers_user_tenant_fkey
    FOREIGN KEY (tenant_id, user_id) REFERENCES directory.users (tenant_id, id);

ALTER TABLE directory.schema_config DROP CONSTRAINT IF EXISTS schema_config_active_version_id_fkey;
ALTER TABLE directory.schema_config ADD  CONSTRAINT schema_config_active_version_tenant_fkey
    FOREIGN KEY (tenant_id, active_version_id) REFERENCES directory.schema_versions (tenant_id, id);

-- (d) Child-side covering index for the identifiers FK (its unique is partial on type=username).
CREATE INDEX IF NOT EXISTS ix_identifiers_tenant_user
    ON directory.identifiers (tenant_id, user_id);
