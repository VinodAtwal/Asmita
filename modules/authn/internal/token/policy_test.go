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
			KeyAccessTokenFormat: "jws",
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	p := FromEffective(eff)
	if len(p.JWSAlgs) != 1 || p.JWSAlgs[0] != "RS256" {
		t.Errorf("JWSAlgs = %v, want [RS256]", p.JWSAlgs)
	}
	if p.AccessTokenFormat != "jws" {
		t.Errorf("AccessTokenFormat = %q, want jws", p.AccessTokenFormat)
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
	if p.AccessTokenFormat != "opaque" {
		t.Errorf("default AccessTokenFormat = %q, want opaque", p.AccessTokenFormat)
	}
	if got := TTLFromEffective(eff, KeyAccessTTL, time.Hour); got != 20*time.Minute {
		t.Errorf("AccessTTL = %v, want env-derived 20m", got)
	}
	if got := TTLFromEffective(eff, KeyRefreshTTL, time.Hour); got != 48*time.Hour {
		t.Errorf("RefreshTTL = %v, want env-derived 48h", got)
	}
}
