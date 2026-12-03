package keystore

import (
	"encoding/base64"
	"errors"
	"strings"
	"testing"

	jose "github.com/go-jose/go-jose/v4"
)

func testMaster() MasterKey {
	var m MasterKey
	for i := range m {
		m[i] = byte(i + 1)
	}
	return m
}

// D016 §8 #3/#20: only asymmetric algorithms are canonicalised; HS* is refused.
func TestCanonicalAlg(t *testing.T) {
	if got, err := canonicalAlg(""); err != nil || got != defaultAlg {
		t.Errorf("canonicalAlg(\"\") = %q, %v", got, err)
	}
	for _, alg := range SupportedAlgs() {
		if got, err := canonicalAlg(alg); err != nil || got != alg {
			t.Errorf("canonicalAlg(%q) = %q, %v", alg, got, err)
		}
	}
	for _, alg := range []string{"HS256", "none", "XX"} {
		if _, err := canonicalAlg(alg); !errors.Is(err, ErrUnsupportedAlg) {
			t.Errorf("canonicalAlg(%q) err = %v, want ErrUnsupportedAlg", alg, err)
		}
	}
}

// D016 §8 #3: every supported algorithm generates a usable keypair whose JWKs
// carry the expected kid/alg and whose private half round-trips through the
// at-rest seal.
func TestKeyGenerationAndSealRoundTrip(t *testing.T) {
	master := testMaster()
	for _, alg := range SupportedAlgs() {
		t.Run(alg, func(t *testing.T) {
			priv := newPrivateKey(alg)
			if err := priv.generate(); err != nil {
				t.Fatalf("generate: %v", err)
			}
			kid := "t-tenant-1"
			pubJWK, err := jwkJSON(priv.public(), alg, kid)
			if err != nil {
				t.Fatalf("public jwk: %v", err)
			}
			privJWK, err := jwkJSON(priv.signer(), alg, kid)
			if err != nil {
				t.Fatalf("private jwk: %v", err)
			}
			if strings.Contains(string(pubJWK), `"d"`) {
				t.Errorf("public JWK leaked private material: %s", pubJWK)
			}
			if !strings.Contains(string(privJWK), `"d"`) {
				t.Errorf("private JWK missing private material: %s", privJWK)
			}
			var parsed jose.JSONWebKey
			if err := parsed.UnmarshalJSON(privJWK); err != nil {
				t.Fatalf("unmarshal private jwk: %v", err)
			}
			if parsed.KeyID != kid || parsed.Algorithm != alg {
				t.Errorf("parsed JWK kid=%q alg=%q", parsed.KeyID, parsed.Algorithm)
			}

			sealed, err := seal(master, privJWK)
			if err != nil {
				t.Fatalf("seal: %v", err)
			}
			out, err := DecryptPrivate(master, sealed)
			if err != nil {
				t.Fatalf("DecryptPrivate: %v", err)
			}
			if string(out) != string(privJWK) {
				t.Errorf("decrypted JWK differs from sealed plaintext")
			}
		})
	}
}

func TestDecryptPrivateFailClosed(t *testing.T) {
	master := testMaster()
	sealed, err := seal(master, []byte("secret"))
	if err != nil {
		t.Fatal(err)
	}
	// Wrong master key.
	var other MasterKey
	if _, err := DecryptPrivate(other, sealed); err == nil {
		t.Error("DecryptPrivate with wrong master succeeded")
	}
	// Non-base64 input.
	if _, err := DecryptPrivate(master, "!!!not-base64!!!"); err == nil {
		t.Error("DecryptPrivate(non-base64) err = nil")
	}
	// Too short to hold a nonce.
	short := base64.StdEncoding.EncodeToString([]byte("x"))
	if _, err := DecryptPrivate(master, short); err == nil {
		t.Error("DecryptPrivate(short) err = nil")
	}
	// Tampered ciphertext.
	raw, _ := base64.StdEncoding.DecodeString(func() string {
		s, _ := seal(master, []byte("hello"))
		return s
	}())
	raw[len(raw)-1] ^= 0xff
	if _, err := DecryptPrivate(master, base64.StdEncoding.EncodeToString(raw)); err == nil {
		t.Error("DecryptPrivate(tampered) err = nil")
	}
}
