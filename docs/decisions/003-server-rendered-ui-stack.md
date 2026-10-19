# 003 — Server-rendered UI stack (html/template + embed.FS + HTMX)

- **Status**: accepted (UX.1; `019` §8 Q6/D3; approved 2026-10-16 — HTMX 4 pin resolved in `020c` §8 Q1)
- **Date**: 2026-10-16
- **Owners**: UX foundation design (`020-design-foundation.md` S1)
- **Related**: `docs/designs/UX-design/020-design-foundation.md`,
  `docs/designs/UX-design/020c-layout-shells.md`,
  `docs/designs/UX-design/019-page-inventory-and-ia.md` §4 D3/§8 Q6;
  `docs/research/2026-10-16-technical-ui-tokens-components-and-rendering.md` §3;
  `docs/STRUCTURE.md` §2 rule 6 (small-libs) / §5 (dependencies)

## Context

Asmita needs to serve HTML for three surfaces — the auth/account flows (`M2.5`), the tenant admin
console (`M5.1`), and the operator console (`M5.5`). The product is self-hosted, executed as a
single Go binary, and constrained by the small-libs policy: stdlib-first, no Node/npm build step, no
product-scale frontend framework. The rendering choice also determines the CSP posture (HTMX's eval
features vs a strict no-`unsafe-eval` CSP).

## Decision

Adopt a **server-rendered** stack:

1. **`html/template`** for all HTML, parsed from an **`embed.FS`** with `template.ParseFS`; one
   associated base set, **`Clone()`d per page** so page `{{define "content"}}` blocks never collide.
2. **HTMX** loaded as a single **same-origin vendored** `<script>` for progressive enhancement
   (real `<form>`/`<a>` first; `hx-*` attributes; server returns HTML fragments). **HTMX 4 with
   `hx-csp`/`safeEval` is the **accepted pin** (`020c` §8 Q1, decided 2026-10-16) — no `hx-on:`/`js:`
   attributes, so no `unsafe-eval`.
3. **Hand-authored semantic CSS** on the `020a` token contract (CSS custom properties, `@layer`),
   delivered as content-hashed embedded assets. No CSS *framework* as the system (a classless reset
   may be vendored as a baseline only).
4. **Strict shared CSP** from the first page: `script-src 'self' 'nonce-…'`,
   `style-src 'self' 'nonce-…'`, `img-src 'self' data:`, `font-src 'self'`, `connect-src 'self'`,
   `object-src 'none'`, `base-uri 'none'`, `frame-ancestors 'none'`, plus `nosniff`. The per-tenant
   branding `<style>` and any sanitized custom CSS are emitted with the per-response nonce.

The shared implementation lives in a new lib, **`libs/ui`** (`020-design-foundation.md` S2).

## Consequences

- (+) No Node/build step; pages/templates/CSS ship inside the Go binary; deploy stays single-artifact.
- (+) Strict CSP is achievable without `unsafe-eval`/`unsafe-inline` (S6), which a JS framework would
  make harder.
- (+) Progressive enhancement: pages work with JS disabled; HTMX merely upgrades them.
- (−) Interactivity is server-round-trip; heavy client-side state is deliberately not supported (fine
  for an admin/auth product).
- (−) We own the component CSS/templates (must build `020a`/`020b`); no framework to lean on.
- (−) HTMX is a third-party runtime dependency requiring supply-chain vetting and occasional version
  bumps (`R` §3).

## Alternatives considered

- **`templ` (codegen, type-safe templates)** — faster and compile-checked, but adds a code-generation
  build step; rejected to preserve the no-build, stdlib-first posture. Reversible: templates are
  isolated in `libs/ui`.
- **A SPA (React/Vue/Svelte)** — rejected: Node toolchain, larger CSP surface, contradicts
  self-host/small-libs, and the product is form/table-centric.
- **`gomponents` / `htmgo` / `Gastro`** — third-party HTML-in-Go stacks; rejected on small-libs
  grounds (a single script tag + stdlib templates is lower surface).
- **Server-rendered only, no HTMX** — rejected: full page reloads for every table filter/modal are a
  poor admin UX for no dependency saving worth the cost.
