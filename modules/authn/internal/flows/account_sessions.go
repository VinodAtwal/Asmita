package flows

// B8 — sessions (032ed §6). The list is subject-scoped by construction: the
// subject comes from the verified session, never from the request, so a
// cross-subject read is impossible rather than merely denied (I1/I11).

import (
	"net/http"
	"strconv"
	"time"

	"github.com/VinodAtwal/Asmita/libs/ui"
	"github.com/VinodAtwal/Asmita/modules/authn/contract"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/httperr"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/issuer"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/session"
)

const (
	sessionsNoticeRevoked    = "Session revoked."
	sessionsNoticeRevokedAll = "All other sessions were signed out."
	sessionsRevokedNoticeKey = "revoked"
)

// handleAccountSessions dispatches B8 (§6): GET renders the table, POST runs
// the three actions. Every branch is session-gated by handleAccount already.
func (h *handler) handleAccountSessions(w http.ResponseWriter, r *http.Request, sess *session.Session) {
	switch r.Method {
	case http.MethodGet:
		h.sessionsGET(w, r, sess)
	case http.MethodPost:
		h.sessionsPOST(w, r, sess)
	default:
		h.terminalError(w, r, http.StatusMethodNotAllowed, "invalid_request", "Method not allowed.")
	}
}

func (h *handler) sessionsGET(w http.ResponseWriter, r *http.Request, sess *session.Session) {
	page := ui.AccountSessionsPage{Action: publicPath(r, "/account/sessions", "")}
	switch r.URL.Query().Get(sessionsRevokedNoticeKey) {
	case "1":
		page.Notice = sessionsNoticeRevoked
	case "all":
		page.Notice = sessionsNoticeRevokedAll
	}
	if h.deps.SessionRead == nil {
		// Deny-closed: an absent read model is an error state, never an empty
		// table that reads as "you have no sessions" (§12).
		page.Alert = ui.Alert{Variant: "danger", Body: accountRowFailed}
		h.renderSessions(w, r, page)
		return
	}
	// C17: flows IS the M2.5 session middleware, so it is the only place that
	// can mark which row is the caller's own — without this every Current is
	// false and the "This device ●" marker (and its Sign out action) vanish.
	sums, err := h.deps.SessionRead.ListSessions(session.WithCurrentSessionID(r.Context(), sess.ID), sess.Subject)
	if err != nil {
		h.deps.Log.ErrorContext(r.Context(), "flows: list sessions failed", "error", err)
		page.Alert = ui.Alert{Variant: "danger", Body: accountRowFailed}
		h.renderSessions(w, r, page)
		return
	}
	page.Rows = make([]ui.AccountSessionRow, 0, len(sums))
	for _, s := range sums {
		row := ui.AccountSessionRow{
			ID:       s.ID,
			Device:   deviceLabel(s),
			Location: locationLabel(s),
			LastSeen: lastSeen(s.LastActive),
			Current:  s.Current,
			Action:   "revoke",
			Label:    "Revoke",
			FormID:   "revoke-session-" + s.ID,
			Confirm: ui.ConfirmDialog{
				ID:           "confirm-session-" + s.ID,
				Title:        "Revoke this session?",
				Body:         "That device will be signed out immediately.",
				ConfirmLabel: "Revoke",
				Form:         "revoke-session-" + s.ID,
				Danger:       true,
			},
		}
		if s.Current {
			// 022b §B8: the current session's action IS sign-out — revoking
			// your own row is the same act with a confusing name.
			row.Action = "sign_out"
			row.Label = "Sign out"
			row.Confirm = ui.ConfirmDialog{
				ID:           "confirm-session-" + s.ID,
				Title:        "Sign out?",
				Body:         "This will sign you out on this device only.",
				ConfirmLabel: "Sign out",
				Form:         "revoke-session-" + s.ID,
			}
		}
		page.Rows = append(page.Rows, row)
	}
	if len(sums) > 1 {
		// Hidden — not disabled — when there is nothing else to end (022b).
		page.RevokeAll = &ui.Button{Label: "Revoke all other sessions", Variant: "danger"}
		page.RevokeAllFormID = "revoke-all-sessions"
		page.RevokeAllConfirm = ui.ConfirmDialog{
			ID:           "confirm-revoke-all-sessions",
			Title:        "Sign out your other sessions?",
			Body:         "Every other device will be signed out immediately. This device stays signed in.",
			ConfirmLabel: "Sign out other sessions",
			Form:         page.RevokeAllFormID,
			Danger:       true,
		}
	}
	h.renderSessions(w, r, page)
}

func (h *handler) renderSessions(w http.ResponseWriter, r *http.Request, page ui.AccountSessionsPage) {
	su := readStepUp(r)
	stepUp, err := h.stepUpModal(r, su)
	if err != nil {
		h.deps.Log.ErrorContext(r.Context(), "flows: step-up modal render failed", "error", err)
		h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
		return
	}
	page.StepUp = stepUp
	// D14 (033): ?stepup=done shows the fixed confirmation notice (revoke-all's
	// resume path) — the modal is gone, this tells the user to re-trigger.
	if su.Notice != "" {
		page.Notice = su.Notice
	}
	if err := h.accountPage(w, r, "account-sessions", "Sessions", "/account/sessions", page); err != nil {
		h.deps.Log.ErrorContext(r.Context(), "flows: sessions render failed", "error", err)
		h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
	}
}

func (h *handler) sessionsPOST(w http.ResponseWriter, r *http.Request, sess *session.Session) {
	if !sameOrigin(r) {
		h.terminalError(w, r, http.StatusForbidden, "access_denied", "Request blocked.")
		return
	}
	switch r.PostFormValue("action") {
	case "revoke":
		h.sessionsRevoke(w, r, sess)
	case "revoke_all":
		h.sessionsRevokeAll(w, r, sess)
	case "sign_out":
		// One implementation of "end this session" (§6): the A14-lite POST
		// body, including its fault posture and cookie sweep.
		h.handleLogout(w, r)
	default:
		h.terminalError(w, r, http.StatusBadRequest, "invalid_request", "Unknown action.")
	}
}

// sessionsRevoke ends ONE other session. No step-up (022b NEW-3) — but the id
// must first appear in the caller's own list: Revoke() on a session owned by
// somebody else is a no-op that returns nil, which would be a silent success.
func (h *handler) sessionsRevoke(w http.ResponseWriter, r *http.Request, sess *session.Session) {
	id := r.PostFormValue("session_id")
	if h.deps.SessionRead == nil || h.deps.Revoker == nil {
		h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
		return
	}
	sums, err := h.deps.SessionRead.ListSessions(r.Context(), sess.Subject)
	if err != nil {
		h.deps.Log.ErrorContext(r.Context(), "flows: list sessions failed", "error", err)
		h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
		return
	}
	owned := false
	for _, s := range sums {
		if s.ID == id {
			owned = true
			break
		}
	}
	if !owned {
		// Not "not yours" — 404 for both, so the page is no cross-subject
		// probe channel (§16 P2).
		httperr.Write(w, http.StatusNotFound, "not_found", "Page not found.")
		return
	}
	if err := h.deps.Revoker.Revoke(r.Context(), sess.Subject, id); err != nil {
		h.deps.Log.ErrorContext(r.Context(), "flows: revoke session failed", "error", err)
		h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
		return
	}
	http.Redirect(w, r, publicPath(r, "/account/sessions", sessionsRevokedNoticeKey+"=1"), http.StatusSeeOther)
}

func (h *handler) sessionsRevokeAll(w http.ResponseWriter, r *http.Request, sess *session.Session) {
	if h.deps.Revoker == nil {
		h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
		return
	}
	tenant, ok := issuer.TenantFromContext(r.Context())
	if !ok {
		h.deps.Log.ErrorContext(r.Context(), "flows: tenant absent on sessions revoke-all")
		h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
		return
	}
	need, err := h.deps.StepUp.Check(r.Context(), tenant, sess, ActionSessionsRevokeAll)
	if err != nil {
		h.deps.Log.ErrorContext(r.Context(), "flows: step-up check failed", "error", err)
		h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
		return
	}
	if need {
		http.Redirect(w, r, publicPath(r, "/account/sessions", "stepup="+ActionSessionsRevokeAll), http.StatusSeeOther)
		return
	}
	if err := h.deps.Revoker.RevokeAllOthers(r.Context(), sess.Subject, sess.ID); err != nil {
		h.deps.Log.ErrorContext(r.Context(), "flows: revoke other sessions failed", "error", err)
		h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
		return
	}
	http.Redirect(w, r, publicPath(r, "/account/sessions", sessionsRevokedNoticeKey+"=all"), http.StatusSeeOther)
}

// deviceLabel renders the stored device metadata: "Chrome · Windows", or the
// one part that is known. A session with neither is "Unknown device" — never
// an empty cell.
func deviceLabel(s contract.SessionSummary) string {
	switch {
	case s.Device.Family != "" && s.Device.OS != "":
		return s.Device.Family + " · " + s.Device.OS
	case s.Device.Family != "":
		return s.Device.Family
	case s.Device.OS != "":
		return s.Device.OS
	default:
		return "Unknown device"
	}
}

// locationLabel renders "City, Country", or "Unknown" when the read model had
// none — which is also what a tenant with authn.session.location.enabled=false
// produces (§18 Q4 = A: the switch is inherited, not rebuilt here).
func locationLabel(s contract.SessionSummary) string {
	if s.Location == nil {
		return "Unknown"
	}
	switch {
	case s.Location.City != "" && s.Location.Country != "":
		return s.Location.City + ", " + s.Location.Country
	case s.Location.City != "":
		return s.Location.City
	case s.Location.Country != "":
		return s.Location.Country
	default:
		return "Unknown"
	}
}

// lastSeen is a coarse relative time (022b §B8 "Last seen"): an exact
// timestamp is more precision than the page needs and more PII than it should
// render.
func lastSeen(t time.Time) string {
	d := time.Since(t)
	switch {
	case d < time.Minute:
		return "now"
	case d < time.Hour:
		return plural(int(d.Minutes()), "min ago", "mins ago")
	case d < 24*time.Hour:
		return plural(int(d.Hours()), "hr ago", "hrs ago")
	default:
		return plural(int(d.Hours()/24), "day ago", "days ago")
	}
}

func plural(n int, one, many string) string {
	if n == 1 {
		return strconv.Itoa(n) + " " + one
	}
	return strconv.Itoa(n) + " " + many
}
