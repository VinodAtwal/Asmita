//go:build integration

// Integration test — runs against deployments/compose (Postgres 16).
// Proves the M0.4 done-when: migrate up → down → up reproducible per schema.
package migrate_test

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/VinodAtwal/Asmita/cmd/asmita/internal/migrate"
	"github.com/jackc/pgx/v5"
)

const probeSchema = "m0_4_probe"

// provisionLoginPassword applies role's password from a format()-quoted
// statement (the same quoting `asmita provision-logins` uses). The password
// travels as a bind parameter, never concatenated.
func provisionLoginPassword(ctx context.Context, t *testing.T, conn *pgx.Conn, role, password string) {
	t.Helper()
	var stmt string
	if err := conn.QueryRow(ctx,
		`SELECT format('ALTER ROLE %I WITH LOGIN PASSWORD %L', $1::text, $2::text)`,
		role, password).Scan(&stmt); err != nil {
		t.Fatalf("format password for %s: %v", role, err)
	}
	if _, err := conn.Exec(ctx, stmt); err != nil {
		t.Fatalf("set password for %s: %v", role, err)
	}
}

func TestMigrateUpDownUp(t *testing.T) {
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Skip("DATABASE_URL not set (start with: make dev)")
	}

	s := migrate.Schema{Name: probeSchema, FS: os.DirFS("testdata/probe"), Dir: "."}

	ctx := context.Background()
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(func() {
		_, _ = conn.Exec(ctx, "DROP SCHEMA IF EXISTS "+probeSchema+" CASCADE")
		_ = conn.Close(ctx)
	})
	if _, err := conn.Exec(ctx, "DROP SCHEMA IF EXISTS "+probeSchema+" CASCADE"); err != nil {
		t.Fatalf("clean start: %v", err)
	}

	tableExists := func() bool {
		var n int
		err := conn.QueryRow(ctx,
			"SELECT count(*) FROM information_schema.tables WHERE table_schema=$1 AND table_name='probe_items'",
			probeSchema).Scan(&n)
		if err != nil {
			t.Fatalf("query: %v", err)
		}
		return n == 1
	}

	if err := migrate.Up(ctx, dsn, s); err != nil {
		t.Fatalf("up #1: %v", err)
	}
	if !tableExists() {
		t.Fatal("table absent after first up")
	}

	if err := migrate.Down(ctx, dsn, s); err != nil {
		t.Fatalf("down: %v", err)
	}
	if tableExists() {
		t.Fatal("table still present after down")
	}

	if err := migrate.Up(ctx, dsn, s); err != nil {
		t.Fatalf("up #2 (reproducibility): %v", err)
	}
	if !tableExists() {
		t.Fatal("table absent after second up")
	}
}

// TestDirectoryMigrationUpDownUp is the M1.2 + M1.6 done-when proof (009 §7.2#15,
// round-2 F3; 014 §4.4 #20/#21/#22): the REAL directory migrations replay
// up → down → … → up inside make test-integration. The directory module cannot
// import this internal package, so the replay runs here.
//
// With 000011 as the newest migration, migrate.Down steps exactly one version
// per call, so the sequence is: down #1 → 000011 (partial username indexes
// gone, one-row invariant back), down #2 → 000010 (tenant config gone), down #3
// → 000009 (tenant slug + lookup grant gone), down #4 → 000008 (login roles
// gone), down #5 → 000007 (composite FKs gone, single-column FKs back), down #6
// → 000006 (outbox gone), down #7 → 000005 (idempotency_keys gone); then a full
// up replays all.
// Between down #5 and down #6 the §3.1 preflight-negative case runs (014 §4.4
// #22): a cross-tenant child row is injected while 000007 is down and 000007 up
// must abort. The schema is left UP so sibling tests see the populated schema.
func TestDirectoryMigrationUpDownUp(t *testing.T) {
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Skip("DATABASE_URL not set (start with: make dev)")
	}

	// Run from make test-integration the cwd is cmd/asmita/internal/migrate;
	// the real migrations live four levels up (repo root).
	s := migrate.Schema{
		Name: "directory",
		FS:   os.DirFS("../../../../modules/directory/migrations"),
		Dir:  ".",
	}

	ctx := context.Background()
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}

	// Distinctive ids for the preflight-negative seed/injection (014 §4.4 #22),
	// so a failed run can always be cleaned up.
	const (
		tenantA    = "aa000000-0000-4000-8000-00000000a001"
		tenantB    = "bb000000-0000-4000-8000-00000000b001"
		userB      = "bb000000-0000-4000-8000-00000000b0ff"
		groupA     = "aa000000-0000-4000-8000-00000000a0ff"
		membership = "cc000000-0000-4000-8000-00000000c001"
	)

	cleanupSeeds := func() {
		_, _ = conn.Exec(ctx, `DELETE FROM directory.memberships WHERE tenant_id IN ($1,$2)`, tenantA, tenantB)
		_, _ = conn.Exec(ctx, `DELETE FROM directory.users WHERE tenant_id IN ($1,$2)`, tenantA, tenantB)
		_, _ = conn.Exec(ctx, `DELETE FROM directory.groups WHERE tenant_id IN ($1,$2)`, tenantA, tenantB)
		_, _ = conn.Exec(ctx, `DELETE FROM directory.tenants WHERE id IN ($1,$2)`, tenantA, tenantB)
	}
	t.Cleanup(func() {
		cleanupSeeds()
		_ = migrate.Up(ctx, dsn, s) // best effort: leave the schema up
		_ = conn.Close(ctx)
	})

	tableExists := func(name string) bool {
		var n int
		err := conn.QueryRow(ctx,
			"SELECT count(*) FROM information_schema.tables WHERE table_schema='directory' AND table_name=$1",
			name).Scan(&n)
		if err != nil {
			t.Fatalf("query: %v", err)
		}
		return n == 1
	}
	columnExists := func(table, column string) bool {
		var n int
		err := conn.QueryRow(ctx,
			"SELECT count(*) FROM information_schema.columns WHERE table_schema='directory' AND table_name=$1 AND column_name=$2",
			table, column).Scan(&n)
		if err != nil {
			t.Fatalf("query: %v", err)
		}
		return n == 1
	}
	constraintExists := func(name string) bool {
		var n int
		err := conn.QueryRow(ctx,
			"SELECT count(*) FROM pg_constraint WHERE conname=$1 AND connamespace='directory'::regnamespace",
			name).Scan(&n)
		if err != nil {
			t.Fatalf("query constraint %s: %v", name, err)
		}
		return n == 1
	}
	roleExists := func(name string) bool {
		var n int
		err := conn.QueryRow(ctx, "SELECT count(*) FROM pg_roles WHERE rolname=$1", name).Scan(&n)
		if err != nil {
			t.Fatalf("query role %s: %v", name, err)
		}
		return n == 1
	}
	policyExists := func(table, policy string) bool {
		var n int
		err := conn.QueryRow(ctx,
			"SELECT count(*) FROM pg_policies WHERE schemaname='directory' AND tablename=$1 AND policyname=$2",
			table, policy).Scan(&n)
		if err != nil {
			t.Fatalf("query policy %s.%s: %v", table, policy, err)
		}
		return n == 1
	}
	version := func() (int64, bool) {
		var v int64
		var dirty bool
		if err := conn.QueryRow(ctx, "SELECT version, dirty FROM directory.schema_migrations").Scan(&v, &dirty); err != nil {
			t.Fatalf("query version: %v", err)
		}
		return v, dirty
	}
	// clearDirty forces the recorded version back to a clean state. golang-migrate
	// marks the target version dirty when a migration raises and refuses any
	// further Up/Down until it is cleared (014 §4.4 #22 recovery path).
	clearDirty := func(v int64) {
		if _, err := conn.Exec(ctx, "UPDATE directory.schema_migrations SET version=$1, dirty=false", v); err != nil {
			t.Fatalf("clear dirty: %v", err)
		}
	}
	dataTables := func() bool {
		for _, name := range []string{"users", "groups", "memberships"} {
			if !tableExists(name) {
				return false
			}
		}
		return true
	}
	schemaTables := func() bool {
		return tableExists("schema_versions") && tableExists("schema_config")
	}
	credTables := func() bool {
		return tableExists("credentials") && tableExists("identifiers")
	}
	policyColumns := func() bool {
		return columnExists("tenants", "password_policy") && columnExists("tenants", "login_policy")
	}
	indexCount := func(name string) int {
		var n int
		err := conn.QueryRow(ctx,
			"SELECT count(*) FROM pg_indexes WHERE schemaname='directory' AND indexname=$1", name).Scan(&n)
		if err != nil {
			t.Fatalf("query index: %v", err)
		}
		return n
	}

	// Start clean and at the newest version (make test-integration migrated up
	// first; Up is idempotent and returns ErrNoChange internally).
	if err := migrate.Up(ctx, dsn, s); err != nil {
		t.Fatalf("initial up: %v", err)
	}

	// down #1 reverts 000011 (pending username): the two partial indexes are gone
	// and the one-row-per-user username invariant is back (032ec §9.4).
	if err := migrate.Down(ctx, dsn, s); err != nil {
		t.Fatalf("down #1 (000011): %v", err)
	}
	if indexCount("ux_identifiers_one_verified_username") != 0 ||
		indexCount("ux_identifiers_one_pending_username") != 0 {
		t.Fatal("000011 down must drop both partial username indexes")
	}
	if indexCount("ux_identifiers_one_username") != 1 {
		t.Fatal("000011 down must restore ux_identifiers_one_username")
	}

	// down #2 reverts 000010 (tenant config): both config tables are gone.
	if err := migrate.Down(ctx, dsn, s); err != nil {
		t.Fatalf("down #2 (000010): %v", err)
	}
	if tableExists("tenant_config") || tableExists("tenant_config_history") {
		t.Fatal("000010 down must drop directory.tenant_config*")
	}

	// down #3 reverts 000009 (tenant slug): the slug column, its unique index and
	// the lookup policy are gone. The tenant_lookup role itself is cluster-level
	// and intentionally retained (mirrors 000001's roles).
	if err := migrate.Down(ctx, dsn, s); err != nil {
		t.Fatalf("down #3 (000009): %v", err)
	}
	if columnExists("tenants", "slug") {
		t.Fatal("000009 down must drop directory.tenants.slug")
	}
	if indexCount("ux_tenants_slug") != 0 {
		t.Fatal("000009 down must drop ux_tenants_slug")
	}
	if policyExists("tenants", "tenants_lookup") {
		t.Fatal("000009 down must drop the tenants_lookup policy")
	}

	// down #4 reverts 000008 (login roles).
	if err := migrate.Down(ctx, dsn, s); err != nil {
		t.Fatalf("down #4 (000008): %v", err)
	}
	if roleExists("tenant_login") || roleExists("system_login") {
		t.Fatal("000008 down must drop tenant_login/system_login")
	}

	// down #5 reverts 000007: composite FKs gone, single-column FKs back, and the
	// 000006/000005 objects untouched.
	if err := migrate.Down(ctx, dsn, s); err != nil {
		t.Fatalf("down #5 (000007): %v", err)
	}
	if constraintExists("memberships_user_tenant_fkey") {
		t.Fatal("000007 down must drop composite FK memberships_user_tenant_fkey")
	}
	if !constraintExists("memberships_user_id_fkey") {
		t.Fatal("000007 down must restore single-column FK memberships_user_id_fkey")
	}
	for _, c := range []string{"users_tenant_id_id_key", "groups_tenant_id_id_key", "schema_versions_tenant_id_id_key"} {
		if constraintExists(c) {
			t.Fatalf("000007 down must drop parent unique %s", c)
		}
	}
	if !tableExists("outbox") || !tableExists("idempotency_keys") {
		t.Fatal("000007 down must NOT revert 000006/000005")
	}
	if indexCount("ix_users_tenant_id") != 1 {
		t.Fatal("000007 down must restore index ix_users_tenant_id")
	}

	// 014 §4.4 #22 — preflight-negative. While 000007 is down the single-column
	// FK admits a membership whose tenant_id differs from its user's tenant_id
	// (RI ignores tenant). Inject one via the superuser/BYPASSRLS connection,
	// then re-apply 000007 up: the §3.1 preflight must abort the whole migration
	// and leave the schema untouched.
	if _, err := conn.Exec(ctx,
		`INSERT INTO directory.tenants (id,name,region) VALUES
			($1,'m16-preflight-A','local'),($2,'m16-preflight-B','local')
		 ON CONFLICT DO NOTHING`, tenantA, tenantB); err != nil {
		t.Fatalf("seed tenants: %v", err)
	}
	if _, err := conn.Exec(ctx,
		`INSERT INTO directory.users (id,tenant_id,region,email,name)
		 VALUES ($1,$2,'local','m16-preflight-b@example.test','UB')
		 ON CONFLICT DO NOTHING`, userB, tenantB); err != nil {
		t.Fatalf("seed userB: %v", err)
	}
	if _, err := conn.Exec(ctx,
		`INSERT INTO directory.groups (id,tenant_id,region,name)
		 VALUES ($1,$2,'local','m16-preflight-gA')
		 ON CONFLICT DO NOTHING`, groupA, tenantA); err != nil {
		t.Fatalf("seed groupA: %v", err)
	}
	if _, err := conn.Exec(ctx, `DELETE FROM directory.memberships WHERE id=$1`, membership); err != nil {
		t.Fatalf("clear injected membership: %v", err)
	}
	if _, err := conn.Exec(ctx,
		`INSERT INTO directory.memberships (id,tenant_id,region,user_id,group_id)
		 VALUES ($1,$2,'local',$3,$4)`, membership, tenantA, userB, groupA); err != nil {
		t.Fatalf("inject cross-tenant membership: %v", err)
	}

	if err := migrate.Up(ctx, dsn, s); err == nil {
		t.Fatal("000007 up must fail the §3.1 preflight on a cross-tenant child row")
	} else if !strings.Contains(err.Error(), "cross-tenant child rows") {
		t.Fatalf("000007 up error = %v, want the preflight RAISE message", err)
	}
	if v, dirty := version(); v != 7 || !dirty {
		t.Fatalf("after failed 000007 up version=%d dirty=%v, want 7/true", v, dirty)
	}
	// The preflight runs before any DDL, so the FK swap must be wholly un-applied.
	if constraintExists("memberships_user_tenant_fkey") || !constraintExists("memberships_user_id_fkey") {
		t.Fatal("failed 000007 up must leave the FK swap un-applied (no partial DDL)")
	}
	if indexCount("ix_users_tenant_id") != 1 {
		t.Fatal("failed 000007 up must not have dropped ix_users_tenant_id (preflight is first)")
	}

	// Recover: remove the offending rows, clear golang-migrate's dirty marker,
	// and resume the replay from the pristine 000007-down state.
	cleanupSeeds()
	clearDirty(6)

	// down #6 reverts 000006 (outbox); 000005/000004 stay.
	if err := migrate.Down(ctx, dsn, s); err != nil {
		t.Fatalf("down #6 (000006): %v", err)
	}
	if tableExists("outbox") {
		t.Fatal("000006 down must drop directory.outbox")
	}
	if !tableExists("idempotency_keys") || !credTables() {
		t.Fatal("000006 down must NOT revert 000005/000004")
	}

	// down #7 reverts 000005 (idempotency_keys).
	if err := migrate.Down(ctx, dsn, s); err != nil {
		t.Fatalf("down #7 (000005): %v", err)
	}
	if tableExists("idempotency_keys") {
		t.Fatal("000005 down must drop directory.idempotency_keys")
	}
	if !credTables() {
		t.Fatal("000005 down must NOT revert 000004: credentials/identifiers gone")
	}

	// Up replays 000005..000011; rule-11 idempotency: every object exists once and
	// the login roles + tenant slug + tenant config tables return.
	if err := migrate.Up(ctx, dsn, s); err != nil {
		t.Fatalf("up: %v", err)
	}
	if v, dirty := version(); v != 11 || dirty {
		t.Fatalf("final version=%d dirty=%v, want 11/false", v, dirty)
	}
	if !dataTables() || !schemaTables() || !credTables() || !policyColumns() {
		t.Fatal("objects absent after re-up (000001..000004)")
	}
	if !tableExists("idempotency_keys") || !tableExists("outbox") {
		t.Fatal("idempotency_keys/outbox absent after re-up (000005/000006)")
	}
	for _, c := range []string{"users_tenant_id_id_key", "groups_tenant_id_id_key", "schema_versions_tenant_id_id_key"} {
		if !constraintExists(c) {
			t.Fatalf("parent unique %s absent after 000007 up", c)
		}
	}
	for _, c := range []string{
		"memberships_user_tenant_fkey", "memberships_group_tenant_fkey",
		"credentials_user_tenant_fkey", "identifiers_user_tenant_fkey",
		"schema_config_active_version_tenant_fkey",
	} {
		if !constraintExists(c) {
			t.Fatalf("composite FK %s absent after 000007 up", c)
		}
	}
	for _, c := range []string{
		"memberships_user_id_fkey", "memberships_group_id_fkey",
		"credentials_user_id_fkey", "identifiers_user_id_fkey",
		"schema_config_active_version_id_fkey",
	} {
		if constraintExists(c) {
			t.Fatalf("single-column FK %s still present after 000007 up", c)
		}
	}
	if indexCount("ix_users_tenant_id") != 0 {
		t.Fatal("000007 up must drop the non-unique ix_users_tenant_id")
	}
	if indexCount("ix_identifiers_tenant_user") != 1 {
		t.Fatal("000007 up must create ix_identifiers_tenant_user")
	}
	if !roleExists("tenant_login") || !roleExists("system_login") {
		t.Fatal("login roles absent after 000008 up")
	}
	if !columnExists("tenants", "slug") {
		t.Fatal("directory.tenants.slug absent after 000009 up")
	}
	if indexCount("ux_tenants_slug") != 1 {
		t.Fatal("ux_tenants_slug absent after 000009 up")
	}
	if !policyExists("tenants", "tenants_lookup") {
		t.Fatal("tenants_lookup policy absent after 000009 up")
	}
	if !roleExists("tenant_lookup") {
		t.Fatal("tenant_lookup role absent after 000009 up")
	}
	if !tableExists("tenant_config") || !tableExists("tenant_config_history") {
		t.Fatal("directory.tenant_config* absent after 000010 up")
	}
	if !policyExists("tenant_config", "tenant_config_tenant") {
		t.Fatal("tenant_config_tenant policy absent after 000010 up")
	}
	if !policyExists("tenant_config_history", "tenant_config_history_tenant") {
		t.Fatal("tenant_config_history_tenant policy absent after 000010 up")
	}
	if indexCount("ux_identifiers_one_verified_username") != 1 ||
		indexCount("ux_identifiers_one_pending_username") != 1 {
		t.Fatal("000011 up must create both partial username indexes")
	}
	if indexCount("ux_identifiers_one_username") != 0 {
		t.Fatal("000011 up must drop the one-row-per-user username index")
	}
	// 000008 up recreated the login roles passwordless (the migration carries no
	// secret). Restore the env-provided passwords so later test packages can
	// still authenticate as tenant_login/system_login (the pre-test state).
	if tp, sp := os.Getenv("TENANT_LOGIN_PASSWORD"), os.Getenv("SYSTEM_LOGIN_PASSWORD"); tp != "" && sp != "" {
		provisionLoginPassword(ctx, t, conn, "tenant_login", tp)
		provisionLoginPassword(ctx, t, conn, "system_login", sp)
	}
	if n := indexCount("directory_outbox_pending_idx"); n != 1 {
		t.Fatalf("directory_outbox_pending_idx count=%d, want 1", n)
	}
	var policies int
	if err := conn.QueryRow(ctx,
		"SELECT count(*) FROM pg_policies WHERE schemaname='directory' AND tablename='outbox' AND policyname='outbox_tenant'").Scan(&policies); err != nil {
		t.Fatalf("query policy: %v", err)
	}
	if policies != 1 {
		t.Fatalf("outbox_tenant policy count=%d, want 1", policies)
	}
}
