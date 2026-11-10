package mfa

import (
	"errors"

	"github.com/VinodAtwal/Asmita/libs/tenantconfig"
)

// Registry keys for the tenant MFA policy (032d §5.2). authn registers them
// with the tenant-config registry (D017) and reads the resolved Effective
// (D4-A unification). Eight keys — KeyRememberSeconds ships as a registry row
// + validator in 032d (§8 Q3) and is decoded into Policy.RememberSeconds by
// the remember-device slice (033 §5.10), closing the deliberate dead-config
// gap.
const (
	KeyRequired        tenantconfig.Key = "mfa.required"           // "off" | "required"        — default "off"
	KeyTOTPEnabled     tenantconfig.Key = "mfa.totp.enabled"       // bool                      — default true
	KeyTOTPIssuer      tenantconfig.Key = "mfa.totp.issuer"        // string; "" ⇒ branding     — default ""
	KeyTOTPDigits      tenantconfig.Key = "mfa.totp.digits"        // 6 | 7 | 8                 — default 6
	KeyTOTPPeriod      tenantconfig.Key = "mfa.totp.period"        // 15 | 30 | 60              — default 30
	KeyTOTPWindow      tenantconfig.Key = "mfa.totp.window"        // 1..10                     — default 1
	KeyBackupCodeCount tenantconfig.Key = "mfa.backup_codes.count" // 0..20                     — default 10
	KeyRememberSeconds tenantconfig.Key = "mfa.remember_seconds"   // 0..604800                 — default 28800
)

// Shipped defaults (research R2.1): MFA ships OFF, TOTP ships enabled.
const (
	defaultDigits          = 6
	defaultPeriod          = 30
	defaultWindow          = 1
	defaultBackupCodeCount = 10
	defaultRememberSeconds = 28800
)

// Policy is the resolved per-tenant MFA posture (032d §5.2). Every field has
// a shipped default, so the set is never empty.
type Policy struct {
	Required        bool
	TOTPEnabled     bool
	Issuer          string // "" ⇒ fall back to ui.branding.product_name, then "Asmita"
	Digits          int
	PeriodSeconds   int
	Window          int
	BackupCodeCount int
	// RememberSeconds is the remember-device window (033 §5.10): 0 disables
	// the A4 opt-in entirely (no cookie is ever minted).
	RememberSeconds int
}

// FromEffective resolves the posture from Effective (D4-A). Missing/unreadable
// keys keep the shipped defaults.
func FromEffective(eff tenantconfig.Effective) Policy {
	p := Policy{TOTPEnabled: true, Digits: defaultDigits, PeriodSeconds: defaultPeriod,
		Window: defaultWindow, BackupCodeCount: defaultBackupCodeCount,
		RememberSeconds: defaultRememberSeconds}
	if v, ok := eff.Policy(KeyRequired); ok {
		if s, ok := v.(string); ok {
			p.Required = s == "required"
		}
	}
	if v, ok := eff.Policy(KeyTOTPEnabled); ok {
		if b, ok := v.(bool); ok {
			p.TOTPEnabled = b
		}
	}
	if v, ok := eff.Policy(KeyTOTPIssuer); ok {
		if s, ok := v.(string); ok {
			p.Issuer = s
		}
	}
	if v, ok := eff.Policy(KeyTOTPDigits); ok {
		if n, ok := v.(int); ok && (n == 6 || n == 7 || n == 8) {
			p.Digits = n
		}
	}
	if v, ok := eff.Policy(KeyTOTPPeriod); ok {
		if n, ok := v.(int); ok && (n == 15 || n == 30 || n == 60) {
			p.PeriodSeconds = n
		}
	}
	if v, ok := eff.Policy(KeyTOTPWindow); ok {
		if n, ok := v.(int); ok && n >= 1 && n <= 10 {
			p.Window = n
		}
	}
	if v, ok := eff.Policy(KeyBackupCodeCount); ok {
		if n, ok := v.(int); ok && n >= 0 && n <= 20 {
			p.BackupCodeCount = n
		}
	}
	if v, ok := eff.Policy(KeyRememberSeconds); ok {
		// Out-of-range keeps the shipped default (U9); explicit 0 is valid
		// and disables the opt-in.
		if n, ok := v.(int); ok && n >= 0 && n <= 604800 {
			p.RememberSeconds = n
		}
	}
	return p
}

// RegisterConfig declares authn's MFA keys in reg (research R4.3). Chained by
// authn.RegisterConfig after token + webauthn. Any duplicate key is an error.
func RegisterConfig(reg *tenantconfig.Registry) error {
	policies := []tenantconfig.Policy{
		{Key: KeyRequired, Default: "off", Decode: tenantconfig.DecodeString,
			Validate: validateOneOf("off", "required"),
			Describe: "MFA policy: off | required; required interposes enrolment on first login (032d D2)"},
		{Key: KeyTOTPEnabled, Default: true, Decode: tenantconfig.DecodeBool, Validate: validateBool,
			Describe: "TOTP factor toggle; required && !enabled is deny-closed terminal (032d D10)"},
		{Key: KeyTOTPIssuer, Default: "", Decode: tenantconfig.DecodeString, Validate: validateStringMax(64),
			Describe: "otpauth:// issuer label; empty falls back to ui.branding.product_name"},
		{Key: KeyTOTPDigits, Default: defaultDigits, Decode: tenantconfig.DecodeInt,
			Validate: validateIntOneOf(6, 7, 8),
			Describe: "TOTP code digits"},
		{Key: KeyTOTPPeriod, Default: defaultPeriod, Decode: tenantconfig.DecodeInt,
			Validate: validateIntOneOf(15, 30, 60),
			Describe: "TOTP period in seconds"},
		{Key: KeyTOTPWindow, Default: defaultWindow, Decode: tenantconfig.DecodeInt,
			Validate: validateRange(1, 10),
			Describe: "TOTP verification skew in periods"},
		{Key: KeyBackupCodeCount, Default: defaultBackupCodeCount, Decode: tenantconfig.DecodeInt,
			Validate: validateRange(0, 20),
			Describe: "backup codes issued per enrolment; 0 disables the A10 step"},
		{Key: KeyRememberSeconds, Default: defaultRememberSeconds, Decode: tenantconfig.DecodeInt,
			Validate: validateRange(0, 604800),
			Describe: "remember-device window in seconds; 0 disables the A4 opt-in (033 §5.10)"},
	}
	for _, p := range policies {
		if err := reg.RegisterPolicy(p); err != nil {
			return err
		}
	}
	return nil
}

// Local validators, mirroring webauthn/policy.go:192-215 (unexported there —
// two ~10-line pure validators beat exporting them from a different package's
// internals; consolidation into tenantconfig is a separate cleanup).
var (
	errNotString  = errors.New("must be a string")
	errNotInt     = errors.New("must be an integer")
	errNotOneOf   = errors.New("value not in the allowed set")
	errNotInRange = errors.New("must be an integer in range")
	errTooLong    = errors.New("string too long or not a string")
)

func validateOneOf(allowed ...string) func(any) error {
	return func(v any) error {
		s, ok := v.(string)
		if !ok {
			return errNotString
		}
		for _, a := range allowed {
			if s == a {
				return nil
			}
		}
		return errNotOneOf
	}
}

func validateIntOneOf(allowed ...int) func(any) error {
	return func(v any) error {
		n, ok := v.(int)
		if !ok {
			return errNotInt
		}
		for _, a := range allowed {
			if n == a {
				return nil
			}
		}
		return errNotOneOf
	}
}

func validateRange(lo, hi int) func(any) error {
	return func(v any) error {
		n, ok := v.(int)
		if !ok || n < lo || n > hi {
			return errNotInRange
		}
		return nil
	}
}

func validateStringMax(max int) func(any) error {
	return func(v any) error {
		s, ok := v.(string)
		if !ok || len(s) > max {
			return errTooLong
		}
		return nil
	}
}

func validateBool(v any) error { return tenantconfig.ValidateBool(v) }
