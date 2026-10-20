package webauthn

import (
	"testing"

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
}

// TestFromEffectiveOverrides confirms a stored policy value is honoured and an
// illegal value falls back to the fail-closed default (026d §8 #2).
func TestFromEffectiveOverrides(t *testing.T) {
	e := tenantconfig.Effective{Policies: map[tenantconfig.Key]any{
		"mfa.passkey.uv":             "preferred",
		"authn.webauthn.attestation": "direct",
		"authn.webauthn.name_mode":   "bogus", // illegal ⇒ default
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
}

// TestFromEffectiveEnabledCapability confirms an explicitly false capability
// disables passkeys for the tenant (deny-closed adjacency, 026d D9).
func TestFromEffectiveEnabledCapability(t *testing.T) {
	e := tenantconfig.Effective{Capabilities: map[tenantconfig.Key]bool{
		"authn.webauthn.enabled": false,
	}}
	if FromEffective(e).Enabled {
		t.Error("Enabled=true, want false for an explicitly disabled capability")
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
