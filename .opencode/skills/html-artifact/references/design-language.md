# Design language

Artifacts are judged on how they look and feel as much as what they say. Commit to a deliberate
direction *before* writing markup — this is the anti-slop layer (mirrors the `ux-design` skill's
craft rules, applied to portable artifacts).

## Step 1 — Commit to a direction in one sentence

Before any code, write down: **audience, tone, and one visual idea**. Examples:

- "Operator runbook — calm, dense, engineering-tool tone; monospace accents, tight tables."
- "Executive status — airy, confident; big numbers, generous whitespace, one accent colour."
- "Concept explainer — editorial; large display type, wide margins, figure-led."

A direction prevents the default gradient-hero + 3-card-grid look.

## Step 2 — Typography

- **One** sans family for UI/prose, **one** mono for code/IDs; mix at most. System stacks first
  (fast, offline): `ui-sans-serif, system-ui, …` and `ui-monospace, …`. A single web font is
  allowed only if pinned and `font-display: swap` (it will fail offline — ship a good fallback).
- **Modular scale** with `clamp()` so it fluidly scales; don't hand-pick 14 arbitrary sizes.
  Typical artifact scale: `--step--1` … `--step-3` (see `anatomy.md`).
- Weight does the hierarchy work: `h1` ~700, section heads ~600, body ~400, muted ~400 at a
  lighter colour. Avoid faux-bold.
- Line length: **45–75ch** for prose (`--measure: 68ch`). Line height 1.5–1.7 for body, 1.2 for
  display. Left-align; never justify.
- Tabular data uses `font-variant-numeric: tabular-nums`; IDs/hashes use the mono stack.

## Step 3 — Colour (OKLCH, semantic tokens)

Choose a palette by role, not by hue roulette:

1. Pick **one accent** hue (the thing the eye should follow). Everything else is neutral.
2. Define neutrals as a near-grey ramp tinted a few degrees toward the accent — cohesive, not
   dead grey.
3. Add semantic status colours (`--ok`, `--warn`, `--danger`) used only for status.
4. Provide **both light and dark** values for every token (see `anatomy.md`).

Use OKLCH so lightness is perceptually even and contrast is predictable:

```css
--accent: oklch(0.62 0.16 255);   /* L C H — tweak L for light/dark, C for vividness */
```

Rules:

- **Accent is a seasoning, not a base.** Buttons/links/active states/focus — not large fills.
- Verify contrast: body text ≥ 4.5:1, large/UI ≥ 3:1, in **both** themes.
- Status colours never carry meaning alone — add a label or icon.
- **Ban list (AI-slop tells):** purple→pink gradients, glassmorphism on everything, `box-shadow`
  glow, emoji as icons, three rounded feature cards, centred everything, `#7c3aed`.

## Step 4 — Space, shape, depth

- **4px space scale** (`--s-1 … --s-8`). Group related things tight, separate sections generously;
  whitespace is the cheapest polish.
- One radius token (`--radius`) used consistently; smaller nested elements use `--radius-sm`.
- Depth is subtle: one soft shadow on elevated surfaces (panels, popovers, modals). Flat surfaces
  use borders (`--border`) instead.
- Panels/cards: `background: var(--surface); border: 1px solid var(--border); border-radius:
  var(--radius)`. No drop-shadow on every card.

## Step 5 — Motion

- Purposeful and fast: **120–200ms**, `ease-out` entering, `ease-in` leaving. Animate opacity and
  transform only.
- A single shared `--dur` token; no bouncy/springy defaults.
- Honor `prefers-reduced-motion`: wrap motion in that media query and keep the final state.

## Step 6 — Layout & density by artifact type

| Artifact | Posture |
| --- | --- |
| Report / explainer | Editorial: generous margins, wide `--measure`, figures with captions, sticky TOC |
| Dashboard | Dense grid of panels, KPIs first, tabular-nums, colour only for status |
| Tool / app | Task-first: controls adjacent to output, clear primary action, results in a stable region |
| Design reference | Token tables, live swatches/components, both themes side by side |

## Component primitives (reuse these)

```css
.panel      { background: var(--surface); border: 1px solid var(--border); border-radius: var(--radius); padding: var(--s-5); }
.btn        { font: inherit; padding: var(--s-2) var(--s-4); border-radius: var(--radius-sm);
              border: 1px solid var(--border); background: var(--surface-2); color: var(--text); cursor: pointer; }
.btn--primary { background: var(--accent); color: var(--accent-contrast); border-color: transparent; }
.badge      { display:inline-flex; gap:var(--s-1); padding:2px 8px; border-radius:999px;
              font-size:var(--step--1); border:1px solid var(--border); }
.badge--ok  { color: var(--ok);    border-color: color-mix(in oklch, var(--ok) 40%, var(--border)); }
.badge--warn{ color: var(--warn);  border-color: color-mix(in oklch, var(--warn) 40%, var(--border)); }
.badge--danger{ color: var(--danger); border-color: color-mix(in oklch, var(--danger) 40%, var(--border)); }
table.data  { width:100%; border-collapse: collapse; font-variant-numeric: tabular-nums; }
table.data th, table.data td { text-align:left; padding: var(--s-2) var(--s-3); border-bottom:1px solid var(--border); }
table.data thead th { position: sticky; top:0; background: var(--surface-2); font-weight:600; }
```

## Anti-slop checklist (run before shipping)

- [ ] I can state the direction in one sentence; the design visibly reflects it.
- [ ] One accent hue; accent is not a large background.
- [ ] Type scale is modular with `clamp()`; line length capped; no justified text.
- [ ] Both light and dark themes are readable (contrast verified).
- [ ] Spacing/radius/shadow come from tokens, not ad-hoc numbers.
- [ ] No banned AI-slop tells (gradient hero, glow shadows, emoji icons, card trio).
- [ ] Motion is subtle, tokenised, and disabled under `prefers-reduced-motion`.
