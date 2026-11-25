package flows

import (
	"errors"
	"net/http"
	"strings"

	"github.com/VinodAtwal/Asmita/libs/ui"
	directorycontract "github.com/VinodAtwal/Asmita/modules/directory/contract"

	"github.com/VinodAtwal/Asmita/modules/authn/internal/issuer"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/recovery"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/session"
)

// B4 fixed copy (032ec §9). Nothing here is reflected from the request, and the
// taken branch shares every user-visible string with the free branch — the two
// are indistinguishable by body, status or location (§8 Q5 A).
const (
	identifiersPendingNotice = "We've sent a confirmation code. Your current identifier keeps working until you confirm the change."
	identifiersChangedCopy   = "Your sign-in identifier was changed."
	identifiersCodeInvalid   = "That code has expired or was already used. Start the change again."
	identifiersNoEmailCopy   = "Add an email address first — confirmation codes are sent by email."
	identifiersTypeCopy      = "That kind of identifier isn't available for this account."
	identifiersPendingNote   = "old stays valid until you confirm"
	identifiersSummary       = "We couldn't change your identifier"
	identifiersCodeSummary   = "We couldn't confirm the change"
	identifiersAccountFailed = "We couldn't load your identifiers."
)

// identifiersView is B4's render input: the query-derived notice, a page-level
// alert, and the field errors of one failed form (anchored by its type).
type identifiersView struct {
	notice string
	alert  ui.Alert
	errs   []ui.FieldError
	typ    string
}

// identifierTypes is the closed set B4 accepts — the same three the directory's
// table CHECKs, so an unknown type is a 400 here and never reaches a query.
var identifierTypes = []string{"username", "email", "phone"}

func validIdentifierType(typ string) bool {
	for _, t := range identifierTypes {
		if t == typ {
			return true
		}
	}
	return false
}

func identifierTypeLabel(typ string) string {
	switch typ {
	case "email":
		return "Email address"
	case "phone":
		return "Phone number"
	default:
		return "Username"
	}
}

// identifierInputType is the control's input type: an email address gets the
// keyboard and the browser's format hint, a username and a phone number are
// plain text (the directory owns the verdict either way).
func identifierInputType(typ string) string {
	switch typ {
	case "email":
		return "email"
	case "phone":
		return "tel"
	default:
		return "text"
	}
}

func identifierAutocomplete(typ string) string {
	switch typ {
	case "email":
		return "email"
	case "phone":
		return "tel"
	default:
		return "username"
	}
}

// identifierHint says where the code goes, which is the only thing the user
// needs to know before submitting: an email change is confirmed at the NEW
// address, everything else at the address already on the account.
func identifierHint(typ string) string {
	if typ == "email" {
		return "We'll send the confirmation code to the new address."
	}
	return "We'll send the confirmation code to your email address."
}

// pendingChange distinguishes a REPLACEMENT in flight from the identifier
// 032ea Q5 writes at registration: the registration email is unverified but it
// IS the canonical column, and no code was ever issued for it, so rendering a
// code form (or "the old one still works") would be a dead end. A pending
// change is never the canonical value.
func pendingChange(row directorycontract.IdentifierRow, acct directorycontract.AccountProfile) bool {
	if row.Verified {
		return false
	}
	return row.Type != "email" || !strings.EqualFold(row.Value, acct.Email)
}

// preferredEmail is where a non-email change's code goes: the verified email
// first, then the unverified one left by registration, then the canonical
// column. Empty ⇒ the subject has no email at all (B4 then offers only email).
func preferredEmail(acct directorycontract.AccountProfile) string {
	for _, row := range acct.Identifiers {
		if row.Type == "email" && row.Verified {
			return row.Value
		}
	}
	for _, row := range acct.Identifiers {
		if row.Type == "email" {
			return row.Value
		}
	}
	return acct.Email
}

func (h *handler) handleIdentifiers(w http.ResponseWriter, r *http.Request, sess *session.Session) {
	switch r.Method {
	case http.MethodGet:
		h.renderIdentifiers(w, r, sess, identifiersView{
			notice: identifiersNotice(r.URL.Query()),
		}, http.StatusOK)
	case http.MethodPost:
		if !sameOrigin(r) {
			h.terminalError(w, r, http.StatusForbidden, "access_denied", "Request blocked.")
			return
		}
		h.identifiersPOST(w, r, sess)
	default:
		h.terminalError(w, r, http.StatusMethodNotAllowed, "invalid_request", "Method not allowed.")
	}
}

func identifiersNotice(q map[string][]string) string {
	if len(q["changed"]) > 0 && validIdentifierType(q["changed"][0]) {
		return identifiersChangedCopy
	}
	if len(q["pending"]) > 0 && validIdentifierType(q["pending"][0]) {
		return identifiersPendingNotice
	}
	return ""
}

func (h *handler) renderIdentifiers(w http.ResponseWriter, r *http.Request, sess *session.Session,
	in identifiersView, status int) {
	tenant, ok := issuer.TenantFromContext(r.Context())
	if !ok {
		h.deps.Log.ErrorContext(r.Context(), "flows: tenant absent on identifiers page")
		h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
		return
	}
	if h.deps.Accounts == nil {
		h.deps.Log.ErrorContext(r.Context(), "flows: account reader absent on identifiers page")
		h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
		return
	}
	acct, err := h.deps.Accounts.Account(r.Context(), tenant.ID, sess.Subject)
	if err != nil {
		h.accountReadFailed(w, r, err)
		return
	}

	page := ui.AccountIdentifiersPage{Notice: in.notice, Alert: in.alert}
	current := enabledIdentifiers(acct.Identifiers)
	page.Current = identifierRows(current)
	email := preferredEmail(acct)
	verified := make(map[string]bool, len(acct.Identifiers))
	for _, row := range acct.Identifiers {
		if row.Verified {
			verified[row.Type] = true
		}
	}
	for i := range page.Current {
		// A replacement in flight keeps its predecessor working until the code
		// is confirmed (U14) — only when there IS a predecessor.
		if pendingChange(current[i], acct) && verified[current[i].Type] {
			page.Current[i].Note = identifiersPendingNote
		}
		// No email anywhere: only an email change can proceed, because the code
		// has to reach an inbox (user decision 2026-11-18).
		if email == "" && page.Current[i].Type != "email" {
			page.Current[i].Note = identifiersNoEmailCopy
		}
	}
	for _, typ := range acct.EnabledIdentifierTypes {
		if typ != "email" && email == "" {
			continue
		}
		var errs []ui.FieldError
		if in.typ == typ {
			errs = in.errs
		}
		form, ok := h.identifierChangeForm(w, r, typ, errs)
		if !ok {
			return
		}
		if in.typ == typ {
			form.Summary = ui.FormSummary{Heading: identifiersSummary, Errors: errs}
		}
		page.Forms = append(page.Forms, form)
	}
	for _, row := range acct.Identifiers {
		if !row.Enabled || !pendingChange(row, acct) {
			continue
		}
		block, ok := h.identifierPendingBlock(w, r, row.Type)
		if !ok {
			return
		}
		block.Value = row.Value
		if in.typ == row.Type {
			block.Summary = ui.FormSummary{Heading: identifiersCodeSummary, Errors: in.errs}
		}
		page.Pending = append(page.Pending, block)
	}

	su := readStepUp(r)
	if su.Notice != "" {
		page.Notice = su.Notice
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
	if err := h.accountPageStatus(w, r, status, "account-identifiers", "Sign-in identifiers", accountIdentifiersPath, page); err != nil {
		h.deps.Log.ErrorContext(r.Context(), "flows: identifiers page render failed", "error", err)
		h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
	}
}

// identifierFieldErrors re-anchors the directory's single value pointer onto the
// control that failed: the change form's input id is the identifier type, so an
// entry keyed "identifier_value" would link at a missing anchor and never reach
// the field (the same trim passwordFieldErrors performs for /password).
func identifierFieldErrors(typ string, errs []directorycontract.FieldError) []ui.FieldError {
	out := uiFieldErrors(errs)
	for i := range out {
		if out[i].ID == "identifier_value" {
			out[i].ID = typ
		}
	}
	return out
}

func (h *handler) identifierChangeForm(w http.ResponseWriter, r *http.Request, typ string,
	errs []ui.FieldError) (ui.AccountChangeForm, bool) {
	msg := fieldMessage(errs, typ)
	body, err := ui.RenderPartial("a-input", ui.Input{
		ID: typ, Name: "value", Type: identifierInputType(typ),
		Autocomplete: identifierAutocomplete(typ), Required: true,
		Error: msg, Invalid: msg != "",
	})
	if err != nil {
		h.renderFail(w, r, "a-input", err)
		return ui.AccountChangeForm{}, false
	}
	return ui.AccountChangeForm{
		Type:    typ,
		Heading: "Change " + identifierTypeLabel(typ),
		Hint:    identifierHint(typ),
		Action:  publicPath(r, accountIdentifiersPath, ""),
		Field:   ui.Field{ID: typ, Label: identifierTypeLabel(typ), Required: true, Body: body},
		Submit:  ui.Button{Label: "Send confirmation code", Variant: "primary", Type: "submit"},
	}, true
}

func (h *handler) identifierPendingBlock(w http.ResponseWriter, r *http.Request, typ string) (ui.AccountPendingChange, bool) {
	body, err := ui.RenderPartial("a-otp", ui.OTP{
		ID: "code-" + typ, Name: "code", Length: 9,
		Pattern: "[A-Za-z0-9-]*", InputMode: "text", Label: "Confirmation code",
	})
	if err != nil {
		h.renderFail(w, r, "a-otp", err)
		return ui.AccountPendingChange{}, false
	}
	return ui.AccountPendingChange{
		Type:   typ,
		Action: publicPath(r, "/account/identifiers/confirm", ""),
		Code:   ui.Field{ID: "code-" + typ, Label: "Confirmation code", Required: true, Body: body},
		Submit: ui.Button{Label: "Confirm change", Variant: "primary", Type: "submit"},
		Cancel: ui.Link{Href: publicPath(r, accountIdentifiersPath, ""), Text: "Not now"},
	}, true
}

// identifiersPOST is B4's change (032ec §9.2). The taken and the free branch
// answer with the SAME status, Location and body; only the mail differs, and it
// goes to whoever owns the value.
func (h *handler) identifiersPOST(w http.ResponseWriter, r *http.Request, sess *session.Session) {
	tenant, ok := issuer.TenantFromContext(r.Context())
	if !ok {
		h.deps.Log.ErrorContext(r.Context(), "flows: tenant absent on identifier change")
		h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
		return
	}
	if h.deps.Users == nil || h.deps.Accounts == nil || h.deps.IdentifierCodes == nil {
		h.deps.Log.ErrorContext(r.Context(), "flows: identifier seams absent on identifier change")
		h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
		return
	}
	typ := r.PostFormValue("type")
	if !validIdentifierType(typ) {
		h.terminalError(w, r, http.StatusBadRequest, "invalid_request", "Unknown action.")
		return
	}
	if h.deps.StepUp != nil {
		need, err := h.deps.StepUp.Check(r.Context(), tenant, sess, ActionEmailPhoneChange)
		if err != nil {
			h.deps.Log.ErrorContext(r.Context(), "flows: step-up check failed", "error", err)
			h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
			return
		}
		if need {
			http.Redirect(w, r, publicPath(r, accountIdentifiersPath, "stepup="+ActionEmailPhoneChange), http.StatusSeeOther)
			return
		}
	}
	if !h.reauthLimiterAllow(w, r, tenant.ID, sess.Subject) {
		return
	}

	acct, err := h.deps.Accounts.Account(r.Context(), tenant.ID, sess.Subject)
	if err != nil {
		h.accountReadFailed(w, r, err)
		return
	}
	email := preferredEmail(acct)
	if typ != "email" && email == "" {
		h.renderIdentifiers(w, r, sess, identifiersView{
			alert: ui.Alert{Variant: "warning", Body: identifiersNoEmailCopy},
		}, http.StatusUnprocessableEntity)
		return
	}

	value := strings.TrimSpace(r.PostFormValue("value"))
	err = h.deps.Users.AddIdentifier(r.Context(), tenant.ID, tenant.Region, sess.Subject, typ, value)
	var ferrs directorycontract.FieldErrors
	if errors.As(err, &ferrs) && len(ferrs) > 0 {
		h.renderIdentifiers(w, r, sess, identifiersView{
			errs: identifierFieldErrors(typ, ferrs), typ: typ,
		}, http.StatusUnprocessableEntity)
		return
	}
	if errors.Is(err, directorycontract.ErrIdentifierType) {
		h.renderIdentifiers(w, r, sess, identifiersView{
			alert: ui.Alert{Variant: "warning", Body: identifiersTypeCopy},
		}, http.StatusUnprocessableEntity)
		return
	}
	if err != nil && !errors.Is(err, directorycontract.ErrIdentifierTaken) {
		h.directoryWriteFailed(w, r, err)
		return
	}

	to := email
	if typ == "email" {
		to = value
	}
	if errors.Is(err, directorycontract.ErrIdentifierTaken) {
		// Nothing was written. The notice goes to whoever owns the value; the
		// response stays identical to the free branch.
		if nerr := h.deps.IdentifierCodes.NotifyIdentifierTaken(r.Context(), tenant, typ, to); nerr != nil {
			h.deps.Log.ErrorContext(r.Context(), "flows: identifier taken notice failed", "error", nerr)
		}
	} else if ierr := h.deps.IdentifierCodes.IssueIdentifierChangeCode(r.Context(), tenant, sess.Subject, typ, to,
		h.deps.AccountIdentifiersURL(r.Context())); ierr != nil {
		h.deps.Log.ErrorContext(r.Context(), "flows: identifier code issue failed", "error", ierr)
		h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
		return
	}
	http.Redirect(w, r, publicPath(r, accountIdentifiersPath, "pending="+typ), http.StatusSeeOther)
}

// handleIdentifiersConfirm is B4's confirm step (032ec §9.3): the code is
// consumed first, then the directory promotes the pending value in one
// transaction, then the OTHER sessions are revoked.
func (h *handler) handleIdentifiersConfirm(w http.ResponseWriter, r *http.Request, sess *session.Session) {
	if r.Method != http.MethodPost {
		h.terminalError(w, r, http.StatusMethodNotAllowed, "invalid_request", "Method not allowed.")
		return
	}
	if !sameOrigin(r) {
		h.terminalError(w, r, http.StatusForbidden, "access_denied", "Request blocked.")
		return
	}
	tenant, ok := issuer.TenantFromContext(r.Context())
	if !ok {
		h.deps.Log.ErrorContext(r.Context(), "flows: tenant absent on identifier confirm")
		h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
		return
	}
	if h.deps.IdentifierCodes == nil {
		h.deps.Log.ErrorContext(r.Context(), "flows: identifier code seam absent on confirm")
		h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
		return
	}
	typ := r.PostFormValue("type")
	if !validIdentifierType(typ) {
		h.terminalError(w, r, http.StatusBadRequest, "invalid_request", "Unknown action.")
		return
	}
	if !h.reauthLimiterAllow(w, r, tenant.ID, sess.Subject) {
		return
	}
	_, err := h.deps.IdentifierCodes.ApplyIdentifierChange(r.Context(), tenant, sess.Subject, typ,
		strings.TrimSpace(r.PostFormValue("code")))
	if errors.Is(err, recovery.ErrCodeInvalid) || errors.Is(err, directorycontract.ErrNoPending) {
		h.renderIdentifiers(w, r, sess, identifiersView{
			alert: ui.Alert{Variant: "danger", Body: identifiersCodeInvalid}, typ: typ,
		}, http.StatusUnprocessableEntity)
		return
	}
	if err != nil {
		h.directoryWriteFailed(w, r, err)
		return
	}
	if h.deps.Revoker != nil {
		if err := h.deps.Revoker.RevokeAllOthers(r.Context(), sess.Subject, sess.ID); err != nil {
			h.deps.Log.ErrorContext(r.Context(), "flows: revoke other sessions failed", "error", err)
		}
	}
	http.Redirect(w, r, publicPath(r, accountIdentifiersPath, "changed="+typ), http.StatusSeeOther)
}

// accountReadFailed maps a self-service read failure: an unknown subject is a
// 404, everything else is logged and answered with the fixed fault copy.
func (h *handler) accountReadFailed(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, directorycontract.ErrUserNotFound) {
		h.terminalError(w, r, http.StatusNotFound, "not_found", "Account not found.")
		return
	}
	h.deps.Log.ErrorContext(r.Context(), "flows: account read failed", "error", err)
	h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
}
