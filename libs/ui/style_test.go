package ui

import (
	"math"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/VinodAtwal/Asmita/libs/ui/internal/oklch"
)

func readStatic(t *testing.T, name string) string {
	t.Helper()
	raw, err := os.ReadFile("static/" + name)
	if err != nil {
		t.Fatalf("read %s: %v", name, err)
	}
	return string(raw)
}

// U8 — the style block emits exactly the keys the tenant set, and nothing
// that belongs in markup (logos are <img src>, never CSS).
func TestRenderStylePerSetKey(t *testing.T) {
	primary, err := parsePrimary()
	if err != nil {
		t.Fatal(err)
	}
	accent := oklchColor(0.45, 0.12, 264)

	t.Run("primary set", func(t *testing.T) {
		b := DefaultBranding()
		b.Primary = primary
		style, err := b.RenderStyle("n", StyleOpts{})
		if err != nil {
			t.Fatalf("RenderStyle: %v", err)
		}
		for i := 1; i <= 12; i++ {
			want := "--a-p-" + itoa(i) + ":"
			if !strings.Contains(string(style), want) {
				t.Errorf("style missing %s", want)
			}
		}
		if !strings.Contains(string(style), "--a-color-on-action:") {
			t.Error("style must re-point --a-color-on-action (020a §8.4)")
		}
		if strings.Contains(string(style), "--a-color-accent:") {
			t.Error("accent keys must not appear when Accent is nil")
		}
		if strings.Contains(string(style), "--a-font-sans:") {
			t.Error("the font rule must not appear when FontFamily is empty")
		}
	})

	t.Run("accent set", func(t *testing.T) {
		b := DefaultBranding()
		b.Accent = &accent
		style, err := b.RenderStyle("n", StyleOpts{})
		if err != nil {
			t.Fatalf("RenderStyle: %v", err)
		}
		for _, want := range []string{"--a-color-accent:", "--a-focus-ring:"} {
			if !strings.Contains(string(style), want) {
				t.Errorf("style missing %s", want)
			}
		}
	})

	t.Run("font set", func(t *testing.T) {
		b := DefaultBranding()
		b.FontFamily = "Inter, sans-serif"
		style, err := b.RenderStyle("n", StyleOpts{})
		if err != nil {
			t.Fatalf("RenderStyle: %v", err)
		}
		want := "--a-font-sans: Inter, sans-serif, var(--a-font-fallback);"
		if !strings.Contains(string(style), want) {
			t.Errorf("style = %q, want the rule %q", style, want)
		}
	})

	t.Run("nothing set emits nothing", func(t *testing.T) {
		b := DefaultBranding()
		b.ProductName = "Acme" // not a style key
		b.CustomCSS = ".a{color:red}"
		style, err := b.RenderStyle("n", StyleOpts{})
		if err != nil {
			t.Fatalf("RenderStyle: %v", err)
		}
		if style != "" {
			t.Errorf("style = %q, want empty (step 4)", style)
		}
	})

	t.Run("logos never reach the style block", func(t *testing.T) {
		b := DefaultBranding()
		b.Primary = primary
		b.LogoURL = "/logo.svg"
		b.LogoDarkURL = "/logo-dark.svg"
		b.FaviconURL = "/favicon.svg"
		style, err := b.RenderStyle("n", StyleOpts{})
		if err != nil {
			t.Fatalf("RenderStyle: %v", err)
		}
		for _, u := range []string{"/logo.svg", "/logo-dark.svg", "/favicon.svg"} {
			if strings.Contains(string(style), u) {
				t.Errorf("style leaked the image URL %q", u)
			}
		}
	})

	t.Run("custom css refused fail-closed (D8)", func(t *testing.T) {
		b := DefaultBranding()
		_, err := b.RenderStyle("n", StyleOpts{AllowCustomCSS: true})
		if err == nil {
			t.Fatal("AllowCustomCSS=true must be refused in S1b (deferred to M5.1)")
		}
	})
}

// U9 — the dark block, and base.css's two dark selectors carry an identical
// token set (020a §7).
func TestDarkBlockAndBaseTokenParity(t *testing.T) {
	primary, err := parsePrimary()
	if err != nil {
		t.Fatal(err)
	}
	b := DefaultBranding()
	b.Primary = primary

	light, err := b.RenderStyle("n", StyleOpts{Dark: false})
	if err != nil {
		t.Fatalf("RenderStyle light: %v", err)
	}
	if strings.Contains(string(light), `[data-theme="dark"]`) {
		t.Error("a light-mode style must not carry the dark block")
	}

	dark, err := b.RenderStyle("n", StyleOpts{Dark: true})
	if err != nil {
		t.Fatalf("RenderStyle dark: %v", err)
	}
	if !strings.Contains(string(dark), `[data-theme="dark"]`) {
		t.Error("Dark:true must re-emit the overrides under [data-theme=\"dark\"]")
	}
	// The dark block re-declares the same keys as :root.
	ds := string(dark)
	darkIdx := strings.Index(ds, `[data-theme="dark"]`)
	if darkIdx < 0 {
		t.Fatal("dark block not found")
	}
	rootPart, darkPart := ds[:darkIdx], ds[darkIdx:]
	for _, part := range []string{rootPart, darkPart} {
		if !strings.Contains(part, "--a-p-9:") {
			t.Errorf("--a-p-9 missing from one of the two blocks:\nroot:\n%s\ndark:\n%s", rootPart, darkPart)
		}
	}

	// base.css: both selectors exist with identical token sets.
	css := readStatic(t, "base.css")
	lightTokens := declsInBlock(t, css, "[data-theme='dark'] {")
	mediaIdx := strings.Index(css, "@media (prefers-color-scheme: dark)")
	if mediaIdx < 0 {
		t.Fatal("base.css missing the prefers-color-scheme dark media block")
	}
	systemTokens := declsInBlock(t, css[mediaIdx:], "[data-theme='system'] {")
	if len(lightTokens) == 0 || len(systemTokens) == 0 {
		t.Fatalf("empty token sets: dark=%d system=%d", len(lightTokens), len(systemTokens))
	}
	if strings.Join(sorted(lightTokens), "\n") != strings.Join(sorted(systemTokens), "\n") {
		t.Errorf("[data-theme='dark'] and [data-theme='system'] token sets differ\nonly in dark: %v\nonly in system: %v",
			diff(lightTokens, systemTokens), diff(systemTokens, lightTokens))
	}
}

// U13 — reduced motion collapses the durations (020a §4/WCAG 2.3.3).
func TestReducedMotionInBaseCSS(t *testing.T) {
	css := readStatic(t, "base.css")
	idx := strings.Index(css, "@media (prefers-reduced-motion: reduce)")
	if idx < 0 {
		t.Fatal("base.css missing the prefers-reduced-motion block")
	}
	block := css[idx:]
	for _, tok := range []string{"--a-duration-fast: 0ms", "--a-duration-base: 0ms", "--a-duration-slow: 0ms"} {
		if !strings.Contains(block, tok) {
			t.Errorf("reduced-motion block missing %q", tok)
		}
	}
}

// U14 — a derivation/validation failure fails closed, all the way out of
// Render; no half-styled HTML reaches the client (E8/E13).
func TestRenderStyleFailsClosed(t *testing.T) {
	bad := []Branding{
		{ProductName: "x", Mode: ModeSystem, Primary: oklchColor(1.5, 0.1, 264)},  // L out of range
		{ProductName: "x", Mode: ModeSystem, Primary: oklchColor(0.5, 0.17, 264)}, // infeasible pair
	}
	for i, b := range bad {
		if _, err := b.RenderStyle("n", StyleOpts{}); err == nil {
			t.Errorf("case %d: RenderStyle must error on an unusable primary", i)
		}
	}

	page := Page{Title: "x", Branding: bad[1], Nonce: "nonce-3333333333333333"}
	if _, err := page.BrandStyle(); err == nil {
		t.Error("Page.BrandStyle must surface the derivation error")
	}
	var buf strings.Builder
	if err := Render(&buf, "shell-console", "gallery", withData(page)); err == nil {
		t.Error("Render must fail when BrandStyle errors")
	}
	if buf.Len() != 0 {
		t.Errorf("Render wrote %d bytes after a styling failure", buf.Len())
	}
}

// U26 — the D19 emission order: the hex fallback line for a key lands BEFORE
// the @supports block that carries its oklch spelling (020a F9).
func TestEmissionOrder(t *testing.T) {
	primary, err := parsePrimary()
	if err != nil {
		t.Fatal(err)
	}
	b := DefaultBranding()
	b.Primary = primary

	style, err := b.RenderStyle("n", StyleOpts{})
	if err != nil {
		t.Fatalf("RenderStyle: %v", err)
	}
	s := string(style)

	hexIdx := strings.Index(s, "--a-p-9: #")
	okIdx := strings.Index(s, "@supports (color: oklch(0% 0 0))")
	oklchIdx := strings.Index(s, "--a-p-9: oklch(")
	if hexIdx < 0 {
		t.Fatalf("no hex fallback line for --a-p-9 in:\n%s", s)
	}
	if okIdx < 0 || oklchIdx < 0 {
		t.Fatalf("no @supports block carrying the oklch line in:\n%s", s)
	}
	if hexIdx >= okIdx || okIdx >= oklchIdx {
		t.Errorf("D19 order violated: hex@%d, @supports@%d, oklch@%d", hexIdx, okIdx, oklchIdx)
	}
	if !regexp.MustCompile(`--a-p-9: oklch\([\d.]+%`).MatchString(s) {
		t.Errorf("the oklch line must use the percentage form: %s", s)
	}
}

// The base stylesheet's own colour discipline: the components layer must
// reference the semantic tier only — never a literal colour (032b §5.4).
func TestComponentsCSSHasNoHardcodedColours(t *testing.T) {
	css := readStatic(t, "components.css")
	offenders := []string{}
	if m := regexp.MustCompile(`#[0-9a-fA-F]{3,8}\b`).FindAllString(css, -1); len(m) > 0 {
		offenders = append(offenders, m...)
	}
	if m := regexp.MustCompile(`\b(?:rgb|rgba|hsl|hsla|oklch|oklab|lch|lab|color-mix)\(`).
		FindAllString(css, -1); len(m) > 0 {
		offenders = append(offenders, m...)
	}
	named := regexp.MustCompile(`(?i)(?:^|[:\s,])(white|black|red|green|blue|yellow|orange|purple|gray|grey|transparent|currentcolor)(?:[\s;,)]|$)`)
	if m := named.FindAllString(css, -1); len(m) > 0 {
		offenders = append(offenders, m...)
	}
	if len(offenders) > 0 {
		t.Errorf("components.css declares hard-coded colours (use var(--…)): %v", offenders)
	}
	if !strings.HasPrefix(strings.TrimSpace(css), "/*") {
		t.Error("components.css must open with its rule comment")
	}
}

// The layer ORDER declaration is the first statement of base.css (020 §0c).
func TestLayerOrderDeclaration(t *testing.T) {
	css := strings.TrimSpace(readStatic(t, "base.css"))
	// Skip the leading block comment.
	if strings.HasPrefix(css, "/*") {
		css = css[strings.Index(css, "*/")+2:]
	}
	css = strings.TrimSpace(css)
	if !strings.HasPrefix(css, "@layer reset, tokens;") {
		t.Errorf("base.css must open with the layer order statement, got: %.60s", css)
	}
	for _, layer := range []string{"@layer reset {", "@layer tokens {", "@layer base {"} {
		if !strings.Contains(readStatic(t, "base.css"), layer) {
			t.Errorf("base.css missing %q", layer)
		}
	}
	if !strings.Contains(readStatic(t, "components.css"), "@layer components {") {
		t.Error("components.css must open its @layer components block")
	}
} // --- helpers -------------------------------------------------------------

// parsePrimary returns a seed that satisfies the 020a §5.1 feasibility
// gate (D19/U9): the pair must clear both the on-action and the p-7/page
// ratios (020d §6.1 — SurfacePage is n-3, so the page is what binds),
// which only lands for a fairly dark seed.
func parsePrimary() (oklch.Color, error) {
	return oklch.Parse("oklch(33% 0.1 264)")
}

func oklchColor(l, c, h float64) oklch.Color {
	return oklch.Color{L: l, C: c, H: h}
}

// withData gives a page a populated Data so a shell+gallery render does not
// fail on an empty fixture before reaching the code under test.
func withData(p Page) Page {
	p.Data = galleryFixture()
	return p
}

func declsInBlock(t *testing.T, css, opener string) []string {
	t.Helper()
	start := strings.Index(css, opener)
	if start < 0 {
		t.Fatalf("block %q not found", opener)
	}
	depth := 0
	end := -1
	for i := start + len(opener) - 1; i < len(css); i++ {
		switch css[i] {
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				end = i
			}
		}
		if end >= 0 {
			break
		}
	}
	if end < 0 {
		t.Fatalf("unterminated block %q", opener)
	}
	body := css[start+len(opener) : end]
	var out []string
	re := regexp.MustCompile(`(--a-[a-z0-9-]+)\s*:`)
	for _, m := range re.FindAllStringSubmatch(body, -1) {
		out = append(out, m[1])
	}
	return out
}

func sorted(in []string) []string {
	out := append([]string(nil), in...)
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && out[j] < out[j-1]; j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return out
}

func diff(a, b []string) []string {
	var out []string
	for _, x := range a {
		found := false
		for _, y := range b {
			if x == y {
				found = true
				break
			}
		}
		if !found {
			out = append(out, x)
		}
	}
	return out
}

func itoa(i int) string {
	if i < 10 {
		return string(rune('0' + i))
	}
	return string(rune('0'+i/10)) + string(rune('0'+i%10))
}

// U9 (contrast half) — 020a §5.1's mandatory pairs, RECOMPUTED from base.css
// in both themes (032b §5.4). The tokens are var() aliases, so each chain is
// resolved to its oklch() primitive before the ratio is taken; a regression
// below a WCAG floor fails the build.
func TestMandatoryContrastPairsFromBaseCSS(t *testing.T) {
	css := readStatic(t, "base.css")
	root := tokenValues(t, css, ":root {")
	overlay := tokenValues(t, css, "[data-theme='dark'] {")
	system := tokenValues(t, css, "[data-theme='system'] {")

	dark := map[string]string{}
	for k, v := range root {
		dark[k] = v
	}
	for k, v := range overlay {
		dark[k] = v
	}

	// The system map is the dark set verbatim (020a §7 — U9's value half).
	for k, v := range overlay {
		if system[k] != v {
			t.Errorf("[data-theme=system] %s = %q, want dark's %q", k, system[k], v)
		}
	}
	if len(system) != len(overlay) {
		t.Errorf("[data-theme=system] declares %d tokens, dark declares %d", len(system), len(overlay))
	}

	type pair struct {
		fg, bg string
		min    float64
	}
	pairs := []pair{
		{"--a-text-primary", "--a-surface-page", 4.5},
		{"--a-text-primary", "--a-surface-1", 4.5},
		{"--a-text-secondary", "--a-surface-page", 4.5},
		{"--a-text-muted", "--a-surface-page", 4.5},
		{"--a-color-on-action", "--a-color-action", 4.5},
		{"--a-text-link", "--a-surface-page", 4.5},
		{"--a-border-control", "--a-surface-page", 3},
		{"--a-focus-ring", "--a-surface-page", 3},
		{"--a-color-action", "--a-surface-page", 3},
		{"--a-color-action-hover", "--a-surface-page", 3},
		{"--a-color-action-active", "--a-surface-page", 3},
	}
	for _, s := range []string{"success", "warning", "danger", "info"} {
		pairs = append(pairs, pair{
			"--a-state-" + s + "-text", "--a-state-" + s + "-subtle", 4.5,
		})
	}

	for _, theme := range []struct {
		name string
		toks map[string]string
	}{{"light", root}, {"dark", dark}} {
		for _, p := range pairs {
			fg := resolveTokenColor(t, theme.toks, p.fg)
			bg := resolveTokenColor(t, theme.toks, p.bg)
			if got := oklch.Contrast(fg, bg); got < p.min {
				t.Errorf("%s: contrast(%s, %s) = %.2f:1, want >= %.1f:1",
					theme.name, p.fg, p.bg, got, p.min)
			}
		}
	}
}

// tokenValues reads every `--a-x: …;` declaration inside one block opener.
func tokenValues(t *testing.T, css, opener string) map[string]string {
	t.Helper()
	start := strings.Index(css, opener)
	if start < 0 {
		t.Fatalf("block %q not found", opener)
	}
	depth := 0
	end := -1
	for i := start + len(opener) - 1; i < len(css); i++ {
		switch css[i] {
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				end = i
			}
		}
		if end >= 0 {
			break
		}
	}
	if end < 0 {
		t.Fatalf("unterminated block %q", opener)
	}
	out := map[string]string{}
	re := regexp.MustCompile(`(--a-[a-z0-9-]+)\s*:\s*([^;}]+)`)
	for _, m := range re.FindAllStringSubmatch(css[start+len(opener):end], -1) {
		out[m[1]] = strings.TrimSpace(m[2])
	}
	if len(out) == 0 {
		t.Fatalf("block %q declares no tokens", opener)
	}
	return out
}

// resolveTokenColor follows a var() chain to its oklch() primitive.
func resolveTokenColor(t *testing.T, toks map[string]string, name string) oklch.Color {
	t.Helper()
	seen := map[string]bool{}
	cur := name
	for i := 0; i < 8; i++ {
		if seen[cur] {
			t.Fatalf("var() cycle at %s", cur)
		}
		seen[cur] = true
		v, ok := toks[cur]
		if !ok {
			t.Fatalf("token %s is not declared in this theme", cur)
		}
		inner, isVar := strings.CutPrefix(v, "var(")
		if !isVar {
			c, err := oklch.Parse(v)
			if err != nil {
				t.Fatalf("%s = %q: %v", cur, v, err)
			}
			return c
		}
		cur = strings.TrimSuffix(strings.TrimSpace(inner), ")")
	}
	t.Fatalf("%s: var() chain too deep", name)
	return oklch.Color{}
}

// T13 (020d §3 O7 / §10.2) — the Liquid Glass material contract. Alpha alone
// does not prove legibility: the fill is composited **in gamma-encoded sRGB**
// (the space CSS composites in), converted to WCAG luminance, and only then
// compared against the ink. Linear-light compositing would report a flattering
// number for pixels a browser never draws (020d §11 F1).
func TestGlassMaterialContract(t *testing.T) {
	css := readStatic(t, "base.css")
	root := tokenValues(t, css, ":root {")
	overlay := tokenValues(t, css, "[data-theme='dark'] {")
	system := tokenValues(t, css, "[data-theme='system'] {")

	dark := map[string]string{}
	for k, v := range root {
		dark[k] = v
	}
	for _, blk := range []map[string]string{overlay, system} {
		for k, v := range blk {
			dark[k] = v
		}
	}

	themes := []struct {
		name    string
		toks    map[string]string
		minFill float64 // 020d §10.1 floors: secondary/danger over black (light), danger over white (dark)
		scrimY  float64 // the modal scrim behind the confirm dialog: 0.5 light / 0.65 dark
	}{
		{"light", root, 0.682, 128.0 / 255.0},
		{"dark", dark, 0.732, 89.0 / 255.0},
	}

	// anyBackdrop: the inks legal on any glass surface, unbounded backdrop
	// included. withScrim adds muted, which is legal ONLY where the backdrop is
	// bounded by the modal scrim (020d §10.1 ink policy).
	anyBackdrop := []string{"--a-text-primary", "--a-text-secondary", "--a-state-danger-text"}
	withScrim := append(append([]string{}, anyBackdrop...), "--a-text-muted")

	for _, th := range themes {
		fillRaw, ok := th.toks["--a-glass-fill"]
		if !ok {
			t.Fatalf("%s: --a-glass-fill not declared", th.name)
		}
		alpha := glassAlpha(t, fillRaw)
		if alpha < th.minFill {
			t.Errorf("%s: --a-glass-fill alpha = %.3f, want >= %.3f (020d §10.1 floor)",
				th.name, alpha, th.minFill)
		}

		fill := resolveTokenColor(t, th.toks, "--a-glass-fill")
		fillSRGB := hexChannel(t, fill.Hex())

		// (b) the unbounded backdrop: pure black and pure white.
		for _, bg := range []struct {
			what string
			srgb float64
		}{{"black", 0}, {"white", 1}} {
			y := composite(t, alpha, fillSRGB, bg.srgb)
			for _, ink := range anyBackdrop {
				if got := ratioY(t, th.toks, ink, y); got < 4.5 {
					t.Errorf("%s: %s on %s-backed glass = %.2f:1, want >= 4.5",
						th.name, ink, bg.what, got)
				}
			}
		}

		// (c) the scrimmed modal backdrop bounds what can be behind it, so
		// muted ink is legal here (light 5.26 / dark 6.57 expected).
		y := composite(t, alpha, fillSRGB, th.scrimY)
		for _, ink := range withScrim {
			if got := ratioY(t, th.toks, ink, y); got < 4.5 {
				t.Errorf("%s: %s on scrimmed glass = %.2f:1, want >= 4.5", th.name, ink, got)
			}
		}

		// (d) the Increase-Contrast branch may only add opacity, never remove it.
		strong := glassAlpha(t, th.toks["--a-glass-fill-strong"])
		if strong < alpha {
			t.Errorf("%s: --a-glass-fill-strong alpha %.3f < --a-glass-fill alpha %.3f",
				th.name, strong, alpha)
		}
	}

	// (e) blur/saturate are theme-independent: :root only. Asserted once, outside
	// the per-theme loop, because the keys read here (`root`/`overlay`/`system`)
	// do not vary by theme — running it per theme would only duplicate the check.
	for _, k := range []string{"--a-glass-blur", "--a-glass-saturate"} {
		if _, inTheme := overlay[k]; inTheme {
			t.Errorf("[data-theme=dark] redeclares %s; it must live in :root only", k)
		}
		if _, inTheme := system[k]; inTheme {
			t.Errorf("[data-theme=system] redeclares %s; it must live in :root only", k)
		}
		if root[k] == "" {
			t.Errorf(":root must declare %s", k)
		}
	}
}

// glassAlpha returns the A of an "oklch(L C H / A)" declaration.
func glassAlpha(t *testing.T, v string) float64 {
	t.Helper()
	i := strings.IndexByte(v, '/')
	if i < 0 {
		t.Fatalf("glass fill %q has no alpha", v)
	}
	a, err := strconv.ParseFloat(strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(v[i+1:]), ")")), 64)
	if err != nil || a <= 0 || a >= 1 {
		t.Fatalf("glass fill %q: bad alpha %q", v, v[i+1:])
	}
	return a
}

// srgbY is the WCAG sRGB->linear channel transfer function.
func srgbY(s float64) float64 {
	if s <= 0.04045 {
		return s / 12.92
	}
	return math.Pow((s+0.055)/1.055, 2.4)
}

// composite is source-over in gamma-encoded sRGB, as CSS does, then returns
// the WCAG relative luminance of the result. The glass fill and every backdrop
// used here are neutral, so one channel is the whole pixel.
func composite(t *testing.T, fillAlpha float64, fillSRGB, backdropSRGB float64) float64 {
	t.Helper()
	return srgbY(fillAlpha*fillSRGB + (1-fillAlpha)*backdropSRGB)
}

// hexChannel reads the first channel of a #rrggbb fallback as 0..1.
func hexChannel(t *testing.T, hex string) float64 {
	t.Helper()
	if len(hex) != 7 || hex[0] != '#' {
		t.Fatalf("expected a #rrggbb fallback, got %q", hex)
	}
	v, err := strconv.ParseUint(hex[1:3], 16, 32)
	if err != nil {
		t.Fatalf("parse %q: %v", hex, err)
	}
	return float64(v) / 255.0
}

// ratioY contrasts an ink declared in toks against a backdrop of known
// luminance. The ink's Y comes out of oklch.Contrast against pure white
// (Y = 1): ratio = 1.05/(Y+0.05).
func ratioY(t *testing.T, toks map[string]string, ink string, bgY float64) float64 {
	t.Helper()
	white := oklchColor(1, 0, 0)
	r := oklch.Contrast(resolveTokenColor(t, toks, ink), white)
	inkY := 1.05/r - 0.05
	hi, lo := inkY, bgY
	if bgY > inkY {
		hi, lo = bgY, inkY
	}
	return (hi + 0.05) / (lo + 0.05)
}
