package tenantconfig

import (
	"encoding/json"
	"errors"
	"testing"
	"time"
)

func testRegistry(t *testing.T) *Registry {
	t.Helper()
	r := NewRegistry()
	if err := r.RegisterCapability(Capability{Key: "authn.oidc.jwe_id_token", Default: false}); err != nil {
		t.Fatal(err)
	}
	if err := r.RegisterPolicy(Policy{
		Key:      "authn.token.jws_algs",
		Default:  []string{"EdDSA"},
		Validate: func(any) error { return nil },
	}); err != nil {
		t.Fatal(err)
	}
	if err := r.RegisterPolicy(Policy{
		Key:      "authn.session.access_ttl",
		Default:  time.Duration(900) * time.Second,
		Validate: func(any) error { return nil },
	}); err != nil {
		t.Fatal(err)
	}
	return r
}

func TestRegisterDuplicateKey(t *testing.T) {
	r := NewRegistry()
	if err := r.RegisterCapability(Capability{Key: "k"}); err != nil {
		t.Fatal(err)
	}
	if err := r.RegisterPolicy(Policy{Key: "k"}); !errors.Is(err, ErrDuplicateKey) {
		t.Fatalf("policy over capability: err = %v, want ErrDuplicateKey", err)
	}
	if err := r.RegisterCapability(Capability{Key: "k"}); !errors.Is(err, ErrDuplicateKey) {
		t.Fatalf("dup capability: err = %v, want ErrDuplicateKey", err)
	}
}

func TestResolveDefaults(t *testing.T) {
	r := testRegistry(t)
	eff, err := Resolve(r, nil, Stored{})
	if err != nil {
		t.Fatal(err)
	}
	if eff.Capability("authn.oidc.jwe_id_token") {
		t.Error("default capability should be false")
	}
	if got, _ := eff.Policy("authn.token.jws_algs"); len(got.([]string)) != 1 || got.([]string)[0] != "EdDSA" {
		t.Errorf("default jws_algs = %v", got)
	}
	if eff.Profile != "default" || eff.ProfileVersion != 1 {
		t.Errorf("profile = %q v%d, want default v1", eff.Profile, eff.ProfileVersion)
	}
}

func TestResolveTenantOverride(t *testing.T) {
	r := testRegistry(t)
	eff, err := Resolve(r, nil, Stored{
		Capabilities: map[Key]bool{"authn.oidc.jwe_id_token": true},
		Policies:     map[Key]any{"authn.token.jws_algs": []string{"RS256"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !eff.Capability("authn.oidc.jwe_id_token") {
		t.Error("tenant capability override not applied")
	}
	if got := eff.Policies["authn.token.jws_algs"].([]string); got[0] != "RS256" {
		t.Errorf("override = %v, want [RS256]", got)
	}
}

func TestResolveUnknownKeyIgnored(t *testing.T) {
	r := testRegistry(t)
	eff, err := Resolve(r, nil, Stored{
		Capabilities: map[Key]bool{"gone.key": true},
		Policies:     map[Key]any{"gone.policy": "x"},
	})
	if err != nil {
		t.Fatalf("unknown stored key must be ignored, got %v", err)
	}
	if eff.Capability("gone.key") {
		t.Error("unknown capability leaked into effective")
	}
	if _, ok := eff.Policy("gone.policy"); ok {
		t.Error("unknown policy leaked into effective")
	}
}

func TestResolveDeprecatedPolicyIgnored(t *testing.T) {
	r := NewRegistry()
	if err := r.RegisterPolicy(Policy{Key: "old", Default: "def", Stability: Deprecated}); err != nil {
		t.Fatal(err)
	}
	eff, err := Resolve(r, nil, Stored{Policies: map[Key]any{"old": "override"}})
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := eff.Policy("old"); got != "def" {
		t.Errorf("deprecated key = %v, want default def", got)
	}
}

func TestResolveValidatorFailsClosed(t *testing.T) {
	r := NewRegistry()
	if err := r.RegisterPolicy(Policy{
		Key:      "p",
		Default:  "d",
		Validate: func(v any) error { return errors.New("nope") },
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := Resolve(r, nil, Stored{Policies: map[Key]any{"p": "x"}}); !errors.Is(err, ErrInvalidValue) {
		t.Fatalf("err = %v, want ErrInvalidValue", err)
	}
}

func TestResolveProfileBoundFailsClosed(t *testing.T) {
	r := testRegistry(t)
	prof := &Profile{
		Name: "strict", Version: 1,
		Constraints: map[Key]Constraint{
			"authn.token.jws_algs": {
				Bound:  []string{"RS256"},
				Within: func(v any) bool { return len(v.([]string)) == 1 && v.([]string)[0] == "RS256" },
			},
		},
	}
	if _, err := Resolve(r, prof, Stored{
		Profile:  "strict",
		Policies: map[Key]any{"authn.token.jws_algs": []string{"EdDSA"}},
	}); !errors.Is(err, ErrNotPermitted) {
		t.Fatalf("err = %v, want ErrNotPermitted", err)
	}
}

// D017 §9 #3 — a profile tightens registry defaults even with no tenant
// override (monotonic tightening; the missing applyProfileBounds regression).
func TestApplyProfileBoundsNarrowsDefaults(t *testing.T) {
	r := NewRegistry()
	if err := r.RegisterPolicy(Policy{
		Key:      "authn.token.jws_algs",
		Default:  []string{"EdDSA", "RS256", "ES256"},
		Validate: func(any) error { return nil },
	}); err != nil {
		t.Fatal(err)
	}
	prof := &Profile{
		Name: "strict", Version: 1,
		Constraints: map[Key]Constraint{
			"authn.token.jws_algs": {
				Bound:    []string{"RS256", "ES256"},
				Within:   func(v any) bool { return subsetOrWithin(v, []string{"RS256", "ES256"}) },
				Describe: "no algorithm outside RS256/ES256",
			},
		},
	}
	eff, err := Resolve(r, prof, Stored{Profile: "strict"})
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	got := eff.Policies["authn.token.jws_algs"].([]string)
	if len(got) != 2 || got[0] != "RS256" || got[1] != "ES256" {
		t.Errorf("narrowed default = %v, want [RS256 ES256]", got)
	}
}

func TestApplyProfileBoundsNarrowsDurationDefault(t *testing.T) {
	r := NewRegistry()
	if err := r.RegisterPolicy(Policy{
		Key:      "authn.session.access_ttl",
		Default:  2 * time.Hour,
		Validate: func(any) error { return nil },
	}); err != nil {
		t.Fatal(err)
	}
	prof := &Profile{
		Name: "gdpr-ish", Version: 1,
		Constraints: map[Key]Constraint{
			"authn.session.access_ttl": {
				Bound:  time.Hour,
				Within: func(v any) bool { return subsetOrWithin(v, time.Hour) },
			},
		},
	}
	eff, err := Resolve(r, prof, Stored{Profile: "gdpr-ish"})
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if got := eff.Policies["authn.session.access_ttl"].(time.Duration); got != time.Hour {
		t.Errorf("clamped ttl = %v, want 1h", got)
	}
}

func TestValidatePoliciesWritePath(t *testing.T) {
	r := NewRegistry()
	if err := r.RegisterPolicy(Policy{Key: "known", Default: "d", Validate: func(any) error { return nil }}); err != nil {
		t.Fatal(err)
	}
	if err := r.RegisterPolicy(Policy{Key: "old", Default: "d", Stability: Deprecated}); err != nil {
		t.Fatal(err)
	}
	out, err := r.ValidatePolicies(map[string]json.RawMessage{"known": json.RawMessage(`"x"`)})
	if err != nil || string(out["known"]) != `"x"` {
		t.Fatalf("known key: out=%v err=%v", out, err)
	}
	if _, err := r.ValidatePolicies(map[string]json.RawMessage{"nope": json.RawMessage(`true`)}); !errors.Is(err, ErrUnknownKey) {
		t.Fatalf("unknown key err = %v, want ErrUnknownKey", err)
	}
	if _, err := r.ValidatePolicies(map[string]json.RawMessage{"old": json.RawMessage(`"x"`)}); !errors.Is(err, ErrInvalidValue) {
		t.Fatalf("deprecated key err = %v, want ErrInvalidValue", err)
	}
}

func TestValidateCapabilitiesWritePath(t *testing.T) {
	r := NewRegistry()
	if err := r.RegisterCapability(Capability{Key: "known"}); err != nil {
		t.Fatal(err)
	}
	if _, err := r.ValidateCapabilities(map[string]bool{"known": true}); err != nil {
		t.Fatalf("known cap: %v", err)
	}
	if _, err := r.ValidateCapabilities(map[string]bool{"nope": true}); !errors.Is(err, ErrUnknownKey) {
		t.Fatalf("unknown cap err = %v, want ErrUnknownKey", err)
	}
}

func TestResolveProfileMismatch(t *testing.T) {
	r := testRegistry(t)
	prof := &Profile{Name: "strict", Version: 1}
	if _, err := Resolve(r, prof, Stored{Profile: "other"}); !errors.Is(err, ErrUnknownKey) {
		t.Fatalf("err = %v, want ErrUnknownKey", err)
	}
}

func TestResolveUnknownProfileNoProfile(t *testing.T) {
	r := testRegistry(t)
	if _, err := Resolve(r, nil, Stored{Profile: "fips-140-3"}); !errors.Is(err, ErrUnknownKey) {
		t.Fatalf("err = %v, want ErrUnknownKey", err)
	}
}

func TestClientResolveWithin(t *testing.T) {
	r := testRegistry(t)
	eff, err := Resolve(r, nil, Stored{Policies: map[Key]any{"authn.token.jws_algs": []string{"RS256", "RS384"}}})
	if err != nil {
		t.Fatal(err)
	}
	out, err := ClientResolve(r, eff, map[Key]any{"authn.token.jws_algs": []string{"RS256"}})
	if err != nil {
		t.Fatalf("client within tenant should pass: %v", err)
	}
	if got := out["authn.token.jws_algs"].([]string); got[0] != "RS256" {
		t.Errorf("got %v", got)
	}
}

func TestClientResolveOutside(t *testing.T) {
	r := testRegistry(t)
	eff, err := Resolve(r, nil, Stored{Policies: map[Key]any{"authn.token.jws_algs": []string{"RS256"}}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ClientResolve(r, eff, map[Key]any{"authn.token.jws_algs": []string{"RS256", "EdDSA"}}); !errors.Is(err, ErrNotPermitted) {
		t.Fatalf("err = %v, want ErrNotPermitted", err)
	}
}

func TestSubsetOrWithin(t *testing.T) {
	if !subsetOrWithin([]string{"a"}, []string{"a", "b"}) {
		t.Error("subset should pass")
	}
	if subsetOrWithin([]string{"c"}, []string{"a", "b"}) {
		t.Error("non-subset should fail")
	}
	if !subsetOrWithin(5*time.Second, 15*time.Second) {
		t.Error("shorter duration should be within")
	}
	if subsetOrWithin(20*time.Second, 15*time.Second) {
		t.Error("longer duration should exceed")
	}
	if !subsetOrWithin("x", "x") || subsetOrWithin("y", "x") {
		t.Error("string equality")
	}
}

func TestDecodeHelpers(t *testing.T) {
	if v, err := Bool(json.RawMessage(`true`)); err != nil || !v {
		t.Errorf("Bool = %v, %v", v, err)
	}
	if d, err := Duration(json.RawMessage(`"15m"`)); err != nil || d != 15*time.Minute {
		t.Errorf("Duration = %v, %v", d, err)
	}
	if s, err := Strings(json.RawMessage(`["a","b"]`)); err != nil || len(s) != 2 {
		t.Errorf("Strings = %v, %v", s, err)
	}
	if _, err := Bool(json.RawMessage(`"notbool"`)); !errors.Is(err, ErrInvalidValue) {
		t.Errorf("bad bool err = %v", err)
	}
}

func TestFromRaw(t *testing.T) {
	s := FromRaw("fips-140-3", 1, 7, map[string]bool{"a": true}, map[string]any{"p": "v"})
	if s.Profile != "fips-140-3" || s.Version != 7 || !s.Capabilities["a"] || s.Policies["p"] != "v" {
		t.Errorf("FromRaw = %+v", s)
	}
}
