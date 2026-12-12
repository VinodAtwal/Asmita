package authz

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/VinodAtwal/Asmita/libs/tenancy"
	"github.com/VinodAtwal/Asmita/modules/authz/internal/catalog"
)

// SeedBuiltin idempotently provisions the platform catalog for one tenant on
// the system_batch pool (`036a` §3.3): the 25 system permissions, the
// `tenant-admin` role bound to all of them, and policy_state at version 1.
// Every write is ON CONFLICT DO NOTHING, so re-runs are no-ops that change
// nothing, bump nothing and audit nothing (data-only seed — STRUCTURE rule 3
// exempt: no business mutation ⇒ no audit row). cmd/asmita is the only
// caller; it runs this right after EnsureTenant on the OIDC-conformance
// seed path (§3.9).
func SeedBuiltin(ctx context.Context, systemPool *pgxpool.Pool, t tenancy.Tenant) error {
	tx, err := tenancy.Begin(ctx, systemPool, t)
	if err != nil {
		return fmt.Errorf("authz seed: begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if err := catalog.SeedBuiltinTx(ctx, tx, t); err != nil {
		return fmt.Errorf("authz seed: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("authz seed: commit: %w", err)
	}
	return nil
}

// BuiltinPermissions re-exports the catalog's 25-permission vocabulary so
// cross-module callers (cmd wiring, the 036c §3.8 coverage test) can assert
// membership without reaching into internal/ (STRUCTURE rule 1).
var BuiltinPermissions = catalog.BuiltinPermissions
