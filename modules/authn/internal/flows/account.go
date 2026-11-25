package flows

import (
	"bytes"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/VinodAtwal/Asmita/libs/tenantconfig"
	"github.com/VinodAtwal/Asmita/libs/ui"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/httperr"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/issuer"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/session"
)

// A14 fixed copy and form ids (032ed §9). Every string is the page's own.
const (
	logoutOthersFormID      = "logout-others"
	logoutEverywhereFormID  = "logout-everywhere"
	logoutEverywhereNote    = "This signs you out on every device, including this one. This can take a moment."
	logoutCountFallback     = "This will sign you out on this device only."
	accountNoticeOthersDone = "Your other sessions were signed out."
	accountNoticeOthersKey  = "notice"
	accountNoticeOthersVal  = "others_signed_out"
)

// handleAccount gates the account centre on a live session (D22) and dispatches
// the shipped sub-pages (033 §5.6, 032ec §11). An unauthenticated visitor is
// sent to the error page — no next= survives anywhere in flows (open-redirect
// surface closed); a store fault denies with 500 (logged, D32).
func (h *handler) handleAccount(w http.ResponseWriter, r *http.Request) {
	sess, err := h.deps.Sessions.Resolve(r)
	if err != nil { // store fault — deny, logged
		h.deps.Log.ErrorContext(r.Context(), "flows: session resolve failed", "error", err)
		h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
		return
	}
	if sess == nil { // D22 unchanged (L1); A16 owns the copy (§11)
		prefix := issuer.PathPrefixFromContext(r.Context())
		http.Redirect(w, r, prefix+"/error?error=login_required", http.StatusFound)
		return
	}
	rest := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/account"), "/")
	switch rest {
	case "":
		h.accountHome(w, r, sess) // B1 — 032ec §6
	case "/profile":
		h.handleAccountProfile(w, r, sess) // B2 — 032ec §7
	case "/password":
		h.handlePassword(w, r, sess) // B3 — 032ec §8
	case "/identifiers":
		h.handleIdentifiers(w, r, sess) // B4 — 032ec §9
	case "/identifiers/confirm":
		h.handleIdentifiersConfirm(w, r, sess) // B4 confirm — 032ec §9.3
	case "/passkeys":
		h.handlePasskeys(w, r, sess) // B5 — 032ec §10
	case "/passkeys/rename":
		h.handlePasskeyRename(w, r, sess) // B5 rename — 032ec §10.3
	case "/passkeys/remove":
		h.handlePasskeyRemove(w, r, sess) // B5 remove — 032ec §10.3
	case "/authenticator":
		h.handleAuthenticator(w, r, sess) // B6 — method switch inside
	case "/backup-codes":
		h.handleBackupCodes(w, r, sess) // B7 — method switch inside
	case "/sessions":
		h.handleAccountSessions(w, r, sess) // B8 — 032ed §6
	case "/apps":
		h.handleAccountApps(w, r, sess) // B9 — 032ed §7
	case "/danger":
		h.handleAccountDanger(w, r, sess) // B10 — 032ed §8
	default:
		httperr.Write(w, http.StatusNotFound, "not_found", "Page not found.")
	}
}

// accountRender is accountPage against any writer, so accountPageStatus can
// buffer a form re-render and still attach an explicit 422.
func (h *handler) accountRender(w io.Writer, r *http.Request, name, title, current string, data any) error {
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

// accountPage renders into the account shell with the shipped nav items (D11).
// accountNavItems() is the single list of routes that exist today; 032e appends.
func (h *handler) accountPage(w http.ResponseWriter, r *http.Request, name, title, current string, data any) error {
	return h.accountRender(w, r, name, title, current, data)
}

// accountPageStatus is accountPage with an explicit status, buffered so a
// render failure still leaves nothing on the wire (the terminal 500 stays
// reachable). Form re-renders use it for 422 (032ea §6.3): ui.Render writes a
// body only, so the status has to be set here rather than by the template.
func (h *handler) accountPageStatus(w http.ResponseWriter, r *http.Request, status int, name, title, current string, data any) error {
	var buf bytes.Buffer
	if err := h.accountRender(&buf, r, name, title, current, data); err != nil {
		return err
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, err := w.Write(buf.Bytes())
	return err
}

// accountNavItems is the account centre's route list (032ec §11, 032ed §12):
// the new self-service pages sit BEFORE the shipped Authenticator/Backup codes
// rows so the order matches 019 §5.3. Danger zone is LAST — the separated item.
func accountNavItems() []ui.NavItem {
	return []ui.NavItem{
		{Label: "Overview", Path: "/account"},
		{Label: "Profile", Path: "/account/profile"},
		{Label: "Password", Path: "/account/password"},
		{Label: "Identifiers", Path: "/account/identifiers"},
		{Label: "Passkeys", Path: "/account/passkeys"},
		{Label: "Authenticator app", Path: "/account/authenticator"},
		{Label: "Backup codes", Path: "/account/backup-codes"},
		{Label: "Sessions", Path: "/account/sessions"},
		{Label: "Connected apps", Path: "/account/apps"},
		{Label: "Danger zone", Path: "/account/danger"},
	}
}

// handleLogout is A14 (032ed §9), extending the 033 A14-lite this-device
// sequence: GET renders the confirm with a session-count summary and three
// escalating actions; POST ends this session, the other sessions, or every
// session. All three are sameOrigin-checked, resolve-first (fault ⇒ 500 with NO
// sweep — a fault must never look like a successful sign-out) and idempotent
// (an already-dead session sweeps and 303s the same way — CVE-2025-12390).
// The RP-initiated interstitial is NOT here (§18 Q1 = A: deferred, §15 C4).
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
		page := ui.LogoutConfirmPage{
			Action:  publicPath(r, "/logout", ""),
			Count:   h.logoutCount(r, sess),
			SignOut: ui.Button{Label: "Sign out", Variant: "primary"},
		}
		if h.deps.Revoker != nil {
			page.SignOutOthers = &ui.Button{Label: "Sign out of other sessions", Variant: "secondary"}
			page.OthersFormID = logoutOthersFormID
		}
		if h.deps.GlobalRevoker != nil {
			page.Everywhere = &ui.Button{Label: "Sign out everywhere", Variant: "danger"}
			page.EverywhereFormID = logoutEverywhereFormID
			page.EverywhereAlert = ui.Alert{Variant: "warning", Body: logoutEverywhereNote}
		}
		if err := h.accountPage(w, r, "logout-confirm", "Sign out?", "", page); err != nil {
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
		switch r.PostFormValue("action") {
		case "", "sign_out":
			if sess != nil {
				if err := h.deps.Sessions.EndSession(r.Context(), sess.ID, "logout"); err != nil {
					h.deps.Log.ErrorContext(r.Context(), "flows: session end failed", "error", err)
					h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
					return
				}
			}
			h.sweepAndSignedOut(w, r)
		case "sign_out_others":
			// Nothing to keep when there is no session — answer as a completed
			// sign-out instead of bouncing to /account and its login gate.
			if sess == nil {
				h.sweepAndSignedOut(w, r)
				return
			}
			if h.deps.Revoker == nil {
				h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
				return
			}
			if err := h.deps.Revoker.RevokeAllOthers(r.Context(), sess.Subject, sess.ID); err != nil {
				h.deps.Log.ErrorContext(r.Context(), "flows: revoke other sessions failed", "error", err)
				h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
				return
			}
			http.Redirect(w, r, publicPath(r, "/account", accountNoticeOthersKey+"="+accountNoticeOthersVal), http.StatusSeeOther)
		case "sign_out_everywhere":
			if h.deps.GlobalRevoker == nil {
				h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
				return
			}
			if sess != nil {
				if err := h.deps.GlobalRevoker.RevokeAllForSubject(r.Context(), sess.Subject); err != nil {
					h.deps.Log.ErrorContext(r.Context(), "flows: global revoke failed", "error", err)
					h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
					return
				}
			}
			h.sweepAndSignedOut(w, r)
		default:
			h.terminalError(w, r, http.StatusBadRequest, "invalid_request", "Unknown action.")
		}
	default:
		h.terminalError(w, r, http.StatusMethodNotAllowed, "invalid_request", "Method not allowed.")
	}
}

// sweepAndSignedOut expires both session-cookie name variants (033 D19) and
// PRGs to the signed-out state.
func (h *handler) sweepAndSignedOut(w http.ResponseWriter, r *http.Request) {
	secure := !h.deps.Insecure
	session.ClearCookie(w, r, session.SessionCookieName(r.Context(), secure), secure)
	http.Redirect(w, r, publicPath(r, "/logout", "state=signed_out"), http.StatusSeeOther)
}

// logoutCount is A14's summary line (032ed §9: a count for every N, N=1
// included). A missing seam or a read fault degrades to the 033 this-device
// sentence rather than blocking the sign-out page: the actions still work and
// no count is claimed that was not read.
func (h *handler) logoutCount(r *http.Request, sess *session.Session) string {
	if h.deps.SessionRead == nil {
		return logoutCountFallback
	}
	sums, err := h.deps.SessionRead.ListSessions(session.WithCurrentSessionID(r.Context(), sess.ID), sess.Subject)
	if err != nil {
		h.deps.Log.ErrorContext(r.Context(), "flows: session count failed", "error", err)
		return logoutCountFallback
	}
	if len(sums) <= 1 {
		return "You're signed in on 1 device."
	}
	return "You're signed in on " + strconv.Itoa(len(sums)) + " devices."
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
