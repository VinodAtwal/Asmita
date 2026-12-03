//go:build integration

package keystore_test

import (
	"context"
	"errors"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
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
	rotated, err := keystore.RotateSAMLKey(ctx, pool, tenant, master, true, time.Minute, nil)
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

// --- 035 §4: the rotation drill (I1–I9) ---

// activeOIDCKids maps algorithm → kid for the tenant's active OIDC keys.
func activeOIDCKids(t *testing.T, pool *pgxpool.Pool, tenantID string) map[string]string {
	t.Helper()
	rows, err := pool.Query(context.Background(), `
		SELECT algorithm, kid FROM authn.signing_keys
		WHERE tenant_id = $1 AND state = 'active' AND purpose = 'oidc'`, tenantID)
	if err != nil {
		t.Fatalf("query active keys: %v", err)
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var alg, kid string
		if err := rows.Scan(&alg, &kid); err != nil {
			t.Fatalf("scan active key: %v", err)
		}
		out[alg] = kid
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("active key rows: %v", err)
	}
	return out
}

// keyRow reads one key's state, retire_after and created_at.
func keyRow(t *testing.T, pool *pgxpool.Pool, tenantID, kid string) (state string, retireAfter, createdAt *time.Time) {
	t.Helper()
	if err := pool.QueryRow(context.Background(), `
		SELECT state, retire_after, created_at FROM authn.signing_keys
		WHERE tenant_id = $1 AND kid = $2`, tenantID, kid).
		Scan(&state, &retireAfter, &createdAt); err != nil {
		t.Fatalf("read key %s: %v", kid, err)
	}
	return state, retireAfter, createdAt
}

// I1 (035 §4): Generate is family-scoped — same family returns the same kid,
// a second family is genuinely mintable, "" resolves to the default family,
// and an unknown algorithm fails before any lookup.
func TestGenerateIsFamilyScoped(t *testing.T) {
	dsn := testDSN(t)
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("pool: %v", err)
	}
	t.Cleanup(pool.Close)
	tenant := newTenant(t, pool)
	master := testMaster()

	ed, err := keystore.Generate(ctx, pool, tenant, master, "EdDSA")
	if err != nil {
		t.Fatalf("generate eddsa: %v", err)
	}
	if got := activeOIDCKids(t, pool, tenant.ID); len(got) != 1 {
		t.Fatalf("active rows after first generate = %d, want 1", len(got))
	}
	again, err := keystore.Generate(ctx, pool, tenant, master, "EdDSA")
	if err != nil {
		t.Fatalf("generate eddsa again: %v", err)
	}
	if again != ed {
		t.Fatalf("same family returned a different kid: %q then %q", ed, again)
	}
	def, err := keystore.Generate(ctx, pool, tenant, master, "")
	if err != nil {
		t.Fatalf("generate default family: %v", err)
	}
	if def != ed {
		t.Fatalf("Generate(\"\") = %q, want the default family kid %q", def, ed)
	}

	rs, err := keystore.Generate(ctx, pool, tenant, master, "RS256")
	if err != nil {
		t.Fatalf("generate rs256: %v", err)
	}
	if rs == ed {
		t.Fatal("the RS256 generate returned the EdDSA kid")
	}
	got := activeOIDCKids(t, pool, tenant.ID)
	if len(got) != 2 || got["EdDSA"] != ed || got["RS256"] != rs {
		t.Fatalf("active family map = %v, want {EdDSA:%s RS256:%s}", got, ed, rs)
	}

	if _, err := keystore.Generate(ctx, pool, tenant, master, "bogus"); !errors.Is(err, keystore.ErrUnsupportedAlg) {
		t.Fatalf("Generate(bogus) err = %v, want ErrUnsupportedAlg", err)
	}
}

// I2 (035 §4): concurrent Generate on one tenant+family settles on exactly one
// active row; every caller gets that row's kid (best-effort race coverage —
// I2b is the deterministic proof of the conflict branch).
func TestConcurrentGenerateSingleWinner(t *testing.T) {
	dsn := testDSN(t)
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("pool: %v", err)
	}
	t.Cleanup(pool.Close)
	tenant := newTenant(t, pool)
	master := testMaster()

	const n = 8
	kids := make([]string, n)
	errs := make([]error, n)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			kids[i], errs[i] = keystore.Generate(ctx, pool, tenant, master, "EdDSA")
		}(i)
	}
	close(start)
	wg.Wait()

	for i, err := range errs {
		if err != nil {
			t.Fatalf("goroutine %d: generate: %v", i, err)
		}
	}
	got := activeOIDCKids(t, pool, tenant.ID)
	if len(got) != 1 {
		t.Fatalf("active rows = %d (%v), want exactly 1", len(got), got)
	}
	for i, kid := range kids {
		if kid != got["EdDSA"] {
			t.Fatalf("goroutine %d kid = %q, want the winning row %q", i, kid, got["EdDSA"])
		}
	}
}

// I3 (035 §4): a scoped rotation touches only its family — the other family's
// row is byte-identical, the outgoing row retires with a grace deadline.
func TestRotateScopedLeavesOtherFamilyAlone(t *testing.T) {
	dsn := testDSN(t)
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("pool: %v", err)
	}
	t.Cleanup(pool.Close)
	tenant := newTenant(t, pool)
	master := testMaster()

	ed, err := keystore.Generate(ctx, pool, tenant, master, "EdDSA")
	if err != nil {
		t.Fatalf("generate eddsa: %v", err)
	}
	rs1, err := keystore.Generate(ctx, pool, tenant, master, "RS256")
	if err != nil {
		t.Fatalf("generate rs256: %v", err)
	}
	_, _, edCreated := keyRow(t, pool, tenant.ID, ed)

	kids, err := keystore.Rotate(ctx, pool, tenant, master, "RS256", false, time.Hour, nil)
	if err != nil {
		t.Fatalf("rotate rs256: %v", err)
	}
	if len(kids) != 1 {
		t.Fatalf("rotated kids = %v, want exactly 1", kids)
	}
	if kids[0] == rs1 {
		t.Fatal("the scoped rotation returned the outgoing kid")
	}

	// EdDSA row byte-identical (kid + created_at).
	edState, _, edCreated2 := keyRow(t, pool, tenant.ID, ed)
	if edState != keystore.StateActive {
		t.Fatalf("eddsa state after scoped rotate = %q, want active", edState)
	}
	if edCreated == nil || edCreated2 == nil || !edCreated.Equal(*edCreated2) {
		t.Fatalf("eddsa created_at changed: %v then %v", edCreated, edCreated2)
	}
	// Outgoing RS256 retires with a grace deadline in the future.
	rsState, rsRetire, _ := keyRow(t, pool, tenant.ID, rs1)
	if rsState != keystore.StateRetiring {
		t.Fatalf("outgoing rs256 state = %q, want retiring", rsState)
	}
	if rsRetire == nil || !rsRetire.After(time.Now()) {
		t.Fatalf("outgoing rs256 retire_after = %v, want a future deadline", rsRetire)
	}
	// The new RS256 is the family's active row.
	got := activeOIDCKids(t, pool, tenant.ID)
	if len(got) != 2 || got["EdDSA"] != ed || got["RS256"] != kids[0] {
		t.Fatalf("active family map = %v, want EdDSA unchanged + new RS256", got)
	}
}

// I10 (035 §4, critic F1 regression): a scoped rotation of a family the tenant
// does NOT have mints the REQUESTED family — never the default one. The
// pre-fix code fell through to defaultAlg, answered with the existing EdDSA
// kid and minted nothing (design §3.3: "mint it if the tenant has none").
func TestRotateScopedMintsAbsentFamily(t *testing.T) {
	dsn := testDSN(t)
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("pool: %v", err)
	}
	t.Cleanup(pool.Close)
	tenant := newTenant(t, pool)
	master := testMaster()

	ed, err := keystore.Generate(ctx, pool, tenant, master, "EdDSA")
	if err != nil {
		t.Fatalf("generate eddsa: %v", err)
	}
	_, _, edCreated := keyRow(t, pool, tenant.ID, ed)

	kids, err := keystore.Rotate(ctx, pool, tenant, master, "RS256", false, time.Hour, nil)
	if err != nil {
		t.Fatalf("rotate rs256 (absent family): %v", err)
	}
	if len(kids) != 1 {
		t.Fatalf("rotated kids = %v, want exactly 1", kids)
	}
	if kids[0] == ed {
		t.Fatalf("scoped mint returned the existing EdDSA kid %q", ed)
	}

	// The returned kid is a NEW active RS256 row.
	var alg string
	if err := pool.QueryRow(ctx, `
		SELECT algorithm FROM authn.signing_keys
		WHERE tenant_id = $1 AND kid = $2`, tenant.ID, kids[0]).Scan(&alg); err != nil {
		t.Fatalf("read minted key: %v", err)
	}
	mintState, mintRetire, _ := keyRow(t, pool, tenant.ID, kids[0])
	if alg != "RS256" || mintState != keystore.StateActive || mintRetire != nil {
		t.Fatalf("minted key = alg %q state %q retire %v, want RS256/active/nil", alg, mintState, mintRetire)
	}

	// EdDSA untouched: still active, created_at byte-identical.
	edState, _, edCreated2 := keyRow(t, pool, tenant.ID, ed)
	if edState != keystore.StateActive {
		t.Fatalf("eddsa state = %q, want active", edState)
	}
	if edCreated == nil || edCreated2 == nil || !edCreated.Equal(*edCreated2) {
		t.Fatalf("eddsa created_at changed: %v then %v", edCreated, edCreated2)
	}

	// One active row per family — nothing was retired by the mint.
	got := activeOIDCKids(t, pool, tenant.ID)
	if len(got) != 2 || got["EdDSA"] != ed || got["RS256"] != kids[0] {
		t.Fatalf("active family map = %v, want EdDSA untouched + minted RS256", got)
	}
}

// I4 (035 §4): alg="" rotates EVERY active family in one transaction — both
// kids change, in algorithm order, each family ends with exactly one active
// row and both outgoing rows retire.
func TestRotateAllFamilies(t *testing.T) {
	dsn := testDSN(t)
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("pool: %v", err)
	}
	t.Cleanup(pool.Close)
	tenant := newTenant(t, pool)
	master := testMaster()

	ed, err := keystore.Generate(ctx, pool, tenant, master, "EdDSA")
	if err != nil {
		t.Fatalf("generate eddsa: %v", err)
	}
	rs, err := keystore.Generate(ctx, pool, tenant, master, "RS256")
	if err != nil {
		t.Fatalf("generate rs256: %v", err)
	}

	kids, err := keystore.Rotate(ctx, pool, tenant, master, "", false, time.Hour, nil)
	if err != nil {
		t.Fatalf("rotate all: %v", err)
	}
	if len(kids) != 2 {
		t.Fatalf("rotated kids = %v, want exactly 2 (one per family)", kids)
	}
	// Ordered by algorithm: EdDSA before RS256.
	if kids[0] == ed || kids[1] == rs {
		t.Fatalf("kids = %v, want fresh kids (old: ed=%s rs=%s)", kids, ed, rs)
	}
	got := activeOIDCKids(t, pool, tenant.ID)
	if len(got) != 2 || got["EdDSA"] != kids[0] || got["RS256"] != kids[1] {
		t.Fatalf("active family map = %v, want the two new kids in order", got)
	}
	for _, old := range []string{ed, rs} {
		if state, _, _ := keyRow(t, pool, tenant.ID, old); state != keystore.StateRetiring {
			t.Fatalf("outgoing %s state = %q, want retiring", old, state)
		}
	}
}

// I5 (035 §4): alg="" on a tenant with no active key mints the default family
// (today's "first rotation creates the key" behavior).
func TestRotateWithoutKeysMintsDefaultFamily(t *testing.T) {
	dsn := testDSN(t)
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("pool: %v", err)
	}
	t.Cleanup(pool.Close)
	tenant := newTenant(t, pool)

	kids, err := keystore.Rotate(ctx, pool, tenant, testMaster(), "", false, time.Hour, nil)
	if err != nil {
		t.Fatalf("rotate: %v", err)
	}
	if len(kids) != 1 {
		t.Fatalf("rotated kids = %v, want exactly 1", kids)
	}
	got := activeOIDCKids(t, pool, tenant.ID)
	if len(got) != 1 || got["EdDSA"] != kids[0] {
		t.Fatalf("active family map = %v, want {EdDSA:%s}", got, kids[0])
	}
}

// I6 (035 §4): a forced rotation retires the outgoing key immediately —
// retire_after IS NULL — and the KeySet-shaped SELECT (active+retiring) never
// returns it, so containment has no TTL window.
func TestForceRotationRemovesKeyFromKeySetImmediately(t *testing.T) {
	dsn := testDSN(t)
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("pool: %v", err)
	}
	t.Cleanup(pool.Close)
	tenant := newTenant(t, pool)
	master := testMaster()

	old, err := keystore.Generate(ctx, pool, tenant, master, "EdDSA")
	if err != nil {
		t.Fatalf("generate: %v", err)
	}
	kids, err := keystore.Rotate(ctx, pool, tenant, master, "", true, 0, nil)
	if err != nil {
		t.Fatalf("force rotate: %v", err)
	}
	if len(kids) != 1 {
		t.Fatalf("rotated kids = %v, want exactly 1", kids)
	}
	state, retireAfter, _ := keyRow(t, pool, tenant.ID, old)
	if state != keystore.StateRetired {
		t.Fatalf("outgoing state = %q, want retired", state)
	}
	if retireAfter != nil {
		t.Fatalf("forced outgoing retire_after = %v, want NULL", retireAfter)
	}
	// The JWKS-shaped query (opstorage.KeySet: active + retiring, purpose oidc).
	rows, err := pool.Query(ctx, `
		SELECT kid FROM authn.signing_keys
		WHERE tenant_id = $1 AND state IN ('active','retiring') AND purpose = 'oidc'
		ORDER BY created_at`, tenant.ID)
	if err != nil {
		t.Fatalf("keyset query: %v", err)
	}
	defer rows.Close()
	published := map[string]bool{}
	for rows.Next() {
		var kid string
		if err := rows.Scan(&kid); err != nil {
			t.Fatalf("scan keyset: %v", err)
		}
		published[kid] = true
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("keyset rows: %v", err)
	}
	if published[old] {
		t.Fatal("the force-retired key is still published in the key set")
	}
	if !published[kids[0]] {
		t.Fatal("the fresh key is missing from the key set")
	}
}

// I7 (035 §4): the rotation prune sweeps expired retiring rows (including a
// §3.1 demoted duplicate's shape) and leaves unexpired ones alone.
func TestRotationPruneSweepsExpiredRetiringOnly(t *testing.T) {
	dsn := testDSN(t)
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("pool: %v", err)
	}
	t.Cleanup(pool.Close)
	tenant := newTenant(t, pool)
	master := testMaster()

	if _, err := keystore.Generate(ctx, pool, tenant, master, "EdDSA"); err != nil {
		t.Fatalf("generate: %v", err)
	}
	// An expired retiring row (the demoted-duplicate shape: retire_after already
	// past) and an unexpired one (a grace-period outgoing key).
	expired := "t" + tenant.ID + "-expired"
	live := "t" + tenant.ID + "-live"
	for _, k := range []struct {
		kid  string
		secs float64
	}{{expired, -2}, {live, 3600}} {
		if _, err := pool.Exec(ctx, `
			INSERT INTO authn.signing_keys
				(tenant_id, region, kid, algorithm, private_jwk, public_jwk, state, retire_after, purpose)
			VALUES ($1, 'local', $2, 'EdDSA', '{}', '{}', 'retiring', now() + make_interval(secs => $3), 'oidc')`,
			tenant.ID, k.kid, k.secs); err != nil {
			t.Fatalf("insert %s: %v", k.kid, err)
		}
	}

	if _, err := keystore.Rotate(ctx, pool, tenant, master, "", false, time.Hour, nil); err != nil {
		t.Fatalf("rotate: %v", err)
	}
	var expiredCount, liveCount int
	if err := pool.QueryRow(ctx,
		`SELECT count(*) FROM authn.signing_keys WHERE tenant_id = $1 AND kid = $2`,
		tenant.ID, expired).Scan(&expiredCount); err != nil {
		t.Fatalf("count expired: %v", err)
	}
	if err := pool.QueryRow(ctx,
		`SELECT count(*) FROM authn.signing_keys WHERE tenant_id = $1 AND kid = $2`,
		tenant.ID, live).Scan(&liveCount); err != nil {
		t.Fatalf("count live: %v", err)
	}
	if expiredCount != 0 {
		t.Fatal("the expired retiring row survived the rotation prune")
	}
	if liveCount != 1 {
		t.Fatal("the unexpired retiring row was pruned early")
	}
}

// I8 (035 §4): the invariant index rejects a second active row for an existing
// tenant+family with 23505, while a second family inserts cleanly.
func TestActiveKeyInvariantEnforced(t *testing.T) {
	dsn := testDSN(t)
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("pool: %v", err)
	}
	t.Cleanup(pool.Close)
	tenant := newTenant(t, pool)

	if _, err := keystore.Generate(ctx, pool, tenant, testMaster(), "EdDSA"); err != nil {
		t.Fatalf("generate: %v", err)
	}
	_, err = pool.Exec(ctx, `
		INSERT INTO authn.signing_keys
			(tenant_id, region, kid, algorithm, private_jwk, public_jwk, state, purpose)
		VALUES ($1, 'local', $2, 'EdDSA', '{}', '{}', 'active', 'oidc')`,
		tenant.ID, "t"+tenant.ID+"-dup")
	if err == nil {
		t.Fatal("second active EdDSA row accepted, want a unique violation")
	}
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "23505" {
		t.Fatalf("second active row err = %v, want SQLSTATE 23505", err)
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO authn.signing_keys
			(tenant_id, region, kid, algorithm, private_jwk, public_jwk, state, purpose)
		VALUES ($1, 'local', $2, 'RS256', '{}', '{}', 'active', 'oidc')`,
		tenant.ID, "t"+tenant.ID+"-rs"); err != nil {
		t.Fatalf("second family insert: %v", err)
	}
}

// I9 (035 §4): concurrent all-family rotations settle without a 23505 — the
// invariant-level assertion is one active key per family, no error, and every
// returned kid exists (concurrent runs may cascade-rotate).
func TestConcurrentRotateKeepsInvariant(t *testing.T) {
	dsn := testDSN(t)
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("pool: %v", err)
	}
	t.Cleanup(pool.Close)
	tenant := newTenant(t, pool)
	master := testMaster()

	if _, err := keystore.Generate(ctx, pool, tenant, master, "EdDSA"); err != nil {
		t.Fatalf("generate eddsa: %v", err)
	}
	if _, err := keystore.Generate(ctx, pool, tenant, master, "RS256"); err != nil {
		t.Fatalf("generate rs256: %v", err)
	}

	const n = 2
	kids := make([][]string, n)
	errs := make([]error, n)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			kids[i], errs[i] = keystore.Rotate(ctx, pool, tenant, master, "", false, time.Hour, nil)
		}(i)
	}
	close(start)
	wg.Wait()

	for i, err := range errs {
		if err != nil {
			t.Fatalf("rotator %d: %v", i, err)
		}
	}
	got := activeOIDCKids(t, pool, tenant.ID)
	if len(got) != 2 {
		t.Fatalf("active families = %v, want exactly 2 (one key per family)", got)
	}
	for i, ks := range kids {
		if len(ks) != 2 {
			t.Fatalf("rotator %d returned %v, want one kid per family", i, ks)
		}
		for _, kid := range ks {
			var exists bool
			if err := pool.QueryRow(ctx,
				`SELECT count(*) > 0 FROM authn.signing_keys WHERE tenant_id = $1 AND kid = $2`,
				tenant.ID, kid).Scan(&exists); err != nil {
				t.Fatalf("check kid %s: %v", kid, err)
			}
			if !exists {
				t.Fatalf("rotator %d returned a kid that is not in the database: %s", i, kid)
			}
		}
	}
}
