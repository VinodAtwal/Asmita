# Explainers, diagrams & slide-like artifacts

For artifacts whose job is to **make something understandable**: concept explainers, architecture
maps, annotated walkthroughs, and lightweight decks.

## Principles

- **Figure-led, caption-carrying.** Every visual has a `figcaption` stating the takeaway in words.
- **Progressive disclosure.** Lead with the mental model, then detail. Use `<details>`, tabs, or
  step controls so a reader can stop at the right depth.
- **One idea per section.** If a section needs two headlines, split it.
- **Text equivalent always.** A diagram is not the only copy of the information — provide a list,
  table, or prose summary linked with `aria-describedby`.

## Inline SVG diagrams (preferred)

Hand-authored inline SVG is dependency-free, theme-aware, and crisp at any size.

- Set `viewBox` and let CSS control width; give it `role="img"` with `aria-labelledby` pointing at
  a `<title>`/`<desc>`, or mark it `aria-hidden` and provide adjacent text.
- Use **CSS custom properties for fills/strokes** so the diagram re-themes automatically:
  ```html
  <svg viewBox="0 0 640 320" role="img" aria-labelledby="d1t d1d">
    <title id="d1t">Request path</title>
    <desc id="d1d">Browser to gateway to directory; outbox fan-out to audit.</desc>
    <style>.box{fill:var(--surface);stroke:var(--border)} .lbl{fill:var(--text)} .acc{stroke:var(--accent)}</style>
    <rect class="box" x="24" y="40" width="140" height="56" rx="10"/>
    <text class="lbl" x="94" y="74" text-anchor="middle">Browser</text>
    …
  </svg>
  ```
- Label edges (`arrow → "publish"`), not just nodes. Keep labels horizontal where possible.
- Accessibility: don't rely on tiny text; ensure the SVG text meets contrast, or repeat it in the
  caption.

## Mermaid (only when it earns the dependency)

Mermaid is convenient for sequence/flow/ER diagrams, but it is an **external script** — it must be
pinned and the artifact must degrade gracefully offline.

```html
<script type="module">
  import mermaid from "https://cdn.jsdelivr.net/npm/mermaid@11/dist/mermaid.esm.min.mjs";
  mermaid.initialize({ startOnLoad: true, theme: matchMedia('(prefers-color-scheme: dark)').matches ? 'dark' : 'default' });
</script>
<pre class="mermaid">sequenceDiagram
  Browser->>Gateway: POST /admin/v1/users
  Gateway->>Directory: create (RLS tx)
  Directory-->>Gateway: 201 + event_id</pre>
```

- Pin the version; note in the footer that the diagram needs the CDN.
- Prefer inline SVG for anything simple enough to draw by hand — it never breaks offline.

## Slide-like explainers

A single HTML file can present a short deck.

- One `<section class="slide">` per slide; show one at a time via a `data-active` attribute.
- **Keyboard**: `←/→`/Space to navigate, `Home`/`End` to jump; announce slide number in a live
  region. Add on-screen prev/next buttons too.
- Reflect the slide in `location.hash` (`#3`) for deep links.
- Print: switch to "all slides visible, one per page" (`break-after: page`).
- Keep type large and each slide to one point; captions beat bullet walls.

## Walkthroughs / step-throughs

For a process explanation: an ordered list of steps with a step control. Keep all steps in the DOM
(toggle `hidden`) so print and find-in-page still work. Pair each step with its figure.

## Architecture / relationship maps

- Boxes = components, labelled with the real name; edges = relationships, labelled with the
  interaction (call, event, owns).
- Group with a subtle background field (a `rect` behind related nodes) and a legend.
- Colour by **role** (interface, store, external), mapped to status/semantic tokens; keep it to
  ≤4 colours and always add a legend.

## Checklist

- [ ] Mental model first; detail behind disclosure.
- [ ] Every figure has a caption + a text equivalent.
- [ ] Inline SVG preferred; Mermaid pinned + offline-graceful.
- [ ] Diagram re-themes with tokens (light + dark verified).
- [ ] Decks/walkthroughs are keyboard-navigable and deep-linkable.
- [ ] Print output is sensible (deck = one slide per page; diagram scales or paginates).
