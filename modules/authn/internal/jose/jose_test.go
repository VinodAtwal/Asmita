package jose

import "testing"

// D016 §8 #20: the shipped JWS allow-list admits asymmetric algorithms
// (case-insensitively) and refuses HMAC / none / unknown (fail closed).
func TestSupportsJWS(t *testing.T) {
	allow := []string{"EdDSA", "RS256", "RS384", "RS512", "ES256", "ES384", "ES512", "PS256", "PS384", "PS512", "eddsa", "rs256"}
	for _, alg := range allow {
		if !SupportsJWS(alg) {
			t.Errorf("SupportsJWS(%q) = false, want true", alg)
		}
	}
	deny := []string{"", "none", "HS256", "HS384", "HS512", "hs256", "XX256", "RS255"}
	for _, alg := range deny {
		if SupportsJWS(alg) {
			t.Errorf("SupportsJWS(%q) = true, want false", alg)
		}
	}
}

func TestSupportsJWSTrimsWhitespace(t *testing.T) {
	if !SupportsJWS("  ES256  ") {
		t.Error("SupportsJWS should trim surrounding whitespace")
	}
}
