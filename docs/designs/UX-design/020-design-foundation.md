# 020 — Design foundation (tokens · base components · layout shells)

> **Status**: `APPROVED` (2026-10-16 — UX.1; approved by user 2026-10-16 after Q1 + all sub-design questions answered).
> **Part**: UX (`docs/designs/UX-design/`) · **Milestone task**: `UX.1` (design tokens & base
> components) · **Depends**: `UX.0` (`019`, approved 2026-10-16) · **Done when**: token spec +
> component inventory in `docs/designs/UX-design/`; matches small-libs/self-host aesthetic.
> **Feeds**: `UX.2` (auth-flow wireframes → `M2.5`), `UX.3` (self-service → `M2.5`), `UX.4`
> (console → `M5.1`/`M5.5`), `UX.5` (audit/error/empty/loading → `M5.1`), `UX.6` (handoff spec).
> **Companion**: `020-design-foundation.html` (same dir) at review time.
> **Research**: `docs/research/2026-10-16-technical-ui-tokens-components-and-rendering.md`
> (cited as `R`), and `docs/research/2026-10-16-technical-iam-ui-ia-and-rendering.md` (`019`'s
> research, cited as `R019`).
> **Sibling sub-designs** (this doc is the umbrella/index):
> [`020a-design-tokens.md`](020a-design-tokens.md) ·
> [`020b-base-components.md`](020b-base-components.md) ·
> [`020c-layout-shells.md`](020c-layout-shells.md) ·
> [`020d-apple-theme-and-material.md`](020d-apple-theme-and-material.md)
> (the 2026-10-26 amendment: Apple-standard palette + Liquid Glass material; it re-points `020a`
> §4–§5 and `020c` §3.1/§6).
> **ADR**: `docs/decisions/003-server-rendered-ui-stack.md` (adopted from `019` §8 Q6/D3).
> **Related**: `019` (page inventory, routes, §5.7 branding/custom-CSS guardrails),
> `M2-authentication/016` (login surface is ours), `00-global/017` (tenant config registry),
> `00-global/018` (config cache/resolution), `MILESTONES.md` UX table + Part 6 `M5.5`.

---

### Why We're Building This

#### Problem statement

`M2.1` shipped exactly one hard-coded login page (`modules/authn/internal/loginstub/handler.go` —
an inline `<template>` with no CSS). There is **no visual foundation**: no token contract, no base
component library, no layout shell, and no decided rendering stack beyond the *recommendation* in
`019` §4 D3. Every UI-serving task (`M2.5` auth + account, `M5.1` console, `M5.5` operator) would
otherwise invent its own colors, type scale, spacing, focus treatment, component markup, and
per-tenant branding wiring in isolation — producing divergent, inaccessible, un-brandable screens,
duplicated CSS, and an inconsistent asset/caching story across modules. In a multi-tenant SaaS the
theming/branding seam is a **product capability** (each tenant brands their own tenant surfaces),
so it must be designed once, before it is built, not retrofitted onto three surfaces.

#### Value

- **One contract every UI task consumes.** A single token + component + shell foundation is what
  `UX.2`–`UX.6` wireframe against and `M2.5`/`M5.1`/`M5.5` build from — it removes per-task
  improvisation of visual language, the exact drift the design-first UX track exists to prevent.
- **Accessibility as a property of the foundation.** WCAG 2.2 AA (contrast, 24×24 targets, visible
  focus, no paste-blocking, reduced-motion) is baked into tokens/components once, not re-audited per
  page — it makes the UX proof gate (approved wireframe set) achievable.
- **Branding rides the existing config seam.** Per-tenant branding becomes a `tenant_config`
  capability resolved through `contract.ConfigReader.Effective` (`017`/`018`) with contrast
  **guaranteed server-side** — no parallel config mechanism, no client-trust.
- **Fixes the render stack early.** The server-rendered + embedded-asset + strict-CSP decision is
  cheap now and expensive after three surfaces ship (ADR `003`).

#### Criticality & priority

- **Blast radius if absent:** all of `UX.2`–`UX.6` and the three UI builds stall or diverge; the
  token/component contract is the most expensive artifact to change later (it touches every page).
  **If wrong:** an insecure tenant custom-CSS mechanism is a **cross-tenant credential-harvesting
  risk** (`R` §5; CVE-2026-86738 is a near-exact precedent); a bad token tier leaks into every page.
- **Priority:** **product** (it *is* the UX foundation deliverable), **now**, second of the UX
  foundation pair (`UX.0` → `UX.1`). Design-only, **parallel-safe** with Parts 2–3 (`Depends: UX.0`
  in-track only).
- **Task id + Depends → Done when:** `UX.1` · `UX.0` → token spec + component inventory in
  `docs/designs/UX-design/`; matches small-libs/self-host aesthetic. Downstream: `UX.2`–`UX.6`.

---

### 0. Split decision (why four docs)

`UX.1` spans **three bounded concerns with independent approval value**, plus a cross-cutting
ADR, so per the repo's "split large designs into sub-designs" directive it is decomposed rather
than shipped as one monolith:

| Doc | Bounded concern | Independently approveable because |
| --- | --- | --- |
| **`020`** (this) | Umbrella: shared decisions + index | It is the shared contract (render stack, module location, theming seam) the three children obey |
| **`020a`** | Design tokens & theming (the data contract) | The token namespace + branding slot set is a stable API `020b`/`020c` and all tenants depend on |
| **`020b`** | Base components (inventory + state matrices) | The component API + a11y matrix is what wireframes (`UX.2`–`UX.5`) compose |
| **`020c`** | Layout shells (+ feeds the ADR) | Shell composition/focus order/routing slots is where the render stack binds |

**Alternatives considered:** (A) **one monolithic `020`** — rejected: ~4× the size, one approval
point for three separable contracts, harder to grill; (B) **two docs** (tokens vs
components+shells) — rejected: components and shells have distinct consumers and distinct risk
profiles (§5.7 security lives in tokens+shells, a11y matrix lives in components); (C) **four docs**
— **chosen**. The ADR is a separate `docs/decisions/003` artifact per repo convention, not a design
doc.

---

### 0b. Extensibility & seam check

| Question | Answer |
| --- | --- |
| Seam(s) introduced | **Theme/token seam** (per-tenant branding) — an *extension point*. **Component/shell sets are sealed** — *sealed because* they are the UI's structural contract, and no plausible consumer registers/removes core components at runtime (rule 10). |
| Default shown | A built-in default theme + default shells ship in `libs/ui`; unset branding → default. |
| Override proof | The branded-tenant render test (`020a` T8, `020c` S4/S5) proves an override reaches the page and that auth/operator shells ignore it. |
| Data source (reuse, not new) | Branding rides `directory.tenant_config` via `contract.ConfigReader.Effective` (`017`/`018`) — no parallel store (`019` §0). |
| Contract check | No event/OpenAPI/DB change in UX.1 (design only). The token namespace + component API is the versioned contract later builds consume. |
| Rule 10 deferrals | i18n/locale seam and notifications/email-template seam are **not** built (one locale/consumer; `019` §0). |
| Swappable lib | `tdewolff/parse/v2/css` (sanitizer) and HTMX are the only third-party pieces, each confined (parser behind the `M5.1` sanitizer; HTMX behind one `<script>` + `hx-*` attributes) — swappable without core change. |

### 0c. Implementation layout (the `libs/ui` module this design specifies)

`UX.1` is design-only — it creates **no code**. It specifies the `libs/ui` module that the first
consuming build (`M2.5`) creates. The layout the implementer must follow:

```
libs/ui/
  go.mod                      # module github.com/VinodAtwal/Asmita/libs/ui (name fixed here)
  assets.go                   # go:embed static/* templates/*; ParseFS; hashing; Render()
  template.go                 # base set + Clone() per page (§020c §4); static FuncMap (asset/t only —
                              #   nonce/branding are Page fields, not funcs; F6)
  branding.go                 # Branding type, RegisterBranding(reg), BrandingFrom(eff)  (§020a §8.2)
  style.go                    # RenderStyle(nonce, opts) — token overrides + custom CSS  (§020a §8.5)
  static/
    base.css                  # @layer reset, tokens   (primitives + semantic tokens)
    components.css            # @layer base, components
  ui.js                     # tiny, no-eval, same-origin: drawer/menu/tab keyboard, focus-trap
                            #   (for non-<dialog> overlays), data-focus after HTMX swap, copy chip
                            #   Modals use native <dialog> → built-in focus-trap + Esc + inert.
  htmx-<ver>.min.js         # vendored HTMX (pinned)
  templates/
    shell/auth.html · shell/account.html · shell/console.html · shell/operator.html
    components/*.html       # 020b components as {{define}} partials
    pages/*.html            # one {{define}}d page per route (UX.2–UX.5 compose these)
  internal/oklch/oklch.go     # stdlib-only parse + sRGB/luminance/contrast (§020a §8.4)
```

New dependency to record in `docs/STRUCTURE.md` §5 (same change that first uses it): 
`github.com/tdewolff/parse/v2` (CSS parser for the sanitizer). **No** third-party colour library
(`internal/oklch` is stdlib-only).

---

### 1. Scope (umbrella)

#### 1.1 In scope
- **Shared decisions** (§3 below): render stack, where UI code lives, how tokens are delivered, the
  theming/branding seam, the module/asset location, and conventions — obeyed by `020a`–`020c`.
- **Token contract** → `020a` (three-tier CSS custom properties, OKLCH palette, dark mode,
  per-tenant branding slots + server-side contrast derivation).
- **Component inventory + state matrices + a11y** → `020b`.
- **Layout shells** (auth / account / console / operator) + responsive + focus order → `020c`.
- **Render-stack ADR** → `docs/decisions/003-server-rendered-ui-stack.md`.

#### 1.2 Out of scope (explicitly deferred)
- **Per-page wireframes / interaction detail** → `UX.2`–`UX.5`; consolidated → `UX.6` `spec.md`.
- **The actual production templates for real pages** — `UX.1` specifies the foundation and the
  component/shell *contracts*; the pages are built by `M2.5`/`M5.1`/`M5.5` per the wireframes.
- **The custom-CSS sanitizer *implementation*** — `019` §5.7 guardrails + `R` §5 define the control
  spec here; the code is built by `M5.1` (the change that first consumes it).
- **Rebuilding the operator console's own design system** — Family E inherits `020b`/`020c` but is
  **not tenant-branded** (`019` §3.3).
- **i18n/locale, email templates, marketing pages** — deferred (`019` §0).

---

### 2. Constraints (inherited; not re-litigated)

- **Route/namespace contract** is fixed by `019`: `/t/{tenant}/{auth,account,admin}` (D1-A),
  `/t/{tenant}/admin/v1/*` API (Q2), operator `ops.{host}/platform/*` (Q9). Shells must fit these.
- **Branding rides `tenant_config`** via `contract.ConfigReader.Effective` (`017`/`018`) — **no
  parallel config mechanism** (`019` §0).
- **Module boundaries** (`scripts/check-boundaries.sh`): a shared UI foundation consumed by
  `authn` (A+B), a new console surface (`M5.1`), and operator (`M5.5`) cannot live in any one
  module — it lives in a **`libs/` package** (libs may only import libs; modules may import libs).
- **Small-libs policy** (`STRUCTURE.md` §2 rule 6/§5): stdlib-first; no Node/build step; no
  framework-scale dependency. New deps are justified in the same change.
- **WCAG 2.2 AA** is the accessibility target (`R` §2).
- **Rule 10 (no seam at first use):** i18n/locale and notifications seams are **not** built now
  (only one locale/consumer) — tokens ship an i18n-ready string convention but no framework.

---

### 3. Shared decisions (S1–S7 — binding on `020a`/`020b`/`020c`)

| # | Decision | Rationale / evidence |
| --- | --- | --- |
| **S1** | **Render stack = server-rendered `html/template` + `embed.FS` + HTMX + hand-authored semantic CSS.** No SPA, no Node build step, no CSS framework as the system. Adopted from `019` §8 Q6/D3; codified in **ADR `003`**. | `R` §3/§4: lowest-dependency fit for stdlib-first + single-binary; `ParseFS` + `Clone()` per page; `embed` assets cached by content-hash. |
| **S2** | **The shared foundation lives in a new lib: `libs/ui`** (module `github.com/VinodAtwal/Asmita/libs/ui`). It owns: the embedded CSS (`embed.FS`), base/component/shell templates, the `template.FuncMap` helpers, the CSP-nonce helper, the token+branding renderer, and the Go types for branding. | Boundary test: modules→libs allowed; libs→libs only. Consumers: `authn` (A+B), console surface (`M5.1`), operator (`M5.5`). |
| **S3** | **Tokens are delivered as CSS custom properties** authored as CSS in `libs/ui` (no DTCG-JSON build step — no-build policy). Names/structure **follow** the DTCG three-tier convention (primitive → semantic → component) and the semantic tier is the only public surface. | `R` §1: DTCG 2025.10 is stable-but-not-Standard and its color values are objects; a build step violates small-libs; hand-authored properties give the same contract. |
| **S4** | **Theming seam = per-tenant branding resolved from `tenant_config` → `contract.ConfigReader.Effective`, rendered server-side into a `<style>` block that overrides semantic token slots.** Colour safety (WCAG AA) is computed **in Go** before output. | `R` §1: vendors (WorkOS/Auth0/Clerk/ZITADEL) converge on a small semantic slot set + server-side derivation; `019` §5.7 Layer 1. Owned by `G1` (registry keys) + the UI consumer. |
| **S5** | **Custom CSS (Layer 2, `019` §5.7) is opt-in, scoped to a wrapper class, sanitized by an allowlist AST pass, and emitted as a per-response nonce'd `<style>`; it is never emitted on auth pages A1–A16.** Fixed shared strict CSP (not per-tenant). | `R` §5: parse→allowlist→scope→nonce is the safe v1 posture; no per-tenant CSP on a shared origin; CVE-2026-86738 precedent. |
| **S6** | **Strict CSP from the first page:** `script-src 'self' 'nonce-…'`, `style-src 'self' 'nonce-…'`, `img-src 'self' data:`, `font-src 'self'`, `connect-src 'self'`, `object-src 'none'`, `base-uri 'none'`, `frame-ancestors 'none'` + `X-Content-Type-Options: nosniff`. HTMX is loaded by one same-origin vendored `<script>` (no `unsafe-eval`). | `R` §3: HTMX needs no eval if `hx-on:`/`js:`/event-filters are avoided; htmx 4 `hx-csp`+`safeEval` removes the last need. |
| **S7** | **Naming/casing conventions:** semantic token prefix `--a-` (Asmita), components use BEM-lite `a-<block>[__<el>][--<mod>]`, one HTML `class` per component, states via `data-*`/`:state` not extra classes; CSS organised in `@layer` (reset → tokens → base → components → utilities). | `R` §1/§4: theme switching touches colour/shadow only; a flat, owned contract avoids AI-slop drift; `@layer` gives deterministic cascade. |

---

### 4. Fit in the global picture

- Serves `UX.1`'s *Done when* directly; unblocks `UX.2`–`UX.6` and de-risks the three UI builds.
- New lib `libs/ui` (S2) is the only new module; no event/OpenAPI/schema change in UX.1 (design
  only). The one *contract* it introduces for later builds is the token namespace + component API.
- Branding keys become `017` registry entries (`ui.branding.*`) owned by `G1` in the same change
  that first consumes them — never a parallel store.
- It does **not** build pages, the sanitizer code, or the operator design system (deferred, §1.2).

---

### 5. Standards adherence

| Standard / convention | How this design adheres | Where it applies later |
| --- | --- | --- |
| W3C-DTCG token format 2025.10 (shape only) | Three-tier, `{alias}`-style references, oklch color components | `020a` |
| WCAG 2.2 AA (W3C Rec 2023-10-05) | Contrast 1.4.3/1.4.11, targets 2.5.8, focus 2.4.7/2.4.11, auth 3.3.8, reduced-motion 2.3.3 | `020a`–`020c`, every page |
| OWASP WSTG-CLNT-05; CVE-2026-86738 | Custom-CSS allowlist/scope/nonce control spec | `020a`, `M5.1` |
| CSP Level 3 (nonce/hash, `frame-ancestors`) | S6 | every UI response |
| Go idiom + `go vet`; `STRUCTURE.md` §2/§5 | `embed.FS`, `html/template`, small-libs, boundary test | `libs/ui` |
| W3C DTCG / CSS Color 4 (oklch) | oklch with sRGB-hex fallback | `020a` |

---

### 6. Attack vectors (umbrella; detail in `020a` §6 / `020c` §6)

| # | Vector | Why it applies | Mitigation here | Residual |
| --- | --- | --- | --- | --- |
| 1 | Tenant custom CSS exfiltrates another user's token/CSRF | Shared origin, admin-authored CSS rendered for others (CVE-2026-86738) | S5 allowlist+scope+nonce; ban `@import`/`url()`/attribute-substring/`:has()`; never on auth pages | Per-tenant style redress against own users; fingerprinting |
| 2 | CSP bypass via HTMX eval features | XSS if `unsafe-eval` needed | S6: forbid `hx-on:`/`js:`; htmx 4 `safeEval` | Third-party htmx supply chain |
| 3 | Branding value injection (XSS via `product_name`/`logo_url`) | Tenant-controlled strings render in HTML | `html/template` escaping; URL validated server-side; colour parsed by allowlist | — |
| 4 | Contrast failure on tenant brand colour | AA violation / unreadable login | Server-side OKLCH-lightness clamp (`R` §1) | — |
| 5 | Asset/caching confusion (`embed` has no mtime) | Stale CSS/JS served | Content-hashed filenames + `immutable` + ETag (`R` §3) | — |
| 6 | Cross-tenant branding leak | Wrong tenant's brand shown | Branding resolved from `Effective` on ctx (per-request), never cached across tenants | — |

---

### 7. Grill verdict

#### 7.1 Round 1 — self-grill (`design-grill`, agent, 2026-10-16)

**Restatement.** Goal: one visual foundation — tokens (`020a`), base components (`020b`), shells
(`020c`) — for the three UI surfaces, with per-tenant branding a config-driven capability and WCAG
2.2 AA a property of the foundation. Non-goal: building pages or the sanitizer code. Contract impact:
events none · OpenAPI none · DB none (design-only; adds one lib `libs/ui` + `ui.branding.*` config
keys owned by `G1`). **Extends through:** the theme/token seam (branding); components/shells are
**explicitly sealed** (structural UI contract; rule 10).

| # | Question | Answer (finding quotes the doc) |
| --- | --- | --- |
| 1 | Simplest shipping version? | `020a` tokens + `020b` core controls + `020c` auth/console shells is the minimum for `M2.5`/`M5.1`; `a-drawer`/`a-combobox` could defer (`020b` §10 Q1). |
| 2 | Two alternatives? | Rendering: `templ`/SPA rejected in ADR `003` (build step / CSP surface). Tokens: DTCG-JSON build step rejected (`020a` S3, no-build). **Accepted.** |
| 3 | Breaks first at 10×? | Not tokens. Sanitizer CPU is on the **write** path only (fixed `020a` §14); branding derivation cached per config version (§14). |
| 4 | Event/OpenAPI/env bump? | None (design-only). |
| 5 | Anything made non-append-only? | No. Branding writes ride `tenant_config` history (`017`), which is append-only. |
| 6 | `tenant_id`/`region` on new rows? | No new rows; branding is a `tenant_config` policy (`020a` §8.1). |
| 7 | PEP/PDP, deny-closed? | **Was missing** → **added** `020a` §8.6: writing `ui.branding.*` is gated by the admin config-write permission at the gateway PEP; reading is public-per-tenant. |
| 8 | New secrets/PII? | None. `custom_css`/branding hold no PII (`020a` §8.6). |
| 9 | Touches another service's DB? | No. |
| 10 | Write + outbox in one tx? | N/A here; branding writes are `G1`'s existing `tenant_config` tx contract. |
| 11 | `go.mod`/`go.work` layout? | New lib `libs/ui` with its own `go.mod`, glued by `go.work` (`020` §0b/§0c). Boundary test: libs→libs only (allowed); consumers via modules→libs. |
| 12 | Seam + default + proof? | Theme seam only; default theme ships; override proven by `020a` T8 + `020c` S4/S5 (`020` §0b). Components/shells sealed with reason. |
| 13 | Dependencies justified? | `tdewolff/parse/v2` (CSS sanitizer) — **must be added to `STRUCTURE.md` §5** in the same change (`020` §0c); HTMX vendored (ADR `003`). Own `oklch` (no colour dep). |
| 14 | Minimal diff? | `libs/ui` is the foundation; unavoidable surface. No code added in UX.1 (design-only). |
| 15 | Demo/rollback? | Component gallery + branded-tenant render (`020b` §9, `020c` §11); rollback = unset branding / surface renders without `libs/ui` (`020` §10). |
| 16 | Which task/criterion? | `UX.1` *Done when* (`020` header). |
| 17 | Buildable from the doc alone? | **Was under-specified** → **added** `020` §0b/§0c (seam check + `libs/ui` file layout), the `oklch→sRGB→luminance` algorithm (`020a` §8.4), the base-JS spec (`020` §0c), and the no-inline-style CSP rule (`020a` §8.4). |

**Findings applied this round (all quote a doc):**
- **F1 (correctness) — dark-mode mapping inverted.** Original `020a` §5 mapped `--a-surface-page` dark
  to `--a-n-4` (93% L = light) and `--a-text-primary` dark to `--a-n-13` (dark) — light surfaces with
  dark text. **Fixed:** surfaces now pick dark ramp steps (`n-15/14/13`), text picks light steps
  (`n-3/7/9`); added `n-14`/`n-15`; documented the inversion.
- **F2 (correctness) — muted text failed AA.** `--a-n-10` at `oklch(50%…)` measures ≈4.48:1 on white.
  **Fixed:** `--a-n-10` → `oklch(45%…)` (≈5.4:1); noted in §4.1.
- **F3 — status colours had no dark variant.** "same" subtle bgs (96% L) would be near-white in dark
  mode. **Fixed:** §4.3 now lists light + dark status steps.
- **F4 — missing PEP.** Added `020a` §8.6.
- **F5 — missing extensiveness.** Added `020` §0b/§0c (seam check, file layout, dependency
  registration) and the contrast-conversion + no-inline-style rules (`020a` §8.4).
- **F6 — perf unstated.** Added `020a` §14 caching/scale note.

**Verdict: APPROVED WITH CHANGES** — F1–F6 applied above.

#### 7.2 Round 2 — independent critic (`design-critic`, generator ≠ evaluator, 2026-10-16)

**Verdict: REWORK** (12 blocking + 10 non-blocking findings, all quote-backed to `file:line`).
All findings were then applied (the changed sections were re-grilled). Record:

| # | Severity | Finding (quoted) | Fix applied |
| --- | --- | --- | --- |
| F1 | blocking | `020` S6 `img-src 'self' data:` vs `020a` `logo_url` … "absolute `https://` or same-origin path" | `020a` §8.1: images now **same-origin path or `data:` only**; remote `https://` rejected (rationale added) |
| F2 | blocking | §8.4 derivation emits only `p-10…p-8, p-1/p-2` yet dark §5 uses `p-7`/`p-6`/`p-12` | §8.4: emits full `p-1…p-12`; §5.1 gains `action`/`hover`/`active` vs surface 3:1 rows |
| F3/F12 | blocking | "stored invalid ⇒ default at read" vs `resolve.go` "is an error (fail closed)" | §8.3/§9/T7: registered-but-invalid ⇒ **`Resolve` error (deny)**; only unknown/removed ⇒ default |
| F4 | blocking | `custom_css` "must pass §9 sanitizer" (register) vs "sanitizer implementation → `M5.1`" | §8.1: register-time = structural only; §9 sanitizer runs on the **write path in `M5.1`** |
| F5 | blocking | `020c` nav "Overview · Users · …" vs approved `019` §5.3 navs | §3.2–§3.5 re-quoted verbatim from `019`; nav frozen note added |
| F6 | blocking | startup `Funcs(funcs)` (nonce) · `pages/"+page` (no `.html`) · `Render` vs buffer | §4: `staticFuncs` = `asset`/`t` only; nonce/branding as `Page` fields; `templates/pages/*.html`; buffer-then-write |
| F7 | blocking | `app.<hash>.css` vs two files; static handler unowned | §5: concatenate `base.css`+`components.css` → one `app.<hash>.css`; `ui.StaticHandler()` |
| F8 | blocking | "`display` limited to a safe set" unenumerated · `position:absolute` unaddressed · selector **blocklist** vs allowlist · missing `display:none` fixture · override-proof claim false | §9: enumerated `display` list, `position` not allowlisted, selector **allowlist**, T9 fixtures, `020c` S4b positive test |
| F9 | blocking | `--a-p-9: {p.L}% {p.C} {p.H}` invalid CSS | §8.4: `oklch(L% C H)` + sRGB-hex fallback line |
| F10 | blocking | `ui.js` scope vs "focus trapped; `inert`" | `020` §0c: expand `ui.js`; modals use **native `<dialog>`** (free trap/Esc/inert) |
| F11 | blocking | `StyleOpts` undefined · no defaults column · two wrapper mechanisms · CSP nonce owner absent | §8.5 `StyleOpts{…}` · §8.1 Default column · §9 single `.a-t-<hash>` wrapper · `020c` §5 `SecurityHeaders()` |
| N1 | non-blocking | "`--a-n-4` = 93% … deep-gray" | `020a` §7 → `--a-n-15` |
| N3 | non-blocking | operator must pass no tenant `Effective` | `020c` §3.5: operator passes a **zero `Branding`** |
| N4 | non-blocking | `020c` S5 asserts origin routing (a UX.1 test) | S5 now only asserts default theme; origin routing is `M5.5`'s test |
| N5 | non-blocking | open questions had no recommended answer | `020` §8, `020a` §13, `020b` §10, `020c` §8 all carry a **Recommended** |
| N6 | non-blocking | "must resolve to semantic/primitive" vs `2.25rem` literal | `020a` §6: size/space/time literals allowed; rule binds **colour** tokens |
| N7 | non-blocking | axe-core undeclared | `020b` §9: **dev-only/CI**, never in `libs/ui/go.mod` |
| N8 | non-blocking | contrast seed numbers wrong | `020a` §4.1: de-coupled from a fixed number; T2/T3 authoritative |
| N10 | non-blocking | T6 "all 9 keys" vs opt-in toggle | `020a` §13 Q2 recommended = `custom_css` default `""` (opt-in off) — 9 keys stands |

Re-grill of the changed sections (`020` §0b/§0c/§7, `020a` §4/§5/§8/§9/§12, `020b` §9, `020c`
§3/§4/§5/§11) surfaced **no new finding** → round count reached (two consecutive rounds clean).

> **User decisions (all answered 2026-10-16):** the split (Q1) **approved — four-doc split**;
> branding slot set (`020a` Q1) **approved — 9 keys as-is**; custom-CSS default (`020a` Q2)
> **approved — opt-in off**; component scope (`020b` Q1) **approved — §3 as-is**; HTMX version
> (`020c` Q1) **approved — htmx 4 + `hx-csp`/`safeEval`**; operator distinctness (`020c` Q2)
> **approved — visually distinct**. `MILESTONES` G1 row should also name
> `ui.branding.*` as a same-change docs item (`020` §4). Only the **`Status` flip to `APPROVED`**
> remains (user-only).

### 8. Counter-questions & corrections

_Open questions for the user are asked one-at-a-time in chat and recorded here (see `020c` §8
for the render-stack/HTMX question; `020a` §8 for branding scope)._

| # | Question (who, date) | Answer | Resulting change |
| --- | --- | --- | --- |
| Q1 | **This split into four docs** (`020` + `020a`/`020b`/`020c`) — approve, or prefer one doc? (agent, 2026-10-16) | **Approved — keep the four-way split** (user, 2026-10-16). | None — confirms §0; sub-designs `020a`/`020b`/`020c` + ADR `003` stand as independently grillable/approvable docs. |

### 9. Approval record

| Date | Who | Decision | Evidence |
| --- | --- | --- | --- |
| 2026-10-16 | user | **UX.1 approved** — four-doc split + ADR `003`; all six open questions resolved (see §8 Q1, `020a` §13 Q1/Q2, `020b` §10 Q1, `020c` §8 Q1/Q2) | two grill rounds recorded §7.1/§7.2; companions `020*.html` validated clean; `make fmt` green |

### 10. Consequences & rollback

- **Harder:** the token namespace becomes a wide public contract; renaming a semantic token later
  is a cross-page breaking change (mitigate: `@layer` + aliasing; deprecate, don't rename).
- **Watch:** HTMX major (2 vs 4) is a one-line `<script>` swap only if we avoid version-specific
  attributes — recorded as open question in `020c` §8.
- **Revert:** `libs/ui` is additive; a surface can render without it (it just loses the foundation).
  The branding seam can be disabled by unsetting the `ui.branding.*` keys (fail-closed to default).
- **Proof:** the token/component/shell contracts are demonstrated when `M2.5`'s first real page and
  `M5.1`'s first console page render with tenant branding and pass the a11y checks from `020b`.
