//go:build integration

package attributeschemastore

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/VinodAtwal/Asmita/libs/ids"
	"github.com/VinodAtwal/Asmita/libs/tenancy"
	"github.com/VinodAtwal/Asmita/modules/directory/internal/attributeschema"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// storeDSN mirrors the root module's testDSN: skip cleanly when DATABASE_URL is
// unset so `make check` stays hermetic.
func storeDSN(t *testing.T) string {
	t.Helper()
	if os.Getenv("DATABASE_URL") == "" && os.Getenv("CI") == "" {
		t.Skip("DATABASE_URL unset; skipping integration test")
	}
	if d := os.Getenv("DATABASE_URL"); d != "" {
		return d
	}
	return "postgres://asmita:asmita@localhost:5432/asmita?sslmode=disable"
}

func seedTenant(t *testing.T, pool *pgxpool.Pool, id, name, region string) {
	t.Helper()
	if _, err := pool.Exec(context.Background(),
		"INSERT INTO directory.tenants (id, name, region, slug) VALUES ($1,$2,$3,$4)",
		id, name, region, "t-"+strings.ReplaceAll(id, "-", "")); err != nil {
		t.Fatalf("seed tenant %s: %v", name, err)
	}
}

func seedName2(kind, id string) string {
	hex := strings.ReplaceAll(id, "-", "")
	return fmt.Sprintf("%s-%s", kind, hex[len(hex)-16:])
}

func mustID(t *testing.T) string {
	t.Helper()
	id, err := ids.New()
	if err != nil {
		t.Fatalf("ids.New: %v", err)
	}
	return id
}

const (
	specV1 = `{"attributes":[
		{"name":"alias","bag":"user_metadata","kind":"string","writable_by":"self","rules":{"max_length":64,"pattern":"^[a-z0-9_-]+$"}},
		{"name":"employee_id","bag":"app_metadata","kind":"string","required":true,"writable_by":"admin","rules":{"max_length":32}}
	]}`
	specV2 = `{"attributes":[
		{"name":"alias","bag":"user_metadata","kind":"string","writable_by":"self","rules":{"max_length":128,"pattern":"^[a-z0-9_-]+$"}},
		{"name":"employee_id","bag":"app_metadata","kind":"string","required":true,"writable_by":"admin","rules":{"max_length":32}}
	]}`
)

func TestStoreAttributeSchema(t *testing.T) {
	ctx := context.Background()
	sys, err := tenancy.NewSystemPool(ctx, storeDSN(t))
	if err != nil {
		t.Fatalf("system pool: %v", err)
	}
	defer sys.Close()
	user, err := tenancy.NewTenantPool(ctx, storeDSN(t))
	if err != nil {
		t.Fatalf("tenant pool: %v", err)
	}
	defer user.Close()

	store := New(user)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))

	tA, tB, tC := mustID(t), mustID(t), mustID(t)
	t.Cleanup(func() {
		_, _ = sys.Exec(ctx, "DELETE FROM directory.schema_config WHERE tenant_id IN ($1,$2,$3)", tA, tB, tC)
		_, _ = sys.Exec(ctx, "DELETE FROM directory.schema_versions WHERE tenant_id IN ($1,$2,$3)", tA, tB, tC)
		_, _ = sys.Exec(ctx, "DELETE FROM directory.tenants WHERE id::text = ANY($1)", []string{tA, tB, tC})
	})
	seedTenant(t, sys, tA, seedName2("alpha", tA), "eu")
	seedTenant(t, sys, tB, seedName2("beta", tB), "us")
	// tC: fresh tenant for the concurrency subtest (deterministic versions 1,2).
	seedTenant(t, sys, tC, seedName2("gamma", tC), "eu")

	// (1) publish → flush → flip → list, version ordering, ids returned.
	t.Run("publish-flip-list", func(t *testing.T) {
		v1, err := store.PublishVersion(ctx, tA, "eu", []byte(specV1), log)
		if err != nil {
			t.Fatalf("publish v1: %v", err)
		}
		if v1 == uuid.Nil {
			t.Fatal("publish returned zero version id")
		}
		active, err := store.GetActive(ctx, tA)
		if err != nil {
			t.Fatalf("get active: %v", err)
		}
		if active == nil || active.Version != 1 || active.ID != v1 {
			t.Fatalf("active = %+v, want version 1 id %s", active, v1)
		}
		if err := attributeschema.VerifyIntegrity(active.Spec, active.SpecHash); err != nil {
			t.Fatalf("published v1 fails spec integrity: %v", err)
		}
		_, recompiledHash, cerr := attributeschema.Compile(active.Spec, log)
		if cerr != nil {
			t.Fatalf("recompile active spec: %v", cerr)
		}
		if err := attributeschema.CheckCompiledHash(recompiledHash, active.CompiledHash); err != nil {
			t.Fatalf("published v1 fails compiled hash check: %v", err)
		}

		v2, err := store.PublishVersion(ctx, tA, "eu", []byte(specV2), log)
		if err != nil {
			t.Fatalf("publish v2: %v", err)
		}
		active, err = store.GetActive(ctx, tA)
		if err != nil {
			t.Fatalf("get active after flip: %v", err)
		}
		if active == nil || active.Version != 2 || active.ID != v2 {
			t.Fatalf("active = %+v, want version 2 id %s", active, v2)
		}

		versions, err := store.ListVersions(ctx, tA)
		if err != nil {
			t.Fatalf("list: %v", err)
		}
		if len(versions) != 2 {
			t.Fatalf("versions = %d, want 2 (append-only: v1 must still be listed)", len(versions))
		}
		if versions[0].Version != 1 || versions[1].Version != 2 {
			t.Errorf("versions not ascending: %d, %d", versions[0].Version, versions[1].Version)
		}
		if versions[1].CompiledHash == versions[0].CompiledHash {
			t.Error("semantically different versions must carry different compiled_hash")
		}
	})

	// (2) isolation sameness: tenant B sees nothing of A's schema.
	t.Run("isolation", func(t *testing.T) {
		active, err := store.GetActive(ctx, tB)
		if err != nil {
			t.Fatalf("get active for B: %v", err)
		}
		if active != nil {
			t.Fatalf("tenant B saw tenant A's active schema (deny-closed bootstrap broken)")
		}
		versions, err := store.ListVersions(ctx, tB)
		if err != nil {
			t.Fatalf("list for B: %v", err)
		}
		if len(versions) != 0 {
			t.Fatalf("tenant B listed %d tenant-A versions, want 0", len(versions))
		}
	})

	// (3) concurrent publishes serialize (F14 row lock + UNIQUE backstop + retry).
	t.Run("concurrent-publish", func(t *testing.T) {
		var wg sync.WaitGroup
		idsOut := make([]uuid.UUID, 2)
		errs := make([]error, 2)
		for i := 0; i < 2; i++ {
			wg.Add(1)
			go func(i int) {
				defer wg.Done()
				spec := specV1
				if i == 1 {
					spec = specV2
				}
				idsOut[i], errs[i] = store.PublishVersion(ctx, tC, "eu", []byte(spec), log)
			}(i)
		}
		wg.Wait()
		for i := 0; i < 2; i++ {
			if errs[i] != nil {
				// 23505 conflicts retry once internally; any surviving error is a
				// concurrency-safety failure.
				t.Fatalf("publish %d: %v", i, errs[i])
			}
		}
		versions, err := store.ListVersions(ctx, tC)
		if err != nil {
			t.Fatalf("list C: %v", err)
		}
		if len(versions) != 2 {
			t.Fatalf("concurrent publishes produced %d versions, want exactly 2 (1,2)", len(versions))
		}
		if versions[0].Version != 1 || versions[1].Version != 2 || versions[0].ID == versions[1].ID {
			t.Errorf("version numbering broken: %+v", versions)
		}
	})

	// (4) compile-or-fail: nothing hits the DB when the spec is invalid.
	t.Run("compile-or-fail", func(t *testing.T) {
		before, err := store.ListVersions(ctx, tA)
		if err != nil {
			t.Fatal(err)
		}
		badSpec := `{"attributes":[{"name":"a","bag":"app_metadata","kind":"datetime","writable_by":"admin"}]}`
		if _, err := store.PublishVersion(ctx, tA, "eu", []byte(badSpec), log); err == nil {
			t.Fatal("invalid kind must fail publish")
		}
		selfInApp := `{"attributes":[{"name":"a","bag":"app_metadata","kind":"string","writable_by":"self"}]}`
		if _, err := store.PublishVersion(ctx, tA, "eu", []byte(selfInApp), log); err == nil {
			t.Fatal("trust-split violation must fail publish")
		}
		after, err := store.ListVersions(ctx, tA)
		if err != nil {
			t.Fatal(err)
		}
		if len(after) != len(before) {
			t.Fatalf("compile-or-fail violated: versions grew %d→%d on invalid specs", len(before), len(after))
		}
	})

	// (5) immutability via grants: no tenant_app UPDATE/DELETE on versions.
	t.Run("immutability-grant-split", func(t *testing.T) {
		check := func(role, table, priv string, want bool) {
			t.Helper()
			var ok bool
			if err := sys.QueryRow(ctx,
				"SELECT has_table_privilege($1, 'directory."+table+"', $2)", role, priv).Scan(&ok); err != nil {
				t.Fatalf("privilege check %s %s %s: %v", role, table, priv, err)
			}
			if ok != want {
				t.Errorf("%s %s on directory.%s = %v, want %v", role, priv, table, ok, want)
			}
		}
		for _, priv := range []string{"SELECT", "INSERT"} {
			check("tenant_app", "schema_versions", priv, true)
		}
		for _, priv := range []string{"UPDATE", "DELETE"} {
			check("tenant_app", "schema_versions", priv, false)
		}
		for _, priv := range []string{"SELECT", "INSERT", "UPDATE"} {
			check("tenant_app", "schema_config", priv, true)
		}
		check("tenant_app", "schema_config", "DELETE", false)
		for _, priv := range []string{"SELECT", "INSERT", "UPDATE", "DELETE", "TRUNCATE", "REFERENCES", "TRIGGER"} {
			for _, table := range []string{"schema_versions", "schema_config"} {
				check("system_batch", table, priv, true)
			}
		}

		tx, err := user.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = tx.Rollback(ctx) })
		if _, err := tx.Exec(ctx, "SELECT set_config('app.tenant_id', $1, true)", tA); err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(ctx,
			"UPDATE directory.schema_versions SET spec_hash = 'hacked' WHERE tenant_id = $1", tA); err == nil {
			t.Fatal("tenant_app UPDATE on schema_versions must be denied by the grant split")
		}
	})

	// (6) spec_hash integrity: a tampered stored spec no longer verifies.
	t.Run("spec-hash-integrity", func(t *testing.T) {
		stored, err := store.GetActive(ctx, tA)
		if err != nil {
			t.Fatal(err)
		}
		// jsonb readback is normalized (sorted keys, ": " separators), so the
		// tamper must match that output form.
		tampered := strings.Replace(string(stored.Spec), `"name": "alias"`, `"name": "hacked"`, 1)
		if tampered == string(stored.Spec) {
			t.Fatal("test bug: tamper replacement did not match jsonb readback form")
		}
		if _, err := sys.Exec(ctx,
			"UPDATE directory.schema_versions SET spec = $2::jsonb WHERE id = $1", stored.ID, tampered); err != nil {
			t.Fatalf("system_batch tamper: %v", err)
		}
		if err := attributeschema.VerifyIntegrity([]byte(tampered), stored.SpecHash); !errors.Is(err, attributeschema.ErrStaleSpec) {
			t.Fatalf("tampered spec must fail integrity with ErrStaleSpec, got %v", err)
		}
		// An intact spec with a corrupt stored hash must also fail (deny-closed).
		if err := attributeschema.VerifyIntegrity(stored.Spec, strings.Repeat("0", 64)); !errors.Is(err, attributeschema.ErrStaleSpec) {
			t.Fatalf("corrupt stored hash must fail integrity, got %v", err)
		}
	})

	// (7) compiled_hash drift: validator must refuse validation (deny-closed).
	t.Run("compiled-drift", func(t *testing.T) {
		stored, err := store.GetActive(ctx, tA)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := sys.Exec(ctx,
			"UPDATE directory.schema_versions SET compiled_hash = 'deadbeef' WHERE id = $1", stored.ID); err != nil {
			t.Fatalf("system_batch drift write: %v", err)
		}
		row, err := store.GetActive(ctx, tA)
		if err != nil {
			t.Fatal(err)
		}
		if row.CompiledHash != "deadbeef" {
			t.Fatalf("drift not persisted: %s", row.CompiledHash)
		}
		_, remixed, cerr := attributeschema.Compile(row.Spec, log)
		if cerr != nil {
			t.Fatal(cerr)
		}
		if err := attributeschema.CheckCompiledHash(remixed, row.CompiledHash); !errors.Is(err, attributeschema.ErrCompileDrift) {
			t.Fatalf("drifted compiled_hash must block with ErrCompileDrift, got %v", err)
		}
	})
}
