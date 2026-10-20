package token

import (
	"errors"
	"testing"
	"time"

	"github.com/VinodAtwal/Asmita/modules/authn/internal/jose"
)

func defaultPolicy() TenantPolicy {
	return TenantPolicy{JWSAlgs: []string{"EdDSA", "RS256", "ES256"}, IDTokenFormat: "jws", AccessTokenFormat: []string{"opaque"}}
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
		{"client access_token_type outside tenant format", TenantPolicy{JWSAlgs: []string{"EdDSA"}, IDTokenFormat: "jws", AccessTokenFormat: []string{"opaque"}}, ClientPolicy{IDTokenSignedAlg: "EdDSA", IDTokenFormat: "jws", AccessTokenType: "jwt"}, "", jose.ErrUnsupportedFormat},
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

// 023d §8 #1/#2: the access-token format is a set (per-client opt-in) and JWT is
// confidential-clients-only. Every case here pairs a client that would otherwise
// pass the id_token checks.
func TestValidateAccessTokenFormatSet(t *testing.T) {
	signed := ClientPolicy{IDTokenSignedAlg: "EdDSA", IDTokenFormat: "jws", AccessTokenType: "jwt", Confidential: true}
	public := signed
	public.Confidential = false
	opaque := ClientPolicy{IDTokenSignedAlg: "EdDSA", IDTokenFormat: "jws", AccessTokenType: "opaque"}
	policy := func(formats ...string) TenantPolicy {
		return TenantPolicy{JWSAlgs: []string{"EdDSA"}, IDTokenFormat: "jws", AccessTokenFormat: formats}
	}
	tests := []struct {
		name    string
		policy  TenantPolicy
		client  ClientPolicy
		wantErr bool
	}{
		{"{opaque} rejects jwt client", policy("opaque"), signed, true},
		{"{opaque,jwt} allows confidential jwt", policy("opaque", "jwt"), signed, false},
		{"{jwt} rejects opaque client", policy("jwt"), opaque, true},
		{"{opaque,jwt} rejects public jwt client", policy("opaque", "jwt"), public, true},
		{"{jwt} allows confidential jwt", policy("jwt"), signed, false},
		{"{opaque} allows opaque", policy("opaque"), opaque, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Validate(tt.policy, tt.client)
			if tt.wantErr {
				if !errors.Is(err, jose.ErrUnsupportedFormat) {
					t.Fatalf("Validate() err = %v, want ErrUnsupportedFormat", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("Validate() unexpected err = %v", err)
			}
			if got.AccessTokenType != tt.client.AccessTokenType {
				t.Errorf("AccessTokenType = %q, want %q", got.AccessTokenType, tt.client.AccessTokenType)
			}
		})
	}
}

// 023d §8 #4: a JWT access-token lifetime is clamped to (0, 5m].
func TestClampJWTAccessTTL(t *testing.T) {
	tests := []struct {
		in        time.Duration
		want      time.Duration
		wantClamp bool
	}{
		{0, JWTAccessTTLMax, true},
		{-time.Minute, JWTAccessTTLMax, true},
		{time.Hour, JWTAccessTTLMax, true},
		{5 * time.Minute, 5 * time.Minute, false},
		{60 * time.Second, 60 * time.Second, false},
	}
	for _, tt := range tests {
		got, clamped := ClampJWTAccessTTL(tt.in)
		if got != tt.want || clamped != tt.wantClamp {
			t.Errorf("ClampJWTAccessTTL(%v) = %v, %v; want %v, %v", tt.in, got, clamped, tt.want, tt.wantClamp)
		}
	}
}
