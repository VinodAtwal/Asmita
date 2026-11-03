package flows

import (
	"embed"
	"html/template"
	"net/http"
	"strings"

	"github.com/VinodAtwal/Asmita/modules/authn/internal/httperr"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/issuer"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/ratelimit"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/session"
)

//go:embed templates/*.html
var templatesFS embed.FS

const (
	amrPassword = "pwd"
	amrOtp      = "otp"
	queryParam  = "authRequestID"

	// acrPassword/acrMFA are the achieved-ACR constants published by
	// finalize (032d D10): computed from the ROW's achieved AAL, never from
	// the request's asked-for acr_values (016 §7.6a).
	acrPassword = "urn:asmita:acr:pwd"
	acrMFA      = "urn:asmita:acr:mfa"
)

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
	if deps.LoginLimiter == nil {
		deps.LoginLimiter = ratelimit.NewRateLimiter(loginRateLimit, loginRateWindow)
	}
	if deps.MFALimiter == nil {
		deps.MFALimiter = ratelimit.NewRateLimiter(mfaRateLimit, mfaRateWindow)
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
	// Suffix order is load-bearing (032d §5.11): /register/mfa also
	// suffix-matches /mfa, so the two enrol routes come first.
	case strings.HasSuffix(path, "/register/mfa") || path == "/register/mfa":
		h.handleEnrolTOTP(w, r)
	case strings.HasSuffix(path, "/register/backup-codes") || path == "/register/backup-codes":
		h.handleEnrolCodes(w, r)
	case strings.HasSuffix(path, "/mfa") || path == "/mfa":
		h.handleMFA(w, r)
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
		h.loginGET(w, r)
	case http.MethodPost:
		h.loginPOST(w, r)
	default:
		httperr.Write(w, http.StatusMethodNotAllowed, "invalid_request", "method not allowed")
	}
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

func (h *handler) handleRecover(w http.ResponseWriter, r *http.Request) {
	// D14: the recovery link is a real page with an exit, not a JSON dead end.
	h.terminalError(w, r, http.StatusNotImplemented, "recovery_unavailable",
		"Password recovery is not available yet — contact your administrator.")
}

func (h *handler) handleReauth(w http.ResponseWriter, r *http.Request) {
	httperr.Write(w, http.StatusNotImplemented, "not_implemented", "step-up reauth in progress")
}

func (h *handler) handleLogout(w http.ResponseWriter, r *http.Request) {
	httperr.Write(w, http.StatusNotImplemented, "not_implemented", "logout flow in progress")
}

// handleError answers with an explicit status (R9): an error document is never
// a 200 OK — 401 for login_required, 400 for every other (or absent) error. It
// renders through the same buffered helper as terminalError, but never with an
// exit link (032c §5.7 + §8 Q7 #4): an engine-side error has no safe place to
// return to, and any authRequestID in the query is untrusted here. code/desc
// come from the query (the engine's redirect), never reflected into another
// surface.
func (h *handler) handleError(w http.ResponseWriter, r *http.Request) {
	code := r.URL.Query().Get("error")
	desc := r.URL.Query().Get("error_description")
	status := http.StatusBadRequest
	if code == "login_required" {
		status = http.StatusUnauthorized
	}
	h.terminalErrorNoExit(w, r, status, code, desc)
}

// handleAccount (D22): an unauthenticated visitor is sent to the error page —
// no next= survives anywhere in flows (open-redirect surface closed).
func (h *handler) handleAccount(w http.ResponseWriter, r *http.Request) {
	sess, err := h.deps.Sessions.Resolve(r)
	if err != nil || sess == nil {
		prefix := issuer.PathPrefixFromContext(r.Context())
		http.Redirect(w, r, prefix+"/error?error=login_required&error_description=Sign%20in%20first.", http.StatusFound)
		return
	}
	httperr.Write(w, http.StatusNotImplemented, "not_implemented", "account center in progress")
}

func (h *handler) deviceInput(r *http.Request) session.SessionInput {
	return session.DeviceInputFrom(r, h.deps.TrustedProxyCIDRs, h.deps.Location)
}
