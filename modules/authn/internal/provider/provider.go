// Package provider assembles the OIDC engine: it owns the only op.Config /
// op.NewProvider wiring and the adapter from the engine-free issuer resolver to
// the engine's op.IssuerFromRequest (D016 §7.5, §7.13 firewall).
package provider

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/zitadel/oidc/v3/pkg/op"

	"github.com/VinodAtwal/Asmita/modules/authn/internal/issuer"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/opstorage"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/outbox"
)

const tokenEndpointPath = "/oauth/token"

type Config struct {
	Insecure                 bool
	TokenCryptoKey           [32]byte
	DefaultLogoutRedirectURI string
	// SupportedSignAlgs is the allow-list the engine accepts when verifying an
	// id_token_hint on /end_session (023c §6 #2). The tenant's published key set
	// still decides which key validates; this only forbids foreign algorithms.
	// Empty means "engine default", which rejects every hint — callers must set
	// it (authn.go passes keystore.SupportedAlgs()).
	SupportedSignAlgs []string
	// AllowInsecureLogout permits http backchannel_logout_uri for
	// loopback/private hosts (023c §7.4/§8 #3). Off by default.
	AllowInsecureLogout bool
	Log                 *slog.Logger
}

// Provider wraps the engine provider so the op types never leave this package.
type Provider struct {
	engine   *op.Provider
	resolver *issuer.Resolver
	logout   *logoutFanout
}

func New(cfg Config, resolver *issuer.Resolver, storage *opstorage.Storage) (*Provider, error) {
	opConfig := &op.Config{
		CryptoKey:                cfg.TokenCryptoKey,
		CodeMethodS256:           true,
		GrantTypeRefreshToken:    true,
		AuthMethodPost:           true,
		DefaultLogoutRedirectURI: cfg.DefaultLogoutRedirectURI,
		// Advertised in discovery; the fan-out implements both (023c §7.2).
		BackChannelLogoutSupported:        true,
		BackChannelLogoutSessionSupported: true,
	}
	options := []op.Option{
		op.WithCrypto(op.NewAES256GCMCrypto(cfg.TokenCryptoKey, "")),
		op.WithHttpInterceptors(algHintInterceptor(storage)),
	}
	// The engine's IDTokenHintVerifier has an empty algorithm allow-list by
	// default, so /end_session with an id_token_hint fails closed with
	// "signature algorithm not supported". Advertise the algorithms the
	// keystore can produce; the tenant KeySet still binds the actual key.
	if len(cfg.SupportedSignAlgs) > 0 {
		options = append(options, op.WithIDTokenHintVerifierOpts(
			op.WithSupportedIDTokenHintSigningAlgorithms(cfg.SupportedSignAlgs...)))
	}
	if cfg.Insecure {
		options = append(options, op.WithAllowInsecure())
	}
	engine, err := op.NewProvider(opConfig, storage, issuerFactory(resolver), options...)
	if err != nil {
		return nil, err
	}
	p := &Provider{engine: engine, resolver: resolver}
	p.logout = newLogoutFanout(storage, resolver, cfg.Log, cfg.AllowInsecureLogout, nil)
	return p, nil
}

// LogoutDeliverer exposes the fan-out as the outbox relay's deliver seam
// (034a §3.6/§3.7): OPRoutes returns it to wireAuthn, which passes it to the
// relay as a constructor value — never a package-global (§8 Q-A8).
func (p *Provider) LogoutDeliverer() outbox.LogoutDeliverer { return p.logout }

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
// It also carries the presented client id into the request context so a refresh
// lookup can bind the stored client (023b §7.6). A resolution failure is left
// to the engine, which reloads the client and fails closed with the proper
// OAuth error.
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
			ctx := opstorage.WithRequestClient(r.Context(), clientID)
			if alg, err := storage.ClientAlgHint(r.Context(), clientID); err == nil {
				ctx = opstorage.WithAlgHint(ctx, alg)
			}
			next.ServeHTTP(w, r.WithContext(ctx))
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
