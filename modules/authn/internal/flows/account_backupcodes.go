package flows

import (
	"net/http"
	"strings"

	"github.com/VinodAtwal/Asmita/libs/ui"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/issuer"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/session"
)

// handleBackupCodes is B7 (033 §5.9): a pure-read GET (empty / placeholder /
// display-once states over the shared backup-codes define) and three POST
// actions. The MFA seam is deny-closed here (D32).
func (h *handler) handleBackupCodes(w http.ResponseWriter, r *http.Request, sess *session.Session) {
	if h.deps.MFA == nil {
		h.deps.Log.ErrorContext(r.Context(), "flows: mfa seam absent on account page")
		h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
		return
	}
	switch r.Method {
	case http.MethodGet:
		h.backupCodesGET(w, r, sess)
	case http.MethodPost:
		if !sameOrigin(r) {
			h.terminalError(w, r, http.StatusForbidden, "access_denied", "Request blocked.")
			return
		}
		switch r.FormValue("action") {
		case "generate":
			h.backupCodesIssue(w, r, sess)
		case "regenerate":
			h.backupCodesRegenerate(w, r, sess)
		case "done":
			h.backupCodesDonePOST(w, r, sess)
		default:
			h.terminalError(w, r, http.StatusBadRequest, "invalid_request", "Unknown action.")
		}
	default:
		h.terminalError(w, r, http.StatusMethodNotAllowed, "invalid_request", "Method not allowed.")
	}
}

// backupCodesGET reads the two states (D17/032d O12-A): whether a set exists
// and whether it is acknowledged. The saved read only runs when a set exists.
func (h *handler) backupCodesGET(w http.ResponseWriter, r *http.Request, sess *session.Session) {
	tenant, _ := issuer.TenantFromContext(r.Context())
	generated, err := h.deps.MFA.HasBackupCodes(r.Context(), tenant, sess.Subject)
	if err != nil {
		h.deps.Log.ErrorContext(r.Context(), "flows: backup codes lookup failed", "error", err)
		h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
		return
	}
	saved := false
	if generated {
		if saved, err = h.deps.MFA.BackupCodesSaved(r.Context(), tenant, sess.Subject); err != nil {
			h.deps.Log.ErrorContext(r.Context(), "flows: backup codes saved lookup failed", "error", err)
			h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
			return
		}
	}
	h.renderAccountBackupCodes(w, r, nil, generated, saved, ui.FormSummary{})
}

// backupCodesIssue handles generate (first set; no step-up — the empty state
// offers it) and renders the grid directly: POST→200 with plaintext is the
// sanctioned display-once carve-out (F11/D12), the same as A10.
func (h *handler) backupCodesIssue(w http.ResponseWriter, r *http.Request, sess *session.Session) {
	tenant, _ := issuer.TenantFromContext(r.Context())
	codes, err := h.deps.MFA.IssueBackupCodes(r.Context(), tenant, sess.Subject)
	if err != nil {
		h.deps.Log.ErrorContext(r.Context(), "flows: backup codes issue failed", "error", err)
		h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
		return
	}
	// The fresh set is unacknowledged by construction (replace = DELETE +
	// INSERT), so saved is false until the done action persists the ack.
	h.renderAccountBackupCodes(w, r, codes, true, false, ui.FormSummary{})
}

// backupCodesRegenerate gates the replacement behind step-up (D12: err ⇒ log
// + 500, deny; needed ⇒ 303 ?stepup=…; else same display-once render).
func (h *handler) backupCodesRegenerate(w http.ResponseWriter, r *http.Request, sess *session.Session) {
	tenant, _ := issuer.TenantFromContext(r.Context())
	need, err := h.deps.StepUp.Check(r.Context(), tenant, sess, ActionBackupCodesRegen)
	if err != nil {
		h.deps.Log.ErrorContext(r.Context(), "flows: step-up check failed", "error", err)
		h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
		return
	}
	if need {
		http.Redirect(w, r, publicPath(r, "/account/backup-codes", "stepup=backup_codes_regen"),
			http.StatusSeeOther)
		return
	}
	h.backupCodesIssue(w, r, sess)
}

// backupCodesDonePOST is the A10 done-gate parity (021b): the ack checkbox is
// server-side authority — missing ack re-renders the placeholder with the
// "Tick the box…" field error; present ack persists the acknowledgement
// (idempotent, no audit) and PRGs so the status flips to saved: yes.
func (h *handler) backupCodesDonePOST(w http.ResponseWriter, r *http.Request, sess *session.Session) {
	tenant, _ := issuer.TenantFromContext(r.Context())
	generated, err := h.deps.MFA.HasBackupCodes(r.Context(), tenant, sess.Subject)
	if err != nil {
		h.deps.Log.ErrorContext(r.Context(), "flows: backup codes lookup failed", "error", err)
		h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
		return
	}
	if r.PostFormValue("ack") != "on" {
		summary := ui.FormSummary{Heading: "Confirm your codes",
			Errors: []ui.FieldError{{ID: "ack",
				Message: "Tick the box to confirm you saved your codes."}}}
		h.renderAccountBackupCodes(w, r, nil, generated, false, summary)
		return
	}
	if err := h.deps.MFA.AckBackupCodes(r.Context(), tenant, sess.Subject); err != nil {
		h.deps.Log.ErrorContext(r.Context(), "flows: backup codes ack failed", "error", err)
		h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
		return
	}
	http.Redirect(w, r, publicPath(r, "/account/backup-codes", ""), http.StatusSeeOther)
}

// renderAccountBackupCodes builds B7's page over the shared backup-codes
// define (033 §5.9): B7 owns the h1 (Heading), the "generated · saved: …"
// status line, and the step-up slot; the three-branch body (empty / placeholder
// / display-once grid) and the ack gate are the shipped A10 shape.
func (h *handler) renderAccountBackupCodes(w http.ResponseWriter, r *http.Request, codes []string, generated, saved bool, summary ui.FormSummary) {
	page := ui.BackupCodesPage{
		Heading:   "Backup codes",
		Action:    publicPath(r, "/account/backup-codes", ""),
		Codes:     codes,
		Issued:    generated && len(codes) == 0,
		Generated: generated,
		Saved:     saved,
		Summary:   summary,
	}
	if page.Issued || len(codes) > 0 {
		page.Acknowledge = ui.Checkbox{ID: "ack", Name: "ack", Label: "I have saved these codes"}
	}
	if len(codes) > 0 {
		page.CodesText = strings.Join(codes, "\n")
		page.Submit = ui.Button{Label: "Done", Variant: "primary", Type: "submit",
			Name: "action", Value: "done"}
	}
	if generated {
		page.StatusLine = "generated · saved: " + yesNo(saved)
	}
	if su := readStepUp(r); su.Action != "" {
		modal, err := h.stepUpModal(r, su)
		if err != nil {
			h.deps.Log.ErrorContext(r.Context(), "flows: step-up modal render failed", "error", err)
			h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
			return
		}
		page.StepUp = modal
	} else if su.Notice != "" {
		page.Notice = su.Notice
	}
	if err := h.accountPage(w, r, "backup-codes", "Backup codes", "/account/backup-codes", page); err != nil {
		h.deps.Log.ErrorContext(r.Context(), "flows: backup-codes page render failed", "error", err)
		h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
	}
}

// yesNo renders the saved flag for the B7 status line.
func yesNo(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}
