# 032b — UI foundation: `libs/ui` (tokens, components, shells) + `020b`/`020c` amendments (M2.4/M2.5 slice S1b)

> **Status**: APPROVED (user, 2026-10-24 — Q1=A, Q2=A, Q3=B recorded §8; Q4=A 2026-10-25)
> **Slice**: **S1b** of umbrella [`032`](032-authn-flows-rework.md) — consumes the **UX.1** designs
> ([`020`](../UX-design/020-design-foundation.md), [`020a`](../UX-design/020a-design-tokens.md),
> [`020b`](../UX-design/020b-base-components.md), [`020c`](../UX-design/020c-layout-shells.md),
> [ADR 003](../../decisions/003-server-rendered-ui-stack.md)) and lands the `spec.md` §7 amendment
> items **A1, A3, A4** (owners: `025` §8) and **F4** (owner: `022` §9.2).
> **Owner**: new `libs/ui` module (+ minimal `cmd/asmita` wiring; no module owns its data store —
> it is a lib, per `docs/STRUCTURE.md` §5 small-libs policy).
> **HTML companion**: `032b-ui-foundation.html` (same directory, same base name; the Markdown file
> is the source of truth).
> **Research cited**: [`2026-10-16-technical-ui-tokens-components-and-rendering.md`](../../research/2026-10-16-technical-ui-tokens-components-and-rendering.md) (`R`) ·
> umbrella D-S6 (`032` §3 — research-as-cited-authority) · htmx 4 `hx-csp` extension docs (<https://four.htmx.org/extensions/hx-csp>,
> fetched 2026-10-24) · npm registry + jsDelivr metadata (htmx.org versions, fetched 2026-10-23) ·
> template-mechanism probes (`/tmp/tmplprobe` — race + define-collision, reproduced as
> library tests; see §6 U3/U4/U20).

---

## 0. Why we're building this (preamble — required)

### Problem statement

`M2.4` + `M2.5` were reopened (2026-10-22) because the auth flows have **no renderable UI**: every
HTML surface beyond the `M2.1` login stub is a `501 not_implemented` or a hand-rolled inline
template. Slice **S1a** (`032a`, closed) delivered the cross-module identity seams. Still missing
before `032c` (sign-in) and `032e` (registration + self-service) can build is the **HTML render
contract itself**: the approved UX.1 designs specify a `libs/ui` module (`020` §0c: "*It specifies
the `libs/ui` module that the first consuming build (`M2.5`) creates*") that does not exist yet.
Without it there is nothing to render a login page with, no CSP/nonce discipline, no per-tenant
branding emission, and no component vocabulary shared by `032c`/`032d`/`032e`.

### Value

- **Unblocks the `M2.5` build spine.** Umbrella `032` §2: `032b` "unblocks the HTML render
  contract of `032c`/`032e`". Once `libs/ui` exists, the remaining slices are handlers + page
  templates consuming an approved, tested component/shell library — no more per-page
  hand-rolled markup or inline `<style>` (which `020c` S3 forbids).
- **One security posture for every HTML response.** `020c` §5 + S8 (nonce + CSP + `hx-csp` +
  SecurityHeaders) becomes executable: the strict S6 policy + Trusted Types + `hx-csp` is what
  makes "no `unsafe-inline`" workable with htmx. Today nothing emits a nonce or a CSP for pages.
- **Per-tenant branding, fail-closed.** `020a` §5 (custom-property re-pointing) + §8 (Go oklch
  derivation + validation) becomes code: a tenant's `ui.branding.*` resolves through
  `tenantconfig.Effective` (G1) and is validated at the write path so a bad value can never
  render an invisible-action-button contrast failure.
- **Design↔build fidelity.** The 47-component inventory, four shells and the token layers are
  specified in approved docs (`020a`/`020b`/`020c`) with ARIA/state matrices; this slice turns
  them into greppable, tested code so the `M2.5` proof gate ("flows collect profile attributes
  per schema; validation rejections are server-side and safe") is rendered by the *approved*
  wireframes, not approximations.

### Criticality & priority

**Criticality: high for `M2.5`, contained blast radius.** It is a new lib + one wiring file — it
cannot regress existing behaviour (no existing code is modified except `cmd/asmita/main.go`'s
registry + routes append). But *absent*, every downstream slice improvises its own markup/CSP/
branding — the exact failure mode that got `M2.4`/`M2.5` reopened. It is also the deliverable that
makes the already-approved `020`/`020b`/`020c` amendments (user-approved 2026-10-16) concrete.

**Priority: first in the S1–S4 spine, before S2 (sign-in).** Restating the row from the umbrella
`032` §2:

| Slice | Task | Depends | Done when |
| --- | --- | --- | --- |
| **S1b** | `libs/ui` (design tokens, `a-*` components, layout shells) + the `020b`/`020c` amendments **A1/A3/A4/F4** | `032a` (closed) | UI foundation lands so `032c`/`032e` can render approved wireframes with a tested, secure, brandable component library; `make check` + gallery proof green |

and the parent milestone row (`MILESTONES.md`):

> **2.5** | Registration / login / account flows incl. **attribute collection**: render contract
> consumed by our own UI, server-side validation as the only authority | *Depends*: **UX.6**, 1.3,
> 2.2 → *Done when*: flows collect profile attributes per schema; validation rejections are
> server-side and safe.

`UX.6` (handoff spec, design `028` APPROVED) is the design dependency; `1.3` (attribute schema)
and `2.2` (sessions) are `[x]`. S1b is the *first half* of `032a`'s successor: it delivers the
render contract, not the flows.

### Priority & scope check (product vs infra — required, AGENTS.md)

| Item | Class | Decision |
| --- | --- | --- |
| `libs/ui` shells/components/tokens + nonce/CSP + branding emission | **product** (user-facing capability, needed by the `M2.5` proof gate) | **now** |
| axe-core accessibility fixture (dev-only dep) | product-adjacent QA (WCAG 2.2 AA is an `020`/`020b` acceptance norm) | **now, dev-only** — full CI enforcement deferred to M5.1 (§8 Q2) |
| Custom-CSS write path (9th `ui.branding.custom_css` key, structural-only validation) | **product**, per `020a` §8.1's approved registration timing | **now** (§8 Q1=A, user 2026-10-24) — writes are bounded (≤ 4096 chars, no control chars); emission stays guarded |
| Custom-CSS step-3 emission + sanitizer + pre-existing-row re-validation | product, but M5.1's scope per `spec.md` §7 ("sanitizer + settings page") | **defer** to M5.1 |
| `SecurityHeaders` wrapping of the existing authn routes | infra/hardening, no `M2.5` proof-gate need in S1b (no HTML routes exist yet; S2 mounts the first) | **defer to S2** (`032c`) — middleware + tests land now, the wrap is a one-line addition when `/login` becomes a real HTML route |
| Theme persistence (`data-theme` toggle + `localStorage`) | UX.6 `022a` interaction-note territory | **defer** — S1b provides the `data-theme` values; persistence lands with the flows that need it |

---

## 1. Scope

### 1.1 In scope

1. **New module `libs/ui`** (one `go.mod`, glued by `go.work`):
   - `template.go` — `Page`/`NavState` types, startup template build (`template.Must` +
     `NewRegistry`-style once), **define-uniqueness guard**, `Render(w, shell, page, Page)`;
   - `assets.go` — `MountPath = "/assets"`, embedded hashed static assets,
     `StaticHandler()` (router-agnostic — D4; `libs/ui` must not import a router lib), `asset`/`AssetURL` helpers;
   - `branding.go` — `Mode` string type, `Branding` value object, `RegisterBranding(reg)`
     (9 `ui.branding.*` policies — the 8 usable keys + `custom_css` with structural-only
     validation, §8 Q1=A), `BrandingFrom(effective)`, `DefaultBranding()`;
   - `style.go` — `RenderStyle(nonce, StyleOpts{Dark, AllowCustomCSS})` (steps 1/2/4; step 3
     guarded off) + `Page.BrandStyle()` used by every shell;
   - `internal/oklch` — `Parse`/`Contrast`/`IsDark`/`Derive` (the `020a` §8.4 policy subset);
   - `securityheaders.go` — `SecurityHeaders` middleware (nonce in ctx + `020c` §5 header set,
     §4 D14), `NonceFromContext`, `NewNonce`;
   - `templates/components/*.html` — **46 partials** = the `020b` §3 inventory (47) minus the
     `020b` §10-Q1 deferrals (`a-drawer`, `a-combobox` → M5.1) plus the F4 amendment
     (`a-confirm-dialog`);
   - `templates/shell/*.html` — `shell-auth`, `shell-account`, `shell-console`, `shell-operator`
     (`020c` §3.1–3.5) **+ the A3 amendment `shell-bare`** (`020c` §3.6);
   - `templates/pages/gallery.html` — the gallery fixture (`020c` S3) rendering every partial;
   - `static/base.css`, `static/components.css` — the `020` §0c two-layer CSS split
     (`@layer reset, tokens, base, components`), authored to the `020a`/`020b` §5 specs (the
     token/colour/a11y content lives in the approved docs; the build here implements and *tests*
     the contract — §6 U9–U13);
   - `static/ui.js` — the `020` §0c unobtrusive-JS behaviours (menu/tabs/indeterminate/
     focus-after-swap/copy), **Trusted-Types-safe** (no `innerHTML`/`eval`/`document.write` —
     §6 U24);
   - `static/htmx.min.js` + `static/hx-csp.js` — vendored htmx **4.0.0** + the `hx-csp`
     extension, provenance (URL + SHA-256) recorded in `libs/ui/README.md` (`020c` Q1 answer:
     "pin the vendored file + SHA");
   - `README.md` — module dossier (per `docs/templates/module-readme.md`).
2. **`020b` amendments** (documented here, applied to `020b` in the same change):
   **A1** (`a-inline-error` gains `429`), **A4** (`a-input` gains `date` variant),
   **F4** (`a-confirm-dialog` component).
3. **`020c` amendments**: **A3** (`shell-bare` §3.6 — bare chrome for the unknown/suspended-tenant
   state D6/D6s per `025` §8), **§4 content-template
   correction** (`{{template "content" .}}` carries the dot — D2 — **plus** the missing
   `AddParseTree` content-slot wiring in the `Render` sketch, per D1's reconciliation), and a
   note that `WrapperClass` emission is M5.1-owned (the struct field exists now per
   `020a` §8.5).
   **`020a` amendment**: §8.4 F9 mechanism clarification (D19 — the hex-fallback + `@supports`
   emission order; the literal "followed by" double-declaration cannot work for custom
   properties).
   *(Note on A4: `spec.md` §7 assigns A4 to M5.1; S1b implements the `a-input date` variant now
   because the component library is being built in this slice — amend once at the source, not
   twice.)*
4. **`cmd/asmita` wiring**: `newRegistry()` helper registering `ui.RegisterBranding` +
   the `/assets` static route; a unit test proving both.
5. **Docs in the same change**: `go.work` (+`./libs/ui`), `docs/STRUCTURE.md` §1 tree line,
   `spec.md` §7 rows A1/A3/A4/F4 marked landed, `MILESTONES.md` S1b note, umbrella `032` §2 row
   link to this doc.

### 1.2 Out of scope (with destination — nothing dropped)

| Deferred | Where it goes | Why |
| --- | --- | --- |
| `a-drawer`, `a-combobox` partials | **M5.1** (console) | `020b` §10 Q1 verbatim (user, 2026-10-16): "console-only, built with M5.1" |
| Custom-CSS **step 3 emission** + the real sanitizer (`tdewolff/parse/v2`) + **emission-time re-validation of any pre-M5.1 stored `custom_css` rows** | **M5.1** (settings page C14) | `spec.md` §7: "branding UI + custom-CSS sanitizer in the settings page"; S1b registers the 9th key with structural-only validation (§8 Q1=A) but step 3 stays guarded off |
| `WrapperClass` style-step-4 emission | **M5.1** (custom-CSS scoping, `spec.md` §7) | `020a` §8.5 defines the field; no consumer in S1b (step 3 is guarded off) — implementing it now is speculative code |
| `SecurityHeaders` wrapping of existing authn routes | **S2** (`032c`) | no HTML route exists in S1b; S2 mounts `/login` as a real HTML route (the S2 mount-gate fix) and wraps |
| axe-core in CI (Node workflow) | **M5.1** (§8 Q2) | infra/DX, not required by the S1b proof gate; a recorded manual axe run proves the gate |
| Theme persistence (`localStorage` + toggle control) | **UX.6/`022a` + flow slices** | interaction-note scope; S1b only provides the three `data-theme` values |
| `libs/ui` sanitizer dep | (part of custom-CSS step) **M5.1** | small-libs: zero deps in S1b (§3 D6) |

### 1.3 Priority & scope check — already stated in the preamble; kept as the record table there.

---

## 2. Constraints (inherited, not re-litigated — cite only)

| Constraint | Source |
| --- | --- |
| Server-rendered HTML + htmx 4 + `hx-csp`, no client-side framework; no `unsafe-inline` in CSP | `020` §3, `020c` Q1 (user, 2026-10-16: "htmx 4 + hx-csp/safeEval"), ADR 003 |
| CSP **S6** = `script-src 'self' 'nonce-{nonce}'; style-src 'self' 'nonce-{nonce}'; img-src 'self' data:; font-src 'self'; connect-src 'self'; object-src 'none'; base-uri 'none'; frame-ancestors 'none'` + `X-Content-Type-Options: nosniff` | `020` §3 S6 (full set reproduced verbatim in §5.2) |
| `libs/ui` **must not import chi**; `StaticHandler` is router-agnostic | D4 (this doc; a lib must not drag a router into every consumer) |
| Small-libs policy: stdlib-first; new dep needs `STRUCTURE.md` §5 justification | `STRUCTURE.md` §2 rule 6 |
| `Page` struct pinned: exactly `{Title, Branding, Nonce, Data, Nav}` | `020c` S3 |
| Shells build once at startup; pages registered by name; render is `Clone` + fill | `020c` S2 |
| One root class per component (`020b` §2); **S1b partials carry no `hx-*`** (the flows that enhance them arrive in S2–S4); the hx-csp rule applies wherever `hx-*` appears — the element carries `hx-nonce="{{.Nonce}}"` (the extension strips non-matching elements, fail-closed); `hx-*` is never emitted by a `shell` template | `020b` §2 (HTMX contract), hx-csp docs (fetched 2026-10-24) |
| Tokens: semantic layer only via CSS custom properties; no hard-coded colour values in component CSS; dark via re-point (explicit `[data-theme=…]`) | `020a` §2/§5, D-S1/D-S2 |
| Branding slots: 9 keys (name/logo×2/favicon/primary×2/accent/color-mode/font/custom-CSS); `AllowCustomCSS=false` on auth | `020a` §8.1, `020c` §3.2 |
| All `a-*` styling must pass `020b` §5 contrast/AA targets | `020b` §5 |
| No PII/secrets in templates, assets or logs | `STRUCTURE.md` rule 7 |

---

## 3. Options considered (alternatives with trade-offs — required)

### D1 — How a page is composed per request (the render mechanism)

**Problem.** `html/template` has no slot mechanism; the shell must inject the page's body
(`content` template) and the page's `<style>`/assets into `<head>`. Naïve approaches break under
concurrency or leak styles between pages.

- **M1 — per-request `Clone` + `AddParseTree("content", page.Tree.Copy())`** *(recommended)*:
  one startup-parsed base; per request: `t, _ := base.Clone(); t.AddParseTree("content",
  base.Lookup(page).Tree.Copy()); t.ExecuteTemplate(w, shell, data)`.
  - ✅ Each request gets its own tree — no shared state; proven race-free under `-race` with 100
    concurrent renders of different pages into one `base` (probe `/tmp/tmplprobe`; reproduced as
    U3). The `.Copy()` is **mandatory**: `AddParseTree` with the *shared* tree is a data race
    (html/template lazily escapes on first execution — proven; U4 pins it).
  - ✅ Pages are data-driven: `ContentStyles`/assets are per-page fields on `Page`.
  - ❌ `base` must never be executed directly (a `Clone` after execution panics) — safe because
    `base` is unexported and only `Render` touches it.
  - ❌ A missing page name fails at render time, not parse time — mitigated by U17 (existence
    assertions) and an `ErrUndefinedPage` error.
  - **Reconciliation with `020c` §4 (P6):** the approved sketch there shows only
    `Clone` + `ExecuteTemplate(shell)` and never injects the page body — taken literally it
    errors ("template content not defined") because the shells' `{{template "content" .}}` slot
    (`020c` §3.1) is left unfilled. D1 implements the sketch's stated intent ("clone, then
    execute the named shell with request-scoped data") **plus** the missing content-slot wiring;
    the `020c` §4 amendment applied in this change adds the `AddParseTree` line and the
    dot-corrected content invocation (§1.1 item 3).
- **M2 — one composite template per (shell,page) built at startup**: N×M templates.
  - ✅ Fastest per request. ❌ Pages are unknown at startup (new page ⇒ restart anyway is fine),
    but cross-product construction is brittle, and per-request `ContentStyles` still needs data.
    No concurrency benefit over M1 that we need (renders are O(µs)).
- **M3 — two-pass render + `html/template` re-parse of the buffer**: render page → extract body →
  paste into shell → re-render.
  - ✅ Conceptually simple. ❌ Double-escaping hazards, requires regex/AST surgery on live HTML,
    slower, and the exact class of bug `html/template` exists to prevent.

**Decision: M1.**

### D2 — Content-slot invocation syntax

`020c` §4 writes `{{template "content"}}` (no dot) in the shell snippets. Proven: without the dot
the invoked template receives `nil`, so any `{{.Field}}` inside the page body fails at execution.
**Decision: shells invoke `{{template "content" .}}`** (dot passed — `020c` §4 corrected in this
change; the amendment is recorded in §1.1 item 3).

### D3 — Duplicate-define detection

`ParseFS` across multiple files **silently last-wins** on a duplicate `{{define "x"}}` (proven:
an `err-E` define in a later file replaced `err-D` from an earlier one with no error; within one
parse it errors). Two page files defining `a-button` differently would ship one silently.

- **A — startup uniqueness guard** *(recommended)*: before `ParseFS`, parse every embedded
  template file individually and collect defined template names; any name defined in >1 file ⇒
  `panic` at package init with the file list (a developer-time bug — fail loud, like
  `template.Must`). Deterministic, zero runtime cost.
- **B — single-file-per-name convention + code review only**: no guard. Cheaper, but the trap is
  proven and silent.
- **C — name-prefix convention (`page:login`…)**: verbose, breaks `020c` S2's "named top-level
  templates" and the `a-*` naming contract.

**Decision: A.**

### D4 — Static asset mount point

- **Global `/assets/*`** *(recommended)*: `const MountPath = "/assets"`, one mount in
  `cmd/asmita`, `StaticHandler` strips the prefix via `path.Base`. htmx/CSS/JS are
  origin-global; per-tenant URLs buy nothing because assets are **content-hashed** and
  tenant-independent (branding is server-emitted `<style>`, not files). Also compatible with the
  future `ops` host (`019` Q10): the operator console gets the same mount on its own origin.
- **Per-tenant `/t/{tenant}/assets/*`**: rejected — the `asset` template helper would need the
  tenant path injected into every template context, and hashed files are cache-shareable across
  tenants; strictly more work, no isolation gain (nothing tenant-specific is in the assets).
- **CDN/external**: rejected — `020` §3 forbids external origins (CSP is `'self'`).

**Decision: global `/assets/*`.** Chi v5.3.2 supports the `/*` catch-all (the gateway's router is
chi; `R` §7); `StaticHandler` stays router-agnostic so a future router swap doesn't touch it.

### D5 — Navigation model

- **`NavState{Base, Current}` + hardcoded nav lists in shells** *(recommended)*: the nav sets are
  frozen by `019` §5.3 (account 10 items, console 11 items); hardcoding them in the shells with
  `aria-current` matching on `.Nav.Current` is the smallest correct model. Pages pass only
  `Base` (e.g. `/t/acme`) and `Current` (e.g. `/account/passkeys`).
  - ❌ Adding/renaming a nav item touches shell markup — acceptable: nav changes are approved
    wireframe changes (`019`), not code churn.
- **`Page.NavItems []NavItem` built by handlers**: flexible but pushes frozen design data into
  every handler, invites divergence between pages, and needs a per-page builder — rejected.
- **Full menu model (sections, sub-items, permissions)**: M5.1 console needs sub-nav
  (Security → keys/idp/clients); defer — S1b ships the flat top level per `019` §5.3 and records
  the extension point (`NavItem` slice can replace the hardcode in M5.1 without API change).
  Noted in §7.

**Decision: `NavState{Base, Current}`; shells hardcode the frozen lists.**

### D6 — Dependency posture for `libs/ui`

- **Zero runtime deps + dev-only `axe-core`** *(recommended)*: everything (oklch math, CSP,
  static serving, templates) is stdlib. `axe-core` (npm tarball, vendored JS file used only by
  `accessibility_dev_test.go`) is a **test-only** dep — recorded in `STRUCTURE.md` §5 like
  `virtualwebauthn`. The htmx/hx-csp JS files are vendored **assets**, not Go deps.
- **Runtime dep on a template/UI kit or `tdewolff/parse`**: rejected for S1b — the sanitizer is
  M5.1's job (§1.2); nothing else needs a dep.

**Decision: zero runtime deps; `axe-core` dev-only.**

### D7 — `Mode` representation

- **`type Mode string`** with `ModeLight/ModeDark/ModeSystem` constants *(recommended)*: the value
  is emitted verbatim into `data-theme="…"`; `or`/`eq` work in templates; JSON/log friendly; a
  zero `Mode` falls back via `{{or .Branding.Mode "system"}}`. `oklch.Color`-style typed-string
  matches the house pattern (see `Mode` reuse in templates).
- **`uint8` enum**: needs a mapping function in every template and in `RenderStyle` — rejected.

**Decision: string-based `Mode`.**

### D8 — Custom-CSS (step 3) timing

- **Guard the emission unconditionally** *(recommended, decided)*: `RenderStyle` takes
  `StyleOpts.AllowCustomCSS`; S1b callers always pass `false` and step 3 is skipped **even if
  `Branding.CustomCSS` is non-empty** (deny-closed at emission).
- **Ship step 3 + the sanitizer dep now**: grows S1b by a dep + the whole sanitiser contract for
  zero `M2.5`-proof value (the settings page C14 is M5.1) — rejected.
- **Registration timing was §8 Q1's subject — answered A (user, 2026-10-24):** the 9th
  `ui.branding.custom_css` key **is registered in S1b** with **structural-only** validation
  (≤ 4096 chars, no control chars — `020a` §8.1's approved shape), so tenant writes are bounded;
  the real §9 sanitizer and the step-3 emission are M5.1's. Because a pre-M5.1 stored row is only
  structurally validated, **M5.1 owes emission-time re-validation** of any such row before its
  first emission (recorded §1.2/§7). No silent path where unsanitised CSS could reach a
  `<style>`: the emission guard is off in S1b regardless of what is stored.

**Decision: emission guarded off in S1b; all 9 policies registered (Q1=A).**

### D9 — Dark-mode emission strategy

- **Re-emit the full override block under `[data-theme="dark"]` when `Dark`** *(recommended)*:
  one source of truth (the dark map already exists in `base.css`); no `@media` in the server
  style; explicit per `020a` §5 decision ("explicit `data-theme` + system default").
- **Class-based (`.theme-dark`)**: rejected — `020a` §5 chose the attribute explicitly.
- **`@media (prefers-color-scheme: dark)` inside emitted styles**: rejected — `system` mode is
  handled by `base.css`'s own media block; the server emission is for the *explicit* dark case.

**Decision: re-emit the override block when `Mode == ModeDark`.**

### D10 — Where the per-page `<style>` comes from

- **`Page.BrandStyle()` method → `RenderStyle(p.Nonce, StyleOpts{…})`** *(recommended)*: shells
  call `{{.BrandStyle}}` in `<head>`; one implementation; `Page` carries `Nonce` so the emitted
  `<style nonce="…">` matches the CSP. Method on `Page` (not a free function) keeps the shell
  signature clean and is what the `Page` pin (`020c` S3) expects.
- **`ui.Style` func in `FuncMap` taking `.`**: same power, less discoverable; rejected.

**Decision: `Page.BrandStyle() (template.HTML, error)`.** Error path: nil-safe — a failed
derivation renders an empty style + the error surfaces to `Render` (fail-closed: no half-styled
page; §6 U14).

### D11 — Component input convention

- **One exported Go struct per partial** *(recommended)*: e.g. `ui.Button{Label, Variant, Size,
  Href, Type, Disabled, Loading, Name, Value}`; handlers construct structs, pass them via
  `Page.Data`; templates call `{{template "a-button" .}}`. Typed, greppable, IDE-friendly; page
  templates never touch raw maps.
- **`map[string]any` data**: no type safety, typo-at-runtime — rejected.
- **Codegen from the `020b` tables**: tooling debt, no consumer yet — rejected.

Wrapper components (`a-card`, `a-panel`, `a-fieldset`) take `Body template.HTML` because
`html/template` has no block params; `Body` is trusted server-composed markup (never request
data) — documented on each struct.

**Decision: struct-per-partial.**

### D12 — `hx-nonce` stamping

- **The `hx-*` element stamps its own `hx-nonce="{{.Nonce}}"`** *(recommended)*: verbatim
  `hx-csp` requirement ("stamp `hx-nonce` on every element that carries htmx attributes"). In
  S1b the only `hx-*` emission is the gallery page/fragment template, so stamping lives there;
  when S2–S4 build interactive partials, an enhanced partial carries `hx-*` **and** `hx-nonce`
  from its input (`020b` §2's HTMX contract is honoured — partials may be progressively
  enhanced; the nonce is never guessed). A static test asserts every rendered `hx-*` element
  carries the exact `Page.Nonce` (U16).
- **Middleware HTML-rewrite to inject `hx-nonce`**: rejected — CSP-safe rewriting of live HTML is
  exactly the `unsafe-eval`/parse hazard `hx-csp` avoids; and it duplicates htmx's own fail-closed
  design (no page nonce ⇒ all htmx blocked).

**Decision: element-side stamping.**

### D13 — Security-header content (asks the user as §8 Q3)

The baseline is **inherited, not open**: `020` §3 S6 defines the CSP string verbatim
(`script-src 'self' 'nonce-…'; style-src 'self' 'nonce-…'; img-src 'self' data:; font-src 'self';
connect-src 'self'; object-src 'none'; base-uri 'none'; frame-ancestors 'none'` +
`X-Content-Type-Options: nosniff`), and `020c` §5 already mandates `Cache-Control: no-store` on
HTML pages ("HTML pages are `Cache-Control: no-store`" — also the `hx-csp` nonce-reuse guard:
cached nonced responses are exactly what its scrub step exists for; fragments get a fresh nonce
per response). What the approved docs left open when they were written (before the htmx-4/
`hx-csp` adoption was verified against the extension docs) is the **Trusted Types pair** and the
**Referrer-Policy value**:

- **B — S6 verbatim + TT pair + `no-referrer` + `no-store`** *(recommended)*: S6 exactly as
  `020` §3 defines it, plus `; require-trusted-types-for 'script'; trusted-types htmx` — the
  `hx-csp` docs state the extension auto-creates a `'htmx'` TT policy and **fails closed** (all
  htmx blocked) if it isn't whitelisted, so omitting the pair silently disables htmx under TT;
  plus `Referrer-Policy: no-referrer` (zero leakage; no external links exist under `'self'`); plus
  `Cache-Control: no-store` (020c §5).
- **A — S6 verbatim + nosniff + no-store only**: weaker — `hx-csp`'s TT layer is inert/blocked;
  the extension was adopted precisely for its TT integration (020c Q1).
- **C — B + `default-src 'none'`**: `default-src` as the ultimate fallback would block the
  tenant favicon unless it is a `data:` URL (it may be a same-origin path) — deferred to M6.4
  with a favicon-behaviour test.

**Decision: B (subject to §8 Q3 user confirmation).** `form-action` is deliberately omitted: the
SAML ACS uses HTTPRedirectBinding (POST-back is via redirect, not `<form action>`), recorded in
§7 for M6.4 review.

### D14 — Where `SecurityHeaders` runs

`020c` S6 already assigns it to `libs/ui` as middleware wrapping "the routes of every module that
serves HTML". S1b ships the middleware + tests; `032c` (S2) wraps the authn routes the moment
`/login` becomes a real HTML route (the S2 mount-gate fix) — recorded in §1.2.

**Decision: middleware now, wrap in S2.**

### D15 — CSS delivery shape

- **Single hashed `app.css`** = `base.css` + `components.css` concatenated at startup,
  content-hashed (`app.<sha256[:16]>.css`) *(recommended)*: one request, immutable caching, no
  FOUC ordering risk; the two-layer split is preserved *in source* (`020` §0c) and merged only at
  the asset boundary. `020c` §5's "build-once hashed app.css" names this shape.
- **Separate hashed files per layer**: two requests, ordering fragility — rejected.
- **Inline `<style>`**: rejected outright by `020c` S3.

**Decision: single hashed `app.css`.**

---

## 4. Decisions (the contract — implementation must match)

| # | Decision | Ref |
| --- | --- | --- |
| D1 | Per-request `base.Clone()` + `AddParseTree("content", page.Tree.Copy())` + `ExecuteTemplate(w, shell, data)`; `base` never executed | §3 D1 |
| D2 | Shells invoke `{{template "content" .}}` (with dot); `020c` §4 corrected in this change | §3 D2 |
| D3 | Startup define-uniqueness guard over embedded files; duplicate ⇒ init panic listing files | §3 D3 |
| D4 | Static mount: `const MountPath = "/assets"`; `StaticHandler()` router-agnostic (`path.Base`, GET/HEAD, `nosniff`, `ETag`, immutable caching) | §3 D4 |
| D5 | `NavState{Base, Current string}`; shells hardcode the `019` §5.3 nav lists with `aria-current` matching `Current` | §3 D5 |
| D6 | Zero runtime Go deps; `axe-core` dev-only (test); htmx 4.0.0 + hx-csp vendored with provenance | §3 D6 |
| D7 | `type Mode string` (`light`/`dark`/`system`); `data-theme="{{or .Branding.Mode "system"}}"` | §3 D7 |
| D8 | `StyleOpts{Dark, AllowCustomCSS, WrapperClass}` — the full `020a` §8.5 struct; step 3 emits `b.CustomCSS` only when `AllowCustomCSS` (never true in S1b — the emission guard is unconditional); all **9** policies registered (§8 Q1=A: `custom_css` with structural-only validation); `BrandingFrom` resolves `CustomCSS` but nothing emits it in S1b | §3 D8, `020a` §8.5, §8 Q1=A |
| D9 | `ModeDark` ⇒ re-emit the full dark override block under `[data-theme="dark"]` | §3 D9 |
| D10 | `Page.BrandStyle() (template.HTML, error)` → `RenderStyle(p.Nonce, StyleOpts{Dark: Mode==ModeDark, AllowCustomCSS: false, WrapperClass: ""})`; derivation error ⇒ page render error (fail-closed) | §3 D10 |
| D11 | One exported struct per partial; wrapper components take `Body template.HTML` (trusted, server-composed) | §3 D11 |
| D12 | Every `hx-*` element carries `hx-nonce="{{.Nonce}}"` (element-side stamping); in S1b only the gallery page/fragment emit `hx-*`; static test enforces | §3 D12 |
| D13 | SecurityHeaders: S6 verbatim (incl. `frame-ancestors 'none'`) + TT pair + nosniff + `no-referrer` + `no-store` (no-store per `020c` §5); nonce via ctx | §3 D13, §8 Q3 |
| D14 | `SecurityHeaders` middleware ships in S1b; wrapping existing routes is S2 (`032c`) | §3 D14 |
| D15 | Single content-hashed `app.css` (concat of the two source layers) | §3 D15 |
| D16 | Template func map: `asset` (hashed URL), `t` (identity, per `020` §2); shells/page templates use **only** these + stdlib | `020` §2 |
| D17 | Page data: typed struct in `Page.Data`; pages read `{{.Data.Field}}`; gallery page ships as the fixture | D11, `020c` S3 |
| D18 | `Branding` policies registered in S1b: the **9** `ui.branding.*` keys — the 8 usable ones with full validators per `020a` §8.1/§8.3 (parse-rules, bounds, enum, charset, `data:`/`/` images, accent ≥3:1, primary derivation feasibility) plus `custom_css` with structural-only validation (≤ 4096 chars, no control chars; sanitizer + emission are M5.1's) | `020a` §8.1/§8.3, §8 Q1=A |
| D19 | F9 emission mechanism: each `--a-p-N` emitted as a hex fallback line **first**, then the `oklch(L% C H)` line inside `@supports (color: oklch(0% 0 0))` — a literal "oklch line followed by hex" double-declaration cannot work for custom properties (untyped values: the last declaration wins everywhere, so the hex would win in all browsers); the `@supports` wrapper is the only CSS-correct realization of `020a` §8.4's F9 intent (clarification amendment applied in this change) | `020a` §8.4 F9 |

---

## 5. Implementation walkthrough (exact — the implementer does not improvise)

### 5.1 Module layout

```
libs/ui/
  go.mod                      # module github.com/VinodAtwal/Asmita/libs/ui
  README.md                   # module dossier + vendored-JS provenance (URL + version + SHA-256)
  doc.go                      # package doc (module purpose, pointer to 020*)
  template.go                 # Page, NavState, Render, FuncMap, define guard
  assets.go                   # MountPath, embedded FS, hashed asset map, StaticHandler, AssetURL
  branding.go                 # Mode, Branding, RegisterBranding, BrandingFrom, DefaultBranding,
                              # KeyProductName…KeyCustomCSS (the 9 ui.branding.* constants, §5.2)
  components.go               # the 020b §5 component data model (Button, Input, Table, Progress…)
  style.go                    # StyleOpts, RenderStyle, Page.BrandStyle
  securityheaders.go          # SecurityHeaders, NewNonce, NonceFromContext
  internal/oklch/oklch.go     # Parse, String, Hex, IsDark, Derive, Contrast
  internal/oklch/oklch_test.go
  templates/
    head.html                 # {{define "head"}} — meta/asset/style/script block
    shell/shell-auth.html     # {{define "shell-auth"}}
    shell/shell-account.html  # {{define "shell-account"}}
    shell/shell-console.html  # {{define "shell-console"}}
    shell/shell-operator.html # {{define "shell-operator"}}
    shell/shell-bare.html     # {{define "shell-bare"}} (A3)
    components/actions.html   # a-button, a-link, a-button-group, a-skip-link, a-breadcrumb,
                              # a-tabs, a-pagination, a-menu, a-dropdown-trigger, a-avatar
    components/forms.html     # a-field, a-input, a-password, a-textarea, a-select, a-checkbox,
                              # a-radio-group, a-switch, a-fieldset, a-form-summary, a-otp,
                              # a-file-upload
    components/display.html   # a-card, a-panel, a-table, a-table-toolbar, a-badge, a-tag,
                              # a-status-dot, a-empty-state, a-skeleton, a-spinner, a-progress,
                              # a-code, a-secret, a-qr, a-consent-scopes, a-session-row,
                              # a-attribute-list
    components/feedback.html  # a-alert, a-toast, a-modal, a-confirm-dialog, a-tooltip,
                              # a-inline-error, a-help-slot
    pages/gallery.html        # {{define "gallery"}} — the 020b §9 gallery fixture (axe-core + keyboard pass)
    pages/gallery-fragment.html # {{define "gallery-fragment"}} — hx-get target for the M2 swap proof
  static/
    base.css                  # @layer reset, tokens (+ dark/system blocks, reduced-motion)
    components.css            # @layer base, components  (the 020b §5 spec)
    ui.js                     # 020 §0c unobtrusive behaviours (Trusted-Types-safe)
    htmx-4.0.0.min.js         # vendored htmx 4.0.0 (provenance in README.md)
    hx-csp-4.0.0.js           # vendored hx-csp extension (same version line)
    favicon.svg               # default "Asmita" mark (single-colour, works on dark)
  template_test.go  assets_test.go  branding_test.go  style_test.go
  securityheaders_test.go  static_test.go  gallery_test.go
  gallery_dev_test.go          # //go:build dev — the harness + ?axe=1 handler (§11 evidence)
  accessibility_dev_test.go    # //go:build dev — headless axe-core pass (§8 Q2)
```

- `go.mod`: `module github.com/VinodAtwal/Asmita/libs/ui`, `go 1.26.3`, `require
  github.com/VinodAtwal/Asmita/libs/tenantconfig v0.0.0-00010101000000-000000000000` resolved by
  the workspace (the `modules/authn` sibling-require pattern; builds resolve via `go.work` `use`).
- Import direction: `libs/ui` may import `libs/tenantconfig` (lib→lib, allowed — `020a` §8.2 N3);
  no module imports (U23 boundary test).
- **Reconciliation with `020` §0c (P6):** that tree draws `ui.js`/`htmx-<ver>.min.js` at the
  module root while its own `assets.go` line says `go:embed static/* templates/*` — root-level
  files would not be embedded. S1b places all static assets under `static/` (the only
  embed-consistent reading).

### 5.2 Go API — exact signatures

#### `template.go`

```go
package ui

// Page is the per-request data passed to Render (020c §3 S3 — pinned struct).
type Page struct {
	Title    string
	Branding Branding
	Nonce    string // "" → Render returns ErrNonceRequired (fail-closed)
	Data     any    // page-specific typed struct (gallery: GalleryData)
	Nav      NavState
}

// NavState drives shell navigation; Base is the tenant prefix (e.g. "/t/acme"),
// Current is the tenant-relative path (e.g. "/account/passkeys") matched for aria-current.
type NavState struct {
	Base    string
	Current string
}

var (
	ErrNonceRequired  = errors.New("ui: page nonce is required")
	ErrUndefinedPage  = errors.New("ui: undefined page template")
	ErrDuplicateDefine = errors.New("ui: duplicate template define") // init panic detail
)

// Render renders page into shell for data. It never touches the shared base template:
// per-request Clone + AddParseTree("content", page.Tree.Copy()) (D1 — proven race-free).
func Render(w io.Writer, shell, page string, data Page) error

// staticFuncs: asset (hashed URL), t (identity per 020 §2).
var staticFuncs = template.FuncMap{
	"asset": AssetURL,
	"t":     func(s string) string { return s },
}

//go:embed templates/* templates/shell/* templates/components/* templates/pages/*
var assetsFS embed.FS

// base is built once at package init:
//
//	html/template.New("ui").Funcs(staticFuncs).ParseFS(assetsFS, "templates/*.html",
//	    "templates/shell/*.html", "templates/components/*.html", "templates/pages/*.html")
//
// via template.Must — a parse failure panics at startup (020c S2). checkDefines(assetsFS)
// runs first and panics with ErrDuplicateDefine + the offending file names (D3).
```

`Render` logic, verbatim:

```go
func Render(w io.Writer, shell, page string, data Page) error {
	if data.Nonce == "" {
		return ErrNonceRequired
	}
	t, err := base.Clone()
	if err != nil {
		return err
	}
	src := base.Lookup(page)
	if src == nil {
		return fmt.Errorf("%w: %s", ErrUndefinedPage, page)
	}
	if _, err := t.AddParseTree("content", src.Tree.Copy()); err != nil {
		return err
	}
	var buf bytes.Buffer
	if err := t.ExecuteTemplate(&buf, shell, data); err != nil {
		return err
	}
	_, err = w.Write(buf.Bytes())
	return err
}
```

`checkDefines` (startup guard, D3): walk `templates/**.html`; for each file `html/template.New(f)`
parses it (with `staticFuncs`); collect every defined template name → `map[name][]file`; any name
with >1 file ⇒ `panic(fmt.Errorf("%w: %q defined in %v", ErrDuplicateDefine, name, files))`.
Reproduces the `/tmp/tmplprobe` trap as a startup failure. Unit-tested with a synthetic FS (U20).

#### `assets.go`

```go
// MountPath is the global mount point (D4). Registered as a route by cmd/asmita.
const MountPath = "/assets"

//go:embed static/*
var staticFS embed.FS

// hashed map built once at init: logical name → "/assets/" + output name, where the output
// name = source stem + "." + sha256[:16] + final extension (020c §5 naming):
//
//	"app.css"              → /assets/app.<h16>.css        (base.css + "\n" + components.css)
//	"ui.js"                → /assets/ui.<h16>.js
//	"htmx-4.0.0.min.js"    → /assets/htmx-4.0.0.<h16>.js
//	"hx-csp-4.0.0.js"      → /assets/hx-csp-4.0.0.<h16>.js
//	"favicon.svg"          → /assets/favicon.<h16>.svg
func AssetURL(logical string) string // "" when unknown (template guard)

// StaticHandler serves embedded hashed assets; router-agnostic (path.Base), GET/HEAD only.
// Sets Content-Type (from ext map), ETag "\"<hash>\"", Cache-Control
// "public, max-age=31536000, immutable", X-Content-Type-Options: nosniff; 404 otherwise.
func StaticHandler() http.Handler
```

`ext` map: `.css` → `text/css; charset=utf-8`, `.js` → `text/javascript; charset=utf-8`,
`.svg` → `image/svg+xml`. `r.URL.Path` is `strings.TrimPrefix`ped of `MountPath` then
`path.Base`'d (traversal-safe: `/assets/../x` → `x` → 404).

#### `branding.go`

```go
type Mode string

const (
	ModeLight  Mode = "light"
	ModeDark   Mode = "dark"
	ModeSystem Mode = "system"
)

// Branding is the 020a §8.2 type (field-for-field); CustomCSS resolves from the 9th key
// (Q1=A) but is never emitted in S1b — D8.
type Branding struct {
	ProductName string       // 020a §8.1 default "Asmita"
	LogoURL     string       // optional, same-origin path or data:image/ (F1)
	LogoDarkURL string
	FaviconURL  string
	Primary     oklch.Color  // zero value (L=0,C=0,H=0) = unset → token defaults
	Accent      *oklch.Color // nil = unset (020a §8.2 — pointer, optional)
	Mode        Mode         // "" → templates fall back to "system"
	FontFamily  string       // "" = default stack
	CustomCSS   string       // resolved (structural-only validation, Q1=A) but NEVER emitted
	                         // in S1b: step 3 guarded off (AllowCustomCSS=false) — D8
}

// DefaultBranding returns the 020a §8.1 defaults (tests + zero-Branding callers, E5).
func DefaultBranding() Branding

// RegisterBranding registers the 9 policies with the G1 registry (D18 — the 8 usable keys
// plus custom_css with structural-only validation, Q1=A). Idempotent only in
// the sense that a second registration returns tenantconfig's duplicate-key error.
func RegisterBranding(reg *tenantconfig.Registry) error

// BrandingFrom resolves the 9 keys from Effective; missing keys take defaults; a stored
// invalid value returns an error (validation happens at write; resolve is post-validation).
func BrandingFrom(eff tenantconfig.Effective) (Branding, error)

// The 9 policy keys as exported constants — the name surface M5.1's tenant
// settings/branding page consumes (it must not re-type the literals).
const (
	KeyProductName  tenantconfig.Key = "ui.branding.product_name"
	KeyLogoURL      tenantconfig.Key = "ui.branding.logo_url"
	KeyLogoDarkURL  tenantconfig.Key = "ui.branding.logo_dark_url"
	KeyFaviconURL   tenantconfig.Key = "ui.branding.favicon_url"
	KeyPrimaryColor tenantconfig.Key = "ui.branding.primary_color"
	KeyAccentColor  tenantconfig.Key = "ui.branding.accent_color"
	KeyColorMode    tenantconfig.Key = "ui.branding.color_mode"
	KeyFontFamily   tenantconfig.Key = "ui.branding.font_family"
	KeyCustomCSS    tenantconfig.Key = "ui.branding.custom_css"
)
```

Policy keys, defaults and validators — the `020a` §8.1 table verbatim, made concrete (each
`Decode` parses the typed value, `Validate` fails closed with `tenantconfig.ErrInvalidValue`):

| Key | Type | Default | Validator (register-time, deny-closed) |
| --- | --- | --- | --- |
| `ui.branding.product_name` | string | `"Asmita"` | ≤ **40** chars, no control chars (escaped on render) |
| `ui.branding.logo_url` | string | `""` (mark only) | empty, OR same-origin path (`/…`) or `data:`; ≤ **512** chars; remote `https://` **rejected** (F1 — CSP `img-src 'self' data:`) |
| `ui.branding.logo_dark_url` | string | `""` | as `logo_url` |
| `ui.branding.favicon_url` | string | `""` (built-in) | as `logo_url` |
| `ui.branding.primary_color` | string (oklch) | `""` → `--a-p-9` seed | empty, OR parses per §8.3 **and derivation feasibility** holds: `Derive(c)` + on-action/focus satisfy the `020a` §5.1 pairs (§6 U9) — infeasible ⇒ `ErrInvalidValue` |
| `ui.branding.accent_color` | string (oklch) | `""` (token accent) | empty, OR parses per §8.3 and `Contrast(surface_page) ≥ 3.0` (focus-ring pair, §6 U12) |
| `ui.branding.color_mode` | enum | `"system"` | ∈ {light, dark, system} |
| `ui.branding.font_family` | string | `""` (default stack) | empty, OR ≤ **80** chars, charset allowlist (no `;{}()` — concrete: `[A-Za-z0-9 ,'-]`), appended before the system-stack fallback |
| `ui.branding.custom_css` | string | `""` | **structural only** (§8 Q1=A): ≤ **4096** chars, no control chars; the real sanitizer (`tdewolff/parse/v2`) is M5.1's, and **S1b never emits the value** (step 3 guarded off — D8); M5.1 owes emission-time re-validation of any pre-M5.1 stored row |

`RegisterBranding` loops `tenantconfig.RegisterPolicy` over the 9 entries (the
`modules/authn/internal/token/policy.go` pattern); a duplicate key propagates
`ErrDuplicateKey`. `custom_css`'s validator is **structural-only** by user decision (§8 Q1=A,
2026-10-24 — the approved `020a` §8.1 registration timing): it bounds what can be *stored*
(≤ 4096 chars, no control chars) while the §9 sanitizer + step-3 emission are M5.1's, and the
emission guard (`AllowCustomCSS=false`, D8) means nothing in `Branding.CustomCSS` reaches a
`<style>` in S1b regardless.

#### `style.go`

```go
// StyleOpts: what the caller is permitted to render — the 020a §8.5 struct, field-for-field.
type StyleOpts struct {
	Dark           bool   // resolved color_mode for this response (Mode==ModeDark → D9 block)
	AllowCustomCSS bool   // ALWAYS false in S1b (D8); step 3 guarded off
	WrapperClass   string // "a-t-<hash>" — M5.1's sanitizer scope prefix; ignored in S1b
}

// RenderStyle emits the nonce'd per-page <style> element (020a §8.5 order):
//   step 1: :root { --a-p-1..--a-p-12 (D19 emission), --a-color-on-action, --a-color-accent +
//           --a-focus-ring re-point (accent set) } — only for keys the tenant actually set;
//           empty Branding → "" (nothing emitted, §6 U1)
//   step 2: [data-theme="dark"] { full dark override re-emit } when opts.Dark (D9)
//   step 3: b.CustomCSS — ONLY when opts.AllowCustomCSS (never true in S1b; BrandingFrom
//           DOES resolve the stored value — Q1=A — but the emission guard is the single
//           unconditional deny: no S1b caller passes AllowCustomCSS=true, so no stored
//           custom_css ever reaches a <style> — D8)
// The <style> carries nonce="<nonce>" (CSP style-src 'nonce-…').
// A derivation/validation failure returns an error → Render fails (fail-closed, E13).
func (b Branding) RenderStyle(nonce string, opts StyleOpts) (template.HTML, error)

// BrandStyle is the shell-facing helper: {{.BrandStyle}} in <head> (D10).
func (p Page) BrandStyle() (template.HTML, error)
```

`Derive(c)` per `020a` §8.4 — the exact formulas (the source pins p-1…p-3/p-8…p-12 and says
"chroma tapered" for p-4…p-7; the taper function below is the concrete realization):

| Token | Value |
| --- | --- |
| `p-9` | `c` verbatim (the tenant brand) |
| `p-8` | `L+0.06` clamped [0,1] |
| `p-10` | `L−0.06` clamped |
| `p-11` | `L−0.12` clamped |
| `p-12` | `L−0.20` clamped |
| `p-4…p-7` | `L+0.12 / +0.18 / +0.24 / +0.30` clamped; chroma tapered `C' = max(0.02, C × (1 − ΔL/0.30))` |
| `p-1…p-3` | absolute `L = 0.90 / 0.94 / 0.97`, `C' = C × 0.2` |

Emission per token (D19): the hex fallback line **first**, the `oklch(L% C H)` line inside
`@supports (color: oklch(0% 0 0))` — so pre-oklch browsers keep the hex and modern browsers
override. `--a-color-on-action`: **`var(--a-n-0)` (white) when `c.L < 0.623`, else
`var(--a-n-13)` (near-black)** (`020a` §8.4 point 2 — the rule keys on the **primary's own
lightness**, not p-8). When `Accent != nil`: `--a-color-accent` + `--a-focus-ring` re-point to
the accent (`020a` §8.4 point 3; the ≥3:1 clamp was already enforced by the write validator).

#### `internal/oklch`

```go
type Color struct{ L, C, H float64 } // L in [0,1], C ≥ 0, H in [0,360)

// Parse accepts oklch(L% C H) and oklch(L C H), plus the optional "/ A" alpha form of
// 020a §8.3 (alpha parsed and DISCARDED — contrast math assumes opaque; Color has no A).
// Rejects var(, ;, {, }, url(, <, > anywhere (020a §8.3 normative list); quotes rejected
// as defence in depth (the value is emitted inside <style>).
func Parse(s string) (Color, error)
func (c Color) String() string           // emission form: "oklch(L% C H)" (F9 — percentage)
func (c Color) Hex() string              // sRGB hex fallback "#rrggbb" (gamut-clamped)
func (c Color) IsDark() bool             // L < 0.623 (020a §4/§8.4)
func (c Color) Derive() map[string]Color // p-1..p-12 per the table above
// Contrast: oklch → OKLab → linear sRGB → clamp gamut → WCAG Y;
// ratio = (Ylight+0.05)/(Ydark+0.05) (020a §8.4 note).
func Contrast(a, b Color) float64
```

Pure stdlib, no colour library (small-libs; `020` §0c "no third-party colour dependency").
Unit-tested against known values (U10–U12).

#### `securityheaders.go`

```go
// SecurityHeaders wraps HTML-serving routes (020c §5; D14 — wrapping existing routes is S2's
// one-line change). Emits, verbatim (D13/Q3-B):
//
//	Content-Security-Policy: script-src 'self' 'nonce-{n}'; style-src 'self' 'nonce-{n}';
//	  img-src 'self' data:; font-src 'self'; connect-src 'self'; object-src 'none';
//	  base-uri 'none'; frame-ancestors 'none'; require-trusted-types-for 'script';
//	  trusted-types htmx
//	X-Content-Type-Options: nosniff
//	Referrer-Policy: no-referrer
//	Cache-Control: no-store            (020c §5 — HTML pages are no-store)
//
// and stores a fresh nonce in the request context for Page.Nonce.
func SecurityHeaders(next http.Handler) http.Handler

// NewNonce: 32 random bytes → base64.RawURLEncoding (crypto/rand).
func NewNonce() string
func NonceFromContext(ctx context.Context) string
```

The first eight CSP directives are `020` §3 **S6 verbatim** (incl. `frame-ancestors 'none'`);
the TT pair and `Referrer-Policy`/`Cache-Control` values are Q3's subject (recommended B).
Nonce is created **per response** (never reused across responses — `hx-csp` "Nonce Reuse
Protection"; the extension scrubs stale nonces on history restore, which requires fresh
per-response nonces). `Page.Nonce = ui.NonceFromContext(r.Context())` is the handler contract
(032c wires it).

### 5.3 Template conventions

1. **Head partial** (`head.html`), exact content:

   ```html
   {{define "head"}}
     <meta charset="utf-8">
     <meta name="viewport" content="width=device-width, initial-scale=1">
     <meta name="htmx-config" content='extensions:"hx-csp",safeEval:true'>
     <title>{{t .Title}}</title>
     {{if .Branding.FaviconURL}}<link rel="icon" href="{{.Branding.FaviconURL}}">
     {{else}}<link rel="icon" href="{{asset "favicon.svg"}}">{{end}}
     <link rel="stylesheet" href="{{asset "app.css"}}">
     {{.BrandStyle}}
     <script nonce="{{.Nonce}}"></script>
     <script src="{{asset "htmx-4.0.0.min.js"}}"></script>
     <script src="{{asset "hx-csp-4.0.0.js"}}"></script>
     <script src="{{asset "ui.js"}}" defer></script>
   {{end}}
   ```

   - The empty `<script nonce>` is the **page-nonce carrier**: the `hx-csp` docs read the page
     nonce from the **first `script[nonce]`** element; the carrier exists solely for that and is
     CSP-legal via `'nonce-…'`. It is the first script in `<head>`.
   - `<meta name="htmx-config" …>` is the `hx-csp` docs' verbatim config (extension registration +
     `safeEval:true`, the posture `020c` Q1 approved: "htmx 4 + `hx-csp`/`safeEval`"). `safeEval`
     is only *required* for JS-expression features (`hx-on:`, `js:` values), which this design
     forbids (`020b` §2, S6 CSP); it is retained unchanged because `020c` Q1 approved that exact
     config — tightening it would be an `020c` Q1 change, not an S1b one (the `hx-csp` docs' own
     "Safe Eval" section, fetched 2026-10-24).
   - The three asset scripts are same-origin `'self'` — they do **not** need their own nonce.
   - Favicon: tenant override when set, else the hashed built-in (`020a` §8.1 default).
   - htmx runs without `defer` so `hx-*` works at first paint; `ui.js` is `defer` (post-DOM
     behaviours).

2. **Shell anatomy** (all five shells), per `020c` §3.1 + the D2 correction:

   ```html
   {{define "shell-account"}}
   <!doctype html>
   <html lang="en" data-theme="{{or .Branding.Mode "system"}}">
   <head>{{template "head" .}}</head>
   <body class="a-shell a-shell--account">
     {{template "a-skip-link"}}
     <header class="a-shell__header">…tenant name ({{t .Branding.ProductName}}) · user menu…</header>
     <nav class="a-shell__nav" aria-label="Account">…10 items, aria-current={{eq $.Nav.Current "…"}}…</nav>
     <main id="main" class="a-shell__main" tabindex="-1">
       {{template "content" .}}
     </main>
     <footer class="a-shell__footer">…</footer>
   </body>
   </html>
   {{end}}
   ```

   - `shell-auth` (`020c` §3.2): no app nav; centered column (`max-inline-size: 28rem`); product
     name/logo; `<h1>{{t .Title}}</h1>`; the content; a **help/recovery link** rendered only when
     `.Nav.Current != "/recover"` (href `{{.Nav.Base}}/recover`); an **escape link** ("back to
     sign-in", href `{{.Nav.Base}}/login`) rendered only when `.Nav.Current != "/login"`
     (E10 — never a self-link). `AllowCustomCSS=false` hardcoded.
   - `shell-account` (`020c` §3.3): top bar (tenant name via `brand-name` define · `a-menu`
     user menu: Overview/Sign out) + left nav (the 10 `019` §5.3 items, table below); single
     content column `max-inline-size: 48rem`; **help slot** (`a-help-slot`, one fixed slot per
     `020b` §5 row 3.2.6).
   - `shell-console` (`020c` §3.4): top bar (tenant name · tenant/user menu) + left nav (the 11
     items, table below) + **right rail placeholder** (`<aside class="a-shell__rail">`, empty in
     S1b, filled by C-pages) + help slot.
   - `shell-operator` (`020c` §3.5 + `019` Q2): **own origin** (`ops.{host}`, M5.5); visually
     distinct (default palette; the serving module passes a **zero `Branding`** — no tenant
     `Effective` exists on the platform origin); header shows the platform mark ("Asmita
     Platform", hardcoded — zero-Branding-safe); left nav = the 3 `019` §3.3 items below
     (M5.5 builds the pages; the shell ships now so the bare/operator chrome contract exists
     before D6/D6s need it).
   - `shell-bare` (A3 amendment, `020c` §3.6-to-be): minimal chrome — `lang`, viewport, default
     favicon, `app.css`, nonce-carrier + `htmx`/`ui.js`, product header (logo + name) only; **no**
     tenant branding, **no** nav, `<main id="main">` + content. Its purpose (`025` §8 A3): the
     **unknown/suspended-tenant** full-page state D6/D6s, where no tenant shell may be rendered
     (an unknown tenant must never be confirmed to exist — uniform 404 chrome); also M5.5's
     operator upgrade target.
   - `aria-current="page"` on the active item via `{{if eq $.Nav.Current "…"}}…` (U21).

   **Nav tables (frozen — `019` §5.3; hardcoded in the shells, D5).** `Current` is the
   tenant-relative path; `Base` is the `/t/{tenant}` prefix.

   `shell-account` (10 items):

   | Label | href | `Current` |
   | --- | --- | --- |
   | Overview (security hub) | `{{.Nav.Base}}/account` | `/account` |
   | Profile | `…/account/profile` | `/account/profile` |
   | Password | `…/account/password` | `/account/password` |
   | Identifiers | `…/account/identifiers` | `/account/identifiers` |
   | Passkeys | `…/account/passkeys` | `/account/passkeys` |
   | Authenticator app | `…/account/authenticator` | `/account/authenticator` |
   | Backup codes | `…/account/backup-codes` | `/account/backup-codes` |
   | Sessions | `…/account/sessions` | `/account/sessions` |
   | Connected apps | `…/account/apps` | `/account/apps` |
   | Danger zone | `…/account/danger` | `/account/danger` |

   `shell-console` (11 items; Security's sub-items are C10–C12 pages, rendered by M5.1):

   | Label | href | `Current` |
   | --- | --- | --- |
   | Dashboard | `{{.Nav.Base}}/admin` | `/admin` |
   | Users | `…/admin/users` | `/admin/users` |
   | Groups | `…/admin/groups` | `/admin/groups` |
   | Roles & permissions | `…/admin/roles` | `/admin/roles` |
   | Attribute schema | `…/admin/attribute-schema` | `/admin/attribute-schema` |
   | Sessions | `…/admin/sessions` | `/admin/sessions` |
   | Security | `…/admin/security/keys` | `/admin/security/keys` (+ `idp`, `clients` sub-links) |
   | Audit log | `…/admin/audit` | `/admin/audit` |
   | Provisioning | `…/admin/provisioning` | `/admin/provisioning` |
   | Compliance | `…/admin/compliance` | `/admin/compliance` |
   | Settings | `…/admin/settings` | `/admin/settings` |

   `shell-operator` (3 items, `019` §3.3): **Tenants** (`/platform/tenants`) · **Platform
   health** (`/platform/health`) · **Platform audit** (`/platform/audit`) — M5.5's namespace
   (`019` Q10); the shell ships the nav markup now, pages later.

3. **Component partials** — one exported struct per partial (D11). The full 46-item inventory
   with input types (all fields `string` unless noted; the state matrices of `020b` §4 are the
   behaviour contract, reproduced in the templates):

   | # | Partial | Input struct (key fields) |
   | --- | --- | --- |
   | 1 | `a-button` | `Button{Label, Variant (primary/secondary/ghost/danger), Size (sm/md), Href, Type (button/submit/reset), Disabled, Loading, Name, Value}` — `Href` set ⇒ renders `<a>` |
   | 2 | `a-link` | `Link{Href, Text, External}` |
   | 3 | `a-button-group` | `ButtonGroup{Label, Buttons []Button}` |
   | 4 | `a-skip-link` | *(none)* — "Skip to content" → `#main` (U22) |
   | 5 | `a-breadcrumb` | `Breadcrumb{Items []Crumb{Href, Label}}` |
   | 6 | `a-tabs` | `Tabs{ID, Items []Tab{ID, Label, Selected}}` — roving tabindex, `aria-controls` |
   | 7 | `a-pagination` | `Pagination{Prev, Next string, Page, Pages int}` |
   | 8 | `a-menu` | `Menu{ID, Label, Items []MenuItem{Name, Href, Danger}}` — `role=menu`, Esc/arrow keys (ui.js) |
   | 9 | `a-dropdown-trigger` | `Dropdown{Label, MenuID}` — `aria-haspopup`, `aria-expanded` |
   | 10 | `a-avatar` | `Avatar{Initials, Src}` |
   | 11 | `a-field` | `Field{ID, Label, Hint, Error, Required}` — wraps one control slot via `Body template.HTML` |
   | 12 | `a-input` | `Input{ID, Name, Type (text/email/number/search/tel/url per `020b` §3.2 + `date` — A4), Value, Placeholder, Autocomplete, Required, Invalid, Disabled, ReadOnly, Hint, Error}` — `Disabled`/`ReadOnly` render the matching HTML attributes (`020b` §4.2 states) |
   | 13 | `a-password` | `PasswordInput{ID, Name, Value, Autocomplete, Required, Invalid, Hint, Error}` — reveal toggle (ui.js) |
   | 14 | `a-textarea` | `Textarea{ID, Name, Value, Rows, Autocomplete}` |
   | 15 | `a-select` | `Select{ID, Name, Options []Option{Value, Label}, Value}` |
   | 16 | `a-checkbox` | `Checkbox{ID, Name, Label, Checked, Indeterminate}` |
   | 17 | `a-radio-group` | `RadioGroup{ID, Name, Legend, Options []Option, Value}` |
   | 18 | `a-switch` | `Switch{ID, Name, Label, On}` |
   | 19 | `a-fieldset` | `Fieldset{Legend, Body template.HTML}` — **row-group wrapper** (it is a wrapper, not a form) |
   | 20 | `a-form-summary` | `FormSummary{Heading, Errors []FieldError{ID, Message}}` |
   | 21 | `a-otp` | `OTP{ID, Name, Length (6/8), Value}` — `autocomplete="one-time-code"`, paste-friendly |
   | 22 | `a-file-upload` | `FileUpload{ID, Name, Accept, Multiple}` |
   | 23 | `a-card` | `Card{Title, Body template.HTML}` |
   | 24 | `a-panel` | `Panel{Heading, Body template.HTML}` |
   | 25 | `a-table` | `Table{Caption, Columns []Column{Key, Label, Sortable}, Rows []Row{Key, Cells map[string]string}}` — real `<table>`, `<th scope>`, `aria-sort` |
   | 26 | `a-table-toolbar` | `TableToolbar{Search, Filters []Button, Actions []Button}` |
   | 27 | `a-badge` | `Badge{Variant, Label}` (colour + text — 1.4.1) |
   | 28 | `a-tag` | `Tag{Label, Removable}` |
   | 29 | `a-status-dot` | `StatusDot{State, Label}` — `sr-only` text |
   | 30 | `a-empty-state` | `EmptyState{Heading, Body, Action Button}` |
   | 31 | `a-skeleton` | `Skeleton{Variant (text/block/row)}` — `aria-busy` |
   | 32 | `a-spinner` | `Spinner{Size}` — `role=status` + sr-only "Loading" |
   | 33 | `a-progress` | `Progress{Value, Max}` — `role=progressbar` |
   | 34 | `a-code` | `Code{Value, Copyable}` — copy chip (ui.js) |
   | 35 | `a-secret` | `Secret{Value, RevealLabel}` — masked until explicit reveal |
   | 36 | `a-qr` | `QR{Alt, Src, ManualKey}` |
   | 37 | `a-consent-scopes` | `ConsentScopes{Scopes []Scope{Name, Description}}` |
   | 38 | `a-session-row` | `SessionRow{Device, IP, LastSeen, Current, Revoke Button}` |
   | 39 | `a-attribute-list` | `AttributeList{Attrs []Attr{Name, Value, Sensitivity}}` |
   | 40 | `a-alert` | `Alert{Variant, Title, Body}` — `role=alert` for danger |
   | 41 | `a-toast` | `Toast{Message, Variant}` |
   | 42 | `a-modal` | `Modal{ID, Title, Body template.HTML, Destructive}` — native `<dialog>`, focus trap + return |
   | 43 | `a-confirm-dialog` | `ConfirmDialog{ID, Title, Body, ConfirmLabel, CancelLabel, Danger}` — **F4** (`022` §6.2): `role="alertdialog"` + `aria-modal="true"`, labelled by its heading; the heading **names the consequence** (never "Are you sure?"); initial focus **Cancel** (the safe action — `autofocus`), focus returned to the invoker on close; buttons are **specific verbs**, destructive = `a-button--danger`, never default-focused; Cancel is a real button distinct from the close affordance; Esc closes without acting; variants `a-confirm-dialog--danger` (B5/B7/B9/B10) and plain (B6/B8); built on native `<dialog>` (free focus trap + Esc + `inert`, `020` F10) |
   | 44 | `a-tooltip` | `Tooltip{Target, Text}` — focus AND hover (1.4.13), Esc dismiss |
   | 45 | `a-inline-error` | `InlineError{Status (403/404/500/429 — A1/offline), Heading, Body, Actions []Button, RequestID}` |
   | 46 | `a-help-slot` | `HelpSlot{Title, Body template.HTML}` — one fixed slot per shell (in `shell-account`/`shell-console`) |

   Naming: the `a-` prefix maps to a Go type (`a-button` → `ui.Button`); partial name == the
   `020b` §3 name verbatim so a designer can diff doc↔code. In S1b no partial carries `hx-*`
   (D12/U16); interactive enhancement arrives with S2–S4 under the element-side stamping rule.

4. **Gallery page** (`pages/gallery.html` + `pages/gallery-fragment.html`): one page template
   rendering every partial in `020b` §3 order with representative data (defined in
   `gallery_test.go` as `GalleryData{…}` + fixture constructors). This is the fixture
   **`020b` §9 mandates** ("an axe-core run against a rendered component gallery page
   (`libs/ui` test fixture) + manual keyboard pass") and the manual-test surface (M1–M3); the
   fragment (`{{define "gallery-fragment"}}`, one `a-table`-row + an `a-button` carrying
   `hx-get`/`hx-nonce`) is the M2 swap proof's `hx-get` target, served by the dev harness at
   `GET /gallery/row`. The page is **not** a product route — no `cmd/asmita` route serves it;
   it is reachable only via `Render` in tests (`U18`) and the optional dev harness below.

   Optional dev harness (build-tagged `dev`, no CI dependency): `libs/ui/gallery_dev_test.go`
   with `TestGalleryHTTP` serving `GET /` → `Render(w, "shell-console", "gallery", …)` and
   `GET /gallery/row` → the fragment rendered with a fresh `Page.Nonce`, both via
   `httptest` + `SecurityHeaders`, so a human can `curl`/browser-walk the gallery (M1) and
   watch the htmx swap (M2). A chi-agnostic `http.ServeMux` variant proves mounting works
   without chi (U18).

### 5.4 CSS contract (`base.css`, `components.css`)

- `base.css` opens with `@layer reset, tokens;` (declared order: `reset, tokens, base, components`,
  per `020` §0c — the layer ORDER line lives in `base.css` as the first statement so the
  concatenation in `assets.css` yields `@layer reset, tokens; @layer reset {…} @layer tokens {…}
  @layer base {…} @layer components {…}`).
- `@layer tokens` holds **every** `020a` §4/§5 token: primitives (the **default** `--a-p-1..12`
  (the built-in brand — the tenant's `Derive()` output only ever *overrides* these via the
  emitted `<style>`), the `--a-n-*` neutral scale, spacing `--a-space-1..9`, radii, motion,
  breakpoints) and semantics (`--a-color-*`, `--a-font-*`, `--a-size-*`) — **light under `:root`**,
  dark re-points under `[data-theme="dark"]` **and** `[data-theme="system"]` inside
  `@media (prefers-color-scheme: dark)` (both selectors, `020a` §7 — U9).
- `@media (prefers-reduced-motion: reduce)` collapses `--a-duration-fast/med/slow` to `0ms`
  (`020a` §4 — U13).
- **No hard-coded colour values in `@layer components`** — only `var(--…)` references
  (static scan test U9).
- `components.css` implements the `020b` §5 class contract: every partial's root class
  (`.a-button`, `.a-field`, …) with its variants via `[data-variant]` or modifier classes
  (`.a-button--primary`); the contrast targets are asserted by `style_test.go` (U9) recomputing
  the semantic pairs from `base.css` tokens (light + dark).
- **Responsive (`020c` §6 / `019` §5.3 — WCAG 1.4.10, §8 Q4).** The shell grid is mobile-first:
  single column (`minmax(0, 1fr)`) at the base, the sidebar tracks only inside
  `@media (min-width: 48rem)`; the console's third track is `auto` (with
  `.a-shell__rail:not(:empty)`/`.a-shell__help:not(:empty)` sized `min-width: 10rem;
  max-width: 16rem`) so an empty help slot collapses instead of holding a hollow column.
  `.a-shell .a-shell__nav-toggle` is `display: none` except under
  `@media (max-width: 47.999rem)` where `:not([hidden])` lets it show — the `[hidden]` guard is
  required because `.a-button` sets `display` and would otherwise beat the UA rule.
  Two sizing invariants found broken by the live pass and fixed here: `.a-progress` carries
  `width: 100%` (as a flex child it collapsed to 0px wide) and `.a-table-wrap` carries
  `min-width: 0` (without it the table's `white-space: nowrap` headers pushed the whole page
  sideways instead of scrolling inside the region). Locked by `TestShellResponsiveCSSContract`.

### 5.5 `ui.js` behaviours (`020` §0c, unobtrusive)

Loaded `defer` from every shell; **no inline JS anywhere** (CSP `script-src 'self'`); all
behaviours are progressive (page works without JS except htmx swaps).

| Behaviour | Selector contract | Notes |
| --- | --- | --- |
| Menu keyboard | `[data-a-menu]` | arrow keys, Home/End, Esc closes + restores focus, click-outside closes |
| Tabs | `[data-a-tabs]` | roving tabindex, `aria-selected`, panel show/hide |
| Confirm dialog | `[data-a-confirm]` | opens the matching `<dialog id>`, returns focus to invoker |
| Modal | `[data-a-modal-open="<id>"]` | `dialog.showModal()`; focus return on close |
| Copy chip | `[data-a-copy]` | `navigator.clipboard.writeText`, announce "copied" |
| Secret reveal | `[data-a-reveal]` | toggles `type`/mask; announces state |
| Checkbox indeterminate | `input[data-a-indeterminate]` | sets `.indeterminate` |
| Tooltip | `[data-a-tooltip]` | show on hover AND focus, Esc dismiss |
| Focus after swap | `.a-shell__main` + `htmx:afterSwap` | moves focus to the swapped container (`aria-live` region) — `020` §0c `data-focus` contract |
| Nav collapse | `[data-a-nav-toggle]` | hamburger → `aria-expanded`, focus managed |

Static-scan test (U24) asserts `ui.js` contains no `innerHTML`, `eval`, `new Function`,
`document.write`, `setTimeout("…")` strings (Trusted-Types-safe).

### 5.6 Vendored JS provenance

| File (embedded → served) | Source (pinned) | Version |
| --- | --- | --- |
| `static/htmx-4.0.0.min.js` → `/assets/htmx-4.0.0.<h16>.js` | `https://cdn.jsdelivr.net/npm/htmx.org@4.0.0/dist/htmx.min.js` | 4.0.0 (npm dist-tag `next`; only 4.x release) |
| `static/hx-csp-4.0.0.js` → `/assets/hx-csp-4.0.0.<h16>.js` | `https://cdn.jsdelivr.net/npm/htmx.org@4.0.0/dist/ext/hx-csp.js` | 4.0.0 |

`libs/ui/README.md` records the URLs, the download date and the **SHA-256 of each file** (the
`020c` Q1 answer: "pin the vendored file + SHA"). No SRI at runtime (same-origin + hashed URL +
`nosniff`); the SHA is the update-review artifact. Upgrade = re-download, update README,
re-run the smoke (M2).

### 5.7 `cmd/asmita` wiring (exact)

```go
// cmd/asmita/ui.go  (new file — keeps main.go diffs minimal)
func newRegistry() (*tenantconfig.Registry, error) {
	reg := tenantconfig.NewRegistry()
	if err := ui.RegisterBranding(reg); err != nil {
		return nil, fmt.Errorf("register ui branding: %w", err)
	}
	return reg, nil
}

func uiRoutes() []contract.Route {
	h := ui.StaticHandler()
	return []contract.Route{
		{Method: http.MethodGet, Path: ui.MountPath + "/*", Handler: h},
		{Method: http.MethodHead, Path: ui.MountPath + "/*", Handler: h}, // chi 405s HEAD on a GET-only route
	}
}
```

`main.go`: replace the inline `reg := tenantconfig.NewRegistry()` (line ~132) with
`reg, err := newRegistry(); if err != nil { log/slog error + os.Exit(1) }` (fail-closed at
startup — a registry error never boots a half-configured process), and append `uiRoutes()` to
the `routes` slice before `gateway.NewRouter(...)`. The static route is **unconditional** (no
tenant resolution — hashed assets are tenant-independent, D4).

Chi v5.3.2 supports `/assets/*` (wildcard — verified by probe, chi v5.3.2); `StaticHandler` itself
is router-agnostic (`path.Base`), so the same handler mounts on any router (U18).

### 5.8 Data flow — one page request (S2 perspective; S1b ships the pieces)

```
GET /t/acme/login
  → gateway route → handler (S2)
      nonce := ui.NonceFromContext(r.Context()) // minted per response by SecurityHeaders (S2)
      page  := ui.Page{Title: "Sign in", Branding: branding, Nonce: nonce,
                       Nav: ui.NavState{Base: "/t/acme", Current: "/login"},
                       Data: LoginPage{…}}
      w.Header().Set("Content-Type", "text/html; charset=utf-8")
      ui.Render(w, "shell-auth", "login", page)
        → Clone base → AddParseTree("content", login.Tree.Copy())
        → shell-auth: head (meta + hashed app.css + BrandStyle(nonce) + htmx/hx-csp/ui.js
          + nonce-carrier script) → skip-link → header → {{template "content" .}} → footer
  → response: CSP with nonce, nosniff, no-store, Referrer-Policy (SecurityHeaders — S2 wrap)
```

`hx-csp` then gates every `hx-*` element against the page nonce; htmx swaps carry
`HX-Request` and fragments are rendered with a **fresh per-response nonce** (`hx-csp` partial
rule — S2's fragment handlers pass their own `Page.Nonce`; a cached nonced response is excluded
by `no-store`).

### 5.9 Edge cases (each has a test or a documented rule)

| # | Case | Handling |
| --- | --- | --- |
| E1 | `Page.Nonce == ""` | `Render` → `ErrNonceRequired`; handler maps to 500 (U2) |
| E2 | unknown `shell` or `page` name | `ExecuteTemplate`/`Lookup` error → 500, never a half page |
| E3 | duplicate `{{define}}` across files | init panic with file list (D3; U20) |
| E4 | `Render` called concurrently | safe — per-request Clone+Copy (U3, `-race`) |
| E5 | zero `Branding` (operator/bare) | defaults; no `<style>`; `data-theme="system"`; nav hardcodes ("Asmita Platform") still render (U1b) |
| E6 | tenant sets an extreme primary (e.g. L=0.99) | write-path validator rejects (infeasible derivation, §6 U9) — never reaches render |
| E7 | tenant sets `custom_css` today | **accepted + stored** under structural-only validation (≤ 4096 chars, no control chars — §8 Q1=A); an over-length/control-char value → `ErrInvalidValue`; **never emitted in S1b** (step 3 guarded off, D8) |
| E8 | `BrandStyle` derivation error | `Render` fails closed (U14) |
| E9 | path traversal on `/assets/…` | `path.Base` + map lookup → 404 (U19) |
| E10 | auth shell self-link ("back to sign-in" on `/login`) | suppressed by the `Current` guard (U17) |
| E11 | stored invalid value (pre-validation data) | `BrandingFrom` errors → handler 500 (fail-closed) |
| E12 | fragment re-render with old nonce | each response renders with its own nonce; `no-store` prevents cache reuse (D13) |
| E13 | `BrandStyle` fails mid-render | page render errors; no half-styled HTML reaches the client (U14) |
| E14 | `hx-*` in a partial by mistake | static test fails CI (U16) |
| E15 | `a-field` with empty `Body` | renders label/hint/error skeleton (empty control slot) — documented; page passes the control via `Body` |
| E16 | empty `Page.Data` | fine for shells with no `{{.Data.…}}` reads (all shells) |
| E17 | long `ProductName` (> 40 chars) | write-path validator rejects (020a §8.1 bound); template escapes |
| E18 | `Mode` invalid string (stored bad value) | `data-theme` falls back to `system` via `or` (template); validator prevents storage |

---

## 6. Test plan (enumerated — every assertion named)

All tests run under `make check` (unit) unless marked integration **or tagged `dev`** — the two
`//go:build dev` files (`gallery_dev_test.go`, `accessibility_dev_test.go`) need `-tags dev` and
are run explicitly, recorded in §11. **`-race` is not wired into `make check` or CI** (`Makefile`
runs a plain `go test ./...`): the U3 race proof is produced by an explicit
`go test -race ./...` inside `libs/ui`, also recorded in §11.

### Unit — `template_test.go`

| # | Assertion |
| --- | --- |
| U1 | `Render` of the gallery page into each of the 5 shells succeeds (gallery `Page` carries a set `Branding`); output contains `<!doctype html>`, `data-theme`, the nonce'd `<style>`, the hashed `app.css` link, and exactly one `id="main"` |
| U2 | `Page{Nonce:""}` → `errors.Is(err, ErrNonceRequired)`; no bytes written; unknown page name → `errors.Is(err, ErrUndefinedPage)`; unknown shell name → error, no bytes written |
| U3 | 100 concurrent `Render` calls (mixed shells/pages, shared `base`) under `-race` → zero races, zero errors (the `/tmp/tmplprobe` race is structurally impossible with `Copy()`) |
| U4 | synthetic FS with a duplicate `{{define "a-button"}}` in two files → `checkDefines` returns/panics `ErrDuplicateDefine` naming both files (the proven last-wins trap) |
| U5 | `AssetURL("app.css")` returns `/assets/app.<16-hex>.css`; unknown name → `""`; two calls identical (deterministic hash) |
| U6 | `RegisterBranding` on a fresh registry: `ValidatePolicies` accepts the **9** keys with typed values (incl. a ≤ 4096-char `ui.branding.custom_css`); rejects `custom_css` with a 4097-char value and with a control-char value (`tenantconfig.ErrInvalidValue` — structural-only, §8 Q1=A); `RegisterBranding` twice → `ErrDuplicateKey` |
| U7 | `BrandingFrom` with all **9** keys set → values round-trip (incl. `Accent != nil` when set, `Accent == nil` when not, and `CustomCSS` carrying the stored string — carried but unemitted); with none set → `DefaultBranding()`; with one key invalid → error |
| U8 | `RenderStyle` emits per set key: primary set ⇒ `--a-p-1`…`--a-p-12` + `--a-color-on-action` present; accent set ⇒ `--a-color-accent` + `--a-focus-ring` re-point; `font_family` set ⇒ the `font-family` rule; unset keys emit nothing; logo URLs never appear in the style block (they are `<img src>` values) |
| U9 | `RenderStyle(Dark:true)` → output contains `[data-theme="dark"]` block re-emitting the full dark map; `Dark:false` → absent; `base.css` has BOTH `[data-theme="dark"]` and the `[data-theme="system"]` media block with identical token sets (parsed and compared) |
| U10 | `oklch.Parse` accepts `oklch(0.5 0.17 264)`, `oklch(50% 0.17 264)` and the alpha form `oklch(50% 0.17 264 / 0.5)` (alpha discarded); rejects `var(--x)`, `url(x)`, `red`, `oklch(…);}`, `{`, `<`, quotes |
| U11 | `Contrast`: `oklch(1 0 0)` vs `oklch(0 0 0)` ≈ 21.0 (±0.1); known pair `#101820` (n-13) vs `#ffffff` = **17.9** (±0.2) — the WCAG recomputation of the pair, corrected in critic round 2 (F1) |
| U12 | `IsDark` threshold: L=0.62 dark, L=0.63 light; accent validator: `Contrast(surface_page) ≥ 3.0` enforced (an L=0.95 accent is rejected) |
| U13 | reduced-motion: `base.css` contains the `prefers-reduced-motion` block collapsing `--a-duration-*` to `0ms` |
| U14 | `RenderStyle` with a derivation-failing `Primary` (forced via a bad internal value) returns an error; `Page.BrandStyle` surfaces it; `Render` fails (fail-closed) |
| U15 | `SecurityHeaders`: response has the exact D13/Q3-B header set (full CSP string incl. `frame-ancestors 'none'` + TT pair, nosniff, `no-referrer`, `no-store`); `NonceFromContext` non-empty, unique per request, and appears in the CSP string |
| U25 | CSP string unit test: exact match on S6 + TT pair (Q3-B); contains no `unsafe-inline`/`unsafe-eval` |
| U26 | D19 emission order: for a set primary, the emitted `<style>` contains the hex fallback line for `--a-p-9` **before** the `@supports (color: oklch(0% 0 0))` block that carries the `oklch(L% C H)` line; `String()` emits the percentage form (`020a` F9) |

### Unit — `gallery_test.go` / `accessibility_dev_test.go` (`//go:build dev`)

| # | Assertion |
| --- | --- |
| U16 | static scan of all `templates/**.html`: no `hx-` attribute inside `templates/components/**` or `templates/shell/**` (the S1b state per D12 — when S2–S4 land the first interactive partial, this scan narrows to the nonce-stamp requirement); the gallery **page and fragment** `hx-*` elements all carry the exact `Page.Nonce` |
| U17 | auth shell: on `Current="/login"` the escape link is absent; on `Current="/register"` it renders with `href="{Base}/login"`; recovery link suppressed on `/recover` |
| U18 | gallery renders on `http.ServeMux` (no chi) and on a chi v5 router via `r.Handle("/*", …)` — both serve `GET /gallery` 200 text/html (chi's `/{path}` wildcard cannot match `/` — it requires a segment; the `/*` form is the mounting pattern `uiRoutes` uses); proves the `StaticHandler`/shell stack is router-agnostic |
| U19 | `StaticHandler` (handler-level via `httptest`, no router): `GET /assets/<app.css>` → 200, `text/css`, `ETag`, `Cache-Control: immutable`, `nosniff`; `HEAD` → 200 headers-only (the handler answers HEAD itself); `/assets/../../etc/passwd` and `/assets/nope` → 404; `POST` → 405. Via the mounted router (`uiRoutes`): GET and HEAD both 200 (HEAD is registered explicitly — chi 405s HEAD on a GET-only route); I1 asserts both routes exist |
| U1b | `Render` with a **zero `Branding`** into `shell-operator` and `shell-bare` succeeds, contains **no** `<style` element and no `--a-p-`/`--a-color-` declarations, and `data-theme="system"` (`020c` §11 S5 — the operator surface never looks like a tenant surface; F7/round-2) |
| U20 | duplicate page define (`{{define "login"}}` in two page files, synthetic FS) → startup guard errors (D3) |
| U21 | `shell-account` with `Nav{Base:"/t/acme", Current:"/account/passkeys"}` → `aria-current="page"` exactly once, on the Passkeys item; all 10 `019` §5.3 hrefs present and correct |
| U22 | `a-skip-link` → `href="#main"`; every shell renders `id="main"` on `<main>` |
| U23 | `libs/ui` import graph: `go list -deps` contains no `modules/*` package (boundary; cross-checked by the repo boundary test) |
| U24 | `ui.js` static scan: no `innerHTML`, `eval`, `new Function`, `document.write` (Trusted-Types-safe) |
| U27 | `TestShellResponsiveCSSContract` (`static_test.go`): `components.css` carries `@media (min-width: 48rem)` + `@media (max-width: 47.999rem)` + the `.a-shell__rail:not(:empty)`/`.a-shell__help:not(:empty)` sizing + the console 3-track rule ending in `auto`; the base `.a-shell__body` block is single-column (`minmax(0, 1fr)`); and the five block-level invariants that the live pass proved broken — `.a-progress { width: 100% }`, `.a-table-wrap { min-width: 0 }`, `.a-file__input { min-height: 2.25rem }`, `.a-shell .a-shell__nav-toggle { display: none }`, `.a-shell__auth-col { min-width: 0 }` (§8 Q4) |
| U28 | `TestTwoColumnShellsCarryNavToggle` (`template_test.go`): `shell-console`/`shell-account`/`shell-operator` each render exactly one `data-a-nav-toggle` whose `aria-controls` resolves to their own `<nav id>`, `aria-expanded="false"` and the button `hidden`; `shell-auth`/`shell-bare` render none (§8 Q4 — progressive: no JS ⇒ no button ⇒ plain stacked nav) |

### Integration (CI, `-tags integration`)

| # | Assertion |
| --- | --- |
| I1 | `newRegistry()` in `cmd/asmita` succeeds and `ValidatePolicies` accepts the **9** registered `ui.branding.*` keys (typed values); `uiRoutes()` returns exactly two routes — `GET /assets/*` and `HEAD /assets/*` — with a non-nil handler (chi answers 405 to HEAD on a GET-only route, so HEAD is registered explicitly; no chi in `libs/ui`) |

### Manual / recorded (proof evidence, §11)

| # | Walk |
| --- | --- |
| M1 | gallery walkthrough in a browser (via the dev harness or a temporary route): keyboard tab-order sane; menu/tabs/tooltip keyboard behaviours work; axe-core run on the gallery page with **zero critical/serious violations** (axe-core vendored file, run manually — CI wiring is M5.1 per §8 Q2) |
| M2 | with `SecurityHeaders` applied to the dev harness route: DevTools console shows **no CSP violations** during gallery load + a scripted `htmx` swap (a demo `hx-get` on the gallery round-trips a fragment); `hx-csp` blocks a tampered `hx-nonce` element (fail-closed proof) |
| M3 | 400% browser zoom + `prefers-reduced-motion: reduce` emulation on the gallery: no horizontal scroll, no lost focus, no animation |

---

## 7. Consequences, risks and rollback

- **New module** `libs/ui` with zero runtime deps — small-libs policy honoured; the only
  additions to `STRUCTURE.md` §5 are the dev-only `axe-core` (test fixture) and the vendored
  JS assets (not Go deps).
- **Template-partial composition model** (`Body template.HTML` for wrappers) is a documented
  constraint of `html/template`; pages compose wrappers explicitly. Accepted trade-off (§3 D11).
- **Risks**: (1) *define collisions grow as S2–S4 add pages* — the startup guard (D3) converts
  them to loud failures; (2) *branding validation false-rejects* — validators are pure functions
  unit-tested against the `020a` §8.4 table, and a rejected tenant value is a safe failure
  (deny-closed); (3) *htmx 4 is `next`* — pinned + provenance-pinned (§5.6), downgrade path is
  swapping two vendored files (documented in README).
- **Rollback**: the module is additive; `cmd/asmita` reverts to `tenantconfig.NewRegistry()`
  inline + dropping `uiRoutes()`; no schema, no migration, no behavioural change to existing
  routes. `git revert` of the merge commit fully restores prior state.
- **Carried-forward items recorded elsewhere** (not dropped): **M5.1** — the custom-CSS
  sanitizer + step-3 emission, plus **emission-time re-validation of any pre-M5.1 stored
  `custom_css` rows** (§8 Q1=A: the key is writable from S1b under structural-only validation)
  and the **axe-core CI wiring** (§8 Q2=A); **M6.4** — a `default-src 'none'` hardening pass
  with a favicon-behaviour test, and the `form-action` directive review (§8 Q3, §3 D13);
  keystore "one active key" invariant (`016` §13 #17) before M2.8; `app_metadata` subject-key
  index (`031` §11.6); A13 step-up set extension (`spec.md` §7 → `032e`).

---

## 8. Open questions for the user (one at a time, each with a recommended answer)

| # | Question | Recommendation |
| --- | --- | --- |
| Q1 | **`ui.branding.custom_css` registration timing.** `020a` §8.1 (approved) registers all **9** keys in the change that first consumes branding, with `custom_css`'s register-time validation **structural only** (≤ 4096 chars, no control chars) and the real §9 sanitizer deferred to M5.1's write path; `020a` §12 **T6** tests "all 9 keys". That leaves a window (S1b→M5.1) where a tenant can **store** arbitrary CSS (e.g. `@import url(…)`) that no sanitizer has seen; RenderStyle never emits it in S1b (deny-closed), but M5.1's emission assumes "already sanitized at write time" — a pre-M5.1 stored row would then be emitted unsanitised unless M5.1 also re-validates at emission. Options: **(A)** register 9 now per the approved text (structural-only validator; M5.1 must add emission-time re-validation for pre-existing rows), or **(B)** register the **8** usable keys now and add the 9th with M5.1's sanitizer (a write to `custom_css` fails `ErrUnknownKey` until then — no unsanitised row can ever exist). **Deviation note:** B departs from `020a` §8.1/T6's registration timing (the 9-slot design contract stands either way); T6 is amended to 8+S1b. | **B** (original recommendation) — registry entries are capabilities; a key that can only store unvalidated CSS is worse than an absent one, and B closes the F4 window by construction. **Answered: A** (user, 2026-10-24) — register 9 now per the approved text; the consequences (M5.1 emission-time re-validation of pre-existing rows; step-3 emission still guarded off) are applied throughout §0/§1.2/§3 D8/§4 D8/§5.2/§7. |
| Q2 | **axe-core CI timing.** (A) one recorded **manual** axe run on the gallery page as the S1b proof (vendored axe file, evidence in §11); CI wiring (Node step in the Makefile/CI workflow) at **M5.1** when HTML pages multiply; or (B) wire the axe CI step now. (A) avoids a Node toolchain in CI for a single page and matches the priority check (CI wiring = infra/DX, not the proof gate). | **A** — manual record now, CI at M5.1. **Answered: A** (user, 2026-10-24). |
| Q4 | **Responsive collapse — which slice owns it?** The shells as built had **no media queries at all**, so at 375px the console content column measured **0px** (grid `192px 0px 160px`) and the document scrolled horizontally (scrollWidth 512 vs viewport 375) — a straight WCAG **1.4.10 Reflow** failure, which `028` §5.2 makes normative for every page family. Three approved docs already require the behaviour (`020c` §6 + proof row **S6**; `020c` §3.3/§3.4; `019` §5.3), and `032b` §5.5 already lists the `Nav collapse` selector contract — only the markup and CSS were missing. The one counterweight: `020b` §10 Q1 (user, 2026-10-16) deferred the **`a-drawer` component** to M5.1. Options: **(A)** build the collapse now with a hamburger `<button data-a-nav-toggle aria-expanded aria-controls>` driving the existing `ui.js` disclosure machinery — no new component, so the `a-drawer` deferral stands and M5.1 later swaps in the real drawer; **(B)** collapse with one media query (nav stacks above content, no button, no JS) — smallest diff, but visibly departs from `020c` §3.3's "hamburger, aria-expanded, focus managed"; **(C)** defer to M5.1 with the drawer and record a known 1.4.10 gap. **Breakpoint reconciliation:** `020c` §6 says "`lg`" while `020c` §3.4 and `019` §5.3 both say `48rem`/`md` — the two-of-three `48rem` reading is adopted (the `lg` mention is treated as a doc slip, not a third opinion). **Rendering note:** `020b` v1 has no icon component, so the "hamburger" ships as a text `Menu` button — the same text-button convention the header's tenant/user trigger already uses. | **A** (original recommendation) — it is what the approved design already describes, needs no deferred component, and removes a live AA failure instead of carrying it to Part 6. **Answered: A** (user, 2026-10-25) — built in S1b; `ui.js` `initNavToggle` gained `matchMedia` sync (the nav must never carry `hidden` at ≥48rem, where the attribute would drop it from the a11y tree while CSS forces it visible), the grid was rewritten mobile-first with `@media (min-width: 48rem)` for the sidebar and `@media (max-width: 47.999rem)` for the toggle, and `TestShellResponsiveCSSContract` + `TestTwoColumnShellsCarryNavToggle` lock both halves. |

*(Process note: `form-action` is deliberately absent from the header set — the SAML ACS
HTTPRedirectBinding posts via redirect, not `<form action>`, so no `form-action` directive is
needed today; recorded for M6.4 review.)*

---

## 9. Self-grill (round 1 — `design-grill` answers 1–17 + §2b failure-mode probes)

Run 2026-10-23 against this doc, codebase-first (every claim verified against
`libs/tenantconfig/registry.go`, `modules/authn/internal/token/policy.go` policy-registration
pattern, `cmd/asmita/main.go:132–165`, `modules/gateway/contract/route.go`, and the approved
source texts `020` §0c/S2–S6/F1–F12, `020a` §7/§8.1–§8.6/§12, `020b` §5/§10, `020c` §3–§5/§8,
`019` §3.3/§5.3, `022` §6.2, `025` §8, `spec.md` §7).

### §0 extensiveness

Why-preamble ✓ (§0) · research cited ✓ (header + D-evidence) · constraints inherited ✓ (§2) ·
exact signatures/SQL (no SQL — no DB) ✓ (§5.2) · implementation walkthrough + every edge case ✓
(§5.1–§5.9, E1–E18) · complete enumerated test plan ✓ (§6 U1–U28 (+ U1b)/I1/M1–M3) · alternatives with
cost ✓ (§3 D1–D15) · open questions with recommendations ✓ (§8) · rollback ✓ (§7) · same-change
docs ✓ (§1.1 item 5 + §11 close list). **Pass.** Note: the concrete CSS token *values* are
normative in the approved `020a` §4 tables (the design pins structure, mechanism and tests, and
refers there for values — the implementer copies, never invents).

### §0b extensibility filter

- **Seams**: branding = the tenant-configurable seam (`ui.branding.*` → `Effective` → `Branding`,
  registry+default shipped); the nav model is designed to be swappable to a `NavItem` slice in
  M5.1 without API change (D5); `StyleOpts` is the caller-permission seam (`020a` §8.5 F11).
- **Explicitly sealed, with reasons**: the template **FuncMap** is sealed to `asset`/`t` — a
  per-request value in a startup FuncMap is a data race (`020c` §4/F6); the **renderer** is sealed
  to `html/template` (ADR `003`); the **sanitizer** is not built at all (M5.1 owns it — §1.2).
- **When NOT to build a seam**: only one implementer of `Render`/`StaticHandler` is plausible
  (rule 10) — sealed, no registry. **Pass.**

### Grill answers 1–17

1. **Simplest version**: exactly the listed scope — nothing in §1.1 is removable without breaking
   an approved contract (46 partials = the `020b` §3 inventory minus the user-deferred pair plus
   the F4 amendment; 5 shells = `020c` §3 + A3). The gallery page is the only page and is the
   proof fixture.
2. **Alternatives**: every decision carries 2–3 with cost (§3 D1–D15).
3. **10x**: per-request `Clone` renders are µs-scale; the define-guard is a startup map check;
   asset serving is an O(1) map lookup; no shared mutable state after init (`base` read-only,
   U3 proves it under `-race`).
4. **Contracts**: events none · openapi none · db none. The one forward contract is the token
   namespace + component API (`020` §4), versioned by the approved docs, not by code.
5. **Immutability**: nothing recorded — n/a.
6. **tenant_id/region**: no rows, no tables — n/a.
7. **PEP/PDP**: no PDP in S1b. Branding **write** is gated by the gateway PEP
   (`020a` §8.6 — G1/M5.1/M3.3 own it); branding **read** is public per tenant. Deny-closed:
   a resolve failure means no `Effective` ⇒ the request is denied before `BrandingFrom` runs
   (`020a` §8.3/E11).
8. **Secrets/PII**: none — branding is non-PII (`020a` §5), the nonce is per-response randomness
   (never logged), templates carry no request data raw.
9. **Other service's DB**: no — n/a.
10. **DB+outbox tx**: n/a (no DB).
11. **Layout**: one `go.mod` for `libs/ui`, `go.work` glue, `cmd/asmita` wires — holds; verified
    against the `modules/authn` sibling-require pattern.
12. **Seams**: see §0b — registry+default where extensible, sealed-with-reason elsewhere.
13. **Dependencies**: stdlib-only runtime; `axe-core` dev-only test fixture (already blessed by
    `020b` §9: "axe-core is a dev-only/CI dependency (Node runner), not a Go runtime dep"); htmx/hx-csp are vendored *assets*,
    not Go deps. Stdlib is sufficient for everything else — no justification needed.
14. **Minimal diff**: additive module + ~40 wiring lines in `cmd/asmita` + `go.work` + one
    `STRUCTURE.md` tree line; no deletions possible (nothing exists yet).
15. **Verify/rollback**: §6 (U1–U28 (+ U1b), I1, M1–M3) + `make check`/`make test-integration`; rollback
    = revert (additive; §7).
16. **MILESTONES task**: M2.5 via umbrella `032` slice S1b — the row's *Done when* (flows render
    the approved wireframes with server-side validation) is exactly what this unblocks. **Stop
    check passed.**
17. **Extensiveness**: after the fixes below, nothing is left for an implementer to improvise —
    signatures, hashed-name rules, CSP string, nav tables, Derive formulas, validators' exact
    bounds, test assertions and edge handling are all pinned.

### §2b failure-mode probes

| Probe | Result |
| --- | --- |
| P1 tenancy/RLS | **Pass (n/a)** — the design specifies no SQL, no tables, no pool access. |
| P2 branch-equivalence | **Pass** — the only data-distinguishable branches are (a) branding set/unset (public configuration, not an authorization surface — output differs by design) and (b) static asset found/miss (200/404 on public content-hashed names). No error-text or work-count oracle on anything gated. Auth-shell link visibility keys on `Nav.Current` (a page-authoring input), not on existence of tenant/user data. |
| P3 error taxonomy | **Pass** — sentinels: `ErrNonceRequired`/`ErrUndefinedPage`/`ErrDuplicateDefine` (startup) + wrapped `tenantconfig` errors; all resolve to handler 500/deny, never to a rendered-but-wrong page; error strings carry template/key names only, no PII or values. |
| P4 call-sites & tests | **One considered finding, dispositioned** — `BrandingFrom` has no production caller in S1b (its caller is `032c`'s handlers, one slice ahead). Kept because it is the tested half of the branding seam and the same ship-ahead-of-consumer pattern the user approved for `032a`'s seams; U7 pins its behaviour. Every other exported member has an in-slice caller (cmd wiring, templates, tests). All U-assertions reference members that exist in §5.2 after the fixes below. |
| P5 read/write symmetry | **Pass (explicit)** — validation lives at write (`RegisterPolicy.Validate`); reads go through `Effective`, and `resolve.go` **re-validates stored values** (F3/F12: registered-but-invalid ⇒ Resolve error, no silent default). `BrandingFrom` therefore never re-validates — symmetric by construction, documented in `020a` §8.3. |
| P6 reconciliation sweep | **Pass after fixes** — the audit found and fixed 15 stale/incorrect items against the source docs (list below); no stale text remains that contradicts a corrected decision. |

### Findings (self-grill, 2026-10-23) — all applied

| # | Sev | Finding (evidence) | Disposition |
| --- | --- | --- | --- |
| 1 | MAJOR | `on-action` rule keyed on `IsDark(p-8)`; `020a` §8.4 point 2 keys it on **the primary's own** `p.L < 0.623` | Fixed in §5.2 `Derive` table + U12 |
| 2 | MAJOR | "focus ring = `--a-p-10`"; `020a` §8.4 point 3 re-points `--a-focus-ring` to the **accent** (≥3:1 clamp at write) | Fixed in §5.2 + U8 |
| 3 | MAJOR | F9 sRGB-hex fallback line omitted; also the literal "oklch then hex" double-declaration cannot work for custom properties (untyped values — last declaration wins everywhere) | D19: hex first + oklch inside `@supports`; `020a` §8.4 clarification amendment added to §1.1; U26 |
| 4 | MAJOR | `StyleOpts` dropped `WrapperClass` vs the approved `020a` §8.5 struct (F11 defined it) | Restored 3-field struct; step 3 guarded; D8/D10 rows updated |
| 5 | MAJOR | `Accent oklch.Color` vs approved `*oklch.Color` (`020a` §8.2 — pointer, optional) | Fixed in §5.2 + U7 |
| 6 | MAJOR | Validator bounds wrong: product_name ≤ 40 (draft 64), logo ≤ 512 chars (draft 8 KiB) per `020a` §8.1 | Fixed in the policy table; Parse rules aligned to §8.3 (alpha accepted+discarded) |
| 7 | MAJOR | §5.3 promised nav tables "below" that didn't exist — the implementer would have to improvise the frozen `019` §5.3 labels/hrefs | Full account/console/operator nav tables added (verified against `019` route tables) |
| 8 | MINOR | Operator nav written "Platform/Health/Audit"; `019` §3.3 says **Tenants · Platform health · Platform audit** | Fixed |
| 9 | MINOR | CSP string abstracted as "<S6>" — must be verbatim incl. `frame-ancestors 'none'` (`020` §3 S6) | Full string spelled in §5.2 + U15/U25 |
| 10 | MINOR | Vendored filenames ignored `020c` §5's `htmx-<ver>.<hash>.js` convention | Renamed to `htmx-4.0.0.min.js`/`hx-csp-4.0.0.js`; §5.1/§5.2/§5.6 updated |
| 11 | MINOR | `Cache-Control: no-store` framed as a Q3 addition; `020c` §5 already mandates it | D13/Q3 reframed: baseline inherited, Q3 = TT pair + Referrer-Policy value only |
| 12 | MINOR | `020c` §4's `Render` sketch never injects page content (taken literally it errors on the `content` slot) | D1 reconciliation note + the `020c` §4 amendment now covers `AddParseTree` too (§1.1) |
| 13 | MINOR | `020` §0c tree draws `ui.js`/htmx at module root, contradicting its own `go:embed static/*` | Reconciliation note in §5.1; assets live under `static/` |
| 14 | MINOR | Q1 under-stated the deviation: `020a` §8.1/T6 register **9** keys with structural-only validation; the real risk is a pre-M5.1 stored row emitted unsanitised later | Q1 rewritten with the F4-window rationale + T6 amendment note |
| 15 | NIT | `a-confirm-dialog` row missing the `022` §6.2 contract details (aria-modal, consequence-naming heading, specific verbs, Cancel≠close) | Row completed |

Plus: `020a` §8.1's `custom_css` row and `spec.md` §7's A4 owner (M5.1) reconciled into
§1.1/§8 Q1; confusing draft deliberation prose in §5.3 head replaced with the pinned rule.

**Round-1 verdict: APPROVED (self)** — 15 findings, all applied in-document; the changed parts
(D13/D19/§5.2/§5.3/§6/§8) were re-checked and surfaced nothing further. Doc proceeds to round 2
(independent `design-critic`).

## 10. Independent critic round (round 2 — `design-critic`)

**Process note.** The first critic subagent run was **void**: it returned 16 findings quoting text
(`renderBrand`, `support_email`, `@layer branding`, `#888888`, `authn_ui_base`, `clampBrandString`,
`E19`/`E20`, …) that exists **nowhere in the document or anywhere in the repo** (grep-verified: 0
hits for every quoted string); its one on-topic claim (that the `hx-csp` docs "never mention
`safeEval`") was checked directly against the live docs (fetched 2026-10-24) and was **false** —
the "Safe Eval" section contains the exact meta tag this design specifies. A re-run with a
hardened prompt (every finding must quote a `grep -F`-verified verbatim substring; a void-check
line required) produced the authoritative record below.

**Round 2 verdict: APPROVED WITH CHANGES** — no BLOCKER; 5 MAJOR + 8 MINOR + 3 NIT, all applied.
Probe summary from the critic: P1 PASS (no data store/RLS surface) · P2 FAIL (F1) · P3 PASS (error
taxonomy E1–E18) · P4 FAIL (F2, F3, F6, F12) · P5 PASS (policy `Resolve` re-validation matches
`libs/tenantconfig/resolve.go:119-123`) · P6 FAIL (F4, F8, F9, F10). The critic's own void-check:
7 candidate findings dropped after their quotes failed verification.

| # | Severity | Finding (quote-verified) | Disposition |
| --- | --- | --- | --- |
| F1 | MAJOR | U11's oracle `#101820` vs `#ffffff` = 18.9 is arithmetically wrong (WCAG recomputation: **17.895**); the mandated constant could never pass | **Applied** — U11 now 17.9 ±0.2, labelled the corrected value |
| F2 | MAJOR | U18 mounts chi `/{path}` which cannot match `/`, and carries a stray `"`; the router-agnostic proof would fail as written | **Applied** — U18 rewritten (`r.Handle("/*", …)`; `/{path}` segment requirement noted) |
| F3 | MAJOR | `uiRoutes()` registers GET only; chi answers 405 to HEAD, so U19's HEAD claim is unprovable via the mounted router | **Applied** — `uiRoutes` returns GET + HEAD; I1 asserts two routes; U19 split handler-level vs via-router |
| F4 | MAJOR | "partials never own `hx-*`" (cited `D-S6`) contradicts `020b` §2's HTMX contract ("interactive partials … progressively enhanced with `hx-get/post`"), and `032` D-S6 is about research citation, not hx | **Applied** — D12 rewritten to **element-side stamping** (the `hx-*` element carries `hx-nonce`; S1b partials ship hx-free because the flows arrive in S2–S4, per D12/U16); §2 constraint row + §4 row + §5.3 naming line reconciled; `020b` §2 + hx-csp docs cited |
| F5 | MAJOR | §10 M2's "demo `hx-get` on the gallery round-trips a fragment" references an endpoint the design never specifies | **Applied** — `pages/gallery-fragment.html` + harness route `GET /gallery/row` specified (§5.1 tree, §5.3 item 4) |
| F6 | MINOR | §5.2 references `assetsFS` (`ParseFS(assetsFS, …)`, `checkDefines(assetsFS)`) but no declaration exists | **Applied** — `//go:embed templates/* …` + `var assetsFS embed.FS` added to the template.go block |
| F7 | MINOR | E5's zero-Branding behaviour is asserted by no test (U1 uses a set Branding) | **Applied** — U1b added (zero `Branding` → no `<style>`, `data-theme="system"`, `020c` §11 S5); E5 re-cited |
| F8 | MINOR | the router-agnostic constraint cited a phantom "`R` §7/F6" (the research report has no §7 and never mentions chi) | **Applied** — cited to D4 (this doc) + `STRUCTURE.md` §5; §2 row + §5.1 tree fixed |
| F9 | MINOR | `020c` test-ID drift: the gallery is not `020c` S3 (S3 = asset hashing), S9 does not exist, and `020c` has no gallery test at all | **Applied** — gallery re-cited to `020b` §9 (which mandates it: "axe-core run against a rendered component gallery page (`libs/ui` test fixture)"); §0 → `020c` §5 + S8; WrapperClass → `020a` §8.5 + `spec.md` §7 |
| F10 | MINOR | the header cites "020 §7 / 020b §9 / 020c §6 amendment items A1, A3, A4, F4" — those locations hold no such items | **Applied** — header now cites `spec.md` §7 + owners (`025` §8 for A1/A3/A4, `022` §9.2 for F4) |
| F11 | MINOR | the §2 constraints row truncates S6's CSP to 5 directives | **Applied** — full 8-directive set + `nosniff` (with a pointer to §5.2's verbatim copy) |
| F12 | MINOR | `a-input` narrowed `020b` §3.2's type set and omitted the `Disabled`/`ReadOnly` states §4.2 defines | **Applied** — types = `020b` §3.2's list + `date` (A4); `Disabled`/`ReadOnly` fields added |
| F13 | MINOR | `shell-bare`'s "also M5.5's operator upgrade target" is unsourced (`025` §8 A3 scopes it to D6/D6s) | **Applied** — M5.5 clause dropped (§1.1 item 3); D6/D6s citation kept |
| F14 | NIT | axe-core citation "`020b` §9/N7" is a phantom locator with a paraphrased quote | **Applied** — cited to `020b` §9 verbatim |
| F15 | NIT | §5.8 sketch shows `ui.NewNonce()` while the contract is `NonceFromContext` | **Applied** — sketch fixed |
| F16 | NIT | "verified in gateway tests" is false provenance for the chi wildcard | **Applied** — "verified by probe (chi v5.3.2)" |

**Checked clean** (critic): package layout & boundary (no router import); nonce-only CSP +
`ErrNonceRequired` fail-closed; the tenant-config seam (typed `ValidatePolicies` + `Resolve`
re-validation) against the real `libs/tenantconfig` API; the 46-component arithmetic (47 − 3 =
D4's list + `gallery-fragment`); the nav tables vs `019` §5.3; D19's hex-then-oklch emission;
`020a` §8.4 derivation arithmetic; the A1/A3/A4/F4 amendment mapping; small-libs posture (only
`go-webauthn`-style justified deps; htmx as vendored assets, not a Go dep); the §8 open questions
each carrying a recommendation.

**Round-1 kernel retained.** The void run's single checkable claim — that `safeEval` is only
needed for JS-expression features — was verified directly against the `hx-csp` docs' "Safe Eval"
section and folded into §5.3 as a precision sentence (config unchanged; `020c` Q1's approved
posture stands).

## 11. Verify record (mandatory before close)

| Command | Result | Date |
| --- | --- | --- |
| `make check` | **exit 0** — build + vet + golangci-lint + module-boundary test + unit tests, every module (incl. `libs/ui` U1–U28) | 2026-10-25 |
| `make test-integration` | **exit 0** — 41 packages `ok`, 0 failures, against `asmita-dev-postgres-1` | 2026-10-25 |
| `go test -race ./...` in `libs/ui` | **exit 0** — race-free proof for U3 (`TestRenderConcurrent`); `-race` is not part of `make check`/CI (§6 note) | 2026-10-25 |
| `go test -tags dev -run TestGalleryAxe ./...` | **PASS** — `axe-core 4.14.0: 0 violation type(s) on the rendered gallery` | 2026-10-25 |
| §6 manual M1–M3 | **recorded below** — live Playwright pass + live `?axe=1` axe-core run | 2026-10-25 |

Manual evidence was produced against the dev harness
(`cd libs/ui && go test -tags dev -run TestGalleryHTTP ./... -v -timeout 0`) with URL-addressable
state: `?shell={auth,account,console,operator,bare}` · `?mode={light,dark,system}` ·
`?primary=oklch(...)` · `?brand=...` · `?axe=1`. `?axe=1` is injected **server-side by the
handler** — Trusted Types blocks every client-side injection, by design.

### M1 — gallery walkthrough: keyboard, responsive, axe

- **axe-core 4.14.0, live in Chromium under the shipped CSP + Trusted Types: 13/13 runs
  `{"violations":[]}`** — 5 shells × light/dark at 1440, plus `console@375`, `account@375` (dark)
  and `console@760` (dark).
- Headless runner agrees: `go test -tags dev -run TestGalleryAxe` → `axe-core 4.14.0: 0 violation
  type(s) on the rendered gallery` (§8 Q2 — one recorded manual run is this task's proof; CI wiring
  is an M5.1 obligation).
- **Zero console errors or warnings on load** across `console`/`auth`/`account`, light + dark.
- **Keyboard**: 12/12 tab stops carry the `:focus-visible` ring (`outline: solid 2px oklch(0.62 0.17
  264)`, 2px offset); the skip link is the first stop.
- **Disclosure state machine (§8 Q4), measured at 375px on `shell-console`:**

  | step | `aria-expanded` | `#shell-console-nav` | focus |
  | --- | --- | --- | --- |
  | initial | `false` | `hidden` (14 links out of the a11y tree) | `BODY` |
  | click `Menu` | `true` | visible | first `.a-shell__nav-link` |
  | `Escape` | `false` | `hidden` | back on the `Menu` button |
  | re-open | `true` | visible | first nav link |
  | resize → 1440 while open | — | visible, button `hidden` | — |
  | resize → 375 | `false` | `hidden` | — |

  The nav never carries `hidden` at ≥48rem, so CSS can never force it visible while it is removed
  from the a11y tree.
- **Grid tracks and reflow** (`scrollWidth` vs `innerWidth`, `document.documentElement`):

  | shell | 1440 | 900 | 760 | 480 | 375 | 320 |
  | --- | --- | --- | --- | --- | --- | --- |
  | console | `224px 768px 0px` | `224px 573px 0px` | `713px` | `433px` | `328px` | `273px` |
  | account / operator | `224px 1137px` | `224px 597px` | `713px` | `433px` | `328px` | `273px` |
  | auth / bare | block | block | block | block | block | `col 305` |

  **No width in the set overflows.** Before this work: `console@375` rendered `192px 0px 160px`
  with `scrollWidth 512 > 375`, and `shell-auth` overflowed at 320px.
- **Component measurements**: `.a-progress` 384×8 (was 0×8) · `.a-file__input` 286×40 (was 276×21.5
  native) · `.a-table-wrap` right edge ≤ viewport at every width.
- 13 screenshots in `.playwright-mcp/design-walkthrough/`, with
  `00-BEFORE-console-375px-broken.png` kept alongside `10-console-375px.png` as the before/after pair.

### M2 — CSP

- Page load **plus a real htmx swap** (`hx-get=/gallery/row`, response `hx-nonce` taken from the CSP,
  target `#gallery-swap`): the fragment lands (404 chars) with **0 console errors or warnings**.
- **Trusted Types, twice**: `el.innerHTML = ''` → `requires 'TrustedHTML' assignment`;
  `page.addScriptTag()` → `requires 'TrustedScriptURL'`/`TrustedHTML`. Both refused by the browser.
- **`hx-csp` fail-closed proof**: a button forged *after* initial processing (simulating injection)
  carrying `hx-nonce="forged-by-attacker"` was handed to `htmx.process()` → **both `hx-nonce` and
  `hx-get` were stripped** (`null` afterwards) and htmx logged
  `htmx: [hx-csp] blocked <button>: nonce mismatch (possible injection) {reason: 'nonce-mismatch'}`.
  The extension gates on `htmx_before_init`/`htmx_before_on_init`, i.e. at **processing** time rather
  than per request — mutating `hx-nonce` on an already-processed element re-triggers nothing, which
  is why the proof injects rather than edits.

### M3 — 400% zoom and reduced motion

- **400% zoom ≡ 1280 ÷ 4 = 320 CSS px**: all five shells report `scrollWidth 305 / innerWidth 320`
  — **no horizontal scroll**; `shell-auth`'s column measures 305 (325 before `min-width: 0`).
- **`prefers-reduced-motion: reduce`** → `--a-duration-fast`, `--a-duration-base`,
  `--a-duration-slow` all resolve to **`0ms`**.

### Corrections applied during the build

Beyond the §10 critic findings. Each is verified before/after above or by the test named.

| # | Correction | Where |
| --- | --- | --- |
| C1 | **U1 split into U1 + U1b** — U1 only covered a *set* `Branding`; a zero `Branding` now has to render `shell-operator`/`shell-bare` with defaults and emit no `<style>` (E5) | `template_test.go:17`, `:79` |
| C2 | **`TestRenderStyleFailsClosed` switched to `shell-console`** — the proof that `Render` writes 0 bytes after a `BrandStyle` error must run through the shell that actually emits the style block | `style_test.go:192` |
| C3 | **`Progress.Percent()` / `PercentClass()`** — a dynamic bar width cannot be an inline `style=` (CSP forbids it), so it is expressed as a 020a §8.4 *state class* bucketed to the nearest 5% | `components.go:315-338` |
| C4 | **`Progress.Label`** — the bar's accessible name was missing from the data model, leaving `role="progressbar"` unlabelled | `gallery_test.go:165` |
| C5 | **Gallery label wrappers** — bare controls had no `<label for>`; every control cell is now `.a-field` + visible `.a-label` + `.a-label__req` + `.a-visually-hidden` "(required)" | `gallery.html:54-58` |
| C6 | **Dev harness query params + `?axe=1`** — the manual proof needs a URL-addressable page, and the axe runner must be injected by the handler because Trusted Types blocks client-side injection | `gallery_dev_test.go` |
| C7 | **Mobile-first responsive rewrite** (§8 Q4): base `minmax(0,1fr)`, sidebar tracks inside `@media (min-width: 48rem)`, toggle inside `@media (max-width: 47.999rem)`, `matchMedia` + `Escape` in `initNavToggle` | `components.css`, `ui.js`, the three two-column shells |
| C8 | **`.a-progress { width: 100% }`** — it measured 0×8px (a grid item with no definite width) | `components.css` |
| C9 | **`.a-table-wrap { min-width: 0 }`** — its automatic minimum re-introduced horizontal scroll | `components.css` |
| C10 | **`.a-file__input` fully token-styled** — it still rendered as a native, unstyled 21px control | `components.css` |
| C11 | **Console third track `auto` + `justify-content: start`** — `minmax(10rem, 1fr)` held a 160px hollow column open for an empty help slot, squeezing content to 413px at 900; grid's default `justify-content: normal` then stretched the `auto` track, so `start` was needed for it to actually collapse to 0 | `components.css` |
| C12 | **`.a-shell__auth-col { min-width: 0 }`** — found by the 320px probe: as a flex item its automatic minimum was min-content (285px of the gallery's `nowrap` table headers + 40px padding = 325px), dragging the column past a 320px viewport (WCAG 1.4.10) | `components.css` |
| C13 | **Fixture 404s + `autocomplete`** — the gallery pointed at `/assets/avatar.png` and `/assets/qr.svg`, which 404'd in every screenshot; renamed to `.svg`, served **only** by the dev harness (fixture content, never shipped), and the username fixture gained `autocomplete="username"` | `gallery_test.go:108`, `:123`, `gallery_dev_test.go` |
| C14 | **`b.Primary.L < 0.623` → `b.Primary.IsDark()`** — the on-action key duplicated the `IsDark` threshold, so a future `oklch` tweak would have changed `RenderStyle` without changing the pair tests (implementation-critic F5) | `style.go:57` |
| C15 | **The false "`-race` is enabled in CI" claim removed** — neither `Makefile` nor `.github/workflows/*` passes `-race`; the §6 note now says so and §11 records the explicit `go test -race ./...` run (F2) | `032b` §6 note, §11 table |
| C16 | **`032b` §5.1/§5.2 reconciled with the tree** — asset names corrected (`static/htmx-4.0.0.min.js`, `static/hx-csp-4.0.0.js`), `accessibility_test.go` → `accessibility_dev_test.go` (3 places), `components.go`/`static_test.go`/`gallery_dev_test.go`/`oklch_test.go` added to the layout, and the nine exported `ui.Key*` constants added to §5.2 as the M5.1 settings-page key surface (F4, F6) | `032b` §3/§5.1/§6 |
| C17 | **`libs/ui` added to the component-model libs table** — the architecture entry-point doc's inventory predated this module (F3) | `docs/architecture/component-model.md` |

**Independent implementation critic** (post-build, read-only, generator ≠ evaluator): verdict
**APPROVED WITH CHANGES** with six findings — one major (`MILESTONES.md` owed the S1b note, F1) and
five minor (F2 `032b` §6 false `-race` claim · F3 `component-model.md` missing `libs/ui` · F4
`032b` §5.1/§6 file names and tree drift · F5 `style.go` threshold duplication · F6 `032b` §5.2
omitting the nine `Key*` constants). Every finding was grep-verified against the repo before it was
applied; all six are applied above and in the same change (C14–C17, `component-model.md`,
`MILESTONES.md`). Void check: the critic quoted only verifiable `file:line` evidence; no finding was
dropped as void, and no finding changed the approved design, so none returned to the user as a
counter-question.

**Deferred craft observations** (recorded, consciously not fixed — each is cosmetic and out of the
S1b scope): the header shows the tenant name twice (brand link and user-menu trigger both render
`{{t .Branding.ProductName}}`); no trigger anywhere carries a *visual* pressed state for
`aria-expanded="true"` (ARIA state is present and correct); tables have no zebra striping or
column resize.

**Deferred to M5.1 by design**: real `custom_css` sanitizer + emission-time re-validation (Q1-A),
CI axe wiring (Q2-A), the `a-drawer` component (`020b` §10 Q1). **Deferred to M6.4**: `default-src`
tightening, favicon and `form-action` review (Q3-B).
