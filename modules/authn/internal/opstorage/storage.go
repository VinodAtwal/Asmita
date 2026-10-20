// Package opstorage adapts the authn schema to the OIDC engine's op.Storage.
// Every method opens one RLS-scoped transaction with the tenant resolved by the
// mount middleware, and writes its audit row in that same transaction
// (D016 §7.4/§7.11).
package opstorage

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/zitadel/oidc/v3/pkg/op"

	"github.com/VinodAtwal/Asmita/libs/cache"
	"github.com/VinodAtwal/Asmita/libs/ids"
	"github.com/VinodAtwal/Asmita/libs/tenancy"
	auditcontract "github.com/VinodAtwal/Asmita/modules/audit/contract"
	"github.com/VinodAtwal/Asmita/modules/authn/contract"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/issuer"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/keystore"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/session"
	gwycontract "github.com/VinodAtwal/Asmita/modules/gateway/contract"
)

const (
	defaultIDTokenTTL = 15 * time.Minute
)

var (
	errNoTenant       = errors.New("authn: no tenant in request context")
	errNoTenantPolicy = errors.New("authn: tenant token policy unresolved and no projection row")
)

// Config is the storage's slice of the authn env config (§7.9b).
type Config struct {
	Master          keystore.MasterKey
	Login           func(slug, authRequestID string) string
	AccessTokenTTL  time.Duration
	RefreshTokenTTL time.Duration
	IDTokenTTL      time.Duration
	JWKSCacheTTL    time.Duration
	ClockSkew       time.Duration
}

// Deps are the storage's collaborators, wired by the composition root.
type Deps struct {
	Pool     *pgxpool.Pool
	Audit    auditcontract.AuditRecorder
	Claims   contract.UserClaims
	Log      *slog.Logger
	Sessions *session.Store
	// Cache backs the opt-in introspection cache (023d §7.5). Optional: when nil
	// the cache is disabled regardless of the tenant's configured TTL.
	Cache cache.Cache
}

// Storage implements op.Storage over schema authn.
type Storage struct {
	op.Storage

	cfg      Config
	deps     Deps
	now      func() time.Time
	login    func(slug, authRequestID string) string
	keys     *keyCache
	notifier SessionEndNotifier
}

var _ op.Storage = (*Storage)(nil)

func New(cfg Config, deps Deps) *Storage {
	if cfg.IDTokenTTL <= 0 {
		cfg.IDTokenTTL = defaultIDTokenTTL
	}
	if cfg.AccessTokenTTL <= 0 {
		cfg.AccessTokenTTL = defaultIDTokenTTL
	}
	if cfg.RefreshTokenTTL <= 0 {
		cfg.RefreshTokenTTL = 720 * time.Hour
	}
	if deps.Log == nil {
		deps.Log = slog.Default()
	}
	if cfg.Login == nil {
		cfg.Login = func(string, string) string { return "" }
	}
	if deps.Claims == nil {
		deps.Claims = stubClaims{}
	}
	return &Storage{
		cfg:   cfg,
		deps:  deps,
		now:   func() time.Time { return time.Now().UTC() },
		login: cfg.Login,
		keys:  &keyCache{entries: map[string]keyCacheEntry{}, ttl: cfg.JWKSCacheTTL},
	}
}

// Health is the OP readiness probe: the authn pool answers a ping.
func (s *Storage) Health(ctx context.Context) error {
	return s.deps.Pool.Ping(ctx)
}

func (s *Storage) begin(ctx context.Context) (pgx.Tx, tenancy.Tenant, error) {
	t, ok := issuer.TenantFromContext(ctx)
	if !ok || t.ID == "" {
		return nil, tenancy.Tenant{}, errNoTenant
	}
	tx, err := tenancy.Begin(ctx, s.deps.Pool, t)
	if err != nil {
		return nil, tenancy.Tenant{}, err
	}
	return tx, t, nil
}

func (s *Storage) tenant(ctx context.Context) (tenancy.Tenant, error) {
	t, ok := issuer.TenantFromContext(ctx)
	if !ok || t.ID == "" {
		return tenancy.Tenant{}, errNoTenant
	}
	return t, nil
}

// recordAudit appends one audit_log row on the caller's transaction (§7.11).
// The payload is metadata only: no token or secret material ever enters it.
func (s *Storage) recordAudit(ctx context.Context, tx pgx.Tx, t tenancy.Tenant, action, actor, entity string, payload []byte) error {
	eventID, err := ids.New()
	if err != nil {
		return err
	}
	if len(payload) == 0 {
		payload = []byte("{}")
	}
	return s.deps.Audit.RecordAudit(ctx, tx, auditcontract.Entry{
		EventID:  eventID,
		Entity:   entity,
		Action:   action,
		Actor:    actor,
		CorrID:   gwycontract.RequestID(ctx),
		OpID:     gwycontract.OpID(ctx),
		TenantID: t.ID,
		Region:   t.Region,
		Payload:  payload,
	})
}

type algKey struct{}

// WithAlgHint carries the effective id_token signing algorithm of the client
// named on the token request, resolved by the provider's HTTP interceptor
// before the engine calls SigningKey (§7.14).
func WithAlgHint(ctx context.Context, alg string) context.Context {
	return context.WithValue(ctx, algKey{}, alg)
}

func algHint(ctx context.Context) string {
	alg, _ := ctx.Value(algKey{}).(string)
	return alg
}

type requestClientKey struct{}

// WithRequestClient carries the client id presented on the token endpoint
// (from Basic auth or the form), so refresh lookups can refuse a token stored
// for another client before the engine's own comparison runs (023b §7.6).
func WithRequestClient(ctx context.Context, clientID string) context.Context {
	return context.WithValue(ctx, requestClientKey{}, clientID)
}

// requestClientID reports the token-endpoint client when the interceptor saw
// one. Absent ⇒ no storage-side binding check (the engine still binds).
func requestClientID(ctx context.Context) (string, bool) {
	v, ok := ctx.Value(requestClientKey{}).(string)
	return v, ok
}
