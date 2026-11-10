package mfa

import (
	"testing"

	"github.com/VinodAtwal/Asmita/libs/tenantconfig"
)

// U1 — zero Effective ⇒ shipped defaults.
func TestFromEffectiveDefaults(t *testing.T) {
	p := FromEffective(tenantconfig.Effective{})
	if p.Required {
		t.Error("Required = true, want false (default)")
	}
	if !p.TOTPEnabled {
		t.Error("TOTPEnabled = false, want true (default)")
	}
	if p.Digits != 6 {
		t.Errorf("Digits = %d, want 6", p.Digits)
	}
	if p.PeriodSeconds != 30 {
		t.Errorf("PeriodSeconds = %d, want 30", p.PeriodSeconds)
	}
	if p.Window != 1 {
		t.Errorf("Window = %d, want 1", p.Window)
	}
	if p.BackupCodeCount != 10 {
		t.Errorf("BackupCodeCount = %d, want 10", p.BackupCodeCount)
	}
	if p.Issuer != "" {
		t.Errorf("Issuer = %q, want empty", p.Issuer)
	}
}

// U2 — full key set decodes into every field; required string ⇒ true; an
// unknown string keeps the default (false).
func TestFromEffectiveFullDecode(t *testing.T) {
	eff := tenantconfig.Effective{Policies: map[tenantconfig.Key]any{
		KeyRequired:        "required",
		KeyTOTPEnabled:     false,
		KeyTOTPIssuer:      "Contoso ID",
		KeyTOTPDigits:      8,
		KeyTOTPPeriod:      60,
		KeyTOTPWindow:      3,
		KeyBackupCodeCount: 5,
	}}
	p := FromEffective(eff)
	if !p.Required {
		t.Error("Required = false, want true for \"required\"")
	}
	if p.TOTPEnabled {
		t.Error("TOTPEnabled = true, want decoded false")
	}
	if p.Issuer != "Contoso ID" {
		t.Errorf("Issuer = %q, want \"Contoso ID\"", p.Issuer)
	}
	if p.Digits != 8 {
		t.Errorf("Digits = %d, want 8", p.Digits)
	}
	if p.PeriodSeconds != 60 {
		t.Errorf("PeriodSeconds = %d, want 60", p.PeriodSeconds)
	}
	if p.Window != 3 {
		t.Errorf("Window = %d, want 3", p.Window)
	}
	if p.BackupCodeCount != 5 {
		t.Errorf("BackupCodeCount = %d, want 5", p.BackupCodeCount)
	}

	unknown := FromEffective(tenantconfig.Effective{
		Policies: map[tenantconfig.Key]any{KeyRequired: "maybe"},
	})
	if unknown.Required {
		t.Error(`Required = true for "maybe", want default false`)
	}
}

// U3 — type-mismatched values keep their defaults; never panics.
func TestFromEffectiveTypeMismatchKeepsDefault(t *testing.T) {
	eff := tenantconfig.Effective{Policies: map[tenantconfig.Key]any{
		KeyRequired:    true,  // bool where string expected
		KeyTOTPEnabled: "yes", // string where bool expected
		KeyTOTPIssuer:  42,    // int where string expected
		KeyTOTPDigits:  "7",   // string where int expected
		KeyTOTPPeriod:  30.0,  // float where int expected
		KeyTOTPWindow:  nil,   // nil where int expected
	}}
	p := FromEffective(eff) // completing without a panic is part of the assertion
	if p.Required {
		t.Error("Required decoded a bool, want default false")
	}
	if !p.TOTPEnabled {
		t.Error("TOTPEnabled decoded a string, want default true")
	}
	if p.Issuer != "" {
		t.Errorf("Issuer = %q, want default empty", p.Issuer)
	}
	if p.Digits != 6 {
		t.Errorf("Digits = %d, want default 6", p.Digits)
	}
	if p.PeriodSeconds != 30 {
		t.Errorf("PeriodSeconds = %d, want default 30", p.PeriodSeconds)
	}
	if p.Window != 1 {
		t.Errorf("Window = %d, want default 1", p.Window)
	}
}

// U9 (033 §5.10) — mfa.remember_seconds: default 28800; explicit 0 and the
// 604800 ceiling apply; out-of-range and type-mismatched values keep the
// shipped default (never a silent enable/disable).
func TestFromEffectiveRememberSeconds(t *testing.T) {
	if got := FromEffective(tenantconfig.Effective{}).RememberSeconds; got != 28800 {
		t.Errorf("default RememberSeconds = %d, want 28800", got)
	}
	for _, tc := range []struct {
		name string
		v    any
		want int
	}{
		{"explicit 0 (disable)", 0, 0},
		{"explicit 8h", 28800, 28800},
		{"ceiling 604800", 604800, 604800},
		{"negative falls back", -1, 28800},
		{"above ceiling falls back", 604801, 28800},
		{"type mismatch falls back", "3600", 28800},
	} {
		eff := tenantconfig.Effective{Policies: map[tenantconfig.Key]any{KeyRememberSeconds: tc.v}}
		if got := FromEffective(eff).RememberSeconds; got != tc.want {
			t.Errorf("%s: RememberSeconds = %d, want %d", tc.name, got, tc.want)
		}
	}
}

// U4 — RegisterConfig twice ⇒ duplicate-key error; the 8 keys are registered
// with their defaults (incl. mfa.remember_seconds = 28800).
func TestRegisterConfigKeysAndDuplicate(t *testing.T) {
	reg := tenantconfig.NewRegistry()
	if err := RegisterConfig(reg); err != nil {
		t.Fatalf("RegisterConfig: %v", err)
	}
	if err := RegisterConfig(reg); err == nil {
		t.Fatal("RegisterConfig twice: err = nil, want duplicate-key error")
	}

	want := map[tenantconfig.Key]any{
		KeyRequired:        "off",
		KeyTOTPEnabled:     true,
		KeyTOTPIssuer:      "",
		KeyTOTPDigits:      6,
		KeyTOTPPeriod:      30,
		KeyTOTPWindow:      1,
		KeyBackupCodeCount: 10,
		KeyRememberSeconds: 28800,
	}
	for k, wantDefault := range want {
		def, ok := reg.PolicyDef(k)
		if !ok {
			t.Errorf("key %q not registered", k)
			continue
		}
		if def.Default != wantDefault {
			t.Errorf("key %q default = %v, want %v", k, def.Default, wantDefault)
		}
	}
	if n := len(reg.Policies()); n != len(want) {
		t.Errorf("registered %d mfa policies, want %d", n, len(want))
	}
}

// U5 — registry validators accept/reject exactly the documented values.
func TestRegistryValidators(t *testing.T) {
	reg := tenantconfig.NewRegistry()
	if err := RegisterConfig(reg); err != nil {
		t.Fatalf("RegisterConfig: %v", err)
	}
	cases := []struct {
		name string
		key  tenantconfig.Key
		val  any
		want bool
	}{
		{"digits 5 reject", KeyTOTPDigits, 5, false},
		{"digits 9 reject", KeyTOTPDigits, 9, false},
		{"digits 6 accept", KeyTOTPDigits, 6, true},
		{"digits 7 accept", KeyTOTPDigits, 7, true},
		{"digits 8 accept", KeyTOTPDigits, 8, true},
		{"period 30 accept", KeyTOTPPeriod, 30, true},
		{"period 31 reject", KeyTOTPPeriod, 31, false},
		{"window 0 reject", KeyTOTPWindow, 0, false},
		{"window 10 accept", KeyTOTPWindow, 10, true},
		{"count 21 reject", KeyBackupCodeCount, 21, false},
		{"remember -1 reject", KeyRememberSeconds, -1, false},
		{"remember 604801 reject", KeyRememberSeconds, 604801, false},
		{"remember 0 accept", KeyRememberSeconds, 0, true},
		{"remember 28800 accept", KeyRememberSeconds, 28800, true},
		{`required "maybe" reject`, KeyRequired, "maybe", false},
	}
	for _, c := range cases {
		def, ok := reg.PolicyDef(c.key)
		if !ok {
			t.Fatalf("%s: key %q not registered", c.name, c.key)
		}
		err := def.Validate(c.val)
		if c.want && err != nil {
			t.Errorf("%s: Validate(%v) = %v, want nil", c.name, c.val, err)
		}
		if !c.want && err == nil {
			t.Errorf("%s: Validate(%v) = nil, want rejection", c.name, c.val)
		}
	}
}
