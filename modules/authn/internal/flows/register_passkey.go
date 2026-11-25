package flows

import (
	"net/http"

	"github.com/VinodAtwal/Asmita/libs/ui"
)

// passkeyGET renders A8 (021b §A8). The confirmation state is reached with
// ?created=1 — client-asserted display, deliberately with no seam to verify
// that a ceremony just completed (032ea §11 C25): the page is advisory copy,
// and every real guarantee lives in the credential row the ceremony wrote.
func (h *handler) passkeyGET(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.registrationSession(w, r); !ok {
		return
	}
	// A8 is only part of the flow when the tenant can actually serve a
	// ceremony. Reached directly with passkeys disabled, it must not render an
	// offer whose create hook has no route behind it — take the terminal exit
	// instead (same posture as nextRegistrationStep).
	if !h.deps.PasskeyGate.Enabled {
		h.nextAfterProfile(w, r)
		return
	}
	confirm := r.URL.Query().Get("created") == "1"
	created := r.URL.Query()
	created.Set("created", "1")
	page := ui.RegisterPasskeyPage{
		Action: publicPath(r, "/register/passkey", r.URL.RawQuery),
		Skip:   ui.Button{Label: "Skip for now", Variant: "secondary", Type: "submit", Name: "action", Value: "skip"},
		Continue: ui.Button{Label: "Continue", Variant: "primary", Type: "submit",
			Name: "action", Value: "continue"},
		Create:     ui.Button{Label: "Create a passkey"},
		Confirm:    confirm,
		CreatedURL: publicPath(r, "/register/passkey", created.Encode()),
	}
	if err := h.page(w, r, "register-passkey", "Add a passkey for faster sign-in", page); err != nil {
		h.renderFail(w, r, "register-passkey", err)
	}
}

// passkeyPOST is A8's only transition. Both actions hand off to the terminal
// nextAfterProfile — never nextRegistrationStep, which would loop back here
// while passkeys are enabled (032ea §6.4a).
func (h *handler) passkeyPOST(w http.ResponseWriter, r *http.Request) {
	if !sameOrigin(r) {
		h.terminalError(w, r, http.StatusForbidden, "access_denied", "Request blocked.")
		return
	}
	if err := r.ParseForm(); err != nil {
		h.terminalError(w, r, http.StatusBadRequest, "invalid_request", "Malformed form.")
		return
	}
	if _, ok := h.registrationSession(w, r); !ok {
		return
	}
	if !h.deps.PasskeyGate.Enabled {
		h.nextAfterProfile(w, r)
		return
	}
	switch r.PostFormValue("action") {
	case "skip", "continue":
		h.nextAfterProfile(w, r)
	default:
		h.terminalError(w, r, http.StatusBadRequest, "invalid_request", "Unknown action.")
	}
}
