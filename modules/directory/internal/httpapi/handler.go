// Package httpapi implements the directory admin CRUD surface (012 §3.8):
// users, groups, memberships, and attribute-schema versions under /admin/v1.
// It is dev-only in M1: the tenant context is bound from operator env config
// (Config), never the request. Every mutation runs idempotency-claim + business
// write + audit row in ONE tenant_app transaction (STRUCTURE rule 3).
package httpapi

import (
	"context"
	"log/slog"

	"github.com/VinodAtwal/Asmita/libs/idempotency"
	"github.com/VinodAtwal/Asmita/libs/tenancy"
	"github.com/VinodAtwal/Asmita/libs/tenantconfig"
	auditcontract "github.com/VinodAtwal/Asmita/modules/audit/contract"
	"github.com/VinodAtwal/Asmita/modules/directory/internal/attributeschemastore"
	"github.com/VinodAtwal/Asmita/modules/directory/internal/credentials"
	"github.com/VinodAtwal/Asmita/modules/directory/internal/identifiers"
	"github.com/VinodAtwal/Asmita/modules/directory/internal/outbox"
	"github.com/VinodAtwal/Asmita/modules/directory/internal/store"
	"github.com/VinodAtwal/Asmita/modules/directory/internal/tenantconfigstore"
	"github.com/VinodAtwal/Asmita/modules/directory/internal/users"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Config is the dev-only tenant context (012 §3.2) built by cmd/asmita from
// DIRECTORY_TENANT_ID / DIRECTORY_REGION. Values never come from the request.
type Config struct {
	TenantID string
	Region   string
}

// Deps is the wired dependency set for the handlers (012 §3.8).
type Deps struct {
	Pool   *pgxpool.Pool
	Store  *store.Store
	Creds  *credentials.Store
	Idents *identifiers.Store
	Schema *attributeschemastore.Store
	Idem   *idempotency.Store
	Audit  auditcontract.AuditRecorder
	// Decider is the redaction-audit seam (036d §3.5) — the same *audit.Store
	// object as Audit, injected by the composition root; nil ⇒ skip (identical
	// contract to the PEP's Auditor, 036e §3.1).
	Decider auditcontract.DecisionAuditor
	Outbox  *outbox.Store
	Log     *slog.Logger

	// Spine is the shared user create/update sequence (032ea D-E3): the admin
	// handler and contract.UserWriter run ONE implementation so the two paths
	// cannot drift. It is built from the fields above by AdminRoutes.
	Spine *users.Service

	// Tenant config (D017/G1). Registry + profile lookup + store are wired by
	// cmd/asmita; a nil set disables the config routes' writes (500, deny-closed).
	ConfigStore *tenantconfigstore.Store
	Registry    *tenantconfig.Registry
	Profiles    func(string) (*tenantconfig.Profile, error)

	// OnConfigChange is invoked after a successful, state-changing tenant-config
	// write commits (018 §5.6): the composition root wires it to cache
	// invalidation. Optional — nil is a no-op (the directory module never
	// depends on a cache).
	OnConfigChange func(ctx context.Context, tenantID string)
}

type handler struct {
	cfg  Config
	deps Deps
}

func newHandler(cfg Config, deps Deps) *handler { return &handler{cfg: cfg, deps: deps} }

// begin opens the tenant_app transaction that carries the request's tenant
// context (RLS is the only gate).
func (h *handler) begin(ctx context.Context) (pgx.Tx, error) {
	return tenancy.Begin(ctx, h.deps.Pool, tenancy.Tenant{ID: h.cfg.TenantID, Region: h.cfg.Region})
}
