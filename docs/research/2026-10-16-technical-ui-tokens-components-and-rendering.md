# UI foundation — design tokens, base components, rendering stack & tenant theming

> **Type:** technical · **Date:** 2026-10-16 · **Feeds:** design `UX-design/020` (UX.1 —
> design tokens & base components), the render-stack ADR (D3 from `019`), and the tenant
> custom-CSS control spec (`019` §5.7 / Q8/Q12).
> **Assumptions:** scope = self-hosted, multi-tenant SaaS IAM platform; server-rendered HTML
> (no SPA, no Node build step); stdlib-first small-libs policy; assets embedded in the Go binary
> (`embed.FS`); target = WCAG 2.2 AA.
> **Companion sources:** `019-page-inventory-and-ia.md` (page/route contract, `§5.7` guardrails),
> `docs/STRUCTURE.md` (layout, small-libs policy).

---

## Why this matters (why before what)

### Problem statement
`M2.1` shipped one hard-coded login stub; there is **no reusable visual foundation** — no token
contract, no component library, no shell, and no agreed rendering stack beyond the D3
recommendation in `019`. Every UI-serving task (`M2.5` auth/account, `M5.1` console, `M5.5`
operator) would otherwise improvise its own CSS, type scale, spacing, focus treatment, and
per-tenant branding wiring — producing divergent, inaccessible, un-brandable screens and an
inconsistent URL/asset story. In a multi-tenant SaaS the theming/branding seam is also a
**product capability**, so it must be designed before it is built, not retrofitted.

### Value
A single, implementation-ready token + component + shell contract is the foundation
`UX.2`–`UX.6` wireframe and `M2.5`/`M5.1`/`M5.5` build against. It:
- makes **WCAG 2.2 AA** a property of the tokens/components (not a per-page bolt-on);
- makes **per-tenant branding** a config-driven capability riding the existing
  `tenant_config`/`Effective` seam — with contrast guaranteed server-side;
- fixes the **rendering stack + asset strategy** (embedded, CSP-strict, no build step) so pages
  ship as static, cacheable, single-binary assets.
It feeds the UX proof gate (the approved wireframe set) and de-risks `M2.5`/`M5.1`.

### Criticality & priority
- **Blast radius if absent/wrong:** every user-facing surface inherits the mistake; a bad token
  contract or a client-only theming model is expensive to unwind once `M2.5`/`M5.1`/`M5.5` ship;
  an insecure custom-CSS mechanism is a **cross-tenant credential-harvesting risk** (see §5).
- **Priority:** **product**, in the UX foundation pair (`UX.0` → **`UX.1`**), **now**.
  *Task:* `UX.1` · *Depends:* `UX.0` (approved 2026-10-16) · *Done when:* token spec + component
  inventory in `docs/designs/UX-design/`.

---

## 1. Token architecture & runtime theming

The Design Tokens Community Group published its first stable format, **2025.10**, on 2025-10-28 —
a *Final Community Group Report*, explicitly **not a W3C Standard / Standards Track**
([DTCG 2025.10](https://www.designtokens.org/TR/2025.10/format/); [W3C announcement](https://www.w3.org/community/design-tokens/2025/10/28/design-tokens-specification-reaches-first-stable-version/), confidence: High, Primary). A token is an object with required `$value` and usually `$type`; groups nest and inherit `$type`; aliases use `{token.path}`. Thirteen types are defined. For a **no-build** pipeline the key detail is that DTCG colour values are now **objects** (`colorSpace` + `components`, seven spaces incl. `oklch`) and a bare hex is no longer a valid DTCG colour ([DTCG types](https://github.com/design-tokens/community-group/blob/main/technical-reports/format/types.md), confidence: High, Primary). The **three-tier convention** (primitive/reference → semantic → component; references strictly downward; semantic tokens are the public API) is near-universal but *convention, not spec* ([Figma](https://www.figma.com/resource-library/design-token-architecture/); [Primer](https://www.primer.style/product/primitives/token-names/), confidence: High, Established).

Runtime theming is done with **CSS custom properties**: they inherit and cascade, so a value
declared on an ancestor reaches all descendants ([MDN](https://developer.mozilla.org/en-US/docs/Web/CSS/Guides/Cascading_variables/Using_custom_properties), confidence: High, Primary). The durable structure is: primitives hold literals; **semantic tokens are `var()` aliases re-pointed per theme scope** (`:root`, `[data-theme="dark"]`, or a tenant-scoped ancestor); components read **only** semantic tokens with fallback chains. A tenant override is then one block on a wrapper element, and contrast safety comes from overriding **paired** slots (`--primary` **and** `--primary-fg`), never a single raw colour ([Open Components](https://opencomponents.dev/docs/foundations/design-tokens), confidence: Medium, Established). Theme switching should touch colour/shadow only — never geometry ([css-architecture.com](https://www.css-architecture.com/advanced-theming-dark-mode-implementation/runtime-theme-switching/), confidence: Low).

**Per-tenant white-labeling converges on a small semantic slot set + server-side derivation, not free CSS.** ZITADEL exposes light/dark `primaryColor`/`backgroundColor`/`warnColor`/`textColor`/`logoUrl`/`iconUrl`/`themeMode`/`fontUrls`, deep-merged instance→org ([ZITADEL branding](https://zitadel.com/docs/guides/manage/customize/branding), confidence: High, Primary). Keycloak is theme-per-realm; its newer **Quick Theme** edits only PatternFly global CSS variables ([Keycloak themes](https://www.keycloak.org/ui-customization/themes); [Quick Theme](https://www.keycloak.org/ui-customization/quick-theme), confidence: High, Primary). Logto layers org→app→omni branding: logo/favicon, primary colour (light+dark), custom CSS, hide-branding ([Logto](https://docs.logto.io/customization/match-your-brand), confidence: High, Primary). Auth0's no-code editor exposes ~20 named colours/fonts/radii; org branding surfaces only `logo_url` + two colours; ACUL publishes `--ul-theme-*` variables ([Auth0](https://auth0.com/docs/customize/login-pages/universal-login/customize-themes), confidence: High, Primary). Clerk ships a small variable set (`colorPrimary`, `colorNeutral`, `colorForeground`, `colorPrimaryForeground`, `fontFamily`, `spacing`, plus ring/muted/border/modal-backdrop) deriving variants via `color-mix()`/RCS ([Clerk](https://clerk.com/docs/js-frontend/guides/customizing-clerk/appearance-prop/variables), confidence: High, Primary). WorkOS AuthKit is strictest: **four colours** × light/dark, everything else derived ([WorkOS](https://workos.com/docs/authkit/branding), confidence: High, Primary).

**Dark mode is a designed mode, not an inversion:** a separate palette re-pointed at the same semantic keys, elevation via progressively lighter surfaces, base deep-gray not pure black ([zeroheight](https://zeroheight.com/learn/implementing-dark-mode-with-design-tokens/), confidence: High, Established; [Material 3](https://m3.material.io/styles/color/system/overview), confidence: High, Primary).

**OKLCH is Baseline Widely Available since 2025-11-09** (Chrome/Edge 111, Firefox 113, Safari 15.4) ([MDN oklch](https://developer.mozilla.org/en-US/docs/Web/CSS/Reference/Values/color_value/oklch); [caniuse](https://caniuse.com/css-oklch), confidence: High, Primary). Fallback: emit an sRGB hex line before the oklch line; oklch can exceed sRGB and needs gamut mapping.

**Guaranteeing WCAG AA for arbitrary tenant colours** is a server-side computation: ratio `(L1+.05)/(L2+.05)`; if it fails, hold hue+chroma and move **only OKLCH lightness** until it passes. Lea Verou measured that **white text passes WCAG 2.1 for any colour with OKLCH L < 62.3%** ([Verou](https://lea.verou.me/blog/2024/contrast-color/), confidence: High, Established); APCA's flip is ~70% or XYZ Y > 0.36. `contrast-color()` (CSS Color 5) exists but does **not** guarantee 4.5:1.

> **Conflicts:** token vocabulary differs across vendors (primitive vs reference, system vs semantic). Threshold 62.3% (WCAG-guaranteed) vs 70% (APCA readability) — pick 62.3% when AA is contractual.
> **Gaps:** no 2026 primary source on WCAG 3/APCA standardization; vendors document branding *knobs*, not their internal contrast-clamping.

## 2. WCAG 2.2 AA constraints for components

WCAG 2.2 (W3C Recommendation, 2023-10-05) is backwards-compatible: 2.2 AA implies 2.1 AA. The criteria that bind a component library: **2.5.8 Target Size (Minimum) (AA)** — pointer targets ≥ 24×24 CSS px, with inline/user-agent/essential/spacing exceptions ([Understanding 2.5.8](https://www.w3.org/WAI/WCAG22/Understanding/target-size-minimum.html), confidence: High, Primary); **2.4.11 Focus Not Obscured (Minimum) (AA)** — focused element must not be *entirely* hidden by author content ([WCAG 2.2](https://www.w3.org/TR/WCAG22/), confidence: High, Primary); **2.5.7 Dragging Movements (AA)** — dragging needs a single-pointer alternative; **3.3.8 Accessible Authentication (Minimum) (AA)** — no cognitive-function test (memory/transcription) without an alternative/mechanism; blocking paste/autofill on login fails it ([Understanding 3.3.8](https://www.w3.org/WAI/WCAG22/Understanding/accessible-authentication-minimum.html), confidence: High, Primary). Level A: **3.3.7 Redundant Entry** (don't re-ask info already given; browser autofill is *not* sufficient), **3.2.6 Consistent Help** (help in a consistent relative order — one fixed slot in the shell). **2.4.13 Focus Appearance is AAA, not AA** — our AA floor is 2.4.7 (visible indicator) + 1.4.11 (≥3:1) + 2.4.11; a 2–3 px offset outline or two-tone ring satisfies both AA and the AAA metric ([Understanding 2.4.13](https://www.w3.org/WAI/WCAG22/Understanding/focus-appearance.html), confidence: High, Primary).

Contrast: **1.4.3** text ≥ 4.5:1 (large ≥ 3:1; *disabled/inactive* exempt); **1.4.11** non-text (borders, toggles, icon buttons, focus rings) ≥ 3:1 — read-only fields are active and must pass, only genuinely disabled are exempt. Forms: programmatic labels (**3.3.2**), text error identification (**3.3.1**) + suggestion (**3.3.3**), required marked by text not colour (**1.4.1**), correct `autocomplete` tokens (**1.3.5**). Keyboard: all functionality via keyboard (**2.1.1**), no keyboard trap (**2.1.2** — modals may hold focus but must have an explicit Esc/close escape and restore focus). Motion: honor `prefers-reduced-motion` (**2.3.3**); moving/live content >5 s needs pause/stop/hide (**2.2.2**).

**2026 state:** WCAG 2.2 AA is the correct target for an enterprise/government-facing IAM product. EN 301 549 v4.1.1 (2026-09) adopts WCAG 2.2 but awaits Official Journal citation, so the legally harmonized reference is still 2.1 AA under the EAA/WAD ([AccessibleEU](https://accessible-eu-centre.ec.europa.eu/content-corner/news/european-accessibility-standard-en-301-549-has-been-updated-2026-09-07_en), confidence: High, Established). **WCAG 3.0** remains a Working Draft ([WD-wcag-3.0 2026](https://www.w3.org/TR/2026/WD-wcag-3.0-20260226), confidence: High, Primary).

> **Conflicts:** 2.4.13 is frequently miscited as AA (it is AAA). Disabled-state contrast has no WCAG floor (advisory ≥3:1).
> **Gaps:** exact 2.5.8 spacing-exception geometry must be checked against normative key terms if encoded in a test; EN 301 549 citation timing pending.

## 3. Go SSR + HTMX + CSP

`html/template` consumes an `embed.FS` directly via `template.ParseFS`; the same FS feeds `http.FileServer` for assets ([pkg.go.dev/embed](https://pkg.go.dev/embed), confidence: High, Primary). Parse once at startup into one associated set; use `{{define "base"}}`/`{{block "content"}}` inheritance. The known trap — same-named `{{define}}` blocks overwriting across glob-parsed files — is solved with `Clone()` (base set → clone → parse the one page) ([Go template example](https://go.googlesource.com/example/+/master/template/main.go), confidence: High, Primary). For HTMX fragment responses, render into a `bytes.Buffer` first, then write (no half-written 200 on error).

**HTMX: 4.0.0 shipped 2026-08-28**; 2.0.11 (2026-09-22) remains the npm `latest` **by deliberate choice** ([htmx announcements](https://four.htmx.org/announcements/2026-08-28-htmx-4.0.0-is-released); [CHANGELOG](https://github.com/bigskysoftware/htmx/blob/HEAD/CHANGELOG.md), confidence: High, Primary). Loaded by one `<script>` tag (CDN or vendored — vendoring suits `embed.FS`). Attributes: `hx-get/post`, `hx-target`, `hx-swap`, `hx-trigger`, `hx-indicator`; `hx-boost` upgrades links/forms. The server returns an HTML fragment; detect fragment requests via `HX-Request`/`HX-Target`/`HX-Boosted`.

**CSP (critical):** HTMX does **not inherently require `unsafe-eval`/`unsafe-inline`.** `new Function()` is used only for *optional* features (event filters, `hx-on:*`, `js:`/`javascript:` values); omit them and no `unsafe-eval` is needed ([htmx 4 CSP docs](https://four.htmx.org/docs), confidence: High, Primary; maintainer confirmation for 2.x in [issue #3063](https://github.com/bigskysoftware/htmx/issues/3063), confidence: High, Primary). Caveats: 2.x applies inline nonces inconsistently and injects indicator CSS as inline `<style>` (set `includeIndicatorStyles:false` or nonce it); scripts in swapped fragments have nonce quirks ([#3418](https://github.com/bigskysoftware/htmx/issues/3418), confidence: High, Primary). **htmx 4 ships `hx-csp`** (per-request nonce, Trusted Types, `safeEval:true`) and uses Constructable Stylesheets (no style nonce needed); config via `<meta name="htmx-config">`, and `mode:"same-origin"` by default ([hx-csp](https://four.htmx.org/extensions/hx-csp); [What's new in 4](https://four.htmx.org/docs/whats-new-in-htmx-4), confidence: High, Primary). Conservative target: `script-src 'self' 'nonce-…'`, `style-src 'self'`, no `unsafe-eval`.

**Asset caching:** `embed` files have zero `ModTime` ([go#44854](https://github.com/golang/go/issues/44854)) and Go does not auto-ETag them ([go#60940](https://github.com/golang/go/issues/60940)) — so use **content-hashed filenames** computed at startup, served `Cache-Control: … immutable` + `ETag`; HTML shell `no-store`; `text/css` + `X-Content-Type-Options: nosniff`. Expose hashed paths via a template `FuncMap`. (confidence: High, Established.)

**Progressive enhancement** is native: `hx-boost` degrades to full page loads; wrap interactions in real `<form action>`/`<a>` and branch on `HX-Request`.

Alternatives: **templ** (codegen, type-safe, faster — adds a build step), **gomponents** (HTML-in-Go, third-party), **htmgo/Gastro** (heavier). For stdlib-first + single-binary, `html/template` + `embed.FS` + base/`block` + `Clone` is the lowest-dependency fit (confidence: High, Primary).

> **Open questions:** htmx **2 vs 4** (4 fixes CSP but is `next` on npm and changes attribute inheritance) — decide in the design; confirm no required feature forces `unsafe-eval`.

## 4. Classless CSS baselines & the self-host aesthetic

All surveyed projects are MIT and vendorable as a single compiled `.css` (no build): **Pico.css** (class-light, <10 classes, ~9–10 kB classless) — **critical: Pico is archived/unmaintained in 2026 (v2.1.1 final, MIT still permits forking, name/logo excluded)** ([picocss/pico](https://github.com/picocss/pico), confidence: High, Primary); **Water.css** (fully classless, variable-themed, <2 kB goal) ([kognise/water.css](https://github.com/kognise/water.css)); **new.css** (classless, 4.8 kB) ([xz/new.css](https://github.com/xz/new.css)); **MVP.css** (~10 kB, "amped-up reset") ([andybrewer/mvp](https://github.com/andybrewer/mvp)); **Simple.css** (mostly classless, ~10 kB, local font stack + auto dark) ([kevquirk/simple.css](https://github.com/kevquirk/simple.css)); **Marx** (classless, `:where()` + cascade layers + `light-dark()`, very recent browsers) ([mblode/marx](https://github.com/mblode/marx)); **Sakura** (minimal, duotone variables) ([oxalorg/sakura](https://github.com/oxalorg/sakura)). A maintained index exists ([dbohdan/classless-css](https://github.com/dbohdan/classless-css), confidence: High, Established).

**Open Props** is a *token source*, not a framework: 500+ custom properties (colours, sizes, radii, shadows, easings, animations, fonts), **4.0 kB Brotli** + optional 1.3 kB normalize, MIT, framework-agnostic, also exports JSON/Style-Dictionary ([open-props.style](https://open-props.style/); [LICENSE](https://github.com/argyleink/open-props/blob/main/LICENSE), confidence: High, Primary). Caution: vivid default palette — override rather than use raw.

The **self-host/minimal aesthetic (2025–26)**: high density, 1px borders over shadows, near-achromatic or dark surfaces with one restrained accent, monospace as a *personality* font (labels/IDs/tables), local/system font stacks, small radii (2–4 px), no gradients/illustration chrome. Reference products to eyeball directly: **Gitea** (MIT self-hosted), Plausible, Tailscale, Grafana, Vault, Linear, Resend. (Reconstruction specs are tier-Low; verify visually.)

> **Conflicts:** Simple.css size (~10 kB official vs "4 kB" older post); MVP.css (~10 kB official vs ~7 kB third-party). Water.css "<2 kB" is a goal, not verified.
> **Gaps:** exact byte sizes for Marx/Sakura unverified; Pico's archived status means no upstream fixes.

## 5. Tenant custom-CSS isolation & sanitization

OWASP states plainly that user-supplied CSS "is a considerable risk" — XSS (legacy), exfiltration, UI manipulation — with the canonical exfil example brute-forcing a CSRF token one char per request via `input[name=csrf][value^=a]{background:url(…)}` ([OWASP WSTG-CLNT-05](https://owasp.org/www-project-web-security-testing-guide/latest/4-Web_Application_Security_Testing/11-Client-side_Testing/05-Testing_for_CSS_Injection.html), confidence: High, Primary). This is not theoretical: **CVE-2026-86738 (Snipe-IT, 2026-09)** is a near-exact model of the Asmita threat — a Custom CSS field with `@import` + attribute-selector rules rendered for *other* admins, exfiltrating CSRF tokens ([SentinelOne](https://www.sentinelone.com/vulnerability-database/cve-2026-86738); [GHSA-pvcw-mp8q-mj39](https://github.com/grokability/snipe-it/security/advisories/GHSA-pvcw-mp8q-mj39), confidence: High, Primary/Established). Modern primitives extend this: `:has()` blind exfiltration ([PortSwigger](https://portswigger.net/research/blind-css-exfiltration)) and `@font-face`/metric fingerprinting ([FashionFauxPas, S&P'23](https://www.cs.uic.edu/~polakis/papers/lin-sp23.pdf); [NDSS'25](https://www.ndss-symposium.org/wp-content/uploads/2025-s238-paper.pdf)). Legacy JS vectors (`expression()`, `-moz-binding`, `behavior`) are dead in modern browsers but Go's own `html/template/css.go` still filters `expression`/`mozbinding` ([Go src](https://go.dev/src/html/template/css.go), confidence: High, Primary).

**Allowlist, not blocklist, and parse-to-AST-and-rebuild (never regex):** CVE-2026-68747 broke a regex allowlist because non-matching input (`@import`) passed through uninspected ([OSV](https://api.osv.dev/v1/vulns/CVE-2026-68747), confidence: High, Primary). `sanitize.css` is a *reset, not a sanitizer*; DOMPurify allows CSS by default and is an HTML sanitizer. Mature models: Ruby `Sanitize`, Python `bleach.css_sanitizer`. **For a Go/non-Node stack the pragmatic parsers are `github.com/tdewolff/parse/v2/css` or `aymerick/douceur`** — no mature Go CSS *sanitizer* exists, so Asmita builds the allowlist. Allowlist should **exclude** all at-rules except `@media`/`@supports`/`@keyframes`, `@import`/`@font-face`, any `url()`, `content:` with `url()`, `behavior`/`-moz-binding`/`expression()`, `position: fixed/sticky` + `z-index` (overlay redress), and exfil selector features (`[attr^=]`/`$=`/`*=`/`:has()`/`:visited`), and custom-property definitions that could pierce isolation; **include** colours, typography, spacing, borders, colour-only backgrounds, flex/grid, transitions. (confidence: High, Primary/Established.)

Selector **scoping** requires rewriting every selector through the AST with a mandatory per-tenant prefix. **Shadow DOM does not help for light-DOM restyling** — it provides functional, not trust, encapsulation ([W3C Shadow DOM](https://www.w3.org/TR/2012/WD-shadow-dom-20120522); [MDN scoping](https://developer.mozilla.org/en-US/docs/Web/CSS/Guides/Scoping), confidence: High, Primary).

**CSP on a shared origin:** a per-**response** CSP is feasible (the server knows the tenant → `style-src 'nonce-…'`, nonces per-response random; a `sha256` hash of the sanitized block is an alternative) ([MDN CSP](https://developer.mozilla.org/en-US/docs/Web/HTTP/CSP), confidence: High, Primary). Strict `img-src`/`font-src` blocks an exfil fetch even if the sanitizer misses a `url()`. But CSP does **not** isolate tenants from each other on one origin — true origin isolation needs a **separate CSS origin/subdomain** (the `*.github.io` model). (confidence: High, Primary.)

**Precedent:** the cross-tenant *admin-console* case (Asmita's shared-origin SaaS) has **no safe public precedent** — it is strictly harder than site-branding, where the blast radius is the tenant's own visitors.

**Recommended v1 posture (residual risks explicit):** parse → strict allowlist → rewrite selectors under a per-tenant wrapper prefix → nonce'd `<style>`; pair with CSP (`style-src 'nonce-…'`, `img-src`/`font-src`/`connect-src 'self'`) + `nosniff`. **Accept and document:** in-scope UI redress by a tenant against their own users; CSS fingerprinting; denial-of-style defacement; and the shared-origin limit (per-tenant CSP confines *resources*, not *trust*). **Escalation path:** a dedicated CSS origin. (confidence: High.)

> **Conflicts:** OWASP notes CSS→JS is legacy-only; trust OWASP/Go stdlib. `sanitize.css` widely mistaken for a sanitizer.
> **Gaps:** no vendor post-mortem from Squarespace/Shopify/WordPress.com on their isolation internals; no mature Go sanitizer; browser mitigations for attribute-selector requests are non-standard.

---

## Key findings

1. **The theme seam must be semantic CSS custom properties overridden per tenant on a wrapper**, with paired foreground slots — not free CSS — matching where Auth0/WorkOS/Clerk/ZITADEL converge (§1).
2. **WCAG 2.2 AA is a token/component property**: 24×24 targets, 4.5:1/3:1 contrast, visible focus ≥3:1, no paste-blocking on login, correct `autocomplete`, `prefers-reduced-motion` (§2).
3. **The rendering stack is safe with strict CSP if we avoid HTMX's eval-only features**; htmx 4's `hx-csp`/`safeEval` removes the last `unsafe-eval` need; assets need content-hashed, immutable caching because `embed` has no mtime (§3).
4. **Classless CSS baselines are vendorable but low-ceiling; Open Props is a better *token source* than a framework, and Pico is now unmaintained** — so hand-author semantic CSS on a small token base (§4).
5. **Tenant custom CSS is the biggest security risk of the whole UX track**; the v1 safe posture is parse→allowlist→scope→nonce on a single origin, with residual per-tenant redress risk explicitly accepted (no safe precedent on a shared admin origin) (§5).

## Strategic recommendations

1. **Adopt W3C-DTCG-shaped three tiers in CSS custom properties** (primitive → semantic → component), semantic = the only public token surface, per-tenant overrides only on paired semantic slots. Evidence: §1.
2. **Derive contrast server-side in Go** (hold OKLCH hue/chroma, clamp lightness; white-on-brand guaranteed below L≈62.3%). Evidence: §1.
3. **Adopt htmx 4 + `hx-csp`/`safeEval`, no `hx-on:`/`js:`**, strict `script-src 'self' 'nonce-…'` + `style-src 'self'`; content-hashed embedded assets, `immutable` + ETag. Evidence: §3.
4. **Hand-author minimal semantic CSS on a small primitive token base** (own the contract); do not adopt a classless framework as the system (vendored baseline optional as a reset). Evidence: §4.
5. **Implement §5.7's custom-CSS guardrails as parse→AST-allowlist→selector-scope→per-response nonce**, ban `position:fixed`/`z-index`/`@import`/`url()`/attribute-substring selectors, and document the accepted shared-origin residual risk; escalate to a separate CSS origin only if demanded. Evidence: §5.

## Risks & uncertainties

- **htmx 2 vs 4** is an open product decision (4 is CSP-clean but `next` on npm and changes semantics) — resolve in the design.
- No mature **Go CSS sanitizer**: the allowlist must be built and is security-critical (test plan must include the OWASP exfil vectors + CVE-2026-86738 pattern).
- Classless-framework and aesthetic reconstructions are low-tier; verify visually against Gitea/Plausible/Tailscale/Vault before locking the palette.
- Pico is unmaintained; any vendored baseline must be treated as frozen and owned by us.
- WCAG 3.0 / APCA timing is unsettled; design to 2.2 AA now.

## Next steps

- Feed `UX-design/020` (UX.1): token table, component inventory (full state matrices), shell specs, and the render-stack ADR.
- Produce the `019` §5.7 custom-CSS **control spec** as a bounded sub-design (owned by the same UX.1 / `M5.1` hand-off).
- Decide htmx 2 vs 4 in the design's §8 open questions.
