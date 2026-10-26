package ui

import (
	"fmt"
	"html/template"
	"math"
	"strings"

	"github.com/VinodAtwal/Asmita/libs/ui/internal/oklch"
)

// StyleOpts: what the caller is permitted to render — the 020a §8.5 struct,
// field-for-field (explicit, not inferred — F11).
type StyleOpts struct {
	Dark           bool   // resolved color_mode for this response (Mode==ModeDark → D9 block)
	AllowCustomCSS bool   // ALWAYS false in S1b (D8); true pre-M5.1 is refused fail-closed
	WrapperClass   string // "a-t-<hash>" — M5.1's sanitizer scope prefix; ignored in S1b
}

// RenderStyle emits the nonce'd per-page <style> element in the 020a §8.5 order:
//
//  1. ":root{…}" token overrides: --a-p-1..--a-p-12 (D19 — the hex fallback
//     line first, the oklch(L% C H) line inside @supports (color: oklch(0% 0 0))),
//     --a-color-on-action, the --a-color-accent/--a-focus-ring re-point when
//     Accent is set, and the --a-font-sans re-point when FontFamily is set —
//     only for keys the tenant actually set;
//  2. "[data-theme=\"dark\"]{…}" re-emit when opts.Dark (D9);
//  3. custom CSS only when opts.AllowCustomCSS — which S1b refuses fail-closed
//     (D8: the §9 sanitizer + .a-t-<hash> scoping are M5.1's);
//  4. nothing at all when branding is empty (U1: no <style> element).
//
// The <style> carries nonce="<nonce>" (CSP style-src 'nonce-…'). A
// derivation/validation failure returns an error → Render fails with no
// half-styled HTML reaching the client (E13/U14).
func (b Branding) RenderStyle(nonce string, opts StyleOpts) (template.HTML, error) {
	if opts.AllowCustomCSS {
		return "", fmt.Errorf("ui: custom css emission is deferred to M5.1 (032b D8)")
	}

	var hex, plain, oklchLines []string

	if b.Primary != (oklch.Color{}) {
		if err := assertRenderable(b.Primary, "primary"); err != nil {
			return "", err
		}
		if !b.Primary.Feasible() {
			return "", fmt.Errorf("ui: primary colour fails the 020a §5.1 contrast pairs")
		}
		ramp := b.Primary.Derive()
		for i := 1; i <= 12; i++ {
			c := ramp[fmt.Sprintf("p-%d", i)]
			hex = append(hex, fmt.Sprintf("--a-p-%d: %s;", i, c.Hex()))
			oklchLines = append(oklchLines, fmt.Sprintf("--a-p-%d: %s;", i, c.String()))
		}
		// on-action keys on the PRIMARY's own lightness (020a §8.4 point 2).
		onAction := "var(--a-n-13)"
		if b.Primary.IsDark() {
			onAction = "var(--a-n-0)"
		}
		plain = append(plain, "--a-color-on-action: "+onAction+";")
	}

	if b.Accent != nil {
		c := *b.Accent
		if err := assertRenderable(c, "accent"); err != nil {
			return "", err
		}
		if oklch.Contrast(c, oklch.SurfacePage()) < 3.0 {
			return "", fmt.Errorf("ui: accent colour fails the >= 3:1 focus-ring pair")
		}
		hex = append(hex,
			"--a-color-accent: "+c.Hex()+";",
			"--a-focus-ring: "+c.Hex()+";")
		oklchLines = append(oklchLines,
			"--a-color-accent: "+c.String()+";",
			"--a-focus-ring: "+c.String()+";")
	}

	if b.FontFamily != "" {
		plain = append(plain, "--a-font-sans: "+b.FontFamily+", var(--a-font-fallback);")
	}

	if len(hex)+len(plain)+len(oklchLines) == 0 {
		return "", nil // step 4: no overrides → the built-in default theme applies
	}

	rootDecls := append(append([]string{}, hex...), plain...)

	var sb strings.Builder
	sb.WriteString(`<style nonce="`)
	sb.WriteString(nonce)
	sb.WriteString("\">\n")

	writeBlock(&sb, ":root", rootDecls)
	if opts.Dark {
		writeBlock(&sb, `[data-theme="dark"]`, rootDecls)
	}
	if len(oklchLines) > 0 {
		sb.WriteString("@supports (color: oklch(0% 0 0)) {\n")
		writeIndentedBlock(&sb, ":root", oklchLines)
		if opts.Dark {
			writeIndentedBlock(&sb, `[data-theme="dark"]`, oklchLines)
		}
		sb.WriteString("}\n")
	}

	sb.WriteString("</style>")
	return template.HTML(sb.String()), nil
}

// BrandStyle is the shell-facing helper (D10): {{.BrandStyle}} in <head>.
// The custom-CSS guard is unconditional — S1b never renders tenant CSS (D8).
func (p Page) BrandStyle() (template.HTML, error) {
	return p.Branding.RenderStyle(p.Nonce, StyleOpts{Dark: p.Branding.Mode == ModeDark})
}

// assertRenderable re-checks the value ranges at render time (020a §8.4 point 4
// — RenderStyle asserts the derived values; a forced bad internal value errors
// rather than emitting broken CSS, U14).
func assertRenderable(c oklch.Color, name string) error {
	if math.IsNaN(c.L) || math.IsInf(c.L, 0) || c.L < 0 || c.L > 1 {
		return fmt.Errorf("ui: %s colour lightness out of range", name)
	}
	if math.IsNaN(c.C) || math.IsInf(c.C, 0) || c.C < 0 {
		return fmt.Errorf("ui: %s colour chroma out of range", name)
	}
	if math.IsNaN(c.H) || math.IsInf(c.H, 0) || c.H < 0 || c.H >= 360 {
		return fmt.Errorf("ui: %s colour hue out of range", name)
	}
	return nil
}

func writeBlock(sb *strings.Builder, selector string, decls []string) {
	sb.WriteString(selector)
	sb.WriteString(" {\n")
	for _, d := range decls {
		sb.WriteString("\t")
		sb.WriteString(d)
		sb.WriteString("\n")
	}
	sb.WriteString("}\n")
}

func writeIndentedBlock(sb *strings.Builder, selector string, decls []string) {
	sb.WriteString("\t")
	sb.WriteString(selector)
	sb.WriteString(" {\n")
	for _, d := range decls {
		sb.WriteString("\t\t")
		sb.WriteString(d)
		sb.WriteString("\n")
	}
	sb.WriteString("\t}\n")
}
