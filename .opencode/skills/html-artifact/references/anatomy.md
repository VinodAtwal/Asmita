# Artifact anatomy

The single-file skeleton, the `:root` token contract, dark mode, accessibility, and print.
Everything here lives in **one** `.html` file.

## The file skeleton

```html
<!doctype html>
<html lang="en">
<head>
  <meta charset="utf-8" />
  <meta name="viewport" content="width=device-width, initial-scale=1" />
  <title>Descriptive title — not "Artifact"</title>
  <meta name="description" content="One line: what this artifact is and who it is for." />
  <meta name="color-scheme" content="light dark" />
  <meta name="theme-color" content="#0b0b0c" media="(prefers-color-scheme: dark)" />
  <meta name="theme-color" content="#ffffff" media="(prefers-color-scheme: light)" />
  <style>
    /* 1. Design tokens in :root  2. base/reset  3. layout  4. components  5. utilities  6. print */
  </style>
</head>
<body>
  <a class="skip-link" href="#main">Skip to content</a>
  <header class="site-header"> … title, meta, actions (theme toggle, print, download) … </header>
  <main id="main"> … the artifact … </main>
  <footer class="site-footer"> … provenance: source, generated date, data origin … </footer>
  <script type="application/json" id="data">{ /* embedded dataset */ }</script>
  <script>
    // behaviour only; read #data, wire interactions, render dynamic bits
  </script>
</body>
</html>
```

Rules:

- Keep the **title** specific (`"Directory isolation test matrix — M1.6"`, not `"Report"`).
- `color-scheme: light dark` makes native controls follow the theme for free.
- Data goes in a `<script type="application/json">` block **before** the behaviour script, so no
  string-escaping games and no fetch.
- Put the behaviour script at the end of `<body>` (or use `defer`); never rely on load order
  beyond the data block.

## The `:root` token contract

Define tokens once; never hard-code a colour or size in a component rule. Use **semantic** names,
not literal ones (`--text-muted`, not `--gray-500`).

```css
:root {
  color-scheme: light dark;

  /* color — light defaults (see design-language.md for the OKLCH method) */
  --bg: #ffffff;
  --surface: #f7f7f8;
  --surface-2: #efeff1;
  --border: #d9d9de;
  --text: #14151a;
  --text-muted: #5c5f6b;
  --accent: oklch(0.62 0.16 255);
  --accent-contrast: #ffffff;
  --ok: oklch(0.62 0.14 150);
  --warn: oklch(0.70 0.15 70);
  --danger: oklch(0.60 0.19 25);

  /* type */
  --font-sans: ui-sans-serif, system-ui, -apple-system, "Segoe UI", Roboto, sans-serif;
  --font-mono: ui-monospace, SFMono-Regular, "SF Mono", Menlo, monospace;
  --step--1: clamp(0.80rem, 0.78rem + 0.1vw, 0.875rem);
  --step-0:  clamp(0.95rem, 0.92rem + 0.15vw, 1.05rem);
  --step-1:  clamp(1.15rem, 1.1rem + 0.3vw, 1.3rem);
  --step-2:  clamp(1.45rem, 1.35rem + 0.6vw, 1.8rem);
  --step-3:  clamp(1.85rem, 1.6rem + 1.1vw, 2.6rem);
  --leading: 1.6;
  --measure: 68ch;

  /* space (4px base) */
  --s-1: 0.25rem; --s-2: 0.5rem; --s-3: 0.75rem; --s-4: 1rem;
  --s-5: 1.5rem;  --s-6: 2rem;   --s-7: 3rem;   --s-8: 4rem;

  /* shape & motion */
  --radius: 10px;
  --radius-sm: 6px;
  --shadow: 0 1px 2px rgb(0 0 0 / 0.06), 0 8px 24px rgb(0 0 0 / 0.06);
  --ring: 2px solid var(--accent);
  --dur: 160ms;
}

@media (prefers-color-scheme: dark) {
  :root {
    --bg: #0b0b0c;
    --surface: #141517;
    --surface-2: #1c1e21;
    --border: #2b2d31;
    --text: #f2f2f4;
    --text-muted: #a3a7b0;
    --accent: oklch(0.72 0.15 255);
    --accent-contrast: #0b0b0c;
    --shadow: 0 1px 2px rgb(0 0 0 / 0.5), 0 10px 30px rgb(0 0 0 / 0.45);
  }
}
```

**Explicit theme override.** If you ship a manual toggle, set `data-theme="dark|light"` on
`<html>` and scope both palettes under `:root[data-theme="light"]` / `:root[data-theme="dark"]`,
falling back to `prefers-color-scheme` when unset. Persist the choice in `localStorage`. Never let
the toggle make an unreadable combination (recompute `--accent-contrast`).

## Base / reset (keep it tiny)

```css
*, *::before, *::after { box-sizing: border-box; }
html { -webkit-text-size-adjust: 100%; }
body {
  margin: 0;
  font: var(--step-0) / var(--leading) var(--font-sans);
  color: var(--text);
  background: var(--bg);
  text-rendering: optimizeLegibility;
}
:where(h1, h2, h3) { line-height: 1.2; text-wrap: balance; }
:where(p, li) { text-wrap: pretty; }
:where(a) { color: var(--accent); }
:where(img, svg) { max-width: 100%; height: auto; }
:focus-visible { outline: var(--ring); outline-offset: 2px; border-radius: var(--radius-sm); }
```

## Layout

- One content spine: `main { max-width: 72rem; margin-inline: auto; padding: var(--s-5); }`.
- Prose blocks cap at `max-width: var(--measure)` even inside a wider layout.
- Use CSS grid/flex; avoid deep nesting. A dashboard is a grid of "panels"; a report is a
  column of sections; an explainer is stacked figures with captions.
- Responsive by default: single column on narrow screens, multi-column from a container query or
  a single `@media (min-width: 60rem)`.

## Accessibility (WCAG 2.2 AA — part of the contract)

- **Semantic first**: `header/nav/main/section/article/aside/footer`, headings in order (one `h1`),
  `ul/ol`, `table` with `<caption>`, `<thead>`, `<th scope>`.
- Include a **skip link** and a `<main id="main">` landmark.
- Every interactive control is a real control (`<button>`, `<a>`, `<input>`, `<select>`) with a
  visible label; icon-only buttons get `aria-label`.
- Keyboard: everything reachable with Tab; no keyboard traps; Escape closes overlays; arrow keys
  for tab/tablist patterns.
- **Contrast ≥ 4.5:1** for body text, ≥ 3:1 for large text and UI boundaries — verify both themes.
- Do not encode meaning by colour alone (pair with text/icon/shape).
- Respect `@media (prefers-reduced-motion: reduce)` — disable transforms/animation, keep the end
  state.
- Charts/diagrams carry a text equivalent: `<figcaption>`, a data table, or `aria-describedby`.

## Print

```css
@media print {
  :root { --bg:#fff; --text:#000; --shadow:none; }
  .site-header .actions, .no-print { display: none !important; }
  a[href]::after { content: " (" attr(href) ")"; font-size: 0.85em; color: #555; }
  section { break-inside: avoid; }
}
```

Reports and reference artifacts should print cleanly to PDF — that is a common share path.

## Size & performance

- Keep it under a few hundred KB. Inline everything; avoid base64-bloating large images.
- No layout thrash: render dynamic content once, then only update changed nodes.
- Debounce input-driven re-renders; for big tables, render lazily or paginate.

## Failure modes to avoid

- External `<link rel=stylesheet>`/`<script src>` that breaks offline.
- Fetching a local JSON file (`file://` blocks it) — embed the data instead.
- `innerHTML` with untrusted data (XSS even locally) — build nodes with `textContent`/DOM APIs.
- Relying on `:hover` for essential info (touch/keyboard lose it).
- A giant unstyled `<pre>` of HTML dumped into chat instead of a real file.
