package flows

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/VinodAtwal/Asmita/libs/tenantconfig"
	"github.com/VinodAtwal/Asmita/libs/ui"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/issuer"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/mfa"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/notify"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/opstorage"
	directorycontract "github.com/VinodAtwal/Asmita/modules/directory/contract"
)

const (
	loginRateLimit  = 10
	loginRateWindow = 5 * time.Minute
	loginRetryAfter = "300"

	// mfaRateLimit/mfaRateWindow bound second-factor attempts per subject
	// (032d §5.9) — a separate limiter instance from the login one.
	mfaRateLimit  = 10
	mfaRateWindow = 5 * time.Minute
	mfaRetryAfter = "300"

	// identifierLabel is "Email or username" — Q4's fixed default; Q4=B
	// (rejected 2026-10-28) would make it per-tenant later.
	identifierLabel = "Email or username"

	invalidOrExpired = "This sign-in link is invalid or has expired."
)

// a1ErrorCodes is the error copy for step "identifier" (D26, N2): one map per
// step, so a stale invalid_credentials never appears on A1.
var a1ErrorCodes = map[string]string{
	"identifier_required": "Enter your email or username.",
	"identifier_invalid":  "Enter a valid email address.", // set only by the length/control-char rule
}

// a2ErrorCodes is the error copy for step "credential".
var a2ErrorCodes = map[string]string{
	"invalid_credentials": "Email or password is incorrect.",
}

func (h *handler) loginGET(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get(queryParam)
	st, ok := h.loadSignIn(w, r, id)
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
	// D28 prompt=none read guard: no interaction, no row write — the engine's
	// callback resolves it (interaction_required for a non-Done request).
	if promptHas(st.Prompt, "none") {
		http.Redirect(w, r, h.deps.Callback(r.Context(), id), http.StatusSeeOther)
		return
	}
	// D25 reenter=1: pure display flag — A1 from any non-done step, no row
	// write (a GET never mutates, so no CSRF defence is needed).
	if r.URL.Query().Get("reenter") == "1" && st.Step != "done" {
		h.renderA1(w, r, st, a1ErrorCodes[st.LastError])
		return
	}
	switch st.Step {
	case "consent":
		http.Redirect(w, r, publicPath(r, "/consent", r.URL.RawQuery), http.StatusSeeOther)
	case "identifier":
		h.renderA1(w, r, st, a1ErrorCodes[st.LastError])
	case "credential":
		// D21 deny-closed: only the password method reaches A2 — 032d's other
		// methods must never fall into a password fallback. The step is
		// unusable, so /login?authRequestID would re-render this same page: no
		// exit link (032c §8 Q7).
		if st.Method != "password" {
			h.terminalErrorNoExit(w, r, http.StatusNotFound, "invalid_request", invalidOrExpired)
			return
		}
		h.renderA2(w, r, st)
	default:
		// M3 (032d): a live row at any other step (mfa / enrol_*) resolves
		// through the rewritten redirectToStep — the error page's own exit
		// link points at /login?authRequestID, so a terminal 404 here would
		// recreate the dead-end loop 032c §8 Q7 eliminated. Only a consumed
		// or unknown row reaches the 404 above (Expired/Done guards).
		h.redirectToStep(w, r, st)
	}
}

func (h *handler) loginPOST(w http.ResponseWriter, r *http.Request) {
	if !sameOrigin(r) {
		h.terminalError(w, r, http.StatusForbidden, "access_denied", "Request blocked.")
		return
	}
	id := r.FormValue(queryParam) // query + body (R7)
	st, ok := h.loadSignIn(w, r, id)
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
	switch r.PostFormValue("action") {
	case "continue":
		h.continueStep(w, r, st)
	case "verify":
		if st.Step != "credential" {
			// Stale tab (D24): the row already moved on — follow it, untouched.
			h.redirectToStep(w, r, st)
			return
		}
		h.verifyStep(w, r, st)
	default:
		h.terminalError(w, r, http.StatusBadRequest, "invalid_request", "Unknown action.")
	}
}

// loadSignIn reads the pending request with the C5 failure split: id=="" and
// ErrAuthRequestNotFound are user-input 404s; a nil store or any other error is
// a server fault 500 (D32/D27 — never the "invalid or expired" copy). Every
// branch answers with terminalErrorNoExit: a load failure means the id does not
// resolve to a step, so an exit link to /login?authRequestID would loop (032c
// §8 Q7). It reports ok=false when it has already answered.
func (h *handler) loadSignIn(w http.ResponseWriter, r *http.Request, id string) (opstorage.SignInState, bool) {
	if id == "" {
		h.terminalErrorNoExit(w, r, http.StatusNotFound, "invalid_request", invalidOrExpired)
		return opstorage.SignInState{}, false
	}
	if h.deps.SignIn == nil {
		h.terminalErrorNoExit(w, r, http.StatusInternalServerError, "server_error", tryAgain)
		return opstorage.SignInState{}, false
	}
	tenant, ok := issuer.TenantFromContext(r.Context())
	if !ok {
		h.terminalErrorNoExit(w, r, http.StatusInternalServerError, "server_error", tryAgain)
		return opstorage.SignInState{}, false
	}
	st, err := h.deps.SignIn.SignInState(r.Context(), tenant, id)
	if err != nil {
		if errors.Is(err, opstorage.ErrAuthRequestNotFound) {
			h.terminalErrorNoExit(w, r, http.StatusNotFound, "invalid_request", invalidOrExpired)
			return opstorage.SignInState{}, false
		}
		h.deps.Log.ErrorContext(r.Context(), "flows: sign-in state load failed", "error", err)
		h.terminalErrorNoExit(w, r, http.StatusInternalServerError, "server_error", tryAgain)
		return opstorage.SignInState{}, false
	}
	return st, true
}

// continueStep records the identifier and enters the credential step. It is
// unguarded (D24): identifier, credential and consent alike may re-enter, which
// is what makes A5's [Switch] converge back to A1→A2.
func (h *handler) continueStep(w http.ResponseWriter, r *http.Request, st opstorage.SignInState) {
	tenant, _ := issuer.TenantFromContext(r.Context())
	identifier := strings.TrimSpace(r.PostFormValue("identifier"))
	patch := opstorage.SignInStep{Identifier: &identifier}
	switch {
	case identifier == "":
		code := "identifier_required"
		patch.LastError = &code
	case len(identifier) > 254 || hasControlChar(identifier):
		code := "identifier_invalid"
		patch.LastError = &code
	default:
		step := "credential"
		method := "password"
		attempts := 0
		clearErr := ""
		patch.Step = &step
		patch.Method = &method
		patch.Attempts = &attempts
		patch.LastError = &clearErr
	}
	if err := h.deps.SignIn.UpdateSignIn(r.Context(), tenant, st.ID, patch); err != nil {
		if errors.Is(err, opstorage.ErrAuthRequestNotFound) {
			// C4: consumed/expired/purged under us — the engine's callback
			// resolves whatever state the row is in now (D29 treatment).
			http.Redirect(w, r, h.deps.Callback(r.Context(), st.ID), http.StatusSeeOther)
			return
		}
		h.deps.Log.ErrorContext(r.Context(), "flows: sign-in identifier write failed", "error", err)
		h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
		return
	}
	// 303 /login always (§5.7 `continue` row): the next GET re-reads the row
	// and renders A2 on success, A1 with the field error on failure.
	http.Redirect(w, r, publicPath(r, "/login", r.URL.RawQuery), http.StatusSeeOther)
}

// verifyStep checks the password. Three branches, never two (D27): success,
// ErrInvalidCredentials, and a directory outage that counts nothing.
func (h *handler) verifyStep(w http.ResponseWriter, r *http.Request, st opstorage.SignInState) {
	tenant, _ := issuer.TenantFromContext(r.Context())
	// D9: the limiter answers 429 directly — the row stays untouched so no
	// state goes stale and the window expiry always frees the key.
	if !h.deps.LoginLimiter.Allow(loginKey(tenant.ID, st.Identifier)) {
		w.Header().Set("Retry-After", loginRetryAfter)
		h.terminalError(w, r, http.StatusTooManyRequests, "slow_down",
			"Too many attempts. Please wait a few minutes and try again.")
		// 034b §3.1 F3: the throttle row (audit + paired event, own tx) is
		// written AFTER the 429 stands — a write failure is logged and NEVER
		// promoted to a 500 (a throttle must not become a server error).
		if err := h.deps.SignIn.RecordLoginFailure(r.Context(), tenant, st.ID, "rate_limited",
			notify.Fingerprint(st.Identifier)); err != nil {
			h.deps.Log.ErrorContext(r.Context(), "flows: login throttle audit write failed", "error", err)
		}
		return
	}
	if h.deps.Credentials == nil {
		h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
		return
	}
	password := r.PostFormValue("password")
	subject, err := h.deps.Credentials.VerifyPassword(r.Context(), tenant.ID, st.Identifier, password)
	switch {
	case err == nil:
		proof := opstorage.SignInProof{
			Subject: subject, AMR: []string{amrPassword}, AAL: 1,
			AuthTime: time.Now().UTC(), NextStep: "consent",
		}
		// M1 (032d critic round 2): ok=false (config resolution outage —
		// confres returns (zero, false), mount leaves the ctx unset) must
		// never decode as "MFA off": the confres contract is deny-by-absence,
		// and FromEffective's zero-value default is the *insecure* direction.
		eff, ok := tenantconfig.EffectiveFromContext(r.Context())
		if !ok {
			h.deps.Log.ErrorContext(r.Context(), "flows: effective config absent at password success")
			h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
			return
		}
		pol := mfa.FromEffective(eff)
		if pol.Required {
			if !pol.TOTPEnabled {
				// D10 deny-closed: misconfigured tenant — no factor available.
				h.deps.Log.ErrorContext(r.Context(), "flows: mfa required but totp disabled",
					"tenant", tenant.ID)
				h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
				return
			}
			if h.deps.MFA == nil { // D13: policy requires ⇒ seam mandatory
				h.deps.Log.ErrorContext(r.Context(), "flows: MFA seam nil under required policy")
				h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
				return
			}
			enrolled, err := h.deps.MFA.HasVerifiedSecret(r.Context(), tenant, subject)
			if err != nil {
				h.deps.Log.ErrorContext(r.Context(), "flows: enrolment lookup failed", "error", err)
				h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
				return
			}
			if enrolled {
				if h.mfaRemembered(r, tenant, subject) {
					proof.NextStep = "consent" // remembered device: skip ONLY the challenge (D18)
				} else {
					proof.NextStep = "mfa"
				}
			} else {
				proof.NextStep = "enrol_totp" // D2 interposition — remember NEVER skips enrolment
			}
		}
		if r.FormValue("remember") == "1" { // D9 — opt-in only; unchecked writes nothing
			v := true
			if err := h.deps.SignIn.UpdateSignIn(r.Context(), tenant, st.ID,
				opstorage.SignInStep{RememberSession: &v}); err != nil {
				h.deps.Log.ErrorContext(r.Context(), "flows: remember_session patch failed", "error", err)
				// non-fatal: the preference degrades to a browser-session cookie (safe direction)
			}
		}
		if err := h.deps.SignIn.SetSignInProof(r.Context(), tenant, st.ID, proof); err != nil {
			if errors.Is(err, opstorage.ErrAuthRequestNotFound) {
				http.Redirect(w, r, h.deps.Callback(r.Context(), st.ID), http.StatusSeeOther)
				return
			}
			h.deps.Log.ErrorContext(r.Context(), "flows: sign-in proof write failed", "error", err)
			h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
			return
		}
		http.Redirect(w, r, publicPath(r, stepRoute(proof.NextStep), r.URL.RawQuery), http.StatusSeeOther)
	case errors.Is(err, directorycontract.ErrInvalidCredentials):
		attempts := st.Attempts + 1
		// 034b §3.1 F1: attempt patch + authn.login.failed audit + paired
		// authn.v1.login.failed fact in ONE tx (rule 3, Q-A6=B); error
		// handling mirrors the UpdateSignIn call it replaces.
		if err := h.deps.SignIn.FailSignInAttempt(r.Context(), tenant, st.ID, "invalid_credentials",
			attempts, notify.Fingerprint(st.Identifier)); err != nil {
			if errors.Is(err, opstorage.ErrAuthRequestNotFound) {
				http.Redirect(w, r, h.deps.Callback(r.Context(), st.ID), http.StatusSeeOther)
				return
			}
			h.deps.Log.ErrorContext(r.Context(), "flows: sign-in attempt write failed", "error", err)
			h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
			return
		}
		http.Redirect(w, r, publicPath(r, "/login", r.URL.RawQuery), http.StatusSeeOther)
	default:
		// Directory outage (D27): NO attempt increment, NO proof, NO step
		// change — never folded into invalid_credentials.
		h.deps.Log.ErrorContext(r.Context(), "flows: credential verification failed", "error", err)
		h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
	}
}

// stepRoute maps a stored step onto its route — the single source of routing
// truth for every redirect (032d §5.8).
func stepRoute(step string) string {
	switch step {
	case "consent":
		return "/consent"
	case "mfa":
		return "/mfa"
	case "enrol_totp":
		return "/register/mfa"
	case "enrol_codes":
		return "/register/backup-codes"
	default: // identifier, credential, unknown ⇒ A1's /login
		return "/login"
	}
}

// redirectToStep sends the browser to the row's current step (PRG, D5) via
// stepRoute — every step has exactly one target.
func (h *handler) redirectToStep(w http.ResponseWriter, r *http.Request, st opstorage.SignInState) {
	http.Redirect(w, r, publicPath(r, stepRoute(st.Step), r.URL.RawQuery), http.StatusSeeOther)
}

// renderA1 builds the identifier step (021a §A1). Step is the DISPLAY step,
// never st.Step (N1): the template picks its half with `eq .Data.Step
// "identifier"`, and reenter renders A1 from any row step.
func (h *handler) renderA1(w http.ResponseWriter, r *http.Request, st opstorage.SignInState, fieldErr string) {
	inputBody, err := ui.RenderPartial("a-input", ui.Input{
		ID: "identifier", Name: "identifier", Value: st.Identifier,
		Autocomplete: "username webauthn", Required: true,
		Error: fieldErr, Invalid: fieldErr != "",
	})
	if err != nil {
		h.deps.Log.ErrorContext(r.Context(), "flows: a-input render failed", "error", err)
		h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
		return
	}
	if err := h.page(w, r, "login", "Sign in", ui.LoginPage{
		Step:   "identifier",
		Action: publicPath(r, "/login", r.URL.RawQuery),
		IdentifierField: ui.Field{
			ID: "identifier", Label: identifierLabel, Required: true, Body: inputBody,
		},
		Alternate: ui.Link{
			Href: publicPath(r, "/register", r.URL.RawQuery),
			Text: "New here? Create an account",
		},
		Submit: ui.Button{Label: "Continue", Variant: "primary", Type: "submit",
			Name: "action", Value: "continue"},
	}); err != nil {
		h.deps.Log.ErrorContext(r.Context(), "flows: login page render failed", "error", err)
		h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
	}
}

// renderA2 builds the credential step (021a §A2). invalid_credentials renders
// only in Summary — A2 never sets a control-level error (D26).
func (h *handler) renderA2(w http.ResponseWriter, r *http.Request, st opstorage.SignInState) {
	pwBody, err := ui.RenderPartial("a-password", ui.PasswordInput{
		ID: "password", Name: "password", Autocomplete: "current-password",
		Required: true,
	})
	if err != nil {
		h.deps.Log.ErrorContext(r.Context(), "flows: a-password render failed", "error", err)
		h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
		return
	}
	var summaryErrors []ui.FieldError
	heading := ""
	if st.LastError == "invalid_credentials" {
		heading = "We couldn't sign you in"
		summaryErrors = []ui.FieldError{{ID: "password", Message: a2ErrorCodes["invalid_credentials"]}}
	}
	if err := h.page(w, r, "login", "Sign in", ui.LoginPage{
		Step:           "credential",
		Action:         publicPath(r, "/login", r.URL.RawQuery),
		IdentifierText: st.Identifier, // D7 — display only; NULLed with the proof (Q1=B)
		ReenterLink: ui.Link{
			Href: publicPath(r, "/login", r.URL.RawQuery+"&reenter=1"),
			Text: "Not you?",
		},
		PasswordField: ui.Field{ID: "password", Label: "Password", Required: true, Body: pwBody},
		RememberOptIn: true,
		RememberBox: ui.Checkbox{
			ID: "remember", Name: "remember", Value: "1",
			Label: "Stay signed in on this device",
			Help:  "Don't use this on a shared device.",
		},
		Summary: ui.FormSummary{Heading: heading, Errors: summaryErrors},
		Submit: ui.Button{Label: "Sign in", Variant: "primary", Type: "submit",
			Name: "action", Value: "verify"},
	}); err != nil {
		h.deps.Log.ErrorContext(r.Context(), "flows: login page render failed", "error", err)
		h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
	}
}

// loginKey is the rate-limit key for a credential attempt: the tenant and the
// lower-cased identifier, hashed so no submitted identifier is ever retained
// in the limiter's table (032c D9).
func loginKey(tenantID, identifier string) string {
	sum := sha256.Sum256([]byte(tenantID + "\x00" + strings.ToLower(strings.TrimSpace(identifier))))
	return hex.EncodeToString(sum[:16])
}

// hasControlChar reports whether s carries any Unicode control character —
// the identifier_invalid rule beyond the 254-char bound.
func hasControlChar(s string) bool {
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			return true
		}
	}
	return false
}

// sameOrigin reports whether this POST came from our own origin (D6).
// Deny-closed: missing, unparsable or cross-origin ⇒ false ⇒ 403.
// No helper does string surgery — url.Parse does the parsing (C1).
func sameOrigin(r *http.Request) bool {
	raw := r.Header.Get("Origin")
	if raw == "" {
		raw = r.Header.Get("Referer") // full URL — parsed exactly the same way
	}
	if raw == "" {
		return false // neither header present ⇒ reject (U8)
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return false // "null", opaque or non-URL values ⇒ reject (U9)
	}
	return strings.EqualFold(u.Host, r.Host) // host incl. port (U10, U10b)
}
