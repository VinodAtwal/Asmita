package ui

import (
	"fmt"
	"unicode"

	"github.com/VinodAtwal/Asmita/libs/tenantconfig"
	"github.com/VinodAtwal/Asmita/libs/ui/internal/oklch"
)

// Mode is the tenant colour mode emitted into data-theme (D7). A zero Mode
// falls back via {{or .Branding.Mode "system"}} in every shell (E18).
type Mode string

const (
	ModeLight  Mode = "light"
	ModeDark   Mode = "dark"
	ModeSystem Mode = "system"
)

// The 020a §8.1 branding slot keys, registered with the G1 tenantconfig
// registry by RegisterBranding (D18). The set is CLOSED: these nine are the
// only tenant-settable branding keys; custom CSS is structural-only and is
// never emitted in S1b (Q1=A, D8).
const (
	KeyProductName  tenantconfig.Key = "ui.branding.product_name"
	KeyLogoURL      tenantconfig.Key = "ui.branding.logo_url"
	KeyLogoDarkURL  tenantconfig.Key = "ui.branding.logo_dark_url"
	KeyFaviconURL   tenantconfig.Key = "ui.branding.favicon_url"
	KeyPrimaryColor tenantconfig.Key = "ui.branding.primary_color"
	KeyAccentColor  tenantconfig.Key = "ui.branding.accent_color"
	KeyColorMode    tenantconfig.Key = "ui.branding.color_mode"
	KeyFontFamily   tenantconfig.Key = "ui.branding.font_family"
	KeyCustomCSS    tenantconfig.Key = "ui.branding.custom_css"
)

// Branding is the 020a §8.2 type (field-for-field); CustomCSS resolves from the
// 9th key (Q1=A) but is never emitted in S1b — D8.
type Branding struct {
	ProductName string // 020a §8.1 default "Asmita"
	LogoURL     string // optional, same-origin path or data: (F1)
	LogoDarkURL string
	FaviconURL  string
	Primary     oklch.Color  // zero value (L=0,C=0,H=0) = unset → token defaults
	Accent      *oklch.Color // nil = unset (020a §8.2 — pointer, optional)
	Mode        Mode         // "" → templates fall back to "system"
	FontFamily  string       // "" = default stack
	CustomCSS   string       // resolved (structural-only validation, Q1=A) but NEVER
	// emitted in S1b: step 3 guarded off (AllowCustomCSS=false) — D8
}

// DefaultBranding returns the 020a §8.1 defaults (tests + zero-Branding
// callers, E5).
func DefaultBranding() Branding {
	return Branding{
		ProductName: "Asmita",
		Mode:        ModeSystem,
	}
}

// --- register-time validators (deny-closed: every failure is ErrInvalidValue) ---

func validateProductName(v any) error {
	s, ok := v.(string)
	if !ok {
		return fmt.Errorf("%w: product_name must be a string", tenantconfig.ErrInvalidValue)
	}
	if len([]rune(s)) > 40 {
		return fmt.Errorf("%w: product_name longer than 40 chars", tenantconfig.ErrInvalidValue)
	}
	if hasControl(s) {
		return fmt.Errorf("%w: product_name contains control characters", tenantconfig.ErrInvalidValue)
	}
	return nil
}

// validateImageURL is the shared logo/favicon/logo_dark_url validator: empty,
// OR a same-origin path ("/…", never the protocol-relative "//host") or a
// data: URL, ≤ 512 chars. Every remote scheme (http/https) is rejected — F1,
// the CSP pins img-src 'self' data:.
func validateImageURL(v any) error {
	s, ok := v.(string)
	if !ok {
		return fmt.Errorf("%w: branding URL must be a string", tenantconfig.ErrInvalidValue)
	}
	if s == "" {
		return nil
	}
	if len(s) > 512 {
		return fmt.Errorf("%w: branding URL longer than 512 chars", tenantconfig.ErrInvalidValue)
	}
	if s[0] == '/' {
		if len(s) > 1 && s[1] == '/' {
			return fmt.Errorf("%w: protocol-relative branding URL rejected (same-origin path only)", tenantconfig.ErrInvalidValue)
		}
		return nil
	}
	if len(s) >= 5 && s[:5] == "data:" {
		return nil
	}
	return fmt.Errorf("%w: branding URL must be a same-origin path or data: URL (remote schemes rejected, F1)", tenantconfig.ErrInvalidValue)
}

// validatePrimaryColor: empty, OR parses per 020a §8.3 AND the derivation
// feasibility holds (Derive(c) + on-action/focus satisfy the 020a §5.1 pairs,
// §6 U9); an infeasible seed is rejected (E6 — never reaches render).
func validatePrimaryColor(v any) error {
	s, ok := v.(string)
	if !ok {
		return fmt.Errorf("%w: primary_color must be a string", tenantconfig.ErrInvalidValue)
	}
	if s == "" {
		return nil
	}
	c, err := oklch.Parse(s)
	if err != nil {
		return fmt.Errorf("%w: primary_color: %v", tenantconfig.ErrInvalidValue, err)
	}
	if !c.Feasible() {
		return fmt.Errorf("%w: primary_color derivation fails the 020a §5.1 contrast pairs (infeasible seed)", tenantconfig.ErrInvalidValue)
	}
	return nil
}

// validateAccentColor: empty, OR parses and keeps ≥3:1 against the light page
// surface (the focus-ring pair, U12).
func validateAccentColor(v any) error {
	s, ok := v.(string)
	if !ok {
		return fmt.Errorf("%w: accent_color must be a string", tenantconfig.ErrInvalidValue)
	}
	if s == "" {
		return nil
	}
	c, err := oklch.Parse(s)
	if err != nil {
		return fmt.Errorf("%w: accent_color: %v", tenantconfig.ErrInvalidValue, err)
	}
	if oklch.Contrast(c, oklch.SurfacePage()) < 3.0 {
		return fmt.Errorf("%w: accent_color is below the 3:1 focus-ring contrast floor", tenantconfig.ErrInvalidValue)
	}
	return nil
}

func validateColorMode(v any) error {
	s, ok := v.(string)
	if !ok {
		return fmt.Errorf("%w: color_mode must be a string", tenantconfig.ErrInvalidValue)
	}
	switch Mode(s) {
	case ModeLight, ModeDark, ModeSystem:
		return nil
	}
	return fmt.Errorf("%w: color_mode must be light, dark or system", tenantconfig.ErrInvalidValue)
}

func validateFontFamily(v any) error {
	s, ok := v.(string)
	if !ok {
		return fmt.Errorf("%w: font_family must be a string", tenantconfig.ErrInvalidValue)
	}
	if s == "" {
		return nil
	}
	if len([]rune(s)) > 80 {
		return fmt.Errorf("%w: font_family longer than 80 chars", tenantconfig.ErrInvalidValue)
	}
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9',
			r == ' ', r == ',', r == '\'', r == '-':
		default:
			return fmt.Errorf("%w: font_family character %q not in the allowlist [A-Za-z0-9 ,'-]", tenantconfig.ErrInvalidValue, r)
		}
	}
	return nil
}

// validateCustomCSS is STRUCTURAL ONLY by user decision (§8 Q1=A, 2026-10-24):
// it bounds what can be STORED (≤ 4096 chars, no control chars); the real CSS
// sanitizer (tdewolff/parse) and the step-3 emission are M5.1's (D8). S1b never
// emits the value regardless — AllowCustomCSS is always false.
func validateCustomCSS(v any) error {
	s, ok := v.(string)
	if !ok {
		return fmt.Errorf("%w: custom_css must be a string", tenantconfig.ErrInvalidValue)
	}
	if len([]rune(s)) > 4096 {
		return fmt.Errorf("%w: custom_css longer than 4096 chars", tenantconfig.ErrInvalidValue)
	}
	if hasControl(s) {
		return fmt.Errorf("%w: custom_css contains control characters", tenantconfig.ErrInvalidValue)
	}
	return nil
}

func hasControl(s string) bool {
	for _, r := range s {
		if unicode.IsControl(r) {
			return true
		}
	}
	return false
}

// RegisterBranding registers the 9 policies with the G1 registry (D18 — the
// 020a §8.1 slot set). A duplicate key propagates tenantconfig's
// ErrDuplicateKey (U6: a second RegisterBranding on the same registry errors).
func RegisterBranding(reg *tenantconfig.Registry) error {
	for _, p := range brandingPolicies() {
		if err := reg.RegisterPolicy(p); err != nil {
			return err
		}
	}
	return nil
}

// BrandingFrom resolves the 9 keys from Effective; missing keys take defaults;
// a stored invalid value returns an error (validation happens at write; resolve
// is post-validation — E11 fails closed to a handler 500). The mode enum is
// validated here too, so an invalid stored mode can never reach a template; the
// {{or .Branding.Mode "system"}} fallback is the last-ditch render guard for an
// empty mode (E18).
func BrandingFrom(eff tenantconfig.Effective) (Branding, error) {
	b := DefaultBranding()

	str := func(k tenantconfig.Key) (string, bool, error) {
		v, ok := eff.Policy(k)
		if !ok {
			return "", false, nil
		}
		if err := def(k).Validate(v); err != nil {
			return "", true, fmt.Errorf("ui: branding %s: %w", k, err)
		}
		s, ok := v.(string)
		if !ok {
			return "", true, fmt.Errorf("ui: branding %s: %w", k, tenantconfig.ErrInvalidValue)
		}
		return s, true, nil
	}

	apply := func(k tenantconfig.Key, dst *string) error {
		s, present, err := str(k)
		if err != nil || !present {
			return err
		}
		*dst = s
		return nil
	}

	for _, k := range []tenantconfig.Key{KeyProductName, KeyLogoURL, KeyLogoDarkURL,
		KeyFaviconURL, KeyFontFamily, KeyCustomCSS} {
		var dst *string
		switch k {
		case KeyProductName:
			dst = &b.ProductName
		case KeyLogoURL:
			dst = &b.LogoURL
		case KeyLogoDarkURL:
			dst = &b.LogoDarkURL
		case KeyFaviconURL:
			dst = &b.FaviconURL
		case KeyFontFamily:
			dst = &b.FontFamily
		case KeyCustomCSS:
			dst = &b.CustomCSS
		}
		if err := apply(k, dst); err != nil {
			return Branding{}, err
		}
	}

	if s, present, err := str(KeyColorMode); err != nil {
		return Branding{}, err
	} else if present {
		b.Mode = Mode(s)
	}

	if s, present, err := str(KeyPrimaryColor); err != nil {
		return Branding{}, err
	} else if present && s != "" {
		c, perr := oklch.Parse(s)
		if perr != nil {
			return Branding{}, fmt.Errorf("ui: branding %s: %w", KeyPrimaryColor, perr)
		}
		b.Primary = c
	}

	if s, present, err := str(KeyAccentColor); err != nil {
		return Branding{}, err
	} else if present && s != "" {
		c, perr := oklch.Parse(s)
		if perr != nil {
			return Branding{}, fmt.Errorf("ui: branding %s: %w", KeyAccentColor, perr)
		}
		b.Accent = &c
	}

	return b, nil
}

// def looks up a registered policy's validator by key. It is only ever called
// for the closed set above, so a missing entry is a programming error.
func def(k tenantconfig.Key) tenantconfig.Policy {
	for _, p := range brandingPolicies() {
		if p.Key == k {
			return p
		}
	}
	panic("ui: unregistered branding key " + string(k))
}

// brandingPolicies is the single declaration of the 9 keys, their defaults and
// their validators — RegisterBranding and BrandingFrom both walk it, so the
// write-time validation and the resolve-time re-validation can never diverge.
func brandingPolicies() []tenantconfig.Policy {
	return []tenantconfig.Policy{
		{Key: KeyProductName, Default: "Asmita", Decode: tenantconfig.DecodeString,
			Validate: validateProductName, Describe: "tenant product name shown in shells (<= 40 chars, escaped)"},
		{Key: KeyLogoURL, Default: "", Decode: tenantconfig.DecodeString,
			Validate: validateImageURL, Describe: "tenant logo URL, light theme; same-origin path or data: (F1)"},
		{Key: KeyLogoDarkURL, Default: "", Decode: tenantconfig.DecodeString,
			Validate: validateImageURL, Describe: "tenant logo URL, dark theme; same-origin path or data:"},
		{Key: KeyFaviconURL, Default: "", Decode: tenantconfig.DecodeString,
			Validate: validateImageURL, Describe: "tenant favicon URL; same-origin path or data: (empty = built-in)"},
		{Key: KeyPrimaryColor, Default: "", Decode: tenantconfig.DecodeString,
			Validate: validatePrimaryColor, Describe: "tenant primary colour, oklch seed for p-1..p-12 (feasibility-clamped)"},
		{Key: KeyAccentColor, Default: "", Decode: tenantconfig.DecodeString,
			Validate: validateAccentColor, Describe: "tenant accent colour, re-points --a-color-accent/--a-focus-ring (>= 3:1)"},
		{Key: KeyColorMode, Default: string(ModeSystem), Decode: tenantconfig.DecodeString,
			Validate: validateColorMode, Describe: "tenant colour mode: light | dark | system"},
		{Key: KeyFontFamily, Default: "", Decode: tenantconfig.DecodeString,
			Validate: validateFontFamily, Describe: "tenant font stack, appended before the system fallback (<= 80 chars)"},
		{Key: KeyCustomCSS, Default: "", Decode: tenantconfig.DecodeString,
			Validate: validateCustomCSS, Describe: "tenant custom CSS; structural-only validation in S1b, never emitted before M5.1 (Q1=A, D8)"},
	}
}
