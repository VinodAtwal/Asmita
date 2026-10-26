//go:build dev

package ui

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"testing"

	"github.com/VinodAtwal/Asmita/libs/ui/internal/oklch"
)

// TestGalleryHTTP is the OPTIONAL dev harness for the manual M1–M3 proofs
// (032b §5.3.4): a throwaway server that renders the component gallery the
// way a real route will — SecurityHeaders mints the nonce, the shell renders
// it. Build-tagged `dev`, so `make check` never depends on it:
//
//	go test -tags dev ./... -run TestGalleryHTTP -v -timeout 0
//
// The server stays up until Ctrl-C so the keyboard pass, the brand/theme
// walk-through and an ad-hoc axe run can all be driven against it.
func TestGalleryHTTP(t *testing.T) {
	mux := http.NewServeMux()
	mux.Handle("/assets/", StaticHandler())

	// The vendored axe-core bundle, so the §8 Q2 manual run can also be driven
	// from a real browser against the real CSP (same origin → script-src 'self').
	mux.HandleFunc("/axe.min.js", func(w http.ResponseWriter, _ *http.Request) {
		axe, err := os.ReadFile("testdata/axe.min.js")
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		_, _ = w.Write(axe)
	})

	// galleryPage's demo images — fixture content, not shipped assets.
	for path, svg := range map[string]string{
		"/assets/avatar.svg": avatarFixtureSVG,
		"/assets/qr.svg":     qrFixtureSVG,
	} {
		p, s := path, svg
		mux.HandleFunc(p, func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "image/svg+xml; charset=utf-8")
			_, _ = io.WriteString(w, s)
		})
	}

	shell := SecurityHeaders(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		page, shellName, err := harnessPage(r, "shell-console")
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		page.Nonce = NonceFromContext(r.Context())
		var buf strings.Builder
		if err := Render(&buf, shellName, "gallery", page); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		out := buf.String()
		// ?axe=1 server-side-injects the vendored axe-core runner (exactly as
		// TestGalleryAxe does) so a browser can read the result under the real
		// CSP — Trusted Types blocks any client-side injection, by design.
		if r.URL.Query().Get("axe") == "1" {
			out = injectAxe(out, page.Nonce)
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = io.WriteString(w, out)
	}))
	mux.Handle("/", shell)

	// The hx-get target: a fresh Page.Nonce per response, exactly as a real
	// fragment route would mint it.
	fragment := SecurityHeaders(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		page, shellName, err := harnessPage(r, "shell-bare")
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		page.Nonce = NonceFromContext(r.Context())
		page.Data = nil
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if err := Render(w, shellName, "gallery-fragment", page); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
		}
	}))
	mux.Handle("/gallery/row", fragment)

	srv := httptest.NewServer(mux)
	defer srv.Close()

	t.Logf("gallery dev harness: %s  (Ctrl-C to stop)", srv.URL)
	t.Logf("M1 keyboard pass + axe-core run target: %s/", srv.URL)
	t.Logf("re-run with -timeout 0 if you intend to leave it up")

	for _, path := range []string{"/", "/gallery/row"} {
		resp, err := http.Get(srv.URL + path)
		if err != nil {
			t.Fatalf("GET %s: %v", path, err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Errorf("GET %s = %d", path, resp.StatusCode)
		}
		if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/html") {
			t.Errorf("GET %s content-type = %q", path, ct)
		}
		if resp.Header.Get("Content-Security-Policy") == "" {
			t.Errorf("GET %s missing the CSP header", path)
		}
		if !strings.Contains(string(body), "<!doctype html>") {
			t.Errorf("GET %s did not render a full document", path)
		}
		if path == "/" && !strings.Contains(string(body), `hx-nonce="`) {
			t.Error("the gallery page must carry an hx-nonce")
		}
	}

	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
	<-sig
	signal.Stop(sig)
	t.Log("interrupted — harness stopped")
}

// harnessPage turns the walkthrough query string into a Page:
//
//	?shell=auth|account|console|operator|bare   (default: defaultShell)
//	?mode=light|dark|system                     (default: system)
//	?primary=oklch(35% 0.1 264)                 (tenant brand seed, 020a §8.4)
//
// Anything else is a 400 — the harness never guesses.
func harnessPage(r *http.Request, defaultShell string) (Page, string, error) {
	q := r.URL.Query()

	shellName := defaultShell
	if s := q.Get("shell"); s != "" {
		switch s {
		case "auth", "account", "console", "operator", "bare":
			shellName = "shell-" + s
		default:
			return Page{}, "", fmt.Errorf("unknown shell %q", s)
		}
	}

	page := galleryPage("")
	page.Branding.ProductName = q.Get("brand")

	page.Branding.Mode = ModeSystem
	if m := q.Get("mode"); m != "" {
		switch Mode(m) {
		case ModeLight, ModeDark, ModeSystem:
			page.Branding.Mode = Mode(m)
		default:
			return Page{}, "", fmt.Errorf("unknown mode %q", m)
		}
	}

	if p := q.Get("primary"); p != "" {
		c, err := oklch.Parse(p)
		if err != nil {
			return Page{}, "", fmt.Errorf("primary: %w", err)
		}
		page.Branding.Primary = c
	}
	if page.Branding.ProductName == "" {
		page.Branding.ProductName = DefaultBranding().ProductName
	}
	return page, shellName, nil
}

// Fixture images referenced by galleryPage. They are demo content, not shipped
// assets, so only this dev harness serves them — without these routes every
// gallery screenshot carries a broken-image icon.
const avatarFixtureSVG = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 40 40" role="img" aria-label="Avatar">
<rect width="40" height="40" rx="20" fill="#6366f1"/>
<circle cx="20" cy="16" r="6" fill="#fff"/>
<path d="M8 36a12 12 0 0 1 24 0z" fill="#fff"/>
</svg>`

const qrFixtureSVG = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 21 21" shape-rendering="crispEdges" role="img" aria-label="QR code">
<rect width="21" height="21" fill="#fff"/>
<g fill="#000">
<path d="M0 0h7v7H0zM14 0h7v7h-7zM0 14h7v7H0z"/>
</g>
<g fill="#fff">
<path d="M1 1h5v5H1zM15 1h5v5h-5zM1 15h5v5H1z"/>
</g>
<g fill="#000">
<path d="M2 2h3v3H2zM16 2h3v3h-3zM2 16h3v3H2z"/>
<path d="M9 1h1v1H9zM11 2h1v1h-1zM9 3h1v1H9zM11 4h1v1h-1zM8 6h1v1H8zM12 6h1v1h-1zM9 9h1v1H9zM11 9h1v1h-1zM1 9h1v1H1zM3 11h1v1H3zM5 10h1v1H5zM7 12h1v1H7zM9 11h1v1H9zM12 10h1v1h-1zM14 12h1v1h-1zM16 11h1v1h-1zM18 10h1v1h-1zM20 12h1v1h-1zM9 13h1v1H9zM11 14h1v1h-1zM13 13h1v1h-1zM15 15h1v1h-1zM17 16h1v1h-1zM19 14h1v1h-1zM10 16h1v1h-1zM12 18h1v1h-1zM14 17h1v1h-1zM16 19h1v1h-1zM18 20h1v1h-1zM10 20h1v1h-1zM13 20h1v1h-1zM8 15h1v1H8zM15 13h1v1h-1z"/>
</g>
</svg>`
