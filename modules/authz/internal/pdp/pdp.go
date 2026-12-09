// Package pdp is the default relational policy decision point (M3.2,
// `036b` §3.6): it orchestrates the check — misuse guards, tenant from ctx,
// one per-check deadline, the cache-key protocol version, a versioned decision
// cache behind an in-module singleflight, the sealed MembershipReader seam and
// the catalog evaluation read. Every deny is a nil-error Decision; errors are
// reserved for caller misuse (036b §3.2).
package pdp

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/google/uuid"

	"github.com/VinodAtwal/Asmita/libs/cache"
	"github.com/VinodAtwal/Asmita/libs/tenancy"
	"github.com/VinodAtwal/Asmita/modules/authz/contract"
	"github.com/VinodAtwal/Asmita/modules/authz/internal/catalog"
	directorycontract "github.com/VinodAtwal/Asmita/modules/directory/contract"
)

// Deny-reason vocabulary (local only; 036b §3.6 — feeds M3.5 audit mapping).
const (
	ReasonGranted              = "granted"
	ReasonNoMatchingGrant      = "no_matching_grant"
	ReasonUnknownAction        = "unknown_action"
	ReasonUnknownPrincipal     = "unknown_principal"
	ReasonUnsupportedPrincipal = "unsupported_principal"
	ReasonTenantMissing        = "tenant_missing"
	ReasonInvalidArgs          = "invalid_args"
	ReasonPDPTimeout           = "pdp_timeout"
	ReasonPDPUnavailable       = "pdp_unavailable"
)

// errMisuse is the only non-nil error Check returns (empty args). The message
// carries no values — no PII in errors.
var errMisuse = errors.New("authz: empty principal id or action")

type Config struct {
	Timeout  time.Duration // per-check deadline (Q2; env AUTHZ_CHECK_TIMEOUT)
	CacheTTL time.Duration // decision TTL      (Q4; env AUTHZ_CHECK_CACHE_TTL)
}

// Store is the PDP's narrow view of the catalog — the consumer-side seam over
// `*catalog.Store` (which the root NewPGChecker constructs with pool+audit;
// the PDP never sees the AuditRecorder, so B7's dep concern is solved by
// indirection rather than by duplicating SQL). Unit tests fake this
// interface; integration tests pass the real `*catalog.Store`.
type Store interface {
	// PolicyVersion returns the tenant's authz.policy_state.version
	// (ErrNoRows ⇒ 0, nil; own tx via tenancy.Begin).
	PolicyVersion(ctx context.Context, t tenancy.Tenant) (int64, error)
	// Granted is the evaluation read (036b §3.5).
	Granted(ctx context.Context, t tenancy.Tenant, action string,
		userID uuid.UUID, groupIDs []uuid.UUID) (catalog.EvalResult, error)
}

type Deps struct {
	Store   Store                              // narrow catalog seam (above)
	Members directorycontract.MembershipReader // sealed seam (036b §3.4)
	Cache   cache.Cache                        // libs/cache instance (cmd opens, owns lifecycle)
	Log     *slog.Logger
}

// PDP is safe for concurrent use: the flight map is mutex-guarded,
// cache.Cache is concurrent-safe by contract, store calls are per-tx.
type PDP struct {
	cfg    Config
	deps   Deps
	flight *flight
}

// New builds the PDP (*PDP satisfies contract.Checker).
func New(cfg Config, deps Deps) *PDP {
	if deps.Log == nil {
		deps.Log = slog.Default()
	}
	return &PDP{cfg: cfg, deps: deps, flight: newFlight()}
}

// Check answers one evaluation (036b §3.6 algorithm). Per-check PG cost:
// hit = 1 tx (version), miss = 3 tx (version + membership + eval) + cache ops.
// No tx is held across the cache get or a flight wait.
func (p *PDP) Check(ctx context.Context, principal contract.Principal, action string, resource contract.Resource) (contract.Decision, error) {
	// 1. misuse guards (caller bug — the only non-nil error path).
	if principal.ID == "" || action == "" {
		return contract.Decision{Allow: false, Reason: ReasonInvalidArgs}, errMisuse
	}
	if principal.Type != "user" {
		return deny(ReasonUnsupportedPrincipal), nil
	}
	userID, err := uuid.Parse(principal.ID)
	if err != nil {
		return deny(ReasonUnknownPrincipal), nil
	}

	// 2. tenant — verified carrier, never request input (rule 4).
	t, ok := tenancy.TenantFrom(ctx)
	if !ok {
		return deny(ReasonTenantMissing), nil
	}

	// 3. deadline wraps everything below; already-expired parent denies before
	// any collaborator is touched (U9: no DB call).
	ctx, cancel := context.WithTimeout(ctx, p.cfg.Timeout)
	defer cancel()
	if ctx.Err() != nil {
		return deny(ReasonPDPTimeout), nil
	}

	// 4. cache-key protocol version (B7: read through the narrow seam).
	version, err := p.deps.Store.PolicyVersion(ctx, t)
	if err != nil {
		return p.fail(ctx, err, t, "policy version"), nil
	}

	// 5. cache get — a cache failure is a miss, never a deny.
	key := buildKey(version, t, principal, action, resource)
	if b, found, err := p.deps.Cache.Get(ctx, string(key)); err == nil && found {
		if d, ok := decodeDecision(b); ok && d.PolicyVersion == version {
			return d, nil
		}
	} else if err != nil {
		p.deps.Log.Error("authz: decision cache get", "tenant", t.ID, "err", err) // never the key
	}

	// 6. miss ⇒ singleflight; waiters share the leader's Decision.
	d, ok := p.flight.do(ctx, string(key), func() contract.Decision {
		return p.evaluate(ctx, t, principal, action, resource, userID, version, string(key))
	})
	if !ok {
		return deny(ReasonPDPTimeout), nil
	}
	return d, nil
}

// evaluate runs inside the flight: membership → catalog eval → build → cache
// set. Infrastructure failures deny pdp_unavailable and are NEVER cached
// (OPA pendingGet: errors are not cached); decision denies are cached
// (version-locked, Q5).
func (p *PDP) evaluate(ctx context.Context, t tenancy.Tenant, principal contract.Principal,
	action string, resource contract.Resource, userID uuid.UUID, version int64, key string) contract.Decision {
	st, err := p.deps.Members.State(ctx, t.ID, principal.ID)
	if err != nil {
		return p.fail(ctx, err, t, "membership state")
	}
	if !st.Active {
		// PolicyVersion must equal the key's version: the read gate drops any
		// entry whose stored version differs, so a zero here would write a
		// dead entry that never serves from cache (critic F1).
		return p.cache(ctx, key, contract.Decision{Allow: false,
			Reason: ReasonUnknownPrincipal, PolicyVersion: version}, t)
	}
	groupIDs := make([]uuid.UUID, 0, len(st.GroupIDs))
	for _, g := range st.GroupIDs {
		gid, err := uuid.Parse(g)
		if err != nil {
			// Corrupt group id must not silently drop a grant path nor crash
			// the check — deny closed, not cached.
			p.deps.Log.Error("authz: corrupt group id", "tenant", t.ID, "err", err)
			return deny(ReasonPDPUnavailable)
		}
		groupIDs = append(groupIDs, gid)
	}
	res, err := p.deps.Store.Granted(ctx, t, action, userID, groupIDs)
	if err != nil {
		return p.fail(ctx, err, t, "granted eval")
	}
	d := contract.Decision{PolicyVersion: version}
	switch {
	case res.Granted:
		d.Allow, d.Reason = true, ReasonGranted
	case res.Known:
		d.Reason = ReasonNoMatchingGrant
	default:
		d.Reason = ReasonUnknownAction
	}
	return p.cache(ctx, key, d, t)
}

// cache stores a decision (Set error ⇒ log only; the Decision still returns)
// and is the single cache-write path.
func (p *PDP) cache(ctx context.Context, key string, d contract.Decision, t tenancy.Tenant) contract.Decision {
	if err := p.deps.Cache.Set(ctx, key, encodeDecision(d), p.cfg.CacheTTL); err != nil {
		p.deps.Log.Error("authz: decision cache set", "tenant", t.ID, "err", err) // never the key
	}
	return d
}

// fail classifies a collaborator error (B8): ctx expiry ⇒ pdp_timeout, every
// other error ⇒ pdp_unavailable. Both are nil-error denies and neither is
// cached. Log line carries tenant + err only — no principal/action/key.
func (p *PDP) fail(ctx context.Context, err error, t tenancy.Tenant, step string) contract.Decision {
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) || ctx.Err() != nil {
		return deny(ReasonPDPTimeout)
	}
	p.deps.Log.Error("authz: "+step, "tenant", t.ID, "err", err)
	return deny(ReasonPDPUnavailable)
}

func deny(reason string) contract.Decision {
	return contract.Decision{Allow: false, Reason: reason}
}
