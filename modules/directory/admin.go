package directory

import (
	"log/slog"

	"github.com/jackc/pgx/v5/pgxpool"

	auditcontract "github.com/VinodAtwal/Asmita/modules/audit/contract"
	"github.com/VinodAtwal/Asmita/modules/directory/internal/attributeschemastore"
	"github.com/VinodAtwal/Asmita/modules/directory/internal/credentials"
	"github.com/VinodAtwal/Asmita/modules/directory/internal/httpapi"
	"github.com/VinodAtwal/Asmita/modules/directory/internal/idempotencystore"
	"github.com/VinodAtwal/Asmita/modules/directory/internal/identifiers"
	"github.com/VinodAtwal/Asmita/modules/directory/internal/store"
	gwycontract "github.com/VinodAtwal/Asmita/modules/gateway/contract"
)

// AdminConfig is the dev-only tenant context for the admin API (012 §3.2).
type AdminConfig struct {
	TenantID string
	Region   string
}

// AdminRoutes is the exported composition surface for the directory admin API:
// cmd/asmita cannot import this module's internal packages, so the wiring lives
// here. All stores share the tenant_app pool (request path; RLS is the gate)
// and the audit recorder writes on the caller's tx (D008 §3).
func AdminRoutes(cfg AdminConfig, pool *pgxpool.Pool, audit auditcontract.AuditRecorder, log *slog.Logger) []gwycontract.Route {
	deps := httpapi.Deps{
		Pool:   pool,
		Store:  store.New(),
		Creds:  credentials.New(pool),
		Idents: identifiers.New(pool),
		Schema: attributeschemastore.New(pool),
		Idem:   idempotencystore.New(),
		Audit:  audit,
		Log:    log,
	}
	return httpapi.AdminRoutes(httpapi.Config{TenantID: cfg.TenantID, Region: cfg.Region}, deps)
}
