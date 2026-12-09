package pdp

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/VinodAtwal/Asmita/libs/cache"
	"github.com/VinodAtwal/Asmita/libs/tenancy"
	"github.com/VinodAtwal/Asmita/modules/authz/contract"
	"github.com/VinodAtwal/Asmita/modules/authz/internal/catalog"
	directorycontract "github.com/VinodAtwal/Asmita/modules/directory/contract"
)

// ---------- fakes (seams only: Store + Members + Cache; no Pool in Deps) ----------

type fakeStore struct {
	mu          sync.Mutex
	version     int64
	versionErr  error
	eval        catalog.EvalResult
	evalErr     error
	blockAt     string // "", "version", "granted": block on ctx.Done, then return ctx.Err()
	versionCall atomic.Int64
	grantedCall atomic.Int64
}

func (f *fakeStore) PolicyVersion(ctx context.Context, _ tenancy.Tenant) (int64, error) {
	f.versionCall.Add(1)
	if f.blockAt == "version" {
		<-ctx.Done()
		return 0, ctx.Err()
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.version, f.versionErr
}

func (f *fakeStore) Granted(ctx context.Context, _ tenancy.Tenant, _ string,
	_ uuid.UUID, _ []uuid.UUID) (catalog.EvalResult, error) {
	f.grantedCall.Add(1)
	if f.blockAt == "granted" {
		<-ctx.Done()
		return catalog.EvalResult{}, ctx.Err()
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.eval, f.evalErr
}

func (f *fakeStore) setVersion(v int64) {
	f.mu.Lock()
	f.version = v
	f.mu.Unlock()
}

func (f *fakeStore) setEval(e catalog.EvalResult) {
	f.mu.Lock()
	f.eval = e
	f.mu.Unlock()
}

type fakeMembers struct {
	mu    sync.Mutex
	state directorycontract.MembershipState
	err   error
	block bool // block on ctx.Done, then return ctx.Err()
	calls atomic.Int64
}

func (f *fakeMembers) State(ctx context.Context, _, _ string) (directorycontract.MembershipState, error) {
	f.calls.Add(1)
	if f.block {
		<-ctx.Done()
		return directorycontract.MembershipState{}, ctx.Err()
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.state, f.err
}

func (f *fakeMembers) setState(s directorycontract.MembershipState) {
	f.mu.Lock()
	f.state = s
	f.mu.Unlock()
}

// gatedMembers lets one leader enter (signals entered), holds it until
// release, then answers with firstErr; later calls answer state/nil (U19/U20).
type gatedMembers struct {
	state    directorycontract.MembershipState
	firstErr error
	entered  chan struct{}
	release  chan struct{}
	calls    atomic.Int64
}

func (g *gatedMembers) State(ctx context.Context, _, _ string) (directorycontract.MembershipState, error) {
	n := g.calls.Add(1)
	if n == 1 {
		close(g.entered)
		select {
		case <-g.release:
		case <-ctx.Done():
			return directorycontract.MembershipState{}, ctx.Err()
		}
		return g.state, g.firstErr
	}
	return g.state, nil
}

// fakeCache injects Get/Set errors (U18); U12–U17 use the REAL memory cache.
type fakeCache struct {
	mu     sync.Mutex
	items  map[string][]byte
	getErr error
	gets   atomic.Int64
	sets   atomic.Int64
}

func newFakeCache() *fakeCache { return &fakeCache{items: map[string][]byte{}} }

func (f *fakeCache) Get(_ context.Context, key string) ([]byte, bool, error) {
	f.gets.Add(1)
	if f.getErr != nil {
		return nil, false, f.getErr
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	v, ok := f.items[key]
	return v, ok, nil
}

func (f *fakeCache) Set(_ context.Context, key string, val []byte, _ time.Duration) error {
	f.sets.Add(1)
	f.mu.Lock()
	defer f.mu.Unlock()
	cp := make([]byte, len(val))
	copy(cp, val)
	f.items[key] = cp
	return nil
}

func (f *fakeCache) Delete(_ context.Context, key string) error {
	f.mu.Lock()
	delete(f.items, key)
	f.mu.Unlock()
	return nil
}

func (f *fakeCache) Close() error { return nil }

// ---------- helpers ----------

const (
	testTenantID = "t-1"
	testRegion   = "r-1"
	testUserID   = "11111111-1111-4111-8111-111111111111"
)

var (
	testPrincipal = contract.Principal{Type: "user", ID: testUserID}
	testAction    = "user.read"
	testResource  = contract.Resource{Type: "user", ID: "u-1"}
	activeState   = directorycontract.MembershipState{Active: true, GroupIDs: nil}
)

func testCtx() context.Context {
	return tenancy.WithTenant(context.Background(),
		tenancy.Tenant{ID: testTenantID, Region: testRegion})
}

func discardLog() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

func newMemoryCache(t *testing.T) cache.Cache {
	t.Helper()
	c, err := cache.Open(context.Background(), cache.DefaultName,
		cache.Config{DefaultTTL: 30 * time.Second})
	if err != nil {
		t.Fatalf("open memory cache: %v", err)
	}
	return c
}

func newTestPDP(t *testing.T, store Store, members directorycontract.MembershipReader,
	c cache.Cache, cfg Config) *PDP {
	t.Helper()
	if cfg.Timeout == 0 {
		cfg.Timeout = time.Second
	}
	if cfg.CacheTTL == 0 {
		cfg.CacheTTL = 30 * time.Second
	}
	return New(cfg, Deps{Store: store, Members: members, Cache: c, Log: discardLog()})
}

// ---------- U1–U7: guards + key ----------

func TestKeyBuildDeterministicAndSensitive(t *testing.T) {
	base := buildKey(1, tenancy.Tenant{ID: "t1", Region: "r"},
		testPrincipal, testAction, testResource)
	if again := buildKey(1, tenancy.Tenant{ID: "t1", Region: "r"},
		testPrincipal, testAction, testResource); string(again) != string(base) {
		t.Fatal("identical inputs ⇒ different keys")
	}

	variants := []struct {
		name string
		key  []byte
	}{
		{"version", buildKey(2, tenancy.Tenant{ID: "t1", Region: "r"}, testPrincipal, testAction, testResource)},
		{"tenant", buildKey(1, tenancy.Tenant{ID: "t2", Region: "r"}, testPrincipal, testAction, testResource)},
		{"principal", buildKey(1, tenancy.Tenant{ID: "t1", Region: "r"},
			contract.Principal{Type: "user", ID: "22222222-2222-4222-8222-222222222222"}, testAction, testResource)},
		{"action", buildKey(1, tenancy.Tenant{ID: "t1", Region: "r"}, testPrincipal, "group.read", testResource)},
		{"resource id", buildKey(1, tenancy.Tenant{ID: "t1", Region: "r"}, testPrincipal, testAction,
			contract.Resource{Type: "user", ID: "u-2"})},
	}
	for _, v := range variants {
		if string(v.key) == string(base) {
			t.Errorf("%s changed ⇒ key identical to base", v.name)
		}
	}

	// JSON codec: quote/backslash/unicode ids stay stable AND distinct.
	weird := contract.Resource{Type: "user", ID: `x"y\z→`}
	k1 := buildKey(1, tenancy.Tenant{ID: "t1", Region: "r"}, testPrincipal, testAction, weird)
	k2 := buildKey(1, tenancy.Tenant{ID: "t1", Region: "r"}, testPrincipal, testAction, weird)
	if string(k1) != string(k2) {
		t.Fatal("weird Resource.ID ⇒ unstable key")
	}
	if string(k1) == string(base) {
		t.Fatal("weird Resource.ID ⇒ key collides with the plain one")
	}
}

func TestCheckAllowPath(t *testing.T) {
	store := &fakeStore{version: 1, eval: catalog.EvalResult{Known: true, Granted: true}}
	members := &fakeMembers{state: activeState}
	p := newTestPDP(t, store, members, newMemoryCache(t), Config{})

	d, err := p.Check(testCtx(), testPrincipal, testAction, testResource)
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	want := contract.Decision{Allow: true, Reason: ReasonGranted, PolicyVersion: 1}
	if d != want {
		t.Fatalf("Decision = %+v, want %+v", d, want)
	}
}

func TestCheckDenyNoMatchingGrant(t *testing.T) {
	store := &fakeStore{version: 1, eval: catalog.EvalResult{Known: true, Granted: false}}
	members := &fakeMembers{state: activeState}
	p := newTestPDP(t, store, members, newMemoryCache(t), Config{})

	d, err := p.Check(testCtx(), testPrincipal, testAction, testResource)
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	want := contract.Decision{Allow: false, Reason: ReasonNoMatchingGrant, PolicyVersion: 1}
	if d != want {
		t.Fatalf("Decision = %+v, want %+v", d, want)
	}
}

func TestCheckDenyUnknownAction(t *testing.T) {
	store := &fakeStore{version: 1, eval: catalog.EvalResult{Known: false, Granted: false}}
	members := &fakeMembers{state: activeState}
	p := newTestPDP(t, store, members, newMemoryCache(t), Config{})

	d, err := p.Check(testCtx(), testPrincipal, testAction, testResource)
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	want := contract.Decision{Allow: false, Reason: ReasonUnknownAction, PolicyVersion: 1}
	if d != want {
		t.Fatalf("Decision = %+v, want %+v", d, want)
	}
}

func TestCheckInactivePrincipalSkipsEval(t *testing.T) {
	store := &fakeStore{version: 1, eval: catalog.EvalResult{Known: true, Granted: true}}
	members := &fakeMembers{}
	members.setState(directorycontract.MembershipState{Active: false})
	p := newTestPDP(t, store, members, newMemoryCache(t), Config{})

	d, err := p.Check(testCtx(), testPrincipal, testAction, testResource)
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	if d.Allow || d.Reason != ReasonUnknownPrincipal {
		t.Fatalf("Decision = %+v, want deny %s", d, ReasonUnknownPrincipal)
	}
	if n := store.grantedCall.Load(); n != 0 {
		t.Fatalf("Store.Granted called %d times for an inactive principal, want 0", n)
	}
	// Second identical check must be a cache HIT: the deny carries the key's
	// PolicyVersion (critic F1 regression — a zero version makes the read
	// gate drop the entry, so this would re-run the membership seam).
	second, err := p.Check(testCtx(), testPrincipal, testAction, testResource)
	if err != nil {
		t.Fatalf("second Check: %v", err)
	}
	if second != d {
		t.Fatalf("second Decision = %+v, want the cached %+v", second, d)
	}
	if n := members.calls.Load(); n != 1 {
		t.Fatalf("Members.State called %d times across two identical Checks, want 1 (deny was not cached)", n)
	}
}

func TestCheckUnsupportedPrincipalType(t *testing.T) {
	store := &fakeStore{version: 1}
	members := &fakeMembers{state: activeState}
	p := newTestPDP(t, store, members, newMemoryCache(t), Config{})

	d, err := p.Check(testCtx(), contract.Principal{Type: "service", ID: testUserID},
		testAction, testResource)
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	if d.Allow || d.Reason != ReasonUnsupportedPrincipal {
		t.Fatalf("Decision = %+v, want deny %s", d, ReasonUnsupportedPrincipal)
	}
	if n := store.versionCall.Load(); n != 0 {
		t.Fatalf("Store touched %d times for a service principal, want 0 (no DB call)", n)
	}
}

func TestCheckMisuseErrorCarriesNoValues(t *testing.T) {
	store := &fakeStore{version: 1}
	p := newTestPDP(t, store, &fakeMembers{state: activeState}, newMemoryCache(t), Config{})

	cases := []struct {
		name      string
		principal contract.Principal
		action    string
		leak      string
	}{
		{"empty action", testPrincipal, "", testUserID},
		{"empty principal id", contract.Principal{Type: "user", ID: ""}, testAction, testAction},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d, err := p.Check(testCtx(), c.principal, c.action, testResource)
			if !errors.Is(err, errMisuse) {
				t.Fatalf("err = %v, want errors.Is(errMisuse)", err)
			}
			if d.Allow || d.Reason != ReasonInvalidArgs {
				t.Fatalf("Decision = %+v, want deny %s", d, ReasonInvalidArgs)
			}
			if strings.Contains(err.Error(), c.leak) {
				t.Fatalf("error message leaks a value: %q", err.Error())
			}
			if n := store.versionCall.Load(); n != 0 {
				t.Fatalf("Store touched %d times on misuse, want 0", n)
			}
		})
	}
}

// ---------- U8: timeout ⇒ deny at EVERY step (Done-when #1, unit half) ----------

func TestCheckTimeoutEveryStep(t *testing.T) {
	t.Run("a version read", func(t *testing.T) {
		store := &fakeStore{blockAt: "version"}
		p := newTestPDP(t, store, &fakeMembers{state: activeState},
			newMemoryCache(t), Config{Timeout: 20 * time.Millisecond})
		d, err := p.Check(testCtx(), testPrincipal, testAction, testResource)
		if err != nil {
			t.Fatalf("err = %v, want nil (deny, not error)", err)
		}
		if d.Allow || d.Reason != ReasonPDPTimeout {
			t.Fatalf("Decision = %+v, want deny %s", d, ReasonPDPTimeout)
		}
	})

	t.Run("b membership read", func(t *testing.T) {
		store := &fakeStore{version: 1}
		members := &fakeMembers{state: activeState, block: true}
		p := newTestPDP(t, store, members, newMemoryCache(t),
			Config{Timeout: 20 * time.Millisecond})
		d, err := p.Check(testCtx(), testPrincipal, testAction, testResource)
		if err != nil {
			t.Fatalf("err = %v, want nil", err)
		}
		if d.Allow || d.Reason != ReasonPDPTimeout {
			t.Fatalf("Decision = %+v, want deny %s", d, ReasonPDPTimeout)
		}
		if n := store.grantedCall.Load(); n != 0 {
			t.Fatalf("Store.Granted called %d times after membership timeout, want 0", n)
		}
	})

	t.Run("c granted eval", func(t *testing.T) {
		store := &fakeStore{version: 1, blockAt: "granted"}
		p := newTestPDP(t, store, &fakeMembers{state: activeState},
			newMemoryCache(t), Config{Timeout: 20 * time.Millisecond})
		d, err := p.Check(testCtx(), testPrincipal, testAction, testResource)
		if err != nil {
			t.Fatalf("err = %v, want nil", err)
		}
		if d.Allow || d.Reason != ReasonPDPTimeout {
			t.Fatalf("Decision = %+v, want deny %s", d, ReasonPDPTimeout)
		}
	})

	t.Run("d flight wait", func(t *testing.T) {
		// Leader blocks in membership until released; the waiter's own ctx
		// expires while it waits on the leader ⇒ pdp_timeout; leader keeps
		// computing and still succeeds.
		released := make(chan struct{})
		entered := make(chan struct{})
		members := &gatedMembers{
			state:   activeState,
			entered: entered,
			release: released,
		}
		store := &fakeStore{version: 1, eval: catalog.EvalResult{Known: true, Granted: true}}
		p := newTestPDP(t, store, members, newMemoryCache(t), Config{Timeout: 5 * time.Second})

		leaderRes := make(chan contract.Decision, 1)
		leaderErr := make(chan error, 1)
		go func() {
			d, err := p.Check(testCtx(), testPrincipal, testAction, testResource)
			leaderRes <- d
			leaderErr <- err
		}()
		<-entered // leader is inside the flight, blocked in membership

		waiterCtx, cancel := context.WithTimeout(testCtx(), 50*time.Millisecond)
		defer cancel()
		d, err := p.Check(waiterCtx, testPrincipal, testAction, testResource)
		if err != nil {
			t.Fatalf("waiter err = %v, want nil", err)
		}
		if d.Allow || d.Reason != ReasonPDPTimeout {
			t.Fatalf("waiter Decision = %+v, want deny %s", d, ReasonPDPTimeout)
		}

		close(released)
		if err := <-leaderErr; err != nil {
			t.Fatalf("leader err = %v", err)
		}
		if ld := <-leaderRes; !ld.Allow {
			t.Fatalf("leader Decision = %+v, want allow", ld)
		}
	})
}

// ---------- U9: pre-cancelled parent (no DB call) ----------

func TestCheckPreCancelledContextDeniesWithoutStoreCall(t *testing.T) {
	store := &fakeStore{version: 1, eval: catalog.EvalResult{Known: true, Granted: true}}
	p := newTestPDP(t, store, &fakeMembers{state: activeState}, newMemoryCache(t), Config{})

	ctx, cancel := context.WithCancel(testCtx())
	cancel()
	d, err := p.Check(ctx, testPrincipal, testAction, testResource)
	if err != nil {
		t.Fatalf("err = %v, want nil", err)
	}
	if d.Allow || d.Reason != ReasonPDPTimeout {
		t.Fatalf("Decision = %+v, want deny %s", d, ReasonPDPTimeout)
	}
	if n := store.versionCall.Load(); n != 0 {
		t.Fatalf("Store touched %d times on a cancelled ctx, want 0 (no DB call)", n)
	}
}

// ---------- U10/U11: infrastructure errors ⇒ pdp_unavailable, never cached ----------

func TestStoreErrorDeniesUnavailableNotCached(t *testing.T) {
	store := &fakeStore{version: 1, versionErr: errors.New("db down")}
	c := newMemoryCache(t)
	p := newTestPDP(t, store, &fakeMembers{state: activeState}, c, Config{})

	d, err := p.Check(testCtx(), testPrincipal, testAction, testResource)
	if err != nil {
		t.Fatalf("err = %v, want nil", err)
	}
	if d.Allow || d.Reason != ReasonPDPUnavailable {
		t.Fatalf("Decision = %+v, want deny %s", d, ReasonPDPUnavailable)
	}
	key := string(buildKey(1, tenancy.Tenant{ID: testTenantID, Region: testRegion},
		testPrincipal, testAction, testResource))
	if _, found, _ := c.Get(context.Background(), key); found {
		t.Fatal("pdp_unavailable was cached — infra errors must never be cached")
	}
	if store.grantedCall.Load() != 0 {
		t.Fatal("Store.Granted ran after the version error")
	}
}

func TestMembersErrorDeniesUnavailableSkipsEval(t *testing.T) {
	store := &fakeStore{version: 1}
	members := &fakeMembers{state: activeState, err: errors.New("directory down")}
	c := newMemoryCache(t)
	p := newTestPDP(t, store, members, c, Config{})

	d, err := p.Check(testCtx(), testPrincipal, testAction, testResource)
	if err != nil {
		t.Fatalf("err = %v, want nil", err)
	}
	if d.Allow || d.Reason != ReasonPDPUnavailable {
		t.Fatalf("Decision = %+v, want deny %s", d, ReasonPDPUnavailable)
	}
	if n := store.grantedCall.Load(); n != 0 {
		t.Fatalf("Store.Granted called %d times after membership error, want 0", n)
	}
	key := string(buildKey(1, tenancy.Tenant{ID: testTenantID, Region: testRegion},
		testPrincipal, testAction, testResource))
	if _, found, _ := c.Get(context.Background(), key); found {
		t.Fatal("membership error was cached")
	}
}

// ---------- U12–U17: cache behaviour (real memory cache) ----------

func TestCacheHitSkipsEval(t *testing.T) {
	store := &fakeStore{version: 1, eval: catalog.EvalResult{Known: true, Granted: true}}
	p := newTestPDP(t, store, &fakeMembers{state: activeState}, newMemoryCache(t), Config{})

	first, err := p.Check(testCtx(), testPrincipal, testAction, testResource)
	if err != nil {
		t.Fatalf("Check #1: %v", err)
	}
	second, err := p.Check(testCtx(), testPrincipal, testAction, testResource)
	if err != nil {
		t.Fatalf("Check #2: %v", err)
	}
	if first != second {
		t.Fatalf("cache hit returned a different Decision: %+v vs %+v", first, second)
	}
	if n := store.grantedCall.Load(); n != 1 {
		t.Fatalf("Store.Granted called %d times across two identical Checks, want 1", n)
	}
}

func TestVersionBumpInvalidatesCache(t *testing.T) {
	store := &fakeStore{version: 1, eval: catalog.EvalResult{Known: true, Granted: true}}
	p := newTestPDP(t, store, &fakeMembers{state: activeState}, newMemoryCache(t), Config{})

	if d, err := p.Check(testCtx(), testPrincipal, testAction, testResource); err != nil || !d.Allow {
		t.Fatalf("warm Check = %+v, %v; want allow", d, err)
	}
	// Bump the key protocol version AND revoke — no TTL wait involved.
	store.setVersion(2)
	store.setEval(catalog.EvalResult{Known: true, Granted: false})
	d, err := p.Check(testCtx(), testPrincipal, testAction, testResource)
	if err != nil {
		t.Fatalf("Check after bump: %v", err)
	}
	if d.Allow || d.Reason != ReasonNoMatchingGrant || d.PolicyVersion != 2 {
		t.Fatalf("Decision = %+v, want deny %s at PolicyVersion 2", d, ReasonNoMatchingGrant)
	}
	if n := store.grantedCall.Load(); n != 2 {
		t.Fatalf("Store.Granted called %d times, want 2 (bump must re-evaluate)", n)
	}
}

func TestTTLExpiryReEvaluates(t *testing.T) {
	store := &fakeStore{version: 1, eval: catalog.EvalResult{Known: true, Granted: true}}
	p := newTestPDP(t, store, &fakeMembers{state: activeState}, newMemoryCache(t),
		Config{CacheTTL: 10 * time.Millisecond})

	if d, err := p.Check(testCtx(), testPrincipal, testAction, testResource); err != nil || !d.Allow {
		t.Fatalf("warm Check = %+v, %v; want allow", d, err)
	}
	time.Sleep(30 * time.Millisecond)
	d, err := p.Check(testCtx(), testPrincipal, testAction, testResource)
	if err != nil {
		t.Fatalf("Check after TTL: %v", err)
	}
	if !d.Allow {
		t.Fatalf("Decision = %+v, want allow", d)
	}
	if n := store.grantedCall.Load(); n != 2 {
		t.Fatalf("Store.Granted called %d times, want 2 (TTL expiry must re-evaluate)", n)
	}
}

func TestDenyOutcomesAreCached(t *testing.T) {
	store := &fakeStore{version: 1, eval: catalog.EvalResult{Known: true, Granted: false}}
	p := newTestPDP(t, store, &fakeMembers{state: activeState}, newMemoryCache(t), Config{})

	first, err := p.Check(testCtx(), testPrincipal, testAction, testResource)
	if err != nil {
		t.Fatalf("Check #1: %v", err)
	}
	second, err := p.Check(testCtx(), testPrincipal, testAction, testResource)
	if err != nil {
		t.Fatalf("Check #2: %v", err)
	}
	if first != second || first.Allow {
		t.Fatalf("deny not cached: %+v vs %+v", first, second)
	}
	if n := store.grantedCall.Load(); n != 1 {
		t.Fatalf("Store.Granted called %d times across two identical deny Checks, want 1 (Q5)", n)
	}
}

func TestErrorsNeverCached(t *testing.T) {
	store := &fakeStore{version: 1, versionErr: errors.New("transient")}
	p := newTestPDP(t, store, &fakeMembers{state: activeState}, newMemoryCache(t), Config{})

	if d, err := p.Check(testCtx(), testPrincipal, testAction, testResource); err != nil || d.Reason != ReasonPDPUnavailable {
		t.Fatalf("first Check = %+v, %v; want pdp_unavailable", d, err)
	}
	// Fix the fake: if the unavailable deny had been cached, this would deny again.
	store.mu.Lock()
	store.versionErr = nil
	store.eval = catalog.EvalResult{Known: true, Granted: true}
	store.mu.Unlock()
	d, err := p.Check(testCtx(), testPrincipal, testAction, testResource)
	if err != nil {
		t.Fatalf("second Check: %v", err)
	}
	if !d.Allow {
		t.Fatalf("Decision = %+v, want allow — the infra deny was pinned in cache", d)
	}
	if n := store.grantedCall.Load(); n != 1 {
		t.Fatalf("Store.Granted called %d times, want 1", n)
	}
}

func TestCorruptCacheValueTreatedAsMiss(t *testing.T) {
	store := &fakeStore{version: 1, eval: catalog.EvalResult{Known: true, Granted: true}}
	c := newMemoryCache(t)
	p := newTestPDP(t, store, &fakeMembers{state: activeState}, c, Config{})

	key := string(buildKey(1, tenancy.Tenant{ID: testTenantID, Region: testRegion},
		testPrincipal, testAction, testResource))
	if err := c.Set(context.Background(), key, []byte("{corrupt"), 30*time.Second); err != nil {
		t.Fatal(err)
	}
	d, err := p.Check(testCtx(), testPrincipal, testAction, testResource)
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	if !d.Allow {
		t.Fatalf("Decision = %+v, want allow (corrupt entry must not fail the check)", d)
	}
	if n := store.grantedCall.Load(); n != 1 {
		t.Fatalf("Store.Granted called %d times, want 1 (corrupt ⇒ miss ⇒ evaluate)", n)
	}
}

func TestCacheGetErrorStillEvaluates(t *testing.T) {
	store := &fakeStore{version: 1, eval: catalog.EvalResult{Known: true, Granted: true}}
	c := newFakeCache()
	c.getErr = errors.New("cache broken")
	p := newTestPDP(t, store, &fakeMembers{state: activeState}, c, Config{})

	d, err := p.Check(testCtx(), testPrincipal, testAction, testResource)
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	if !d.Allow || d.Reason != ReasonGranted {
		t.Fatalf("Decision = %+v, want allow — a cache failure must never deny", d)
	}
	if n := store.grantedCall.Load(); n != 1 {
		t.Fatalf("Store.Granted called %d times, want 1", n)
	}
}

// ---------- U19/U20: singleflight ----------

func waitFlightWaiters(t *testing.T, p *flight, key string, want int) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		p.mu.Lock()
		c := p.calls[key]
		got := 0
		if c != nil {
			got = c.waiters
		}
		p.mu.Unlock()
		if got == want {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("waiters never reached %d (singleflight join not observed)", want)
}

func TestSingleflightDeduplicatesConcurrentChecks(t *testing.T) {
	store := &fakeStore{version: 1, eval: catalog.EvalResult{Known: true, Granted: true}}
	entered := make(chan struct{})
	released := make(chan struct{})
	members := &gatedMembers{state: activeState, entered: entered, release: released}
	p := newTestPDP(t, store, members, newMemoryCache(t), Config{Timeout: 5 * time.Second})
	key := string(buildKey(1, tenancy.Tenant{ID: testTenantID, Region: testRegion},
		testPrincipal, testAction, testResource))

	const n = 8
	results := make(chan contract.Decision, n)
	errs := make(chan error, n)
	for i := 0; i < n; i++ {
		go func() {
			d, err := p.Check(testCtx(), testPrincipal, testAction, testResource)
			results <- d
			errs <- err
		}()
	}
	<-entered                                // one leader is inside membership
	waitFlightWaiters(t, p.flight, key, n-1) // the other 7 joined as waiters
	close(released)

	var first contract.Decision
	for i := 0; i < n; i++ {
		if err := <-errs; err != nil {
			t.Fatalf("Check #%d: %v", i, err)
		}
		d := <-results
		if i == 0 {
			first = d
		} else if d != first {
			t.Fatalf("Check #%d = %+v, want the leader's %+v", i, d, first)
		}
	}
	if !first.Allow {
		t.Fatalf("Decision = %+v, want allow", first)
	}
	if got := members.calls.Load(); got != 1 {
		t.Fatalf("Members.State called %d times across N=8 identical Checks, want 1", got)
	}
	if got := store.grantedCall.Load(); got != 1 {
		t.Fatalf("Store.Granted called %d times across N=8 identical Checks, want 1", got)
	}
}

func TestLeaderFailureSharedWithWaitersNotCached(t *testing.T) {
	store := &fakeStore{version: 1, eval: catalog.EvalResult{Known: true, Granted: true}}
	entered := make(chan struct{})
	released := make(chan struct{})
	members := &gatedMembers{
		state:    activeState,
		firstErr: errors.New("membership down"),
		entered:  entered,
		release:  released,
	}
	c := newMemoryCache(t)
	p := newTestPDP(t, store, members, c, Config{Timeout: 5 * time.Second})
	key := string(buildKey(1, tenancy.Tenant{ID: testTenantID, Region: testRegion},
		testPrincipal, testAction, testResource))

	const n = 3
	results := make(chan contract.Decision, n)
	errs := make(chan error, n)
	for i := 0; i < n; i++ {
		go func() {
			d, err := p.Check(testCtx(), testPrincipal, testAction, testResource)
			results <- d
			errs <- err
		}()
	}
	<-entered
	waitFlightWaiters(t, p.flight, key, n-1)
	close(released)

	for i := 0; i < n; i++ {
		if err := <-errs; err != nil {
			t.Fatalf("Check #%d: %v", i, err)
		}
		if d := <-results; d.Allow || d.Reason != ReasonPDPUnavailable {
			t.Fatalf("Check #%d = %+v, want the leader's pdp_unavailable deny", i, d)
		}
	}
	if got := members.calls.Load(); got != 1 {
		t.Fatalf("Members.State called %d times, want 1 (waiters shared the leader)", got)
	}
	if _, found, _ := c.Get(context.Background(), key); found {
		t.Fatal("leader's infra failure was cached")
	}

	// Subsequent Check re-evaluates (nothing cached) and succeeds.
	d, err := p.Check(testCtx(), testPrincipal, testAction, testResource)
	if err != nil {
		t.Fatalf("Check after failure: %v", err)
	}
	if !d.Allow {
		t.Fatalf("Decision = %+v, want allow after recovery", d)
	}
	if got := members.calls.Load(); got != 2 {
		t.Fatalf("Members.State called %d times, want 2 (re-evaluated)", got)
	}
}
