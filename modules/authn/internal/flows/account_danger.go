package flows

// B10 — danger zone (032ed §8). Deactivate only: the Delete flow, its pending
// state and its restore path are all deferred by `032e` Q4, so nothing on this
// page may name them (E28/A, §15 C1).

import (
	"net/http"

	"github.com/VinodAtwal/Asmita/libs/ui"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/issuer"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/session"
)

const (
	dangerFormID        = "deactivate-account"
	dangerConfirmID     = "confirm-deactivate-account"
	dangerDeactivateBtn = "Deactivate account"
)

// handleAccountDanger dispatches B10 (§8).
func (h *handler) handleAccountDanger(w http.ResponseWriter, r *http.Request, sess *session.Session) {
	switch r.Method {
	case http.MethodGet:
		h.dangerGET(w, r)
	case http.MethodPost:
		h.dangerPOST(w, r, sess)
	default:
		h.terminalError(w, r, http.StatusMethodNotAllowed, "invalid_request", "Method not allowed.")
	}
}

func (h *handler) dangerGET(w http.ResponseWriter, r *http.Request) {
	page := ui.AccountDangerPage{
		Action:     publicPath(r, "/account/danger", ""),
		FormID:     dangerFormID,
		Deactivate: ui.Button{Label: dangerDeactivateBtn, Variant: "danger"},
		Confirm: ui.ConfirmDialog{
			ID:           dangerConfirmID,
			Title:        "Deactivate your account?",
			Body:         "You'll be signed out everywhere and you won't be able to sign in until an administrator re-enables you.",
			ConfirmLabel: dangerDeactivateBtn,
			Form:         dangerFormID,
			Danger:       true,
		},
	}
	su := readStepUp(r)
	stepUp, err := h.stepUpModal(r, su)
	if err != nil {
		h.deps.Log.ErrorContext(r.Context(), "flows: step-up modal render failed", "error", err)
		h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
		return
	}
	page.StepUp = stepUp
	// D14 (033): ?stepup=done shows the fixed confirmation notice — the modal
	// is gone and this is what tells the user to re-trigger the action.
	if su.Notice != "" {
		page.Notice = su.Notice
	}
	if err := h.accountPage(w, r, "account-danger", "Danger zone", "/account/danger", page); err != nil {
		h.deps.Log.ErrorContext(r.Context(), "flows: danger render failed", "error", err)
		h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
	}
}

// dangerPOST runs the §8 sequence. Ordering is load-bearing: the directory
// status change commits BEFORE containment, so a revocation fault leaves a
// DISABLED account (deny-closed). A Deactivate failure short-circuits — no
// revocation, no cookie sweep, 500, account still active.
func (h *handler) dangerPOST(w http.ResponseWriter, r *http.Request, sess *session.Session) {
	if !sameOrigin(r) {
		h.terminalError(w, r, http.StatusForbidden, "access_denied", "Request blocked.")
		return
	}
	if r.PostFormValue("action") != "deactivate" {
		h.terminalError(w, r, http.StatusBadRequest, "invalid_request", "Unknown action.")
		return
	}
	if h.deps.Users == nil || h.deps.GlobalRevoker == nil {
		h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
		return
	}
	tenant, ok := issuer.TenantFromContext(r.Context())
	if !ok {
		h.deps.Log.ErrorContext(r.Context(), "flows: tenant absent on deactivate")
		h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
		return
	}
	need, err := h.deps.StepUp.Check(r.Context(), tenant, sess, ActionAccountDeactivate)
	if err != nil {
		h.deps.Log.ErrorContext(r.Context(), "flows: step-up check failed", "error", err)
		h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
		return
	}
	if need {
		http.Redirect(w, r, publicPath(r, "/account/danger", "stepup="+ActionAccountDeactivate), http.StatusSeeOther)
		return
	}
	if err := h.deps.Users.Deactivate(r.Context(), tenant.ID, tenant.Region, sess.Subject); err != nil {
		h.deps.Log.ErrorContext(r.Context(), "flows: deactivate failed", "error", err)
		h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
		return
	}
	if err := h.deps.GlobalRevoker.RevokeAllForSubject(r.Context(), sess.Subject); err != nil {
		// The account IS disabled (committed above) — the safe direction — but
		// its sessions may outlive this request. Log, sweep, and answer as a
		// completed deactivate: pretending it failed would leave the user
		// signed in on an account they just disabled (§15 C22).
		h.deps.Log.ErrorContext(r.Context(), "flows: deactivate containment failed", "error", err)
	}
	secure := !h.deps.Insecure
	session.ClearCookie(w, r, session.SessionCookieName(r.Context(), secure), secure)
	http.Redirect(w, r, publicPath(r, "/logout", "state=signed_out"), http.StatusSeeOther)
}
