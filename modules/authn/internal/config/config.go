// Package config parses and validates the authn boot configuration from the
// environment. Every value is deny-closed: a missing or malformed required
// value is a fatal boot error, never a silent default (D016 §7.9b).
package config

import (
	"encoding/base64"
	"errors"
	"fmt"
	"net"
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
	// AllowInsecureLogout permits http backchannel_logout_uri for
	// loopback/private hosts (023c §7.4/§8 #3, Q3 = default off).
	AllowInsecureLogout bool
	// TrustedProxyHeaders gates CDN/proxy location capture (023a §7.3). Off by
	// default; the allow-list below must also match for any header to be read.
	TrustedProxyHeaders bool
	// TrustedProxyCIDRs is the immediate-peer allow-list for reading location
	// headers. Empty makes the flag inert (no header is read).
	TrustedProxyCIDRs []*net.IPNet
	// LocationCountryHeader / LocationCityHeader are the header names read from a
	// trusted hop (default CF-IPCountry / CF-IPCity).
	LocationCountryHeader string
	LocationCityHeader    string
	// SessionPurgeInterval drives the system_batch session maintenance ticker
	// (023a §7.8). Default 1h; 0 disables it.
	SessionPurgeInterval time.Duration

	// WebAuthnDevRPID is the dev single-RP override for WebAuthn (026a §4). It is
	// honoured ONLY when Insecure is set; empty in production.
	WebAuthnDevRPID string

	// NotifierTransport selects the recovery notification sink (032eb §8.1):
	// "log" (default — a structured Warn, never the secret) or "smtp".
	NotifierTransport string
	// SMTPAddr is the SMTP host:port used when NotifierTransport is "smtp".
	SMTPAddr string
	// SMTPFrom is the envelope sender; required with "smtp".
	SMTPFrom string
	// SMTPUsername/SMTPPassword are optional AUTH credentials. The password is a
	// secret: env-only, never logged (STRUCTURE rule 7).
	SMTPUsername string
	SMTPPassword string
	// SMTPTimeout is the per-send dial/deadline budget.
	SMTPTimeout time.Duration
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
	// Dev single-RP override (026a §4): only meaningful with AUTHN_INSECURE; the
	// deriver also enforces that constraint, so a stray value is inert.
	c.WebAuthnDevRPID = strings.TrimSpace(os.Getenv("AUTHN_WEBAUTHN_DEV_RPID"))
	// 0 = always-fresh JWKS (the default since 035 §3.4/Q1=A); a non-zero TTL
	// reintroduces the post-rotation staleness window where /keys serves a set
	// missing the new kid until the TTL lapses. AllowZero, not envDuration: the
	// zero value IS the shipped default, so an explicit 0/0s must mean the same
	// thing as unset (035 §8 Q5=A) — a boot error there would break
	// scripts/oidc-conformance.sh, which pins AUTHN_JWKS_CACHE_TTL=0s.
	if c.JWKSCacheTTL, err = envDurationAllowZero("AUTHN_JWKS_CACHE_TTL", 0); err != nil {
		return Config{}, err
	}
	if c.AccessTokenTTL, err = envDuration("AUTHN_ACCESS_TOKEN_TTL", 15*time.Minute); err != nil {
		return Config{}, err
	}
	if c.RefreshTokenTTL, err = envDuration("AUTHN_REFRESH_TOKEN_TTL", 720*time.Hour); err != nil {
		return Config{}, err
	}
	c.DefaultLogoutRedirectURI = strings.TrimSpace(os.Getenv("AUTHN_DEFAULT_LOGOUT_REDIRECT_URI"))
	if c.AllowInsecureLogout, err = envBool("AUTHN_LOGOUT_ALLOW_INSECURE"); err != nil {
		return Config{}, err
	}
	if c.TrustedProxyHeaders, err = envBool("TRUSTED_PROXY_HEADERS"); err != nil {
		return Config{}, err
	}
	if c.TrustedProxyCIDRs, err = envCIDRs("AUTHN_TRUSTED_PROXY_CIDRS"); err != nil {
		return Config{}, err
	}
	c.LocationCountryHeader = envOr("AUTHN_LOCATION_COUNTRY_HEADER", "CF-IPCountry")
	c.LocationCityHeader = envOr("AUTHN_LOCATION_CITY_HEADER", "CF-IPCity")
	if c.SessionPurgeInterval, err = envDurationAllowZero("AUTHN_SESSION_PURGE_INTERVAL", time.Hour); err != nil {
		return Config{}, err
	}
	if c.NotifierTransport, err = envNotifierTransport(); err != nil {
		return Config{}, err
	}
	c.SMTPAddr = strings.TrimSpace(os.Getenv("SMTP_ADDR"))
	c.SMTPFrom = strings.TrimSpace(os.Getenv("SMTP_FROM"))
	c.SMTPUsername = os.Getenv("SMTP_USERNAME")
	c.SMTPPassword = os.Getenv("SMTP_PASSWORD")
	if c.SMTPTimeout, err = envDuration("SMTP_TIMEOUT", 5*time.Second); err != nil {
		return Config{}, err
	}
	if c.NotifierTransport == NotifierSMTP && (c.SMTPAddr == "" || c.SMTPFrom == "") {
		return Config{}, errors.New("authn: NOTIFIER_TRANSPORT=smtp requires SMTP_ADDR and SMTP_FROM")
	}
	return c, nil
}

// Notifier transports (032eb §8.1). The default is the log sink, which never
// prints the secret — a misconfigured deployment loses mail, never a code.
const (
	NotifierLog  = "log"
	NotifierSMTP = "smtp"
)

// envNotifierTransport validates NOTIFIER_TRANSPORT. An unknown value is a boot
// error, never a silent fallback to the log sink (E10/B).
func envNotifierTransport() (string, error) {
	switch v := strings.TrimSpace(os.Getenv("NOTIFIER_TRANSPORT")); v {
	case "":
		return NotifierLog, nil
	case NotifierLog, NotifierSMTP:
		return v, nil
	default:
		return "", fmt.Errorf("authn: NOTIFIER_TRANSPORT must be %q or %q, got %q", NotifierLog, NotifierSMTP, v)
	}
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

// envDurationAllowZero is envDuration but accepts 0 (used to disable a ticker).
func envDurationAllowZero(k string, dflt time.Duration) (time.Duration, error) {
	v := os.Getenv(k)
	if v == "" {
		return dflt, nil
	}
	d, err := time.ParseDuration(v)
	if err != nil {
		return 0, fmt.Errorf("authn: %s: %w", k, err)
	}
	if d < 0 {
		return 0, fmt.Errorf("authn: %s must not be negative", k)
	}
	return d, nil
}

// envCIDRs parses a comma-separated CIDR allow-list; empty means no allow-list.
// A malformed entry is a fatal boot error (deny-closed).
func envCIDRs(k string) ([]*net.IPNet, error) {
	v := strings.TrimSpace(os.Getenv(k))
	if v == "" {
		return nil, nil
	}
	var out []*net.IPNet
	for _, part := range strings.Split(v, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		_, n, err := net.ParseCIDR(part)
		if err != nil {
			return nil, fmt.Errorf("authn: %s: %q is not a CIDR: %w", k, part, err)
		}
		out = append(out, n)
	}
	return out, nil
}
