package ui

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/VinodAtwal/Asmita/libs/tenantconfig"
	"github.com/VinodAtwal/Asmita/libs/ui/internal/oklch"
)

var allBrandingKeys = []tenantconfig.Key{
	KeyProductName, KeyLogoURL, KeyLogoDarkURL, KeyFaviconURL,
	KeyPrimaryColor, KeyAccentColor, KeyColorMode, KeyFontFamily, KeyCustomCSS,
}

// U6 — registration of the closed 9-key set, the structural-only custom_css
// bound (§8 Q1=A) and the duplicate guard.
func TestRegisterBranding(t *testing.T) {
	reg := tenantconfig.NewRegistry()
	if err := RegisterBranding(reg); err != nil {
		t.Fatalf("RegisterBranding: %v", err)
	}

	if got := len(reg.Policies()); got != 9 {
		t.Fatalf("registered %d policies, want exactly the 9 020a §8.1 keys", got)
	}
	for _, k := range allBrandingKeys {
		if _, ok := reg.PolicyDef(k); !ok {
			t.Errorf("key %s not registered", k)
		}
	}

	// Every key validates with a typed value.
	raw := map[string]json.RawMessage{
		string(KeyProductName):  json.RawMessage(`"Acme Identity"`),
		string(KeyLogoURL):      json.RawMessage(`"/logo.svg"`),
		string(KeyLogoDarkURL):  json.RawMessage(`"/logo-dark.svg"`),
		string(KeyFaviconURL):   json.RawMessage(`"/favicon.svg"`),
		string(KeyPrimaryColor): json.RawMessage(`"oklch(33% 0.1 264)"`),
		string(KeyAccentColor):  json.RawMessage(`"oklch(45% 0.12 264)"`),
		string(KeyColorMode):    json.RawMessage(`"dark"`),
		string(KeyFontFamily):   json.RawMessage(`"Inter, sans-serif"`),
		string(KeyCustomCSS):    json.RawMessage(quote(strings.Repeat("a", 4096))),
	}
	if _, err := reg.ValidatePolicies(raw); err != nil {
		t.Fatalf("ValidatePolicies rejected the full 9-key set: %v", err)
	}

	t.Run("custom_css bounds", func(t *testing.T) {
		cases := []struct {
			name  string
			value string
			bad   bool
		}{
			{"4096 chars accepted", strings.Repeat("a", 4096), false},
			{"4097 chars rejected", strings.Repeat("a", 4097), true},
			{"control char rejected", ".a{color:red}\nbody{}", true},
			{"tab control char rejected", "a\tb", true},
			{"empty accepted", "", false},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				err := validateCustomCSS(tc.value)
				if tc.bad {
					if !errors.Is(err, tenantconfig.ErrInvalidValue) {
						t.Fatalf("err = %v, want ErrInvalidValue", err)
					}
				} else if err != nil {
					t.Fatalf("err = %v, want acceptance", err)
				}
			})
		}
	})

	t.Run("product_name bounds", func(t *testing.T) {
		if err := validateProductName(strings.Repeat("x", 41)); !errors.Is(err, tenantconfig.ErrInvalidValue) {
			t.Fatalf("41-char product name err = %v, want ErrInvalidValue", err)
		}
		if err := validateProductName("ok"); err != nil {
			t.Fatalf("short name rejected: %v", err)
		}
	})

	t.Run("font_family charset", func(t *testing.T) {
		if err := validateFontFamily(`"Inter", sans-serif`); !errors.Is(err, tenantconfig.ErrInvalidValue) {
			t.Fatalf("quoted font stack err = %v, want ErrInvalidValue (the allowlist forbids quotes)", err)
		}
		if err := validateFontFamily("Inter, sans-serif"); err != nil {
			t.Fatalf("plain font stack rejected: %v", err)
		}
	})

	t.Run("remote image URLs rejected (F1/CSP)", func(t *testing.T) {
		for _, bad := range []string{"https://cdn.example.com/logo.png", "http://x/y", "//evil.example/logo.png", "javascript:alert(1)"} {
			if err := validateImageURL(bad); !errors.Is(err, tenantconfig.ErrInvalidValue) {
				t.Errorf("validateImageURL(%q) = %v, want ErrInvalidValue", bad, err)
			}
		}
		for _, ok := range []string{"", "/logo.svg", "data:image/svg+xml;base64,PHN2Zz48L3N2Zz4="} {
			if err := validateImageURL(ok); err != nil {
				t.Errorf("validateImageURL(%q) = %v, want acceptance", ok, err)
			}
		}
	})

	t.Run("duplicate registration", func(t *testing.T) {
		reg := tenantconfig.NewRegistry()
		if err := RegisterBranding(reg); err != nil {
			t.Fatalf("first RegisterBranding: %v", err)
		}
		if err := RegisterBranding(reg); !errors.Is(err, tenantconfig.ErrDuplicateKey) {
			t.Fatalf("second RegisterBranding err = %v, want ErrDuplicateKey", err)
		}
	})
}

// U12 (accent floor) + E6 (infeasible primary) — the write-path gates.
func TestColourValidators(t *testing.T) {
	if err := validateAccentColor("oklch(95% 0.1 264)"); !errors.Is(err, tenantconfig.ErrInvalidValue) {
		t.Fatalf("L=0.95 accent err = %v, want ErrInvalidValue (below 3:1)", err)
	}
	if err := validateAccentColor("oklch(45% 0.12 264)"); err != nil {
		t.Fatalf("mid-dark accent rejected: %v", err)
	}
	if err := validateAccentColor("not-a-colour"); !errors.Is(err, tenantconfig.ErrInvalidValue) {
		t.Fatalf("garbage accent err = %v, want ErrInvalidValue", err)
	}

	if err := validatePrimaryColor("oklch(50% 0.17 264)"); !errors.Is(err, tenantconfig.ErrInvalidValue) {
		t.Fatalf("infeasible primary err = %v, want ErrInvalidValue (E6)", err)
	}
	if err := validatePrimaryColor("oklch(33% 0.1 264)"); err != nil {
		t.Fatalf("feasible primary rejected: %v", err)
	}
	if err := validatePrimaryColor(""); err != nil {
		t.Fatalf("empty primary must mean unset: %v", err)
	}
}

// U7 — resolve round-trip, defaults and fail-closed on a stored invalid value.
func TestBrandingFrom(t *testing.T) {
	t.Run("all nine keys round-trip", func(t *testing.T) {
		eff := tenantconfig.Effective{Policies: map[tenantconfig.Key]any{
			KeyProductName:  "Acme Identity",
			KeyLogoURL:      "/logo.svg",
			KeyLogoDarkURL:  "/logo-dark.svg",
			KeyFaviconURL:   "/favicon.svg",
			KeyPrimaryColor: "oklch(33% 0.1 264)",
			KeyAccentColor:  "oklch(45% 0.12 264)",
			KeyColorMode:    "dark",
			KeyFontFamily:   "Inter, sans-serif",
			KeyCustomCSS:    ".a-card { border-radius: 8px; }",
		}}
		b, err := BrandingFrom(eff)
		if err != nil {
			t.Fatalf("BrandingFrom: %v", err)
		}
		if b.ProductName != "Acme Identity" || b.LogoURL != "/logo.svg" ||
			b.LogoDarkURL != "/logo-dark.svg" || b.FaviconURL != "/favicon.svg" ||
			b.FontFamily != "Inter, sans-serif" || b.Mode != ModeDark {
			t.Errorf("string fields did not round-trip: %+v", b)
		}
		if b.Primary.L == 0 || b.Primary.C == 0 {
			t.Errorf("primary did not round-trip: %+v", b.Primary)
		}
		if b.Accent == nil {
			t.Error("Accent must be non-nil when the key is set")
		}
		if b.CustomCSS != ".a-card { border-radius: 8px; }" {
			t.Errorf("CustomCSS = %q, must be carried (Q1=A)", b.CustomCSS)
		}
	})

	t.Run("unset keys keep the accent nil", func(t *testing.T) {
		eff := tenantconfig.Effective{Policies: map[tenantconfig.Key]any{
			KeyProductName: "Acme",
		}}
		b, err := BrandingFrom(eff)
		if err != nil {
			t.Fatalf("BrandingFrom: %v", err)
		}
		if b.Accent != nil {
			t.Error("Accent must be nil when the key is absent (020a §8.2)")
		}
		if b.Primary != (oklch.Color{}) {
			t.Errorf("Primary must stay zero when unset, got %+v", b.Primary)
		}
	})

	t.Run("no keys at all → defaults", func(t *testing.T) {
		b, err := BrandingFrom(tenantconfig.Effective{})
		if err != nil {
			t.Fatalf("BrandingFrom: %v", err)
		}
		if b != DefaultBranding() {
			t.Errorf("got %+v, want DefaultBranding()", b)
		}
	})

	t.Run("stored invalid value fails closed (E11)", func(t *testing.T) {
		cases := map[string]map[tenantconfig.Key]any{
			"bad colour mode": {KeyColorMode: "purple"},
			"bad primary":     {KeyPrimaryColor: "red"},
			"bad font":        {KeyFontFamily: `"Inter"`},
			"bad logo":        {KeyLogoURL: "https://evil.example/x.png"},
			"bad accent":      {KeyAccentColor: "oklch(95% 0.1 264)"},
		}
		for name, policies := range cases {
			t.Run(name, func(t *testing.T) {
				if _, err := BrandingFrom(tenantconfig.Effective{Policies: policies}); err == nil {
					t.Fatal("an invalid stored value must error (fail closed to a handler 500)")
				}
			})
		}
	})
}

// quote wraps a raw string as a JSON string literal for ValidatePolicies.
func quote(s string) string {
	b := make([]byte, 0, len(s)+2)
	b = append(b, '"')
	for _, r := range s {
		switch r {
		case '"':
			b = append(b, '\\', '"')
		case '\\':
			b = append(b, '\\', '\\')
		default:
			b = append(b, string(r)...)
		}
	}
	return string(append(b, '"'))
}
