package opstorage

import (
	"time"

	jose "github.com/go-jose/go-jose/v4"
	"github.com/zitadel/oidc/v3/pkg/oidc"
	"github.com/zitadel/oidc/v3/pkg/op"
)

type clientRow struct {
	tenantID              string
	region                string
	clientID              string
	secretHash            *string
	appType               string
	redirectURIs          []string
	postLogoutURIs        []string
	grantTypes            []string
	responseTypes         []string
	scopes                []string
	accessTokenType       string
	idTokenSignedAlg      string
	idTokenFormat         string
	idTokenEncryptedAlg   *string
	idTokenEncryptionEnc  *string
	userinfoSignedAlg     *string
	userinfoEncryptedAlg  *string
	userinfoEncryptionEnc *string
}

func (c clientRow) hasSecret() bool { return c.secretHash != nil && *c.secretHash != "" }

type clientData struct {
	clientRow
	loginURL        func(string) string
	idTokenLifetime time.Duration
	clockSkew       time.Duration
}

func (c *clientData) GetID() string { return c.clientID }

func (c *clientData) RedirectURIs() []string { return c.redirectURIs }

func (c *clientData) PostLogoutRedirectURIs() []string { return c.postLogoutURIs }

func (c *clientData) ApplicationType() op.ApplicationType {
	switch c.appType {
	case "native":
		return op.ApplicationTypeNative
	case "spa":
		return op.ApplicationTypeUserAgent
	default:
		return op.ApplicationTypeWeb
	}
}

func (c *clientData) AuthMethod() oidc.AuthMethod {
	if !c.hasSecret() {
		return oidc.AuthMethodNone
	}
	return oidc.AuthMethodBasic
}

func (c *clientData) ResponseTypes() []oidc.ResponseType {
	out := make([]oidc.ResponseType, 0, len(c.responseTypes))
	for _, rt := range c.responseTypes {
		out = append(out, oidc.ResponseType(rt))
	}
	return out
}

func (c *clientData) GrantTypes() []oidc.GrantType {
	out := make([]oidc.GrantType, 0, len(c.grantTypes))
	for _, gt := range c.grantTypes {
		out = append(out, oidc.GrantType(gt))
	}
	return out
}

func (c *clientData) LoginURL(id string) string {
	if c.loginURL == nil {
		return ""
	}
	return c.loginURL(id)
}

func (c *clientData) AccessTokenType() op.AccessTokenType {
	if c.accessTokenType == "jwt" {
		return op.AccessTokenTypeJWT
	}
	return op.AccessTokenTypeBearer
}

func (c *clientData) IDTokenLifetime() time.Duration { return c.idTokenLifetime }

func (c *clientData) DevMode() bool { return false }

func (c *clientData) RestrictAdditionalIdTokenScopes() func([]string) []string {
	return func(scopes []string) []string { return scopes }
}

func (c *clientData) RestrictAdditionalAccessTokenScopes() func([]string) []string {
	return func(scopes []string) []string { return scopes }
}

func (c *clientData) IsScopeAllowed(scope string) bool {
	for _, s := range c.scopes {
		if s == scope {
			return true
		}
	}
	return false
}

func (c *clientData) IDTokenUserinfoClaimsAssertion() bool { return false }

func (c *clientData) ClockSkew() time.Duration { return c.clockSkew }

type authRequestRow struct {
	id                  string
	clientID            string
	subject             *string
	scopes              []string
	responseType        string
	redirectURI         string
	state               *string
	nonce               *string
	codeChallenge       *string
	codeChallengeMethod *string
	prompt              *string
	maxAge              *int32
	amr                 []string
	acr                 *string
	authTime            *time.Time
	done                bool
}

func (a *authRequestRow) GetID() string { return a.id }

func (a *authRequestRow) GetACR() string { return deref(a.acr) }

func (a *authRequestRow) GetAMR() []string { return a.amr }

func (a *authRequestRow) GetAudience() []string { return []string{a.clientID} }

func (a *authRequestRow) GetAuthTime() time.Time {
	if a.authTime == nil {
		return time.Time{}
	}
	return *a.authTime
}

func (a *authRequestRow) GetClientID() string { return a.clientID }

func (a *authRequestRow) GetCodeChallenge() *oidc.CodeChallenge {
	if a.codeChallenge == nil || *a.codeChallenge == "" {
		return nil
	}
	method := oidc.CodeChallengeMethodS256
	if a.codeChallengeMethod != nil && *a.codeChallengeMethod != "" {
		method = oidc.CodeChallengeMethod(*a.codeChallengeMethod)
	}
	return &oidc.CodeChallenge{Challenge: *a.codeChallenge, Method: method}
}

func (a *authRequestRow) GetNonce() string { return deref(a.nonce) }

func (a *authRequestRow) GetRedirectURI() string { return a.redirectURI }

func (a *authRequestRow) GetResponseType() oidc.ResponseType {
	return oidc.ResponseType(a.responseType)
}

func (a *authRequestRow) GetResponseMode() oidc.ResponseMode { return "" }

func (a *authRequestRow) GetScopes() []string { return a.scopes }

func (a *authRequestRow) GetState() string { return deref(a.state) }

func (a *authRequestRow) GetSubject() string { return deref(a.subject) }

func (a *authRequestRow) Done() bool { return a.done }

type refreshTokenRow struct {
	id         string
	clientID   string
	subject    string
	authTime   time.Time
	scopes     []string
	audience   []string
	amr        []string
	expiration time.Time
}

func (r *refreshTokenRow) GetAMR() []string { return r.amr }

func (r *refreshTokenRow) GetAudience() []string { return r.audience }

func (r *refreshTokenRow) GetAuthTime() time.Time { return r.authTime }

func (r *refreshTokenRow) GetClientID() string { return r.clientID }

func (r *refreshTokenRow) GetScopes() []string { return r.scopes }

func (r *refreshTokenRow) GetSubject() string { return r.subject }

func (r *refreshTokenRow) SetCurrentScopes(scopes []string) { r.scopes = scopes }

type signingKey struct {
	kid string
	alg jose.SignatureAlgorithm
	key any
}

func (k signingKey) ID() string { return k.kid }

func (k signingKey) SignatureAlgorithm() jose.SignatureAlgorithm { return k.alg }

func (k signingKey) Key() any { return k.key }

type publicKey struct {
	kid string
	alg jose.SignatureAlgorithm
	use string
	key any
}

func (k publicKey) ID() string { return k.kid }

func (k publicKey) Algorithm() jose.SignatureAlgorithm { return k.alg }

func (k publicKey) Use() string { return k.use }

func (k publicKey) Key() any { return k.key }

type tenantPolicy struct {
	idTokenFormat     string
	accessTokenFormat string
	jwsAlgs           []string
	jweAlgs           []string
	jweEncs           []string
}

func loginURLFunc(login func(string, string) string, slug string) func(string) string {
	return func(id string) string {
		return login(slug, id)
	}
}

type notFoundError struct{ msg string }

func (e notFoundError) Error() string { return e.msg }

func (e notFoundError) IsNotFound() {}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
