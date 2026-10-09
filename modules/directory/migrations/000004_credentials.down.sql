-- D011 M1.4 down: drop child objects before parents; drop the added columns.
DROP TABLE IF EXISTS directory.identifiers CASCADE;
DROP TABLE IF EXISTS directory.credentials CASCADE;
ALTER TABLE directory.tenants DROP COLUMN IF EXISTS password_policy;
ALTER TABLE directory.tenants DROP COLUMN IF EXISTS login_policy;
