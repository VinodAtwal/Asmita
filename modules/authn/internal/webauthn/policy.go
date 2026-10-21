package webauthn

import (
	"errors"
	"time"

	"github.com/go-webauthn/webauthn/protocol"

	"github.com/VinodAtwal/Asmita/libs/tenantconfig"
)

// decode* are the shared tenant-config decoders (libs/tenantconfig), used here
// only to satisfy the Registry.Policy function shape.
var (
	decodeString   = tenantconfig.DecodeString
	decodeBool     = tenantconfig.DecodeBool
	decodeDuration = tenantconfig.DecodeDuration
	decodeInt      = tenantconfig.DecodeInt
)

// Registry keys for the tenant WebAuthn policy (026d §7.1). authn registers them
// with the tenant-config registry (D017) and reads the resolved Effective
// (D4-A unification). `mfa.passkey.uv` lives under the `mfa.` namespace because
// M2.4 owns the "required MFA" enforcement; M2.3 only reads the UV posture.
const (
	KeyPasskeyUV        tenantconfig.Key = "mfa.passkey.uv"
	KeyResidentKey      tenantconfig.Key = "authn.webauthn.resident_key"
	KeyAttestation      tenantconfig.Key = "authn.webauthn.attestation"
	KeyEnabled          tenantconfig.Key = "authn.webauthn.enabled"
	KeyAllowListLogin   tenantconfig.Key = "authn.webauthn.allow_list_login"
	KeyConditionalUI    tenantconfig.Key = "authn.webauthn.conditional_ui"
	KeyCredentialMax    tenantconfig.Key = "authn.webauthn.credential_max"
	KeyRecentAuthWindow tenantconfig.Key = "authn.webauthn.recent_auth_window"
	KeyNameMode         tenantconfig.Key = "authn.webauthn.name_mode"
	KeySignCountPolicy  tenantconfig.Key = "authn.webauthn.sign_count_policy"
	KeyMDS              tenantconfig.Key = "authn.webauthn.mds"
)

// Shipped fail-closed defaults (026d §7.1). UV and residentKey default to
// "required", attestation to "none"; a missing/unreadable key resolves here.
const (
	defaultUV               = "required"
	defaultResidentKey      = "required"
	defaultAttestation      = "none"
	defaultCredentialMax    = 10
	defaultNameMode         = "email"
	defaultSignCountPolicy  = "signal"
	defaultRecentAuthWindow = 10 * time.Minute
)

// PasskeyPolicy is the resolved per-tenant WebAuthn posture (026d §7.2). It is
// filled from Effective by FromEffective; every key carries a shipped default, so
// the value set is never empty and always fail-closed.
type PasskeyPolicy struct {
	UV               string // "required" | "preferred"
	ResidentKey      string // "required" | "preferred" | "discouraged"
	Attestation      string // "none" | "direct"
	Enabled          bool
	AllowList        bool
	ConditionalUI    bool
	CredentialMax    int
	RecentAuthWindow time.Duration // 0 = recent-auth gate disabled
	NameMode         string        // "email" | "subject"
	SignCountPolicy  string        // "signal" (only P1 shipped)
	MDS              bool
}

// RegisterConfig declares authn's WebAuthn policy keys in reg (026d §7.1). It is
// called by authn.RegisterConfig alongside token.RegisterConfig. Any duplicate
// key is an error.
func RegisterConfig(reg *tenantconfig.Registry) error {
	policies := []tenantconfig.Policy{
		{Key: KeyPasskeyUV, Default: defaultUV, Decode: decodeString, Validate: validateOneOf("required", "preferred"),
			Describe: "passkey userVerification posture for ceremonies (D7); fail-closed to required"},
		{Key: KeyResidentKey, Default: defaultResidentKey, Decode: decodeString, Validate: validateOneOf("required", "preferred", "discouraged"),
			Describe: "resident/discoverable-key requirement (D8); fail-closed to required"},
		{Key: KeyAttestation, Default: defaultAttestation, Decode: decodeString, Validate: validateOneOf("none", "direct"),
			Describe: "attestation conveyance preference (D6); none by default, direct opt-in"},
		{Key: KeyEnabled, Default: true, Decode: decodeBool, Validate: validateBool,
			Describe: "per-tenant passkey enable toggle (deny-closed adjacency)"},
		{Key: KeyAllowListLogin, Default: true, Decode: decodeBool, Validate: validateBool,
			Describe: "offer non-discoverable (allow-list) passkey login"},
		{Key: KeyConditionalUI, Default: true, Decode: decodeBool, Validate: validateBool,
			Describe: "emit the conditional-UI mediation hint (Q11); progressive enhancement"},
		{Key: KeyCredentialMax, Default: defaultCredentialMax, Decode: decodeInt, Validate: validateRange(1, 100),
			Describe: "maximum credentials per subject (enrolment abuse guard)"},
		{Key: KeyRecentAuthWindow, Default: defaultRecentAuthWindow, Decode: decodeDuration, Validate: validateNonNegativeDuration,
			Describe: "recent-auth window before adding/removing a passkey; 0 disables (OWASP §8(k))"},
		{Key: KeyNameMode, Default: defaultNameMode, Decode: decodeString, Validate: validateOneOf("email", "subject"),
			Describe: "User.Name sent to the authenticator (the RP displays it)"},
		{Key: KeySignCountPolicy, Default: defaultSignCountPolicy, Decode: decodeString, Validate: validateOneOf("signal"),
			Describe: "sign-count policy; only P1 (signal-only) shipped, reserved for extension"},
		{Key: KeyMDS, Default: false, Decode: decodeBool, Validate: validateBool,
			Describe: "opt-in FIDO MDS provider fetched at runtime (D6); never bundled"},
	}
	for _, p := range policies {
		if err := reg.RegisterPolicy(p); err != nil {
			return err
		}
	}
	return nil
}

// FromEffective maps a resolved Effective onto PasskeyPolicy, filling any missing
// value from the shipped defaults. Fail-closed: UV and residentKey default to
// "required", attestation to "none".
func FromEffective(e tenantconfig.Effective) PasskeyPolicy {
	p := PasskeyPolicy{
		UV:               defaultUV,
		ResidentKey:      defaultResidentKey,
		Attestation:      defaultAttestation,
		Enabled:          true,
		AllowList:        true,
		ConditionalUI:    true,
		CredentialMax:    defaultCredentialMax,
		RecentAuthWindow: defaultRecentAuthWindow,
		NameMode:         defaultNameMode,
		SignCountPolicy:  defaultSignCountPolicy,
	}
	if s, ok := stringPolicy(e, KeyPasskeyUV); ok && (s == "required" || s == "preferred") {
		p.UV = s
	}
	if s, ok := stringPolicy(e, KeyResidentKey); ok && (s == "required" || s == "preferred" || s == "discouraged") {
		p.ResidentKey = s
	}
	if s, ok := stringPolicy(e, KeyAttestation); ok && (s == "none" || s == "direct") {
		p.Attestation = s
	}
	if b, ok := boolPolicy(e, KeyEnabled); ok {
		p.Enabled = b
	}
	if b, ok := boolPolicy(e, KeyAllowListLogin); ok {
		p.AllowList = b
	}
	if b, ok := boolPolicy(e, KeyConditionalUI); ok {
		p.ConditionalUI = b
	}
	if n, ok := intPolicy(e, KeyCredentialMax); ok && n >= 1 && n <= 100 {
		p.CredentialMax = n
	}
	if d, ok := durationPolicy(e, KeyRecentAuthWindow); ok && d >= 0 {
		p.RecentAuthWindow = d
	}
	if s, ok := stringPolicy(e, KeyNameMode); ok && (s == "email" || s == "subject") {
		p.NameMode = s
	}
	if s, ok := stringPolicy(e, KeySignCountPolicy); ok && s != "" {
		p.SignCountPolicy = s
	}
	if b, ok := boolPolicy(e, KeyMDS); ok {
		p.MDS = b
	}
	return p
}

func stringPolicy(e tenantconfig.Effective, k tenantconfig.Key) (string, bool) {
	v, ok := e.Policy(k)
	if !ok {
		return "", false
	}
	s, ok := v.(string)
	return s, ok
}

func boolPolicy(e tenantconfig.Effective, k tenantconfig.Key) (bool, bool) {
	v, ok := e.Policy(k)
	if !ok {
		return false, false
	}
	b, ok := v.(bool)
	return b, ok
}

func intPolicy(e tenantconfig.Effective, k tenantconfig.Key) (int, bool) {
	v, ok := e.Policy(k)
	if !ok {
		return 0, false
	}
	n, ok := v.(int)
	return n, ok
}

func durationPolicy(e tenantconfig.Effective, k tenantconfig.Key) (time.Duration, bool) {
	v, ok := e.Policy(k)
	if !ok {
		return 0, false
	}
	d, ok := v.(time.Duration)
	return d, ok
}

func validateOneOf(allowed ...string) func(any) error {
	return func(v any) error {
		s, ok := v.(string)
		if !ok {
			return errors.New("must be a string")
		}
		for _, a := range allowed {
			if s == a {
				return nil
			}
		}
		return errors.New("must be one of: " + join(allowed))
	}
}

func validateRange(lo, hi int) func(any) error {
	return func(v any) error {
		n, ok := v.(int)
		if !ok || n < lo || n > hi {
			return errors.New("must be an integer in range")
		}
		return nil
	}
}

func validateNonNegativeDuration(v any) error {
	d, ok := v.(time.Duration)
	if !ok || d < 0 {
		return errors.New("must be a duration >= 0")
	}
	return nil
}

func validateBool(v any) error { return tenantconfig.ValidateBool(v) }

func join(xs []string) string {
	out := ""
	for i, x := range xs {
		if i > 0 {
			out += ", "
		}
		out += x
	}
	return out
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
