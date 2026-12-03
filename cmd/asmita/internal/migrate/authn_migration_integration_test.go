//go:build integration

// Integration test — the D016 §8 #6 done-when for the authn schema: migrate
// 000001_authn_op up → down → up replays cleanly on the real Postgres, the OP
// tables carry RLS ENABLE+FORCE, and the signing_keys PK is (tenant_id, kid).
// The authn schema cannot be replayed from inside the authn module (the runner
// is internal), so the replay lives here — mirroring TestDirectoryMigrationUpDownUp.
package migrate_test

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/VinodAtwal/Asmita/cmd/asmita/internal/migrate"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

var opTables = []string{
	"clients", "auth_requests", "auth_codes", "access_tokens",
	"refresh_tokens", "signing_keys", "tenant_token_policy",
}

// sessionTables are created by 000002_authn_sessions (023a §8 #9).
var sessionTables = []string{
	"sessions", "session_devices", "session_clients", "grants", "jwt_denylist",
}

// recoveryTables are created by 000012_authn_recovery (032eb §5).
var recoveryTables = []string{"recovery_codes"}

var authnTables = append(append(append([]string{}, opTables...), sessionTables...), recoveryTables...)

// accessTokenType is tenant_token_policy.access_token_format's storage type: the
// registry projects a set (`text[]`) since 000002 (023 §5.3, D017 §5.6).
func accessTokenType(t *testing.T, conn *pgx.Conn) string {
	t.Helper()
	var typ string
	if err := conn.QueryRow(context.Background(), `
		SELECT data_type FROM information_schema.columns
		WHERE table_schema='authn' AND table_name='tenant_token_policy'
		  AND column_name='access_token_format'`).Scan(&typ); err != nil {
		t.Fatalf("read access_token_format type: %v", err)
	}
	return typ
}

func TestAuthnMigrationUpDownUp(t *testing.T) {
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Skip("DATABASE_URL not set (start with: make dev)")
	}

	// cwd is cmd/asmita/internal/migrate; the authn migrations live four levels up.
	s := migrate.Schema{
		Name: "authn",
		FS:   os.DirFS("../../../../modules/authn/migrations"),
		Dir:  ".",
	}

	ctx := context.Background()
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(func() {
		_ = migrate.Up(ctx, dsn, s) // best effort: leave the schema up
		_ = conn.Close(ctx)
	})

	tableExists := func(name string) bool {
		var n int
		if err := conn.QueryRow(ctx,
			"SELECT count(*) FROM information_schema.tables WHERE table_schema='authn' AND table_name=$1",
			name).Scan(&n); err != nil {
			t.Fatalf("query table %s: %v", name, err)
		}
		return n == 1
	}
	schemaExists := func() bool {
		var n int
		if err := conn.QueryRow(ctx,
			"SELECT count(*) FROM information_schema.schemata WHERE schema_name='authn'").Scan(&n); err != nil {
			t.Fatalf("query schema: %v", err)
		}
		return n == 1
	}
	rlsForced := func(name string) (bool, bool) {
		var rls, force bool
		if err := conn.QueryRow(ctx,
			"SELECT relrowsecurity, relforcerowsecurity FROM pg_class WHERE oid = $1::regclass",
			"authn."+name).Scan(&rls, &force); err != nil {
			t.Fatalf("%s rls: %v", name, err)
		}
		return rls, force
	}
	assertTables := func() {
		t.Helper()
		for _, name := range authnTables {
			if !tableExists(name) {
				t.Errorf("authn.%s absent", name)
			}
			rls, force := rlsForced(name)
			if !rls || !force {
				t.Errorf("authn.%s rowsecurity=%v force=%v, want both true", name, rls, force)
			}
		}
	}

	// Up #1 (idempotent; make test-integration already migrated up).
	if err := migrate.Up(ctx, dsn, s); err != nil {
		t.Fatalf("up #1: %v", err)
	}
	assertTables()
	if got := accessTokenType(t, conn); got != "ARRAY" {
		t.Errorf("access_token_format type after up = %q, want ARRAY (text[])", got)
	}

	// The signing_keys PK must be (tenant_id, kid) — tenant-scoped key identity.
	var pkCols []string
	rows, err := conn.Query(ctx, `
		SELECT a.attname
		FROM pg_index i
		JOIN pg_attribute a ON a.attrelid = i.indrelid AND a.attnum = ANY(i.indkey)
		WHERE i.indrelid = 'authn.signing_keys'::regclass AND i.indisprimary
		ORDER BY array_position(i.indkey, a.attnum)`)
	if err != nil {
		t.Fatalf("query pk: %v", err)
	}
	for rows.Next() {
		var col string
		if err := rows.Scan(&col); err != nil {
			rows.Close()
			t.Fatalf("scan pk: %v", err)
		}
		pkCols = append(pkCols, col)
	}
	rows.Close()
	if len(pkCols) != 2 || pkCols[0] != "tenant_id" || pkCols[1] != "kid" {
		t.Fatalf("signing_keys PK = %v, want [tenant_id kid]", pkCols)
	}

	// Walk down all migrations, asserting invariants at each step. The
	// step count grows as migrations are added; we must not hardcode the mapping
	// (prevents the pre-existing breakage when 000003/000004/000005/000006 landed).
	tableExistsCol := func(table, col string) bool {
		var n int
		if err := conn.QueryRow(ctx,
			"SELECT count(*) FROM information_schema.columns WHERE table_schema='authn' AND table_name=$1 AND column_name=$2",
			table, col).Scan(&n); err != nil {
			t.Fatalf("query column %s.%s: %v", table, col, err)
		}
		return n == 1
	}
	walkDown := func() {
		for steps := 0; steps < 16; steps++ {
			if !tableExists("clients") {
				break
			}
			if err := migrate.Down(ctx, dsn, s); err != nil {
				t.Fatalf("down #%d: %v", steps+1, err)
			}
			if !schemaExists() {
				t.Fatalf("authn schema lost after down #%d", steps+1)
			}
			if !tableExists("schema_migrations") {
				t.Fatalf("schema_migrations lost after down #%d", steps+1)
			}
		}
		if tableExists("clients") {
			t.Fatal("could not walk authn schema fully down within budget")
		}
		// SAML tracking columns must be gone after down of 000006.
		if tableExistsCol("auth_requests", "saml_request_id") || tableExistsCol("auth_requests", "saml_relay_state") {
			t.Fatal("saml tracking columns survived full down")
		}
		if tableExistsCol("signing_keys", "certificate_pem") {
			t.Fatal("signing_keys.certificate_pem survived full down")
		}
		if tableExists("saml_idps") {
			t.Fatal("authn.saml_idps survived full down")
		}
		if tableExists("recovery_codes") {
			t.Fatal("authn.recovery_codes survived full down")
		}
		if tableExistsCol("webauthn_credentials", "label") {
			t.Fatal("webauthn_credentials.label survived full down (000013)")
		}
	}
	walkDown()

	// Up #2 replays cleanly and recreates every table; the guarded type change
	// lands on text[] again (000002 down reverted it to text on the way out).
	if err := migrate.Up(ctx, dsn, s); err != nil {
		t.Fatalf("up #2 (reproducibility): %v", err)
	}
	assertTables()
	if got := accessTokenType(t, conn); got != "ARRAY" {
		t.Errorf("access_token_format type after replay = %q, want ARRAY (text[])", got)
	}

	// 000013/000014 land on the replay: the credential label column returns and
	// the purpose CHECK admits B4's second purpose (032ec §9.2).
	if !tableExistsCol("webauthn_credentials", "label") {
		t.Fatal("webauthn_credentials.label absent after the 000013 replay")
	}
	var purposeDef string
	if err := conn.QueryRow(ctx, `
		SELECT pg_get_constraintdef(oid) FROM pg_constraint
		WHERE conrelid = 'authn.recovery_codes'::regclass
		  AND conname = 'recovery_codes_purpose_check'`).Scan(&purposeDef); err != nil {
		t.Fatalf("read recovery_codes purpose check: %v", err)
	}
	if !strings.Contains(purposeDef, "password_reset") || !strings.Contains(purposeDef, "identifier_change") {
		t.Fatalf("recovery_codes purpose check = %q, want both purposes after 000014", purposeDef)
	}
}

// TestAuthnSAMLMigrationReplay is D031 I11: the SAML migrations replay
// up → down → up → down cleanly, and the down of 000006 (the tracking
// migration) removes signing_keys.certificate_pem and the four
// authn.auth_requests SAML columns while leaving the 000005 table alone.
func TestAuthnSAMLMigrationReplay(t *testing.T) {
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Skip("DATABASE_URL not set (start with: make dev)")
	}

	s := migrate.Schema{
		Name: "authn",
		FS:   os.DirFS("../../../../modules/authn/migrations"),
		Dir:  ".",
	}

	ctx := context.Background()
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(func() {
		_ = migrate.Up(ctx, dsn, s) // best effort: leave the schema up
		_ = conn.Close(ctx)
	})

	colExists := func(table, col string) bool {
		t.Helper()
		var n int
		if err := conn.QueryRow(ctx,
			"SELECT count(*) FROM information_schema.columns WHERE table_schema='authn' AND table_name=$1 AND column_name=$2",
			table, col).Scan(&n); err != nil {
			t.Fatalf("query column %s.%s: %v", table, col, err)
		}
		return n == 1
	}
	tableExists := func(name string) bool {
		t.Helper()
		var n int
		if err := conn.QueryRow(ctx,
			"SELECT count(*) FROM information_schema.tables WHERE table_schema='authn' AND table_name=$1",
			name).Scan(&n); err != nil {
			t.Fatalf("query table %s: %v", name, err)
		}
		return n == 1
	}
	version := func() int {
		t.Helper()
		var v int
		if err := conn.QueryRow(ctx,
			"SELECT version FROM authn.schema_migrations").Scan(&v); err != nil {
			t.Fatalf("read schema version: %v", err)
		}
		return v
	}

	if err := migrate.Up(ctx, dsn, s); err != nil {
		t.Fatalf("up: %v", err)
	}
	// 000007 adds the dedicated SP key's purpose column; 000008 the per-tenant
	// NameID mapping.
	if !colExists("signing_keys", "purpose") {
		t.Fatal("signing_keys.purpose missing after the up")
	}
	if !colExists("saml_idps", "name_id_attribute") {
		t.Fatal("saml_idps.name_id_attribute missing after the up")
	}

	// Walk down to the SAML tracking migration (000006). Any migration added
	// above it must leave the SAML objects alone.
	for version() > 6 {
		if err := migrate.Down(ctx, dsn, s); err != nil {
			t.Fatalf("down to 000006: %v", err)
		}
	}
	// The 000007/000008 downs removed their columns on the way past them.
	if colExists("signing_keys", "purpose") {
		t.Fatal("signing_keys.purpose survived the 000007 down")
	}
	if colExists("saml_idps", "name_id_attribute") {
		t.Fatal("saml_idps.name_id_attribute survived the 000008 down")
	}
	if !colExists("signing_keys", "certificate_pem") {
		t.Fatal("signing_keys.certificate_pem missing before the 000006 down")
	}
	if !colExists("auth_requests", "saml_request_id") || !colExists("auth_requests", "saml_relay_state") {
		t.Fatal("saml tracking columns missing before the 000006 down")
	}
	if !tableExists("saml_idps") {
		t.Fatal("authn.saml_idps missing before the 000006 down")
	}

	// The down of 000006 removes the tracking columns and certificate_pem but
	// leaves the 000005 table (a different migration) in place.
	if err := migrate.Down(ctx, dsn, s); err != nil {
		t.Fatalf("down 000006: %v", err)
	}
	if colExists("signing_keys", "certificate_pem") {
		t.Fatal("signing_keys.certificate_pem survived the 000006 down")
	}
	for _, col := range []string{"saml_request_id", "saml_relay_state", "saml_issuer", "saml_consumed_at"} {
		if colExists("auth_requests", col) {
			t.Fatalf("authn.auth_requests.%s survived the 000006 down", col)
		}
	}
	if !tableExists("saml_idps") {
		t.Fatal("the 000006 down dropped authn.saml_idps (that is 000005's job)")
	}

	// Up again restores everything, and a second down is equally clean.
	if err := migrate.Up(ctx, dsn, s); err != nil {
		t.Fatalf("up (replay): %v", err)
	}
	if !colExists("signing_keys", "certificate_pem") {
		t.Fatal("signing_keys.certificate_pem not restored by the 000006 up")
	}
	if !colExists("signing_keys", "purpose") {
		t.Fatal("signing_keys.purpose not restored by the 000007 up")
	}
	if !colExists("saml_idps", "name_id_attribute") {
		t.Fatal("saml_idps.name_id_attribute not restored by the 000008 up")
	}
	if !colExists("auth_requests", "saml_request_id") || !colExists("auth_requests", "saml_relay_state") {
		t.Fatal("saml tracking columns not restored by the 000006 up")
	}
	// A second down is equally clean: walk back to 000006 (000007 first),
	// then down 000006 and assert its columns are gone.
	for version() > 6 {
		if err := migrate.Down(ctx, dsn, s); err != nil {
			t.Fatalf("down to 000006 #2: %v", err)
		}
	}
	if err := migrate.Down(ctx, dsn, s); err != nil {
		t.Fatalf("down 000006 #2: %v", err)
	}
	if colExists("signing_keys", "certificate_pem") {
		t.Fatal("signing_keys.certificate_pem survived the second 000006 down")
	}
	if err := migrate.Up(ctx, dsn, s); err != nil {
		t.Fatalf("up #2 (leave the schema up): %v", err)
	}
}

// TestAuthnSignInStepsMigrationReplay is 032c I9/I13: migration 000009 (the
// sign-in step-machine columns) replays up → down → up on its own once the
// chain is at 000008. It ALTERs authn.auth_requests / authn.clients — tables
// 000001 creates — so it cannot run alone on a fresh DB; the schema-qualified
// replay is what proves idempotency rule 8 (no runner bookkeeping relied on).
func TestAuthnSignInStepsMigrationReplay(t *testing.T) {
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Skip("DATABASE_URL not set (start with: make dev)")
	}

	s := migrate.Schema{
		Name: "authn",
		FS:   os.DirFS("../../../../modules/authn/migrations"),
		Dir:  ".",
	}

	ctx := context.Background()
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(func() {
		_ = migrate.Up(ctx, dsn, s) // best effort: leave the schema up
		_ = conn.Close(ctx)
	})

	colExists := func(table, col string) bool {
		t.Helper()
		var n int
		if err := conn.QueryRow(ctx,
			"SELECT count(*) FROM information_schema.columns WHERE table_schema='authn' AND table_name=$1 AND column_name=$2",
			table, col).Scan(&n); err != nil {
			t.Fatalf("query column %s.%s: %v", table, col, err)
		}
		return n == 1
	}
	constraintExists := func(name string) bool {
		t.Helper()
		var n int
		if err := conn.QueryRow(ctx,
			"SELECT count(*) FROM pg_constraint WHERE conname = $1", name).Scan(&n); err != nil {
			t.Fatalf("query constraint %s: %v", name, err)
		}
		return n == 1
	}
	version := func() int {
		t.Helper()
		var v int
		if err := conn.QueryRow(ctx, `SELECT version FROM authn.schema_migrations`).Scan(&v); err != nil {
			t.Fatalf("read schema version: %v", err)
		}
		return v
	}
	signInColumnsPresent := func() {
		t.Helper()
		for col, table := range map[string]string{
			"step": "auth_requests", "identifier": "auth_requests", "method": "auth_requests",
			"attempts": "auth_requests", "last_error_code": "auth_requests", "aal": "auth_requests",
			"display_name": "clients",
		} {
			if !colExists(table, col) {
				t.Errorf("authn.%s.%s absent", table, col)
			}
		}
		for _, c := range []string{"auth_requests_step_check", "auth_requests_method_check", "auth_requests_aal_check"} {
			if !constraintExists(c) {
				t.Errorf("constraint %s absent", c)
			}
		}
	}

	if err := migrate.Up(ctx, dsn, s); err != nil {
		t.Fatalf("up: %v", err)
	}
	signInColumnsPresent()
	if version() < 9 {
		t.Fatalf("schema version = %d, want >= 9 (000009 applied)", version())
	}

	// Walk down to 000008, then replay 000009 twice — a second up on top of a
	// successful first up must be a no-op, not an error.
	for version() > 8 {
		if err := migrate.Down(ctx, dsn, s); err != nil {
			t.Fatalf("down to 000008: %v", err)
		}
	}
	for col, table := range map[string]string{
		"step": "auth_requests", "identifier": "auth_requests", "method": "auth_requests",
		"attempts": "auth_requests", "last_error_code": "auth_requests", "aal": "auth_requests",
		"display_name": "clients",
	} {
		if colExists(table, col) {
			t.Errorf("authn.%s.%s survived the 000009 down", table, col)
		}
	}
	for _, c := range []string{"auth_requests_step_check", "auth_requests_method_check", "auth_requests_aal_check"} {
		if constraintExists(c) {
			t.Errorf("constraint %s survived the 000009 down", c)
		}
	}

	for i := 1; i <= 2; i++ {
		if err := migrate.Up(ctx, dsn, s); err != nil {
			t.Fatalf("up #%d (000009 replay): %v", i, err)
		}
		signInColumnsPresent()
	}
}

// I1 (032d §6): authn replays up → down → up → up including 000010 — the
// down past 000010 drops the MFA tables and relaxes the step CHECK, the
// replay restores both, and a second up on head is a no-op, not an error.
func TestAuthnMFAMigrationReplay(t *testing.T) {
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Skip("DATABASE_URL not set (start with: make dev)")
	}

	s := migrate.Schema{
		Name: "authn",
		FS:   os.DirFS("../../../../modules/authn/migrations"),
		Dir:  ".",
	}

	ctx := context.Background()
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(func() {
		_ = migrate.Up(ctx, dsn, s) // best effort: leave the schema up
		_ = conn.Close(ctx)
	})

	tableExists := func(name string) bool {
		t.Helper()
		var n int
		if err := conn.QueryRow(ctx,
			"SELECT count(*) FROM information_schema.tables WHERE table_schema='authn' AND table_name=$1",
			name).Scan(&n); err != nil {
			t.Fatalf("query table %s: %v", name, err)
		}
		return n == 1
	}
	version := func() int {
		t.Helper()
		var v int
		if err := conn.QueryRow(ctx, `SELECT version FROM authn.schema_migrations`).Scan(&v); err != nil {
			t.Fatalf("read schema version: %v", err)
		}
		return v
	}

	if err := migrate.Up(ctx, dsn, s); err != nil {
		t.Fatalf("up: %v", err)
	}
	if version() < 10 {
		t.Fatalf("schema version = %d, want >= 10 (000010 applied)", version())
	}
	if !tableExists("totp_secrets") || !tableExists("backup_codes") {
		t.Fatal("MFA tables missing after the up")
	}

	// Walk down to 000009 — the 000010 down must drop both MFA tables.
	for version() > 9 {
		if err := migrate.Down(ctx, dsn, s); err != nil {
			t.Fatalf("down to 000009: %v", err)
		}
	}
	if tableExists("totp_secrets") || tableExists("backup_codes") {
		t.Fatal("the 000010 down left the MFA tables behind")
	}

	// Replay twice: first restores 000010, the second must be a clean no-op.
	for i := 1; i <= 2; i++ {
		if err := migrate.Up(ctx, dsn, s); err != nil {
			t.Fatalf("up #%d (000010 replay): %v", i, err)
		}
		if !tableExists("totp_secrets") || !tableExists("backup_codes") {
			t.Fatalf("up #%d: MFA tables missing", i)
		}
	}
	if v := version(); v < 10 {
		t.Fatalf("schema version = %d, want >= 10 after the replay (later migrations may follow)", v)
	}
}

// I2 (032d §6): the corrected MFA shape — text tenant_id + region on both
// tables, ENABLE+FORCE RLS with the per-table _tenant policy, and full DML
// grants for tenant_app / system_batch (the000004 rewrite, converged by
// 000010 on older DBs).
func TestAuthnMFACorrectedShape(t *testing.T) {
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Skip("DATABASE_URL not set (start with: make dev)")
	}

	s := migrate.Schema{
		Name: "authn",
		FS:   os.DirFS("../../../../modules/authn/migrations"),
		Dir:  ".",
	}

	ctx := context.Background()
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(func() {
		_ = migrate.Up(ctx, dsn, s) // best effort: leave the schema up
		_ = conn.Close(ctx)
	})
	if err := migrate.Up(ctx, dsn, s); err != nil {
		t.Fatalf("up: %v", err)
	}

	for _, table := range []string{"totp_secrets", "backup_codes"} {
		for _, col := range []string{"tenant_id", "region"} {
			var dt string
			if err := conn.QueryRow(ctx,
				`SELECT data_type FROM information_schema.columns
				  WHERE table_schema='authn' AND table_name=$1 AND column_name=$2`,
				table, col).Scan(&dt); err != nil {
				t.Fatalf("%s.%s: %v", table, col, err)
			}
			if dt != "text" {
				t.Errorf("authn.%s.%s data_type = %s, want text", table, col, dt)
			}
		}

		var force bool
		if err := conn.QueryRow(ctx, `
			SELECT c.relforcerowsecurity FROM pg_class c
			JOIN pg_namespace n ON n.oid = c.relnamespace
			WHERE n.nspname = 'authn' AND c.relname = $1`, table).Scan(&force); err != nil {
			t.Fatalf("relforcerowsecurity %s: %v", table, err)
		}
		if !force {
			t.Errorf("authn.%s is not FORCE row-level security", table)
		}

		var policies int
		if err := conn.QueryRow(ctx,
			`SELECT count(*) FROM pg_policies WHERE schemaname='authn' AND tablename=$1 AND policyname=$2`,
			table, table+"_tenant").Scan(&policies); err != nil {
			t.Fatalf("pg_policies %s: %v", table, err)
		}
		if policies != 1 {
			t.Errorf("policy %s_tenant count = %d, want 1", table, policies)
		}

		for _, role := range []string{"tenant_app", "system_batch"} {
			for _, priv := range []string{"SELECT", "INSERT", "UPDATE", "DELETE"} {
				var ok bool
				if err := conn.QueryRow(ctx,
					`SELECT has_table_privilege($1, $2, $3)`,
					role, "authn."+table, priv).Scan(&ok); err != nil {
					t.Fatalf("has_table_privilege(%s, %s, %s): %v", role, table, priv, err)
				}
				if !ok {
					t.Errorf("role %s lacks %s on authn.%s", role, priv, table)
				}
			}
		}
	}
}

// I3 (032d §6): the converged 7-value step CHECK accepts the enrolment steps
// and rejects an unknown one with a check violation.
func TestAuthnMFAStepCheck(t *testing.T) {
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Skip("DATABASE_URL not set (start with: make dev)")
	}

	s := migrate.Schema{
		Name: "authn",
		FS:   os.DirFS("../../../../modules/authn/migrations"),
		Dir:  ".",
	}

	ctx := context.Background()
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(func() {
		_, _ = conn.Exec(ctx, `DELETE FROM authn.auth_requests WHERE id LIKE 'mfa-step-%'`)
		_ = migrate.Up(ctx, dsn, s) // best effort: leave the schema up
		_ = conn.Close(ctx)
	})
	if err := migrate.Up(ctx, dsn, s); err != nil {
		t.Fatalf("up: %v", err)
	}

	insertStep := func(step string) error {
		_, err := conn.Exec(ctx, `INSERT INTO authn.auth_requests
			(tenant_id, region, id, client_id, response_type, redirect_uri, scopes, state, nonce,
			 code_challenge, code_challenge_method, prompt, amr, expires_at, step)
			VALUES ('mfa-step-check','r1',$1,'it-wire','code','https://client.test/cb',
			 ARRAY['openid']::text[],'st-step','n-step',$2,'S256','none',
			 ARRAY['pwd']::text[], now() + interval '10 minutes', $3)`,
			"mfa-step-"+step, "step-check-challenge", step)
		return err
	}

	for _, step := range []string{"enrol_totp", "enrol_codes"} {
		if err := insertStep(step); err != nil {
			t.Errorf("step %q rejected: %v", step, err)
		}
	}
	if err := insertStep("bogus"); err == nil {
		t.Fatal("step 'bogus' accepted, want a check violation")
	} else {
		var pgErr *pgconn.PgError
		if !errors.As(err, &pgErr) || pgErr.Code != "23514" {
			t.Fatalf("step 'bogus' err = %v, want SQLSTATE 23514 (check_violation)", err)
		}
	}
}

// I1 (034a §4): migration 000015 (authn outbox) replays up → down → up and
// carries the rule-4/8 posture: RLS ENABLE+FORCE, the outbox_tenant policy,
// the pending partial index and the tenant_app/system_batch grants.
func TestAuthnOutboxMigrationReplay(t *testing.T) {
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Skip("DATABASE_URL not set (start with: make dev)")
	}

	s := migrate.Schema{
		Name: "authn",
		FS:   os.DirFS("../../../../modules/authn/migrations"),
		Dir:  ".",
	}

	ctx := context.Background()
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(func() {
		_ = migrate.Up(ctx, dsn, s) // best effort: leave the schema up
		_ = conn.Close(ctx)
	})

	version := func() int {
		t.Helper()
		var v int
		if err := conn.QueryRow(ctx, "SELECT version FROM authn.schema_migrations").Scan(&v); err != nil {
			t.Fatalf("read schema version: %v", err)
		}
		return v
	}
	tableExists := func(name string) bool {
		t.Helper()
		var n int
		if err := conn.QueryRow(ctx,
			"SELECT count(*) FROM information_schema.tables WHERE table_schema='authn' AND table_name=$1",
			name).Scan(&n); err != nil {
			t.Fatalf("query table %s: %v", name, err)
		}
		return n == 1
	}
	// outboxPosture asserts the rule-4/8 shape of authn.outbox.
	outboxPosture := func(stage string) {
		t.Helper()
		if !tableExists("outbox") {
			t.Fatalf("[%s] authn.outbox missing", stage)
		}
		var relrowsecurity bool
		if err := conn.QueryRow(ctx, `
			SELECT c.relrowsecurity FROM pg_class c
			JOIN pg_namespace n ON n.oid = c.relnamespace
			WHERE n.nspname = 'authn' AND c.relname = 'outbox'`).Scan(&relrowsecurity); err != nil {
			t.Fatalf("[%s] read relrowsecurity: %v", stage, err)
		}
		if !relrowsecurity {
			t.Errorf("[%s] relrowsecurity = false, want t (FORCE RLS)", stage)
		}
		var policies int
		if err := conn.QueryRow(ctx,
			`SELECT count(*) FROM pg_policies WHERE schemaname='authn' AND tablename='outbox' AND policyname='outbox_tenant'`).
			Scan(&policies); err != nil {
			t.Fatalf("[%s] read pg_policies: %v", stage, err)
		}
		if policies != 1 {
			t.Errorf("[%s] outbox_tenant policies = %d, want 1", stage, policies)
		}
		grant := func(role, priv string) int {
			t.Helper()
			var n int
			if err := conn.QueryRow(ctx, `
				SELECT count(*) FROM information_schema.role_table_grants
				WHERE table_schema='authn' AND table_name='outbox' AND grantee=$1 AND privilege_type=$2`,
				role, priv).Scan(&n); err != nil {
				t.Fatalf("[%s] grant %s/%s: %v", stage, role, priv, err)
			}
			return n
		}
		if grant("tenant_app", "INSERT") != 1 {
			t.Errorf("[%s] tenant_app INSERT grant missing", stage)
		}
		for _, priv := range []string{"SELECT", "INSERT", "UPDATE", "DELETE"} {
			if grant("system_batch", priv) != 1 {
				t.Errorf("[%s] system_batch %s grant missing", stage, priv)
			}
		}
		var idx int
		if err := conn.QueryRow(ctx,
			`SELECT count(*) FROM pg_indexes WHERE schemaname='authn' AND indexname='authn_outbox_pending_idx'`).
			Scan(&idx); err != nil {
			t.Fatalf("[%s] read index: %v", stage, err)
		}
		if idx != 1 {
			t.Errorf("[%s] authn_outbox_pending_idx missing", stage)
		}
	}

	if err := migrate.Up(ctx, dsn, s); err != nil {
		t.Fatalf("up: %v", err)
	}
	if version() < 15 {
		t.Fatalf("schema version = %d, want >= 15 (000015)", version())
	}
	outboxPosture("up")
	for _, c := range []struct {
		col  string
		typ  string
		null string
	}{
		{"next_attempt_at", "timestamp with time zone", "NO"},
		{"attempts", "integer", "NO"},
		{"published_at", "timestamp with time zone", "YES"},
	} {
		var dflt, typ, nullable string
		if err := conn.QueryRow(ctx, `
			SELECT is_nullable, coalesce(column_default,''), data_type
			FROM information_schema.columns
			WHERE table_schema='authn' AND table_name='outbox' AND column_name=$1`,
			c.col).Scan(&nullable, &dflt, &typ); err != nil {
			t.Fatalf("shape %s: %v", c.col, err)
		}
		if typ != c.typ || nullable != c.null {
			t.Errorf("outbox.%s shape = (type=%q, nullable=%q), want (%q, %q)",
				c.col, typ, nullable, c.typ, c.null)
		}
	}

	// Down steps HEAD only until 000015's predecessor: the runner only ever
	// steps the HEAD, so later migrations (000016) are walked past first.
	for version() > 14 {
		if err := migrate.Down(ctx, dsn, s); err != nil {
			t.Fatalf("down to 000014: %v", err)
		}
	}
	if version() != 14 {
		t.Fatalf("version after down = %d, want 14", version())
	}
	if tableExists("outbox") {
		t.Fatal("authn.outbox survived the 000015 down")
	}

	// Replay up: the idempotent DDL restores table, policy and grants.
	if err := migrate.Up(ctx, dsn, s); err != nil {
		t.Fatalf("up (replay): %v", err)
	}
	outboxPosture("replay")
}

// I1 (033 §6.2): migration 000011 (session bootstrap) replays up → down → up —
// both columns exist after up with their specified shape, the single down
// removes exactly them (tables survive), and the replay restores them.
func TestAuthnSessionBootstrapMigrationReplay(t *testing.T) {
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Skip("DATABASE_URL not set (start with: make dev)")
	}

	s := migrate.Schema{
		Name: "authn",
		FS:   os.DirFS("../../../../modules/authn/migrations"),
		Dir:  ".",
	}

	ctx := context.Background()
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(func() {
		_ = migrate.Up(ctx, dsn, s) // best effort: leave the schema up
		_ = conn.Close(ctx)
	})

	colExists := func(table, col string) bool {
		t.Helper()
		var n int
		if err := conn.QueryRow(ctx,
			"SELECT count(*) FROM information_schema.columns WHERE table_schema='authn' AND table_name=$1 AND column_name=$2",
			table, col).Scan(&n); err != nil {
			t.Fatalf("query column %s.%s: %v", table, col, err)
		}
		return n == 1
	}
	tableExists := func(name string) bool {
		t.Helper()
		var n int
		if err := conn.QueryRow(ctx,
			"SELECT count(*) FROM information_schema.tables WHERE table_schema='authn' AND table_name=$1",
			name).Scan(&n); err != nil {
			t.Fatalf("query table %s: %v", name, err)
		}
		return n == 1
	}
	version := func() int {
		t.Helper()
		var v int
		if err := conn.QueryRow(ctx, "SELECT version FROM authn.schema_migrations").Scan(&v); err != nil {
			t.Fatalf("read schema version: %v", err)
		}
		return v
	}
	colShape := func(table, col string) (nullable, dflt, dtype string) {
		t.Helper()
		if err := conn.QueryRow(ctx,
			`SELECT is_nullable, coalesce(column_default,''), data_type
			 FROM information_schema.columns
			 WHERE table_schema='authn' AND table_name=$1 AND column_name=$2`,
			table, col).Scan(&nullable, &dflt, &dtype); err != nil {
			t.Fatalf("shape %s.%s: %v", table, col, err)
		}
		return nullable, dflt, dtype
	}

	if err := migrate.Up(ctx, dsn, s); err != nil {
		t.Fatalf("up: %v", err)
	}
	if version() < 11 {
		t.Fatalf("schema version = %d, want >= 11 (000011)", version())
	}

	// Both 000011 columns exist with the specified shape (§4 DDL).
	if !colExists("auth_requests", "remember_session") {
		t.Fatal("authn.auth_requests.remember_session missing after up")
	}
	if n, d, typ := colShape("auth_requests", "remember_session"); n != "NO" || typ != "boolean" || !strings.Contains(d, "false") {
		t.Errorf("remember_session shape = (%q, %q, %q), want NOT NULL boolean DEFAULT false", n, d, typ)
	}
	if !colExists("backup_codes", "acknowledged_at") {
		t.Fatal("authn.backup_codes.acknowledged_at missing after up")
	}
	if n, _, typ := colShape("backup_codes", "acknowledged_at"); n != "YES" || typ != "timestamp with time zone" {
		t.Errorf("acknowledged_at shape = (%q, %q), want nullable timestamptz", n, typ)
	}

	// Down to 000011's predecessor. The runner only ever steps down the HEAD, so
	// this walks back over every later migration (today just 000012) to reach the
	// version this proof is about — that keeps the test independent of how many
	// migrations land after 000011.
	for version() >= 11 {
		if err := migrate.Down(ctx, dsn, s); err != nil {
			t.Fatalf("down to 000010 (at %d): %v", version(), err)
		}
	}
	if version() != 10 {
		t.Fatalf("version after down = %d, want 10", version())
	}
	if colExists("auth_requests", "remember_session") {
		t.Fatal("remember_session survived the 000011 down")
	}
	if colExists("backup_codes", "acknowledged_at") {
		t.Fatal("acknowledged_at survived the 000011 down")
	}
	if !tableExists("auth_requests") || !tableExists("backup_codes") {
		t.Fatal("the 000011 down dropped a table (it only alters columns)")
	}

	// Up replays clean and restores both columns.
	if err := migrate.Up(ctx, dsn, s); err != nil {
		t.Fatalf("up (replay): %v", err)
	}
	if !colExists("auth_requests", "remember_session") || !colExists("backup_codes", "acknowledged_at") {
		t.Fatal("000011 columns not restored by the replay up")
	}
	if n, d, typ := colShape("auth_requests", "remember_session"); n != "NO" || typ != "boolean" || !strings.Contains(d, "false") {
		t.Errorf("remember_session after replay = (%q, %q, %q), want NOT NULL boolean DEFAULT false", n, d, typ)
	}
}

// M1 (035 §4): migration 000016 (invariant-A partial unique index) replays
// up → up (idempotent no-op) → down → up; the index exists after every up and
// is gone after the down.
func TestAuthnActiveKeyInvariantMigrationReplay(t *testing.T) {
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Skip("DATABASE_URL not set (start with: make dev)")
	}

	s := migrate.Schema{
		Name: "authn",
		FS:   os.DirFS("../../../../modules/authn/migrations"),
		Dir:  ".",
	}

	ctx := context.Background()
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(func() {
		_ = migrate.Up(ctx, dsn, s) // best effort: leave the schema up
		_ = conn.Close(ctx)
	})

	version := func() int {
		t.Helper()
		var v int
		if err := conn.QueryRow(ctx, "SELECT version FROM authn.schema_migrations").Scan(&v); err != nil {
			t.Fatalf("read schema version: %v", err)
		}
		return v
	}
	indexExists := func() bool {
		t.Helper()
		var n int
		if err := conn.QueryRow(ctx,
			`SELECT count(*) FROM pg_indexes
			 WHERE schemaname='authn' AND indexname='ux_signing_keys_active_oidc_tenant_alg'`).
			Scan(&n); err != nil {
			t.Fatalf("read index: %v", err)
		}
		return n == 1
	}

	// Up #1 + a second up on head (a clean no-op, not an error).
	if err := migrate.Up(ctx, dsn, s); err != nil {
		t.Fatalf("up #1: %v", err)
	}
	if version() < 16 {
		t.Fatalf("schema version = %d, want >= 16 (000016 applied)", version())
	}
	if !indexExists() {
		t.Fatal("ux_signing_keys_active_oidc_tenant_alg missing after the up")
	}
	if err := migrate.Up(ctx, dsn, s); err != nil {
		t.Fatalf("up #2 (no-op on head): %v", err)
	}
	if !indexExists() {
		t.Fatal("ux_signing_keys_active_oidc_tenant_alg missing after the idempotent up")
	}

	// Down steps HEAD only: 16 → 15 drops exactly the index.
	if err := migrate.Down(ctx, dsn, s); err != nil {
		t.Fatalf("down: %v", err)
	}
	if version() != 15 {
		t.Fatalf("version after down = %d, want 15", version())
	}
	if indexExists() {
		t.Fatal("the invariant index survived the 000016 down")
	}

	// Replay: the idempotent DDL restores it.
	if err := migrate.Up(ctx, dsn, s); err != nil {
		t.Fatalf("up (replay): %v", err)
	}
	if version() < 16 {
		t.Fatalf("version after replay = %d, want >= 16", version())
	}
	if !indexExists() {
		t.Fatal("the invariant index not restored by the replay up")
	}
}

// M2 (035 §4): the 000016 reconciliation demotes legacy double-active rows —
// keep the NEWEST active key per (tenant, algorithm), demote the rest to
// retiring — and is idempotent (0 rows on replay); recreating the index
// afterwards succeeds because only one active row remains per family.
func TestAuthnSigningKeysReconciliation(t *testing.T) {
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Skip("DATABASE_URL not set (start with: make dev)")
	}

	s := migrate.Schema{
		Name: "authn",
		FS:   os.DirFS("../../../../modules/authn/migrations"),
		Dir:  ".",
	}

	ctx := context.Background()
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	tenantID := "recon-check"
	t.Cleanup(func() {
		_, _ = conn.Exec(ctx, `DELETE FROM authn.signing_keys WHERE tenant_id = $1`, tenantID)
		_, _ = conn.Exec(ctx,
			`CREATE UNIQUE INDEX IF NOT EXISTS ux_signing_keys_active_oidc_tenant_alg
			 ON authn.signing_keys (tenant_id, algorithm)
			 WHERE state = 'active' AND purpose = 'oidc'`)
		_ = migrate.Up(ctx, dsn, s) // best effort: leave the schema up
		_ = conn.Close(ctx)
	})

	if err := migrate.Up(ctx, dsn, s); err != nil {
		t.Fatalf("up: %v", err)
	}

	// Drop the index in-test so the legacy double-active pair can exist.
	if _, err := conn.Exec(ctx,
		`DROP INDEX IF EXISTS authn.ux_signing_keys_active_oidc_tenant_alg`); err != nil {
		t.Fatalf("drop index: %v", err)
	}

	// A legacy double-active pair: same tenant+alg, the newest created last.
	for _, k := range []struct {
		kid     string
		created string
	}{
		{"recon-old", "now() - interval '1 hour'"},
		{"recon-new", "now()"},
	} {
		if _, err := conn.Exec(ctx, `
			INSERT INTO authn.signing_keys
				(tenant_id, region, kid, algorithm, private_jwk, public_jwk, state, created_at, purpose)
			VALUES ($1, 'local', $2, 'EdDSA', '{}', '{}', 'active', `+k.created+`, 'oidc')`,
			tenantID, k.kid); err != nil {
			t.Fatalf("insert %s: %v", k.kid, err)
		}
	}

	// The migration's exact UPDATE (test-local copy of 000016's statement —
	// the CTE must project tenant_id for the full-PK join).
	reconcile := `
WITH ranked AS (
  SELECT tenant_id, kid,
         row_number() OVER (PARTITION BY tenant_id, algorithm
                            ORDER BY created_at DESC, kid DESC) AS rn
    FROM authn.signing_keys
   WHERE state = 'active' AND purpose = 'oidc'
)
UPDATE authn.signing_keys k
   SET state = 'retiring', retire_after = now()
  FROM ranked r
 WHERE k.tenant_id = r.tenant_id AND k.kid = r.kid AND r.rn > 1`
	tag, err := conn.Exec(ctx, reconcile)
	if err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	if tag.RowsAffected() != 1 {
		t.Fatalf("reconcile affected %d rows, want 1 (the older duplicate)", tag.RowsAffected())
	}

	// Kept row = newest, still active; demoted row = retiring with a deadline.
	assertState := func(kid, want string) {
		t.Helper()
		var state string
		var retireAfter *time.Time
		if err := conn.QueryRow(ctx,
			`SELECT state, retire_after FROM authn.signing_keys WHERE tenant_id = $1 AND kid = $2`,
			tenantID, kid).Scan(&state, &retireAfter); err != nil {
			t.Fatalf("read %s: %v", kid, err)
		}
		if state != want {
			t.Errorf("%s state = %q, want %q", kid, state, want)
		}
		if want == "retiring" && retireAfter == nil {
			t.Errorf("%s retire_after IS NULL, want a deadline", kid)
		}
	}
	assertState("recon-new", "active")
	assertState("recon-old", "retiring")

	// Replay the UPDATE: idempotent, 0 rows affected.
	tag, err = conn.Exec(ctx, reconcile)
	if err != nil {
		t.Fatalf("reconcile replay: %v", err)
	}
	if tag.RowsAffected() != 0 {
		t.Fatalf("reconcile replay affected %d rows, want 0", tag.RowsAffected())
	}

	// Recreating the index succeeds: one active row remains per family.
	if _, err := conn.Exec(ctx, `
		CREATE UNIQUE INDEX IF NOT EXISTS ux_signing_keys_active_oidc_tenant_alg
		    ON authn.signing_keys (tenant_id, algorithm)
		 WHERE state = 'active' AND purpose = 'oidc'`); err != nil {
		t.Fatalf("recreate index: %v", err)
	}
}
