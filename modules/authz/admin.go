package authz

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/VinodAtwal/Asmita/libs/idempotency"
	"github.com/VinodAtwal/Asmita/libs/tenancy"
	auditcontract "github.com/VinodAtwal/Asmita/modules/audit/contract"
	"github.com/VinodAtwal/Asmita/modules/authz/internal/catalog"
	"github.com/VinodAtwal/Asmita/modules/authz/internal/httpapi"
	directorycontract "github.com/VinodAtwal/Asmita/modules/directory/contract"
	gwycontract "github.com/VinodAtwal/Asmita/modules/gateway/contract"
)

// AdminConfig identifies the tenant every route serves. It comes from the
// DIRECTORY_TENANT_ID / DIRECTORY_REGION env pair (the existing seam,
// §3.9) — unset/empty TenantID means the admin API is not mounted.
type AdminConfig struct {
	TenantID string
	Region   string
}

// AdminDeps carries the shared infrastructure cmd wires in. Principals is
// the directory's contract.PrincipalReader (sealed seam, §3.8) — authz only
// ever sees the interface (STRUCTURE rule 1).
type AdminDeps struct {
	TenantPool *pgxpool.Pool
	Audit      auditcontract.AuditRecorder
	Log        *slog.Logger
	Principals directorycontract.PrincipalReader
}

// AdminRoutes builds the 12 admin routes (`036a` §3.6). Deny-closed: if the
// idempotency store cannot be constructed the API returns no routes at all
// (build decision — a broken claim/replay must never degrade to "every
// mutation accepted twice").
func AdminRoutes(cfg AdminConfig, deps AdminDeps) []gwycontract.Route {
	idem, err := idempotency.New("authz.idempotency_keys")
	if err != nil {
		deps.Log.Error("authz admin disabled: idempotency store init failed", "err", err)
		return nil
	}
	store := catalog.NewStore(deps.TenantPool, deps.Audit, deps.Log)
	return httpapi.AdminRoutes(
		httpapi.Config{TenantID: cfg.TenantID, Region: cfg.Region},
		httpapi.Deps{
			Pool:       deps.TenantPool,
			Store:      store,
			Idem:       idem,
			Log:        deps.Log,
			Principals: deps.Principals,
		},
	)
}

// EnsureUserAssignment grants role to subject in ONE transaction with the
// policy_version bump and metadata-only audit — the same store path
// POST /admin/v1/roles/{role}/users takes (036c §3.9). Idempotent for the
// caller: an already-present assignment commits nothing and returns nil
// (no second bump, no error). Audit actor is "admin": this is the privileged
// CLI/seed path, which carries no gateway principal — the request-path sites
// take the actor from PrincipalFrom(ctx) instead (036e §3.6).
func EnsureUserAssignment(ctx context.Context, cfg AdminConfig, deps AdminDeps, role, subject string) error {
	if cfg.TenantID == "" {
		return errors.New("authz: tenant is required")
	}
	if deps.TenantPool == nil || deps.Principals == nil || deps.Audit == nil || deps.Log == nil {
		return errors.New("authz: assignment needs TenantPool, Principals, Audit and Log")
	}
	t := tenancy.Tenant{ID: cfg.TenantID, Region: cfg.Region}
	tx, err := tenancy.Begin(ctx, deps.TenantPool, t)
	if err != nil {
		return fmt.Errorf("authz: begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	// F7 seam rule — the directory validates its own principal before authz
	// stores one (the handler's own order, roles.go:206-212): unknown subject
	// ⇒ error, never an orphan assignment.
	refs, err := deps.Principals.Users(ctx, t.ID, []string{subject})
	if err != nil {
		return fmt.Errorf("authz: validate subject: %w", err)
	}
	if _, ok := refs[subject]; !ok {
		return errors.New("authz: user not found")
	}

	store := catalog.NewStore(deps.TenantPool, deps.Audit, deps.Log)
	if err := store.AssignUser(ctx, tx, t, role, subject); err != nil {
		if errors.Is(err, catalog.ErrConflict) {
			// Already assigned: commit the unchanged tx and report success —
			// identical output on first run and re-run (P2).
			return tx.Commit(ctx)
		}
		return fmt.Errorf("authz: assign: %w", err)
	}
	return tx.Commit(ctx)
}
