package directory

import (
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/VinodAtwal/Asmita/modules/directory/contract"
	"github.com/VinodAtwal/Asmita/modules/directory/internal/principals"
)

// NewPrincipalReader returns the directory's PrincipalReader over pool
// (tenant pool, RLS-scoped). The RBAC catalog consumes it through
// directory/contract.PrincipalReader to validate and display assignment
// principals without ever reading directory tables (M3.1, `036a` §3.8).
func NewPrincipalReader(pool *pgxpool.Pool) contract.PrincipalReader {
	return principals.New(pool)
}
