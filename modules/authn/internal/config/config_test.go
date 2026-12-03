package config

import (
	"encoding/base64"
	"strings"
	"testing"
	"time"
)

func TestDecodeKey(t *testing.T) {
	good := base64.StdEncoding.EncodeToString(make([]byte, 32))
	if _, err := decodeKey("K", good); err != nil {
		t.Fatalf("decodeKey(valid) err = %v", err)
	}
	for name, val := range map[string]string{
		"empty":      "",
		"short":      base64.StdEncoding.EncodeToString(make([]byte, 31)),
		"long":       base64.StdEncoding.EncodeToString(make([]byte, 33)),
		"not base64": "!!!not-base64!!!",
	} {
		if _, err := decodeKey("K", val); err == nil {
			t.Errorf("decodeKey(%s) err = nil, want error", name)
		}
	}
}

// D016 §8 #5: a valid environment yields the documented defaults; every
// missing or malformed required value is a fatal parse error (deny closed).
func TestFromEnv(t *testing.T) {
	setValid := func(t *testing.T) {
		t.Setenv("AUTHN_ISSUER_BASE", "https://id.example.com")
		t.Setenv("AUTHN_TOKEN_CRYPTO_KEY", base64.StdEncoding.EncodeToString(make([]byte, 32)))
		t.Setenv("AUTHN_SIGNING_KEY_MASTER", base64.StdEncoding.EncodeToString(make([]byte, 32)))
	}
	t.Run("defaults", func(t *testing.T) {
		setValid(t)
		c, err := FromEnv()
		if err != nil {
			t.Fatalf("FromEnv() err = %v", err)
		}
		if c.IssuerMode != ModePath {
			t.Errorf("IssuerMode = %q, want %q", c.IssuerMode, ModePath)
		}
		if c.AccessTokenTTL != 15*time.Minute || c.RefreshTokenTTL != 720*time.Hour || c.JWKSCacheTTL != 0 {
			t.Errorf("unexpected TTL defaults: access=%v refresh=%v jwks=%v", c.AccessTokenTTL, c.RefreshTokenTTL, c.JWKSCacheTTL)
		}
		if c.LoginStub || c.Insecure {
			t.Errorf("LoginStub/Insecure defaulted true")
		}
		if !strings.Contains(c.IssuerBase, "https://") {
			t.Errorf("IssuerBase = %q", c.IssuerBase)
		}
	})
	t.Run("missing base", func(t *testing.T) {
		t.Setenv("AUTHN_ISSUER_BASE", "")
		if _, err := FromEnv(); err == nil {
			t.Fatal("FromEnv() err = nil, want error")
		}
	})
	t.Run("bad mode", func(t *testing.T) {
		setValid(t)
		t.Setenv("AUTHN_ISSUER_MODE", "bogus")
		if _, err := FromEnv(); err == nil {
			t.Fatal("FromEnv() err = nil, want error")
		}
	})
	t.Run("bad bool", func(t *testing.T) {
		setValid(t)
		t.Setenv("AUTHN_INSECURE", "yes")
		if _, err := FromEnv(); err == nil {
			t.Fatal("FromEnv() err = nil, want error")
		}
	})
	t.Run("bad duration", func(t *testing.T) {
		setValid(t)
		t.Setenv("AUTHN_ACCESS_TOKEN_TTL", "soon")
		if _, err := FromEnv(); err == nil {
			t.Fatal("FromEnv() err = nil, want error")
		}
	})
	t.Run("zero duration", func(t *testing.T) {
		setValid(t)
		t.Setenv("AUTHN_ACCESS_TOKEN_TTL", "0s")
		if _, err := FromEnv(); err == nil {
			t.Fatal("FromEnv() err = nil, want error")
		}
	})
	t.Run("jwks ttl zero allowed", func(t *testing.T) {
		// 035 §8 Q5=A: this knob's zero value IS the shipped default (0 =
		// always-fresh JWKS), so an explicit 0 must parse to0 like unset —
		// scripts/oidc-conformance.sh pins AUTHN_JWKS_CACHE_TTL=0s and an
		// envDuration-style boot error there kills the OP before it listens.
		setValid(t)
		t.Setenv("AUTHN_JWKS_CACHE_TTL", "0s")
		c, err := FromEnv()
		if err != nil {
			t.Fatalf("FromEnv() with AUTHN_JWKS_CACHE_TTL=0s err = %v", err)
		}
		if c.JWKSCacheTTL != 0 {
			t.Errorf("JWKSCacheTTL = %v, want 0", c.JWKSCacheTTL)
		}
		t.Setenv("AUTHN_JWKS_CACHE_TTL", "-1s")
		if _, err := FromEnv(); err == nil {
			t.Fatal("FromEnv() with negative JWKS TTL err = nil, want error")
		}
	})
}

func TestEnabled(t *testing.T) {
	t.Setenv("AUTHN_ISSUER_BASE", "")
	if Enabled() {
		t.Error("Enabled() = true with empty base")
	}
	t.Setenv("AUTHN_ISSUER_BASE", "https://id.example.com")
	if !Enabled() {
		t.Error("Enabled() = false with base set")
	}
}
