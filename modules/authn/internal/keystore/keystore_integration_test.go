//go:build integration

package keystore_test

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/VinodAtwal/Asmita/libs/tenancy"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/keystore"
)

// The dedicated SAML SP key (D031 D13 as amended 2026-10-22): the SP has its
// own RSA key with its own lifecycle, and the tenant's OIDC key is untouched.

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

func testMaster() keystore.MasterKey {
	var m keystore.MasterKey
	for i := range m {
		m[i] = byte(i + 1)
	}
	return m
}

func newTenant(t *testing.T, pool *pgxpool.Pool) tenancy.Tenant {
	t.Helper()
	tenant := tenancy.Tenant{ID: uuid.NewString(), Region: "local"}
	t.Cleanup(func() {
		c := context.Background()
		_, _ = pool.Exec(c, `DELETE FROM authn.signing_keys WHERE tenant_id = $1`, tenant.ID)
	})
	return tenant
}

// The SP key is created on demand and is idempotent; the tenant's OIDC key
// keeps the platform default (EdDSA) — the two never interfere.
func TestEnsureSAMLKeyIsIdempotentAndIndependent(t *testing.T) {
	dsn := testDSN(t)
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("pool: %v", err)
	}
	t.Cleanup(pool.Close)
	tenant := newTenant(t, pool)
	master := testMaster()

	oidcKid, err := keystore.Generate(ctx, pool, tenant, master, "EdDSA")
	if err != nil {
		t.Fatalf("generate oidc key: %v", err)
	}
	spKid, err := keystore.EnsureSAMLKey(ctx, pool, tenant, master)
	if err != nil {
		t.Fatalf("ensure sp key: %v", err)
	}
	if spKid == oidcKid {
		t.Fatal("the sp key must not be the tenant's oidc key")
	}
	again, err := keystore.EnsureSAMLKey(ctx, pool, tenant, master)
	if err != nil {
		t.Fatalf("ensure sp key (again): %v", err)
	}
	if again != spKid {
		t.Fatalf("ensure sp key is not idempotent: %q then %q", spKid, again)
	}

	// The SP key is RSA and carries a certificate; the OIDC key does not.
	var alg, purpose string
	var cert *string
	if err := pool.QueryRow(ctx, `
		SELECT algorithm, purpose, certificate_pem FROM authn.signing_keys
		WHERE tenant_id = $1 AND kid = $2`, tenant.ID, spKid).Scan(&alg, &purpose, &cert); err != nil {
		t.Fatalf("read sp key: %v", err)
	}
	if alg != "RS256" {
		t.Fatalf("sp key algorithm = %q, want RS256", alg)
	}
	if purpose != keystore.PurposeSAML {
		t.Fatalf("sp key purpose = %q, want %q", purpose, keystore.PurposeSAML)
	}
	if cert == nil || *cert == "" {
		t.Fatal("the sp key carries no certificate")
	}
	var oidcPurpose string
	var oidcCert *string
	if err := pool.QueryRow(ctx, `
		SELECT purpose, certificate_pem FROM authn.signing_keys
		WHERE tenant_id = $1 AND kid = $2`, tenant.ID, oidcKid).Scan(&oidcPurpose, &oidcCert); err != nil {
		t.Fatalf("read oidc key: %v", err)
	}
	if oidcPurpose != keystore.PurposeOIDC {
		t.Fatalf("oidc key purpose = %q, want %q", oidcPurpose, keystore.PurposeOIDC)
	}
	if oidcCert != nil && *oidcCert != "" {
		t.Fatal("the oidc key must not carry an sp certificate")
	}

	// The SP material is the SP key's, and it is RSA.
	material, err := keystore.ActiveSigningMaterial(ctx, pool, tenant, master)
	if err != nil {
		t.Fatalf("active signing material: %v", err)
	}
	if material.KID != spKid {
		t.Fatalf("material kid = %q, want %q", material.KID, spKid)
	}
	if material.Cert == nil {
		t.Fatal("material carries no certificate")
	}
}

// Rotating the SP key leaves the tenant's OIDC key alone.
func TestRotateSAMLKeyLeavesOIDCKeyAlone(t *testing.T) {
	dsn := testDSN(t)
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("pool: %v", err)
	}
	t.Cleanup(pool.Close)
	tenant := newTenant(t, pool)
	master := testMaster()

	oidcKid, err := keystore.Generate(ctx, pool, tenant, master, "EdDSA")
	if err != nil {
		t.Fatalf("generate oidc key: %v", err)
	}
	first, err := keystore.EnsureSAMLKey(ctx, pool, tenant, master)
	if err != nil {
		t.Fatalf("ensure sp key: %v", err)
	}
	rotated, err := keystore.RotateSAMLKey(ctx, pool, tenant, master, true, time.Minute)
	if err != nil {
		t.Fatalf("rotate sp key: %v", err)
	}
	if rotated == first {
		t.Fatal("the rotation returned the outgoing sp key")
	}
	var state string
	if err := pool.QueryRow(ctx, `
		SELECT state FROM authn.signing_keys WHERE tenant_id = $1 AND kid = $2`, tenant.ID, first).Scan(&state); err != nil {
		t.Fatalf("read retired key: %v", err)
	}
	if state != keystore.StateRetired {
		t.Fatalf("outgoing sp key state = %q, want %q", state, keystore.StateRetired)
	}
	var oidcState string
	if err := pool.QueryRow(ctx, `
		SELECT state FROM authn.signing_keys WHERE tenant_id = $1 AND kid = $2`, tenant.ID, oidcKid).Scan(&oidcState); err != nil {
		t.Fatalf("read oidc key: %v", err)
	}
	if oidcState != keystore.StateActive {
		t.Fatalf("the oidc key state = %q after an sp rotation, want %q", oidcState, keystore.StateActive)
	}
}

// A tenant with no SP key has no SP material (fail-closed): the SP surface
// answers "unavailable" rather than signing with the OIDC key.
func TestActiveSigningMaterialWithoutSPKey(t *testing.T) {
	dsn := testDSN(t)
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("pool: %v", err)
	}
	t.Cleanup(pool.Close)
	tenant := newTenant(t, pool)

	if _, err := keystore.Generate(ctx, pool, tenant, testMaster(), "EdDSA"); err != nil {
		t.Fatalf("generate oidc key: %v", err)
	}
	if _, err := keystore.ActiveSigningMaterial(ctx, pool, tenant, testMaster()); err == nil {
		t.Fatal("err = nil, want the SP material to be unavailable without an SP key")
	}
}
