---
name: html-artifact
description: >-
  Author Claude-style standalone HTML artifacts — a single, self-contained, directly-openable
  .html file with inline CSS/JS, no build step, that renders as an interactive report, dashboard,
  explainer, small tool, or design reference. Use whenever the deliverable is an HTML artifact,
  single-file HTML, standalone/self-contained page, "make me a dashboard/report/explainer/tool as
  HTML", "HTML artifact", "artifact", an interactive visualization, or a portable page that must
  open by double-click or work offline. Not for editing an existing app's source (use the project's
  stack and the ux-design skill), and not for writing prose answers (answer in chat).
---

# html-artifact

Produce **one portable HTML file** that behaves like a Claude Artifact: self-contained, openable
by double-click, no server, no build step, no required network — and genuinely well designed.

```text
one .html file = the artifact       (this skill owns its craft)
the repo's Markdown = source of truth (never replaced by the artifact)
```

Read the reference files listed under **References** before you write the artifact.

## When this applies

- The deliverable is a **self-contained HTML document** the user can open, share, print, or keep:
  a report, dashboard, architecture/explainer, comparison, interactive tool, or design reference.
- The user says: "HTML artifact", "single-file HTML", "standalone page", "self-contained",
  "make a dashboard/report/explainer/tool as HTML", or "something I can open in a browser".

## When this does **not** apply

- Editing an existing web app's components/stylesheet — use that project's stack (and the
  `ux-design` skill for product UI + its `DESIGN.md` token contract).
- A prose answer, code snippet, or short explanation — answer in chat. Do not wrap a 3-line
  answer in an HTML file.
- A durable project doc that belongs in Markdown — write Markdown; HTML is a *view*, not the
  record (see Asmita overrides).

## Non-negotiables (the artifact contract)

1. **One file.** All CSS in a `<style>` block, all JS in a `<script>` block, all data embedded.
   No separate `.css`/`.js`/asset files, no bundler, no framework build.
2. **Opens with `file://`.** No dev server, no fetch of local files, no CORS assumptions.
3. **No required network.** Prefer zero external requests. If a CDN library genuinely earns its
   place (e.g. a chart or Mermaid), it must degrade gracefully when offline and be pinned.
4. **Deterministic + offline-capable.** No API keys, no telemetry, no runtime fetches to
   third-party services.
5. **Accessible.** Semantic HTML, visible focus, WCAG 2.2 AA contrast, keyboard-operable,
   `prefers-reduced-motion` respected, print-friendly.
6. **Not generic.** Deliberate type/color/spacing — not the default purple-gradient AI look.

## Required first moves

1. **Classify** the artifact: report · dashboard · explainer/diagram · tool/app · design reference
   (see `references/patterns.md` and `references/explainers.md`).
2. **Decide the data.** Real data inline as JSON; synthetic/demo data clearly labelled as such.
   Never embed secrets, tokens, or PII (Asmita: never tenant/PII — STRUCTURE rule 7).
3. **Pick a visual direction** before coding: one type scale, one palette, one layout spine
   (see `references/design-language.md`). Write the tokens in `:root` first.
4. **Write the file**, then self-check against `references/quality-bar.md`.

## Workflow

```text
Classify -> Gather/scope data -> Commit to a visual direction (tokens) ->
Write the single HTML file -> Self-check quality bar -> Report where it lives
```

## References

| Read this | When |
| --- | --- |
| `references/anatomy.md` | Always — the single-file skeleton, `:root` tokens, dark mode, a11y, print |
| `references/design-language.md` | Always — type scale, OKLCH palette, spacing, motion, anti-slop |
| `references/patterns.md` | For reports, dashboards, tools/apps, navigation & affordances |
| `references/explainers.md` | For explainers, diagrams, SVG, Mermaid, slide-like artifacts |
| `references/quality-bar.md` | Before final response — the ship/hold checklist |
| `references/templates.md` | Copy a minimal skeleton to start |

## Asmita overrides

- **Scratch vs durable:** throwaway/experimental artifacts go under the gitignored `.tmp/`;
  durable artifacts are **committed** under **`docs/views/`** — one self-contained `.html` per
  view, named `<slug>-<YYYY-MM-DD>.html`. Reports, walkthroughs, pending lists, approval packs,
  and review artifacts all live there so they travel with the repo (never only in `.tmp/`).
- **Markdown stays the source of truth** for `MILESTONES.md`, `docs/designs/`, `docs/research/`,
  `docs/decisions/`, and `docs/STRUCTURE.md`. An HTML artifact is a *view*; if it produces a
  durable decision, task, risk, or verification result, write that into the Markdown source in the
  same change.
- **Never place tenant data or PII in an artifact** (STRUCTURE rule 7).
- For product UI (auth flows, self-service, admin console) follow the `ux-design` skill and its
  `DESIGN.md` token contract — this skill governs portable artifacts, not shipped app surfaces.
