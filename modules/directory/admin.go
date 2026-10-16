package directory

import (
	"context"
	"log/slog"

	"github.com/jackc/pgx/v5/pgxpool"

	auditcontract "github.com/VinodAtwal/Asmita/modules/audit/contract"
	"github.com/VinodAtwal/Asmita/modules/directory/internal/attributeschemastore"
	"github.com/VinodAtwal/Asmita/modules/directory/internal/credentials"
	"github.com/VinodAtwal/Asmita/modules/directory/internal/httpapi"
	"github.com/VinodAtwal/Asmita/modules/directory/internal/idempotencystore"
	"github.com/VinodAtwal/Asmita/modules/directory/internal/identifiers"
	"github.com/VinodAtwal/Asmita/modules/directory/internal/outbox"
	"github.com/VinodAtwal/Asmita/modules/directory/internal/store"
	"github.com/VinodAtwal/Asmita/modules/directory/internal/tenantconfigstore"
	gwycontract "github.com/VinodAtwal/Asmita/modules/gateway/contract"

	"github.com/VinodAtwal/Asmita/libs/tenantconfig"
	"github.com/VinodAtwal/Asmita/libs/tenantconfig/profiles"
)

// AdminConfig is the dev-only tenant context for the admin API (012 §3.2) plus
// the tenant-config registry declared by the composition root (D017/G1). When
// Registry is nil the config routes 500 (deny-closed); Profiles defaults to the
// shipped profile set.
type AdminConfig struct {
	TenantID string
	Region   string
	Registry *tenantconfig.Registry
	Profiles func(string) (*tenantconfig.Profile, error)

	// OnConfigChange is the post-commit hook the composition root wires to cache
	// invalidation (018 §5.6). Optional: nil disables it.
	OnConfigChange func(ctx context.Context, tenantID string)
}

// AdminRoutes is the exported composition surface for the directory admin API:
// cmd/asmita cannot import this module's internal packages, so the wiring lives
// here. All request-path stores share the tenant_app pool (RLS is the gate),
// the audit recorder writes on the caller's tx (D008 §3), and the outbox append
// runs on the caller's tx while its store holds the system_batch pool for the
// relay's drain (013 §3.3).
func AdminRoutes(cfg AdminConfig, tenantPool, systemPool *pgxpool.Pool, audit auditcontract.AuditRecorder, log *slog.Logger) []gwycontract.Route {
	profs := cfg.Profiles
	if profs == nil {
		profs = profiles.Lookup
	}
	deps := httpapi.Deps{
		Pool:           tenantPool,
		Store:          store.New(),
		Creds:          credentials.New(tenantPool),
		Idents:         identifiers.New(tenantPool),
		Schema:         attributeschemastore.New(tenantPool),
		Idem:           idempotencystore.New(),
		Audit:          audit,
		Outbox:         outbox.NewStore(systemPool),
		Log:            log,
		ConfigStore:    tenantconfigstore.New(),
		Registry:       cfg.Registry,
		Profiles:       profs,
		OnConfigChange: cfg.OnConfigChange,
	}
	return httpapi.AdminRoutes(httpapi.Config{TenantID: cfg.TenantID, Region: cfg.Region}, deps)
}
