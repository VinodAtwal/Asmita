# 020c — Layout shells

> **Status**: `APPROVED` (2026-10-16 — UX.1; approved by user 2026-10-16; Q1 + Q2 resolved).
> **Part**: UX (`docs/designs/UX-design/`) · **Milestone task**: `UX.1` · **Depends**: `UX.0` (`019`).
> **Parent**: [`020-design-foundation.md`](020-design-foundation.md) (S1–S7).
> **Depends on**: `020a` (tokens/branding), `020b` (components).
> **Feeds**: `UX.2`–`UX.5` wireframes; `M2.5` (auth/account shells), `M5.1` (console shell), `M5.5`
> (operator shell).
> **Amended by**: [`020d-apple-theme-and-material.md`](020d-apple-theme-and-material.md) (2026-10-26) — at ≥48rem the header becomes a **sticky Liquid Glass** bar (`position: sticky; flex-wrap: nowrap; min-block-size: var(--a-shell-header-h)` = 61px), `.a-brand__name` ellipsizes, `.a-shell__nav` parks at `61 + 12 = 73px`, and `.a-skip-link` moves to `--a-z-overlay` so it outranks the stuck header. Below 48rem nothing changes.
> **Companion**: `020c-layout-shells.html` (same dir) at review time.
> **ADR**: `docs/decisions/003-server-rendered-ui-stack.md` (adopted here).
> **Research**: `R` §3 (SSR + template composition + HTMX), §4 (aesthetic).

---

### Why We're Building This

#### Problem statement
`019` fixed four page families (A auth, B self-service, C console, E operator) and their routes, but
not the **shell** each page lives in — the persistent chrome (header, nav, content region, help slot)
that every page in a family shares. Without fixed shells, `M2.5`/`M5.1`/`M5.5` each invent their own
layout, nav, and focus landmarks, and the operator console (own origin, not tenant-branded) has no
structural definition at all. The render stack (server-rendered template composition) also needs a
single agreed contract so pages don't collide on `{{define}}` names.

#### Value
Shells are the composition seam between the token/component foundation and the pages: they fix
landmarks, skip-link, nav slots, the consistent-help slot (3.2.6), and the branding wrapper, so every
page in a family is consistent, accessible, and brandable by construction. The render-stack contract
(one associated template set + `Clone()` per page) removes the known `html/template` name-collision
trap before three modules step on it.

#### Criticality & priority
- **Blast radius if wrong:** every page in a family; a missing landmark/help slot is a pervasive a11y
  defect; the operator shell is the one place tenant isolation must be structural (`019` Q11).
- **Priority:** **product**, part of `UX.1`, **now**; depends on `020a`/`020b`. Design-only.
- **Task id + Depends → Done when:** `UX.1` · `UX.0` → shells fixed in `docs/designs/`.

---

### 1. Scope
**In:** four shells (A/B/C/E), their slots/blocks, landmark & focus structure, responsive behaviour,
template-composition contract, asset/base-head contract, the operator isolation posture, the
render-stack ADR reference, and the HTMX decision (open). **Out:** page content → `UX.2`–`UX.5`;
D family (error pages) rendered by the owning module using `020b` `a-inline-error` inside a minimal
shell.

---

### 2. One shell per family

| Family (`019`) | Shell | Serving module | Branded? |
| --- | --- | --- | --- |
| A auth (A1–A16) | **auth shell** (minimal, centered) | `authn` (`M2.5`) | header logo/name only; **no custom CSS** |
| B self-service (B1–B10) | **account shell** | `authn` (`M2.5`) | yes (Layer 1 + opt-in Layer 2) |
| C console (C1–C16) | **console shell** | console surface (`M5.1`) | yes |
| E operator (E1–E6) | **operator shell** | operator surface (`M5.5`, `ops.{host}`) | **no** (platform identity, not tenant) |

D (D1–D8) error/edge pages render `a-inline-error` in the shell of the family that emitted them
(auth errors in auth shell, console errors in console shell).

---

### 3. Shell structure (verified against `020b` conventions)

Every shell is a Go template set in `libs/ui/templates/shell/`, embedded via `embed.FS`. A page
`{{define "content"}}…{{end}}` and the shell defines the rest.

#### 3.1 Landmarks (all shells)
```
<a class="a-skip-link" href="#main">Skip to content</a>
<header class="a-shell__header">  logo/name · … · help slot · [user menu]  </header>
<nav class="a-shell__nav" aria-label="…">   (B/C/E only)                 </nav>
<main id="main" class="a-shell__main" tabindex="-1">  {{template "content" .}}  </main>
<footer class="a-shell__footer">  legal · help · build/version            </footer>
```
One `<h1>` per page (in content); exactly one `<main>`; nav landmarks labelled.

> **Order matters (020d §5.4/§5.5):** `.a-skip-link` precedes the header in DOM, so once the header
> is `position: sticky` (≥48rem) the skip link must sit **above** it — `z-index: var(--a-z-overlay)`
> (300) rather than `--a-z-sticky` (200) — or the focused skip link would be painted over and
> become unreachable by keyboard. Asserted by `020d` T14.

> **Nav is frozen by `019` §3.3/§5.3** — the lists below are quoted from the approved doc, not
> re-invented here. `UX.2`–`UX.5` may not silently rename or drop a nav item.

#### 3.2 Auth shell (A) — `shell-auth`
- Layout (`019` §3.3): no app nav; single centered column, `max-inline-size: 28rem`, mobile-first;
  tenant product name/logo, the **current step** title, an escape link (**"back to sign-in"**), and a
  help/recovery link. Brand mark above the card (`020a` §8).
- **Branding:** `020a` Layer 1 tokens only (logo/name/favicon/primary). **Custom CSS is never emitted
  here** (`019` §5.7, S5). `AllowCustomCSS=false`.
- Owns the security-critical forms; obeys `020b` §5 (autocomplete, paste allowed, error summary).

#### 3.3 Account shell (B) — `shell-account`
*(amendment **A4** — `033` §5.12, 2026-11-09)*
- Top bar (**product name · user menu · sign out**) + **left nav** (`019` §3.3/§5.3):
  **Overview (security hub) · Profile · Password · Identifiers · Passkeys · Authenticator app ·
  Backup codes · Sessions · Connected apps · Danger zone**.
- **The sidebar is `NavState.Items`-driven and ships routes only (`033` D11):** the template renders
  whatever items the handler passes, so `033` ships **Overview · Authenticator app · Backup codes**
  (the three routes that exist) and `032e` appends Profile/Password/Identifiers/Passkeys/Sessions/
  Connected apps/Danger zone as each lands. An unbuilt family is never rendered as a dead link —
  this is the `019` B1 deviation (the *state summary* half of "security hub" is also deferred to
  `032e`; the per-factor status lives on the B6/B7 cards).
- The header's user menu (**Overview · Sign out**) stays static: both entries work from `033`.
- Single content column (`max-inline-size: 48rem`) under a page header (title + optional actions).
- Responsive: left nav collapses to a menu under `md` (hamburger, `aria-expanded`, focus managed).

#### 3.4 Console shell (C) — `shell-console`
- Top bar (**tenant name · tenant/user menu**) + persistent **left nav** (`019` §3.3/§5.3):
  **Dashboard · Users · Groups · Roles & permissions · Attribute schema · Sessions · Security
  (keys · idp · clients) · Audit log · Provisioning · Compliance · Settings**.
- Content region: page header (breadcrumb + `<h1>` + primary actions) + body; tables use
  `a-table`/`a-table-toolbar`. **Every page is RBAC-gated at render time** (`019` §3.3).
- Responsive (`019` §5.3): two-column collapses to a horizontal nav below ~`48rem` (sidebar → drawer).
- Branded (Layer 1 + opt-in Layer 2). Custom CSS scoped to the shell wrapper (S5).

#### 3.5 Operator shell (E) — `shell-operator`
- **Own origin** `ops.{host}` (`019` Q9) → own cookie scope; **never** rendered with a tenant
  session and never reachable from one (`019` Q11).
- Top bar (**platform mark · operator menu**) + **left nav** (`019` §3.3):
  **Tenants · Platform health · Platform audit** (`019` E1–E6).
- **Not tenant-branded** — uses the default theme only (no `ui.branding.*`; the serving module passes
  a zero `Branding`); distinct visual identity so an operator cannot confuse it with a tenant
  console.

#### 3.6 Bare chrome (X) — `shell-bare` *(amendment **A3**, `025` §8)*

- **Used by D6 (unknown tenant) and D6s (suspended tenant)** — the two states where nothing may be
  revealed about the workspace (`019` §5.2 anti-enumeration).
- **Content:** product header only (logo + product name), `{{template "content" .}}`, footer-less,
  no nav, no help slot, no tenant name.
- **Never tenant-branded, not even indirectly:** the shell emits **no** `BrandStyle` `<style>`,
  hardcodes `data-theme="system"` and does not read `Branding` at all — so a caller cannot leak a
  tenant's theme/primary/name through the one shell whose whole purpose is to reveal nothing.
  Uniform copy is `025` §3 S6; the page title is caller-owned and must stay generic.
- Shipped by `libs/ui` (`032b`), asserted by the `shell-bare` anti-enumeration test.

---

### 4. Template composition contract (removes the collision trap)

```go
// libs/ui — build ONCE at startup (no per-request values in the FuncMap)
var base = template.Must(template.New("ui").
    Funcs(staticFuncs).               // asset() only — no request state
    ParseFS(assets,
        "templates/components/*.html",
        "templates/shell/*.html",
        "templates/pages/*.html"))
// shells and pages are {{define "shell-auth"}} / {{define "auth/login"}} etc.

// per request: clone, bind the page's {{define "content"}} tree, execute
func Render(w io.Writer, shell, page string, data Page) error {
    t, err := base.Clone()            // clone BEFORE executing → no cross-request race
    if err != nil { return err }
    src, ok := t.Lookup(page)         // the page's own {{define}} tree …
    if !ok { return errUndefinedPage }
    // … spliced in AS "content" so the shell's content slot resolves to it
    // (D1/D2 — without this, {{template "content" .}} errors at execute time)
    if _, err := t.AddParseTree("content", src.Tree.Copy()); err != nil { return err }
    var buf bytes.Buffer
    if err := t.ExecuteTemplate(&buf, shell, data); err != nil { return err }
    _, err = w.Write(buf.Bytes())     // no half-written 200 on error
    return err
}
```
- **One associated set** parsed with `template.ParseFS`; each page is its own `{{define}}` name, so
  blocks never collide (`R` §3). `Clone()` per request keeps execution race-free.
- **The content slot carries the dot** — `{{template "content" .}}`, never `{{template "content"}}`
  (amendment, D2 in `032b`): without the dot the page receives a nil context and every field
  reference in the page errors at execute time. The `AddParseTree` splice above is the half that
  was missing from the original sketch — it is what makes the slot resolve at all.
- **Per-request values (`nonce`, `branding`) are fields of `Page`, not template funcs** — a startup
  `FuncMap` closure cannot carry a per-response nonce (fixed after the critic).
- `Page` struct: `{ Title string; Branding ui.Branding; Nonce string; Data any; Nav NavState }`.
- `staticFuncs`: only `asset <name>` → content-hashed URL (§5) and `t` (i18n-ready identity, no
  framework — `019` §0). **No** `nonce`/`branding` funcs.
- **`Branding.WrapperClass` emission is `M5.1`-owned** (`020a` §8.5): the field exists on the struct
  now, but custom-CSS step 3 and its `.a-t-<hash>` scope are guarded off until the sanitizer lands,
  so nothing emits it in `032b`'s S1b.

---

### 5. Asset & base-head contract

- **Assets embedded** in `libs/ui` (`static/*.css`, `static/*.js`). At startup `libs/ui`
  **concatenates the CSS layers** (`base.css` + `components.css`) into a single `app.<hash>.css` and
  hashes the vendored `htmx-<ver>.min.js` → `htmx-<ver>.<hash>.js`, because `embed` has no `ModTime`
  (`R` §3). Hashes are exposed to templates via the `asset` func.
- **`libs/ui` owns the static handler**: `ui.StaticHandler() http.Handler` serves the hashed files
  with `Cache-Control: public, max-age=31536000, immutable` + `ETag` +
  `X-Content-Type-Options: nosniff` and explicit `text/css`/`text/javascript`. Each serving module
  mounts it (e.g. `/t/{tenant}/assets/`), or `cmd/asmita` mounts it once at `/assets/`.
- Base `<head>` (built by `libs/ui`): charset, viewport, `<title>`, favicon (`020a` §8), the single
  hashed CSS `<link>`, and the single same-origin HTMX `<script>` (S6 — no CDN, no `unsafe-eval`).
  HTML pages are `Cache-Control: no-store`.
- **Branding `<style>`** (`020a` §8.5) is emitted in `<head>` with the per-response CSP **nonce**.
- **CSP + nonce ownership (was unowned — added):** `libs/ui` provides
  `func SecurityHeaders(next http.Handler) http.Handler` which generates a per-response nonce, puts
  it on the request context, sets the S6 `Content-Security-Policy` header (+ `nosniff`,
  `Referrer-Policy`, `frame-ancestors 'none'`), and calls `next`. **Each serving module wraps its
  page routes with it**; `cmd/asmita` does not generate nonces. (Today there is no CSP anywhere in
  `modules/`/`cmd/` — this is the first.)

---

### 6. Responsive & focus

- Breakpoints: `sm 640`, `md 768`, `lg 1024` (tokens: `--a-bp-*` documentation only; media queries in
  CSS). Mobile-first; console sidebar → drawer under `lg`.
- **Focus on HTMX swap:** swapped fragments may carry `data-focus="<selector>"`; base JS moves focus
  there after swap (2.4.3). Overlays always restore focus to their trigger.
- **Reduced motion** honoured (`020a` §7).
- **≥48rem header/nav (020d §5.4):** the header is `position: sticky; top: 0; z-index:
  var(--a-z-sticky)` with `flex-wrap: nowrap` and `min-block-size: var(--a-shell-header-h)`
  (61px), so `--a-shell-header-h` is a true height; `.a-shell__nav` keeps `position: sticky` and
  parks at `top: calc(var(--a-shell-header-h) + var(--a-space-3))` = 73px, below the stuck header.
  `.a-brand` takes `min-width: 0` and its child `.a-brand__name` takes
  `white-space: nowrap; text-overflow: ellipsis` (a flex container's own `text-overflow` does not
  apply to its items). **Below 48rem nothing changes** — the header keeps
  `background: var(--a-surface-1)` and `flex-wrap: wrap`, and `.a-shell__nav` keeps
  `position: static`.

---

### 7. Render-stack decision → ADR

The adopted stack (**S1**: server-rendered `html/template` + `embed.FS` + HTMX + hand-authored CSS)
is recorded as **ADR `docs/decisions/003-server-rendered-ui-stack.md`**, which also captures the
HTMX-vs-`templ`/SPA alternatives and the CSP posture.

---

### 8. Open questions (asked one-at-a-time)

| # | Question | Answer |
| --- | --- | --- |
| Q1 | **HTMX major version** — pin **htmx 4 + `hx-csp`** (cleanest CSP, `safeEval`, Trusted Types; but `next` on npm/less battle-tested) vs **htmx 2.0.11** (`latest`, ubiquitous; needs `includeIndicatorStyles:false` + no `hx-on:`)? Recommend **htmx 4** because it removes the last `unsafe-eval` need (S6). (`R` §3) (agent, 2026-10-16) | **Approved — htmx 4 + `hx-csp`/`safeEval`** (user, 2026-10-16); pin the vendored file + SHA in `libs/ui`. |
| Q2 | **Operator shell identity** — is a visually *distinct* operator theme (default palette, "Platform" branding, separate origin) the right isolation cue, or should it reuse the console shell styling? (`019` Q11) (agent, 2026-10-16) | **Approved — visually distinct** (user, 2026-10-16); an operator must not mistake it for a tenant console (cross-tenant actions); `ops.{host}` origin, default palette, "Platform" branding. |

---

### 9. Standards adherence
WCAG 2.2 AA landmarks/skip-link/consistent-help (1.3.1, 2.4.1, 3.2.6); HTML5 document structure;
CSP Level 3; `html/template` auto-escaping.

---

### 10. Attack vectors
See `020` §6. Shell-relevant: (1) custom CSS scoped to console/account wrapper only, never auth;
(2) HTMX loaded same-origin with strict CSP; operator shell structurally isolated (own origin, own
identity) so a tenant session can never render it; branding `<style>` nonce'd.

---

### 11. Test plan (enumerated)
| # | Test | Asserts |
| --- | --- | --- |
| S1 | each shell renders with a sample page | exactly one `<main>`; skip-link first focusable; `<h1>` present |
| S2 | two pages sharing a define name | no template collision (per-page defines + clone) |
| S3 | asset hashing | `<link>`/`<script>` carry content hash; cache headers correct |
| S4 | auth shell | **no** custom-CSS `<style>` emitted even when `custom_css` is set on the tenant |
| S4b | **branding reaches the page (positive)** | a tenant with `primary_color`/`logo_url` set renders its values in the emitted token `<style>` and header (proves an override *applies*, not just that auth omits it) |
| S5 | operator shell | renders the **default** theme; never emits `ui.branding.*` (origin routing is `M5.5`'s test, not UX.1's) |
| S6 | responsive | nav collapses to a drawer/menu under `lg`; drawer keyboard-operable |
| S7 | HTMX swap focus | `data-focus` honoured; focus not lost |
| S8 | CSP | every response carries the strict header; nonce matches the emitted `<style>` |
| S9 | header glass contract (**020d** T14) | inside `@media (min-width: 48rem)`: `position: sticky`, `top: 0`, `flex-wrap: nowrap`, `min-block-size: var(--a-shell-header-h)`, `backdrop-filter: blur(…)`, `.a-brand__name` ellipsis, `.a-shell__nav` `calc(var(--a-shell-header-h)`; `.a-skip-link` uses `--a-z-overlay`; both a11y guards present |

---

### 12. Approval record
| Date | Who | Decision | Evidence |
| --- | --- | --- | --- |
| 2026-10-16 | user | **020c approved** — HTMX version (Q1, htmx 4 + `hx-csp`/`safeEval`) + operator shell identity (Q2, visually distinct) | S1–S8 test plan; companion validated clean |

### 13. Consequences & rollback
- **Harder:** shell slots become a contract; a new region needs a `{{block}}`.
- **Revert:** shells are additive; `M2.1` stub can remain until `M2.5` replaces it.
- **Proof:** each shell renders a real page under default + a branded tenant, passing S1–S8.
