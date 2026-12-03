//go:build integration

package authn_test

import (
	"context"
	"encoding/json"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/VinodAtwal/Asmita/libs/tenancy"
	"github.com/VinodAtwal/Asmita/modules/authn"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/keystore"
)

// Module-level proofs for M2.1 that need the authn schema but no HTTP: the
// signing-key lifecycle (D016 §8 #3) and RLS isolation of the authn tables (#7).

func testDSN(t *testing.T) string {
	t.Helper()
	if os.Getenv("DATABASE_URL") == "" && os.Getenv("CI") == "" {
		t.Skip("DATABASE_URL unset; skipping integration test")
	}
	if d := os.Getenv("DATABASE_URL"); d != "" {
		return d
	}
	return "postgres://asmita:asmita@localhost:5432/asmita?sslmode=disable"
}

func masterKey() [32]byte {
	var k [32]byte
	for i := range k {
		k[i] = byte(0x40 + i)
	}
	return k
}

func seedClient(id string) authn.SeedClient {
	return authn.SeedClient{ClientID: id, AppType: "spa", RedirectURIs: []string{"https://client.test/cb"}}
}

func cleanup(t *testing.T, sys *pgxpool.Pool, ids ...string) {
	t.Helper()
	for _, id := range ids {
		for _, q := range []string{
			`DELETE FROM authn.refresh_tokens WHERE tenant_id = $1`,
			`DELETE FROM authn.access_tokens WHERE tenant_id = $1`,
			`DELETE FROM authn.auth_codes WHERE tenant_id = $1`,
			`DELETE FROM authn.auth_requests WHERE tenant_id = $1`,
			`DELETE FROM authn.clients WHERE tenant_id = $1`,
			`DELETE FROM authn.signing_keys WHERE tenant_id = $1`,
			`DELETE FROM authn.tenant_token_policy WHERE tenant_id = $1`,
		} {
			if _, err := sys.Exec(context.Background(), q, id); err != nil {
				t.Logf("cleanup %q: %v", q, err)
			}
		}
	}
}

func keyState(t *testing.T, owner *pgxpool.Pool, tenantID, state string) int {
	t.Helper()
	var n int
	if err := owner.QueryRow(context.Background(),
		`SELECT count(*) FROM authn.signing_keys WHERE tenant_id = $1 AND state = $2`, tenantID, state).Scan(&n); err != nil {
		t.Fatalf("count %s keys: %v", state, err)
	}
	return n
}

// D016 §8 #3: seed installs one active key; rotation retires the outgoing key
// (retiring under grace, retired on force) and installs a fresh active key. The
// private JWK decrypts only under the configured master (fail closed).
func TestSigningKeyLifecycle(t *testing.T) {
	dsn := testDSN(t)
	owner, err := pgxpool.New(context.Background(), dsn)
	if err != nil {
		t.Fatalf("owner pool: %v", err)
	}
	defer owner.Close()
	sys, err := tenancy.NewSystemPool(context.Background(), envOr("SYSTEM_DATABASE_URL", dsn))
	if err != nil {
		t.Fatalf("system pool: %v", err)
	}
	defer sys.Close()

	ctx := context.Background()
	tenant := tenancy.Tenant{ID: uuid.NewString(), Region: "r1"}
	defer cleanup(t, sys, tenant.ID)
	master := masterKey()

	if err := authn.Seed(ctx, sys, authn.SeedConfig{
		Tenant: tenant, SigningAlg: "EdDSA", Clients: []authn.SeedClient{seedClient("life-1")},
	}, master); err != nil {
		t.Fatalf("seed: %v", err)
	}
	if n := keyState(t, owner, tenant.ID, "active"); n != 1 {
		t.Fatalf("active keys after seed = %d, want 1", n)
	}

	// The stored private JWK is sealed and decryptable only with the master.
	var kid, alg, sealed, public string
	if err := owner.QueryRow(ctx, `
		SELECT kid, algorithm, private_jwk, public_jwk FROM authn.signing_keys
		WHERE tenant_id = $1 AND state = 'active'`, tenant.ID).Scan(&kid, &alg, &sealed, &public); err != nil {
		t.Fatalf("read active key: %v", err)
	}
	if alg != "EdDSA" {
		t.Errorf("algorithm = %q, want EdDSA", alg)
	}
	plain, err := keystore.DecryptPrivate(keystore.MasterKey(master), sealed)
	if err != nil {
		t.Fatalf("decrypt private key: %v", err)
	}
	var jwk struct {
		Kid string `json:"kid"`
	}
	if err := json.Unmarshal(plain, &jwk); err != nil {
		t.Fatalf("private JWK not JSON: %v", err)
	}
	if jwk.Kid != "" && jwk.Kid != tenantIDKey(t, owner, tenant.ID) {
		t.Errorf("private JWK kid = %q", jwk.Kid)
	}
	if _, err := keystore.DecryptPrivate(fillKey(0x90), mustSealed(t, owner, tenant.ID)); err == nil {
		t.Error("private JWK decrypted under a foreign master key")
	}

	// Graceful rotation: outgoing key retires, a new key goes active.
	if _, err := authn.RotateSigningKey(ctx, sys, tenant, master, "", false, time.Hour, nil); err != nil {
		t.Fatalf("rotate (grace): %v", err)
	}
	if got := keyState(t, owner, tenant.ID, "active"); got != 1 {
		t.Errorf("active after grace rotation = %d, want 1", got)
	}
	if got := keyState(t, owner, tenant.ID, "retiring"); got != 1 {
		t.Errorf("retiring after grace rotation = %d, want 1", got)
	}

	// Forced rotation retires the current key outright.
	if _, err := authn.RotateSigningKey(ctx, sys, tenant, master, "", true, 0, nil); err != nil {
		t.Fatalf("rotate (force): %v", err)
	}
	if got := keyState(t, owner, tenant.ID, "active"); got != 1 {
		t.Errorf("active after force rotation = %d, want 1", got)
	}
	if got := keyState(t, owner, tenant.ID, "retired"); got != 1 {
		t.Errorf("retired after force rotation = %d, want 1", got)
	}
}

// D016 §8 #7: a tenant_app session sees only its own authn rows, and an insert
// naming another tenant is refused by RLS.
func TestAuthnRLSIsolation(t *testing.T) {
	dsn := testDSN(t)
	ctx := context.Background()
	owner, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("owner pool: %v", err)
	}
	defer owner.Close()
	sys, err := tenancy.NewSystemPool(ctx, envOr("SYSTEM_DATABASE_URL", dsn))
	if err != nil {
		t.Fatalf("system pool: %v", err)
	}
	defer sys.Close()

	t1 := tenancy.Tenant{ID: uuid.NewString(), Region: "r1"}
	t2 := tenancy.Tenant{ID: uuid.NewString(), Region: "r1"}
	defer cleanup(t, sys, t1.ID, t2.ID)
	master := masterKey()
	for _, tc := range []struct {
		t   tenancy.Tenant
		cid string
	}{{t1, "iso-a"}, {t2, "iso-b"}} {
		if err := authn.Seed(ctx, sys, authn.SeedConfig{
			Tenant: tc.t, SigningAlg: "EdDSA", Clients: []authn.SeedClient{seedClient(tc.cid)},
		}, master); err != nil {
			t.Fatalf("seed %s: %v", tc.cid, err)
		}
	}

	user, err := tenancy.NewTenantPool(ctx, envOr("TENANT_DATABASE_URL", dsn))
	if err != nil {
		t.Fatalf("tenant pool: %v", err)
	}
	defer user.Close()

	tx, err := tenancy.Begin(ctx, user, t1)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var seen int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM authn.clients`).Scan(&seen); err != nil {
		t.Fatalf("select clients: %v", err)
	}
	if seen != 1 {
		t.Errorf("tenant_app sees %d clients, want 1 (its own)", seen)
	}
	var cross int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM authn.clients WHERE client_id = $1`, "iso-b").Scan(&cross); err != nil {
		t.Fatalf("select cross client: %v", err)
	}
	if cross != 0 {
		t.Errorf("tenant_app sees another tenant's client")
	}
	var keys int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM authn.signing_keys`).Scan(&keys); err != nil {
		t.Fatalf("select keys: %v", err)
	}
	if keys != 1 {
		t.Errorf("tenant_app sees %d signing keys, want 1", keys)
	}

	// An insert naming the other tenant must be refused by the RLS WITH CHECK.
	_, err = tx.Exec(ctx, `
		INSERT INTO authn.auth_requests
			(tenant_id, region, id, client_id, scopes, response_type, redirect_uri, expires_at)
		VALUES ($1, 'r1', $2, 'iso-b', '{openid}', 'code', 'https://client.test/cb', now() + interval '5 min')`,
		t2.ID, uuid.NewString())
	if err == nil {
		t.Error("cross-tenant insert into authn.auth_requests was allowed")
	}
}

func tenantIDKey(t *testing.T, owner *pgxpool.Pool, tenantID string) string {
	t.Helper()
	var kid string
	if err := owner.QueryRow(context.Background(),
		`SELECT kid FROM authn.signing_keys WHERE tenant_id = $1 AND state = 'active'`, tenantID).Scan(&kid); err != nil {
		t.Fatalf("read active kid: %v", err)
	}
	return kid
}

func mustSealed(t *testing.T, owner *pgxpool.Pool, tenantID string) string {
	t.Helper()
	var sealed string
	if err := owner.QueryRow(context.Background(),
		`SELECT private_jwk FROM authn.signing_keys WHERE tenant_id = $1 AND state = 'active'`, tenantID).Scan(&sealed); err != nil {
		t.Fatalf("read sealed key: %v", err)
	}
	return sealed
}

func fillKey(seed byte) keystore.MasterKey {
	var k keystore.MasterKey
	for i := range k {
		k[i] = seed + byte(i)
	}
	return k
}

// envOr mirrors the composition root's optional-env helper for the test.
func envOr(k, dflt string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return dflt
}
