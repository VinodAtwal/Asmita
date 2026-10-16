// Package config parses and validates the authn boot configuration from the
// environment. Every value is deny-closed: a missing or malformed required
// value is a fatal boot error, never a silent default (D016 §7.9b).
package config

import (
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"
)

const (
	ModePath      = "path"
	ModeSubdomain = "subdomain"
)

type Config struct {
	IssuerBase       string
	IssuerMode       string
	TokenCryptoKey   [32]byte
	SigningKeyMaster [32]byte
	LoginStub        bool
	Insecure         bool
	JWKSCacheTTL     time.Duration
	AccessTokenTTL   time.Duration
	RefreshTokenTTL  time.Duration
	// DefaultLogoutRedirectURI is the fallback post-logout landing page when a
	// client registers none (§7.5). Optional; empty means the OP registers none.
	DefaultLogoutRedirectURI string
}

// Enabled reports whether AUTHN_ISSUER_BASE is set. Unset means authn mounts no
// route at all (deny-closed), so the rest of the config is never required.
func Enabled() bool { return strings.TrimSpace(os.Getenv("AUTHN_ISSUER_BASE")) != "" }

func FromEnv() (Config, error) {
	var c Config
	c.IssuerBase = strings.TrimSpace(os.Getenv("AUTHN_ISSUER_BASE"))
	if c.IssuerBase == "" {
		return Config{}, errors.New("authn: AUTHN_ISSUER_BASE is required")
	}
	c.IssuerMode = envOr("AUTHN_ISSUER_MODE", ModePath)
	if c.IssuerMode != ModePath && c.IssuerMode != ModeSubdomain {
		return Config{}, fmt.Errorf("authn: AUTHN_ISSUER_MODE %q must be %q or %q", c.IssuerMode, ModePath, ModeSubdomain)
	}
	var err error
	if c.TokenCryptoKey, err = decodeKey("AUTHN_TOKEN_CRYPTO_KEY", os.Getenv("AUTHN_TOKEN_CRYPTO_KEY")); err != nil {
		return Config{}, err
	}
	if c.SigningKeyMaster, err = decodeKey("AUTHN_SIGNING_KEY_MASTER", os.Getenv("AUTHN_SIGNING_KEY_MASTER")); err != nil {
		return Config{}, err
	}
	if c.LoginStub, err = envBool("AUTHN_LOGIN_STUB"); err != nil {
		return Config{}, err
	}
	if c.Insecure, err = envBool("AUTHN_INSECURE"); err != nil {
		return Config{}, err
	}
	if c.JWKSCacheTTL, err = envDuration("AUTHN_JWKS_CACHE_TTL", 300*time.Second); err != nil {
		return Config{}, err
	}
	if c.AccessTokenTTL, err = envDuration("AUTHN_ACCESS_TOKEN_TTL", 15*time.Minute); err != nil {
		return Config{}, err
	}
	if c.RefreshTokenTTL, err = envDuration("AUTHN_REFRESH_TOKEN_TTL", 720*time.Hour); err != nil {
		return Config{}, err
	}
	c.DefaultLogoutRedirectURI = strings.TrimSpace(os.Getenv("AUTHN_DEFAULT_LOGOUT_REDIRECT_URI"))
	return c, nil
}

func decodeKey(name, val string) ([32]byte, error) {
	var key [32]byte
	if val == "" {
		return key, fmt.Errorf("authn: %s is required", name)
	}
	raw, err := base64.StdEncoding.DecodeString(val)
	if err != nil {
		return key, fmt.Errorf("authn: %s is not base64: %w", name, err)
	}
	if len(raw) != 32 {
		return key, fmt.Errorf("authn: %s must decode to exactly 32 bytes, got %d", name, len(raw))
	}
	copy(key[:], raw)
	return key, nil
}

func envOr(k, dflt string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return dflt
}

func envBool(k string) (bool, error) {
	switch os.Getenv(k) {
	case "", "0":
		return false, nil
	case "1":
		return true, nil
	default:
		return false, fmt.Errorf("authn: %s must be 0 or 1", k)
	}
}

func envDuration(k string, dflt time.Duration) (time.Duration, error) {
	v := os.Getenv(k)
	if v == "" {
		return dflt, nil
	}
	d, err := time.ParseDuration(v)
	if err != nil {
		return 0, fmt.Errorf("authn: %s: %w", k, err)
	}
	if d <= 0 {
		return 0, fmt.Errorf("authn: %s must be positive", k)
	}
	return d, nil
}
