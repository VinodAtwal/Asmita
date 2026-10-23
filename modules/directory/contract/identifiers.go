package contract

import "context"

// IdentifierResolver resolves a login identifier to its owning directory
// subject across the module boundary (M2.5 S2: the WebAuthn allow-list path and
// post-first-factor contexts). It is deliberately subject-only: which credential
// methods a tenant offers is tenant configuration (tenantconfig.Effective), never
// a per-user answer (032a O3-A, research open question 5).
type IdentifierResolver interface {
	// ResolveSubject returns the subject of the tenant's ACTIVE user whose
	// login identifier equals value (any type; classified and normalized
	// internally). It returns ErrUserNotFound when no active user matches, with
	// timing equalized against the found case (032a S-a2).
	ResolveSubject(ctx context.Context, tenantID, identifier string) (subject string, err error)
}
