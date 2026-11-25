package directory

import (
	"log/slog"

	"github.com/VinodAtwal/Asmita/modules/directory/contract"
	"github.com/jackc/pgx/v5/pgxpool"
)

// NewAttributeSchemaReader returns the directory-owned M1.3 schema surface
// (032ea §4.1): what a form may render, and the single authority that decides
// what a submission accepts. The composition root injects it into authn's flows
// (A6/A7) without importing directory internals. Only Fields and Validate are
// reachable through this view — no store, no writer.
func NewAttributeSchemaReader(pool *pgxpool.Pool, log *slog.Logger) contract.AttributeSchema {
	return newUserSeam(UserDeps{TenantPool: pool, Log: log})
}
