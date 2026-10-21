package webauthn

import (
	"testing"
	"time"

	"github.com/go-webauthn/webauthn/protocol"

	"github.com/VinodAtwal/Asmita/libs/tenantconfig"
)

// TestFromEffectiveDefaults pins the shipped, fail-closed defaults (026d §8 #1).
func TestFromEffectiveDefaults(t *testing.T) {
	p := FromEffective(tenantconfig.Effective{})
	if p.UV != "required" {
		t.Errorf("UV=%q, want required", p.UV)
	}
	if p.ResidentKey != "required" {
		t.Errorf("ResidentKey=%q, want required", p.ResidentKey)
	}
	if p.Attestation != "none" {
		t.Errorf("Attestation=%q, want none", p.Attestation)
	}
	if !p.Enabled {
		t.Error("Enabled=false, want true")
	}
	if p.CredentialMax != 10 {
		t.Errorf("CredentialMax=%d, want 10", p.CredentialMax)
	}
	if p.RecentAuthWindow != 10*time.Minute {
		t.Errorf("RecentAuthWindow=%s, want 10m", p.RecentAuthWindow)
	}
	if p.NameMode != "email" {
		t.Errorf("NameMode=%q, want email", p.NameMode)
	}
	if !p.AllowList || !p.ConditionalUI {
		t.Error("AllowList/ConditionalUI should default true")
	}
	if p.MDS {
		t.Error("MDS should default false (never bundled)")
	}
}

// TestFromEffectiveOverrides confirms a stored policy value is honoured and an
// illegal value falls back to the fail-closed default (026d §8 #2).
func TestFromEffectiveOverrides(t *testing.T) {
	e := tenantconfig.Effective{Policies: map[tenantconfig.Key]any{
		KeyPasskeyUV:        "preferred",
		KeyAttestation:      "direct",
		KeyNameMode:         "bogus", // illegal ⇒ default
		KeyEnabled:          false,
		KeyCredentialMax:    3,
		KeyRecentAuthWindow: time.Duration(0),
	}}
	p := FromEffective(e)
	if p.UV != "preferred" {
		t.Errorf("UV=%q, want preferred", p.UV)
	}
	if p.Attestation != "direct" {
		t.Errorf("Attestation=%q, want direct", p.Attestation)
	}
	if p.NameMode != "email" {
		t.Errorf("NameMode=%q, want email (illegal value ⇒ default)", p.NameMode)
	}
	if p.Enabled {
		t.Error("Enabled=true, want false (stored policy)")
	}
	if p.CredentialMax != 3 {
		t.Errorf("CredentialMax=%d, want 3", p.CredentialMax)
	}
	if p.RecentAuthWindow != 0 {
		t.Errorf("RecentAuthWindow=%s, want 0 (disabled)", p.RecentAuthWindow)
	}
}

// TestRegisterConfigDefaultsAndValidators declares the keys in a real registry
// and asserts the shipped defaults resolve and the validators reject bad values
// (026d §8 #2/#3).
func TestRegisterConfigDefaultsAndValidators(t *testing.T) {
	reg := tenantconfig.NewRegistry()
	if err := RegisterConfig(reg); err != nil {
		t.Fatalf("RegisterConfig: %v", err)
	}
	for _, k := range []tenantconfig.Key{
		KeyPasskeyUV, KeyResidentKey, KeyAttestation, KeyEnabled, KeyAllowListLogin,
		KeyConditionalUI, KeyCredentialMax, KeyRecentAuthWindow, KeyNameMode,
		KeySignCountPolicy, KeyMDS,
	} {
		if _, ok := reg.PolicyDef(k); !ok {
			t.Errorf("key %q not registered", k)
		}
	}
	// Registering twice must fail (duplicate key).
	if err := RegisterConfig(reg); err == nil {
		t.Error("second RegisterConfig should fail on duplicate keys")
	}
	// An illegal UV value must be rejected by the validator, not silently accepted.
	uv, _ := reg.PolicyDef(KeyPasskeyUV)
	if uv.Validate == nil {
		t.Fatal("mfa.passkey.uv has no validator")
	}
	if err := uv.Validate("bogus"); err == nil {
		t.Error(`uv.Validate("bogus") should fail`)
	}
	if err := uv.Validate("preferred"); err != nil {
		t.Errorf(`uv.Validate("preferred") = %v, want nil`, err)
	}
	cmax, _ := reg.PolicyDef(KeyCredentialMax)
	if err := cmax.Validate(0); err == nil {
		t.Error("credential_max=0 should be rejected (< 1)")
	}
	if err := cmax.Validate(101); err == nil {
		t.Error("credential_max=101 should be rejected (> 100)")
	}
}

// TestAAGUIDNameMap confirms a known AAGUID resolves to a name and an unknown one
// to "" — never a panic (026d §8 #7).
func TestAAGUIDNameMap(t *testing.T) {
	if got := aaguidName("ea9b8d66-4d01-1d21-3ce4-b6b48cb575d4"); got == "" {
		t.Error("known AAGUID resolved to empty name")
	}
	if got := aaguidName("ea9b8d66-4D01-1D21-3CE4-B6B48CB575D4"); got == "" {
		t.Error("known AAGUID (uppercase) resolved to empty name")
	}
	if got := aaguidName("00000000-0000-0000-0000-000000000000"); got != "" {
		t.Errorf("unknown AAGUID = %q, want empty", got)
	}
	if got := aaguidName(""); got != "" {
		t.Errorf("empty AAGUID = %q, want empty", got)
	}
}

// TestPolicyEnumMapping confirms the policy values map onto the library enums and
// that an unexpected value fails closed.
func TestPolicyEnumMapping(t *testing.T) {
	if got := (PasskeyPolicy{UV: "required"}).userVerification(); got != protocol.VerificationRequired {
		t.Errorf("uv(required)=%v", got)
	}
	if got := (PasskeyPolicy{UV: "weird"}).userVerification(); got != protocol.VerificationRequired {
		t.Errorf("uv(weird)=%v, want fail-closed required", got)
	}
	if got := (PasskeyPolicy{ResidentKey: "preferred"}).residentKey(); got != protocol.ResidentKeyRequirementPreferred {
		t.Errorf("rk(preferred)=%v", got)
	}
	if got := (PasskeyPolicy{ResidentKey: "weird"}).residentKey(); got != protocol.ResidentKeyRequirementRequired {
		t.Errorf("rk(weird)=%v, want fail-closed required", got)
	}
	if got := (PasskeyPolicy{Attestation: "direct"}).attestation(); got != protocol.PreferDirectAttestation {
		t.Errorf("att(direct)=%v", got)
	}
	if got := (PasskeyPolicy{Attestation: "weird"}).attestation(); got != protocol.PreferNoAttestation {
		t.Errorf("att(weird)=%v, want fail-closed none", got)
	}
}
