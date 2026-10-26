package oklch

import (
	"math"
	"strconv"
	"strings"
	"testing"
)

// U10 — parse acceptance and the 020a §8.3 forbidden set.
func TestParse(t *testing.T) {
	accept := []struct {
		in string
		L  float64
		C  float64
		H  float64
	}{
		{"oklch(0.5 0.17 264)", 0.5, 0.17, 264},
		{"oklch(50% 0.17 264)", 0.5, 0.17, 264},
		{"oklch(50% 0.17 264 / 0.5)", 0.5, 0.17, 264}, // alpha parsed, discarded
		{"oklch(35% 0.1 264)", 0.35, 0.1, 264},
		{"oklch(0.6 0.15 100)", 0.6, 0.15, 100},
		{"oklch(50% 0.17 624)", 0.5, 0.17, 264}, // hue normalised
	}
	for _, tc := range accept {
		c, err := Parse(tc.in)
		if err != nil {
			t.Errorf("Parse(%q) = %v, want success", tc.in, err)
			continue
		}
		if math.Abs(c.L-tc.L) > 1e-9 || math.Abs(c.C-tc.C) > 1e-9 || math.Abs(c.H-tc.H) > 1e-9 {
			t.Errorf("Parse(%q) = %+v, want L=%v C=%v H=%v", tc.in, c, tc.L, tc.C, tc.H)
		}
	}

	reject := []string{
		"var(--x)",
		"url(x)",
		"red",
		"#ffffff",
		"oklch(50% 0.17 264);}",
		"oklch(50% 0.17 264){",
		"oklch(50% 0.17 264)<",
		"oklch(\"50%\" 0.17 264)",
		"oklch('50%' 0.17 264)",
		"oklch(50% 0.17)",
		"oklch(-1% 0.17 264)",
		"oklch(101% 0.17 264)",
		"oklch(1.5 0.17 264)",
		"oklch(50% -0.1 264)",
		"",
	}
	for _, in := range reject {
		if c, err := Parse(in); err == nil {
			t.Errorf("Parse(%q) = %+v, want an error", in, c)
		}
	}
}

// U11 — contrast is recomputed, not trusted.
func TestContrast(t *testing.T) {
	got := Contrast(Color{L: 1, C: 0, H: 0}, Color{L: 0, C: 0, H: 0})
	if math.Abs(got-21.0) > 0.1 {
		t.Errorf("white/black contrast = %.3f, want ~21.0", got)
	}

	// An externally known pair (#101820 vs #ffffff = 17.9, the WCAG value).
	// Parsed independently from hex so the check does not depend on our own
	// Color.Hex() round-trip (which would be circular).
	pair := Contrast(fromHex(t, "#101820"), fromHex(t, "#ffffff"))
	if math.Abs(pair-17.9) > 0.2 {
		t.Errorf("contrast(#101820, #ffffff) = %.3f, want ~17.9", pair)
	}

	// The built-in neutral ramp's n-13 token, pinned to its actual rendering.
	n13 := Color{L: 0.16, C: 0.01, H: 264}
	if got := n13.Hex(); got != "#0b0d12" {
		t.Errorf("n-13 hex = %s, want #0b0d12", got)
	}
	// 020d: SurfacePage moved white → n-3 (96%), so this ratio drops 19.4 → 17.28.
	if got := Contrast(n13, SurfacePage()); math.Abs(got-17.28) > 0.2 {
		t.Errorf("contrast(n-13, page) = %.3f, want ~17.28", got)
	}

	if sym := Contrast(Color{L: 0.5}, Color{L: 0.2}); sym != Contrast(Color{L: 0.2}, Color{L: 0.5}) {
		t.Error("contrast must be symmetric")
	}
}

// U12 — the light/dark threshold and the accent floor.
func TestIsDarkAndAccentFloor(t *testing.T) {
	dark62 := Color{L: 0.62, C: 0.1, H: 264}
	light63 := Color{L: 0.63, C: 0.1, H: 264}
	edge := Color{L: 0.623}
	if !dark62.IsDark() {
		t.Error("L=0.62 must be reported dark")
	}
	if light63.IsDark() {
		t.Error("L=0.63 must be reported light")
	}
	if edge.IsDark() {
		t.Error("L must be strictly below 0.623 to count as dark")
	}
	if got := Contrast(Color{L: 0.95, C: 0.1, H: 264}, SurfacePage()); got >= 3.0 {
		t.Errorf("an L=0.95 accent sits at %.2f:1 against the page — the 3:1 floor must reject it", got)
	}
	if got := Contrast(Color{L: 0.45, C: 0.12, H: 264}, SurfacePage()); got < 3.0 {
		t.Errorf("a mid-dark accent at %.2f:1 should clear the 3:1 floor", got)
	}
}

// U26 helper — String() must use the percentage spelling (020a F9).
func TestStringPercentageForm(t *testing.T) {
	c := Color{L: 0.35, C: 0.1, H: 264}
	got := c.String()
	if !strings.HasPrefix(got, "oklch(35% ") || !strings.HasSuffix(got, ")") {
		t.Errorf("String() = %q, want the percentage-lightness oklch spelling", got)
	}
	if strings.Contains(got, "0.35") {
		t.Errorf("String() = %q, must not use the decimal lightness form", got)
	}
}

// --- independent colour conversion, test-only ---------------------------

func lin(c float64) float64 {
	if c <= 0.04045 {
		return c / 12.92
	}
	return math.Pow((c+0.055)/1.055, 2.4)
}

// fromHex converts #rrggbb to OKLCH using the reference sRGB→OKLab matrices,
// so a hex pair from the WCAG tables can be checked against our Contrast().
func fromHex(t *testing.T, s string) Color {
	t.Helper()
	h := strings.TrimPrefix(s, "#")
	if len(h) != 6 {
		t.Fatalf("fromHex: want #rrggbb, got %q", s)
	}
	v, err := strconv.ParseUint(h, 16, 32)
	if err != nil {
		t.Fatalf("fromHex(%q): %v", s, err)
	}
	r := lin(float64((v>>16)&0xff) / 255)
	g := lin(float64((v>>8)&0xff) / 255)
	b := lin(float64(v&0xff) / 255)

	l := math.Cbrt(0.4122214708*r + 0.5363325363*g + 0.0514459929*b)
	m := math.Cbrt(0.2119034982*r + 0.6806995451*g + 0.1073969566*b)
	s3 := math.Cbrt(0.0883024619*r + 0.2817188376*g + 0.6299787005*b)

	L := 0.2104542553*l + 0.7936177850*m - 0.0040720468*s3
	A := 1.9779984951*l - 2.4285922050*m + 0.4505937099*s3
	B := 0.0259040371*l + 0.7827717662*m - 0.8086757660*s3

	C := math.Hypot(A, B)
	H := math.Atan2(B, A) * 180 / math.Pi
	if H < 0 {
		H += 360
	}
	return Color{L: L, C: C, H: H}
}
