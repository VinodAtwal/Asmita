// Package confres is the D4-A tenant-config resolution owner (018): it resolves
// the tenant's Effective config cache-first, re-applying the profile bound on
// every read, and invalidates on write. It lives under cmd/asmita so the
// resolution policy (cache, layering, invalidation) sits in the composition root
// while the invocation stays in the module that resolved the tenant.
package confres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"

	"github.com/VinodAtwal/Asmita/libs/cache"
	"github.com/VinodAtwal/Asmita/libs/tenantconfig"
	directorycontract "github.com/VinodAtwal/Asmita/modules/directory/contract"
)

// errProfilesUnwired is the stage-`profiles` fail-closed error (moved here from
// authn/internal/mount, 018 §5.3).
var errProfilesUnwired = errors.New("config profiles not wired")

// Resolver resolves tenant Effective config, cache-first (017 §5.5).
type Resolver struct {
	reader      directorycontract.ConfigReader
	reg         *tenantconfig.Registry
	profiles    func(string) (*tenantconfig.Profile, error)
	cache       cache.Cache
	ttl         time.Duration
	loadTimeout time.Duration
	log         *slog.Logger
	sf          singleflight.Group
	mu          sync.RWMutex
	gen         map[string]uint64
}

// New builds the resolver. loadTimeout bounds the detached shared load (a
// concurrent-miss coalesced read must not run on the first caller's ctx).
func New(reader directorycontract.ConfigReader, reg *tenantconfig.Registry,
	profiles func(string) (*tenantconfig.Profile, error), c cache.Cache, ttl, loadTimeout time.Duration,
	log *slog.Logger) *Resolver {
	return &Resolver{reader: reader, reg: reg, profiles: profiles, cache: c, ttl: ttl,
		loadTimeout: loadTimeout, log: log, gen: make(map[string]uint64)}
}

func (r *Resolver) logWarn(ctx context.Context, tenantID, stage string, err error) {
	r.log.WarnContext(ctx, "tenant config resolve", "tenant_id", tenantID, "stage", stage, "err", err)
}

// key is the one cache-key shape (no version — 018 §8 Q6).
func key(tenantID string) string { return "tenantconfig:" + tenantID }

// Resolve returns the tenant's Effective config cache-first. ok=false is
// fail-closed: the caller leaves ctx unset and the consumer falls back to its
// projection (denying if absent). Never returns a less-restrictive value.
func (r *Resolver) Resolve(ctx context.Context, tenantID string) (tenantconfig.Effective, bool) {
	v, err, _ := r.sf.Do(key(tenantID), func() (any, error) {
		loadCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), r.loadTimeout)
		defer cancel()
		return r.resolve(loadCtx, tenantID)
	})
	if err != nil {
		return tenantconfig.Effective{}, false
	}
	return v.(tenantconfig.Effective), true
}

// resolve is the cache-miss/read-through path. A cache failure degrades to the
// authoritative read (never a wrong value, only an uncached one); an
// authoritative failure is fail-closed. Cached values are the raw
// contract.TenantConfig (json.RawMessage policies — lossless), so the profile
// bound is re-applied by build on every read (018 §5.3 B2).
func (r *Resolver) resolve(ctx context.Context, tenantID string) (tenantconfig.Effective, error) {
	raw, found, cerr := r.cache.Get(ctx, key(tenantID))
	if cerr != nil {
		r.logWarn(ctx, tenantID, "cache-get", cerr)
		found = false
	}
	var tc directorycontract.TenantConfig
	if found {
		if err := json.Unmarshal(raw, &tc); err != nil {
			found = false
		}
	}
	if !found {
		g := r.genOf(tenantID)
		tc2, err := r.reader.Effective(ctx, tenantID)
		if err != nil {
			r.logWarn(ctx, tenantID, "read", err)
			return tenantconfig.Effective{}, err
		}
		tc = tc2
		if b, mErr := json.Marshal(tc); mErr == nil {
			r.mu.Lock()
			var sErr error
			if r.gen[tenantID] == g {
				sErr = r.cache.Set(ctx, key(tenantID), b, r.ttl)
			}
			r.mu.Unlock()
			if sErr != nil {
				r.logWarn(ctx, tenantID, "cache-set", sErr)
			}
		}
	}
	return r.build(ctx, tenantID, tc)
}

// build replays mount.resolveEffective (018 §5.3 B3): decode the raw policies,
// re-apply the profile bound via the sealed tenantconfig.Resolve, and set the
// identity fields on every successful return. Each failure is logged once, at
// its own stage.
func (r *Resolver) build(ctx context.Context, tenantID string, tc directorycontract.TenantConfig) (tenantconfig.Effective, error) {
	if r.profiles == nil {
		r.logWarn(ctx, tenantID, "profiles", errProfilesUnwired)
		return tenantconfig.Effective{}, errProfilesUnwired
	}
	prof, err := r.profiles(tc.Profile)
	if err != nil {
		r.logWarn(ctx, tenantID, "profile "+tc.Profile, err)
		return tenantconfig.Effective{}, fmt.Errorf("profile %s: %w", tc.Profile, err)
	}
	decoded, err := r.reg.DecodePolicies(tc.Policies)
	if err != nil {
		r.logWarn(ctx, tenantID, "decode", err)
		return tenantconfig.Effective{}, fmt.Errorf("decode: %w", err)
	}
	stored := tenantconfig.Stored{
		Profile:        prof.Name,
		ProfileVersion: tc.ProfileVersion,
		Version:        tc.Version,
		Capabilities:   capKeys(tc.Capabilities),
		Policies:       decoded,
	}
	eff, err := tenantconfig.Resolve(r.reg, prof, stored)
	if err != nil {
		r.logWarn(ctx, tenantID, "resolve", err)
		return tenantconfig.Effective{}, err
	}
	eff.TenantID = tc.TenantID
	eff.Region = tc.Region
	return eff, nil
}

// Invalidate bumps the per-key generation (fencing a stale in-flight Set) and
// deletes the key. A delete error is logged and ignored — the TTL is the
// backstop. The delete runs on a detached ctx so a cancelled request cannot
// abort invalidation (018 §5.3 M3).
func (r *Resolver) Invalidate(ctx context.Context, id string) {
	r.mu.Lock()
	r.gen[id]++
	r.mu.Unlock()
	if err := r.cache.Delete(context.WithoutCancel(ctx), key(id)); err != nil {
		r.logWarn(ctx, id, "cache-delete", err)
	}
}

func (r *Resolver) genOf(id string) uint64 {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.gen[id]
}

func capKeys(m map[string]bool) map[tenantconfig.Key]bool {
	if len(m) == 0 {
		return nil
	}
	out := make(map[tenantconfig.Key]bool, len(m))
	for k, v := range m {
		out[tenantconfig.Key(k)] = v
	}
	return out
}
