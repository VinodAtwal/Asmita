// Package authz owns the RBAC authorization module: the tenant-scoped
// permission catalog (roles, permission bindings, principal assignments) and
// the policy version counter that the M3 decision cache keys on (M3.1,
// design 036a).
//
// Shape:
//
//   - Migration `000001_authz_catalog` owns the `authz` schema's 7 tables
//     (permissions, roles, role_permissions, role_user_assignments,
//     role_group_assignments, policy_state, idempotency_keys), all RLS-FORCE
//     tenant-scoped with tenant-inclusive composite FKs (ADR 002).
//   - internal/catalog holds all SQL, the mutation tx spine (write → bump →
//     audit in ONE tx, STRUCTURE rule 3) and the seed table (SeedBuiltinTx).
//   - internal/httpapi is the admin API surface (`/admin/v1/roles`,
//     `/admin/v1/permissions`) with RFC 9457 problems and idempotency
//     (libs/idempotency) on every mutation.
//   - AdminRoutes wires both behind the module's exported seam; cmd/asmita is
//     the only caller and the only place directory (tenancy pool, audit
//     recorder, PrincipalReader) is injected.
//
// M3.1 builds no PEP, no decision cache and no events (036a §1): those are
// 036b (cache) / 036c (PEP) / 036e (decision tokens). Nothing in this module
// evaluates access — it only maintains the catalog the PDP will read.
package authz
