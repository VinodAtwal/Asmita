package contract

import (
	"context"
	"errors"

	"github.com/VinodAtwal/Asmita/libs/tenancy"
)

// ErrUnknownSubject is returned when a SAML subject has no directory user.
var ErrUnknownSubject = errors.New("authn: unknown saml subject")

// SubjectResolver maps a SAML assertion's NameID to an existing directory
// subject (D031 D11). There is no just-in-time provisioning: a miss is an
// error, never a create, so an unverified NameID can never mint an account.
//
// The implementation lives outside this module (the directory owns users); this
// module consumes the seam. Until one is wired, DenyAllSubjects is the default
// and every SAML login fails closed.
type SubjectResolver interface {
	// ResolveSubject returns the directory subject for the assertion's
	// NameID, or an error when no user matches. The tenant is passed whole
	// because the lookup is RLS-scoped (id + region).
	ResolveSubject(ctx context.Context, tenant tenancy.Tenant, nameID string) (subject string, err error)
}

// DenyAllSubjects is the deny-closed default SubjectResolver.
type DenyAllSubjects struct{}

// ResolveSubject always returns ErrUnknownSubject.
func (DenyAllSubjects) ResolveSubject(context.Context, tenancy.Tenant, string) (string, error) {
	return "", ErrUnknownSubject
}
