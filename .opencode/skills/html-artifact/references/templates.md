# Templates

Copy a skeleton, then replace the content. Keep everything in one file.

## Minimal single-file starter

```html
<!doctype html>
<html lang="en">
<head>
  <meta charset="utf-8" />
  <meta name="viewport" content="width=device-width, initial-scale=1" />
  <title>Replace with a specific title</title>
  <meta name="description" content="One line: what this is and who it is for." />
  <meta name="color-scheme" content="light dark" />
  <style>
    :root{
      color-scheme:light dark;
      --bg:#fff; --surface:#f7f7f8; --surface-2:#efeff1; --border:#d9d9de;
      --text:#14151a; --text-muted:#5c5f6b; --accent:oklch(.62 .16 255); --accent-contrast:#fff;
      --ok:oklch(.62 .14 150); --warn:oklch(.70 .15 70); --danger:oklch(.60 .19 25);
      --font-sans:ui-sans-serif,system-ui,-apple-system,"Segoe UI",Roboto,sans-serif;
      --font-mono:ui-monospace,SFMono-Regular,"SF Mono",Menlo,monospace;
      --step--1:clamp(.8rem,.78rem + .1vw,.875rem); --step-0:clamp(.95rem,.92rem + .15vw,1.05rem);
      --step-1:clamp(1.15rem,1.1rem + .3vw,1.3rem); --step-2:clamp(1.45rem,1.35rem + .6vw,1.8rem);
      --step-3:clamp(1.85rem,1.6rem + 1.1vw,2.6rem);
      --leading:1.6; --measure:68ch;
      --s-1:.25rem;--s-2:.5rem;--s-3:.75rem;--s-4:1rem;--s-5:1.5rem;--s-6:2rem;--s-7:3rem;--s-8:4rem;
      --radius:10px; --radius-sm:6px;
      --shadow:0 1px 2px rgb(0 0 0/.06),0 8px 24px rgb(0 0 0/.06);
      --ring:2px solid var(--accent); --dur:160ms;
    }
    @media (prefers-color-scheme:dark){
      :root{--bg:#0b0b0c;--surface:#141517;--surface-2:#1c1e21;--border:#2b2d31;
        --text:#f2f2f4;--text-muted:#a3a7b0;--accent:oklch(.72 .15 255);--accent-contrast:#0b0b0c;
        --shadow:0 1px 2px rgb(0 0 0/.5),0 10px 30px rgb(0 0 0/.45);}
    }
    *,*::before,*::after{box-sizing:border-box}
    body{margin:0;font:var(--step-0)/var(--leading) var(--font-sans);color:var(--text);background:var(--bg)}
    :where(h1,h2,h3){line-height:1.2;text-wrap:balance} :where(p,li){text-wrap:pretty}
    a{color:var(--accent)} :focus-visible{outline:var(--ring);outline-offset:2px;border-radius:var(--radius-sm)}
    main{max-width:72rem;margin-inline:auto;padding:var(--s-5)}
    header,footer{max-width:72rem;margin-inline:auto;padding:var(--s-5);border-bottom:1px solid var(--border)}
    footer{border-top:1px solid var(--border);border-bottom:0;color:var(--text-muted);font-size:var(--step--1)}
    .skip-link{position:absolute;left:-999px} .skip-link:focus{left:var(--s-4);top:var(--s-4);background:var(--surface);padding:var(--s-2) var(--s-3)}
    .panel{background:var(--surface);border:1px solid var(--border);border-radius:var(--radius);padding:var(--s-5)}
    @media print{:root{--bg:#fff;--text:#000;--shadow:none}.no-print{display:none!important}a[href]::after{content:" (" attr(href) ")";font-size:.85em;color:#555}}
  </style>
</head>
<body>
  <a class="skip-link" href="#main">Skip to content</a>
  <header>
    <h1>Specific title</h1>
    <p>One-line description.</p>
  </header>
  <main id="main">
    <section class="panel">…</section>
  </main>
  <footer>
    <p>Source: … · Generated 2026-10-14 · Open offline</p>
  </footer>
  <script type="application/json" id="data">{ "items": [] }</script>
  <script>
    const data = JSON.parse(document.getElementById('data').textContent);
    // render + interactions
  </script>
</body>
</html>
```

## Dashboard panel (KPI + sortable table)

```html
<section class="kpis" style="display:grid;gap:var(--s-4);grid-template-columns:repeat(auto-fit,minmax(14rem,1fr))">
  <div class="panel"><div style="font-size:var(--step--1);color:var(--text-muted)">Tenants</div>
    <div style="font-size:var(--step-3);font-variant-numeric:tabular-nums">2</div>
    <span class="badge badge--ok">isolated</span></div>
</section>
<table class="data">
  <caption class="sr-only">…</caption>
  <thead><tr><th scope="col" aria-sort="none">Case</th><th scope="col">Result</th></tr></thead>
  <tbody id="rows"></tbody>
</table>
```

## Tool (state → render)

```html
<form class="panel" id="form">
  <label for="n">Count</label>
  <input id="n" type="number" min="1" value="3" />
  <button class="btn btn--primary" type="submit">Compute</button>
  <output id="out" aria-live="polite"></output>
</form>
<script>
  const state = { n: 3 };
  const out = document.getElementById('out');
  document.getElementById('form').addEventListener('submit', (e) => {
    e.preventDefault();
    state.n = Number(document.getElementById('n').value) || 0;
    out.textContent = `${state.n} × 2 = ${state.n * 2}`;
  });
</script>
```

## Explainer figure (inline SVG)

```html
<figure>
  <svg viewBox="0 0 640 200" role="img" aria-labelledby="ft fd">
    <title id="ft">Request path</title><desc id="fd">Browser → gateway → directory.</desc>
    <style>.bx{fill:var(--surface);stroke:var(--border)} .t{fill:var(--text);font:600 13px var(--font-sans)}</style>
    <rect class="bx" x="24" y="70" width="150" height="60" rx="10"/>
    <text class="t" x="99" y="105" text-anchor="middle">Browser</text>
    <line x1="174" y1="100" x2="270" y2="100" stroke="var(--accent)" stroke-width="2" marker-end="url(#a)"/>
    <defs><marker id="a" markerWidth="8" markerHeight="8" refX="6" refY="3" orient="auto">
      <path d="M0,0 L6,3 L0,6 Z" fill="var(--accent)"/></marker></defs>
    <rect class="bx" x="270" y="70" width="150" height="60" rx="10"/>
    <text class="t" x="345" y="105" text-anchor="middle">Gateway</text>
  </svg>
  <figcaption>Requests enter at the gateway; the directory never receives an unscoped tenant.</figcaption>
</figure>
```

## Slide deck (skeleton)

```html
<main id="deck">
  <section class="slide" data-active>…slide 1…</section>
  <section class="slide">…slide 2…</section>
</main>
<style>.slide{display:none;min-height:70vh;place-content:center}.slide[data-active]{display:grid}</style>
<script>
  const slides = [...document.querySelectorAll('.slide')];
  let i = 0;
  const show = (n) => { i = (n + slides.length) % slides.length;
    slides.forEach((s, k) => s.toggleAttribute('data-active', k === i)); location.hash = String(i + 1); };
  addEventListener('keydown', (e) => { if (e.key === 'ArrowRight' || e.key === ' ') show(i + 1);
    if (e.key === 'ArrowLeft') show(i - 1); if (e.key === 'Home') show(0); if (e.key === 'End') show(slides.length - 1); });
  show(Number(location.hash.slice(1)) - 1 || 0);
</script>
```
