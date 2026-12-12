package gateway_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/VinodAtwal/Asmita/modules/gateway"
	"github.com/VinodAtwal/Asmita/modules/gateway/contract"
	"github.com/VinodAtwal/Asmita/modules/gateway/internal/middleware"
)

type fakeChecker struct {
	name     string
	critical bool
	res      contract.Result
}

func (f fakeChecker) Name() string                          { return f.name }
func (f fakeChecker) Kind() contract.Kind                   { return contract.KindDependency }
func (f fakeChecker) Critical() bool                        { return f.critical }
func (f fakeChecker) Check(context.Context) contract.Result { return f.res }

func newRouter(t *testing.T, checkers ...contract.Checker) http.Handler {
	t.Helper()
	reg := contract.NewRegistry()
	reg.Register(gateway.SelfCheck())
	for _, c := range checkers {
		reg.Register(c)
	}
	return gateway.NewRouter(slog.New(slog.NewJSONHandler(io.Discard, nil)), reg, nil)
}

func do(t *testing.T, h http.Handler, header, path string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	if header != "" {
		req.Header.Set(middleware.RequestIDHeader, header)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestCorrelationGeneratesID(t *testing.T) {
	rec := do(t, newRouter(t), "", "/healthz")
	id := rec.Header().Get(middleware.RequestIDHeader)
	if _, err := uuid.Parse(id); err != nil {
		t.Fatalf("generated id %q not a UUID: %v", id, err)
	}
}

func TestRouteMountingExposesContractIDs(t *testing.T) {
	var gotID, gotOp string
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotID = contract.RequestID(r.Context())
		gotOp = contract.OpID(r.Context())
		w.WriteHeader(http.StatusTeapot)
	})
	reg := contract.NewRegistry()
	reg.Register(gateway.SelfCheck())
	rtr := gateway.NewRouter(slog.New(slog.NewJSONHandler(io.Discard, nil)), reg, nil,
		contract.Route{Method: http.MethodPost, Path: "/v1/demo/probe", Exempt: true, Handler: h})

	req := httptest.NewRequest(http.MethodPost, "/v1/demo/probe", nil)
	req.Header.Set(middleware.RequestIDHeader, "client-id-1")
	rec := httptest.NewRecorder()
	rtr.ServeHTTP(rec, req)

	if rec.Code != http.StatusTeapot {
		t.Fatalf("status = %d, want 418", rec.Code)
	}
	if gotID != "client-id-1" {
		t.Errorf("contract.RequestID = %q, want client-id-1", gotID)
	}
	if _, err := uuid.Parse(gotOp); err != nil {
		t.Errorf("contract.OpID = %q, not a UUID: %v", gotOp, err)
	}
}

func TestCorrelationPreservesValidID(t *testing.T) {
	rec := do(t, newRouter(t), "abc-123", "/healthz")
	if got := rec.Header().Get(middleware.RequestIDHeader); got != "abc-123" {
		t.Errorf("id = %q, want abc-123", got)
	}
}

func TestCorrelationReplacesInvalidID(t *testing.T) {
	long := strings.Repeat("a", 200)
	rec := do(t, newRouter(t), long, "/healthz")
	got := rec.Header().Get(middleware.RequestIDHeader)
	if got == long || got == "" {
		t.Errorf("invalid id not replaced: %q", got)
	}
}

func TestHealthz(t *testing.T) {
	rec := do(t, newRouter(t), "", "/healthz")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	var body map[string]string
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	if body["status"] != "ok" {
		t.Errorf("status = %q, want ok", body["status"])
	}
}

func TestRequestLogCarriesUUIDv7AndCorrID(t *testing.T) {
	var buf bytes.Buffer
	reg := contract.NewRegistry()
	reg.Register(gateway.SelfCheck())
	h := gateway.NewRouter(slog.New(slog.NewJSONHandler(&buf, nil)), reg, nil)

	rec := do(t, h, "client-sent-id", "/healthz")
	headerID := rec.Header().Get(middleware.RequestIDHeader)
	if headerID != "client-sent-id" {
		t.Fatalf("header id = %q, want client-sent-id", headerID)
	}

	var line map[string]any
	if err := json.NewDecoder(&buf).Decode(&line); err != nil {
		t.Fatal(err)
	}
	if _, err := uuid.Parse(line["uuidv7"].(string)); err != nil {
		t.Errorf("uuidv7 = %v, not a UUID: %v", line["uuidv7"], err)
	}
	if line["request_id"] != "client-sent-id" {
		t.Errorf("request_id = %v, want client-sent-id", line["request_id"])
	}
	if line["msg"] != "request" {
		t.Errorf("msg = %v, want request", line["msg"])
	}
}

func TestReadyzAndDetailsHealthy(t *testing.T) {
	h := newRouter(t)
	rec := do(t, h, "", "/readyz")
	if rec.Code != http.StatusOK {
		t.Fatalf("readyz status = %d, want 200", rec.Code)
	}

	rec = do(t, h, "", "/health/details")
	if rec.Code != http.StatusOK {
		t.Fatalf("details status = %d, want 200", rec.Code)
	}
	var report contract.Report
	if err := json.NewDecoder(rec.Body).Decode(&report); err != nil {
		t.Fatal(err)
	}
	if report.Status != contract.StatusOK {
		t.Errorf("overall = %q, want ok", report.Status)
	}
	if len(report.Checks) != 1 || report.Checks[0].Name != "gateway.http" {
		t.Errorf("checks = %+v, want gateway.http", report.Checks)
	}
	if report.Checks[0].Kind != contract.KindSubsystem || !report.Checks[0].Critical {
		t.Errorf("gateway check metadata wrong: %+v", report.Checks[0])
	}
}

func TestCriticalFailureDegradesReadyz(t *testing.T) {
	h := newRouter(t, fakeChecker{name: "postgres", critical: true, res: contract.Result{Status: contract.StatusFail, Detail: "conn refused"}})
	if rec := do(t, h, "", "/readyz"); rec.Code != http.StatusServiceUnavailable {
		t.Errorf("readyz status = %d, want 503", rec.Code)
	}
	rec := do(t, h, "", "/health/details")
	if rec.Code != http.StatusServiceUnavailable {
		t.Errorf("details status = %d, want 503", rec.Code)
	}
	var report contract.Report
	if err := json.NewDecoder(rec.Body).Decode(&report); err != nil {
		t.Fatal(err)
	}
	if report.Status != contract.StatusDown {
		t.Errorf("overall = %q, want down", report.Status)
	}
	if len(report.Checks) != 2 {
		t.Fatalf("checks = %d, want 2", len(report.Checks))
	}
	dep := report.Checks[1]
	if dep.Kind != contract.KindDependency || dep.Status != contract.StatusFail || dep.Detail != "conn refused" {
		t.Errorf("dependency check row wrong: %+v", dep)
	}
}

func TestNonCriticalFailureIsDegraded(t *testing.T) {
	h := newRouter(t, fakeChecker{name: "nats", critical: false, res: contract.Result{Status: contract.StatusDegraded}})
	rec := do(t, h, "", "/readyz")
	if rec.Code != http.StatusOK {
		t.Errorf("readyz status = %d, want 200 (non-critical)", rec.Code)
	}
	rec = do(t, h, "", "/health/details")
	if rec.Code != http.StatusOK {
		t.Errorf("details status = %d, want 200", rec.Code)
	}
	var report contract.Report
	if err := json.NewDecoder(rec.Body).Decode(&report); err != nil {
		t.Fatal(err)
	}
	if report.Status != contract.StatusDegraded {
		t.Errorf("overall = %q, want degraded", report.Status)
	}
}
