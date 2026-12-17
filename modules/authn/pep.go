package authn

import (
	"context"
	"errors"
	"net/http"

	"github.com/VinodAtwal/Asmita/libs/tenancy"
	"github.com/VinodAtwal/Asmita/libs/tenantconfig"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/issuer"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/outbox"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/session"
	gwycontract "github.com/VinodAtwal/Asmita/modules/gateway/contract"
)

// NewPrincipalResolver returns the gateway PEP's session-carrier seam (036c §3.5).
// It seeds the authn-internal context the session store reads (issuer tenant +
// tenantconfig Effective — mount does the same per request), resolves the cookie,
// and maps the live session to a gateway principal. Deny-closed: missing deps ⇒
// error ⇒ cmd exits at boot (main.go wireAuthn error path); PEPConfig.Resolver is
// left nil only when authn is disabled (AUTHN_ISSUER_BASE unset) ⇒ every gated
// route 401.
func NewPrincipalResolver(cfg Config, deps Deps) (gwycontract.PrincipalResolver, error) {
	if deps.TenantPool == nil || deps.SystemPool == nil || deps.Audit == nil || deps.Log == nil {
		return nil, errors.New("authn: principal resolver needs TenantPool, SystemPool, Audit and Log")
	}
	// Same store construction as OPRoutes (authn.go:156): a second *stateless*
	// instance over the same pools (StartSessionMaintenance precedent).
	sessions := session.New(deps.TenantPool, deps.Audit, nil, nil, outbox.NewStore(deps.SystemPool))
	return &principalResolver{
		resolver: session.NewResolver(sessions, deps.Log, !cfg.Insecure), // D2 wiring shape
		eff:      deps.ResolveEffective,                                  // optional; nil ⇒ store TTL fallbacks
	}, nil
}

type principalResolver struct {
	// resolver is the narrow local seam (unit-test double; *session.Resolver
	// satisfies it in production).
	resolver interface {
		Resolve(r *http.Request) (*session.Session, error)
	}
	eff func(ctx context.Context, tenantID string) (tenantconfig.Effective, bool)
}

func (a *principalResolver) ResolvePrincipal(r *http.Request) (*gwycontract.Principal, error) {
	t, ok := tenancy.TenantFrom(r.Context()) // the PEP seeded it (§3.6 step 1)
	if !ok {
		return nil, nil // no tenant ⇒ no principal ⇒ 401
	}
	// The session store reads issuer.TenantFromContext (authn-internal) and
	// tenantconfig.EffectiveFromContext for policy TTLs. The slug argument is ""
	// deliberately: the session read path consults only TenantFromContext — the
	// slug is read solely by the OIDC/SAML/WebAuthn issuer-URL builders.
	ctx := issuer.WithTenant(r.Context(), t, "")
	if a.eff != nil {
		if eff, ok := a.eff(ctx, t.ID); ok {
			ctx = tenantconfig.WithEffective(ctx, eff)
		}
	}
	sess, err := a.resolver.Resolve(r.WithContext(ctx))
	if err != nil {
		return nil, err // store fault ⇒ 401 (logged by the PEP)
	}
	if sess == nil {
		return nil, nil // no/ended/expired/idle session ⇒ 401
	}
	return &gwycontract.Principal{Subject: sess.Subject, SessionID: sess.ID}, nil
}
