package hasher

import (
	"strings"
	"testing"

	"github.com/VinodAtwal/Asmita/libs/spi"
)

const fixturePassword = "fixture password 123"

// Hard-coded fixtures (fixed salt 0x00..0x0f) with NON-default params, proving
// VerifyPassword reads the algorithm + params from the string, not package state.
const (
	argon2idFixture = "$argon2id$v=19$m=19456,t=2,p=1$AAECAwQFBgcICQoLDA0ODw$502gudbdekevLWGtadHMaUfbzXlgUSGMkEM4rzK865I"
	scryptFixture   = "$scrypt$N=16384,r=8,p=1$AAECAwQFBgcICQoLDA0ODw$x8ywwNazzh7aUdisjXs/3le7kPf3NcGbSEN9/mm002w"
	pbkdf2Fixture   = "$pbkdf2-sha256$i=100000$AAECAwQFBgcICQoLDA0ODw$aCB2/Te672vL6rZI4VfehdlPcEX0T6l1VvGqntUVcNY"
)

func TestConfigDefault(t *testing.T) {
	c := ConfigDefault()
	if c.Argon2Memory != 131072 || c.Argon2Iterations != 2 || c.Argon2Parallelism == 0 {
		t.Fatalf("argon2 defaults wrong: %+v", c)
	}
	if c.ScryptN != 131072 || c.ScryptR != 8 || c.ScryptP != 1 {
		t.Fatalf("scrypt defaults wrong: %+v", c)
	}
	if c.Pbkdf2Iterations != 600000 {
		t.Fatalf("pbkdf2 default wrong: %+v", c)
	}
}

// TestRoundTrip covers §5 test 5: hash then verify true, wrong password false.
func TestRoundTrip(t *testing.T) {
	hashers := map[string]spi.PasswordHasher{
		Argon2idName:     NewArgon2id(19456, 2, 1),
		ScryptName:       NewScrypt(16384, 8, 1),
		PBKDF2SHA256Name: NewPBKDF2SHA256(100000),
	}
	for name, h := range hashers {
		t.Run(name, func(t *testing.T) {
			enc, err := h.HashPassword([]byte("correct horse battery staple"))
			if err != nil {
				t.Fatalf("HashPassword: %v", err)
			}
			if !strings.HasPrefix(enc, "$"+name+"$") {
				t.Fatalf("hash %q does not carry the %q prefix", enc, name)
			}
			ok, err := h.VerifyPassword(enc, []byte("correct horse battery staple"))
			if err != nil {
				t.Fatalf("VerifyPassword: %v", err)
			}
			if !ok {
				t.Fatal("correct password did not verify")
			}
			bad, err := h.VerifyPassword(enc, []byte("wrong password"))
			if err != nil {
				t.Fatalf("VerifyPassword(wrong): %v", err)
			}
			if bad {
				t.Fatal("wrong password verified")
			}
		})
	}
}

// TestParamsPlugAndPlay covers §5 test 5b: params ride the wiring's Config.
func TestParamsPlugAndPlay(t *testing.T) {
	cfg := Config{Argon2Memory: 32768, Argon2Iterations: 3, Argon2Parallelism: 4}
	h := NewArgon2id(cfg.Argon2Memory, cfg.Argon2Iterations, cfg.Argon2Parallelism)

	enc, err := h.HashPassword([]byte("param-swap"))
	if err != nil {
		t.Fatalf("HashPassword: %v", err)
	}
	for _, want := range []string{"m=32768", "t=3", "p=4"} {
		if !strings.Contains(enc, want) {
			t.Fatalf("PHC %q missing %q", enc, want)
		}
	}
	ok, err := h.VerifyPassword(enc, []byte("param-swap"))
	if err != nil || !ok {
		t.Fatalf("round-trip with custom params: ok=%v err=%v", ok, err)
	}
}

// TestFreshSalts covers §5 test 6: identical plaintext yields distinct hashes.
func TestFreshSalts(t *testing.T) {
	h := NewScrypt(16384, 8, 1)
	a, err := h.HashPassword([]byte("same-input"))
	if err != nil {
		t.Fatal(err)
	}
	b, err := h.HashPassword([]byte("same-input"))
	if err != nil {
		t.Fatal(err)
	}
	if a == b {
		t.Fatal("two hashes of the same plaintext must differ (fresh salt)")
	}
}

// TestFixturePHC covers §5 test 7: hard-coded strings verify regardless of the
// constructing hasher's params (params are read from the encoded string).
func TestFixturePHC(t *testing.T) {
	cases := []struct {
		fixture string
		h       spi.PasswordHasher
	}{
		{argon2idFixture, NewArgon2id(8, 1, 1)},
		{scryptFixture, NewScrypt(2, 1, 1)},
		{pbkdf2Fixture, NewPBKDF2SHA256(1)},
	}
	for _, tc := range cases {
		ok, err := tc.h.VerifyPassword(tc.fixture, []byte(fixturePassword))
		if err != nil {
			t.Fatalf("fixture %q: %v", tc.fixture, err)
		}
		if !ok {
			t.Fatalf("fixture %q did not verify the known password", tc.fixture)
		}
		bad, err := tc.h.VerifyPassword(tc.fixture, []byte("not the password"))
		if err != nil || bad {
			t.Fatalf("fixture %q wrong password: ok=%v err=%v", tc.fixture, bad, err)
		}
	}
}

// TestMalformed covers §5 test 8: bad input errors, never panics.
func TestMalformed(t *testing.T) {
	cases := []struct {
		name string
		h    spi.PasswordHasher
		enc  string
	}{
		{"three parts", NewArgon2id(1, 1, 1), "$argon2id$v=19"},
		{"seven parts", NewArgon2id(1, 1, 1), "$argon2id$v=19$m=1,t=1,p=1$AA$AA$AA"},
		{"unknown algo", NewArgon2id(1, 1, 1), "$sha256$v=19$m=1,t=1,p=1$AA$AA"},
		{"garbage params", NewArgon2id(1, 1, 1), "$argon2id$v=19$garbage$AA$AA"},
		{"wrong version", NewArgon2id(1, 1, 1), "$argon2id$v=18$m=1,t=1,p=1$AA$AA"},
		{"zero params", NewArgon2id(1, 1, 1), "$argon2id$v=19$m=0,t=2,p=1$AA$AA"},
		{"bad salt b64", NewArgon2id(1, 1, 1), "$argon2id$v=19$m=1,t=1,p=1$!!!$AA"},
		{"scrypt bad params", NewScrypt(2, 1, 1), "$scrypt$x=y$AA$AA"},
		{"scrypt four parts", NewScrypt(2, 1, 1), "$scrypt$N=2,r=1,p=1$AA"},
		{"pbkdf2 bad iter", NewPBKDF2SHA256(1), "$pbkdf2-sha256$i=zero$AA$AA"},
		{"empty", NewScrypt(2, 1, 1), ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ok, err := tc.h.VerifyPassword(tc.enc, []byte("x"))
			if err == nil {
				t.Fatalf("VerifyPassword(%q) = (%v, nil), want error", tc.enc, ok)
			}
			if ok {
				t.Fatalf("malformed input must never verify: %q", tc.enc)
			}
		})
	}
}

// TestLengthMismatch covers §5 test 9: a truncated digest compares false, nil.
func TestLengthMismatch(t *testing.T) {
	h := NewArgon2id(19456, 2, 1)
	enc, err := h.HashPassword([]byte(fixturePassword))
	if err != nil {
		t.Fatal(err)
	}
	// Drop the last base64 char of the digest -> decodes to a shorter key.
	truncated := enc[:len(enc)-1]
	ok, err := h.VerifyPassword(truncated, []byte(fixturePassword))
	if err != nil {
		t.Fatalf("length-mismatch verify: %v", err)
	}
	if ok {
		t.Fatal("truncated digest must not verify")
	}
}
