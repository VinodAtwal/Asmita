-- D008 M1.2 (009 APPROVED): revert directory data model. Policies, RLS FORCE and
-- grants die with the tables; roles stay (000001 owns them). Drop in reverse
-- dependency order: memberships -> users/groups.
DROP TABLE IF EXISTS directory.memberships CASCADE;
DROP TABLE IF EXISTS directory.users CASCADE;
DROP TABLE IF EXISTS directory.groups CASCADE;