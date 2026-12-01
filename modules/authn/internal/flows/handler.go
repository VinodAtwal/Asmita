package flows

import (
	"net/http"
	"strings"

	"github.com/VinodAtwal/Asmita/modules/authn/internal/httperr"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/ratelimit"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/session"
)

const (
	amrPassword = "pwd"
	amrOtp      = "otp"
	queryParam  = "authRequestID"

	// acrAAL1/acrAAL2 are the achieved-ACR constants published by finalize
	// (032d D10): computed from the ROW's achieved AAL, never from the
	// request's asked-for acr_values (016 §7.6a). One RP-visible vocabulary
	// shared with WebAuthn/SAML (034b §3.5, Q-B5=A — 032d R6 discharged).
	acrAAL1 = "urn:asmita:aal1" // password-only (1.3.6.1.5.5.7.1.1 not yet reached)
	acrAAL2 = "urn:asmita:aal2" // MFA achieved (passkey or TOTP)
)

type handler struct {
	deps Deps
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
	if deps.ReauthLimiter == nil {
		deps.ReauthLimiter = ratelimit.NewRateLimiter(loginRateLimit, loginRateWindow)
	}
	if deps.RegisterLimiter == nil {
		deps.RegisterLimiter = ratelimit.NewRateLimiter(registerRateLimit, registerRateWindow)
	}
	if deps.RecoveryRequestLimiter == nil {
		deps.RecoveryRequestLimiter = ratelimit.NewRateLimiter(recoveryRequestRateLimit, recoveryRequestRateWindow)
	}
	if deps.RecoveryConfirmLimiter == nil {
		deps.RecoveryConfirmLimiter = ratelimit.NewRateLimiter(recoveryConfirmRateLimit, recoveryConfirmRateWindow)
	}

	// Templates are libs/ui's page set (032ed §10): flows no longer owns any
	// template of its own, so there is nothing to parse here.
	return &handler{deps: deps}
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
	case strings.HasSuffix(path, "/register/profile") || path == "/register/profile":
		h.handleProfile(w, r)
	case strings.HasSuffix(path, "/register/passkey") || path == "/register/passkey":
		h.handlePasskey(w, r)
	case strings.HasSuffix(path, "/mfa") || path == "/mfa":
		h.handleMFA(w, r)
	case strings.HasSuffix(path, "/login") || path == "/login":
		h.handleLogin(w, r)
	case strings.HasSuffix(path, "/register") || path == "/register":
		h.handleRegister(w, r)
	case strings.HasSuffix(path, "/consent") || path == "/consent":
		h.handleConsent(w, r)
	case strings.HasSuffix(path, "/recover/confirm") || path == "/recover/confirm":
		h.handleConfirm(w, r)
	case strings.HasSuffix(path, "/recover/revoke") || path == "/recover/revoke":
		h.handleRevoke(w, r)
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

// handleRegister dispatches A6 (021b §A6 / 032ea §6.1). The two new routes
// above it — /register/profile and /register/passkey — are separate cases so
// they never fall through to /register's suffix match.
func (h *handler) handleRegister(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		h.registerGET(w, r)
	case http.MethodPost:
		h.registerPOST(w, r)
	default:
		httperr.Write(w, http.StatusMethodNotAllowed, "invalid_request", "method not allowed")
	}
}

// handleProfile dispatches A7. It lives in register.go beside its handlers.
func (h *handler) handleProfile(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		h.profileGET(w, r)
	case http.MethodPost:
		h.profilePOST(w, r)
	default:
		httperr.Write(w, http.StatusMethodNotAllowed, "invalid_request", "method not allowed")
	}
}

// handlePasskey dispatches A8 (register_passkey.go).
func (h *handler) handlePasskey(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		h.passkeyGET(w, r)
	case http.MethodPost:
		h.passkeyPOST(w, r)
	default:
		httperr.Write(w, http.StatusMethodNotAllowed, "invalid_request", "method not allowed")
	}
}

// handleError answers with an explicit status (R9): an error document is never
// a 200 OK — 401 for login_required, 400 for every other (or absent) error. It
// renders through the same buffered helper as terminalError, but never with an
// exit link (032c §5.7 + §8 Q7 #4): an engine-side error has no safe place to
// return to, and any authRequestID in the query is untrusted here. code/desc
// come from the query (the engine's redirect), never reflected into another
// surface.
// handleError (A15/A16) lives in errorpage.go.

// handleAccount (D22) lives in account.go: the session gate, the /account
// dispatch, the landing and the A14 logout tree.

func (h *handler) deviceInput(r *http.Request) session.SessionInput {
	return session.DeviceInputFrom(r, h.deps.TrustedProxyCIDRs, h.deps.Location)
}
