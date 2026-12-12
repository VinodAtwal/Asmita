package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/VinodAtwal/Asmita/libs/tenancy"
	authzcontract "github.com/VinodAtwal/Asmita/modules/authz/contract"
	"github.com/VinodAtwal/Asmita/modules/gateway/contract"
)

// 036c §4 unit tests U1–U12. Internal package: resourceType and the wrap/gate
// split are the units under test; chi registration is covered by I11.

// errFault is the canned resolver/checker fault (U3/U5).
var errFault = errors.New("fault")

func testTenant() tenancy.Tenant { return tenancy.Tenant{ID: "t-1", Region: "r1"} }

func pepLogger(buf *bytes.Buffer) *slog.Logger {
	return slog.New(slog.NewJSONHandler(buf, nil))
}

type stubResolver struct {
	principal *contract.Principal
	err       error
	calls     int
}

func (s *stubResolver) ResolvePrincipal(*http.Request) (*contract.Principal, error) {
	s.calls++
	return s.principal, s.err
}

type stubChecker struct {
	d     authzcontract.Decision
	err   error
	block bool // wait for the request ctx to expire (U8)
}

func (s *stubChecker) Check(ctx context.Context, _ authzcontract.Principal, _ string,
	_ authzcontract.Resource) (authzcontract.Decision, error) {
	if s.block {
		<-ctx.Done()
		return authzcontract.Decision{}, ctx.Err()
	}
	return s.d, s.err
}

func countingHandler(called *bool) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		*called = true
		w.WriteHeader(http.StatusTeapot)
	})
}

func serve(h http.Handler, path string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	return rec
}

// U1 — the classification matrix, in D2's fixed order.
func TestPEPClassificationMatrix(t *testing.T) {
	allow := &stubResolver{principal: &contract.Principal{Subject: "u1"}}
	cases := []struct {
		name       string
		cfg        *PEPConfig
		route      contract.Route
		wantStatus int
		wantServed bool
	}{
		{"exempt served with nil pepCfg", nil,
			contract.Route{Path: "/x", Exempt: true}, http.StatusTeapot, true},
		{"exempt served with pepCfg", &PEPConfig{Resolver: allow},
			contract.Route{Path: "/x", Exempt: true}, http.StatusTeapot, true},
		{"gated wraps: no resolver denies 401", &PEPConfig{},
			contract.Route{Path: "/x", Permission: "user.read"}, http.StatusUnauthorized, false},
		{"unclassified denies 403", &PEPConfig{Resolver: allow},
			contract.Route{Path: "/x"}, http.StatusForbidden, false},
		{"ambiguous denies 403", &PEPConfig{Resolver: allow},
			contract.Route{Path: "/x", Permission: "user.read", Exempt: true}, http.StatusForbidden, false},
		{"nil pepCfg gated denies 403", nil,
			contract.Route{Path: "/x", Permission: "user.read"}, http.StatusForbidden, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			served := false
			rt := tc.route
			rt.Handler = countingHandler(&served)
			h := newPEP(tc.cfg, pepLogger(new(bytes.Buffer))).wrap(rt)
			rec := serve(h, "/x")
			if rec.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d (body %s)", rec.Code, tc.wantStatus, rec.Body.String())
			}
			if served != tc.wantServed {
				t.Fatalf("handler served = %v, want %v", served, tc.wantServed)
			}
		})
	}
}

// U2 — no principal: 401, byte-exact Q4-default problem body, both headers,
// handler never invoked.
func TestPEPNoPrincipalIs401(t *testing.T) {
	served := false
	p := newPEP(&PEPConfig{Tenant: testTenant(), Log: pepLogger(new(bytes.Buffer))}, nil)
	h := p.wrap(contract.Route{Path: "/admin/v1/users", Permission: "user.read",
		Handler: countingHandler(&served)})
	rec := serve(h, "/admin/v1/users")

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", rec.Code)
	}
	want := `{"type":"about:blank","title":"Unauthorized","status":401,"code":"unauthenticated"}` + "\n"
	if rec.Body.String() != want {
		t.Errorf("body = %q, want %q", rec.Body.String(), want)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/problem+json" {
		t.Errorf("Content-Type = %q", ct)
	}
	if wa := rec.Header().Get("WWW-Authenticate"); wa != `Bearer realm="asmita"` {
		t.Errorf("WWW-Authenticate = %q", wa)
	}
	if served {
		t.Error("handler invoked despite no principal")
	}
}

// U3 — resolver fault: 401 + one Warn containing "principal resolution failed"
// and request_id; never fail-open.
func TestPEPResolverFaultDenies(t *testing.T) {
	var buf bytes.Buffer
	res := &stubResolver{err: errFault}
	p := newPEP(&PEPConfig{Tenant: testTenant(), Resolver: res, Checker: &stubChecker{},
		Log: pepLogger(&buf)}, nil)
	served := false
	h := p.wrap(contract.Route{Path: "/admin/v1/users", Permission: "user.read",
		Handler: countingHandler(&served)})
	rec := serve(h, "/admin/v1/users")

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", rec.Code)
	}
	if served {
		t.Error("handler invoked despite resolver fault (fail-open)")
	}
	out := buf.String()
	if !strings.Contains(out, "principal resolution failed") {
		t.Errorf("log missing principal resolution failed: %s", out)
	}
	if !strings.Contains(out, "request_id") {
		t.Errorf("log missing request_id: %s", out)
	}
}

// U4 — checker nil: 403 access_denied + "checker unavailable" warn, no panic,
// handler not invoked.
func TestPEPCheckerNilDenies(t *testing.T) {
	var buf bytes.Buffer
	served := false
	p := newPEP(&PEPConfig{Tenant: testTenant(),
		Resolver: &stubResolver{principal: &contract.Principal{Subject: "u1"}},
		Log:      pepLogger(&buf)}, nil)
	h := p.wrap(contract.Route{Path: "/admin/v1/users", Permission: "user.read",
		Handler: countingHandler(&served)})
	rec := serve(h, "/admin/v1/users")

	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", rec.Code)
	}
	if served {
		t.Error("handler invoked with nil checker")
	}
	if !strings.Contains(rec.Body.String(), `"code":"access_denied"`) {
		t.Errorf("body not access_denied: %s", rec.Body.String())
	}
	out := buf.String()
	if !strings.Contains(out, "checker unavailable") {
		t.Errorf("log missing checker unavailable: %s", out)
	}
}

// U5 — checker error: 403 + pdp_failure=true + err on the log line.
func TestPEPCheckerErrorDenies(t *testing.T) {
	var buf bytes.Buffer
	p := newPEP(&PEPConfig{Tenant: testTenant(),
		Resolver: &stubResolver{principal: &contract.Principal{Subject: "u1"}},
		Checker:  &stubChecker{err: errFault},
		Log:      pepLogger(&buf)}, nil)
	h := p.wrap(contract.Route{Path: "/admin/v1/users", Permission: "user.read",
		Handler: countingHandler(new(bool))})
	rec := serve(h, "/admin/v1/users")

	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", rec.Code)
	}
	out := buf.String()
	if !strings.Contains(out, `"pdp_failure":true`) {
		t.Errorf("log missing pdp_failure=true: %s", out)
	}
	if !strings.Contains(out, "fault") {
		t.Errorf("log missing err: %s", out)
	}
}

// U6 — checker deny: 403; the log carries reason/policy_version/permission/
// subject; the response body carries NONE of them (I1).
func TestPEPCheckerDenyKeepsDetailOutOfBody(t *testing.T) {
	var buf bytes.Buffer
	p := newPEP(&PEPConfig{Tenant: testTenant(),
		Resolver: &stubResolver{principal: &contract.Principal{Subject: "user-9"}},
		Checker:  &stubChecker{d: authzcontract.Decision{Allow: false, Reason: "role_missing", PolicyVersion: 7}},
		Log:      pepLogger(&buf)}, nil)
	h := p.wrap(contract.Route{Path: "/admin/v1/users", Permission: "user.write",
		Handler: countingHandler(new(bool))})
	rec := serve(h, "/admin/v1/users")

	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", rec.Code)
	}
	body := rec.Body.String()
	for _, leak := range []string{"role_missing", "user.write", "user-9"} {
		if strings.Contains(body, leak) {
			t.Errorf("body leaks %q: %s", leak, body)
		}
	}
	out := buf.String()
	for _, want := range []string{"role_missing", `"policy_version":7`, "user.write", "user-9"} {
		if !strings.Contains(out, want) {
			t.Errorf("log missing %q: %s", want, out)
		}
	}
}

// U7 — allow: the handler runs with a ctx carrying the PEP tenant — the first
// production caller of tenancy.WithTenant (I4).
func TestPEPAllowSeedsTenantContext(t *testing.T) {
	var got tenancy.Tenant
	var ok bool
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got, ok = tenancy.TenantFrom(r.Context())
		w.WriteHeader(http.StatusNoContent)
	})
	p := newPEP(&PEPConfig{Tenant: testTenant(),
		Resolver: &stubResolver{principal: &contract.Principal{Subject: "u1"}},
		Checker:  &stubChecker{d: authzcontract.Decision{Allow: true}},
		Log:      pepLogger(new(bytes.Buffer))}, nil)
	rec := serve(p.wrap(contract.Route{Path: "/admin/v1/users", Permission: "user.read", Handler: h}),
		"/admin/v1/users")

	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204", rec.Code)
	}
	if !ok || got != testTenant() {
		t.Fatalf("tenancy.TenantFrom = %+v, %v; want %+v", got, ok, testTenant())
	}
}

// U8 — the PEP budget: a wedged checker is cut off at Timeout and the request
// denies 403 without reaching the handler.
func TestPEPTimeoutDenies(t *testing.T) {
	start := time.Now()
	p := newPEP(&PEPConfig{Tenant: testTenant(), Timeout: 5 * time.Millisecond,
		Resolver: &stubResolver{principal: &contract.Principal{Subject: "u1"}},
		Checker:  &stubChecker{block: true},
		Log:      pepLogger(new(bytes.Buffer))}, nil)
	served := false
	h := p.wrap(contract.Route{Path: "/admin/v1/users", Permission: "user.read",
		Handler: countingHandler(&served)})
	rec := serve(h, "/admin/v1/users")
	elapsed := time.Since(start)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", rec.Code)
	}
	if served {
		t.Error("handler invoked despite checker timeout")
	}
	if elapsed > 500*time.Millisecond {
		t.Errorf("elapsed %v, want within ~the 5ms budget", elapsed)
	}
}

// U9 — the closed problem shape: type/title/status/code exact for 401 and 403,
// no detail key.
func TestPEPProblemShape(t *testing.T) {
	cases := []struct {
		name  string
		cfg   func() *PEPConfig
		route contract.Route
		want  map[string]any
	}{
		{"401 unauthenticated", func() *PEPConfig { return &PEPConfig{Tenant: testTenant()} },
			contract.Route{Path: "/a", Permission: "user.read"},
			map[string]any{"type": "about:blank", "title": "Unauthorized", "status": float64(401), "code": "unauthenticated"}},
		{"403 access_denied", func() *PEPConfig {
			return &PEPConfig{Tenant: testTenant(),
				Resolver: &stubResolver{principal: &contract.Principal{Subject: "u1"}},
				Checker:  &stubChecker{d: authzcontract.Decision{Allow: false}}}
		}, contract.Route{Path: "/a", Permission: "user.read"},
			map[string]any{"type": "about:blank", "title": "Forbidden", "status": float64(403), "code": "access_denied"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := newPEP(tc.cfg(), pepLogger(new(bytes.Buffer)))
			rec := serve(p.wrap(tc.route), "/a")
			var got map[string]any
			if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
				t.Fatal(err)
			}
			if len(got) != 4 {
				t.Errorf("problem has %d keys (%v), want exactly 4", len(got), got)
			}
			for k, want := range tc.want {
				if got[k] != want {
					t.Errorf("%s = %v, want %v", k, got[k], want)
				}
			}
			if _, present := got["detail"]; present {
				t.Error("detail key present (Q4: no detail)")
			}
		})
	}
}

// U10 — resourceType: the permission's resource class.
func TestResourceType(t *testing.T) {
	cases := map[string]string{
		"user.write":            "user",
		"attribute_schema.read": "attribute_schema",
		"nodot":                 "nodot",
	}
	for in, want := range cases {
		if got := resourceType(in); got != want {
			t.Errorf("resourceType(%q) = %q, want %q", in, got, want)
		}
	}
}

// U11 — classification denies never reach the resolver.
func TestClassificationDeniesSkipResolver(t *testing.T) {
	res := &stubResolver{principal: &contract.Principal{Subject: "u1"}}
	p := newPEP(&PEPConfig{Tenant: testTenant(), Resolver: res,
		Checker: &stubChecker{d: authzcontract.Decision{Allow: true}},
		Log:     pepLogger(new(bytes.Buffer))}, nil)
	for _, rt := range []contract.Route{
		{Path: "/a"}, // unclassified
		{Path: "/b", Permission: "user.read", Exempt: true}, // ambiguous
	} {
		served := false
		rt.Handler = countingHandler(&served)
		rec := serve(p.wrap(rt), rt.Path)
		if rec.Code != http.StatusForbidden {
			t.Errorf("%s: status = %d, want 403", rt.Path, rec.Code)
		}
		if served {
			t.Errorf("%s: handler served", rt.Path)
		}
	}
	if res.calls != 0 {
		t.Errorf("resolver called %d times, want 0", res.calls)
	}
}

// U12 — the status split never collapses: principal present + deny ⇒ 403;
// principal absent ⇒ 401.
func TestPEPStatusSplit(t *testing.T) {
	route := contract.Route{Path: "/admin/v1/users", Permission: "user.read",
		Handler: countingHandler(new(bool))}
	denyChecker := &stubChecker{d: authzcontract.Decision{Allow: false}}

	p403 := newPEP(&PEPConfig{Tenant: testTenant(),
		Resolver: &stubResolver{principal: &contract.Principal{Subject: "u1"}},
		Checker:  denyChecker, Log: pepLogger(new(bytes.Buffer))}, nil)
	if got := serve(p403.wrap(route), route.Path).Code; got != http.StatusForbidden {
		t.Errorf("principal + deny: status = %d, want 403", got)
	}

	p401 := newPEP(&PEPConfig{Tenant: testTenant(), Checker: denyChecker,
		Log: pepLogger(new(bytes.Buffer))}, nil)
	if got := serve(p401.wrap(route), route.Path).Code; got != http.StatusUnauthorized {
		t.Errorf("no principal: status = %d, want 401", got)
	}
}
