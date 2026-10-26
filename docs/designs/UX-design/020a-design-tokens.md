# 020a — Design tokens & theming

> **Status**: `APPROVED` (2026-10-16 — UX.1; approved by user 2026-10-16; Q1 + Q2 resolved).
> **Part**: UX (`docs/designs/UX-design/`) · **Milestone task**: `UX.1` · **Depends**: `UX.0`
> (`019`, approved 2026-10-16) · **Done when** (contributes): token spec in `docs/designs/UX-design/`.
> **Parent**: [`020-design-foundation.md`](020-design-foundation.md) (shared decisions S1–S7).
> **Feeds**: `020b` (components read these tokens), `020c` (shells consume `Branding`).
> **Amended by**: [`020d-apple-theme-and-material.md`](020d-apple-theme-and-material.md) (2026-10-26) — brand ramp hue 264→257, radii `2/4/6`→`4/8/12`, light page/card re-point (`n-3`/`n-0`), the dark surface ladder (`n-13`/`n-12`), `info` hue 240→257 and the new **§4.5 Liquid Glass material** tokens. The tables below are already amended.
> **Companion**: `020a-design-tokens.html` (same dir) at review time.
> **Research**: `R` = `docs/research/2026-10-16-technical-ui-tokens-components-and-rendering.md`
> (§1 token architecture, §5 custom-CSS isolation).
> **Related**: `019` §5.7 (branding + custom-CSS guardrails), `00-global/017`
> (`Registry.RegisterPolicy`), `00-global/018` (cache/resolution), `M5.1` (sanitizer build).

---

### Why We're Building This

#### Problem statement
There is no color, type, space, or elevation contract in the repo — the `M2.1` stub has none. Three
surfaces (`M2.5`, `M5.1`, `M5.5`) and every wireframe (`UX.2`–`UX.5`) need one shared vocabulary of
visual values, and — because Asmita is multi-tenant SaaS — a **per-tenant branding** capability whose
output is provably WCAG-AA regardless of the tenant's chosen colors. Tenant-authored CSS is also a
known credential-harvesting vector (`R` §5), so the token/branding surface must be a **closed,
validated set**, not free CSS.

#### Value
A single three-tier token contract (primitive → semantic → component) makes the visual language a
*published API*: components consume only semantic tokens, so dark mode and per-tenant branding are
re-colourings of one namespace, and accessibility is a property of the token pairs (verified in Go),
not a per-page audit. It directly serves `UX.1`'s deliverables and the UX proof gate.

#### Criticality & priority
- **Blast radius if absent/wrong:** every page inherits the token namespace; renaming a semantic
  token later is a cross-page breaking change. A weak branding/custom-CSS control is a
  **cross-tenant security defect** (CVE-2026-86738 pattern).
- **Priority:** **product**, part of `UX.1` (`019`→`UX.1`), **now** — it is the foundation `020b`
  depends on. Design-only, parallel-safe with Parts 2–3.
- **Task id + Depends → Done when:** `UX.1` · `UX.0` → token spec in `docs/designs/UX-design/`.

---

### 1. Scope

#### 1.1 In scope
- The **three-tier token model** and the exact CSS custom-property names (primitive, semantic,
  component) — §3–§6.
- The **light + dark palettes** in OKLCH with sRGB-hex fallbacks — §4–§7.
- The **per-tenant branding seam**: the closed slot set, the `017` config keys, the Go `Branding`
  type, and the **server-side contrast-derivation algorithm** — §8.
- The **custom-CSS control spec** (Layer 2): parse → allowlist → scope → nonce — §9.
- The **enumerated test plan** — §12.

#### 1.2 Out of scope (deferred)
- Component markup/state matrices → `020b`. Shells → `020c`. Page wireframes → `UX.2`–`UX.5`.
- The sanitizer *implementation* (code) → `M5.1` (`020a` fixes the control spec it must satisfy).
- Font *files* (we ship a system stack; a tenant may set a font-family name only) — no webfont
  hosting in v1.

---

### 2. Constraints (inherited)
- **No-build policy** (S3): tokens are hand-authored CSS in `libs/ui`, not generated DTCG JSON.
- **`libs/ui` may import only libs** (S2) → it may import `libs/tenantconfig` (for the `Effective`
  read), but **not** any module `contract`. Consumers pass `Effective` in; `libs/ui` returns HTML.
- **WCAG 2.2 AA** (`R` §2) is the pairing target.
- **Per-tenant CSP is not used** (S5/`019` §5.7): a nonce'd `<style>` is permitted under the shared
  strict CSP; custom CSS never reaches auth pages A1–A16.

---

### 3. Token model (three tiers)

```
primitive   --a-p-9            raw OKLCH scale steps; theme-independent literals
   │
   ├─ semantic   --a-color-action        the ONLY public surface; components use these
   │                  │
   └─ component      --a-button-fill       optional convenience aliases; must resolve to semantic
```

- **Tier 1 `--a-<scale><n>`** (e.g. `--a-p-9`, `--a-n-7`): literal values. Never referenced by
  components directly.
- **Tier 2 `--a-<role>`** (e.g. `--a-color-action`, `--a-surface-1`): the public API. Components
  read **only** these. Dark mode and tenant branding override **this tier only**.
- **Tier 3 `--a-<component>-<prop>`** (e.g. `--a-button-fill`): thin aliases (`--a-button-fill:
  var(--a-color-action)`) so a component can diverge without a new semantic token. Must resolve to a
  semantic token (or a non-color primitive such as size/space).

Naming follows the DTCG three-tier convention but the delivered artifact is CSS custom properties
(S3). `{alias}` references in the *design tables* map to `var(--…)` in CSS.

**Delivery in CSS layers** (S7):

```css
@layer reset, tokens, base, components, utilities;
```

---

### 4. Primitive tokens (tier 1)

Colour primitives are OKLCH (`R` §1); every colour token also emits an **sRGB-hex fallback line**
first for pre-2025 browsers. Non-colour primitives (space, radius, type, motion) are unitless/`rem`.

#### 4.1 Neutral ramp `--a-n-0 … --a-n-15` (hue 264, near-achromatic)

The ramp is a single light→dark scale; **light and dark modes pick different steps** (§5). Steps are
chosen so three text levels (primary/secondary/muted) and the control border each clear their WCAG
threshold on the *page* surface in their theme (verified in §12 T2/T3).

| Token | OKLCH | | Token | OKLCH |
| --- | --- | --- | --- | --- |
| `--a-n-0` | `oklch(100% 0 0)` | | `--a-n-8` | `oklch(70% 0.01 264)` |
| `--a-n-1` | `oklch(99.4% 0.002 264)` | | `--a-n-9` | `oklch(60% 0.012 264)` |
| `--a-n-2` | `oklch(98% 0.003 264)` | | `--a-n-10` | `oklch(45% 0.014 264)` |
| `--a-n-3` | `oklch(96% 0.004 264)` | | `--a-n-11` | `oklch(38% 0.014 264)` |
| `--a-n-4` | `oklch(93% 0.005 264)` | | `--a-n-12` | `oklch(25% 0.012 264)` |
| `--a-n-5` | `oklch(90% 0.006 264)` | | `--a-n-13` | `oklch(16% 0.010 264)` |
| `--a-n-6` | `oklch(86% 0.007 264)` | | `--a-n-14` | `oklch(10% 0.008 264)` |
| `--a-n-7` | `oklch(80% 0.008 264)` | | `--a-n-15` | `oklch(6% 0.006 264)` |

> Why `--a-n-10` is 45% (not 50%): at `oklch(50%…)` the muted-text/white pair sits **at or just under
> the 4.5:1 floor** — too close to ship blind. 45% clears it with margin; T2/T3 are the authority if
> the seed moves again (the value was corrected during the self-grill).

#### 4.2 Brand ramp `--a-p-1 … --a-p-12` (hue **257**, seed — *amended by 020d*)

| Token | OKLCH | Token | OKLCH |
| --- | --- | --- | --- |
| `--a-p-1` | `oklch(97% 0.014 257)` | `--a-p-7` | `oklch(62% 0.197 257)` |
| `--a-p-2` | `oklch(94% 0.028 257)` | `--a-p-8` | `oklch(55% 0.186 257)` |
| `--a-p-3` | `oklch(90% 0.047 257)` | `--a-p-9` | `oklch(50% 0.17 257)` |
| `--a-p-4` | `oklch(85% 0.071 257)` | `--a-p-10` | `oklch(45% 0.153 257)` |
| `--a-p-5` | `oklch(78% 0.107 257)` | `--a-p-11` | `oklch(38% 0.13 257)` |
| `--a-p-6` | `oklch(70% 0.151 257)` | `--a-p-12` | `oklch(28% 0.098 257)` |

> **Amended by 020d §4.2** — hue 264 → **257** (Apple systemBlue `oklch(60.3% 0.218 257.4)`) and
> chroma re-tabulated at **95% of the sRGB in-gamut ceiling** at each L, so every step renders
> exactly as authored instead of being clamped. The neutral ramp stays hue 264.

#### 4.3 Status ramps (seed values; each has a solid + subtle + text step, per theme)

| Family | theme | solid | subtle bg | text-on-subtle |
| --- | --- | --- | --- | --- |
| success (h150) | light | `oklch(48% 0.12 150)` | `oklch(96% 0.03 150)` | `oklch(34% 0.09 150)` |
| success | dark | `oklch(58% 0.13 150)` | `oklch(24% 0.05 150)` | `oklch(80% 0.09 150)` |
| warning (h80)  | light | `oklch(70% 0.15 80)`  | `oklch(97% 0.04 80)`  | `oklch(38% 0.09 80)`  |
| warning | dark | `oklch(78% 0.15 80)`  | `oklch(26% 0.05 80)`  | `oklch(85% 0.10 80)`  |
| danger (h25)   | light | `oklch(52% 0.19 25)`  | `oklch(96% 0.03 25)`  | `oklch(40% 0.16 25)`  |
| danger | dark | `oklch(62% 0.19 25)`  | `oklch(24% 0.06 25)`  | `oklch(80% 0.10 25)`  |
| info (h**257**) | light | `oklch(52% 0.14 257)` | `oklch(96% 0.03 257)` | `oklch(38% 0.12 257)` |
| info | dark | `oklch(62% 0.14 257)` | `oklch(24% 0.05 257)` | `oklch(80% 0.08 257)` |

> `info` moved 240 → 257 with the brand ramp (**020d §4.3**) so the family reads as one palette;
> success/warning/danger keep their hues.

#### 4.4 Non-colour primitives

| Scale | Tokens | Values |
| --- | --- | --- |
| **Space** `--a-space-<n>` | 0,1,2,3,4,5,6,8,10,12,16 | `0, .25rem, .5rem, .75rem, 1rem, 1.25rem, 1.5rem, 2rem, 2.5rem, 3rem, 4rem` (4px base) |
| **Radius** `--a-radius-<n>` | none,sm,md,lg,full | `0, 4px, 8px, 12px, 9999px` (*amended by 020d — Apple continuous-corner scale)* |
| **Type family** | `--a-font-sans`, `--a-font-mono` | system-ui stack; `ui-monospace, SFMono-Regular, Menlo, Consolas, monospace` |
| **Type size** `--a-text-<n>` | xs,sm,base,lg,xl,2xl,3xl | `.75rem, .8125rem, .875rem, 1rem, 1.125rem, 1.5rem, 1.875rem` |
| **Line height** | `--a-leading-tight`, `--a-leading-normal` | `1.25, 1.5` |
| **Weight** | `--a-weight-normal`, `--a-weight-medium`, `--a-weight-bold` | `400, 500, 650` |
| **Border width** | `--a-border-w` | `1px` |
| **Elevation** `--a-shadow-<n>` | 1,2,3 | subtle, minimal (self-host aesthetic prefers 1px borders; shadows are rare): `0 1px 2px oklch(0% 0 0 / .06)` etc. |
| **Motion** `--a-duration-<n>` | 0,fast,base,slow | `0ms, 90ms, 150ms, 250ms` |
| **Easing** | `--a-ease-standard`, `--a-ease-out` | `cubic-bezier(.2,0,0,1)`, `cubic-bezier(0,0,.2,1)` |
| **Z-index** `--a-z-<n>` | base,dropdown,sticky,overlay,modal,toast | `0, 100, 200, 300, 400, 500` |

#### 4.5 Liquid Glass material (new — *added by 020d*)

One functional layer, `var()`-only, **platform-owned** (not tenant-settable, so the legibility floor
cannot be weakened). Alphas are the sRGB-composited floors of `020d` §3 O8 plus margin.

| Token | `:root` (light) | dark |
| --- | --- | --- |
| `--a-shell-header-h` | `calc(var(--a-space-3) * 2 + 2.25rem + var(--a-border-w))` (= **61px**) | *inherited* |
| `--a-glass-blur` | `24px` | *inherited* |
| `--a-glass-saturate` | `1.4` | *inherited* |
| `--a-glass-fill` | `oklch(100% 0 0 / 0.7)` | `oklch(14% 0 0 / 0.8)` |
| `--a-glass-fill-strong` | `oklch(100% 0 0 / 0.92)` | `oklch(14% 0 0 / 0.94)` |
| `--a-glass-stroke` | `oklch(100% 0 0 / 0.6)` | `oklch(100% 0 0 / 0.16)` |
| `--a-glass-edge` | `inset 0 1px 0 oklch(100% 0 0 / 0.7)` | `inset 0 1px 0 oklch(100% 0 0 / 0.12)` |
| `--a-glass-shadow` | `0 10px 30px oklch(0% 0 0 / 0.18)` | `0 10px 30px oklch(0% 0 0 / 0.5)` |

Blur/saturate are declared in `:root` **only**; the five colour/shadow tokens are re-declared
verbatim-identically in `[data-theme='dark']` and `[data-theme='system']`. Consumed by
`020d` §5: header (≥48rem), modal/confirm inner, tooltip — menu/toast/nav stay opaque.

---

### 5. Semantic tokens (tier 2 — the public API)

Only these are referenced by `020b` components. Values are `var()` aliases to primitives, re-pointed
per theme.

Dark mode **inverts the ramp direction**: surfaces pick *dark* steps (high index), text picks
*light* steps (low index).

| Semantic token | Light | Dark |
| --- | --- | --- |
| `--a-surface-page` | `var(--a-n-3)` | `var(--a-n-15)` |
| `--a-surface-1` | `var(--a-n-0)` | `var(--a-n-13)` |
| `--a-surface-2` | `var(--a-n-2)` | `var(--a-n-12)` |
| `--a-surface-hover` | `var(--a-n-4)` | `var(--a-n-12)` |
| `--a-surface-selected` | `var(--a-p-3)` | `var(--a-p-12)` |
| `--a-text-primary` | `var(--a-n-12)` | `var(--a-n-3)` |
| `--a-text-secondary` | `var(--a-n-11)` | `var(--a-n-7)` |
| `--a-text-muted` | `var(--a-n-10)` | `var(--a-n-8)` |
| `--a-text-disabled` | `var(--a-n-7)` | `var(--a-n-11)` |
| `--a-text-inverse` | `var(--a-n-0)` | `var(--a-n-13)` |
| `--a-text-link` | `var(--a-p-11)` | `var(--a-p-5)` |
| `--a-border-subtle` | `var(--a-n-6)` | `var(--a-n-11)` |
| `--a-border-control` | `var(--a-n-9)` | `var(--a-n-9)` |
| `--a-border-strong` | `var(--a-n-11)` | `var(--a-n-7)` |
| `--a-color-action` | `var(--a-p-9)` | `var(--a-p-8)` |
| `--a-color-action-hover` | `var(--a-p-10)` | `var(--a-p-7)` |
| `--a-color-action-active` | `var(--a-p-11)` | `var(--a-p-6)` |
| `--a-color-action-subtle` | `var(--a-p-1)` | `var(--a-p-12)` |
| `--a-color-on-action` | *(derived — §8.4)* `var(--a-n-0)` default | `var(--a-n-0)` |
| `--a-focus-ring` | `var(--a-p-7)` | `var(--a-p-4)` |
| `--a-focus-ring-offset` | `var(--a-surface-page)` | `var(--a-surface-page)` |
| `--a-selection-bg` | `var(--a-p-2)` | `var(--a-p-11)` |
| `--a-overlay` | `oklch(0% 0 0 / .5)` | `oklch(0% 0 0 / .65)` |
| `--a-glass-*` (§4.5) | light fill/stroke/edge/shadow | dark fill/stroke/edge/shadow |
| `--a-state-success` / `-subtle` / `-text` | §4.3 light | §4.3 dark |
| `--a-state-warning` / `-subtle` / `-text` | §4.3 light | §4.3 dark |
| `--a-state-danger` / `-subtle` / `-text` | §4.3 light | §4.3 dark |
| `--a-state-info` / `-subtle` / `-text` | §4.3 light | §4.3 dark |

> **Amended by 020d §5** — light page moves `n-0`→`n-3` and `surface-1` `n-1`→`n-0` (the light
> page becomes a tinted *grouped* background and cards become white — the Apple inset-grouped
> arrangement); light `surface-selected` `p-1`→`p-3` for a visible selection on that white card.
> Dark: `surface-1` `n-14`→`n-13`, `surface-2`/`hover` `n-13`→`n-12`, `text-muted` `n-9`→`n-8`,
> `border-subtle` `n-13`→`n-11`. Every pair in §5.1 was re-measured (`020d` §10.1); the dark
> `page`↔`surface-2` pair opens from **1.08:1** (old `n-15`/`n-13`) to **1.31:1** (new
> `n-15`/`n-12`) — a visibly clearer step, but still **under 3:1**, so it is a *ladder* claim,
> not a contrast guarantee. The ≥3:1 obligations in §6.1 are `border-control`, `focus-ring` and
> `color-action`, none of which this pair is.
>
> Action hover/active **lighten** in dark mode (`p-8→p-7→p-6`) and darken in light mode — the
> direction is inverted so "hover" always increases contrast against the surface.

#### 5.1 Mandatory contrast pairs (asserted in the test plan §12)

| Foreground | Background | Min ratio | WCAG |
| --- | --- | --- | --- |
| `--a-text-primary` | `--a-surface-page` / `-1` | 4.5:1 | 1.4.3 |
| `--a-text-secondary` | `--a-surface-page` | 4.5:1 | 1.4.3 |
| `--a-text-muted` | `--a-surface-page` | 4.5:1 | 1.4.3 |
| `--a-color-on-action` | `--a-color-action` | 4.5:1 | 1.4.3 |
| `--a-text-link` | `--a-surface-page` | 4.5:1 | 1.4.3 |
| `--a-border-control` | adjacent surface | 3:1 | 1.4.11 |
| `--a-focus-ring` | adjacent surface | 3:1 | 1.4.11 / 2.4.11 |
| `--a-color-action` (fill) | `--a-surface-page` | 3:1 | 1.4.11 |
| `--a-color-action-hover` / `-active` | `--a-surface-page` | 3:1 | 1.4.11 |
| each `--a-state-*-text` | its `-subtle` bg | 4.5:1 | 1.4.3 |

> Seed values are chosen to satisfy these; the Go contrast test (§12) is the authority and fails the
> build if any pair regresses.

---

### 6. Component tokens (tier 3 — examples; full set in `020b`)

```css
@layer tokens {
  :root {
    --a-button-radius: var(--a-radius-md);
    --a-button-height: 2.25rem;      /* 36px ≥ 24×24 target (2.5.8) */
    --a-button-fill: var(--a-color-action);
    --a-button-text: var(--a-color-on-action);
    --a-input-border: var(--a-border-control);
    --a-input-radius: var(--a-radius-sm);
    --a-focus-width: 2px;
    --a-focus-offset: 2px;
  }
}
```

Component tokens **must** resolve to a semantic token **or** a non-colour primitive (size/space/time
literals like `2.25rem` are allowed — the rule binds *colour* tokens so branding/dark mode always
reach them; enforced by review). `--a-button-height: 2.25rem` is a size literal, which is why it is
permitted.

---

### 7. Dark mode

- Activated by `[data-theme="dark"]` on `<html>` (tenant `color_mode` = dark), or, for
  `color_mode: system`, by `@media (prefers-color-scheme: dark)` mapping `[data-theme="system"]`.
- Dark mode re-points **only the semantic tier** (§5) — geometry/composition never change (`R` §1).
- Base surface is deep-gray (`--a-n-15`), not pure black; elevation increases lightness (`R` §1).
- `prefers-reduced-motion: reduce` collapses all `--a-duration-*` to `0ms` (2.3.3).
- **020d §4.5**: the Liquid Glass tokens are theme-*independent* — `--a-glass-blur` /
  `--a-glass-saturate` / `--a-shell-header-h` live in `:root` only, while the five
  `--a-glass-fill|fill-strong|stroke|edge|shadow` tokens are re-declared in **both** dark
  selectors with identical values (asserted by `TestDarkBlockAndBaseTokenParity`).

---

### 8. Per-tenant branding seam (Layer 1, `019` §5.7)

#### 8.1 Closed slot set (the only tenant-settable branding)

| Key (`directory.tenant_config`) | Type | Validation (register-time) | Default |
| --- | --- | --- | --- |
| `ui.branding.product_name` | string | ≤ 40 chars, no control chars; escaped on render | `"Asmita"` |
| `ui.branding.logo_url` | string | **same-origin path** (`/…`) or `data:`; ≤ 512 chars; remote `https://` **rejected** (F1) | `""` (mark only) |
| `ui.branding.logo_dark_url` | string | as `logo_url` (optional) | `""` |
| `ui.branding.favicon_url` | string | as `logo_url` | `""` (built-in) |
| `ui.branding.primary_color` | string (oklch) | must parse as `oklch(L% C H)`; §8.3 | `--a-p-9` seed |
| `ui.branding.accent_color` | string (oklch) | as above (optional) | `""` |
| `ui.branding.color_mode` | enum | `light` \| `dark` \| `system` | `system` |
| `ui.branding.font_family` | string | ≤ 80 chars; allowlisted charset (no `;{}()`); appended, system stack retained as fallback | `""` |
| `ui.branding.custom_css` | string | ≤ 4096 chars, no control chars. **Register-time validation is structural only** — the §9 sanitizer runs on the **write path in `M5.1`** before persist (F4) | `""` |

All 9 keys are registered via `Registry.RegisterPolicy(tenantconfig.Policy{Key, Default, Decode,
Validate, Describe})` (S4), owned by `G1` in the same change that first consumes them:
`Decode` parses the typed value (string/enum/oklch), `Validate` fails closed on an invalid value.
Unknown keys fail closed (`017`).

> **F1 rationale (images vs CSP):** S6 sets `img-src 'self' data:`. A remote `https://` logo would be
> blocked by CSP and would let a tenant cause an outbound fetch (tracking/exfil). So branding images
> are **tenant-uploaded same-origin assets** (`/t/{tenant}/assets/…`) or inlined `data:` only. If a
> future need justifies remote logos, `img-src` gains an explicit host allowlist — a deliberate CSP
> change, not a silent one.

#### 8.2 Go types (`libs/ui`, module `libs/ui`)

```go
// Branding is the resolved, validated per-tenant branding (plain data; no config deps).
type Branding struct {
    ProductName  string
    LogoURL      string
    LogoDarkURL  string
    FaviconURL   string
    Primary      oklch.Color   // parsed, validated
    Accent       *oklch.Color
    Mode         Mode          // Light | Dark | System
    FontFamily   string        // "" = default stack
    CustomCSS    string        // "" = none; already sanitized at write time
}

// RegisterBranding installs the ui.branding.* policies into the tenant-config registry.
func RegisterBranding(reg *tenantconfig.Registry) error

// BrandingFrom reads the typed policies off a resolved Effective (fail-closed to defaults).
func BrandingFrom(eff tenantconfig.Effective) (Branding, error)

// RenderStyle returns the nonce'd <style> element for the tenant (tokens + optional custom CSS).
func (b Branding) RenderStyle(nonce string, opts StyleOpts) (template.HTML, error)
```

`libs/ui` imports `libs/tenantconfig` (lib→lib, allowed) and a small stdlib-only `oklch` helper
(own package `libs/ui/internal/oklch`; no third-party colour dependency — small-libs policy).

> **N3 (lib vs contract type):** the serving modules hold a `contract.TenantConfig` (consumer-defined,
> `017`/`018`); the concrete `tenantconfig.Effective` is produced by the `cmd/asmita`-owned confres
> resolver (`018`) at the wiring layer and handed to the handler. `BrandingFrom` consumes that
> concrete `Effective` — `libs/ui` never depends on `contract` (which is per-module), so the seam
> stays lib→lib. The **operator shell passes a zero `Branding`** (no tenant `Effective` exists on the
> platform origin) — see `020c` §3.5.

#### 8.3 Colour parsing & validation
`oklch.Color` holds `L (0–1)`, `C (≥0)`, `H (0–360)`. Accept `oklch(L% C H [/ A])` (float). Reject
`var(`, `;`, `{`, `}`, `url(`, `<`, `>` anywhere (defence in depth — the value is emitted inside a
`<style>`, so it must never contain CSS structure).

**Fail-closed semantics (corrected — matches `libs/tenantconfig/resolve.go`):**
- **Invalid value at write** → the policy `Validate` returns `ErrInvalidValue`; the write is refused.
- **Invalid value already stored** (e.g. validator tightened later) → `Resolve` returns an error, so
  there is **no `Effective`** and the request is **denied** — it is **not** silently defaulted
  (`resolve.go`: a registered key whose stored value fails its validator is an error, not a skip).
  *(Prior draft wrongly said "resolves to the default"; `017` §5.9's "ignore" applies only to an
  **unknown/removed/deprecated** key — corrected after the critic, F3/F12.)*
- **Unknown / removed / deprecated key** → ignored on read, keeps its default (`017` §5.9).

#### 8.4 Contrast derivation (server-side, `R` §1)
On `RenderStyle`, with `p = Branding.Primary`:

1. Emit the **full primary subset the semantic tier references in *both* themes** — `--a-p-1 …
   --a-p-12` — each as a **valid** declaration in **F9 emission order** (clarified, D19 in `032b`):
   the **sRGB hex first**, then the oklch spelling **inside an `@supports` guard**, i.e.

   ```css
   --a-p-9: #1a3268;                                 /* unconditional fallback */
   @supports (color: oklch(0% 0 0)) {
     --a-p-9: oklch(33% 0.1 264);                     /* modern engines win */
   }
   ```

   The earlier wording ("an `oklch(...)` line *followed by* a hex fallback line") cannot work for
   custom properties: custom-property declarations are **last-wins**, so a trailing hex would always
   defeat the oklch and the modern spelling would never apply. Emitting hex first and letting the
   `@supports` block override it is the only order that degrades correctly. Step 9 is the tenant
   brand; the rest are derived by moving **lightness only** (hold C, H), all clamped to `[0,1]`:
   - `p-8 = clamp(L+0.06)`, `p-10 = clamp(L−0.06)`, `p-11 = clamp(L−0.12)`, `p-12 = clamp(L−0.20)`
   - `p-4 … p-7` = lighter tints (`L+0.12 … L+0.30`, chroma tapered) — needed for dark-mode
     hover/active/focus (§5)
   - `p-1 … p-3` (subtle) = `L≈0.90/0.94/0.97, C×0.2`
   Because §5's light **and** dark rows reference only `p-1 … p-12`, the emitted set is complete
   (F2 — not just `p-8/p-10/p-11/p-1`).
2. `--a-color-on-action`: if `p.L < 0.623` → `--a-n-0` (white), else `--a-n-13` (near-black).
   *(Lea Verou: white passes WCAG 2.1 for any OKLCH L < 62.3%; `R` §1.)*
3. If the tenant provides `accent_color`, re-point `--a-focus-ring` to `accent` (clamped to ≥3:1).
4. `RenderStyle` asserts every §5.1 pair for the derived values; a pair that cannot be satisfied by
   L-clamp is **rejected at write time** by the validator (the tenant sees an error), never shipped
   broken.

> **Contrast computation (`internal/oklch`)**: WCAG contrast needs relative luminance, which oklch
> does not give directly — the helper converts `oklch → OKLab → linear sRGB → clamp → relative
> luminance (Y)` and applies `(Ylight+0.05)/(Ydark+0.05)`. Out-of-sRGB-gamut oklch is clamped before
> luminance (with the sRGB-hex fallback emitted for old browsers). Same helper backs the §12 tests.

Emitted as a **nonce'd `<style>`** under the shared strict CSP (S6); overrides land on `:root` only
(the single wrapper mechanism is the sanitizer's `.a-t-<hash>` scope for custom CSS — §8.5/§9).
**No inline `style="…"` attributes** anywhere: dynamic
values (e.g. a strength-meter width) are set via a CSS custom property inside the nonce'd `<style>`
or a state class — a bare inline style attribute would be blocked by `style-src 'self'` (S6).

#### 8.5 Emission contract

```go
// StyleOpts: what the caller (shell) is permitted to render. Explicit, not inferred (F11).
type StyleOpts struct {
    Dark             bool   // resolved color_mode for this response (light/dark)
    AllowCustomCSS   bool   // true: account/console shells · false: auth + operator (§3.2/§3.5)
    WrapperClass     string // "a-t-<hash>" — the sanitizer's mandatory scope prefix (§9 step 5)
}
```
`Branding.RenderStyle(nonce string, opts StyleOpts)` output (order):
1. `:root{…}` token overrides (§8.4) — **on `:root`**, not a wrapper;
2. `[data-theme="dark"]{…}` if `opts.Dark`;
3. sanitized custom CSS **only when `opts.AllowCustomCSS`**, each selector prefixed with
   `.` + `opts.WrapperClass` (§9 step 5);
4. nothing when branding is empty/absent → the built-in default theme applies.

> Fixed after the critic (F11): there is **one** wrapper mechanism — the sanitizer's `.a-t-<hash>`
> scope for custom CSS only. Token overrides are `:root` and are never scoped, so no `[data-tenant]`
> duplicate exists.

#### 8.6 Who may write branding (PEP)
Reading branding needs no permission (it is public per tenant). **Writing** `ui.branding.*` is a
config mutation and is gated by the tenant admin's config-write permission evaluated at the gateway
PEP (owned by `G1`/`M5.1`/`M3.3`) — the UI never trusts a client claim of tenant identity (`019` §8
Q2 deny-closed rule). Branding contains no personal PII (`R` §5); `custom_css` is stored in
`tenant_config` (not an audit/PII store).

---

### 9. Custom-CSS control spec (Layer 2 — the contract `M5.1` must implement)

`019` §5.7 + `R` §5. The **sanitizer algorithm** (implementation owned by `M5.1`; register-time
validation stays structural, §8.1). Everything is a **strict allowlist** — anything not listed is
rejected (`R` §5 warns a blocklist/regex lets `@import` slip through).

1. **Parse** to an AST with `github.com/tdewolff/parse/v2/css`. A parse error → **reject the whole
   value** (never partially apply).
2. **At-rules — allowlist:** only `@media` (with an allowlisted condition), `@supports`,
   `@keyframes` (whose keyframe bodies obey rules 3–4). **Reject** `@import`, `@font-face`,
   `@charset`, `@namespace`, `@layer`, `@page`, and any unknown at-rule.
3. **Declarations — allowlist (property AND value):**
   - **Properties allowed (enumerated):** `color`, `background-color`, `border-color`,
     `border-*-color`, `font-family`, `font-size`, `font-weight`, `font-style`, `line-height`,
     `letter-spacing`, `word-spacing`, `text-transform`, `text-decoration-*`, `text-align`,
     `margin`, `margin-*`, `padding`, `padding-*`, `gap`, `row-gap`, `column-gap`, `border-width`,
     `border-style`, `border-radius`, `border-top/right/bottom/left-*`, `flex*`, `grid-*`,
     `grid-template*`, `align-items/content/self`, `justify-content/items/self`, `display`,
     `transition-*`, `animation-*`.
   - **`display` — enumerated:** `block | flex | grid | inline | inline-block | inline-flex |
     inline-grid`. **`none` and `contents` are rejected** (and `visibility` / `opacity` are not
     allowlisted at all), so a tenant cannot hide/remove security controls (F8; `019` §5.7).
   - **Not allowlisted (hence rejected):** `position` (**any** value — `fixed|absolute|sticky|
     relative|static`; no overlays/redress, F8), `z-index`, `float`, `clear`, `content`, `filter`,
     `transform`, `outline`, `box-shadow`, `text-shadow`, `cursor`, **any `url(…)`** in any value,
     `expression(...)`, `behavior`, `-moz-binding`, and **any custom-property definition (`--x:`)**
     (prevents piercing the token scope).
   - **Value allowlist:** colour literals (`#hex`, `rgb/a`, `hsl/a`, `oklch(...)`, named),
     `var(--a-*)` **reference only** (not definition), `color-mix(...)`, `local()`-free
     `font-family` lists, lengths/%, keywords, and time/easing. A value containing `url(`, `;`, `{`,
     `}`, `<`, `>` is rejected.
4. **Selectors — allowlist (F8):** keep only **element** and **`.class`** selectors combined with
   the descendant/child (`>`) / adjacent (`+`) / general (`~`) combinators, plus the interaction
   pseudo-classes `:hover`, `:focus`, `:focus-within`, `:active`, `::before`, `::after` (with
   `content` limited to a quoted string, rule 3). **Reject** every attribute selector
   (`[attr]`, `[attr^=]`, `[attr$=]`, `[attr*=]`, …), `:has()`, `:visited`, `:target`, `::selection`,
   `:is()/ :where()` with any rejected component, and `url`/`image-set` anywhere. (Attribute
   substring + `:has` are the exfil primitives of CVE-2026-86738 / `R` §5.)
5. **Scope — single mechanism (F11):** rewrite every surviving selector with a mandatory prefix under
   the per-tenant wrapper class **`.a-t-<hash>`** (server-generated, applied to the shell root;
   `<hash>` = a non-reversible digest of the tenant slug). Element selectors get the prefix too.
   Token overrides are emitted separately on `:root` (§8.5) — they do **not** use this wrapper.
6. **Emit** as a nonce'd `<style>` (CSP `style-src 'nonce-…'`), **never** on auth pages A1–A16.
7. **Fail closed:** any rejection ⇒ the write is refused with a clear error; the stored value is
   never half-applied. (No "silently drop at read": through the real registry an invalid stored
   value fails `Resolve` and denies — §8.3.)

**Residual risks explicitly accepted** (documented, `R` §5): a tenant styling their *own* users'
admin surface (UI redress); CSS fingerprinting; denial-of-style. **Escalation path:** a dedicated
CSS origin if the sanitizer proves insufficient.

---

### 10. Standards adherence

| Standard | Adherence | Applies later |
| --- | --- | --- |
| DTCG 2025.10 (shape) | three tiers, alias refs, oklch components | this doc |
| WCAG 2.2 AA 1.4.3/1.4.11 | §5.1 pairs, §12 tests | every page |
| WCAG 2.3.3 reduced-motion | §7 | every page |
| CSS Color 4 (oklch) + fallback | §4–§5 | every page |
| CSP3 style nonce | §8.5/§9 | every response |
| OWASP WSTG-CLNT-05 | §9 | `M5.1` |
| `STRUCTURE.md` rule 6/§5 small-libs | stdlib + `tdewolff/parse` only | `libs/ui` |

---

### 11. Attack vectors

See `020` §6 (umbrella) — rows 1 (custom-CSS exfil), 3 (branding injection), 4 (contrast), 6
(cross-tenant leak) are owned here. Detail: §8.3 (value parsing rejects CSS structure), §8.4
(contrast rejection at write), §9 (allowlist+scope+nonce), per-request `Effective` (no cross-tenant
caching).

---

### 12. Test plan (enumerated — asserts the *Done when*)

| # | Test | Asserts |
| --- | --- | --- |
| T1 | `oklch.Parse` valid/invalid table | accepts `oklch(50% 0.17 264)`; rejects `var(`, `;`, `url(`, `{}`, `<` |
| T2 | contrast pairs §5.1 (light) | every pair ≥ its min ratio |
| T3 | contrast pairs §5.1 (dark) | every pair ≥ its min ratio |
| T4 | `--a-color-on-action` derivation | `L<0.623`→white; `L≥0.623`→near-black; both ≥4.5:1 |
| T5 | brand L-clamp | an extreme brand (L=0.9 or L=0.2) yields AA-satisfying on-action + neighbours; infeasible → validator error |
| T6 | `RegisterBranding` | registers all 9 keys; duplicate ⇒ `ErrDuplicateKey` |
| T7 | `BrandingFrom` on a full `Effective` | decodes typed values; unset ⇒ defaults; **registered-but-invalid stored ⇒ `Resolve` error (fail closed, no `Effective`)**; unknown key ⇒ ignored/default |
| T8 | `RenderStyle` emission | order §8.5; no custom CSS on `AllowCustomCSS=false`; nonce present; empty branding ⇒ no `<style>` |
| T9 | sanitizer (spec fixtures) | each **rejected**: `@import`, `url()`, `@font-face`, `:has()`, `:visited`, `[attr^=]`/`[attr*=]`, `position:fixed` **and** `position:absolute`, `z-index`, `display:none`, `visibility:hidden`, `opacity:0`, `--x:` definition; **accepted + scoped**: colour/spacing/layout declarations on `.a-t-<hash> …` |
| T10 | CVE-2026-86738 pattern | `input[name=csrf][value^=a]{background:url(…)}` rejected |
| T11 | dark-mode token parity | every semantic token defined in both themes (no undefined-var) |
| T12 | reduced-motion | all durations collapse to `0ms` |
| T13 | `TestGlassMaterialContract` (**020d**) | fill alpha ≥ the §4.5 floor; primary/secondary/danger clear 4.5:1 on **both** the black and the white backdrop once composited in sRGB; those **plus** `--a-text-muted` clear 4.5:1 behind the modal scrim; `fill-strong` ≥ `fill`; blur/saturate declared in `:root` only |
| T14 | `TestShellResponsiveCSSContract` (**020d**) | ≥48rem header is sticky/`nowrap`/glass with `min-block-size: var(--a-shell-header-h)`, `.a-brand__name` ellipsizes, `.a-shell__nav` parks below the header, `.a-skip-link` uses `--a-z-overlay`, both a11y guards present |
| T17 | `TestGlassedSelectorSet` (**020d**) | exactly 3 glassed rules (header, modal/confirm, tooltip); menu/toast/nav/main stay opaque; tooltip ink is `--a-text-primary` only and neither unbounded surface carries muted/status ink |

Run: `go test ./...` in `libs/ui` + `make check`.

---

### 13. Approval & open questions

Open questions (asked one-at-a-time; recorded when answered):

| # | Question | Answer |
| --- | --- | --- |
| Q1 | **Branding slot set** — is the §8.1 closed set (product name, logo/logo-dark, favicon, primary, accent, mode, font family, custom_css) the right v1 scope, or should any be added/removed? (agent, 2026-10-16) | **Approved — adopt §8.1 as-is (9 keys)** (user, 2026-10-16). |
| Q2 | **Custom-CSS default** — ship Layer 2 **opt-in off** by default (tenant/admin must enable), or **on** for B/C shells? (`019` §5.7 says opt-in) (agent, 2026-10-16) | **Approved — opt-in OFF** (user, 2026-10-16); `custom_css` default `""` (§8.1); the sanitizer (§9) still runs on any set value. |

| Date | Who | Decision | Evidence |
| --- | --- | --- | --- |
| 2026-10-16 | user | **020a approved** — branding slot set (Q1, 9 keys as-is) + custom-CSS default (Q2, opt-in off) | T1–T12 test plan; companions validated clean |

---

### 14. Consequences & rollback

- **Harder:** the semantic namespace is a wide contract; renaming later is breaking (aliasing +
  deprecate). Custom-CSS allowlist needs maintenance as CSS evolves.
- **Watch:** contrast-clamp feasibility for pathological brands (handled: reject at write).
- **Performance/scale (10×):** branding derivation runs **once per tenant per config version**, not
  per request — the resolved `Branding` is cached with the rest of `Effective` (`018`, TTL 60s +
  delete-on-write); `RenderStyle` on the hot path is a small string build. Sanitization runs on
  **write** (cached thereafter), never per response.
- **Revert:** unset `ui.branding.*` → default theme; the `<style>` seam is additive.
- **Proof:** `020b` components render correctly under default + a branded tenant; §12 tests green.
