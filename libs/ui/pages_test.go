package ui

import (
	"bytes"
	"errors"
	"html/template"
	"os"
	"regexp"
	"strings"
	"testing"
)

// --- U39: the two auth pages render by DEFINE NAME, from their owning module --

func loginFixture(step string) Page {
	body, _ := RenderPartial("a-input", Input{
		ID: "identifier", Name: "identifier", Autocomplete: "username webauthn", Required: true})
	pw, _ := RenderPartial("a-password", PasswordInput{
		ID: "password", Name: "password", Autocomplete: "current-password", Required: true})
	l := LoginPage{
		Step:   step,
		Action: "/t/acme/login?authRequestID=req-1",
		ReenterLink: Link{
			Href: "/t/acme/login?authRequestID=req-1&reenter=1", Text: "Not you?"},
		IdentifierText: "alice@acme.test",
		IdentifierField: Field{
			ID: "identifier", Label: "Email or username", Required: true, Body: body},
		PasswordField: Field{
			ID: "password", Label: "Password", Required: true, Body: pw},
		Submit: Button{Label: "Sign in", Variant: "primary", Type: "submit",
			Name: "action", Value: stepSubmit(step)},
	}
	if step != "identifier" {
		l.Summary = FormSummary{
			Heading: "We couldn't sign you in",
			Errors:  []FieldError{{ID: "password", Message: "Email or password is incorrect."}},
		}
	}
	return Page{
		Title: "Sign in", Branding: DefaultBranding(),
		Nonce: "nonce-11111111111111",
		Nav:   NavState{Base: "/t/acme", Current: "/login"},
		Data:  l,
	}
}

func stepSubmit(step string) string {
	if step == "identifier" {
		return "continue"
	}
	return "verify"
}

func consentFixture() Page {
	return Page{
		Title: "Acme App wants access", Branding: DefaultBranding(),
		Nonce: "nonce-22222222222222",
		Nav:   NavState{Base: "/t/acme", Current: "/consent"},
		Data: ConsentPage{
			Action:         "/t/acme/consent?authRequestID=req-1",
			ReenterLink:    Link{Href: "/t/acme/login?authRequestID=req-1&reenter=1", Text: "Switch account"},
			IdentifierText: "Signed in as alice@acme.test",
			Scopes: ConsentScopes{Scopes: []Scope{
				{Name: "openid", Description: "Confirm your identity"},
				{Name: "email", Description: "See your email address"},
			}},
			Allow: Button{Label: "Allow", Variant: "primary", Type: "submit", Name: "action", Value: "allow"},
			Deny:  Button{Label: "Deny", Variant: "secondary", Type: "submit", Name: "action", Value: "deny"},
		},
	}
}

// U39 (032c R1): Render takes the DEFINE NAME, not the filename. Both steps of
// the login page render clean, and "login.html" is an error — proving the page
// is testable in the module that owns it rather than only through authn.
func TestRenderLoginAndConsentByDefineName(t *testing.T) {
	for _, step := range []string{"identifier", "credential"} {
		var buf bytes.Buffer
		if err := Render(&buf, "shell-auth", "login", loginFixture(step)); err != nil {
			t.Fatalf("render login %s: %v", step, err)
		}
		if !strings.Contains(buf.String(), `<form class="a-form"`) {
			t.Errorf("login %s did not render the a-form page body", step)
		}
	}

	var buf bytes.Buffer
	if err := Render(&buf, "shell-auth", "consent", consentFixture()); err != nil {
		t.Fatalf("render consent: %v", err)
	}
	if !strings.Contains(buf.String(), "Acme App wants access") {
		t.Error("consent title did not reach the shell h1")
	}

	buf.Reset()
	if err := Render(&buf, "shell-auth", "login.html", loginFixture("identifier")); !errors.Is(err, ErrUndefinedPage) {
		t.Errorf("Render(…, \"login.html\", …) err = %v, want ErrUndefinedPage", err)
	}
}

// U40 (032c §5.8): on the login page the shell suppresses its own "Back to
// sign-in" self-link; on the consent page both auth links are present.
func TestAuthShellLinkConditionsForSignInPages(t *testing.T) {
	cases := []struct {
		current     string
		wantLogin   bool
		wantRecover bool
	}{
		{"/login", false, true},
		{"/consent", true, true},
	}
	for _, tc := range cases {
		t.Run(tc.current, func(t *testing.T) {
			page := consentFixture()
			page.Nav.Current = tc.current
			var buf bytes.Buffer
			if err := Render(&buf, "shell-auth", "consent", page); err != nil {
				t.Fatalf("render: %v", err)
			}
			out := buf.String()
			if got := strings.Contains(out, `href="/t/acme/login"`); got != tc.wantLogin {
				t.Errorf("back-to-sign-in present = %v, want %v", got, tc.wantLogin)
			}
			if got := strings.Contains(out, `href="/t/acme/recover"`); got != tc.wantRecover {
				t.Errorf("recover link present = %v, want %v", got, tc.wantRecover)
			}
		})
	}
}

// U49 (032c §5.8 / D23): RenderPartial is the missing half of 020b §3.2 — it
// composes a component into a page and, on an unknown name, returns an error
// instead of panicking.
func TestRenderPartial(t *testing.T) {
	got, err := RenderPartial("a-input", Input{ID: "identifier", Name: "identifier", Required: true})
	if err != nil {
		t.Fatalf("RenderPartial: %v", err)
	}
	for _, want := range []string{`class="a-input"`, `id="identifier"`, `required`} {
		if !strings.Contains(string(got), want) {
			t.Errorf("a-input body missing %q: %s", want, got)
		}
	}

	if _, err := RenderPartial("nope", Input{}); err == nil {
		t.Error("RenderPartial(\"nope\") must return an error, not a panic")
	}
	if _, err := RenderPartial("a-input", struct{ Bad int }{1}); err == nil {
		t.Error("RenderPartial with mismatched data must return an error")
	}
}

// U53 (032c R6): every a-* class token the two auth pages actually RENDER must
// resolve to a selector in base.css or components.css. This is the test that
// would have caught the a-form / a-identity defect before it shipped — a page
// can only compose vocabulary the stylesheet knows.
func TestSignInPagesUseOnlyStyledClasses(t *testing.T) {
	css, err := os.ReadFile("static/components.css")
	if err != nil {
		t.Fatalf("read components.css: %v", err)
	}
	base, err := os.ReadFile("static/base.css")
	if err != nil {
		t.Fatalf("read base.css: %v", err)
	}
	styles := string(css) + "\n" + string(base)

	classAttr := regexp.MustCompile(`class="([^"]*)"`)
	tokenRe := regexp.MustCompile(`^a-[a-z0-9-]+$`)

	for _, tc := range []struct{ name, html string }{
		{"login/A1", renderFor(t, loginFixture("identifier"), "login")},
		{"login/A2", renderFor(t, loginFixture("credential"), "login")},
		{"consent/A5", renderFor(t, consentFixture(), "consent")},
	} {
		seen := map[string]bool{}
		for _, m := range classAttr.FindAllStringSubmatch(tc.html, -1) {
			for _, tok := range strings.Fields(m[1]) {
				if !tokenRe.MatchString(tok) || seen[tok] {
					continue
				}
				seen[tok] = true
				// A modifier (a-button--md) layers on its base (a-button); the
				// base is what must carry the rule. A bare token must carry its
				// own.
				check := tok
				if i := strings.Index(tok, "--"); i > 0 {
					check = tok[:i]
				}
				if !strings.Contains(styles, "."+check) {
					t.Errorf("%s renders class %q with no rule for %q in base.css/components.css",
						tc.name, tok, check)
				}
			}
		}
		if len(seen) == 0 {
			t.Errorf("%s rendered no a-* classes at all", tc.name)
		}
	}
}

func renderFor(t *testing.T, p Page, name string) string {
	t.Helper()
	var buf bytes.Buffer
	if err := Render(&buf, "shell-auth", name, p); err != nil {
		t.Fatalf("render %s: %v", name, err)
	}
	return buf.String()
}

// --- U33–U35 (032d §6): the three MFA pages render by define name ---

// U33 — MFAChallengePage: the define resolves and the OTP label, hint, backup
// link and alternate link all reach the output.
func mfaChallengeFixture() Page {
	otp, _ := RenderPartial("a-otp", OTP{ID: "code", Name: "code", Length: 6})
	return Page{
		Title: "Two-factor authentication", Branding: DefaultBranding(),
		Nonce: "nonce-33333333333333",
		Nav:   NavState{Base: "/t/acme", Current: "/mfa"},
		Data: MFAChallengePage{
			Action:        "/t/acme/mfa?authRequestID=req-1",
			AuthRequestID: "req-1",
			Mode:          "backup",
			OTPField:      Field{ID: "code", Label: "Authentication code", Required: true, Body: otp},
			Hint:          "Codes change every 30 seconds.",
			BackupLink: Link{
				Href: "/t/acme/mfa?authRequestID=req-1&mode=backup", Text: "Use a backup code"},
			Alternate: Link{
				Href: "/t/acme/login?authRequestID=req-1&reenter=1", Text: "Use a different method"},
			Submit: Button{Label: "Verify", Variant: "primary", Type: "submit",
				Name: "action", Value: "verify"},
		},
	}
}

func TestRenderMFAChallenge(t *testing.T) {
	out := renderFor(t, mfaChallengeFixture(), "mfa-challenge")
	for _, want := range []string{
		"Authentication code",
		"Codes change every 30 seconds.",
		`href="/t/acme/mfa?authRequestID=req-1&amp;mode=backup"`,
		"Use a backup code",
		`href="/t/acme/login?authRequestID=req-1&amp;reenter=1"`,
		"Use a different method",
		// §5.12: the form carries both hidden inputs, so mode and the row id
		// survive the POST whatever the action's query holds.
		`<input type="hidden" name="authRequestID" value="req-1">`,
		`<input type="hidden" name="mode" value="backup">`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("mfa-challenge output missing %q", want)
		}
	}
}

// U34 — EnrolTOTPPage: the define resolves and the manual-key copy button
// carries the key in data-a-copy-text (the QR data: URI survives the URL
// attribute filter — QR.Src is a template.URL, §5.12 build deviation b).
func enrolTOTPFixture() Page {
	manual := "JBSW Y3DP EHPK 3PXP D32E HPK3 PXP"
	qr, _ := RenderPartial("a-qr", QR{
		Src:       template.URL("data:image/png;base64,iVBORw0KGgo="),
		Alt:       "Scan this QR code with your authenticator app",
		ManualKey: manual,
	})
	return Page{
		Title: "Set up two-factor authentication", Branding: DefaultBranding(),
		Nonce: "nonce-44444444444444",
		Nav:   NavState{Base: "/t/acme", Current: "/register/mfa"},
		Data: EnrolTOTPPage{
			QR:          qr,
			ManualKey:   manual,
			ContinueURL: "/t/acme/register/mfa?authRequestID=req-1&verify=1",
			HelpURL:     "/t/acme/help/authenticator-app",
		},
	}
}

func TestRenderEnrolTOTP(t *testing.T) {
	out := renderFor(t, enrolTOTPFixture(), "enrol-totp")
	if !strings.Contains(out, `data-a-copy-text="JBSW Y3DP EHPK 3PXP D32E HPK3 PXP"`) {
		t.Error("enrol-totp missing the manual-key copy button payload")
	}
	if !strings.Contains(out, `src="data:image/png;base64,iVBORw0KGgo="`) {
		t.Error("enrol-totp QR src did not render verbatim (template.URL deviation)")
	}
}

// U35 — BackupCodesPage: generate render carries the codes grid plus the
// copy/download payloads; the placeholder render (Issued) carries neither.
var backupCodes = []string{
	"11111111", "22222222", "33333333", "44444444", "55555555",
	"66666666", "77777777", "88888888", "99999999", "10101010",
}

func backupCodesFixture(issued bool) Page {
	p := BackupCodesPage{
		Action: "/t/acme/register/backup-codes?authRequestID=req-1",
		Issued: issued,
	}
	if !issued {
		p.Codes = backupCodes
		p.CodesText = strings.Join(backupCodes, "\n")
		p.Acknowledge = Checkbox{ID: "saved", Name: "saved", Label: "I have saved these codes"}
		p.Submit = Button{Label: "Done", Variant: "primary", Type: "submit",
			Name: "action", Value: "done"}
	}
	return Page{
		Title: "Recovery codes", Branding: DefaultBranding(),
		Nonce: "nonce-55555555555555",
		Nav:   NavState{Base: "/t/acme", Current: "/register/backup-codes"},
		Data:  p,
	}
}

func TestRenderBackupCodesGenerate(t *testing.T) {
	out := renderFor(t, backupCodesFixture(false), "backup-codes")
	if !strings.Contains(out, "a-code-grid") {
		t.Error("generate render missing the codes grid")
	}
	for _, code := range backupCodes {
		if !strings.Contains(out, code) {
			t.Errorf("generate render missing code %q", code)
		}
	}
	want := strings.Join(backupCodes, "\n")
	for _, attr := range []string{"data-a-copy-text", "data-a-download-text"} {
		re := regexp.MustCompile(attr + `="([^"]*)"`)
		m := re.FindStringSubmatch(out)
		if m == nil {
			t.Errorf("generate render missing %s", attr)
			continue
		}
		if m[1] != want {
			t.Errorf("%s payload = %q, want the joined codes", attr, m[1])
		}
	}
}

func TestRenderBackupCodesPlaceholder(t *testing.T) {
	out := renderFor(t, backupCodesFixture(true), "backup-codes")
	if !strings.Contains(out, "Codes already generated") {
		t.Error("placeholder render missing its notice")
	}
	if strings.Contains(out, "a-code-grid") {
		t.Error("placeholder render must not show the codes grid")
	}
	if strings.Contains(out, "data-a-copy-text") {
		t.Error("placeholder render must not carry a copy payload")
	}
	if strings.Contains(out, "data-a-download-text") {
		t.Error("placeholder render must not carry a download payload")
	}
}
