package gateway

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/VinodAtwal/Asmita/modules/gateway/contract"
	"github.com/VinodAtwal/Asmita/modules/gateway/internal/middleware"
)

const readyTimeout = 2 * time.Second

type selfChecker struct{}

func (selfChecker) Name() string        { return "gateway.http" }
func (selfChecker) Kind() contract.Kind { return contract.KindSubsystem }
func (selfChecker) Critical() bool      { return true }
func (selfChecker) Check(context.Context) contract.Result {
	return contract.Result{Status: contract.StatusPass, Detail: "router serving"}
}

func SelfCheck() contract.Checker { return selfChecker{} }

// NewRouter mounts every route through the PEP wrapper (036c D1(a)): a route
// cannot be mounted unwrapped, so classification is structural. pepCfg may be
// nil — fail-closed: every non-exempt route then denies (pep_unavailable) while
// exempt routes still serve.
func NewRouter(log *slog.Logger, checks *contract.Registry, pepCfg *PEPConfig, routes ...contract.Route) http.Handler {
	start := time.Now()
	r := chi.NewRouter()
	r.Use(middleware.Correlation(log)) // outer: request_id exists for PEP logs
	p := newPEP(pepCfg, log)           // never nil; cfg may be nil (deny for gated)
	for _, rt := range routes {
		r.Method(rt.Method, rt.Path, p.wrap(rt)) // D1(a): wrap at registration
	}
	r.Get("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	r.Get("/readyz", func(w http.ResponseWriter, req *http.Request) {
		report := runReady(req.Context(), checks)
		code := http.StatusOK
		if report == contract.StatusDown {
			code = http.StatusServiceUnavailable
		}
		writeJSON(w, code, map[string]string{"status": string(report)})
	})
	r.Get("/health/details", func(w http.ResponseWriter, req *http.Request) {
		report := checks.Run(req.Context())
		report.UptimeSeconds = int64(time.Since(start).Seconds())
		code := http.StatusOK
		if report.Status == contract.StatusDown {
			code = http.StatusServiceUnavailable
		}
		writeJSON(w, code, report)
	})
	return r
}

func runReady(ctx context.Context, checks *contract.Registry) contract.Status {
	ctx, cancel := context.WithTimeout(ctx, readyTimeout)
	defer cancel()
	return checks.Run(ctx).Status
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}
