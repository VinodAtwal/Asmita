package gateway

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/VinodAtwal/Pramanik/modules/gateway/contract"
	"github.com/VinodAtwal/Pramanik/modules/gateway/internal/middleware"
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

func NewRouter(log *slog.Logger, checks *contract.Registry, routes ...contract.Route) http.Handler {
	start := time.Now()
	r := chi.NewRouter()
	r.Use(middleware.Correlation(log))
	for _, rt := range routes {
		r.Method(rt.Method, rt.Path, rt.Handler)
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
