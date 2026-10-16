// Package token is the token composer: it turns the per-tenant token policy
// and the per-client JOSE metadata into a fail-closed decision about what may
// be issued. It owns format/algorithm enforcement for the storage boundary and
// is engine-independent (D016 §7.14).
package token

import (
	"fmt"
	"strings"

	"github.com/VinodAtwal/Asmita/modules/authn/internal/jose"
)

// TenantPolicy is the authn.tenant_token_policy row's JOSE-relevant shape.
type TenantPolicy struct {
	JWSAlgs           []string
	JWEAlgs           []string
	JWEEncs           []string
	IDTokenFormat     string
	AccessTokenFormat string
}

// ClientPolicy is the authn.clients row's declared JOSE metadata.
type ClientPolicy struct {
	AccessTokenType       string
	IDTokenSignedAlg      string
	IDTokenFormat         string
	IDTokenEncryptedAlg   string
	IDTokenEncryptionEnc  string
	UserinfoSignedAlg     string
	UserinfoEncryptedAlg  string
	UserinfoEncryptionEnc string
}

// Format describes the effective, allowed token encodings for one client.
type Format struct {
	IDTokenSignedAlg string
	AccessTokenType  string
}

// Validate rejects a client whose declared formats/algorithms the tenant policy
// (or the shipped handler set) does not cover. Encryption is a clean
// "unsupported" error, never a silent downgrade to JWS.
func Validate(p TenantPolicy, c ClientPolicy) (Format, error) {
	if p.IDTokenFormat != "" && p.IDTokenFormat != "jws" {
		return Format{}, fmt.Errorf("%w: tenant id_token_format %q", jose.ErrUnsupportedFormat, p.IDTokenFormat)
	}
	if c.IDTokenFormat != "jws" {
		return Format{}, fmt.Errorf("%w: id_token_format %q", jose.ErrUnsupportedFormat, c.IDTokenFormat)
	}
	if c.IDTokenEncryptedAlg != "" || c.IDTokenEncryptionEnc != "" {
		return Format{}, fmt.Errorf("%w: encrypted id_token", jose.ErrUnsupportedFormat)
	}
	if c.UserinfoEncryptedAlg != "" || c.UserinfoEncryptionEnc != "" {
		return Format{}, fmt.Errorf("%w: encrypted userinfo", jose.ErrUnsupportedFormat)
	}
	if c.IDTokenSignedAlg == "" {
		return Format{}, fmt.Errorf("%w: id_token_signed_alg is required", jose.ErrUnsupportedAlg)
	}
	if !contains(p.JWSAlgs, c.IDTokenSignedAlg) {
		return Format{}, fmt.Errorf("%w: id_token_signed_alg %q outside tenant policy", jose.ErrUnsupportedAlg, c.IDTokenSignedAlg)
	}
	if !jose.SupportsJWS(c.IDTokenSignedAlg) {
		return Format{}, fmt.Errorf("%w: id_token_signed_alg %q", jose.ErrUnsupportedAlg, c.IDTokenSignedAlg)
	}
	if c.UserinfoSignedAlg != "" {
		if !contains(p.JWSAlgs, c.UserinfoSignedAlg) || !jose.SupportsJWS(c.UserinfoSignedAlg) {
			return Format{}, fmt.Errorf("%w: userinfo_signed_alg %q", jose.ErrUnsupportedAlg, c.UserinfoSignedAlg)
		}
	}
	// Enforce the tenant's access-token format bound (D017 §5.6 D4-A, 016 §8 #4):
	// a client declaring a type outside the tenant's effective format is rejected
	// at load — never a silent downgrade.
	if p.AccessTokenFormat != "" && c.AccessTokenType != "" && !strings.EqualFold(p.AccessTokenFormat, c.AccessTokenType) {
		return Format{}, fmt.Errorf("%w: access_token_type %q outside tenant policy %q", jose.ErrUnsupportedFormat, c.AccessTokenType, p.AccessTokenFormat)
	}
	return Format{IDTokenSignedAlg: c.IDTokenSignedAlg, AccessTokenType: c.AccessTokenType}, nil
}

func contains(list []string, want string) bool {
	for _, v := range list {
		if strings.EqualFold(v, want) {
			return true
		}
	}
	return false
}
