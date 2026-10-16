//go:build integration

package identifiers

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/VinodAtwal/Asmita/libs/ids"
	"github.com/VinodAtwal/Asmita/libs/tenancy"
	"github.com/VinodAtwal/Asmita/modules/directory/internal/hasher"
	"github.com/jackc/pgx/v5/pgxpool"
)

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

func TestIdentifiersStore(t *testing.T) {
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
	tA, tB := mustID(t), mustID(t)
	t.Cleanup(func() {
		_, _ = sys.Exec(ctx, "DELETE FROM directory.identifiers WHERE tenant_id = ANY($1)", []string{tA, tB})
		_, _ = sys.Exec(ctx, "DELETE FROM directory.users WHERE tenant_id = ANY($1)", []string{tA, tB})
		_, _ = sys.Exec(ctx, "DELETE FROM directory.tenants WHERE id::text = ANY($1)", []string{tA, tB})
	})
	seedTenant(t, sys, tA, "id-alpha-"+tA[:8], "eu")
	seedTenant(t, sys, tB, "id-beta-"+tB[:8], "us")

	count := func(tenantID, userID string) int {
		t.Helper()
		var n int
		if err := sys.QueryRow(ctx, "SELECT count(*) FROM directory.identifiers WHERE tenant_id=$1 AND user_id=$2", tenantID, userID).Scan(&n); err != nil {
			t.Fatalf("count: %v", err)
		}
		return n
	}

	t.Run("normalized-lookup", func(t *testing.T) {
		u := seedUser(t, sys, tA, "eu")
		if err := store.Ensure(ctx, tA, "eu", u, "username", "Alice", true); err != nil {
			t.Fatalf("Ensure: %v", err)
		}
		for _, raw := range []string{"  ALICE  ", "Ａlice"} {
			got, found, err := store.Lookup(ctx, tA, "username", raw)
			if err != nil || !found || got != u {
				t.Fatalf("Lookup(%q) = %q, %v, %v; want %s, true, nil", raw, got, found, err, u)
			}
		}
	})

	t.Run("taken-by-other", func(t *testing.T) {
		u := seedUser(t, sys, tA, "eu")
		if err := store.Ensure(ctx, tA, "eu", u, "username", "shared-name", true); err != nil {
			t.Fatal(err)
		}
		v := seedUser(t, sys, tA, "eu")
		if err := store.Ensure(ctx, tA, "eu", v, "username", "shared-name", true); !errors.Is(err, ErrIdentifierTaken) {
			t.Fatalf("Ensure duplicate err = %v, want ErrIdentifierTaken", err)
		}
		if n := count(tA, v); n != 0 {
			t.Fatalf("taken identifier wrote a row for V (count %d)", n)
		}
	})

	t.Run("idempotent-and-verified-untouched", func(t *testing.T) {
		u := seedUser(t, sys, tA, "eu")
		if err := store.Ensure(ctx, tA, "eu", u, "username", "idem", true); err != nil {
			t.Fatal(err)
		}
		if err := store.Ensure(ctx, tA, "eu", u, "username", "IDEM", false); err != nil {
			t.Fatalf("re-Ensure same value must be a no-op success: %v", err)
		}
		if n := count(tA, u); n != 1 {
			t.Fatalf("rows after idempotent Ensure = %d, want 1", n)
		}
		var verified bool
		if err := sys.QueryRow(ctx, "SELECT verified FROM directory.identifiers WHERE tenant_id=$1 AND user_id=$2", tA, u).Scan(&verified); err != nil {
			t.Fatal(err)
		}
		if !verified {
			t.Fatal("re-Ensure flipped verified; the existing row's flag must be untouched")
		}
	})

	t.Run("one-username-invariant", func(t *testing.T) {
		u := seedUser(t, sys, tA, "eu")
		if err := store.Ensure(ctx, tA, "eu", u, "username", "firstname", true); err != nil {
			t.Fatal(err)
		}
		if err := store.Ensure(ctx, tA, "eu", u, "username", "secondname", true); !errors.Is(err, ErrUsernameAlreadySet) {
			t.Fatalf("second username err = %v, want ErrUsernameAlreadySet", err)
		}
		if n := count(tA, u); n != 1 {
			t.Fatalf("rows = %d, want 1 (Ensure never overwrites the username)", n)
		}
	})

	t.Run("remove-protected-and-release", func(t *testing.T) {
		u := seedUser(t, sys, tA, "eu")
		v := seedUser(t, sys, tA, "eu")
		if err := store.Ensure(ctx, tA, "eu", u, "username", "release-me", true); err != nil {
			t.Fatal(err)
		}
		if err := store.Ensure(ctx, tA, "eu", u, "email", "release@example.com", true); err != nil {
			t.Fatal(err)
		}
		if err := store.Ensure(ctx, tA, "eu", v, "email", "release@example.com", true); !errors.Is(err, ErrIdentifierTaken) {
			t.Fatalf("email taken by U err = %v, want ErrIdentifierTaken", err)
		}
		if err := store.Remove(ctx, tA, u, "username"); !errors.Is(err, ErrUsernameProtected) {
			t.Fatalf("Remove(username) err = %v, want ErrUsernameProtected", err)
		}
		if _, found, _ := store.Lookup(ctx, tA, "username", "release-me"); !found {
			t.Fatal("username row gone after protected Remove")
		}
		if err := store.Remove(ctx, tA, u, "email"); err != nil {
			t.Fatalf("Remove(email): %v", err)
		}
		if _, found, _ := store.Lookup(ctx, tA, "email", "release@example.com"); found {
			t.Fatal("email still found after Remove")
		}
		if err := store.Ensure(ctx, tA, "eu", v, "email", "release@example.com", true); err != nil {
			t.Fatalf("reuse-after-release Ensure: %v", err)
		}
	})

	t.Run("remove-all", func(t *testing.T) {
		u := seedUser(t, sys, tA, "eu")
		if err := store.Ensure(ctx, tA, "eu", u, "username", "all-gone", true); err != nil {
			t.Fatal(err)
		}
		if err := store.Ensure(ctx, tA, "eu", u, "email", "allgone@example.com", true); err != nil {
			t.Fatal(err)
		}
		if err := store.RemoveAll(ctx, tA, u); err != nil {
			t.Fatalf("RemoveAll: %v", err)
		}
		if n := count(tA, u); n != 0 {
			t.Fatalf("rows after RemoveAll = %d, want 0", n)
		}
		// RemoveAll is the only username release path: a fresh username works.
		if err := store.Ensure(ctx, tA, "eu", u, "username", "all-gone-again", true); err != nil {
			t.Fatalf("Ensure after RemoveAll: %v", err)
		}
	})

	t.Run("isolation", func(t *testing.T) {
		uA := seedUser(t, sys, tA, "eu")
		uB := seedUser(t, sys, tB, "us")
		if err := store.Ensure(ctx, tA, "eu", uA, "username", "cross-tenant", true); err != nil {
			t.Fatal(err)
		}
		// Tenant B can hold the same normalized value: A's row is invisible.
		if err := store.Ensure(ctx, tB, "us", uB, "username", "cross-tenant", true); err != nil {
			t.Fatalf("Ensure in B with A-held value: %v", err)
		}
		got, found, err := store.Lookup(ctx, tB, "username", "cross-tenant")
		if err != nil || !found || got != uB {
			t.Fatalf("B Lookup = %q, %v, %v; want %s, true, nil", got, found, err, uB)
		}
		if got, found, _ := store.Lookup(ctx, tA, "username", "cross-tenant"); !found || got != uA {
			t.Fatalf("A Lookup = %q, %v; want %s, true", got, found, uA)
		}
	})
}
