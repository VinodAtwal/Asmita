//go:build integration

package credentials

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"log/slog"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/VinodAtwal/Asmita/libs/ids"
	"github.com/VinodAtwal/Asmita/libs/spi"
	"github.com/VinodAtwal/Asmita/libs/tenancy"
	"github.com/VinodAtwal/Asmita/modules/directory/internal/hasher"
	"github.com/jackc/pgx/v5/pgxpool"
)

// init registers the shipped default hashers for this test binary (each
// +integration package is its own binary — no double registration; D011 §3.3).
func init() {
	if err := hasher.Register(hasher.ConfigDefault()); err != nil {
		panic(err)
	}
}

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

func mustID(t *testing.T) string {
	t.Helper()
	id, err := ids.New()
	if err != nil {
		t.Fatalf("ids.New: %v", err)
	}
	return id
}

func seedTenant(t *testing.T, pool *pgxpool.Pool, id, name, region string) {
	t.Helper()
	if _, err := pool.Exec(context.Background(),
		"INSERT INTO directory.tenants (id, name, region, slug) VALUES ($1,$2,$3,$4)",
		id, name, region, "t-"+strings.ReplaceAll(id, "-", "")); err != nil {
		t.Fatalf("seed tenant %s: %v", name, err)
	}
}

func seedUser(t *testing.T, pool *pgxpool.Pool, tenantID, region string) string {
	t.Helper()
	id := mustID(t)
	email := "u+" + strings.ReplaceAll(id, "-", "")[:16] + "@example.com"
	if _, err := pool.Exec(context.Background(),
		"INSERT INTO directory.users (id, tenant_id, region, email, name) VALUES ($1,$2,$3,$4,$5)",
		id, tenantID, region, email, "Test User"); err != nil {
		t.Fatalf("seed user: %v", err)
	}
	return id
}

// markerHasher is a swapped-in provider for the override proof (§5 test 20).
type markerHasher struct{}

func (markerHasher) HashPassword(pw []byte) (string, error) {
	return "$marker$" + base64.RawStdEncoding.EncodeToString(pw), nil
}

func (markerHasher) VerifyPassword(enc string, pw []byte) (bool, error) {
	return enc == "$marker$"+base64.RawStdEncoding.EncodeToString(pw), nil
}

func TestCredentialsStore(t *testing.T) {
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

	tA, tB, tBad, tNull := mustID(t), mustID(t), mustID(t), mustID(t)
	t.Cleanup(func() {
		_, _ = sys.Exec(ctx, "DELETE FROM directory.credentials WHERE tenant_id = ANY($1)", []string{tA, tB, tBad, tNull})
		_, _ = sys.Exec(ctx, "DELETE FROM directory.identifiers WHERE tenant_id = ANY($1)", []string{tA, tB, tBad, tNull})
		_, _ = sys.Exec(ctx, "DELETE FROM directory.users WHERE tenant_id = ANY($1)", []string{tA, tB, tBad, tNull})
		_, _ = sys.Exec(ctx, "DELETE FROM directory.tenants WHERE id::text = ANY($1)", []string{tA, tB, tBad, tNull})
	})
	seedTenant(t, sys, tA, "cred-alpha-"+tA[:8], "eu")
	seedTenant(t, sys, tB, "cred-beta-"+tB[:8], "us")
	seedTenant(t, sys, tBad, "cred-bad-"+tBad[:8], "eu")
	seedTenant(t, sys, tNull, "cred-null-"+tNull[:8], "eu")
	uA := seedUser(t, sys, tA, "eu")
	seedUser(t, sys, tB, "us")
	uBad := seedUser(t, sys, tBad, "eu")
	uNull := seedUser(t, sys, tNull, "eu")

	// Force the malformed policy documents through the instance-job pool.
	if _, err := sys.Exec(ctx, "UPDATE directory.tenants SET password_policy = $2::jsonb WHERE id = $1", tBad, `["not-an-object"]`); err != nil {
		t.Fatalf("set bad policy: %v", err)
	}
	if _, err := sys.Exec(ctx, "UPDATE directory.tenants SET password_policy = $2::jsonb WHERE id = $1", tNull, `{"min_length":null}`); err != nil {
		t.Fatalf("set null policy: %v", err)
	}

	count := func(tenantID, userID string) int {
		t.Helper()
		var n int
		if err := sys.QueryRow(ctx, "SELECT count(*) FROM directory.credentials WHERE tenant_id=$1 AND user_id=$2", tenantID, userID).Scan(&n); err != nil {
			t.Fatalf("count: %v", err)
		}
		return n
	}

	t.Run("set-verify", func(t *testing.T) {
		pw := []byte("correct horse battery staple")
		if err := store.SetPassword(ctx, tA, "eu", uA, pw); err != nil {
			t.Fatalf("SetPassword: %v", err)
		}
		ok, err := store.Verify(ctx, tA, uA, []byte("correct horse battery staple"))
		if err != nil || !ok {
			t.Fatalf("Verify = %v, %v; want true, nil", ok, err)
		}
	})

	t.Run("verify-wrong", func(t *testing.T) {
		ok, err := store.Verify(ctx, tA, uA, []byte("wrong password"))
		if err != nil || ok {
			t.Fatalf("Verify(wrong) = %v, %v; want false, nil", ok, err)
		}
	})

	t.Run("rotation-overwrites", func(t *testing.T) {
		uRot := seedUser(t, sys, tA, "eu")
		if err := store.SetPassword(ctx, tA, "eu", uRot, []byte("first-password-12")); err != nil {
			t.Fatalf("SetPassword A: %v", err)
		}
		var before time.Time
		if err := sys.QueryRow(ctx, "SELECT updated_at FROM directory.credentials WHERE tenant_id=$1 AND user_id=$2", tA, uRot).Scan(&before); err != nil {
			t.Fatal(err)
		}
		time.Sleep(5 * time.Millisecond)
		if err := store.SetPassword(ctx, tA, "eu", uRot, []byte("second-password-12")); err != nil {
			t.Fatalf("SetPassword B: %v", err)
		}
		if n := count(tA, uRot); n != 1 {
			t.Fatalf("credential rows = %d, want 1 (rotation overwrites)", n)
		}
		if ok, _ := store.Verify(ctx, tA, uRot, []byte("first-password-12")); ok {
			t.Fatal("superseded password still verifies — hash retained")
		}
		if ok, err := store.Verify(ctx, tA, uRot, []byte("second-password-12")); err != nil || !ok {
			t.Fatalf("rotated password Verify = %v, %v; want true, nil", ok, err)
		}
		var after time.Time
		if err := sys.QueryRow(ctx, "SELECT updated_at FROM directory.credentials WHERE tenant_id=$1 AND user_id=$2", tA, uRot).Scan(&after); err != nil {
			t.Fatal(err)
		}
		if !after.After(before) {
			t.Fatalf("updated_at did not advance: %v -> %v", before, after)
		}
	})

	t.Run("policy-denials", func(t *testing.T) {
		u := seedUser(t, sys, tA, "eu")
		if err := store.SetPassword(ctx, tA, "eu", u, []byte("short")); !errors.Is(err, ErrTooShort) {
			t.Fatalf("short password err = %v, want ErrTooShort", err)
		}
		if n := count(tA, u); n != 0 {
			t.Fatalf("rejected password wrote a row (count %d)", n)
		}
		if err := store.SetPassword(ctx, tBad, "eu", uBad, []byte("correct horse battery staple")); !errors.Is(err, ErrInvalidPolicy) {
			t.Fatalf("non-object policy err = %v, want ErrInvalidPolicy", err)
		}
		if n := count(tBad, uBad); n != 0 {
			t.Fatalf("non-object policy wrote a row (count %d)", n)
		}
		if err := store.SetPassword(ctx, tNull, "eu", uNull, []byte("correct horse battery staple")); !errors.Is(err, ErrInvalidPolicy) {
			t.Fatalf("null policy err = %v, want ErrInvalidPolicy", err)
		}
		if n := count(tNull, uNull); n != 0 {
			t.Fatalf("null policy wrote a row (count %d)", n)
		}
	})

	t.Run("missing-tenant", func(t *testing.T) {
		missing := mustID(t)
		err := store.SetPassword(ctx, missing, "eu", mustID(t), []byte("correct horse battery staple"))
		if !errors.Is(err, ErrNoTenant) {
			t.Fatalf("missing tenant err = %v, want ErrNoTenant", err)
		}
	})

	t.Run("remove", func(t *testing.T) {
		u := seedUser(t, sys, tA, "eu")
		if err := store.SetPassword(ctx, tA, "eu", u, []byte("temp-password-12345")); err != nil {
			t.Fatal(err)
		}
		if err := store.Remove(ctx, tA, u); err != nil {
			t.Fatalf("Remove: %v", err)
		}
		if n := count(tA, u); n != 0 {
			t.Fatalf("rows after Remove = %d, want 0", n)
		}
		ok, err := store.Verify(ctx, tA, u, []byte("temp-password-12345"))
		if !errors.Is(err, ErrNoCredential) || ok {
			t.Fatalf("Verify after Remove = %v, %v; want false, ErrNoCredential", ok, err)
		}
	})

	t.Run("isolation", func(t *testing.T) {
		// uA holds a credential; tenant B must neither see nor verify it.
		if ok, _ := store.Verify(ctx, tB, uA, []byte("correct horse battery staple")); ok {
			t.Fatal("cross-tenant Verify returned true")
		}
		ok, err := store.Verify(ctx, tB, uA, nil)
		if !errors.Is(err, ErrNoCredential) || ok {
			t.Fatalf("cross-tenant Verify = %v, %v; want false, ErrNoCredential (RLS)", ok, err)
		}
	})

	t.Run("grant-matrix", func(t *testing.T) {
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
		for _, table := range []string{"credentials", "identifiers"} {
			for _, priv := range []string{"SELECT", "INSERT", "UPDATE", "DELETE"} {
				check("tenant_app", table, priv, true)
			}
			for _, priv := range []string{"SELECT", "INSERT", "UPDATE", "DELETE", "TRUNCATE", "REFERENCES", "TRIGGER"} {
				check("system_batch", table, priv, true)
			}
		}
	})

	t.Run("override-proof", func(t *testing.T) {
		// Registration assertion (after init ran hasher.Register).
		if h, err := spi.LookupHasher("argon2id"); err != nil || h == nil {
			t.Fatalf("LookupHasher(argon2id) = %v, %v", h, err)
		}
		h, err := spi.DefaultHasher()
		if err != nil || h == nil {
			t.Fatalf("DefaultHasher() = %v, %v", h, err)
		}
		enc, err := h.HashPassword([]byte("round-trip-baseline"))
		if err != nil {
			t.Fatal(err)
		}
		if ok, err := h.VerifyPassword(enc, []byte("round-trip-baseline")); err != nil || !ok {
			t.Fatalf("registered default round-trip = %v, %v", ok, err)
		}

		if err := spi.RegisterHasher("marker", markerHasher{}); err != nil {
			t.Fatalf("RegisterHasher(marker): %v", err)
		}
		if err := spi.SetDefaultHasher("marker"); err != nil {
			t.Fatalf("SetDefaultHasher(marker): %v", err)
		}
		defer func() { _ = spi.SetDefaultHasher("argon2id") }()

		u := seedUser(t, sys, tA, "eu")
		if err := store.SetPassword(ctx, tA, "eu", u, []byte("swapped-provider-pw")); err != nil {
			t.Fatalf("SetPassword under marker: %v", err)
		}
		var stored string
		if err := sys.QueryRow(ctx, "SELECT phc_hash FROM directory.credentials WHERE tenant_id=$1 AND user_id=$2", tA, u).Scan(&stored); err != nil {
			t.Fatal(err)
		}
		if !strings.HasPrefix(stored, "$marker$") {
			t.Fatalf("stored hash = %q, want $marker$ prefix (override not used)", stored)
		}
		ok, err := store.Verify(ctx, tA, u, []byte("swapped-provider-pw"))
		if err != nil || !ok {
			t.Fatalf("Verify under swapped provider = %v, %v; want true, nil", ok, err)
		}
	})

	t.Run("secret-absence", func(t *testing.T) {
		var buf bytes.Buffer
		logger := slog.New(slog.NewTextHandler(&buf, nil))

		u := seedUser(t, sys, tA, "eu")
		const secret = "hunter2-never-logged"
		if err := store.SetPassword(ctx, tA, "eu", u, []byte(secret)); err != nil {
			t.Fatalf("SetPassword: %v", err)
		}
		var phc string
		if err := sys.QueryRow(ctx, "SELECT phc_hash FROM directory.credentials WHERE tenant_id=$1 AND user_id=$2", tA, u).Scan(&phc); err != nil {
			t.Fatal(err)
		}
		// Exercise the error path too — the policy error must not leak input.
		logger.Error("setpassword", "err", store.SetPassword(ctx, tA, "eu", u, []byte("short")))
		logger.Info("verify", "ok", true)

		out := buf.String()
		if strings.Contains(out, secret) {
			t.Fatalf("log leaked the plaintext password: %s", out)
		}
		if strings.Contains(out, phc) {
			t.Fatalf("log leaked the stored phc_hash: %s", out)
		}
	})
}
