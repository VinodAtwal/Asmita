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

// AccountHomePage is the account-centre landing (033 §5.6): the h1 lives in
// the template and Panels are the shipped non-overview entries — one a-panel
// each, linking there. No identity text (L5) and no status queries (rule 10):
// the real cards live on B6/B7.
type AccountHomePage struct {
	Panels []Panel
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
