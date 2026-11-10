package session

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/VinodAtwal/Asmita/modules/authn/internal/issuer"
)

// U1 (033 D2) — the three-way name matrix: path mode (prefix present) is
// always the plain name; host mode (no prefix) uses __Host- only when secure.
func TestCookieNameMatrix(t *testing.T) {
	pathCtx := issuer.WithPathPrefix(context.Background(), "/t/acme")
	hostCtx := context.Background()
	for _, tc := range []struct {
		name         string
		ctx          context.Context
		secure       bool
		wantSession  string
		wantRemember string
	}{
		{"path mode secure", pathCtx, true, CookieName, RememberCookieName},
		{"path mode insecure", pathCtx, false, CookieName, RememberCookieName},
		{"host mode secure", hostCtx, true, CookieNameHostPref, RememberCookieNameHostPref},
		{"host mode insecure", hostCtx, false, CookieName, RememberCookieName},
	} {
		if got := SessionCookieName(tc.ctx, tc.secure); got != tc.wantSession {
			t.Errorf("%s: SessionCookieName = %q, want %q", tc.name, got, tc.wantSession)
		}
		if got := RememberCookieNameFor(tc.ctx, tc.secure); got != tc.wantRemember {
			t.Errorf("%s: RememberCookieNameFor = %q, want %q", tc.name, got, tc.wantRemember)
		}
	}
}

// U2 — CookiePath: the path-mode prefix, "/" in host mode.
func TestCookiePath(t *testing.T) {
	if got := CookiePath(issuer.WithPathPrefix(context.Background(), "/t/acme")); got != "/t/acme" {
		t.Errorf("CookiePath(path mode) = %q, want /t/acme", got)
	}
	if got := CookiePath(context.Background()); got != "/" {
		t.Errorf("CookiePath(host mode) = %q, want /", got)
	}
}

// U3 — WriteCookie attribute set: HttpOnly always, SameSite=Lax, no Domain,
// Path per D2, Secure per the flag, Max-Age per the duration (0 ⇒ none,
// >0 ⇒ seconds, <0 ⇒ expiry).
func TestWriteCookieAttrs(t *testing.T) {
	ctx := issuer.WithPathPrefix(context.Background(), "/t/acme")
	for _, tc := range []struct {
		name    string
		maxAge  time.Duration
		secure  bool
		wantAge string // raw substring in the Set-Cookie header
	}{
		{"browser-session", 0, true, ""},
		{"persistent", 90 * time.Second, true, "Max-Age=90"},
		{"expiry", -5 * time.Second, false, "Max-Age=0"},
	} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "http://op.test/x", nil).WithContext(ctx)
		WriteCookie(rec, req, CookieName, "sess-1", tc.maxAge, tc.secure)

		raw := rec.Header().Get("Set-Cookie")
		if tc.wantAge == "" {
			if strings.Contains(raw, "Max-Age") {
				t.Errorf("%s: Max-Age present for 0 duration: %q", tc.name, raw)
			}
		} else if !strings.Contains(raw, tc.wantAge) {
			t.Errorf("%s: header %q missing %q", tc.name, raw, tc.wantAge)
		}

		cs := rec.Result().Cookies()
		if len(cs) != 1 {
			t.Fatalf("%s: cookies = %d, want 1", tc.name, len(cs))
		}
		c := cs[0]
		if !c.HttpOnly {
			t.Errorf("%s: HttpOnly = false", tc.name)
		}
		if c.SameSite != http.SameSiteLaxMode {
			t.Errorf("%s: SameSite = %v, want Lax", tc.name, c.SameSite)
		}
		if c.Domain != "" {
			t.Errorf("%s: Domain = %q, want empty", tc.name, c.Domain)
		}
		if c.Path != "/t/acme" {
			t.Errorf("%s: Path = %q, want /t/acme", tc.name, c.Path)
		}
		if c.Secure != tc.secure {
			t.Errorf("%s: Secure = %v, want %v", tc.name, c.Secure, tc.secure)
		}
	}
}

// U4 — ClearCookie expires the named cookie AND its sibling variant with the
// same Path (CVE-2025-12390: logout must sweep both).
func TestClearCookieSweepsSibling(t *testing.T) {
	ctx := issuer.WithPathPrefix(context.Background(), "/t/acme")
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "http://op.test/x", nil).WithContext(ctx)
	ClearCookie(rec, req, SessionCookieName(ctx, true), true)

	headers := rec.Header().Values("Set-Cookie")
	if len(headers) != 2 {
		t.Fatalf("Set-Cookie headers = %d, want 2 (named + sibling)", len(headers))
	}
	seen := map[string]bool{}
	for _, raw := range headers {
		if !strings.Contains(raw, "Max-Age=0") {
			t.Errorf("sweep header lacks expiry: %q", raw)
		}
		if !strings.Contains(raw, "Path=/t/acme") {
			t.Errorf("sweep header Path mismatch: %q", raw)
		}
		if strings.Contains(raw, CookieNameHostPref) {
			seen[CookieNameHostPref] = true
		} else {
			seen[CookieName] = true
		}
	}
	if !seen[CookieName] || !seen[CookieNameHostPref] {
		t.Errorf("swept names = %v, want both %q and %q", seen, CookieName, CookieNameHostPref)
	}
}

// U5 (033 D3) — strict-mode charset gate: [A-Za-z0-9-], 1..128.
func TestValidSessionID(t *testing.T) {
	for _, v := range []string{"a", "sess-0192fabc-A1", strings.Repeat("f", 128)} {
		if !validSessionID(v) {
			t.Errorf("validSessionID(%q) = false, want true", v)
		}
	}
	for _, v := range []string{"", "../", "%2e", "has space", strings.Repeat("f", 129),
		"séance-1", "a/b", "..", "tab\tchar"} {
		if validSessionID(v) {
			t.Errorf("validSessionID(%q) = true, want false", v)
		}
	}
}
