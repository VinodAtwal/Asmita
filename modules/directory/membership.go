package directory

import (
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/VinodAtwal/Asmita/modules/directory/contract"
	"github.com/VinodAtwal/Asmita/modules/directory/internal/memberships"
)

// NewMembershipReader returns the directory's MembershipReader over pool
// (tenant pool, RLS-scoped). The authz PDP consumes it through
// directory/contract.MembershipReader to evaluate a check without ever
// reading directory tables (M3.2, `036b` §3.4). Mirrors NewPrincipalReader.
func NewMembershipReader(pool *pgxpool.Pool) contract.MembershipReader {
	return memberships.New(pool)
}
