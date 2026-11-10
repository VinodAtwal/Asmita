package flows

import (
	"errors"
	"net/http"
	"time"

	"github.com/VinodAtwal/Asmita/libs/ui"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/issuer"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/opstorage"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/session"
)

// scopeCopy is the static per-scope copy (D13). The four standard scopes are
// protocol constants, not tenant data — no registry, no config, no i18n seam.
var scopeCopy = map[string]string{
	"openid":         "Confirm your identity",
	"profile":        "See your basic profile",
	"email":          "See your email address",
	"offline_access": "Stay signed in",
}

func (h *handler) handleConsent(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		h.consentGET(w, r)
	case http.MethodPost:
		h.consentPOST(w, r)
	default:
		h.terminalError(w, r, http.StatusMethodNotAllowed, "invalid_request", "Method not allowed.")
	}
}

func (h *handler) consentGET(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get(queryParam)
	st, ok := h.loadSignIn(w, r, id) // same guards as loginGET steps 1–4 (C5)
	if !ok {
		return
	}
	if st.Done {
		http.Redirect(w, r, h.deps.Callback(r.Context(), id), http.StatusSeeOther)
		return
	}
	if st.Expired {
		h.terminalErrorNoExit(w, r, http.StatusNotFound, "invalid_request", invalidOrExpired)
		return
	}
	if promptHas(st.Prompt, "none") {
		http.Redirect(w, r, h.deps.Callback(r.Context(), id), http.StatusSeeOther)
		return
	}
	// Deny-closed: no consent page without a proven subject at the consent step.
	if st.Step != "consent" || st.Subject == "" {
		http.Redirect(w, r, publicPath(r, "/login", r.URL.RawQuery), http.StatusSeeOther)
		return
	}
	if !h.needsConsent(r, st) {
		h.finalize(w, r, st)
		return
	}
	if err := h.page(w, r, "consent", consentTitle(st.ClientName), ui.ConsentPage{
		Action: publicPath(r, "/consent", r.URL.RawQuery),
		ReenterLink: ui.Link{
			Href: publicPath(r, "/login", r.URL.RawQuery+"&reenter=1"),
			Text: "Switch",
		},
		IdentifierText: "Signed in as " + st.Identifier,
		Scopes:         scopeRows(st.Scopes),
		Allow: ui.Button{Label: "Allow", Variant: "primary", Type: "submit",
			Name: "action", Value: "allow"},
		Deny: ui.Button{Label: "Deny", Variant: "secondary", Type: "submit",
			Name: "action", Value: "deny"},
	}); err != nil {
		h.deps.Log.ErrorContext(r.Context(), "flows: consent page render failed", "error", err)
		h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
	}
}

func (h *handler) consentPOST(w http.ResponseWriter, r *http.Request) {
	if !sameOrigin(r) {
		h.terminalError(w, r, http.StatusForbidden, "access_denied", "Request blocked.")
		return
	}
	id := r.FormValue(queryParam)
	// N6: the C5 split — the allow/deny branches never run on a failed load.
	st, ok := h.loadSignIn(w, r, id)
	if !ok {
		return
	}
	switch r.PostFormValue("action") {
	case "allow":
		// No step guard (D24): a stale tab replaying allow after completion hits
		// ErrAuthRequestNotFound and follows to the callback (D29).
		h.finalize(w, r, st)
	case "deny":
		tenant, _ := issuer.TenantFromContext(r.Context())
		loc, err := h.deps.SignIn.DenyAuthRequest(r.Context(), tenant, id, "user_denied")
		if err != nil {
			if errors.Is(err, opstorage.ErrAuthRequestNotFound) {
				// No redirect_uri left to build a redirect from (D29), and no
				// live row to exit back to (032c §8 Q7).
				h.terminalErrorNoExit(w, r, http.StatusNotFound, "invalid_request", invalidOrExpired)
				return
			}
			h.deps.Log.ErrorContext(r.Context(), "flows: consent deny failed", "error", err)
			h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
			return
		}
		http.Redirect(w, r, loc, http.StatusSeeOther)
	default:
		h.terminalError(w, r, http.StatusBadRequest, "invalid_request", "Unknown action.")
	}
}

// needsConsent reports whether the consent page must be shown (D8). Every
// failure direction asks — asking can never grant something the user did not
// see (N4: a nil Grants seam is deny-closed).
func (h *handler) needsConsent(r *http.Request, st opstorage.SignInState) bool {
	if promptHas(st.Prompt, "consent") {
		return true
	}
	if h.deps.Grants == nil {
		return true
	}
	ok, err := h.deps.Grants.GrantCovers(r.Context(), st.Subject, st.ClientID, st.Scopes)
	if err != nil {
		h.deps.Log.ErrorContext(r.Context(), "flows: grant lookup failed; asking for consent", "error", err)
		return true
	}
	return !ok
}

// finalize completes the authorization (D17): the row's own subject/AMR/AAL/
// auth_time land on the request in ONE tx, then the browser is sent to the
// engine's callback (absolute — the engine issues the code).
func (h *handler) finalize(w http.ResponseWriter, r *http.Request, st opstorage.SignInState) {
	authTime := time.Now().UTC()
	if st.AuthTime != nil {
		authTime = *st.AuthTime
	}
	acr := acrPassword // achieved AAL 1 — computed from the ROW's achieved
	// proof (032d D10), never from the request's asked-for acr_values (016 §7.6a).
	if st.AAL >= 2 {
		acr = acrMFA
	}
	sess, err := h.deps.SignIn.SetAuthRequestAuthorized(r.Context(), st.Tenant, st.ID, st.Subject,
		st.AMR, acr, st.AAL, authTime, h.deviceInput(r))
	if errors.Is(err, opstorage.ErrAuthRequestNotFound) {
		// D29: another tab completed this first — not an error: follow it to
		// the callback, which answers with the issued code or a terminal error.
		err = nil
	}
	if err != nil {
		h.deps.Log.ErrorContext(r.Context(), "flows: finalize failed", "error", err)
		h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
		return
	}
	if sess.ID != "" { // D6/D8
		maxAge := time.Duration(0)
		if st.RememberSession {
			if d := time.Until(sess.ExpiresAt); d > time.Second {
				maxAge = d
			}
		}
		session.WriteCookie(w, r, session.SessionCookieName(r.Context(), !h.deps.Insecure), sess.ID, maxAge, !h.deps.Insecure)
	}
	http.Redirect(w, r, h.deps.Callback(r.Context(), st.ID), http.StatusSeeOther)
}

// consentTitle names the requesting application for the A5 heading (D12):
// display_name when the client carries one, a generic sentence otherwise —
// never the raw client_id.
func consentTitle(clientName string) string {
	if clientName == "" {
		return "An application wants access"
	}
	return clientName + " wants access"
}

// promptHas reports whether the space-split prompt value list contains want.
func promptHas(prompt []string, want string) bool {
	for _, p := range prompt {
		if p == want {
			return true
		}
	}
	return false
}

// scopeRows maps every requested scope through scopeCopy (D13): known scopes
// get their copy, unknown ones keep the raw name with an empty description and
// are never dropped.
func scopeRows(scopes []string) ui.ConsentScopes {
	rows := make([]ui.Scope, 0, len(scopes))
	for _, sc := range scopes {
		rows = append(rows, ui.Scope{Name: sc, Description: scopeCopy[sc]})
	}
	return ui.ConsentScopes{Scopes: rows}
}
