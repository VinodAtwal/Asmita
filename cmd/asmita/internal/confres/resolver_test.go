package confres

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/VinodAtwal/Asmita/libs/cache"
	"github.com/VinodAtwal/Asmita/libs/tenantconfig"
	"github.com/VinodAtwal/Asmita/libs/tenantconfig/profiles"
	directorycontract "github.com/VinodAtwal/Asmita/modules/directory/contract"
)

const jwsKeyStr = "authn.token.jws_algs"

const jwsKey = tenantconfig.Key(jwsKeyStr)

// jwsRegistry registers a []string policy that decodes like authn's
// registerConfig (so a JSON round-trip through a []any is detectable).
func jwsRegistry(t *testing.T) *tenantconfig.Registry {
	t.Helper()
	reg := tenantconfig.NewRegistry()
	if err := reg.RegisterPolicy(tenantconfig.Policy{
		Key:     jwsKey,
		Default: []string{"EdDSA", "RS256", "ES256"},
		Decode:  func(raw json.RawMessage) (any, error) { var s []string; err := json.Unmarshal(raw, &s); return s, err },
	}); err != nil {
		t.Fatalf("RegisterPolicy: %v", err)
	}
	return reg
}

type fakeReader struct {
	n    atomic.Int64
	tc   directorycontract.TenantConfig
	err  error
	gate chan struct{}
	seen chan struct{}
}

func (f *fakeReader) Effective(context.Context, string) (directorycontract.TenantConfig, error) {
	f.n.Add(1)
	if f.seen != nil {
		f.seen <- struct{}{}
	}
	if f.gate != nil {
		<-f.gate
	}
	return f.tc, f.err
}

// fakeCache is a cache.Cache with injectable errors.
type fakeCache struct {
	mu       sync.Mutex
	items    map[string][]byte
	getErr   error
	setErr   error
	setCalls int
}

func newFakeCache() *fakeCache { return &fakeCache{items: map[string][]byte{}} }

func (c *fakeCache) Get(_ context.Context, key string) ([]byte, bool, error) {
	if c.getErr != nil {
		return nil, false, c.getErr
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	v, ok := c.items[key]
	return v, ok, nil
}

func (c *fakeCache) Set(_ context.Context, key string, val []byte, _ time.Duration) error {
	c.mu.Lock()
	c.setCalls++
	c.mu.Unlock()
	if c.setErr != nil {
		return c.setErr
	}
	c.mu.Lock()
	c.items[key] = val
	c.mu.Unlock()
	return nil
}

func (c *fakeCache) Delete(_ context.Context, key string) error {
	c.mu.Lock()
	delete(c.items, key)
	c.mu.Unlock()
	return nil
}

func (c *fakeCache) Close() error { return nil }

func (c *fakeCache) has(key string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	_, ok := c.items[key]
	return ok
}

func fipsTenant() directorycontract.TenantConfig {
	return directorycontract.TenantConfig{
		TenantID: "t1", Region: "local", Profile: "fips-140-3", ProfileVersion: 1, Version: 3,
		Policies: map[string]json.RawMessage{jwsKeyStr: json.RawMessage(`["RS256","ES256"]`)},
	}
}

func newTestResolver(t *testing.T, r *fakeReader, c cache.Cache) (*Resolver, *bytes.Buffer) {
	t.Helper()
	var buf bytes.Buffer
	log := slog.New(slog.NewJSONHandler(&buf, nil))
	return New(r, jwsRegistry(t), profiles.Lookup, c, time.Minute, 5*time.Second, log), &buf
}

// §9.2 — hit path avoids the reader and applies the profile bound.
func TestResolveHitAvoidsReader(t *testing.T) {
	ctx := context.Background()
	r := &fakeReader{tc: fipsTenant()}
	res, _ := newTestResolver(t, r, newFakeCache())

	if _, ok := res.Resolve(ctx, "t1"); !ok {
		t.Fatal("prime Resolve not ok")
	}
	for i := 0; i < 2; i++ {
		eff, ok := res.Resolve(ctx, "t1")
		if !ok {
			t.Fatalf("Resolve %d not ok", i)
		}
		got, _ := eff.Policy(jwsKey)
		if want := []string{"RS256", "ES256"}; !equalStrings(got, want) {
			t.Fatalf("Resolve %d jws_algs = %v; want %v", i, got, want)
		}
	}
	if n := r.n.Load(); n != 1 {
		t.Fatalf("reader calls = %d; want 1", n)
	}
}

// §9.3 — B2 regression: a cache round-trip is lossless ([]string survives).
func TestResolveCacheRoundTripIsLossless(t *testing.T) {
	ctx := context.Background()
	r := &fakeReader{tc: fipsTenant()}
	c := newFakeCache()
	res, _ := newTestResolver(t, r, c)

	if _, ok := res.Resolve(ctx, "t1"); !ok {
		t.Fatal("prime Resolve not ok")
	}
	// The cached value must be the raw contract.TenantConfig, not an Effective.
	raw := c.items[key("t1")]
	var stored directorycontract.TenantConfig
	if err := json.Unmarshal(raw, &stored); err != nil {
		t.Fatalf("cached bytes are not a TenantConfig: %v", err)
	}
	if string(stored.Policies[jwsKeyStr]) != `["RS256","ES256"]` {
		t.Fatalf("cached policies = %s; want the raw JSON", stored.Policies[jwsKeyStr])
	}

	eff, ok := res.Resolve(ctx, "t1")
	if !ok {
		t.Fatal("second Resolve not ok")
	}
	got, _ := eff.Policy(jwsKey)
	if _, isStrings := got.([]string); !isStrings {
		t.Fatalf("jws_algs type = %T; want []string (an Effective JSON cache would yield []any)", got)
	}
	if want := []string{"RS256", "ES256"}; !equalStrings(got, want) {
		t.Fatalf("jws_algs = %v; want %v (profile narrowing lost)", got, want)
	}
	if n := r.n.Load(); n != 1 {
		t.Fatalf("reader calls = %d; want 1", n)
	}
}

// §9.4 — miss path reads once and stores the raw config.
func TestResolveMissStoresRawConfig(t *testing.T) {
	ctx := context.Background()
	r := &fakeReader{tc: fipsTenant()}
	c := newFakeCache()
	res, _ := newTestResolver(t, r, c)

	if _, ok := res.Resolve(ctx, "t1"); !ok {
		t.Fatal("Resolve not ok")
	}
	if n := r.n.Load(); n != 1 {
		t.Fatalf("reader calls = %d; want 1", n)
	}
	if !c.has(key("t1")) {
		t.Fatal("miss did not populate the cache")
	}
}

// §9.5 — cache errors read through to the authoritative source.
func TestResolveCacheErrorsReadThrough(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		name string
		c    *fakeCache
	}{
		{"get-error", &fakeCache{items: map[string][]byte{}, getErr: errors.New("boom")}},
		{"set-error", &fakeCache{items: map[string][]byte{}, setErr: errors.New("boom")}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := &fakeReader{tc: fipsTenant()}
			res, _ := newTestResolver(t, r, tc.c)
			eff, ok := res.Resolve(ctx, "t1")
			if !ok {
				t.Fatal("cache failure must not fail-closed")
			}
			if got, _ := eff.Policy(jwsKey); !equalStrings(got, []string{"RS256", "ES256"}) {
				t.Fatalf("jws_algs = %v; want narrowed", got)
			}
			if n := r.n.Load(); n != 1 {
				t.Fatalf("reader calls = %d; want 1", n)
			}
		})
	}
}

// §9.6 — authoritative failures are fail-closed and stage-logged.
func TestResolveFailClosed(t *testing.T) {
	ctx := context.Background()
	cases := []struct {
		name  string
		tc    directorycontract.TenantConfig
		rdErr error
		stage string
	}{
		{"reader", directorycontract.TenantConfig{}, errors.New("db down"), `"stage":"read"`},
		{"profile", directorycontract.TenantConfig{Profile: "nope", Policies: map[string]json.RawMessage{}}, nil, `"stage":"profile nope"`},
		{"decode", directorycontract.TenantConfig{Profile: "fips-140-3", Policies: map[string]json.RawMessage{jwsKeyStr: json.RawMessage(`"not-an-array"`)}}, nil, `"stage":"decode"`},
		{"resolve", directorycontract.TenantConfig{Profile: "fips-140-3", Policies: map[string]json.RawMessage{jwsKeyStr: json.RawMessage(`["EdDSA"]`)}}, nil, `"stage":"resolve"`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := &fakeReader{tc: tc.tc, err: tc.rdErr}
			res, buf := newTestResolver(t, r, newFakeCache())
			eff, ok := res.Resolve(ctx, "t1")
			if ok {
				t.Fatalf("Resolve ok=true; want fail-closed")
			}
			if eff.TenantID != "" || eff.Policies != nil {
				t.Fatalf("fail-closed returned a value: %+v", eff)
			}
			if !strings.Contains(buf.String(), tc.stage) {
				t.Fatalf("log missing stage %s; got %s", tc.stage, buf.String())
			}
			if !strings.Contains(buf.String(), `"tenant_id":"t1"`) {
				t.Fatalf("log missing tenant_id; got %s", buf.String())
			}
		})
	}
}

// §9.7 — generation fence: an invalidate during an in-flight load suppresses the
// stale Set.
func TestResolveGenerationFence(t *testing.T) {
	ctx := context.Background()
	c := newFakeCache()
	r := &fakeReader{tc: fipsTenant(), gate: make(chan struct{}), seen: make(chan struct{}, 1)}
	res, _ := newTestResolver(t, r, c)

	done := make(chan struct{})
	go func() {
		defer close(done)
		if _, ok := res.Resolve(ctx, "t1"); !ok {
			t.Error("in-flight Resolve not ok")
		}
	}()
	<-r.seen                  // the load has read the (stale) row
	res.Invalidate(ctx, "t1") // bump generation + delete while the load is running
	close(r.gate)             // release the loader
	<-done

	if c.has(key("t1")) {
		t.Fatal("stale Set was not fenced; key repopulated after Invalidate")
	}
	// A subsequent resolve reads the authoritative source again.
	if _, ok := res.Resolve(ctx, "t1"); !ok {
		t.Fatal("post-invalidate Resolve not ok")
	}
	if n := r.n.Load(); n != 2 {
		t.Fatalf("reader calls = %d; want 2", n)
	}
}

func equalStrings(v any, want []string) bool {
	s, ok := v.([]string)
	if !ok || len(s) != len(want) {
		return false
	}
	for i := range s {
		if s[i] != want[i] {
			return false
		}
	}
	return true
}
