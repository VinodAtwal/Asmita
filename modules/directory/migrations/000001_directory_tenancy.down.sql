-- D008 M1.1 revert: table + RLS down. Roles stay (cluster-level, reused by
-- later migrations; dropping them would break other schemas' GRANTs).
DROP POLICY IF EXISTS tenants_self ON directory.tenants;
ALTER TABLE directory.tenants DISABLE ROW LEVEL SECURITY;
DROP TABLE IF EXISTS directory.tenants;