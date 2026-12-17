package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	auditcontract "github.com/VinodAtwal/Asmita/modules/audit/contract"
	authzcontract "github.com/VinodAtwal/Asmita/modules/authz/contract"
	"github.com/VinodAtwal/Asmita/modules/gateway/contract"
)

// 036e §4 unit tests U1–U10 + U15 (fake DecisionAuditor capturing entries).
// U11 (deriveOutcome) lives in modules/audit — the helper is package-private
// there; U12 (recordMutation actor) is proven by I7 + the existing catalog
// "admin"-fallback integration assertions.

// recordingAuditor is the fake DecisionAuditor: captures entries, optionally
// fails, and records the insert ctx's deadline (U10).
type recordingAuditor struct {
	mu       sync.Mutex
	entries  []auditcontract.Entry
	err      error
	deadline time.Time
}

func (a *recordingAuditor) RecordDecision(ctx context.Context, e auditcontract.Entry) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if dl, ok := ctx.Deadline(); ok {
		a.deadline = dl
	}
	a.entries = append(a.entries, e)
	return a.err
}

func (a *recordingAuditor) snapshot() []auditcontract.Entry {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := make([]auditcontract.Entry, len(a.entries))
	copy(out, a.entries)
	return out
}

// decisionEnv builds a PEP over a fake auditor + stub resolver/checker.
func decisionEnv(t *testing.T, aud auditcontract.DecisionAuditor, res *stubResolver, chk *stubChecker, buf *bytes.Buffer) (*pep, *stubResolver, *stubChecker) {
	t.Helper()
	if res == nil {
		res = &stubResolver{principal: &contract.Principal{Subject: "u1", SessionID: "ses-1"}}
	}
	if chk == nil {
		chk = &stubChecker{d: authzcontract.Decision{Allow: true, PolicyVersion: 7}}
	}
	if buf == nil {
		buf = new(bytes.Buffer)
	}
	p := newPEP(&PEPConfig{
		Resolver: res, Checker: chk, Auditor: aud,
		Tenant: testTenant(), Log: pepLogger(buf),
	}, nil)
	return p, res, chk
}

func decisionRoute(p *pep, served *bool) http.Handler {
	rt := contract.Route{Path: "/x", Permission: "user.read", Handler: countingHandler(served)}
	return p.wrap(rt)
}

// serveIDs serves like serve() but seeds the gateway correlation ids the way
// the router middleware does in production (contract.WithRequestIDs).
func serveIDs(h http.Handler, path string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	req = req.WithContext(contract.WithRequestIDs(req.Context(), "corr-1", "op-1"))
	h.ServeHTTP(rec, req)
	return rec
}

func payloadOf(t *testing.T, e auditcontract.Entry) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(e.Payload, &m); err != nil {
		t.Fatalf("payload unmarshal: %v (%s)", err, e.Payload)
	}
	return m
}

// U1 — allow: exactly one entry with the full field set + payload; the
// handler also observes the seeded principal (§3.5).
func TestDecisionAllowRow(t *testing.T) {
	aud := &recordingAuditor{}
	p, _, _ := decisionEnv(t, aud, nil, nil, nil)
	served := false
	var gotSub, gotSess string
	rt := contract.Route{Path: "/x", Permission: "user.read", Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		served = true
		if pr, ok := contract.PrincipalFrom(r.Context()); ok {
			gotSub, gotSess = pr.Subject, pr.SessionID
		}
		w.WriteHeader(http.StatusTeapot)
	})}
	rec := serveIDs(p.wrap(rt), "/x")
	if rec.Code != http.StatusTeapot || !served {
		t.Fatalf("status = %d served=%v, want 200/teapot", rec.Code, served)
	}
	if gotSub != "u1" || gotSess != "ses-1" {
		t.Fatalf("handler principal = (%q,%q), want (u1,ses-1)", gotSub, gotSess)
	}
	entries := aud.snapshot()
	if len(entries) != 1 {
		t.Fatalf("entries = %d, want 1", len(entries))
	}
	e := entries[0]
	if e.Action != "authz.decision.allow" || e.Actor != "u1" || e.Entity != "user.read" ||
		e.Source != "gateway.pep" || e.TenantID != "t-1" || e.Region != "r1" ||
		e.CorrID != "corr-1" || e.OpID != "op-1" {
		t.Fatalf("entry fields wrong: %+v", e)
	}
	pl := payloadOf(t, e)
	if pl["resource_type"] != "user" || pl["resource_id"] != "user.read" ||
		pl["reason"] != "granted" || pl["policy_version"] != float64(7) ||
		pl["session_id"] != "ses-1" {
		t.Fatalf("payload wrong: %#v", pl)
	}
}

// U2 — Check deny: one deny row, reason = d.Reason, policy_version carried.
func TestDecisionDenyRow(t *testing.T) {
	aud := &recordingAuditor{}
	chk := &stubChecker{d: authzcontract.Decision{Allow: false, Reason: "no_matching_grant", PolicyVersion: 3}}
	p, _, _ := decisionEnv(t, aud, nil, chk, nil)
	served := false
	rec := serve(decisionRoute(p, &served), "/x")
	if rec.Code != http.StatusForbidden || served {
		t.Fatalf("status = %d served=%v, want 403", rec.Code, served)
	}
	entries := aud.snapshot()
	if len(entries) != 1 || entries[0].Action != "authz.decision.deny" {
		t.Fatalf("entries = %+v, want one deny", entries)
	}
	pl := payloadOf(t, entries[0])
	if pl["reason"] != "no_matching_grant" || pl["policy_version"] != float64(3) {
		t.Fatalf("payload wrong: %#v", pl)
	}
}

// U3 — Check error: deny row reason=pdp_error; policy_version omitted when 0.
func TestDecisionCheckerErrorRow(t *testing.T) {
	aud := &recordingAuditor{}
	chk := &stubChecker{err: errFault, d: authzcontract.Decision{PolicyVersion: 0}}
	p, _, _ := decisionEnv(t, aud, nil, chk, nil)
	served := false
	rec := serve(decisionRoute(p, &served), "/x")
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", rec.Code)
	}
	entries := aud.snapshot()
	if len(entries) != 1 || entries[0].Action != "authz.decision.deny" {
		t.Fatalf("entries = %+v", entries)
	}
	pl := payloadOf(t, entries[0])
	if pl["reason"] != "pdp_error" {
		t.Fatalf("reason = %v, want pdp_error", pl["reason"])
	}
	if _, ok := pl["policy_version"]; ok {
		t.Fatalf("policy_version present, want omitted: %#v", pl)
	}
}

// U4 — nil Checker: deny row reason=pep_unavailable, 403 still served.
func TestDecisionNilCheckerRow(t *testing.T) {
	aud := &recordingAuditor{}
	p, _, _ := decisionEnv(t, aud, nil, nil, nil)
	p.cfg.Checker = nil
	served := false
	rec := serve(decisionRoute(p, &served), "/x")
	if rec.Code != http.StatusForbidden || served {
		t.Fatalf("status = %d served=%v, want 403", rec.Code, served)
	}
	entries := aud.snapshot()
	if len(entries) != 1 || entries[0].Action != "authz.decision.deny" {
		t.Fatalf("entries = %+v", entries)
	}
	pl := payloadOf(t, entries[0])
	if pl["reason"] != "pep_unavailable" {
		t.Fatalf("reason = %v, want pep_unavailable", pl["reason"])
	}
}

// U5 — 401 paths (nil principal / resolver error / nil resolver config) →
// zero auditor calls.
func TestDecision401PathsWriteNothing(t *testing.T) {
	cases := []struct {
		name string
		res  *stubResolver
		cfg  func(*PEPConfig)
	}{
		{"nil principal", &stubResolver{principal: nil}, nil},
		{"resolver error", &stubResolver{err: errFault}, nil},
		{"nil resolver", nil, func(c *PEPConfig) { c.Resolver = nil }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			aud := &recordingAuditor{}
			p, res, _ := decisionEnv(t, aud, tc.res, nil, nil)
			if tc.cfg != nil {
				tc.cfg(p.cfg)
			}
			_ = res
			served := false
			rec := serve(decisionRoute(p, &served), "/x")
			if rec.Code != http.StatusUnauthorized {
				t.Fatalf("status = %d, want 401", rec.Code)
			}
			if n := len(aud.snapshot()); n != 0 {
				t.Fatalf("entries = %d, want 0", n)
			}
		})
	}
}

// U6 — classification denies (unclassified / ambiguous / cfg-nil) → zero
// auditor calls: they run before principal resolution.
func TestDecisionClassificationDeniesWriteNothing(t *testing.T) {
	aud := &recordingAuditor{}
	p, _, _ := decisionEnv(t, aud, nil, nil, nil)
	cases := []struct {
		name  string
		route contract.Route
		cfg   *PEPConfig // explicit — nil means the nil-pepCfg posture
	}{
		{"unclassified", contract.Route{Path: "/x"}, p.cfg},
		{"ambiguous", contract.Route{Path: "/x", Permission: "user.read", Exempt: true}, p.cfg},
		{"cfg-nil", contract.Route{Path: "/x", Permission: "user.read"}, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			served := false
			rt := tc.route
			rt.Handler = countingHandler(&served)
			h := newPEP(tc.cfg, pepLogger(new(bytes.Buffer))).wrap(rt)
			rec := serve(h, "/x")
			if rec.Code != http.StatusForbidden {
				t.Fatalf("status = %d, want 403", rec.Code)
			}
		})
	}
	if n := len(aud.snapshot()); n != 0 {
		t.Fatalf("entries = %d, want 0", n)
	}
}

// U7 — auditor returns an error: response byte-identical (200 path still
// serves the handler) + one Error log line; the request is never failed.
func TestDecisionAuditorErrorContinues(t *testing.T) {
	aud := &recordingAuditor{err: errors.New("insert failed")}
	buf := new(bytes.Buffer)
	p, _, _ := decisionEnv(t, aud, nil, nil, buf)
	served := false
	rec := serve(decisionRoute(p, &served), "/x")
	if rec.Code != http.StatusTeapot || !served {
		t.Fatalf("status = %d served=%v, want handler served", rec.Code, served)
	}
	if !strings.Contains(buf.String(), "decision audit failed") {
		t.Fatalf("missing error log: %s", buf.String())
	}
}

// U8 — nil Auditor: construction Warn once, gate behavior identical, zero
// calls (there is no auditor to call).
func TestDecisionNilAuditorWarnsOnce(t *testing.T) {
	buf := new(bytes.Buffer)
	p, _, _ := decisionEnv(t, nil, nil, nil, buf)
	if got := strings.Count(buf.String(), "no decision auditor"); got != 1 {
		t.Fatalf("warn count = %d, want 1 (%s)", got, buf.String())
	}
	served := false
	rec := serve(decisionRoute(p, &served), "/x")
	if rec.Code != http.StatusTeapot || !served {
		t.Fatalf("status = %d served=%v, want handler served", rec.Code, served)
	}
}

// U9 — WithPrincipal/PrincipalFrom round-trip; unseeded ctx → ok=false.
func TestPrincipalCtxRoundTrip(t *testing.T) {
	ctx := context.Background()
	if _, ok := contract.PrincipalFrom(ctx); ok {
		t.Fatal("unseeded ctx reported a principal")
	}
	ctx = contract.WithPrincipal(ctx, contract.Principal{Subject: "u9", SessionID: "ses-9"})
	p, ok := contract.PrincipalFrom(ctx)
	if !ok || p.Subject != "u9" || p.SessionID != "ses-9" {
		t.Fatalf("round-trip = (%+v,%v)", p, ok)
	}
}

// U10 — decide bounds the insert: the fake auditor observes a deadline within
// decisionAuditTimeout (100ms) of now.
func TestDecisionInsertBounded(t *testing.T) {
	aud := &recordingAuditor{}
	p, _, _ := decisionEnv(t, aud, nil, nil, nil)
	served := false
	serve(decisionRoute(p, &served), "/x")
	if aud.deadline.IsZero() {
		t.Fatal("auditor saw no deadline")
	}
	if d := time.Until(aud.deadline); d <= 0 || d > decisionAuditTimeout {
		t.Fatalf("deadline margin = %v, want (0,100ms]", d)
	}
}

// U15 — session_id optionality (Q8 = b): set → verbatim; "" → key absent;
// the decide failure log never carries the session id (never logged, C8).
func TestDecisionSessionIDOptionality(t *testing.T) {
	t.Run("absent when empty", func(t *testing.T) {
		aud := &recordingAuditor{}
		res := &stubResolver{principal: &contract.Principal{Subject: "u1", SessionID: ""}}
		p, _, _ := decisionEnv(t, aud, res, nil, nil)
		served := false
		serve(decisionRoute(p, &served), "/x")
		entries := aud.snapshot()
		if len(entries) != 1 {
			t.Fatalf("entries = %d", len(entries))
		}
		pl := payloadOf(t, entries[0])
		if _, ok := pl["session_id"]; ok {
			t.Fatalf("session_id present, want absent: %#v", pl)
		}
	})

	t.Run("error log carries no session id", func(t *testing.T) {
		aud := &recordingAuditor{err: errors.New("insert failed")}
		buf := new(bytes.Buffer)
		p, _, _ := decisionEnv(t, aud, nil, nil, buf)
		served := false
		serve(decisionRoute(p, &served), "/x")
		if strings.Contains(buf.String(), "ses-1") {
			t.Fatalf("session id leaked into the log: %s", buf.String())
		}
		if !strings.Contains(buf.String(), "decision audit failed") {
			t.Fatalf("missing error log: %s", buf.String())
		}
	})
}
