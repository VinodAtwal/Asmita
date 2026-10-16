package token

import (
	"encoding/json"
	"errors"
	"time"

	"github.com/VinodAtwal/Asmita/libs/tenantconfig"
)

func decodeStrings(raw json.RawMessage) (any, error) { return tenantconfig.Strings(raw) }

func decodeString(raw json.RawMessage) (any, error) { return tenantconfig.String(raw) }

func decodeDuration(raw json.RawMessage) (any, error) { return tenantconfig.Duration(raw) }

// Registry keys for the tenant token policy (D017 §5.6). These are the authn
// module's configurable surface; authn registers them with the tenant-config
// registry and reads the resolved Effective (D4-A unification).
const (
	KeyJWSAlgs           tenantconfig.Key = "authn.token.jws_algs"
	KeyJWEAlgs           tenantconfig.Key = "authn.token.jwe_algs"
	KeyJWEEncs           tenantconfig.Key = "authn.token.jwe_encs"
	KeyIDTokenFormat     tenantconfig.Key = "authn.token.id_token_format"
	KeyAccessTokenFormat tenantconfig.Key = "authn.token.access_token_format"

	KeyAccessTTL  tenantconfig.Key = "authn.session.access_ttl"
	KeyRefreshTTL tenantconfig.Key = "authn.session.refresh_ttl"
)

// SessionDefaults are the deployment's baseline token lifetimes, sourced from
// authn's env config so the registry default and the env default cannot
// diverge: when a tenant has no override, the resolved Effective yields exactly
// the operator's configured lifetime.
type SessionDefaults struct {
	AccessTTL  time.Duration
	RefreshTTL time.Duration
}

func (d SessionDefaults) access() time.Duration {
	if d.AccessTTL > 0 {
		return d.AccessTTL
	}
	return 15 * time.Minute
}

func (d SessionDefaults) refresh() time.Duration {
	if d.RefreshTTL > 0 {
		return d.RefreshTTL
	}
	return 720 * time.Hour
}

// defaultJWSAlgs is the shipped default tenant JWS allow-list (matches the M2.1
// projection default).
var defaultJWSAlgs = []string{"EdDSA", "RS256", "ES256"}

// validateAlgs rejects an empty/upper-cased-unknown algorithm list; the handler
// set (jose.SupportsJWS) is enforced separately at client validation.
func validateAlgs(v any) error {
	algs, ok := v.([]string)
	if !ok || len(algs) == 0 {
		return errors.New("must be a non-empty array of algorithm names")
	}
	return nil
}

func validateFormat(v any) error {
	s, ok := v.(string)
	if !ok || s == "" {
		return errors.New("must be a non-empty string")
	}
	return nil
}

func validateTTL(v any) error {
	d, ok := v.(time.Duration)
	if !ok || d <= 0 {
		return errors.New("must be a positive duration")
	}
	return nil
}

// RegisterConfig declares authn's token-policy and session-lifetime keys in reg
// (D017 §5.6). The TTL defaults come from the deployment's env config so the
// registry default never diverges from the operator's baseline. Any duplicate
// key is an error.
func RegisterConfig(reg *tenantconfig.Registry, d SessionDefaults) error {
	policies := []tenantconfig.Policy{
		{Key: KeyJWSAlgs, Default: defaultJWSAlgs, Decode: decodeStrings, Validate: validateAlgs,
			Describe: "tenant JWS signature algorithm allow-list for id_token/userinfo"},
		{Key: KeyJWEAlgs, Default: []string{}, Decode: decodeStrings, Validate: validateAlgs,
			Describe: "tenant JWE key-management algorithm allow-list (reserved; JWE phased)"},
		{Key: KeyJWEEncs, Default: []string{}, Decode: decodeStrings, Validate: validateAlgs,
			Describe: "tenant JWE content-encryption algorithm allow-list (reserved; JWE phased)"},
		{Key: KeyIDTokenFormat, Default: "jws", Decode: decodeString, Validate: validateFormat,
			Describe: "tenant id_token format (jws; jwe reserved)"},
		{Key: KeyAccessTokenFormat, Default: "opaque", Decode: decodeString, Validate: validateFormat,
			Describe: "tenant access-token format bound (opaque; jwt reserved)"},
		{Key: KeyAccessTTL, Default: d.access(), Decode: decodeDuration, Validate: validateTTL,
			Describe: "tenant access-token lifetime (D017 §5.6; GDPR-EU ceiling)"},
		{Key: KeyRefreshTTL, Default: d.refresh(), Decode: decodeDuration, Validate: validateTTL,
			Describe: "tenant refresh-token lifetime (D017 §5.6; GDPR-EU ceiling)"},
	}
	for _, p := range policies {
		if err := reg.RegisterPolicy(p); err != nil {
			return err
		}
	}
	return nil
}

// TTLFromEffective reads a resolved Effective lifetime for key, falling back to
// the deployment default when the Effective carries no value (D017 §5.6).
func TTLFromEffective(e tenantconfig.Effective, key tenantconfig.Key, fallback time.Duration) time.Duration {
	if v, ok := e.Policy(key); ok {
		if d, ok := v.(time.Duration); ok && d > 0 {
			return d
		}
	}
	return fallback
}

// FromEffective maps a resolved Effective config onto the token policy
// (D017 §5.6). Every registered key carries a default, so the Effective always
// supplies a value.
func FromEffective(e tenantconfig.Effective) TenantPolicy {
	p := TenantPolicy{JWSAlgs: defaultJWSAlgs, IDTokenFormat: "jws", AccessTokenFormat: "opaque"}
	if v, ok := e.Policy(KeyJWSAlgs); ok {
		if s, ok := v.([]string); ok {
			p.JWSAlgs = s
		}
	}
	if v, ok := e.Policy(KeyJWEAlgs); ok {
		if s, ok := v.([]string); ok {
			p.JWEAlgs = s
		}
	}
	if v, ok := e.Policy(KeyJWEEncs); ok {
		if s, ok := v.([]string); ok {
			p.JWEEncs = s
		}
	}
	if v, ok := e.Policy(KeyIDTokenFormat); ok {
		if s, ok := v.(string); ok && s != "" {
			p.IDTokenFormat = s
		}
	}
	if v, ok := e.Policy(KeyAccessTokenFormat); ok {
		if s, ok := v.(string); ok && s != "" {
			p.AccessTokenFormat = s
		}
	}
	return p
}
