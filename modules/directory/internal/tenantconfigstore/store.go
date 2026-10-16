// Package tenantconfigstore owns the directory-side persistence for per-tenant
// capability/policy configuration (D017 §5.3, §5.7): the tenant_config row, the
// append-only tenant_config_history, and the reads behind directory/contract's
// ConfigReader. All statements run on the caller's tenant_app tx so RLS governs
// them; the caller wraps the write with the outbox + audit rows in the same tx
// (STRUCTURE rule 3).
package tenantconfigstore

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"

	"github.com/jackc/pgx/v5"
)

// ErrConflict signals a concurrent first-write lost the PK race (the caller may
// retry). Steady-state writes serialise on the FOR UPDATE row lock.
var ErrConflict = errors.New("tenantconfigstore: concurrent config write")

// Row is a decoded directory.tenant_config row.
type Row struct {
	TenantID       string
	Region         string
	Residency      string
	Profile        string
	ProfileVersion int
	Version        int64
	Capabilities   map[string]bool
	Policies       map[string]json.RawMessage
	UpdatedAt      string
	UpdatedBy      string
}

// HistoryRow is one append-only diff entry.
type HistoryRow struct {
	Version     int64
	ChangedKeys []string
	Before      json.RawMessage
	After       json.RawMessage
	Actor       string
	CorrID      string
	RecordedAt  string
}

// Store executes config reads/writes.
type Store struct{}

// New returns a store.
func New() *Store { return &Store{} }

// Read loads a tenant's stored config. ok=false means no row exists (the
// row-less default state, D017 §5.4) — not an error.
func (s *Store) Read(ctx context.Context, tx pgx.Tx, tenantID string) (Row, bool, error) {
	var (
		r        Row
		capsRaw  []byte
		polsRaw  []byte
		updated  *string
		updatedB *string
	)
	err := tx.QueryRow(ctx, `
		SELECT tenant_id, region, residency, profile, profile_version, version,
		       capabilities, policies, updated_at::text, updated_by
		  FROM directory.tenant_config
		 WHERE tenant_id = $1`, tenantID).
		Scan(&r.TenantID, &r.Region, &r.Residency, &r.Profile, &r.ProfileVersion, &r.Version,
			&capsRaw, &polsRaw, &updated, &updatedB)
	if errors.Is(err, pgx.ErrNoRows) {
		return Row{}, false, nil
	}
	if err != nil {
		return Row{}, false, err
	}
	if err := json.Unmarshal(capsRaw, &r.Capabilities); err != nil {
		return Row{}, false, fmt.Errorf("decode capabilities: %w", err)
	}
	if err := json.Unmarshal(polsRaw, &r.Policies); err != nil {
		return Row{}, false, fmt.Errorf("decode policies: %w", err)
	}
	if updated != nil {
		r.UpdatedAt = *updated
	}
	if updatedB != nil {
		r.UpdatedBy = *updatedB
	}
	return r, true, nil
}

// Write is a validated selection to persist.
type Write struct {
	TenantID       string
	Region         string
	Residency      string
	Profile        string
	ProfileVersion int
	Capabilities   map[string]bool
	Policies       map[string]json.RawMessage
	Actor          string
	CorrID         string
}

// Upsert writes (or bumps) the tenant_config row and appends the history diff,
// returning the new version and whether anything changed. Both run on tx; the
// version is strictly +1 per accepted write (FOR UPDATE serialises), or 1 on
// first write. A concurrent first write loses the PK race and returns
// ErrConflict. A write whose validated state equals the current row is a
// no-op (D017 §5.7): the version is not bumped and no history row is written
// (the caller likewise skips the outbox + audit rows).
func (s *Store) Upsert(ctx context.Context, tx pgx.Tx, w Write) (int64, bool, error) {
	if w.Profile == "" {
		w.Profile = "default"
	}
	if w.ProfileVersion == 0 {
		w.ProfileVersion = 1
	}
	if w.Residency == "" {
		w.Residency = "global"
	}

	var before CapsPolicies
	var (
		curVersion        int64
		curProfile        string
		curProfileVersion int
		curResidency      string
		exists            bool
	)
	err := tx.QueryRow(ctx, `
		SELECT version, profile, profile_version, residency, capabilities, policies
		  FROM directory.tenant_config
		 WHERE tenant_id = $1
		 FOR UPDATE`, w.TenantID).
		Scan(&curVersion, &curProfile, &curProfileVersion, &curResidency,
			&before.Capabilities, &before.Policies)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		exists = false
	case err != nil:
		return 0, false, err
	default:
		exists = true
	}

	if exists &&
		w.Profile == curProfile &&
		w.ProfileVersion == curProfileVersion &&
		w.Residency == curResidency &&
		equalBoolMap(w.Capabilities, before.Capabilities) &&
		equalPolicies(w.Policies, before.Policies) {
		return curVersion, false, nil
	}

	capsJSON, err := json.Marshal(orEmpty(w.Capabilities))
	if err != nil {
		return 0, false, err
	}
	polsJSON, err := json.Marshal(orEmptyPolicies(w.Policies))
	if err != nil {
		return 0, false, err
	}

	var newVersion int64
	if !exists {
		newVersion = 1
		_, err = tx.Exec(ctx, `
			INSERT INTO directory.tenant_config
				(tenant_id, region, residency, profile, profile_version,
				 capabilities, policies, version, updated_at, updated_by)
			VALUES ($1,$2,$3,$4,$5,$6,$7,1, now(), $8)`,
			w.TenantID, w.Region, w.Residency, w.Profile, w.ProfileVersion,
			capsJSON, polsJSON, nullable(w.Actor))
		if err != nil {
			if isUniqueViolation(err) {
				return 0, false, ErrConflict
			}
			return 0, false, err
		}
	} else {
		newVersion = curVersion + 1
		_, err = tx.Exec(ctx, `
			UPDATE directory.tenant_config
			   SET region=$2, residency=$3, profile=$4, profile_version=$5,
			       capabilities=$6, policies=$7, version=$8, updated_at=now(), updated_by=$9
			 WHERE tenant_id=$1`,
			w.TenantID, w.Region, w.Residency, w.Profile, w.ProfileVersion,
			capsJSON, polsJSON, newVersion, nullable(w.Actor))
		if err != nil {
			return 0, false, err
		}
	}

	after := CapsPolicies{Capabilities: w.Capabilities, Policies: w.Policies}
	changed := diffKeys(before, after)
	if changed == nil {
		changed = []string{}
	}
	beforeJSON, err := json.Marshal(before)
	if err != nil {
		return 0, false, err
	}
	afterJSON, err := json.Marshal(after)
	if err != nil {
		return 0, false, err
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO directory.tenant_config_history
			(tenant_id, region, version, changed_keys, before, after, actor, corr_id, recorded_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8, now())`,
		w.TenantID, w.Region, newVersion, changed, beforeJSON, afterJSON,
		nullable(w.Actor), w.CorrID); err != nil {
		return 0, false, err
	}
	return newVersion, true, nil
}

// History returns the tenant's append-only diff rows, newest first.
func (s *Store) History(ctx context.Context, tx pgx.Tx, tenantID string) ([]HistoryRow, error) {
	rows, err := tx.Query(ctx, `
		SELECT version, changed_keys, before, after, actor, corr_id, recorded_at::text
		  FROM directory.tenant_config_history
		 WHERE tenant_id = $1
		 ORDER BY version DESC`, tenantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []HistoryRow
	for rows.Next() {
		var (
			h   HistoryRow
			act *string
			bfr []byte
			aft []byte
		)
		if err := rows.Scan(&h.Version, &h.ChangedKeys, &bfr, &aft, &act, &h.CorrID, &h.RecordedAt); err != nil {
			return nil, err
		}
		h.Before = bfr
		h.After = aft
		if act != nil {
			h.Actor = *act
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

// CapsPolicies is the marshalled capabilities+policies snapshot used for the
// history diff.
type CapsPolicies struct {
	Capabilities map[string]bool            `json:"capabilities"`
	Policies     map[string]json.RawMessage `json:"policies"`
}

func diffKeys(before, after CapsPolicies) []string {
	seen := map[string]struct{}{}
	var out []string
	for k, v := range after.Capabilities {
		if bv, ok := before.Capabilities[k]; !ok || bv != v {
			seen[k] = struct{}{}
		}
	}
	for k := range before.Capabilities {
		if _, ok := after.Capabilities[k]; !ok {
			seen[k] = struct{}{}
		}
	}
	for k, v := range after.Policies {
		if bv, ok := before.Policies[k]; !ok || !jsonEqual(bv, v) {
			seen[k] = struct{}{}
		}
	}
	for k := range before.Policies {
		if _, ok := after.Policies[k]; !ok {
			seen[k] = struct{}{}
		}
	}
	for k := range seen {
		out = append(out, k)
	}
	return out
}

func equalBoolMap(a, b map[string]bool) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if bv, ok := b[k]; !ok || bv != v {
			return false
		}
	}
	return true
}

func equalPolicies(a, b map[string]json.RawMessage) bool {
	if len(a) != len(b) {
		return false
	}
	for k, av := range a {
		bv, ok := b[k]
		if !ok || !jsonEqual(av, bv) {
			return false
		}
	}
	return true
}

// jsonEqual compares two JSON documents semantically, so jsonb key ordering /
// whitespace differences are not reported as changes.
func jsonEqual(a, b json.RawMessage) bool {
	var x, y any
	if json.Unmarshal(a, &x) != nil || json.Unmarshal(b, &y) != nil {
		return false
	}
	return reflect.DeepEqual(x, y)
}

func orEmpty(m map[string]bool) map[string]bool {
	if m == nil {
		return map[string]bool{}
	}
	return m
}

func orEmptyPolicies(m map[string]json.RawMessage) map[string]json.RawMessage {
	if m == nil {
		return map[string]json.RawMessage{}
	}
	return m
}

func nullable(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func isUniqueViolation(err error) bool {
	var pgErr interface{ SQLState() string }
	if errors.As(err, &pgErr) {
		return pgErr.SQLState() == "23505"
	}
	return false
}
