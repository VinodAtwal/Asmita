package contract

import "context"

// PrincipalRef is one assignment target as the authz catalog renders it:
// a user or group id plus its display name. Name is "" when the caller
// supplied no name and none can be resolved — the caller renders a fallback.
type PrincipalRef struct {
	ID   string
	Name string
}

// PrincipalReader resolves assignment principals for the RBAC catalog
// (M3.1, `036a` §3.8). The authz module owns roles/permissions/assignments
// but never reads directory tables (STRUCTURE rule 2); a grant names a user
// or group id, and authz must turn that id into "known + active" (write path)
// or a display name + Missing flag (read path) through this seam.
//
// The ACTIVE-only rule lives here, in the directory that owns users: a
// missing key means unknown OR not active (deleted, disabled,
// pending-deletion). Callers map that to 404 at write time and to
// Missing:true at read time — they cannot distinguish the two, and must not
// try to.
type PrincipalReader interface {
	// Users resolves the tenant's ACTIVE user ids to their refs. ids given
	// that are malformed, unknown or not active are simply absent from the
	// returned map (defensive parse: a malformed id is "missing", never an
	// error — the API validates format with 422 before calling).
	Users(ctx context.Context, tenantID string, ids []string) (map[string]PrincipalRef, error)

	// Groups resolves the tenant's ACTIVE (non-deleted) group ids to their
	// refs, same missing semantics as Users.
	Groups(ctx context.Context, tenantID string, ids []string) (map[string]PrincipalRef, error)
}
