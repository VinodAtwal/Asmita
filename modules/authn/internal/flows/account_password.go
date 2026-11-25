package flows

import (
	"errors"
	"net/http"
	"unicode/utf8"

	"github.com/VinodAtwal/Asmita/libs/ui"
	directorycontract "github.com/VinodAtwal/Asmita/modules/directory/contract"

	"github.com/VinodAtwal/Asmita/modules/authn/internal/issuer"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/session"
)

// B3 fixed copy (032ec §8). The 15-char floor mirrors 032eb's fast-fail: the
// directory's tenants.password_policy stays the ONLY authority inside
// SetPasswordTx, and this check exists so an obviously-too-short password costs
// one round trip less — never so the verdict can differ.
const (
	passwordHintCopy     = "Minimum 15 characters. No other rules."
	passwordMismatchCopy = "passwords do not match"
	passwordShortCopy    = "must be at least 15 characters"
	passwordChangedCopy  = "Password updated. Your other sessions were signed out."
	passwordChangedOnly  = "Password updated. Your other sessions could not be signed out."

	passwordMinLength = recoveryMinPassword
	passwordSummary   = "We couldn't update your password"
)

// handlePassword is B3 (032ec §8): a GET that renders the form behind the A13
// modal, and a POST that changes the password, revokes the OTHER sessions and
// records the authn-side audit row.
func (h *handler) handlePassword(w http.ResponseWriter, r *http.Request, sess *session.Session) {
	switch r.Method {
	case http.MethodGet:
		h.passwordGET(w, r, sess)
	case http.MethodPost:
		if !sameOrigin(r) {
			h.terminalError(w, r, http.StatusForbidden, "access_denied", "Request blocked.")
			return
		}
		h.passwordPOST(w, r, sess)
	default:
		h.terminalError(w, r, http.StatusMethodNotAllowed, "invalid_request", "Method not allowed.")
	}
}

func (h *handler) passwordGET(w http.ResponseWriter, r *http.Request, sess *session.Session) {
	q := r.URL.Query()
	page := ui.AccountPasswordPage{
		Action: publicPath(r, accountPasswordPath, ""),
		Hint:   passwordHintCopy,
		Submit: ui.Button{Label: "Update password", Variant: "primary", Type: "submit"},
		Cancel: ui.Link{Href: publicPath(r, "/account", ""), Text: "Cancel"},
	}
	if q.Get("changed") == "1" {
		page.Notice = passwordChangedCopy
		if q.Get("others") == "0" {
			page.Notice = passwordChangedOnly
		}
	}
	su := readStepUp(r)
	if su.Notice != "" {
		page.Notice = su.Notice
	}
	// U8: the page opens the modal itself when the session is stale, so the
	// user re-authenticates BEFORE typing a new password (the POST re-checks —
	// this is the affordance, not the gate).
	if su.Action == "" && h.deps.StepUp != nil {
		tenant, ok := issuer.TenantFromContext(r.Context())
		if !ok {
			h.deps.Log.ErrorContext(r.Context(), "flows: tenant absent on password page")
			h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
			return
		}
		need, err := h.deps.StepUp.Check(r.Context(), tenant, sess, ActionPasswordChange)
		if err != nil {
			h.deps.Log.ErrorContext(r.Context(), "flows: step-up check failed", "error", err)
			h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
			return
		}
		if need {
			su.Action = ActionPasswordChange
		}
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
	if !h.passwordFields(w, r, &page, nil) {
		return
	}
	if err := h.accountPage(w, r, "account-password", "Password", accountPasswordPath, page); err != nil {
		h.deps.Log.ErrorContext(r.Context(), "flows: password page render failed", "error", err)
		h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
	}
}

// passwordFields fills the two controls. Values are NEVER carried: a password is
// not re-rendered into the page after a rejection (the same posture A12 ships),
// so a 422 leaves both boxes empty for a retype.
func (h *handler) passwordFields(w http.ResponseWriter, r *http.Request, page *ui.AccountPasswordPage, errs []ui.FieldError) bool {
	newErr := fieldMessage(errs, "new_password")
	newBody, err := ui.RenderPartial("a-password", ui.PasswordInput{
		ID: "new_password", Name: "new_password", Autocomplete: "new-password",
		Required: true, Error: newErr, Invalid: newErr != "",
	})
	if err != nil {
		h.renderFail(w, r, "a-password", err)
		return false
	}
	confirmErr := fieldMessage(errs, "password_confirm")
	confirmBody, err := ui.RenderPartial("a-input", ui.Input{
		ID: "password_confirm", Name: "password_confirm", Type: "password",
		Autocomplete: "new-password", Required: true,
		Error: confirmErr, Invalid: confirmErr != "",
	})
	if err != nil {
		h.renderFail(w, r, "a-input", err)
		return false
	}
	page.New = ui.Field{ID: "new_password", Label: "New password", Required: true, Body: newBody}
	page.Confirm = ui.Field{ID: "password_confirm", Label: "Confirm new password", Required: true, Body: confirmBody}
	if len(errs) > 0 {
		page.Summary = ui.FormSummary{Heading: passwordSummary, Errors: errs}
	}
	return true
}

func (h *handler) passwordPOST(w http.ResponseWriter, r *http.Request, sess *session.Session) {
	tenant, ok := issuer.TenantFromContext(r.Context())
	if !ok {
		h.deps.Log.ErrorContext(r.Context(), "flows: tenant absent on password change")
		h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
		return
	}
	if h.deps.Users == nil {
		h.deps.Log.ErrorContext(r.Context(), "flows: profile writer absent on password change")
		h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
		return
	}
	if h.deps.StepUp != nil {
		need, err := h.deps.StepUp.Check(r.Context(), tenant, sess, ActionPasswordChange)
		if err != nil {
			h.deps.Log.ErrorContext(r.Context(), "flows: step-up check failed", "error", err)
			h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
			return
		}
		if need {
			http.Redirect(w, r, publicPath(r, accountPasswordPath, "stepup="+ActionPasswordChange), http.StatusSeeOther)
			return
		}
	}

	newPassword := r.PostFormValue("new_password")
	var errs []ui.FieldError
	if newPassword != r.PostFormValue("password_confirm") {
		errs = append(errs, ui.FieldError{ID: "password_confirm", Message: passwordMismatchCopy})
	}
	if utf8.RuneCountInString(newPassword) < passwordMinLength {
		errs = append(errs, ui.FieldError{ID: "new_password", Message: passwordShortCopy})
	}
	if len(errs) > 0 {
		h.renderPassword(w, r, sess, errs, http.StatusUnprocessableEntity)
		return
	}

	err := h.deps.Users.SetPassword(r.Context(), tenant.ID, tenant.Region, sess.Subject, newPassword)
	var ferrs directorycontract.FieldErrors
	if errors.As(err, &ferrs) && len(ferrs) > 0 {
		h.renderPassword(w, r, sess, passwordFieldErrors(ferrs), http.StatusUnprocessableEntity)
		return
	}
	if err != nil {
		h.directoryWriteFailed(w, r, err)
		return
	}

	// The password is already committed: a revocation or audit fault is
	// reported, never turned into a 500 that would invite a second change.
	others := true
	if h.deps.Revoker == nil {
		h.deps.Log.ErrorContext(r.Context(), "flows: session writer absent on password change")
		others = false
	} else if err := h.deps.Revoker.RevokeAllOthers(r.Context(), sess.Subject, sess.ID); err != nil {
		h.deps.Log.ErrorContext(r.Context(), "flows: revoke other sessions failed", "error", err)
		others = false
	}
	if h.deps.AccountAudit == nil {
		h.deps.Log.ErrorContext(r.Context(), "flows: account audit seam absent on password change")
	} else if err := h.deps.AccountAudit.PasswordChanged(r.Context(), tenant, sess.Subject); err != nil {
		h.deps.Log.ErrorContext(r.Context(), "flows: password-changed audit failed", "error", err)
	}

	query := "changed=1"
	if !others {
		query = "changed=1&others=0"
	}
	http.Redirect(w, r, publicPath(r, accountPasswordPath, query), http.StatusSeeOther)
}

func (h *handler) renderPassword(w http.ResponseWriter, r *http.Request, sess *session.Session,
	errs []ui.FieldError, status int) {
	page := ui.AccountPasswordPage{
		Action: publicPath(r, accountPasswordPath, ""),
		Hint:   passwordHintCopy,
		Submit: ui.Button{Label: "Update password", Variant: "primary", Type: "submit"},
		Cancel: ui.Link{Href: publicPath(r, "/account", ""), Text: "Cancel"},
	}
	if !h.passwordFields(w, r, &page, errs) {
		return
	}
	if err := h.accountPageStatus(w, r, status, "account-password", "Password", accountPasswordPath, page); err != nil {
		h.deps.Log.ErrorContext(r.Context(), "flows: password page render failed", "error", err)
		h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
	}
}

// passwordFieldErrors re-anchors the directory's "/password" verdict on B3's
// own control id, so the summary link and the inline error point at the box the
// user actually sees.
func passwordFieldErrors(errs []directorycontract.FieldError) []ui.FieldError {
	out := uiFieldErrors(errs)
	for i := range out {
		if out[i].ID == "password" {
			out[i].ID = "new_password"
		}
	}
	return out
}
