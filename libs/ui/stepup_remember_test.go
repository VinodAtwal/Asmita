package ui

import (
	"strings"
	"testing"
)

// U15 (033 D14) — a-modal carries the server-driven open state: Open ⇒ the
// `open` attribute (step-up dialog visible without JS), otherwise absent.
func TestModalOpenAttribute(t *testing.T) {
	open, err := RenderPartial("a-modal", Modal{
		ID: "stepup", Title: "Confirm it's you", Open: true,
	})
	if err != nil {
		t.Fatalf("render a-modal (open): %v", err)
	}
	if !strings.Contains(string(open), `aria-labelledby="stepup-title" open>`) {
		t.Errorf("Open=true modal missing the open attribute: %s", open)
	}

	closed, err := RenderPartial("a-modal", Modal{
		ID: "stepup", Title: "Confirm it's you",
	})
	if err != nil {
		t.Fatalf("render a-modal (closed): %v", err)
	}
	if strings.Contains(string(closed), `" open>`) {
		t.Errorf("Open=false modal carries the open attribute: %s", closed)
	}
	if !strings.Contains(string(closed), `aria-labelledby="stepup-title">`) {
		t.Errorf("closed modal missing its labelledby: %s", closed)
	}
}

// U16 (033 §5.11) — a-confirm-dialog .Form set ⇒ the confirm button submits
// the real action form (form= + type=submit, no dialog-close fallback);
// unset ⇒ the shipped method="dialog" close button, unchanged.
func TestConfirmDialogFormAttr(t *testing.T) {
	withForm, err := RenderPartial("a-confirm-dialog", ConfirmDialog{
		ID: "confirm-remove", Title: "Remove the authenticator app?",
		ConfirmLabel: "Remove", Form: "authenticator-remove", Danger: true,
	})
	if err != nil {
		t.Fatalf("render a-confirm-dialog (form): %v", err)
	}
	s := string(withForm)
	if !strings.Contains(s, `form="authenticator-remove" type="submit"`) {
		t.Errorf("Form-set confirm button missing form=/type=submit: %s", s)
	}
	if strings.Contains(s, `value="confirm"`) {
		t.Errorf("Form-set dialog must not fall back to value=confirm: %s", s)
	}
	if !strings.Contains(s, `value="cancel"`) {
		t.Errorf("Form-set dialog missing the cancel close button: %s", s)
	}

	withoutForm, err := RenderPartial("a-confirm-dialog", ConfirmDialog{
		ID: "confirm-logout", Title: "Sign out?", ConfirmLabel: "Sign out",
	})
	if err != nil {
		t.Fatalf("render a-confirm-dialog (no form): %v", err)
	}
	s = string(withoutForm)
	if !strings.Contains(s, `value="confirm"`) {
		t.Errorf("Form-unset confirm button missing value=confirm: %s", s)
	}
	if strings.Contains(s, `type="submit"`) {
		t.Errorf("Form-unset dialog must not carry type=submit: %s", s)
	}
	if !strings.Contains(s, `<form method="dialog">`) {
		t.Errorf("Form-unset dialog missing method=dialog wrappers: %s", s)
	}
}

// U17 (033 D9/D18) — the remember opt-in is page-gated and never pre-checked:
// LoginPage.RememberOptIn false ⇒ no checkbox; true ⇒ present, unchecked,
// with the fixed A2 copy. Same gate on MFAChallengePage, additionally
// conditioned on RememberHours > 0, and the box names its window in hours.
func TestRememberOptInGates(t *testing.T) {
	// A2 login, gate off (the fixture never opts in).
	off := renderFor(t, loginFixture("credential"), "login")
	if strings.Contains(off, `id="remember"`) {
		t.Error("RememberOptIn=false login render carries the remember checkbox")
	}

	// A2 login, gate on ⇒ present and unchecked with the fixed copy.
	on := loginFixture("credential")
	lp := on.Data.(LoginPage)
	lp.RememberOptIn = true
	lp.RememberBox = Checkbox{
		ID: "remember", Name: "remember", Value: "1",
		Label: "Stay signed in on this device",
		Help:  "Don't use this on a shared device.",
	}
	on.Data = lp
	out := renderFor(t, on, "login")
	for _, want := range []string{
		`id="remember" name="remember" value="1"`,
		"Stay signed in on this device",
		// html/template escapes the apostrophe → assert past it.
		"use this on a shared device.",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("opted-in login render missing %q", want)
		}
	}
	if strings.Contains(out, `value="1" checked`) {
		t.Error("remember checkbox must never render pre-checked")
	}

	// A4 MFA challenge: (opt-in && hours > 0) is the gate.
	for _, tc := range []struct {
		name   string
		optIn  bool
		hours  int
		expect bool
	}{
		{"opt-in false, hours set", false, 8, false},
		{"opt-in true, hours zero", true, 0, false},
		{"opt-in true, hours set", true, 8, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			page := mfaChallengeFixture()
			mp := page.Data.(MFAChallengePage)
			mp.RememberOptIn = tc.optIn
			mp.RememberHours = tc.hours
			mp.RememberBox = Checkbox{
				ID: "remember", Name: "remember", Value: "1",
				Label: "Remember this device",
				Help:  "Skip this check on this device for up to 8 hours.",
			}
			page.Data = mp
			out := renderFor(t, page, "mfa-challenge")
			got := strings.Contains(out, `id="remember"`)
			if got != tc.expect {
				t.Fatalf("checkbox present = %v, want %v", got, tc.expect)
			}
			if tc.expect {
				for _, want := range []string{"Remember this device", "up to 8 hours"} {
					if !strings.Contains(out, want) {
						t.Errorf("MFA render missing %q", want)
					}
				}
			}
		})
	}
}
