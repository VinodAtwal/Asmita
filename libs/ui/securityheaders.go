package ui

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"net/http"
)

// csp is the D13/Q3-B header content, verbatim: `020` §3 S6 (the first eight
// directives, incl. frame-ancestors 'none') + the htmx-4 Trusted-Types pair the
// hx-csp extension requires to run (it fails closed when the 'htmx' policy is
// not whitelisted). No unsafe-inline/unsafe-eval anywhere (U25).
//
// Q3=C's `default-src 'none'` is deliberately absent: it would break the
// same-origin favicon via the `icon` fallback, and is carried to M6.4 with a
// favicon-behaviour test; `form-action` likewise awaits M6.4's review.
const csp = "script-src 'self' 'nonce-%s'; style-src 'self' 'nonce-%s'; " +
	"img-src 'self' data:; font-src 'self'; connect-src 'self'; object-src 'none'; " +
	"base-uri 'none'; frame-ancestors 'none'; " +
	"require-trusted-types-for 'script'; trusted-types htmx"

type nonceCtxKey struct{}

// SecurityHeaders wraps HTML-serving routes (020c §5; D14 — wrapping existing
// routes is S2's one-line change). It emits the D13/Q3-B header set and stores
// a FRESH nonce in the request context for Page.Nonce — fresh per response, per
// hx-csp's nonce-reuse protection (a cached nonced response would separate the
// nonce from the markup, hence Cache-Control: no-store too).
func SecurityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := NewNonce()
		h := w.Header()
		h.Set("Content-Security-Policy", formatCSP(n))
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), nonceCtxKey{}, n)))
	})
}

// formatCSP builds the exact D13/Q3-B string (the U25 exact-match test asserts
// against this, so the substitution lives here and nowhere else).
func formatCSP(nonce string) string {
	return fmt.Sprintf(csp, nonce, nonce)
}

// NewNonce: 32 random bytes → base64.RawURLEncoding (crypto/rand). A failure
// here means the CSPRNG is broken; panic rather than serve nonce-less pages.
func NewNonce() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic("ui: crypto/rand failed: " + err.Error())
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

// NonceFromContext returns the request-scoped nonce ("" outside a
// SecurityHeaders-wrapped request — the handler contract for Page.Nonce).
func NonceFromContext(ctx context.Context) string {
	v, _ := ctx.Value(nonceCtxKey{}).(string)
	return v
}
