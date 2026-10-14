# 002 — Tenant-inclusive foreign keys (RI bypasses RLS)

- **Status**: accepted (M1.6)
- **Date**: 2026-10-13
- **Owners**: M1 isolation design (D014 §3)
- **Related**: `docs/STRUCTURE.md` §2 rules 2/4; `docs/designs/M1-identity-directory/009-directory-data-model.md` §7 decision D2; `docs/designs/M1-identity-directory/014-isolation-matrix.md`; migration `modules/directory/migrations/000007_tenant_inclusive_fks.*`

## Context

Postgres always evaluates **referential-integrity (RI) checks with row security bypassed**
(RI triggers run as the table owner and are not subject to the child/parent table's RLS
policies). With `FORCE ROW LEVEL SECURITY` on every directory table and a
`tenant_app` request path that carries the tenant only as a transaction-local GUC, RLS
correctly filters reads and rejects cross-tenant writes (`WITH CHECK`). But a plain
**single-column** foreign key defeats that guarantee at the constraint layer:

- tenant A inserts a child row whose own `tenant_id = A` but whose `<parent>_id` points at a
  row owned by tenant B — the RI check looks up the parent **by id only**, bypasses RLS, sees
  the row, and passes;
- the resulting child row is a genuine cross-tenant reference (an unrecoverable integrity
  breach that RLS alone cannot detect after the fact).

Decision **D2** (design 009, 2026-10-08) dropped a per-table `UNIQUE (tenant_id, id)` as
"redundant — the `id` is the PK, predicate + RLS already scope it." That reasoning is
**wrong with respect to RI**: the composite key is exactly what a tenant-inclusive foreign
key needs. The vector was documented and reproduced live on PG 16.15 (research root §1).

## Decision

Every cross-tenant-prone child reference is a **composite, tenant-inclusive foreign key**:

1. Each parent table (`users`, `groups`, `schema_versions`) carries a
   `UNIQUE (tenant_id, id)` — D2 is reversed; the key is **not** redundant.
2. Each child FK is `(tenant_id, <parent>_id) → parent(tenant_id, id)`, so a reference to a
   parent in another tenant fails `23503`.
3. `000007` runs a **dirty-data preflight** (`DO` block) before swapping the constraints: if
   any existing child row already violates the new composite FK, the migration aborts with a
   clear message rather than failing midway.
4. `000007` down restores the original single-column FKs, drop-then-create (idempotent,
   rule 11).

This is the only FK strategy that makes "RLS is the safety net" true at the storage layer
too — a `[x]` isolation task must not ship a known cross-tenant write path.

## Consequences

- (+) Cross-tenant references are structurally impossible; RLS `WITH CHECK` fires first for a
  foreign-tenant insert (`42501`), and the composite FK is the second, independent gate.
- (+) The parent `UNIQUE (tenant_id, id)` also serves tenant-leading isolation scans (the
  D008 §7.2 Q3 intent D2 claimed to satisfy with business keys alone).
- (−) One extra unique index per parent table (three tables today) — a small write-amplification
  cost accepted for correctness.
- (−) Existing data must satisfy the new constraints before the swap — hence the preflight.

## Alternatives considered

- **Accept the risk** (rejected): ships a known cross-tenant integrity breach.
- **Drop foreign keys / rely on RLS only** (rejected): loses referential integrity entirely and
  leaves orphan rows possible; RLS does not constrain a parent lookup by id.
- **Application-enforced referential checks** (rejected): the app is not the authority for
  integrity; a bypass or a second writer reopens the vector.
