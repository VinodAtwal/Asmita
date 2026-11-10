package flows

import (
	"html/template"
	"net/http"
	"strings"

	"github.com/VinodAtwal/Asmita/libs/tenantconfig"
	"github.com/VinodAtwal/Asmita/libs/ui"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/httperr"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/issuer"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/session"
)

// handleAccount gates the account centre on a live session (D22) and dispatches
// the shipped sub-pages (033 §5.6). An unauthenticated visitor is sent to the
// error page — no next= survives anywhere in flows (open-redirect surface
// closed); a store fault denies with 500 (logged, D32).
func (h *handler) handleAccount(w http.ResponseWriter, r *http.Request) {
	sess, err := h.deps.Sessions.Resolve(r)
	if err != nil { // store fault — deny, logged
		h.deps.Log.ErrorContext(r.Context(), "flows: session resolve failed", "error", err)
		h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
		return
	}
	if sess == nil { // D22 unchanged (L1)
		prefix := issuer.PathPrefixFromContext(r.Context())
		http.Redirect(w, r, prefix+"/error?error=login_required&error_description=Sign%20in%20first.", http.StatusFound)
		return
	}
	rest := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/account"), "/")
	switch rest {
	case "":
		h.accountHome(w, r, sess)
	case "/authenticator":
		h.handleAuthenticator(w, r, sess) // B6 — method switch inside
	case "/backup-codes":
		h.handleBackupCodes(w, r, sess) // B7 — method switch inside
	default:
		httperr.Write(w, http.StatusNotFound, "not_found", "Page not found.")
	}
}

// accountPage renders into the account shell with the SHIPPED nav items (D11).
// accountNavItems() is the single list of routes that exist today; 032e appends.
func (h *handler) accountPage(w http.ResponseWriter, r *http.Request, name, title, current string, data any) error {
	eff, _ := tenantconfig.EffectiveFromContext(r.Context())
	brand, err := ui.BrandingFrom(eff)
	if err != nil {
		return err
	}
	prefix := issuer.PathPrefixFromContext(r.Context())
	return ui.Render(w, "shell-account", name, ui.Page{
		Title: title, Branding: brand, Nonce: ui.NonceFromContext(r.Context()), Data: data,
		Nav: ui.NavState{Base: prefix, Current: current, Items: accountNavItems()},
	})
}

func accountNavItems() []ui.NavItem {
	return []ui.NavItem{
		{Label: "Overview", Path: "/account"},
		{Label: "Authenticator app", Path: "/account/authenticator"},
		{Label: "Backup codes", Path: "/account/backup-codes"},
	}
}

// accountHome is the landing (033 §5.6): h1 "Your account", one a-panel per
// shipped non-overview page, footer help line. No identity text (L5) and no
// status queries (rule 10 — the real cards live on B6/B7); sess is carried
// for the 032e B8 identity line, unused here by design.
func (h *handler) accountHome(w http.ResponseWriter, r *http.Request, sess *session.Session) {
	_ = sess
	panels := make([]ui.Panel, 0, 2)
	for _, p := range []struct{ name, summary, target string }{
		{"Authenticator app", "Set up a second sign-in step with your phone's authenticator app.", "/account/authenticator"},
		{"Backup codes", "Generate one-time codes to recover access if you lose your device.", "/account/backup-codes"},
	} {
		link, err := ui.RenderPartial("a-link", ui.Link{Href: publicPath(r, p.target, ""), Text: "Open " + p.name})
		if err != nil {
			h.deps.Log.ErrorContext(r.Context(), "flows: account panel link render failed", "error", err)
			h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
			return
		}
		panels = append(panels, ui.Panel{Heading: p.name, Body: template.HTML("<p>"+p.summary+"</p>") + link})
	}
	if err := h.accountPage(w, r, "account-home", "Your account", "/account", ui.AccountHomePage{Panels: panels}); err != nil {
		h.deps.Log.ErrorContext(r.Context(), "flows: account landing render failed", "error", err)
		h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
	}
}

// handleLogout is the A14-lite this-device sequence (033 D19): GET renders
// the confirm (account shell) or — with no live session — the signed-out
// state directly (shell-auth); POST ends the session, sweeps the session
// cookie pair and PRGs to the signed-out state (idempotent, cookie-
// independent — CVE-2025-12390). A store fault NEVER looks like success: no
// sweep, 500. The sweep is ClearCookie(SessionCookieName) which expires both
// name variants (D19); /end_session cookie clearing is not here.
func (h *handler) handleLogout(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		sess, err := h.deps.Sessions.Resolve(r)
		if err != nil {
			h.deps.Log.ErrorContext(r.Context(), "flows: session resolve failed", "error", err)
			h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
			return
		}
		if sess == nil {
			h.signedOut(w, r)
			return
		}
		if err := h.accountPage(w, r, "logout-confirm", "Sign out?", "", nil); err != nil {
			h.deps.Log.ErrorContext(r.Context(), "flows: logout confirm render failed", "error", err)
			h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
		}
	case http.MethodPost:
		if !sameOrigin(r) {
			h.terminalError(w, r, http.StatusForbidden, "access_denied", "Request blocked.")
			return
		}
		sess, err := h.deps.Sessions.Resolve(r)
		if err != nil { // fault ⇒ 500, NO sweep
			h.deps.Log.ErrorContext(r.Context(), "flows: session resolve failed", "error", err)
			h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
			return
		}
		if sess != nil {
			if err := h.deps.Sessions.EndSession(r.Context(), sess.ID, "logout"); err != nil {
				h.deps.Log.ErrorContext(r.Context(), "flows: session end failed", "error", err)
				h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
				return
			}
		}
		secure := !h.deps.Insecure
		session.ClearCookie(w, r, session.SessionCookieName(r.Context(), secure), secure)
		http.Redirect(w, r, publicPath(r, "/logout", "state=signed_out"), http.StatusSeeOther)
	default:
		h.terminalError(w, r, http.StatusMethodNotAllowed, "invalid_request", "Method not allowed.")
	}
}

// signedOut renders the post-logout state in shell-auth (no account nav —
// its links would dead-end). No exit link: bare /login answers 404 (032c),
// so a link there would be a loop, not an exit.
func (h *handler) signedOut(w http.ResponseWriter, r *http.Request) {
	if err := h.page(w, r, "signed-out", "Signed out", nil); err != nil {
		h.deps.Log.ErrorContext(r.Context(), "flows: signed-out render failed", "error", err)
		h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
	}
}
