// Package mount places the OIDC engine and the login surface behind the
// gateway, resolving the tenant from the issuer path or host and seeding the
// tenant context the rest of authn reads (D016 §7.5, §7.6).
package mount

import (
	"context"
	"log/slog"
	"net/http"
	"strings"

	"github.com/VinodAtwal/Asmita/libs/tenancy"
	"github.com/VinodAtwal/Asmita/libs/tenantconfig"
	gwycontract "github.com/VinodAtwal/Asmita/modules/gateway/contract"

	directorycontract "github.com/VinodAtwal/Asmita/modules/directory/contract"

	"github.com/VinodAtwal/Asmita/modules/authn/internal/issuer"
)

type Deps struct {
	Issuer   *issuer.Resolver
	Tenants  directorycontract.TenantResolver
	Provider http.Handler
	Login    http.Handler

	// WebAuthn is the passkey factor handler (026c §7.6). It is mounted under
	// /webauthn/* (subdomain mode) after the tenant context is seeded — the only
	// place the verified tenant is known. Nil in path mode / disabled
	// deployments: the /webauthn/* prefix then falls through to the engine
	// (404), i.e. deny-closed (Q3).
	WebAuthn http.Handler

	// Flows is the real auth flows handler (M2.5) for login/register/consent/
	// recover/reauth/logout/error/account routes. When set, it takes precedence
	// over the legacy Login stub for those routes.
	Flows http.Handler

	// ResolveEffective is the injected tenant-config resolver (D4-A, 018 §5.4):
	// cmd/asmita owns the resolution policy (cache, layering, invalidation) and
	// supplies Resolve here; the handler invokes it after resolving the tenant
	// and places the result on the request context. It is optional — a nil seam
	// (e.g. the deny-closed harness) leaves the context unset, so consumers fall
	// back to their own projection (D017 §5.5(c)); the resolver never surfaces a
	// *less* restrictive value.
	ResolveEffective func(ctx context.Context, tenantID string) (tenantconfig.Effective, bool)

	// Log records resolution failures (D017 §5.5 #9): a fail-closed path must
	// never be silent.
	Log *slog.Logger
}

// Handler serves every authn request: it resolves and validates the tenant
// first, then dispatches the login surface or the engine (prefix-stripped in
// path mode). Unknown tenants never reach the engine.
func (d Deps) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		slug, err := d.Issuer.Slug(r)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		t, err := d.Tenants.ResolveBySlug(r.Context(), slug)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		ctx := issuer.WithTenant(r.Context(), tenancy.Tenant{ID: t.ID, Region: t.Region}, t.Slug)
		ctx = issuer.WithPathPrefix(ctx, d.Issuer.PathPrefix(slug))
		if d.ResolveEffective != nil {
			if eff, ok := d.ResolveEffective(r.Context(), t.ID); ok {
				ctx = tenantconfig.WithEffective(ctx, eff)
			}
		}
		r = r.WithContext(ctx)

		// Auth-flow routes (login first): /login is ours whenever Flows is mounted.
		// The Login stub is only reachable when Flows is nil (032c D4) — the old gate
		// required d.Login != nil, which made /login a 404 in production posture.
		// r is passed unstripped: the page builds its own public URLs from the prefix
		// on the context, so either form works.
		if r.URL.Path == d.Issuer.LoginPath(slug) {
			if d.Flows != nil {
				d.Flows.ServeHTTP(w, r)
				return
			}
			if d.Login != nil {
				d.Login.ServeHTTP(w, r)
				return
			}
		}
		// Flows routes (M2.5): register/consent/recover/reauth/logout/error/account
		if d.Flows != nil && isFlowsPath(r.URL.Path, slug) {
			d.Flows.ServeHTTP(w, stripTenantPrefix(r, slug))
			return
		}
		// Passkey factor endpoints (026c §7.6): dispatched after the tenant ctx
		// is seeded and before the engine, matching the path/host prefix. The
		// handler re-reads the tenant from the context (never request input).
		if d.WebAuthn != nil && isWebAuthnPath(r.URL.Path, slug) {
			d.WebAuthn.ServeHTTP(w, stripTenantPrefix(r, slug))
			return
		}
		d.Provider.ServeHTTP(w, stripTenantPrefix(r, slug))
	})
}

func isFlowsPath(path, slug string) bool {
	flows := []string{"/register", "/consent", "/recover", "/reauth", "/logout", "/error", "/account", "/saml", "/mfa"}
	for _, f := range flows {
		if path == f || strings.HasPrefix(path, f+"/") {
			return true
		}
		prefix := "/t/" + slug
		if path == prefix+f || strings.HasPrefix(path, prefix+f+"/") {
			return true
		}
	}
	return false
}

// isWebAuthnPath reports whether the request targets the mounted passkey factor
// (026c §7.2): /webauthn/... in subdomain mode, /t/{slug}/webauthn/... in path
// mode (where WebAuthn is disabled, so the handler is never wired — the check
// still keeps the dispatch explicit).
func isWebAuthnPath(path, slug string) bool {
	if strings.HasPrefix(path, "/webauthn/") || path == "/webauthn" {
		return true
	}
	prefix := "/t/" + slug
	return path == prefix+"/webauthn" || strings.HasPrefix(path, prefix+"/webauthn/")
}

// Routes returns the engine + login wildcard routes for the resolver's mode:
// one handler per method so the login path and the engine share a single
// registration and the dispatch stays in Handler. Exempt (036c §3.4): the
// authn surface carries its own gates (PKCE, credentials, session, step-up)
// and self-service authorization is ownership-scoped, not RBAC (Q-U2(a)).
func (d Deps) Routes() []gwycontract.Route {
	pattern := "/*"
	if d.Issuer.Mode() == "path" {
		pattern = "/t/{tenant}/*"
	}
	h := d.Handler()
	return []gwycontract.Route{
		{Method: http.MethodGet, Path: pattern, Exempt: true, Handler: h},
		{Method: http.MethodPost, Path: pattern, Exempt: true, Handler: h},
	}
}

func stripTenantPrefix(r *http.Request, slug string) *http.Request {
	prefix := "/t/" + slug
	if r.URL.Path == prefix {
		r.URL.Path = "/"
		return r
	}
	if !strings.HasPrefix(r.URL.Path, prefix+"/") {
		return r
	}
	r.URL.Path = strings.TrimPrefix(r.URL.Path, prefix)
	if r.URL.RawPath != "" {
		r.URL.RawPath = strings.TrimPrefix(r.URL.RawPath, prefix)
	}
	return r
}
