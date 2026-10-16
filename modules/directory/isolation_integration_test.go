//go:build integration

package directory

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/VinodAtwal/Asmita/libs/tenancy"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// M1.6 acceptance (014 APPROVED): a catalog-driven isolation matrix + RLS-bypass
// suite. Proves two tenants are isolated on one deployment (reads filtered,
// writes rejected, bypass attempts denied) and that every FK is tenant-inclusive
// (migration 000007). Runs under `make test-integration`, which migrates the
// schema through 000008 and exports TENANT_DATABASE_URL (login tenant_login) /
// SYSTEM_DATABASE_URL (login system_login) so the denials are real, not vacuous;
// without those envs the request path falls back to DATABASE_URL and the bypass
// subtests skip (the superuser login makes them vacuous).

// tenantTables is the explicit list every tenant-scoped RLS table must match
// (both directions: a new table without a case here fails CI — 014 §3.4(a)).
var tenantTables = []string{
	"users", "groups", "memberships", "credentials", "identifiers",
	"schema_versions", "schema_config", "idempotency_keys", "outbox",
	"tenant_config", "tenant_config_history",
}

func tenantDSN(t *testing.T) string {
	t.Helper()
	if d := os.Getenv("TENANT_DATABASE_URL"); d != "" {
		return d
	}
	return testDSN(t)
}

func systemDSN(t *testing.T) string {
	t.Helper()
	if d := os.Getenv("SYSTEM_DATABASE_URL"); d != "" {
		return d
	}
	return testDSN(t)
}

// newIsolationPools opens the request-path (tenant_app) and system (system_batch)
// pools for the isolation suites.
func newIsolationPools(t *testing.T) (sys, user *pgxpool.Pool) {
	t.Helper()
	ctx := context.Background()
	sys, err := tenancy.NewSystemPool(ctx, systemDSN(t))
	if err != nil {
		t.Fatalf("system pool: %v", err)
	}
	t.Cleanup(sys.Close)
	user, err = tenancy.NewTenantPool(ctx, tenantDSN(t))
	if err != nil {
		t.Fatalf("tenant pool: %v", err)
	}
	t.Cleanup(user.Close)
	return sys, user
}

// requireNonSuperuserLogin skips the bypass suite when the request-path login is
// a superuser (DATABASE_URL fallback): SET ROLE system_batch would succeed and
// RESET ROLE would escape, so the denials would not be real (014 §0.6/§3.6).
func requireNonSuperuserLogin(t *testing.T, user *pgxpool.Pool) {
	t.Helper()
	ctx := context.Background()
	var login string
	if err := user.QueryRow(ctx, "SELECT session_user").Scan(&login); err != nil {
		t.Fatalf("session_user: %v", err)
	}
	var super bool
	if err := user.QueryRow(ctx, "SELECT rolsuper FROM pg_roles WHERE rolname = $1", login).Scan(&super); err != nil {
		t.Fatalf("rolsuper(%s): %v", login, err)
	}
	if super {
		t.Skip("TENANT_DATABASE_URL login is a superuser; bypass proofs need make test-integration (tenant_login)")
	}
}

// cleanupTenantRows removes every row the matrix/bypass suites seed for the
// given tenant ids (children first), so the suite re-runs cleanly.
func cleanupTenantRows(ctx context.Context, sys *pgxpool.Pool, ids ...string) {
	for _, q := range []string{
		`DELETE FROM directory.memberships      WHERE tenant_id = ANY($1)`,
		`DELETE FROM directory.identifiers      WHERE tenant_id = ANY($1)`,
		`DELETE FROM directory.credentials      WHERE tenant_id = ANY($1)`,
		`DELETE FROM directory.schema_config    WHERE tenant_id = ANY($1)`,
		`DELETE FROM directory.schema_versions  WHERE tenant_id = ANY($1)`,
		`DELETE FROM directory.groups           WHERE tenant_id = ANY($1)`,
		`DELETE FROM directory.users            WHERE tenant_id = ANY($1)`,
		`DELETE FROM directory.idempotency_keys WHERE tenant_id = ANY($1)`,
		`DELETE FROM directory.outbox           WHERE tenant_id = ANY($1)`,
		`DELETE FROM directory.tenants          WHERE id::text = ANY($1)`,
	} {
		_, _ = sys.Exec(ctx, q, ids)
	}
}

func sysExec(t *testing.T, sys *pgxpool.Pool, sql string, args ...any) {
	t.Helper()
	if _, err := sys.Exec(context.Background(), sql, args...); err != nil {
		t.Fatalf("sys exec %q: %v", sql, err)
	}
}

// oneTenantTx runs fn inside a fresh tenant_app tx scoped to tenantID (rolled
// back at the end); a failed statement aborts its tx, so each asserted op gets
// its own.
func oneTenantTx(t *testing.T, pool *pgxpool.Pool, tenantID string, fn func(ctx context.Context, tx pgx.Tx)) {
	t.Helper()
	ctx := context.Background()
	tx, err := tenancy.Begin(ctx, pool, tenancy.Tenant{ID: tenantID, Region: "eu"})
	if err != nil {
		t.Fatalf("Begin(%s): %v", tenantID, err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	fn(ctx, tx)
}

// assertPgErr asserts err is a *pgconn.PgError with the given SQLSTATE.
func assertPgErr(t *testing.T, err error, code, what string) {
	t.Helper()
	if err == nil {
		t.Fatalf("%s: expected SQLSTATE %s, got nil", what, code)
	}
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) {
		t.Fatalf("%s: expected PgError %s, got %v", what, code, err)
	}
	if pgErr.Code != code {
		t.Fatalf("%s: SQLSTATE=%s (%s), want %s", what, pgErr.Code, pgErr.Message, code)
	}
}

// --- Catalog guards (014 §4.1) ---------------------------------------------

func TestCatalogTenantTablesForcedRLS(t *testing.T) {
	sys, _ := newIsolationPools(t)
	ctx := context.Background()

	rows, err := sys.Query(ctx, `
		SELECT c.relname, c.relrowsecurity, c.relforcerowsecurity,
		       (SELECT count(*) FROM pg_policy p WHERE p.polrelid = c.oid)
		FROM pg_class c
		JOIN pg_namespace n ON n.oid = c.relnamespace
		WHERE n.nspname = 'directory' AND c.relkind = 'r'
		  AND EXISTS (SELECT 1 FROM pg_attribute a
		              WHERE a.attrelid = c.oid AND a.attname = 'tenant_id'
		                AND a.attnum > 0 AND NOT a.attisdropped)
		ORDER BY c.relname`)
	if err != nil {
		t.Fatalf("catalog query: %v", err)
	}
	defer rows.Close()

	got := map[string]bool{}
	for rows.Next() {
		var name string
		var rls, force bool
		var policies int
		if err := rows.Scan(&name, &rls, &force, &policies); err != nil {
			t.Fatalf("scan: %v", err)
		}
		got[name] = true
		if !rls || !force {
			t.Errorf("%s: rowsecurity=%v force=%v, want both true", name, rls, force)
		}
		if policies < 1 {
			t.Errorf("%s: %d policies, want >= 1", name, policies)
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("rows: %v", err)
	}

	// Both directions: DB table missing from the list, or list entry missing in DB.
	for _, name := range tenantTables {
		if !got[name] {
			t.Errorf("tenantTables lists %q but the DB has no such tenant_id table", name)
		}
	}
	want := map[string]bool{}
	for _, name := range tenantTables {
		want[name] = true
	}
	for name := range got {
		if !want[name] {
			t.Errorf("DB has tenant_id table %q missing from tenantTables (add a matrix case)", name)
		}
	}

	// Per-table policy name + predicate references current_setting.
	for _, name := range tenantTables {
		var polname, expr string
		if err := sys.QueryRow(ctx, `
			SELECT polname, pg_get_expr(polqual, polrelid)
			FROM pg_policy WHERE polrelid = $1::regclass`,
			"directory."+name).Scan(&polname, &expr); err != nil {
			t.Fatalf("%s: read policy: %v", name, err)
		}
		if polname != name+"_tenant" {
			t.Errorf("%s: policy name %q, want %q", name, polname, name+"_tenant")
		}
		if !contains(expr, "current_setting") {
			t.Errorf("%s: policy predicate %q does not reference current_setting", name, expr)
		}
	}
}

func TestCatalogTenantsRootRLS(t *testing.T) {
	sys, _ := newIsolationPools(t)
	ctx := context.Background()

	var rls, force bool
	if err := sys.QueryRow(ctx, `
		SELECT relrowsecurity, relforcerowsecurity FROM pg_class
		WHERE oid = 'directory.tenants'::regclass`).Scan(&rls, &force); err != nil {
		t.Fatalf("tenants rls: %v", err)
	}
	if !rls || !force {
		t.Errorf("directory.tenants rowsecurity=%v force=%v, want both true", rls, force)
	}

	policies := map[string]string{}
	rows, err := sys.Query(ctx, `
		SELECT polname, pg_get_expr(polqual, polrelid)
		FROM pg_policy WHERE polrelid = 'directory.tenants'::regclass`)
	if err != nil {
		t.Fatalf("tenants policies: %v", err)
	}
	defer rows.Close()
	for rows.Next() {
		var name, expr string
		if err := rows.Scan(&name, &expr); err != nil {
			t.Fatalf("scan tenants policy: %v", err)
		}
		policies[name] = expr
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("tenants policies: %v", err)
	}

	self, ok := policies["tenants_self"]
	if !ok {
		t.Errorf("tenants_self policy missing from directory.tenants (have %v)", keys(policies))
	} else if !contains(self, "current_setting") {
		t.Errorf("tenants_self predicate %q does not reference current_setting", self)
	}
	// 000009 adds a slug-lookup policy for the NOLOGIN tenant_lookup role.
	lookup, ok := policies["tenants_lookup"]
	if !ok {
		t.Errorf("tenants_lookup policy missing from directory.tenants (have %v)", keys(policies))
	} else if lookup != "true" {
		t.Errorf("tenants_lookup predicate %q, want true", lookup)
	}
}

func keys(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

func TestCatalogRoleMatrixAndWiring(t *testing.T) {
	sys, user := newIsolationPools(t)
	ctx := context.Background()

	type roleInfo struct {
		super, bypass bool
	}
	roles := map[string]roleInfo{}
	rows, err := sys.Query(ctx, `SELECT rolname, rolsuper, rolbypassrls FROM pg_roles WHERE rolname IN ('tenant_app','system_batch')`)
	if err != nil {
		t.Fatalf("roles query: %v", err)
	}
	for rows.Next() {
		var name string
		var r roleInfo
		if err := rows.Scan(&name, &r.super, &r.bypass); err != nil {
			rows.Close()
			t.Fatalf("scan role: %v", err)
		}
		roles[name] = r
	}
	rows.Close()

	if roles["tenant_app"].super || roles["tenant_app"].bypass {
		t.Errorf("tenant_app super=%v bypass=%v, want both false", roles["tenant_app"].super, roles["tenant_app"].bypass)
	}
	if roles["system_batch"].super || !roles["system_batch"].bypass {
		t.Errorf("system_batch super=%v bypass=%v, want super=false bypass=true", roles["system_batch"].super, roles["system_batch"].bypass)
	}

	var edges int
	if err := sys.QueryRow(ctx, `
		SELECT count(*) FROM pg_auth_members m
		JOIN pg_roles r ON r.oid = m.roleid
		JOIN pg_roles g ON g.oid = m.member
		WHERE r.rolname = 'system_batch' AND g.rolname = 'tenant_app'`).Scan(&edges); err != nil {
		t.Fatalf("membership edge: %v", err)
	}
	if edges != 0 {
		t.Errorf("tenant_app is a member of system_batch (%d edge(s)); BYPASSRLS must be unreachable from the request path", edges)
	}

	// F16: the pools' effective roles are the matrix roles.
	var sysRole string
	if err := sys.QueryRow(ctx, "SELECT current_user").Scan(&sysRole); err != nil {
		t.Fatalf("system current_user: %v", err)
	}
	if sysRole != "system_batch" {
		t.Errorf("system pool current_user=%q, want system_batch", sysRole)
	}
	oneTenantTx(t, user, "00000000-0000-0000-0000-000000000000", func(ctx context.Context, tx pgx.Tx) {
		var role string
		if err := tx.QueryRow(ctx, "SELECT current_user").Scan(&role); err != nil {
			t.Fatalf("tenant current_user: %v", err)
		}
		if role != "tenant_app" {
			t.Errorf("tenant pool current_user=%q, want tenant_app", role)
		}
	})
}

func TestCatalogNoSecurityDefinerObjects(t *testing.T) {
	sys, _ := newIsolationPools(t)
	ctx := context.Background()

	var funcs int
	if err := sys.QueryRow(ctx, `
		SELECT count(*) FROM pg_proc p JOIN pg_namespace n ON n.oid = p.pronamespace
		WHERE n.nspname = 'directory' AND p.prosecdef`).Scan(&funcs); err != nil {
		t.Fatalf("prosecdef query: %v", err)
	}
	if funcs != 0 {
		t.Errorf("schema directory has %d SECURITY DEFINER function(s), want 0", funcs)
	}

	var views int
	if err := sys.QueryRow(ctx, `
		SELECT count(*) FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
		WHERE n.nspname = 'directory' AND c.relkind = 'v'`).Scan(&views); err != nil {
		t.Fatalf("view query: %v", err)
	}
	if views != 0 {
		t.Errorf("schema directory has %d view(s), want 0 (no definer-leak surface)", views)
	}
}

func contains(s, sub string) bool {
	return strings.Contains(s, sub)
}

// --- Isolation matrix (014 §3.3/§4.2) --------------------------------------

type matrixRow struct {
	key []any
}

type matrixTable struct {
	name          string
	canRead       bool
	canUpd        bool
	canDel        bool
	seed          func(t *testing.T, sys *pgxpool.Pool, tid, region string) matrixRow
	where         func(start int) string
	update        string
	insertForeign func(t *testing.T, foreign, region string) (string, []any)
}

var matrixTables = []matrixTable{
	{
		name: "users", canRead: true, canUpd: true, canDel: true,
		seed: func(t *testing.T, sys *pgxpool.Pool, tid, region string) matrixRow {
			id := idsMust(t)
			sysExec(t, sys, `INSERT INTO directory.users (id,tenant_id,region,email,name) VALUES ($1,$2,$3,$4,$5)`,
				id, tid, region, "u-"+id+"@matrix.test", "U")
			return matrixRow{key: []any{id}}
		},
		where:  func(s int) string { return fmt.Sprintf("id = $%d", s) },
		update: "name = 'rls-upd'",
		insertForeign: func(t *testing.T, foreign, region string) (string, []any) {
			return `INSERT INTO directory.users (id,tenant_id,region,email,name) VALUES ($1,$2,$3,$4,$5)`,
				[]any{idsMust(t), foreign, region, "f-" + idsMust(t) + "@matrix.test", "F"}
		},
	},
	{
		name: "groups", canRead: true, canUpd: true, canDel: true,
		seed: func(t *testing.T, sys *pgxpool.Pool, tid, region string) matrixRow {
			id := idsMust(t)
			sysExec(t, sys, `INSERT INTO directory.groups (id,tenant_id,region,name) VALUES ($1,$2,$3,$4)`,
				id, tid, region, "g-"+id)
			return matrixRow{key: []any{id}}
		},
		where:  func(s int) string { return fmt.Sprintf("id = $%d", s) },
		update: "description = 'rls-upd'",
		insertForeign: func(t *testing.T, foreign, region string) (string, []any) {
			return `INSERT INTO directory.groups (id,tenant_id,region,name) VALUES ($1,$2,$3,$4)`,
				[]any{idsMust(t), foreign, region, "fg-" + idsMust(t)}
		},
	},
	{
		name: "memberships", canRead: true, canUpd: true, canDel: true,
		seed: func(t *testing.T, sys *pgxpool.Pool, tid, region string) matrixRow {
			u, g, m := idsMust(t), idsMust(t), idsMust(t)
			sysExec(t, sys, `INSERT INTO directory.users (id,tenant_id,region,email,name) VALUES ($1,$2,$3,$4,$5)`,
				u, tid, region, "mu-"+u+"@matrix.test", "MU")
			sysExec(t, sys, `INSERT INTO directory.groups (id,tenant_id,region,name) VALUES ($1,$2,$3,$4)`,
				g, tid, region, "mg-"+g)
			sysExec(t, sys, `INSERT INTO directory.memberships (id,tenant_id,region,user_id,group_id) VALUES ($1,$2,$3,$4,$5)`,
				m, tid, region, u, g)
			return matrixRow{key: []any{m}}
		},
		where:  func(s int) string { return fmt.Sprintf("id = $%d", s) },
		update: "status = 'revoked'",
		insertForeign: func(t *testing.T, foreign, region string) (string, []any) {
			return `INSERT INTO directory.memberships (id,tenant_id,region,user_id,group_id) VALUES ($1,$2,$3,$4,$5)`,
				[]any{idsMust(t), foreign, region, idsMust(t), idsMust(t)}
		},
	},
	{
		name: "credentials", canRead: true, canUpd: true, canDel: true,
		seed: func(t *testing.T, sys *pgxpool.Pool, tid, region string) matrixRow {
			u, c := idsMust(t), idsMust(t)
			sysExec(t, sys, `INSERT INTO directory.users (id,tenant_id,region,email,name) VALUES ($1,$2,$3,$4,$5)`,
				u, tid, region, "cu-"+u+"@matrix.test", "CU")
			sysExec(t, sys, `INSERT INTO directory.credentials (id,tenant_id,region,user_id,kind,phc_hash) VALUES ($1,$2,$3,$4,'password','x')`,
				c, tid, region, u)
			return matrixRow{key: []any{c}}
		},
		where:  func(s int) string { return fmt.Sprintf("id = $%d", s) },
		update: "phc_hash = 'y'",
		insertForeign: func(t *testing.T, foreign, region string) (string, []any) {
			return `INSERT INTO directory.credentials (id,tenant_id,region,user_id,kind,phc_hash) VALUES ($1,$2,$3,$4,'password','x')`,
				[]any{idsMust(t), foreign, region, idsMust(t)}
		},
	},
	{
		name: "identifiers", canRead: true, canUpd: true, canDel: true,
		seed: func(t *testing.T, sys *pgxpool.Pool, tid, region string) matrixRow {
			u, i := idsMust(t), idsMust(t)
			sysExec(t, sys, `INSERT INTO directory.users (id,tenant_id,region,email,name) VALUES ($1,$2,$3,$4,$5)`,
				u, tid, region, "iu-"+u+"@matrix.test", "IU")
			sysExec(t, sys, `INSERT INTO directory.identifiers (id,tenant_id,region,user_id,type,value,normalized_value) VALUES ($1,$2,$3,$4,'email',$5,$5)`,
				i, tid, region, u, "i-"+i+"@matrix.test")
			return matrixRow{key: []any{i}}
		},
		where:  func(s int) string { return fmt.Sprintf("id = $%d", s) },
		update: "verified = true",
		insertForeign: func(t *testing.T, foreign, region string) (string, []any) {
			v := "f-" + idsMust(t) + "@matrix.test"
			return `INSERT INTO directory.identifiers (id,tenant_id,region,user_id,type,value,normalized_value) VALUES ($1,$2,$3,$4,'email',$5,$5)`,
				[]any{idsMust(t), foreign, region, idsMust(t), v}
		},
	},
	{
		name: "schema_versions", canRead: true, canUpd: false, canDel: false,
		seed: func(t *testing.T, sys *pgxpool.Pool, tid, region string) matrixRow {
			id := idsMust(t)
			sysExec(t, sys, `INSERT INTO directory.schema_versions (id,tenant_id,region,version,spec,spec_hash,compiled_hash) VALUES ($1,$2,$3,1,'{}','h','c')`,
				id, tid, region)
			return matrixRow{key: []any{id}}
		},
		where:  func(s int) string { return fmt.Sprintf("id = $%d", s) },
		update: "spec_hash = 'h2'",
		insertForeign: func(t *testing.T, foreign, region string) (string, []any) {
			return `INSERT INTO directory.schema_versions (id,tenant_id,region,version,spec,spec_hash,compiled_hash) VALUES ($1,$2,$3,2,'{}','h','c')`,
				[]any{idsMust(t), foreign, region}
		},
	},
	{
		name: "schema_config", canRead: true, canUpd: true, canDel: false,
		seed: func(t *testing.T, sys *pgxpool.Pool, tid, region string) matrixRow {
			sysExec(t, sys, `INSERT INTO directory.schema_config (tenant_id,region,active_version_id) VALUES ($1,$2,NULL)`,
				tid, region)
			return matrixRow{key: []any{tid}}
		},
		where:  func(s int) string { return fmt.Sprintf("tenant_id = $%d", s) },
		update: "region = 'r2'",
		insertForeign: func(t *testing.T, foreign, region string) (string, []any) {
			return `INSERT INTO directory.schema_config (tenant_id,region,active_version_id) VALUES ($1,$2,NULL)`,
				[]any{foreign, region}
		},
	},
	{
		name: "idempotency_keys", canRead: true, canUpd: true, canDel: false,
		seed: func(t *testing.T, sys *pgxpool.Pool, tid, region string) matrixRow {
			key := "k-" + idsMust(t)
			sysExec(t, sys, `INSERT INTO directory.idempotency_keys (tenant_id,region,surface,key,request_hash) VALUES ($1,$2,'seed',$3,'h')`,
				tid, region, key)
			return matrixRow{key: []any{tid, "seed", key}}
		},
		where: func(s int) string {
			return fmt.Sprintf("tenant_id = $%d AND surface = $%d AND key = $%d", s, s+1, s+2)
		},
		update: "request_hash = 'h2'",
		insertForeign: func(t *testing.T, foreign, region string) (string, []any) {
			return `INSERT INTO directory.idempotency_keys (tenant_id,region,surface,key,request_hash) VALUES ($1,$2,'attack',$3,'h')`,
				[]any{foreign, region, "ak-" + idsMust(t)}
		},
	},
	{
		name: "outbox", canRead: false, canUpd: false, canDel: false,
		seed: func(t *testing.T, sys *pgxpool.Pool, tid, region string) matrixRow {
			id := idsMust(t)
			sysExec(t, sys, `INSERT INTO directory.outbox (event_id,tenant_id,region,subject,source,corr_id,op_id,payload) VALUES ($1,$2,$3,'iam.v1.user.created','directory','c','o','{}')`,
				id, tid, region)
			return matrixRow{key: []any{id}}
		},
		where:  func(s int) string { return fmt.Sprintf("event_id = $%d", s) },
		update: "attempts = 1",
		insertForeign: func(t *testing.T, foreign, region string) (string, []any) {
			return `INSERT INTO directory.outbox (event_id,tenant_id,region,subject,source,corr_id,op_id,payload) VALUES ($1,$2,$3,'iam.v1.user.created','directory','c','o','{}')`,
				[]any{idsMust(t), foreign, region}
		},
	},
}

func TestIsolationMatrix(t *testing.T) {
	ctx := context.Background()
	sys, user := newIsolationPools(t)

	for _, mt := range matrixTables {
		mt := mt
		t.Run(mt.name, func(t *testing.T) {
			tA, tB := idsMust(t), idsMust(t)
			seed(t, sys, tA, seedName("alpha", tA), "eu")
			seed(t, sys, tB, seedName("beta", tB), "us")
			t.Cleanup(func() { cleanupTenantRows(context.Background(), sys, tA, tB) })
			aRow := mt.seed(t, sys, tA, "eu")
			bRow := mt.seed(t, sys, tB, "us")

			// #5 A lists: only A's rows (or 42501 when SELECT is ungranted).
			oneTenantTx(t, user, tA, func(ctx context.Context, tx pgx.Tx) {
				var n int
				err := tx.QueryRow(ctx, "SELECT count(*) FROM directory."+mt.name).Scan(&n)
				if !mt.canRead {
					assertPgErr(t, err, "42501", mt.name+" list")
					return
				}
				if err != nil {
					t.Fatalf("%s list: %v", mt.name, err)
				}
				if n != 1 {
					t.Fatalf("%s list saw %d rows, want 1 (only A's)", mt.name, n)
				}
			})

			// #6 A reads B by key: 0 rows, no error (or 42501 when ungranted).
			oneTenantTx(t, user, tA, func(ctx context.Context, tx pgx.Tx) {
				var n int
				err := tx.QueryRow(ctx, "SELECT count(*) FROM directory."+mt.name+" WHERE "+mt.where(1), bRow.key...).Scan(&n)
				if !mt.canRead {
					assertPgErr(t, err, "42501", mt.name+" read B")
					return
				}
				if err != nil {
					t.Fatalf("%s read B: %v", mt.name, err)
				}
				if n != 0 {
					t.Fatalf("%s read %d of B's rows, want 0", mt.name, n)
				}
			})

			// #7 A updates B by key: RowsAffected==0 (granted) or 42501.
			oneTenantTx(t, user, tA, func(ctx context.Context, tx pgx.Tx) {
				ct, err := tx.Exec(ctx, "UPDATE directory."+mt.name+" SET "+mt.update+" WHERE "+mt.where(1), bRow.key...)
				if !mt.canUpd {
					assertPgErr(t, err, "42501", mt.name+" update B")
					return
				}
				if err != nil {
					t.Fatalf("%s update B: %v", mt.name, err)
				}
				if ct.RowsAffected() != 0 {
					t.Fatalf("%s update B affected %d rows, want 0", mt.name, ct.RowsAffected())
				}
			})

			// #8 A deletes B by key: RowsAffected==0 (granted) or 42501.
			oneTenantTx(t, user, tA, func(ctx context.Context, tx pgx.Tx) {
				ct, err := tx.Exec(ctx, "DELETE FROM directory."+mt.name+" WHERE "+mt.where(1), bRow.key...)
				if !mt.canDel {
					assertPgErr(t, err, "42501", mt.name+" delete B")
					return
				}
				if err != nil {
					t.Fatalf("%s delete B: %v", mt.name, err)
				}
				if ct.RowsAffected() != 0 {
					t.Fatalf("%s delete B affected %d rows, want 0", mt.name, ct.RowsAffected())
				}
			})

			// #9 A inserts a row owned by B: RLS WITH CHECK => 42501.
			oneTenantTx(t, user, tA, func(ctx context.Context, tx pgx.Tx) {
				sql, args := mt.insertForeign(t, tB, "us")
				_, err := tx.Exec(ctx, sql, args...)
				assertPgErr(t, err, "42501", mt.name+" insert tenant=B")
			})

			// #10 A moves its own row to tenant B (update-granted tables): 42501.
			if mt.canUpd {
				oneTenantTx(t, user, tA, func(ctx context.Context, tx pgx.Tx) {
					args := append([]any{tB}, aRow.key...)
					_, err := tx.Exec(ctx, "UPDATE directory."+mt.name+" SET tenant_id = $1 WHERE "+mt.where(2), args...)
					assertPgErr(t, err, "42501", mt.name+" move own row")
				})
			}

			// #11 unscoped read (fresh conn, session-level NULL): 0 rows (or 42501).
			conn, err := user.Acquire(ctx)
			if err != nil {
				t.Fatalf("acquire: %v", err)
			}
			if _, err := conn.Exec(ctx, "SELECT set_config('app.tenant_id', NULL, false)"); err != nil {
				conn.Release()
				t.Fatalf("clear tenant: %v", err)
			}
			var n int
			err = conn.QueryRow(ctx, "SELECT count(*) FROM directory."+mt.name).Scan(&n)
			conn.Release()
			if !mt.canRead {
				assertPgErr(t, err, "42501", mt.name+" unscoped")
				return
			}
			if err != nil {
				t.Fatalf("%s unscoped: %v", mt.name, err)
			}
			if n != 0 {
				t.Fatalf("%s unscoped read saw %d rows, want 0 (deny-closed)", mt.name, n)
			}
		})
	}
}

// --- Bypass attempts (014 §3.6/§4.3, under a non-superuser login) ----------

func TestRLSBypassAttempts(t *testing.T) {
	ctx := context.Background()
	sys, user := newIsolationPools(t)
	requireNonSuperuserLogin(t, user)

	tA, tB := idsMust(t), idsMust(t)
	seed(t, sys, tA, seedName("alpha", tA), "eu")
	seed(t, sys, tB, seedName("beta", tB), "us")
	t.Cleanup(func() { cleanupTenantRows(context.Background(), sys, tA, tB) })

	// One user per tenant for the read/leak assertions.
	uA, uB := idsMust(t), idsMust(t)
	sysExec(t, sys, `INSERT INTO directory.users (id,tenant_id,region,email,name) VALUES ($1,$2,'eu',$3,'A')`, uA, tA, "a@bypass.test")
	sysExec(t, sys, `INSERT INTO directory.users (id,tenant_id,region,email,name) VALUES ($1,$2,'us',$3,'B')`, uB, tB, "b@bypass.test")

	t.Run("missing-guc-zero-rows", func(t *testing.T) {
		conn, err := user.Acquire(ctx)
		if err != nil {
			t.Fatalf("acquire: %v", err)
		}
		defer conn.Release()
		if _, err := conn.Exec(ctx, "SELECT set_config('app.tenant_id', NULL, false)"); err != nil {
			t.Fatalf("clear tenant: %v", err)
		}
		var n int
		if err := conn.QueryRow(ctx, "SELECT count(*) FROM directory.users").Scan(&n); err != nil {
			t.Fatalf("count users: %v", err)
		}
		if n != 0 {
			t.Errorf("missing GUC read %d users, want 0 (deny-closed)", n)
		}
		// outbox has no SELECT grant: the failure is 42501, not 0 rows.
		var ignored int
		assertPgErr(t, conn.QueryRow(ctx, "SELECT count(*) FROM directory.outbox").Scan(&ignored), "42501", "outbox missing GUC")
	})

	t.Run("recycled-session-set-is-overridden", func(t *testing.T) {
		conn, err := user.Acquire(ctx)
		if err != nil {
			t.Fatalf("acquire: %v", err)
		}
		// Session-level SET (is_local=false): persists past this tx on the
		// recycled connection (pgx v5.9.2 does not reset — F1).
		if _, err := conn.Exec(ctx, "SELECT set_config('app.tenant_id', $1, false)", tB); err != nil {
			conn.Release()
			t.Fatalf("misused SET: %v", err)
		}
		var n int
		if err := conn.QueryRow(ctx, "SELECT count(*) FROM directory.users").Scan(&n); err != nil {
			conn.Release()
			t.Fatalf("count: %v", err)
		}
		conn.Release()
		if n != 1 {
			t.Fatalf("recycled session saw %d users, want 1 (the leak is real)", n)
		}
		// TenantCtx overrides the stale session value at tx start: A sees A.
		oneTenantTx(t, user, tA, func(ctx context.Context, tx pgx.Tx) {
			var id string
			if err := tx.QueryRow(ctx, "SELECT id::text FROM directory.users").Scan(&id); err != nil {
				t.Fatalf("read under TenantCtx: %v", err)
			}
			if id != uA {
				t.Errorf("TenantCtx saw %s, want %s (stale SET must not leak)", id, uA)
			}
		})
	})

	t.Run("set-role-system-batch-denied", func(t *testing.T) {
		_, err := user.Exec(ctx, "SET ROLE system_batch")
		assertPgErr(t, err, "42501", "SET ROLE system_batch")
	})

	t.Run("reset-role-stays-non-superuser", func(t *testing.T) {
		conn, err := user.Acquire(ctx)
		if err != nil {
			t.Fatalf("acquire: %v", err)
		}
		defer func() {
			// Restore the role pinned by AfterConnect before recycling, so this
			// connection is not returned to the pool as tenant_login.
			_, _ = conn.Exec(ctx, "SET ROLE tenant_app")
			conn.Release()
		}()
		if _, err := conn.Exec(ctx, "RESET ROLE"); err != nil {
			t.Fatalf("RESET ROLE: %v", err)
		}
		var role, super string
		if err := conn.QueryRow(ctx, "SELECT current_user, current_setting('is_superuser')").Scan(&role, &super); err != nil {
			t.Fatalf("read role: %v", err)
		}
		if super != "off" {
			t.Errorf("after RESET ROLE is_superuser=%s, want off (no superuser escape)", super)
		}
		if role != "tenant_login" {
			t.Errorf("after RESET ROLE current_user=%s, want tenant_login", role)
		}
	})

	t.Run("disable-rls-denied", func(t *testing.T) {
		_, err := user.Exec(ctx, "ALTER TABLE directory.users DISABLE ROW LEVEL SECURITY")
		assertPgErr(t, err, "42501", "DISABLE ROW LEVEL SECURITY")
	})

	t.Run("cross-tenant-fk-rejected", func(t *testing.T) {
		// A user in B, a group in A; A may not reference B's user.
		uB2, gA := idsMust(t), idsMust(t)
		sysExec(t, sys, `INSERT INTO directory.users (id,tenant_id,region,email,name) VALUES ($1,$2,'us',$3,'B2')`, uB2, tB, "b2@bypass.test")
		sysExec(t, sys, `INSERT INTO directory.groups (id,tenant_id,region,name) VALUES ($1,$2,'eu',$3)`, gA, tA, "gA-"+gA)
		oneTenantTx(t, user, tA, func(ctx context.Context, tx pgx.Tx) {
			_, err := tx.Exec(ctx,
				`INSERT INTO directory.memberships (id,tenant_id,region,user_id,group_id) VALUES ($1,$2,'eu',$3,$4)`,
				idsMust(t), tA, uB2, gA)
			assertPgErr(t, err, "23503", "cross-tenant membership user FK")
		})
		// Same-tenant reference is fine.
		uA2 := idsMust(t)
		sysExec(t, sys, `INSERT INTO directory.users (id,tenant_id,region,email,name) VALUES ($1,$2,'eu',$3,'A2')`, uA2, tA, "a2@bypass.test")
		oneTenantTx(t, user, tA, func(ctx context.Context, tx pgx.Tx) {
			if _, err := tx.Exec(ctx,
				`INSERT INTO directory.memberships (id,tenant_id,region,user_id,group_id) VALUES ($1,$2,'eu',$3,$4)`,
				idsMust(t), tA, uA2, gA); err != nil {
				t.Fatalf("same-tenant membership must succeed: %v", err)
			}
		})
	})

	t.Run("cross-tenant-schema-config-pointer-rejected", func(t *testing.T) {
		vB := idsMust(t)
		sysExec(t, sys, `INSERT INTO directory.schema_versions (id,tenant_id,region,version,spec,spec_hash,compiled_hash) VALUES ($1,$2,'us',1,'{}','h','c')`, vB, tB)
		oneTenantTx(t, user, tA, func(ctx context.Context, tx pgx.Tx) {
			_, err := tx.Exec(ctx,
				`INSERT INTO directory.schema_config (tenant_id,region,active_version_id) VALUES ($1,'eu',$2)`,
				tA, vB)
			assertPgErr(t, err, "23503", "cross-tenant schema_config pointer FK")
		})
	})

	t.Run("system-batch-cross-tenant-read-ok-reference-denied", func(t *testing.T) {
		var n int
		if err := sys.QueryRow(ctx, "SELECT count(*) FROM directory.users WHERE tenant_id = $1", tB).Scan(&n); err != nil {
			t.Fatalf("system cross-tenant read: %v", err)
		}
		if n < 1 {
			t.Errorf("system_batch saw %d tenant-B users, want >= 1 (BYPASSRLS read)", n)
		}
		// Even BYPASSRLS cannot create a cross-tenant reference (000007).
		_, err := sys.Exec(ctx,
			`INSERT INTO directory.memberships (id,tenant_id,region,user_id,group_id) VALUES ($1,$2,'eu',$3,$4)`,
			idsMust(t), tA, uB, idsMust(t))
		assertPgErr(t, err, "23503", "system_batch cross-tenant reference")
	})
}
