// Package provider assembles the OIDC engine: it owns the only op.Config /
// op.NewProvider wiring and the adapter from the engine-free issuer resolver to
// the engine's op.IssuerFromRequest (D016 §7.5, §7.13 firewall).
package provider

import (
	"context"
	"net/http"

	"github.com/zitadel/oidc/v3/pkg/op"

	"github.com/VinodAtwal/Asmita/modules/authn/internal/issuer"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/opstorage"
)

const tokenEndpointPath = "/oauth/token"

type Config struct {
	Insecure                 bool
	TokenCryptoKey           [32]byte
	DefaultLogoutRedirectURI string
}

// Provider wraps the engine provider so the op types never leave this package.
type Provider struct {
	engine   *op.Provider
	resolver *issuer.Resolver
}

func New(cfg Config, resolver *issuer.Resolver, storage *opstorage.Storage) (*Provider, error) {
	opConfig := &op.Config{
		CryptoKey:                cfg.TokenCryptoKey,
		CodeMethodS256:           true,
		GrantTypeRefreshToken:    true,
		AuthMethodPost:           true,
		DefaultLogoutRedirectURI: cfg.DefaultLogoutRedirectURI,
	}
	options := []op.Option{
		op.WithCrypto(op.NewAES256GCMCrypto(cfg.TokenCryptoKey, "")),
		op.WithHttpInterceptors(algHintInterceptor(storage)),
	}
	if cfg.Insecure {
		options = append(options, op.WithAllowInsecure())
	}
	engine, err := op.NewProvider(opConfig, storage, issuerFactory(resolver), options...)
	if err != nil {
		return nil, err
	}
	return &Provider{engine: engine, resolver: resolver}, nil
}

// Handler is the engine's own router, mounted under the tenant prefix by
// internal/mount.
func (p *Provider) Handler() http.Handler { return p.engine }

// CallbackURL is where our login surface returns the browser after authorizing
// an auth request (§7.6a). The login handler is mounted outside the engine's
// router, so the resolved tenant's issuer is not in ctx yet; it is injected here
// so the callback URL carries the tenant prefix (path mode) or host (subdomain).
func (p *Provider) CallbackURL(ctx context.Context, requestID string) string {
	if slug := issuer.SlugFromContext(ctx); slug != "" {
		ctx = op.ContextWithIssuer(ctx, p.resolver.Issuer(slug))
	}
	return op.AuthCallbackURL(p.engine)(ctx, requestID)
}

// issuerFactory adapts the engine-free resolver to the engine's factory shape,
// so internal/issuer never imports the OP library.
func issuerFactory(resolver *issuer.Resolver) func(bool) (op.IssuerFromRequest, error) {
	return func(bool) (op.IssuerFromRequest, error) {
		return func(r *http.Request) string { return resolver.IssuerFromRequest(r) }, nil
	}
}

// algHintInterceptor resolves the client's id_token signing algorithm before
// the engine signs, so SigningKey can pick the matching tenant key (§7.7/§7.14).
// A resolution failure is left to the engine, which reloads the client and
// fails closed with the proper OAuth error.
func algHintInterceptor(storage *opstorage.Storage) op.HttpInterceptor {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != tokenEndpointPath {
				next.ServeHTTP(w, r)
				return
			}
			clientID := clientIDFromRequest(r)
			if clientID == "" {
				next.ServeHTTP(w, r)
				return
			}
			alg, err := storage.ClientAlgHint(r.Context(), clientID)
			if err != nil {
				next.ServeHTTP(w, r)
				return
			}
			next.ServeHTTP(w, r.WithContext(opstorage.WithAlgHint(r.Context(), alg)))
		})
	}
}

func clientIDFromRequest(r *http.Request) string {
	if id, _, ok := r.BasicAuth(); ok {
		return id
	}
	_ = r.ParseForm()
	return r.Form.Get("client_id")
}
