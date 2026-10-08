//go:build integration

package directory

import (
	"context"
	"testing"

	"github.com/VinodAtwal/Asmita/libs/ids"
	"github.com/VinodAtwal/Asmita/libs/tenancy"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// M1.2 acceptance (009 APPROVED): the three business tables isolate under
// tenant_app and seed under system_batch, with the schema-conformance
// assertions of 009 §7.3. Runs after `make migrate schema=directory up`
// (make test-integration). The up/down/up replay on the real directory
// migration lives in cmd/asmita/internal/migrate (mirrors
// TestMigrateUpDownUp) — this module cannot import that internal package.
//
// The tenant_id business column carries the SAME value as the tenants root id
// (tA/tB): TenantCtx SET LOCALs app.tenant_id = tA, so RLS matches precisely.
// Every subtest runs in its own tenant tx (a failed statement aborts the tx).

func TestDirectoryDataModelSchemaConformance(t *testing.T) {
	ctx := context.Background()
	sys, err := tenancy.NewSystemPool(ctx, testDSN(t))
	if err != nil {
		t.Fatalf("system pool: %v", err)
	}
	defer sys.Close()
	user, err := tenancy.NewTenantPool(ctx, testDSN(t))
	if err != nil {
		t.Fatalf("tenant pool: %v", err)
	}
	defer user.Close()

	tA, _ := ids.New()
	tB, _ := ids.New()
	t.Cleanup(func() {
		_, _ = sys.Exec(ctx,
			"DELETE FROM directory.memberships WHERE tenant_id IN ($1,$2)", tA, tB)
		_, _ = sys.Exec(ctx,
			"DELETE FROM directory.groups WHERE tenant_id IN ($1,$2)", tA, tB)
		_, _ = sys.Exec(ctx,
			"DELETE FROM directory.users WHERE tenant_id IN ($1,$2)", tA, tB)
		_, _ = sys.Exec(ctx, "DELETE FROM directory.tenants WHERE id::text = ANY($1)", []string{tA, tB})
	})
	seed(t, sys, tA, seedName("alpha", tA), "eu")
	seed(t, sys, tB, seedName("beta", tB), "us")

	// (2) isolation + WITH CHECK: tenant A can write its own rows and is
	// rejected when it tries to write a tenant-B-scoped row.
	t.Run("with-check-rejects-cross-tenant-write", func(t *testing.T) {
		txA := beginTenant(t, user, tA, "eu")
		if _, err := txA.Exec(ctx,
			"INSERT INTO directory.users (id, tenant_id, region, email, name) VALUES ($1,$2,$3,$4,$5)",
			idsMust(t), tA, "eu", "a@asmita.test", "Alice"); err != nil {
			t.Fatalf("tenant A insert user: %v", err)
		}
		if _, err := txA.Exec(ctx,
			"INSERT INTO directory.users (id, tenant_id, region, email, name) VALUES ($1,$2,$3,$4,$5)",
			idsMust(t), tB, "us", "b@asmita.test", "B From A"); err == nil {
			t.Fatal("tenant A WROTE a tenant-B row: WITH CHECK must reject")
		}
	})

	// (3) status CHECK rejects illegal values on every table. Each assertion
	// runs in its own tx: a failed statement aborts the tx.
	t.Run("status-check-rejects-illegal-values", func(t *testing.T) {
		paths := []struct {
			name string
			sql  string
			args []any
		}{
			{"users", "INSERT INTO directory.users (id, tenant_id, region, email, name, status) VALUES ($1,$2,$3,$4,$5,$6)",
				[]any{idsMust(t), tA, "eu", "x@asmita.test", "X", "weird"}},
			{"groups", "INSERT INTO directory.groups (id, tenant_id, region, name, status) VALUES ($1,$2,$3,$4,$5)",
				[]any{idsMust(t), tA, "eu", "eng", "weird"}},
			{"memberships", "INSERT INTO directory.memberships (id, tenant_id, region, user_id, group_id, status) VALUES ($1,$2,$3,$4,$5,$6)",
				[]any{idsMust(t), tA, "eu", idsMust(t), idsMust(t), "weird"}},
		}
		for _, p := range paths {
			txA := beginTenant(t, user, tA, "eu")
			if _, err := txA.Exec(ctx, p.sql, p.args...); err == nil {
				t.Errorf("%s.status accepted an illegal value", p.name)
			}
		}
	})

	// (4) email: NO DB unique index (decision A — code-enforced at M1.5), so
	// duplicate emails insert fine at SQL level.
	t.Run("email-has-no-db-uniqueness", func(t *testing.T) {
		txA := beginTenant(t, user, tA, "eu")
		var nIdx int
		if err := txA.QueryRow(ctx,
			`SELECT count(*) FROM pg_indexes
			 WHERE schemaname = current_schema() AND tablename = 'users'
			   AND indexdef ILIKE '%email%'`).Scan(&nIdx); err != nil {
			t.Fatalf("count email indexes: %v", err)
		}
		if nIdx != 0 {
			t.Fatalf("decision A: users(email) must have NO DB index, found %d", nIdx)
		}
		if _, err := txA.Exec(ctx,
			"INSERT INTO directory.users (id, tenant_id, region, email, name) VALUES ($1,$2,$3,$4,$5)",
			idsMust(t), tA, "eu", "dup@asmita.test", "Dup1"); err != nil {
			t.Fatalf("insert dup#1: %v", err)
		}
		if _, err := txA.Exec(ctx,
			"INSERT INTO directory.users (id, tenant_id, region, email, name) VALUES ($1,$2,$3,$4,$5)",
			idsMust(t), tA, "eu", "dup@asmita.test", "Dup2"); err != nil {
			t.Fatalf("insert dup#2 must succeed at SQL level (code-enforced rule): %v", err)
		}
	})

	// (5) memberships: duplicate ACTIVE pair rejected; revoke (UPDATE) then
	// re-join (fresh INSERT) succeeds — decision C1.
	t.Run("membership-revoke-and-rejoin", func(t *testing.T) {
		// setup returns a fresh tx with one user + group and a committed
		// membership pair, so revocation/rejoin runs on a live tx.
		fresh := func() pgx.Tx {
			tx := beginTenant(t, user, tA, "eu")
			uID, gID := idsMust(t), idsMust(t)
			if _, err := tx.Exec(ctx,
				"INSERT INTO directory.users (id, tenant_id, region, email, name) VALUES ($1,$2,$3,$4,$5)",
				uID, tA, "eu", "member@asmita.test", "Member"); err != nil {
				t.Fatalf("insert member user: %v", err)
			}
			if _, err := tx.Exec(ctx,
				"INSERT INTO directory.groups (id, tenant_id, region, name) VALUES ($1,$2,$3,$4)",
				gID, tA, "eu", "staff"); err != nil {
				t.Fatalf("insert group: %v", err)
			}
			if _, err := tx.Exec(ctx,
				"INSERT INTO directory.memberships (id, tenant_id, region, user_id, group_id) VALUES ($1,$2,$3,$4,$5)",
				idsMust(t), tA, "eu", uID, gID); err != nil {
				t.Fatalf("insert membership: %v", err)
			}
			return tx
		}

		txA := fresh()
		if _, err := txA.Exec(ctx,
			"INSERT INTO directory.memberships (id, tenant_id, region, user_id, group_id) VALUES ($1,$2,$3,$4,$5)",
			idsMust(t), tA, "eu", idsMust(t), idsMust(t)); err == nil {
			t.Fatal("duplicate ACTIVE membership accepted (partial unique must reject)")
		}

		txB := fresh()
		uID, gID := idsMust(t), idsMust(t)
		if _, err := txB.Exec(ctx,
			"INSERT INTO directory.users (id, tenant_id, region, email, name) VALUES ($1,$2,$3,$4,$5)",
			uID, tA, "eu", "rejoin@asmita.test", "Rejoin"); err != nil {
			t.Fatalf("insert member user: %v", err)
		}
		if _, err := txB.Exec(ctx,
			"INSERT INTO directory.groups (id, tenant_id, region, name) VALUES ($1,$2,$3,$4)",
			gID, tA, "eu", "staff2"); err != nil {
			t.Fatalf("insert group: %v", err)
		}
		m1, m2 := idsMust(t), idsMust(t)
		if _, err := txB.Exec(ctx,
			"INSERT INTO directory.memberships (id, tenant_id, region, user_id, group_id) VALUES ($1,$2,$3,$4,$5)",
			m1, tA, "eu", uID, gID); err != nil {
			t.Fatalf("insert membership: %v", err)
		}
		if _, err := txB.Exec(ctx,
			"UPDATE directory.memberships SET status='revoked' WHERE user_id=$1 AND group_id=$2 AND status='active'",
			uID, gID); err != nil {
			t.Fatalf("revoke UPDATE: %v", err)
		}
		if _, err := txB.Exec(ctx,
			"INSERT INTO directory.memberships (id, tenant_id, region, user_id, group_id) VALUES ($1,$2,$3,$4,$5)",
			m2, tA, "eu", uID, gID); err != nil {
			t.Fatalf("re-join INSERT after revoke: %v", err)
		}
	})

	// (1) isolation sameness: tenant B cannot read tenant A's rows.
	t.Run("isolation-sameness", func(t *testing.T) {
		txA := beginTenant(t, user, tA, "eu")
		if _, err := txA.Exec(ctx,
			"INSERT INTO directory.users (id, tenant_id, region, email, name) VALUES ($1,$2,$3,$4,$5)",
			idsMust(t), tA, "eu", "a@asmita.test", "Alice"); err != nil {
			t.Fatalf("tenant A insert user: %v", err)
		}
		txB := beginTenant(t, user, tB, "us")
		var bSeesA int
		if err := txB.QueryRow(ctx,
			"SELECT count(*) FROM directory.users WHERE tenant_id = $1", tA).Scan(&bSeesA); err != nil {
			t.Fatalf("tenant B scan for A: %v", err)
		}
		if bSeesA != 0 {
			t.Fatalf("tenant B read %d tenant-A rows, want 0 (isolation sameness)", bSeesA)
		}
	})

	// (6) system_batch seeds all three tables cross-tenant (BYPASSRLS) and
	// references parents inside the same tenant.
	t.Run("system-batch-seeds-cross-tenant", func(t *testing.T) {
		sysUserB, _ := ids.New()
		sysGroupB, _ := ids.New()
		for _, tid := range []string{tA, tB} {
			if _, err := sys.Exec(ctx,
				"INSERT INTO directory.users (id, tenant_id, region, email, name) VALUES ($1,$2,$3,$4,$5)",
				idsMust(t), tid, "eu", "seed@asmita.test", "Seed"); err != nil {
				t.Fatalf("system_batch seed user in %s: %v", tid, err)
			}
		}
		if _, err := sys.Exec(ctx,
			"INSERT INTO directory.users (id, tenant_id, region, email, name) VALUES ($1,$2,$3,$4,$5)",
			sysUserB, tB, "us", "batch-user@asmita.test", "BatchUser"); err != nil {
			t.Fatalf("system_batch seed batch user: %v", err)
		}
		if _, err := sys.Exec(ctx,
			"INSERT INTO directory.groups (id, tenant_id, region, name) VALUES ($1,$2,$3,$4)",
			sysGroupB, tB, "us", "batch-group"); err != nil {
			t.Fatalf("system_batch seed group: %v", err)
		}
		if _, err := sys.Exec(ctx,
			"INSERT INTO directory.memberships (id, tenant_id, region, user_id, group_id) VALUES ($1,$2,$3,$4,$5)",
			idsMust(t), tB, "us", sysUserB, sysGroupB); err != nil {
			t.Fatalf("system_batch seed membership: %v", err)
		}
		var bUsers int
		if err := sys.QueryRow(ctx,
			"SELECT count(*) FROM directory.users WHERE tenant_id = $1", tB).Scan(&bUsers); err != nil {
			t.Fatalf("system_batch count: %v", err)
		}
		if bUsers != 2 {
			t.Fatalf("system_batch sees %d tenant-B users, want 2", bUsers)
		}
	})

	// (7) grant matrix: tenant_app has the write set; system_batch has ALL
	// (checked per-privilege: has_table_privilege rejects 'ALL').
	t.Run("grant-matrix", func(t *testing.T) {
		allPrivs := []string{"SELECT", "INSERT", "UPDATE", "DELETE", "TRUNCATE", "REFERENCES", "TRIGGER"}
		for _, tbl := range []string{"users", "groups", "memberships"} {
			for _, priv := range []string{"SELECT", "INSERT", "UPDATE", "DELETE"} {
				var ok bool
				if err := sys.QueryRow(ctx,
					"SELECT has_table_privilege('tenant_app', 'directory."+tbl+"', $1)", priv).Scan(&ok); err != nil {
					t.Fatalf("grant check tenant_app %s %s: %v", tbl, priv, err)
				}
				if !ok {
					t.Errorf("tenant_app missing %s on directory.%s", priv, tbl)
				}
			}
			for _, priv := range allPrivs {
				var ok bool
				if err := sys.QueryRow(ctx,
					"SELECT has_table_privilege('system_batch', 'directory."+tbl+"', $1)", priv).Scan(&ok); err != nil {
					t.Fatalf("grant check system_batch %s %s: %v", tbl, priv, err)
				}
				if !ok {
					t.Errorf("system_batch missing %s on directory.%s", priv, tbl)
				}
			}
		}
	})
}

// beginTenant opens a tenant tx that rolls back at test end.
func beginTenant(t *testing.T, pool *pgxpool.Pool, id, region string) pgx.Tx {
	t.Helper()
	tx, err := tenancy.Begin(context.Background(), pool, tenancy.Tenant{ID: id, Region: region})
	if err != nil {
		t.Fatalf("Begin: %v", err)
	}
	t.Cleanup(func() { _ = tx.Rollback(context.Background()) })
	return tx
}

// idsMust mints a UUIDv7 or aborts the test.
func idsMust(t *testing.T) string {
	t.Helper()
	id, err := ids.New()
	if err != nil {
		t.Fatalf("ids.New: %v", err)
	}
	return id
}
