package issuer

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/VinodAtwal/Asmita/libs/tenancy"
)

func pathRequest(tenant string) *http.Request {
	req := httptest.NewRequest(http.MethodGet, "/oauth/token", nil)
	rctx := chi.NewRouteContext()
	if tenant != "" {
		rctx.URLParams.Add(tenantPathVar, tenant)
	}
	return req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
}

// D016 §8 #1: New validates the public origin and mode before any request.
func TestNewValidation(t *testing.T) {
	ok := []struct {
		base, mode string
		insecure   bool
	}{
		{"https://id.example.com", "path", false},
		{"https://id.example.com", "subdomain", false},
		{"http://localhost:8080", "path", true},
	}
	for _, c := range ok {
		if _, err := New(c.base, c.mode, c.insecure); err != nil {
			t.Errorf("New(%q,%q,%v) err = %v", c.base, c.mode, c.insecure, err)
		}
	}
	bad := []struct {
		base, mode string
		insecure   bool
	}{
		{"http://id.example.com", "path", false},
		{"https://id.example.com/path", "path", false},
		{"https://id.example.com?a=1", "path", false},
		{"https://id.example.com#f", "path", false},
		{"https://user@id.example.com", "path", false},
		{"https://id.example.com", "bogus", false},
	}
	for _, c := range bad {
		if _, err := New(c.base, c.mode, c.insecure); err == nil {
			t.Errorf("New(%q,%q,%v) err = nil, want error", c.base, c.mode, c.insecure)
		}
	}
}

func TestSlugPathMode(t *testing.T) {
	r, err := New("https://id.example.com", "path", false)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := r.Slug(pathRequest("AcMe")); err != nil || got != "acme" {
		t.Errorf("Slug = %q, %v; want acme", got, err)
	}
	for _, bad := range []string{"", "-bad", "bad-", "UPPER_", strings.Repeat("a", 64), "a b"} {
		if _, err := r.Slug(pathRequest(bad)); err == nil {
			t.Errorf("Slug(%q) err = nil, want ErrInvalidSlug", bad)
		}
	}
}

func TestSlugSubdomainMode(t *testing.T) {
	r, err := New("https://id.example.com", "subdomain", false)
	if err != nil {
		t.Fatal(err)
	}
	for host, want := range map[string]string{
		"acme.example.com":     "acme",
		"acme.example.com:443": "acme",
		"ACME.example.com":     "acme",
	} {
		req := httptest.NewRequest(http.MethodGet, "/oauth/token", nil)
		req.Host = host
		got, err := r.Slug(req)
		if err != nil || got != want {
			t.Errorf("Slug(host=%q) = %q, %v; want %q", host, got, err, want)
		}
	}
}

func TestIssuerURL(t *testing.T) {
	path, _ := New("https://id.example.com", "path", false)
	if got := path.Issuer("acme"); got != "https://id.example.com/t/acme" {
		t.Errorf("path issuer = %q", got)
	}
	sub, _ := New("https://id.example.com", "subdomain", false)
	if got := sub.Issuer("acme"); got != "https://acme.id.example.com" {
		t.Errorf("subdomain issuer = %q", got)
	}
}

func TestIssuerFromRequestUsesResolvedTenant(t *testing.T) {
	r, _ := New("https://id.example.com", "path", false)
	req := pathRequest("acme")
	if got := r.IssuerFromRequest(req); got != "" {
		t.Errorf("IssuerFromRequest without tenant = %q, want empty", got)
	}
	ctx := WithTenant(req.Context(), tenancy.Tenant{ID: "t1", Region: "r1"}, "acme")
	req = req.WithContext(ctx)
	if got := r.IssuerFromRequest(req); got != "https://id.example.com/t/acme" {
		t.Errorf("IssuerFromRequest = %q", got)
	}
	tnt, ok := TenantFromContext(ctx)
	if !ok || tnt.ID != "t1" || tnt.Region != "r1" {
		t.Errorf("TenantFromContext = %+v, %v", tnt, ok)
	}
}

func TestLoginURL(t *testing.T) {
	r, _ := New("https://id.example.com", "path", false)
	got := r.LoginURL("acme", "req id/1")
	if !strings.HasPrefix(got, "https://id.example.com/t/acme/login?authRequestID=") {
		t.Errorf("LoginURL = %q", got)
	}
	if strings.Contains(got, " ") {
		t.Errorf("LoginURL not escaped: %q", got)
	}
	// LoginPath matches the path the gateway forwards to the mount handler.
	if p := r.LoginPath("acme"); p != "/t/acme/login" {
		t.Errorf("path LoginPath = %q, want /t/acme/login", p)
	}
	sub, _ := New("https://id.example.com", "subdomain", false)
	if p := sub.LoginPath("acme"); p != "/login" {
		t.Errorf("subdomain LoginPath = %q, want /login", p)
	}
}
