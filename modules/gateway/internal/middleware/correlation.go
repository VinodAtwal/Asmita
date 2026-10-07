package middleware

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"

	"github.com/VinodAtwal/Pramanik/libs/ids"
	"github.com/VinodAtwal/Pramanik/modules/gateway/contract"
)

const RequestIDHeader = "X-Request-ID"

// RequestID reports the correlation id for a request seen by this middleware.
// The value lives in the gateway contract context (seeded by Correlation);
// kept here as a convenience accessor.
func RequestID(ctx context.Context) string {
	return contract.RequestID(ctx)
}

func Logger(ctx context.Context) *slog.Logger {
	log, _ := ctx.Value(loggerKey{}).(*slog.Logger)
	if log == nil {
		return slog.Default()
	}
	return log
}

type loggerKey struct{}

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(code int) {
	w.status = code
	w.ResponseWriter.WriteHeader(code)
}

func Correlation(base *slog.Logger) func(http.Handler) http.Handler {
	tracer := otel.Tracer("gateway")
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			opID, err := ids.New()
			if err != nil {
				http.Error(w, "id generation failed", http.StatusInternalServerError)
				return
			}
			corrID := r.Header.Get(RequestIDHeader)
			if !ids.Valid(corrID) {
				corrID = opID
			}
			w.Header().Set(RequestIDHeader, corrID)

			log := base.With("uuidv7", opID, "request_id", corrID)
			ctx := contract.WithRequestIDs(r.Context(), corrID, opID)
			ctx = context.WithValue(ctx, loggerKey{}, log)

			ctx, span := tracer.Start(ctx, "http.request",
				trace.WithAttributes(
					attribute.String("uuidv7", opID),
					attribute.String("request_id", corrID),
					attribute.String("http.request.method", r.Method),
					attribute.String("url.path", r.URL.Path),
				),
			)
			defer span.End()

			sw := &statusWriter{ResponseWriter: w, status: http.StatusOK}
			start := time.Now()
			next.ServeHTTP(sw, r.WithContext(ctx))
			duration := time.Since(start)

			span.SetAttributes(
				attribute.Int("http.response.status_code", sw.status),
				attribute.Int64("duration_ms", duration.Milliseconds()),
			)
			if sw.status >= 500 {
				span.SetStatus(codes.Error, "http >= 500")
			}

			log.Info("request",
				"method", r.Method,
				"path", r.URL.Path,
				"status", sw.status,
				"duration_ms", duration.Milliseconds(),
			)
		})
	}
}
