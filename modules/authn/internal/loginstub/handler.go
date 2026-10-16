// Package loginstub is the M2.1 login surface: a placeholder for the real
// authentication flow (M2.5, D016 §7.6). It performs no credential check, so it
// must only ever be mounted when AUTHN_LOGIN_STUB=1.
package loginstub

import (
	"context"
	"html/template"
	"log/slog"
	"net/http"
	"time"

	"github.com/VinodAtwal/Asmita/libs/tenancy"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/httperr"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/issuer"
)

const (
	amrPassword = "pwd"
	queryParam  = "authRequestID"
)

// Authorizer is our own contract point with storage (§7.6a): it marks a pending
// auth request as authorized. opstorage.Storage satisfies it; the engine type
// never appears here.
type Authorizer interface {
	SetAuthRequestAuthorized(ctx context.Context, tenant tenancy.Tenant, id, subject string, amr []string, acr string, authTime time.Time) error
}

type Deps struct {
	Authorizer Authorizer
	Callback   func(ctx context.Context, requestID string) string
	Subject    string
	Log        *slog.Logger
}

type handler struct {
	deps Deps
}

func Handler(deps Deps) http.Handler {
	if deps.Log == nil {
		deps.Log = slog.Default()
	}
	return &handler{deps: deps}
}

func (h *handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		h.form(w, r)
	case http.MethodPost:
		h.submit(w, r)
	default:
		httperr.Write(w, http.StatusMethodNotAllowed, "invalid_request", "method not allowed")
	}
}

func (h *handler) form(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get(queryParam)
	if id == "" {
		httperr.Write(w, http.StatusBadRequest, "invalid_request", "authRequestID is required")
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := formTemplate.Execute(w, id); err != nil {
		httperr.Write(w, http.StatusInternalServerError, "server_error", "login form render failed")
	}
}

func (h *handler) submit(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		httperr.Write(w, http.StatusBadRequest, "invalid_request", "malformed form")
		return
	}
	id := r.Form.Get(queryParam)
	if id == "" {
		httperr.Write(w, http.StatusBadRequest, "invalid_request", "authRequestID is required")
		return
	}
	tenant, ok := issuer.TenantFromContext(r.Context())
	if !ok {
		httperr.Write(w, http.StatusBadRequest, "invalid_request", "no tenant in context")
		return
	}
	now := time.Now().UTC()
	if err := h.deps.Authorizer.SetAuthRequestAuthorized(r.Context(), tenant, id, h.deps.Subject, []string{amrPassword}, "", now); err != nil {
		h.deps.Log.InfoContext(r.Context(), "authn: login stub could not authorize request",
			slog.String("auth_request_id", id), slog.Any("error", err))
		httperr.Write(w, http.StatusBadRequest, "invalid_request", "unknown or expired auth request")
		return
	}
	http.Redirect(w, r, h.deps.Callback(r.Context(), id), http.StatusFound)
}

var formTemplate = template.Must(template.New("login").Parse(`<!doctype html>
<html lang="en"><head><meta charset="utf-8"><title>Sign in</title></head>
<body><h1>Sign in</h1>
<form method="post">
<input type="hidden" name="` + queryParam + `" value="{{.}}">
<button type="submit">Continue as stub user</button>
</form></body></html>
`))
