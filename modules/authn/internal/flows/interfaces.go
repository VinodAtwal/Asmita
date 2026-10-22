package flows

import (
	"context"
	"net"
	"net/http"
	"time"

	"github.com/VinodAtwal/Asmita/libs/tenancy"
	"github.com/VinodAtwal/Asmita/modules/authn/contract"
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

// Deps holds dependencies for the flows handler.
type Deps struct {
	Authorizer loginstubAuthorizer
	Callback   func(ctx context.Context, requestID string) string
	Subject    string
	Log        interface {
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
}

// loginstubAuthorizer matches loginstub.Authorizer
type loginstubAuthorizer interface {
	SetAuthRequestAuthorized(ctx context.Context, tenant tenancy.Tenant, id, subject string, amr []string, acr string, aal int, authTime time.Time, device session.SessionInput) error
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
