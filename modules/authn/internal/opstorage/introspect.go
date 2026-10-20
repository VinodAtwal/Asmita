// Opt-in introspection cache (D023d §7.5). Positive results only, never past the
// token's exp, deny-closed on any cache error. Default off: the key
// `authn.token.introspection_cache_ttl` resolves to 0 unless a tenant opts in,
// and with the in-memory provider invalidation is per-replica, so a short TTL is
// the real bound. Every containment path (revoke, session end, reuse eraser)
// drops the affected keys write-through.
package opstorage

import (
	"context"
	"encoding/json"
	"time"

	"github.com/VinodAtwal/Asmita/modules/authn/internal/token"
)

// maxIntrospectionCacheTTL caps the configured TTL (023d §7.5).
const maxIntrospectionCacheTTL = 60 * time.Second

// introspectionTTL resolves the opt-in cache TTL, clamped to [0, 60s]. Zero
// disables caching. A nil cache disables it regardless (see the callers).
func (s *Storage) introspectionTTL(ctx context.Context) time.Duration {
	d := s.ttl(ctx, token.KeyIntrospectionCacheTTL, 0)
	if d < 0 {
		return 0
	}
	if d > maxIntrospectionCacheTTL {
		return maxIntrospectionCacheTTL
	}
	return d
}

func introspectKey(tenantID, tokenID string) string {
	return "authn:introspect:" + tenantID + ":" + tokenID
}

// cachedIntrospection is the positive-result payload. It carries the fields a
// caller must re-validate on a hit (subject, audience, exp) so a cached entry
// can never answer `active` for the wrong subject or an unauthorized client.
type cachedIntrospection struct {
	Subject    string    `json:"subject"`
	ClientID   string    `json:"client_id"`
	Scopes     []string  `json:"scopes"`
	Audience   []string  `json:"audience"`
	IssuedAt   time.Time `json:"issued_at"`
	Expiration time.Time `json:"expiration"`
}

// loadCachedIntrospection returns the cached positive result when it is present,
// well-formed, still unexpired, for the same subject, and names the calling
// client in its audience. Any cache error or mismatch degrades to a database
// read — never a wrong allow (deny-closed).
func (s *Storage) loadCachedIntrospection(ctx context.Context, tenantID, tokenID, subject, clientID string) (*cachedIntrospection, bool) {
	if s.deps.Cache == nil || s.introspectionTTL(ctx) <= 0 {
		return nil, false
	}
	raw, found, err := s.deps.Cache.Get(ctx, introspectKey(tenantID, tokenID))
	if err != nil || !found {
		return nil, false
	}
	var c cachedIntrospection
	if err := json.Unmarshal(raw, &c); err != nil {
		return nil, false
	}
	if c.Subject != subject || !containsString(c.Audience, clientID) {
		return nil, false
	}
	if !c.Expiration.After(s.now()) {
		return nil, false
	}
	return &c, true
}

// storeIntrospection caches a positive result for min(configured, exp-now) and
// never past exp (RFC 7662). Best-effort: a cache write failure is logged, not
// fatal — the database remains the source of truth.
func (s *Storage) storeIntrospection(ctx context.Context, tenantID, tokenID string, c cachedIntrospection) {
	if s.deps.Cache == nil {
		return
	}
	ttl := s.introspectionTTL(ctx)
	if ttl <= 0 {
		return
	}
	if remaining := c.Expiration.Sub(s.now()); ttl > remaining {
		ttl = remaining
	}
	if ttl <= 0 {
		return
	}
	raw, err := json.Marshal(c)
	if err != nil {
		return
	}
	if err := s.deps.Cache.Set(ctx, introspectKey(tenantID, tokenID), raw, ttl); err != nil {
		s.deps.Log.Warn("authn: introspection cache set failed", "err", err)
	}
}

// dropIntrospection invalidates the positive-result cache entries for the given
// access-token ids. Containment calls it on its own transaction before COMMIT:
// deleting early is fail-safe (the worst case is one extra database read), and a
// cache failure must never fail a revocation, so errors are logged, not returned
// (023d §7.5).
func (s *Storage) dropIntrospection(ctx context.Context, tenantID string, tokenIDs []string) {
	if s.deps.Cache == nil || len(tokenIDs) == 0 {
		return
	}
	for _, id := range tokenIDs {
		if id == "" {
			continue
		}
		if err := s.deps.Cache.Delete(ctx, introspectKey(tenantID, id)); err != nil {
			s.deps.Log.Warn("authn: introspection cache delete failed", "err", err)
		}
	}
}
