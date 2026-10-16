package profiles

import (
	"errors"
	"testing"
	"time"

	"github.com/VinodAtwal/Asmita/libs/tenantconfig"
)

func TestLookup(t *testing.T) {
	for _, name := range []string{"", "default", "fips-140-3", "gdpr-eu"} {
		if _, err := Lookup(name); err != nil {
			t.Errorf("Lookup(%q) = %v", name, err)
		}
	}
	if _, err := Lookup("nope"); !errors.Is(err, tenantconfig.ErrUnknownKey) {
		t.Errorf("unknown profile err = %v", err)
	}
}

func TestFIPSBoundRejectsEdDSA(t *testing.T) {
	c, ok := FIPS140_3.Constraint("authn.token.jws_algs")
	if !ok {
		t.Fatal("fips profile missing jws_algs constraint")
	}
	if c.Within([]string{"EdDSA"}) {
		t.Error("fips profile must reject EdDSA (pending Q6)")
	}
	if !c.Within([]string{"RS256", "ES256"}) {
		t.Error("fips profile must permit RSA/ECDSA")
	}
}

// D017 §9 #3 — the fips-140-3 profile tightens the registry default even when
// the tenant selects no algorithms (the applyProfileBounds regression).
func TestFIPSProfileNarrowsDefault(t *testing.T) {
	reg := tenantconfig.NewRegistry()
	if err := reg.RegisterPolicy(tenantconfig.Policy{
		Key:      "authn.token.jws_algs",
		Default:  []string{"EdDSA", "RS256", "ES256"},
		Validate: func(any) error { return nil },
	}); err != nil {
		t.Fatal(err)
	}
	eff, err := tenantconfig.Resolve(reg, FIPS140_3, tenantconfig.Stored{Profile: NameFIPS})
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	got := eff.Policies["authn.token.jws_algs"].([]string)
	if len(got) != 2 || got[0] != "RS256" || got[1] != "ES256" {
		t.Errorf("fips narrowed default = %v, want [RS256 ES256]", got)
	}
}

func TestGDPRBoundNarrows(t *testing.T) {
	c, ok := GDPREU.Constraint("authn.session.access_ttl")
	if !ok {
		t.Fatal("gdpr profile missing access_ttl constraint")
	}
	if c.Within(2 * time.Hour) {
		t.Error("gdpr profile must reject ttl above bound")
	}
	if !c.Within(10 * time.Minute) {
		t.Error("gdpr profile must permit ttl below bound")
	}
	if got, ok := c.Bound.(time.Duration); !ok || got != time.Hour {
		t.Errorf("gdpr access_ttl bound = %v, want 1h", c.Bound)
	}
	rc, ok := GDPREU.Constraint("authn.session.refresh_ttl")
	if !ok {
		t.Fatal("gdpr profile missing refresh_ttl constraint")
	}
	if rc.Within(48 * time.Hour) {
		t.Error("gdpr profile must reject refresh ttl above bound")
	}
	if !rc.Within(12 * time.Hour) {
		t.Error("gdpr profile must permit refresh ttl below bound")
	}
}
