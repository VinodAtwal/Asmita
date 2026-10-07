package audit

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"

	"github.com/VinodAtwal/Pramanik/libs/evbus"
	"github.com/VinodAtwal/Pramanik/libs/ids"
	auditcontract "github.com/VinodAtwal/Pramanik/modules/audit/contract"
	gatewaycontract "github.com/VinodAtwal/Pramanik/modules/gateway/contract"
)

// DemoConfig is the M0 pre-session tenant stand-in (D006 §2): tenant_id+region
// come from operator env config, never from request input (STRUCTURE rule 8).
type DemoConfig struct {
	TenantID string
	Region   string
}

// ProbeInput is the demo business fact (the M0 "business write" stand-in).
type ProbeInput struct {
	Route  string
	Actor  string
	Action string
	Entity string
	CorrID string
	OpID   string
}

// Store.Probe performs the M0 proof: business write (demo_probes) + outbox +
// audit row in ONE local tx (D006 §4). On any failure nothing persists.
func (s *Store) Probe(ctx context.Context, cfg DemoConfig, in ProbeInput) (auditcontract.Entry, error) {
	var e auditcontract.Entry
	id, err := ids.New()
	if err != nil {
		return e, err
	}
	ev, err := evbus.NewEvent(DemoProbeSubject, "audit.demo")
	if err != nil {
		return e, err
	}
	ev.ID = id
	ev.CorrID = in.CorrID
	ev.OpID = in.OpID
	ev.TenantID = cfg.TenantID
	ev.Region = cfg.Region

	e = auditcontract.Entry{
		EventID:  ev.ID,
		Subject:  ev.Type,
		Source:   ev.Source,
		Entity:   in.Entity,
		Action:   in.Action,
		Actor:    in.Actor,
		CorrID:   ev.CorrID,
		OpID:     ev.OpID,
		TenantID: ev.TenantID,
		Region:   ev.Region,
		Payload:  []byte("{}"),
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return e, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	// 1) the business write (M0 stand-in; another module's schema at M1.5)
	if _, err := tx.Exec(ctx, `
		INSERT INTO audit.demo_probes (id, tenant_id, region, route, hit_at, corr_id, op_id)
		VALUES ($1,$2,$3,$4,now(),$5,$6)`,
		id, cfg.TenantID, cfg.Region, in.Route, in.CorrID, in.OpID); err != nil {
		return e, err
	}
	// 2) outbox + audit rows in the SAME tx
	if err := s.Record(ctx, tx, e); err != nil {
		return e, err
	}
	if err := tx.Commit(ctx); err != nil {
		return e, err
	}
	return e, nil
}

// DemoProbeHandler is the M0 proof route (POST /v1/demo/probe). Dev-only,
// unauthenticated by design with a defined end date (M1 removal, D006 §6.4).
// The corr-id/op-id come from the gateway correlation middleware via the
// gateway contract accessors.
type DemoProbeHandler struct {
	store *Store
	cfg   DemoConfig
	log   *slog.Logger
}

func NewDemoProbeHandler(store *Store, cfg DemoConfig, log *slog.Logger) http.Handler {
	return &DemoProbeHandler{store: store, cfg: cfg, log: log}
}

func (h *DemoProbeHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	in := ProbeInput{
		Route:  r.URL.Path,
		Actor:  "probe",
		Action: "hit",
		Entity: "demo",
		CorrID: gatewaycontract.RequestID(r.Context()),
		OpID:   gatewaycontract.OpID(r.Context()),
	}
	e, err := h.store.Probe(r.Context(), h.cfg, in)
	if err != nil {
		h.log.Error("demo probe failed", "err", err)
		http.Error(w, "probe failed", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(map[string]string{
		"event_id": e.EventID,
		"subject":  e.Subject,
		"corr_id":  e.CorrID,
		"op_id":    e.OpID,
	})
}
