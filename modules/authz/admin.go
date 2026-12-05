package authz

import (
	"log/slog"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/VinodAtwal/Asmita/libs/idempotency"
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
