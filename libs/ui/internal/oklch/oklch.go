// Package oklch implements the OKLCH colour utilities the 020a §8 branding
// seam requires: parse (§8.3), emission as a percentage-form oklch() plus an
// sRGB-hex fallback (020a F9), dark detection (§4), the p-1..p-12 contrast
// derivation (§8.4) and WCAG contrast ratios. It is stdlib-only — 020 §0c
// "no third-party colour dependency".
package oklch

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
)

// ErrInvalid is the sentinel every parse failure wraps (020a §8.3 fail-closed).
var ErrInvalid = errors.New("oklch: invalid colour")

// Color is one OKLCH colour: L in [0,1], C >= 0, H in [0,360). The optional
// 020a §8.3 alpha form is parsed and discarded — contrast math assumes opaque
// and Color deliberately has no A field.
type Color struct {
	L, C, H float64
}

// forbidden are the substrings 020a §8.3 normatively rejects anywhere in the
// value; quotes are rejected as defence in depth because the value is emitted
// inside a <style> element.
const forbidden = ";{}<>\"'"

// Parse accepts oklch(L% C H) and oklch(L C H), with the optional "/ A" alpha
// suffix (alpha parsed and discarded). Lightness is normalised to [0,1]; hue is
// normalised to [0,360). Everything else — var(), url(), a bare colour keyword,
// stray punctuation — fails closed with ErrInvalid.
func Parse(s string) (Color, error) {
	t := strings.TrimSpace(s)
	if i := strings.IndexAny(t, forbidden); i >= 0 {
		return Color{}, fmt.Errorf("%w: forbidden character %q", ErrInvalid, t[i:i+1])
	}
	low := strings.ToLower(t)
	if strings.Contains(low, "var(") || strings.Contains(low, "url(") {
		return Color{}, fmt.Errorf("%w: function call not allowed", ErrInvalid)
	}
	if !strings.HasPrefix(low, "oklch(") || !strings.HasSuffix(t, ")") {
		return Color{}, fmt.Errorf("%w: want oklch(L C H)", ErrInvalid)
	}
	inner := t[len("oklch(") : len(t)-1]
	if slash := strings.IndexByte(inner, '/'); slash >= 0 {
		alpha := strings.TrimSpace(inner[slash+1:])
		inner = inner[:slash]
		if _, err := strconv.ParseFloat(alpha, 64); err != nil {
			return Color{}, fmt.Errorf("%w: bad alpha", ErrInvalid)
		}
	}
	fields := strings.Fields(inner)
	if len(fields) != 3 {
		return Color{}, fmt.Errorf("%w: want 3 components, got %d", ErrInvalid, len(fields))
	}
	l, err := parseLightness(fields[0])
	if err != nil {
		return Color{}, err
	}
	c, err := strconv.ParseFloat(fields[1], 64)
	if err != nil || c < 0 || math.IsNaN(c) || math.IsInf(c, 0) {
		return Color{}, fmt.Errorf("%w: chroma must be a non-negative number", ErrInvalid)
	}
	h, err := strconv.ParseFloat(fields[2], 64)
	if err != nil || h < 0 || math.IsNaN(h) || math.IsInf(h, 0) {
		return Color{}, fmt.Errorf("%w: hue must be a non-negative number", ErrInvalid)
	}
	h = math.Mod(h, 360)
	return Color{L: l, C: c, H: h}, nil
}

func parseLightness(s string) (float64, error) {
	pct := strings.HasSuffix(s, "%")
	if pct {
		s = strings.TrimSuffix(s, "%")
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
		return 0, fmt.Errorf("%w: lightness must be a number", ErrInvalid)
	}
	if pct {
		v /= 100
	}
	if v < 0 || v > 1 {
		return 0, fmt.Errorf("%w: lightness out of [0,1]", ErrInvalid)
	}
	return v, nil
}

// num formats a token value with stable, short output (trailing zeros trimmed).
func num(f float64) string {
	return strconv.FormatFloat(math.Round(f*10000)/10000, 'f', -1, 64)
}

// String is the emission form: oklch(L% C H) — the percentage spelling 020a
// F9 requires so the emitted <style> matches the approved token grammar.
func (c Color) String() string {
	return "oklch(" + num(c.L*100) + "% " + num(c.C) + " " + num(c.H) + ")"
}

// linear converts OKLCH to linear-sRGB (OKLab intermediate, Björn Ottosson's
// matrices), gamut-clamped to [0,1].
func (c Color) linear() (r, g, b float64) {
	h := c.H * math.Pi / 180
	a := c.C * math.Cos(h)
	bb := c.C * math.Sin(h)
	l_ := c.L + 0.3963377774*a + 0.2158037573*bb
	m_ := c.L - 0.1055613458*a - 0.0638541728*bb
	s_ := c.L - 0.0894841775*a - 1.2914855480*bb
	l, m, s := l_*l_*l_, m_*m_*m_, s_*s_*s_
	r = 4.0767416621*l - 3.3077115913*m + 0.2309699292*s
	g = -1.2684380046*l + 2.6097574011*m - 0.3413193965*s
	b = -0.0041960863*l - 0.7034186147*m + 1.7076147010*s
	return clamp01(r), clamp01(g), clamp01(b)
}

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

// gamma encodes one linear channel as sRGB.
func gamma(v float64) float64 {
	if v <= 0.0031308 {
		return 12.92 * v
	}
	return 1.055*math.Pow(v, 1/2.4) - 0.055
}

// Hex is the sRGB-hex fallback (#rrggbb, gamut-clamped) emitted before the
// oklch() line so pre-oklch browsers keep a usable colour (020a F9, D19).
func (c Color) Hex() string {
	r, g, b := c.linear()
	return fmt.Sprintf("#%02x%02x%02x",
		int(math.Round(gamma(r)*255)),
		int(math.Round(gamma(g)*255)),
		int(math.Round(gamma(b)*255)))
}

// IsDark reports whether the colour is dark per the 020a §4/§8.4 threshold —
// the rule that picks the on-action text colour.
func (c Color) IsDark() bool { return c.L < 0.623 }

// luminance is the WCAG relative luminance Y of the gamut-clamped colour.
func (c Color) luminance() float64 {
	r, g, b := c.linear()
	return 0.2126*r + 0.7152*g + 0.0722*b
}

// Contrast is the WCAG 2.x contrast ratio (020a §8.4 note): oklch → OKLab →
// linear sRGB → gamut clamp → WCAG Y; (Ylight+0.05)/(Ydark+0.05).
func Contrast(a, b Color) float64 {
	ya, yb := a.luminance(), b.luminance()
	if ya < yb {
		ya, yb = yb, ya
	}
	return (ya + 0.05) / (yb + 0.05)
}

// white is the default light page surface (--a-n-0) used as the contrast
// reference for focus-ring/derivation feasibility checks.
var white = Color{L: 1, C: 0, H: 0}

// Derive returns the full p-1..p-12 ramp for the seed c per the 020a §8.4
// formulas: p-9 verbatim; p-8/10/11/12 by L offsets; p-4..p-7 by L offsets with
// a tapered chroma C' = max(0.02, C × (1 − ΔL/0.30)); p-1..p-3 absolute light
// steps with C' = C × 0.2. Keys are "p-1".."p-12".
func (c Color) Derive() map[string]Color {
	out := make(map[string]Color, 12)
	out["p-9"] = c
	out["p-8"] = Color{L: clampL(c.L + 0.06), C: c.C, H: c.H}
	out["p-10"] = Color{L: clampL(c.L - 0.06), C: c.C, H: c.H}
	out["p-11"] = Color{L: clampL(c.L - 0.12), C: c.C, H: c.H}
	out["p-12"] = Color{L: clampL(c.L - 0.20), C: c.C, H: c.H}
	for i, dl := range []float64{0.12, 0.18, 0.24, 0.30} {
		out[fmt.Sprintf("p-%d", i+4)] = Color{
			L: clampL(c.L + dl),
			C: math.Max(0.02, c.C*(1-dl/0.30)),
			H: c.H,
		}
	}
	for i, l := range []float64{0.90, 0.94, 0.97} {
		out[fmt.Sprintf("p-%d", i+1)] = Color{L: l, C: c.C * 0.2, H: c.H}
	}
	return out
}

func clampL(v float64) float64 { return clamp01(v) }

// OnAction returns the text colour for an action filled with the seed c: white
// when the seed is dark enough to carry it, near-black otherwise (020a §8.4
// point 2 — the rule keys on the primary's own lightness, not p-8).
func (c Color) OnAction() Color {
	if c.IsDark() {
		return Color{L: 1, C: 0, H: 0}
	}
	return Color{L: 0.16, C: 0.010, H: 264} // --a-n-13
}

// Feasible reports whether the derived ramp satisfies the 020a §5.1 pairs the
// write validator must guarantee: on-action text over the p-9 action fill is
// >= 4.5:1, and the p-7 focus ring is >= 3:1 against the light page surface.
// An infeasible seed is rejected at the write path (deny-closed, E6/U9).
func (c Color) Feasible() bool {
	ramp := c.Derive()
	if Contrast(c.OnAction(), ramp["p-9"]) < 4.5 {
		return false
	}
	return Contrast(ramp["p-7"], white) >= 3.0
}

// SurfacePage is the reference light page surface (--a-n-0 = white); exported
// so the accent validator (>= 3:1 focus-ring pair) can reuse it.
func SurfacePage() Color { return white }
