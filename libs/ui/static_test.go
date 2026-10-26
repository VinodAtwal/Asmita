package ui

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// U24 — the ui.js Trusted-Types/TT-safe static scan (S6 CSP). The rule is
// about shipped CODE, so block and whole-line comments are stripped first;
// the literals may appear in prose explaining the rule, never in code.
func TestUINJSSafeForTrustedTypes(t *testing.T) {
	raw, err := os.ReadFile("static/ui.js")
	if err != nil {
		t.Fatalf("read ui.js: %v", err)
	}
	code := stripJSComments(string(raw))

	banned := []struct {
		what string
		re   *regexp.Regexp
	}{
		{"innerHTML assignment", regexp.MustCompile(`\.innerHTML`)},
		{"eval call", regexp.MustCompile(`\beval\s*\(`)},
		{"new Function", regexp.MustCompile(`new\s+Function\s*\(`)},
		{"document.write", regexp.MustCompile(`document\.write\s*\(`)},
		{"string passed to a timer", regexp.MustCompile("setTimeout\\s*\\(\\s*['\"`]")},
		{"string passed to setInterval", regexp.MustCompile("setInterval\\s*\\(\\s*['\"`]")},
		{"script src injection", regexp.MustCompile(`\.src\s*=`)},
		{"inline event handler attribute", regexp.MustCompile(`\son[a-z]+\s*=`)},
	}
	for _, b := range banned {
		if loc := b.re.FindStringIndex(code); loc != nil {
			t.Errorf("ui.js violates the TT-safe rule (%s) near: %s",
				b.what, snippet(code, loc[0]))
		}
	}

	// The whole file must be one deferred, dependency-free IIFE with no
	// inline <script> anywhere in the template tree.
	if !strings.Contains(code, "'use strict'") {
		t.Error("ui.js should run in strict mode")
	}
}

// U24 (companion) — no inline <script> body in any template: the CSP forbids
// it, so htmx/ui.js are the only behaviour carriers.
func TestNoInlineScriptInTemplates(t *testing.T) {
	err := filepath.Walk("templates", func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return err
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		// An inline script is <script ...>…</script> with anything but a
		// nonce/src attribute set. Every <script> in our tree carries src=.
		for _, m := range regexp.MustCompile(`(?is)<script\b([^>]*)>(.*?)</script>`).FindAllStringSubmatch(string(raw), -1) {
			attrs, body := m[1], m[2]
			if strings.Contains(attrs, "src=") {
				continue
			}
			if strings.TrimSpace(body) != "" {
				t.Errorf("%s: inline <script> body is forbidden by the CSP: %s", path, snippet(m[0], 0))
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk templates: %v", err)
	}
}

// U23 — module boundary: libs/ui depends on nothing outside stdlib + libs/*.
// (The production code must not reach into any modules/* package; the in-repo
// boundary test in scripts/ covers the whole graph, this is the unit-level
// guard for this lib.)
func TestLibsUIImportBoundary(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go toolchain not on PATH")
	}

	cmd := exec.Command("go", "list", "-deps", "-f", "{{if not .Standard}}{{.ImportPath}}{{end}}", ".")
	cmd.Dir = "."
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go list -deps: %v\n%s", err, out)
	}

	const modPrefix = "github.com/VinodAtwal/Asmita/"
	for _, pkg := range strings.Fields(string(out)) {
		if !strings.HasPrefix(pkg, modPrefix) {
			t.Errorf("libs/ui must not import a third-party module: %s", pkg)
			continue
		}
		rest := strings.TrimPrefix(pkg, modPrefix)
		if !strings.HasPrefix(rest, "libs/") {
			t.Errorf("libs/ui reached outside libs/: %s", rest)
		}
	}

	// Explicitly: no modules/* at all, no chi (I1 — the lib is router-agnostic).
	joined := string(out)
	for _, bad := range []string{"/modules/", "go-chi/chi"} {
		if strings.Contains(joined, bad) {
			t.Errorf("libs/ui must not depend on %q", bad)
		}
	}
}

// --- helpers -------------------------------------------------------------

// stripJSComments removes /* … */ blocks and whole-line // comments so the
// U24 scan tests code rather than the prose that describes the rule.
func stripJSComments(s string) string {
	block := regexp.MustCompile(`(?s)/\*.*?\*/`)
	s = block.ReplaceAllString(s, "")
	var lines []string
	for _, line := range strings.Split(s, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "//") {
			continue
		}
		lines = append(lines, line)
	}
	return strings.Join(lines, "\n")
}

func snippet(s string, at int) string {
	const window = 90
	start := at - 40
	if start < 0 {
		start = 0
	}
	end := at + window
	if end > len(s) {
		end = len(s)
	}
	return strings.Join(strings.Fields(s[start:end]), " ")
}

// Companion to TestNoInlineScriptInTemplates: 020a §8.4 forbids inline
// style="…" attributes anywhere — the nonce-only style-src would block them,
// so a component carrying one renders broken and logs a CSP violation on every
// load. Dynamic widths go through a state class (Progress.PercentClass).
func TestNoInlineStyleAttributesInTemplates(t *testing.T) {
	attrRE := regexp.MustCompile(`(?i)\sstyle\s*=`)
	err := filepath.Walk("templates", func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return err
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for _, line := range strings.Split(string(raw), "\n") {
			if loc := attrRE.FindStringIndex(line); loc != nil {
				t.Errorf("%s: inline style attribute is forbidden by the CSP (020a §8.4): %s",
					path, strings.TrimSpace(line))
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk templates: %v", err)
	}
}

// Responsive + sizing contract (020c §6, 019 §5.3 — WCAG 1.4.10 Reflow).
// Every invariant here was proved broken by the S1b live Playwright pass:
// the shells had no breakpoint at all (content column = 0px at 375px), the
// empty help slot held a 345px hollow column, .a-progress collapsed to 0px
// wide inside a flex row, and .a-table-wrap pushed the whole page sideways.
func TestShellResponsiveCSSContract(t *testing.T) {
	raw, err := os.ReadFile("static/components.css")
	if err != nil {
		t.Fatalf("read components.css: %v", err)
	}
	css := string(raw)

	for _, want := range []string{
		"@media (min-width: 48rem)",
		"@media (max-width: 47.999rem)",
		".a-shell__rail:not(:empty)",
		".a-shell__help:not(:empty)",
		// console: the third track is `auto`, so an empty help/rail slot
		// collapses instead of consuming the leftover width.
		"grid-template-columns: minmax(12rem, 14rem) minmax(0, 48rem) auto;",
	} {
		if !strings.Contains(css, want) {
			t.Errorf("components.css missing %q (020c §6 / 019 §5.3)", want)
		}
	}

	// The two-column sidebar track must only exist at >=48rem: below it the
	// shell is single column, which is what makes a phone layout reflow.
	base := cssBlock(css, ".a-shell__body {")
	if !strings.Contains(base, "grid-template-columns: minmax(0, 1fr);") {
		t.Error(".a-shell__body must be single-column at the mobile base")
	}

	blocks := map[string]string{
		".a-progress {":                   "width: 100%",
		".a-table-wrap {":                 "min-width: 0",
		".a-file__input {":                "min-height: 2.25rem",
		".a-shell .a-shell__nav-toggle {": "display: none",
		// the auth column is a flex item: without min-width:0 its automatic
		// minimum is min-content and a nowrap table drags it past 320px.
		".a-shell__auth-col {": "min-width: 0",
	}
	for selector, need := range blocks {
		block := cssBlock(css, selector)
		if block == "" {
			t.Errorf("components.css has no %s rule", selector)
			continue
		}
		if !strings.Contains(block, need) {
			t.Errorf("%s must contain %q, got: %s", selector, need, strings.Join(strings.Fields(block), " "))
		}
	}

	media := cssBlockDepth(css, "@media (min-width: 48rem)")
	if media == "" {
		t.Fatal("components.css has no @media (min-width: 48rem) block")
	}
	header := ruleIn(media, ".a-shell__header")
	if header == "" {
		t.Fatal("no .a-shell__header rule inside the >=48rem block")
	}
	for _, want := range []string{
		"position: sticky",
		"top: 0",
		"flex-wrap: nowrap",
		"min-block-size: var(--a-shell-header-h)",
		"backdrop-filter: blur(var(--a-glass-blur))",
		"background: var(--a-glass-fill)",
		"border-bottom: var(--a-border-w) solid var(--a-border-subtle)",
	} {
		if !strings.Contains(header, want) {
			t.Errorf(">=48rem .a-shell__header must contain %q, got: %s",
				want, strings.Join(strings.Fields(header), " "))
		}
	}
	if !strings.Contains(ruleIn(media, ".a-brand__name"), "text-overflow: ellipsis") {
		t.Error(">=48rem .a-brand__name must ellipsize")
	}
	if !strings.Contains(ruleIn(media, ".a-brand {"), "min-width: 0") {
		t.Error(">=48rem .a-brand must allow the shrink (min-width: 0)")
	}
	nav := ruleIn(media, ".a-shell__nav")
	if nav == "" {
		t.Fatal("no .a-shell__nav rule inside the >=48rem block")
	}
	if !strings.Contains(nav, "calc(var(--a-shell-header-h)") {
		t.Errorf(".a-shell__nav must park below the stuck header, got: %s",
			strings.Join(strings.Fields(nav), " "))
	}

	skip := cssBlockDepth(css, ".a-skip-link {")
	if skip == "" {
		t.Fatal("components.css has no .a-skip-link rule")
	}
	if !strings.Contains(skip, "z-index: var(--a-z-overlay)") {
		t.Errorf(".a-skip-link must sit above the sticky header, got: %s",
			strings.Join(strings.Fields(skip), " "))
	}
	for _, want := range []string{
		"@media (prefers-reduced-transparency: reduce)",
		"@media (prefers-contrast: more)",
	} {
		if !strings.Contains(css, want) {
			t.Errorf("components.css missing the accessibility guard %q", want)
		}
	}
}

// cssBlock returns the first `selector { … }` block, or "" when absent.
func cssBlock(css, selector string) string {
	i := strings.Index(css, selector)
	if i < 0 {
		return ""
	}
	end := strings.Index(css[i:], "}")
	if end < 0 {
		return ""
	}
	return css[i : i+end+1]
}

// cssBlockDepth returns the whole `selector { … }` block, brace-balanced, so a
// nested at-rule cannot truncate it. "" when absent. cssBlock above stops at
// the FIRST `}`, which is correct for a flat rule but truncates
// `@media (min-width: 48rem) { … }` at the end of its first nested rule — so
// .a-shell__nav / .a-shell__header are unreachable through it (020d §6.3).
func cssBlockDepth(css, selector string) string {
	i := strings.Index(css, selector)
	if i < 0 {
		return ""
	}
	open := strings.Index(css[i:], "{")
	if open < 0 {
		return ""
	}
	depth := 0
	for j := i + open; j < len(css); j++ {
		switch css[j] {
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return css[i : j+1]
			}
		}
	}
	return ""
}

// ruleIn returns the FIRST `selector { … }` rule inside `scope`,
// brace-balanced. Scoping matters: `.a-shell__header` exists both at top level
// (components.css:29) and inside the >=48rem block, so callers scope it with
// cssBlockDepth first (020d §6.3).
func ruleIn(scope, selector string) string { return cssBlockDepth(scope, selector) }

// countBackdropBlur counts STANDARD `backdrop-filter: blur(` declarations only:
// each has a `-webkit-` prefixed twin sharing that substring, so a naive
// strings.Count reports 6 (3 + 3 prefixed) once 020d §5 lands.
func countBackdropBlur(css string) int {
	n := 0
	for i := 0; ; {
		j := strings.Index(css[i:], "backdrop-filter: blur(")
		if j < 0 {
			return n
		}
		i += j
		if i == 0 || css[i-1] != '-' { // skip "-webkit-backdrop-filter"
			n++
		}
		i += len("backdrop-filter: blur(")
	}
}

// T12 (020d §5.1) — the danger edge must still win on the destructive
// confirm: the `.a-confirm-dialog--danger …` rule has to come AFTER the shared
// glass block it overrides (higher specificity does the rest).
func TestConfirmDialogDangerBorderSurvives(t *testing.T) {
	raw, err := os.ReadFile("static/components.css")
	if err != nil {
		t.Fatalf("read components.css: %v", err)
	}
	css := string(raw)

	shared := strings.Index(css, ".a-modal__inner,")
	if shared < 0 {
		t.Fatal("components.css has no shared .a-modal__inner / .a-confirm-dialog__inner block")
	}
	danger := strings.Index(css, ".a-confirm-dialog--danger .a-confirm-dialog__inner {")
	if danger < 0 {
		t.Fatal("components.css has no .a-confirm-dialog--danger rule")
	}
	if danger < shared {
		t.Errorf("danger rule (index %d) precedes the shared glass block (index %d): "+
			"the danger border would be painted over by the glass border", danger, shared)
	}
	if got := cssBlockDepth(css, ".a-confirm-dialog--danger .a-confirm-dialog__inner {"); !strings.Contains(got, "border-color: var(--a-state-danger)") {
		t.Errorf("danger rule must set border-color: var(--a-state-danger), got: %s", strings.Join(strings.Fields(got), " "))
	}
}

// T17 (020d §5.3/§10.1 ink policy) — exactly three glass surfaces, and the
// unbounded ones carry no muted/status ink.
func TestGlassedSelectorSet(t *testing.T) {
	raw, err := os.ReadFile("static/components.css")
	if err != nil {
		t.Fatalf("read components.css: %v", err)
	}
	css := string(raw)

	if n := countBackdropBlur(css); n != 3 {
		t.Errorf("components.css has %d standard backdrop-filter: blur( declarations, want exactly 3 "+
			"(header, modal/confirm, tooltip)", n)
	}

	media := cssBlockDepth(css, "@media (min-width: 48rem)")
	blocks := []struct{ name, sel, scope string }{
		{"header", ".a-shell__header", media},
		{"modal/confirm", ".a-modal__inner,", css},
		{"tooltip", ".a-tooltip {", css},
	}
	prev := -1
	owned := map[string]string{}
	for _, b := range blocks {
		rule := ruleIn(b.scope, b.sel)
		if rule == "" {
			t.Errorf("no %s rule found", b.name)
			continue
		}
		if n := countBackdropBlur(rule); n != 1 {
			t.Errorf("%s rule owns %d standard backdrop-filter declarations, want 1", b.name, n)
		}
		owned[b.name] = rule
		at := strings.Index(css, rule)
		if at <= prev {
			t.Errorf("%s rule (index %d) is out of document order after the previous glassed rule (index %d)",
				b.name, at, prev)
		}
		prev = at
	}

	// Opaque control surfaces stay opaque (020d §3 O7 — HIG restraint, not a
	// contrast failure): menu, toast, nav rail and main carry no glass.
	for _, sel := range []string{".a-menu {", ".a-toast {", ".a-shell__nav {", ".a-shell__main {"} {
		rule := cssBlockDepth(css, sel)
		if rule == "" {
			t.Errorf("components.css has no %s rule", sel)
			continue
		}
		if strings.Contains(rule, "backdrop-filter") {
			t.Errorf("%s must stay opaque — found backdrop-filter", sel)
		}
	}

	// Ink policy: the unbounded glass (tooltip, header) never carries muted or
	// status ink; the tooltip's only colour declaration is text-primary.
	if r, ok := owned["tooltip"]; ok {
		colors := regexp.MustCompile(`(?m)^\s*color:`).FindAllString(r, -1)
		if len(colors) != 1 {
			t.Errorf("tooltip must declare exactly one `color:`, got %d", len(colors))
		} else if !strings.Contains(r, "color: var(--a-text-primary)") {
			t.Errorf("tooltip ink must be var(--a-text-primary), got: %s",
				strings.Join(strings.Fields(r), " "))
		}
	}
	for _, name := range []string{"tooltip", "header"} {
		r, ok := owned[name]
		if !ok {
			continue
		}
		if strings.Contains(r, "--a-text-muted") {
			t.Errorf("%s glass must never carry --a-text-muted (fails on an unbounded backdrop)", name)
		}
		if strings.Contains(r, "--a-state-") {
			t.Errorf("%s glass must never carry a --a-state-* ink", name)
		}
	}
}
