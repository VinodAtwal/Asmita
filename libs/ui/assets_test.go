package ui

import (
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
)

// U5 — the logical → hashed URL lookup: 16 hex chars, deterministic, and an
// unknown name renders empty rather than a broken hashed path (the guard).
func TestAssetURL(t *testing.T) {
	for _, name := range []string{"app.css", "ui.js", "htmx-4.0.0.min.js", "hx-csp-4.0.0.js", "favicon.svg"} {
		got := AssetURL(name)
		want := regexp.MustCompile(`^/assets/[a-z0-9.-]+\.[0-9a-f]{16}\.[a-z]+$`)
		if !want.MatchString(got) {
			t.Errorf("AssetURL(%q) = %q, want a /assets/<stem>.<16hex>.<ext> path", name, got)
		}
		if again := AssetURL(name); again != got {
			t.Errorf("AssetURL(%q) not deterministic: %q vs %q", name, got, again)
		}
	}

	if got := AssetURL("nope.css"); got != "" {
		t.Errorf("AssetURL(unknown) = %q, want empty", got)
	}
	if got := AssetURL("app.css"); strings.HasSuffix(got, "/assets/app.css") {
		t.Errorf("AssetURL(app.css) = %q must be the hashed name, not the logical one", got)
	}
}

// U19 — StaticHandler: content type, ETag, immutable caching, nosniff, HEAD,
// traversal/unknown 404, and 405 for anything but GET/HEAD (E9).
func TestStaticHandler(t *testing.T) {
	h := StaticHandler()

	t.Run("GET app.css", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, AssetURL("app.css"), nil)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", rec.Code)
		}
		if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/css") {
			t.Errorf("content-type = %q, want text/css", ct)
		}
		if rec.Header().Get("ETag") == "" {
			t.Error("missing ETag")
		}
		if got := rec.Header().Get("Cache-Control"); got != "public, max-age=31536000, immutable" {
			t.Errorf("Cache-Control = %q", got)
		}
		if rec.Header().Get("X-Content-Type-Options") != "nosniff" {
			t.Error("missing X-Content-Type-Options: nosniff")
		}
		body := rec.Body.String()
		if !strings.Contains(body, "@layer reset, tokens;") {
			t.Error("app.css body must begin with the layer order statement")
		}
		if !strings.Contains(body, "@layer components {") {
			t.Error("app.css must concatenate base.css and components.css")
		}
	})

	t.Run("HEAD is headers only", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodHead, AssetURL("favicon.svg"), nil)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", rec.Code)
		}
		if rec.Body.Len() != 0 {
			t.Errorf("HEAD wrote %d body bytes", rec.Body.Len())
		}
		if rec.Header().Get("ETag") == "" || rec.Header().Get("Content-Type") == "" {
			t.Error("HEAD must still send the headers")
		}
	})

	t.Run("traversal and unknown 404", func(t *testing.T) {
		for _, p := range []string{
			"/assets/../../etc/passwd",
			"/assets/..%2F..%2Fetc%2Fpasswd",
			"/assets/nope",
			"/assets/",
			"/assets",
		} {
			req := httptest.NewRequest(http.MethodGet, p, nil)
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != http.StatusNotFound {
				t.Errorf("GET %s = %d, want 404", p, rec.Code)
			}
		}
	})

	t.Run("non-GET/HEAD 405", func(t *testing.T) {
		for _, m := range []string{http.MethodPost, http.MethodPut, http.MethodDelete} {
			req := httptest.NewRequest(m, AssetURL("ui.js"), nil)
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != http.StatusMethodNotAllowed {
				t.Errorf("%s = %d, want 405", m, rec.Code)
			}
			if rec.Header().Get("Allow") != "GET, HEAD" {
				t.Errorf("%s Allow = %q", m, rec.Header().Get("Allow"))
			}
		}
	})
}

// The embedded set is complete: every file the shells reference exists.
func TestEmbeddedAssetSet(t *testing.T) {
	for _, name := range []string{
		"static/base.css",
		"static/components.css",
		"static/ui.js",
		"static/htmx-4.0.0.min.js",
		"static/hx-csp-4.0.0.js",
		"static/favicon.svg",
	} {
		if _, err := staticFS.ReadFile(name); err != nil {
			t.Errorf("missing embedded asset %s: %v", name, err)
		}
	}
	if len(assets) != 5 {
		t.Errorf("registered %d hashed assets, want 5", len(assets))
	}
}
