package authn

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/VinodAtwal/Asmita/libs/tenancy"
	"github.com/VinodAtwal/Asmita/libs/tenantconfig"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/issuer"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/session"
	gwycontract "github.com/VinodAtwal/Asmita/modules/gateway/contract"
)

// 036c §4 unit tests U13–U16 against the narrow resolver seam.

var errStoreFault = errors.New("store fault")

type fakeResolver struct {
	sess  *session.Session
	err   error
	calls int
	got   *http.Request
}

func (f *fakeResolver) Resolve(r *http.Request) (*session.Session, error) {
	f.calls++
	f.got = r
	return f.sess, f.err
}

func pepRequest(tenanted bool) *http.Request {
	r := httptest.NewRequest(http.MethodGet, "/admin/v1/users", nil)
	if tenanted {
		r = r.WithContext(tenancy.WithTenant(r.Context(),
			tenancy.Tenant{ID: "t-1", Region: "r1"}))
	}
	return r
}

// U13 — no tenant on the ctx ⇒ (nil, nil): the adapter denies upstream and
// never touches the store.
func TestPrincipalResolverNoTenant(t *testing.T) {
	f := &fakeResolver{sess: &session.Session{ID: "s1", Subject: "u1"}}
	a := &principalResolver{resolver: f}
	p, err := a.ResolvePrincipal(pepRequest(false))
	if p != nil || err != nil {
		t.Fatalf("ResolvePrincipal = (%v, %v), want (nil, nil)", p, err)
	}
	if f.calls != 0 {
		t.Errorf("store called %d times, want 0", f.calls)
	}
}

// U14 — a live session maps to Principal{Subject, SessionID} exactly. The
// session id (the cookie value) IS copied since 036e §8 Q8 = b — the
// widening the 036c F4 comment pre-authorizes — and reaches only the decision
// payload downstream, never a log line (036e C8).
func TestPrincipalResolverMapsLiveSession(t *testing.T) {
	f := &fakeResolver{sess: &session.Session{ID: "cookie-value-is-the-id", Subject: "user-9"}}
	a := &principalResolver{resolver: f}
	p, err := a.ResolvePrincipal(pepRequest(true))
	if err != nil {
		t.Fatalf("ResolvePrincipal: %v", err)
	}
	if p == nil {
		t.Fatal("principal = nil, want mapped")
	}
	if want := (gwycontract.Principal{Subject: "user-9", SessionID: "cookie-value-is-the-id"}); *p != want {
		t.Fatalf("principal = %+v, want %+v (Subject + the live SessionID)", *p, want)
	}
	if f.sess.ID != "cookie-value-is-the-id" {
		t.Errorf("store session id mutated: %q", f.sess.ID)
	}
}

// U15 — no/dead session ⇒ (nil, nil); a store fault ⇒ (nil, err) propagated
// (the PEP turns it into a logged 401).
func TestPrincipalResolverDeniesAndPropagates(t *testing.T) {
	dead := &principalResolver{resolver: &fakeResolver{sess: nil}}
	if p, err := dead.ResolvePrincipal(pepRequest(true)); p != nil || err != nil {
		t.Errorf("dead session: got (%v, %v), want (nil, nil)", p, err)
	}
	faulted := &principalResolver{resolver: &fakeResolver{err: errStoreFault}}
	if p, err := faulted.ResolvePrincipal(pepRequest(true)); p != nil || !errors.Is(err, errStoreFault) {
		t.Errorf("store fault: got (%v, %v), want (nil, errStoreFault)", p, err)
	}
}

// U16 — ctx seeding: the store-facing request carries the PEP tenant through
// issuer.TenantFromContext and (when eff is supplied) tenantconfig.Effective;
// eff nil ⇒ the adapter still resolves (store TTL fallback).
func TestPrincipalResolverSeedsContext(t *testing.T) {
	eff := tenantconfig.Effective{TenantID: "t-1"}
	f := &fakeResolver{sess: &session.Session{ID: "s1", Subject: "u1"}}
	a := &principalResolver{
		resolver: f,
		eff: func(context.Context, string) (tenantconfig.Effective, bool) {
			return eff, true
		},
	}
	if p, err := a.ResolvePrincipal(pepRequest(true)); err != nil || p == nil {
		t.Fatalf("with eff: (%v, %v), want a principal", p, err)
	}
	got, ok := issuer.TenantFromContext(f.got.Context())
	if !ok || got.ID != "t-1" {
		t.Errorf("issuer.TenantFromContext = (%+v, %v), want t-1", got, ok)
	}
	if e, ok := tenantconfig.EffectiveFromContext(f.got.Context()); !ok || e.TenantID != "t-1" {
		t.Errorf("tenantconfig.EffectiveFromContext = (%+v, %v), want seeded", e, ok)
	}

	// eff nil ⇒ still resolves (store TTL fallback path).
	f2 := &fakeResolver{sess: &session.Session{ID: "s2", Subject: "u1"}}
	a2 := &principalResolver{resolver: f2}
	p, err := a2.ResolvePrincipal(pepRequest(true))
	if err != nil || p == nil {
		t.Fatalf("eff nil: (%v, %v), want a principal", p, err)
	}
	if _, ok := tenantconfig.EffectiveFromContext(f2.got.Context()); ok {
		t.Error("Effective seeded despite eff nil")
	}
}
