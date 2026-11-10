package webauthn

import (
	"context"
	"encoding/json"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/VinodAtwal/Asmita/libs/tenancy"
	"github.com/VinodAtwal/Asmita/libs/tenantconfig"
	"github.com/VinodAtwal/Asmita/modules/authn/contract"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/httperr"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/issuer"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/session"
)

// Authorizer is the session-completion seam (026c §7.3 step 5): it is exactly the
// loginstub.Authorizer interface (SetAuthRequestAuthorized), so a passkey login
// lands on the same hardened M2.2 session path as the password login. The
// implementation (opstorage.Storage) is injected; the engine type never appears
// here.
type Authorizer interface {
	SetAuthRequestAuthorized(ctx context.Context, tenant tenancy.Tenant, id, subject string, amr []string, acr string, aal int, authTime time.Time, device session.SessionInput) (session.Session, error)
}

// SessionResolver supplies the *already-verified* self-service session context
// for enrolment/removal (026c §8.1 #1). Production wires SessionsFrom over the
// shared cookie resolver (033 D5); the handler reads the subject and auth time
// ONLY from this result, never from request input (STRUCTURE rule 4).
type SessionResolver interface {
	// Resolve returns the caller's verified session subject and the instant the
	// session last authenticated (the recent-auth instant). ok=false means "no
	// authenticated session" ⇒ the caller must re-authenticate.
	Resolve(ctx context.Context, r *http.Request) (subject string, authTime time.Time, ok bool)
}

// DenyAllSessions is the fail-closed SessionResolver used when none is wired
// (the constructor default): enrolment/removal always answer 401 reauth_required.
type DenyAllSessions struct{}

func (DenyAllSessions) Resolve(context.Context, *http.Request) (string, time.Time, bool) {
	return "", time.Time{}, false
}

// sessionsFrom adapts the shared session.Resolver to webauthn's narrow seam
// (033 D5): subject + auth_time for the recent-auth window (026c §7.2).
type sessionsFrom struct{ core *session.Resolver }

// SessionsFrom wires the production cookie resolver into the webauthn surface.
func SessionsFrom(core *session.Resolver) SessionResolver { return sessionsFrom{core: core} }

func (a sessionsFrom) Resolve(ctx context.Context, r *http.Request) (string, time.Time, bool) {
	sess, err := a.core.Resolve(r) // r.Context() carries the seeded tenant (mount)
	if err != nil || sess == nil {
		return "", time.Time{}, false
	}
	return sess.Subject, sess.AuthTime, true
}

// AuthRequestChecker is the narrow seam that binds a login ceremony to a live
// pending authorization request without the ceremony flow knowing the
// auth-request store (026c §8.1 #4). The implementation (opstorage) is injected;
// the engine type never appears here, so a future store/flow swaps it without
// touching ceremony code.
type AuthRequestChecker interface {
	// IsPending reports whether id is a live (unexpired, unfinished) pending
	// request for the tenant.
	IsPending(ctx context.Context, tenant tenancy.Tenant, id string) (bool, error)
}

// DenyAllRequests is the fail-closed AuthRequestChecker used when none is wired:
// no ceremony can bind, so login/begin answers 400 (deny-closed).
type DenyAllRequests struct{}

func (DenyAllRequests) IsPending(context.Context, tenancy.Tenant, string) (bool, error) {
	return false, nil
}

// Deps are the handler's collaborators (026c §7.2).
type Deps struct {
	Deriver    *Deriver
	Manager    *Manager
	Store      *PasskeyStore
	Authorizer Authorizer
	Sessions   SessionResolver
	Requests   AuthRequestChecker

	// Effective is the resolved tenant config on the request context (D4-A).
	Effective func(ctx context.Context) (tenantconfig.Effective, bool)
	// Callback builds the post-login redirect (same as loginstub).
	Callback func(ctx context.Context, requestID string) string
	Log      *slog.Logger

	// Location resolves the approximate login location (nil ⇒ none).
	Location          contract.LocationResolver
	TrustedProxyCIDRs []*net.IPNet

	// Insecure is the AUTHN_INSECURE flag (033 D1/D21): cookie Secure = !Insecure.
	Insecure bool
}

// Handler serves the WebAuthn factor endpoints. It is mounted by authn.OPRoutes
// under /webauthn/* (subdomain mode); path mode wires no handler (deny-closed).
type Handler struct {
	deps Deps
}

// NewHandler builds the handler, filling deny-closed defaults.
func NewHandler(d Deps) *Handler {
	if d.Log == nil {
		d.Log = slog.Default()
	}
	if d.Sessions == nil {
		d.Sessions = DenyAllSessions{}
	}
	if d.Requests == nil {
		d.Requests = DenyAllRequests{}
	}
	if d.Manager == nil {
		d.Manager = NewManager()
	}
	return &Handler{deps: d}
}

// ServeHTTP routes the factor endpoints (026c §7.2). Tenant + slug come from the
// issuer context seeded by mount.Handler.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path
	if i := strings.Index(path, "/webauthn/"); i >= 0 {
		path = path[i:]
	}
	// credentials list/remove: /webauthn/credentials[/{id}]
	if path == "/webauthn/credentials" {
		if r.Method != http.MethodGet {
			httperr.Write(w, http.StatusMethodNotAllowed, "invalid_request", "method not allowed")
			return
		}
		h.listCredentials(w, r)
		return
	}
	if id, ok := strings.CutPrefix(path, "/webauthn/credentials/"); ok && id != "" {
		if r.Method != http.MethodDelete {
			httperr.Write(w, http.StatusMethodNotAllowed, "invalid_request", "method not allowed")
			return
		}
		h.removeCredential(w, r, id)
		return
	}
	if r.Method != http.MethodPost {
		httperr.Write(w, http.StatusMethodNotAllowed, "invalid_request", "method not allowed")
		return
	}
	switch path {
	case "/webauthn/registration/begin":
		h.registrationBegin(w, r)
	case "/webauthn/registration/finish":
		h.registrationFinish(w, r)
	case "/webauthn/login/begin":
		h.loginBegin(w, r)
	case "/webauthn/login/finish":
		h.loginFinish(w, r)
	default:
		http.NotFound(w, r)
	}
}

// scope resolves the tenant scope + policy for the request, deny-closed. It
// returns false (after writing the response) when the deployment or tenant cannot
// serve passkeys.
func (h *Handler) scope(w http.ResponseWriter, r *http.Request) (Scope, PasskeyPolicy, bool) {
	slug := issuer.SlugFromContext(r.Context())
	if slug == "" {
		http.NotFound(w, r)
		return Scope{}, PasskeyPolicy{}, false
	}
	sc, err := h.deps.Deriver.Derive(slug)
	if err != nil {
		// Deny-closed: disabled deployments and unknown tenants are indistinguishable.
		http.NotFound(w, r)
		return Scope{}, PasskeyPolicy{}, false
	}
	eff := h.effective(r.Context())
	pol := FromEffective(eff)
	if !pol.Enabled {
		http.NotFound(w, r)
		return Scope{}, PasskeyPolicy{}, false
	}
	return sc, pol, true
}

func (h *Handler) effective(ctx context.Context) tenantconfig.Effective {
	if h.deps.Effective != nil {
		if eff, ok := h.deps.Effective(ctx); ok {
			return eff
		}
	}
	return tenantconfig.Effective{}
}

// sessionCtx resolves the self-service session (subject + recent-auth instant)
// and enforces the recent-auth window (026c §7.2, critic #10). It writes the
// deny-closed response and returns ok=false on failure.
func (h *Handler) sessionCtx(w http.ResponseWriter, r *http.Request, pol PasskeyPolicy) (subject string, ok bool) {
	subject, authTime, ok := h.deps.Sessions.Resolve(r.Context(), r)
	if !ok || subject == "" {
		httperr.Write(w, http.StatusUnauthorized, "reauth_required", "an authenticated session is required")
		return "", false
	}
	if pol.RecentAuthWindow > 0 && time.Since(authTime) > pol.RecentAuthWindow {
		httperr.Write(w, http.StatusUnauthorized, "reauth_required", "recent authentication required")
		return "", false
	}
	return subject, true
}

// writeJSON emits a JSON body with the no-store cache directive.
func (h *Handler) writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	if v != nil {
		_ = json.NewEncoder(w).Encode(v)
	}
}

// decodeBody decodes a JSON request body into v (bounded).
func decodeBody(r *http.Request, v any) error {
	dec := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 1<<20))
	return dec.Decode(v)
}

// deviceInput builds the session device context from the finish request (shared
// with the password login stub via session.DeviceInputFrom).
func (h *Handler) deviceInput(r *http.Request) session.SessionInput {
	return session.DeviceInputFrom(r, h.deps.TrustedProxyCIDRs, h.deps.Location)
}
