package token

import (
	"testing"
	"time"

	"github.com/VinodAtwal/Asmita/libs/tenantconfig"
)

func TestRegisterConfigAndFromEffective(t *testing.T) {
	reg := tenantconfig.NewRegistry()
	if err := RegisterConfig(reg, SessionDefaults{}); err != nil {
		t.Fatal(err)
	}
	if err := RegisterConfig(reg, SessionDefaults{}); err == nil {
		t.Fatal("duplicate registration must fail")
	}

	eff, err := tenantconfig.Resolve(reg, nil, tenantconfig.Stored{
		Policies: map[tenantconfig.Key]any{
			KeyJWSAlgs:           []string{"RS256"},
			KeyAccessTokenFormat: []string{"opaque", "jwt"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	p := FromEffective(eff)
	if len(p.JWSAlgs) != 1 || p.JWSAlgs[0] != "RS256" {
		t.Errorf("JWSAlgs = %v, want [RS256]", p.JWSAlgs)
	}
	if len(p.AccessTokenFormat) != 2 || p.AccessTokenFormat[0] != "opaque" || p.AccessTokenFormat[1] != "jwt" {
		t.Errorf("AccessTokenFormat = %v, want [opaque jwt]", p.AccessTokenFormat)
	}
	if p.IDTokenFormat != "jws" {
		t.Errorf("IDTokenFormat = %q, want default jws", p.IDTokenFormat)
	}
	if got := TTLFromEffective(eff, KeyAccessTTL, time.Hour); got != 15*time.Minute {
		t.Errorf("AccessTTL = %v, want default 15m", got)
	}
}

func TestFromEffectiveDefaults(t *testing.T) {
	reg := tenantconfig.NewRegistry()
	if err := RegisterConfig(reg, SessionDefaults{AccessTTL: 20 * time.Minute, RefreshTTL: 48 * time.Hour}); err != nil {
		t.Fatal(err)
	}
	eff, err := tenantconfig.Resolve(reg, nil, tenantconfig.Stored{})
	if err != nil {
		t.Fatal(err)
	}
	p := FromEffective(eff)
	if len(p.JWSAlgs) != 3 {
		t.Errorf("default JWSAlgs = %v, want 3 entries", p.JWSAlgs)
	}
	if len(p.AccessTokenFormat) != 1 || p.AccessTokenFormat[0] != "opaque" {
		t.Errorf("default AccessTokenFormat = %v, want [opaque]", p.AccessTokenFormat)
	}
	if got := TTLFromEffective(eff, KeyAccessTTL, time.Hour); got != 20*time.Minute {
		t.Errorf("AccessTTL = %v, want env-derived 20m", got)
	}
	if got := TTLFromEffective(eff, KeyRefreshTTL, time.Hour); got != 48*time.Hour {
		t.Errorf("RefreshTTL = %v, want env-derived 48h", got)
	}
}

// 023d §7.2/§7.6: the access-token format is a closed set ⊆ {opaque,jwt}; the
// scalar legacy value "jws" (or any unknown format) is refused fail-closed.
func TestAccessTokenFormatSetValidated(t *testing.T) {
	reg := tenantconfig.NewRegistry()
	if err := RegisterConfig(reg, SessionDefaults{}); err != nil {
		t.Fatal(err)
	}
	bad := []any{
		"jws", "opaque", []string{}, []string{"jws"}, []string{"opaque", "jws"},
	}
	for _, v := range bad {
		if _, err := tenantconfig.Resolve(reg, nil, tenantconfig.Stored{
			Policies: map[tenantconfig.Key]any{KeyAccessTokenFormat: v},
		}); err == nil {
			t.Errorf("Resolve accepted access_token_format %v; want rejection", v)
		}
	}
	for _, v := range [][]string{{"opaque"}, {"jwt"}, {"opaque", "jwt"}} {
		if _, err := tenantconfig.Resolve(reg, nil, tenantconfig.Stored{
			Policies: map[tenantconfig.Key]any{KeyAccessTokenFormat: v},
		}); err != nil {
			t.Errorf("Resolve rejected valid access_token_format %v: %v", v, err)
		}
	}
}
