package mount

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/VinodAtwal/Asmita/modules/authn/internal/issuer"
	directorycontract "github.com/VinodAtwal/Asmita/modules/directory/contract"
)

// fixedTenants resolves one slug to a tenant (the tenant ctx seeding is what the
// passkey handler depends on).
type fixedTenants struct {
	tenant directorycontract.Tenant
	err    error
}

func (f fixedTenants) ResolveBySlug(context.Context, string) (directorycontract.Tenant, error) {
	return f.tenant, f.err
}

// 026c §8 #15: POST /webauthn/login/begin is dispatched through
// mount.Deps.Handler() with the tenant context seeded, so the handler sees
// issuer.TenantFromContext ok (never request input).
func TestHandlerDispatchesWebAuthnWithTenantContext(t *testing.T) {
	res, err := issuer.New("https://id.example.com", "subdomain", false)
	if err != nil {
		t.Fatalf("issuer.New: %v", err)
	}

	var gotTenant string
	var gotPath string
	wa := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if tnt, ok := issuer.TenantFromContext(r.Context()); ok {
			gotTenant = tnt.ID
		}
		gotPath = r.URL.Path
		w.WriteHeader(http.StatusTeapot)
	})

	h := Deps{
		Issuer:   res,
		Tenants:  fixedTenants{tenant: directorycontract.Tenant{ID: "t-1", Region: "local", Slug: "acme"}},
		WebAuthn: wa,
		Provider: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNotFound) }),
	}.Handler()

	req := httptest.NewRequest(http.MethodPost, "https://acme.id.example.com/webauthn/login/begin", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusTeapot {
		t.Fatalf("status = %d, want 418 (WebAuthn handler not reached): %s", rec.Code, rec.Body.String())
	}
	if gotTenant != "t-1" {
		t.Errorf("tenant ctx = %q, want t-1 (tenant must be seeded before dispatch)", gotTenant)
	}
	if gotPath != "/webauthn/login/begin" {
		t.Errorf("path = %q, want /webauthn/login/begin", gotPath)
	}
}

// 026c §8 #15 (deny-closed): a /webauthn/* request for an unknown tenant never
// reaches the WebAuthn handler.
func TestHandlerUnknownTenantDoesNotReachWebAuthn(t *testing.T) {
	res, err := issuer.New("https://id.example.com", "subdomain", false)
	if err != nil {
		t.Fatalf("issuer.New: %v", err)
	}
	reached := false
	wa := http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached = true })
	h := Deps{
		Issuer:   res,
		Tenants:  fixedTenants{err: directorycontract.ErrTenantNotFound},
		WebAuthn: wa,
		Provider: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNotFound) }),
	}.Handler()

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "https://ghost.id.example.com/webauthn/login/begin", nil))

	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", rec.Code)
	}
	if reached {
		t.Error("WebAuthn handler reached for an unknown tenant")
	}
}
