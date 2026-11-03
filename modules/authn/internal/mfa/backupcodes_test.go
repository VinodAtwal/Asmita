package mfa

import (
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"regexp"
	"strings"
	"testing"

	"golang.org/x/crypto/argon2"

	"github.com/VinodAtwal/Asmita/libs/spi"
)

// testArgon2Hasher emits genuine argon2id PHC strings ($argon2id$v=19$m,t,p)
// at test-cheap cost params, reading the params back on verify — the same
// self-describing contract as the production KDF. modules/directory owns the
// shipped argon2id hasher (internal/ — the boundary test forbids importing it
// from authn), so this unit suite seeds its own through the spi registry;
// I10 proves the production registration end-to-end ($argon2 prefix in
// authn.backup_codes.code_hash).
type testArgon2Hasher struct {
	memory      uint32 // KiB
	iterations  uint32
	parallelism uint8
}

func (a testArgon2Hasher) HashPassword(pw []byte) (string, error) {
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	key := argon2.IDKey(pw, salt, a.iterations, a.memory, a.parallelism, 32)
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
		argon2.Version, a.memory, a.iterations, a.parallelism,
		base64.RawStdEncoding.EncodeToString(salt),
		base64.RawStdEncoding.EncodeToString(key)), nil
}

func (a testArgon2Hasher) VerifyPassword(encoded string, pw []byte) (bool, error) {
	fields := strings.Split(encoded, "$")
	if len(fields) != 6 || fields[1] != "argon2id" {
		return false, fmt.Errorf("mfa test hasher: not an argon2id PHC string: %q", encoded)
	}
	var memory, iterations, parallelism int
	if _, err := fmt.Sscanf(fields[3], "m=%d,t=%d,p=%d", &memory, &iterations, &parallelism); err != nil {
		return false, fmt.Errorf("mfa test hasher: bad params %q: %w", fields[3], err)
	}
	salt, err := base64.RawStdEncoding.DecodeString(fields[4])
	if err != nil {
		return false, err
	}
	want, err := base64.RawStdEncoding.DecodeString(fields[5])
	if err != nil {
		return false, err
	}
	got := argon2.IDKey(pw, salt, uint32(iterations), uint32(memory), uint8(parallelism), uint32(len(want)))
	return string(got) == string(want), nil
}

// seedArgon2id registers the test argon2id hasher under the production
// registry name (the registry default is already "argon2id") and returns it.
// Idempotent per test binary — spi has no unregister.
func seedArgon2id(t *testing.T) spi.PasswordHasher {
	t.Helper()
	if h, err := spi.LookupHasher(spi.DefaultPasswordHasher); err == nil {
		return h
	}
	h := testArgon2Hasher{memory: 1024, iterations: 1, parallelism: 1}
	if err := spi.RegisterHasher(spi.DefaultPasswordHasher, h); err != nil {
		t.Fatalf("RegisterHasher(%s): %v", spi.DefaultPasswordHasher, err)
	}
	return h
}

// U8 — GenerateBackupCodes issues 10 eight-digit plaintexts with 10 distinct
// $argon2-prefixed PHC hashes; each hash verifies its own plaintext and
// rejects a wrong one.
func TestGenerateBackupCodes(t *testing.T) {
	h := seedArgon2id(t)
	plaintext, hashes, err := GenerateBackupCodes(10, h)
	if err != nil {
		t.Fatalf("GenerateBackupCodes: %v", err)
	}
	if len(plaintext) != 10 || len(hashes) != 10 {
		t.Fatalf("got %d plaintexts / %d hashes, want 10/10", len(plaintext), len(hashes))
	}

	re := regexp.MustCompile(`^\d{4}-\d{4}$`)
	seen := map[string]bool{}
	for i := range plaintext {
		if !re.MatchString(plaintext[i]) {
			t.Errorf("plaintext[%d] = %q, want ^\\d{4}-\\d{4}$ (032d D6 display)", i, plaintext[i])
		}
		if !strings.HasPrefix(hashes[i], "$argon2") {
			t.Errorf("hash[%d] = %q, want $argon2 prefix", i, hashes[i])
		}
		if seen[hashes[i]] {
			t.Errorf("hash[%d] duplicated: %q", i, hashes[i])
		}
		seen[hashes[i]] = true

		// The hash is over the digits; the hyphen is display grouping that
		// NormalizeBackupCode strips on input.
		ok, err := h.VerifyPassword(hashes[i], []byte(NormalizeBackupCode(plaintext[i])))
		if err != nil {
			t.Fatalf("VerifyPassword(hash[%d]): %v", i, err)
		}
		if !ok {
			t.Errorf("hash[%d] rejects its own plaintext %q", i, plaintext[i])
		}
		// Nine digits can never equal an eight-digit code — deterministic
		// wrong-plaintext check.
		if ok, err := h.VerifyPassword(hashes[i], []byte("999999999")); err != nil || ok {
			t.Errorf("hash[%d] verifies a wrong plaintext (ok=%v, err=%v)", i, ok, err)
		}
	}
}

// U9 — NormalizeBackupCode strips display formatting; non-digit input
// normalises to empty and never equals a stored hash.
func TestNormalizeBackupCode(t *testing.T) {
	if got := NormalizeBackupCode("4821-7739 "); got != "48217739" {
		t.Errorf("NormalizeBackupCode(%q) = %q, want %q", "4821-7739 ", got, "48217739")
	}

	h := seedArgon2id(t)
	_, hashes, err := GenerateBackupCodes(3, h)
	if err != nil {
		t.Fatalf("GenerateBackupCodes: %v", err)
	}
	norm := NormalizeBackupCode("no digits here")
	if norm != "" {
		t.Fatalf("NormalizeBackupCode of non-digit input = %q, want empty", norm)
	}
	for i, hash := range hashes {
		if norm == hash {
			t.Errorf("normalised non-digit input equals hash[%d]", i)
		}
		if ok, err := h.VerifyPassword(hash, []byte(norm)); err != nil || ok {
			t.Errorf("hash[%d] verifies the empty normalisation (ok=%v, err=%v)", i, ok, err)
		}
	}
}
