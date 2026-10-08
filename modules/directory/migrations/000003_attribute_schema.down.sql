-- 010 M1.3 rollback: drop the pointer before the versions it references.
DROP TABLE IF EXISTS directory.schema_config   CASCADE;
DROP TABLE IF EXISTS directory.schema_versions CASCADE;