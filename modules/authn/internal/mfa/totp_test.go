package mfa

import (
	"encoding/base32"
	"encoding/base64"
	"testing"
	"time"

	"github.com/pquerna/otp"
	"github.com/pquerna/otp/totp"

	"github.com/VinodAtwal/Asmita/modules/authn/internal/keystore"
)

func TestGenerateSecretKey(t *testing.T) {
	key, err := GenerateSecretKey()
	if err != nil {
		t.Fatalf("GenerateSecretKey: %v", err)
	}
	if len(key) == 0 {
		t.Fatal("empty key")
	}
	// The secret must decode as base32 — every consumer (pquerna, authenticator
	// apps) decodes it before use.
	if _, err := base32.StdEncoding.DecodeString(key); err != nil {
		t.Fatalf("secret %q is not base32: %v", key, err)
	}
}

// U6 — keystore.Seal/Open round-trip for the TOTP secret; a flipped byte fails
// closed; DecryptPrivate delegates to Open (the existing keystore suite stays
// green).
func TestSealOpenRoundTrip(t *testing.T) {
	var master keystore.MasterKey
	master[0], master[1], master[2] = 1, 2, 3

	plain := []byte("JBSWY3DPEHPK3PXP")
	sealed, err := keystore.Seal(master, plain)
	if err != nil {
		t.Fatalf("Seal: %v", err)
	}
	got, err := keystore.Open(master, sealed)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	if string(got) != string(plain) {
		t.Fatalf("Open = %q, want %q", got, plain)
	}

	raw, err := base64.StdEncoding.DecodeString(sealed)
	if err != nil {
		t.Fatalf("decode sealed: %v", err)
	}
	raw[len(raw)-1] ^= 0xff
	if _, err := keystore.Open(master, base64.StdEncoding.EncodeToString(raw)); err == nil {
		t.Error("Open with a flipped byte: err = nil, want fail-closed error")
	}

	// Delegation: DecryptPrivate is Open for private JWK blobs.
	delegated, err := keystore.DecryptPrivate(master, sealed)
	if err != nil {
		t.Fatalf("DecryptPrivate: %v", err)
	}
	if string(delegated) != string(got) {
		t.Errorf("DecryptPrivate = %q, want Open's %q", delegated, got)
	}
}

// genTOTP produces the period-30/6-digit code a policy-default tenant expects
// at the given timestamp — the test-side counterpart of Verify's free-running
// clock (032d §6: "pquerna clock fixed by generating expected code").
func genTOTP(t *testing.T, secret string, at time.Time) string {
	t.Helper()
	code, err := totp.GenerateCodeCustom(secret, at, totp.ValidateOpts{
		Period: 30, Digits: otp.DigitsSix, Algorithm: otp.AlgorithmSHA1,
	})
	if err != nil {
		t.Fatalf("GenerateCodeCustom: %v", err)
	}
	return code
}

// U7 — Verify honours cfg: a period-30 code generated at t verifies at t, a
// code two periods old (t+60s) fails with the default window, and window 2
// reaches t−60s. Verify reads time.Now() itself, so the expected codes are
// generated at chosen timestamps.
func TestVerifyHonoursConfig(t *testing.T) {
	secret, err := GenerateSecretKey()
	if err != nil {
		t.Fatalf("GenerateSecretKey: %v", err)
	}
	cfg := Config{Issuer: "Asmita", Period: 30, Digits: otp.DigitsSix, Skew: 1}

	now := time.Now().UTC()
	if fresh := genTOTP(t, secret, now); !Verify(fresh, secret, cfg) {
		t.Fatal("fresh period-30 code rejected")
	}

	// A code 60s old is two periods back — outside the ±1 window. Rejection
	// holds regardless of a period boundary crossing during the test.
	if stale := genTOTP(t, secret, now.Add(-60*time.Second)); Verify(stale, secret, cfg) {
		t.Fatal("60s-old code accepted with window 1")
	}

	// Window 2 must reach it. Verify's free-running clock could tick across a
	// period boundary between generating the stale code and checking it (shifting
	// the window by one) — bounded retry; a real window bug fails every attempt.
	cfg.Skew = 2
	accepted := false
	for i := 0; i < 3 && !accepted; i++ {
		at := time.Now().UTC()
		accepted = Verify(genTOTP(t, secret, at.Add(-60*time.Second)), secret, cfg)
	}
	if !accepted {
		t.Fatal("window 2 rejected a 60s-old code")
	}
}
