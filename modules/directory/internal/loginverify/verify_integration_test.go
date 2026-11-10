//go:build integration

package loginverify

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/VinodAtwal/Asmita/libs/ids"
	"github.com/VinodAtwal/Asmita/libs/spi"
	"github.com/VinodAtwal/Asmita/libs/tenancy"
	"github.com/VinodAtwal/Asmita/modules/directory/contract"
	"github.com/VinodAtwal/Asmita/modules/directory/internal/credentials"
	"github.com/VinodAtwal/Asmita/modules/directory/internal/hasher"
	"github.com/VinodAtwal/Asmita/modules/directory/internal/identifiers"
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

func seedTenant(t *testing.T, sys *pgxpool.Pool, id, name, region string) {
	t.Helper()
	if _, err := sys.Exec(context.Background(),
		"INSERT INTO directory.tenants (id, name, region, slug) VALUES ($1,$2,$3,$4)",
		id, name, region, "t-"+strings.ReplaceAll(id, "-", "")); err != nil {
		t.Fatalf("seed tenant %s: %v", name, err)
	}
}

func seedUserStatus(t *testing.T, sys *pgxpool.Pool, tenantID, region, status string) string {
	t.Helper()
	id := mustID(t)
	email := "u+" + strings.ReplaceAll(id, "-", "")[:16] + "@example.com"
	if _, err := sys.Exec(context.Background(),
		"INSERT INTO directory.users (id, tenant_id, region, email, name, status) VALUES ($1,$2,$3,$4,$5,$6)",
		id, tenantID, region, email, "Test User", status); err != nil {
		t.Fatalf("seed user: %v", err)
	}
	return id
}

func seedUser(t *testing.T, sys *pgxpool.Pool, tenantID, region string) string {
	t.Helper()
	return seedUserStatus(t, sys, tenantID, region, "active")
}

// assertNoPII pins S-a6/M2.7: no identifier and no subject in any error string.
func assertNoPII(t *testing.T, err error, identifier, subject string) {
	t.Helper()
	if err == nil {
		t.Fatal("expected an error")
	}
	if identifier != "" && strings.Contains(err.Error(), identifier) {
		t.Errorf("error leaks identifier: %q", err.Error())
	}
	if subject != "" && strings.Contains(err.Error(), subject) {
		t.Errorf("error leaks subject: %q", err.Error())
	}
}

// brokenHasher fails generation; used by I17 to prove a failed decoy generation
// is retried, never cached.
type brokenHasher struct{}

func (brokenHasher) HashPassword([]byte) (string, error) {
	return "", errors.New("032a test: broken hasher")
}

func (brokenHasher) VerifyPassword(string, []byte) (bool, error) {
	return false, errors.New("032a test: broken hasher")
}

func TestLoginVerify(t *testing.T) {
	ctx := context.Background()
	sys, err := tenancy.NewSystemPool(ctx, storeDSN(t))
	if err != nil {
		t.Fatalf("system pool: %v", err)
	}
	user, err := tenancy.NewTenantPool(ctx, storeDSN(t))
	if err != nil {
		sys.Close()
		t.Fatalf("tenant pool: %v", err)
	}
	// t.Cleanup is LIFO: registering the closes FIRST means the data cleanup
	// below runs BEFORE the pools close (a `defer` would close them first and
	// silently break the cleanup DELETEs).
	t.Cleanup(func() {
		sys.Close()
		user.Close()
	})

	v := New(user)
	idsStore := identifiers.New(user)
	credStore := credentials.New(user)

	const (
		region = "eu"
		// >=15 chars: the default tenant password policy (000004).
		pw      = "correct-horse-battery-01"
		wrongPw = "wrong-horse-battery-001"
	)
	tA, tB := mustID(t), mustID(t)
	t.Cleanup(func() {
		for _, tn := range []string{tA, tB} {
			_, _ = sys.Exec(ctx, "DELETE FROM directory.identifiers WHERE tenant_id=$1", tn)
			_, _ = sys.Exec(ctx, "DELETE FROM directory.credentials WHERE tenant_id=$1", tn)
			_, _ = sys.Exec(ctx, "DELETE FROM directory.users WHERE tenant_id=$1", tn)
			_, _ = sys.Exec(ctx, "DELETE FROM directory.tenants WHERE id::text=$1", tn)
		}
	})
	// Name with the FULL id: UUIDv7's first 8 hex chars are the shared clock
	// prefix and collide across runs within the same window.
	seedTenant(t, sys, tA, "lv-alpha-"+strings.ReplaceAll(tA, "-", ""), region)
	seedTenant(t, sys, tB, "lv-beta-"+strings.ReplaceAll(tB, "-", ""), "us")

	// seedActive seeds a user in tA with all three identifier types + password.
	seedActive := func(t *testing.T, username, email, phone string) string {
		t.Helper()
		u := seedUser(t, sys, tA, region)
		for typ, raw := range map[string]string{"username": username, "email": email, "phone": phone} {
			if err := idsStore.Ensure(ctx, tA, region, u, typ, raw, true); err != nil {
				t.Fatalf("seed identifier %s=%s: %v", typ, raw, err)
			}
		}
		if err := credStore.SetPassword(ctx, tA, region, u, []byte(pw)); err != nil {
			t.Fatalf("seed password: %v", err)
		}
		return u
	}

	u1 := seedActive(t, "alice-"+tA[:8], "alice-"+tA[:8]+"@example.com", "+15550100")

	t.Run("I1-email-correct", func(t *testing.T) {
		got, err := v.VerifyPassword(ctx, tA, "alice-"+tA[:8]+"@example.com", pw)
		if err != nil || got != u1 {
			t.Fatalf("VerifyPassword(email) = %q, %v; want %s, nil", got, err, u1)
		}
	})

	t.Run("I2-username-correct", func(t *testing.T) {
		got, err := v.VerifyPassword(ctx, tA, "ALICE-"+strings.ToUpper(tA[:8]), pw)
		if err != nil || got != u1 {
			t.Fatalf("VerifyPassword(username) = %q, %v; want %s, nil", got, err, u1)
		}
	})

	t.Run("I3-phone-e164-correct", func(t *testing.T) {
		got, err := v.VerifyPassword(ctx, tA, "+15550100", pw)
		if err != nil || got != u1 {
			t.Fatalf("VerifyPassword(phone) = %q, %v; want %s, nil", got, err, u1)
		}
	})

	t.Run("I3b-phone-spaced-is-miss", func(t *testing.T) {
		before := v.dummyRuns.Load()
		got, err := v.VerifyPassword(ctx, tA, "+1 555 0100", pw)
		if !errors.Is(err, contract.ErrInvalidCredentials) || got != "" {
			t.Fatalf("VerifyPassword(spaced phone) = %q, %v; want \"\", ErrInvalidCredentials", got, err)
		}
		if d := v.dummyRuns.Load() - before; d != 1 {
			t.Fatalf("spaced phone miss dummyRuns delta = %d, want 1", d)
		}
	})

	t.Run("I4-wrong-password", func(t *testing.T) {
		before := v.dummyRuns.Load()
		got, err := v.VerifyPassword(ctx, tA, "alice-"+tA[:8]+"@example.com", wrongPw)
		if !errors.Is(err, contract.ErrInvalidCredentials) || got != "" {
			t.Fatalf("wrong password = %q, %v; want \"\", ErrInvalidCredentials", got, err)
		}
		if d := v.dummyRuns.Load() - before; d != 0 {
			t.Fatalf("wrong-password dummyRuns delta = %d, want 0 (real argon2 inside Verify)", d)
		}
		assertNoPII(t, err, "alice-"+tA[:8]+"@example.com", u1)
	})

	t.Run("I5-unknown-identifier-same-sentinel", func(t *testing.T) {
		unknown := "ghost-" + mustID(t)[:8] + "@example.com"
		before := v.dummyRuns.Load()
		got, err := v.VerifyPassword(ctx, tA, unknown, pw)
		if !errors.Is(err, contract.ErrInvalidCredentials) || got != "" {
			t.Fatalf("unknown identifier = %q, %v; want \"\", ErrInvalidCredentials", got, err)
		}
		if d := v.dummyRuns.Load() - before; d != 1 {
			t.Fatalf("unknown-identifier dummyRuns delta = %d, want 1 (equalized)", d)
		}
		assertNoPII(t, err, unknown, u1)
	})

	t.Run("I6-disabled", func(t *testing.T) {
		u := seedActive(t, "dis-"+tA[:8], "dis-"+tA[:8]+"@example.com", "+15550101")
		if _, err := sys.Exec(ctx, "UPDATE directory.users SET status='disabled' WHERE id=$1", u); err != nil {
			t.Fatal(err)
		}
		got, err := v.VerifyPassword(ctx, tA, "dis-"+tA[:8]+"@example.com", pw)
		if !errors.Is(err, contract.ErrInvalidCredentials) || got != "" {
			t.Fatalf("disabled user = %q, %v; want \"\", ErrInvalidCredentials", got, err)
		}
		assertNoPII(t, err, "dis-"+tA[:8]+"@example.com", u)
	})

	t.Run("I7-deleted", func(t *testing.T) {
		u := seedActive(t, "del-"+tA[:8], "del-"+tA[:8]+"@example.com", "+15550102")
		if _, err := sys.Exec(ctx, "UPDATE directory.users SET status='deleted' WHERE id=$1", u); err != nil {
			t.Fatal(err)
		}
		got, err := v.VerifyPassword(ctx, tA, "del-"+tA[:8]+"@example.com", pw)
		if !errors.Is(err, contract.ErrInvalidCredentials) || got != "" {
			t.Fatalf("deleted user = %q, %v; want \"\", ErrInvalidCredentials", got, err)
		}
		assertNoPII(t, err, "del-"+tA[:8]+"@example.com", u)
	})

	t.Run("I8-cross-tenant", func(t *testing.T) {
		// user + identifiers live in tB; asking tA must miss (RLS + predicate).
		ub := seedUser(t, sys, tB, "us")
		if err := idsStore.Ensure(ctx, tB, "us", ub, "username", "xtenant-"+tB[:8], true); err != nil {
			t.Fatal(err)
		}
		if err := credStore.SetPassword(ctx, tB, "us", ub, []byte(pw)); err != nil {
			t.Fatal(err)
		}
		// Positive control: the user DOES resolve under its own tenant.
		if got, err := v.VerifyPassword(ctx, tB, "xtenant-"+tB[:8], pw); err != nil || got != ub {
			t.Fatalf("same-tenant control = %q, %v; want %s, nil", got, err, ub)
		}
		got, err := v.VerifyPassword(ctx, tA, "xtenant-"+tB[:8], pw)
		if !errors.Is(err, contract.ErrInvalidCredentials) || got != "" {
			t.Fatalf("cross-tenant = %q, %v; want \"\", ErrInvalidCredentials", got, err)
		}
		assertNoPII(t, err, "xtenant-"+tB[:8], ub)
	})

	t.Run("I10-empty-inputs", func(t *testing.T) {
		for _, tc := range []struct{ name, ident, password string }{
			{"empty-identifier", "", pw},
			{"empty-password", "alice-" + tA[:8] + "@example.com", ""},
		} {
			before := v.dummyRuns.Load()
			got, err := v.VerifyPassword(ctx, tA, tc.ident, tc.password)
			if !errors.Is(err, contract.ErrInvalidCredentials) || got != "" {
				t.Fatalf("%s = %q, %v; want \"\", ErrInvalidCredentials", tc.name, got, err)
			}
			if d := v.dummyRuns.Load() - before; d != 1 {
				t.Fatalf("%s dummyRuns delta = %d, want 1", tc.name, d)
			}
		}
	})

	t.Run("I11-no-password-credential", func(t *testing.T) {
		u := seedUser(t, sys, tA, region)
		if err := idsStore.Ensure(ctx, tA, region, u, "username", "nocred-"+tA[:8], true); err != nil {
			t.Fatal(err)
		}
		before := v.dummyRuns.Load()
		got, err := v.VerifyPassword(ctx, tA, "nocred-"+tA[:8], pw)
		if !errors.Is(err, contract.ErrInvalidCredentials) || got != "" {
			t.Fatalf("no credential = %q, %v; want \"\", ErrInvalidCredentials", got, err)
		}
		if d := v.dummyRuns.Load() - before; d != 1 { // §8 Q4: the no-row branch is equalized too
			t.Fatalf("no-credential dummyRuns delta = %d, want 1 (timing oracle fix)", d)
		}
		assertNoPII(t, err, "nocred-"+tA[:8], u)
	})

	// I22 (033 §6.2/D23): the subject-based re-check used by /reauth. Five
	// failure classes, ONE sentinel, and the equalize path exercised on every
	// non-real-argon2 class — /reauth can never distinguish them.
	t.Run("I22-subject-correct", func(t *testing.T) {
		if err := v.VerifyPasswordForSubject(ctx, tA, u1, pw); err != nil {
			t.Fatalf("VerifyPasswordForSubject(correct) = %v, want nil", err)
		}
	})

	t.Run("I22-subject-wrong-password", func(t *testing.T) {
		before := v.dummyRuns.Load()
		err := v.VerifyPasswordForSubject(ctx, tA, u1, wrongPw)
		if !errors.Is(err, contract.ErrInvalidCredentials) {
			t.Fatalf("wrong password = %v, want ErrInvalidCredentials", err)
		}
		if d := v.dummyRuns.Load() - before; d != 0 {
			t.Fatalf("wrong-password dummyRuns delta = %d, want 0 (real argon2 inside Verify)", d)
		}
		assertNoPII(t, err, "", u1)
	})

	t.Run("I22-subject-inactive", func(t *testing.T) {
		u := seedActive(t, "reauthdis-"+tA[:8], "reauthdis-"+tA[:8]+"@example.com", "+15550104")
		if _, err := sys.Exec(ctx, "UPDATE directory.users SET status='disabled' WHERE id=$1", u); err != nil {
			t.Fatal(err)
		}
		before := v.dummyRuns.Load()
		err := v.VerifyPasswordForSubject(ctx, tA, u, pw)
		if !errors.Is(err, contract.ErrInvalidCredentials) {
			t.Fatalf("inactive subject = %v, want ErrInvalidCredentials", err)
		}
		if d := v.dummyRuns.Load() - before; d != 1 {
			t.Fatalf("inactive-subject dummyRuns delta = %d, want 1 (equalized)", d)
		}
		assertNoPII(t, err, "", u)
	})

	t.Run("I22-subject-no-credential", func(t *testing.T) {
		u := seedUser(t, sys, tA, region)
		before := v.dummyRuns.Load()
		err := v.VerifyPasswordForSubject(ctx, tA, u, pw)
		if !errors.Is(err, contract.ErrInvalidCredentials) {
			t.Fatalf("no-credential subject = %v, want ErrInvalidCredentials", err)
		}
		if d := v.dummyRuns.Load() - before; d != 1 {
			t.Fatalf("no-credential-subject dummyRuns delta = %d, want 1 (equalized)", d)
		}
		assertNoPII(t, err, "", u)
	})

	t.Run("I22-subject-unknown", func(t *testing.T) {
		// A well-formed id with no row and a value that can never name one are
		// the same class to the caller.
		for _, subject := range []string{mustID(t), "not-a-uuid"} {
			before := v.dummyRuns.Load()
			err := v.VerifyPasswordForSubject(ctx, tA, subject, pw)
			if !errors.Is(err, contract.ErrInvalidCredentials) {
				t.Fatalf("unknown subject %q = %v, want ErrInvalidCredentials", subject, err)
			}
			if d := v.dummyRuns.Load() - before; d != 1 {
				t.Fatalf("unknown subject %q dummyRuns delta = %d, want 1 (equalized)", subject, d)
			}
			assertNoPII(t, err, "", subject)
		}
	})

	t.Run("I13-resolve-known", func(t *testing.T) {
		before := v.dummyRuns.Load()
		got, err := v.ResolveSubject(ctx, tA, "alice-"+tA[:8]+"@example.com")
		if err != nil || got != u1 {
			t.Fatalf("ResolveSubject(known) = %q, %v; want %s, nil", got, err, u1)
		}
		if d := v.dummyRuns.Load() - before; d != 1 { // I13b: the FOUND path pays one argon2 (S-a2)
			t.Fatalf("ResolveSubject(found) dummyRuns delta = %d, want 1", d)
		}
	})

	t.Run("I14-resolve-unknown-equalized", func(t *testing.T) {
		unknown := "ghost2-" + mustID(t)[:8] + "@example.com"
		beforeFound := v.dummyRuns.Load()
		if _, err := v.ResolveSubject(ctx, tA, "alice-"+tA[:8]+"@example.com"); err != nil {
			t.Fatal(err)
		}
		deltaFound := v.dummyRuns.Load() - beforeFound

		beforeMiss := v.dummyRuns.Load()
		got, err := v.ResolveSubject(ctx, tA, unknown)
		if !errors.Is(err, contract.ErrUserNotFound) || got != "" {
			t.Fatalf("ResolveSubject(unknown) = %q, %v; want \"\", ErrUserNotFound", got, err)
		}
		deltaMiss := v.dummyRuns.Load() - beforeMiss
		if deltaMiss != 1 {
			t.Fatalf("ResolveSubject(miss) dummyRuns delta = %d, want 1", deltaMiss)
		}
		if deltaFound != deltaMiss { // I14b: the timing-equality contract in test form
			t.Fatalf("found delta %d != miss delta %d (timing oracle)", deltaFound, deltaMiss)
		}
		assertNoPII(t, err, unknown, u1)
	})

	t.Run("I15-resolve-disabled", func(t *testing.T) {
		u := seedActive(t, "dis2-"+tA[:8], "dis2-"+tA[:8]+"@example.com", "+15550103")
		if _, err := sys.Exec(ctx, "UPDATE directory.users SET status='disabled' WHERE id=$1", u); err != nil {
			t.Fatal(err)
		}
		got, err := v.ResolveSubject(ctx, tA, "dis2-"+tA[:8]+"@example.com")
		if !errors.Is(err, contract.ErrUserNotFound) || got != "" {
			t.Fatalf("ResolveSubject(disabled) = %q, %v; want \"\", ErrUserNotFound", got, err)
		}
	})

	t.Run("I16-closed-pool-deny-closed", func(t *testing.T) {
		dead, err := tenancy.NewTenantPool(ctx, storeDSN(t))
		if err != nil {
			t.Fatalf("tenant pool: %v", err)
		}
		dead.Close()
		dv := New(dead)
		got, err := dv.VerifyPassword(ctx, tA, "alice-"+tA[:8]+"@example.com", pw)
		if err == nil {
			t.Fatal("closed pool: expected an error")
		}
		if errors.Is(err, contract.ErrInvalidCredentials) {
			t.Fatalf("closed pool leaked the uniform sentinel (must be non-sentinel 500): %v", err)
		}
		if got != "" {
			t.Fatalf("closed pool returned subject %q", got)
		}
	})

	t.Run("I17-failed-decoy-generation-retried", func(t *testing.T) {
		if err := spi.RegisterHasher("032a-broken", brokenHasher{}); err != nil {
			t.Fatal(err)
		}
		if err := spi.SetDefaultHasher("032a-broken"); err != nil {
			t.Fatal(err)
		}
		// Restore the global default even on Fatalf, or I18/I19 cascade-fail.
		t.Cleanup(func() {
			_ = spi.SetDefaultHasher(spi.DefaultPasswordHasher)
		})
		// A fresh Verifier whose FIRST equalize runs under the broken hasher:
		// generation fails, is not cached, and degrades to a no-op (no panic,
		// counter unmoved) — edge 11.
		fresh := New(user)
		before := fresh.dummyRuns.Load()
		fresh.equalize("x")
		if d := fresh.dummyRuns.Load() - before; d != 0 {
			t.Fatalf("broken-hasher equalize dummyRuns delta = %d, want 0 (degrades to no-op)", d)
		}
		if err := spi.SetDefaultHasher(spi.DefaultPasswordHasher); err != nil {
			t.Fatal(err)
		}
		// The failure was NOT cached: the next equalize under a healthy hasher
		// regenerates the decoy and increments the counter (retry, not sticky).
		before = fresh.dummyRuns.Load()
		fresh.equalize("x")
		if d := fresh.dummyRuns.Load() - before; d != 1 {
			t.Fatalf("post-registration equalize dummyRuns delta = %d, want 1 (failure retried, not cached)", d)
		}
	})

	t.Run("I18-I19-collision-and-guard", func(t *testing.T) {
		// User A holds the EMAIL bob<suffix>@corp.com (created through Ensure — legal).
		email := "bob" + tA[:8] + "@corp.com"
		a := seedUser(t, sys, tA, region)
		if err := idsStore.Ensure(ctx, tA, region, a, "email", email, true); err != nil {
			t.Fatal(err)
		}
		if err := credStore.SetPassword(ctx, tA, region, a, []byte(pw)); err != nil {
			t.Fatal(err)
		}
		// User B holds the same value as USERNAME — un-creatable through Ensure
		// now (I19 guard): seed by direct SQL as a pre-guard/legacy row.
		b := seedUser(t, sys, tA, region)
		if err := credStore.SetPassword(ctx, tA, region, b, []byte(wrongPw)); err != nil {
			t.Fatal(err)
		}
		normUser, err := identifiers.NormalizeIdentifier("username", email)
		if err != nil {
			t.Fatal(err)
		}
		bid := mustID(t)
		if _, err := sys.Exec(ctx, `INSERT INTO directory.identifiers
			(id, tenant_id, region, user_id, type, value, normalized_value, verified)
			VALUES ($1,$2,$3,$4,'username',$5,$6,true)`,
			bid, tA, region, b, email, normUser); err != nil {
			t.Fatalf("seed legacy @-username row: %v", err)
		}

		// I18 posture: resolves to A (email first), B's password never matches —
		// no fall-through (a compare-count oracle). B is locked out of THIS
		// identifier by design; the guard stops new occurrences.
		got, err := v.VerifyPassword(ctx, tA, email, wrongPw)
		if !errors.Is(err, contract.ErrInvalidCredentials) || got != "" {
			t.Fatalf("collision = %q, %v; want \"\", ErrInvalidCredentials (resolves to A)", got, err)
		}
		// The legacy @-username still RESOLVES as a read (write/read asymmetry).
		if uid, ok, err := idsStore.Lookup(ctx, tA, "username", email); err != nil || !ok || uid != b {
			t.Fatalf("legacy @-username Lookup = %q, %v, %v; want %s, true, nil", uid, ok, err, b)
		}
		// I19 guard: Ensure rejects, no row is written for a fresh user.
		c := seedUser(t, sys, tA, region)
		if err := idsStore.Ensure(ctx, tA, region, c, "username", "carol"+tA[:8]+"@corp.com", true); !errors.Is(err, identifiers.ErrUsernameAtSign) {
			t.Fatalf("Ensure(@-username) err = %v, want ErrUsernameAtSign", err)
		}
		if _, ok, err := idsStore.Lookup(ctx, tA, "username", "carol"+tA[:8]+"@corp.com"); err != nil || ok {
			t.Fatalf("rejected @-username wrote a row: ok=%v err=%v", ok, err)
		}
	})
}
