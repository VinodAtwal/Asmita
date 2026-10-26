package ui

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
)

// U15 — the wrapper sets the whole header set, and hands a fresh, unique
// nonce to the handler that appears verbatim in the CSP string.
func TestSecurityHeadersSet(t *testing.T) {
	type seen struct {
		nonce string
		hdr   http.Header
	}

	var out seen
	inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		out.nonce = NonceFromContext(r.Context())
		out.hdr = w.Header()
		w.WriteHeader(http.StatusOK)
	})

	// Two requests must produce two different nonces (hx-csp nonce reuse).
	var nonces []string
	for i := 0; i < 2; i++ {
		h := SecurityHeaders(inner)
		req := httptest.NewRequest(http.MethodGet, "/t/acme/login", nil)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		nonces = append(nonces, out.nonce)
	}

	if out.nonce == "" {
		t.Fatal("NonceFromContext returned an empty nonce inside a wrapped request")
	}
	if len(out.nonce) < 40 {
		t.Errorf("nonce %q is shorter than a 32-byte base64 value", out.nonce)
	}
	if nonces[0] == nonces[1] {
		t.Error("two wrapped requests must get distinct nonces")
	}

	csp := out.hdr.Get("Content-Security-Policy")
	if csp == "" {
		t.Fatal("missing Content-Security-Policy")
	}
	if !strings.Contains(csp, "frame-ancestors 'none'") {
		t.Error("CSP missing frame-ancestors 'none'")
	}
	if !strings.Contains(csp, "'nonce-"+out.nonce+"'") {
		t.Errorf("the request nonce must appear in the CSP: %s", csp)
	}
	if strings.Count(csp, "'nonce-"+out.nonce+"'") != 2 {
		t.Errorf("nonce must appear in both script-src and style-src, got %d hits", strings.Count(csp, "'nonce-"+out.nonce+"'"))
	}

	if got := out.hdr.Get("X-Content-Type-Options"); got != "nosniff" {
		t.Errorf("X-Content-Type-Options = %q, want nosniff", got)
	}
	if got := out.hdr.Get("Referrer-Policy"); got != "no-referrer" {
		t.Errorf("Referrer-Policy = %q, want no-referrer (Q3=B)", got)
	}
	if got := out.hdr.Get("Cache-Control"); got != "no-store" {
		t.Errorf("Cache-Control = %q, want no-store (nonce/markup coupling)", got)
	}
}

// Outside a SecurityHeaders-wrapped request the nonce is "" so Page.Nonce
// fails closed (E1) rather than rendering a nonce-less page.
func TestNonceFromContextEmpty(t *testing.T) {
	if got := NonceFromContext(context.Background()); got != "" {
		t.Errorf("NonceFromContext outside a wrapped request = %q, want empty", got)
	}
}

// U25 — the CSP is asserted against the full 020 §3 S6 string plus the
// hx-csp Trusted-Types pair: no unsafe-inline, no unsafe-eval, nothing extra.
func TestCSPExactString(t *testing.T) {
	const want = "script-src 'self' 'nonce-%s'; style-src 'self' 'nonce-%s'; " +
		"img-src 'self' data:; font-src 'self'; connect-src 'self'; object-src 'none'; " +
		"base-uri 'none'; frame-ancestors 'none'; " +
		"require-trusted-types-for 'script'; trusted-types htmx"

	got := formatCSP("TESTNONCE")
	expected := fmt.Sprintf(want, "TESTNONCE", "TESTNONCE")
	if got != expected {
		t.Errorf("CSP mismatch\n got: %s\nwant: %s", got, expected)
	}

	for _, bad := range []string{"unsafe-inline", "unsafe-eval", "unsafe-hashes", "*"} {
		if strings.Contains(got, bad) {
			t.Errorf("CSP must not contain %q: %s", bad, got)
		}
	}
	for _, dir := range []string{
		"script-src 'self'", "style-src 'self'", "img-src 'self' data:",
		"font-src 'self'", "connect-src 'self'", "object-src 'none'",
		"base-uri 'none'", "frame-ancestors 'none'",
		"require-trusted-types-for 'script'", "trusted-types htmx",
	} {
		if !strings.Contains(got, dir) {
			t.Errorf("CSP missing directive %q", dir)
		}
	}

	// Q3=C's default-src 'none' is deferred to M6.4 — it must NOT be here yet
	// (it would break the same-origin favicon via the icon fallback).
	if regexp.MustCompile(`default-src`).MatchString(got) {
		t.Errorf("default-src is deferred to M6.4 (Q3=B): %s", got)
	}
}

// NewNonce produces URL-safe, unique values.
func TestNewNonceUniqueAndURLSafe(t *testing.T) {
	seen := map[string]bool{}
	for i := 0; i < 64; i++ {
		n := NewNonce()
		if seen[n] {
			t.Fatalf("nonce collision after %d draws", i)
		}
		seen[n] = true
		if regexp.MustCompile(`[^A-Za-z0-9_-]`).MatchString(n) {
			t.Errorf("nonce %q is not base64.RawURL", n)
		}
	}
}
