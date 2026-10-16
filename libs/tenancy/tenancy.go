// Package tenancy owns the pooled+RLS foundation (D008 M1.1, ADR 001).
//
// Two roles, two pools: TenantPool pins every connection to tenant_app
// (NOBYPASSRLS, RLS enforced) for the request path; SystemPool pins to
// system_batch (BYPASSRLS) for instance-level cross-tenant jobs (outbox relay,
// migrate/seed, audit-lag checker, backup/PITR, test fixtures) that must never
// run on the request path.
//
// RLS reads the GUCs app.tenant_id / app.region. Begin(Start) SET LOCALs both
// at tx start on every transaction, overwriting any stale value a misused
// pooler may have left on a recycled connection; they die at commit/rollback.
package tenancy

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Tenant is the M1 tenancy context shape (D008 §1 M1.1): tenant_id + region,
// derived from the verified session/token at M2; operator env stand-in before
// that (D006 precedent). client_id / user_id / membership extend it at M2.
type Tenant struct {
	ID     string
	Region string
}

// Begin opens a transaction with the tenant context applied transaction-locally.
// Every query on the returned tx runs under RLS with this tenant's id; the GUCs
// die at commit/rollback so a recycled connection never carries them over. A
// missing tenant id yields NULL => 0 rows (deny-closed, D008 §2), never a leak.
func Begin(ctx context.Context, pool *pgxpool.Pool, t Tenant) (pgx.Tx, error) {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	for guc, v := range map[string]string{
		"app.tenant_id": t.ID,
		"app.region":    t.Region,
	} {
		if _, err := tx.Exec(ctx, "SELECT set_config($1, $2, true)", guc, v); err != nil {
			_ = tx.Rollback(ctx)
			return nil, fmt.Errorf("tenancy: set %s: %w", guc, err)
		}
	}
	return tx, nil
}

// NewTenantPool builds the request-path pool: every connection runs as the
// tenant_app role (NOBYPASSRLS), so RLS is enforced on everything it touches.
func NewTenantPool(ctx context.Context, dsn string) (*pgxpool.Pool, error) {
	return newRolePool(ctx, dsn, "tenant_app")
}

// NewSystemPool builds the instance-job pool: every connection runs as the
// system_batch role (BYPASSRLS), so instance-level jobs can read across all
// tenants. Never used on the request path (D008 §4 / STRUCTURE rule 8).
func NewSystemPool(ctx context.Context, dsn string) (*pgxpool.Pool, error) {
	return newRolePool(ctx, dsn, "system_batch")
}

// NewLookupPool builds the issuer-resolution pool: every connection runs as
// the tenant_lookup role (NOLOGIN NOBYPASSRLS), which may read only
// directory.tenants {id,name,region,slug} across tenants (D016 §7.3, Q9). It is
// a request-path pool but is never used for tenant-scoped data.
func NewLookupPool(ctx context.Context, dsn string) (*pgxpool.Pool, error) {
	return newRolePool(ctx, dsn, "tenant_lookup")
}

// newRolePool pins every connection to role by SET ROLE in AfterConnect, so a
// pooled connection can never be reused under a different effective role
// (BYPASSRLS is a powerful capability; the roles are fixed per pool).
func newRolePool(ctx context.Context, dsn, role string) (*pgxpool.Pool, error) {
	switch role {
	case "tenant_app", "system_batch", "tenant_lookup":
	default:
		return nil, fmt.Errorf("tenancy: unknown role %q", role)
	}
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, err
	}
	cfg.AfterConnect = func(ctx context.Context, conn *pgx.Conn) error {
		_, err := conn.Exec(ctx, "SET ROLE "+role)
		return err
	}
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, err
	}
	// Acquire a connection now so a missing role / bad DSN fails here, not at
	// the first query.
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("tenancy: pool for %s: %w", role, err)
	}
	return pool, nil
}
