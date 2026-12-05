// Package principals implements contract.PrincipalReader — the batched
// "which users/groups of this tenant are active?" lookup the RBAC catalog
// needs to validate grants (write path) and to render assignment displays
// with a Missing flag (read path). The directory owns users/groups, so this
// package reads them; the authz module only ever sees the contract
// (STRUCTURE rule 2).
package principals

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/VinodAtwal/Asmita/libs/tenancy"
	"github.com/VinodAtwal/Asmita/modules/directory/contract"
)

// Reader resolves principals over the tenant pool (RLS-scoped, `SET LOCAL`
// app.tenant_id set by tenancy.Begin — subjectresolver precedent).
type Reader struct {
	pool *pgxpool.Pool
}

// New returns a PrincipalReader over pool.
func New(pool *pgxpool.Pool) *Reader {
	return &Reader{pool: pool}
}

// Users resolves ACTIVE user ids (contract.PrincipalReader).
func (r *Reader) Users(ctx context.Context, tenantID string, ids []string) (map[string]contract.PrincipalRef, error) {
	return r.resolve(ctx, tenantID, ids,
		`SELECT id, name FROM directory.users
		 WHERE tenant_id = $1 AND id = ANY($2::uuid[]) AND status = 'active'`)
}

// Groups resolves ACTIVE (non-deleted) group ids (contract.PrincipalReader).
func (r *Reader) Groups(ctx context.Context, tenantID string, ids []string) (map[string]contract.PrincipalRef, error) {
	return r.resolve(ctx, tenantID, ids,
		`SELECT id, name FROM directory.groups
		 WHERE tenant_id = $1 AND id = ANY($2::uuid[]) AND status = 'active'`)
}

// resolve runs one batched RLS-scoped query. Unknown, inactive and malformed
// ids are absent from the result — never an error (the API answers 404 /
// Missing:true from the absence; contract.PrincipalReader).
func (r *Reader) resolve(ctx context.Context, tenantID string, ids []string, query string) (map[string]contract.PrincipalRef, error) {
	out := make(map[string]contract.PrincipalRef)
	parsed := parseIDs(ids)
	if len(parsed) == 0 {
		return out, nil
	}
	tx, err := tenancy.Begin(ctx, r.pool, tenancy.Tenant{ID: tenantID})
	if err != nil {
		return nil, fmt.Errorf("principals: begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	rows, err := tx.Query(ctx, query, tenantID, parsed)
	if err != nil {
		return nil, fmt.Errorf("principals: resolve: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var id, name string
		if err := rows.Scan(&id, &name); err != nil {
			return nil, fmt.Errorf("principals: scan: %w", err)
		}
		out[id] = contract.PrincipalRef{ID: id, Name: name}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("principals: rows: %w", err)
	}
	return out, nil
}

// parseIDs keeps well-formed uuids and drops the rest (a malformed id in the
// ANY($2::uuid[]) array would error the whole query — the contract says it is
// "missing", never an error), de-duplicated. Order does not matter: the
// result is a map.
func parseIDs(ids []string) []string {
	seen := make(map[string]struct{}, len(ids))
	out := make([]string, 0, len(ids))
	for _, s := range ids {
		if uuid.Validate(s) != nil {
			continue
		}
		if _, dup := seen[s]; dup {
			continue
		}
		seen[s] = struct{}{}
		out = append(out, s)
	}
	return out
}
