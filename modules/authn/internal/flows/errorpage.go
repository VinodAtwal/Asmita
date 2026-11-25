package flows

// A15 (auth error, two modes) and A16 (session expired / continue) — 032ed
// §10/§11. Both render through shell-auth; the headline is the shell's h1 from
// a FIXED table, never the raw error code, and the body is either a fixed
// sentence or one of this package's own constants.

import (
	"net/http"
	"net/url"

	"github.com/VinodAtwal/Asmita/libs/ui"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/issuer"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/opstorage"
)

const (
	errorTitleGeneric    = "Something went wrong"
	errorTitleAttributed = "You can't sign in right now"
	errorTitleDenied     = "Access denied"
	errorTitleNotFound   = "Page not found"
	errorTitleExpired    = "Your session has expired"

	errorBodyUnattributable = "We couldn't complete that request. Please try again, or contact your admin."
	errorBodyExpired        = "Sign in again to continue where you left off."
	errorBodyNoRequest      = "Return to the app you were using and try again."
	errorBodyAttributedTail = " couldn't complete the request."
)

// errorTitles is the fixed headline table (§10). An unknown code falls back to
// the generic headline — the raw code is never the page's sentence.
var errorTitles = map[string]string{
	"access_denied":   errorTitleDenied,
	"invalid_request": errorTitleGeneric,
	"server_error":    errorTitleGeneric,
	"not_found":       errorTitleNotFound,
}

// knownAuthError is the closed RFC 6749 §4.1.2.1 enum plus the OIDC
// interaction codes. Only a member may be forwarded to a registered RP, so the
// outbound `error` value can never be caller text (§18 Q3 = A′).
var knownAuthError = map[string]bool{
	"invalid_request":           true,
	"unauthorized_client":       true,
	"access_denied":             true,
	"unsupported_response_type": true,
	"invalid_scope":             true,
	"server_error":              true,
	"temporarily_unavailable":   true,
	"login_required":            true,
	"interaction_required":      true,
	"consent_required":          true,
}

// sessionActionLabels maps the STORED step onto A16's "You were about to: …"
// line (§11). The step comes from the row, never from a request parameter
// (021c §A16 attack 4). An unknown step renders no line.
var sessionActionLabels = map[string]string{
	"identifier": "sign in",
	"credential": "sign in",
	"mfa":        "finish signing in",
	"consent":    "approve this app's access",
	"done":       "finish signing in",
}

// errorVariant picks the alert colour: declining consent is a valid choice
// (amber), red is reserved for genuine faults (021c §A15 design decision).
func errorVariant(code string) string {
	if code == "access_denied" {
		return "warning"
	}
	return "danger"
}

// handleError is A15/A16 (§10/§11): `login_required` renders A16, every other
// code renders A15. Status mapping is unchanged (R9).
func (h *handler) handleError(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		h.terminalError(w, r, http.StatusMethodNotAllowed, "invalid_request", "Method not allowed.")
		return
	}
	code := r.URL.Query().Get("error")
	desc := r.URL.Query().Get("error_description")
	if code == "login_required" {
		h.sessionExpired(w, r)
		return
	}
	h.renderAuthError(w, r, http.StatusBadRequest, code, desc)
}

// renderAuthError is A15's two modes. Attribution requires all three facts from
// the STORE — a live row, a resolvable client, and an exact match of the row's
// stored redirect_uri in that client's allow-list. Nothing here reads a
// destination from the query, and `error_description` is never forwarded.
func (h *handler) renderAuthError(w http.ResponseWriter, r *http.Request, status int, code, desc string) {
	page := ui.ErrorPage{Body: errorBodyUnattributable, Variant: errorVariant(code)}
	// Unattributable is the generic headline for EVERY code (§10's algorithm):
	// the same request with a different `error` value must not read differently,
	// and the code never becomes the page's sentence. `errorTitles` serves the
	// internal-terminal shape in renderError.
	title := errorTitleGeneric
	if st, live := h.liveRequest(r); live && knownAuthError[code] {
		if cl, href, ok := h.clientReturn(r, st, code); ok {
			name := cl.DisplayName
			if name == "" {
				name = cl.ClientID
			}
			title = errorTitleAttributed
			page.Body = name + errorBodyAttributedTail
			page.ReturnTo = &ui.Button{Label: "Return to " + name, Variant: "primary", Href: href}
			page.Details = errorDetails(code, desc)
		}
	}
	h.renderErrorPage(w, r, status, "error", title, page)
}

// sessionExpired is A16 (§11). The pending-action line and the two actions
// render only when a LIVE stored request is in scope; without one the page is
// the banner plus the "return to the app" sentence — no dead link (C3).
func (h *handler) sessionExpired(w http.ResponseWriter, r *http.Request) {
	page := ui.SessionExpiredPage{Fallback: errorBodyNoRequest}
	if st, live := h.liveRequest(r); live {
		page.Action = sessionActionLabels[st.Step]
		page.Continue = &ui.Button{
			Label: "Sign in and continue", Variant: "primary",
			Href: publicPath(r, "/login", url.Values{queryParam: {st.ID}}.Encode()),
		}
		if _, href, ok := h.clientReturn(r, st, "access_denied"); ok {
			page.Cancel = &ui.Button{Label: "Cancel", Href: href}
		}
	}
	h.renderErrorPage(w, r, http.StatusUnauthorized, "session-expired", errorTitleExpired, page)
}

// liveRequest loads the stored auth request named by the query and reports
// whether it is still usable. Absent, unknown, cross-tenant, consumed or
// expired all collapse to false — the caller renders the unattributable branch
// and cannot tell the four apart (U18).
func (h *handler) liveRequest(r *http.Request) (opstorage.SignInState, bool) {
	id := r.URL.Query().Get(queryParam)
	if id == "" || h.deps.SignIn == nil {
		return opstorage.SignInState{}, false
	}
	tenant, ok := issuer.TenantFromContext(r.Context())
	if !ok {
		return opstorage.SignInState{}, false
	}
	st, err := h.deps.SignIn.SignInState(r.Context(), tenant, id)
	if err != nil || st.Done || st.Expired {
		return opstorage.SignInState{}, false
	}
	return st, true
}

// clientReturn builds the outbound RP URL for a live row: the destination is
// the row's STORED redirect_uri, accepted only when it is an exact member of
// the client's registered redirect_uris (§10). `code` is a closed-enum value;
// `state` is the stored row's. error_description never appears here.
func (h *handler) clientReturn(r *http.Request, st opstorage.SignInState, code string) (client clientView, href string, ok bool) {
	if h.deps.Clients == nil {
		return clientView{}, "", false
	}
	cl, err := h.deps.Clients.Client(r.Context(), st.Tenant, st.ClientID)
	if err != nil {
		return clientView{}, "", false
	}
	if !exactMember(st.RedirectURI, cl.RedirectURIs) {
		return clientView{}, "", false
	}
	u, err := url.Parse(st.RedirectURI)
	if err != nil || !u.IsAbs() {
		return clientView{}, "", false
	}
	q := u.Query()
	q.Set("error", code)
	if st.State == "" {
		q.Del("state")
	} else {
		q.Set("state", st.State)
	}
	u.RawQuery = q.Encode()
	return clientView{ClientID: cl.ClientID, DisplayName: cl.DisplayName}, u.String(), true
}

// clientView is the two fields A15 renders from the seam — a local mirror so
// this file does not spread the contract type through the render helpers.
type clientView struct {
	ClientID    string
	DisplayName string
}

// exactMember is the allow-list test: no prefix, no host comparison, no
// wildcard (§10).
func exactMember(want string, allowed []string) bool {
	if want == "" {
		return false
	}
	for _, a := range allowed {
		if a == want {
			return true
		}
	}
	return false
}

// errorDetails is A15's collapsed developer block (attributable only): the
// engine-supplied code and description, never the page's headline.
func errorDetails(code, desc string) []ui.ErrorDetail {
	d := []ui.ErrorDetail{{Label: "error", Value: code}}
	if desc != "" {
		d = append(d, ui.ErrorDetail{Label: "error_description", Value: desc})
	}
	return d
}
