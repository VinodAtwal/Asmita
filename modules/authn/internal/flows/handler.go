package flows

import (
	"embed"
	"html/template"
	"net/http"
	"strings"
	"time"

	"github.com/VinodAtwal/Asmita/modules/authn/internal/httperr"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/issuer"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/session"
)

//go:embed templates/*.html
var templatesFS embed.FS

const (
	amrPassword = "pwd"
	queryParam  = "authRequestID"
)

const stubAAL = 1

type handler struct {
	deps Deps
	tmpl *template.Template
}

func Handler(deps Deps) http.Handler {
	if deps.StepUp == nil {
		deps.StepUp = DefaultStepUpChecker{}
	}
	if deps.Sessions == nil {
		deps.Sessions = DenyAllSessions{}
	}

	// Load templates
	tmpl := template.Must(template.New("").ParseFS(templatesFS, "templates/*.html"))

	return &handler{deps: deps, tmpl: tmpl}
}

func (h *handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// Route based on path
	path := r.URL.Path

	// Account center routes (session required)
	if strings.HasPrefix(path, "/account") {
		h.handleAccount(w, r)
		return
	}

	// SAML surface (D031): /saml/metadata, /saml/login, /saml/acs. Checked
	// before the suffix routing below, which would match /saml/login as
	// /login.
	if path == samlPrefix || strings.HasPrefix(path, samlPrefix+"/") {
		h.serveSAML(w, r)
		return
	}

	switch {
	case strings.HasSuffix(path, "/login") || path == "/login":
		h.handleLogin(w, r)
	case strings.HasSuffix(path, "/register") || path == "/register":
		h.handleRegister(w, r)
	case strings.HasSuffix(path, "/consent") || path == "/consent":
		h.handleConsent(w, r)
	case strings.HasSuffix(path, "/recover") || path == "/recover":
		h.handleRecover(w, r)
	case strings.HasSuffix(path, "/reauth") || path == "/reauth":
		h.handleReauth(w, r)
	case strings.HasSuffix(path, "/logout") || path == "/logout":
		h.handleLogout(w, r)
	case strings.HasSuffix(path, "/error") || path == "/error":
		h.handleError(w, r)
	default:
		// Fall through to login for unknown auth paths
		h.handleLogin(w, r)
	}
}

func (h *handler) handleLogin(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		h.loginForm(w, r)
	case http.MethodPost:
		h.loginSubmit(w, r)
	default:
		httperr.Write(w, http.StatusMethodNotAllowed, "invalid_request", "method not allowed")
	}
}

func (h *handler) loginForm(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get(queryParam)
	if id == "" {
		httperr.Write(w, http.StatusBadRequest, "invalid_request", "authRequestID is required")
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := h.tmpl.ExecuteTemplate(w, "login.html", map[string]interface{}{
		"AuthRequestID": id,
		"Tenant":        r.Context().Value("tenant"),
	}); err != nil {
		h.deps.Log.ErrorContext(r.Context(), "flows: login form render failed", "error", err)
		httperr.Write(w, http.StatusInternalServerError, "server_error", "login form render failed")
	}
}

func (h *handler) loginSubmit(w http.ResponseWriter, r *http.Request) {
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
	device := h.deviceInput(r)
	if h.deps.Authorizer == nil {
		httperr.Write(w, http.StatusInternalServerError, "server_error", "authorizer not configured")
		return
	}
	// TODO: integrate with real credential validation
	if err := h.deps.Authorizer.SetAuthRequestAuthorized(r.Context(), tenant, id, h.deps.Subject, []string{amrPassword}, "", stubAAL, now, device); err != nil {
		h.deps.Log.ErrorContext(r.Context(), "flows: login could not authorize request",
			"auth_request_id", id, "error", err)
		httperr.Write(w, http.StatusBadRequest, "invalid_request", "unknown or expired auth request")
		return
	}
	if h.deps.Callback != nil {
		http.Redirect(w, r, h.deps.Callback(r.Context(), id), http.StatusFound)
		return
	}
	http.Redirect(w, r, "/", http.StatusFound)
}

func (h *handler) handleRegister(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		h.registerForm(w, r)
	case http.MethodPost:
		h.registerSubmit(w, r)
	default:
		httperr.Write(w, http.StatusMethodNotAllowed, "invalid_request", "method not allowed")
	}
}

func (h *handler) registerForm(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get(queryParam)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")

	// Load attribute schema if available
	var schema map[string]interface{}
	if h.deps.AttrSchema != nil {
		tenant, ok := issuer.TenantFromContext(r.Context())
		if ok {
			if schemaBytes, err := h.deps.AttrSchema.GetActiveSchema(r.Context(), tenant.ID); err == nil && schemaBytes != nil {
				// TODO: parse schema for form rendering
				_ = schemaBytes
			}
		}
	}

	if err := h.tmpl.ExecuteTemplate(w, "register.html", map[string]interface{}{
		"AuthRequestID": id,
		"Schema":        schema,
		"Tenant":        r.Context().Value("tenant"),
	}); err != nil {
		h.deps.Log.ErrorContext(r.Context(), "flows: register form render failed", "error", err)
		httperr.Write(w, http.StatusInternalServerError, "server_error", "register form render failed")
	}
}

func (h *handler) registerSubmit(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		httperr.Write(w, http.StatusBadRequest, "invalid_request", "malformed form")
		return
	}
	// Server-side validation only for attributes (A7)
	// TODO: validate against attribute schema
	httperr.Write(w, http.StatusNotImplemented, "not_implemented", "registration flow in progress")
}

func (h *handler) handleConsent(w http.ResponseWriter, r *http.Request) {
	httperr.Write(w, http.StatusNotImplemented, "not_implemented", "consent flow in progress")
}

func (h *handler) handleRecover(w http.ResponseWriter, r *http.Request) {
	httperr.Write(w, http.StatusNotImplemented, "not_implemented", "recovery flow in progress")
}

func (h *handler) handleReauth(w http.ResponseWriter, r *http.Request) {
	httperr.Write(w, http.StatusNotImplemented, "not_implemented", "step-up reauth in progress")
}

func (h *handler) handleLogout(w http.ResponseWriter, r *http.Request) {
	httperr.Write(w, http.StatusNotImplemented, "not_implemented", "logout flow in progress")
}

func (h *handler) handleError(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := h.tmpl.ExecuteTemplate(w, "error.html", map[string]interface{}{
		"Error":       r.URL.Query().Get("error"),
		"Description": r.URL.Query().Get("error_description"),
	}); err != nil {
		http.Error(w, "error", http.StatusInternalServerError)
	}
}

func (h *handler) handleAccount(w http.ResponseWriter, r *http.Request) {
	sess, err := h.deps.Sessions.Resolve(r)
	if err != nil || sess == nil {
		http.Redirect(w, r, "/login?next="+r.URL.Path, http.StatusFound)
		return
	}
	httperr.Write(w, http.StatusNotImplemented, "not_implemented", "account center in progress")
}

func (h *handler) deviceInput(r *http.Request) session.SessionInput {
	return session.DeviceInputFrom(r, h.deps.TrustedProxyCIDRs, h.deps.Location)
}
