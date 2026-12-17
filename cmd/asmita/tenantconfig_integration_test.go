//go:build integration

package main

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/VinodAtwal/Asmita/libs/tenancy"
	"github.com/VinodAtwal/Asmita/libs/tenantconfig"
	"github.com/VinodAtwal/Asmita/libs/tenantconfig/profiles"
	"github.com/VinodAtwal/Asmita/modules/audit"
	"github.com/VinodAtwal/Asmita/modules/authn"
	"github.com/VinodAtwal/Asmita/modules/directory"
	"github.com/VinodAtwal/Asmita/modules/gateway"
	gwycontract "github.com/VinodAtwal/Asmita/modules/gateway/contract"
)

// D017 §9 #9/#10/#12 over the real composition (HTTP → directory handler →
// config+history+outbox+audit in one tx). Lives in cmd/asmita because only the
// composition root may import both directory and authn (the config registrar).

const cfgSubject = "iam.v1.tenant_config.updated"

func newConfigEnv(t *testing.T) (adminEnv, *tenantconfig.Registry) {
	return newConfigEnvHook(t, nil)
}

// newConfigEnvHook mirrors newConfigEnv but injects the post-commit hook the
// composition root wires to cache invalidation (018 §5.6), so tests can assert
// it fires exactly on a state-changing write.
func newConfigEnvHook(t *testing.T, hook func(ctx context.Context, tenantID string)) (adminEnv, *tenantconfig.Registry) {
	t.Helper()
	if os.Getenv("DATABASE_URL") == "" && os.Getenv("CI") == "" {
		t.Skip("DATABASE_URL unset; skipping integration test")
	}
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		dsn = "postgres://asmita:asmita@localhost:5432/asmita?sslmode=disable"
	}
	sysDSN := envOr("SYSTEM_DATABASE_URL", dsn)
	tenantDSN := envOr("TENANT_DATABASE_URL", dsn)

	ctx := context.Background()
	owner, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("owner pool: %v", err)
	}
	t.Cleanup(owner.Close)
	tenantPool, err := tenancy.NewTenantPool(ctx, tenantDSN)
	if err != nil {
		t.Fatalf("tenant pool: %v", err)
	}
	t.Cleanup(tenantPool.Close)
	sys, err := tenancy.NewSystemPool(ctx, sysDSN)
	if err != nil {
		t.Fatalf("system pool: %v", err)
	}
	t.Cleanup(sys.Close)

	tid := uuid.NewString()
	if _, err := sys.Exec(ctx, `INSERT INTO directory.tenants (id,name,region,slug)
		VALUES ($1,$2,'r1',$3)`, tid, "cfg-"+tid[:8], "t-"+strings.ReplaceAll(tid, "-", "")); err != nil {
		t.Fatalf("seed tenant: %v", err)
	}
	t.Cleanup(func() {
		for _, q := range []string{
			`DELETE FROM directory.tenant_config_history WHERE tenant_id=$1`,
			`DELETE FROM directory.tenant_config WHERE tenant_id=$1`,
			`DELETE FROM directory.outbox WHERE tenant_id=$1`,
			`DELETE FROM audit.audit_log WHERE tenant_id=$1`,
			`DELETE FROM directory.tenants WHERE id::text=$1`,
		} {
			_, _ = sys.Exec(context.Background(), q, tid)
		}
	})

	reg := tenantconfig.NewRegistry()
	if err := authn.RegisterConfig(reg, authn.SessionDefaults{
		AccessTTL: 15 * time.Minute, RefreshTTL: 720 * time.Hour,
	}); err != nil {
		t.Fatalf("register config: %v", err)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	auditStore := audit.NewStore(owner)
	routes := directory.AdminRoutes(directory.AdminConfig{
		TenantID: tid, Region: "r1", Registry: reg, Profiles: profiles.Lookup,
		OnConfigChange: hook,
	}, tenantPool, sys, auditStore, nil, log)
	srv := gateway.NewRouter(log, gwycontract.NewRegistry(), testPEP(tenancy.Tenant{ID: tid, Region: "r1"}), routes...)
	return adminEnv{srv: srv, sys: sys, owner: owner, tid: tid}, reg
}

func (e adminEnv) countAll(t *testing.T, table string) int {
	t.Helper()
	var n int
	if err := e.owner.QueryRow(context.Background(),
		"SELECT count(*) FROM "+table+" WHERE tenant_id=$1", e.tid).Scan(&n); err != nil {
		t.Fatalf("count %s: %v", table, err)
	}
	return n
}

// §9 #9 — a valid config write lands config + history + outbox + audit in one tx,
// outbox and audit sharing the event id, both carrying the request corr id.
func TestTenantConfigWriteFourRows(t *testing.T) {
	e, _ := newConfigEnv(t)
	corr := uuid.NewString()
	body := `{"profile":"default","capabilities":{},"policies":{"authn.token.access_token_format":["opaque"]}}`
	rec := e.doH(http.MethodPut, "/admin/v1/tenant-config", uuid.NewString(), body,
		map[string]string{"X-Request-ID": corr})
	if rec.Code != http.StatusOK {
		t.Fatalf("put status=%d body=%s", rec.Code, rec.Body.String())
	}
	var out struct {
		Version int64 `json:"version"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || out.Version != 1 {
		t.Fatalf("put response: v=%d err=%v body=%s", out.Version, err, rec.Body.String())
	}

	for _, tc := range []struct {
		table string
		want  int
	}{
		{"directory.tenant_config", 1}, {"directory.tenant_config_history", 1},
		{"directory.outbox", 1}, {"audit.audit_log", 1},
	} {
		if n := e.countAll(t, tc.table); n != tc.want {
			t.Errorf("%s rows=%d, want %d", tc.table, n, tc.want)
		}
	}

	// outbox and audit share the event id, and the audit row carries the corr id.
	var outboxID, auditID, auditCorr, subject string
	if err := e.owner.QueryRow(context.Background(),
		`SELECT event_id::text, subject, corr_id FROM directory.outbox WHERE tenant_id=$1`, e.tid).
		Scan(&outboxID, &subject, &auditCorr); err != nil {
		t.Fatalf("read outbox: %v", err)
	}
	if subject != cfgSubject {
		t.Errorf("outbox subject=%q, want %q", subject, cfgSubject)
	}
	if err := e.owner.QueryRow(context.Background(),
		`SELECT id::text FROM audit.audit_log WHERE tenant_id=$1`, e.tid).Scan(&auditID); err != nil {
		t.Fatalf("read audit: %v", err)
	}
	if outboxID != auditID {
		t.Errorf("outbox event_id=%s != audit id=%s (must share one event_id)", outboxID, auditID)
	}
	if auditCorr != corr {
		t.Errorf("corr_id=%q, want %q", auditCorr, corr)
	}
}

// §5.7 (#14) — a repeated identical write is a no-op at the HTTP layer: same
// version, no extra history/outbox/audit rows.
func TestTenantConfigNoOpWriteHTTP(t *testing.T) {
	e, _ := newConfigEnv(t)
	body := `{"profile":"default","capabilities":{},"policies":{"authn.token.access_token_format":["opaque"]}}`
	for i := 0; i < 2; i++ {
		rec := e.do(http.MethodPut, "/admin/v1/tenant-config", uuid.NewString(), body)
		if rec.Code != http.StatusOK {
			t.Fatalf("put %d status=%d body=%s", i, rec.Code, rec.Body.String())
		}
		var out struct {
			Version int64 `json:"version"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || out.Version != 1 {
			t.Fatalf("put %d: v=%d err=%v (want 1)", i, out.Version, err)
		}
	}
	for _, tc := range []struct {
		table string
		want  int
	}{
		{"directory.tenant_config", 1}, {"directory.tenant_config_history", 1},
		{"directory.outbox", 1}, {"audit.audit_log", 1},
	} {
		if n := e.countAll(t, tc.table); n != tc.want {
			t.Errorf("%s rows=%d, want %d (no-op must not churn)", tc.table, n, tc.want)
		}
	}
}

// §9 #10 — a tenant on fips-140-3 cannot select a non-approved algorithm: the
// registry profile bound rejects the write before anything is persisted.
func TestTenantConfigProfileBoundRejects(t *testing.T) {
	e, _ := newConfigEnv(t)
	body := `{"profile":"fips-140-3","capabilities":{},"policies":{"authn.token.jws_algs":["EdDSA"]}}`
	rec := e.do(http.MethodPut, "/admin/v1/tenant-config", uuid.NewString(), body)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status=%d, want 422; body=%s", rec.Code, rec.Body.String())
	}
	for _, table := range []string{"directory.tenant_config", "directory.tenant_config_history", "directory.outbox", "audit.audit_log"} {
		if n := e.countAll(t, table); n != 0 {
			t.Errorf("rejected write left %s rows=%d, want 0", table, n)
		}
	}
}

// §5.9 — a write that adds an unknown policy/capability key fails closed (422)
// and persists nothing.
func TestTenantConfigWriteRejectsUnknownKeys(t *testing.T) {
	e, _ := newConfigEnv(t)
	for _, body := range []string{
		`{"profile":"default","capabilities":{},"policies":{"authn.token.nope":"jws"}}`,
		`{"profile":"default","capabilities":{"nope":true},"policies":{}}`,
	} {
		rec := e.do(http.MethodPut, "/admin/v1/tenant-config", uuid.NewString(), body)
		if rec.Code != http.StatusUnprocessableEntity {
			t.Errorf("status=%d, want 422; body=%s", rec.Code, rec.Body.String())
		}
	}
	for _, table := range []string{"directory.tenant_config", "directory.tenant_config_history", "directory.outbox", "audit.audit_log"} {
		if n := e.countAll(t, table); n != 0 {
			t.Errorf("rejected write left %s rows=%d, want 0", table, n)
		}
	}
}

// §9 #12 — the export endpoint returns config + append-only history.
func TestTenantConfigExportEndpoint(t *testing.T) {
	e, _ := newConfigEnv(t)
	for _, v := range []string{`["opaque"]`, `["jwt"]`} {
		body := `{"profile":"default","capabilities":{},"policies":{"authn.token.access_token_format":` + v + `}}`
		rec := e.do(http.MethodPut, "/admin/v1/tenant-config", uuid.NewString(), body)
		if rec.Code != http.StatusOK {
			t.Fatalf("put status=%d body=%s", rec.Code, rec.Body.String())
		}
	}
	rec := e.do(http.MethodGet, "/admin/v1/tenant-config/export", "", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("export status=%d body=%s", rec.Code, rec.Body.String())
	}
	var out struct {
		Config  map[string]any   `json:"config"`
		History []map[string]any `json:"history"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("unmarshal export: %v", err)
	}
	if len(out.History) != 2 {
		t.Fatalf("export history=%d, want 2", len(out.History))
	}
	if out.Config["version"].(float64) != 2 {
		t.Fatalf("export config version=%v, want 2", out.Config["version"])
	}
}

// 018 §9 #6 — the post-commit hook fires exactly on a state-changing config
// write and never on a no-op replay (the cache-invalidation contract, §5.6).
func TestTenantConfigWriteFiresOnConfigChange(t *testing.T) {
	var mu sync.Mutex
	var got []string
	e, _ := newConfigEnvHook(t, func(_ context.Context, tenantID string) {
		mu.Lock()
		got = append(got, tenantID)
		mu.Unlock()
	})
	body := `{"profile":"default","capabilities":{},"policies":{"authn.token.access_token_format":["opaque"]}}`
	for i := 0; i < 2; i++ {
		rec := e.do(http.MethodPut, "/admin/v1/tenant-config", uuid.NewString(), body)
		if rec.Code != http.StatusOK {
			t.Fatalf("put %d status=%d body=%s", i, rec.Code, rec.Body.String())
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if len(got) != 1 {
		t.Fatalf("hook fired %d times, want 1 (once per changed write; no-op must not fire)", len(got))
	}
	if got[0] != e.tid {
		t.Errorf("hook tenant_id=%q, want %q", got[0], e.tid)
	}
}
