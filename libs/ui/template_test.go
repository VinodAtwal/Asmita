package ui

import (
	"bytes"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"testing/fstest"

	"github.com/VinodAtwal/Asmita/libs/ui/internal/oklch"
)

var shells = []string{"shell-auth", "shell-account", "shell-console", "shell-operator", "shell-bare"}

// U1: the gallery renders into all five shells with a set Branding and the
// head contract holds (doctype, data-theme, hashed app.css, exactly one
// id="main"); the four tenant/platform shells additionally carry the nonce'd
// <style>, while shell-bare stays un-branded (§5.3 / D6 anti-enumeration).
func TestRenderGalleryIntoEveryShell(t *testing.T) {
	branding := DefaultBranding()
	branding.ProductName = "Acme"
	branding.Mode = ModeDark
	// A set Branding means the derivation-relevant keys: without a primary
	// the style step is legitimately empty (step 4 of RenderStyle).
	primary, err := oklch.Parse("oklch(33% 0.1 264)")
	if err != nil {
		t.Fatalf("parse primary: %v", err)
	}
	branding.Primary = primary

	for _, shell := range shells {
		t.Run(shell, func(t *testing.T) {
			page := galleryPage("nonce-aaaaaaaaaaaaaaaa")
			page.Branding = branding

			var buf bytes.Buffer
			if err := Render(&buf, shell, "gallery", page); err != nil {
				t.Fatalf("Render(%s): %v", shell, err)
			}
			out := buf.String()

			// 032b §5.3: shell-bare is the D6/D6s anti-enumeration surface —
			// it never carries tenant branding, so it gets no <style> and no
			// tenant theme override; the four tenant/platform shells do.
			if shell == "shell-bare" {
				for _, bad := range []string{"<style", "Acme", `data-theme="dark"`} {
					if strings.Contains(out, bad) {
						t.Errorf("shell-bare must not carry tenant branding, found %q", bad)
					}
				}
				if !strings.Contains(out, `data-theme="system"`) {
					t.Error("shell-bare must stay on data-theme=\"system\"")
				}
			} else {
				for _, want := range []string{`data-theme="dark"`, `<style nonce="nonce-aaaaaaaaaaaaaaaa"`} {
					if !strings.Contains(out, want) {
						t.Errorf("%s output missing %q", shell, want)
					}
				}
			}

			for _, want := range []string{"<!doctype html>", AssetURL("app.css")} {
				if !strings.Contains(out, want) {
					t.Errorf("%s output missing %q", shell, want)
				}
			}
			if got := strings.Count(out, `id="main"`); got != 1 {
				t.Errorf("%s: id=\"main\" appears %d times, want exactly 1", shell, got)
			}
			if !strings.Contains(out, "<main") || !strings.Contains(out, `tabindex="-1"`) {
				t.Errorf("%s: <main> must be focusable", shell)
			}
		})
	}
}

// U1b (E5): a zero Branding renders operator/bare with defaults — no <style>,
// no tenant token declarations, data-theme="system" (020c §11 S5).
func TestRenderZeroBrandingOperatorAndBare(t *testing.T) {
	for _, shell := range []string{"shell-operator", "shell-bare"} {
		t.Run(shell, func(t *testing.T) {
			page := galleryPage("nonce-bbbbbbbbbbbbbbbb")
			page.Branding = Branding{}

			var buf bytes.Buffer
			if err := Render(&buf, shell, "gallery", page); err != nil {
				t.Fatalf("Render(%s) with zero Branding: %v", shell, err)
			}
			out := buf.String()

			if strings.Contains(out, "<style") {
				t.Errorf("%s: zero Branding must emit no <style> element", shell)
			}
			if strings.Contains(out, "--a-p-") || strings.Contains(out, "--a-color-") {
				t.Errorf("%s: zero Branding must declare no tenant tokens", shell)
			}
			if !strings.Contains(out, `data-theme="system"`) {
				t.Errorf("%s: data-theme must fall back to \"system\"", shell)
			}
		})
	}
}

// U1b (E5) — the operator shell's hardcoded platform chrome still renders
// with a zero Branding.
func TestOperatorShellHardcodedMark(t *testing.T) {
	page := galleryPage("nonce-cccccccccccccccc")
	page.Branding = Branding{}
	page.Nav = NavState{Base: "", Current: "/platform/tenants"}

	var buf bytes.Buffer
	if err := Render(&buf, "shell-operator", "gallery", page); err != nil {
		t.Fatalf("render: %v", err)
	}
	out := buf.String()
	for _, want := range []string{"Asmita Platform", "/platform/tenants", "/platform/health", "/platform/audit"} {
		if !strings.Contains(out, want) {
			t.Errorf("operator shell missing %q", want)
		}
	}
	if strings.Contains(out, `src=""`) {
		t.Error("operator shell must never render an empty img src")
	}
}

// U2 (E1): empty nonce fails closed with no bytes; unknown page and unknown
// shell error without a half document.
func TestRenderFailures(t *testing.T) {
	t.Run("empty nonce", func(t *testing.T) {
		var buf bytes.Buffer
		err := Render(&buf, "shell-bare", "gallery", Page{Title: "x", Nav: NavState{}})
		if !errors.Is(err, ErrNonceRequired) {
			t.Fatalf("err = %v, want ErrNonceRequired", err)
		}
		if buf.Len() != 0 {
			t.Fatalf("wrote %d bytes on a nonce failure", buf.Len())
		}
	})

	t.Run("unknown page", func(t *testing.T) {
		var buf bytes.Buffer
		err := Render(&buf, "shell-bare", "nope", Page{Nonce: "n", Title: "x"})
		if !errors.Is(err, ErrUndefinedPage) {
			t.Fatalf("err = %v, want ErrUndefinedPage", err)
		}
		if buf.Len() != 0 {
			t.Fatalf("wrote %d bytes on an unknown page", buf.Len())
		}
	})

	t.Run("unknown shell", func(t *testing.T) {
		var buf bytes.Buffer
		err := Render(&buf, "shell-nope", "gallery", Page{Nonce: "n", Title: "x", Branding: DefaultBranding()})
		if err == nil {
			t.Fatal("unknown shell must error")
		}
		if buf.Len() != 0 {
			t.Fatalf("wrote %d bytes on an unknown shell", buf.Len())
		}
	})
}

// U3 (E4): concurrent Render on the shared base is race-free.
func TestRenderConcurrent(t *testing.T) {
	const n = 100
	var wg sync.WaitGroup
	errs := make([]error, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			var buf bytes.Buffer
			shell := shells[i%len(shells)]
			page := "gallery"
			if i%2 == 0 {
				page = "gallery-fragment"
			}
			errs[i] = Render(&buf, shell, page, galleryPage(fmt.Sprintf("nonce-%016d", i)))
		}(i)
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("render %d: %v", i, err)
		}
	}
}

// U4 + U20 (E3/D3): a duplicate {{define}} across files is a loud error
// naming every offending file — never the silent last-wins trap.
func TestCheckDefinesDuplicate(t *testing.T) {
	cases := []struct {
		name string
		fsys fstest.MapFS
	}{
		{"duplicate partial", fstest.MapFS{
			"templates/components/a.html": {Data: []byte(`{{define "a-button"}}x{{end}}`)},
			"templates/components/b.html": {Data: []byte(`{{define "a-button"}}y{{end}}`)},
		}},
		{"duplicate page", fstest.MapFS{
			"templates/pages/one.html": {Data: []byte(`{{define "login"}}x{{end}}`)},
			"templates/pages/two.html": {Data: []byte(`{{define "login"}}y{{end}}`)},
		}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := checkDefines(tc.fsys)
			if !errors.Is(err, ErrDuplicateDefine) {
				t.Fatalf("err = %v, want ErrDuplicateDefine", err)
			}
			msg := err.Error()
			for _, want := range []string{".html"} {
				if !strings.Contains(msg, want) {
					t.Errorf("error must name the offending files: %s", msg)
				}
			}
			if !strings.Contains(msg, "defined in") {
				t.Errorf("error must list every file: %s", msg)
			}
		})
	}
}

// U17 (E10): the auth shell never renders a self-link.
func TestAuthShellSelfLinkSuppressed(t *testing.T) {
	base := "/t/acme"
	cases := []struct {
		name        string
		current     string
		wantLogin   bool
		wantRecover bool
	}{
		{"/login", "/login", false, true},
		{"/recover", "/recover", true, false},
		{"/register", "/register", true, true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			page := galleryPage("nonce-dddddddddddddddd")
			page.Nav = NavState{Base: base, Current: tc.current}

			var buf bytes.Buffer
			if err := Render(&buf, "shell-auth", "gallery", page); err != nil {
				t.Fatalf("render: %v", err)
			}
			out := buf.String()

			if got := strings.Contains(out, `href="`+base+`/login"`); got != tc.wantLogin {
				t.Errorf("back-to-sign-in link present = %v, want %v", got, tc.wantLogin)
			}
			if got := strings.Contains(out, `href="`+base+`/recover"`); got != tc.wantRecover {
				t.Errorf("recovery link present = %v, want %v", got, tc.wantRecover)
			}
			// Never a self-link, whichever page we are on.
			if strings.Contains(out, `href="`+base+tc.current+`"`) && tc.current == "/login" {
				t.Error("auth shell rendered a self-referential /login link")
			}
		})
	}
}

// U14 (033 §6.1): NavState.Items drives the account sidebar — aria-current on
// exactly the matching item, every shipped href correct, and empty Items ⇒ no
// sidebar links (the gallery passes none).
func TestAccountShellNav(t *testing.T) {
	page := galleryPage("nonce-eeeeeeeeeeeeeeee")
	page.Nav = NavState{
		Base: "/t/acme", Current: "/account/backup-codes",
		Items: []NavItem{
			{Label: "Overview", Path: "/account"},
			{Label: "Authenticator app", Path: "/account/authenticator"},
			{Label: "Backup codes", Path: "/account/backup-codes"},
		},
	}

	var buf bytes.Buffer
	if err := Render(&buf, "shell-account", "gallery", page); err != nil {
		t.Fatalf("render: %v", err)
	}
	out := buf.String()

	if got := strings.Count(out, `aria-current="page"`); got != 1 {
		t.Fatalf("aria-current=\"page\" appears %d times, want exactly 1", got)
	}
	if !strings.Contains(out, `href="/t/acme/account/backup-codes" aria-current="page"`) {
		t.Error("aria-current must sit on the Backup codes item")
	}
	for _, h := range []string{"/t/acme/account", "/t/acme/account/authenticator", "/t/acme/account/backup-codes"} {
		if !strings.Contains(out, `href="`+h+`"`) {
			t.Errorf("account nav missing href %q", h)
		}
	}
	if !strings.Contains(out, `>Overview</a>`) || !strings.Contains(out, `>Authenticator app</a>`) {
		t.Error("account nav must render the shipped labels")
	}

	// Empty Items ⇒ no sidebar links at all (gallery still renders).
	page.Nav.Items = nil
	buf.Reset()
	if err := Render(&buf, "shell-account", "gallery", page); err != nil {
		t.Fatalf("render with empty Items: %v", err)
	}
	if strings.Contains(buf.String(), `a-shell__nav-link`) {
		t.Error("empty Items must render no sidebar nav links")
	}
}

// U21b: the console shell renders all 11 019 §5.3 items including the
// Security sub-links, and marks the current one.
func TestConsoleShellNav(t *testing.T) {
	page := galleryPage("nonce-ffffffffffffffff")
	page.Nav = NavState{Base: "/t/acme", Current: "/admin/security/idp"}

	var buf bytes.Buffer
	if err := Render(&buf, "shell-console", "gallery", page); err != nil {
		t.Fatalf("render: %v", err)
	}
	out := buf.String()

	want := []string{
		"/t/acme/admin", "/t/acme/admin/users", "/t/acme/admin/groups",
		"/t/acme/admin/roles", "/t/acme/admin/attribute-schema",
		"/t/acme/admin/sessions", "/t/acme/admin/security/keys",
		"/t/acme/admin/security/idp", "/t/acme/admin/security/clients",
		"/t/acme/admin/audit", "/t/acme/admin/provisioning",
		"/t/acme/admin/compliance", "/t/acme/admin/settings",
	}
	for _, h := range want {
		if !strings.Contains(out, `href="`+h+`"`) {
			t.Errorf("console nav missing href %q", h)
		}
	}
	if got := strings.Count(out, `aria-current="page"`); got != 1 {
		t.Fatalf("aria-current appears %d times, want exactly 1", got)
	}
	if !strings.Contains(out, `href="/t/acme/admin/security/idp" aria-current="page"`) {
		t.Error("aria-current must sit on the Identity providers sub-item")
	}
	// The right-rail placeholder ships empty in S1b (020c §3.4).
	if !strings.Contains(out, `<aside class="a-shell__rail"`) {
		t.Error("console shell must render the right-rail placeholder")
	}
}

// U22: the skip link targets #main and every shell provides it.
func TestSkipLinkAndMainLandmark(t *testing.T) {
	for _, shell := range shells {
		t.Run(shell, func(t *testing.T) {
			var buf bytes.Buffer
			if err := Render(&buf, shell, "gallery", galleryPage("nonce-1111111111111111")); err != nil {
				t.Fatalf("render: %v", err)
			}
			out := buf.String()
			if !strings.Contains(out, `class="a-skip-link" href="#main"`) {
				t.Errorf("%s: missing the skip link targeting #main", shell)
			}
			if got := strings.Count(out, `id="main"`); got != 1 {
				t.Errorf("%s: id=\"main\" count = %d, want 1", shell, got)
			}
		})
	}
}

// The auth shell is the only one that owns the page <h1> (032b §5.3.2); the
// other four take it from the page content (020c §3.1 — one h1 per page,
// in content).
func TestAuthShellRendersTitle(t *testing.T) {
	page := galleryPage("nonce-2222222222222222")
	page.Title = "Sign in"
	page.Nav = NavState{Base: "/t/acme", Current: "/login"}

	var buf bytes.Buffer
	if err := Render(&buf, "shell-auth", "gallery", page); err != nil {
		t.Fatalf("render: %v", err)
	}
	if !strings.Contains(buf.String(), "<h1>Sign in</h1>") {
		t.Error("auth shell must render the page title as the h1")
	}
}

// Nav-collapse contract (032b §5.5 / 020c §6 / 019 §5.3): each two-column
// shell ships exactly one hamburger disclosure whose aria-controls resolves to
// its own <nav id>, and the button starts `hidden` so a no-JS page keeps a
// plain stacked nav. The single-column shells must not carry one.
func TestTwoColumnShellsCarryNavToggle(t *testing.T) {
	nonce := "nonce-3333333333333333"
	twoColumn := map[string]string{
		"shell-console":  "shell-console-nav",
		"shell-account":  "shell-account-nav",
		"shell-operator": "shell-operator-nav",
	}
	for shell, navID := range twoColumn {
		t.Run(shell, func(t *testing.T) {
			var buf bytes.Buffer
			if err := Render(&buf, shell, "gallery", galleryPage(nonce)); err != nil {
				t.Fatalf("Render(%s): %v", shell, err)
			}
			out := buf.String()
			for _, want := range []string{
				"data-a-nav-toggle",
				`aria-controls="` + navID + `"`,
				`aria-expanded="false"`,
				`hidden>Menu</button>`,
				`id="` + navID + `"`,
			} {
				if !strings.Contains(out, want) {
					t.Errorf("%s output missing %q", shell, want)
				}
			}
			if n := strings.Count(out, "data-a-nav-toggle"); n != 1 {
				t.Errorf("%s must carry exactly one nav toggle, got %d", shell, n)
			}
		})
	}

	for _, shell := range []string{"shell-auth", "shell-bare"} {
		t.Run(shell, func(t *testing.T) {
			var buf bytes.Buffer
			if err := Render(&buf, shell, "gallery", galleryPage(nonce)); err != nil {
				t.Fatalf("Render(%s): %v", shell, err)
			}
			if strings.Contains(buf.String(), "data-a-nav-toggle") {
				t.Errorf("%s is single-column and must not carry a nav toggle", shell)
			}
		})
	}
}
