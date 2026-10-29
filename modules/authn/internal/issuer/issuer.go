// Package issuer resolves a request to a tenant slug and builds that tenant's
// OIDC issuer. It is engine-free: it returns plain http.Handler-compatible
// values and never imports the OP library or JOSE (D016 §7.13).
package issuer

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"github.com/VinodAtwal/Asmita/libs/tenancy"
	gwycontract "github.com/VinodAtwal/Asmita/modules/gateway/contract"
)

const tenantPathVar = "tenant"

var slugRe = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

var ErrInvalidSlug = errors.New("authn: invalid tenant slug")

// Resolver is the per-instance issuer resolver: one mode, one base origin.
type Resolver struct {
	mode   string
	base   string
	scheme string
	host   string
}

// New validates base (a public origin) for the given mode and returns a
// resolver. insecure permits an http origin (local dev only).
func New(base, mode string, insecure bool) (*Resolver, error) {
	u, err := url.Parse(base)
	if err != nil {
		return nil, fmt.Errorf("authn: AUTHN_ISSUER_BASE: %w", err)
	}
	if u.Scheme != "https" && (!insecure || u.Scheme != "http") {
		return nil, fmt.Errorf("authn: AUTHN_ISSUER_BASE must be https (or http with AUTHN_INSECURE=1)")
	}
	if u.Host == "" || u.RawQuery != "" || u.Fragment != "" || u.User != nil {
		return nil, fmt.Errorf("authn: AUTHN_ISSUER_BASE must be a bare origin (no path, query, fragment or userinfo)")
	}
	if p := strings.Trim(u.Path, "/"); p != "" {
		return nil, fmt.Errorf("authn: AUTHN_ISSUER_BASE must not carry a path")
	}
	switch mode {
	case "path", "subdomain":
	default:
		return nil, fmt.Errorf("authn: unknown issuer mode %q", mode)
	}
	return &Resolver{mode: mode, base: u.Scheme + "://" + u.Host, scheme: u.Scheme, host: u.Host}, nil
}

// Slug extracts and validates the tenant slug from the request: the chi path
// parameter in path mode, the leftmost host label in subdomain mode.
func (r *Resolver) Slug(req *http.Request) (string, error) {
	raw := ""
	if r.mode == "path" {
		raw = gwycontract.PathVar(req, tenantPathVar)
	} else {
		host := req.Host
		if h, _, err := net.SplitHostPort(host); err == nil {
			host = h
		}
		raw, _, _ = strings.Cut(host, ".")
	}
	slug := strings.ToLower(strings.TrimSpace(raw))
	if !slugRe.MatchString(slug) {
		return "", ErrInvalidSlug
	}
	return slug, nil
}

// Issuer returns the canonical issuer URL for slug (no query/fragment).
func (r *Resolver) Issuer(slug string) string {
	if r.mode == "subdomain" {
		return r.scheme + "://" + slug + "." + r.host
	}
	return r.base + "/t/" + slug
}

// Mode reports the configured issuer mode (path or subdomain).
func (r *Resolver) Mode() string { return r.mode }

// PathPrefix returns the request-path prefix that carries slug: "/t/{slug}" in
// path mode, "" in subdomain mode (the host carries the tenant). LoginPath is
// PathPrefix(slug) + "/login".
func (r *Resolver) PathPrefix(slug string) string {
	if r.mode == "subdomain" {
		return ""
	}
	return "/t/" + slug
}

// LoginPath is the request path of slug's login surface as it arrives at the
// mount handler: the tenant-prefixed path in path mode (the gateway routes
// /t/{tenant}/*), the bare path in subdomain mode (the host carries the tenant).
func (r *Resolver) LoginPath(slug string) string { return r.PathPrefix(slug) + "/login" }

// LoginURL is the absolute URL the OP redirects a browser to so the user can
// complete authentication for slug's pending auth request (D016 §7.6). The
// issuer already carries the tenant (path segment or host), so the login suffix
// is always the bare "/login".
func (r *Resolver) LoginURL(slug, authRequestID string) string {
	return r.Issuer(slug) + "/login?authRequestID=" + url.QueryEscape(authRequestID)
}

// IssuerFromRequest returns the issuer of the request's resolved tenant, or ""
// when no tenant has been resolved (the OP library then yields an empty issuer
// and fails its own validation rather than serving a shared-issuer token).
func (r *Resolver) IssuerFromRequest(req *http.Request) string {
	slug := SlugFromContext(req.Context())
	if slug == "" {
		return ""
	}
	return r.Issuer(slug)
}

type contextKey struct{}

type prefixKey struct{}

// WithPathPrefix records the browser-facing prefix for the request's tenant so
// a page can post a form back and redirect to a sibling route under the same
// prefix, whether or not mount stripped r.URL.Path (032c D3).
func WithPathPrefix(ctx context.Context, p string) context.Context {
	return context.WithValue(ctx, prefixKey{}, p)
}

// PathPrefixFromContext returns the prefix ("" when absent — subdomain mode or
// a directly-invoked handler in a test).
func PathPrefixFromContext(ctx context.Context) string {
	p, _ := ctx.Value(prefixKey{}).(string)
	return p
}

type tenantContext struct {
	tenant tenancy.Tenant
	slug   string
}

// WithTenant stores the resolved tenant (RLS context) and its slug (issuer +
// login URL) on ctx. Only the resolver middleware calls it: the tenant comes
// from the verified issuer path, never from request input (STRUCTURE rule 4).
func WithTenant(ctx context.Context, t tenancy.Tenant, slug string) context.Context {
	return context.WithValue(ctx, contextKey{}, tenantContext{tenant: t, slug: slug})
}

func TenantFromContext(ctx context.Context) (tenancy.Tenant, bool) {
	tc, ok := ctx.Value(contextKey{}).(tenantContext)
	return tc.tenant, ok
}

func SlugFromContext(ctx context.Context) string {
	tc, _ := ctx.Value(contextKey{}).(tenantContext)
	return tc.slug
}
