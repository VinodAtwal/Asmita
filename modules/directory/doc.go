// Package directory is the Asmita identity-directory bounded context (D007,
// D008 M1): it owns the `directory` schema — the tenancy & isolation
// foundation (pooled Postgres + RLS, `tenant_app`/`system_batch` roles, the
// `tenants` namespace root) and, from M1.2, users/groups/memberships,
// attribute schema and credentials. See the module dossier README.md.
package directory
