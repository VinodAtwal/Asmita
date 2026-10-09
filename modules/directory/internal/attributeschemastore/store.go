// Package attributeschemastore persists the per-tenant attribute schema (010 §3.5):
// append-only immutable versions plus a per-tenant active pointer. Everything
// runs over the tenant_app pool under TenantCtx (RLS is the only gate); there is
// no non-test publish path before M1.5 (010 §3.5 F7 — no audit/outbox write yet).
package attributeschemastore

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/VinodAtwal/Asmita/libs/ids"
	"github.com/VinodAtwal/Asmita/libs/tenancy"
	"github.com/VinodAtwal/Asmita/modules/directory/internal/attributeschema"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Store is the attribute-schema persistence surface (010 §3.5).
type Store struct {
	pool *pgxpool.Pool
}

// New wraps a tenant_app pool (RLS-enforced request path).
func New(pool *pgxpool.Pool) *Store { return &Store{pool: pool} }

// VersionRow is one published version (010 §3.1).
type VersionRow struct {
	ID           uuid.UUID
	TenantID     string
	Region       string
	Version      int
	Spec         json.RawMessage
	SpecHash     string
	CompiledHash string
	CreatedAt    time.Time
}

// PublishVersion compiles the spec (compile-or-fail, off the write path — a bad
// spec never touches the DB), then atomically appends the next per-tenant
// version and flips the active pointer (010 §3.5, F14): schema_config row lock
// serializes concurrent publishes, version = MAX+1 inside that tx, and
// UNIQUE(tenant_id, version) is the final race backstop — on a 23505 conflict
// the tx is aborted and the caller retries once. region is carried by the caller
// (user Q12 — M1.5 handlers hold it in TenantCtx) and written to both tables.
func (s *Store) PublishVersion(ctx context.Context, tenantID, region string, spec []byte, log *slog.Logger) (uuid.UUID, error) {
	_, compiledHash, err := attributeschema.Compile(spec, log)
	if err != nil {
		return uuid.Nil, err
	}
	var lastErr error
	for attempt := 0; attempt < 2; attempt++ {
		tx, err := tenancy.Begin(ctx, s.pool, tenancy.Tenant{ID: tenantID, Region: region})
		if err != nil {
			return uuid.Nil, fmt.Errorf("attributeschema: begin: %w", err)
		}
		row, err := s.PublishVersionTx(ctx, tx, tenantID, region, json.RawMessage(spec), compiledHash)
		if err == nil {
			err = tx.Commit(ctx)
		} else {
			_ = tx.Rollback(ctx)
		}
		if err == nil {
			return row.ID, nil
		}
		lastErr = err
		var pgErr *pgconn.PgError
		if errors.As(lastErr, &pgErr) && pgErr.Code == "23505" && attempt == 0 {
			continue // UNIQUE(tenant_id, version) backstop: retry once
		}
		break
	}
	return uuid.Nil, lastErr
}

// PublishVersionTx appends the next per-tenant version and flips the active
// pointer on the CALLER's tx (010 §3.5, F14): the schema_config row lock
// serializes concurrent publishes, version = MAX+1 inside that tx, and
// UNIQUE(tenant_id, version) is the final race backstop. The caller supplies
// the tx (D008 §3); a 23505 is returned for the caller to retry. region is
// written to both tables. compiledHash is the second return of
// attributeschema.Compile — the caller compiles the spec once (compile-or-fail
// off the write path) and passes the hash down, so a bad spec is rejected
// before a tx is opened and the spec is never compiled twice.
func (s *Store) PublishVersionTx(ctx context.Context, tx pgx.Tx, tenantID, region string, spec json.RawMessage, compiledHash string) (VersionRow, error) {
	specHash, err := attributeschema.SpecHash(spec)
	if err != nil {
		return VersionRow{}, err
	}
	id, err := ids.New()
	if err != nil {
		return VersionRow{}, fmt.Errorf("attributeschema: mint id: %w", err)
	}
	versionID, err := uuid.Parse(id)
	if err != nil {
		return VersionRow{}, fmt.Errorf("attributeschema: parse id: %w", err)
	}

	// Serialize concurrent publishes per tenant (F14). A not-yet-existing config
	// row locks nothing (expected on the very first publish); the UNIQUE
	// backstop in the caller covers that race.
	if _, err := tx.Exec(ctx,
		"SELECT tenant_id FROM directory.schema_config WHERE tenant_id = $1 FOR UPDATE", tenantID); err != nil {
		return VersionRow{}, fmt.Errorf("attributeschema: lock schema_config: %w", err)
	}

	var version int
	if err := tx.QueryRow(ctx,
		"SELECT COALESCE(MAX(version), 0) + 1 FROM directory.schema_versions WHERE tenant_id = $1", tenantID).Scan(&version); err != nil {
		return VersionRow{}, fmt.Errorf("attributeschema: next version: %w", err)
	}

	row := VersionRow{
		ID: versionID, TenantID: tenantID, Region: region, Version: version,
		Spec: spec, SpecHash: specHash, CompiledHash: compiledHash,
	}
	if err := tx.QueryRow(ctx, `INSERT INTO directory.schema_versions
		(id, tenant_id, region, version, spec, spec_hash, compiled_hash)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		RETURNING created_at`,
		versionID, tenantID, region, version, spec, specHash, compiledHash).Scan(&row.CreatedAt); err != nil {
		return VersionRow{}, fmt.Errorf("attributeschema: insert version: %w", err)
	}

	if _, err := tx.Exec(ctx, `INSERT INTO directory.schema_config
		(tenant_id, region, active_version_id)
		VALUES ($1, $2, $3)
		ON CONFLICT (tenant_id) DO UPDATE
		SET active_version_id = EXCLUDED.active_version_id, updated_at = now()`,
		tenantID, region, versionID); err != nil {
		return VersionRow{}, fmt.Errorf("attributeschema: flip active pointer: %w", err)
	}
	return row, nil
}

// ListVersions returns ALL published versions for tenantID ordered by version
// ascending (010 §3.5). M1.5 lists them; M4.2 binds to schema_versions.id —
// never the active pointer — so a non-active version stays mappable.
func (s *Store) ListVersions(ctx context.Context, tenantID string) ([]VersionRow, error) {
	tx, err := tenancy.Begin(ctx, s.pool, tenancy.Tenant{ID: tenantID})
	if err != nil {
		return nil, fmt.Errorf("attributeschema: begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	rows, err := tx.Query(ctx, `SELECT id, tenant_id, region, version, spec, spec_hash, compiled_hash, created_at
		FROM directory.schema_versions WHERE tenant_id = $1 ORDER BY version`, tenantID)
	if err != nil {
		return nil, fmt.Errorf("attributeschema: list versions: %w", err)
	}
	defer rows.Close()

	var out []VersionRow
	for rows.Next() {
		var v VersionRow
		if err := rows.Scan(&v.ID, &v.TenantID, &v.Region, &v.Version, &v.Spec, &v.SpecHash, &v.CompiledHash, &v.CreatedAt); err != nil {
			return nil, fmt.Errorf("attributeschema: scan version: %w", err)
		}
		out = append(out, v)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("attributeschema: list versions: %w", err)
	}
	return out, nil
}

// GetActive returns the active version row, or (nil, nil) when no schema has
// been published for tenantID yet (deny-closed bootstrap precondition, 010 §3.5
// F4: a bag write against a nil active version must be rejected by M1.5).
func (s *Store) GetActive(ctx context.Context, tenantID string) (*VersionRow, error) {
	tx, err := tenancy.Begin(ctx, s.pool, tenancy.Tenant{ID: tenantID})
	if err != nil {
		return nil, fmt.Errorf("attributeschema: begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	row := &VersionRow{TenantID: tenantID}
	err = tx.QueryRow(ctx, `SELECT v.id, v.region, v.version, v.spec, v.spec_hash, v.compiled_hash, v.created_at
		FROM directory.schema_config c
		JOIN directory.schema_versions v ON v.id = c.active_version_id
		WHERE c.tenant_id = $1`, tenantID).
		Scan(&row.ID, &row.Region, &row.Version, &row.Spec, &row.SpecHash, &row.CompiledHash, &row.CreatedAt)
	switch {
	case err == nil:
		return row, nil
	case errors.Is(err, pgx.ErrNoRows):
		return nil, nil
	default:
		return nil, fmt.Errorf("attributeschema: get active: %w", err)
	}
}

// GetActiveTx reads the active version on the CALLER's tx (so validation and
// the mutation see the same snapshot; D008 §3). ok=false ⇒ no schema published
// yet (deny-closed bootstrap, 010 §3.5 F4).
func (s *Store) GetActiveTx(ctx context.Context, tx pgx.Tx, tenantID string) (VersionRow, bool, error) {
	var row VersionRow
	err := tx.QueryRow(ctx, `SELECT v.id, v.tenant_id, v.region, v.version, v.spec, v.spec_hash, v.compiled_hash, v.created_at
		FROM directory.schema_config c
		JOIN directory.schema_versions v ON v.id = c.active_version_id
		WHERE c.tenant_id = $1`, tenantID).
		Scan(&row.ID, &row.TenantID, &row.Region, &row.Version, &row.Spec, &row.SpecHash, &row.CompiledHash, &row.CreatedAt)
	switch {
	case err == nil:
		return row, true, nil
	case errors.Is(err, pgx.ErrNoRows):
		return VersionRow{}, false, nil
	default:
		return VersionRow{}, false, fmt.Errorf("attributeschema: get active tx: %w", err)
	}
}

// GetVersion reads one published version row, or (nil, nil) when it does not
// exist for tenantID (HTTP read path; the request tx is not required).
func (s *Store) GetVersion(ctx context.Context, tenantID string, version int) (*VersionRow, error) {
	tx, err := tenancy.Begin(ctx, s.pool, tenancy.Tenant{ID: tenantID})
	if err != nil {
		return nil, fmt.Errorf("attributeschema: begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var v VersionRow
	err = tx.QueryRow(ctx, `SELECT id, tenant_id, region, version, spec, spec_hash, compiled_hash, created_at
		FROM directory.schema_versions WHERE tenant_id = $1 AND version = $2`, tenantID, version).
		Scan(&v.ID, &v.TenantID, &v.Region, &v.Version, &v.Spec, &v.SpecHash, &v.CompiledHash, &v.CreatedAt)
	switch {
	case err == nil:
		return &v, nil
	case errors.Is(err, pgx.ErrNoRows):
		return nil, nil
	default:
		return nil, fmt.Errorf("attributeschema: get version: %w", err)
	}
}
