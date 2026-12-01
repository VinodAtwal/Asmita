package flows

import (
	"encoding/base64"
	"errors"
	"html/template"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/skip2/go-qrcode"

	"github.com/VinodAtwal/Asmita/libs/tenancy"
	"github.com/VinodAtwal/Asmita/libs/tenantconfig"
	"github.com/VinodAtwal/Asmita/libs/ui"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/issuer"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/mfa"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/notify"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/opstorage"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/session"
)

// mfaKey is the second-factor rate-limit key: tenant + subject (032d §5.9) —
// the subject is server-derived, never request input.
func mfaKey(tenantID, subject string) string {
	return "mfa:" + tenantID + "|" + subject
}

// withMode returns rawQuery with the mode parameter set to mode; an empty
// mode drops it. The A4 view toggle and the hidden input share one source of
// truth, so a backup view never links back to itself.
func withMode(rawQuery, mode string) string {
	values, err := url.ParseQuery(rawQuery)
	if err != nil {
		return rawQuery
	}
	if mode == "" {
		values.Del("mode")
	} else {
		values.Set("mode", mode)
	}
	return values.Encode()
}

// handleMFA serves the A4 challenge (GET/POST /mfa).
func (h *handler) handleMFA(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost {
		h.mfaPOST(w, r)
		return
	}
	if r.Method != http.MethodGet {
		h.terminalError(w, r, http.StatusMethodNotAllowed, "invalid_request", "Method not allowed.")
		return
	}
	id := r.URL.Query().Get(queryParam)
	st, ok := h.loadSignIn(w, r, id)
	if !ok {
		return
	}
	if !h.mfaPrologue(w, r, st, "mfa") {
		return
	}
	tenant, _ := issuer.TenantFromContext(r.Context())
	pol, ok := h.mfaPolicy(w, r)
	if !ok {
		return
	}
	// 021a A4 empty state: policy requires but the subject is unenrolled —
	// a blocking redirect to enrolment, never an empty form. The step patch
	// keeps the redirect from looping back through mfaPrologue's step
	// mismatch (the branch is defensive: live flows interpose at A2).
	if pol.Required {
		enrolled, err := h.deps.MFA.HasVerifiedSecret(r.Context(), tenant, st.Subject)
		if err != nil {
			h.deps.Log.ErrorContext(r.Context(), "flows: enrolment lookup failed", "error", err)
			h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
			return
		}
		if !enrolled {
			h.patchStepRedirect(w, r, st, tenant, "enrol_totp", "/register/mfa")
			return
		}
	}
	h.renderMFAChallenge(w, r, st, pol, true, false)
}

// mfaPOST handles the A4 verify POST (M2 origin defence first).
func (h *handler) mfaPOST(w http.ResponseWriter, r *http.Request) {
	if !sameOrigin(r) {
		h.terminalError(w, r, http.StatusForbidden, "access_denied", "Request blocked.")
		return
	}
	id := r.FormValue(queryParam)
	st, ok := h.loadSignIn(w, r, id)
	if !ok {
		return
	}
	if !h.mfaPrologue(w, r, st, "mfa") {
		return
	}
	tenant, _ := issuer.TenantFromContext(r.Context())
	if !h.mfaLimiterAllow(w, r, tenant.ID, st.Subject, st.ID, notify.Fingerprint(st.Identifier)) {
		return
	}
	// Deny-closed policy gate (D10/D14) — Verify re-reads it itself.
	if _, ok := h.mfaPolicy(w, r); !ok {
		return
	}
	mode := "totp"
	if r.FormValue("mode") == "backup" {
		mode = "backup"
	}
	code := r.PostFormValue("code")
	err := h.deps.MFA.Verify(r.Context(), tenant, st.Subject, code, mode)
	switch {
	case err == nil:
		authTime := time.Now().UTC()
		if st.AuthTime != nil {
			authTime = *st.AuthTime
		}
		amr := append(append([]string{}, st.AMR...), amrOtp)
		proof := opstorage.SignInProof{
			Subject: st.Subject, AMR: amr, AAL: 2,
			AuthTime: authTime, NextStep: "consent",
		}
		if r.FormValue("remember") == "1" {
			v, maxAge, err := h.deps.MFA.RememberToken(r.Context(), tenant, st.Subject)
			if err != nil {
				// logged; login continues without the cookie (never blocks sign-in)
				h.deps.Log.ErrorContext(r.Context(), "flows: remember-device issue failed", "error", err)
			} else if v != "" {
				session.WriteCookie(w, r, session.RememberCookieNameFor(r.Context(), !h.deps.Insecure), v, maxAge, !h.deps.Insecure)
			}
		}
		if err := h.deps.SignIn.SetSignInProof(r.Context(), tenant, st.ID, proof); err != nil {
			if errors.Is(err, opstorage.ErrAuthRequestNotFound) {
				http.Redirect(w, r, h.deps.Callback(r.Context(), st.ID), http.StatusSeeOther)
				return
			}
			h.deps.Log.ErrorContext(r.Context(), "flows: mfa proof write failed", "error", err)
			h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
			return
		}
		http.Redirect(w, r, publicPath(r, "/consent", r.URL.RawQuery), http.StatusSeeOther)
	case errors.Is(err, mfa.ErrFactorRejected):
		attempts := st.Attempts + 1
		// 034b §3.1 F2: same one-tx attempt patch + authn.login.failed audit +
		// paired fact as F1 (Q-A6=B), same notFound-redirect / else-500 shape.
		if err := h.deps.SignIn.FailSignInAttempt(r.Context(), tenant, st.ID, "invalid_code",
			attempts, notify.Fingerprint(st.Identifier)); err != nil {
			if errors.Is(err, opstorage.ErrAuthRequestNotFound) {
				http.Redirect(w, r, h.deps.Callback(r.Context(), st.ID), http.StatusSeeOther)
				return
			}
			h.deps.Log.ErrorContext(r.Context(), "flows: mfa attempt write failed", "error", err)
			h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
			return
		}
		// PRG back to the challenge; the re-GET renders the hint/generic copy.
		http.Redirect(w, r, publicPath(r, "/mfa", r.URL.RawQuery), http.StatusSeeOther)
	default:
		h.deps.Log.ErrorContext(r.Context(), "flows: mfa verify failed", "error", err)
		h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
	}
}

// handleEnrolTOTP serves A9a (GET QR) and A9b (POST confirm) at /register/mfa.
func (h *handler) handleEnrolTOTP(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost {
		h.enrolTOTPPOST(w, r)
		return
	}
	if r.Method != http.MethodGet {
		h.terminalError(w, r, http.StatusMethodNotAllowed, "invalid_request", "Method not allowed.")
		return
	}
	id := r.URL.Query().Get(queryParam)
	st, ok := h.loadSignIn(w, r, id)
	if !ok {
		return
	}
	if !h.mfaPrologue(w, r, st, "enrol_totp") {
		return
	}
	tenant, _ := issuer.TenantFromContext(r.Context())
	// A9b: verify sub-view — challenge page, no backup link (codes don't
	// exist yet), alternate → A1 reenter (N5b).
	if r.URL.Query().Get("verify") == "1" {
		pol, ok := h.mfaPolicy(w, r)
		if !ok {
			return
		}
		h.renderMFAChallenge(w, r, st, pol, false, true)
		return
	}
	// A9a: the QR + manual key. BeginEnrolment is idempotent (refresh-stable).
	uri, manual, err := h.deps.MFA.BeginEnrolment(r.Context(), tenant, st.Subject, st.Identifier)
	if err != nil {
		h.deps.Log.ErrorContext(r.Context(), "flows: enrolment begin failed", "error", err)
		h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
		return
	}
	qr, err := qrDataURI(uri)
	if err != nil {
		h.deps.Log.ErrorContext(r.Context(), "flows: qr encode failed", "error", err)
		h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
		return
	}
	qrBody, err := ui.RenderPartial("a-qr", ui.QR{
		Src: template.URL(qr), Alt: "QR code for your authenticator app", ManualKey: manual,
	})
	if err != nil {
		h.deps.Log.ErrorContext(r.Context(), "flows: a-qr render failed", "error", err)
		h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
		return
	}
	if err := h.page(w, r, "enrol-totp", "Set up authenticator app", ui.EnrolTOTPPage{
		QR:          qrBody,
		ManualKey:   manual,
		ContinueURL: publicPath(r, "/register/mfa", r.URL.RawQuery+"&verify=1"),
	}); err != nil {
		h.deps.Log.ErrorContext(r.Context(), "flows: enrol-totp page render failed", "error", err)
		h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
	}
}

// enrolTOTPPOST handles the A9b confirm.
func (h *handler) enrolTOTPPOST(w http.ResponseWriter, r *http.Request) {
	if !sameOrigin(r) {
		h.terminalError(w, r, http.StatusForbidden, "access_denied", "Request blocked.")
		return
	}
	id := r.FormValue(queryParam)
	st, ok := h.loadSignIn(w, r, id)
	if !ok {
		return
	}
	if !h.mfaPrologue(w, r, st, "enrol_totp") {
		return
	}
	tenant, _ := issuer.TenantFromContext(r.Context())
	// A9b: an authenticated self-service throttle — no login row, no event.
	if !h.mfaLimiterAllow(w, r, tenant.ID, st.Subject, "", "") {
		return
	}
	pol, ok := h.mfaPolicy(w, r)
	if !ok {
		return
	}
	if err := h.deps.MFA.ConfirmEnrolment(r.Context(), tenant, st.Subject, r.PostFormValue("code")); err != nil {
		if errors.Is(err, mfa.ErrFactorRejected) {
			attempts := st.Attempts + 1
			code := "invalid_code"
			patch := opstorage.SignInStep{Attempts: &attempts, LastError: &code}
			if err := h.deps.SignIn.UpdateSignIn(r.Context(), tenant, st.ID, patch); err != nil {
				if errors.Is(err, opstorage.ErrAuthRequestNotFound) {
					http.Redirect(w, r, h.deps.Callback(r.Context(), st.ID), http.StatusSeeOther)
					return
				}
				h.deps.Log.ErrorContext(r.Context(), "flows: enrol attempt write failed", "error", err)
				h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
				return
			}
			// PRG back to the verify sub-view.
			http.Redirect(w, r, publicPath(r, "/register/mfa", r.URL.RawQuery+"&verify=1"), http.StatusSeeOther)
			return
		}
		h.deps.Log.ErrorContext(r.Context(), "flows: enrol confirm failed", "error", err)
		h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
		return
	}
	// Zero codes ⇒ straight to consent (no enrol_codes visit).
	if pol.BackupCodeCount > 0 {
		h.patchStepRedirect(w, r, st, tenant, "enrol_codes", "/register/backup-codes")
		return
	}
	h.patchStepRedirect(w, r, st, tenant, "consent", "/consent")
}

// handleEnrolCodes serves A10 (GET read + the three POST actions).
func (h *handler) handleEnrolCodes(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost {
		h.enrolCodesPOST(w, r)
		return
	}
	if r.Method != http.MethodGet {
		h.terminalError(w, r, http.StatusMethodNotAllowed, "invalid_request", "Method not allowed.")
		return
	}
	id := r.URL.Query().Get(queryParam)
	st, ok := h.loadSignIn(w, r, id)
	if !ok {
		return
	}
	if !h.mfaPrologue(w, r, st, "enrol_codes") {
		return
	}
	// D12/M4: GET is a pure read — generate empty-state or placeholder.
	tenant, _ := issuer.TenantFromContext(r.Context())
	has, err := h.deps.MFA.HasBackupCodes(r.Context(), tenant, st.Subject)
	if err != nil {
		h.deps.Log.ErrorContext(r.Context(), "flows: backup codes lookup failed", "error", err)
		h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
		return
	}
	h.renderBackupCodes(w, r, st, nil, has, ui.FormSummary{})
}

// enrolCodesPOST handles generate / regenerate / done (M2 origin defence
// first; all three ride the MFALimiter).
func (h *handler) enrolCodesPOST(w http.ResponseWriter, r *http.Request) {
	if !sameOrigin(r) {
		h.terminalError(w, r, http.StatusForbidden, "access_denied", "Request blocked.")
		return
	}
	id := r.FormValue(queryParam)
	st, ok := h.loadSignIn(w, r, id)
	if !ok {
		return
	}
	if !h.mfaPrologue(w, r, st, "enrol_codes") {
		return
	}
	tenant, _ := issuer.TenantFromContext(r.Context())
	// A10: an authenticated self-service throttle — no login row, no event.
	if !h.mfaLimiterAllow(w, r, tenant.ID, st.Subject, "", "") {
		return
	}
	switch r.PostFormValue("action") {
	case "generate", "regenerate":
		codes, err := h.deps.MFA.IssueBackupCodes(r.Context(), tenant, st.Subject)
		if err != nil {
			h.deps.Log.ErrorContext(r.Context(), "flows: backup codes issue failed", "error", err)
			h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
			return
		}
		// POST→200 with plaintext is the sanctioned display-once carve-out
		// (F5/D12): PRG cannot carry a value that exists only in this response.
		h.renderBackupCodes(w, r, st, codes, true, ui.FormSummary{})
	case "done":
		// Server-side authority: the ack checkbox gates completion. The
		// plaintext is gone by now, so the re-render is the placeholder
		// state — which carries the checkbox too (021b A10's mandatory
		// gate), and the summary lands next to it (032c D29).
		if r.PostFormValue("ack") != "on" {
			has, err := h.deps.MFA.HasBackupCodes(r.Context(), tenant, st.Subject)
			if err != nil {
				h.deps.Log.ErrorContext(r.Context(), "flows: backup codes lookup failed", "error", err)
				h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
				return
			}
			summary := ui.FormSummary{Heading: "Confirm your codes",
				Errors: []ui.FieldError{{ID: "ack",
					Message: "Tick the box to confirm you saved your codes."}}}
			h.renderBackupCodes(w, r, st, nil, has, summary)
			return
		}
		// 033 §5.9: ack during enrolment shows on B7 too (presentation state —
		// a fault is logged, never blocks the login completion).
		if err := h.deps.MFA.AckBackupCodes(r.Context(), tenant, st.Subject); err != nil {
			h.deps.Log.ErrorContext(r.Context(), "flows: backup codes ack failed", "error", err)
		}
		h.patchStepRedirect(w, r, st, tenant, "consent", "/consent")
	default:
		h.terminalError(w, r, http.StatusBadRequest, "invalid_request", "Unknown action.")
	}
}

// mfaPrologue is the shared guard for all three handlers: a live row at the
// expected step passes; a step mismatch redirects (PRG, D24); anything else
// has already answered. It reports whether the caller may proceed.
func (h *handler) mfaPrologue(w http.ResponseWriter, r *http.Request, st opstorage.SignInState, want string) bool {
	switch {
	case st.Done:
		http.Redirect(w, r, h.deps.Callback(r.Context(), st.ID), http.StatusSeeOther)
		return false
	case st.Expired:
		h.terminalErrorNoExit(w, r, http.StatusNotFound, "invalid_request", invalidOrExpired)
		return false
	case st.Step != want:
		h.redirectToStep(w, r, st)
		return false
	case h.deps.MFA == nil:
		h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
		return false
	}
	return true
}

// mfaPolicy resolves the tenant MFA posture, deny-closed on config absence
// (D14) and on the required&&!enabled misconfiguration (D10).
func (h *handler) mfaPolicy(w http.ResponseWriter, r *http.Request) (mfa.Policy, bool) {
	eff, ok := tenantconfig.EffectiveFromContext(r.Context())
	if !ok {
		h.deps.Log.ErrorContext(r.Context(), "flows: effective config absent on MFA path")
		h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
		return mfa.Policy{}, false
	}
	pol := mfa.FromEffective(eff)
	if pol.Required && !pol.TOTPEnabled {
		tenant, _ := issuer.TenantFromContext(r.Context())
		h.deps.Log.ErrorContext(r.Context(), "flows: mfa required but totp disabled", "tenant", tenant.ID)
		h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
		return mfa.Policy{}, false
	}
	return pol, true
}

// mfaLimiterAllow answers 429 directly when the subject's window is spent —
// the throttle never mutates the row (032d §5.9, the 032c D9 pattern). A
// non-empty authRequestID marks an A4 login challenge: after the 429 stands it
// additionally writes the authn.login.failed throttle row (audit + paired
// fact, own tx) — a write failure is logged and never promoted (034b §3.1 F4).
// A9b/A10 pass "" — an authenticated self-service throttle is not a login
// (no row, no event).
func (h *handler) mfaLimiterAllow(w http.ResponseWriter, r *http.Request, tenantID, subject, authRequestID, identifierFP string) bool {
	if h.deps.MFALimiter.Allow(mfaKey(tenantID, subject)) {
		return true
	}
	w.Header().Set("Retry-After", mfaRetryAfter)
	h.terminalError(w, r, http.StatusTooManyRequests, "slow_down",
		"Too many attempts. Please wait a few minutes and try again.")
	if authRequestID != "" {
		// GRILL #6 R6-2: the tenant is re-derived from the request context —
		// widening tenantID to tenancy.Tenant is out of the pin.
		tenant, ok := issuer.TenantFromContext(r.Context())
		if !ok {
			h.deps.Log.ErrorContext(r.Context(), "flows: tenant missing from context on MFA throttle")
			return false
		}
		if err := h.deps.SignIn.RecordLoginFailure(r.Context(), tenant, authRequestID, "rate_limited", identifierFP); err != nil {
			h.deps.Log.ErrorContext(r.Context(), "flows: MFA throttle audit write failed", "error", err)
		}
	}
	return false
}

// mfaRemembered: cookie → value → MFA.RememberUsed (subject-bound,
// policy-gated). No cookie / nil seam ⇒ false (deny-closed). AAL/amr/acr are
// NOT touched — a remembered login is honestly AAL1 (033 D18, CVE-2026-97176).
func (h *handler) mfaRemembered(r *http.Request, t tenancy.Tenant, subject string) bool {
	v, ok := session.CookieValue(r, session.RememberCookieNameFor(r.Context(), !h.deps.Insecure))
	if !ok || h.deps.MFA == nil {
		return false
	}
	return h.deps.MFA.RememberUsed(r.Context(), t, subject, v)
}

// patchStepRedirect moves the row to next and 303s to its route in one step.
func (h *handler) patchStepRedirect(w http.ResponseWriter, r *http.Request, st opstorage.SignInState, tenant tenancy.Tenant, next, route string) {
	patch := opstorage.SignInStep{Step: &next}
	if err := h.deps.SignIn.UpdateSignIn(r.Context(), tenant, st.ID, patch); err != nil {
		if errors.Is(err, opstorage.ErrAuthRequestNotFound) {
			http.Redirect(w, r, h.deps.Callback(r.Context(), st.ID), http.StatusSeeOther)
			return
		}
		h.deps.Log.ErrorContext(r.Context(), "flows: step write failed", "error", err)
		h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
		return
	}
	http.Redirect(w, r, publicPath(r, route, r.URL.RawQuery), http.StatusSeeOther)
}

// renderMFAChallenge renders A4 (backupLink) or A9b (alternate). The Summary
// carries the category-hint/generic copy split (attempts == 1 ⇒ hint, else
// generic — 032c D29).
func (h *handler) renderMFAChallenge(w http.ResponseWriter, r *http.Request, st opstorage.SignInState, pol mfa.Policy, backupLink, alternate bool) {
	mode := r.FormValue("mode")
	if mode != "backup" || !backupLink {
		mode = "" // only A4's backup view is a backup-code input (A9b has no backup mode)
	}
	otp := ui.OTP{ID: "code", Name: "code", Length: pol.Digits}
	if mode == "backup" {
		// dddd-dddd (032d D6): 9 chars including the grouping hyphen, and a
		// pattern that admits it — maxlength=6 (the TOTP digits) would make an
		// 8-digit backup code untypeable.
		otp.Length = 9
		otp.Pattern = "[0-9-]*"
	}
	otpBody, err := ui.RenderPartial("a-otp", otp)
	if err != nil {
		h.deps.Log.ErrorContext(r.Context(), "flows: a-otp render failed", "error", err)
		h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
		return
	}
	// A4 remember-device (033 §5.10): the opt-in rides the challenge only —
	// A9b (enrol_totp) has no remember handling, so it never renders there.
	rememberHours := (pol.RememberSeconds + 3599) / 3600
	rememberUnit := "hours"
	if rememberHours == 1 {
		rememberUnit = "hour"
	}
	page := ui.MFAChallengePage{
		// The action follows the row's step: A4 posts to /mfa (step mfa),
		// A9b posts to /register/mfa (step enrol_totp) — a hardcoded /mfa
		// would loop A9b through mfaPrologue's step-mismatch redirect.
		Action:        publicPath(r, stepRoute(st.Step), r.URL.RawQuery),
		AuthRequestID: st.ID,
		Mode:          mode,
		OTPField: ui.Field{
			ID: "code", Label: "Verification code", Required: true, Body: otpBody,
		},
		Hint:   "Codes change every " + strconv.Itoa(pol.PeriodSeconds) + " seconds.",
		Submit: ui.Button{Label: "Verify", Variant: "primary", Type: "submit"},
	}
	if st.Step == "mfa" && rememberHours > 0 {
		page.RememberOptIn = true
		page.RememberHours = rememberHours
		page.RememberBox = ui.Checkbox{
			ID: "remember", Name: "remember", Value: "1",
			Label: "Remember this device",
			Help: "Skip this check on this device for up to " +
				strconv.Itoa(rememberHours) + " " + rememberUnit + ".",
		}
	}
	if backupLink && pol.BackupCodeCount > 0 {
		page.BackupLink = ui.Link{
			Href: publicPath(r, "/mfa", withMode(r.URL.RawQuery, "backup")),
			Text: "Use a backup code",
		}
	}
	if alternate {
		page.Alternate = ui.Link{
			Href: publicPath(r, "/login", r.URL.RawQuery+"&reenter=1"),
			Text: "Use a different method",
		}
	}
	if st.LastError == "invalid_code" {
		if st.Attempts == 1 {
			page.Summary = ui.FormSummary{Heading: "That code didn't work",
				Errors: []ui.FieldError{{ID: "code", Message: "Check your authenticator app and try again."}}}
		} else {
			page.Summary = ui.FormSummary{Heading: "That code didn't work",
				Errors: []ui.FieldError{{ID: "code", Message: "Incorrect code."}}}
		}
	}
	if mode == "backup" { // implies backupLink (mode was normalised above)
		page.OTPField.Label = "Backup code"
		page.BackupLink = ui.Link{
			Href: publicPath(r, "/mfa", withMode(r.URL.RawQuery, "")),
			Text: "Use an authenticator app code",
		}
	}
	if err := h.page(w, r, "mfa-challenge", "Enter your verification code", page); err != nil {
		h.deps.Log.ErrorContext(r.Context(), "flows: mfa page render failed", "error", err)
		h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
	}
}

// renderBackupCodes renders A10's three states (D12/M4): codes (generate
// render, display-once), issued placeholder, or the generate empty-state.
// summary lands in whichever form renders (the missing-ack re-render).
func (h *handler) renderBackupCodes(w http.ResponseWriter, r *http.Request, st opstorage.SignInState, codes []string, issued bool, summary ui.FormSummary) {
	page := ui.BackupCodesPage{
		Action:  publicPath(r, "/register/backup-codes", r.URL.RawQuery),
		Codes:   codes,
		Issued:  issued && len(codes) == 0,
		Summary: summary,
	}
	// The ack gate exists in every state that offers Done (021b A10's
	// mandatory checkbox): the grid and the issued placeholder alike — the
	// missing-ack re-render lands on the placeholder.
	if len(codes) > 0 || page.Issued {
		page.Acknowledge = ui.Checkbox{ID: "ack", Name: "ack", Label: "I have saved these codes"}
	}
	if len(codes) > 0 {
		page.CodesText = strings.Join(codes, "\n")
		page.Submit = ui.Button{Label: "Done", Variant: "primary", Type: "submit",
			Name: "action", Value: "done"}
	}
	if err := h.page(w, r, "backup-codes", "Recovery codes", page); err != nil {
		h.deps.Log.ErrorContext(r.Context(), "flows: backup-codes page render failed", "error", err)
		h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
	}
}

// qrDataURI encodes uri as a 256px medium-level PNG data URI (032d D8) —
// CSP img-src data: is allowed by S6.
func qrDataURI(uri string) (string, error) {
	png, err := qrcode.Encode(uri, qrcode.Medium, 256)
	if err != nil {
		return "", err
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(png), nil
}
