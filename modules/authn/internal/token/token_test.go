package token

import (
	"errors"
	"testing"

	"github.com/VinodAtwal/Asmita/modules/authn/internal/jose"
)

func defaultPolicy() TenantPolicy {
	return TenantPolicy{JWSAlgs: []string{"EdDSA", "RS256", "ES256"}, IDTokenFormat: "jws", AccessTokenFormat: "opaque"}
}

// D016 §8 #4/#19: the composer accepts a covered JWS client and fails closed on
// encryption, a format the tenant does not allow, or an algorithm outside the
// tenant policy / shipped handler set.
func TestValidate(t *testing.T) {
	tests := []struct {
		name    string
		policy  TenantPolicy
		client  ClientPolicy
		wantAlg string
		wantErr error
	}{
		{"eddsa ok", defaultPolicy(), ClientPolicy{IDTokenSignedAlg: "EdDSA", IDTokenFormat: "jws"}, "EdDSA", nil},
		{"case-insensitive match", defaultPolicy(), ClientPolicy{IDTokenSignedAlg: "eddsa", IDTokenFormat: "jws"}, "eddsa", nil},
		{"rs256 ok", defaultPolicy(), ClientPolicy{IDTokenSignedAlg: "RS256", IDTokenFormat: "jws"}, "RS256", nil},
		{"userinfo signed ok", defaultPolicy(), ClientPolicy{IDTokenSignedAlg: "EdDSA", IDTokenFormat: "jws", UserinfoSignedAlg: "ES256"}, "EdDSA", nil},
		{"tenant format jwe", TenantPolicy{JWSAlgs: []string{"EdDSA"}, IDTokenFormat: "jwe"}, ClientPolicy{IDTokenSignedAlg: "EdDSA", IDTokenFormat: "jws"}, "", jose.ErrUnsupportedFormat},
		{"client format empty", defaultPolicy(), ClientPolicy{IDTokenSignedAlg: "EdDSA"}, "", jose.ErrUnsupportedFormat},
		{"encrypted id_token", defaultPolicy(), ClientPolicy{IDTokenSignedAlg: "EdDSA", IDTokenFormat: "jws", IDTokenEncryptedAlg: "RSA-OAEP"}, "", jose.ErrUnsupportedFormat},
		{"encrypted userinfo", defaultPolicy(), ClientPolicy{IDTokenSignedAlg: "EdDSA", IDTokenFormat: "jws", UserinfoEncryptionEnc: "A256GCM"}, "", jose.ErrUnsupportedFormat},
		{"missing signed alg", defaultPolicy(), ClientPolicy{IDTokenFormat: "jws"}, "", jose.ErrUnsupportedAlg},
		{"alg outside policy", defaultPolicy(), ClientPolicy{IDTokenSignedAlg: "PS256", IDTokenFormat: "jws"}, "", jose.ErrUnsupportedAlg},
		// §8 #20: tenant allows only EdDSA; a client asking RS256 is rejected at load.
		{"tenant eddsa-only rejects rs256", TenantPolicy{JWSAlgs: []string{"EdDSA"}, IDTokenFormat: "jws"}, ClientPolicy{IDTokenSignedAlg: "RS256", IDTokenFormat: "jws"}, "", jose.ErrUnsupportedAlg},
		{"client access_token_type outside tenant format", TenantPolicy{JWSAlgs: []string{"EdDSA"}, IDTokenFormat: "jws", AccessTokenFormat: "opaque"}, ClientPolicy{IDTokenSignedAlg: "EdDSA", IDTokenFormat: "jws", AccessTokenType: "jwt"}, "", jose.ErrUnsupportedFormat},
		{"alg not in handler set", TenantPolicy{JWSAlgs: []string{"HS256"}, IDTokenFormat: "jws"}, ClientPolicy{IDTokenSignedAlg: "HS256", IDTokenFormat: "jws"}, "", jose.ErrUnsupportedAlg},
		{"userinfo alg outside policy", defaultPolicy(), ClientPolicy{IDTokenSignedAlg: "EdDSA", IDTokenFormat: "jws", UserinfoSignedAlg: "HS256"}, "", jose.ErrUnsupportedAlg},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Validate(tt.policy, tt.client)
			if tt.wantErr != nil {
				if !errors.Is(err, tt.wantErr) {
					t.Fatalf("Validate() err = %v, want %v", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("Validate() unexpected err = %v", err)
			}
			if got.IDTokenSignedAlg != tt.wantAlg {
				t.Errorf("IDTokenSignedAlg = %q, want %q", got.IDTokenSignedAlg, tt.wantAlg)
			}
		})
	}
}
