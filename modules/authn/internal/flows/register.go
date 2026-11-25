package flows

import (
	"encoding/json"
	"errors"
	"html/template"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/VinodAtwal/Asmita/libs/ids"
	"github.com/VinodAtwal/Asmita/libs/ui"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/issuer"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/opstorage"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/session"
	directorycontract "github.com/VinodAtwal/Asmita/modules/directory/contract"
)

const (
	// registerRateLimit/registerRateWindow bound registration attempts per
	// tenant‖identifier (032ea E7) — a separate limiter instance from the
	// login one so a sign-up burst cannot exhaust the sign-in budget.
	registerRateLimit  = 10
	registerRateWindow = 5 * time.Minute

	registerMethodPasskey  = "passkey"
	registerMethodPassword = "password"

	// A6/A7 422 copy (032ea §11 C36, §8 Q18=A): a-form-summary renders its
	// <h2> unconditionally, so an empty heading is an axe empty-heading
	// violation — the same reason renderA2 carries its own heading.
	registerSummaryHeading = "We couldn't create your account"
	profileSummaryHeading  = "We couldn't save your details"

	// descriptor hint copy (032ea §6.2): a read-only row says who owns it, and
	// a sensitive row with no description of its own still says who sees it.
	readonlyHintCopy  = "Managed by your administrator"
	sensitiveHintCopy = "Visible to admins"

	// registerStepLabel is A7's progress row: rendered as the bar's accessible
	// name and as the visible line under it (register-profile.html:4).
	registerStepLabel = "Step 2 of 2"
)

// a6Values is A6's submitted state, preserved across a 422 (032ea §6.3). The
// two password fields are deliberately NOT carried: a rejected password is
// never echoed back to the browser.
type a6Values struct {
	email  string
	name   string
	method string
}

// fieldMessage finds one control's message inside a 422's field errors. A
// directory pointer of "/" (a bag-wide violation) trims to "" and therefore
// matches a row whose ID is empty.
func fieldMessage(errs []ui.FieldError, id string) string {
	for _, e := range errs {
		if e.ID == id {
			return e.Message
		}
	}
	return ""
}

// uiFieldErrors maps the directory's Pointer vocabulary ("/email") onto the
// summary's anchor IDs ("email") — the same trim the console's error mapper
// performs, so a summary link lands on the control that failed.
func uiFieldErrors(errs []directorycontract.FieldError) []ui.FieldError {
	out := make([]ui.FieldError, 0, len(errs))
	for _, e := range errs {
		out = append(out, ui.FieldError{ID: strings.TrimPrefix(e.Pointer, "/"), Message: e.Detail})
	}
	return out
}

// renderFail answers a partial-render failure with the terminal 500 (D32): the
// page is assembled in full before ui.Render writes anything, so a failed
// partial never leaves half a form on the wire.
func (h *handler) renderFail(w http.ResponseWriter, r *http.Request, partial string, err error) {
	h.deps.Log.ErrorContext(r.Context(), "flows: partial render failed", "partial", partial, "error", err)
	h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
}

// registrationSchema is A6's and A7's read of the active attribute schema.
// ErrNoActiveSchema is a CONFIGURATION state, not a fault (032ea §8 Q14 = A):
// it collapses to an empty list, so A6 renders and A7 skips. Every other
// failure — including a nil seam or an unresolved tenant — writes the terminal
// 500 here and reports false, so no caller renders from a broken read.
func (h *handler) registrationSchema(w http.ResponseWriter, r *http.Request) ([]directorycontract.FieldDescriptor, bool) {
	tenant, ok := issuer.TenantFromContext(r.Context())
	if !ok || h.deps.Attrs == nil {
		h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
		return nil, false
	}
	fields, err := h.deps.Attrs.Fields(r.Context(), tenant.ID)
	if err != nil && !errors.Is(err, directorycontract.ErrNoActiveSchema) {
		h.deps.Log.ErrorContext(r.Context(), "flows: attribute schema read failed", "error", err)
		h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
		return nil, false
	}
	return fields, true
}

// registrationSession gates A7 and A8 (032ea §6.1): both are session-required,
// and a MISSING session restarts the flow at /register (302) — never a 500 and
// never an unauthenticated write. A resolve fault is infrastructure, so it
// stays a 500 (§7).
func (h *handler) registrationSession(w http.ResponseWriter, r *http.Request) (*session.Session, bool) {
	sess, err := h.deps.Sessions.Resolve(r)
	if err != nil {
		h.deps.Log.ErrorContext(r.Context(), "flows: session resolve failed", "error", err)
		h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
		return nil, false
	}
	if sess == nil {
		http.Redirect(w, r, publicPath(r, "/register", r.URL.RawQuery), http.StatusFound)
		return nil, false
	}
	return sess, true
}

// ---------------------------------------------------------------------------
// A6 — registration start (021b §A6, 032ea §6.3)
// ---------------------------------------------------------------------------

// registerGET renders A6. The schema read is a deliberate preflight: A6
// renders no attribute rows, so the result is unused — the read exists so a
// directory fault answers a terminal 500 BEFORE CreateSelf instead of after it
// (032ea §7). A6's POST does not preflight: a fault there surfaces through
// CreateSelf's own deny-closed error.
func (h *handler) registerGET(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.registrationSchema(w, r); !ok {
		return
	}
	h.renderRegister(w, r, a6Values{method: registerMethodPassword}, nil)
}

// renderRegister builds A6. Control-level errors live on the inputs (the
// renderA1 pattern) and are repeated in the summary, whose anchors land on the
// same controls; the method group has no error slot, so /method is carried by
// the summary alone.
func (h *handler) renderRegister(w http.ResponseWriter, r *http.Request, v a6Values, errs []ui.FieldError) {
	emailErr := fieldMessage(errs, "email")
	nameErr := fieldMessage(errs, "name")
	pwErr := fieldMessage(errs, "password")
	confirmErr := fieldMessage(errs, "confirm")

	emailBody, err := ui.RenderPartial("a-input", ui.Input{
		ID: "email", Name: "email", Type: "email", Value: v.email,
		Autocomplete: "email", Required: true, Error: emailErr, Invalid: emailErr != "",
	})
	if err != nil {
		h.renderFail(w, r, "a-input", err)
		return
	}
	nameBody, err := ui.RenderPartial("a-input", ui.Input{
		ID: "name", Name: "name", Type: "text", Value: v.name,
		Autocomplete: "name", Required: true, Error: nameErr, Invalid: nameErr != "",
	})
	if err != nil {
		h.renderFail(w, r, "a-input", err)
		return
	}
	pwBody, err := ui.RenderPartial("a-password", ui.PasswordInput{
		ID: "password", Name: "password", Autocomplete: "new-password",
		Required: true, Error: pwErr, Invalid: pwErr != "",
	})
	if err != nil {
		h.renderFail(w, r, "a-password", err)
		return
	}
	confirmBody, err := ui.RenderPartial("a-input", ui.Input{
		ID: "confirm", Name: "confirm", Type: "password",
		Autocomplete: "new-password", Required: true,
		Error: confirmErr, Invalid: confirmErr != "",
	})
	if err != nil {
		h.renderFail(w, r, "a-input", err)
		return
	}

	// Q20 = A: the passkey CHOICE is offered only when it can be fulfilled
	// (021b §A6 "shown first when available"). A path-issuer deployment has no
	// /webauthn/* at all, so offering it would let a registrant reach a
	// subject with neither credential. The value still defaults to password,
	// so MethodGroup.Value always names an option that was rendered.
	options := []ui.Option{{Value: registerMethodPassword, Label: "Use a password"}}
	if h.deps.PasskeyGate.Enabled {
		options = []ui.Option{
			{Value: registerMethodPasskey, Label: "Use a passkey"},
			{Value: registerMethodPassword, Label: "Use a password"},
		}
	}
	method := v.method
	if !optionRendered(method, options) {
		method = registerMethodPassword
	}

	page := ui.RegisterPage{
		Action: publicPath(r, "/register", r.URL.RawQuery),
		EmailField: ui.Field{
			ID: "email", Label: "Email", Required: true, Body: emailBody,
		},
		NameField: ui.Field{
			ID: "name", Label: "Full name", Required: true, Body: nameBody,
		},
		MethodGroup: ui.RadioGroup{
			ID: "method", Name: "method",
			Legend:  "How would you like to sign in?",
			Options: options, Value: method,
		},
		Alternate: ui.Link{
			Href: publicPath(r, "/login", r.URL.RawQuery),
			Text: "Sign in",
		},
		Summary: ui.FormSummary{Heading: registerSummaryHeading, Errors: errs},
		Submit:  ui.Button{Label: "Create account", Variant: "primary", Type: "submit"},
	}
	if method == registerMethodPassword {
		page.PasswordField = ui.Field{ID: "password", Label: "Password", Required: true, Body: pwBody}
		page.ConfirmField = ui.Field{ID: "confirm", Label: "Confirm password", Required: true, Body: confirmBody}
	}
	if err := h.pageStatus(w, r, formStatus(errs), "register", "Create your account", page); err != nil {
		h.renderFail(w, r, "register", err)
	}
}

// formStatus is the re-render status (032ea §6.3): a rejected submission
// answers 422, a first render 200.
func formStatus(errs []ui.FieldError) int {
	if len(errs) > 0 {
		return http.StatusUnprocessableEntity
	}
	return http.StatusOK
}

// optionRendered reports whether a value names one of the options actually on
// screen — the re-render guard for a hand-crafted body (032ea C45).
func optionRendered(value string, options []ui.Option) bool {
	for _, o := range options {
		if o.Value == value {
			return true
		}
	}
	return false
}

// registerPOST creates the account. Order is 032ea §6.3's, and it is
// load-bearing: the limiter and the three validation verdicts run BEFORE the
// single request that could reveal whether the address exists, and Q17 = A
// hoists the password-policy verdict into that request as step 1a so a weak
// password answers 422 whether or not the address is taken.
func (h *handler) registerPOST(w http.ResponseWriter, r *http.Request) {
	if !sameOrigin(r) {
		h.terminalError(w, r, http.StatusForbidden, "access_denied", "Request blocked.")
		return
	}
	if err := r.ParseForm(); err != nil {
		h.terminalError(w, r, http.StatusBadRequest, "invalid_request", "Malformed form.")
		return
	}
	tenant, ok := issuer.TenantFromContext(r.Context())
	if !ok {
		h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
		return
	}
	email := strings.TrimSpace(r.PostFormValue("email"))
	name := strings.TrimSpace(r.PostFormValue("name"))
	password := r.PostFormValue("password")
	confirm := r.PostFormValue("confirm")

	// D9's shape: the limiter answers 429 directly — nothing is written, so no
	// state goes stale and window expiry always frees the key.
	if !h.deps.RegisterLimiter.Allow(loginKey(tenant.ID, email)) {
		w.Header().Set("Retry-After", loginRetryAfter)
		h.terminalError(w, r, http.StatusTooManyRequests, "slow_down",
			"Too many attempts. Please wait a few minutes and try again.")
		return
	}

	// Q15 = A: fixed order — unknown method, then an empty password, then the
	// mismatch. A passkey submission never had the two fields, so the password
	// is forced to "" and no password verdict can fire against it.
	var errs []ui.FieldError
	method := r.PostFormValue("method")
	switch method {
	case registerMethodPasskey:
		password = ""
	case registerMethodPassword:
		switch {
		case password == "":
			errs = append(errs, ui.FieldError{ID: "password", Message: "must not be empty"})
		case password != confirm:
			errs = append(errs, ui.FieldError{ID: "confirm", Message: "passwords do not match"})
		}
	default:
		errs = append(errs, ui.FieldError{ID: "method", Message: "choose how you would like to sign in"})
	}
	if len(errs) > 0 {
		h.renderRegister(w, r, a6Values{email: email, name: name, method: method}, errs)
		return
	}

	// Deny-closed: every seam the rest of this handler writes through is
	// checked BEFORE the first write, so an unwired harness can never leave a
	// half-created account behind (032ea §4, D32).
	if h.deps.Users == nil || h.deps.SessionCreate == nil || h.deps.Credentials == nil {
		h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
		return
	}

	subject, err := h.deps.Users.CreateSelf(r.Context(), tenant.ID, tenant.Region, directorycontract.CreateUserSelfRequest{
		Email:    email,
		Name:     name,
		Password: password,
	})
	var dirErrs directorycontract.FieldErrors
	switch {
	case err == nil:
	case errors.Is(err, directorycontract.ErrEmailTaken):
		h.uniformTakenResponse(w, r, tenant.ID, email, password)
		return
	case errors.As(err, &dirErrs):
		h.renderRegister(w, r, a6Values{email: email, name: name, method: method},
			uiFieldErrors(dirErrs))
		return
	default:
		h.deps.Log.ErrorContext(r.Context(), "flows: create self failed", "error", err)
		h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
		return
	}

	// Q6/Q7 = A: the user row is committed, so the session is minted in its own
	// transaction (STRUCTURE rule 2 — two data owners, two transactions). A
	// fault here is terminal: the account exists but the registrant is told the
	// truth rather than being handed a cookie for a row that never landed.
	device := h.deviceInput(r)
	sess, err := h.deps.SessionCreate.Start(r.Context(), session.NewSession{
		Subject:    subject,
		AMR:        registrationAMR(method),
		AAL:        1,
		ACR:        acrPassword,
		AuthMethod: registrationAuthMethod(method),
		ClientID:   "",
		Device:     device.Device,
		UAHash:     device.UAHash,
		IP:         device.IP,
		Location:   device.Location,
	})
	if err != nil {
		h.deps.Log.ErrorContext(r.Context(), "flows: registration session start failed", "error", err)
		h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
		return
	}
	h.writeRegistrationRedirect(w, r, sess.ID)
}

// registrationAMR is Q12 = A: a password account records the password factor,
// a passkey account records none — the passkey is added at A8, never assumed.
func registrationAMR(method string) []string {
	if method == registerMethodPassword {
		return []string{amrPassword}
	}
	return []string{}
}

// registrationAuthMethod is the session row's display method (032d's naming):
// the first AMR, or "" when there is none.
func registrationAuthMethod(method string) string {
	if method == registerMethodPassword {
		return amrPassword
	}
	return ""
}

// uniformTakenResponse is §8 Q5 = A: the duplicate branch takes the SAME
// status, SAME Location and SAME body as success, plus a Set-Cookie of the
// same shape for an id with no row behind it (§8 Q4). The only asymmetry is
// one decoy argon2 so the branch does not answer quicker than success (OWASP
// — U11 counts exactly one decoy call here; the success branch's own hash runs
// inside CreateSelf and is not observable from this package); its result is
// discarded, so no verdict can escape through timing or copy.
func (h *handler) uniformTakenResponse(w http.ResponseWriter, r *http.Request, tenantID, email, password string) {
	if password != "" {
		if _, err := h.deps.Credentials.VerifyPassword(r.Context(), tenantID, email, password); err != nil {
			// A fault during the decoy cannot be told apart from a mismatch
			// either — the response is identical on every path out of here.
			h.deps.Log.ErrorContext(r.Context(), "flows: decoy password check failed", "error", err)
		}
	}
	decoy, err := ids.New()
	if err != nil {
		h.deps.Log.ErrorContext(r.Context(), "flows: decoy session id failed", "error", err)
		h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
		return
	}
	h.writeRegistrationRedirect(w, r, decoy)
}

// writeRegistrationRedirect is the shared exit of BOTH A6 branches (032ea
// §8 Q5 A): a session cookie of the same shape, then an explicit 303 with an
// empty body — http.Redirect would write a body, and the two branches must be
// byte-identical where a caller can look.
func (h *handler) writeRegistrationRedirect(w http.ResponseWriter, r *http.Request, sessionID string) {
	session.WriteCookie(w, r, session.SessionCookieName(r.Context(), !h.deps.Insecure),
		sessionID, 0, !h.deps.Insecure)
	w.Header().Set("Location", publicPath(r, "/register/profile", r.URL.RawQuery))
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusSeeOther)
}

// ---------------------------------------------------------------------------
// A7 — attribute collection (021b §A7, 032ea §6.4)
// ---------------------------------------------------------------------------

// profileGET renders A7 from the stored bag. len(schema)==0 skips A7 entirely
// (021b §A7's empty state) and lands on the same next-step helper a successful
// submit uses.
func (h *handler) profileGET(w http.ResponseWriter, r *http.Request) {
	sess, ok := h.registrationSession(w, r)
	if !ok {
		return
	}
	tenant, ok := issuer.TenantFromContext(r.Context())
	if !ok {
		h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
		return
	}
	fields, ok := h.registrationSchema(w, r)
	if !ok {
		return
	}
	if len(fields) == 0 {
		h.nextRegistrationStep(w, r)
		return
	}
	if h.deps.Accounts == nil {
		h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
		return
	}
	acct, err := h.deps.Accounts.Account(r.Context(), tenant.ID, sess.Subject)
	if err != nil {
		h.deps.Log.ErrorContext(r.Context(), "flows: account read failed", "error", err)
		h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
		return
	}
	h.renderProfile(w, r, fields, decodeStoredBag(acct.UserMetadata), nil)
}

// profilePOST writes the attribute bag. Validation is NOT the handler's job:
// UserWriter.UpdateProfile re-runs AttributeSchema.Validate deny-closed, so a
// caller cannot skip the directory's own authority (D-E2).
func (h *handler) profilePOST(w http.ResponseWriter, r *http.Request) {
	if !sameOrigin(r) {
		h.terminalError(w, r, http.StatusForbidden, "access_denied", "Request blocked.")
		return
	}
	if err := r.ParseForm(); err != nil {
		h.terminalError(w, r, http.StatusBadRequest, "invalid_request", "Malformed form.")
		return
	}
	sess, ok := h.registrationSession(w, r)
	if !ok {
		return
	}
	tenant, ok := issuer.TenantFromContext(r.Context())
	if !ok {
		h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
		return
	}
	if !h.deps.RegisterLimiter.Allow(loginKey(tenant.ID, sess.Subject)) {
		w.Header().Set("Retry-After", loginRetryAfter)
		h.terminalError(w, r, http.StatusTooManyRequests, "slow_down",
			"Too many attempts. Please wait a few minutes and try again.")
		return
	}
	fields, ok := h.registrationSchema(w, r)
	if !ok {
		return
	}
	if len(fields) == 0 {
		h.nextRegistrationStep(w, r)
		return
	}
	if h.deps.Users == nil {
		h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
		return
	}
	input, submitted := profileInput(fields, r)
	_, fieldErrs, err := h.deps.Users.UpdateProfile(r.Context(), tenant.ID, tenant.Region, sess.Subject, input)
	if err != nil {
		h.deps.Log.ErrorContext(r.Context(), "flows: profile write failed", "error", err)
		h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
		return
	}
	if len(fieldErrs) == 0 {
		h.nextRegistrationStep(w, r)
		return
	}
	vals, ok := h.profileErrorValues(w, r, tenant.ID, sess.Subject, fields, submitted)
	if !ok {
		return
	}
	h.renderProfile(w, r, fields, vals, uiFieldErrors(fieldErrs))
}

// profileErrorValues rebuilds A7's display map for a 422: every editable row
// shows what was submitted, and every read-only row is restored from the
// stored bag — the form never posts one (§6.2 omits ReadOnly), so without the
// re-read a rejected submit would blank every administrator-owned value.
func (h *handler) profileErrorValues(w http.ResponseWriter, r *http.Request, tenantID, subject string,
	fields []directorycontract.FieldDescriptor, submitted map[string][]string) (map[string][]string, bool) {
	vals := make(map[string][]string, len(fields))
	needStored := false
	for _, d := range fields {
		if d.ReadOnly {
			needStored = true
			continue
		}
		vals[d.Name] = submitted[d.Name]
	}
	if !needStored {
		return vals, true
	}
	if h.deps.Accounts == nil {
		h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
		return nil, false
	}
	acct, err := h.deps.Accounts.Account(r.Context(), tenantID, subject)
	if err != nil {
		h.deps.Log.ErrorContext(r.Context(), "flows: account read failed", "error", err)
		h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
		return nil, false
	}
	stored := decodeStoredBag(acct.UserMetadata)
	for _, d := range fields {
		if d.ReadOnly {
			vals[d.Name] = stored[d.Name]
		}
	}
	return vals, true
}

// renderProfile builds A7: one row per compiled descriptor, ordered required →
// optional → sensitive (§6.2), each row shaped by its own kind.
func (h *handler) renderProfile(w http.ResponseWriter, r *http.Request,
	fields []directorycontract.FieldDescriptor, vals map[string][]string, errs []ui.FieldError) {
	rows := make([]ui.Field, 0, len(fields))
	for _, d := range orderDescriptors(fields) {
		row, err := descriptorField(d, vals[d.Name], fieldMessage(errs, d.Name))
		if err != nil {
			h.renderFail(w, r, d.Kind, err)
			return
		}
		rows = append(rows, row)
	}
	page := ui.RegisterProfilePage{
		Action: publicPath(r, "/register/profile", r.URL.RawQuery),
		Step:   ui.Progress{Label: registerStepLabel, Value: 2, Max: 2},
		Fields: rows,
		Summary: ui.FormSummary{
			Heading: profileSummaryHeading,
			Errors:  errs,
		},
		Submit: ui.Button{Label: "Continue", Variant: "primary", Type: "submit"},
	}
	if err := h.pageStatus(w, r, formStatus(errs), "register-profile", "Tell us about yourself", page); err != nil {
		h.renderFail(w, r, "register-profile", err)
	}
}

// orderDescriptors is §6.2's required → optional → sensitive order, stable
// within each bucket so the schema's own declaration order is preserved.
func orderDescriptors(fields []directorycontract.FieldDescriptor) []directorycontract.FieldDescriptor {
	out := make([]directorycontract.FieldDescriptor, len(fields))
	copy(out, fields)
	sort.SliceStable(out, func(i, j int) bool {
		return descriptorBucket(out[i]) < descriptorBucket(out[j])
	})
	return out
}

func descriptorBucket(d directorycontract.FieldDescriptor) int {
	switch {
	case d.Required:
		return 0
	case d.Sensitive:
		return 2
	default:
		return 1
	}
}

// descriptorHint is §6.2's hint rule: a read-only row always says who owns it
// (appended to the attribute's own description), a sensitive row with no
// description of its own still says who can see it, and a described sensitive
// row simply carries its description.
func descriptorHint(d directorycontract.FieldDescriptor) string {
	switch {
	case d.ReadOnly:
		if d.Description == "" {
			return readonlyHintCopy
		}
		return d.Description + " " + readonlyHintCopy
	case d.Sensitive && d.Description == "":
		return sensitiveHintCopy
	default:
		return d.Description
	}
}

// descriptorField shapes one compiled attribute into an A7 row. The returned
// Field's ID is ALWAYS the attribute name — the summary's anchors and a-field's
// <label for> both depend on it.
//
// A self-wrapping row returns Label:"" with a complete element in Body (the
// register-profile.html sentinel), because a-radio-group and a-checkbox carry
// their own label and a nested a-field would double it. A row whose Body is an
// a-input instead keeps Label set and puts the hint/error on the INPUT, where
// the aria-describedby link exists — a-field's own hint/error nodes would be
// orphaned.
func descriptorField(d directorycontract.FieldDescriptor, vals []string, fieldErr string) (ui.Field, error) {
	label := d.DisplayName
	if label == "" {
		label = d.Name
	}
	hint := descriptorHint(d)
	value := ""
	if len(vals) > 0 {
		value = vals[0]
	}

	switch {
	case d.ReadOnly:
		// Read-only is a rendered TEXT row, never a disabled input: the value
		// is shown, not submitted, and a disabled control still looks
		// editable (020b §3.2 / axe "nested-interactive" stays clean).
		body := `<div class="a-field">` +
			`<p class="a-attr__name">` + template.HTMLEscapeString(label) + `</p>` +
			`<p class="a-attr__value">` + template.HTMLEscapeString(strings.Join(vals, ", ")) + `</p>` +
			attrHint(hint) + attrError(fieldErr, d.Name) + `</div>`
		return ui.Field{ID: d.Name, Body: template.HTML(body)}, nil

	case d.Kind == "boolean":
		raw, err := ui.RenderPartial("a-checkbox", ui.Checkbox{
			ID: d.Name, Name: d.Name, Value: "true", Label: label,
			Help: hint, Checked: value == "true",
		})
		if err != nil {
			return ui.Field{}, err
		}
		body := `<div id="` + template.HTMLEscapeString(d.Name) + `">` + string(raw) +
			attrError(fieldErr, d.Name) + `</div>`
		return ui.Field{ID: d.Name, Body: template.HTML(body)}, nil

	case d.Kind == "enum" && len(d.Enum) <= 4:
		raw, err := ui.RenderPartial("a-radio-group", ui.RadioGroup{
			ID: d.Name, Name: d.Name, Legend: label,
			Options: enumOptions(d.Enum), Value: value,
		})
		if err != nil {
			return ui.Field{}, err
		}
		body := `<div id="` + template.HTMLEscapeString(d.Name) + `">` + string(raw) +
			attrHint(hint) + attrError(fieldErr, d.Name) + `</div>`
		return ui.Field{ID: d.Name, Body: template.HTML(body)}, nil

	case d.Kind == "array":
		// Q16 = A: an array is a free-form string list — every compiled array
		// has an EMPTY option list (compile.go rejects rules.enum for it), so
		// a checkbox set would render zero controls. One value per line.
		textarea, err := ui.RenderPartial("a-textarea", ui.Textarea{
			ID: d.Name, Name: d.Name, Value: strings.Join(vals, "\n"),
		})
		if err != nil {
			return ui.Field{}, err
		}
		row, err := ui.RenderPartial("a-field", ui.Field{
			ID: d.Name, Label: label, Hint: hint, Error: fieldErr,
			Required: d.Required, Body: textarea,
		})
		if err != nil {
			return ui.Field{}, err
		}
		return ui.Field{ID: d.Name, Body: row}, nil

	case d.Kind == "enum":
		sel, err := ui.RenderPartial("a-select", ui.Select{
			ID: d.Name, Name: d.Name, Options: enumOptions(d.Enum), Value: value,
		})
		if err != nil {
			return ui.Field{}, err
		}
		return ui.Field{
			ID: d.Name, Label: label, Hint: hint, Error: fieldErr,
			Required: d.Required, Body: sel,
		}, nil

	default:
		input, err := ui.RenderPartial("a-input", ui.Input{
			ID: d.Name, Name: d.Name, Type: inputTypeFor(d.Kind), Value: value,
			Required: d.Required, Hint: hint, Error: fieldErr, Invalid: fieldErr != "",
		})
		if err != nil {
			return ui.Field{}, err
		}
		return ui.Field{
			ID: d.Name, Label: label, Required: d.Required, Body: input,
		}, nil
	}
}

// attrHint/attrError build the markup for SELF-WRAPPING rows, whose Body must
// be a complete element: HTML-escaped, because every one of these strings is
// either schema-declared copy or directory-owned validation detail.
func attrHint(hint string) string {
	if hint == "" {
		return ""
	}
	return `<p class="a-hint">` + template.HTMLEscapeString(hint) + `</p>`
}

func attrError(fieldErr, id string) string {
	if fieldErr == "" {
		return ""
	}
	return `<p class="a-error" id="` + template.HTMLEscapeString(id) + `-error">` +
		template.HTMLEscapeString(fieldErr) + `</p>`
}

func enumOptions(values []string) []ui.Option {
	out := make([]ui.Option, 0, len(values))
	for _, v := range values {
		out = append(out, ui.Option{Value: v, Label: v})
	}
	return out
}

// inputTypeFor maps a compiled kind onto an HTML input type (020b §3.2). The
// kinds with no dedicated control fall back to text — the directory's
// validator, not the input type, is what rejects a malformed value.
func inputTypeFor(kind string) string {
	switch kind {
	case "email":
		return "email"
	case "phone":
		return "tel"
	case "number":
		return "number"
	case "date":
		return "date"
	case "uri":
		return "url"
	default:
		return "text"
	}
}

// profileInput turns A7's rendered controls into the bag UserWriter.UpdateProfile
// validates and merges. Every EDITABLE descriptor is present exactly once;
// read-only ones are omitted entirely (§6.2), so a tampered body can never
// write an administrator-owned value.
func profileInput(fields []directorycontract.FieldDescriptor, r *http.Request) (map[string]json.RawMessage, map[string][]string) {
	input := make(map[string]json.RawMessage, len(fields))
	submitted := make(map[string][]string, len(fields))
	for _, d := range fields {
		if d.ReadOnly {
			continue
		}
		values, raw := readDescriptor(d, r)
		submitted[d.Name] = values
		input[d.Name] = raw
	}
	return input, submitted
}

// readDescriptor encodes one control's submission (032ea §6.4, C33/C38):
// an absent scalar is null — attributeschema treats null as absent, so a
// cleared field actually clears — an unchecked boolean is false (a checkbox
// that posts nothing is a value, not a clear), an array textarea is one value
// per line, and a number is re-emitted as-is only when it is valid JSON.
func readDescriptor(d directorycontract.FieldDescriptor, r *http.Request) ([]string, json.RawMessage) {
	if d.Kind == "array" {
		lines := splitLines(r.PostFormValue(d.Name))
		if len(lines) == 0 {
			return nil, json.RawMessage("null")
		}
		raw, err := json.Marshal(lines)
		if err != nil {
			return nil, json.RawMessage("null")
		}
		return lines, raw
	}
	value := strings.TrimSpace(r.PostFormValue(d.Name))
	if d.Kind == "boolean" {
		if value == "true" {
			return []string{"true"}, json.RawMessage("true")
		}
		return []string{"false"}, json.RawMessage("false")
	}
	if value == "" {
		return nil, json.RawMessage("null")
	}
	if d.Kind == "number" && json.Valid([]byte(value)) {
		return []string{value}, json.RawMessage(value)
	}
	raw, err := json.Marshal(value)
	if err != nil {
		return nil, json.RawMessage("null")
	}
	return []string{value}, raw
}

// splitLines is Q16 = A's textarea parser: one value per line, trimmed, empty
// lines dropped.
func splitLines(s string) []string {
	var out []string
	for _, line := range strings.Split(s, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			out = append(out, line)
		}
	}
	return out
}

// decodeStoredBag reads one stored user_metadata bag back into display lines.
// A bag that is absent or unparsable yields an EMPTY map rather than an error:
// it is pre-fill, never authority — the directory validates on submit.
func decodeStoredBag(raw json.RawMessage) map[string][]string {
	out := map[string][]string{}
	var bag map[string]json.RawMessage
	if len(raw) == 0 || json.Unmarshal(raw, &bag) != nil {
		return out
	}
	for name, value := range bag {
		out[name] = decodeStoredValue(value)
	}
	return out
}

// decodeStoredValue inverts readDescriptor for display: arrays keep every
// element, a string becomes one line, null clears the row, and a number or
// boolean is shown as its literal.
func decodeStoredValue(raw json.RawMessage) []string {
	literal := strings.TrimSpace(string(raw))
	if literal == "" || literal == "null" {
		return nil
	}
	var lines []string
	if err := json.Unmarshal(raw, &lines); err == nil {
		return lines
	}
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		return []string{s}
	}
	return []string{literal}
}

// ---------------------------------------------------------------------------
// Next-step helpers — the A8 insertion point (032ea §6.4a, C37)
// ---------------------------------------------------------------------------

// nextRegistrationStep issues A7's 303: A8 first when passkeys are enabled,
// otherwise the terminal nextAfterProfile. It writes the response itself and
// reports whether a 303 went out — on false the terminal error page is already
// written with the right status, so no caller can follow a Location after a
// fault. Both A7 exits use it, so a zero-attribute tenant still reaches A8.
func (h *handler) nextRegistrationStep(w http.ResponseWriter, r *http.Request) bool {
	if h.deps.PasskeyGate.Enabled {
		http.Redirect(w, r, publicPath(r, "/register/passkey", r.URL.RawQuery), http.StatusSeeOther)
		return true
	}
	return h.nextAfterProfile(w, r)
}

// nextAfterProfile issues the terminal exit. With an OIDC request in scope it
// writes Q13's sign-in proof first (so consent can still refuse), then ends the
// auto sign-in session #1 (Q8 — exactly one live session), then 303 → /consent;
// without one it is simply 303 → /account, the session already existing. Every
// failure writes the terminal error page HERE — 404 for a consumed or expired
// row, 500 otherwise — and reports false.
func (h *handler) nextAfterProfile(w http.ResponseWriter, r *http.Request) bool {
	authRequestID := r.URL.Query().Get(queryParam)
	if authRequestID == "" {
		http.Redirect(w, r, publicPath(r, "/account", ""), http.StatusSeeOther)
		return true
	}
	tenant, ok := issuer.TenantFromContext(r.Context())
	if !ok || h.deps.SignIn == nil || h.deps.Accounts == nil {
		h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
		return false
	}
	sess, err := h.deps.Sessions.Resolve(r)
	if err != nil || sess == nil {
		if err != nil {
			h.deps.Log.ErrorContext(r.Context(), "flows: session resolve failed", "error", err)
		}
		h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
		return false
	}
	acct, err := h.deps.Accounts.Account(r.Context(), tenant.ID, sess.Subject)
	if err != nil {
		h.deps.Log.ErrorContext(r.Context(), "flows: account read failed", "error", err)
		h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
		return false
	}
	// Q12 = A: the registrant arrives at consent with the factor they actually
	// proved — a password account carries "pwd", a passkey account (A8's
	// ceremony is separate) carries none until M2.4's step-up records it.
	amr := []string{}
	if acct.PasswordSet {
		amr = []string{amrPassword}
	}
	identifier := acct.Email
	proof := opstorage.SignInProof{
		Subject:    sess.Subject,
		AMR:        amr,
		AAL:        1,
		AuthTime:   sess.AuthTime,
		NextStep:   "consent",
		Identifier: &identifier,
	}
	if err := h.deps.SignIn.SetSignInProof(r.Context(), tenant, authRequestID, proof); err != nil {
		if errors.Is(err, opstorage.ErrAuthRequestNotFound) {
			// Consumed, expired or purged under us: the guard /consent itself
			// uses, with no exit that would loop (032c §8 Q7).
			h.terminalErrorNoExit(w, r, http.StatusNotFound, "invalid_request", invalidOrExpired)
			return false
		}
		h.deps.Log.ErrorContext(r.Context(), "flows: sign-in proof write failed", "error", err)
		h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
		return false
	}
	// Q8 = A: end the auto sign-in session BEFORE consent, so the OIDC branch
	// never leaves two live sessions. "logout" is the only end_reason the
	// schema's CHECK allows for a deliberate hand-off (000002:21).
	if err := h.deps.Sessions.EndSession(r.Context(), sess.ID, "logout"); err != nil {
		h.deps.Log.ErrorContext(r.Context(), "flows: registration session end failed", "error", err)
		h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
		return false
	}
	http.Redirect(w, r, publicPath(r, "/consent", r.URL.RawQuery), http.StatusSeeOther)
	return true
}
