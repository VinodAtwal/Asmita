package flows

import (
	"context"
	"net"
	"net/http"
	"time"

	"github.com/VinodAtwal/Asmita/libs/tenancy"
	"github.com/VinodAtwal/Asmita/modules/authn/contract"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/opstorage"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/session"
)

// AttributeSchemaReader reads the active attribute schema for a tenant.
type AttributeSchemaReader interface {
	// GetActiveSchema returns the compiled schema JSON for the tenant, or nil if none.
	GetActiveSchema(ctx context.Context, tenantID string) ([]byte, error)
}

// TenantConfigReader reads effective tenant configuration.
type TenantConfigReader interface {
	Effective(ctx context.Context, tenantID string) (interface{}, bool)
}

// PasskeyDeps holds passkey/WebAuthn dependencies.
type PasskeyDeps struct {
	Enabled bool
}

// StepUpChecker determines if re-authentication is required for an action.
type StepUpChecker interface {
	Check(ctx context.Context, t tenancy.Tenant, s *session.Session, action string) (needsStepUp bool, err error)
}

// CredentialVerifier is the directory-owned password check (032a; D-S1/D-S2).
// Satisfied by directorycontract.CredentialVerifier.
type CredentialVerifier interface {
	VerifyPassword(ctx context.Context, tenantID, identifier, password string) (subject string, err error)
}

// SignInStore owns the pending auth request (opstorage.Storage implements it).
// A nil seam is deny-closed: the handler renders the terminal error page.
type SignInStore interface {
	SignInState(ctx context.Context, t tenancy.Tenant, id string) (opstorage.SignInState, error)
	UpdateSignIn(ctx context.Context, t tenancy.Tenant, id string, p opstorage.SignInStep) error
	SetSignInProof(ctx context.Context, t tenancy.Tenant, id string, p opstorage.SignInProof) error
	DenyAuthRequest(ctx context.Context, t tenancy.Tenant, id, reason string) (string, error)
	SetAuthRequestAuthorized(ctx context.Context, t tenancy.Tenant, id, subject string, amr []string, acr string, aal int, authTime time.Time, device session.SessionInput) error
}

// GrantReader reports whether a remembered consent covers the request (D8).
type GrantReader interface {
	GrantCovers(ctx context.Context, subject, clientID string, want []string) (bool, error)
}

// Deps holds dependencies for the flows handler.
type Deps struct {
	Callback func(ctx context.Context, requestID string) string
	Log      interface {
		ErrorContext(context.Context, string, ...any)
	}
	Location          contract.LocationResolver
	TrustedProxyCIDRs []*net.IPNet
	AttrSchema        AttributeSchemaReader
	TenantConfig      TenantConfigReader
	Passkeys          PasskeyDeps
	StepUp            StepUpChecker
	Sessions          SessionResolver
	// SAML is the SAML Service Provider surface (D031 M2.6). Nil ⇒ the
	// /saml/* routes are not served (404, deny-closed).
	SAML http.Handler

	// Credentials is the directory-owned password check. Nil ⇒ every credential
	// POST fails closed with a terminal 500 (D32) — never "verified".
	Credentials CredentialVerifier
	// SignIn owns the pending auth request. Nil ⇒ terminal 500 (D32) — never a
	// login form, never the 404 "invalid or expired" copy.
	SignIn SignInStore
	// Grants reports whether a remembered consent covers a request. Nil ⇒
	// needsConsent is always true (always ask; D32/N4).
	Grants GrantReader

	// LoginLimiter bounds credential attempts per identifier (032c D9, Q2=A).
	// Handler() initialises it when nil.
	LoginLimiter limiter
}

// limiter is the narrow slice of internal/ratelimit.RateLimiter the login flow
// uses — kept as an interface so unit tests need no real limiter table.
type limiter interface {
	Allow(key string) bool
}

// SessionResolver resolves sessions for account center (B1-B10).
type SessionResolver interface {
	Resolve(r *http.Request) (*session.Session, error)
}

// DenyAllSessions denies all session lookups (used until M2.5 installs real middleware).
type DenyAllSessions struct{}

func (DenyAllSessions) Resolve(r *http.Request) (*session.Session, error) {
	return nil, http.ErrNoCookie
}
