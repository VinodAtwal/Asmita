# 020d — Apple-standard palette + Liquid Glass material (`libs/ui`)

| | |
| --- | --- |
| **Status** | `APPROVED` — by user in chat 2026-10-26, after 3 grill rounds + Q1–Q10 answered |
| **Part** | UX — Product & UX design (amends the approved `020` design set) |
| **Parent docs** | `020a-design-tokens.md` (§4/§5 token values) · `020c-layout-shells.md` (§3/§6 shell layout) |
| **Trigger** | user directive 2026-10-25 — "design a palette + Liquid Glass theme per Apple's standard"; **scope B** confirmed (surface restep **and** glass) |
| **Research** | `docs/research/2026-10-25-technical-apple-theme-liquid-glass.md` (dated; §5 corrected in this change — **§8 Q10**) |
| **Companion** | `020d-apple-theme-and-material.html` (same dir; markdown is the source of truth) |
| **Builds in** | `libs/ui` (static CSS + `internal/oklch`); **no** new module, schema, event or dependency |
| **Consumers** | every page rendered through `libs/ui` shells — auth flows (M2.5), self-service, console (M5.1), operator console (M5.5) |

---

## §0 Why

### Problem statement

`libs/ui` ships a correct, AA-verified token system whose *visual relationships* do not read as a
premium platform. Three concrete defects, each measured against Apple's published values
(HIG *Color*, *Dark mode*, *Materials*, *Liquid Glass*):

1. **The light theme is flat.** `--a-surface-page` is `n-0` (100% white) and `--a-surface-1` is
   `n-1` (99.4%) — a 0.6-point delta that renders as "one flat white sheet". Apple's grouped layout
   is `#F2F2F7` page (96.3%) against `#FFFFFF` cards (100%) — a **4-point** jump that is the entire
   reason macOS System Settings and every iOS grouped list read as depth.
2. **The dark theme is flat, too.** Our ladder is 6% → 10% → 16% (jumps of 4). Apple's grouped dark
   is `#000000` → `#1C1C1E` → `#2C2C2E` (jumps of ~17).
   `--a-surface-1` (10%) and `--a-surface-2`/`--a-surface-hover` (16%) are separated by 6 points,
   so a hover highlight and a card surface are nearly the same value.
3. **The accent hue is off-anchor and two of our values cannot legally ship.** Our brand ramp is
   hue `264` (the sRGB pure-blue axis); Apple's `systemBlue` is `oklch(60.3% 0.218 257.4)` — hue
   **257**. Worse, the current ramp is authored with chroma the sRGB gamut cannot hold at hue 264
   (`p-5` = `0.12` against a ceiling of `0.111`), so the browser is already silently clamping a
   shipped value. There is **no** material/blur layer anywhere: no `backdrop-filter`, no
   `prefers-contrast`, no `prefers-reduced-transparency` in the repo.

### Value

- **Product (visual) capability**: delivers the "Apple-standard" look the user asked for without
  touching a single contract, template, event or Go API — only values and a small number of rules.
- **Depth without new machinery**: the restep is **six** `var()` re-points in light (three surfaces +
  three `info` re-hues) and **eight** in dark (three surfaces + two ripple fixes + three `info`
  re-hues); glass is two-token material on
  three already-floating elements. Nothing structural changes,
  so every approved design that *consumes* the tokens keeps working (`020b`, `028`/`spec.md`, `023*`,
  `026*`, `031`, `032b` all reference tokens by name, never by value — grep-verified).
- **The layout change is what makes material possible at all.** The header is *not sticky* today, so
  nothing ever scrolls beneath it and `backdrop-filter` would have nothing to blur. Making it sticky
  at ≥48rem is the one structural amendment; it also fixes a genuine product gap (the brand/chrome
  disappears on scroll in a long console table).

### Criticality & priority

- **Blast radius if wrong**: visual only — but *wide*. Every page uses these tokens, so a bad pair
  ships an AA failure platform-wide. Mitigation: `TestMandatoryContrastPairsFromBaseCSS` recomputes
  all 15 pairs × 2 themes = **30 assertions** from `base.css` on every `make check`, and this design
  pre-verifies all 30 (§10 T1)
  *before* a line of CSS changes.
- **Blast radius if absent**: none functionally — the system is AA-clean today. This is a
  **quality-of-experience** amendment, not a correctness gap.
- **Priority**: user-directed (2026-10-25), placed *before* the remaining M2.4/M2.5 slices so the
  login/registration pages (`032c`–`032e`) are built on final tokens rather than re-themed after.
  It blocks nothing; it is blocked by nothing.
- **MILESTONES linkage** (row restated in full): **`UX.1`** · *Depends* `UX.0` · *Done when*
  "token spec + component inventory in `docs/designs/UX-design/`; matches small-libs/self-host
  aesthetic" · Status `[x]`. This design **amends** that row's artefact (the token spec grows to
  `020a` + `020d`); it does not reopen the row and adds no new row — recorded in §8 Q4 for the
  user to confirm or override. `UX.1`'s *Depends* (`UX.0`, `[x]`) is satisfied.

---

## §1 Scope

**In scope (this document, one change):**

1. `libs/ui/static/base.css` — surface ladder (light + dark), brand ramp hue/chroma, `info` hue,
   radii, new material tokens, new `--a-shell-header-h`.
2. `libs/ui/static/components.css` — glass on three elements, sticky header at ≥48rem, nav `top`,
   skip-link z-index, brand ellipsis guard, `prefers-reduced-transparency` + `prefers-contrast`
   fallback blocks.
3. `libs/ui/internal/oklch/oklch.go` + `oklch_test.go` — two function bodies and one expected value.
4. `libs/ui` tests — one value update, three new tests (`TestConfirmDialogDangerBorderSurvives`,
   `TestGlassMaterialContract`, `TestGlassedSelectorSet`).
5. Docs: this file + its HTML sibling; same-change amendments to `020a` and `020c` (md **and**
   their HTML siblings); re-shoot the 13 walkthrough screenshots.

**Out of scope (explicit, with reasons):**

| Not doing | Why |
| --- | --- |
| Neutral hue 264 → 286 | Apple's `systemGray` chroma is `0.007`; a 22° rotation of a near-achromatic ramp is imperceptible and re-verifies all 30 assertions + the pinned `#0b0d12` reference for no gain (§3 O3) |
| Status ramps (except `info`) | Apple's green/orange/red are *glyph* colors (2.1:1 on white); ours are already the correct solid/subtle/text construction (§3 O11) |
| New elevation shadow | `020a` §4.4 documents a 1px-border, rare-shadow aesthetic; glass separates by blur + hairline, not a fourth shadow |
| Glass on `.a-shell__nav`, `.a-menu`, `.a-toast`, `.a-table-toolbar`, footer, cards | §3 O7 — no backdrop / status ink / not floating |
| JS measurement of header height | §3 O9 — CSS derivation is deterministic and testable |
| Sticky header below 48rem | §3 O10 — a sticky header makes the mobile **Menu** disclosure open *above* the viewport |
| `libs/ui` → chi import, new dependency, template change, `Page.Data` read | `032b` §0 constraints, unchanged |
| Any tenant-settable glass token | §9 — legibility floor must not be tenant-weakenable |

---

## §2 Constraints inherited (all still binding)

| # | Constraint | Source | How this design honours it |
| --- | --- | --- | --- |
| C1 | Components reference the **semantic tier only** | `020a` §5 | Glass rules in `components.css` use `var(--a-glass-*)`, never primitives |
| C2 | **No hard-coded colour** in `components.css` (`#[0-9a-fA-F]{3,8}`, `oklch(`, `rgb(`, named colours) | `TestComponentsCSSHasNoHardcodedColours` | Every glass/guard declaration is a `var()`; the `prefers-contrast` strong fill is a **base.css** token, not a literal in `components.css` |
| C3 | `[data-theme='dark']` and `[data-theme='system']` carry an **identical token set** | `032b` U9, asserted value-by-value | Every new/changed dark token is written **twice**, verbatim |
| C4 | Mandatory contrast pairs recomputed from `base.css` | `TestMandatoryContrastPairsFromBaseCSS` | All 30 pre-verified (§10 T1) before the edit lands |
| C5 | Layer order first statement; `@layer components` opens `components.css` | `TestLayerOrderDeclaration` | New media blocks go **inside** the existing `@layer components { }` |
| C6 | `oklch.Parse` rejects `var()`/`url()`/quotes and **discards alpha** (`Color` has no `A` field) | `oklch.go:19`, `:24` | Package API untouched; the new glass test reads alpha with a test-local helper (§7) |
| C7 | `make check` + `make test-integration` green before close | AGENTS workflow | §10 verify record |
| C8 | Small-libs policy: stdlib-only, no new dep | `STRUCTURE.md` §5 | Zero dependencies added |

### §2.1 Extensibility — seam check (design-for-extensibility filter)

- **Seams created**: **none.** This design changes *values* and adds *literal* rules; it introduces
  no interface, registry or swap point, so there is no `interface + registry + default` to write.
- **Existing seam consumed**: the tenant branding extension point already exists and is unchanged —
  `libs/tenantconfig` keys `ui.branding.*` (9 keys) → `libs/ui.RenderStyle`, which emits a nonce'd
  per-page `<style>` that **overrides** the ramp. A tenant that wants a different identity sets
  `primary_color`/`accent_color`/`logo_*`/`font_family`; `Derive()` re-derives `p-1…p-12` from
  their seed, so their ramp follows the new hue/chroma *rule* automatically. Proved by
  `TestRenderStylePerSetKey`, `TestDarkBlockAndBaseTokenParity`, `branding_test.go` (valid +
  infeasible + boundary seeds).
- **Default check**: the shipped default is the Apple-anchored ramp in §4.1; the override default
  is unchanged — the six §7 row-4b fixture seeds sit at **`oklch(33% 0.1 264)`** (§8 **Q8 = B**,
  the page-boundary seed: `parsePrimary()`, `template_test.go:27`, `branding_test.go:41/134/150`,
  `gallery_dev_test.go:139`, plus `cmd/asmita/ui_test.go:34` in row 4c). The default *behaviour*
  — a tenant seed re-derives its own ramp — is untouched.
- **Explicitly sealed — why**:
  1. **`--a-glass-*`, `--a-shell-header-h` and the surface ladder are not tenant-settable.** The
     legibility floor (§10.1) is a *platform* guarantee; letting a tenant emit
     `--a-glass-fill: transparent` would let one tenant ship AA failures under our name.
     `RenderStyle` emits only the 9 branding keys, so the seal is already structural — this design
     does not open it.
  2. **Colour identity is the extension point that matters**, and it already exists (point above).
     Adding "tenant themes the surfaces" would need a second validator, a second contrast floor and
     a support surface for broken tenants — none of which has a second consumer today
     (STRUCTURE rule 10: extract at second use).
  3. **HIG material is a *platform* opinion**, not a per-tenant one: a per-tenant blur/alpha would
     make §10.1's verified floors meaningless.
- **Contract check**: no event subject, no `contract/` interface, no OpenAPI, no schema — nothing
  versioned changes (§1 header "Builds in" and §12 Rollback both confirm this).

---

## §3 Options & decisions

Each decision carries the alternatives, the trade-off and a recommendation. Decisions the user must
make are repeated in §8.

### O1 — Light surface ladder

| Option | Description | Trade-off |
| --- | --- | --- |
| **A (recommended)** | `--a-surface-page` → `var(--a-n-3)` (96%), `--a-surface-1` → `var(--a-n-0)` (white) | Delivers Apple's 4-point grouped jump; **no text-tier change needed** (every existing pair gets *better*: text-primary on page 14.25, on card 16.00). Reuses an existing ramp step — no new primitive token |
| B | Keep page 100% / card 99.4% | Zero risk, delivers nothing — the theme stays flat |
| C | New literal `oklch(96.5% 0.004 264)` for the page | A one-off value outside the 16-step ramp breaks the ramp invariant (every colour is a ramp step or a `var()` of one) for +0.5pt that no eye resolves |

**Consequence of A (accepted, verified):** `--a-surface-2` (98%) goes from "2pt darker than the
page" to "2pt lighter". Its eight consumers all sit inside a white card **or** carry their own
`--a-border-subtle` outline (`.a-alert`, `.a-help` are bordered; `.a-tag`/`.a-skeleton`/
`.a-progress`/inputs live in cards), so no consumer depends on the page delta.

### O2 — Dark surface ladder

| Option | Description | Trade-off |
| --- | --- | --- |
| **A (recommended)** | page 6% (unchanged), `s1` 10%→**16%** (`n-13`), `s2` 16%→**25%** (`n-12`), `hover` 16%→**25%** (`n-12`), plus three ripple fixes | Maximum Apple-like separation **that still passes AA**; preserves today's *structural* relationship exactly (`hover ≡ s2`, `s1` distinct) |
| B | Keep dark exactly as today (6/10/16) | No risk, but dark mode stays visibly flat — the defect the user asked to fix |
| C | Adopt Apple verbatim (6 / 22.7 / 29.4 → `#000000` / `#1c1c1c` / `#2c2c2c`) | **Clears AA — rejected on hierarchy, not contrast** (round-2 F3 corrects an earlier claim). With the same `--a-text-muted` ripple (`n-8`, which A already forces) every pair passes: primary **12.40** · secondary **7.45** · muted **5.21** · `border-control` **3.53** ✓ · focus-ring **8.82** ✓. What it costs instead: the `s1`→`s2` step shrinks from **9pt** (16→25) to **6.7pt** (22.7→29.4), so cards separate less from the panels behind them, and the whole ladder sits 6–13pt higher with less spread. Apple's values are calibrated to Apple's text ramp, not ours. Surfaced as **§8 Q9** so the pick stays the user's |

**A's three ripple fixes (each individually forced):**

| Token | Change | Why forced |
| --- | --- | --- |
| `--a-text-muted` | `n-9` (60%) → **`n-8` (70%)** | 60% on the new 25% card = 4.05:1 ✗; 70% = **5.99** ✓ (7.27 on `s1`, 7.83 on page) |
| `--a-border-subtle` | `n-13` (16%) → **`n-11` (38%)** | It *was* `s1`'s new value (both `n-13`) — a hairline equal to its own surface is invisible. 38% reads **1.94** on `s1` and **1.60** on `s2`, so `.a-alert`/`.a-help` borders survive on their own 25% fill |
| `--a-text-secondary` | **unchanged** (`n-7`, 80%) | 80% on the 25% card = **8.57** ✓ — no change required, so the 96/80/70 text ladder is untouched |

Not changed (and why): `--a-surface-selected` stays `p-12` — its only consumer today is
`.a-shell__nav-link[aria-current='page']`, which sits on the **page** (6%), i.e. 22pt apart ✓.
**Forward note for M5.1**: if `selected` is ever used *inside a card* it would be 3pt from `s2` and
must be re-pointed. Recorded, not fixed (no consumer exists).

### O3 — Neutral hue

| Option | Trade-off |
| --- | --- |
| **Keep 264 (recommended)** | Apple's `systemGray` = `oklch(64.8% 0.007 286.2)` — chroma `0.007`. At that magnitude a 22° rotation is not a visible difference. Re-steeping re-verifies the 30 contrast assertions and invalidates `oklch_test.go`'s pinned `n-13 → #0b0d12` reference |
| Re-steep to 286 | Costly, invisible; every text and surface value changes |

### O4 — Brand ramp hue + chroma

| Option | Trade-off |
| --- | --- |
| **A (recommended)** hue 264→**257**, chroma = **95% of the sRGB in-gamut ceiling** at each `L` | Every step renders exactly as authored; `p-9` keeps today's chroma (`0.170`) so the action fill's weight does not move; only the hue changes where it shows. Fixes the pre-existing `p-5` out-of-gamut defect |
| B hue 257, keep authored chroma | `p-1..p-5` and `p-11` go **out of gamut** (`maxC(0.97,257)=0.014` vs authored `0.02`) — the browser clamps and the authored value lies about what ships |
| C keep hue 264, fix chroma only | Fixes the latent defect, delivers none of the Apple character |

The 12 resulting values are in §4.2 (all in gamut, computed).

### O5 — Action fill lightness

| Option | Trade-off |
| --- | --- |
| **Keep `p-9` (`L=50%`) (recommended)** | `--a-color-on-action` (white, 14px) on `p-9` = **6.12** ✓ |
| Adopt `#007AFF` (`L=60.3%`) as the action fill | **4.02:1** with white 14px text — a straight AA failure (measured `#007aff` against white). iOS renders that label bold/large or as a glyph; we render 14px body text |
| `L=0.55` (`p-8`'s lightness) as the fill | **4.96** ✓ but re-points which step is the action, rippling into hover/active/focus and every doc that says "action = `p-9`" |

Ceiling computed holding `p-9`'s chroma (`0.170`): `L=0.55` → **4.94** ✓, `L=0.60` → **4.00** ✗ —
the 4.5 ceiling sits near `L≈0.575`. The Apple character comes from the **hue**,
not from the lightness.

### O6 — Corner radii (user pick, §8 Q1)

| Option | `sm` / `md` / `lg` | Trade-off |
| --- | --- | --- |
| **A (recommended)** | **4 / 8 / 12** | 1:2:3 ratio; inputs 4px (macOS text fields ~5px), buttons 8px (iOS control), cards/panels 12px. Biggest clear improvement over today's 2/4/6 without reading bubbly in a data-dense table |
| B | 6 / 10 / 14 | Rounder, closer to iOS "continuous corner" feel; 14px on `.a-table-wrap`/`.a-card` risks looking soft in the console |
| C | 3 / 6 / 10 | Conservative increment — safer, but barely distinguishable from today at 13px text sizes |

### O7 — Glass set

**Legibility premise (corrected in round 1 — see §11):** CSS composites alpha **in gamma-encoded
sRGB**, not in linear light. All glass numbers below are composited in sRGB and converted to
relative luminance per WCAG — the only method that matches what a browser renders (anchor: 50%
black over white is `#808080`, i.e. **3.98**:1, which linear compositing would report as 5.74:1).

| Option | Trade-off |
| --- | --- |
| **A (recommended)**: header (desktop) + `.a-modal__inner` / `.a-confirm-dialog__inner` + `.a-tooltip`; **`.a-menu` and `.a-toast` stay opaque** | HIG checklist #1 ("glass on content is the top violation") and #2 ("more than the few most important functional elements is a defect"). Every ink holds on these three at the configured alphas, so the exclusion is **a restraint decision, not a math one** — stated honestly below |
| B glass every floating surface incl. menu + toast | With corrected math this *does* pass (`.a-menu` danger ink on dark glass over pure white = **5.83** ✓). Rejected on HIG *Materials*: *"text-heavy surfaces and busy backgrounds need the regular (opaque) variant"* — a menu is an interactive control surface (hover rows, focus rings, `--a-surface-hover` changes) and a toast's **colour is its message** (`.a-toast--success`/`--danger` set a 3px status edge), so both are "busy". Adds two glassed surfaces past HIG's "few most important" |
| C glass the header only | Delivers half the ask; modal/tooltip are the elements HIG names first (sheets, popovers) |

**The precise rule shipped**: *a surface is glassed only when it is a **label or a sheet** — a
transient, single-purpose, text-light surface (header chrome, modal, tooltip) — and never when it is
a **control surface** (menu, toast) or **content** (tables, cards, footer).* That maps 1:1 onto
HIG's two-layer separation and is testable: T17 asserts the glassed selector list.

**Also a non-goal: the nav rail gets no glass.** `.a-shell__nav` sits in its own grid column, so no
content ever passes beneath it — blur over a flat page background is a mathematical no-op. HIG's
*Materials* guidance is explicit that **sidebars are the *more opaque* element**, not the clearer one.
`.a-table-toolbar` is **not** sticky (flex + margin only), so it has no backdrop either — correcting
an earlier claim made in chat.

### O8 — Glass alpha

Floors = the smallest `α` at which the named ink clears 4.5:1 over the **hardest backdrop in its
theme** (sRGB compositing). Light's hardest backdrop is pure black (a dark image); dark's is pure
white (a bright image or an unthemed embed).

| Ink | theme | backdrop | floor |
| --- | --- | --- | --- |
| `--a-text-primary` | light | black | **0.532** |
| `--a-text-secondary` | light | black | **0.681** |
| `--a-state-danger-text` | light | black | **0.682** |
| `--a-text-muted` | light | black | **0.789** ← 0.70 does *not* clear it → muted stays off unbounded glass |
| `--a-text-primary` | dark | white | **0.587** |
| `--a-text-secondary` | dark | white | **0.722** |
| `--a-state-danger-text` | dark | white | **0.732** |
| `--a-text-muted` | dark | white | **0.816** ← same conclusion |

| Option | Worst ink over worst backdrop | Verdict |
| --- | --- | --- |
| `oklch(100% 0 0 / 0.68)` light | secondary **4.48** ✗ / danger **4.48** ✗ over black | 0.002 short — a razor miss, not a pass |
| **light `0.70` (recommended)** | **4.74** ✓ (secondary 4.75, primary 7.59) | clears every ink over **every** backdrop; inside HIG's 60–80% band |
| dark `0.85` (round-0 proposal) | 7.00 ✓ | works, but **outside HIG's stated 60–80% fill band** |
| **dark `0.80` (recommended)** | **5.83** ✓ (primary 10.09) | clears every ink over every backdrop; **exactly HIG's band top** |

So both fills sit inside HIG's prescribed 60–80%, and *both themes hold every ink on glass over any
backdrop* — no α-floor caveat is carried forward. **No `@supports` legibility fallback is needed**:
the floor comes from the fill alpha, so a browser without `backdrop-filter` still passes; only the
blur is lost. Floors are asserted by T13 so a future token edit cannot silently undercut them.

### O9 — Header height mechanics

| Option | Trade-off |
| --- | --- |
| **A (recommended)**: `--a-shell-header-h: calc(var(--a-space-3) * 2 + 2.25rem + var(--a-border-w))` (= 12+12+36+1 = **61px**), plus `flex-wrap: nowrap` at ≥48rem and an ellipsis guard on `.a-brand` | Pure CSS, deterministic, asserted by a test. Cost: the header may not wrap to a second line at ≥48rem — so long tenant names ellipsize instead |
| B `ResizeObserver` measuring the header | JS in a CSS contract; racy with the nonce'd `<style>`; untestable in `go test`; violates `032b`'s "shell needs no JS to render" posture |
| C no sticky header → no glass on it | Removes the single most visible surface from the ask |

Today the header is `flex-wrap: wrap` (base rule) and its height is *accidental* — 61px only
because nothing wraps. `nowrap` makes the derivation true rather than lucky.

### O10 — Mobile behaviour

| Option | Trade-off |
| --- | --- |
| **A (recommended)**: sticky + glass **only** at ≥48rem; below that the header stays static and opaque (`--a-surface-1`) | Below 48rem the nav is an *inline* disclosure directly under the header; a sticky header would park the opened nav **above the viewport**, so clicking **Menu** would reveal nothing. Also keeps `032b` §8 Q4's no-`a-drawer` decision intact and needs no JS |
| B sticky everywhere | Breaks the hamburger disclosure (described above) — a functional regression for a cosmetic gain |

### O11 — `info` status hue

| Option | Trade-off |
| --- | --- |
| **A (recommended)**: `info` 240 → **257**, same `L`/`C` | After O4 the accent is 257; leaving `info` at 240 puts two visibly different blues in one UI (HIG *Color*: blue **is** the accent). All three info pairs re-verified: light text/subtle **8.99** ✓, dark **8.83** ✓, solid-on-page **4.96** ✓ |
| B leave `info` at 240 | Zero risk; ships a 17° hue split between the accent and the info banner |

### O12 — Guards

Both HIG accessibility fallbacks are implemented (checklist #5):

- `prefers-reduced-transparency: reduce` → opaque `--a-surface-1`, `backdrop-filter: none`.
  **Chromium-only media feature** (Safari/Firefox evaluate unknown features to `false`), so the
  `prefers-contrast: more` block below is the cross-browser proxy — also what Apple maps
  *Increase Contrast* to.
- `prefers-contrast: more` → `--a-glass-fill-strong` + `--a-border-strong` stroke.

---

## §4 Palette contract (exact edits)

> Every block below is the **final** text. Indentation matches `base.css` (tokens at 4 spaces in
> `:root`, 4 in `[data-theme='dark']`, 6 in `[data-theme='system']`).

### §4.1 `libs/ui/static/base.css` — §4.2 brand ramp (replace the whole block, lines 91–104)

```css
    /* 4.2 Brand ramp — the built-in default; a tenant's Derive() output only
       ever OVERRIDES these via the nonce'd per-page <style> (032b §5.2).
       Hue 257 anchors on Apple systemBlue (oklch(60.3% 0.218 257.4)); chroma is
       95% of the sRGB in-gamut ceiling at each L so every step renders exactly as
       authored (020d §4.2). */
    --a-p-1: oklch(97% 0.014 257);
    --a-p-2: oklch(94% 0.028 257);
    --a-p-3: oklch(90% 0.047 257);
    --a-p-4: oklch(85% 0.071 257);
    --a-p-5: oklch(78% 0.107 257);
    --a-p-6: oklch(70% 0.151 257);
    --a-p-7: oklch(62% 0.197 257);
    --a-p-8: oklch(55% 0.186 257);
    --a-p-9: oklch(50% 0.17 257);
    --a-p-10: oklch(45% 0.153 257);
    --a-p-11: oklch(38% 0.13 257);
    --a-p-12: oklch(28% 0.098 257);
```

Rendered reference (for review only; `base.css` stays OKLCH-only):
`p-1 #eff6ff · p-2 #e0ecfe · p-3 #cbe0fe · p-4 #b1d0fd · p-5 #8bbafb · p-6 #5d9ffa · p-7 #2582f9 ·
p-8 #116ddb · p-9 #0c5fc1 · p-10 #0952a8 · p-11 #053f85 · p-12 #012758` — **all in gamut** (the
current `p-5` is not).

### §4.2 `base.css` — light status `info` (§4.3, three lines, hue 240 → 257)

```css
    --a-state-info: oklch(52% 0.14 257);
    --a-state-info-subtle: oklch(96% 0.03 257);
    --a-state-info-text: oklch(38% 0.12 257);
```

### §4.3 `base.css` — §4.4 radii (already at lines 133–137, in place) + new §4.5 material (insert at line 168, between `--a-shadow-*` and `--a-duration-0`)

```css
    --a-radius-none: 0;
    --a-radius-sm: 4px;
    --a-radius-md: 8px;
    --a-radius-lg: 12px;
    --a-radius-full: 9999px;
```

```css
    /* 4.5 Material — Liquid Glass, functional layer only (020d §5). Platform
       level: NOT tenant-settable, so the legibility floor cannot be weakened.
       Alphas are the floors + margin from 020d §3 O8 (sRGB compositing); both
       sit inside HIG's 60–80% fill band. */
    --a-shell-header-h: calc(var(--a-space-3) * 2 + 2.25rem + var(--a-border-w));
    --a-glass-blur: 24px;
    --a-glass-saturate: 1.4;
    --a-glass-fill: oklch(100% 0 0 / 0.7);
    --a-glass-fill-strong: oklch(100% 0 0 / 0.92);
    --a-glass-stroke: oklch(100% 0 0 / 0.6);
    --a-glass-edge: inset 0 1px 0 oklch(100% 0 0 / 0.7);
    --a-glass-shadow: 0 10px 30px oklch(0% 0 0 / 0.18);
```

(`--a-shell-header-h` is a layout primitive, not a colour — it lives in §4.5 only to keep the new
material contract in one contiguous, greppable block.)

### §4.4 `base.css` — `:root` §5 light semantics (three re-points)

```css
    --a-surface-page: var(--a-n-3);
    --a-surface-1: var(--a-n-0);
    --a-surface-2: var(--a-n-2);
    --a-surface-hover: var(--a-n-4);
    --a-surface-selected: var(--a-p-3);
```

(`--a-surface-2` and `--a-surface-hover` are shown for context and are **unchanged**;
`--a-surface-selected` moves `p-1` → `p-3` because its consumer sits on the *page*, which moved
from 100% to 96%: `p-1` would have been 1pt from the new page, `p-3` is 6pt and clearly tinted.)

### §4.5 `base.css` — **both** dark selectors, verbatim and identical

Applies to `[data-theme='dark'] { … }` (lines 214–251) **and**
`@media (prefers-color-scheme: dark) { [data-theme='system'] { … } }` (lines 253–296). U9 asserts
the two token sets are identical **value by value** (`style_test.go:399–406`), so both blocks get
these exact lines:

```css
      --a-surface-page: var(--a-n-15);
      --a-surface-1: var(--a-n-13);
      --a-surface-2: var(--a-n-12);
      --a-surface-hover: var(--a-n-12);
      --a-surface-selected: var(--a-p-12);
      --a-text-primary: var(--a-n-3);
      --a-text-secondary: var(--a-n-7);
      --a-text-muted: var(--a-n-8);
      --a-text-disabled: var(--a-n-11);
      --a-text-inverse: var(--a-n-13);
      --a-text-link: var(--a-p-5);
      --a-border-subtle: var(--a-n-11);
      --a-border-control: var(--a-n-9);
      --a-border-strong: var(--a-n-7);
```

…plus, appended after `--a-overlay`:

```css
      --a-state-info: oklch(62% 0.14 257);
      --a-state-info-subtle: oklch(24% 0.05 257);
      --a-state-info-text: oklch(80% 0.08 257);

      --a-glass-fill: oklch(14% 0 0 / 0.8);
      --a-glass-fill-strong: oklch(14% 0 0 / 0.94);
      --a-glass-stroke: oklch(100% 0 0 / 0.16);
      --a-glass-edge: inset 0 1px 0 oklch(100% 0 0 / 0.12);
      --a-glass-shadow: 0 10px 30px oklch(0% 0 0 / 0.5);
```

`--a-glass-blur` and `--a-glass-saturate` are theme-independent and stay `:root`-only.

**Diff summary of the dark semantics** (8 changed lines out of 40 per block):

| Token | from | to |
| --- | --- | --- |
| `--a-surface-1` | `var(--a-n-14)` | `var(--a-n-13)` |
| `--a-surface-2` | `var(--a-n-13)` | `var(--a-n-12)` |
| `--a-surface-hover` | `var(--a-n-13)` | `var(--a-n-12)` |
| `--a-text-muted` | `var(--a-n-9)` | `var(--a-n-8)` |
| `--a-border-subtle` | `var(--a-n-13)` | `var(--a-n-11)` |
| `--a-state-info*` (3) | hue `240` | hue `257` |
| + 5 `--a-glass-*` | — | new |

### §4.6 Header comment

`base.css` line 91's comment gains the hue/gamut sentence shown in §4.1; line 1's "the full 020a
§4/§5 token contract" becomes "the full 020a §4/§5 token contract, as amended by 020d" so the file
never contradicts the design that owns its values.

---

## §5 Material contract (exact edits to `components.css`)

All new declarations live **inside** the existing `@layer components { … }`. Nothing here contains a
bare colour — C2 holds.

### §5.1 `.a-modal__inner` / `.a-confirm-dialog__inner` (line 1106)

Replace three declarations inside the shared block (`background`, `border`, `box-shadow`) and add
the two `backdrop-filter` lines:

```css
  .a-modal__inner,
  .a-confirm-dialog__inner {
    background: var(--a-glass-fill);
    color: var(--a-text-primary);
    border: var(--a-border-w) solid var(--a-glass-stroke);
    border-radius: var(--a-radius-lg);
    box-shadow: var(--a-glass-shadow), var(--a-glass-edge);
    backdrop-filter: blur(var(--a-glass-blur)) saturate(var(--a-glass-saturate));
    -webkit-backdrop-filter: blur(var(--a-glass-blur)) saturate(var(--a-glass-saturate));
    padding: var(--a-space-5);
    max-inline-size: 32rem;
    width: calc(100vw - var(--a-space-8));
    display: flex;
    flex-direction: column;
    gap: var(--a-space-4);
  }
```

The modal sits over `--a-overlay` (0.5 light / 0.65 dark), which bounds what can be behind it: the
worst backdrop is white content under the scrim → **0.5 sRGB** (light) / **0.35** (dark). Composited
in sRGB at the §3 O8 alphas that gives light **primary 11.3 · secondary 7.1 · danger 7.1** and dark
**primary 15.6 · secondary 9.4 · danger 9.0** — all ✓. The scrim is what makes glass safe on a
*destructive confirm*; T13 asserts exactly this pair.

`.a-confirm-dialog--danger .a-confirm-dialog__inner { border-color: var(--a-state-danger); }` sits
**after** this block and has higher specificity (2 classes vs 1), so the danger edge still wins ✓ —
**asserted by test T12.**

### §5.2 `.a-tooltip` (line 1142)

```css
  .a-tooltip {
    position: absolute;
    z-index: var(--a-z-overlay);
    background: var(--a-glass-fill);
    color: var(--a-text-primary);
    border: var(--a-border-w) solid var(--a-glass-stroke);
    border-radius: var(--a-radius-md);
    padding: var(--a-space-1) var(--a-space-3);
    font-size: var(--a-text-sm);
    max-inline-size: 18rem;
    box-shadow: var(--a-glass-shadow), var(--a-glass-edge);
    backdrop-filter: blur(var(--a-glass-blur)) saturate(var(--a-glass-saturate));
    -webkit-backdrop-filter: blur(var(--a-glass-blur)) saturate(var(--a-glass-saturate));
    margin-top: var(--a-space-2);
  }
```

Tooltip ink is `--a-text-primary` only — **T17 asserts this** (the selector has a single rule and no
descendant sets `--a-text-secondary` or a status ink). Over arbitrary content the worst cases are
light-over-black **7.59** ✓ and dark-over-white **10.09** ✓ (§3 O8).

### §5.3 `.a-menu`, `.a-toast` — **no change**

`.a-menu` (line 424) keeps `background: var(--a-surface-1)` and `.a-menu__item--danger` (line 451)
keeps `color: var(--a-state-danger-text)`; `.a-toast` (line 1084) keeps `background: var(--a-surface-1)`
and its status left-borders. Reason recorded in §3 O7 — **not** a contrast failure (corrected math
shows this ink would hold on glass): both are *control surfaces* under HIG Materials, and the toast's
colour **is** its message.

### §5.4 Header — glass + sticky (append to the existing `@media (min-width: 48rem)` block, line 93)

```css
    /* 020d §6: the header becomes the scroll-over bar. Sticky gives glass a
       backdrop (content passes beneath); nowrap makes --a-shell-header-h true. */
    .a-shell__header {
      position: sticky;
      top: 0;
      z-index: var(--a-z-sticky);
      flex-wrap: nowrap;
      min-block-size: var(--a-shell-header-h);
      background: var(--a-glass-fill);
      border-bottom: var(--a-border-w) solid var(--a-border-subtle);
      backdrop-filter: blur(var(--a-glass-blur)) saturate(var(--a-glass-saturate));
      -webkit-backdrop-filter: blur(var(--a-glass-blur)) saturate(var(--a-glass-saturate));
      box-shadow: var(--a-glass-edge);
    }

    .a-brand {
      min-width: 0;
    }

    .a-brand__name {
      min-width: 0;
      overflow: hidden;
      white-space: nowrap;
      text-overflow: ellipsis;
    }

    .a-shell__nav {
      top: calc(var(--a-shell-header-h) + var(--a-space-3));
    }
```

Notes:

- The header's bottom edge uses **`--a-border-subtle`** (a neutral hairline), not `--a-glass-stroke`
  (a white translucency): over the light page a white hairline is invisible, while a neutral 86%
  line reads against a 96% page. The glass stroke is reserved for *floating chips* (§5.1, §5.2)
  where Apple's edge highlight actually shows.
- `.a-brand__name` **already exists as a `<span>`** in `templates/head.html:19` — no template edit.
- `.a-brand` is `display: inline-flex` (components.css:46), so the ellipsis must go on the *child*
  span (a flex container's own `text-overflow` does not apply to its items). `.a-brand` itself needs
  only `min-width: 0` to allow the shrink — no `overflow: hidden` (nothing can overflow: the flex
  item is exactly the logo + the ellipsized span).
- `.a-shell__nav` today: `position: sticky; top: var(--a-space-5)` inside the same media block. Its
  `top` becomes `61 + 12 = 73px` so it parks *below* the stuck header instead of under it.
- Below 48rem **nothing changes**: `.a-shell__header` keeps `background: var(--a-surface-1)` and
  `flex-wrap: wrap`, `.a-shell__nav` keeps `top: var(--a-space-5)` in the ≥48rem block and
  `position: static` under `max-width: 47.999rem`.

### §5.5 `.a-skip-link` (line 245) — one token

```css
    z-index: var(--a-z-overlay);
```

Today `var(--a-z-sticky)` (200) — the same tier the sticky header uses, and `.a-skip-link`
*precedes* the header in DOM (`shell-*.html`), so with `position: sticky` the header would paint
over the focused skip link and make it unreachable by keyboard. `--a-z-overlay` (300) puts it above
the header and below the modal/toast tiers (400/500).

### §5.6 Guards (append at the end of `@layer components`, before its closing brace)

```css
  /* 020d §5.6 — HIG accessibility fallback #5. `prefers-reduced-transparency` is
     Chromium-only; the fill alpha alone keeps the floor, so losing blur is safe. */
  @media (prefers-reduced-transparency: reduce) {
    .a-shell__header,
    .a-modal__inner,
    .a-confirm-dialog__inner,
    .a-tooltip {
      background: var(--a-surface-1);
      border-color: var(--a-border-subtle);
      backdrop-filter: none;
      -webkit-backdrop-filter: none;
    }
  }

  /* Cross-browser proxy for Increase Contrast (Apple maps it to prefers-contrast). */
  @media (prefers-contrast: more) {
    .a-shell__header,
    .a-modal__inner,
    .a-confirm-dialog__inner,
    .a-tooltip {
      background: var(--a-glass-fill-strong);
      border-color: var(--a-border-strong);
    }
  }
```

Both blocks are `var()`-only ✓ C2. `--a-glass-fill-strong` clears the §3 O8 floors by a wide margin
(0.92 ≥ 0.682 light, 0.94 ≥ 0.732 dark) and never lowers an alpha, so the Increase-Contrast branch
can only improve legibility.

---

## §6 Go changes (exact)

### §6.1 `libs/ui/internal/oklch/oklch.go` — three exact edits

**(a) `SurfacePage()` (today at line 220–222) — body + doc comment:**

```go
// SurfacePage is the reference light page surface: --a-n-3 = oklch(96% 0.004 264),
// the Apple-anchored grouped background (020d §4.4). Before 020d it was --a-n-0
// (white). Exported so the accent validator (>= 3:1 focus-ring pair) can reuse it.
func SurfacePage() Color { return Color{L: 0.96, C: 0.004, H: 264} }
```

**(b) `Color.Feasible()` (today at lines 212–218) — it is a METHOD, and only its
*last line* changes. Real current source, verbatim (round-3 check):**

```go
func (c Color) Feasible() bool {
	ramp := c.Derive()
	if Contrast(c.OnAction(), ramp["p-9"]) < 4.5 {
		return false
	}
	return Contrast(ramp["p-7"], white) >= 3.0
}
```

The single-line edit — **nothing else in the method moves:**

```go
	return Contrast(ramp["p-7"], SurfacePage()) >= 3.0
```

Doc comment's phrase `>= 3:1 against the light page surface` is already correct and stays.

**(c) delete the now-unused `white` package var** (today lines 168–170):

```go
// white is the default light page surface (--a-n-0) used as the contrast
// reference for focus-ring/derivation feasibility checks.
var white = Color{L: 1, C: 0, H: 0}
```

**Behaviour change recorded (not a regression — a correction).** `SurfacePage()` has two
**production** callers beyond the tests:

| call site | what it gates |
| --- | --- |
| `libs/ui/branding.go:139` (`validateAccentColor`) | `ui.branding.accent_color` must be ≥3:1 vs the page (the focus-ring pair) |
| `libs/ui/style.go:68` (`RenderStyle`) | same check at emission time |
| `libs/ui/branding.go:119` + `libs/ui/style.go:46` (`Feasible`) | `ui.branding.primary_color` derivation |

Moving the reference from white (`Y = 1.0`) to `n-3` (`Y = 0.8847`) scales **every** measured
focus-ring contrast by `(0.8847+0.05)/(1.0+0.05) = 0.890` — i.e. the ≥3:1 floor is **11.0% stricter**
for every seed. That is the correct semantics: `--a-focus-ring-offset` is `var(--a-surface-page)`,
so the page colour is *always* one of the ring's adjacent surfaces, and white (a card) is the other.
The ring must clear 3:1 against **both**, so the validator must measure the one that binds.

**Measured against both references** (round-2 F5: the round-0 figures in this table were wrong):

| seed / accent | expectation | vs white | vs `n-3` | verdict under (b) |
| --- | --- | --- | --- | --- |
| `oklch(95% 0.1 264)` accent | **invalid** (`branding_test.go:121`) | 1.212 | 1.079 | ✓ still rejected |
| `oklch(45% 0.12 264)` accent | **valid** (`branding_test.go:124`) | 7.574 | 6.742 | ✓ still valid |
| `oklch(50% 0.17 264)` primary | **invalid** (`branding_test.go:131`) | 1.869 | 1.664 | ✓ still rejected |
| **`oklch(35% 0.1 264)` primary** (`parsePrimary`, `template_test.go:27`, `branding_test.go:41/134/150`) | **valid today** | `p-7` **3.235** ✓ | `p-7` **2.880** ✗ | ⚠ **flips to invalid** |

> **⚠ Round-2 F1 (BLOCKER) — decision pending, §8 Q8.** The default fixture seed's focus ring
> clears 3:1 against white but only **2.880** against the new 96% page, so edit (b) alone turns
> `Feasible()` false for it and breaks **seven** test functions (`style_test.go:24/123/219` via
> `parsePrimary`, `branding_test.go:41/134/150`, `template_test.go:27`) plus the gallery example at
> `gallery_dev_test.go:139`. The seed sits at `L=0.35`; the page-boundary is `L≤0.33`
> (`0.33 → p-7 = 3.116` ✓, `0.30 → 3.515`, `0.28 → 3.815`). **(A)** keep `white` as the reference
> and drop (a)+(b)+(c) — zero diff, but then a tenant seed at 35% ships a 2.88:1 ring on the page;
> **(B) recommended** — keep (a)+(b)+(c) and move the fixture seeds to `oklch(33% 0.1 264)`
> (6 call sites + the §2.1 line + the stale comment at `style_test.go:294`); **(C)** lower the gate
> to 2.8 — rejected, it guts WCAG 1.4.11. Q8 puts this to the user before §6.1 is executed.

After (a)+(b)+(c) nothing references `white` (`OnAction()` returns the literal
`Color{L: 1, C: 0, H: 0}`, not `white`), so leaving it fails the `unused` linter in
`make check`. Deleting it is the whole edit. **No production data exists yet** (M0–M2), so no
tenant is affected either way. Re-run `go test ./...` in `libs/ui` after this step (T10–T11).

### §6.2 `libs/ui/internal/oklch/oklch_test.go:80–82` — exact existing text → exact new text

Existing (lines 80–82, verbatim):

```go
	if got := Contrast(n13, SurfacePage()); math.Abs(got-19.4) > 0.2 {
		t.Errorf("contrast(n-13, page) = %.3f, want ~19.4", got)
	}
```

New (a comment line is added, the two statements are re-valued):

```go
	// 020d: SurfacePage moved white → n-3 (96%), so this ratio drops 19.4 → 17.28.
	if got := Contrast(n13, SurfacePage()); math.Abs(got-17.28) > 0.2 {
		t.Errorf("contrast(n-13, page) = %.3f, want ~17.28", got)
	}
```

Measured: `Contrast(n-13, white) = 19.412`, `Contrast(n-13, n-3) = 17.281`.

Everything else in that test is unaffected and stays byte-identical: the `n13 := Color{L: 0.16,
C: 0.01, H: 264}` pin and its `n13.Hex() == "#0b0d12"` check at lines 75–79, the
`#101820` vs `#ffffff` ≈ 17.9 pin at lines 67–72, and the symmetry check at 83–86.

`TestIsDarkAndAccentFloor` needs **no** edit: `L=0.95` accent against `n-3` measures **1.079** —
still *further* below 3 than it was against white — and `L=0.45` measures **6.742**, still well
above the floor. Both assertions keep passing unchanged.

### §6.3 New tests (§10 T12–T17)

- `libs/ui/static_test.go` → extend `TestShellResponsiveCSSContract` (T14) + new
  `TestConfirmDialogDangerBorderSurvives` (T12) + `TestGlassedSelectorSet` (T17).
- `libs/ui/style_test.go` → new `TestGlassMaterialContract` (T13). It reuses `readStatic`,
  `tokenValues`, `resolveTokenColor` and `oklch.Contrast`. Because `oklch.Parse` **discards alpha**
  (`oklch.go:19–21`) and `Color` deliberately has no `A` field, alpha is read by a test-local
  helper, and the composite is done **in sRGB** — the space CSS composites in (§3 O7 premise):

```go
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
// the WCAG relative luminance of the result.
func composite(t *testing.T, fillAlpha float64, fillSRGB, backdropSRGB float64) float64 {
	t.Helper()
	return srgbY(fillAlpha*fillSRGB + (1-fillAlpha)*backdropSRGB)
}
```

The assertions themselves are in §10.2 T13. **Imports**: `style_test.go` currently imports
`os, regexp, strings, testing` and `oklch` only (**lines 3–10**), so this step also adds `math` and
`strconv`. No change to the `oklch` package's exported surface.

Two further **test-local** helpers the assertions need (no exported-surface change either):
`hexChannel` reads the first channel of the fill's `#rrggbb` fallback as 0..1 (`Color.Hex()` is the
only exported route from OKLCH to sRGB, and the fill is neutral so one channel is the whole pixel),
and `ratioY` turns a composite luminance into a ratio against an ink — the ink's `Y` comes out of
`oklch.Contrast(ink, white)` inverted (`ratio = 1.05/(Y+0.05)`), because `luminance()` is
unexported. The fill colour itself is read through the existing `resolveTokenColor`, which parses
the `oklch(...)` prefix and discards the alpha (§6.3 premise).

**Two helpers `static_test.go` needs, because its existing one is not enough.** The repo's
`cssBlock` (`libs/ui/static_test.go:228`) returns text up to the **first** `}` — correct for a flat
rule, wrong for `@media (min-width: 48rem) { … }` (it stops at the end of the *first* nested rule,
so `.a-shell__nav`'s rule is never reachable). T14/T17 therefore add:

```go
// cssBlockDepth returns the whole `selector { … }` block, brace-balanced, so a
// nested at-rule cannot truncate it. "" when absent.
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

// ruleIn returns the FIRST `selector { … }` rule inside `scope`, brace-balanced.
// Scoping matters: `.a-shell__header` exists both at top level (line 29) and in
// the >=48rem block (line 93), so the caller scopes with cssBlockDepth first.
func ruleIn(scope, selector string) string { return cssBlockDepth(scope, selector) }

// countBackdropBlur counts STANDARD `backdrop-filter: blur(` declarations only:
// the `-webkit-` prefixed copies share that substring, so a naive
// strings.Count(css, "backdrop-filter: blur(") reports 6 (3 + 3 prefixed)
// once §5 lands (round-2 F4).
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
```

---

## §7 Complete file inventory & build sequence

**Modified (10) — no file is created, deleted or moved:**

| # | File | What changes | Section |
| --- | --- | --- | --- |
| 1 | `libs/ui/static/base.css` | §4.2 ramp (12 lines + comment), 3 `info` lines, 4 radii lines (already in place at lines 133–137 — only their values move), new §4.5 block (9 lines, inserted at line 168 between `--a-shadow-*` and `--a-duration-0`), 3 light semantics, **8 changed dark lines × 2 selectors**, line-1 comment | §4.1–§4.6 |
| 2 | `libs/ui/static/components.css` | modal/confirm inner (3 decls replaced + 2 backdrop-filter lines), tooltip (3 + 2), header block in the ≥48rem media query (+ `.a-brand`, `.a-brand__name`, `.a-shell__nav`), `.a-skip-link` z-index, two guard blocks | §5 |
| 3 | `libs/ui/internal/oklch/oklch.go` | `SurfacePage()` body + comment, `Feasible()` last line, **delete unused `white` var** | §6.1 |
| 4 | `libs/ui/internal/oklch/oklch_test.go` | `TestContrast` expected 19.4 → 17.28 (lines 80–82) | §6.2 |
| 4b | `libs/ui/{style_test,branding_test,template_test,gallery_dev_test}.go` | **only if §8 Q8 = B**: the feasibility-gated `oklch(35% 0.1 264)` fixture seed moves to `oklch(33% 0.1 264)` at exactly 6 sites — `style_test.go:300` (`parsePrimary`) + its comment at `:296–299` ("the p-7/page ratios"), `branding_test.go:41`, `:134`, `:150`, `template_test.go:27`, `gallery_dev_test.go:139`. **Not** `oklch_test.go:21` (a `Parse` table row) or `:113` (`TestStringPercentageForm`) — neither gates feasibility | §6.1 |
| 4c | `cmd/asmita/ui_test.go` | the 9-key `ValidatePolicies` fixture seed `oklch(35% 0.1 264)` → `oklch(33% 0.1 264)` — same §6.1 feasibility gate, found by verify (step 9) because the validator runs against the new `SurfacePage()` in the `cmd/asmita` module, outside `libs/ui` |
| 5 | `libs/ui/static_test.go` | `TestShellResponsiveCSSContract` + assertions; new `TestConfirmDialogDangerBorderSurvives`; new `TestGlassedSelectorSet`; helpers `cssBlockDepth`/`ruleIn`/`countBackdropBlur` | §6.3 |
| 6 | `libs/ui/style_test.go` | new `TestGlassMaterialContract` + `glassAlpha`/`srgbY`/`composite`/`hexChannel`/`ratioY` helpers + `math`/`strconv` imports | §6.3 |
| 7 | `docs/designs/UX-design/020a-design-tokens.md` + `.html` | value tables amended | §13 |
| 8 | `docs/designs/UX-design/020c-layout-shells.md` + `.html` | layout rules amended | §13 |

**Sequence (each step leaves `go test ./libs/ui/...` green):**

1. **Go first** — `SurfacePage()`, `Feasible()`, `TestContrast`, and (if §8 Q8 = B) the six
   fixture-seed call sites (§6.1–§6.2) in one edit: the package must compile and pass before the
   CSS it justifies exists. **If Q8 lands on A instead, §6.1 shrinks to no Go change at all.**
2. **base.css §4.1–§4.4** (ramp, info, radii, light semantics) → run T1.
3. **base.css §4.5 twice** (dark + system, byte-identical) → run T1 + T2.
4. **base.css §4.5 material block** → run T2 (new keys must appear in both dark selectors) + T13.
5. **components.css §5.1–§5.5** → run T3 + T12 + T14.
6. **components.css §5.6 guards** → run T14.
7. **New tests** (T12–T17) if not already landed with their steps.
8. **Docs** (§13) → `make docs-links`.
9. **Independent `implementation-critic` gate** → apply in-scope findings → **full verify**
   (§10.3) re-run against the final tree → close. (AGENTS.md order: critic → apply → VERIFY.)

Nothing depends on an unbuilt sibling: no migration, no event, no API, no template.

---

## §8 Open questions & user decisions

> The user's answers land here (and in the HTML sibling) as they are given. Only the user flips
> `Status`. **Q1–Q10 all answered 2026-10-26** — Q1=A (`4/8/12`) · Q2=yes as stated · Q3=desktop-only · Q4=no new row · Q5=yes (info 240→257) · Q6=yes (re-shoot 13) · Q7=A (CSS) · Q8=B · Q9=reject C, keep A · Q10=(a) keep the correction.

**Approval record (2026-10-26):** user replied “approved” in chat and authorised the agent to
write the `Status` line. Gate met — self-grill (R1, REWORK) + independent `design-critic` (R2,
REWORK, 14 findings applied) + re-grill over the changed part (R3, APPROVED WITH CHANGES, 2 NITs
applied), then all ten questions answered before approval. `Status` moves `DRAFT` → `APPROVED`;
build may start per §7, then `implementation-critic`, then §10.3 verify.

| # | Question | Recommended | Status |
| --- | --- | --- | --- |
| **Q1** | **Radii** — A `4/8/12`, B `6/10/14`, C `3/6/10`? | **A** (§3 O6) | answered 2026-10-26 — A (`4/8/12`) |
| **Q2** | **Glass set** — header (desktop) + modal/confirm + tooltip, with `.a-menu`/`.a-toast` **opaque** and **no glass on the nav rail**? | **Yes as stated** (§3 O7) — an honest **HIG-restraint** decision, *not* a contrast one: the corrected math shows menu/toast ink would hold on glass (5.83+). They stay opaque because HIG calls them out as busy/control surfaces | answered 2026-10-26 — **yes as stated** (header + modal/confirm + tooltip; menu/toast/nav opaque) |
| **Q3** | **Mobile** — header stays static + opaque below 48rem (a sticky header would open **Menu** above the viewport)? | **Yes, desktop-only** (§3 O10) | answered 2026-10-26 — **yes, desktop-only** |
| **Q4** | **Milestones** — no new row; record as a user-directed amendment to UX.1/`020a`+`020c`? | **No new row** (§0) | answered 2026-10-26 — **no new row** |
| **Q5** | **`info` re-hue** 240 → 257 in scope? | **Yes** (§3 O11) | answered 2026-10-26 — **yes** (240 → 257) |
| **Q6** | **Screenshots** — re-shoot all 13 `.playwright-mcp/design-walkthrough/` images in the same change? | **Yes** — they are the review artefact and go stale | answered 2026-10-26 — **yes**, re-shoot all 13 |
| **Q7** | **Header height** — fixed CSS derivation + `nowrap` (vs JS measurement)? | **CSS** (§3 O9) | answered 2026-10-26 — **A**, CSS derivation |
| **Q8** | **⚠ Round-2 BLOCKER — `Feasible()`'s contrast reference vs the fixture seed.** Edit §6.1(b) moves the focus-ring floor from `white` to `SurfacePage()` (`n-3`, the new 96% page), which drops the default fixture seed `oklch(35% 0.1 264)`'s `p-7` from **3.235** (vs white) to **2.880** (vs page) — below 3 — so `Feasible()` flips false and **seven** test functions break. (A) keep `white` → zero diff, but a 35%-class tenant seed then ships a **2.88:1** focus ring on the page; (B) keep the page reference and move the six fixture seeds to `oklch(33% 0.1 264)` (`p-7` = **3.116** ✓); (C) lower the gate to 2.8? | **B** — `--a-focus-ring-offset` is `var(--a-surface-page)`, so the page is *always* adjacent to the ring and is the surface that binds; keeping `white` would let `ui.branding.primary_color` pass validation while rendering a sub-3:1 ring on the most common surface. C is rejected outright (guts WCAG 1.4.11) | **answered 2026-10-26 — B** (page reference kept; six fixture seeds move to `oklch(33% 0.1 264)`) |
| **Q9** | **Dark ladder option C** (round-2 F3 corrects an earlier claim): Apple's verbatim `6 / 22.7 / 29.4` **does clear AA** once `--a-text-muted` moves to `n-8` (muted/card **5.21**, secondary **7.45**, primary **12.40**, focus **8.82**). Reject it on hierarchy anyway? | **Reject (keep A)** — the `s1`→`s2` step falls from 9pt to 6.7pt and the ladder crowds upward, so cards separate less from panels; Apple's numbers are calibrated to Apple's text ramp | **answered 2026-10-26 — reject C, keep A (dark ladder `6 / 16 / 25`)** |
| **Q10** | **Amending the dated research report** (round-2 F13): `AGENTS.md` lists `docs/research/` as read-only background, but this design's stated input — `docs/research/2026-10-25-technical-apple-theme-liquid-glass.md` — carried the *same* linear-light compositing error as round-2 F1, and has already been corrected in place with a `corrected 2026-10-25 (second pass)` banner. (a) keep the in-place correction; (b) revert it and append a pointer/correction note instead? | **(a) keep the in-place correction** — it is same-day, it is *this design's own input*, and leaving wrong numbers there would propagate the BLOCKER into the next reader; the banner preserves the correction trail | **answered 2026-10-26 — (a) keep the in-place correction** |

---

## §9 Standards adherence & attack vectors

**Accessibility / standards**

| Requirement | How satisfied |
| --- | --- |
| WCAG 1.4.3 (AA text) | 15 surface pairs × 2 themes = **30 assertions** pre-verified; glass: **light worst 4.74** (danger over black at α=0.70; secondary 4.75), **dark worst 5.83** (danger over white at α=0.80), modal (scrim-bounded) light 7.07 / dark 9.04 — all ≥ 4.5 |
| WCAG 1.4.11 (non-text contrast) | `--a-border-control` 3.51 (light) / **5.30** (dark), `--a-focus-ring` 3.31 / **13.25**, `--a-color-action` 5.45 / **4.22** (all vs their page, ≥3.0) |
| WCAG 1.4.12 (visual reflow) | Mobile (<48rem) byte-identical in layout; the 320px reflow proof is unaffected |
| WCAG 2.3.3 / HIG Reduce Motion | Glass is static — no morph, no refraction; existing U13 block untouched |
| HIG Liquid Glass checklist #1–#5 | Content never glassed (only 3 chrome surfaces); restraint = 3 surfaces; two-layer separation kept (text never blurred by us); no motion; #5 fallbacks implemented in §5.6 |
| Keyboard reachability | Skip-link z raised to `--a-z-overlay` so the sticky header cannot hide it |

**Security / robustness**

| Vector | Assessment |
| --- | --- |
| Tenant weakens the legibility floor | **Not possible** — `RenderStyle` only emits the 9 `ui.branding.*` keys; `--a-glass-*` are platform-level and not tenant-settable. Fail-closed material is a design property, stated in §4.3 |
| CSS injection | No new value path: every new declaration is a literal `var()`. `oklch(` literals appear only in `base.css` (static, not per-tenant), so `TestComponentsCSSHasNoHardcodedColours` still passes |
| Unbounded `backdrop-filter` cost | Bounded by construction: 3 selectors, desktop-only header, `24px` blur (HIG's 20–40px band), no blur on tables/rows/scrolling content |
| `prefers-*` as an attacker lever | These are OS user settings, not request input; both branches are AA-verified (`fill-strong` 0.92/0.94) |
| Reduced-transparency bypass (Safari/Firefox) | The fill alpha **alone** guarantees the floor — losing blur changes nothing about contrast (§3 O8) |
| User-controlled content behind glass | The header is our own chrome (no user images render inside it); the modal is scrim-bounded; the tooltip is our own text. Content itself is never glassed (HIG #1) |

---

## §10 Test plan & verify record

### §10.1 Pre-verified numbers (computed before the change; T1 re-asserts them from `base.css`)

**Light** (page = `n-3` 96%): text-primary/page **14.25** · secondary/page **8.92** ·
muted/page **6.62** · text-primary/card **16.00** · secondary/card **10.01** · muted/card **7.44** ·
border-control/page **3.51** · focus-ring/page **3.31** · action/page **5.45** ·
on-action/action **6.12** · success-text/subtle **10.18** · warning-text/subtle **9.16** ·
danger-text/subtle **8.69** · info-text/subtle **8.99** · info-solid/page **4.96**.

**Dark** (page 6%, `s1` 16%, `s2` 25%) — re-measured against the *real* `oklch.Contrast` pipeline
in `libs/ui/internal/oklch/oklch.go:160` (12 of the round-0 figures here were restatements of the
wrong arithmetic — round-2 F2/F12): text-primary/page **18.62** · primary/s1 **17.28** ·
primary/s2 **14.25** · secondary/page **11.19** · secondary/s1 **10.39** · secondary/s2 **8.57** ·
muted/page **7.83** · muted/s1 **7.27** · muted/s2 **5.99** · border-control/page **5.30** ·
border-control/s2 **4.05** · focus-ring/page **13.25** · action/page **4.22** · action/s2 **3.23** ·
link/page **10.45** · on-action/action **4.96** · success-text/subtle **8.98** ·
warning-text/subtle **9.80** · danger-text/subtle **8.63** · danger-text/s2 **8.24** ·
info-text/subtle **8.83** · s2-vs-page **1.31** · s1-vs-page **1.08** · border-subtle/s1 **1.94**.

**Glass** — every figure composited **source-over in gamma-encoded sRGB**, then converted to WCAG
relative luminance (the pipeline CSS uses). Anchor proving the space: 50% black over white =
`#808080` = **3.98:1**; linear-light compositing would report 5.74:1 for the same pixels.

**Light `--a-glass-fill` α = 0.70** (renders `#b3b3b3` over black) —
floors for 4.5:1: primary **0.532** · secondary **0.681** · danger **0.682** · muted **0.789**.

| backdrop | primary | secondary | danger | muted |
| --- | --- | --- | --- | --- |
| black (dark image — hardest) | **7.59** | **4.75** | **4.74** | 3.53 ✗ (muted excluded from glass) |
| `--a-surface-page` (96%) | **15.46** | **9.68** | **9.66** | **7.19** |
| white card (100%) | 16.00 | **10.01** | **10.00** | 7.44 |
| white under a 0.5 scrim (**modal**) | **11.31** | **7.08** | **7.07** | **5.26** |
| black, `--a-glass-fill-strong` (0.92) | **13.37** | **8.37** | **8.36** | **6.22** |

**Dark `--a-glass-fill` α = 0.80** (renders `#3a3a3a` over white; fill sRGB = `0.0355`) —
floors: primary **0.587** · secondary **0.722** · danger **0.732** · muted **0.816**.

| backdrop | primary | secondary | danger | muted |
| --- | --- | --- | --- | --- |
| white (bright image — hardest) | **10.09** | **6.07** | **5.83** | 4.24 ✗ (muted excluded from glass) |
| `--a-surface-page` (6%) | **17.89** | **10.76** | **10.35** | **7.52** |
| `--a-surface-2` (25%) | **17.19** | **10.34** | **9.94** | **7.23** |
| white under a 0.65 scrim (**modal**) | **15.64** | **9.40** | **9.04** | **6.57** |
| white, `--a-glass-fill-strong` (0.94) | **15.84** | **9.52** | **9.16** | **6.66** |

**Ink policy that falls out of this table** (asserted by T13/T17): glass carries **primary**
everywhere, **secondary/danger** anywhere except the unbounded header, and **never
`--a-text-muted`** — muted is safe only where a scrim bounds the backdrop (modal: **5.26** light /
**6.57** dark), and fails over an unbounded bright/dark backdrop (3.53 light / 4.24 dark).
In practice: header = brand/buttons (primary + opaque action fills), tooltip = primary only,
modal = primary/secondary/danger/muted under the scrim.

**Retracted from round 0** (wrong compositing space — see §11 F1): `11.13`, `4.62`, `2.67`,
"α ≥ 0.93", "dark must be ≥ 0.85", "light 0.68 is comfortable everywhere". None of those describe
pixels a browser draws.

### §10.2 Enumerated test plan

| # | Test | Assertion |
| --- | --- | --- |
| T1 | `TestMandatoryContrastPairsFromBaseCSS` (existing) | the 11 base pairs + the 4 status pairs = **15 pairs × 2 themes = 30 assertions** all pass (min 4.5 or 3.0 per row) with **0 failures**; the `[data-theme='system']` ⊇ dark parity half of the same test also passes |
| T2 | `TestDarkBlockAndBaseTokenParity` (existing) | every new `--a-glass-*` key present in **both** dark selectors with identical values; `len(system) == len(dark)` |
| T3 | `TestComponentsCSSHasNoHardcodedColours` (existing) | 0 offenders after glass + guard blocks land |
| T4 | `TestLayerOrderDeclaration` (existing) | `@layer reset, tokens;` still first; `@layer components {` still opens `components.css` |
| T5 | `TestRenderStylePerSetKey` + `TestEmissionOrder` (existing) | untouched — `RenderStyle` does not emit glass tokens |
| T6 | `TestReducedMotionInBaseCSS` (existing, U13) | untouched |
| T7 | `TestGalleryAxe` (`go test -tags dev`) | **0 violations** in light + dark × auth/account/console/operator/bare |
| T8 | 320px reflow proof (existing) | unchanged — mobile layout byte-identical |
| T9 | `go test -race ./...` in `libs/ui` | 0 races |
| T10 | `oklch.TestContrast` (updated) | `Contrast(n-13, SurfacePage()) = 17.28 ± 0.2` |
| T11 | `oklch.TestIsDarkAndAccentFloor` (existing) | `L=0.95` < 3, `L=0.45` ≥ 3 — no edit, must still pass |
| **T12** | **new** `TestConfirmDialogDangerBorderSurvives` (in `static_test.go`) | the `.a-confirm-dialog--danger .a-confirm-dialog__inner` rule appears **after** the shared `.a-modal__inner, .a-confirm-dialog__inner` block in `components.css` (string index ordering), so the danger edge still wins |
| **T13** | **new** `TestGlassMaterialContract` (in `style_test.go`) | For `:root` **and** `[data-theme='dark']`: **(a)** `--a-glass-fill` carries an alpha, **light ≥ 0.682** (the secondary/danger-over-black floor) and **dark ≥ 0.732** (the danger-over-white floor); **(b)** composite the fill **in sRGB** with the §6.3 helpers over `#000` **and** `#fff`, and assert `--a-text-primary`, `--a-text-secondary` and `--a-state-danger-text` each clear **4.5** on both backdrops (expect light ≥ 4.74, dark ≥ 5.83); **(c)** over the scrimmed modal backdrop — light `#808080`, dark `#595959` — assert those three **plus `--a-text-muted`** clear 4.5 (expect ≥ 5.26 / ≥ 6.57); **(d)** `--a-glass-fill-strong` alpha ≥ `--a-glass-fill` alpha in both themes; **(e)** `--a-glass-blur`/`--a-glass-saturate` are declared in `:root` only (theme-independent) |
| **T14** | `TestShellResponsiveCSSContract` extended | `components.css` contains, inside the `@media (min-width: 48rem)` block **read with `cssBlockDepth`** (§6.3 — the existing `cssBlock` truncates at the first nested `}`): `position: sticky`, `top: 0`, `flex-wrap: nowrap`, `min-block-size: var(--a-shell-header-h)`, `backdrop-filter:`, `text-overflow: ellipsis`, and `.a-shell__nav` with `calc(var(--a-shell-header-h)`; **and** `.a-skip-link` block contains `z-index: var(--a-z-overlay)`; **and** both `@media (prefers-reduced-transparency: reduce)` and `@media (prefers-contrast: more)` exist |
| **T15** | manual/dev-harness visual | `go test -tags dev -run TestGalleryHTTP` → load each shell × mode, confirm: header glass reads on scroll, modal/tooltip glass, menu/toast opaque, active nav pill visible on the grey page |
| T16 | `make docs-links` | 0 dangling links after §13's doc set (`020d` md + html, the `020a`/`020c` amendments in both their md and html, the research report, `MILESTONES.md`) |
| **T17** | **new** `TestGlassedSelectorSet` (in `static_test.go`) | `countBackdropBlur(componentsCSS) == 3` (§6.3 helper — the naive `strings.Count` reports **6**, because each declaration has a `-webkit-` twin that shares the substring), and the rule block owning each standard declaration — located with `cssBlockDepth`, the header scoped inside `@media (min-width: 48rem)` — is, in order: `.a-shell__header`, `.a-modal__inner, .a-confirm-dialog__inner`, `.a-tooltip`. Assert the `.a-menu`, `.a-toast`, `.a-shell__nav` and `.a-shell__main` blocks contain **no** `backdrop-filter` (§3 O7/O12), that `.a-tooltip`'s block declares exactly one `color:` and it is `var(--a-text-primary)`, and that neither `.a-tooltip` nor the header block references `--a-text-muted` or any `--a-state-*` ink (§10.1 ink policy) |

### §10.3 Verify record (filled at build time — never closed without it)

| Step | Command | Result | Exit |
| --- | --- | --- | --- |
| V1 | `PATH="$PATH:$(go env GOPATH)/bin" make check` | build ✓ · vet ✓ · golangci-lint **0 issues** on all 14 modules · boundary OK (14) · all unit tests ✓ | **0** |
| V2 | `DATABASE_URL="postgres://asmita:asmita@localhost:5432/asmita?sslmode=disable" make test-integration` | **41 `ok`**, 0 `FAIL` | **0** |
| V3 | `cd libs/ui && go test -race ./...` | `libs/ui` ok · `libs/ui/internal/oklch` ok, 0 races | **0** |
| V4 | `cd libs/ui && go test -tags dev -run TestGalleryAxe .` | axe-core 4.14.0: **0 violation type(s)** on the rendered gallery | **0** |
| V5 | `make docs-links` | ok — **478 links** checked (class L: 189, class C: 289), 0 dangling (**474**/185 at the first run; +4 from the §13 cross-links) | **0** |
| V6 | `cd libs/ui && go test ./...` (full unit suite, incl. T12/T13/T14/T17) | `libs/ui` ok · `internal/oklch` ok | **0** |
| V7 | re-shoot of the 13 `.playwright-mcp/design-walkthrough/*.png` (**§8 Q6**) | all 13 retaken against the new palette; `00-BEFORE-…png` left untouched | **0** |

**Corrections found and applied during verify (2026-10-26):**

1. **`cmd/asmita/ui_test.go:34` — seed now infeasible.** V1 failed with
   `ValidatePolicies rejected the full 9-key set: … primary_color derivation fails the 020a §5.1
   contrast pairs (infeasible seed)`. The 9-key branding fixture used the same `oklch(35% 0.1 264)`
   seed the §8 Q8 discussion moved to 33% — but that site lives in `cmd/asmita`, **outside** the
   §7 inventory, because the validator there runs against the new `SurfacePage()`. Fixed to
   `oklch(33% 0.1 264)`; §7 gained row **4c** (md + HTML) in the same change.
2. **§6.3 under-specified the test helpers.** The three helpers printed in §6.3 were not enough to
   express T13's assertions (the fill's sRGB and the ink's luminance are both needed). Added
   `hexChannel` + `ratioY` and recorded them in §6.3 — no exported-surface change in `oklch`.

**Independent `implementation-critic` gate (AGENTS.md order: critic → apply → VERIFY).**
Verdict **APPROVED WITH CHANGES**, no blocker: no contract/event/schema/OpenAPI change, no new
dependency, no migration, no PII/secret, module boundary intact, `gofmt -l` empty, `libs/ui` still
zero runtime deps beyond `libs/tenantconfig` and still no `chi`. Nine findings, all in scope, all
applied in this change:

| # | Sev | Finding | Applied |
| --- | --- | --- | --- |
| 1 | major | `020a:240` asserted a "≥3:1 gap between `page` and `surface-2`" the tokens do not provide (recomputed **1.31:1** new, **1.08:1** old); the HTML sibling omitted the sentence entirely | md corrected to the measured pair + a pointer to which §6.1 pairs *do* carry ≥3:1; the same sentence added to `020a…html:404` |
| 2 | major | `020a` §8.4's RenderStyle emission example still showed `#1f376e` / `oklch(35% 0.1 264)` — a seed `Feasible()` now rejects (proved by the V1 failure below) | → `#1a3268` / `oklch(33% 0.1 264)` in md + html; the hex was re-derived from `Parse(...).Hex()` (`feasible=true`), not copied |
| 3 | major | §13's documented sweep no longer returned the **7** rows it printed — `19\.4` was deliberately dropped from the pattern, so rows 6–7 could never match | table reconciled to the close-out re-run (**6** files, `spec.md` gained), a `*.html` sweep added (finding 9), and the `6`/`3` count claims updated |
| 4 | minor | the `020d` sibling entry in `020-design-foundation.md` fell outside the `> ` blockquote; §13's same-change table missed `020-design-foundation.{md,html}` + `spec.md` | prefixes restored; three rows added to the table (md + html) |
| 5 | minor | §7 step 9 ordered verify *before* the critic, contradicting §7's own approval note and AGENTS.md — and §10.3 had been filled before the gate ran | step 9 rewritten to critic → apply → verify; §10.3 re-executed after the corrections (below) |
| 6 | nit | §1 still stated the fixture seed conditionally ("if §8 Q8 = B") although Q8 = B is answered | resolved to `oklch(33% 0.1 264)` in md + html |
| 7 | nit | §7 row 4b cited `style_test.go:298` and a comment at `:294–296` | → `:300` (`func parsePrimary`) and `:296–299` (md + html) |
| 8 | nit | T13 assertion (e) sat inside the `for _, th := range themes` loop while reading only theme-independent keys (`root`/`overlay`/`system`) — it ran twice and read as a per-theme check | moved below the loop with a why-comment; `gofmt`/`vet`/tests green |
| 9 | minor | `025{,a,b}-*.html` carried pre-`020d` preview token snapshots (`p-7 0.17 264`, `info 240`, `surface-page var(--a-n-1)`, `radius-sm 7px`) that a `--include='*.md'` sweep structurally cannot see | §13 gained a `*.html` sweep with product-token terms (so doc-chrome `--radius-sm:7px` never matches); the three snapshots amended; row added to the same-change table |

**Re-verify after those nine findings (2026-10-26) — every §10.3 row re-executed against the
final tree, so this record postdates it:**

| Step | Result | Exit |
| --- | --- | --- |
| V1 `make check` | build ✓ · vet ✓ · golangci-lint **0 issues** · boundary OK · all unit tests ✓ | **0** |
| V2 `make test-integration` | **41 `ok`**, 0 `FAIL` | **0** |
| V3 `go test -race ./...` (`libs/ui`) | both packages ok, 0 races | **0** |
| V4 `go test -tags dev -run TestGalleryAxe .` | **0 violation type(s)** | **0** |
| V5 `make docs-links` | **478 links**, 0 dangling | **0** |
| V6 `go test ./...` (`libs/ui`) | `libs/ui` ok · `internal/oklch` ok | **0** |
| V7 re-shoot | unchanged — no CSS moved after the 16:25–16:27 edits, so the 13 PNGs still show the final tree | **0** |


**V7 method (no repo change):** the dev harness was started with
`cd libs/ui && go test -tags dev -v -run TestGalleryHTTP . -timeout 0`, and the shots were taken by
a throw-away `playwright-core@1.49.0` script in `/tmp/reshoot` driving the **system Chrome**
(`executablePath: /Applications/Google Chrome.app/…`) — `npm`/`npx` never touched this repo. The
original query map was recovered by inspecting the old PNGs first (`01` = default `Asmita` brand,
`03` = `?brand=Northwind`, identical primary, so the brand shot differs by product name only).

**Evidence the new theme is what got photographed** (pixel-sampled from the new PNGs, not assumed):

| probe | value | proves |
| --- | --- | --- |
| light page (right gutter, `01`) | `#f0f2f5` = `n-3` | light page re-point landed |
| light card (inside a card, `01`) | `#ffffff` = `n-0` | `surface-1` is white |
| light header bar (`01`, y=20) | `#fafcfd` | glass fill 0.70 composited over the new page |
| dark page (`02`) | `#010101` = `n-15` | dark ladder base |
| dark header (`02`, y=20) | `#070707` | `oklch(14% 0 0 / 0.8)` over `#010101` in sRGB |
| mobile header (`11`, y=20) | `#ffffff` + `#ced1d6` at y=63 | glass correctly **not** applied below 48rem |
| `11` vs `10` content offset | +573px (original set: +578px) | the nav really opened |

Frame sizes match the original set's *layout* (`1440×…`, `375×…`, `320×…`); the originals measured
1425/360/305 only because that shoot reserved a 15px classic-scrollbar gutter — Playwright's
headless Chrome draws overlay scrollbars, so the re-shoot is full-width.

---

## §11 Grill records

### Round 1 — self-grill (`design-grill`: answers 1–17 + probes P1–P6)

**Priority & scope check**: class = **product** (visual capability) · initial-scope test = user
directive 2026-10-25 serving **UX.1** · criticality = visual-only blast radius, AA risk pre-verified
by test · overlap = none · decision = **now** (logged in §0 and §8 Q4).

**Verdict: REWORK** (1 BLOCKER) → all findings applied → re-run over the changed part only.

| # | Severity | Where / probe | Finding | Disposition |
| --- | --- | --- | --- | --- |
| **F1** | **BLOCKER** | §3 O8, §5.1–§5.3, §9, §10.1 · P4 + P6 | Glass legibility was computed with **linear-light** compositing. CSS composites alpha in gamma-encoded **sRGB** — anchor: 50% black over white is `#808080` = **3.98:1**, which the old method reports as 5.74:1. Every glass number was wrong, and the menu/toast exclusion was justified by a failure that does not exist (`2.67`, "needs α ≥ 0.93") | Recomputed every figure in sRGB (§10.1 tables); alphas **0.68 → 0.70** (light) and **0.85 → 0.80** (dark), both now inside HIG's stated 60–80% fill band; floors restated as **0.682 / 0.732**; O7 re-argued on HIG *Materials* restraint rather than math; T13 rewritten to composite in sRGB; §5.1/§5.2/§9/Q2 corrected; research report §5 corrected in the same change |
| **F2** | MAJOR | §6.1 · Q17 implementability | `Feasible()` was quoted with a **wrong signature** (`func Feasible(primary Color) bool`); the real code is a method `func (c Color) Feasible() bool` with a two-branch body | §6.1 now quotes the real source; only its last line changes |
| **F3** | MAJOR | §6.1 · P4 | `SurfacePage()` has **two production call sites** (`branding.go:139` accent validator, `style.go:68` emission). The doc recorded neither the behaviour change (~9.8% stricter ≥3:1 focus-ring floor for dark seeds) nor the now-unused `white` var, whose deletion the `unused` linter demands | §6.1 adds the call-site table, the rationale, and all four test seeds re-verified still correct; §7 inventory updated to include the `white` deletion. **Round-2 F5/F1 superseded the seed table and the "~9.8%" figure — see the corrected §6.1 above** |
| **F4** | MAJOR | §0b · design-for-extensibility filter | No explicit **seam / default / sealed-because** statement — non-tenant-settability was argued only as a security property | §2.1 added: seams created = none · existing seam = `ui.branding.*` → `RenderStyle` · default = Apple ramp · sealed for 3 named reasons · contract check = nothing versioned changes |
| **F5** | MINOR | §0 · grill §0 preamble | The MILESTONES row was paraphrased rather than restated with *Depends* → *Done when* | §0 now carries the full row (`UX.1` · Depends `UX.0` · *Done when* …) |
| **F6** | MINOR | §13 · P6 | The doc inventory **asserted** other docs quote no values, resting on a narrower claim in the research report | §13 now requires a verification grep over the whole repo; hits are enumerated (`020a` owns the values, `020` quotes them historically) |
| **F7** | MINOR | §5.4 · Q17 minimal diff | `.a-brand { overflow: hidden }` had no consumer — the child span ellipsizes and the flex item cannot overflow | Dropped; `min-width: 0` only, with the reason recorded in §5.4 |
| **F8** | NIT | §6.2 · Q17 | `TestContrast` was re-invented instead of quoting the existing block | §6.2 now quotes it verbatim (round-2 F14 corrected the citation to lines **80–82**) |

**Probes**: P1 tenancy/RLS **N/A** (no SQL) · P2 branch-equivalence **N/A** (no branches) · P3
error taxonomy **pass** (no new error; `oklch.Parse` untouched, alpha read test-locally) ·
P4 call-site feasibility **fail → F2, F3** · P5 read/write symmetry **N/A** · P6 reconciliation
sweep **fail → F1 (research §5), F6** (`white`/`19.4`/token values confined to `oklch.go`,
`oklch_test.go`, `020a` and this doc).

**Q16 task check**: serves `UX.1` (Depends `UX.0`, both `[x]`) — an amendment to a completed
row's artefact, not a new task.

### Round 2 — independent critic (`design-critic`, quote-backed)

**Verdict: REWORK** — 14 findings (1 BLOCKER · 3 MAJOR · 9 MINOR · 1 NIT). Every finding below was
**re-verified against the code before it was applied** (probe: a transient `oklch` test that ran the
package's own `Contrast`/`Derive`, deleted after use).

| # | Sev | Section | Finding (as raised) | Disposition |
| --- | --- | --- | --- | --- |
| **F1** | **BLOCKER** | §6.1(b), §2.1, §7, §11 | Moving `Feasible()` to `SurfacePage()` (`n-3`) drops the default fixture seed `oklch(35% 0.1 264)`'s `p-7` from **3.235** to **2.880** → `Feasible()` flips false and seven test functions break, contradicting §6.1's "no test seed sits in the window" and §7's "leaves `go test` green" | **Confirmed by probe** (`Contrast(p-7, n-3) = 2.880`; boundary `L=0.33 → 3.116`). §6.1 rewritten with the real table + a ⚠ block; the decision is escalated to **§8 Q8** (A keep `white` / **B recommended** move six fixtures to `33%` / C lower the gate = rejected) |
| **F2** | MAJOR | §10.1 dark, §9 | 11 of the 23 dark rows were wrong (`20.05→18.62`, `11.99→14.25`, `13.66→11.19`, `10.00→5.30`, `4.02→4.05`, `4.13→13.25`, `5.54→4.22`, `3.86→3.23`, `8.87→10.45`, `5.54→4.96`, `9.80→8.98`, `11.10→9.80`, `6.27→8.24`, `1.40→1.31`, `1.17→1.08`) — re-measured against the real `oklch.Contrast` | **Applied** — the whole dark paragraph replaced, with `secondary/s1` (10.39) and the method note added; every value re-derived from `libs/ui/internal/oklch` |
| **F3** | MAJOR | §3 O2 option C | The rejection "Fails AA: 3.05 / 4.23" was wrong — measured **3.527** (`n-9`) and **5.211** (`n-8`), so option C *clears* AA once the same muted ripple applies | **Applied** — O2/C re-written with the real figures and honestly re-rejected on **hierarchy** (s1→s2 falls 9pt → 6.7pt), and surfaced to the user as **§8 Q9** instead of being silently closed |
| **F4** | MAJOR | §10.2 T17 | `strings.Count(css, "backdrop-filter: blur(") == 3` is unsatisfiable — the `-webkit-` twins share the substring, so it reads **6** | **Applied** — §6.3 gains `countBackdropBlur` (skips a preceding `-`) and T17 now asserts through it, stating the naive count is 6 |
| **F5** | MINOR | §6.1 seed table | Rows 1–4 wrong (`1.12/1.02 → 1.212/1.079`, `5.33/4.85 → 7.574/6.742`, `Y 0.906 → 0.8847`, `~9.8% → 11.0%`, `L=0.45 ~4.8 → 6.742`), and row 3's "p-7 ≈ 5.03" is the actual F1 failure | **Applied** — table re-measured, the stricter-floor derivation rewritten as `(0.8847+0.05)/1.05 = 0.890`, §6.2's `TestIsDarkAndAccentFloor` note corrected |
| **F6** | MINOR | §3 O5 | `#007AFF` `3.94 → 4.015`; `L=0.55` `4.98 → 4.94`; `L=0.60` `3.70 → 4.00` (conclusions unchanged) | **Applied** — with the chroma basis stated so the sweep is reproducible |
| **F7** | MINOR | §3 O7/O8, §9 | Anchor was quoted 3.95 (**3.98**); worst-in-theme was 4.75/5.81 (**4.74/5.83**) | **Applied** in all four places |
| **F8** | MINOR | §0/§1/§9/§3 O3/O4 | "all **35** pairs" — the test has 11 + 4 = 15 pairs × 2 themes = **30 assertions** | **Applied** at all five occurrences |
| **F9** | MINOR | §6.3 / T14 | `cssBlock` (`static_test.go:228`) stops at the first `}`, so it cannot read `.a-shell__nav`'s rule out of the ≥48rem media block | **Applied** — §6.3 adds a depth-aware `cssBlockDepth`/`ruleIn`; T14 and T17 now name it |
| **F10** | MINOR | §1, §7 | Under-counts the new tests as two | **Applied** — §1 lists all three; §7 rows 5/6 name them |
| **F11** | MINOR | §5.1 | "Replace two declarations" — it is three (`background`, `border`, `box-shadow`) + 2 new lines | **Applied**, and §7 row 2 corrected for modal *and* tooltip |
| **F12** | MINOR | §10.1 light, §3 O11 | Four light status rows wrong (`9.28→9.16`, `8.81→8.69`, `9.03→8.99`, `5.03→4.96`) | **Applied** in §10.1 and O11 |
| **F13** | MINOR | §13 | The sweep's claims were wrong (the `032b` hit is `0.17 264` at `:1145`; `19\.4` matches only `v4.19.4` noise) and it left the research-report amendment unasked | **Applied** — the sweep was re-run and all **7** hits classified in a table, `19\.4` dropped from the pattern with the reason; the read-only-research question is escalated to **§8 Q10** |
| **F14** | NIT | §6.2, §6.3, §4.3, §4.5, §7 | Line drift: `style_test.go` imports are 3–10 (not 1–9); the quoted block is 80–82 (not 79–82); §4.5 is **8** changed lines (not 7); radii are *already* at `base.css:133–137` (the "after shadows" clause belongs to the material block at 168); the stale `parsePrimary` comment at `style_test.go:294–296` was not inventoried | **Applied** in all six places; §7 gained row 4b |

**Round 2 explicitly confirmed correct** (so round 1 is not re-opened): the sRGB correction and every
glass table/floor/alpha; the §6.1 and §6.2 source quotes and call-site table; §2.1's seam block; the
O1/O2 ripple arithmetic; the light core rows (14.25 · 8.92 · 6.62 · 16.00 · 10.01 · 7.44 · 3.51 ·
3.31 · 5.45 · 6.12 · 10.18); every `components.css` line citation; the absence of any existing
`backdrop-filter`/`prefers-*`; the 61px + 12px = 73px nav offset; and the governance sections
(§0 preamble, §2 constraints, §8 questions, §10 test plan, §12 rollback, §13 same-change docs).
Probes P2 (branch-equivalence), P3 (error taxonomy) and P5 (read/write symmetry) all pass.

### Round 3 — re-grill over the changed part (round-2 corrections)

**Verdict: APPROVED WITH CHANGES** — 2 findings, both NIT/quote-fidelity, **no blocker, no MAJOR,
no new numeric error**. (Round 2's independent `design-critic` session was unavailable at re-grill
time — provider limit/DNS — so this pass was run as a mechanical cross-check against the code:
every count claim, every cross-section number, every `file:line` citation re-verified one by one.)

| # | Sev | Where | Finding | Disposition |
| --- | --- | --- | --- | --- |
| **R3-F1** | MINOR | §6.1(b) | The block introduced as "Real current source, quoted" actually read `return Contrast(ramp["p-7"], SurfacePage()) >= 3.0   // was: white` — i.e. it already contained the change plus an inline annotation, so it was **not** the real current source | **Applied** — now quoted verbatim (`…, white) >= 3.0`) with the one-line edit shown separately |
| **R3-F2** | NIT | §6.1(c) | The `white` var's doc comment was quoted as `// reference for the focus-ring pair (U12/020a §5.1).`; the real second line is `// reference for focus-ring/derivation feasibility checks.` | **Applied** — quote corrected to the real text |

**Cross-checks that passed** at review time, **re-verified against the built tree (2026-10-26)**:
`SurfacePage` comment at `oklch.go:216–218` / `func` at `:219` (the §6.1 edit shifted it from the
pre-build `220–222`); `Feasible` at `:208–214`; `var white` **deleted** — it no longer exists at the
pre-build `:168–170`; `oklch_test.go:80–82` is the `17.28` assertion with the `19.4` history in its
comment; `style_test.go` imports span `3–12` (grew by `math`/`strconv`); `cssBlock` at
`static_test.go:282` (the new tests push it down); §10.3 is filled V1–V7 — **no pending row
remains** ✓;
"3.95" and every `19.4` / `v4.19.4` occurrence appears only in a correction, quote or sweep context ✓;
the stale round-0 figures (`35 pairs`, `11.13`, `4.62`, `2.67`, `α ≥ 0.93`) survive only inside the
"Retracted from round 0" note ✓; count claims agree across sections (`30 assertions` ×5, `seven test
functions`, `six fixture`/`6 call sites`, `three new tests`, `6` + `3` sweep files, `13` screenshots,
`4.74`/`5.83`, floors `0.682`/`0.732`, alphas `0.70`/`0.80`, seed `2.880`/`3.116`, `0.8847`/`0.890`/11.0%,
`61`+`12`=`73px`) ✓.

---

## §12 Rollback & consequences

- **Rollback**: revert the single commit — `base.css`, `components.css`, `oklch.go`,
  `oklch_test.go`, `static_test.go`, `style_test.go`, plus §13's doc set (the research correction +
  `020a`/`020c`/`020d` each md **and** html = 7, + `MILESTONES.md`), **+ 3 more fixture files if
  §8 Q8 = B** (`branding_test.go`, `template_test.go`, `gallery_dev_test.go`), and the 13 re-shot
  PNGs. No schema, no migration,
  no event, no API, no template, no dependency: nothing else can be left behind.
- **Tenant-visible**: any tenant whose branding *overrides* a `p-*` step keeps its own ramp (their
  `Derive()` output is emitted over ours); only the built-in default changes. `ui.branding.*` keys
  are unaffected.
- **Downstream docs**: `020a` §4/§5 and `020c` §3/§6 quote the old values — amended in the same
  change (§13); `spec.md` gained a §7 register row (a pointer, no quoted token) and `020b`
  quotes **no** token values (grep-verified) → no further edit.
- **`.playwright-mcp/design-walkthrough/` (13 images)** goes stale → re-shot (§8 Q6).

---

## §13 Same-change docs & artefacts

**Verification sweep (required before close — this replaces any assumption):**

```sh
# every doc that quotes a value 020d changes must be amended or proven clean.
# NOTE: the pattern deliberately drops a bare `19\.4` — in .md files it matches
# only `v4.19.4` in the 2026-10-07 research reports (version noise); the single
# real `19.4` is a Go assertion at libs/ui/internal/oklch/oklch_test.go:80 (§6.2).
grep -rln --include='*.md' \
  -e 'surface-page' -e '0\.17 264' -e '0\.12 264' -e 'radius-sm' \
  -e 'hue 264' -e 'n-14' docs/ ARCHITECTURE.md
```

**The 6 files this returns on the close-out re-run (2026-10-26), classified:**

| file | why it matched | disposition |
| --- | --- | --- |
| `docs/designs/UX-design/020a-design-tokens.md` | owns the ramp/semantic tables being amended | **amended** (§13) |
| `docs/designs/UX-design/020d-apple-theme-and-material.md` | this doc | n/a |
| `docs/research/2026-10-25-technical-apple-theme-liquid-glass.md` | this design's stated input | **corrected** (§8 Q10) |
| `docs/designs/UX-design/020-design-foundation.md:256,259` | records the *pre-correction* F1 history (`--a-surface-page`, `n-14`) | **left as history** — no edit |
| `docs/designs/M2-authentication/032b-ui-foundation.md:1145` | `oklch(0.5 0.17 264)` in a `Parse` example — unrelated to the ramp | **clean** |
| `docs/designs/UX-design/spec.md:306` | the `020d` amendment-register row this change added (`hue 264→257`) | **this change** — clean (pointer, not a quoted token) |

The two `v4.19.4` research rows from the drafting-time run are gone: `19\.4` was deliberately
dropped from the pattern (see the NOTE), so a record that no longer reproduces is not kept.

```sh
# HTML companions embed their own preview snapshot, so sweep them too — with the
# `a-` prefixed product tokens, so the companion's own doc-chrome variable
# (`--radius-sm:7px`, NOT `--a-radius-sm`) never matches.
grep -rln --include='*.html' \
  -e 'a-p-7:oklch(62% 0.17 264)' -e 'a-info:oklch(52% 0.14 240)' \
  -e 'a-radius-sm:7px' -e 'a-surface-page:var(--a-n-1)' docs/
```

**The 3 files this returned before the change** (implementation-critic finding C9) —
`025-audit-and-states.html`, `025a-audit-viewer.html`,
`025b-error-empty-loading-states.html` — each embeds a reduced pre-`020d` token snapshot in its
four `:root` / `[data-theme]` preview blocks. **Amended**: brand ramp `p-1`/`p-7…p-11` → hue 257,
`info` 240 → 257 (light + dark), light `surface-page` `n-1` → `n-3` / `surface-1` `n-2` → `n-0` /
`surface-2` `n-4` → `n-2`, dark surfaces → `n-13`/`n-12` (16%/25%), radii 7/12 → 4/8. Values only:
the previews keep their 020-era token *names* and their own doc-chrome CSS, which is not part of
the `020a` contract. It now returns **0** files.

Re-run at build time and add any new hit to this table before closing.

| Artefact | Change |
| --- | --- |
| `docs/research/2026-10-25-technical-apple-theme-liquid-glass.md` | **§5 glass math corrected in this change** — the report is this design's stated input, so leaving linear-light numbers in it would propagate the round-1 BLOCKER (§11 F1) |
| `docs/designs/UX-design/020a-design-tokens.md` + `.html` | §4.2 ramp table, §4.4 radii + new §4.5 material, §5 semantics tables (light + both dark), §7 colour-mode note, §12 test-plan additions, "Amended by 020d" pointer |
| `docs/designs/UX-design/020c-layout-shells.md` + `.html` | §3 header/nav rules, §6 responsive contract, "Amended by 020d" pointer |
| `docs/designs/UX-design/020-design-foundation.md` + `.html` | the umbrella's sibling index + breadcrumb/child card gain the `020d` entry (§13) |
| `docs/designs/UX-design/spec.md` | built-against line, §1.2 owner row, §2 reading order, §7 register row (§13) |
| `docs/designs/UX-design/025{,a,b}-*.html` | preview token snapshots updated to the `020d` values (§13) |
| `docs/designs/UX-design/020d-apple-theme-and-material.md` + `.html` | this doc (source of truth + sibling via `html-artifact`) |
| `.playwright-mcp/design-walkthrough/*.png` | re-shoot (13) |
| `MILESTONES.md` | one-line status note under the UX track (no row change — §8 Q4) |
| `docs/STRUCTURE.md` | **no change** — no dependency, no module, no env var |
