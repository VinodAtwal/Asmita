package flows

// B9 — connected apps (032ed §7). The grant list is subject-scoped by
// construction, exactly like B8's sessions.

import (
	"errors"
	"html/template"
	"net/http"
	"strconv"

	"github.com/VinodAtwal/Asmita/libs/ui"
	"github.com/VinodAtwal/Asmita/modules/authn/contract"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/httperr"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/issuer"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/session"
)

const (
	appsNoticeRevoked = "Access revoked. The app can no longer use your account."
	appsEmptyHeading  = "No apps have access to your account"
	appsEmptyBody     = "When you sign in to an app, it will appear here so you can review or revoke its access."
	appsDateLayout    = "2 Jan 2006"
)

// errSeamAbsent marks a deny-closed page state: the read seam is not wired, so
// the page renders its error alert rather than an empty list that would read
// as "nothing to see".
var errSeamAbsent = errors.New("flows: read seam absent")

// handleAccountApps dispatches B9 (§7).
func (h *handler) handleAccountApps(w http.ResponseWriter, r *http.Request, sess *session.Session) {
	switch r.Method {
	case http.MethodGet:
		h.appsGET(w, r, sess)
	case http.MethodPost:
		h.appsPOST(w, r, sess)
	default:
		h.terminalError(w, r, http.StatusMethodNotAllowed, "invalid_request", "Method not allowed.")
	}
}

func (h *handler) appsGET(w http.ResponseWriter, r *http.Request, sess *session.Session) {
	page := ui.AccountAppsPage{Action: publicPath(r, "/account/apps", "")}
	if r.URL.Query().Get("revoked") == "1" {
		page.Notice = appsNoticeRevoked
	}
	grants, err := h.listGrants(r, sess)
	if err != nil {
		if !errors.Is(err, errSeamAbsent) {
			h.deps.Log.ErrorContext(r.Context(), "flows: list grants failed", "error", err)
		}
		page.Alert = ui.Alert{Variant: "danger", Body: accountRowFailed}
		h.renderApps(w, r, page)
		return
	}
	if len(grants) == 0 {
		page.Empty = &ui.EmptyState{Heading: appsEmptyHeading, Body: appsEmptyBody}
		h.renderApps(w, r, page)
		return
	}
	page.Rows = make([]ui.AccountAppRow, 0, len(grants))
	for i, g := range grants {
		name := g.ClientName
		if name == "" {
			name = g.ClientID
		}
		// Index-based ids: a client_id is an opaque registered string and an
		// HTML id must be a single token, so it never becomes the id here.
		formID := "revoke-app-" + strconv.Itoa(i)
		lastUsed := "—" // 022b §B9: never a fabricated date
		if g.LastUsedAt != nil {
			lastUsed = g.LastUsedAt.Format(appsDateLayout)
		}
		page.Rows = append(page.Rows, ui.AccountAppRow{
			ClientID:     g.ClientID,
			Name:         name,
			Scopes:       scopeRows(g.Scopes),
			AuthorizedAt: g.AuthorizedAt.Format(appsDateLayout),
			LastUsed:     lastUsed,
			FormID:       formID,
			Confirm: ui.ConfirmDialog{
				ID:           "confirm-" + formID,
				Title:        "Revoke access?",
				Body:         dialogBody("You'll be signed out of ", name, " and it will lose access to your account."),
				ConfirmLabel: "Revoke access",
				Form:         formID,
				Danger:       true,
			},
		})
	}
	h.renderApps(w, r, page)
}

func (h *handler) renderApps(w http.ResponseWriter, r *http.Request, page ui.AccountAppsPage) {
	su := readStepUp(r)
	stepUp, err := h.stepUpModal(r, su)
	if err != nil {
		h.deps.Log.ErrorContext(r.Context(), "flows: step-up modal render failed", "error", err)
		h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
		return
	}
	page.StepUp = stepUp
	// D14 (033): ?stepup=done shows the fixed confirmation notice (app revoke's
	// resume path) — the modal is gone, this tells the user to re-trigger.
	if su.Notice != "" {
		page.Notice = su.Notice
	}
	if err := h.accountPage(w, r, "account-apps", "Connected apps", "/account/apps", page); err != nil {
		h.deps.Log.ErrorContext(r.Context(), "flows: apps render failed", "error", err)
		h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
	}
}

func (h *handler) appsPOST(w http.ResponseWriter, r *http.Request, sess *session.Session) {
	if !sameOrigin(r) {
		h.terminalError(w, r, http.StatusForbidden, "access_denied", "Request blocked.")
		return
	}
	if r.PostFormValue("action") != "revoke" {
		h.terminalError(w, r, http.StatusBadRequest, "invalid_request", "Unknown action.")
		return
	}
	if h.deps.Revoker == nil {
		h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
		return
	}
	clientID := r.PostFormValue("client_id")
	// Ownership first: a client the subject never granted is a 404 for
	// everybody, so the page is no cross-subject probe channel (I6).
	grants, err := h.listGrants(r, sess)
	if err != nil {
		h.deps.Log.ErrorContext(r.Context(), "flows: list grants failed", "error", err)
		h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
		return
	}
	owned := false
	for _, g := range grants {
		if g.ClientID == clientID {
			owned = true
			break
		}
	}
	if !owned {
		httperr.Write(w, http.StatusNotFound, "not_found", "Page not found.")
		return
	}
	tenant, ok := issuer.TenantFromContext(r.Context())
	if !ok {
		h.deps.Log.ErrorContext(r.Context(), "flows: tenant absent on apps revoke")
		h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
		return
	}
	need, err := h.deps.StepUp.Check(r.Context(), tenant, sess, ActionConnectedAppsRevoke)
	if err != nil {
		h.deps.Log.ErrorContext(r.Context(), "flows: step-up check failed", "error", err)
		h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
		return
	}
	if need {
		http.Redirect(w, r, publicPath(r, "/account/apps", "stepup="+ActionConnectedAppsRevoke), http.StatusSeeOther)
		return
	}
	if err := h.deps.Revoker.RevokeGrant(r.Context(), sess.Subject, clientID); err != nil {
		h.deps.Log.ErrorContext(r.Context(), "flows: revoke grant failed", "error", err)
		h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
		return
	}
	http.Redirect(w, r, publicPath(r, "/account/apps", "revoked=1"), http.StatusSeeOther)
}

// listGrants is the one read both the GET and the POST's ownership check use,
// so the page and the action can never disagree about what is revocable.
func (h *handler) listGrants(r *http.Request, sess *session.Session) ([]contract.GrantSummary, error) {
	if h.deps.SessionRead == nil {
		return nil, errSeamAbsent
	}
	return h.deps.SessionRead.ListGrants(r.Context(), sess.Subject)
}

// dialogBody escapes a fixed sentence that has to carry a registered app name:
// the name is data, the sentence around it is ours.
func dialogBody(prefix, name, suffix string) template.HTML {
	return template.HTML(template.HTMLEscapeString(prefix + name + suffix))
}
