package recovery

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/VinodAtwal/Asmita/libs/tenancy"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/keystore"
)

func testMaster(t *testing.T) keystore.MasterKey {
	t.Helper()
	var m keystore.MasterKey
	for i := range m {
		m[i] = byte(i + 1)
	}
	return m
}

// U7: code minting — 8 Crockford chars grouped 4-4, none of I/L/O/U, a hash
// that is not the code, and a deterministic tenant-scoped HMAC.
func TestCodeMintingAndHash(t *testing.T) {
	t.Parallel()
	shape := regexp.MustCompile(`^[0-9A-HJKMNP-TV-Z]{4}-[0-9A-HJKMNP-TV-Z]{4}$`)
	seen := map[string]bool{}
	for i := 0; i < 200; i++ {
		code, err := newCode()
		if err != nil {
			t.Fatalf("newCode: %v", err)
		}
		if !shape.MatchString(code) {
			t.Fatalf("code %q does not match XXXX-XXXX over Crockford base32", code)
		}
		for _, banned := range []string{"I", "L", "O", "U"} {
			if strings.Contains(code, banned) {
				t.Fatalf("code %q contains banned letter %q", code, banned)
			}
		}
		seen[code] = true
	}
	if len(seen) < 190 {
		t.Fatalf("only %d distinct codes in 200 draws — entropy looks broken", len(seen))
	}

	s := &Service{master: testMaster(t)}
	tA := tenancy.Tenant{ID: "tenant-a", Region: "r1"}
	tB := tenancy.Tenant{ID: "tenant-b", Region: "r1"}
	code := "7K2P-9Q4M"
	h := s.codeHash(tA, code)
	if h == code {
		t.Fatal("code_hash equals the plaintext code")
	}
	if len(h) != 64 {
		t.Fatalf("code_hash len = %d, want 64 hex chars", len(h))
	}
	if h != s.codeHash(tA, "7k2p 9q4m") {
		t.Fatal("canonicalisation is not applied — the same code must hash identically")
	}
	if h == s.codeHash(tB, code) {
		t.Fatal("two tenants hash the same code identically — the tenant is not bound")
	}
	if got := CanonicalCode("7k2p-9q4m"); got != "7K2P9Q4M" {
		t.Fatalf("canonicalCode = %q", got)
	}
	if got := CanonicalCode("IILL-OO12"); got != "11110012" {
		t.Fatalf("Crockford aliases not folded: %q", got)
	}
}

// U7b: the mail body carries the code and the absolute link (with the code in
// the query) and the "ignore it" line — and nothing else does.
func TestRecoveryBody(t *testing.T) {
	t.Parallel()
	body := recoveryBody("7K2P-9Q4M", "https://id.example.test/t/acme/recover/confirm", time.Hour)
	for _, want := range []string{
		"7K2P-9Q4M",
		"https://id.example.test/t/acme/recover/confirm?code=7K2P-9Q4M",
		"1 hour",
		"ignore this email",
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("body missing %q:\n%s", want, body)
		}
	}
	// An existing query string is extended, not clobbered.
	body = recoveryBody("AAAA-BBBB", "https://x.test/c?a=1", time.Hour)
	if !strings.Contains(body, "https://x.test/c?a=1&code=AAAA-BBBB") {
		t.Fatalf("query not extended:\n%s", body)
	}
}

// U17: the revoke envelope round-trips once; a tampered value, an expired
// value and a value bound to a different subject all fail.
func TestRevokeEnvelope(t *testing.T) {
	t.Parallel()
	s := &Service{master: testMaster(t)}
	tA := tenancy.Tenant{ID: "tenant-a", Region: "r1"}
	tB := tenancy.Tenant{ID: "tenant-b", Region: "r1"}

	value, err := s.RevokeEnvelope(tA, "user-1")
	if err != nil {
		t.Fatalf("RevokeEnvelope: %v", err)
	}
	if !s.CheckRevokeEnvelope(tA, "user-1", value) {
		t.Fatal("a freshly minted envelope did not verify")
	}
	if s.CheckRevokeEnvelope(tA, "user-2", value) {
		t.Fatal("envelope verified for a different subject")
	}
	if s.CheckRevokeEnvelope(tB, "user-1", value) {
		t.Fatal("envelope verified for a different tenant")
	}
	if s.CheckRevokeEnvelope(tA, "user-1", value+"x") {
		t.Fatal("tampered envelope verified")
	}
	if s.CheckRevokeEnvelope(tA, "user-1", "v1.notanumber.x") {
		t.Fatal("garbage envelope verified")
	}
	if s.CheckRevokeEnvelope(tA, "user-1", "") {
		t.Fatal("empty envelope verified")
	}

	// Expired: mint with a past exp and a valid mac.
	past := time.Now().Add(-time.Minute).Unix()
	master := testMaster(t)
	mac := hmac.New(sha256.New, master[:])
	mac.Write([]byte("recovery_revoke|" + tA.ID + "|user-1|" + strconv.FormatInt(past, 10)))
	expired := "v1." + strconv.FormatInt(past, 10) + "." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	if s.CheckRevokeEnvelope(tA, "user-1", expired) {
		t.Fatal("expired envelope verified")
	}
}
