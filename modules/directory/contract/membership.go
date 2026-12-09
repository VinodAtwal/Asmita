package contract

import "context"

// MembershipState is the check-time view of one tenant user (`036b` §3.4).
type MembershipState struct {
	Active   bool     // user exists AND status = 'active'
	GroupIDs []string // ACTIVE memberships of LIVE groups (tombstoned groups excluded); always empty when !Active
}

// MembershipReader resolves the tenant's user for the authz Check seam
// (M3.2, `036b` §3.4). Sealed: the directory is the sole implementer
// (directory.NewMembershipReader) — the authz module only ever sees this
// interface (STRUCTURE rule 2).
type MembershipReader interface {
	// State resolves the tenant's user in ONE round trip. Unknown id, malformed
	// id, or status != 'active' ⇒ {Active:false}, nil error — missing means
	// "unknown OR not active" (PrincipalReader convention; callers MUST deny).
	// A non-nil error is an infrastructure failure (PDP maps it to pdp_unavailable).
	State(ctx context.Context, tenantID, userID string) (MembershipState, error)
}
