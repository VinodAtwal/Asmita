package contract

import "context"

// GlobalRevoker is the subject-wide revocation seam (023c §7.6), reserved for
// the future global-token-revocation endpoint (GTG draft): that endpoint merely
// wires this interface, it does not duplicate the containment. The default
// implementation is the `all_user` reuse-eraser body. Nothing calls it over
// HTTP in M2.2.
type GlobalRevoker interface {
	RevokeAllForSubject(ctx context.Context, subject string) error
}
