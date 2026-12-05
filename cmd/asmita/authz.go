package main

import (
	"log/slog"
	"os"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/VinodAtwal/Asmita/modules/audit"
	"github.com/VinodAtwal/Asmita/modules/authz"
	"github.com/VinodAtwal/Asmita/modules/directory"
	"github.com/VinodAtwal/Asmita/modules/gateway/contract"
)

// wireAuthz mounts the authz admin routes on the SAME dev-admin tenant as the
// directory admin API (DIRECTORY_TENANT_ID — one env for the whole /admin/v1
// surface; deny-closed when unset; 036a §3.9). The PrincipalReader impl is
// constructed here: only cmd wires modules (STRUCTURE rule 1).
func wireAuthz(log *slog.Logger, tenantPool *pgxpool.Pool, auditStore *audit.Store) []contract.Route {
	tenantID := os.Getenv("DIRECTORY_TENANT_ID")
	if tenantID == "" {
		log.Warn("authz admin API disabled: DIRECTORY_TENANT_ID unset")
		return nil
	}
	region := envOr("DIRECTORY_REGION", "local")
	log.Warn("authz admin API enabled (dev-only until M3.3 PEP)", "tenant_id", tenantID, "region", region)
	return authz.AdminRoutes(authz.AdminConfig{TenantID: tenantID, Region: region}, authz.AdminDeps{
		TenantPool: tenantPool,
		Audit:      auditStore,
		Log:        log,
		Principals: directory.NewPrincipalReader(tenantPool),
	})
}
