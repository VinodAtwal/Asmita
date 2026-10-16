package directory

import (
	"context"
	"encoding/json"

	"github.com/VinodAtwal/Asmita/libs/tenancy"
	"github.com/VinodAtwal/Asmita/modules/directory/contract"
	"github.com/VinodAtwal/Asmita/modules/directory/internal/tenantconfigstore"
	"github.com/jackc/pgx/v5/pgxpool"
)

// ConfigReader implements contract.ConfigReader over directory.tenant_config
// (D017 §5.4). It reads under the tenant_app pool, so RLS governs the read.
type ConfigReader struct {
	pool  *pgxpool.Pool
	store *tenantconfigstore.Store
}

// NewConfigReader builds the reader on the tenant_app pool.
func NewConfigReader(pool *pgxpool.Pool) *ConfigReader {
	return &ConfigReader{pool: pool, store: tenantconfigstore.New()}
}

// Effective returns the tenant's stored config. A missing row is not an error:
// it returns the default profile, an empty capability policy map, and Version 0
// (D017 §5.4). The caller resolves registry defaults on top of this.
func (r *ConfigReader) Effective(ctx context.Context, tenantID string) (contract.TenantConfig, error) {
	tx, err := tenancy.Begin(ctx, r.pool, tenancy.Tenant{ID: tenantID})
	if err != nil {
		return contract.TenantConfig{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	row, ok, err := r.store.Read(ctx, tx, tenantID)
	if err != nil {
		return contract.TenantConfig{}, err
	}
	if !ok {
		return contract.TenantConfig{
			TenantID:       tenantID,
			Residency:      "global",
			Profile:        "default",
			ProfileVersion: 1,
			Version:        0,
			Capabilities:   map[string]bool{},
			Policies:       map[string]json.RawMessage{},
		}, nil
	}
	if err := tx.Commit(ctx); err != nil {
		return contract.TenantConfig{}, err
	}
	return contract.TenantConfig{
		TenantID:       row.TenantID,
		Region:         row.Region,
		Residency:      row.Residency,
		Profile:        row.Profile,
		ProfileVersion: row.ProfileVersion,
		Version:        row.Version,
		Capabilities:   row.Capabilities,
		Policies:       row.Policies,
	}, nil
}

// Export returns the config plus its append-only history (M6.1 evidence, D017
// §5.7). It never exposes history cross-module; M6.1 consumes this method.
func (r *ConfigReader) Export(ctx context.Context, tenantID string) (contract.ConfigExport, error) {
	cfg, err := r.Effective(ctx, tenantID)
	if err != nil {
		return contract.ConfigExport{}, err
	}
	tx, err := tenancy.Begin(ctx, r.pool, tenancy.Tenant{ID: tenantID})
	if err != nil {
		return contract.ConfigExport{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	rows, err := r.store.History(ctx, tx, tenantID)
	if err != nil {
		return contract.ConfigExport{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return contract.ConfigExport{}, err
	}
	out := contract.ConfigExport{Config: cfg}
	for _, h := range rows {
		out.History = append(out.History, contract.ConfigHistoryEntry{
			Version:     h.Version,
			ChangedKeys: h.ChangedKeys,
			Before:      h.Before,
			After:       h.After,
			Actor:       h.Actor,
			CorrID:      h.CorrID,
			RecordedAt:  h.RecordedAt,
		})
	}
	return out, nil
}
