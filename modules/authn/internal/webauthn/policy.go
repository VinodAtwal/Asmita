package webauthn

import (
	"github.com/go-webauthn/webauthn/protocol"

	"github.com/VinodAtwal/Asmita/libs/tenantconfig"
)

// PasskeyPolicy is the resolved per-tenant WebAuthn posture (026d §7.2). It is
// filled from Effective by FromEffective; until 026d registers the authn keys it
// always resolves to the shipped, fail-closed defaults.
type PasskeyPolicy struct {
	UV            string // "required" | "preferred"
	ResidentKey   string // "required" | "preferred" | "discouraged"
	Attestation   string // "none" | "direct"
	Enabled       bool
	AllowList     bool
	ConditionalUI bool
	CredentialMax int
	NameMode      string
	MDS           bool
}

// FromEffective maps a resolved Effective onto PasskeyPolicy, filling any missing
// value from the shipped defaults. Fail-closed: UV and residentKey default to
// "required", attestation to "none". The authn keys (mfa.passkey.*,
// authn.webauthn.*) are registered by 026d; until then no policy is present and
// every tenant resolves to these defaults.
func FromEffective(e tenantconfig.Effective) PasskeyPolicy {
	p := PasskeyPolicy{
		UV:            "required",
		ResidentKey:   "required",
		Attestation:   "none",
		Enabled:       true,
		AllowList:     true,
		ConditionalUI: true,
		CredentialMax: 10,
		NameMode:      "email",
	}
	if v, ok := e.Policy("mfa.passkey.uv"); ok {
		if s, ok := v.(string); ok && (s == "required" || s == "preferred") {
			p.UV = s
		}
	}
	if v, ok := e.Policy("authn.webauthn.resident_key"); ok {
		if s, ok := v.(string); ok && (s == "required" || s == "preferred" || s == "discouraged") {
			p.ResidentKey = s
		}
	}
	if v, ok := e.Policy("authn.webauthn.attestation"); ok {
		if s, ok := v.(string); ok && (s == "none" || s == "direct") {
			p.Attestation = s
		}
	}
	if !e.Capability("authn.webauthn.enabled") && hasCapability(e, "authn.webauthn.enabled") {
		p.Enabled = false
	}
	if v, ok := e.Policy("authn.webauthn.allow_list_login"); ok {
		if b, ok := v.(bool); ok {
			p.AllowList = b
		}
	}
	if v, ok := e.Policy("authn.webauthn.conditional_ui"); ok {
		if b, ok := v.(bool); ok {
			p.ConditionalUI = b
		}
	}
	if v, ok := e.Policy("authn.webauthn.credential_max"); ok {
		if n, ok := v.(int); ok && n >= 1 && n <= 100 {
			p.CredentialMax = n
		}
	}
	if v, ok := e.Policy("authn.webauthn.name_mode"); ok {
		if s, ok := v.(string); ok && (s == "email" || s == "subject") {
			p.NameMode = s
		}
	}
	if v, ok := e.Policy("authn.webauthn.mds"); ok {
		if b, ok := v.(bool); ok {
			p.MDS = b
		}
	}
	return p
}

// hasCapability reports whether the key is explicitly present in the resolved
// capability map (distinguishing "unset" from "explicitly false").
func hasCapability(e tenantconfig.Effective, k tenantconfig.Key) bool {
	_, ok := e.Capabilities[k]
	return ok
}

// userVerification maps the policy posture onto the library enum. Any value other
// than "preferred" fails closed to "required".
func (p PasskeyPolicy) userVerification() protocol.UserVerificationRequirement {
	if p.UV == "preferred" {
		return protocol.VerificationPreferred
	}
	return protocol.VerificationRequired
}

// residentKey maps the policy posture onto the library enum, failing closed to
// "required".
func (p PasskeyPolicy) residentKey() protocol.ResidentKeyRequirement {
	switch p.ResidentKey {
	case "preferred":
		return protocol.ResidentKeyRequirementPreferred
	case "discouraged":
		return protocol.ResidentKeyRequirementDiscouraged
	default:
		return protocol.ResidentKeyRequirementRequired
	}
}

// attestation maps the policy posture onto the library conveyance preference,
// failing closed to "none".
func (p PasskeyPolicy) attestation() protocol.ConveyancePreference {
	if p.Attestation == "direct" {
		return protocol.PreferDirectAttestation
	}
	return protocol.PreferNoAttestation
}
