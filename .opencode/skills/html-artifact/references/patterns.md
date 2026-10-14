# Patterns

Reusable structures for the four artifact families plus shared navigation/affordances. All CSS/JS
is inline (see `anatomy.md`).

## Report

Editorial, long-form, printable.

- **Spine**: `header` (title, subtitle, meta line: source + date + owner) → optional **sticky TOC**
  → ordered `section`s → `footer` provenance.
- **TOC**: an `<nav aria-label="Contents">` list of in-page anchors; highlight the active section
  with an `IntersectionObserver`. Collapse it under a `<details>` on narrow screens.
- **Sections**: one `h2` each; lead paragraph then detail. Keep prose ≤ `--measure`.
- **Callouts**: `.callout` variants (`--info/--warn/--danger`) — a left border + tinted surface,
  never a full-saturation block. Use sparingly.
- **Figures**: `figure` + `figcaption`; every chart has a text equivalent.
- **Print**: it must become a clean PDF (see print rules in `anatomy.md`).

```html
<article class="report">
  <header class="report__head">
    <h1>Directory isolation test matrix</h1>
    <p class="lede">Two-tenant proof on one Postgres deployment, incl. RLS-bypass attempts.</p>
    <p class="meta">Source: <code>modules/directory/isolation_integration_test.go</code> · 2026-10-13</p>
  </header>
  <nav class="toc" aria-label="Contents"><ul>…</ul></nav>
  <section id="scope"><h2>Scope</h2> … </section>
  …
</article>
```

## Dashboard

Dense, scannable, status-first.

- **Grid of panels**: CSS grid, `repeat(auto-fit, minmax(18rem, 1fr))`.
- **KPI strip first**: each KPI is a number (`--step-3`, tabular-nums) + label + delta; colour only
  for good/bad status.
- **Charts**: prefer **inline SVG** for bars/lines/donuts — no dependency, fully styleable,
  theme-aware. Only bring a chart lib if you truly need axes/zoom; pin it and provide a fallback
  table. Always render the underlying numbers as a table or `aria-describedby` text.
- **Tables**: sticky header, sortable columns (click `th` toggles `aria-sort`), a filter input,
  right-aligned numerics, `tabular-nums`. Paginate or lazily render beyond ~200 rows.
- **Freshness**: show "as of <time>" so a stale artifact is obvious.

```js
// minimal sortable table: read rows, sort numerically with an explicit localeCompare fallback
function sortTable(table, colIndex, numeric, dir) { /* … */ }
```

## Tool / small app

Task-first, deterministic, no backend.

- **Layout**: controls in a panel adjacent to a **stable output region** (don't move the output
  around on each change). Primary action visually distinct (`.btn--primary`).
- **Form**: real `<label>`s, `<fieldset>/<legend>` for groups, `inputmode`/`type` for numeric
  entry, inline validation with `aria-describedby` + `role="alert"`.
- **State**: a single plain-object state, a `render()` that reflects it. Persist only when useful
  via `localStorage` (namespaced key), and provide a **reset** control.
- **No data leaves the page.** Everything computes client-side.
- **Affordances**: copy result, download result (a `Blob` + object URL), print.

```js
const state = { /* … */ };
function render() { /* update DOM from state */ }
```

## Navigation & structure

- **Tabs** (`role="tablist"`/`tab`/`tabpanel`, arrow-key roving tabindex) for parallel views of the
  same object. Keep tab panels in the DOM and toggle `hidden` so state persists.
- **Sidebar + content** for multi-section reference; collapse the sidebar under a `<details>` on
  mobile.
- **In-page search**: a filter input that hides non-matching rendered rows; announce the match
  count in a polite live region (`aria-live="polite"`).
- **Deep links**: reflect the view in `location.hash` so a link reopens the same tab/section.

## Shared affordances

| Affordance | Implementation notes |
| --- | --- |
| Copy | `navigator.clipboard.writeText`, swap button label to "Copied" for ~1.2s |
| Download | `new Blob([text], {type:'text/html'|'text/csv'|'application/json'})` + object URL |
| Print / PDF | `window.print()`; the `@media print` rules strip chrome |
| Theme toggle | set `data-theme` on `<html>`, persist in `localStorage` |
| Expand / collapse | native `<details>/<summary>` where possible |
| Toast/status | one `role="status"` live region, updated with `textContent` |

## Data handling

- Embed data as `<script type="application/json" id="data">`, parse with `JSON.parse`, then render
  with DOM APIs. **Never** interpolate untrusted strings into `innerHTML` (XSS, even locally).
- Label synthetic/demo data as such in the header or a badge. State the data source and date.
- Keep the file self-contained: no `fetch` of local files, no external data endpoints.

## Anti-patterns

- Controls far from output; layout that shifts as results change.
- A dashboard with no numbers/tables, only decorative charts.
- Tabs that reload or lose scroll/hash on switch.
- Floating action buttons and hero sections inside a reference artifact.
- Dependency-heavy UI frameworks for what 60 lines of vanilla JS does.
