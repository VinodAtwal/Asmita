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
		if d.ResolveEffective != nil {
			if eff, ok := d.ResolveEffective(r.Context(), t.ID); ok {
				ctx = tenantconfig.WithEffective(ctx, eff)
			}
		}
		r = r.WithContext(ctx)

		if d.Login != nil && r.URL.Path == d.Issuer.LoginPath(slug) {
			d.Login.ServeHTTP(w, r)
			return
		}
		d.Provider.ServeHTTP(w, stripTenantPrefix(r, slug))
	})
}

// Routes returns the engine + login wildcard routes for the resolver's mode:
// one handler per method so the login path and the engine share a single
// registration and the dispatch stays in Handler.
func (d Deps) Routes() []gwycontract.Route {
	pattern := "/*"
	if d.Issuer.Mode() == "path" {
		pattern = "/t/{tenant}/*"
	}
	h := d.Handler()
	return []gwycontract.Route{
		{Method: http.MethodGet, Path: pattern, Handler: h},
		{Method: http.MethodPost, Path: pattern, Handler: h},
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
