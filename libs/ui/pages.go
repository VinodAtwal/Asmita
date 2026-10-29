package ui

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
