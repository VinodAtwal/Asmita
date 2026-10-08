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
	compiledHash, err := compileOnce(spec, log)
	if err != nil {
		return uuid.Nil, err
	}
	specHash, err := attributeschema.SpecHash(spec)
	if err != nil {
		return uuid.Nil, err
	}
	id, err := ids.New()
	if err != nil {
		return uuid.Nil, fmt.Errorf("attributeschema: mint id: %w", err)
	}
	versionID, err := uuid.Parse(id)
	if err != nil {
		return uuid.Nil, fmt.Errorf("attributeschema: parse id: %w", err)
	}

	var lastErr error
	for attempt := 0; attempt < 2; attempt++ {
		if lastErr = s.publishOnce(ctx, tenantID, region, json.RawMessage(spec), specHash, compiledHash, versionID); lastErr == nil {
			return versionID, nil
		}
		var pgErr *pgconn.PgError
		if errors.As(lastErr, &pgErr) && pgErr.Code == "23505" && attempt == 0 {
			continue // UNIQUE(tenant_id, version) backstop: retry once
		}
		break
	}
	return uuid.Nil, lastErr
}

func compileOnce(spec []byte, log *slog.Logger) (string, error) {
	_, compiledHash, err := attributeschema.Compile(spec, log)
	if err != nil {
		return "", err
	}
	return compiledHash, nil
}

func (s *Store) publishOnce(ctx context.Context, tenantID, region string, spec json.RawMessage, specHash, compiledHash string, versionID uuid.UUID) error {
	tx, err := tenancy.Begin(ctx, s.pool, tenancy.Tenant{ID: tenantID, Region: region})
	if err != nil {
		return fmt.Errorf("attributeschema: begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	// Serialize concurrent publishes per tenant (F14). A not-yet-existing config
	// row locks nothing (expected on the very first publish); the UNIQUE
	// backstop in the caller covers that race.
	if _, err := tx.Exec(ctx,
		"SELECT tenant_id FROM directory.schema_config WHERE tenant_id = $1 FOR UPDATE", tenantID); err != nil {
		return fmt.Errorf("attributeschema: lock schema_config: %w", err)
	}

	var version int
	if err := tx.QueryRow(ctx,
		"SELECT COALESCE(MAX(version), 0) + 1 FROM directory.schema_versions WHERE tenant_id = $1", tenantID).Scan(&version); err != nil {
		return fmt.Errorf("attributeschema: next version: %w", err)
	}

	if _, err := tx.Exec(ctx, `INSERT INTO directory.schema_versions
		(id, tenant_id, region, version, spec, spec_hash, compiled_hash)
		VALUES ($1, $2, $3, $4, $5, $6, $7)`,
		versionID, tenantID, region, version, spec, specHash, compiledHash); err != nil {
		return fmt.Errorf("attributeschema: insert version: %w", err)
	}

	if _, err := tx.Exec(ctx, `INSERT INTO directory.schema_config
		(tenant_id, region, active_version_id)
		VALUES ($1, $2, $3)
		ON CONFLICT (tenant_id) DO UPDATE
		SET active_version_id = EXCLUDED.active_version_id, updated_at = now()`,
		tenantID, region, versionID); err != nil {
		return fmt.Errorf("attributeschema: flip active pointer: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("attributeschema: commit publish: %w", err)
	}
	return nil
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
