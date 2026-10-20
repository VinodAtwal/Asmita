package token

import (
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/VinodAtwal/Asmita/libs/tenantconfig"
)

func decodeStrings(raw json.RawMessage) (any, error) { return tenantconfig.Strings(raw) }

func decodeString(raw json.RawMessage) (any, error) { return tenantconfig.String(raw) }

func decodeDuration(raw json.RawMessage) (any, error) { return tenantconfig.Duration(raw) }

func decodeBool(raw json.RawMessage) (any, error) { return tenantconfig.Bool(raw) }

func decodeInt(raw json.RawMessage) (any, error) {
	var n int
	if err := json.Unmarshal(raw, &n); err != nil {
		return nil, errors.New("must be an integer")
	}
	return n, nil
}

// Registry keys for the tenant token policy (D017 §5.6). These are the authn
// module's configurable surface; authn registers them with the tenant-config
// registry and reads the resolved Effective (D4-A unification).
const (
	KeyJWSAlgs           tenantconfig.Key = "authn.token.jws_algs"
	KeyJWEAlgs           tenantconfig.Key = "authn.token.jwe_algs"
	KeyJWEEncs           tenantconfig.Key = "authn.token.jwe_encs"
	KeyIDTokenFormat     tenantconfig.Key = "authn.token.id_token_format"
	KeyAccessTokenFormat tenantconfig.Key = "authn.token.access_token_format"

	// 023d token-strategy keys: the JWT access-token lifetime (hard-capped) and
	// the opt-in introspection cache TTL (default 0 = off).
	KeyJWTAccessTTL          tenantconfig.Key = "authn.token.jwt_access_ttl"
	KeyIntrospectionCacheTTL tenantconfig.Key = "authn.token.introspection_cache_ttl"

	KeyAccessTTL  tenantconfig.Key = "authn.session.access_ttl"
	KeyRefreshTTL tenantconfig.Key = "authn.session.refresh_ttl"

	// Session-lifetime keys (023 §5.3).
	KeyIdleTTL         tenantconfig.Key = "authn.session.idle_ttl"
	KeyAbsoluteTTL     tenantconfig.Key = "authn.session.absolute_ttl"
	KeyGraceSeconds    tenantconfig.Key = "authn.session.grace_seconds"
	KeyHistoryDays     tenantconfig.Key = "authn.session.history_days"
	KeyLocationEnabled tenantconfig.Key = "authn.session.location.enabled"
	KeyReuseEraser     tenantconfig.Key = "authn.session.reuse_eraser"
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

// validateFormats enforces the closed access-token format set ⊆ {opaque,jwt}
// (023d §7.2): non-empty and every member a known format.
func validateFormats(v any) error {
	s, ok := v.([]string)
	if !ok || len(s) == 0 {
		return errors.New("must be a non-empty array of token formats")
	}
	for _, f := range s {
		if f != "opaque" && f != "jwt" {
			return fmt.Errorf("%q is not a supported access-token format", f)
		}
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

// validateTTLOrZero accepts a duration >= 0 (idle_ttl may disable idle logout).
func validateTTLOrZero(v any) error {
	d, ok := v.(time.Duration)
	if !ok || d < 0 {
		return errors.New("must be a duration >= 0")
	}
	return nil
}

// validateGrace accepts 0..=300 seconds (023 §5.3).
func validateGrace(v any) error {
	n, ok := v.(int)
	if !ok || n < 0 || n > 300 {
		return errors.New("must be an integer between 0 and 300")
	}
	return nil
}

// validateHistoryDays accepts 1..=365 days (023 §5.3).
func validateHistoryDays(v any) error {
	n, ok := v.(int)
	if !ok || n < 1 || n > 365 {
		return errors.New("must be an integer between 1 and 365")
	}
	return nil
}

// validateBool accepts a boolean.
func validateBool(v any) error {
	if _, ok := v.(bool); !ok {
		return errors.New("must be a boolean")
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
		{Key: KeyAccessTokenFormat, Default: []string{"opaque"}, Decode: decodeStrings, Validate: validateFormats,
			Describe: "tenant allowed access-token formats, subset of {opaque,jwt} (default opaque only)"},
		{Key: KeyJWTAccessTTL, Default: 5 * time.Minute, Decode: decodeDuration, Validate: validateTTL,
			Describe: "JWT access-token lifetime; clamped to the 5m hard cap when longer (023d §7.2)"},
		{Key: KeyIntrospectionCacheTTL, Default: time.Duration(0), Decode: decodeDuration, Validate: validateTTLOrZero,
			Describe: "introspection positive-result cache TTL; 0 disables, capped at 60s (023d §7.5)"},
		{Key: KeyAccessTTL, Default: d.access(), Decode: decodeDuration, Validate: validateTTL,
			Describe: "tenant access-token lifetime (D017 §5.6; GDPR-EU ceiling)"},
		{Key: KeyRefreshTTL, Default: d.refresh(), Decode: decodeDuration, Validate: validateTTL,
			Describe: "tenant refresh-token lifetime (D017 §5.6; GDPR-EU ceiling)"},
		{Key: KeyIdleTTL, Default: 720 * time.Hour, Decode: decodeDuration, Validate: validateTTLOrZero,
			Describe: "session idle window reset on activity; 0 disables idle logout (023 §5.3)"},
		{Key: KeyAbsoluteTTL, Default: 2160 * time.Hour, Decode: decodeDuration, Validate: validateTTL,
			Describe: "absolute session lifetime, never extended by rotation (023 §5.3)"},
		{Key: KeyGraceSeconds, Default: 30, Decode: decodeInt, Validate: validateGrace,
			Describe: "refresh-rotation grace window in seconds, 0 = strict single-use (023 §5.3)"},
		{Key: KeyHistoryDays, Default: 30, Decode: decodeInt, Validate: validateHistoryDays,
			Describe: "visible ended-session window in days (023 §5.3)"},
		{Key: KeyLocationEnabled, Default: true, Decode: decodeBool, Validate: validateBool,
			Describe: "capture/display approximate login location from trusted proxy headers (023 §5.3)"},
		{Key: KeyReuseEraser, Default: "all_user", Decode: decodeString, Validate: validateFormat,
			Describe: "refresh-reuse eraser scope: family_grant | all_user (023 §5.3)"},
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
	p := TenantPolicy{JWSAlgs: defaultJWSAlgs, IDTokenFormat: "jws", AccessTokenFormat: []string{"opaque"}}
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
		if s, ok := v.([]string); ok && len(s) > 0 {
			p.AccessTokenFormat = s
		}
	}
	return p
}
