package flows

import (
	"errors"
	"html/template"
	"net/http"

	"github.com/VinodAtwal/Asmita/libs/ui"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/issuer"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/mfa"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/session"
)

// handleAuthenticator is B6 (033 §5.8): enrolment status, the ?setup=on
// wizard, and remove behind step-up + the lock-out guard. The MFA seam is
// deny-closed here (D32) — a nil seam is a terminal 500, never "off".
func (h *handler) handleAuthenticator(w http.ResponseWriter, r *http.Request, sess *session.Session) {
	if h.deps.MFA == nil {
		h.deps.Log.ErrorContext(r.Context(), "flows: mfa seam absent on account page")
		h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
		return
	}
	switch r.Method {
	case http.MethodGet:
		h.authenticatorGET(w, r, sess)
	case http.MethodPost:
		if !sameOrigin(r) {
			h.terminalError(w, r, http.StatusForbidden, "access_denied", "Request blocked.")
			return
		}
		switch r.FormValue("action") {
		case "verify":
			h.authenticatorVerifyPOST(w, r, sess)
		case "remove":
			h.authenticatorRemovePOST(w, r, sess)
		default:
			h.terminalError(w, r, http.StatusBadRequest, "invalid_request", "Unknown action.")
		}
	default:
		h.terminalError(w, r, http.StatusMethodNotAllowed, "invalid_request", "Method not allowed.")
	}
}

// authenticatorGET renders the B6 states: ?setup=on wizard (create-if-absent,
// refresh-stable BeginEnrolment — the shipped A9a pattern), ?done=… notices,
// ?error=last_factor, the step-up modal, else the status card. Any seam fault
// is log + 500 (the house pattern).
func (h *handler) authenticatorGET(w http.ResponseWriter, r *http.Request, sess *session.Session) {
	tenant, _ := issuer.TenantFromContext(r.Context())
	pol, ok := h.mfaPolicy(w, r)
	if !ok {
		return
	}
	status, err := h.deps.MFA.TOTPStatus(r.Context(), tenant, sess.Subject)
	if err != nil {
		h.deps.Log.ErrorContext(r.Context(), "flows: totp status lookup failed", "error", err)
		h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
		return
	}
	page := ui.AuthenticatorPage{Enabled: status.Enabled, Available: pol.TOTPEnabled}
	if status.Enabled {
		page.Status = ui.StatusDot{State: "ok", Label: "on"}
		if status.VerifiedAt != nil {
			page.Since = status.VerifiedAt.Format("2 Jan 2006")
		}
		page.RemoveConfirm = ui.ConfirmDialog{
			ID:           "authenticator-remove-confirm",
			Title:        "Remove authenticator app?",
			Body:         template.HTML("<p>You can set it up again later.</p>"),
			ConfirmLabel: "Remove",
			Danger:       true,
			Form:         "authenticator-remove",
		}
	} else {
		page.Status = ui.StatusDot{Label: "off"}
	}

	q := r.URL.Query()
	if pol.TOTPEnabled && q.Get("setup") == "on" {
		uri, manual, err := h.deps.MFA.BeginEnrolment(r.Context(), tenant, sess.Subject, sess.Subject)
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
		otpBody, err := ui.RenderPartial("a-otp", ui.OTP{ID: "code", Name: "code", Length: pol.Digits})
		if err != nil {
			h.deps.Log.ErrorContext(r.Context(), "flows: a-otp render failed", "error", err)
			h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
			return
		}
		page.Setup = &ui.SetupWizard{
			URI:    uri,
			Manual: manual,
			QR:     qrBody,
			Action: publicPath(r, "/account/authenticator", ""),
			CodeField: ui.Field{
				ID: "code", Label: "Verification code", Required: true, Body: otpBody,
			},
		}
		if q.Get("error") == "invalid_code" {
			page.Error = "That code didn't work. Check your authenticator app and try again."
		}
	}
	switch q.Get("done") {
	case "enrolled":
		page.Notice = "Authenticator app set up."
		page.NoticeLink = ui.Link{
			Href: publicPath(r, "/account/backup-codes", ""), Text: "Set up backup codes",
		}
	case "removed":
		page.Notice = "Authenticator app removed."
		page.NoticeLink = ui.Link{
			Href: publicPath(r, "/account/authenticator", "setup=on"), Text: "Set up again",
		}
	}
	if q.Get("error") == "last_factor" {
		page.Error = "Generate backup codes first."
		page.ErrorLink = ui.Link{
			Href: publicPath(r, "/account/backup-codes", ""), Text: "Open backup codes",
		}
	}

	su := readStepUp(r)
	if su.Notice != "" {
		page.Notice = su.Notice
		page.NoticeLink = ui.Link{}
	}
	if su.Action != "" {
		modal, err := h.stepUpModal(r, su)
		if err != nil {
			h.deps.Log.ErrorContext(r.Context(), "flows: step-up modal render failed", "error", err)
			h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
			return
		}
		page.StepUp = modal
	}

	if err := h.accountPage(w, r, "account-authenticator", "Authenticator app",
		"/account/authenticator", page); err != nil {
		h.deps.Log.ErrorContext(r.Context(), "flows: authenticator page render failed", "error", err)
		h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
	}
}

// authenticatorVerifyPOST confirms the pending secret (A9b service op) and
// PRGs to ?done=enrolled (guide to B7). A rejected code PRGs back into the
// wizard with the fixed first-attempt copy — never a rendered POST response.
func (h *handler) authenticatorVerifyPOST(w http.ResponseWriter, r *http.Request, sess *session.Session) {
	tenant, _ := issuer.TenantFromContext(r.Context())
	// 032ed §12 / §18 Q5 = A: the escalating action is gated exactly like its
	// sibling remove (033 D12). err ⇒ log + 500 — never "step-up not required".
	need, err := h.deps.StepUp.Check(r.Context(), tenant, sess, ActionTOTPSetup)
	if err != nil {
		h.deps.Log.ErrorContext(r.Context(), "flows: step-up check failed", "error", err)
		h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
		return
	}
	if need {
		http.Redirect(w, r, publicPath(r, "/account/authenticator", "stepup=totp_setup"),
			http.StatusSeeOther)
		return
	}
	if err := h.deps.MFA.ConfirmEnrolment(r.Context(), tenant, sess.Subject, r.PostFormValue("code")); err != nil {
		if errors.Is(err, mfa.ErrFactorRejected) {
			http.Redirect(w, r, publicPath(r, "/account/authenticator", "setup=on&error=invalid_code"),
				http.StatusSeeOther)
			return
		}
		h.deps.Log.ErrorContext(r.Context(), "flows: enrol confirm failed", "error", err)
		h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
		return
	}
	http.Redirect(w, r, publicPath(r, "/account/authenticator", "done=enrolled"), http.StatusSeeOther)
}

// authenticatorRemovePOST runs the D16 order: step-up check (err ⇒ log + 500,
// deny), then the lock-out guard (required MFA + verified enrolment + no
// backup codes ⇒ ?error=last_factor — Replace stays reachable, not a trap),
// then DeleteTOTP (in-tx authn.mfa.removed audit) ⇒ ?done=removed.
func (h *handler) authenticatorRemovePOST(w http.ResponseWriter, r *http.Request, sess *session.Session) {
	tenant, _ := issuer.TenantFromContext(r.Context())
	pol, ok := h.mfaPolicy(w, r)
	if !ok {
		return
	}
	need, err := h.deps.StepUp.Check(r.Context(), tenant, sess, ActionTOTPDisable)
	if err != nil {
		h.deps.Log.ErrorContext(r.Context(), "flows: step-up check failed", "error", err)
		h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
		return
	}
	if need {
		http.Redirect(w, r, publicPath(r, "/account/authenticator", "stepup=totp_disable"),
			http.StatusSeeOther)
		return
	}
	if pol.Required {
		status, err := h.deps.MFA.TOTPStatus(r.Context(), tenant, sess.Subject)
		if err != nil {
			h.deps.Log.ErrorContext(r.Context(), "flows: totp status lookup failed", "error", err)
			h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
			return
		}
		if status.Enabled {
			has, err := h.deps.MFA.HasBackupCodes(r.Context(), tenant, sess.Subject)
			if err != nil {
				h.deps.Log.ErrorContext(r.Context(), "flows: backup codes lookup failed", "error", err)
				h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
				return
			}
			if !has {
				http.Redirect(w, r, publicPath(r, "/account/authenticator", "error=last_factor"),
					http.StatusSeeOther)
				return
			}
		}
	}
	if err := h.deps.MFA.DeleteTOTP(r.Context(), tenant, sess.Subject); err != nil {
		h.deps.Log.ErrorContext(r.Context(), "flows: totp delete failed", "error", err)
		h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
		return
	}
	http.Redirect(w, r, publicPath(r, "/account/authenticator", "done=removed"), http.StatusSeeOther)
}
