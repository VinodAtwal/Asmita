package outbox

import (
	"context"
	"errors"
	"regexp"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/VinodAtwal/Asmita/libs/evbus"
	"github.com/VinodAtwal/Asmita/modules/gateway/contract"
)

// 034a §4 unit tests (U1–U4, U7, U8): no database. U5/U6's deliver-side halves
// live in internal/provider; U4's attempts>=10 claim predicate, U7's real count
// probes and U8's $4 SQL predicate run against Postgres in
// relay_integration_test.go (they assert SQL behaviour, not Go logic).

// --- fakes -----------------------------------------------------------------

// fakeDrainStore is the drainStore seam (relay.go): Pump over a fake queue.
type fakeDrainStore struct {
	claimed        []claimed
	claimCalls     int
	claimDeliverOK bool
	claimFactOK    bool
	publishedIDs   []string
	rescheduled    []reschedCall
}

type reschedCall struct {
	id    string
	delay time.Duration
}

func (f *fakeDrainStore) claim(_ context.Context, _ int, deliverOK, factOK bool) ([]claimed, error) {
	f.claimCalls++
	f.claimDeliverOK, f.claimFactOK = deliverOK, factOK
	return f.claimed, nil
}

func (f *fakeDrainStore) markPublished(_ context.Context, eventID string) error {
	f.publishedIDs = append(f.publishedIDs, eventID)
	return nil
}

func (f *fakeDrainStore) reschedule(_ context.Context, eventID string, delay time.Duration) error {
	f.rescheduled = append(f.rescheduled, reschedCall{id: eventID, delay: delay})
	return nil
}

type recordingPublisher struct {
	mu     sync.Mutex
	events []evbus.Event
	err    error
}

func (p *recordingPublisher) Publish(_ context.Context, e evbus.Event) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.err != nil {
		return p.err
	}
	p.events = append(p.events, e)
	return nil
}

type fakeDeliverer struct {
	events []evbus.Event
	err    error
}

func (d *fakeDeliverer) DeliverLogout(_ context.Context, e evbus.Event) error {
	if d.err != nil {
		return d.err
	}
	d.events = append(d.events, e)
	return nil
}

type fakeCounts struct {
	pending int
	dead    int
	err     error
}

func (f *fakeCounts) PendingCount(context.Context) (int, error)    { return f.pending, f.err }
func (f *fakeCounts) DeadLetterCount(context.Context) (int, error) { return f.dead, f.err }

func factRow(id string) claimed {
	return claimed{
		Event: evbus.Event{ID: id, Type: SubjectSessionCreated, Source: Source,
			TenantID: "t1", Region: "local", Payload: []byte(`{}`)},
		attempts: 1,
	}
}

func deliverRow(id string) claimed {
	return claimed{
		Event: evbus.Event{ID: id, Type: SubjectLogoutDeliver, Source: Source,
			TenantID: "t1", Region: "local", Payload: []byte(`{}`)},
		attempts: 1,
	}
}

// --- U1 --------------------------------------------------------------------

// U1: every shipped subject matches the naming contract and is unique; the
// catalog splits into exactly the fact subjects (publishable) and the one work
// row (never published, 034a §3.1/§3.4).
func TestU1SubjectCatalog(t *testing.T) {
	re := regexp.MustCompile(`^authn\.v1\.[a-z_]+\.[a-z_]+$`)

	facts := []string{
		SubjectSessionCreated, SubjectSessionEnded, SubjectSessionRevoked,
		SubjectGrantRevoked, SubjectTokenIssued, SubjectTokenRefreshed,
		SubjectTokenReuse, SubjectTokenRevoked,
		SubjectMFAEnrolled, SubjectMFAVerified, SubjectMFARemoved,
		SubjectLoginSucceeded, SubjectLoginFailed,
	}
	work := []string{SubjectLogoutDeliver}

	seen := map[string]string{}
	for _, s := range append(append([]string{}, facts...), work...) {
		if !re.MatchString(s) {
			t.Errorf("subject %q does not match %s", s, re)
		}
		if prev, dup := seen[s]; dup {
			t.Errorf("subject %q declared twice (%s and this one)", s, prev)
		}
		seen[s] = "catalog"
	}
	// The work row is never in the publishable set; the split is exhaustive.
	for _, s := range work {
		for _, f := range facts {
			if s == f {
				t.Errorf("work-row subject %q is in the publishable set", s)
			}
		}
	}
	// Exhaustive: every declared constant above is classified. A new subject
	// constant must be added here (fact or work row) or this test cannot see it.
	if len(seen) != len(facts)+len(work) {
		t.Errorf("catalog has %d subjects, test classifies %d", len(seen), len(facts)+len(work))
	}
}

// --- U2 --------------------------------------------------------------------

// U2: the SH-D3 key-set table (034a §4). required keys always ship; optional
// keys ship only on some paths (034b E12). No key may be token material or raw
// PII; subject/tenant_slug are the two declared SH-D3 exceptions (id values).
func TestU2PayloadKeySets(t *testing.T) {
	required := map[string][]string{
		SubjectSessionCreated: {"client_id", "amr", "aal", "acr"}, // E1
		SubjectSessionEnded:   {"reason"},                         // E2
		SubjectSessionRevoked: {"count", "reason"},                // E3
		SubjectGrantRevoked:   {},                                 // E4
		SubjectTokenIssued:    {"scopes", "amr", "grant"},         // E5
		SubjectTokenRefreshed: {"family_id", "generation", "client_id", "subject"},
		SubjectTokenReuse: {"family_id", "presented_generation",
			"presented_generation_age_secs", "client_id", "subject", "scope"},
		SubjectTokenRevoked:   {}, // E8
		SubjectMFAEnrolled:    {"method"},
		SubjectMFAVerified:    {"method"},
		SubjectMFARemoved:     {"method"},
		SubjectLogoutDeliver:  {"session_id", "client_id", "subject", "tenant_slug"}, // E10
		SubjectLoginSucceeded: {"client_id", "amr", "aal", "acr"},                    // 034b E11
		SubjectLoginFailed:    {"reason"},                                            // 034b E12
	}
	optional := map[string][]string{
		SubjectLoginFailed: {"attempts", "identifier_fp"}, // 034b E12 (fingerprint, SH-D3)
	}

	if got, want := required[SubjectLoginSucceeded], required[SubjectSessionCreated]; !equalKeys(got, want) {
		t.Errorf("E11 keys = %v, want E1's %v (034a §4)", got, want)
	}

	for subject, keys := range required {
		for _, k := range append(append([]string{}, keys...), optional[subject]...) {
			if forbiddenKey(k) {
				t.Errorf("%s carries forbidden key %q (SH-D3)", subject, k)
			}
		}
	}
	// The one real producer reachable without a DB (E10's payload struct) is
	// asserted at its owner: opstorage's TestLogoutDeliveryPayloadKeys —
	// outbox cannot import opstorage (opstorage imports outbox).
}

// forbiddenKey is the SH-D3 probe: token material by family (substring) and
// raw PII by exact key (exact, so "membership" never trips the "ip" probe).
func forbiddenKey(k string) bool {
	for _, f := range []string{"token", "secret", "password", "jwt", "cookie", "authorization"} {
		if strings.Contains(k, f) {
			return true
		}
	}
	switch k {
	case "code", "ua", "raw_ua", "user_agent", "ip", "ip_address", "email", "address", "phone":
		return true
	}
	return false
}

func equalKeys(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	x, y := append([]string{}, a...), append([]string{}, b...)
	sort.Strings(x)
	sort.Strings(y)
	for i := range x {
		if x[i] != y[i] {
			return false
		}
	}
	return true
}

// --- U3 --------------------------------------------------------------------

// U3: Pump routing — facts publish once then mark; a publish error leaves the
// row pending (attempts were already bumped by claim); deliver rows go only to
// the LogoutDeliverer and never to the publisher.
func TestU3PumpRouting(t *testing.T) {
	ctx := context.Background()

	t.Run("fact publishes and marks", func(t *testing.T) {
		store := &fakeDrainStore{claimed: []claimed{factRow("e1")}}
		pub := &recordingPublisher{}
		r := NewRelay(nil, pub, fakeDeliverer{}.ptr(), time.Millisecond, 1, nil)
		r.store = store
		if err := r.Pump(ctx); err != nil {
			t.Fatalf("Pump: %v", err)
		}
		if len(pub.events) != 1 || pub.events[0].ID != "e1" {
			t.Fatalf("published = %v, want [e1]", pub.events)
		}
		if len(store.publishedIDs) != 1 || store.publishedIDs[0] != "e1" {
			t.Fatalf("marked = %v, want [e1]", store.publishedIDs)
		}
	})

	t.Run("publish error leaves row pending", func(t *testing.T) {
		store := &fakeDrainStore{claimed: []claimed{factRow("e2")}}
		pub := &recordingPublisher{err: errors.New("sink down")}
		r := NewRelay(nil, pub, fakeDeliverer{}.ptr(), time.Millisecond, 1, nil)
		r.store = store
		if err := r.Pump(ctx); err != nil {
			t.Fatalf("Pump: %v", err)
		}
		if len(store.publishedIDs) != 0 {
			t.Fatalf("row marked published after a publish error: %v", store.publishedIDs)
		}
		if len(store.rescheduled) != 0 {
			t.Fatalf("fact row was rescheduled (%v); facts retry on the poll interval", store.rescheduled)
		}
	})

	t.Run("deliver row routes to deliverer, never publisher", func(t *testing.T) {
		store := &fakeDrainStore{claimed: []claimed{deliverRow("e3")}}
		pub := &recordingPublisher{}
		dlv := &fakeDeliverer{}
		r := NewRelay(nil, pub, dlv, time.Millisecond, 1, nil)
		r.store = store
		if err := r.Pump(ctx); err != nil {
			t.Fatalf("Pump: %v", err)
		}
		if len(dlv.events) != 1 || dlv.events[0].ID != "e3" {
			t.Fatalf("delivered = %v, want [e3]", dlv.events)
		}
		if len(pub.events) != 0 {
			t.Fatalf("deliver row was published: %v", pub.events)
		}
		if len(store.publishedIDs) != 1 || store.publishedIDs[0] != "e3" {
			t.Fatalf("marked = %v, want [e3]", store.publishedIDs)
		}
	})

	t.Run("deliver failure reschedules on the outer ladder", func(t *testing.T) {
		store := &fakeDrainStore{claimed: []claimed{deliverRow("e4")}}
		dlv := &fakeDeliverer{err: errors.New("rp 500")}
		r := NewRelay(nil, &recordingPublisher{}, dlv, time.Millisecond, 1, nil)
		r.store = store
		if err := r.Pump(ctx); err != nil {
			t.Fatalf("Pump: %v", err)
		}
		if len(store.publishedIDs) != 0 {
			t.Fatalf("failed delivery was marked published: %v", store.publishedIDs)
		}
		if len(store.rescheduled) != 1 || store.rescheduled[0].id != "e4" {
			t.Fatalf("rescheduled = %v, want one row e4", store.rescheduled)
		}
		// claimed.attempts is claim's POST-bump report: a first failure
		// reports 1 → the 30s rung (the ladder itself is U4).
		if got, want := store.rescheduled[0].delay, 30*time.Second; got != want {
			t.Errorf("delay = %v, want %v", got, want)
		}
	})
}

// fakeDeliverer.ptr is a tiny helper so the zero value reads naturally above.
func (d fakeDeliverer) ptr() *fakeDeliverer { return &d }

// --- U4 --------------------------------------------------------------------

// U4: the OUTER backoff ladder (034a §3.4). The INNER {1s,4s,16s} ladder lives
// in the provider's deliver()/post() (GRILL #5 R5-7) and is not this function.
func TestU4BackoffLadder(t *testing.T) {
	cases := []struct {
		attempts int
		want     time.Duration
	}{
		{-1, 30 * time.Second},
		{0, 30 * time.Second},
		{1, 30 * time.Second},
		{2, 2 * time.Minute},
		{3, 10 * time.Minute},
		{4, time.Hour},
		{9, time.Hour},
	}
	for _, c := range cases {
		if got := backoff(c.attempts); got != c.want {
			t.Errorf("backoff(%d) = %v, want %v", c.attempts, got, c.want)
		}
	}
}

// --- U7 --------------------------------------------------------------------

// U7a: NewRelay defaults (034a §3.7, mirror directory's relay).
func TestU7RelayDefaults(t *testing.T) {
	r := NewRelay(nil, nil, nil, 0, 0, nil)
	if r.poll != 500*time.Millisecond {
		t.Errorf("poll = %v, want 500ms", r.poll)
	}
	if r.batch != 100 {
		t.Errorf("batch = %d, want 100", r.batch)
	}
	if r.log == nil {
		t.Error("log defaulted to nil")
	}
}

// U7b: the lag checker status ladder (034a §3.7, mirror 013 §3.7).
func TestU7LagCheckerStatuses(t *testing.T) {
	cases := []struct {
		name   string
		counts fakeCounts
		want   contract.Status
	}{
		{"empty passes", fakeCounts{}, contract.StatusPass},
		{"boundary 1000 pending passes", fakeCounts{pending: 1000}, contract.StatusPass},
		{"1001 pending degrades", fakeCounts{pending: 1001}, contract.StatusDegraded},
		{"one dead row fails", fakeCounts{dead: 1}, contract.StatusFail},
		{"dead beats pending", fakeCounts{pending: 5000, dead: 1}, contract.StatusFail},
		{"count error fails closed", fakeCounts{err: errors.New("db down")}, contract.StatusFail},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			c2 := c.counts
			l := &LagChecker{store: &c2}
			if got := l.Check(context.Background()).Status; got != c.want {
				t.Errorf("status = %v, want %v", got, c.want)
			}
			if l.Name() != "authn.outbox.lag" || l.Critical() {
				t.Errorf("Name/Critical = %q/%v", l.Name(), l.Critical())
			}
		})
	}
}

// --- U8 --------------------------------------------------------------------

// U8: the nil-deliverer guard (034a §3.4/§3.7). The claim flags must reach the
// store on every combination; with no deliverer the relay never claims a work
// row, so its attempts are untouched and nothing panics. (Q-A8=A: there is no
// registry to double-set — the deliverer is a constructor value.)
func TestU8NilDelivererGuard(t *testing.T) {
	ctx := context.Background()

	t.Run("nil deliverer claims facts only", func(t *testing.T) {
		store := &fakeDrainStore{}
		r := NewRelay(nil, &recordingPublisher{}, nil, time.Millisecond, 1, nil)
		r.store = store
		if err := r.Pump(ctx); err != nil {
			t.Fatalf("Pump: %v", err)
		}
		if store.claimCalls != 1 {
			t.Fatalf("claim calls = %d, want 1", store.claimCalls)
		}
		if store.claimDeliverOK {
			t.Error("deliverOK = true with a nil deliverer; work rows would be claimed")
		}
		if !store.claimFactOK {
			t.Error("factOK = false with a publisher wired")
		}
	})

	t.Run("nil publisher claims deliver rows only", func(t *testing.T) {
		store := &fakeDrainStore{}
		r := NewRelay(nil, nil, &fakeDeliverer{}, time.Millisecond, 1, nil)
		r.store = store
		if err := r.Pump(ctx); err != nil {
			t.Fatalf("Pump: %v", err)
		}
		if store.claimFactOK {
			t.Error("factOK = true with a nil publisher; facts would burn attempts")
		}
		if !store.claimDeliverOK {
			t.Error("deliverOK = false with a deliverer wired")
		}
	})

	t.Run("both nil claims nothing", func(t *testing.T) {
		store := &fakeDrainStore{}
		r := NewRelay(nil, nil, nil, time.Millisecond, 1, nil)
		r.store = store
		if err := r.Pump(ctx); err != nil {
			t.Fatalf("Pump: %v", err)
		}
		if store.claimCalls != 0 {
			t.Fatalf("claim calls = %d, want 0 (nothing can drain)", store.claimCalls)
		}
	})
}
