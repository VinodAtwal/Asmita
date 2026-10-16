package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/VinodAtwal/Asmita/libs/tenantconfig"
	"github.com/VinodAtwal/Asmita/modules/directory/internal/outbox"
	"github.com/VinodAtwal/Asmita/modules/directory/internal/tenantconfigstore"
	gwycontract "github.com/VinodAtwal/Asmita/modules/gateway/contract"
	"github.com/jackc/pgx/v5"
)

// tenantConfigRequest is the admin write body (D017 §5.3). Policies are raw
// JSON; the registry decodes + validates them.
type tenantConfigRequest struct {
	Profile      string                     `json:"profile"`
	Residency    string                     `json:"residency"`
	Capabilities map[string]bool            `json:"capabilities"`
	Policies     map[string]json.RawMessage `json:"policies"`
}

func (h *handler) lookupProfile(name string) (*tenantconfig.Profile, error) {
	if h.deps.Profiles != nil {
		return h.deps.Profiles(name)
	}
	return nil, errors.New("config profiles not wired")
}

// putTenantConfig validates the selection against the registry + profile bounds
// and writes config + history + outbox + audit in ONE tx (D017 §5.7, rule 3).
// Actor is the interim operator identity "admin" until M2 supplies the subject
// (D017 §5.8).
func (h *handler) putTenantConfig(ctx context.Context, _ *http.Request, tx pgx.Tx, body []byte) (int, any, func(context.Context), error) {
	var req tenantConfigRequest
	if err := decodeJSON(body, &req); err != nil {
		return 0, nil, nil, err
	}
	if h.deps.Registry == nil || h.deps.ConfigStore == nil {
		return 0, nil, nil, errors.New("config store not wired")
	}
	prof, err := h.lookupProfile(req.Profile)
	if err != nil {
		return 0, nil, nil, unprocessable(err.Error())
	}
	caps, err := h.deps.Registry.ValidateCapabilities(req.Capabilities)
	if err != nil {
		return 0, nil, nil, unprocessable(err.Error())
	}
	policies, err := h.deps.Registry.ValidatePolicies(req.Policies)
	if err != nil {
		return 0, nil, nil, unprocessable(err.Error())
	}
	decoded, err := h.deps.Registry.DecodePolicies(policies)
	if err != nil {
		return 0, nil, nil, unprocessable(err.Error())
	}
	stored := tenantconfig.Stored{
		Profile:        prof.Name,
		ProfileVersion: prof.Version,
		Capabilities:   toKeys(caps),
		Policies:       decoded,
	}
	if _, err := tenantconfig.Resolve(h.deps.Registry, prof, stored); err != nil {
		return 0, nil, nil, unprocessable(err.Error())
	}

	version, changed, err := h.deps.ConfigStore.Upsert(ctx, tx, tenantconfigstore.Write{
		TenantID:       h.cfg.TenantID,
		Region:         h.cfg.Region,
		Residency:      req.Residency,
		Profile:        prof.Name,
		ProfileVersion: prof.Version,
		Capabilities:   caps,
		Policies:       policies,
		Actor:          "admin",
		CorrID:         gwycontract.RequestID(ctx),
	})
	if errors.Is(err, tenantconfigstore.ErrConflict) {
		return 0, nil, nil, conflict("concurrent config write; retry")
	}
	if err != nil {
		return 0, nil, nil, err
	}
	// A no-op write (identical validated state) is idempotent: no version bump,
	// no history, no outbox/audit churn (D017 §5.7).
	if changed {
		if err := h.recordMutation(ctx, tx, "tenant_config.update", outbox.SubjectTenantConfigUpdated, "tenant", h.cfg.TenantID); err != nil {
			return 0, nil, nil, err
		}
	}
	// Post-commit hook (018 §5.6): invalidate the cached Effective only when the
	// write actually changed state. Runs after commit; nil when unchanged.
	post := func(ctx context.Context) {
		if changed && h.deps.OnConfigChange != nil {
			h.deps.OnConfigChange(ctx, h.cfg.TenantID)
		}
	}
	return http.StatusOK, map[string]any{"version": version}, post, nil
}

// getTenantConfig returns the tenant's stored config, or the default state when
// no row exists (D017 §5.4).
func (h *handler) getTenantConfig(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	tx, err := h.begin(ctx)
	if err != nil {
		h.serverError(w, ctx, err)
		return
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if h.deps.ConfigStore == nil {
		h.writeErr(w, ctx, errors.New("config store not wired"))
		return
	}
	row, ok, err := h.deps.ConfigStore.Read(ctx, tx, h.cfg.TenantID)
	if err != nil {
		h.serverError(w, ctx, err)
		return
	}
	writeJSON(w, http.StatusOK, configDTO(h.cfg.TenantID, row, ok))
}

// exportTenantConfig returns config + append-only history for M6.1 evidence
// (D017 §5.7); served by directory, never assembled cross-module.
func (h *handler) exportTenantConfig(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	tx, err := h.begin(ctx)
	if err != nil {
		h.serverError(w, ctx, err)
		return
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if h.deps.ConfigStore == nil {
		h.writeErr(w, ctx, errors.New("config store not wired"))
		return
	}
	row, ok, err := h.deps.ConfigStore.Read(ctx, tx, h.cfg.TenantID)
	if err != nil {
		h.serverError(w, ctx, err)
		return
	}
	type historyEntry struct {
		Version     int64           `json:"version"`
		ChangedKeys []string        `json:"changed_keys"`
		Before      json.RawMessage `json:"before,omitempty"`
		After       json.RawMessage `json:"after,omitempty"`
		Actor       string          `json:"actor,omitempty"`
		CorrID      string          `json:"corr_id"`
		RecordedAt  string          `json:"recorded_at"`
	}
	var history []historyEntry
	if ok {
		rows, err := h.deps.ConfigStore.History(ctx, tx, h.cfg.TenantID)
		if err != nil {
			h.serverError(w, ctx, err)
			return
		}
		for _, e := range rows {
			history = append(history, historyEntry{
				Version: e.Version, ChangedKeys: e.ChangedKeys, Before: e.Before, After: e.After,
				Actor: e.Actor, CorrID: e.CorrID, RecordedAt: e.RecordedAt,
			})
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"config":  configDTO(h.cfg.TenantID, row, ok),
		"history": history,
	})
}

func configDTO(tenantID string, row tenantconfigstore.Row, ok bool) map[string]any {
	if !ok {
		return map[string]any{
			"tenant_id": tenantID, "profile": "default", "profile_version": 1,
			"version": 0, "capabilities": map[string]bool{}, "policies": map[string]json.RawMessage{},
		}
	}
	return map[string]any{
		"tenant_id": row.TenantID, "region": row.Region, "residency": row.Residency,
		"profile": row.Profile, "profile_version": row.ProfileVersion, "version": row.Version,
		"capabilities": row.Capabilities, "policies": row.Policies,
	}
}

func toKeys(m map[string]bool) map[tenantconfig.Key]bool {
	out := make(map[tenantconfig.Key]bool, len(m))
	for k, v := range m {
		out[tenantconfig.Key(k)] = v
	}
	return out
}
