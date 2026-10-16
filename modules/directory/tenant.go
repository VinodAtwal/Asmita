package directory

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/VinodAtwal/Asmita/modules/directory/contract"
)

// Resolver resolves an issuer slug to its tenant over the tenant_lookup pool
// (NOLOGIN NOBYPASSRLS, column-limited grant) — the one cross-tenant read the
// request path needs, without ever running system_batch (D016 §7.3).
type Resolver struct {
	pool *pgxpool.Pool
}

func NewResolver(pool *pgxpool.Pool) *Resolver { return &Resolver{pool: pool} }

func (r *Resolver) ResolveBySlug(ctx context.Context, slug string) (contract.Tenant, error) {
	var t contract.Tenant
	err := r.pool.QueryRow(ctx, `
			SELECT id::text, region, slug
			FROM directory.tenants
			WHERE slug = $1 AND status = 'active'`, slug).Scan(&t.ID, &t.Region, &t.Slug)
	if errors.Is(err, pgx.ErrNoRows) {
		return contract.Tenant{}, contract.ErrTenantNotFound
	}
	if err != nil {
		return contract.Tenant{}, err
	}
	return t, nil
}
