package flows

import (
	"bytes"
	"io"
	"net/http"
	"net/url"

	"github.com/VinodAtwal/Asmita/libs/tenantconfig"
	"github.com/VinodAtwal/Asmita/libs/ui"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/issuer"
)

// tryAgain is the one constant server-fault description (D27): an outage never
// borrows the user-input "invalid or expired" copy.
const tryAgain = "Something went wrong. Please try again."

// page renders one auth page through shell-auth. Any error (missing nonce,
// unknown partial, branding failure) becomes a terminal 500 — ui.Render
// buffers, so nothing partial is ever written (D32).
func (h *handler) page(w http.ResponseWriter, r *http.Request, name, title string, data any) error {
	return h.renderPage(w, r, name, title, data)
}

// renderPage is page against any writer, so pageStatus can buffer a form
// re-render and still attach an explicit status.
func (h *handler) renderPage(w io.Writer, r *http.Request, name, title string, data any) error {
	eff, _ := tenantconfig.EffectiveFromContext(r.Context())
	brand, err := ui.BrandingFrom(eff) // zero Effective ⇒ ui.DefaultBranding()
	if err != nil {
		return err
	}
	return ui.Render(w, "shell-auth", name, ui.Page{
		Title: title, Branding: brand, Nonce: ui.NonceFromContext(r.Context()),
		Data: data,
		Nav:  ui.NavState{Base: issuer.PathPrefixFromContext(r.Context()), Current: navCurrent(name)},
	})
}

// pageStatus is page with an explicit status, buffered so a render failure
// still leaves nothing on the wire (the terminal 500 stays reachable). Form
// re-renders use it for 422 (032ea §6.3): ui.Render writes a body only, so the
// status has to be set here rather than by the template.
func (h *handler) pageStatus(w http.ResponseWriter, r *http.Request, status int, name, title string, data any) error {
	var buf bytes.Buffer
	if err := h.renderPage(&buf, r, name, title, data); err != nil {
		return err
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, err := w.Write(buf.Bytes())
	return err
}

// navCurrent maps the *template define* name to the tenant-relative route
// shell-auth gates its links on. It is NOT the file name: ui.Render resolves
// the page with base.Lookup(name), and `{{define "login"}}` lives in
// templates/pages/login.html (R1 — passing "login.html" ⇒ ErrUndefinedPage).
func navCurrent(name string) string {
	switch name {
	case "login":
		return "/login"
	case "consent":
		return "/consent"
	case "recover", "recover-confirm", "recover-done":
		return "/recover"
	case "error", "session-expired":
		// A15/A16 render in shell-auth, whose "Back to sign-in" link points at
		// bare /login — which 404s without a live id (032c §8 Q7). Marking
		// /login current is how the shell suppresses that dead link (§15 C19);
		// "Forgot your password?" stays, because /recover is always live.
		return "/login"
	default:
		return "" // no shell link is marked current for an unknown page
	}
}

// publicPath builds a browser-facing URL for a tenant-relative route, using
// the prefix mount put on the context (D3) — never r.URL.Path, which mount may
// have stripped.
func publicPath(r *http.Request, route, query string) string {
	p := issuer.PathPrefixFromContext(r.Context()) + route
	if query != "" {
		p += "?" + query
	}
	return p
}

// terminalError renders error.html buffered with an explicit status (D15/R11):
// the body is built first, so a template failure can never leave a half-written
// response behind. code/desc are this package's own constants, never request
// input — the page cannot reflect or redirect anywhere a caller controls.
//
// The exit link is live-request-aware (032c §8 Q7, option A): an authRequestID
// in scope (query or body) links back to that request's login step; without
// one the link is omitted — bare /login answers 404, so a link there would be
// a loop, not an exit.
func (h *handler) terminalError(w http.ResponseWriter, r *http.Request, status int, code, desc string) {
	h.renderError(w, r, status, code, desc, exitURL(r, r.FormValue(queryParam)))
}

// terminalErrorNoExit is terminalError for errors whose exit would loop: an
// absent, unknown or expired authRequestID has no /login step to return to
// (load failures, consumed rows). Callers that know the row is live keep
// terminalError — the id in scope resolves to a real step.
func (h *handler) terminalErrorNoExit(w http.ResponseWriter, r *http.Request, status int, code, desc string) {
	h.renderError(w, r, status, code, desc, "")
}

// exitURL builds the exit href: /login?authRequestID=<id> for a live id,
// empty when none is in scope (error.html omits the link on empty).
func exitURL(r *http.Request, id string) string {
	if id == "" {
		return ""
	}
	return publicPath(r, "/login", url.Values{queryParam: {id}}.Encode())
}

// renderError is A15's internal-terminal shape (032ed §10): every one of the
// terminalError* call sites lands here, so the human-headline rule holds for
// all of them rather than just /error. The body is the caller's own constant
// description; the headline comes from the fixed title table, never the code.
// The exit link is live-request-aware (032c §8 Q7, option A): an authRequestID
// that resolves to a real step links back to it; otherwise it is omitted,
// because bare /login 404s.
func (h *handler) renderError(w http.ResponseWriter, r *http.Request, status int, code, desc, signInURL string) {
	title := errorTitles[code]
	if title == "" {
		title = errorTitleGeneric
	}
	page := ui.ErrorPage{Body: desc, Variant: errorVariant(code)}
	if signInURL != "" {
		page.BackLink = &ui.Link{Href: signInURL, Text: "Back to sign in"}
	}
	h.renderErrorPage(w, r, status, "error", title, page)
}

// renderErrorPage renders an error page buffered with an explicit status: the
// body is built first, so a template failure can never leave a half-written
// response behind — the caller-visible outcome is a bare 500 instead.
func (h *handler) renderErrorPage(w http.ResponseWriter, r *http.Request, status int, name, title string, data any) {
	var buf bytes.Buffer
	if err := h.renderPage(&buf, r, name, title, data); err != nil {
		http.Error(w, "error", http.StatusInternalServerError) // nothing written yet
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write(buf.Bytes())
}
