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
}
