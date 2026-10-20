//go:build integration

package directory

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/VinodAtwal/Asmita/libs/tenancy"
	"github.com/VinodAtwal/Asmita/modules/directory/internal/tenantconfigstore"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// D017 §9 integration coverage that stays inside the directory module (no
// cross-module imports): RLS isolation (#8), atomic write grouping + rollback
// (#9), concurrent serialisation (#9b), and the ConfigExport shape (#12). The
// HTTP four-row write (config+history+outbox+audit) lives in cmd/asmita where
// only the composition root may import both modules.

const cfgRegion = "r1"

func newConfigTenant(t *testing.T, sys *pgxpool.Pool) string {
	t.Helper()
	id := uuid.NewString()
	slug := "t-" + strings.ReplaceAll(id, "-", "")
	if _, err := sys.Exec(context.Background(),
		`INSERT INTO directory.tenants (id,name,region,slug) VALUES ($1,$2,$3,$4)`,
		id, "cfg-"+id[:8], cfgRegion, slug); err != nil {
		t.Fatalf("seed tenant: %v", err)
	}
	t.Cleanup(func() {
		ctx := context.Background()
		for _, q := range []string{
			`DELETE FROM directory.tenant_config_history WHERE tenant_id=$1`,
			`DELETE FROM directory.tenant_config WHERE tenant_id=$1`,
			`DELETE FROM directory.tenants WHERE id::text=$1`,
		} {
			_, _ = sys.Exec(ctx, q, id)
		}
	})
	return id
}

// writeConfig persists a config in its own tx under the tenant_app pool.
func writeConfig(t *testing.T, ctx context.Context, user *pgxpool.Pool, tenantID string, caps map[string]bool, pols map[string]json.RawMessage) int64 {
	t.Helper()
	tx, err := tenancy.Begin(ctx, user, tenancy.Tenant{ID: tenantID, Region: cfgRegion})
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	v, _, err := tenantconfigstore.New().Upsert(ctx, tx, tenantconfigstore.Write{
		TenantID: tenantID, Region: cfgRegion, Capabilities: caps, Policies: pols,
		Actor: "admin", CorrID: uuid.NewString(),
	})
	if err != nil {
		_ = tx.Rollback(ctx)
		t.Fatalf("upsert: %v", err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatalf("commit: %v", err)
	}
	return v
}

// §9 #8 — tenant A's config is invisible under tenant B's request path; history
// rows are tenant-scoped (RLS filters both tables).
func TestTenantConfigRLSIsolation(t *testing.T) {
	sys, user := newIsolationPools(t)
	ctx := context.Background()
	a := newConfigTenant(t, sys)
	b := newConfigTenant(t, sys)

	writeConfig(t, ctx, user, a, map[string]bool{"webauthn": true},
		map[string]json.RawMessage{"authn.token.id_token_format": json.RawMessage(`"jws"`)})

	reader := NewConfigReader(user)
	ca, err := reader.Effective(ctx, a)
	if err != nil {
		t.Fatalf("effective A: %v", err)
	}
	if ca.Version != 1 || !ca.Capabilities["webauthn"] {
		t.Fatalf("tenant A config = %+v, want version 1 + webauthn", ca)
	}

	cb, err := reader.Effective(ctx, b)
	if err != nil {
		t.Fatalf("effective B: %v", err)
	}
	if cb.Version != 0 {
		t.Fatalf("tenant B sees version=%d, want the default (0)", cb.Version)
	}
	if cb.Capabilities["webauthn"] {
		t.Fatal("tenant B leaked tenant A's capability")
	}
	// Raw history under B's tx must be empty too.
	tx, err := tenancy.Begin(ctx, user, tenancy.Tenant{ID: b, Region: cfgRegion})
	if err != nil {
		t.Fatalf("begin B: %v", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	rows, err := tenantconfigstore.New().History(ctx, tx, b)
	if err != nil {
		t.Fatalf("history B: %v", err)
	}
	if len(rows) != 0 {
		t.Fatalf("tenant B history rows = %d, want 0", len(rows))
	}
}

// §9 #9 — the config write and its history entry are one unit: rolling the tx
// back leaves neither. The second (committed) write appears in both tables.
func TestTenantConfigAtomicWriteRollback(t *testing.T) {
	sys, user := newIsolationPools(t)
	ctx := context.Background()
	tid := newConfigTenant(t, sys)
	store := tenantconfigstore.New()

	// Roll one back after both rows are written.
	tx, err := tenancy.Begin(ctx, user, tenancy.Tenant{ID: tid, Region: cfgRegion})
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	if _, _, err := store.Upsert(ctx, tx, tenantconfigstore.Write{
		TenantID: tid, Region: cfgRegion, Capabilities: map[string]bool{"webauthn": true},
		Actor: "admin", CorrID: uuid.NewString(),
	}); err != nil {
		t.Fatalf("upsert: %v", err)
	}
	if err := tx.Rollback(ctx); err != nil {
		t.Fatalf("rollback: %v", err)
	}

	assertRowCounts(t, sys, tid, 0, 0)

	// A committed write lands in both.
	if v := writeConfig(t, ctx, user, tid, map[string]bool{"webauthn": true}, nil); v != 1 {
		t.Fatalf("first committed version = %d, want 1", v)
	}
	assertRowCounts(t, sys, tid, 1, 1)
}

// §5.7 (#14) — a write whose validated state equals the current row is a no-op:
// no version bump, no history, and (at the HTTP layer) no outbox/audit churn.
func TestTenantConfigNoOpWrite(t *testing.T) {
	sys, user := newIsolationPools(t)
	ctx := context.Background()
	tid := newConfigTenant(t, sys)
	caps := map[string]bool{"webauthn": true}
	pols := map[string]json.RawMessage{"authn.token.id_token_format": json.RawMessage(`"jws"`)}

	if v := writeConfig(t, ctx, user, tid, caps, pols); v != 1 {
		t.Fatalf("first version = %d, want 1", v)
	}

	tx, err := tenancy.Begin(ctx, user, tenancy.Tenant{ID: tid, Region: cfgRegion})
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	v, changed, err := tenantconfigstore.New().Upsert(ctx, tx, tenantconfigstore.Write{
		TenantID: tid, Region: cfgRegion, Capabilities: caps, Policies: pols,
		Actor: "admin", CorrID: uuid.NewString(),
	})
	if err != nil {
		t.Fatalf("no-op upsert: %v", err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatalf("commit: %v", err)
	}
	if changed {
		t.Fatal("identical write reported changed=true, want false")
	}
	if v != 1 {
		t.Fatalf("no-op version = %d, want 1 (no bump)", v)
	}
	assertRowCounts(t, sys, tid, 1, 1)
}

// §9 #9b — two concurrent writers serialise on the row lock: version is
// strictly +1 per accepted write and the history PK never collides.
func TestTenantConfigConcurrentWrite(t *testing.T) {
	sys, user := newIsolationPools(t)
	ctx := context.Background()
	tid := newConfigTenant(t, sys)

	// Seed the row so both writers take the FOR UPDATE path.
	if v := writeConfig(t, ctx, user, tid, map[string]bool{"a": true}, nil); v != 1 {
		t.Fatalf("seed version = %d, want 1", v)
	}

	const writers = 4
	errs := make(chan error, writers)
	for i := 0; i < writers; i++ {
		go func(i int) {
			tx, err := tenancy.Begin(ctx, user, tenancy.Tenant{ID: tid, Region: cfgRegion})
			if err != nil {
				errs <- err
				return
			}
			// A distinct state per writer guarantees every write is effective
			// (a repeated state would be a no-op, D017 §5.7).
			caps := map[string]bool{"w" + string(rune('0'+i)): true}
			if _, _, err := tenantconfigstore.New().Upsert(ctx, tx, tenantconfigstore.Write{
				TenantID: tid, Region: cfgRegion, Capabilities: caps,
				Actor: "admin", CorrID: uuid.NewString(),
			}); err != nil {
				_ = tx.Rollback(ctx)
				errs <- err
				return
			}
			errs <- tx.Commit(ctx)
		}(i)
	}
	for i := 0; i < writers; i++ {
		if err := <-errs; err != nil {
			t.Fatalf("writer: %v", err)
		}
	}

	var version, history int
	if err := sys.QueryRow(ctx, `SELECT version FROM directory.tenant_config WHERE tenant_id=$1`, tid).Scan(&version); err != nil {
		t.Fatalf("version: %v", err)
	}
	if err := sys.QueryRow(ctx, `SELECT count(*) FROM directory.tenant_config_history WHERE tenant_id=$1`, tid).Scan(&history); err != nil {
		t.Fatalf("history: %v", err)
	}
	if version != 1+writers {
		t.Fatalf("final version = %d, want %d (strictly +1 per write)", version, 1+writers)
	}
	if history != 1+writers {
		t.Fatalf("history rows = %d, want %d (one per accepted write)", history, 1+writers)
	}
	// History versions must be a gap-free 1..N sequence (no PK collision, no lost write).
	var distinct int
	if err := sys.QueryRow(ctx, `SELECT count(DISTINCT version) FROM directory.tenant_config_history WHERE tenant_id=$1`, tid).Scan(&distinct); err != nil {
		t.Fatalf("distinct versions: %v", err)
	}
	if distinct != history {
		t.Fatalf("distinct history versions = %d, want %d", distinct, history)
	}
}

// §9 #12 — ConfigExport returns the config plus its append-only history shape.
func TestTenantConfigExportShape(t *testing.T) {
	sys, user := newIsolationPools(t)
	ctx := context.Background()
	tid := newConfigTenant(t, sys)

	writeConfig(t, ctx, user, tid, map[string]bool{"webauthn": true},
		map[string]json.RawMessage{"authn.token.access_token_format": json.RawMessage(`["jwt"]`)})
	writeConfig(t, ctx, user, tid, map[string]bool{"webauthn": false},
		map[string]json.RawMessage{"authn.token.access_token_format": json.RawMessage(`["opaque"]`)})

	exp, err := NewConfigReader(user).Export(ctx, tid)
	if err != nil {
		t.Fatalf("export: %v", err)
	}
	if exp.Config.Version != 2 || exp.Config.Capabilities["webauthn"] {
		t.Fatalf("export config = %+v, want version 2 + webauthn false", exp.Config)
	}
	if len(exp.History) != 2 {
		t.Fatalf("export history = %d entries, want 2", len(exp.History))
	}
	// Newest first.
	if exp.History[0].Version != 2 || exp.History[1].Version != 1 {
		t.Fatalf("history order = %d,%d want 2,1", exp.History[0].Version, exp.History[1].Version)
	}
	if exp.History[0].CorrID == "" {
		t.Fatal("history entry missing corr_id")
	}
}

func assertRowCounts(t *testing.T, sys *pgxpool.Pool, tid string, wantCfg, wantHist int) {
	t.Helper()
	ctx := context.Background()
	var cfg, hist int
	if err := sys.QueryRow(ctx, `SELECT count(*) FROM directory.tenant_config WHERE tenant_id=$1`, tid).Scan(&cfg); err != nil {
		t.Fatalf("count config: %v", err)
	}
	if err := sys.QueryRow(ctx, `SELECT count(*) FROM directory.tenant_config_history WHERE tenant_id=$1`, tid).Scan(&hist); err != nil {
		t.Fatalf("count history: %v", err)
	}
	if cfg != wantCfg || hist != wantHist {
		t.Fatalf("config rows=%d history rows=%d, want %d/%d", cfg, hist, wantCfg, wantHist)
	}
}
