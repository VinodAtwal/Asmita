package authz

import (
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/VinodAtwal/Asmita/libs/cache"
	auditcontract "github.com/VinodAtwal/Asmita/modules/audit/contract"
	"github.com/VinodAtwal/Asmita/modules/authz/contract"
	"github.com/VinodAtwal/Asmita/modules/authz/internal/catalog"
	"github.com/VinodAtwal/Asmita/modules/authz/internal/pdp"
	directorycontract "github.com/VinodAtwal/Asmita/modules/directory/contract"
)

type CheckerConfig struct {
	Timeout  time.Duration // per-check deadline (Q2)
	CacheTTL time.Duration // decision TTL      (Q4)
}

// CheckerDeps carries the shared infrastructure cmd wires in. Members is the
// directory's sealed contract.MembershipReader; Audit goes only into
// catalog.NewStore — the PDP never sees it (036b B7).
type CheckerDeps struct {
	TenantPool *pgxpool.Pool               // RLS tenant pool (builds the catalog store)
	Audit      auditcontract.AuditRecorder // into catalog.NewStore; PDP never sees it (B7)
	Log        *slog.Logger
	Members    directorycontract.MembershipReader
	Cache      cache.Cache
}

// NewPGChecker builds the default relational PDP: it constructs
// catalog.NewStore(deps.TenantPool, deps.Audit, deps.Log) + pdp.New(cfg,
// pdp.Deps{Store: store, Members: deps.Members, Cache: deps.Cache,
// deps.Log}) and returns the contract.Checker. cmd never imports internal/
// (Go internal/ visibility; NewPrincipalReader precedent).
func NewPGChecker(cfg CheckerConfig, deps CheckerDeps) contract.Checker {
	store := catalog.NewStore(deps.TenantPool, deps.Audit, deps.Log)
	return pdp.New(pdp.Config{Timeout: cfg.Timeout, CacheTTL: cfg.CacheTTL},
		pdp.Deps{Store: store, Members: deps.Members, Cache: deps.Cache, Log: deps.Log})
}
