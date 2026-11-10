package flows

import (
	"errors"
	"net/http"
	"net/url"
	"path"
	"strings"

	"github.com/VinodAtwal/Asmita/modules/authn/internal/httperr"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/issuer"
	directorycontract "github.com/VinodAtwal/Asmita/modules/directory/contract"
)

// handleReauth is POST /reauth — the A13-minimal step-up (033 D13/D14/D23).
// It replaces the 501 stub; the router already dispatches here. GET ⇒ 405.
func (h *handler) handleReauth(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		h.terminalError(w, r, http.StatusMethodNotAllowed, "invalid_request", "Method not allowed.")
		return
	}
	if !sameOrigin(r) {
		h.terminalError(w, r, http.StatusForbidden, "access_denied", "Request blocked.")
		return
	}
	sess, err := h.deps.Sessions.Resolve(r)
	if err != nil {
		h.deps.Log.ErrorContext(r.Context(), "flows: session resolve failed", "error", err)
		h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
		return
	}
	if sess == nil { // D22: error page, no exit
		prefix := issuer.PathPrefixFromContext(r.Context())
		http.Redirect(w, r, prefix+"/error?error=login_required&error_description=Sign%20in%20first.", http.StatusFound)
		return
	}
	// action/resume are validated BEFORE anything spends budget or verifies
	// (D13 ordering — I10): an unvalidated target is never a redirect target.
	action, resume := r.FormValue("action"), r.FormValue("resume")
	if stepUpTitles[action] == "" || !validResume(resume) {
		httperr.Write(w, http.StatusNotFound, "not_found", "Page not found.")
		return
	}
	tenant, _ := issuer.TenantFromContext(r.Context())
	if !h.reauthLimiterAllow(w, r, tenant.ID, sess.Subject) {
		return
	}
	if h.deps.Credentials == nil { // D32: nil seam ⇒ deny, never "verified"
		h.deps.Log.ErrorContext(r.Context(), "flows: reauth without credential seam")
		h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
		return
	}
	// D23/O15-A: verify by the KNOWN subject — never resolve an identifier here.
	err = h.deps.Credentials.VerifyPasswordForSubject(r.Context(), tenant.ID, sess.Subject, r.FormValue("password"))
	switch {
	case err == nil:
	case errors.Is(err, directorycontract.ErrInvalidCredentials):
		// uniform failure (S1a): PRG back with reauth_error=1 — NEVER
		// distinguish wrong-password / no-credential / inactive (D32, P2).
		h.renderStepUpError(w, r, action, resume)
		return
	default:
		// Directory outage (D27 posture): NEVER folded into
		// invalid_credentials — log + 500.
		h.deps.Log.ErrorContext(r.Context(), "flows: reauth verification failed", "error", err)
		h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
		return
	}
	if err := h.deps.Sessions.Reauthenticate(r.Context(), sess.ID, action); err != nil {
		h.deps.Log.ErrorContext(r.Context(), "flows: reauth session bump failed", "error", err)
		h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
		return
	}
	http.Redirect(w, r, publicPath(r, resume, "stepup=done"), http.StatusSeeOther)
}

// renderStepUpError redirects back to the interrupted page with the modal
// re-openable and a fixed generic alert (D14's failure path — PRG, never a
// rendered error on the POST). Invalid action/resume ⇒ 404 (the same gate as
// the main path — an unvalidated target is never a redirect target).
func (h *handler) renderStepUpError(w http.ResponseWriter, r *http.Request, action, resume string) {
	if stepUpTitles[action] == "" || !validResume(resume) {
		httperr.Write(w, http.StatusNotFound, "not_found", "Page not found.")
		return
	}
	http.Redirect(w, r, publicPath(r, resume, "stepup="+url.QueryEscape(action)+"&reauth_error=1"), http.StatusSeeOther)
}

// validResume: tenant-relative account path only — no scheme, no host, no
// backslash, no "..", must be "/account" or "/account/…" (033 D15).
func validResume(p string) bool {
	if p != "/account" && !strings.HasPrefix(p, "/account/") {
		return false
	}
	u, err := url.Parse(p)
	if err != nil || u.Scheme != "" || u.Host != "" || strings.Contains(p, `\`) {
		return false
	}
	return path.Clean(p) == p
}

// reauthLimiterAllow answers 429 directly when the subject's window is spent
// (033 D13): key = tenant‖subject on the dedicated ReauthLimiter instance —
// login's identifier budgets are untouched by construction.
func (h *handler) reauthLimiterAllow(w http.ResponseWriter, r *http.Request, tenantID, subject string) bool {
	if h.deps.ReauthLimiter.Allow(reauthKey(tenantID, subject)) {
		return true
	}
	w.Header().Set("Retry-After", loginRetryAfter)
	h.terminalError(w, r, http.StatusTooManyRequests, "slow_down",
		"Too many attempts. Please wait a few minutes and try again.")
	return false
}

// reauthKey is the step-up rate-limit key: tenant ‖ subject — both
// server-derived, never request input. The dedicated ReauthLimiter instance
// owns this key space, so no marker is needed (033 D13).
func reauthKey(tenantID, subject string) string {
	return tenantID + "|" + subject
}
