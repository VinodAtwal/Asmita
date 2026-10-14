# Quality bar — ship / hold checklist

Run this before telling the user the artifact is ready. If any box is unchecked, fix it or say why.

## Contract

- [ ] **One file**, opened by double-click (`file://`), no build step.
- [ ] No required network calls; any CDN dependency is pinned and degrades gracefully offline.
- [ ] No secrets, tokens, credentials, or PII (Asmita: no tenant/PII) embedded anywhere.
- [ ] Embedded data is clearly labelled; synthetic data is marked as such.

## Craft

- [ ] Direction stated in one sentence and visibly applied.
- [ ] One accent hue; accent not used as a large fill; status colours carry labels/icons.
- [ ] Modular `clamp()` type scale; prose measure ≤ ~75ch; no justified text; tabular-nums on data.
- [ ] Spacing/radius/shadow from tokens, not ad-hoc numbers.
- [ ] No AI-slop tells (gradient hero, glow shadows, emoji icons, generic card trio).
- [ ] Motion subtle, tokenised, disabled under `prefers-reduced-motion`.

## Function

- [ ] Title is specific; there is a one-line description and a footer with source + date.
- [ ] Primary interaction works end to end without errors (test it by hand in a browser).
- [ ] Controls sit next to their output; the output region is stable (no layout jump).
- [ ] Copy / download / print affordances work where offered.
- [ ] Empty/loading/error states are handled (even locally: bad input shows a clear message).

## Accessibility

- [ ] Semantic landmarks + one `h1`; headings in order; skip link present.
- [ ] Every control has a visible label; icon-only controls have `aria-label`.
- [ ] Fully keyboard-operable; visible focus; Escape closes overlays.
- [ ] Contrast ≥ 4.5:1 (body) / ≥ 3:1 (large, UI) verified in **both** themes.
- [ ] Charts/diagrams have a text equivalent; live regions announce dynamic changes.
- [ ] Meaning never conveyed by colour alone.

## Robustness

- [ ] Renders correctly at ~360px and ~1440px widths.
- [ ] Dark mode readable (or a toggle that keeps both themes readable).
- [ ] Prints cleanly to PDF (chrome hidden, sections don't split mid-figure).
- [ ] File size reasonable (inline everything; no base64-bloated assets).

## Asmita closeout

- [ ] Scratch artifact under `.tmp/`; durable artifact committed under `docs/views/<slug>-<YYYY-MM-DD>.html`.
- [ ] Any durable decision/task/risk/verification produced here is written into its Markdown source
      (`MILESTONES.md`, `docs/designs/`, `docs/research/`, `docs/decisions/`, `docs/STRUCTURE.md`) —
      never left only in the HTML.
- [ ] Told the user the file path and how to open it.
