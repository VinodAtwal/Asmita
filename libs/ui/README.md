# `libs/ui` — shell, tokens and component library

> Per `docs/templates/module-readme.md` (lib variant, as `libs/cache`). A render-only lib:
> no `migrations/`, no events, no database, **no router dependency**.

## Role (one line)

Renders Asmita's HTML surfaces — `Page` + the five `020c` shells, the `020b` component
partials, the `020a` token/branding derivation, hashed static assets and the D13/Q3-B security
headers — from a single `html/template` base with `go:embed`.

## Responsibilities & non-goals

- `Render(w, shell, page, Page)` — parse-once template base (`ParseFS` + `checkDefines`), a
  `Page.Nonce` that fails closed (`ErrNonceRequired`) and never a half-written document on error.
- The five shells (`shell-auth`, `shell-account`, `shell-console`, `shell-operator`,
  `shell-bare`), the 46 `020b` §3 partials, and the `gallery` fixture page (tests only — no
  product route serves it).
- `Branding` + the closed 9-key `ui.branding.*` set registered with `libs/tenantconfig`
  (`RegisterBranding` / `BrandingFrom`), and `RenderStyle`'s D19 `:root` → hex-then-oklch →
  `[data-theme="dark"]` emission.
- `AssetURL` / `StaticHandler` / `MountPath` — content-hashed static assets under `/assets`.
- `SecurityHeaders` — the D13/Q3-B CSP + per-response nonce, `nosniff`, `no-referrer`,
  `no-store`.
- **Non-goals**: no router (mount from `cmd/asmita`), no business logic, no HTML sanitiser
  (the `custom_css` emission-time sanitizer is an M5.1 obligation), no i18n beyond the identity
  `t` function.

## Contracts

- **Exposes**: `Page`, `NavState`, `Render`, `Branding`, `Mode`, `StyleOpts`, `RenderStyle`,
  `RegisterBranding`, `BrandingFrom`, `DefaultBranding`, the nine `Key*` constants,
  `AssetURL`, `StaticHandler`, `MountPath`, `SecurityHeaders`, `NewNonce`, `NonceFromContext`,
  the 46 component structs, the page-data structs (`LoginPage`, `ConsentPage`, `Field`,
  `Button`, `Link`, `FormSummary`, `FieldError`, `Scope`, `ConsentScopes`, and since `032d` S3
  `MFAChallengePage` (A4/A9b — incl. the hidden `AuthRequestID`/`Mode` inputs §5.12),
  `EnrolTOTPPage` (A9a) and `BackupCodesPage` (A10 — codes/issued/ack gate)) and
  `RenderPartial` (`032c` S2), and the sentinel errors
  (`ErrNonceRequired`, `ErrUndefinedPage`, `ErrDuplicateDefine`).
- **Consumes**: `libs/tenantconfig` only (`go.work`), plus stdlib. **`libs/ui` must not import
  chi or any router library** (D4) — `StaticHandler` is router-agnostic (`path.Base`), proven on
  both `http.ServeMux` and the gateway's chi router (`TestLibsUIImportBoundary`).

## Dependencies

None beyond `github.com/VinodAtwal/Asmita/libs/tenantconfig`. Runtime Go deps: **zero** (D6).
Tests: stdlib only — `chi` is *not* imported here (the chi half of U18 lives in `cmd/asmita`).

## Vendored JavaScript (020c Q1 — "pin the vendored file + SHA")

Two files are downloaded from the upstream htmx 4.0.0 release and committed under `static/`.
They are same-origin, served behind a content-hashed URL with `nosniff`; there is **no SRI at
runtime** — the SHA-256 below is the update-review artifact. Upgrade = re-download from the
same URL, update this table, re-run the `M2` smoke.

| File | Source URL | Version | SHA-256 | Downloaded |
| --- | --- | --- | --- | --- |
| `static/htmx-4.0.0.min.js` | `https://cdn.jsdelivr.net/npm/htmx.org@4.0.0/dist/htmx.min.js` | 4.0.0 (npm dist-tag `next`; the only 4.x release) | `e484d9171a9db30a39c8f16e3d709d4137f3211c659f8e6125816635033d593f` | 2026-10-24 |
| `static/hx-csp-4.0.0.js` | `https://cdn.jsdelivr.net/npm/htmx.org@4.0.0/dist/ext/hx-csp.js` | 4.0.0 | `e470f4809abfa8baad3e0591ecdddd46f266dbeed0a7c0392e3d7501134624e7` | 2026-10-24 |

Verify: `shasum -a 256 static/*.js`.

The `hx-csp` extension is what lets `hx-*` attributes run under a nonce-only CSP (it whitelists
the `htmx` Trusted Type policy). It requires `meta name="htmx-config"` with
`extensions:"hx-csp",safeEval:true` — emitted by every shell's `head`, and deliberately **not**
tightened (`safeEval:false` would be an `020c` Q1 change, not an S1b one).

## Key invariants & gotchas

- `ParseFS` silently last-wins on a duplicate `{{define}}` across files. `checkDefines` parses
  each file individually and panics with `ErrDuplicateDefine` + the file list (D3).
- `Page.Nonce` empty ⇒ `Render` returns `ErrNonceRequired` and writes **zero** bytes.
- Shells must use `{{template "content" .}}`, never `{{block "content" .}}`.
- Shells never read `Page.Data` (E16): the nav tables and header menus are hardcoded markup.
- `@layer reset, tokens;` is the **first statement** of `base.css`; components.css carries no
  hard-coded colour, only `var(--…)` (U9).
- `ui.js` is Trusted-Types-safe: no `innerHTML`, no `eval`, no `new Function`, no
  `document.write`, no string timers (U24).
- **`Render`'s third argument is the `{{define}}` name, not the file name** (`032c` D1/R1):
  `Render(w, shell, "login", …)` resolves `base.Lookup("login")`, which finds
  `{{define "login"}}` in `templates/pages/login.html`. A `.html` suffix returns
  `ErrUndefinedPage` and the calling page 500s — never pass the file name.
- **`RenderPartial(name, data)` composes one `a-*` partial into a `template.HTML` field**
  (`032c` D23): pages build `Field.Body` (and only `Field.Body`) this way. It never panics on
  an unknown name (error return), and it is the only sanctioned way to fill `Body` — hand-rolled
  control markup in a page template is not allowed.
- **The `a-form` and `a-identity` classes are real (`032c` amendments A5/A6)**: `a-form` is the
  flex-column layout wrapper every auth form uses (`.a-field`/`.a-input-wrap` space only their
  own children); `a-identity` is the quiet "signed in as … [Not you?]" line, which wraps at
  320px rather than overflowing (WCAG 1.4.10). `U53` fails if a page template names a class no
  rule defines.
- **Error lives on the *control*, not on `a-field`** (`032c` §5.8): passing an error to both
  `a-field` and its control body emits duplicate `id="{ID}-error"` element ids.
- **`QR.Src` is `template.URL`, not `string`** (`032d` S3): html/template's attribute URL
  filter rewrites a `data:` URI carried as a plain string to `#ZgotmplZ`, so `a-qr`'s `Src`
  field carries `template.URL` — the one sanctioned exception to "no hand-rolled HTML" (the
  value is a base64 PNG `go-qrcode` generates, never request input).

## Where things live

| Piece | File |
| --- | --- |
| `Page`/`Render`/`checkDefines` | `template.go` |
| 46 partial input structs | `components.go` |
| page-data structs (`LoginPage`/`ConsentPage`/…) + `RenderPartial` (`032c`) | `pages.go`, `partial.go` |
| auth page templates (login A1/A2, consent A5 — `032c` D1) | `templates/pages/{login,consent}.html` |
| MFA page templates (A4/A9b challenge, A9a enrol, A10 backup codes — `032d` §5.12) | `templates/pages/{mfa-challenge,enrol-totp,backup-codes}.html` |
| branding + 9 keys + validators | `branding.go` |
| `RenderStyle` / D19 order | `style.go` |
| CSP + nonce | `securityheaders.go` |
| hashed assets + `StaticHandler` | `assets.go` |
| OKLCH maths | `internal/oklch/` |
| shells / components / pages | `templates/{shell,components,pages}/` |
| tokens + component CSS + JS | `static/` |
