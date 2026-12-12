package main

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/VinodAtwal/Asmita/libs/ui"
	"github.com/VinodAtwal/Asmita/modules/gateway"
	"github.com/VinodAtwal/Asmita/modules/gateway/contract"
)

// I1 — the registry wires cleanly and holds exactly the closed 9-key
// ui.branding.* set, every key accepting its typed value.
func TestNewRegistryBranding(t *testing.T) {
	reg, err := newRegistry()
	if err != nil {
		t.Fatalf("newRegistry: %v", err)
	}

	if got := len(reg.Policies()); got != 9 {
		t.Fatalf("registry holds %d policies, want exactly 9", got)
	}

	raw := map[string]json.RawMessage{
		"ui.branding.product_name":  json.RawMessage(`"Acme Identity"`),
		"ui.branding.logo_url":      json.RawMessage(`"/logo.svg"`),
		"ui.branding.logo_dark_url": json.RawMessage(`"/logo-dark.svg"`),
		"ui.branding.favicon_url":   json.RawMessage(`"/favicon.svg"`),
		"ui.branding.primary_color": json.RawMessage(`"oklch(33% 0.1 264)"`),
		"ui.branding.accent_color":  json.RawMessage(`"oklch(45% 0.12 264)"`),
		"ui.branding.color_mode":    json.RawMessage(`"dark"`),
		"ui.branding.font_family":   json.RawMessage(`"Inter, sans-serif"`),
		"ui.branding.custom_css":    json.RawMessage(`".a-card { border-radius: 8px; }"`),
	}
	if _, err := reg.ValidatePolicies(raw); err != nil {
		t.Fatalf("ValidatePolicies rejected the full 9-key set: %v", err)
	}

	bad := map[string]json.RawMessage{
		"ui.branding.color_mode": json.RawMessage(`"purple"`),
	}
	if _, err := reg.ValidatePolicies(bad); err == nil {
		t.Error("an out-of-set colour mode must be rejected")
	}
}

// I1 — uiRoutes returns exactly two routes (GET + HEAD on /assets/*) with a
// non-nil handler; chi answers 405 to HEAD on a GET-only route, so HEAD must
// be registered explicitly.
func TestUIRoutesShape(t *testing.T) {
	routes := uiRoutes()
	if len(routes) != 2 {
		t.Fatalf("uiRoutes returned %d routes, want 2", len(routes))
	}

	methods := map[string]bool{}
	for _, rt := range routes {
		methods[rt.Method] = true
		if rt.Path != ui.MountPath+"/*" {
			t.Errorf("path = %q, want %q", rt.Path, ui.MountPath+"/*")
		}
		if rt.Handler == nil {
			t.Error("handler must be non-nil")
		}
	}
	if !methods[http.MethodGet] || !methods[http.MethodHead] {
		t.Errorf("methods = %v, want GET and HEAD", methods)
	}
}

// U18 (chi half) + U19 (via the mounted router) — the whole UI surface is
// router-agnostic: the same handlers mount on the gateway's chi router and
// answer correctly, including HEAD (which chi 405s on a GET-only route).
func TestUISurfaceOnChiRouter(t *testing.T) {
	gallery := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		page := ui.Page{
			Title:    "Fragment",
			Branding: ui.DefaultBranding(),
			Nonce:    "chi-nonce-0000000000000000",
		}
		if err := ui.Render(w, "shell-bare", "gallery-fragment", page); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
		}
	})

	routes := append(uiRoutes(), contract.Route{Method: http.MethodGet, Path: "/gallery", Exempt: true, Handler: gallery})
	h := gateway.NewRouter(slog.New(slog.NewTextHandler(io.Discard, nil)), contract.NewRegistry(), nil, routes...)

	t.Run("GET /gallery is a full html document", func(t *testing.T) {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/gallery", nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("GET /gallery = %d, want 200", rec.Code)
		}
		if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/html") {
			t.Fatalf("content-type = %q, want text/html", ct)
		}
		body := rec.Body.String()
		if !strings.Contains(body, "<!doctype html>") || !strings.Contains(body, `id="main"`) {
			t.Fatalf("response is not a shell-rendered document:\n%.400s", body)
		}
	})

	t.Run("GET /assets/<hashed> is served", func(t *testing.T) {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, ui.AssetURL("app.css"), nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("GET app.css = %d, want 200", rec.Code)
		}
		if got := rec.Header().Get("Cache-Control"); got != "public, max-age=31536000, immutable" {
			t.Errorf("Cache-Control = %q", got)
		}
		if rec.Header().Get("X-Content-Type-Options") != "nosniff" {
			t.Error("missing nosniff on the mounted route")
		}
	})

	t.Run("HEAD /assets/<hashed> is served (explicit route)", func(t *testing.T) {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodHead, ui.AssetURL("favicon.svg"), nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("HEAD favicon = %d, want 200 (got %d — HEAD is registered explicitly)", rec.Code, rec.Code)
		}
		if rec.Body.Len() != 0 {
			t.Errorf("HEAD wrote %d bytes", rec.Body.Len())
		}
	})

	t.Run("unknown asset is 404 through the router", func(t *testing.T) {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/assets/nope", nil))
		if rec.Code != http.StatusNotFound {
			t.Errorf("GET /assets/nope = %d, want 404", rec.Code)
		}
	})
}
