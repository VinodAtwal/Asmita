package flows

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/VinodAtwal/Asmita/libs/ui"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/httperr"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/issuer"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/recovery"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/session"
	directorycontract "github.com/VinodAtwal/Asmita/modules/directory/contract"
)

const (
	// recoveryRequestRateLimit/recoveryRequestRateWindow bound A11 per
	// tenant‖email (032eb §7.1) — its own instance, so a recovery burst cannot
	// exhaust the sign-in budget (and vice versa).
	recoveryRequestRateLimit  = 10
	recoveryRequestRateWindow = 5 * time.Minute

	// recoveryConfirmRateLimit/recoveryConfirmRateWindow bound A12 per
	// tenant‖client-IP: the code space is 40 bits, and the limiter is what makes
	// guessing it pointless (032eb §6.2).
	recoveryConfirmRateLimit  = 10
	recoveryConfirmRateWindow = 5 * time.Minute

	recoverySummaryHeading  = "We couldn't send a reset link"
	recoveryConfirmHeading  = "We couldn't set your new password"
	recoveryThrottle        = "Too many attempts. Try again in a few minutes."
	recoveryUniformCopy     = "If an account exists for that email, we've sent a reset link. Check your inbox."
	recoveryCodeInvalidCopy = "This link has expired or was already used. Request a new one."
	recoveryBadEmailCopy    = "Enter a valid email address."
	recoveryMismatchCopy    = "passwords do not match"
	recoveryEmptyCopy       = "must not be empty"
	recoveryShortCopy       = "must be at least 15 characters"
	recoveryPasswordHint    = "Minimum 15 characters. No other rules."

	// recoveryMinPassword is the fast-fail floor only: tenants.password_policy
	// stays authoritative inside SetPasswordTx (032eb §7.3).
	recoveryMinPassword = 15
)

// recoveryFloor is E14/A's fixed 750 ms minimum for BOTH A11 branches. It is a
// var, not a const, only so U10 can shrink it — no env row exists (§9 Q1 A).
var recoveryFloor = 750 * time.Millisecond

// handleRecover dispatches A11 (021c §A11 / 032eb §7.2).
func (h *handler) handleRecover(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		h.recoverGET(w, r)
	case http.MethodPost:
		h.recoverPOST(w, r)
	default:
		httperr.Write(w, http.StatusMethodNotAllowed, "invalid_request", "method not allowed")
	}
}

// handleConfirm dispatches A12 (021c §A12 / 032eb §7.3).
func (h *handler) handleConfirm(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		h.confirmGET(w, r)
	case http.MethodPost:
		h.confirmPOST(w, r)
	default:
		httperr.Write(w, http.StatusMethodNotAllowed, "invalid_request", "method not allowed")
	}
}

// handleRevoke dispatches the post-reset containment (E15/A). It is POST-only:
// a GET must never mutate (032c D25).
func (h *handler) handleRevoke(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		httperr.Write(w, http.StatusMethodNotAllowed, "invalid_request", "method not allowed")
		return
	}
	h.revokePOST(w, r)
}

// recoveryReady reports whether the recovery surface is wired. Nil seams fail
// closed with a terminal 500 — never a form that cannot work, never a reset
// that did not happen.
func (h *handler) recoveryReady(w http.ResponseWriter, r *http.Request) bool {
	if h.deps.Recovery == nil || h.deps.RecoverURL == nil ||
		h.deps.RecoveryRequestLimiter == nil || h.deps.RecoveryConfirmLimiter == nil {
		h.deps.Log.ErrorContext(r.Context(), "flows: recovery seam not wired (deny-closed)")
		h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
		return false
	}
	return true
}

func (h *handler) recoverGET(w http.ResponseWriter, r *http.Request) {
	if !h.recoveryReady(w, r) {
		return
	}
	h.renderRecover(w, r, http.StatusOK, a11Values{}, nil, false, ui.Alert{})
}

// a11Values is the A11 form state carried across a re-render.
type a11Values struct{ email string }

// recoverPOST is A11. The response is structurally uniform: both branches pay
// the same floor and render the same copy (D-E6, 021c A11) — an unknown
// address, a dropped transport and a delivered code are indistinguishable.
func (h *handler) recoverPOST(w http.ResponseWriter, r *http.Request) {
	if !h.recoveryReady(w, r) {
		return
	}
	if !sameOrigin(r) {
		h.terminalError(w, r, http.StatusForbidden, "invalid_request", "Request blocked.")
		return
	}
	_ = r.ParseForm()
	t, ok := issuer.TenantFromContext(r.Context())
	if !ok {
		h.deps.Log.ErrorContext(r.Context(), "flows: tenant missing from context")
		h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
		return
	}
	v := a11Values{email: strings.TrimSpace(r.PostFormValue("email"))}

	if !h.deps.RecoveryRequestLimiter.Allow(loginKey(t.ID, v.email)) {
		h.renderRecover(w, r, http.StatusTooManyRequests, v, nil, false,
			ui.Alert{Variant: "danger", Body: recoveryThrottle})
		// 034b §3.1 F7 (Q-B3=A): the throttle audit lands AFTER the response
		// stands — a write failure is logged, never promoted (R7-1).
		if err := h.deps.Recovery.RecordRateLimited(r.Context(), t, v.email); err != nil {
			h.deps.Log.ErrorContext(r.Context(), "flows: recovery throttle audit write failed", "error", err)
		}
		return
	}
	if !validEmailAddress(v.email) {
		h.renderRecover(w, r, http.StatusUnprocessableEntity, v,
			[]ui.FieldError{{ID: "email", Message: recoveryBadEmailCopy}}, false, ui.Alert{})
		return
	}

	start := time.Now()
	confirmURL := h.deps.RecoverURL(r.Context())
	if confirmURL == "" {
		// No issuer-derived link ⇒ no mail that could work. Fail closed rather
		// than send a link the recipient cannot follow.
		h.deps.Log.ErrorContext(r.Context(), "flows: recovery URL unavailable (deny-closed)")
		h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
		return
	}
	err := h.deps.Recovery.Request(r.Context(), t, v.email, confirmURL, func() {
		equalizeFloor(start, recoveryFloor)
	})
	if err != nil {
		h.deps.Log.ErrorContext(r.Context(), "flows: recovery request failed", "error", err)
		h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
		return
	}
	h.renderRecover(w, r, http.StatusOK, v, nil, true, ui.Alert{})
}

// renderRecover renders A11 (200 form, 422 field error, 429 throttle, or the
// uniform Sent state).
func (h *handler) renderRecover(w http.ResponseWriter, r *http.Request, status int, v a11Values,
	errs []ui.FieldError, sent bool, alert ui.Alert) {
	emailErr := fieldMessage(errs, "email")
	emailBody, err := ui.RenderPartial("a-input", ui.Input{
		ID: "email", Name: "email", Type: "email", Value: v.email,
		Autocomplete: "email", Required: true, Error: emailErr, Invalid: emailErr != "",
	})
	if err != nil {
		h.renderFail(w, r, "a-input", err)
		return
	}
	page := ui.RecoverPage{
		Action:     publicPath(r, "/recover", ""),
		EmailField: ui.Field{ID: "email", Label: "Email", Required: true, Body: emailBody},
		Submit:     ui.Button{Label: "Send reset link", Variant: "primary", Type: "submit"},
		Summary:    ui.FormSummary{Heading: recoverySummaryHeading, Errors: errs},
		Alert:      alert,
		Sent:       sent,
		SentAlert:  ui.Alert{Variant: "success", Body: recoveryUniformCopy},
	}
	if err := h.pageStatus(w, r, status, "recover", "Reset your password", page); err != nil {
		h.renderFail(w, r, "recover", err)
	}
}

// a12Values is the A12 form state carried across a re-render.
type a12Values struct {
	code     string
	password string
	confirm  string
}

// confirmGET is A12's form. It pre-fills the code from the link and forbids
// referrer leakage of that query (021c A12 V5 / attack 9).
func (h *handler) confirmGET(w http.ResponseWriter, r *http.Request) {
	if !h.recoveryReady(w, r) {
		return
	}
	w.Header().Set("Referrer-Policy", "no-referrer")
	v := a12Values{code: displayRecoveryCode(r.URL.Query().Get("code"))}
	h.renderConfirm(w, r, http.StatusOK, v, nil)
}

// confirmPOST is A12. Field validation runs before the engine so a mistyped
// confirmation never consumes the code.
func (h *handler) confirmPOST(w http.ResponseWriter, r *http.Request) {
	if !h.recoveryReady(w, r) {
		return
	}
	w.Header().Set("Referrer-Policy", "no-referrer")
	if !sameOrigin(r) {
		h.terminalError(w, r, http.StatusForbidden, "invalid_request", "Request blocked.")
		return
	}
	_ = r.ParseForm()
	t, ok := issuer.TenantFromContext(r.Context())
	if !ok {
		h.deps.Log.ErrorContext(r.Context(), "flows: tenant missing from context")
		h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
		return
	}
	v := a12Values{
		code:     displayRecoveryCode(r.PostFormValue("code")),
		password: r.PostFormValue("password"),
		confirm:  r.PostFormValue("confirm"),
	}
	// The throttle answers with the SAME expired/used summary: a distinct state
	// would be one more thing a prober could tell apart (032eb §7.3).
	if !h.deps.RecoveryConfirmLimiter.Allow(loginKey(t.ID, session.ClientIP(
		r.RemoteAddr, r.Header.Get("X-Forwarded-For"), h.deps.TrustedProxyCIDRs))) {
		h.renderCodeInvalid(w, r, v)
		return
	}

	var errs []ui.FieldError
	switch {
	case v.password == "":
		errs = append(errs, ui.FieldError{ID: "password", Message: recoveryEmptyCopy})
	case len(v.password) < recoveryMinPassword:
		errs = append(errs, ui.FieldError{ID: "password", Message: recoveryShortCopy})
	case v.password != v.confirm:
		errs = append(errs, ui.FieldError{ID: "confirm", Message: recoveryMismatchCopy})
	}
	if len(errs) > 0 {
		h.renderConfirm(w, r, http.StatusUnprocessableEntity, v, errs)
		return
	}

	subject, err := h.deps.Recovery.Consume(r.Context(), t, v.code, v.password)
	switch {
	case errors.Is(err, recovery.ErrCodeInvalid):
		h.renderCodeInvalid(w, r, v)
		return
	case err != nil:
		var fes directorycontract.FieldErrors
		if errors.As(err, &fes) {
			h.renderConfirm(w, r, http.StatusUnprocessableEntity, v, uiFieldErrors(fes))
			return
		}
		h.deps.Log.ErrorContext(r.Context(), "flows: recovery consume failed", "error", err)
		h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
		return
	}

	token, err := h.deps.Recovery.RevokeEnvelope(t, subject)
	if err != nil {
		// The password DID change; the containment offer is best-effort, so a
		// minting fault hides the button rather than failing the reset.
		h.deps.Log.ErrorContext(r.Context(), "flows: revoke envelope mint failed", "error", err)
		token = ""
	}
	h.renderDone(w, r, subject, token)
}

// renderConfirm renders A12 (200 form, 422 field error).
func (h *handler) renderConfirm(w http.ResponseWriter, r *http.Request, status int, v a12Values, errs []ui.FieldError) {
	codeErr := fieldMessage(errs, "code")
	pwErr := fieldMessage(errs, "password")
	confirmErr := fieldMessage(errs, "confirm")

	otpBody, err := ui.RenderPartial("a-otp", ui.OTP{
		ID: "code", Name: "code", Length: 9, Value: v.code,
		Pattern: "[A-Za-z0-9-]*", InputMode: "text", Label: "Recovery code",
	})
	if err != nil {
		h.renderFail(w, r, "a-otp", err)
		return
	}
	pwBody, err := ui.RenderPartial("a-password", ui.PasswordInput{
		ID: "password", Name: "password", Autocomplete: "new-password",
		Required: true, Error: pwErr, Invalid: pwErr != "",
	})
	if err != nil {
		h.renderFail(w, r, "a-password", err)
		return
	}
	confirmBody, err := ui.RenderPartial("a-input", ui.Input{
		ID: "confirm", Name: "confirm", Type: "password",
		Autocomplete: "new-password", Required: true,
		Error: confirmErr, Invalid: confirmErr != "",
	})
	if err != nil {
		h.renderFail(w, r, "a-input", err)
		return
	}

	page := ui.RecoverConfirmPage{
		Action:        publicPath(r, "/recover/confirm", ""),
		CodeField:     ui.Field{ID: "code", Label: "Recovery code", Required: true, Error: codeErr, Body: otpBody},
		PasswordField: ui.Field{ID: "password", Label: "New password", Required: true, Hint: recoveryPasswordHint, Body: pwBody},
		ConfirmField:  ui.Field{ID: "confirm", Label: "Confirm new password", Required: true, Body: confirmBody},
		Summary:       ui.FormSummary{Heading: recoveryConfirmHeading, Errors: errs},
		Submit:        ui.Button{Label: "Set new password", Variant: "primary", Type: "submit"},
		RequestNew:    ui.Link{Href: publicPath(r, "/recover", ""), Text: "Request a new link"},
	}
	if err := h.pageStatus(w, r, status, "recover-confirm", "Choose a new password", page); err != nil {
		h.renderFail(w, r, "recover-confirm", err)
	}
}

// renderCodeInvalid renders the ONE expired/used/invalid state: the same page,
// the same status and the same copy for all four inputs (032eb §7.3).
func (h *handler) renderCodeInvalid(w http.ResponseWriter, r *http.Request, v a12Values) {
	h.renderConfirm(w, r, http.StatusUnprocessableEntity, v,
		[]ui.FieldError{{ID: "code", Message: recoveryCodeInvalidCopy}})
}

// renderDone renders the post-reset success state (021c §A12): no session is
// created (no auto-login), so the containment offer carries its own envelope.
func (h *handler) renderDone(w http.ResponseWriter, r *http.Request, subject, token string) {
	page := ui.RecoverDonePage{
		Action:  publicPath(r, "/recover/revoke", ""),
		Subject: subject,
		Token:   token,
		Success: ui.Alert{Variant: "success", Title: "Password updated", Body: "Sign in with your new password."},
		Revoke:  ui.Button{Label: "Sign out other devices", Variant: "primary", Type: "submit"},
		NotNow:  ui.Button{Label: "Not now", Variant: "secondary", Href: publicPath(r, "/login", "recovered=1")},
	}
	if err := h.pageStatus(w, r, http.StatusOK, "recover-done", "Password updated", page); err != nil {
		h.renderFail(w, r, "recover-done", err)
	}
}

// revokePOST performs the post-reset containment. The envelope is the only
// authority: the page has no session (no auto-login), so a failed check is a
// 403 and the revoker is never called.
func (h *handler) revokePOST(w http.ResponseWriter, r *http.Request) {
	if !h.recoveryReady(w, r) {
		return
	}
	if !sameOrigin(r) {
		h.terminalError(w, r, http.StatusForbidden, "invalid_request", "Request blocked.")
		return
	}
	_ = r.ParseForm()
	t, ok := issuer.TenantFromContext(r.Context())
	if !ok {
		h.deps.Log.ErrorContext(r.Context(), "flows: tenant missing from context")
		h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
		return
	}
	subject := strings.TrimSpace(r.PostFormValue("subject"))
	if subject == "" || !h.deps.Recovery.CheckRevokeEnvelope(t, subject, r.PostFormValue("token")) {
		h.terminalError(w, r, http.StatusForbidden, "invalid_request", invalidOrExpired)
		return
	}
	if err := h.deps.Recovery.Revoke(r.Context(), t, subject); err != nil {
		h.deps.Log.ErrorContext(r.Context(), "flows: recovery revoke failed", "error", err)
		h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
		return
	}
	http.Redirect(w, r, publicPath(r, "/login", "recovered=1"), http.StatusSeeOther)
}

// displayRecoveryCode normalises a pasted/typed code for the field, grouping
// the 8 characters 4-4 to match the mail. The engine re-normalises on consume,
// so this is presentation only.
func displayRecoveryCode(s string) string {
	raw := recovery.CanonicalCode(s)
	if len(raw) == 8 {
		return raw[:4] + "-" + raw[4:]
	}
	return raw
}

// validEmailAddress is A11's shape gate. It is deliberately loose: the
// directory's normaliser is the authority on what a valid identifier is, and a
// rejection here must never differ from "unknown address" in any way that
// leaks (a malformed address simply cannot be a user's).
func validEmailAddress(s string) bool {
	if s == "" || len(s) > 254 || hasControlChar(s) || strings.ContainsAny(s, " \t") {
		return false
	}
	at := strings.IndexByte(s, '@')
	return at > 0 && at < len(s)-1 && !strings.Contains(s[at+1:], "@")
}

// equalizeFloor sleeps out the remainder of floor from start (E14/A). It runs
// on the request goroutine, exactly like loginverify's equaliser.
func equalizeFloor(start time.Time, floor time.Duration) {
	if d := floor - time.Since(start); d > 0 {
		time.Sleep(d)
	}
}
