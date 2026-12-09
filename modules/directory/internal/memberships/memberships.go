// Package memberships implements contract.MembershipReader — the check-time
// "is this tenant user active, and in which active groups?" lookup the authz
// PDP needs (M3.2, `036b` §3.4). The directory owns users/memberships, so
// this package reads them; authz only ever sees the contract (STRUCTURE
// rule 2).
package memberships

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/VinodAtwal/Asmita/libs/tenancy"
	"github.com/VinodAtwal/Asmita/modules/directory/contract"
)

// Reader resolves membership state over the tenant pool (RLS-scoped,
// `SET LOCAL` app.tenant_id set by tenancy.Begin — principals precedent).
type Reader struct {
	pool *pgxpool.Pool
}

// New returns a MembershipReader over pool.
func New(pool *pgxpool.Pool) *Reader {
	return &Reader{pool: pool}
}

// State resolves the tenant's user (contract.MembershipReader). Defensive
// guards run before any DB call so an empty tenant id or a malformed user id
// short-circuits to {Active:false}, nil error without touching a pool
// (principals.parseIDs precedent).
//
// The membership join also requires the group to be live: a soft-deleted
// group (groups.status='deleted') keeps its membership rows active — without
// the EXISTS its grants would survive the tombstone unboundedly (036b §3.4
// amendment F2=a: directory-side disable/revocation must stop granting).
func (r *Reader) State(ctx context.Context, tenantID, userID string) (contract.MembershipState, error) {
	if tenantID == "" || uuid.Validate(userID) != nil {
		return contract.MembershipState{Active: false, GroupIDs: nil}, nil
	}
	tx, err := tenancy.Begin(ctx, r.pool, tenancy.Tenant{ID: tenantID})
	if err != nil {
		return contract.MembershipState{}, fmt.Errorf("memberships: begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	rows, err := tx.Query(ctx, `
SELECT u.status = 'active' AS active,
       m.group_id::text    AS group_id
  FROM directory.users u
  LEFT JOIN directory.memberships m
         ON m.tenant_id = u.tenant_id
        AND m.user_id   = u.id
        AND m.status    = 'active'
        AND EXISTS (SELECT 1
                      FROM directory.groups g
                     WHERE g.tenant_id = m.tenant_id
                       AND g.id        = m.group_id
                       AND g.status    = 'active')
 WHERE u.tenant_id = $1
   AND u.id        = $2`, tenantID, userID)
	if err != nil {
		return contract.MembershipState{}, fmt.Errorf("memberships: state: %w", err)
	}
	defer rows.Close()

	active := false
	var groups []string
	for rows.Next() {
		var isActive bool
		var groupID *string
		if err := rows.Scan(&isActive, &groupID); err != nil {
			return contract.MembershipState{}, fmt.Errorf("memberships: scan: %w", err)
		}
		// Contract invariant: GroupIDs empty when !Active — a disabled user
		// may retain active membership rows; the PDP must never evaluate them.
		if isActive {
			active = true
			if groupID != nil {
				groups = append(groups, *groupID)
			}
		}
	}
	if err := rows.Err(); err != nil {
		return contract.MembershipState{}, fmt.Errorf("memberships: state rows: %w", err)
	}
	if !active {
		return contract.MembershipState{Active: false, GroupIDs: nil}, nil
	}
	return contract.MembershipState{Active: true, GroupIDs: groups}, nil
}
