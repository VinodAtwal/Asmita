package directory

import (
	"context"
	"log/slog"

	"github.com/jackc/pgx/v5/pgxpool"

	auditcontract "github.com/VinodAtwal/Asmita/modules/audit/contract"
	"github.com/VinodAtwal/Asmita/modules/directory/internal/attributeschemastore"
	"github.com/VinodAtwal/Asmita/modules/directory/internal/credentials"
	"github.com/VinodAtwal/Asmita/modules/directory/internal/httpapi"
	"github.com/VinodAtwal/Asmita/modules/directory/internal/identifiers"
	"github.com/VinodAtwal/Asmita/modules/directory/internal/outbox"
	"github.com/VinodAtwal/Asmita/modules/directory/internal/store"
	"github.com/VinodAtwal/Asmita/modules/directory/internal/tenantconfigstore"
	"github.com/VinodAtwal/Asmita/modules/directory/internal/users"
	gwycontract "github.com/VinodAtwal/Asmita/modules/gateway/contract"

	"github.com/VinodAtwal/Asmita/libs/idempotency"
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
func AdminRoutes(cfg AdminConfig, tenantPool, systemPool *pgxpool.Pool, audit auditcontract.AuditRecorder, decider auditcontract.DecisionAuditor, log *slog.Logger) []gwycontract.Route {
	profs := cfg.Profiles
	if profs == nil {
		profs = profiles.Lookup
	}
	dirStore := store.New()
	creds := credentials.New(tenantPool)
	idents := identifiers.New(tenantPool)
	schema := attributeschemastore.New(tenantPool)
	outb := outbox.NewStore(systemPool)
	// The idempotency store lives in libs/idempotency since its second use
	// (036a D-idem); New validates the constant table name — an error here is
	// impossible, and the deny-closed answer is to mount nothing.
	idem, err := idempotency.New("directory.idempotency_keys")
	if err != nil {
		log.Error("directory admin disabled: idempotency store init failed", "err", err)
		return nil
	}
	// The spine is ONE implementation of the user create/update sequence shared
	// by this admin handler and contract.UserWriter (032ea D-E3).
	spine := users.New(users.Deps{
		Pool: tenantPool, Store: dirStore, Schema: schema, Ids: idents,
		Creds: creds, Outbox: outb, Audit: audit, Log: log,
	})
	deps := httpapi.Deps{
		Pool:           tenantPool,
		Store:          dirStore,
		Creds:          creds,
		Idents:         idents,
		Schema:         schema,
		Idem:           idem,
		Audit:          audit,
		Decider:        decider,
		Outbox:         outb,
		Log:            log,
		Spine:          spine,
		ConfigStore:    tenantconfigstore.New(),
		Registry:       cfg.Registry,
		Profiles:       profs,
		OnConfigChange: cfg.OnConfigChange,
	}
	return httpapi.AdminRoutes(httpapi.Config{TenantID: cfg.TenantID, Region: cfg.Region}, deps)
}
