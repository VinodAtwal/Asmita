package ui

import "html/template"

// LoginPage is the A1/A2 sign-in data (021a §A1/§A2). Step decides which of
// the two forms renders; the other fields stay zero.
type LoginPage struct {
	Step            string // "identifier" (A1) | "credential" (A2)
	Action          string // the public POST URL (D3)
	ReenterLink     Link   // GET → /login?…&reenter=1 (D25) — A2's "Not you?"
	IdentifierText  string // A2: the submitted identifier, shown as static text
	IdentifierField Field  // A1: label + Body=RenderPartial("a-input", …) (error lives inside a-input)
	PasswordField   Field  // A2: label + Body=RenderPartial("a-password", …)
	Summary         FormSummary
	Submit          Button // name="action", value "continue" | "verify"
	// RememberOptIn gates the A2 "Stay signed in" opt-in (033 D9): true only
	// on the credential step when the policy allows persistence; never
	// pre-checked. RememberBox is the pre-built a-checkbox data (flows owns
	// the fixed v1 copy) — a bool alone cannot carry checkbox markup.
	RememberOptIn bool
	RememberBox   Checkbox
	// Alternate is the line under the form — A1's "New here? Create an
	// account" (021a §A1, 032ea §8 Q13 = A), pointing at /register with the
	// request's query preserved. Empty Href ⇒ the line is not rendered, so an
	// unadorned LoginPage still works.
	Alternate Link
}

// ConsentPage is the A5 data (021a §A5). It deliberately carries no client
// name: the h1 is the shell's `{{t .Title}}`, and flows already built the
// title from display_name (D12) — repeating it in the body would duplicate
// the heading (032c §9 F23).
type ConsentPage struct {
	Action         string // the public POST URL (D3)
	ReenterLink    Link   // GET → /login?…&reenter=1 (D25) — A5's [Switch]
	IdentifierText string // "Signed in as alice@acme.test"
	Scopes         ConsentScopes
	Allow          Button // name="action" value="allow"
	Deny           Button // name="action" value="deny"
}

// MFAChallengePage is the A4 (and A9b) code-entry data (021a §A4, 032d §5.12).
type MFAChallengePage struct {
	Action        string // public POST URL
	AuthRequestID string // hidden input — the row id the POST carries (032d §5.12)
	Mode          string // hidden input: "" (totp) | "backup" (032d §5.12)
	OTPField      Field  // label + Body=RenderPartial("a-otp", …) — autocomplete=one-time-code
	Hint          string // "Codes change every 30 seconds."; empty ⇒ omitted
	BackupLink    Link   // A4 only: GET /mfa?…&mode=backup; zero value ⇒ hidden
	Alternate     Link   // A9b only: "Use a different method" → A1 reenter; zero ⇒ hidden (N5b)
	Summary       FormSummary
	Submit        Button // "Verify"
	// A4 remember-device opt-in (033 D18): rendered only when RememberOptIn
	// (policy allows) and RememberHours > 0; the help copy names the hours.
	RememberOptIn bool
	RememberBox   Checkbox
	RememberHours int
}

// EnrolTOTPPage is the A9a enrolment data (021b §A9a, 032d §5.12).
type EnrolTOTPPage struct {
	QR          template.HTML // RenderPartial("a-qr", {Src, Alt, ManualKey})
	ManualKey   string        // grouped base32 (a-qr renders it too — kept for tests)
	ContinueURL string        // GET /register/mfa?…&verify=1
	HelpURL     string        // "What is an authenticator app?" — empty ⇒ omitted
}

// BackupCodesPage is the A10 data (021b §A10, 032d §5.12). Codes is non-empty
// only on the generate render; Issued=true on GET-with-codes (placeholder).
// Build-note deviation from §5.12: the struct's DoneURL/RegenURL fields are
// dropped — the placeholder's Regenerate/Done are submit buttons inside the
// form (name="action"), so two URL fields would be dead members (rule 10).
type BackupCodesPage struct {
	Codes       []string // dddd-dddd strings for the a-code grid (generate render only)
	CodesText   string   // strings.Join(Codes, "\n") — payload for the copy/download hooks
	CopyLabel   string
	Action      string   // POST /register/backup-codes?… (all actions)
	Issued      bool     // GET discriminator: false ⇒ generate button, true ⇒ placeholder
	Acknowledge Checkbox // a-checkbox "I have saved these codes" (codes view only)
	Summary     FormSummary
	Submit      Button // "Done"
	// B7 status (033 §5.9/§5.11): Generated = a set exists, Saved = every
	// active row is acknowledged; StatusLine renders the "generated · saved:
	// yes/no" line only on the account render (A10 leaves it empty).
	Generated  bool
	Saved      bool
	StatusLine string
	// B7 step-up slot (033 §5.11): the regenerate gate PRGs back with
	// ?stepup=… / reauth_error=1 / stepup=done — same Notice/Error copy as B6.
	StepUp *StepUpModal
	Notice string
	Error  string
	// Heading is the B7-only <h1> (033 §5.11): A10 renders under shell-auth
	// (which owns the h1 from Title) and leaves it empty; the account shell
	// renders no heading, so B7 provides it (020c: one h1, in content).
	Heading string
}

// AccountIdentity is B1's identity line (032ec §6). Status is a rendered
// status dot, never user-controlled text.
type AccountIdentity struct {
	Name     string
	Username string
	Email    string
	Phone    string
	Region   string
	Status   StatusDot
}

// AccountPostureRow is one row of B1's security posture strip. Every row
// degrades ALONE (032ec E17/A): Error set ⇒ the row renders its own alert plus
// Retry, and the other rows still render.
type AccountPostureRow struct {
	Label  string
	Value  string
	Status StatusDot
	Link   Link // gap CTA ("Set one"); zero ⇒ none
	Error  string
	Retry  Link
}

// AccountHomePage is the account-centre landing (033 §5.6 + 032ec §6): the
// identity line, the posture strip and one a-panel per shipped sub-page.
type AccountHomePage struct {
	Identity AccountIdentity
	Posture  []AccountPostureRow
	Panels   []Panel
	// IdentityError replaces the identity line when the single Account read
	// failed; the panels still render — the hub never blanks.
	IdentityError string
	Retry         Link
	// Notice is a fixed confirmation line (?notice=…) — A14's "other sessions
	// signed out" is the only writer (032ed §9).
	Notice string
}

// AccountIdentifierRow is one identifier as B2/B4 render it (022a §B4 N4).
type AccountIdentifierRow struct {
	Type  string
	Value string
	Badge Badge
	// Note is the fixed line under the row — B4's pending region says the old
	// value stays valid until the change is confirmed.
	Note string
}

// AccountFormGroup is one a-form on B2 (032ec E18/A): its own Save and Cancel.
type AccountFormGroup struct {
	Heading string
	Action  string
	Group   string // hidden "group" value — the POST's target bucket
	Fields  []Field
	Submit  Button
	Cancel  Link
	Summary FormSummary
}

// AccountProfilePage is B2 (032ec §7).
type AccountProfilePage struct {
	Groups []AccountFormGroup
	// ReadOnly holds the admin-managed attributes: rendered as static text with
	// the reason, never as a disabled input that invites a pointless submit
	// (032ec §7 step 3). They sit outside every form.
	ReadOnly []Field
	// Identifiers is the read-only sign-in identifier block (N9): no input
	// control, one link to B4 where the change happens.
	Identifiers     []AccountIdentifierRow
	IdentifiersLink Link
	Notice          string
	// Error is the panel-level failure of the schema/account read — never an
	// empty form — with Retry as its way out.
	Error string
	Retry Link
	// Note explains a profile with nothing the user may edit.
	Note string
}

// AccountPasswordPage is B3 (032ec §8).
type AccountPasswordPage struct {
	Action  string
	New     Field
	Confirm Field
	Hint    string
	Summary FormSummary
	Submit  Button
	Cancel  Link
	Notice  string
	StepUp  *StepUpModal
}

// AccountChangeForm is B4's change form for ONE enabled identifier type.
type AccountChangeForm struct {
	Type    string
	Heading string
	Hint    string
	Action  string
	Field   Field
	Submit  Button
	Summary FormSummary
}

// AccountPendingChange is B4's pending region plus the confirmation form that
// ends it (032ec §9.3).
type AccountPendingChange struct {
	Type    string
	Value   string
	Action  string
	Code    Field
	Submit  Button
	Cancel  Link
	Summary FormSummary
}

// AccountIdentifiersPage is B4 (032ec §9).
type AccountIdentifiersPage struct {
	Current []AccountIdentifierRow
	Forms   []AccountChangeForm
	Pending []AccountPendingChange
	Notice  string
	Alert   Alert
	StepUp  *StepUpModal
}

// AccountPasskeyRow is one B5 credential row (032ec §10.1).
type AccountPasskeyRow struct {
	ID            string
	Label         string
	Source        string
	Created       string
	LastUsed      string
	RenameField   Field
	RenameSubmit  Button
	RenameAction  string
	RemoveFormID  string
	RemoveAction  string
	RemoveConfirm ConfirmDialog
}

// AccountPasskeysPage is B5 (032ec §10).
type AccountPasskeysPage struct {
	Rows  []AccountPasskeyRow
	Empty *EmptyState
	// Create is rendered raw with data-a-passkey-create when the ceremony can
	// run now; CreateHref replaces it with a link into the step-up modal
	// (E19/A) — a ceremony is never minted before the re-auth is fresh.
	Create     Button
	CreateHref string
	// CreateNext is the post-ceremony landing (the hook's data-a-next) and
	// CreateBase the ceremony base (data-a-passkey-base) — B5 is not mounted
	// under /register/passkey, so the hook cannot derive either from the path.
	CreateNext string
	CreateBase string
	// CreateNote explains a disabled CTA (limit reached / not available).
	CreateNote  string
	Unavailable string
	// Lockout is the E22/A warning strip: it warns, it never blocks the
	// Remove button. LockoutLink is its CTA (add another method first).
	Lockout     string
	LockoutLink Link
	Notice      string
	Alert       Alert
	StepUp      *StepUpModal
}

// AuthenticatorPage is B6's view data (033 §5.8/§5.11) — plain data; libs/ui
// never imports modules/authn.
type AuthenticatorPage struct {
	Enabled       bool          // verified enrolment present (mfa.TOTPStatus.Enabled)
	Since         string        // formatted verified_at ("since …"), empty when off
	Available     bool          // pol.TOTPEnabled — false ⇒ "not available", no CTA
	Status        StatusDot     // ● on/off (a-status-dot)
	Setup         *SetupWizard  // ?setup=on wizard; nil ⇒ status card
	StepUp        *StepUpModal  // ?stepup=<known action> ⇒ open dialog
	Notice        string        // success line (stepup=done / done=enrolled|removed)
	NoticeLink    Link          // CTA inside the notice (zero ⇒ none)
	Error         string        // fixed failure line (reauth_error / last_factor)
	ErrorLink     Link          // CTA inside the error (last_factor → B7)
	RemoveConfirm ConfirmDialog // pre-built a-confirm-dialog (Form = the remove form id)
}

// SetupWizard is B6's ?setup=on section (033 §5.8): a-qr + manual key +
// verify form. QR is the pre-rendered a-qr partial (the shipped A9a pattern);
// URI is the refresh-stable otpauth:// enrolment URI; CodeField is the
// pre-built a-otp row.
type SetupWizard struct {
	URI       string        // otpauth://… — refresh-stable (ON CONFLICT DO NOTHING)
	Manual    string        // grouped base32 key (copy-row)
	QR        template.HTML // RenderPartial("a-qr", {Src, Alt, ManualKey})
	Action    string        // POST /account/authenticator
	CodeField Field         // label + Body=RenderPartial("a-otp", …)
}

// StepUpModal is the A13 re-authentication dialog (033 D14): render with
// `{{template "a-modal" .Data.StepUp}}` — the embedded Modal supplies
// ID/Title/Body/Open (Open: true renders it open server-side). Action and
// Resume are the hidden inputs of the real POST /reauth form inside Body;
// Field is the password row that form carries (structured data for tests).
type StepUpModal struct {
	Modal
	Action string
	Resume string
	Field  Field
}

// RegisterPage is the A6 data (021b §A6): identifier + method choice only.
// Method == "passkey" ⇒ PasswordField/ConfirmField are NOT rendered and the
// POST omits them (§8 Q2 A); Method == "password" renders both, and an unknown
// value is rejected with FieldError /method (032ea §7).
type RegisterPage struct {
	Action     string // public POST URL
	EmailField Field  // Body = RenderPartial("a-input", …), autocomplete="email"
	NameField  Field  // §8 Q3 A: the identity name, REQUIRED (021b §A7's "* Full name"
	// moved one stage earlier — `name` is reserved/column-backed, so it
	// can NEVER be a schema attribute, and §A7 may be skipped entirely)
	MethodGroup   RadioGroup // "passkey" | "password" — ALWAYS a non-passkey path (021b §A6)
	PasswordField Field      // rendered only when password chosen (server-rendered, no JS gate)
	ConfirmField  Field      // second password row, autocomplete="new-password"
	Alternate     Link       // "Sign in" → /login
	Summary       FormSummary
	Submit        Button // "Create account"
}

// RegisterProfilePage is the A7 data (021b §A7): one Field per compiled
// attribute, ordered required → optional → sensitive.
type RegisterProfilePage struct {
	Action string
	Step   Progress // "Step 2 of 2" — mandatory (021b §A7)
	Fields []Field  // Body = RenderPartial("a-input" | "a-select" | …)
	// NOTE (032ea §8 Q3 A): NO fixed "Full name" row here even though 021b §A7
	// draws one — `name` is reserved (attributeschema/compile.go:25), so it is
	// not a schema attribute, and the identity name is collected at A6 instead.
	// A7 renders the compiled bag only, so its "skip entirely when empty" state
	// (021b §A7) still holds.
	Summary FormSummary
	Submit  Button // "Continue"
	// NOTE (032ea §11 C26): no Help link — shell-auth's footer already renders
	// "Need help? Contact your administrator." on every auth page, and an unused
	// field would be a dead member (rule 10).
}

// RegisterPasskeyPage is the A8 data (021b §A8): a benefits primer, a primary
// "Create a passkey" button that drives the EXISTING /webauthn/registration/*
// pair, an unconditional "Skip for now", and a post-creation confirmation
// state (a-alert success, not a toast — 021b §A8 Q6).
type RegisterPasskeyPage struct {
	Action string // POST /register/passkey — both the skip and the continue submit here
	Skip   Button // "Skip for now" — UNCONDITIONAL (032ea §8 Q2: zero-credential window accepted)
	// Continue is the confirmation state's only exit (021b §A8 Q6). It is a
	// SUBMIT, not the drafted Next Link: nextAfterProfile performs EndSession
	// on the OIDC path (032ea §8 Q8/C21) and a GET never mutates (032c D25),
	// so the exit has to be a POST like every other flow transition here.
	Continue Button
	Create   Button // "Create a passkey" — rendered raw with data-a-passkey-create (032ea Q9 A)
	Confirm  bool   // true on the post-creation state
	// CreatedURL is where the ceremony lands: the ?created=1 confirmation
	// state (032ea §11 C25 — client-asserted display, no seam to verify a
	// ceremony just completed). Carried as the Create button's data-a-next;
	// the hook derives the /webauthn/ base from location.pathname.
	CreatedURL string
}

// RecoverPage is the A11 data (021c §A11 / 032eb §7.2): the request form, the
// throttle alert, and the ONE uniform success state. Sent replaces the form —
// the copy never says whether the address exists (D-E6).
type RecoverPage struct {
	Action     string
	EmailField Field
	Submit     Button // "Send reset link"
	Summary    FormSummary
	Alert      Alert // throttle (variant danger) — coarse copy, no retry count
	Sent       bool  // the uniform success state
	SentAlert  Alert // "If an account exists for that email, …"
}

// RecoverConfirmPage is the A12 data (021c §A12 / 032eb §7.3): the code plus
// the new password twice. The expired/used/invalid state is the SAME page with
// one summary — three states, one message (no which-state leak).
type RecoverConfirmPage struct {
	Action        string
	CodeField     Field // Body = a-otp, prefilled from ?code=
	PasswordField Field // autocomplete="new-password"
	ConfirmField  Field
	Summary       FormSummary
	Submit        Button // "Set new password"
	RequestNew    Link   // "Request a new link" → /recover
}

// RecoverDonePage is the post-reset success state (021c §A12): two explicit
// actions, never a checkbox. Subject + Token carry the E15/A revoke envelope;
// NotNow is a link to sign-in (no second POST).
type RecoverDonePage struct {
	Action  string // POST /recover/revoke
	Subject string
	Token   string
	Success Alert
	Revoke  Button // "Sign out other devices" — primary
	NotNow  Button // "Not now" — secondary link to /login
}

// AccountSessionRow is one B8 row (032ed §6). The table markup is written by
// the page template rather than by ui.Table: ui.Row.Cells is
// map[string]string, so it cannot carry the per-row POST form the wireframe
// requires (032ed §15 C20).
type AccountSessionRow struct {
	ID       string
	Device   string
	Location string
	LastSeen string
	Current  bool
	// Action is the hidden form value: "sign_out" on the current row (it ends
	// this session, so it lands on the sign-out confirmation) and "revoke" on
	// every other row.
	Action string
	Label  string
	// FormID names the row's form so the confirm dialog's Confirm button can
	// submit it; the opener button carries data-a-confirm="<dialog id>".
	FormID  string
	Confirm ConfirmDialog
}

// AccountSessionsPage is B8 (032ed §6).
type AccountSessionsPage struct {
	Action string
	Rows   []AccountSessionRow
	// RevokeAll is nil when there is no OTHER session (022b: the button is
	// hidden, not disabled) — the per-row action already doubles as sign-out.
	RevokeAll        *Button
	RevokeAllFormID  string
	RevokeAllConfirm ConfirmDialog
	Alert            Alert
	Notice           string
	StepUp           *StepUpModal
}

// AccountAppRow is one B9 row (032ed §7). Scopes carries the SAME plain-language
// table consent used (E27/A), so the summary cannot drift from what was agreed.
type AccountAppRow struct {
	ClientID     string
	Name         string
	Scopes       ConsentScopes
	AuthorizedAt string
	LastUsed     string // em dash when the grant has never been used
	FormID       string
	Confirm      ConfirmDialog
}

// AccountAppsPage is B9 (032ed §7).
type AccountAppsPage struct {
	Action string
	Rows   []AccountAppRow
	Empty  *EmptyState
	Alert  Alert
	Notice string
	StepUp *StepUpModal
}

// AccountDangerPage is B10 (032ed §8): Deactivate only — the deferred Delete
// flow has no field here, so nothing on the page can promise it (E28/A).
type AccountDangerPage struct {
	Action     string
	FormID     string
	Deactivate Button
	Confirm    ConfirmDialog
	Alert      Alert
	Notice     string
	StepUp     *StepUpModal
}

// SessionExpiredPage is A16 (032ed §11). Action is the STORED step's human
// label, never a request value; "" ⇒ no pending-action line and no buttons
// (bare /login 404s, so a link there would loop — §15 C3).
type SessionExpiredPage struct {
	Action   string
	Continue *Button
	Cancel   *Button
	// Fallback is the "return to the app you were using" sentence rendered when
	// no live request is in scope.
	Fallback string
}

// ErrorDetail is one collapsed <details> row on A15's attributable branch
// (032ed §10): the engine-supplied error code and description, for the client
// developer — never the page's headline.
type ErrorDetail struct {
	Label string
	Value string
}

// ErrorPage is A15 (032ed §10), one struct for all three shapes: the internal
// terminal branch (Body = this package's own constant, optional BackLink), the
// attributable branch (ReturnTo + Details) and the unattributable branch (Body
// only). Title/headline is the shell's, so it can never be the raw code.
type ErrorPage struct {
	Body     string
	Variant  string // "warning" (a declined choice) | "danger" (a fault)
	ReturnTo *Button
	Details  []ErrorDetail
	BackLink *Link
}

// LogoutConfirmPage is A14 (032ed §9): the session-count summary and the three
// escalating actions. SignOutOthers/Everywhere are nil when their seam is
// absent — deny-closed: an action that cannot run is not offered at all.
type LogoutConfirmPage struct {
	Action           string // POST /logout
	Count            string
	SignOut          Button
	SignOutOthers    *Button
	OthersFormID     string
	Everywhere       *Button
	EverywhereFormID string
	EverywhereAlert  Alert
}
