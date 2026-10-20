package opstorage

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/VinodAtwal/Asmita/libs/tenantconfig"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/token"
)

// stubCache is a counting cache.Cache so the tests can assert exactly when the
// introspection cache is read, written, or invalidated (023d §8 #8).
type stubCache struct {
	gets, sets, dels int
	vals             map[string][]byte
	ttls             map[string]time.Duration
}

func newStubCache() *stubCache {
	return &stubCache{vals: map[string][]byte{}, ttls: map[string]time.Duration{}}
}

func (c *stubCache) Get(_ context.Context, key string) ([]byte, bool, error) {
	c.gets++
	v, ok := c.vals[key]
	return v, ok, nil
}

func (c *stubCache) Set(_ context.Context, key string, val []byte, ttl time.Duration) error {
	c.sets++
	c.vals[key] = val
	c.ttls[key] = ttl
	return nil
}

func (c *stubCache) Delete(_ context.Context, key string) error {
	c.dels++
	delete(c.vals, key)
	return nil
}

func (c *stubCache) Close() error { return nil }

// cacheCtx carries the resolved Effective that gates the cache TTL, exactly as
// the resolution middleware does at runtime.
func cacheCtx(ttl time.Duration) context.Context {
	return tenantconfig.WithEffective(context.Background(), tenantconfig.Effective{
		Policies: map[tenantconfig.Key]any{token.KeyIntrospectionCacheTTL: ttl},
	})
}

func sampleCached(exp time.Time) cachedIntrospection {
	return cachedIntrospection{
		Subject:    "user-1",
		ClientID:   "client-1",
		Scopes:     []string{"openid"},
		Audience:   []string{"client-1"},
		IssuedAt:   exp.Add(-time.Minute),
		Expiration: exp,
	}
}

// 023d §8 #8: a configured TTL of 0 means the cache is never consulted — no read
// and no write — regardless of a wired cache.
func TestIntrospectionCacheDisabled(t *testing.T) {
	c := newStubCache()
	s := New(Config{}, Deps{Cache: c})
	ctx := cacheCtx(0)

	if _, ok := s.loadCachedIntrospection(ctx, "t1", "tok-1", "user-1", "client-1"); ok {
		t.Fatal("disabled cache must not report a hit")
	}
	s.storeIntrospection(ctx, "t1", "tok-1", sampleCached(time.Now().Add(time.Minute)))
	if c.gets != 0 || c.sets != 0 {
		t.Errorf("disabled cache touched: gets=%d sets=%d, want 0/0", c.gets, c.sets)
	}
}

// 023d §8 #8: with the cache enabled a stored positive result is served back,
// and the stored TTL never exceeds the configured TTL.
func TestIntrospectionCacheEnabled(t *testing.T) {
	c := newStubCache()
	s := New(Config{}, Deps{Cache: c})
	ctx := cacheCtx(30 * time.Second)

	s.storeIntrospection(ctx, "t1", "tok-1", sampleCached(time.Now().Add(time.Hour)))
	if c.sets != 1 {
		t.Fatalf("sets=%d, want 1", c.sets)
	}
	if got := c.ttls[introspectKey("t1", "tok-1")]; got != 30*time.Second {
		t.Errorf("stored ttl=%v, want 30s", got)
	}

	got, ok := s.loadCachedIntrospection(ctx, "t1", "tok-1", "user-1", "client-1")
	if !ok {
		t.Fatal("loadCachedIntrospection = miss, want hit")
	}
	if got.Subject != "user-1" || got.ClientID != "client-1" {
		t.Errorf("cached payload wrong: %+v", got)
	}
}

// 023d §7.5: a cached entry may never answer for a different subject or a client
// that is not in the audience, and never survives exp.
func TestIntrospectionCacheScopeAndExpiry(t *testing.T) {
	c := newStubCache()
	s := New(Config{}, Deps{Cache: c})
	ctx := cacheCtx(time.Minute)

	c.vals[introspectKey("t1", "tok-1")] = mustJSON(t, sampleCached(time.Now().Add(time.Hour)))
	if _, ok := s.loadCachedIntrospection(ctx, "t1", "tok-1", "other-user", "client-1"); ok {
		t.Error("cache hit for a different subject")
	}
	if _, ok := s.loadCachedIntrospection(ctx, "t1", "tok-1", "user-1", "other-client"); ok {
		t.Error("cache hit for a client not in the audience")
	}
	// An expired token is never served from cache.
	c.vals[introspectKey("t1", "tok-2")] = mustJSON(t, sampleCached(time.Now().Add(-time.Second)))
	if _, ok := s.loadCachedIntrospection(ctx, "t1", "tok-2", "user-1", "client-1"); ok {
		t.Error("cache hit for an expired token")
	}
}

// 023d §8 #8: the stored TTL is min(configured, exp-now) — never past exp.
func TestIntrospectionCacheTTLNeverPastExp(t *testing.T) {
	c := newStubCache()
	s := New(Config{}, Deps{Cache: c})
	ctx := cacheCtx(time.Minute)

	s.storeIntrospection(ctx, "t1", "tok-1", sampleCached(time.Now().Add(10*time.Second)))
	if got := c.ttls[introspectKey("t1", "tok-1")]; got > 10*time.Second {
		t.Errorf("stored ttl=%v, want <= 10s (exp-now)", got)
	}
}

// 023d §7.5: the configured TTL is clamped to the 60s ceiling.
func TestIntrospectionCacheTTLClamped(t *testing.T) {
	c := newStubCache()
	s := New(Config{}, Deps{Cache: c})
	ctx := cacheCtx(10 * time.Minute)

	if got := s.introspectionTTL(ctx); got != maxIntrospectionCacheTTL {
		t.Errorf("introspectionTTL=%v, want %v", got, maxIntrospectionCacheTTL)
	}
	// A negative/zero resolved value disables the cache.
	if got := s.introspectionTTL(cacheCtx(0)); got != 0 {
		t.Errorf("introspectionTTL(0)=%v, want 0", got)
	}
}

// 023d §7.5/§8 #8: containment invalidates the key write-through, and a nil
// cache is a safe no-op everywhere.
func TestDropIntrospection(t *testing.T) {
	c := newStubCache()
	s := New(Config{}, Deps{Cache: c})
	ctx := cacheCtx(time.Minute)

	s.storeIntrospection(ctx, "t1", "tok-1", sampleCached(time.Now().Add(time.Hour)))
	s.dropIntrospection(ctx, "t1", []string{"tok-1", ""})
	if c.dels != 1 {
		t.Errorf("dels=%d, want 1 (empty id skipped)", c.dels)
	}
	if _, ok := s.loadCachedIntrospection(ctx, "t1", "tok-1", "user-1", "client-1"); ok {
		t.Error("dropped entry still hits")
	}

	// No cache wired: nothing panics and nothing is cached.
	none := New(Config{}, Deps{})
	none.storeIntrospection(ctx, "t1", "tok-2", sampleCached(time.Now().Add(time.Hour)))
	none.dropIntrospection(ctx, "t1", []string{"tok-2"})
	if _, ok := none.loadCachedIntrospection(ctx, "t1", "tok-2", "user-1", "client-1"); ok {
		t.Error("cache-backed hit with a nil cache")
	}
}

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}
