// Package token is the token composer: it turns the per-tenant token policy
// and the per-client JOSE metadata into a fail-closed decision about what may
// be issued. It owns format/algorithm enforcement for the storage boundary and
// is engine-independent (D016 §7.14).
package token

import (
	"fmt"
	"strings"
	"time"

	"github.com/VinodAtwal/Asmita/modules/authn/internal/jose"
)

// TenantPolicy is the authn.tenant_token_policy row's JOSE-relevant shape.
type TenantPolicy struct {
	JWSAlgs       []string
	JWEAlgs       []string
	JWEEncs       []string
	IDTokenFormat string
	// AccessTokenFormat is the tenant's allowed access-token format set
	// (⊆ {opaque,jwt}); the migration widened the column to text[] so a tenant
	// can allow JWT for confidential clients only (023d §7.2).
	AccessTokenFormat []string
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
	// Confidential is true only for a web client holding a secret. Public
	// clients (spa/native) may never receive a JWT access token (023d §7.2).
	Confidential bool
}

// Format describes the effective, allowed token encodings for one client.
type Format struct {
	IDTokenSignedAlg string
	AccessTokenType  string
}

// JWTAccessTTLMax is the hard cap on a JWT access token's lifetime: the
// denylist is best-effort across replicas, so a short TTL is the primary bound
// (023d §3/§4).
const JWTAccessTTLMax = 5 * time.Minute

// ClampJWTAccessTTL bounds a resolved JWT access-token lifetime to
// (0, JWTAccessTTLMax]; the bool reports whether a clamp happened so the caller
// can warn and audit (023d §6 #7).
func ClampJWTAccessTTL(d time.Duration) (time.Duration, bool) {
	if d <= 0 || d > JWTAccessTTLMax {
		return JWTAccessTTLMax, true
	}
	return d, false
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
	// Enforce the tenant's access-token format set (D017 §5.6 D4-A, 016 §8 #4,
	// 023d §7.2): a client declaring a type outside the tenant's effective set is
	// rejected at load — never a silent downgrade.
	if len(p.AccessTokenFormat) > 0 && c.AccessTokenType != "" && !contains(p.AccessTokenFormat, c.AccessTokenType) {
		return Format{}, fmt.Errorf("%w: access_token_type %q outside tenant policy %q", jose.ErrUnsupportedFormat, c.AccessTokenType, p.AccessTokenFormat)
	}
	// JWT access tokens are confidential-clients-only (023d §3/§6 #3): a public
	// client cannot keep a token secret and cannot be the audience of a
	// centrally-revocable design.
	if strings.EqualFold(c.AccessTokenType, "jwt") && !c.Confidential {
		return Format{}, fmt.Errorf("%w: jwt access tokens require a confidential client", jose.ErrUnsupportedFormat)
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
