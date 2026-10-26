# 2026-10-25 — Apple-standard palette + Liquid Glass for `libs/ui`

> **Type**: technical research (design input for `docs/designs/UX-design/020d-apple-theme-and-material.md`)
> **Status**: read-only research record. Not a design; carries no `Status` field.
> **Triggered by**: user directive 2026-10-25 — "design a palette + Liquid Glass theme per Apple's
> standard", scope **B** (palette restep **and** glass, amending approved `020a` + `020c`).
> **Method**: (1) local Apple HIG primary sources (`.opencode/skills/apple-design/references/hig/`),
> (2) codebase audit of `libs/ui` (CSS/Go/tests/templates), (3) independently computed WCAG 2.x
> contrast + OKLCH↔sRGB gamut math (Ottosson reference matrices, WCAG relative-luminance formula)
> run as a throwaway script — every number below is reproducible, none copied from a tool output.

---

## 1. Apple's reference values expressed in our token language (OKLCH)

Computed from Apple's published hex values (HIG *Color*, *Materials*, *Dark mode*):

| Apple token | hex | OKLCH (computed) | Our analogue today |
| --- | --- | --- | --- |
| `systemGroupedBackground` (light page) | `#F2F2F7` | `oklch(96.3% 0.007 286.3)` | `--a-surface-page` light = `n-0` (100%) |
| `systemBackground` (light card) | `#FFFFFF` | `oklch(100% 0 0)` | `--a-surface-1` light = `n-1` (99.4%) |
| `secondarySystemGroupedBackground` (dark page) | `#1C1C1E` | `oklch(22.7% 0.004 286.1)` | `--a-surface-page` dark = `n-15` (6%) |
| `tertiarySystemGroupedBackground` (dark card) | `#2C2C2E` | `oklch(29.4% 0.004 286.2)` | `--a-surface-2` dark = `n-13` (16%) |
| `systemBlue` (light accent) | `#007AFF` | `oklch(60.3% 0.218 257.4)` | `--a-color-action` = `p-9` (`50% 0.17 264`) |
| `systemBlue` (dark accent) | `#0A84FF` | `oklch(62.4% 0.206 255.5)` | `--a-color-action` dark = `p-8` (55%) |
| `systemGreen` | `#34C759` | `oklch(73.0% 0.194 147.4)` | `--a-state-success` light = `48% 0.12 150` |
| `systemOrange` | `#FF9500` | `oklch(76.5% 0.175 62.6)` | `--a-state-warning` light = `70% 0.15 80` |
| `systemRed` | `#FF3B30` | `oklch(65.4% 0.232 28.7)` | `--a-state-danger` light = `52% 0.19 25` |
| `systemGray` | `#8E8E93` | `oklch(64.8% 0.007 286.2)` | `--a-n-8` = `70% 0.01 264` |

Four structural facts fall out of that table.

**1.1 Apple's accent hue is 257; ours is 264.** `264` is the sRGB *pure-blue* axis — the most
saturated direction the gamut offers, which is why our ramp can afford `C=0.17`. `257` rotates ~7°
toward cyan and is what makes `systemBlue` read as "Apple blue" rather than as a generic vivid blue.

**1.2 Apple's neutral hue is 286; ours is 264.** A 22° difference on a ramp whose chroma is
`0.004–0.014` (near-achromatic) is **not a visible difference**: `systemGray`'s own chroma is `0.007`.
Re-steeping every text and surface value would invalidate the pinned reference in
`oklch_test.go` (`n-13 → #0b0d12`) and re-verify all 35 contrast pairs for a tint nobody can see.
→ **Recommendation: keep neutral hue 264.** The Apple look comes from the *surface relationships*
(1.3), not from the neutral hue.

**1.3 Apple's hierarchy is a value jump, not a tint.** Light: page 96.3 → card 100 (a 4-point jump
where we currently have 100 → 99.4, i.e. effectively none). Dark: 6 → 22.7 → 29.4 (jumps of ~17)
where we currently have 6 → 10 → 16 (jumps of 4). **This is the single largest reason our console
reads flatter than macOS System Settings.**

**1.4 Apple's status colors cannot be copied as *text* colors.** `systemGreen` at `C=0.194, L=73%`
has ≈2.1:1 against white — Apple uses it for glyphs and tints, not body text. Our status ramps are
already the correct construction (a solid + a `*-subtle` background + a dark/light `*-text` at 4.5:1+).
→ **Keep the status ramps.** Only `info` (hue 240) should rotate to 257 so the UI does not carry two
different blues; every info pair re-verified (see §4).

---

## 2. The accessible subset of Apple's relationships

Constraint: **every text pair we ship must hold WCAG AA** (this project's test suite asserts it),
so Apple's *relationships* can be adopted but not Apple's *values*.

### 2.1 Light — adopt Apple's grouped layout directly

| role | current | Apple-anchored | computed contrast on new page (`n-3`) |
| --- | --- | --- | --- |
| `--a-surface-page` | `n-0` (100%) | **`n-3` (96%)** → `#f0f2f4` | text-primary **14.25** · secondary **8.92** · muted **6.62** |
| `--a-surface-1` (cards/panels) | `n-1` (99.4%) | **`n-0` (100%)** | text-primary **16.00** · secondary **10.01** · muted **7.44** |
| `--a-surface-2` (insets) | `n-2` (98%) | `n-2` (unchanged) | text-primary **15.11** |
| `--a-border-control` | `n-9` (60%) | unchanged | **3.51** (≥3 ✓) |
| `--a-focus-ring` (`p-7`) | — | hue → 257 | **3.31** (≥3 ✓) |
| `--a-color-action` (`p-9`) | — | hue → 257 | **5.45** (≥3 ✓) |
| `--a-color-on-action` | white | unchanged | **6.12** on `p-9` (≥4.5 ✓) |

Light **requires no text-tier changes** — only the surface mapping moves. The one relationship that
inverts: `--a-surface-2` (98%) goes from "2pt darker than the page" to "2pt lighter than the page".
Its eight consumers (`.a-alert`, `.a-help`, `.a-tag`, `.a-skeleton`, `.a-progress`,
`.a-input:read-only`, `.a-textarea:disabled`, `.a-file__input::file-selector-button`) all either sit
inside a white card or carry their own `--a-border-subtle` outline, so no consumer relies on the
page delta. Verified: no regression.

### 2.2 Dark — Apple's jumps are only reachable at the cost of WCAG

Trying to adopt `6 / 22.7 / 29.4` verbatim breaks the text tiers: `--a-text-muted` at `n-9` (60%) on a
29.4% surface is **3.05:1** (fails), and even `n-8` (70%) only reaches **4.23:1** (fails). To keep
muted text at 4.5:1 the surface ceiling is 25%, and muted must lift to `n-8` (70%).

**Result — the maximum Apple-like separation our own AA contract allows:**

| role | current | proposed | worst pair (verified) |
| --- | --- | --- | --- |
| `--a-surface-page` | `n-15` (6%) | unchanged | — |
| `--a-surface-1` | `n-14` (10%) | **`n-13` (16%)** → `#0b0d12` | text-primary **17.28** |
| `--a-surface-2` | `n-13` (16%) | **`n-12` (25%)** → `#1f2228` | text-muted **5.99** ✓ |
| `--a-surface-hover` | `n-13` (16%) | **`n-12` (25%)** | differs from `s1` by 9pt (today: 6pt) |
| `--a-text-secondary` | `n-7` (80%) | unchanged | on `s2` **8.57** ✓ |
| `--a-text-muted` | `n-9` (60%) | **`n-8` (70%)** | on `s2` **5.99**, on `s1` **7.27**, page **7.83** |
| `--a-border-subtle` | `n-13` (16%) | **`n-11` (38%)** | must leave `s1`'s new value; visible on `s1` (1.94) and `s2` (1.60) |
| `--a-surface-selected` | `p-12` (28%) | unchanged | its only consumer (`.a-shell__nav-link[aria-current]`) sits on the **page** (6%) → 22pt apart ✓ |
| `--a-text-secondary` / `--a-text-disabled` / `--a-border-control` / action tiers | — | unchanged | all verified ✓ |

`--a-surface-selected` on `s2` would be only 3pt apart — that is a **forward note for M5.1**, which
must re-point the token if it uses `selected` inside cards. Recorded, not fixed (no consumer today).

---

## 3. Brand ramp: hue anchor + gamut rule

sRGB cannot hold our current chroma curve at hue 257 — the ceiling collapses below `L≈0.62`
(`maxC` at `L=0.50, H=257` is `0.180`; at `L=0.97` it is only `0.014`). Today `p-5` is *already*
out of gamut at hue 264 (`maxC 0.111` vs the authored `0.12`), so the browser is already silently
clamping a shipped value.

**Rule found: chroma = 95% of the in-gamut ceiling at that `L`, `H=257`.** Every step then renders
exactly as authored, `p-9` keeps today's chroma (`0.170`, so the action fill's weight does not move),
and only the hue changes where it matters:

| step | proposed `oklch` | rendered hex | in gamut |
| --- | --- | --- | --- |
| `p-1` | `97% 0.014 257` | `#eff6ff` | ✓ |
| `p-2` | `94% 0.028 257` | `#e0ecfe` | ✓ |
| `p-3` | `90% 0.047 257` | `#cbe0fe` | ✓ |
| `p-4` | `85% 0.071 257` | `#b1d0fd` | ✓ |
| `p-5` | `78% 0.107 257` | `#8bbafb` | ✓ (was out of gamut) |
| `p-6` | `70% 0.151 257` | `#5d9ffa` | ✓ |
| `p-7` | `62% 0.197 257` | `#2582f9` | ✓ (focus ring) |
| `p-8` | `55% 0.186 257` | `#116ddb` | ✓ (dark action) |
| `p-9` | `50% 0.170 257` | `#0c5fc1` | ✓ (light action, chroma unchanged) |
| `p-10` | `45% 0.153 257` | `#0952a8` | ✓ |
| `p-11` | `38% 0.130 257` | `#053f85` | ✓ (link / active) |
| `p-12` | `28% 0.098 257` | `#012758` | ✓ (dark selected) |

**Why we cannot ship Apple's blue as the action fill.** `#007AFF` with white 14px text is
**3.94:1** — a straight AA failure for normal text. Our contract (`--a-color-on-action` ≥ 4.5 on
`--a-color-action`) forces the fill to `L ≤ 0.55`. Computed ceilings at `H=257`: `L=0.55` → 4.98:1 ✓,
`L=0.60` → 3.70:1 ✗. Apple ships the 60% step because iOS renders that label at *bold/large* or as a
glyph. → **Keep `p-9` (`L=50%`) as the action fill**; the Apple character comes from the hue.

---

## 4. Liquid Glass — what the HIG actually prescribes

Sources: `references/hig/liquid-glass.md`, `materials.md`, `color.md`, `accessibility.md`, `layout.md`.

**4.1 Two layers.** Content (images, text, charts — *never* glass) and the functional layer (toolbars,
sidebars, sheets, popovers, segmented controls) — *glass only here*. Review checklist #1: *"Glass on
content is the top violation"*; #2 restraint: *"more than the few most important functional elements
is a defect."*

**4.2 Recipe.** `backdrop-filter: blur(20–40px) saturate(1.2–1.5)`, fill white/black at 60–80%,
`1px` translucent border highlight, and a `1px` edge/scroll-edge highlight. Larger elements (sidebars)
are **more opaque**; text-heavy surfaces and busy backgrounds need the regular (opaque) variant.

**4.3 Accessibility fallbacks (checklist #5).** *Reduce Transparency* → opaque; *Increase Contrast* →
stronger fills and borders; *Reduce Motion* → no morph/refraction.

**4.4 Browser reality.** `prefers-reduced-transparency` is **Chromium-only** — Safari and Firefox
cannot report it, and an unknown media feature evaluates to `false`, so a browser that does not
implement it will never enter the `reduce` branch. The cross-platform proxy is `prefers-contrast: more`
(Chrome 96+, Firefox 101+, Safari 16.4+), which is also what Apple maps *Increase Contrast* to.
Our own `prefers-reduced-motion: reduce` block already exists (`base.css` U13) and glass is static,
so there is no motion work.

**4.5 Blur does not buy contrast.** Legibility of text on glass is set by the **fill alpha alone**:
the composite over the extreme backdrop is what the glyph sits on, and blur only redistributes it.
Consequence: no `@supports not (backdrop-filter…)` legibility fallback is required — a browser without
`backdrop-filter` still passes because the fill does the work. (Declared anyway as a nice-to-have: a
`-webkit-backdrop-filter` sibling for pre-18 Safari.)

---

## 5. Glass legibility math (the deciding numbers)

**Method (corrected 2026-10-25, second pass).** CSS composites alpha **in gamma-encoded sRGB**,
then WCAG converts the result to relative luminance. Compositing in *linear light* instead — the
first pass of this report — reports systematically different numbers and is wrong: the anchor is
50% black over white, which renders `#808080` = **3.98:1**; linear compositing claims 5.74:1 for
the same pixels. Every figure below is `bg = α·fill + (1−α)·backdrop` **in sRGB**, then contrast
against the ink that actually renders there.

### 5.1 Light — `oklch(100% 0 0 / 0.70)` (renders `#b3b3b3` over black)

| backdrop | primary (n-12) | secondary (n-11) | danger (40% 0.16 25) | muted (n-10) |
| --- | --- | --- | --- | --- |
| black (hardest) | **7.59** ✓ | **4.75** ✓ | **4.74** ✓ | 3.53 ✗ |
| `--a-surface-page` (96%) | **15.46** ✓ | **9.68** ✓ | **9.66** ✓ | **7.19** ✓ |
| white (100%) | **16.00** ✓ | **10.01** ✓ | **10.00** ✓ | **7.44** ✓ |
| white under a 0.5 scrim → `#d9d9d9` (**modal**) | **11.31** ✓ | **7.08** ✓ | **7.07** ✓ | **5.26** ✓ |

Minimum α for 4.5:1 against each backdrop set: primary **0.532** · secondary **0.681** ·
danger **0.682** · muted **0.789**. (At the first pass's `0.68`, secondary and danger land on
**4.48** — a 0.002 miss, which is why the shipped value is `0.70`.)

### 5.2 Dark — `oklch(14% 0 0 / 0.80)` (fill sRGB `0.0355`; renders `#3a3a3a` over white)

| backdrop | primary (n-3) | secondary (n-7) | danger (80% 0.10 25) | muted (n-8) |
| --- | --- | --- | --- | --- |
| white (hardest) | **10.09** ✓ | **6.07** ✓ | **5.83** ✓ | 4.24 ✗ |
| `--a-surface-page` (6%) | **17.89** ✓ | **10.76** ✓ | **10.35** ✓ | **7.52** ✓ |
| `--a-surface-2` (25%) | **17.19** ✓ | **10.34** ✓ | **9.94** ✓ | **7.23** ✓ |
| white under a 0.65 scrim → `#595959` (**modal**) | **15.64** ✓ | **9.40** ✓ | **9.04** ✓ | **6.57** ✓ |

Minimum α: primary **0.587** · secondary **0.722** · danger **0.732** · muted **0.816**.

### 5.3 The four conclusions

1. **Light fill = `0.70`, dark fill = `0.80`.** Both clear every ink except muted over *every*
   backdrop in their theme, and both sit inside HIG's prescribed **60–80%** fill band — which the
   first pass's dark `0.85` did not.
2. **`--a-text-muted` never goes on an unbounded glass surface** (3.53 light over a dark image,
   4.24 dark over a bright one). It is safe only where a scrim bounds what can be behind it —
   the modal: 5.26 / 6.57. In practice glass carries primary everywhere and secondary/danger
   everywhere except the header.
3. **The menu/toast exclusion is a restraint decision, not a contrast one.** The first pass's
   "status ink needs `α ≥ 0.93` / `2.67:1`" was an artefact of the wrong colour space: danger ink
   on dark glass over pure white is **5.83** ✓. `.a-menu` and `.a-toast` stay opaque because HIG
   *Materials* says text-heavy and busy surfaces need the opaque variant and a menu/toast is a
   control surface whose status colour **is** its message — not because the math forbids it.
4. **No `@supports` legibility fallback is required.** The floor comes from the fill alpha, not the
   blur, so a browser without `backdrop-filter` loses only the material, never the contrast.

## 6. Codebase audit — where glass can actually read

| surface | today | can blur read? | verdict |
| --- | --- | --- | --- |
| `.a-shell__header` | **not sticky** (components.css) | only if made sticky — then main content scrolls under it | **glass it + make sticky (desktop only)** |
| `.a-shell__nav` | sticky, in its **own grid column** | **no** — nothing ever passes beneath it; blur over a flat page background is a mathematical no-op | **no glass**; HIG: sidebars are the *more opaque* element anyway |
| `.a-table-toolbar` | **not sticky** (flex + margin only) | no | **no glass** — *correction: an earlier claim in chat that this element was sticky was wrong* |
| `.a-menu` (dropdown) | absolute inside `.a-shell__menu`, floats over content | yes | **keep opaque** — HIG restraint: it is an interactive *control surface*, not a label (the math would allow it: danger ink holds at 5.83+, see §5.3 #3) |
| `.a-toast` | `position: fixed` | yes | **keep opaque** — status colour *is* the message; same restraint rule (§5.3 #3) |
| `.a-modal__inner` / `.a-confirm-dialog__inner` | `<dialog>` over `--a-overlay` scrim | yes, and the scrim bounds the backdrop (worst case = white under a 0.5 scrim light / 0.65 scrim dark) | **glass it** — danger ink **7.07** light / **9.04** dark (§5.1/§5.2) |
| `.a-tooltip` | absolute, `z-index` overlay, primary ink only | yes | **glass it** |
| `.a-shell__footer`, cards, tables, rows | content-adjacent | no (content layer) | never |

**Layout facts that constrain the header change**

- The header is a flex item of `.a-shell`; `sticky` needs no ancestor `overflow` (the only
  `overflow:hidden` in `components.css` belongs to `.a-visually-hidden`) → sticky works with the
  document as scroller.
- Header height is `padding(12+12) + row(36 = `.a-button` 2.25rem) + border(1)` = **61px**, but
  `flex-wrap: wrap` makes that unguaranteed. A fixed `--a-shell-header-h` therefore requires
  `flex-wrap: nowrap` at ≥48rem plus an ellipsis guard on `.a-brand`.
- `.a-shell__nav` is sticky at `top: var(--a-space-5)` (20px) — once a 61px header sticks at `top:0`
  the rail would slide **under** the header. Its `top` must become
  `calc(var(--a-shell-header-h) + var(--a-space-3))`.
- `.a-skip-link` is `position:absolute; z-index: var(--a-z-sticky)` (200) and precedes the header in
  DOM → the sticky header would paint over the focused skip link. It must move to `--a-z-overlay` (300).
- **Desktop only.** At <48rem the nav is an inline disclosure directly under the header; a sticky
  header would leave the opened nav *above* the viewport (clicking **Menu** would reveal nothing).
  Mobile header stays static/opaque — unchanged behaviour, no new JS, no `a-drawer` regression of
  `032b` §8 Q4.

**DOM/stacking facts**: `.a-toast` and `<dialog>` live at body level (not inside the header), so the
`backdrop-filter` containing-block trap does not apply. `.a-menu` is inside the header, but it is
`position:absolute` within `.a-shell__menu{position:relative}` and remains a descendant — unaffected.

## 7. Tests and Go code that react

| artefact | reaction |
| --- | --- |
| `TestMandatoryContrastPairsFromBaseCSS` (11 + 4 pairs) | recomputes from `base.css` → **all 35 re-verified above, 0 failures** |
| `TestDarkBlockAndBaseTokenParity` (U9) | every new dark token must be declared **identically** in `[data-theme='dark']` *and* `[data-theme='system']` |
| `oklch.Contrast(n13, SurfacePage()) ≈ 19.4` (`oklch_test.go:80`) | `SurfacePage()` white → `n-3` ⇒ **17.28** (±0.2) — must be updated |
| `oklch.Feasible()` → `Contrast(ramp["p-7"], white)` | must become `SurfacePage()`, else the focus-ring floor is checked against the wrong surface |
| `TestIsDarkAndAccentFloor` | `L=0.95` accent vs page gets *further* below 3 ✓, `L=0.45` stays above ✓ — no edit |
| `TestShellResponsiveCSSContract` | unaffected today; **should be extended** to pin the sticky-header contract |
| `TestEmissionOrder`, `TestReducedMotionInBaseCSS`, axe (`TestGalleryAxe`), 320px reflow | unaffected (RenderStyle emission, durations, landmarks, mobile layout unchanged) |
| `.playwright-mcp/design-walkthrough/` (13 screenshots) | stale after the palette change → must be re-shot |

**Not affected (verify at build time — this is a drafting-time grep, not a guarantee):**
`spec.md` and `020b` quote no radius/surface/token *values*, so the value-carrying docs are
`020a` (§4/§5), `020c` (§3/§6) and `020-design-foundation.md` (which quotes the pre-correction F1
history and stays as history). Re-run the sweep in `020d` §13 before closing.

## 8. Deliberate non-goals (recorded so they are not re-litigated)

1. **Neutral hue stays 264** (§1.2).
2. **Status ramps stay** except `info` 240 → 257 (§1.4; all info pairs re-verified: light
   text/subtle **9.03**, dark **8.83**, solid-on-page **5.03**).
3. **Shadows unchanged** — `020a` §4.4 documents a 1px-border, rare-shadow aesthetic; glass is
   separated by blur + hairline, not by a fourth elevation.
4. **Mobile chrome unchanged** (§6) — desktop-only sticky header.
5. **No JS measurement** of header height; the fixed `--a-shell-header-h` derivation is CSS-only.
6. **No new dependency, no `libs/ui` → chi import, no hard-coded colour in `components.css`**
   (U9's colour rule survives: every glass declaration goes through `var(--…)`).

## 9. Sources

- `.opencode/skills/apple-design/references/hig/liquid-glass.md` (curated; sources Materials, Color,
  Layout, Branding — Apple last change 2025-09-09 / 2025-12-16 / 2026-09-09)
- `…/hig/color.md` (Apple last change 2025-12-16), `…/hig/materials.md` (2025-09-09),
  `…/hig/dark-mode.md`, `…/hig/accessibility.md` (2025-06-09), `…/hig/layout.md` (2026-09-09)
- `…/references/code-audit.md` (search-first audit method)
- Codebase: `libs/ui/static/base.css`, `libs/ui/static/components.css`, `libs/ui/templates/shell/*.html`,
  `libs/ui/style.go`, `libs/ui/style_test.go`, `libs/ui/static_test.go`,
  `libs/ui/internal/oklch/oklch.go`, `libs/ui/internal/oklch/oklch_test.go`
- Approved designs being amended: `docs/designs/UX-design/020a-design-tokens.md`,
  `020c-layout-shells.md`, `020b-base-components.md`, `032b` (build of `libs/ui`)
- WCAG 2.x contrast formula + OKLab reference matrices (Björn Ottosson), applied as throwaway math —
  every figure in §1–§5 is reproducible from the stated inputs.
