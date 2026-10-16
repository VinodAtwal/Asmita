package contract

import (
	"context"
	"encoding/json"
)

// TenantConfig is the config provider's exchange shape (D017 §5.4). It is
// stdlib-only (STRUCTURE §1: contract/ = zero deps); the typed model (Key,
// Effective, Stored, decode helpers) lives in libs/tenantconfig, and consumers
// convert with the lib helpers.
type TenantConfig struct {
	TenantID       string
	Region         string
	Residency      string
	Profile        string
	ProfileVersion int
	Version        int64
	Capabilities   map[string]bool
	Policies       map[string]json.RawMessage
}

// ConfigReader is the consumer-facing seam onto directory.tenant_config. A
// missing row is not an error: it returns the default profile, capability
// defaults as registry-resolved by the caller, an empty Policies map and
// Version 0 (D017 §5.4).
type ConfigReader interface {
	Effective(ctx context.Context, tenantID string) (TenantConfig, error)
}

// ConfigExport is the evidence bundle for M6.1 (D017 §5.7): the effective config
// plus its append-only history. Served by directory, never assembled by a
// cross-module read.
type ConfigExport struct {
	Config  TenantConfig
	History []ConfigHistoryEntry
}

// ConfigHistoryEntry is one append-only diff row.
type ConfigHistoryEntry struct {
	Version     int64
	ChangedKeys []string
	Before      json.RawMessage
	After       json.RawMessage
	Actor       string
	CorrID      string
	RecordedAt  string
}
