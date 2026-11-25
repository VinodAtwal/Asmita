package flows

import (
	"errors"
	"fmt"
	"html/template"
	"net/http"
	"strings"

	"github.com/VinodAtwal/Asmita/libs/tenancy"
	"github.com/VinodAtwal/Asmita/libs/tenantconfig"
	"github.com/VinodAtwal/Asmita/libs/ui"

	"github.com/VinodAtwal/Asmita/modules/authn/contract"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/issuer"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/session"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/webauthn"
)

// B5 fixed copy (032ec §10). Nothing here is reflected from the request; the
// credential's own label is escaped where it is embedded in HTML.
const (
	passkeysAddedCopy     = "Passkey added."
	passkeysRenamedCopy   = "Passkey renamed."
	passkeysRemovedCopy   = "Passkey removed."
	passkeysNotFoundCopy  = "That passkey no longer exists."
	passkeysRemoveFailed  = "We couldn't remove that passkey. Nothing was changed."
	passkeysLabelTooLong  = "That name is too long. Use 64 characters or fewer."
	passkeysUnavailable   = "Passkeys aren't available for this account yet."
	passkeysEmptyHeading  = "No passkeys yet"
	passkeysEmptyBody     = "A passkey lets you sign in with your device instead of a password."
	passkeysLimitCopy     = "Limit reached (%d of %d). Remove one to add another."
	passkeysLockoutCopy   = "Removing your last passkey could lock you out. Add another method first."
	passkeysLockoutLinkTx = "Add an authenticator app"
	passkeysCreateLabel   = "Create a passkey"
	passkeysDateLayout    = "2 Jan 2006"
)

func (h *handler) handlePasskeys(w http.ResponseWriter, r *http.Request, sess *session.Session) {
	if r.Method != http.MethodGet {
		h.terminalError(w, r, http.StatusMethodNotAllowed, "invalid_request", "Method not allowed.")
		return
	}
	tenant, ok := issuer.TenantFromContext(r.Context())
	if !ok {
		h.deps.Log.ErrorContext(r.Context(), "flows: tenant absent on passkeys page")
		h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
		return
	}
	if h.deps.Passkeys == nil {
		h.deps.Log.ErrorContext(r.Context(), "flows: passkey seam absent on passkeys page")
		h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
		return
	}
	rows, err := h.deps.Passkeys.ListCredentials(r.Context(), tenant, sess.Subject)
	if err != nil {
		h.deps.Log.ErrorContext(r.Context(), "flows: passkey list failed", "error", err)
		h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
		return
	}

	page := ui.AccountPasskeysPage{Notice: passkeysQueryNotice(r.URL.Query())}
	editable := h.deps.PasskeyGate.Enabled
	if !editable {
		page.Unavailable = passkeysUnavailable
	}
	for _, cred := range rows {
		row, ok := h.passkeyRow(w, r, cred, editable)
		if !ok {
			return
		}
		page.Rows = append(page.Rows, row)
	}
	if len(rows) == 0 {
		page.Empty = &ui.EmptyState{Heading: passkeysEmptyHeading, Body: passkeysEmptyBody}
	}

	if !h.passkeyCreate(w, r, tenant, sess, len(rows), &page) {
		return
	}
	h.passkeyLockout(r, tenant, sess, len(rows), &page)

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
	if err := h.accountPage(w, r, "account-passkeys", "Passkeys", accountPasskeysPath, page); err != nil {
		h.deps.Log.ErrorContext(r.Context(), "flows: passkeys page render failed", "error", err)
		h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
	}
}

// passkeysQueryNotice maps B5's PRG outcome onto its fixed copy. An unknown
// code renders nothing — never a reflected message.
func passkeysQueryNotice(q map[string][]string) string {
	if v := q["error"]; len(v) > 0 {
		switch v[0] {
		case "not_found":
			return passkeysNotFoundCopy
		case "remove_failed":
			return passkeysRemoveFailed
		case "label_too_long":
			return passkeysLabelTooLong
		}
		return ""
	}
	if v := q["added"]; len(v) > 0 && v[0] == "1" {
		return passkeysAddedCopy
	}
	if v := q["renamed"]; len(v) > 0 && v[0] == "1" {
		return passkeysRenamedCopy
	}
	if v := q["removed"]; len(v) > 0 && v[0] == "1" {
		return passkeysRemovedCopy
	}
	return ""
}

// passkeyRow is one credential card. `editable` is false when the deployment has
// WebAuthn disabled: the row still renders (it exists), without the rename and
// remove forms — the same read-only posture A8 takes (032ec §10.1 step 4).
func (h *handler) passkeyRow(w http.ResponseWriter, r *http.Request, cred contract.PasskeyCredential,
	editable bool) (ui.AccountPasskeyRow, bool) {
	row := ui.AccountPasskeyRow{
		ID:      cred.ID,
		Label:   passkeyLabel(cred),
		Source:  passkeySource(cred),
		Created: cred.CreatedAt.UTC().Format(passkeysDateLayout),
	}
	if cred.LastUsedAt != nil {
		row.LastUsed = cred.LastUsedAt.UTC().Format(passkeysDateLayout)
	}
	if !editable {
		return row, true
	}
	labelBody, err := ui.RenderPartial("a-input", ui.Input{
		ID: "label-" + cred.ID, Name: "label", Value: cred.Label,
		MaxLength: webauthn.LabelMaxRunes, Autocomplete: "off",
	})
	if err != nil {
		h.renderFail(w, r, "a-input", err)
		return ui.AccountPasskeyRow{}, false
	}
	row.RenameAction = publicPath(r, "/account/passkeys/rename", "")
	row.RenameField = ui.Field{ID: "label-" + cred.ID, Label: "Name", Body: labelBody}
	row.RenameSubmit = ui.Button{Label: "Rename", Variant: "secondary", Type: "submit"}
	row.RemoveFormID = "remove-" + cred.ID
	row.RemoveAction = publicPath(r, "/account/passkeys/remove", "")
	row.RemoveConfirm = ui.ConfirmDialog{
		ID:           "confirm-" + cred.ID,
		Title:        "Remove this passkey?",
		Body:         template.HTML("<p>Removing <strong>" + template.HTMLEscapeString(row.Label) + "</strong> can't be undone.</p>"),
		Form:         row.RemoveFormID,
		ConfirmLabel: "Remove",
		CancelLabel:  "Cancel",
		Danger:       true,
	}
	return row, true
}

// passkeyLabel prefers the user's own name, then the authenticator's model
// name, then the generic noun (032ec §10.1 step 1).
func passkeyLabel(cred contract.PasskeyCredential) string {
	if l := strings.TrimSpace(cred.Label); l != "" {
		return l
	}
	if cred.AAGUIDName != "" {
		return cred.AAGUIDName
	}
	return "Passkey"
}

// passkeySource is where the credential lives, derived from the transports the
// authenticator reported — the store keeps no attachment column for B5 to read.
func passkeySource(cred contract.PasskeyCredential) string {
	if hasTransport(cred.Transports, "internal") {
		if cred.BackupEligible {
			return "This device (synced)"
		}
		return "This device"
	}
	if len(cred.Transports) > 0 {
		return "Security key"
	}
	return "Passkey"
}

func hasTransport(transports []string, want string) bool {
	for _, t := range transports {
		if t == want {
			return true
		}
	}
	return false
}

// passkeyCreate decides what the create CTA is: the ceremony hook when the
// deployment supports passkeys and the re-auth is fresh, the step-up link when
// it is not (E19/A), and a disabled button with the reason at the cap. It
// reports false only after it has already written an error response.
func (h *handler) passkeyCreate(w http.ResponseWriter, r *http.Request, tenant tenancy.Tenant,
	sess *session.Session, count int, page *ui.AccountPasskeysPage) bool {
	if !h.deps.PasskeyGate.Enabled {
		return true // Unavailable already explains it
	}
	page.Create = ui.Button{Label: passkeysCreateLabel, Variant: "primary", Type: "button"}
	page.CreateNext = publicPath(r, accountPasskeysPath, "added=1")
	page.CreateBase = issuer.PathPrefixFromContext(r.Context()) + "/webauthn/registration"

	max := passkeyCredentialMax(r)
	if count >= max {
		page.Create.Disabled = true
		page.CreateNote = fmt.Sprintf(passkeysLimitCopy, count, max)
		return true
	}
	fresh := true
	if h.deps.StepUp != nil {
		need, err := h.deps.StepUp.Check(r.Context(), tenant, sess, ActionPasskeyAdd)
		if err != nil {
			h.deps.Log.ErrorContext(r.Context(), "flows: step-up check failed", "error", err)
			h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
			return false
		}
		fresh = !need
	}
	if !fresh {
		page.CreateHref = publicPath(r, accountPasskeysPath, "stepup="+ActionPasskeyAdd)
	}
	return true
}

// passkeyLockout renders the E22/A warning when removing a passkey could leave
// the subject with no way in. It warns; it never disables the Remove button.
func (h *handler) passkeyLockout(r *http.Request, tenant tenancy.Tenant, sess *session.Session,
	count int, page *ui.AccountPasskeysPage) {
	factors := count
	if h.deps.MFA != nil {
		status, err := h.deps.MFA.TOTPStatus(r.Context(), tenant, sess.Subject)
		if err != nil {
			h.deps.Log.ErrorContext(r.Context(), "flows: totp status failed", "error", err)
		} else if status.Enabled {
			factors++
		}
		if ok, err := h.deps.MFA.HasBackupCodes(r.Context(), tenant, sess.Subject); err != nil {
			h.deps.Log.ErrorContext(r.Context(), "flows: backup codes lookup failed", "error", err)
		} else if ok {
			factors++
		}
	}
	// The copy warns about REMOVING the last passkey, so it is meaningless on a
	// page with none to remove (a zero-factor count is not a lock-out risk).
	if count == 0 || factors > 1 {
		return
	}
	page.Lockout = passkeysLockoutCopy
	page.LockoutLink = ui.Link{Href: publicPath(r, "/account/authenticator", ""), Text: passkeysLockoutLinkTx}
}

// passkeyCredentialMax is the tenant's per-subject cap for display only: the
// ceremony's finish path re-checks it inside the write transaction, so a stale
// number here can never admit one credential too many.
func passkeyCredentialMax(r *http.Request) int {
	eff, ok := tenantconfig.EffectiveFromContext(r.Context())
	if !ok {
		return webauthn.FromEffective(tenantconfig.Effective{}).CredentialMax
	}
	return webauthn.FromEffective(eff).CredentialMax
}

// handlePasskeyRename is B5's rename (032ec §10.3): no step-up (022b §B5), and
// an over-long label is a PRG notice rather than a re-rendered page.
func (h *handler) handlePasskeyRename(w http.ResponseWriter, r *http.Request, sess *session.Session) {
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
		h.deps.Log.ErrorContext(r.Context(), "flows: tenant absent on passkey rename")
		h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
		return
	}
	if h.deps.Passkeys == nil {
		h.deps.Log.ErrorContext(r.Context(), "flows: passkey seam absent on rename")
		h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
		return
	}
	id := strings.TrimSpace(r.PostFormValue("id"))
	if id == "" {
		h.terminalError(w, r, http.StatusBadRequest, "invalid_request", "Unknown action.")
		return
	}
	existed, err := h.deps.Passkeys.RenameCredential(r.Context(), tenant, sess.Subject, id,
		strings.TrimSpace(r.PostFormValue("label")))
	if errors.Is(err, webauthn.ErrLabelTooLong) {
		http.Redirect(w, r, publicPath(r, accountPasskeysPath, "error=label_too_long"), http.StatusSeeOther)
		return
	}
	if err != nil {
		h.deps.Log.ErrorContext(r.Context(), "flows: passkey rename failed", "error", err)
		h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
		return
	}
	if !existed {
		http.Redirect(w, r, publicPath(r, accountPasskeysPath, "error=not_found"), http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, publicPath(r, accountPasskeysPath, "renamed=1"), http.StatusSeeOther)
}

// handlePasskeyRemove is B5's remove: step-up, then the store's own in-tx
// authn.webauthn.removed audit. Nothing is deleted optimistically — a failure
// PRGs back to the full list.
func (h *handler) handlePasskeyRemove(w http.ResponseWriter, r *http.Request, sess *session.Session) {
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
		h.deps.Log.ErrorContext(r.Context(), "flows: tenant absent on passkey remove")
		h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
		return
	}
	if h.deps.Passkeys == nil || h.deps.RPID == nil {
		h.deps.Log.ErrorContext(r.Context(), "flows: passkey seams absent on remove")
		h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
		return
	}
	if h.deps.StepUp != nil {
		need, err := h.deps.StepUp.Check(r.Context(), tenant, sess, ActionPasskeyRemove)
		if err != nil {
			h.deps.Log.ErrorContext(r.Context(), "flows: step-up check failed", "error", err)
			h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
			return
		}
		if need {
			http.Redirect(w, r, publicPath(r, accountPasskeysPath, "stepup="+ActionPasskeyRemove), http.StatusSeeOther)
			return
		}
	}
	id := strings.TrimSpace(r.PostFormValue("id"))
	if id == "" {
		h.terminalError(w, r, http.StatusBadRequest, "invalid_request", "Unknown action.")
		return
	}
	// The RP ID comes from the same deriver the ceremonies use — never from the
	// request, which a hostile client controls.
	rpID, err := h.deps.RPID(r.Context())
	if err != nil {
		h.deps.Log.ErrorContext(r.Context(), "flows: relying-party id derivation failed", "error", err)
		h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
		return
	}
	existed, _, err := h.deps.Passkeys.RemoveCredential(r.Context(), tenant, rpID, sess.Subject, id)
	if err != nil {
		h.deps.Log.ErrorContext(r.Context(), "flows: passkey remove failed", "error", err)
		http.Redirect(w, r, publicPath(r, accountPasskeysPath, "error=remove_failed"), http.StatusSeeOther)
		return
	}
	if !existed {
		http.Redirect(w, r, publicPath(r, accountPasskeysPath, "error=not_found"), http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, publicPath(r, accountPasskeysPath, "removed=1"), http.StatusSeeOther)
}
