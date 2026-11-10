package session

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/VinodAtwal/Asmita/modules/authn/internal/issuer"
)

// Cookie names (033 D2). The __Host- prefix is used only in host mode where
// Path=/ makes it legal AND the cookie is Secure — browsers reject __Host-
// without Secure, and dev harnesses run AUTHN_INSECURE=1 (webauthn dev RP), so
// host+insecure uses the plain name. The two names are different cookies, so
// Clear sweeps both (CVE-2025-12390: logout must not assume which variant
// exists).
const (
	CookieName                 = "asmita_session"
	CookieNameHostPref         = "__Host-asmita_session"
	RememberCookieName         = "asmita_mfa_remember"
	RememberCookieNameHostPref = "__Host-asmita_mfa_remember"
)

// SessionCookieName returns the mode-appropriate session cookie name
// (secure = !cfg.Insecure, D2): path prefix present (path mode) ⇒ plain name;
// host mode + secure ⇒ __Host-; host mode + insecure ⇒ plain name.
func SessionCookieName(ctx context.Context, secure bool) string {
	return modeName(CookieName, CookieNameHostPref, ctx, secure)
}

// RememberCookieNameFor is the mode-appropriate remember-device cookie name
// (same three-way rule as SessionCookieName).
func RememberCookieNameFor(ctx context.Context, secure bool) string {
	return modeName(RememberCookieName, RememberCookieNameHostPref, ctx, secure)
}

func modeName(plain, hostPref string, ctx context.Context, secure bool) string {
	if issuer.PathPrefixFromContext(ctx) == "" && secure {
		return hostPref
	}
	return plain
}

// siblingName returns the other name of the pair (plain ↔ __Host- prefixed).
// Used by ClearCookie's sweep and by Resolver's primary-then-alternate read.
func siblingName(name string) string {
	if strings.HasPrefix(name, "__Host-") {
		return strings.TrimPrefix(name, "__Host-")
	}
	return "__Host-" + name
}

// CookiePath returns the cookie Path: the issuer path prefix in path mode
// ("/t/{slug}"), "/" in host mode.
func CookiePath(ctx context.Context) string {
	if p := issuer.PathPrefixFromContext(ctx); p != "" {
		return p
	}
	return "/"
}

// WriteCookie sets name=value scoped to CookiePath(ctx), HttpOnly always,
// Secure=secure, SameSite=Lax, no Domain. maxAge>0 ⇒ Max-Age; maxAge==0 ⇒
// browser-session cookie; maxAge<0 ⇒ expiry (deletion).
//
// SameSite=Lax rationale (research R1b): Strict breaks the RP→OP top-level
// redirect that starts an OIDC login, None is iframe-only, and Chromium's
// ~2-min Lax-POST quirk means CSRF rests on the Origin check (032c D6), not on
// Lax — Lax is defence-in-depth only (033 O12).
func WriteCookie(w http.ResponseWriter, r *http.Request, name, value string, maxAge time.Duration, secure bool) {
	http.SetCookie(w, &http.Cookie{
		Name:     name,
		Value:    value,
		Path:     CookiePath(r.Context()),
		MaxAge:   maxAgeSeconds(maxAge),
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteLaxMode,
	})
}

// ClearCookie expires name with identical Path/Host/flags (R1d — a mismatched
// Path leaves a live cookie), then expires siblingName(name).
func ClearCookie(w http.ResponseWriter, r *http.Request, name string, secure bool) {
	expireCookie(w, r, name, secure)
	expireCookie(w, r, siblingName(name), secure)
}

func expireCookie(w http.ResponseWriter, r *http.Request, name string, secure bool) {
	http.SetCookie(w, &http.Cookie{
		Name:     name,
		Value:    "",
		Path:     CookiePath(r.Context()),
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteLaxMode,
	})
}

func maxAgeSeconds(d time.Duration) int {
	switch {
	case d > 0:
		secs := int(d.Seconds())
		if secs < 1 {
			secs = 1
		}
		return secs
	case d < 0:
		secs := int(d.Seconds())
		if secs > -1 {
			secs = -1
		}
		return secs
	default:
		return 0
	}
}

// CookieValue reads name from r; ok=false when absent/empty.
func CookieValue(r *http.Request, name string) (string, bool) {
	c, err := r.Cookie(name)
	if err != nil || c.Value == "" {
		return "", false
	}
	return c.Value, true
}

// validSessionID is the strict-mode charset gate (D3) applied before any value
// reaches a store query: [A-Za-z0-9-], 1..128 chars.
func validSessionID(v string) bool {
	if len(v) == 0 || len(v) > 128 {
		return false
	}
	for i := 0; i < len(v); i++ {
		c := v[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9', c == '-':
		default:
			return false
		}
	}
	return true
}
