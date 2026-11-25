# 032c — Sign-in step machine (M2.4 / M2.5 slice **S2**)

> **Part:** 3 — AuthN engines (M2) · **Tasks:** M2.5 `[~]` (and M2.4's A4 step, later)
> **Slice:** **S2** of umbrella [`032`](032-authn-flows-rework.md) — *after* `032a` (S1a, `[x]`) and
> `032b` (S1b, `[x]`); *before* `032d` (S3) and `032e` (S4).
> **Status**: `APPROVED` — **by the user in chat, 2026-10-28** (§8 approval record). Before that:
> Q1–Q6 all answered at their recommended options · independent `design-critic` round 2 → REWORK
> (C1–C19) → all applied (§10.3) · confirmation pass → APPROVED WITH CHANGES (N1–N9) → all applied
> (§10.4).
> **Owner module:** `modules/authn` (page templates + their data types in `libs/ui` per `020` §0c)
> **Research cited:** [`2026-10-22-technical-authn-credential-mfa-seams.md`](../../research/2026-10-22-technical-authn-credential-mfa-seams.md)
> §3 (**R3.1–R3.5**) + §1 (**R1.1–R1.4**) + §5 (**OQ1**) · umbrella `032` §3 shared decisions
> **D-S1–D-S6** · `016` **§7.6a** (interaction ownership) · `021a` **§A1/§A2/§A5** · `019` §5.1 ·
> `spec.md` §5.1 **A-signin / A-consent**
> **HTML companion**: `032c-signin.html` (same directory, same base name; the Markdown file is the
> source of truth)

---

## 0. Why we're building this (preamble — required)

### 0.1 Problem statement

The sign-in path does not work. Three concrete defects, all verified in the tree:

1. **`/login` is unreachable in production posture.** `modules/authn/internal/mount/mount.go:76`
   gates the login branch on `d.Login != nil && path == LoginPath(slug)`. `d.Login` is only set when
   `cfg.LoginStub` (`AUTHN_LOGIN_STUB=1`) is on — `authn.go:137-151`. With the stub absent (the
   only posture `016` §7.9b permits in production) the branch never matches, the request falls
   through to the OIDC engine, and the browser gets a 404 instead of a login page. A conformance
   suite run with the stub on happens to work because the inner `if d.Flows != nil` prefers Flows —
   so the gate is *vestigial*, not protective: it can only ever make things worse.
2. **The login handler authenticates a fixed impostor.** `flows/handler.go:101-131` renders a
   hand-rolled template and `loginSubmit` ends at `// TODO: integrate with real credential
   validation` — it calls `SetAuthRequestAuthorized` with `SeedSubject`. There is no password check,
   no identifier→user lookup, no rate limit, no redirect discipline. `handleConsent` returns
   `501 not_implemented`.
3. **Nothing renders an approved page.** `032b` built `libs/ui` (tokens, 46 `a-*` partials, five
   shells, `SecurityHeaders`) but `libs/ui` ships only the gallery; there is no `login.html`, no
   `consent.html`, and `ui.SecurityHeaders` is **mounted nowhere** — `032b` D14 explicitly defers
   the wrap to this slice ("the wrap is a one-line addition when `/login` becomes a real HTML
   route").

### 0.2 Value

This slice turns M2.5 from a stub into the front door:

- **A real OIDC login round-trip.** `/authorize` → A1 (identifier) → A2 (password) → A5 (consent) →
  `/authorize/callback` → code → token, against a directory-owned credential (`032a` seam). That is
  the first executable step of the Part 3 proof gate ("OIDC login round-trip …; registration collects
  attributes per schema").
- **A step machine the next slices can extend.** `032d` (MFA) inserts `mfa` between `credential` and
  `consent`; `032e` (registration / self-service) reuses the same page, shell, PRG and
  destination rules. Without a server-side `step` column, every later slice re-invents state.
- **The two hard security properties of a login form.** Deny-closed completion (nothing authorizes
  until every required step has been passed and stored), and a single validated destination (the
  client's registered `redirect_uri`, never an echoed `next=` — umbrella **D-S3**).
- **`prompt` handling becomes real.** `spec.md` §5.1 **A-consent** is a MUST: "*Consent renders as our
  custom branded page per A5; `prompt=consent`/`none` handled*". Today `prompt=none` falls through
  the library straight into our login page, which violates OIDC Core §17.12.1 (no interaction is
  allowed).

### 0.3 Criticality & priority

**Criticality: high, on the product's main path.** Blast radius if absent or wrong: the OP either
refuses every real login (404 at the front door) or authenticates a seeded impostor; a wrong step
machine or a redirect to an unvalidated destination is a credential-phishing / open-redirect class
defect; a consent screen that does not name the requesting application defeats the purpose of
consent. Everything downstream of M2.5 (M2.7 audit of *real* events, M2.8, Part 4) inherits
whichever of these is shipped.

**Priority: second of four slices, blocked and blocking.** Restating the row:

| | Task | Depends | Done when |
| --- | --- | --- | --- |
| **S2** | sign-in step machine A1→A2→(A4)→A5, `/login` mount-gate fix, real credential verification, PRG, stored destination | `032a` `[x]`, `032b` `[x]` | unblocks `032d`/`032e`; A-signin + A-consent of `spec.md` §5.1 demonstrable |
| **M2.5** (parent) | Registration / login / account flows incl. attribute collection | UX.6 `[x]`, 1.3 `[x]`, 2.2 `[x]` | flows collect profile attributes per schema; validation rejections are server-side and safe |

This slice delivers the **sign-in half** of M2.5 (`A-signin` + `A-consent`); `A-attr` (attribute
collection) is `032e`, `A-mfa` is `032d`.

### 0.4 Priority & scope check (product vs infra — AGENTS.md)

| Item | Class | Required by this part's proof gate? | Decision |
| --- | --- | --- | --- |
| Step machine + A1/A2/A5 + mount fix + real verification | **product** | yes — `spec.md` §A-signin/A-consent | **now** |
| `prompt=none`/`prompt=consent` handling | **product** | yes — `spec.md` §A-consent MUST | **now** |
| `libs/ui` `SecurityHeaders` wrap | **infra/hardening** | not required by *Done when*… | **slim + now anyway**: `032b` D14 makes it S2's explicit obligation, and it is one line at the same place the new HTML route is mounted. Deferring would ship the first real HTML route without the CSP that `020c` S6 requires. |
| Rate limiting of password attempts | **product** | not in *Done when*, but a login form that does not throttle is a defect **now** (research `OQ1`) | **slim** — one in-process fixed-window counter, no policy keys (§8 Q2 = A) |
| Lockout / `authn.login.*` tenant policy keys | infra/policy | no | **defer** — umbrella `032` §4 already excludes them from this umbrella |
| Backup/DR, dashboards, CI wiring | infra/ops | no | **defer** (M6) |

---

## 1. Scope

### 1.1 In scope (S2)

| # | Item |
| --- | --- |
| 1 | **Mount-gate fix** (`mount.go:76`): `/login` dispatches to Flows whenever Flows is mounted; the stub becomes a fallback only. Behaviour-preserving today, fixes production posture. |
| 2 | **Step state** on `authn.auth_requests` — migration `000009` (`step`, `identifier`, `method`, `attempts`, `last_error_code`, `aal`) + the `authn.clients.display_name` column A5 needs. |
| 3 | **`opstorage` sign-in API** — `SignInState` / `UpdateSignIn` / `SetSignInProof` / `DenyAuthRequest` + `ErrAuthRequestNotFound`; `SetAuthRequestAuthorized` gains `step='done'` + identifier clear; `CreateAuthRequest` gains the `prompt=none` / combined-prompt pre-store validation. |
| 4 | **`flows` handlers** — `GET/POST /login` (A1 + A2) and `GET/POST /consent` (A5) with PRG, Origin-based CSRF defence, per-tenant+identifier rate limit, deny-closed completion. |
| 5 | **`libs/ui` pages** — `templates/pages/login.html` + `templates/pages/consent.html` and their typed data (`LoginPage`, `ConsentPage`), rendered through `shell-auth`. |
| 6 | **`SecurityHeaders` wrap** of the flows handler (`032b` D14 obligation). |
| 7 | **`session.GrantCovers`** — the consent-memory read (no new grant write: `linkGrant` at token issuance already upserts). |
| 8 | **Cross-module wiring** — `directory`'s `CredentialVerifier` (`032a`) reaches `flows`; `authn → libs/ui` module edge. |
| 9 | **`internal/ratelimit`** extracted from `internal/saml` and shared by both. |
| 10 | **`handleAccount`'s `?next=` echo removed** (D-S3 compliance — see D22). |

### 1.2 Out of scope (with owner)

| Item | Why out | Owner |
| --- | --- | --- |
| A4 MFA render + real TOTP/backup codes; corrected `000004` | separate slice, own migration & policy keys | `032d` (S3) |
| Registration A6/A7, self-service A11–A16, account center B1–B10, attribute collection | separate slice | `032e` (S4) |
| A1/A2 alternates: SSO buttons, passkey primer, "Create an account", "Forgot password?" *as a working flow* | their targets do not exist yet — rendering them now is a dead end (§8 Q3 = A) | `032d` (passkey), `032e` (register/recover) |
| Real `mfa.*` / `authn.login.*` tenant-config policy keys; lockout | umbrella `032` §4 | `032d` |
| Home-realm / federated short-circuit on A1 | needs IdP registration lookup; A1 must stay uniform | `032e` / future federation slice |
| `acr_values` enforcement (`acr_not_satisfied`) and `prompt=login`/`max_age` *session* evaluation | there is no first-party browser session yet, so there is nothing to re-evaluate; MFA policy does not exist to satisfy an ACR | `032d` (MFA policy) |
| Session cookie / SSO at `/authorize` (skip login when already signed in) | no first-party cookie exists; `023a` sessions are per-authorization rows | future session-bootstrap slice |
| New audit taxonomy for login events | **M2.7 owns "Session & authentication audit events"** — inventing names here would collide | M2.7 |
| `libs/ui` error page (A15 / UX.5) | `025` owns the error family | M5.1 |
| Migration of `flows/templates/{register,error}.html` to `libs/ui` | their pages are 501 / out of slice | `032e` |

### 1.3 Constraints inherited (cited, not re-litigated)

| # | Constraint | Source |
| --- | --- | --- |
| C1 | Directory owns credentials + identifiers; uniform credential outcome, equalization inside the directory | `032` **D-S1/D-S2** |
| C2 | **Step state is server-side on `authn.auth_requests`** (additive columns), never a cookie; the destination is the stored `redirect_uri`, never `next=` | `032` **D-S3**, research **R3.1/R3.2** |
| C3 | Every policy decision reads `tenantconfig.Effective` | `032` **D-S4** |
| C4 | Research is the cited authority | `032` **D-S6** |
| C5 | The library owns authorize/token/userinfo; *all* interaction — including consent — is ours, inserted between `CreateAuthRequest` and `SetAuthRequestAuthorized` | `016` **§7.6a** |
| C6 | Pre-store validation (client, redirect URI, scopes, and therefore `prompt`) happens **inside `CreateAuthRequest`**, not on the dead `AuthorizeValidator` seam | `016` **§7.6a** (critic F2/N2) |
| C7 | One owner per data store: `authn.auth_requests` is `opstorage`'s — `flows` may only touch it through narrow methods | STRUCTURE rule 2 |
| C8 | No module imports another module's `internal/`; integration = consumer-defined contract interfaces | STRUCTURE rules 1/5 |
| C9 | Page templates live in `libs/ui/templates/pages/`, one `{{define}}` per route; component vocabulary comes from `020b` — no hand-rolled markup, no page-scoped stylesheet | `020` **§0c**, `020c` **S3** (asset hashing — CSS ships as a hashed `<link>`, so a page carries no `<style>` of its own) |
| C10 | `Render` fails closed on an empty nonce; `SecurityHeaders` supplies it | `032b` D1/E1 |
| C11 | Every SQL statement idempotent (`IF NOT EXISTS` / drop-then-create) | STRUCTURE rule 8 |
| C12 | DB write + outbox + audit in one tx; audit append-only | STRUCTURE rule 3 |
| C13 | No new external dependency; small-libs, stdlib-first | STRUCTURE §5 / rule 6 |
| C14 | Wireframe contract for A1/A2/A5 (slots, states, accessibility, NIST/ASVS constraints) | `021a` |

### 1.4 Seams, defaults & contract check (AGENTS §0b)

| Seam / extension point | Kind | Default | Swappable? |
| --- | --- | --- | --- |
| `flows.CredentialVerifier` | **consumer-defined DI seam** (STRUCTURE rule 5) | `directory.NewCredentialVerifier(tenantPool)` wired in `cmd/asmita`; `nil` ⇒ deny-closed 500 | **Sealed** — the *extension* point for other KDFs / hashers is inside the directory (`spi.DefaultHasher`), not here. One plausible consumer exists. |
| `flows.SignInStore` | DI seam | `opstorage.Storage` | **Sealed** — it exists so `flows` never writes `authn.*` directly (C7). There is exactly one table owner. |
| `flows.GrantReader` | DI seam | `session.Store.GrantCovers`; `nil` ⇒ always ask | **Sealed** — one implementer, one question ("is this consent remembered?"). |
| `libs/ui` page + component set | **sealed structural contract** (`020b` rule 10) | `login.html` / `consent.html` + the 46 `a-*` partials | Not registered at runtime — a mutable registry here would defeat `checkDefines`. `020b`'s own component inventory is the versioned contract. |
| `issuer.PathPrefix` / path-prefix ctx value | not a seam — a derived value | path mode `"/t/{slug}"`, subdomain mode `""` | n/a |

**Contract check:** no event subject or envelope changes, no OpenAPI change, no new DB owner, no
cross-schema read (the `SignInState` query joins `authn.clients`, which is **same-schema, same
owner** — `opstorage`/`authn`, not another module's tables). No new external dependency (C13): the
only new module edge is `modules/authn → libs/ui`, a workspace lib already in `go.work`.

**Rule 10 note:** nothing here is a "plausible second implementer today" — but every seam is a plain
Go interface, so nothing is *hard-coded* either (rule 5's "core never hard-codes a seam").

### 1.5 `020b` amendments landed by this design (R6 / D33)

Recorded here (the precedent is `025` §8 for A1/A4 and `022` §9.2 for F4 — the consuming wireframe
doc owns the id, the owner doc gets the inventory row) and applied to `020b` §3 + `libs/ui` in the
**same change**:

| Amendment | Doc / section | What it adds | Applied to |
| --- | --- | --- | --- |
| **A5** | `020b` §3.2 Forms | `a-form` — the form's layout wrapper (`display:flex; flex-direction:column; gap`) | `libs/ui/static/components.css` + `020b` §3.2 inventory row |
| **A6** | `020b` §3.3 Display & data | `a-identity` — the quiet "signed in as … <link>" line (secondary text, inline link gap, wraps at 320px) | `libs/ui/static/components.css` + `020b` §3.3 inventory row |

Both exist only because the new `login.html` / `consent.html` name them; without A5 the auth form
stack has no vertical spacing at all (D33). Verbatim CSS: §13.

---

## 2. Options considered (alternatives with trade-offs — required)

### D1 — Where the login/consent pages and their data types live

`020` §0c prescribes `libs/ui/templates/pages/*.html` ("one `{{define}}d` page per route") and
`libs/ui/template.go:19` pins `Page.Data any // page-specific typed struct`. The templates must
therefore live in `libs/ui`; the open question is where the **Go struct** that feeds them goes.

| | Option | Trade-off |
| --- | --- | --- |
| **A** ✅ | **Template *and* data type in `libs/ui`** (`pages/login.html`, `pages/consent.html`, `libs/ui/pages.go` with `LoginPage`/`ConsentPage`) | Template field access is compile-checked against its own type, `libs/ui` can render it in tests the way it renders the gallery, and `flows` constructs `ui.LoginPage` — checked from both ends. Cost: presentation structs for auth pages live in a shared lib, which is exactly what `020` §0c already decided for the templates. |
| B | Template in `libs/ui`, struct in `flows` | `Page.Data any` makes it compile, but a renamed field breaks only at runtime, and `libs/ui` cannot test-render its own page. A typo-magnet. |
| C | Both in `flows` (as `templates/login.html` is today) | Violates `020` §0c and splits the page set across two roots; `checkDefines` never sees the page. |
| D | `flows` registers an extra template FS into `libs/ui` | Needs mutable package state after `init()` — `checkDefines` runs once over the embed FS (`032b` D3), so duplicate defines would go undetected. Rejected outright. |

**Decision: A.**

### D2 — Where step state lives

| | Option | Trade-off |
| --- | --- | --- |
| **A** ✅ | **Additive columns on `authn.auth_requests`** (`step`, `identifier`, `method`, `attempts`, `last_error_code`, `aal`) | One row = one pending authorization; expiry, tenant RLS, `ON DELETE CASCADE` from `authn.auth_codes` and the purge job all come for free; a single SELECT feeds the whole page. Cost: `opstorage`'s table grows six defaulted columns. This is umbrella **D-S3** and research **R3.1** verbatim. |
| B | A new `authn.auth_steps` table keyed by request id | A join on every render, a second thing to purge, a second FK to keep tenant-inclusive (ADR 002), no benefit. |
| C | A signed cookie / `httprouter` session carrying the step | Client-controlled state on an authorization flow — rejected by D-S3 and research R3.1. |
| D | In-process map keyed by request id | Loses state on restart/redeploy mid-login; multiple replicas desync. |

**Decision: A.**

### D3 — How the browser posts the form back (the public-path problem)

`mount` **strips** the tenant prefix for the `isFlowsPath` branch (`/t/acme/consent` → `/consent`)
but **does not strip** the login branch. A self-posting form needs the *browser-facing* path
(`/t/acme/login?authRequestID=…` in path mode, `/login?…` in subdomain mode), and A2 must redirect to
the sibling route `/consent` under the same prefix.

| | Option | Trade-off |
| --- | --- | --- |
| **A** ✅ | **`issuer` carries the public path prefix on the request context.** `Resolver.PathPrefix(slug)` (`"/t/"+slug` in path mode, `""` in subdomain) + `issuer.WithPathPrefix`/`PathPrefixFromContext`, set in `mount.Handler` beside the existing `WithTenant`. `flows` builds every URL as `prefix + route + "?" + query`. | Explicit, one place, correct in both issuer modes, works whether or not mount stripped, and `032e`'s register/recover pages get it for free. `flows` already imports `issuer`, so no new package. Cost: one context key. |
| B | Stop stripping for `/consent` too and use `r.URL.RequestURI()` | Fixes the *current* page's action but not the A2→`/consent` redirect (which needs the prefix anyway), and leaves two dispatch branches with different stripping rules — the exact inconsistency that produced this bug. |
| C | Relative redirect (`Location: consent?…`) | Resolves correctly today against `/t/acme/login`, but depends on RFC 3986 merge rules over an opaque path — unreadable and fragile. Rejected. |
| D | Derive the prefix by `strings.TrimSuffix(LoginPath(slug), "/login")` | Works, but encodes the relationship between two strings instead of naming it. |

**Decision: A** (with `LoginPath(slug)` rewritten as `PathPrefix(slug) + "/login"` so there is one
source of truth).

### D4 — `/login` mount gate

| | Option | Trade-off |
| --- | --- | --- |
| **A** ✅ | **Dispatch `/login` to `Flows` whenever `d.Flows != nil`; fall back to `d.Login` only when Flows is nil.** | Behaviour-preserving *today* (the inner check already prefers Flows, so the stub path already goes to Flows), fixes production posture, keeps `AUTHN_LOGIN_STUB` and `016`'s config surface untouched. |
| B | Flip precedence: the stub wins when `AUTHN_LOGIN_STUB=1` | Changes today's behaviour (conformance would move off Flows onto the stub) — a regression for no gain. |
| C | Delete `d.Login` + `cfg.LoginStub` entirely | Breaking config change to a documented env var; the stub is still useful as the `d.Flows == nil` fallback in tests. Out of slice. |

**Decision: A**, and record in `016` §7.6/§7.9b (`AUTHN_LOGIN_STUB`) that the stub is now reachable only when `Flows` is nil
(§13).

### D5 — Redirect discipline (PRG)

| | Option | Trade-off |
| --- | --- | ---|
| **A** ✅ | **303 See Other after every POST outcome that leaves row state to re-read** — success *and* validated failure. Failures persist `last_error_code` (+`attempts`, `identifier`) first, so the subsequent GET renders the message from the row. **Transport and terminal errors answer directly** — 400 (bad `action`), 403 (origin), 429 (limiter, nothing written), 500 (render/DB) — because there is no row state to re-read (corrected 2026-10-28, C6). | Refresh never re-submits the password; the error state is server-side (it survives a restart); `UpdateSignIn`'s partial patch already models it. |
| B | 303 on success, render 200 on failure | Refresh re-POSTs the password. Half a discipline. |
| C | No PRG (POST renders) | Refresh-warning dialogs on a login form. Rejected. |

**Decision: A.**

### D6 — How the form defends itself (CSRF / login-CSRF)

| | Option | Trade-off |
| --- | --- | --- |
| **A** ✅ | **Strict same-origin check on every POST**: the `Origin` header must **parse** and its **host (incl. port)** must equal `r.Host`; if `Origin` is absent, fall back to `Referer` (parsed the same way); if both are absent, or either fails to parse → **403**. | No token, no row state, no dependency, and it closes login-CSRF (an attacker's page cannot make the victim's browser post the attacker's password). Browsers send `Origin` on all POSTs, so nothing legitimate breaks; automated tests set the header (enumerated U8–U10d). |
| A1 ✅ sub-choice | **Compare host[:port] only, do not compare scheme** (§5.7) | TLS is usually terminated in front of the app, so `r.TLS` does not reliably say what the browser saw; a cross-site POST is identified by a **different host**, and a same-host scheme downgrade is not a CSRF vector (HSTS — M6.4 — covers it). |
| A2 sub-choice (rejected) | Compare scheme **and** host | Stricter on paper, but behind a TLS-terminating proxy `http` vs `https` is a deployment artefact, not an attack — it would 403 every legitimate POST in that topology (the exact defect C1 found in the original sketch). |
| B | A per-request CSRF token stored on the auth-request row, compared constant-time | Real token, but adds a column, a render field and a compare path for defence the origin check already gives; the library and the wireframe assume plain `<form>` POST. |
| C | SameSite cookies | There is no session cookie yet — nothing to be same-site *about*. |

**Decision: A** with sub-choice **A1** (RFC 9700 §2.1 origin-based protection for the
pre-authentication form). **Corrected 2026-10-28 (C1):** the original sketch compared the full
`Origin` value (`https://app.test`) against `hostOnly(r.Host)` (`app.test`) with `EqualFold` —
always false, so it would have 403'd **every** legitimate login POST. The spec in §5.7 now parses
the header and compares host[:port].

### D7 — Whether A2 shows the identifier (research **R3.5** vs approved `021a` §A2)

`021a` §A2 draws the submitted identifier as static text with a "Not you?" affordance, and §A5 draws
"Signed in as alice@acme.example". Research **R3.5** recommends storing only a *hash*. A hash cannot
render either line, and `A5`'s `[Switch]` affordance needs the value too.

| | Option | Trade-off |
| --- | --- | --- |
| A | Follow R3.5 literally: never persist it, drop the identifier line from A2 and A5 | Meets research, deviates from an **approved** wireframe on two pages; `[Switch]` loses its label. |
| **B** ✅ | **Persist the submitted identifier in `authn.auth_requests.identifier` (a nullable, tenant-RLS'd, transient column), NULL it in the same tx as `SetAuthRequestAuthorized`, and delete the row on deny / expiry.** | Server-side, tenant-scoped, bounded by the auth-request lifetime, never selected by any other query, never logged, never returned in an error (V5 requires the error copy to be constant — test U34). Makes `021a` §A2/§A5 true. Amend research R3.5 accordingly. |
| C | Carry it in a short-lived flash cookie | Plaintext identifier persisted *on the client* and sent on every request until deleted — strictly worse than the DB. Rejected. |

**Decision: B — §8 Q1 answered 2026-10-28 → B (chosen).** This is also what makes §A5's consent header renderable without a
directory read.

### D8 — Consent policy (when A5 renders)

| | Option | Trade-off |
| --- | --- | --- |
| **A** ✅ | **Conditional:** render A5 when `prompt` contains `consent` **or** no unrevoked `authn.grants` row for `(tenant, subject, client)` covers every requested scope. A read error → render A5 (asking is the safe direction). | Standard OAuth behaviour; one new read (`GrantCovers`); no new write — `linkGrant` in `token.go` already upserts the grant at token issuance with the same scopes, so a remembered consent appears on the *next* login. |
| B | Render A5 on every login | No reader needed, but re-asks for every sign-in — hostile UX and unlike every OP the conformance suite compares against. |
| C | Never render A5; authorize right after A2 | Directly contradicts `spec.md` §A-consent (MUST) and leaves `prompt=consent` unhandled. Rejected. |
| D | Write the grant at A5-approve time | The session id does not exist until `SetAuthRequestAuthorized` runs, so the grant row would carry a NULL `session_id` that the token-issuance upsert must then repair — a second writer for no gain. |

**Decision: A.**

### D9 — Rate limiting (research **OQ1**)

| | Option | Trade-off |
| --- | --- | --- |
| **A** ✅ | **Keep `032a`'s timing equalization in the directory, add one in-process fixed-window limiter in `flows`**: key = `sha256(tenant ‖ lower(trim(identifier)))` (16 bytes — no PII retained in the table), 10 attempts / 5 minutes, `429` + `Retry-After`. No policy keys. | Closes credential-stuffing against one identifier with a dependency-free counter already written for SAML (moved to `internal/ratelimit`, byte-for-byte). `OQ1`'s policy-key question stays open because there is no admin surface to configure it yet. |
| B | Same + `authn.login.*` tenant-config keys (limit, window, lockout) | Registry + validator + default + a place to set it — three new cross-cutting keys with no consumer until M5.1. Scope creep for a *Done when* that never mentions throttling. |
| C | Distributed / DB-backed limiter | No broker, one process today, and the counter would need its own table + cleanup. Rejected (YAGNI). |

**Decision: A — §8 Q2 answered 2026-10-28 → A (chosen).**

### D10 — Audit scope

| | Option | Trade-off |
| --- | --- | --- |
| A | Record **no** new audit action in S2; M2.7 owns the whole `authn.login.*` taxonomy | Clean single-owner taxonomy, but the consent-deny path deletes an authorization row with no trace. |
| **B** ✅ | **Record exactly one action, `authn.consent.denied`, in the same tx as the deny delete**; leave every other login event to M2.7 | One `recordAudit` call on an already-destructive, terminal operation; M2.7 can extend or rename the family when it lands. Step transitions (transient, non-PII, auto-expiring) stay unaudited. |

**Decision: B.**

### D11 — Where `SecurityHeaders` wraps (`032b` D14)

| | Option | Trade-off |
| --- | --- | --- |
| **A** ✅ | **Wrap `flowsHandler` once in `authn.go`**: `flowsHandler = ui.SecurityHeaders(flows.Handler(…))` | Covers every HTML route authn serves (`/login`, `/consent`, `/account`, `/saml/*`) including `032e`'s future pages, in the one line `032b` anticipated. JSON/redirect responses are unaffected by CSP. |
| B | Wrap in `cmd/asmita` at route registration | The composition root would have to know which authn routes serve HTML. |
| C | Gateway-level middleware for all HTML | Right long-term answer, but the gateway does not know which responses are HTML and `032b` scoped this to authn. |

**Decision: A.**

### D12 — Where A5 gets the application's name

`authn.clients` has **no** display-name column (verified in `000001_authn_op.up.sql:10-31`), yet
`021a` §A5 makes "*stored-registration client name ONLY*" load-bearing: a consent screen that cannot
name the app is a consent-phishing aid.

| | Option | Trade-off |
| --- | --- | --- |
| **A** ✅ | **Add `authn.clients.display_name text NOT NULL DEFAULT ''` in `000009`**, extend `SeedClient` with `DisplayName`, seed it; A5 renders `"{display_name} wants access"` when set, otherwise the generic `"{client_id} wants access"`… see B. | Two columns of SQL, one struct field, one seed line; gives M5.1's client management a field to write later. |
| B | Generic copy only ("An application wants access to your account") | No schema change, but the user cannot tell *which* app — the whole point of consent. |
| C | Render the raw `client_id` | Client ids (`asmita-basic`) are machine identifiers; leaking registration internals on a trust surface. |

**Decision: A**, with a **fallback**: `display_name` empty ⇒ generic sentence
("An application wants access to your account") + the scope list — never the raw `client_id`. `logo_uri`
is **not** added (no upload path exists until M5.1 ⇒ speculative; `021a` already says "if available").

### D13 — Scope descriptions on A5

| | Option | Trade-off |
| --- | --- | --- |
| **A** ✅ | A **static `scopeCopy` map inside `flows`** for `openid` / `profile` / `email` / `offline_access`; an unknown scope renders with its raw name and no description — **never dropped** | The four standard scopes are protocol constants, not tenant data; no registry, no config, no I18n seam (`019` §0 rule 10 defers i18n). |
| B | Tenant-configurable scope copy | Policy keys with no admin surface until M5.1 (same argument as D9-B). |
| C | Ask the engine (`op.Storage`) for scope descriptions | The library has no such notion; we would be inventing an interface for four constants. |

**Decision: A.**

### D14 — Auth-shell cross-links ("Forgot your password?" / "Back to sign-in")

`shell-auth.html` renders both links unconditionally modulo `Nav.Current`, and `/recover` still
returns `501 not_implemented` — the first consumer of the shell would otherwise ship a dead link.

| | Option | Trade-off |
| --- | --- |
| A | Amend `shell-auth.html` / `Page` so the link is opt-in | `020c`'s `Page` struct is explicitly "pinned"; amending an approved shell to fix a defect `032e` will erase anyway. |
| **B** ✅ | **Keep the link; make `handleRecover` answer with the existing `flows` error page** (`error=recovery_unavailable`, "Password recovery is not available yet — contact your administrator.", HTTP 501) instead of a JSON `501` | Two lines, no design amendment, and no dead end **once `error.html` carries the exit line** (§8 Q6 = A); `032e` replaces it with the real A11 page. **Correction (R5):** the original rationale for B claimed "the footer already says Contact your administrator" — **false for this template**, which is a bare `<html>` with no footer, no stylesheet and no links at all. The real reason B holds is the exit line now specified in §5.7, not a footer that does not exist. |
| C | Ship the link to a JSON 501 | A dead end on the first screen of the product. Rejected. |

**Decision: B** — and, per §8 Q6 = A (2026-10-28), `error.html` gains the `Back to sign in` exit
line, which is what actually makes B non-dead.

### D15 — Terminal error rendering (404 unknown/expired request, 403 bad Origin, 429)

| | Option | Trade-off |
| --- | --- | --- |
| **A** ✅ | Reuse the existing `flows` `templates/error.html` through `h.tmpl`, **with the §8 Q6 = A exit line** and the buffered render + explicit statuses (R11/R9) | Already the contract for `handleError`; gets CSP from the D11 wrap; no new page to design; no user is ever stranded. **Recorded deviation:** the APPROVED `025b` D2/D3/D4 family (full-page `a-inline-error` in the host shell; `429` as an in-flow panel above a submit-disabled form) is **not** rendered here — that debt is owned by **M5.1** (§7 risk 7). |
| B | Build `libs/ui/templates/pages/error.html` now (full `025b` conformance) | Correct end state, but it means designing a page `025` has not yet been reconciled against, and it costs ~½ day two milestones ahead of the schedule UX.5 set — the scope check's "not in the initial slot by inertia" rule. Deferred to M5.1 with risk 7. |

**Decision: A** (§8 Q6 = A, 2026-10-28).

### D16–D22 — Options for the round-1 design decisions (condensed)

Full option blocks exist for D1–D15, D23 and D33. **D16–D22 were introduced by round-1
corrections and their alternatives lived only inside §9's dispositions** — the same §2 gap R12
records (the first pass counted D24–D32 only; a second sweep caught D16–D22 too). Condensed here so
every normative row in §3 still shows what was weighed and rejected:

| # | Alternatives considered | Chosen | Why (source) |
| --- | --- | --- | --- |
| D16 | (i) `flows` issues SQL against `authn.*` · (ii) **a narrow `opstorage` seam** (`SignInState`, `UpdateSignIn`, `SetSignInProof`, `DenyAuthRequest`) plus the pre-existing `SetAuthRequestAuthorized` · (iii) read through `directory/contract` | **(ii)** | STRUCTURE rule 2 — one owner per store; `authn.auth_requests`/`clients` belong to `opstorage`, and `flows` is a different package in the same module (C7). (i) forks the owner; (iii) points at the wrong module entirely. |
| D17 | (i) `SetAuthRequestAuthorized` then **`303 deps.Callback(ctx, id)`** · (ii) build the callback URL inside `flows` · (iii) 200 + JSON body | **(i)** | (ii) re-derives an engine-owned absolute URL — the open-redirect surface C2 exists to avoid; (iii) is not a browser flow. `deps.Callback` already exists (`interfaces.go:38`). |
| D18 | (i) **select + delete + audit in one tx, then `303 {redirect_uri}?error=access_denied&state=…`** · (ii) mark the row `done` and let the engine answer · (iii) redirect without `state` | **(i)** | (ii) leaves a live row that a replay could still complete; (iii) breaks the client's `state` correlation (RFC 6749 §4.1.2.1). `redirect_uri` is the stored, validated one (C2). |
| D19 | (i) **reject `prompt=none` pre-store** — alone ⇒ `login_required`, combined ⇒ `invalid_request`, no row · (ii) store it and rely on the interaction guard · (iii) ignore `prompt` | **(i)** | (ii) writes a row that must then never be rendered, so it still needs D28 *and* a doomed row; (iii) breaks the OP's no-interaction contract. |
| D20 | (i) **A2 success always sets `step='consent'` and 303s to `/consent`**; `consentGET` decides render-vs-finalize · (ii) skip the step when consent is remembered · (iii) finalize straight from A2 | **(i)** | (ii)/(iii) move the grant question into the login handler — two owners for one decision. One owner (D8), and `032d` only swaps `mfa` into this one line. |
| D21 | (i) **the `method` column drives the credential render** · (ii) always render password · (iii) infer the factor from the stored identifier | **(i)** | (ii) hard-codes a single factor when OTP/SAML arrive; (iii) guesses from data. Unknown/absent `method` ⇒ **deny-closed** terminal error, never a password fallback. |
| D22 | (i) **302 to `/error?error=login_required…`** · (ii) keep `/login?next=…` · (iii) 404 | **(i)** | (ii) reintroduces the path echo the umbrella deleted (D-S3) and now points at a route that requires an `authRequestID`; (iii) hides the reason from the user. |

### D23 — How a page composes a control partial into `Field.Body`

`libs/ui`'s `Field` (components.go:107) carries `Body template.HTML`, and `a-field`'s contract is
"a-field supplies the visible `<label for>`, the control partial supplies the control itself"
(`gallery.html:51`). But `Body` is a `template.HTML` **value**, and Go templates cannot invoke a
partial to produce it — the only existing producer is `gallery_test.go:123`, which inlines raw
`<input …>` markup, and `libs/ui`'s FuncMap has exactly two functions (`asset`, `t` — no `dict`).

| | Option | Trade-off |
| --- | --- | --- |
| **A** ✅ | **Add `ui.RenderPartial(name string, data any) (template.HTML, error)` to `libs/ui`** (`base.Clone()` + `ExecuteTemplate`, the same mechanics `Render` already uses, writes into a buffer). `flows` builds `Field{Body: …}` through it and the page template stays `{{template "a-field" .Data.IdentifierField}}`. | One 10-line utility, no change to the component inventory, no markup duplicated, and `Field.Body` becomes usable for its stated purpose. Cost: one extra error path (fail-closed to `terminalError(500)`). |
| B | New `a-field-input` composed component | Cleanest templates, but it adds a member to the **approved `020b` §3 component inventory** — a `020b` amendment for one field, and `032e` would add two more variants. |
| C | Inline the wrapper in the page (`<div class="a-field">…{{template "a-input" …}}</div>`), as `gallery.html:54` does | No `libs/ui` change at all, but the page re-implements `a-field`'s markup — exactly the per-page hand-rolling `020` §0c exists to prevent. |

**Decision: A.**

### D24–D32 — Options for the round-1 findings' decisions (condensed)

**D24–D32 were *added* by round-1 findings**, and until this section their alternatives existed
only inside §9's F-row dispositions — a §2 gap (R12: decisions presented as directives):

| # | Alternatives considered | Chosen | Why (source) |
| --- | --- | --- | --- |
| D24 | (i) guard every `action` against `step` and answer 400 on mismatch · (ii) **answer `303` to the current step's URL and change nothing**, with `action=continue` deliberately unguarded · (iii) accept every POST | **(ii)** | (i) turns a plain stale tab into a dead 400 for the user; (iii) re-runs `verify` against a completed row. (ii) is idempotent and is what makes D25's re-entry converge (F5). |
| D25 | (i) `POST action=change` on both routes · (ii) **GET `?reenter=1` as a pure display flag** · (iii) drop the switch affordance | **(ii)** | (i) mutates on a form action that needs CSRF defence *and* had no home in the dispatch table — it 400'd from `/consent` (F19, BLOCKER); (iii) loses an `021a` §A2/§A5 slot. (ii) writes nothing, so GET needs no CSRF. |
| D26 | (i) one error-copy map for both steps · (ii) **per-step maps, foreign codes dropped** · (iii) clear `last_error_code` on every transition | **(ii)** | (i) renders `identifier_invalid` on the password step and vice-versa (stale, confusing); (iii) is an extra write per redirect to solve a display problem. (F21) |
| D27 | (i) fold every `VerifyPassword` error into `invalid_credentials` · (ii) **three-way branch: `ErrInvalidCredentials` ⇒ attempt++, anything else ⇒ 500 with no increment** · (iii) surface the underlying error | **(ii)** | (i) tells the user their password is wrong when the directory is down; (iii) leaks internals. Deny-closed **and** honest. |
| D28 | (i) leave pre-deploy `prompt=none` rows interactive · (ii) **read-only `303` to `deps.Callback`** · (iii) delete such rows on sight | **(ii)** | (i) lets a SSO-no-prompt request show a login form; (iii) mutates on GET. (ii) touches nothing and lets the engine answer `interaction_required`. |
| D29 | (i) exported sentinel + `func (notFoundError) Is(target) bool` **narrowed to an `authReq` flag** · (ii) blanket `Is` on every `notFoundError` · (iii) string-match the message · (iv) make `notFoundError` a pointer receiver | **(i)** | (ii) over-matches the shared client/key/auth-code/token producers and would map a real fault to the benign branch (C8); (iii) is brittle; (iv) breaks the **`IsNotFound()` marker interface** (`models.go:267`) and the value-typed literals (`models_test.go:201` assigns `notFoundError{msg: …}` straight to `error`) — there are no `.(notFoundError)` type assertions in the tree, only the marker (N9). (i) is additive. |
| D30 | (i) explicit `tenancy.Begin(ctx, s.deps.Pool, t)` per method · (ii) reuse `s.begin(ctx)` · (iii) bare `Pool.Exec` | **(i)** | (ii) re-reads the tenant from the context and cannot honour an explicit argument; (iii) never sets the GUC, so every query returns zero rows. |
| D31 | (i) **no outbox, no audit** for step transitions · (ii) audit each transition · (iii) outbox each transition | **(i)** | (ii)/(iii) emit transient auth-flow state as domain events before a taxonomy exists — M2.7 owns `authn.login.*`. The one durable act (consent denial) does audit, in-tx (D10). |
| D32 | (i) **buffered `ui.Render`, error before any write** · (ii) write then handle the error · (iii) panic | **(i)** | (ii) can emit a half-built page; (iii) takes the process down over a template typo. |

D14/D15 keep their full option blocks above; **§8 Q6 answered 2026-10-28 → option A**, so both are
decided (D14 gains the exit line; D15 records the `025b` deviation as M5.1-owned debt — §7 risk 7).

### D33 — Styling the form stack and the identity line (R6)

The two new page templates name `class="a-form"` and `class="a-identity"`. Neither exists in
`libs/ui` today — a grep of `static/base.css` + `static/components.css` returns **0** for
`a-identity` and only `a-form-summary` for `a-form`. So the templates as drafted would ship two
dead class attributes, and — for `a-form` — a real layout defect: `.a-field` and `.a-input-wrap`
are `display:flex; flex-direction:column; gap:var(--a-space-1)` (`components.css:501-506`), which
spaces only their *own* children, so a `<form>`'s children (field → button → summary) would stack
with **zero** vertical gap. `libs/ui` has already solved this exact problem once, page-scoped, as
`.a-gallery__form { display:flex; flex-direction:column; gap:var(--a-space-5) }`
(`components.css:1281-1285`).

| | Option | Trade-off |
| --- | --- | --- |
| **A** ✅ | **Two `020b` amendments recorded by this design and applied to `components.css` in the same change: `a-form` (§3.2) and `a-identity` (§3.3).** Verbatim CSS in §13. | Fixes the zero-gap defect at the right layer (the component stylesheet the gallery already uses for the same job), costs 2 inventory rows and ~10 lines of CSS, needs no page-scoped stylesheet, and keeps every class the pages name real. `021a` §A2/§A5 draws the identity line as a quieter secondary line, which is exactly what `--a-text-secondary` + `--a-text-sm` give it. |
| B | Page-scoped classes (`a-signin__form` / `a-signin__identity`) defined alongside the pages | Keeps `020b`'s inventory untouched — but `libs/ui` ships **no** page stylesheet at all (only `base.css` + `components.css`), so this invents a third stylesheet for 10 lines, and the classes are still only used by two pages that will be re-drawn by `025b`. |
| C | Plain `<form>` + `<p>`, no classes, no CSS | Smallest diff and zero amendment. Rejected: A1/A2/A5 would render field→button→summary with no vertical separation — a visible defect, not a taste call — and the identity line would sit at full body weight where `021a` draws it secondary. |

**Decision: A** (amendments **A5** `a-form` and **A6** `a-identity`, recorded in §1.5).

---

## 3. Decisions (the contract — implementation must match)

| # | Decision | Normative statement |
| --- | --- | --- |
| **D1** | Page ownership | `login.html` + `consent.html` and their data types (`ui.LoginPage`, `ui.ConsentPage`) live in `libs/ui` (`templates/pages/` + `pages.go`). Render: `ui.Render(w, "shell-auth", "login", ui.Page{…})`. **The third argument is the `{{define}}` name, not the file name** — `Render` does `base.Lookup(page)` (`template.go:79`, nil check `:80-82`), and `gallery.html:1` proves the convention (`{{define "gallery"}}` → `Render(…, "gallery", …)`). A `.html` suffix returns `ErrUndefinedPage` and every auth page 500s (R1). File path = `templates/pages/login.html`; define/lookup name = `login`. |
| **D2** | Step state | Six additive columns on `authn.auth_requests` (migration `000009`). Never a cookie, never a second table. |
| **D3** | Public path | `issuer.PathPrefix(slug)` + `issuer.WithPathPrefix` / `PathPrefixFromContext`, set by `mount.Handler`. Every auth-flow URL = `prefix + route [+ "?" + query]`. |
| **D4** | Mount gate | `/login` → `Flows` whenever non-nil; `d.Login` only as the nil-Flows fallback. |
| **D5** | PRG | 303 after every POST outcome **that leaves row state to re-read** (C6); direct 400/403/429/500 for transport and terminal errors; failure text is read back from `last_error_code`. |
| **D6** | CSRF | Same-origin check (`Origin`, then `Referer`, else 403) on every `POST /login` and `POST /consent`. |
| **D7** | Identifier | Persisted transiently on the row (Q1=B), NULLed by `SetAuthRequestAuthorized`, deleted with the row on deny/expiry, never logged, never echoed into error copy. |
| **D8** | Consent policy | `prompt ∋ consent` **or** no covering grant ⇒ A5; reader error ⇒ A5. No new grant write. |
| **D9** | Rate limit | `internal/ratelimit`, key = `sha256(tenant‖lower(trim(id)))`, 10 / 5 min, `429` + `Retry-After: 300`. No policy keys (Q2). |
| **D10** | Audit | Exactly one new action: `authn.consent.denied`, in-tx with the deny delete. Nothing else (M2.7 owns the taxonomy). |
| **D11** | CSP | `flowsHandler = ui.SecurityHeaders(flows.Handler(...))` in `authn.go`. |
| **D12** | Client name | `authn.clients.display_name` (seeded); empty ⇒ generic copy; `logo_uri` deferred. |
| **D13** | Scope copy | Static `scopeCopy` map in `flows`; unknown scopes rendered raw, never dropped. |
| **D14** | Recover link | `handleRecover` answers the flows `error.html` page instead of JSON 501. **Decided (§8 Q6 = A, 2026-10-28)** — the false "footer" rationale is corrected in §2; the page is non-dead because it now carries the `Back to sign in` exit line. `/recover` carries no `authRequestID`, so under §8 Q7 = A that line renders **without** an href-less anchor (omitted) until the session-less login entry lands — the page is still HTML with the recovery copy, not a JSON dead end. |
| **D15** | Terminal errors | `flows` `error.html` **plus the `Back to sign in` exit line**, HTTP 404 (unknown/expired), 403 (origin), 429 (throttle), 500 (render/DB); buffered render, explicit status. **Decided (§8 Q6 = A, 2026-10-28)** — the `025b` D2/D3/D4 family is a recorded deviation owned by M5.1 (§7 risk 7). **Exit href amended (§8 Q7 = A, 2026-10-28)** — `/login?authRequestID=<id>` when a live id is in scope, the link **omitted** when the id cannot resolve to a step (`terminalErrorNoExit`). |
| **D16** | Storage ownership | `flows` never writes `authn.*` directly: `SignInState`, `UpdateSignIn`, `SetSignInProof`, `DenyAuthRequest`, plus the existing `SetAuthRequestAuthorized`. |
| **D17** | Success path | `SetAuthRequestAuthorized` → `303 deps.Callback(ctx, id)` (absolute, engine-owned `/authorize/callback`). |
| **D18** | Deny path | `DenyAuthRequest` → `303 {redirect_uri}?error=access_denied&state=…` + row delete + `authn.consent.denied` audit, one tx. |
| **D19** | `prompt=none` | Pre-store validation in `CreateAuthRequest`: alone ⇒ `login_required`; combined with another value ⇒ `invalid_request`. No row written. |
| **D20** | Consent step value | A2 success always sets `step='consent'` and 303s to `/consent`; the consent handler decides whether to render or finalize. `032d` inserts `mfa` instead. |
| **D21** | A2 render selection | `method` column drives the credential render (`password` in S2); an unknown/absent value is **deny-closed** (terminal error), never a fallback. **Enforced in `loginGET` step 8** (`st.Method != "password"` ⇒ 404, §5.7; C2) and pinned by **U58**. |
| **D22** | `handleAccount` | Redirect changes from `/login?next=…` to `/error?error=login_required&…` — removes the last `next=` echo (D-S3) and stops pointing at a route that now requires an `authRequestID`. |
| **D23** | Partial composition | Pages build `Field.Body` with `ui.RenderPartial(name, data)` (options D23-A). No `dict` (it is not in `staticFuncs`), no inlined control markup, no new `a-*` component. |
| **D24** | Stale-tab POSTs | A POST whose `action` does not match the current `step` changes **nothing** and answers `303` to the current step's URL (idempotent — a second tab replaying `verify` after `allow` simply lands on the terminal callback). `action=continue` carries **no** step guard: it always means "record the identifier and enter `credential`", which is what makes re-entry safe. |
| **D25** | "Not you?" / `[Switch]` | Plain **GET** links to `publicPath(r, "/login", rawQuery+"&reenter=1")` — no mutation on GET, no `action=change` branch anywhere, no CSRF surface. `loginGET` renders A1 whenever `reenter=1` (any non-`done` step). The row converges on the next `action=continue`. |
| **D26** | Error-copy selection | `loginGET` maps `last_error_code` **per step**: A1 renders only `identifier_required` / `identifier_invalid`; A2 renders only `invalid_credentials`. A code from the other step is dropped (it describes a state the user is no longer in). |
| **D27** | Directory outage ≠ wrong password | `errors.Is(err, directorycontract.ErrInvalidCredentials)` ⇒ the credential-failure branch (attempt counted, generic copy). **Any other error** ⇒ `terminalError(500, "server_error", …)` with **no** attempt increment — never folded into `invalid_credentials`, never `SetSignInProof`. |
| **D28** | `prompt=none` read guard | `loginGET` step 5½: `promptHas(st.Prompt, "none")` ⇒ **`303 deps.Callback(ctx, id)` with no interaction**, so the engine's `AuthorizeCallback` emits `interaction_required` to the validated `redirect_uri`. Closes the read path for any row written before this deploy. |
| **D29** | Not-found sentinel | `opstorage.ErrAuthRequestNotFound` is exported; the existing unexported `notFoundError` gains an `authReq` flag and `func (e notFoundError) Is(target error) bool { return target == ErrAuthRequestNotFound && e.authReq }` — set only on the four `authn.auth_requests` producers (`authrequest.go:50/:217/:309/:341`), so client/key/auth-code/token misses keep their own identity (**C8**). The `IsNotFound()` marker interface and the value-typed literals keep working (**N9** — there are no `.(notFoundError)` assertions in the tree). `flows` matches it with `errors.Is` and maps it to `303 deps.Callback` in `finalize` (the other tab already completed), to `terminalError(404)` in `DenyAuthRequest` (no `redirect_uri` left to redirect to), and — **C4** — to `303 deps.Callback` on every guarded write in `loginPOST`. Pinned by U46/U59/U61. |
| **D30** | Transaction preamble | Every new `opstorage` method follows `IsPending`'s shape: explicit `tenancy.Tenant` argument → `tx, err := tenancy.Begin(ctx, s.deps.Pool, t)` → `defer tx.Rollback(ctx)` → `tx.Commit(ctx)`. `session.GrantCovers` uses `tenancy.Begin` exactly as `ListGrants` does. Without this the tenant GUC is unset and every query returns zero rows. |
| **D31** | No outbox for step transitions | `UpdateSignIn` / `SetSignInProof` write **no** outbox row and **no** audit row — transient auth-flow state, not a domain event; M2.7 owns the `authn.login.*` taxonomy. `DenyAuthRequest` audits via `s.recordAudit(tx, …)` in its own tx; `SetAuthRequestAuthorized` already writes session + audit in one tx. |
| **D32** | Render failure | `page()` returns the error; every caller answers `terminalError(500, "server_error", …)`. Safe because `ui.Render` writes into a buffer and returns the error **before** anything reaches the client. Same for `RenderPartial` and a nil `CredentialVerifier` / nil `SignInStore` / nil `GrantReader` (deny-closed — `Grants` nil ⇒ `needsConsent` returns **true**, N4). |
| **D33** | Form + identity styling | Two `020b` amendments applied in this change — **A5** `.a-form` (§3.2) and **A6** `.a-identity` (§3.3) — verbatim in §13, into `libs/ui/static/components.css`. Both classes are then real, and the A1/A2/A5 stack gets its vertical rhythm. No page-scoped stylesheet, no inline `<style>` (`020c` **S3** — asset hashing) and no inline `style="…"` attributes (`020a` §8.4). |

---

## 4. State machine & routes

### 4.1 States

```
                 ┌──────────────────────────────────────────────────────────┐
                 │            authn.auth_requests (pending, not done)        │
                 └──────────────────────────────────────────────────────────┘
 step='identifier'  ──POST action=continue──►  step='credential'
                                                   │ POST action=verify (rate-limited)
                                                   │  success: SetSignInProof
                                                   ▼
                                    step='mfa'   (032d — never in S2)
                                                   │
                                                   ▼
                                          step='consent'  ◄── GET /consent may
                                                   │           303 onward when no
                                                   │           consent is needed
                                    ┌──────────────┴───────────────┐
                        POST allow  │                              │  POST deny
                                    ▼                              ▼
                     SetAuthRequestAuthorized              DenyAuthRequest
                     step='done', identifier=NULL          row deleted + audit
                     303 → /authorize/callback             303 → redirect_uri?error=access_denied
```

**What the CHECK does and does not do (corrected 2026-10-28, C3).** `auth_requests_step_check`
constrains the **value domain only** — `step IN ('identifier','credential','mfa','consent','done')`
(§5.1) — **not** transitions: a CHECK on a single column cannot see the value it had before the
UPDATE. (The earlier draft said "enforced by the CHECK plus the guard in each handler … anything
else is a terminal error", which was wrong twice — the CHECK does not police transitions, and
`consent → credential` is a *legal* transition it did not list.) Transitions are enforced by the
**guards in each handler**:

| Transition | Written by | Guard / outcome |
| --- | --- | --- |
| `identifier → credential` | `POST action=continue` | identifier validated; **no step guard** (D24) ⇒ always writes `credential` (U11/U20) |
| `credential → consent` | `SetSignInProof` after `VerifyPassword` succeeds | one tx, then 303 `/consent` |
| `consent → done` | `SetAuthRequestAuthorized` on `allow` | one tx + grant + audit |
| `consent → credential` (**re-entry**) | `POST action=continue` fired from A5 | **no step guard (D24)** ⇒ re-enters `credential` (U45). Legal by design: `[Switch]` / *Not you?* reach A1 through GET `?reenter=1` (D25), and the next submit re-establishes `credential` from whatever step the row was on. |
| `credential → identifier` | **never written in S2** (R10) | a legal CHECK value only; `?reenter=1` renders A1 **without a write** (D25) |
| `mfa → …` | `032d` | out of scope; `step='mfa'` ⇒ terminal 404 in S2 (`loginGET` step 8) |
| **anything else** | — | **not** a blanket terminal error: the write guard `NOT done AND expires_at > now()` ⇒ 0 rows ⇒ `ErrAuthRequestNotFound` (§5.5), mapped per D29 (benign `303 deps.Callback` in `finalize`, `terminalError(404)` in `DenyAuthRequest` — **and see C4 for the `loginPOST` branch**); a stale-tab mismatch answers **303 to the current step's URL** (D24, U46), not an error page |

**No S2 handler writes `credential → identifier`** (R10). A2's *Not you?* and A5's `[Switch]` are
GET `?reenter=1` links that render A1 **without touching the row** (D25), and the next
`POST action=continue` has no step guard, so it always writes `step='credential'` and the flow
converges (D24, U20/U45). `credential → identifier` therefore stays a legal CHECK value only —
the diagram deliberately has no return arrow, and nothing in this slice emits that write.

`step` is only ever *written* by: `000009` backfill, `UpdateSignIn`, `SetSignInProof`,
`SetAuthRequestAuthorized`.

### 4.2 Route map

| Method | Browser path | Stripped? | Handler | Notes |
| --- | --- | --- | --- | --- |
| GET | `/t/{slug}/login?authRequestID=…` | **no** (dedicated branch) | `flows.handleLogin` → A1 / A2 | unknown/expired/absent id ⇒ 404 `error.html`; `step=consent` ⇒ 303 `/consent`; `done` ⇒ 303 `Callback` |
| POST | same | no | `flows.handleLogin` | Origin check → dispatch on form `action` → **303** |
| GET | `/t/{slug}/consent?authRequestID=…` | yes (via `isFlowsPath`) | `flows.handleConsent` → A5 | `step≠consent` or `subject=''` ⇒ 303 `/login`; covering grant & no `prompt=consent` ⇒ 303 `Callback` |
| POST | same | yes | `flows.handleConsent` | Origin check → `allow` / `deny` → 303 |
| GET | `/t/{slug}/authorize/callback?id=…` | yes | engine | unchanged (`016` §7.6a step 3) |
| GET | `/t/{slug}/error?error=…&error_description=…` | yes (via `isFlowsPath`) | `flows.handleError` | **401** for `login_required`, **400** otherwise (R9 — it wrote 200); body = the terminal-error render |
| GET | `/t/{slug}/recover` | yes | `flows.handleRecover` | 501 through `terminalError` (D14) — HTML, never JSON |
| GET/POST | `/t/{slug}/account…` | yes | `flows.handleAccount` | unauthenticated ⇒ 302 `/error?error=login_required&…` (D22); no `next=` |

`flows.ServeHTTP` already matches `HasSuffix(path, "/login")` / `"/consent"`, so both stripped and
unstripped forms dispatch correctly; the *public* URL always comes from D3, never from `r.URL.Path`.

### 4.3 Happy-path sequence

```
GET /t/acme/authorize?…&redirect_uri=https://app/cb
 → op.Authorize → Storage.CreateAuthRequest   [prompt=none rejected here, D19]
 → RedirectToLogin: 302 /t/acme/login?authRequestID=I

GET  /t/acme/login?authRequestID=I          SignInState → step='identifier' → A1 (200)
POST /t/acme/login?authRequestID=I          Origin ok, action=continue
     → UpdateSignIn{Step:"credential", Identifier, Method:"password", LastError:""}
     → 303 /t/acme/login?authRequestID=I                              (PRG)
GET  …                                       → A2 (200)  [rate-limit window armed]
POST /t/acme/login?authRequestID=I          action=verify, limiter.Allow(key)
     → Credentials.VerifyPassword(tenant, identifier, password)
     → SetSignInProof{Subject, ["pwd"], aal=1, now, NextStep:"consent"}
     → 303 /t/acme/consent?authRequestID=I                            (PRG)
GET  /t/acme/consent?authRequestID=I        needsConsent? → A5 (200) : finalize
POST /t/acme/consent?authRequestID=I        action=allow
     → SetAuthRequestAuthorized(…, step='done', identifier=NULL)     (one tx)
     → 303 https://…/authorize/callback?id=I                          (absolute)
GET  …/authorize/callback?id=I              Done() → 302 https://app/cb?code=…&state=…
POST …/oauth/token                          → tokens
```

---

## 5. Implementation walkthrough (exact — the implementer does not improvise)

### 5.1 Migration `000009_authn_signin_steps`

**New files**: `modules/authn/migrations/000009_authn_signin_steps.up.sql` / `.down.sql`.

```sql
-- 032c §5: sign-in step-machine state on the pending auth request, plus the
-- client display name the consent page (A5) must show. Every statement is
-- idempotent (STRUCTURE rule 8); every column is defaulted so the existing
-- INSERTs in opstorage.CreateAuthRequest and the conformance seed keep working.

ALTER TABLE authn.auth_requests
  ADD COLUMN IF NOT EXISTS step            text    NOT NULL DEFAULT 'identifier';
ALTER TABLE authn.auth_requests
  ADD COLUMN IF NOT EXISTS identifier      text;
ALTER TABLE authn.auth_requests
  ADD COLUMN IF NOT EXISTS method          text;
ALTER TABLE authn.auth_requests
  ADD COLUMN IF NOT EXISTS attempts        integer NOT NULL DEFAULT 0;
ALTER TABLE authn.auth_requests
  ADD COLUMN IF NOT EXISTS last_error_code text;
ALTER TABLE authn.auth_requests
  ADD COLUMN IF NOT EXISTS aal             integer NOT NULL DEFAULT 0
  CONSTRAINT auth_requests_aal_check CHECK (aal >= 0 AND aal <= 3);

-- drop-then-create: PostgreSQL has no CREATE OR REPLACE for constraints.
ALTER TABLE authn.auth_requests DROP CONSTRAINT IF EXISTS auth_requests_step_check;
ALTER TABLE authn.auth_requests
  ADD CONSTRAINT auth_requests_step_check
  CHECK (step IN ('identifier', 'credential', 'mfa', 'consent', 'done'));

ALTER TABLE authn.auth_requests DROP CONSTRAINT IF EXISTS auth_requests_method_check;
ALTER TABLE authn.auth_requests
  ADD CONSTRAINT auth_requests_method_check
  CHECK (method IS NULL OR method IN ('password', 'passkey', 'otp', 'saml'));

-- Requests that already completed sit at the terminal step (idempotent).
UPDATE authn.auth_requests SET step = 'done' WHERE done AND step <> 'done';

-- Consent must be able to name the requesting application (021a §A5).
ALTER TABLE authn.clients
  ADD COLUMN IF NOT EXISTS display_name text NOT NULL DEFAULT '';
```

```sql
-- 000009_authn_signin_steps.down.sql
ALTER TABLE authn.auth_requests DROP CONSTRAINT IF EXISTS auth_requests_step_check;
ALTER TABLE authn.auth_requests DROP CONSTRAINT IF EXISTS auth_requests_method_check;
ALTER TABLE authn.auth_requests DROP CONSTRAINT IF EXISTS auth_requests_aal_check;
ALTER TABLE authn.auth_requests DROP COLUMN IF EXISTS step;
ALTER TABLE authn.auth_requests DROP COLUMN IF EXISTS identifier;
ALTER TABLE authn.auth_requests DROP COLUMN IF EXISTS method;
ALTER TABLE authn.auth_requests DROP COLUMN IF EXISTS attempts;
ALTER TABLE authn.auth_requests DROP COLUMN IF EXISTS last_error_code;
ALTER TABLE authn.auth_requests DROP COLUMN IF EXISTS aal;
ALTER TABLE authn.clients          DROP COLUMN IF EXISTS display_name;
```

Notes: no new index is needed (every read is by `id`, the PK). No RLS/grant change —
`authn.auth_requests` and `authn.clients` already carry them.

### 5.2 `modules/authn/internal/ratelimit` (extracted, not rewritten)

- **Create** `modules/authn/internal/ratelimit/ratelimit.go` — package `ratelimit`, `RateLimiter`,
  `NewRateLimiter(limit int, w time.Duration) *RateLimiter`, `Allow(key string) bool`,
  `maxLimiterKeys = 8192` — **moved byte-for-byte** from `modules/authn/internal/saml/ratelimit.go`
  (doc comment generalised: "fixed-window counter shared by the SAML ACS and the sign-in form").
- **Delete** `modules/authn/internal/saml/ratelimit.go`; `internal/saml` imports
  `internal/ratelimit` (`handlers.go:74` → `*ratelimit.RateLimiter`, `:98` →
  `ratelimit.NewRateLimiter(acsRateLimit, acsRateWindow)`). No behaviour change for SAML.
- Key helper in `flows` (PII-free — the map is attacker-influenced, so the identifier never lands in
  it):

```go
// loginKey is the rate-limit key for a credential attempt: the tenant and the
// lower-cased identifier, hashed so no submitted identifier is ever retained
// in the limiter's table (032c D9).
func loginKey(tenantID, identifier string) string {
	sum := sha256.Sum256([]byte(tenantID + "\x00" + strings.ToLower(strings.TrimSpace(identifier))))
	return hex.EncodeToString(sum[:16])
}
```

### 5.3 `issuer` — public path prefix

`modules/authn/internal/issuer/issuer.go`:

```go
// PathPrefix returns the request-path prefix that carries slug: "/t/{slug}" in
// path mode, "" in subdomain mode (the host carries the tenant). LoginPath is
// PathPrefix(slug) + "/login".
func (r *Resolver) PathPrefix(slug string) string {
	if r.mode == "subdomain" {
		return ""
	}
	return "/t/" + slug
}

func (r *Resolver) LoginPath(slug string) string { return r.PathPrefix(slug) + "/login" } // rewritten

type prefixKey struct{}

// WithPathPrefix records the browser-facing prefix for the request's tenant so
// a page can post a form back and redirect to a sibling route under the same
// prefix, whether or not mount stripped r.URL.Path (032c D3).
func WithPathPrefix(ctx context.Context, p string) context.Context {
	return context.WithValue(ctx, prefixKey{}, p)
}

// PathPrefixFromContext returns the prefix ("" when absent — subdomain mode or
// a directly-invoked handler in a test).
func PathPrefixFromContext(ctx context.Context) string {
	p, _ := ctx.Value(prefixKey{}).(string)
	return p
}
```

### 5.4 `mount` — gate fix + prefix seeding

`modules/authn/internal/mount/mount.go`, in `Handler` (after `WithTenant`/`WithEffective`):

```go
ctx = issuer.WithPathPrefix(ctx, d.Issuer.PathPrefix(slug))
```

replace the login branch (currently `mount.go:76-84`) with:

```go
// Auth-flow routes (login first): /login is ours whenever Flows is mounted.
// The Login stub is only reachable when Flows is nil (032c D4) — the old gate
// required d.Login != nil, which made /login a 404 in production posture.
// r is passed unstripped: the page builds its own public URLs from the prefix
// on the context, so either form works.
if r.URL.Path == d.Issuer.LoginPath(slug) {
	if d.Flows != nil {
		d.Flows.ServeHTTP(w, r)
		return
	}
	if d.Login != nil {
		d.Login.ServeHTTP(w, r)
		return
	}
}
```

The `isFlowsPath` branch (which strips) is unchanged — `/consent` keeps routing there.

`isFlowsPath` needs **no** change: `/consent` is already listed (`mount.go:100`).

### 5.5 `opstorage` — the sign-in seam

**Decided (C11): a new file `modules/authn/internal/opstorage/signin.go`** — it holds the whole
`SignInStore` seam (`SignInState`, `UpdateSignIn`, `SetSignInProof`, `DenyAuthRequest`) instead of
growing `authrequest.go`, which this change still edits for items 1–3 below. Same package, so no
export or boundary question; §5.10 lists it under **Created**.

**Transaction preamble (D30 — applies to every method below).** Each method opens its own
transaction with the *explicit* tenant argument, exactly as `IsPending` does
(`authrequest.go:224-240`):

```go
tx, err := tenancy.Begin(ctx, s.deps.Pool, t) // sets app.tenant_id/region — RLS is enforced here
if err != nil {
	return err
}
defer func() { _ = tx.Rollback(ctx) }()
// … work …
return tx.Commit(ctx)
```

Not `s.begin(ctx)` (that helper re-reads the tenant from the context and cannot honour an explicit
argument) and never a bare `s.deps.Pool.Exec` — without the GUC every query returns zero rows.

```go
// ErrAuthRequestNotFound is returned by every sign-in reader/writer when no
// pending request matches (id, tenant, expiry or already-done). The flows
// surface renders one generic message for it so it cannot be used as an
// existence oracle (032c D29).
var ErrAuthRequestNotFound = errors.New("authn: auth request not found")

// SignInState is the read model the login/consent handlers render from. One
// SELECT, tenant-scoped, never returned to a client as-is (the identifier is
// display data only — 032c D7). It deliberately carries no ACR: the ACR the
// request *asked* for must never be echoed back as the ACR *achieved* — 032d
// adds it when acr_values enforcement lands (032c §9 F9).
type SignInState struct {
	Tenant      tenancy.Tenant
	ID          string
	ClientID    string
	ClientName  string     // authn.clients.display_name; "" ⇒ generic consent copy (D12)
	RedirectURI string
	State       string
	Scopes      []string
	Prompt      []string   // space-split from the stored text column
	Subject     string
	Identifier  string
	Method      string
	Step        string
	Attempts    int
	LastError   string
	AMR         []string
	AAL         int
	AuthTime    *time.Time
	Done        bool
	Expired     bool       // expires_at <= now()
}

// SignInStep is a partial patch: nil fields are left untouched, so callers can
// bump `attempts` without restating the step. "" in Identifier/Method/LastError
// is stored as NULL.
type SignInStep struct {
	Step       *string
	Identifier *string
	Method     *string
	Attempts   *int
	LastError  *string
}

// SignInProof records that a factor was proven WITHOUT completing the request:
// subject/amr/aal/auth_time land on the row and `done` stays false so consent
// (or MFA in 032d) can still refuse. nextStep is the step to enter.
type SignInProof struct {
	Subject  string
	AMR      []string
	AAL      int
	AuthTime time.Time
	NextStep string
}

func (s *Storage) SignInState(ctx context.Context, t tenancy.Tenant, id string) (SignInState, error)
func (s *Storage) UpdateSignIn(ctx context.Context, t tenancy.Tenant, id string, p SignInStep) error
func (s *Storage) SetSignInProof(ctx context.Context, t tenancy.Tenant, id string, p SignInProof) error
// DenyAuthRequest refuses the authorization: it builds the OAuth error
// redirect from the row's own redirect_uri/state, deletes the row and writes
// the audit row — ONE transaction — and returns the location.
func (s *Storage) DenyAuthRequest(ctx context.Context, t tenancy.Tenant, id, reason string) (location string, err error)
```

**SQL (verbatim intent — all parameterised, all `WHERE … tenant_id = $n AND id = $m`).**

`SignInState`:

```sql
SELECT a.id, a.client_id, COALESCE(c.display_name, ''), a.redirect_uri, COALESCE(a.state, ''),
       COALESCE(a.scopes, '{}'), COALESCE(a.prompt, ''),
       COALESCE(a.subject, ''), COALESCE(a.identifier, ''), COALESCE(a.method, ''),
       a.step, a.attempts, COALESCE(a.last_error_code, ''),
       COALESCE(a.amr, '{}'), a.aal, a.auth_time,
       a.done, (a.expires_at <= now()) AS expired
  FROM authn.auth_requests AS a
  LEFT JOIN authn.clients   AS c ON c.tenant_id = a.tenant_id AND c.client_id = a.client_id
 WHERE a.id = $1 AND a.tenant_id = $2
```

`pgx.ErrNoRows` ⇒ `ErrAuthRequestNotFound`. `prompt` is scanned as a single string and split on
whitespace in Go.

`UpdateSignIn` (dynamic `SET` built only from the struct's **column names**, never from input):

```go
cols := []string{}; args := []any{t.ID, id}; add := func(col string, v any) { … }
// guard, identical on every call — note there is NO `updated` column on
// authn.auth_requests (000001 creates it with created_at only, and 000009 adds
// none), so the SET carries only the patched columns (C7):
//   UPDATE authn.auth_requests
//      SET <patched columns only>
//    WHERE tenant_id = $1 AND id = $2 AND NOT done AND expires_at > now()
```

- `Step` → `step`; `Identifier` → `identifier` (`NULLIF($n,'')`); `Method` → `method` (`NULLIF`);
  `Attempts` → `attempts`; `LastError` → `last_error_code` (`NULLIF`).
- **0 rows updated** ⇒ `ErrAuthRequestNotFound` (this is the deny-closed guard that stops a stale
  tab from advancing a request that has already been consumed).

`SetSignInProof`:

```sql
UPDATE authn.auth_requests
   SET subject = $3, amr = $4, aal = $5, auth_time = $6,
       step = $7, last_error_code = NULL, attempts = 0
 WHERE tenant_id = $1 AND id = $2 AND NOT done AND expires_at > now()
```
0 rows ⇒ `ErrAuthRequestNotFound`.

`DenyAuthRequest` (one tx):

```sql
SELECT redirect_uri, state, client_id FROM authn.auth_requests
 WHERE tenant_id = $1 AND id = $2 AND NOT done;      -- 0 rows ⇒ ErrAuthRequestNotFound
-- location := redirect_uri + ("?" or "&") + url.Values{"error":{"access_denied"},"state":{state}}
DELETE FROM authn.auth_requests WHERE tenant_id = $1 AND id = $2;
-- + recordAudit(ctx, tx, t, "authn.consent.denied", actor=subject-or-"", entity=client_id,
--                payload=marshal({"reason": reason}))   // real signature: (ctx, tx, Tenant, action, actor, entity string, payload []byte)
```
The query string is appended with `&` when `redirect_uri` already carries a `?`
(the client's registered URI may contain one).

**Three existing methods are edited in the same change:**

1. `SetAuthRequestAuthorized` (`authrequest.go:280`) gains, in its existing single UPDATE:
   `step = 'done', identifier = NULL, method = NULL, last_error_code = NULL`.
2. The unexported `notFoundError{…}` returned today when no row matches becomes `errors.Is`-able so
   `flows` can detect "already completed" (D29) — **but not for every producer** (C8):
   `notFoundError` is shared by *clients* (`client.go:41`, `:214`), *keys* (`keys.go:36`), *auth
   codes* (`authrequest.go:185`) and *tokens* (`token.go:200/:445/:473`, `userinfo.go:86/:94`). A
   blanket `Is` would make all of those match `ErrAuthRequestNotFound`, and `flows` would then turn
   a genuine fault into the benign C4 redirect.

```go
type notFoundError struct {
	msg string
	// authReq marks the four authn.auth_requests producers only (C8).
	authReq bool
}

// Is lets flows match auth-request misses with errors.Is. Client/key/auth-code/
// token misses keep their own identity — they must NOT be read as "the request
// was already completed". The IsNotFound() marker interface (models.go:267) and
// the value-typed literals (models_test.go:201) keep working — a pointer receiver
// would break both; there are no .(notFoundError) assertions in the tree (N9).
func (e notFoundError) Is(target error) bool {
	return target == ErrAuthRequestNotFound && e.authReq
}
```

The four auth-request sites set the flag: `authrequest.go:50`, `:217`, `:309`, `:341` ⇒
`notFoundError{msg: "authn: auth request not found", authReq: true}`. **Rejected alternative:**
document the over-match and pin it with a test instead — smaller, but it leaves a real
mis-classification latent: any future `flows` call touching a client/key/code/token miss would be
silently mapped to the benign branch. Narrowing is 4 keyed literals + 2 lines and removes the class
of bug; **U61** pins both directions.

3. `CreateAuthRequest` gains the pre-store `prompt` validation **before** any INSERT (`016` §7.6a
   — pre-store validation is ours):

```go
if slices.Contains(authReq.Prompt, "none") {
	if len(authReq.Prompt) > 1 {
		return nil, oidc.ErrInvalidRequest().WithDescription("prompt=none must not be combined with other values")
	}
	return nil, oidc.ErrLoginRequired().WithDescription("no interactive authentication is available without an existing session")
}
```
The library redirects the returned error to the already-validated `redirect_uri`, and **no row is
written** (`016` §7.6a contract point 1).

### 5.6 `session.GrantCovers`

`modules/authn/internal/session/grants.go` — one new reader beside `ListGrants`:

```go
// GrantCovers reports whether the tenant's unrevoked grant for (subject,
// client) already grants every scope in want. No row, a revoked grant or any
// read error returns false with nil/false respectively — consent is the safe
// default (032c D8).
func (s *Store) GrantCovers(ctx context.Context, subject, clientID string, want []string) (bool, error)
```

```sql
SELECT scopes FROM authn.grants
 WHERE tenant_id = $1 AND subject = $2 AND client_id = $3 AND revoked = false
```
(tenant from `issuer.TenantFromContext`, exactly as `ListGrants`). No row ⇒ `(false, nil)`;
`want ⊆ scopes` computed in Go. **No write** — `opstorage.token.linkGrant` already upserts the grant
at token issuance with the same scope set.

### 5.7 `flows` — dependencies, files, handlers

**`interfaces.go` additions** (consumer-defined narrow seams, STRUCTURE rule 5 — same style as the
existing `AttributeSchemaReader`):

```go
// CredentialVerifier is the directory-owned password check (032a; D-S1/D-S2).
// Satisfied by directorycontract.CredentialVerifier.
type CredentialVerifier interface {
	VerifyPassword(ctx context.Context, tenantID, identifier, password string) (subject string, err error)
}

// SignInStore owns the pending auth request (opstorage.Storage implements it).
// A nil seam is deny-closed: the handler renders the terminal error page.
type SignInStore interface {
	SignInState(ctx context.Context, t tenancy.Tenant, id string) (opstorage.SignInState, error)
	UpdateSignIn(ctx context.Context, t tenancy.Tenant, id string, p opstorage.SignInStep) error
	SetSignInProof(ctx context.Context, t tenancy.Tenant, id string, p opstorage.SignInProof) error
	DenyAuthRequest(ctx context.Context, t tenancy.Tenant, id, reason string) (string, error)
	SetAuthRequestAuthorized(ctx context.Context, t tenancy.Tenant, id, subject string, amr []string, acr string, aal int, authTime time.Time, device session.SessionInput) error
}

// GrantReader reports whether a remembered consent covers the request (D8).
type GrantReader interface {
	GrantCovers(ctx context.Context, subject, clientID string, want []string) (bool, error)
}
```

**`Deps` gains three fields:**

```go
Credentials CredentialVerifier // nil ⇒ every credential POST fails closed
SignIn      SignInStore        // nil ⇒ terminal 500 (D32) — never a login form, never 404 copy
Grants      GrantReader        // nil ⇒ needsConsent always true (always ask)
```

plus `LoginLimiter *ratelimit.RateLimiter` — `Handler()` initialises it when nil:
`ratelimit.NewRateLimiter(loginRateLimit, loginRateWindow)` with
`loginRateLimit = 10`, `loginRateWindow = 5 * time.Minute`.

**New files** (keeps the 229-line `handler.go` focused):

| File | Contents |
| --- | --- |
| `flows/signin.go` | `loginGET`, `loginPOST`, `continueStep`, `verifyStep`, `loginKey`, `a1ErrorCodes`, `a2ErrorCodes`, `sameOrigin` |
| `flows/consent.go` | `consentGET`, `consentPOST`, `needsConsent`, `finalize`, `promptHas`, `scopeRows`, `scopeCopy` |
| `flows/render.go` | `page(w, r, name, title, data)` → `ui.Render` + nonce + branding + `NavState`; `terminalError(w, r, status, code, desc)`; `publicPath(r, route, query)` |

`handleLogin` / `handleConsent` in `handler.go` become thin dispatchers; `loginForm`, `loginSubmit`,
`handleConsent`'s 501 and `flows/templates/login.html` are **deleted** (the page moves to `libs/ui`).

**`GET /login`** (`loginGET`):

1. `id := r.URL.Query().Get("authRequestID")`.
2. `st, err := deps.SignIn.SignInState(ctx, tenant, id)` — tenant from `issuer.TenantFromContext`.
   **Split the failure (corrected 2026-10-28, C5):** the earlier draft collapsed *every* failure —
   nil store, missing id, no row, other tenant, DB outage — into one 404 carrying "invalid or
   expired" copy. That is user-input copy for a server fault, contradicting **D32** (a nil
   `SignInStore` ⇒ 500) and **D27** (an outage must never be folded into credential/user copy).
   `SignInState` already distinguishes them (`pgx.ErrNoRows` ⇒ `ErrAuthRequestNotFound`, §5.5), so
   the handler must too:

   | Condition | Response |
   | --- | --- |
   | `id == ""` | `terminalError(404, "invalid_request", "This sign-in link is invalid or has expired.")` (U1) |
   | `errors.Is(err, opstorage.ErrAuthRequestNotFound)` — no row, other tenant, already purged | same 404 copy (U2/U3) |
   | `deps.SignIn == nil` | `terminalError(500, "server_error", tryAgain)` — **D32**, never a form (U60) |
   | any other error (DB outage, driver/scan failure) | `terminalError(500, "server_error", tryAgain)` — **D27**, never the 404 copy (U60) |

   `consentGET` inherits this split verbatim ("same guards as `loginGET` steps 1–4"), and the `Deps`
   comment is reconciled with D32: `SignIn` nil ⇒ terminal **500**, never a login form.
3. `st.Done` ⇒ `303 deps.Callback(ctx, id)`.
4. `st.Expired` ⇒ same 404 as step 2.
5. **`prompt=none` read guard (D28):** `promptHas(st.Prompt, "none")` ⇒
   `303 deps.Callback(ctx, id)` with **no interaction** — the engine's `AuthorizeCallback` sees a
   non-`Done` request and redirects `interaction_required` to the validated `redirect_uri`
   (`op/auth_request.go:462-467` in the pinned `zitadel/oidc v3.51.14` — N8). No row is touched.
6. **`reenter=1` (D25):** if `r.URL.Query().Get("reenter") == "1"` **and** `st.Step != "done"` ⇒
   render A1 **with `Step: "identifier"` — the display step, not `st.Step` (N1)**. Pure display flag
   — the row is **not** written (so a GET never mutates and needs no CSRF defence). This is how A2's
   "Not you?" and A5's `[Switch]` reach the identifier step from any step, including `consent`;
   because the template selects its half with `eq .Data.Step "identifier"`, passing `st.Step` here
   would render the **password** half with an empty `PasswordField` (D25/U20/U45).
7. `st.Step == "consent"` ⇒ `303 publicPath(r, "/consent", rawQuery)`.
8. `st.Step == "identifier"` ⇒ render A1.
   `st.Step == "credential"` ⇒ **D21 guard first**: `st.Method != "password"` (absent, `NULL`, or any
   other value) ⇒ `terminalError(404, "invalid_request", "This sign-in link is invalid or has expired.")`
   — **deny-closed, never a password fallback** (C2: this is the D21 rule the earlier draft asserted in
   §3 but never implemented — `032d` writes other `method` values and must not fall into A2).
   `st.Method == "password"` ⇒ render A2.
   any other `step` (incl. `mfa` in this slice) ⇒ `terminalError(404, …)` — `032d` owns `mfa`.

**`POST /login`** (`loginPOST`):

1. `sameOrigin(r)` false ⇒ `terminalError(403, "access_denied", "Request blocked.")` (D6).
2. Same `SignInState` load and the same guards as GET (steps 2–5) — **not** step 6: `reenter` is a
   render flag, not a POST input. The id comes from `r.FormValue("authRequestID")` (**query + body**,
   R7): the form's `action` carries it in the query string, the hidden input carries it in the body,
   and `FormValue` accepts either — so a browser submit, a curl `--data` and a replay of the old
   stub's body-only form all resolve. GET keeps `r.URL.Query().Get(...)` (no body exists).
3. `action := r.PostFormValue("action")`, then dispatch. **PRG (D5, C6):** every branch that touches
   row state ends in a 303 so the next GET re-reads it; transport and terminal errors answer
   **directly** — 403 (origin, step 1), 429 (limiter, nothing written), 400 (unknown `action`),
   500 (render/DB):

| `action` | Guard (D24) | Effect | Response |
| --- | --- | --- | --- |
| `continue` | **none** — always means "record the identifier and enter `credential`", from `identifier` *or* `credential` *or* `consent` alike (this is what makes re-entry from A5 converge) | `identifier := strings.TrimSpace(r.PostFormValue("identifier"))`; **always** `UpdateSignIn{Identifier: &identifier}` (so the field re-fills on failure), then validate: empty ⇒ `LastError: "identifier_required"`; `len > 254` or a control char ⇒ `LastError: "identifier_invalid"`; otherwise `Step: "credential"`, `Method: "password"`, `Attempts: 0`, `LastError: ""` | 303 `/login` (or **303 `deps.Callback`** when the guarded write finds no row — C4) |
| `verify` | `st.Step == "credential"`, else **stale tab** ⇒ 303 to the current step's URL, row untouched | `if !h.deps.LoginLimiter.Allow(loginKey(tenant.ID, st.Identifier))` ⇒ **no row write at all**, `Retry-After: 300` + `terminalError(429, "slow_down", "Too many attempts. Please wait a few minutes and try again.")`. Otherwise `password := r.PostFormValue("password")`; `subject, err := Credentials.VerifyPassword(...)`; see the three-way branch below | 429, or 303 `/login`, or 303 `/consent`, or **303 `deps.Callback`** when a guarded write finds no row (C4) |
| anything else (incl. the removed `change`) | — | — | `terminalError(400, "invalid_request", …)` |

   **The limiter answers 429 directly from the POST** (F1): nothing is written, so there is no state
   to re-submit and no `rate_limited` code to go stale — the old design persisted
   `last_error_code="rate_limited"` and would then have 429'd *forever* after the window expired.
   `rate_limited` is **not** a key in either error map (N2).

   **Write-time not-found — every guarded write branches on it (added 2026-10-28, C4).** The row
   can be consumed *between* the read (step 2) and the write: another tab completes it, it expires,
   or the purge deletes it. §5.5 specifies that a guarded UPDATE affecting **0 rows** returns
   `ErrAuthRequestNotFound`, but the dispatch table above had no branch for it — so `continue`,
   the `verify` failure write and `SetSignInProof` would all have fallen through to a **500**. The
   branch is mandatory on **all three**:

   ```go
   if err := h.deps.SignIn.UpdateSignIn(ctx, t, st.ID, patch); err != nil {
       if errors.Is(err, opstorage.ErrAuthRequestNotFound) {
           // The request was consumed/expired/purged under us. Same treatment
           // D29 already gives `finalize`: the engine's callback resolves
           // whatever state the row is in now (done ⇒ redirect to the client;
           // gone ⇒ the engine's own error) — never a 500 from flows.
           http.Redirect(w, r, h.deps.Callback(ctx, st.ID), http.StatusSeeOther)
           return
       }
       return h.terminalError(w, r, 500, "server_error", tryAgain)
   }
   ```

   The alternative — `terminalError(404, "invalid_request", "This sign-in link is invalid or has
   expired.")` — is rejected: it would tell a user their link is dead when the truth is that *they
   already finished it in another tab*, and D29 already chose the Callback treatment for exactly
   this sentinel. Pinned by **U59**.

   **`verify` result — three branches, never two (D27):**

   ```go
   if deps.Credentials == nil { return h.terminalError(w, r, 500, "server_error", tryAgain) } // D32
   subject, err := deps.Credentials.VerifyPassword(ctx, tenant.ID, st.Identifier, password)
   switch {
   case err == nil:
       // SetSignInProof{Subject: subject, AMR: []string{"pwd"}, AAL: 1,
       // AuthTime: time.Now(), NextStep: "consent"}; 303 /consent
   case errors.Is(err, directorycontract.ErrInvalidCredentials):
       // UpdateSignIn{Attempts: st.Attempts + 1, LastError: "invalid_credentials"}; 303 /login
   default:
       // directory outage / unexpected error: NO attempt increment, NO proof,
       // NO step change — terminalError(500, "server_error", "Something went wrong. Please try again.")
   }
   ```

   The generic copy is `a2ErrorCodes["invalid_credentials"]` = "Email or password is incorrect."
   (V2: constant, never echoes the identifier — U37).

   **Both write branches apply the C4 rule above**: `SetSignInProof` (success) and `UpdateSignIn`
   (bad password) each branch on `errors.Is(err, opstorage.ErrAuthRequestNotFound)` ⇒
   `303 deps.Callback` before anything else; a real DB error still ⇒ 500 with **no** attempt
   increment. The limiter path never writes at all, so it has nothing to branch on.

**`loginGET` error-copy selection (D26, N2):** there is **one map per step** — `a1ErrorCodes` and
`a2ErrorCodes` — and the single pre-split `loginErrorCopy` map is **deleted**, so a stale
`invalid_credentials` never appears on A1 and a stale `identifier_invalid` never appears on A2:
Every reference below uses these two names; nothing else may call a `loginErrorCopy`.

```go
var a1ErrorCodes = map[string]string{ // step "identifier"
	"identifier_required": "Enter your email or username.",
	"identifier_invalid":  "Enter a valid email address.", // set only by the length/control-char rule
}
var a2ErrorCodes = map[string]string{ // step "credential"
	"invalid_credentials": "Email or password is incorrect.",
}
```

**`GET /consent`** (`consentGET`):

1. Load state with the same guards as `loginGET` steps 1–4; unknown/expired ⇒ 404 error page.
2. `st.Done` ⇒ 303 `Callback`.
3. `promptHas(st.Prompt, "none")` ⇒ 303 `Callback` (D28 — same guard as `loginGET`).
4. `st.Step != "consent"` **or** `st.Subject == ""` ⇒ 303 `/login` (deny-closed: no consent page
   without a proven subject).
5. `!needsConsent(st)` ⇒ `finalize(r, st)` (D20 — no gratuitous hop when consent is remembered).
6. Render A5. The literal **must match `ConsentPage` (§5.8) field for field** — an earlier draft of
   this step used `ClientName`/`Identifier`/a string `ReenterLink`, none of which exist (R2):

   ```go
   return h.page(w, r, "consent", consentTitle(st.ClientName), ui.ConsentPage{
       Action:         publicPath(r, "/consent", r.URL.RawQuery),
       ReenterLink:    ui.Link{Href: publicPath(r, "/login", r.URL.RawQuery+"&reenter=1"), Text: "Switch"},
       IdentifierText: "Signed in as " + st.Identifier,
       Scopes:         scopeRows(st.Scopes), // → ui.ConsentScopes (R8)
       Allow:          ui.Button{Label: "Allow", Variant: "primary", Type: "submit",
           Name: "action", Value: "allow"},
       Deny:           ui.Button{Label: "Deny", Variant: "secondary", Type: "submit",
           Name: "action", Value: "deny"},
   })
   ```

   `ConsentPage` deliberately carries **no** client-name field (§5.8): the display name reaches the
   page only as `ui.Page.Title` through `consentTitle` (D12), so it renders exactly once, in
   `shell-auth`'s `<h1>` — U26 asserts *that*, not a body field. `scopeRows(scopes []string)
   ui.ConsentScopes` maps every requested scope through the static `scopeCopy` (D13): known scopes
   get their copy, unknown ones keep the raw name with an empty description and are **never
   dropped** (U27).

**`POST /consent`**: id from `r.FormValue("authRequestID")` and `action := r.PostFormValue("action")`
(same rule as R7); `sameOrigin` ⇒ 403 (D6). **State load (N6):** `st` comes from the same load as
`consentGET` step 1 — the **C5 split** (`id == ""` or `ErrAuthRequestNotFound` ⇒ the 404 copy; nil
store or any other error ⇒ `terminalError(500, …)`) — and the `allow`/`deny` branches below run
**only after a successful load**. Dispatch:
- `allow` ⇒ `finalize(r, st)` — **no step guard**: a stale tab replaying `allow` after the request
  completed hits `ErrAuthRequestNotFound` and is redirected to the callback like every other
  already-completed tab (D24/D29).
- `deny` ⇒ `loc, err := DenyAuthRequest(ctx, tenant, id, "user_denied")`;
  `errors.Is(err, opstorage.ErrAuthRequestNotFound)` ⇒ `terminalError(404, …)` (no `redirect_uri`
  left to build a redirect from — D29); any other err ⇒ terminal 500; success ⇒ `303 loc`
- else ⇒ 400

**`needsConsent`** (D8):

```go
if promptHas(st.Prompt, "consent") { return true }
if h.deps.Grants == nil { return true } // N4: deny-closed, matches the Deps comment (D32)
ok, err := h.deps.Grants.GrantCovers(ctx, st.Subject, st.ClientID, st.Scopes)
if err != nil {
	h.deps.Log.ErrorContext(ctx, "flows: grant lookup failed; asking for consent", "error", err)
	return true // safe direction: asking can never grant something the user did not see
}
return !ok
```

**`finalize`** (D17):

```go
authTime := time.Now()
if st.AuthTime != nil {
	authTime = *st.AuthTime
}
acr := "" // achieved ACR is the engine default for password-only; 032d computes it from policy
err := h.deps.SignIn.SetAuthRequestAuthorized(ctx, st.Tenant, st.ID, st.Subject, st.AMR, acr, st.AAL, authTime, h.deviceInput(r))
if errors.Is(err, opstorage.ErrAuthRequestNotFound) {
	// Another tab completed this request first (D29) — not an error: follow it
	// to the callback, which answers with the issued code or a terminal error.
	err = nil
}
if err != nil {
	return h.terminalError(w, r, 500, "server_error", tryAgain) // D32: buffered render, no partial body
}
http.Redirect(w, r, h.deps.Callback(ctx, st.ID), http.StatusSeeOther)
```

`st.Tenant` (not a fresh context lookup) is the tenant the row was read under — one source of truth
for the whole request.

**`sameOrigin`** (D6-A/A1 — **rewritten 2026-10-28, C1 BLOCKER**). `Origin` carries a *full origin*
(`https://app.test`, `https://app.test:8443`), never a bare host, so it must be **parsed** and its
host compared against `r.Host` (which carries `:port` when non-default). The previous sketch
compared the raw header to a host-only string and would have rejected every real POST:

```go
// sameOrigin reports whether this POST came from our own origin (D6).
// Deny-closed: missing, unparsable or cross-origin ⇒ false ⇒ 403.
// No helper does string surgery — url.Parse does the parsing (C1).
func sameOrigin(r *http.Request) bool {
	raw := r.Header.Get("Origin")
	if raw == "" {
		raw = r.Header.Get("Referer") // full URL — parsed exactly the same way
	}
	if raw == "" {
		return false // neither header present ⇒ reject (U8)
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return false // "null", opaque or non-URL values ⇒ reject (U9)
	}
	return strings.EqualFold(u.Host, r.Host) // host incl. port (U10, U10b)
}
```

Rules, all normative:

| Case | Result | Why |
| --- | --- | --- |
| `Origin: https://app.test`, `r.Host = app.test` | **proceed** | U10 — the control |
| `Origin: https://app.test:8443`, `r.Host = app.test` | **403** | U10b — a different port is a different origin; both sides carry the port when non-default |
| `Origin: http://app.test`, `r.Host = app.test` | **proceed** | U10d — **scheme is deliberately not compared** (D6-A1): TLS termination makes `r.TLS` unreliable, and a same-host downgrade is not a CSRF vector |
| `Origin: null` (sandboxed iframe / `file://`) | **403** | `url.Parse("null")` yields an empty `Host` — rejected by the `u.Host == ""` guard, not "naturally" |
| `Origin: https://evil.test` | **403** | U9 — host mismatch |
| no `Origin`, `Referer: https://app.test/login?…` | **proceed** | U10c — the fallback path |
| neither header | **403** | U8 |

There is **no** `hostOnly` / `refererHost` helper — they existed only in the broken sketch and are
deleted, not reimplemented. `sameOrigin` runs as step 1 of `loginPOST` **and** `consentPOST`, before
any row is read.

**`terminalError`** (D15; **render is buffered — R11**; **exit link live-aware — §8 Q7 = A**): build
the body first, then commit the status, so a template failure can never leave a half-written response
behind. The exit href is `/login?authRequestID=<id>` when a live id is in scope (query or form body),
empty otherwise — and the no-exit variant is used where the id cannot resolve to a step:

```go
func (h *handler) terminalError(w http.ResponseWriter, r *http.Request, status int, code, desc string) {
	h.renderError(w, r, status, code, desc, exitURL(r, r.FormValue(queryParam)))
}

// terminalErrorNoExit: load failures and unusable rows — the id in scope has
// no step to return to, so the exit link would loop (032c §8 Q7).
func (h *handler) terminalErrorNoExit(w http.ResponseWriter, r *http.Request, status int, code, desc string) {
	h.renderError(w, r, status, code, desc, "")
}

func exitURL(r *http.Request, id string) string {
	if id == "" {
		return ""
	}
	return publicPath(r, "/login", url.Values{queryParam: {id}}.Encode())
}

func (h *handler) renderError(w http.ResponseWriter, r *http.Request, status int, code, desc, signInURL string) {
	var buf bytes.Buffer
	if err := h.tmpl.ExecuteTemplate(&buf, "error.html", map[string]any{
		"Error": code, "Description": desc, "SignInURL": signInURL,
	}); err != nil {
		http.Error(w, "error", http.StatusInternalServerError) // nothing written yet
		return
	}
	hdr := w.Header()
	hdr.Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write(buf.Bytes())
}
```

Never reflects request input: `code` and `desc` come from this file's own constants, never from
`r`. The one request-derived value in the page is the `authRequestID` the server itself loaded the
row by (Q7/U57) — it cannot name anything the caller did not already address.

`terminalErrorNoExit` call sites (complete — every one is an id that cannot resolve): `loadSignIn`'s
five branches (empty id, nil store, missing tenant, `ErrAuthRequestNotFound`, other load error),
`loginGET`'s expired 404 / non-`password`-method 404 / unknown-step 404 (each re-`GET`s into the
same page), `loginPOST`'s expired 404, and `DenyAuthRequest`'s not-found 404. Everything else keeps
`terminalError` (origin 403, unknown action 400, limiter 429, and the server-fault 500s on a row
that did load — all resolve to a real step).

**`SignInURL` is now load-bearing — §8 Q6 = A (2026-10-28), amended by §8 Q7 = A.**
`flows/templates/error.html` is **Modified** in this slice to consume it; the current template is a
bare `<html>` with no stylesheet, no header, no footer and **no links at all**, which is why D14's
original "the footer already says Contact your administrator" rationale was false (R5). The addition
is exactly one exit line, wrapped so an empty URL omits the anchor entirely (no `href=""` self-loop):

```html
{{if .SignInURL}}<p><a class="a-link" href="{{ .SignInURL }}">Back to sign in</a></p>{{end}}
```

`a-link` already exists — `libs/ui/templates/components/actions.html:3` (`{{define "a-link"}}`) and the `.a-link` rule in `components.css`; the anchor is a plain
in-document link (no `hx-` attribute), so it survives the CSP/Trusted-Types posture unchanged. The
`025b` D2/D3/D4 family this does **not** render is recorded as M5.1-owned debt in §7 risk 7.

**`handleAccount`** (D22): replace
`http.Redirect(w, r, "/login?next="+r.URL.Path, http.StatusFound)` with
`http.Redirect(w, r, "/error?error=login_required&error_description=Sign%20in%20first.", http.StatusFound)`
(uses `issuer.PathPrefixFromContext(r.Context())` as the prefix). No `next=` survives anywhere in
`flows`.

**`handleError`** (R9 — newly user-visible because D22 points at it): it currently writes
**HTTP 200**. It must set an explicit status before the buffered render — `401` when
`error=login_required`, `400` for every other (or absent) `error` — so an error document is never
a `200 OK`. It renders through the same buffered helper as `terminalError` — with an **empty**
`SignInURL` (§8 Q7: `/error` carries no id, so an exit link there would loop back to itself).

**`handleRecover`** (D14): replace the JSON `httperr.Write(...)` with the same `terminalError`
helper at HTTP 501 and `error=recovery_unavailable`, description
"Password recovery is not available yet — contact your administrator."

### 5.8 `libs/ui` — the two pages

**New file `libs/ui/partial.go`** (options D23-A — the missing half of `020b` §3.2):

```go
// RenderPartial renders a named component partial (a-input, a-password, …)
// into template.HTML so a page can compose it into a Field.Body. Before this
// the only way to fill Body was to inline raw markup (gallery_test.go:123).
// Same mechanics as Render: a Clone of the parsed base, written to a buffer,
// so an error returns before anything reaches the client.
func RenderPartial(name string, data any) (template.HTML, error) {
	if _, ok := base.Lookup(name); !ok {
		return "", fmt.Errorf("ui: unknown partial %q", name)
	}
	var buf bytes.Buffer
	if err := base.Clone().ExecuteTemplate(&buf, name, data); err != nil {
		return "", err
	}
	return template.HTML(buf.String()), nil
}
```

**New file `libs/ui/pages.go`** — data types next to their templates (D1). Every component is
**pre-built in Go**: the FuncMap has exactly two functions (`asset`, `t` — no `dict)`, Go templates
cannot invoke a partial with a non-literal name, and building the structs in Go keeps both ends
compile-checked (D23).

```go
// LoginPage is the A1/A2 sign-in data (021a §A1/§A2). Step decides which of
// the two forms renders; the other fields stay zero.
type LoginPage struct {
	Step            string // "identifier" (A1) | "credential" (A2)
	Action          string // the public POST URL (D3)
	ReenterLink     Link   // GET → /login?…&reenter=1 (D25) — A2's "Not you?"
	IdentifierText  string // A2: the submitted identifier, shown as static text
	IdentifierField Field  // A1: label + Body=RenderPartial("a-input", …) (error lives inside a-input)
	PasswordField   Field  // A2: label + Body=RenderPartial("a-password", …)
	Summary         FormSummary // A2 only (invalid_credentials)
	Submit          Button // name="action", value "continue" | "verify"
}

// ConsentPage is the A5 data (021a §A5). It deliberately carries no client
// name: the h1 is the shell's `{{t .Title}}`, and flows already built the
// title from display_name (D12) — repeating it in the body would duplicate
// the heading (032c §9 F23).
type ConsentPage struct {
	Action         string // the public POST URL (D3)
	ReenterLink    Link   // GET → /login?…&reenter=1 (D25) — A5's [Switch]
	IdentifierText string // "Signed in as alice@acme.test"
	Scopes         ConsentScopes
	Allow          Button // name="action" value="allow"
	Deny           Button // name="action" value="deny"
}
```

**Composition rule:** a field's `Error` is carried by the *control* (`Input.Error` /
`PasswordInput.Error`), never by `Field.Error` — `a-input` and `a-field` both render
`<p class="a-error" id="{ID}-error">`, and setting both would emit duplicate element ids.
`a-input-wrap` gets `is-invalid` from the control, exactly as `gallery.html:55` does.

**New templates** (component partials only — no hand-rolled markup, no page-scoped stylesheet: `020c` **S3** asset hashing; no inline `style="…"` attributes: `020a` §8.4):

`libs/ui/templates/pages/login.html`
```gotemplate
{{define "login"}}
<form class="a-form" method="post" action="{{.Data.Action}}">
{{if eq .Data.Step "identifier"}}
  {{template "a-field" .Data.IdentifierField}}
{{else}}
  <p class="a-identity">{{.Data.IdentifierText}} {{template "a-link" .Data.ReenterLink}}</p>
  {{template "a-field" .Data.PasswordField}}
{{end}}
{{template "a-button" .Data.Submit}}
{{if .Data.Summary.Errors}}{{template "a-form-summary" .Data.Summary}}{{end}}
</form>
{{end}}
```

`libs/ui/templates/pages/consent.html`
```gotemplate
{{define "consent"}}
<p class="a-identity">{{.Data.IdentifierText}} {{template "a-link" .Data.ReenterLink}}</p>
<p>This application will be able to:</p>
{{template "a-consent-scopes" .Data.Scopes}}
<form class="a-form" method="post" action="{{.Data.Action}}">
  {{template "a-button" .Data.Allow}}
  {{template "a-button" .Data.Deny}}
</form>
{{end}}
```

Both pages rely on `shell-auth` for `<h1>` (`{{t .Title}}`), skip link, header and the help footer —
the pages must **not** render a second `<h1>` (rule C3) and must **not** render their own help slot.
The summary sits after the submit button because that is where `021a` §A2 draws it.

`render.go` builds the shell wrapper:

```go
// page renders one auth page through shell-auth. Any error (missing nonce,
// unknown partial, branding failure) becomes a terminal 500 — ui.Render
// buffers, so nothing partial is ever written (D32).
func (h *handler) page(w http.ResponseWriter, r *http.Request, name, title string, data any) error {
	eff, _ := tenantconfig.EffectiveFromContext(r.Context())
	brand, err := ui.BrandingFrom(eff) // zero Effective ⇒ ui.DefaultBranding()
	if err != nil {
		return err
	}
	return ui.Render(w, "shell-auth", name, ui.Page{
		Title: title, Branding: brand, Nonce: ui.NonceFromContext(r.Context()),
		Data: data,
		Nav:  ui.NavState{Base: issuer.PathPrefixFromContext(r.Context()), Current: navCurrent(name)},
	})
}

// navCurrent maps the *template define* name to the tenant-relative route
// shell-auth gates its links on. It is NOT the file name: ui.Render resolves
// the page with base.Lookup(name), and `{{define "login"}}` lives in
// templates/pages/login.html (R1 — passing "login.html" ⇒ ErrUndefinedPage).
func navCurrent(name string) string {
	switch name {
	case "login":
		return "/login"
	case "consent":
		return "/consent"
	default:
		return "" // no shell link is marked current for an unknown page
	}
}

// publicPath builds a browser-facing URL for a tenant-relative route, using
// the prefix mount put on the context (D3) — never r.URL.Path, which mount may
// have stripped.
func publicPath(r *http.Request, route, query string) string {
	p := issuer.PathPrefixFromContext(r.Context()) + route
	if query != "" {
		p += "?" + query
	}
	return p
}
```

`navCurrent` is keyed by the **`{{define}}` name**, not the file name (R1): `login → "/login"`,
`consent → "/consent"` — this is what makes `shell-auth`'s conditional links behave (hide "Back to
sign-in" on `/login`, show both on `/consent`).

**`flows` builds the page data — both steps, complete literals.** `LoginPage` has exactly the nine
fields of §5.8 and every one is set below; nothing here is left to taste (R1, R3).

**A1 — `step == "identifier"`:**

```go
inputBody, err := ui.RenderPartial("a-input", ui.Input{
	ID: "identifier", Name: "identifier", Value: st.Identifier,
	Autocomplete: "username webauthn", Required: true,
	Error: fieldErr, Invalid: fieldErr != "",
})
if err != nil { return h.terminalError(w, r, 500, "server_error", tryAgain) }
return h.page(w, r, "login", "Sign in", ui.LoginPage{
	// N1: the DISPLAY step, never st.Step. loginGET step 6 renders A1 from any
	// non-done row (reenter=1 from credential/consent), and the template picks
	// its half with `eq .Data.Step "identifier"` — passing st.Step there would
	// render the password half with an empty PasswordField (D25/U20/U45).
	Step: "identifier",
	Action: publicPath(r, "/login", r.URL.RawQuery),
	IdentifierField: ui.Field{
		ID: "identifier",
		Label: identifierLabel, // Q4 fixed default "Email or username"
		Required: true, Body: inputBody,
	},
	Submit: ui.Button{Label: "Continue", Variant: "primary", Type: "submit",
		Name: "action", Value: "continue"},
})
```

where `identifierLabel` is a package constant — `// "Email or username" — Q4's fixed default;
Q4=B (rejected 2026-10-28) would make it per-tenant later.` and `fieldErr` is `a1ErrorCodes[st.LastError]` (D26: only
`identifier_required` / `identifier_invalid` reach A1).

**A2 — `step == "credential"`** (the `{{else}}` half of the template — the branch A1 never takes):

```go
pwBody, err := ui.RenderPartial("a-password", ui.PasswordInput{
	ID: "password", Name: "password", Autocomplete: "current-password",
	Required: true,
})
if err != nil { return h.terminalError(w, r, 500, "server_error", tryAgain) }
var summaryErrors []ui.FieldError
heading := ""
if st.LastError == "invalid_credentials" {
	heading = "We couldn't sign you in"
	summaryErrors = []ui.FieldError{{ID: "password", Message: a2ErrorCodes["invalid_credentials"]}}
}
return h.page(w, r, "login", "Sign in", ui.LoginPage{
	Step: "credential", // N1: display step, pinned — loginGET step 8 only reaches here when st.Step == "credential"
	Action: publicPath(r, "/login", r.URL.RawQuery),
	IdentifierText: st.Identifier, // D7 — display only; NULLed with the proof (Q1=B)
	ReenterLink: ui.Link{
		Href: publicPath(r, "/login", r.URL.RawQuery+"&reenter=1"),
		Text: "Not you?",
	},
	PasswordField: ui.Field{ID: "password", Label: "Password", Required: true, Body: pwBody},
	Summary:      ui.FormSummary{Heading: heading, Errors: summaryErrors},
	Submit: ui.Button{Label: "Sign in", Variant: "primary", Type: "submit",
		Name: "action", Value: "verify"},
})
```

Rules that make this literal unambiguous:

- **A2 never sets a control-level error.** `invalid_credentials` renders only in `Summary`
  (`LoginPage.Summary` is documented "A2 only"); `identifier_invalid` on A2 is dropped outright —
  U48 asserts both halves. `a-form-summary` emits an empty `<h2>` when `Heading` is `""`, so
  `heading` and `Errors` are set together (all-or-nothing) — the summary block is absent unless
  there is something to say.
- **`PasswordInput.Value` is never set** (U50): the password exists only in the POST body.
- **`ReenterLink` is a `ui.Link`, not a URL string** (R2) — the same shape A5's `[Switch]` uses.
- `a-form-summary` renders each error as `<a class="a-link" href="#{ID}">`, so `FieldError.ID`
  must be the control id (`"password"`), which `a-password` provides as `id="password"`.
- `Submit.Value` is `"verify"` on A2 and `"continue"` on A1 — the dispatch key the POST branches on.

### 5.9 Wiring

| File | Change |
| --- | --- |
| `modules/authn/authn.go` | `flowsHandler = ui.SecurityHeaders(flows.Handler(flows.Deps{ … existing …, Credentials: deps.Credentials, SignIn: store, Grants: sessions }))` — `sessions` (`session.New(...)`, line ~117) already satisfies `GrantCovers` after §5.6. `store` (`opstorage.New(...)`) satisfies `SignInStore`. |
| `modules/authn/authn.go` | `Deps` gains `Credentials directorycontract.CredentialVerifier` (optional; nil ⇒ deny-closed, mirroring `Subjects`). |
| `cmd/asmita/authn.go` | `authn.Deps{ …, Credentials: directory.NewCredentialVerifier(tenantPool) }` beside `Users: directory.NewSubjectResolver(tenantPool)` (line 45). |
| `cmd/asmita/authn.go` | seed clients gain `DisplayName` (e.g. `DisplayName: "Asmita Basic"`) for the three fixture clients. |
| `modules/authn/authn.go` `Seed` | `SeedClient.DisplayName string`; INSERT column list + value; still `ON CONFLICT DO NOTHING`. |
| `modules/authn/authn.go` `SeedClient` | new field, documented as "the name the consent screen shows (021a §A5); empty ⇒ generic copy". |
| `modules/authn/internal/flows/consent.go` | `consentTitle(clientName string) string` → `"{display_name} wants access"`, or `"An application wants access"` when empty — **never the raw `client_id`** (D12). The result is the `ui.Page.Title`, i.e. the `<h1>`. |
| `modules/authn/go.mod` | `require github.com/VinodAtwal/Asmita/libs/ui v0.0.0-…` + `replace … => ../../libs/ui` (new module edge: `authn → libs/ui`; no new **external** dependency — STRUCTURE §5 unchanged). |
| `docs/STRUCTURE.md` | record the `modules/authn → libs/ui` edge in the dependency inventory if §5 lists module→lib edges. |

### 5.10 Files touched (complete)

**Created** — `libs/ui/pages.go`, `libs/ui/partial.go`, `libs/ui/templates/pages/login.html`,
`libs/ui/templates/pages/consent.html`,
`modules/authn/internal/opstorage/signin.go` (the `SignInStore` implementation — new file, C11),
`modules/authn/internal/ratelimit/ratelimit.go`,
`modules/authn/internal/flows/{signin.go,consent.go,render.go}`,
`modules/authn/migrations/000009_authn_signin_steps.{up,down}.sql`.

**Modified** — `modules/authn/internal/mount/mount.go`,
`modules/authn/internal/issuer/issuer.go`,
`modules/authn/internal/opstorage/{authrequest.go,models.go}` (method edits + new seam + the D29
`authReq` flag on `notFoundError`),
`modules/authn/internal/session/grants.go`,
`modules/authn/internal/flows/{handler.go,interfaces.go}`,
`modules/authn/internal/flows/templates/error.html` (**§8 Q6 = A — one exit line, wrapped in
`{{if .SignInURL}}` per §8 Q7 = A**, `<a class="a-link" href="{{ .SignInURL }}">Back to sign in</a>`,
§5.7),
`modules/authn/internal/saml/handlers.go` (import only),
`modules/authn/{authn.go,go.mod,go.sum}`,
`libs/ui/static/components.css` (D33 amendments **A5/A6** — verbatim in §13),
`cmd/asmita/authn.go`,
`docs/STRUCTURE.md` (if applicable).

**Deleted** — `modules/authn/internal/flows/templates/login.html`,
`modules/authn/internal/saml/ratelimit.go`.

---

## 6. Test plan (enumerated — every assertion named)

### 6.1 Unit (`modules/authn/internal/flows/signin_test.go`, `consent_test.go`; `opstorage` tests)

| # | Assertion |
| --- | --- |
| U1 | `GET /login` with no `authRequestID` → HTTP 404, `error.html` body, **no** `<form>` |
| U2 | `GET /login` unknown id → body byte-identical to U1 (single message ⇒ no existence oracle) |
| U3 | `GET /login` expired row (`expires_at` past) → same 404 body |
| U4 | `GET /login` `step=identifier` → 200, `name="identifier"`, **no** `name="password"`, `autocomplete="username webauthn"`, exactly one `<h1>`, `action="/t/acme/login?authRequestID=…"`, `Nav.Base="/t/acme"` |
| U5 | `GET /login` `step=credential` → 200, `type="password"`, `autocomplete="current-password"`, identifier line equals `st.Identifier`, "Not you?" link present |
| U6 | `GET /login` `done=true` → 303 to `deps.Callback` |
| U7 | `GET /login` `step=consent` → 303 to `/t/acme/consent?authRequestID=…` |
| U8 | `POST /login` with **no** `Origin` and **no** `Referer` → 403, row unchanged |
| U9 | `POST /login` with `Origin: https://evil.test` → 403, row unchanged; **also** `Origin: null` → 403 and `Origin: not-a-url` → 403 (unparsable / empty host, C1) |
| U10 | `POST action=continue` with `Origin: https://app.test` and `r.Host = app.test` → proceeds (the control for U8/U9) |
| U10b | `Origin: https://app.test:8443` against `r.Host = app.test` → **403** (port mismatch is a different origin, C1) |
| U10c | no `Origin`, `Referer: https://app.test/login?authRequestID=…` → proceeds (the fallback path, C1) |
| U10d | `Origin: http://app.test` against `r.Host = app.test` → proceeds — pins **D6-A1**: scheme is deliberately not compared (C1) |
| U11 | `POST action=continue` empty identifier → 303 → re-GET shows `FieldError` copy; row `step=identifier`, `last_error_code=identifier_required` |
| U12 | `POST action=continue` identifier > 254 chars → 303, `last_error_code=identifier_invalid`, value **is** persisted (field re-fills), `step` unchanged |
| U13 | `POST action=continue` valid → row `step=credential`, `method=password`, `attempts=0`, `last_error_code` NULL, `identifier` set; 303 to self |
| U14 | `POST action=verify` wrong password → 303 → re-GET shows generic `a-form-summary`; `attempts+1`; `last_error_code=invalid_credentials`; `subject` still NULL; `step=credential` |
| U15 | `POST action=verify` correct password → 303 to `/consent`; row `subject` set, `amr={pwd}`, `aal=1`, `auth_time` not null, `step=consent`, **`done=false`** |
| U16 | `POST action=verify` where the directory returns a **non**-`ErrInvalidCredentials` error → **500 terminal page**, `attempts` **unchanged**, `last_error_code` unchanged, `subject` still NULL, step unchanged (D27 — a directory outage is never counted as a credential failure, never folded into `invalid_credentials`) |
| U17 | 11 `action=verify` attempts inside the window → the 11th **POST** answers **429** directly with `Retry-After: 300`; the row is **not written at all** (`attempts`, `last_error_code`, `step` unchanged — D9/F1); the 11th attempt inside a *later* window succeeds normally (nothing stale persists) |
| U18 | Same identifier in two tenants → independent counters (limiter key includes tenant) |
| U19 | `loginKey` never appears as a raw identifier anywhere (assert the key ≠ input and is 32 hex chars) |
| U20 | `GET /login?authRequestID=…&reenter=1` from `step=credential` → renders **A1** (not A2) and the row is **byte-identical before/after** (a GET mutates nothing — D25); the subsequent `action=continue` converges back to `step=credential` |
| U21 | `GET /consent` `step=identifier` → 303 to `/login`, **no** A5 markup |
| U22 | `GET /consent` `step=consent` but `subject=""` → 303 to `/login` (deny-closed) |
| U23 | `GET /consent` with covering grant and no `prompt=consent` → 303 to `Callback`, A5 never rendered |
| U24 | `GET /consent` with `prompt=consent` **and** a covering grant → A5 rendered |
| U25 | `GET /consent` with `GrantCovers` returning an error → A5 rendered + error logged |
| U26 | A5's `<h1>` (i.e. `ui.Page.Title`, the return of `consentTitle`) reads `"{display_name} wants access"` when `st.ClientName` is set and the generic sentence when it is empty; `client_id` never appears anywhere in the response body (D12) |
| U27 | A5 scope rows = requested scopes minus nothing: an unknown scope appears with its raw name |
| U28 | `POST action=allow` → `SetAuthRequestAuthorized` called with subject/AMR/AAL from state, then 303 to `Callback` |
| U29 | `POST action=deny` → 303 to `{redirect_uri}?error=access_denied&state=…` (with `&` when the URI has a `?`); row gone (`SignInState` ⇒ `ErrAuthRequestNotFound`); audit row `authn.consent.denied` written |
| U30 | `POST /consent` bad Origin → 403, no state change |
| U31 | `CreateAuthRequest` with `prompt=["none"]` → returns `login_required`, **row count unchanged** |
| U32 | `CreateAuthRequest` with `prompt=["none","profile"]` → returns `invalid_request`, row count unchanged |
| U33 | `SignInState` / `UpdateSignIn` / `SetSignInProof` with a mismatched `tenant_id` → `ErrAuthRequestNotFound` |
| U34 | `UpdateSignIn` with only `Attempts` set → `step`, `identifier`, `method`, `last_error_code` unchanged (round-trip) |
| U35 | `UpdateSignIn` on a `done` row → 0 rows ⇒ `ErrAuthRequestNotFound` |
| U36 | SQL-level: `UPDATE … SET step='bogus'` rejected by `auth_requests_step_check` |
| U37 | Property: for every message in `a1ErrorCodes` ∪ `a2ErrorCodes`, `!strings.Contains(msg, submittedIdentifier)` and `!strings.Contains(strings.ToLower(msg), "unknown user")` |
| U38 | `ui.Render` with an empty nonce → `ui.ErrNonceRequired` (fail-closed render path) |
| U39 | `ui.Render(w, "shell-auth", "login", …)` — the **define name, not the filename** (R1) — returns no error for `Step="identifier"` **and** for `Step="credential"`, from `libs/ui`'s own tests (page is testable in its owning module); `Render(…, "login.html", …)` returns `ui.ErrUndefinedPage` |
| U40 | `shell-auth` link conditions: `Nav.Current="/login"` ⇒ no "Back to sign-in"; `Nav.Current="/consent"` ⇒ both links |
| U41 | `handleRecover` → HTTP 501 **HTML** `error.html` (not JSON), description names "contact your administrator" |
| U42 | `handleAccount` unauthenticated redirect contains **no** `next=` |
| U43 | `promptHas("consent login", "consent")` true; `promptHas("", "consent")` false |
| U44 | `SetAuthRequestAuthorized` sets `step='done'` and NULLs `identifier`, `method`, `last_error_code` |
| U45 | `GET …&reenter=1` from `step=consent` renders A1 and the row still says `step=consent`; `action=continue` from there is accepted (no step guard — D24) and re-enters `credential` |
| U46 | Stale tab: `POST action=verify` on a row at `step=identifier` → **303 to `/login`**, row untouched (D24); same for `action=allow` on a row already `done` → 303 to `Callback` via `ErrAuthRequestNotFound` (D29) |
| U47 | `GET /login` with `prompt=["none"]` on an existing row → **303 to `deps.Callback`**, no HTML form served, row untouched (D28) |
| U48 | A2 error copy: `last_error_code=invalid_credentials` renders on A2; the same code with `step=identifier` renders **no** summary; `identifier_invalid` on A2 renders **no** field error (D26) |
| U49 | `ui.RenderPartial("a-input", …)` returns the control markup; `RenderPartial("nope", …)` returns an error (never a panic) |
| U50 | The password value never appears in `PasswordField` (`PasswordInput.Value` is `""` on every A2 render — the field is never pre-filled) |
| U51 | A5's `[Switch]` href contains `reenter=1` and targets `/login`, **not** `/consent` (F19 — a POST to `/consent?action=change` would 400) |
| U52 | `consentTitle("Acme")` = `"Acme wants access"`; `consentTitle("")` = `"An application wants access"`; neither ever contains `client_id` (D12) |
| U53 | **Classes are real (R6):** every `class="a-…"` token in `templates/pages/login.html` + `templates/pages/consent.html` resolves to a selector in `static/base.css` or `static/components.css` — the test fails on exactly the `a-identity`/`a-form` defect this round caught, and passes for all four (D33/A5/A6) |
| U54 | **`/error` never answers 200 (R9):** `?error=login_required` ⇒ **401**; `?error=access_denied` ⇒ **400**; no `error` param ⇒ **400**; body is HTML, not JSON |
| U55 | **Buffered terminal errors (R11 + N5):** with a `h.tmpl` carrying no `error.html`, `terminalError` contributes **0 bytes from the page buffer** *and* answers a clean `500` with the constant body `"error"` via `http.Error` — i.e. nothing partial ever reaches the client **and** the helper still owns the response end-to-end (both halves asserted; the earlier wording claimed "no status", which the specified fallback does set) |
| U56 | **The error page's exit link is live-request-aware (§8 Q6 = A, amended by §8 Q7 = A):** **(a)** an unknown id (`GET /login?authRequestID=does-not-exist`, also bare `GET /login`) ⇒ 404 whose body contains **no** `Back to sign in` anchor at all — the target would be the same 404, i.e. a loop; **(b)** a live id whose `POST` is refused on origin (403) ⇒ body contains `<a class="a-link" href="/t/{slug}/login?authRequestID=<id>">Back to sign in</a>` — the exit carries the id and resolves to A1 |
| U57 | **`error.html` still carries no user input (Q6, amended by Q7):** the rendered body contains no trace of a crafted `code`/`desc` (the constants only), `/error` (no id in scope) carries **no** exit link, and the live-id exit `href` is `publicPath(prefix) + "/login?authRequestID=" + <the request's own id>` — never request-supplied text beyond the id the server already loaded, proving the line opened no reflection or open-redirect surface |
| U58 | **D21 deny-closed on non-password `method` (C2 + N3):** a row with `step='credential'` and `method` `NULL` **or** `'passkey'` / `'otp'` / `'saml'` (all in-domain values §5.1's CHECK admits — `'totp'` was rejected because the CHECK would refuse the fixture) ⇒ `terminalError(404, …)`, **no** A2 markup served, `attempts` unchanged — never a password fallback; the same row with `method='password'` ⇒ A2 (the positive control) |
| U59 | **Write-time not-found is not a 500 (C4):** load the row, then delete/complete it out-of-band, then fire `action=continue` and the `verify` failure write ⇒ **303 to `deps.Callback`**, not 500 and not the "link invalid" 404 copy; the `SetSignInProof` path is asserted the same way |
| U60 | **Load errors are split (C5):** a `SignInStore` double returning a non-not-found error ⇒ `terminalError(500, "server_error", …)` whose body contains **no** "invalid or expired" copy; a nil store ⇒ the same 500; `ErrAuthRequestNotFound` ⇒ the 404 copy (control) |
| U61 | **The sentinel is narrowed (C8):** `errors.Is(notFoundError{msg: "authn: client x not found"}, ErrAuthRequestNotFound)` ⇒ **false** (and likewise for auth-code/token/key misses), while `errors.Is(notFoundError{msg: "authn: auth request not found", authReq: true}, …)` ⇒ **true** — so a future `flows` call cannot mistake a client/key/code/token miss for "already completed" |
| U62 | **Nil `GrantReader` is deny-closed (N4):** `needsConsent` with `deps.Grants == nil` ⇒ **true** (consent is asked), no panic; with a grant that covers ⇒ false (control) |
| U63 | **`consentPOST` loads state like `consentGET` (N6):** missing id ⇒ 404 copy, `ErrAuthRequestNotFound` ⇒ 404 copy, nil store / other error ⇒ **500** with no "invalid or expired" copy — and the `allow` branch never runs on a failed load |

### 6.2 Integration (DB; `modules/authn` + `cmd/asmita`)

| # | Assertion |
| --- | --- |
| I1 | **Mount gate (the defect that started this)**: with `cfg.LoginStub` unset, `GET /t/{slug}/login?authRequestID=…` returns the A1 page (200), not the engine's 404 |
| I2 | With `cfg.LoginStub` set, the same request still reaches Flows (behaviour-preserving ⇒ conformance unaffected) |
| I3 | **Round trip**: seed tenant + user + password → `GET /authorize` → 302 `/t/{slug}/login` → A1 → A2 → A5 → `allow` → 302 `/authorize/callback` → 302 `redirect_uri?code=` → `POST /oauth/token` → 200 with `id_token` (`amr=["pwd"]`, `auth_time` present) + `access_token` |
| I4 | Second run of I3 with the same subject/client → A5 **not** rendered (grant remembered) |
| I5 | `prompt=none` → 302 directly to the client with `error=login_required&state=…`; no login HTML ever served |
| I6 | `prompt=consent` → A5 rendered even when a grant covers |
| I7 | `action=deny` → client callback carries `error=access_denied`, **no** `code`; `authn.auth_requests` row count is **baseline − 1** (D18 deletes the row in the same tx — corrected 2026-10-28, C12), and a subsequent expiry purge removes **nothing further**; audit row `authn.consent.denied` present |
| I8 | `GET /t/{slug}/login` response carries `Content-Security-Policy` with `nonce-…`, `Trusted-Types`, `X-Content-Type-Options: nosniff`, `Referrer-Policy: no-referrer`, `Cache-Control: no-store`, and CSP contains `frame-ancestors 'none'` (proves the D11 wrap) |
| I9 | Migration `000009` up → down → up replays; the whole migration set still replays up → down → up |
| I10 | PII: after a failed login, the response body contains no submitted password substring and no captured `slog` line contains the identifier or the password |
| I11 | Path mode: A5's form `action` and A2's redirect both carry the `/t/{slug}` prefix end-to-end through `mount` |
| I12 | 11 rapid `verify` POSTs against the live route → exactly one 429 response, `Retry-After` present |
| I13 | **Schema-qualified replay (corrected 2026-10-28, C13):** after the full migration chain, `000009` runs `up → down → up` on its own with a schema-qualified `search_path` (it ALTERs `authn.auth_requests` / `authn.clients`, which `000001` creates — it cannot run alone on a fresh DB), proving idempotency rule 8 |
| I14 | **`prompt=none` read guard**: a row inserted directly with `prompt='none'` and `step='identifier'` → `GET /t/{slug}/login?authRequestID=…` answers 303 to `/authorize/callback`, which redirects to the client with `error=interaction_required`; no A1 markup is served |
| I15 | `libs/ui` is reached for real: the A1/A2/A5 bodies contain `<label class="a-label" for="identifier">` and `<input … autocomplete="username webauthn">` — i.e. the pages render through `shell-auth` + the `a-*` vocabulary, not hand-rolled markup |
| I16 | **The exit link is live-aware on the live route (§8 Q6 = A, re-scoped by §8 Q7 = A):** **(a)** `GET /t/{slug}/login?authRequestID=does-not-exist` ⇒ 404 whose body contains **no** `Back to sign in` link (following a bare `/login` href would loop — the probe that found the contradiction); **(b)** a live id whose `POST /login` is refused on origin ⇒ 403 whose body carries `href="/t/{slug}/login?authRequestID=<id>"`, and following that link answers **200 A1** — the exit actually leads back into the flow |

**I3's fixture** (F15): the tenant, the client and the user-with-a-password come from `authn.Seed`
plus `directory`'s `Provisioner.EnsureSeedUser` (`016` §7.8's conformance recipe) and the same
password-write helper `032a`'s credential tests use. If no reusable helper exists in the test
package, add a **test-only** fixture in the test file — no production code is written for tests.

### 6.3 Non-regression

- `make check` (build + vet + lint + boundary + unit, all modules) exit 0.
- `make test-integration` exit 0 (the existing `cmd/asmita` OP integration tests, which today run
  through the stub-gated login, must still pass — I2 is their explicit form).
- `cd libs/ui && go test -race ./...` exit 0 (new templates are parsed by the init-time `base`).
- `cd libs/ui && go test -tags dev -run TestGalleryAxe .` → `{"violations":[]}` (new pages are not in
  the gallery, but the shared shells/CSP they load are).
- `make docs-links` exit 0.

---

## 7. Consequences, risks and rollback

**Risks.**

1. **The mount-gate fix changes a shared dispatch path** — every authn route flows through it. Mitigated
   by I1/I2 (both postures asserted) and by the fact that the branch body is identical to today's
   inner branch.
2. **A plaintext identifier at rest** (D7, §8 **Q1 = B**) is a deliberate deviation from research
   R3.5. Mitigated: tenant-RLS'd, transient, NULLed on completion, deleted on deny/expiry, never
   logged, never echoed (U37, I10). The amendment to R3.5 is recorded in §8 Q1 rather than in the
   read-only research report; if the user had chosen A instead, §5.5 would drop the `identifier`
   column and A2/A5 would lose the display line — a one-line template change either way.
3. **Rate limiting is per-process.** Two replicas give 2× the limit. Acceptable for one process today;
   `032d` revisits alongside the policy keys (§8 **Q2 = A** — deliberately *no* `authn.login.*` keys
   in this slice).
4. **Two template systems coexist** (`libs/ui` for login/consent, `flows/templates` for
   register/recover/error). Deliberate and bounded: `032e` migrates the rest.
5. **`a-field`'s `Body` composition** was the one place the design could not be resolved from the
   tree alone (`Body` is `template.HTML`, and only a test ever filled it). Options D23-A resolves it with
   `ui.RenderPartial`; if a partial turns out not to exist, the fix is a `020b` component amendment —
   flag it, do not hand-roll the markup.
6. **`a-input` and `a-field` both render `id="{ID}-error"`** — passing an error to both would emit
   duplicate element ids. The composition rule in §5.8 (error lives on the *control*) is mandatory,
   not stylistic.
7. **RECORDED DEVIATION — the `025b` D2/D3/D4 error family is not rendered by this slice (§8
   Q6 = A, 2026-10-28).** Two verified facts were behind it: (a) `flows/templates/error.html` was a
   bare `<html>` with no stylesheet, no header, no footer and **no links at all**, so every terminal
   error and the `/recover` link were dead ends; (b) `025b` **D2/D3** specify full-page
   `a-inline-error 403/404/500` *in the host shell*, and **D4** specifies a `429` as an **in-flow
   panel above the still-visible, submit-disabled form** — none of which this page does.
   **What S2 ships:** fact (a) is **fixed** — `error.html` gains the `Back to sign in` exit line and
   `terminalError`/`handleError` render it buffered with explicit statuses (§5.7), so no user is ever
   stranded (U56 asserts it).
   **What S2 does *not* ship:** fact (b) — the `025b` family itself (a `ui.ErrorPage`, a shared error
   route, `a-inline-error` chrome, the `429` in-flow panel with a submit-disabled form). That is a
   **deviation from an APPROVED document**, not a deferral: `025b` is `APPROVED` (2026-10-20) and
   `UX.6`/`spec.md` is M2.5's stated input. **Owner: M5.1** (the admin console + audit/UX slice that
   renders errors in the host shell). **Pickup point: `docs/designs/UX-design/spec.md` §7 + the
   `025b` D2/D3/D4 rows themselves** — both named in §13 so the handoff spec cannot read as though
   the family were built. Why the deviation is acceptable *now*: AGENTS's priority/scope rule — the
   `025b` error family is **UX.5's** `Done when` and lands in M5.1, M2.5's `Done when` says nothing
   about error rendering, and the blast radius that is real **now** was the missing exit (one line),
   not the shell/branding chrome. Cost of the later pickup: one `libs/ui` page + `LoginPage.InlineError`
   + ~6 tests, and `429` stops being a PRG redirect (it must render the form in place).

**Rollback.** `000009.down.sql` removes every added column (the six on `auth_requests` are unused by
any other code path); the mount branch reverts to its previous two lines; `flows` re-gains
`templates/login.html` from git history; the `libs/ui` pages are additive and inert without a
handler. No data migration, no backfill that cannot be reversed, no external dependency.

---

## 8. Open questions for the user (one at a time, each with a recommended answer)

> Recorded here with the answer as the user gives it (AGENTS.md §8). Each is a *deviation from, or a
> gap in, an approved document* — which is why they are asked rather than decided.
>
> **All six answered by the user 2026-10-28 — every one at its recommended option** ("all question
> goes to the recommended option"): **Q1 = B · Q2 = A · Q3 = A · Q4 = A · Q5 = A · Q6 = A.**
> The resulting changes are applied in this revision (they are recorded *here*, not in the
> `docs/research/` report — research is read-only).
>
> **Approval record (the gate).** After §10.3 (independent `design-critic` → REWORK, C1–C19 applied)
> and §10.4 (confirmation pass → APPROVED WITH CHANGES, N1–N9 applied), the user was asked how to
> close the gate and answered **"Flip to APPROVED, build S2"** in chat on **2026-10-28**. That is the
> explicit approval this document's `Status` records; the build may start.

**Q1 — A2/A5 identifier display (research R3.5 vs approved `021a` §A2/§A5).**
`021a` shows the submitted identifier on A2 and "Signed in as …" on A5; research R3.5 says "hash
only", which cannot render either line.
**Recommended: B — persist it transiently in `authn.auth_requests.identifier`, NULL it in the same
tx as `SetAuthRequestAuthorized`, delete the row on deny/expiry, never log or echo it; amend R3.5.**
(A = follow the research and drop the display line on both pages; C = a flash cookie.)
**Answered 2026-10-28 → B.** *Resulting change:* the identifier is written through the **existing**
`opstorage.UpdateSignIn{Identifier: &identifier}` field (§5.5 — no new seam was ever needed; the
earlier wording here named a `PutAuthRequestIdentifier` method that exists nowhere in the doc, C10)
plus `AuthRequest.Identifier` on the read model and migration `000009`; the four lifecycle rules are
in §5.7, D7 is decided — and the R3.5 amendment is recorded **here** rather than in the read-only
research report.

**Q2 — Rate limiting scope (research OQ1).**
**Recommended: A — timing equalization stays in the directory (`032a`) and `flows` gets one
in-process fixed-window limiter (10 attempts / 5 min keyed on `sha256(tenant‖identifier)`), with **no**
`authn.login.*` tenant-config keys yet** (there is no admin surface until M5.1, and the `Done when`
never mentions throttling). (B = add the keys now.)
**Answered 2026-10-28 → A.** *Resulting change:* D9 stands as written — the limiter is an
implementation detail of `loginPOST`'s `verify` branch (`loginKey` + `LoginLimiter.Allow`, §5.7;
there is no `submitPassword` in this design — N7), and §13 records **no** new `authn.login.*` keys.

**Q3 — A1/A2 alternates and cross-links in S2.**
A1's "or sign in with" (SSO buttons, passkey primer), "Create an account", and A2's "Forgot
password?" — all in `021a`, none of whose targets exist in this slice (`/register`, `/recover`,
`/webauthn` login entry are `032d`/`032e`).
**Recommended: A — omit them in S2** (rendering a link to a 501 is a dead end, and `021a` itself
requires the escape hatches to *work*); `032d`/`032e` add them back as their routes land, and the
shell's own "Forgot your password?" link is made non-broken by D14 in the meantime.
(B = render them now pointing at 501; C = render only the passkey primer and defer the rest.)
**Answered 2026-10-28 → A.** *Resulting change:* §5.4/§5.8 keep A1/A2 bare (no SSO buttons, no
passkey primer, no `Create an account`/`Forgot password?` links); §13 records the `021a` amendment.

**Q4 — A1's identifier label ("tenant-configurable text" per `021a` §A1).**
No `authn.login.identifier_label` key exists in the `libs/tenantconfig` registry, and there is no
admin surface to set one until M5.1.
**Recommended: A — ship the fixed default `"Email or username"` in S2** and register the key with
M5.1's settings page (adding a key whose only writer is SQL today is exactly the "speculative seam"
the scope check asks us to avoid). (B = add the registry key + validator now.)
**Answered 2026-10-28 → A.** *Resulting change:* the label is the package constant
`identifierLabel` in §5.8 ("a literal in `LoginPartial` only" was a wrong pointer — `LoginPartial`
and this decision's D12, which is A5's *client display name*, are unrelated — N7): no registry key,
no validator, no admin surface; §13 records the deferred `authn.login.identifier_label` key as an
M5.1 obligation.

**Q5 — A2's "Stay signed in on this device" checkbox (`021a` §A2, user decision Q4 there).**
There is no first-party browser session yet: the session row is created per-authorization inside
`SetAuthRequestAuthorized`, and nothing reads a cookie at `/authorize`. The checkbox would persist
nothing.
**Recommended: A — omit it in S2** and land it with the session-cookie bootstrap slice, where the
retention window has somewhere to live. (B = render it now and persist a preference column that
nothing reads.)
**Answered 2026-10-28 → A.** *Resulting change:* §5.8's `ConsentPage` literal carries the two
fields + `Allow`/`Deny` submit only (§5.9 is the wiring table — wrong pointer, N7); §13 records the
`021a` amendment (checkbox lands with the session-cookie slice).
**Delivered 2026-11-09 by `033` §5.10/D9:** the sibling slice owns A2's checkbox — it is rendered
in `login.html` (never pre-checked), stored **server-side** on the new
`authn.auth_requests.remember_session` column (additive `000011`; never a cookie, never a hidden
field carried across steps), read at `finalize` where the cookie is minted, and `?remember=1` on the
A2 POST sets it at password success (non-fatal). Persistence means `Max-Age ≈ absolute TTL` on the
session cookie instead of a browser-session cookie; idle/absolute expiry stays authoritative.

**Q6 — Terminal-error rendering: the `025b` conflict (round-2 finding R5; D14/D15 marked pending).**
Two verified facts: `flows/templates/error.html` is a bare `<html>` with **no stylesheet, no header,
no footer and no links at all**, so every terminal error and the `/recover` link are dead ends —
the exact outcome D14 rejects its option C for, under a rationale ("the footer already says Contact
your administrator") that is **false for this template**; and the APPROVED `025b` specifies
**D2/D3 = full-page `a-inline-error 403/404/500` in the host shell** and **D4 = `429` as an in-flow
panel above the still-visible, submit-disabled form**, which the raw page does none of.
- **Recommended: A — ship the dead-end fix now, own the `025b` deviation explicitly.** Add one exit
  line to `error.html` driven by the `SignInURL` key already in the `terminalError` sketch, keep the
  buffered render + explicit 400/401/403/404/429/500 statuses, and record the exact `025b` D2/D3/D4
  mapping as **M5.1-owned debt** in §7 (with `spec.md` named as the pickup point). *Why A:*
  AGENTS's priority/scope rule — `025b`'s error family is **UX.5's** `Done when` and lands in M5.1,
  M2.5's *Done when* says nothing about error rendering, and the blast radius that is real **now**
  is the missing exit (6 lines), not the shell/branding chrome. Cost: ~6 lines, no new page.
- **B — full `025b` conformance in S2.** New `libs/ui/templates/pages/error.html` (`{{define "error"}}`)
  through `shell-auth` using the **already-implemented** `a-inline-error` (`components/feedback.html:39`,
  `components.go:436`), plus `429` rendered as an in-flow panel on A2 with `Button.Disabled: true`
  (`020b` already lists 403/404/500/429 — no new component, no new amendment). Cost: one page,
  `LoginPage.InlineError`, ~6 tests, and the 429 stops being a PRG redirect (it must render the form
  in place) — ~½ day of the slice, two milestones ahead of the schedule UX.5 set.
- **C — as drafted (no exit link, statuses only).** Rejected: ships a front door whose error page is
  a dead end, silently contradicting an approved UX document.

**Answered 2026-10-28 → A.** *Resulting change (all applied in this revision):*
1. `flows/templates/error.html` is **Modified** (§5.10): one exit line — `<a href="{{ .SignInURL }}">Back
   to sign in</a>` — rendered through `Render`'s buffered path with the explicit status already
   mandated by R11 (§5.7 `terminalError`).
2. **D14 and D15 are decided** (no longer "pending"): D14 stays on the `terminalError` path with the
   exit line added, and its rationale is corrected — the old justification ("the footer already says
   Contact your administrator") is **false for this template**, which has no footer; the real
   justification is that the exit line now exists.
3. §7 **risk 7** is rewritten from an open risk into a recorded, owned deviation: `025b` D2/D3/D4
   (full-page `a-inline-error` in the host shell; `429` as an in-flow panel above a submit-disabled
   form) is **not** rendered by this slice; the owner is **M5.1**, pickup point
   `docs/designs/UX-design/spec.md` §7 + `025b` itself.
4. §6 gains **U56**: the rendered error page contains a working `Back to sign in` link whose href
   equals the request's own login URL — i.e. the dead end cannot come back silently.
5. §13's conditional `spec.md`/`025b` row is now **live** (it was gated on Q6 = A).

**Q7 — The I16 ↔ U1 contradiction: what does the terminal-error exit link point at? (found during the S2 build, 2026-10-28).**
Q6 = A shipped `<a href="{{ .SignInURL }}">Back to sign in</a>` with `SignInURL = prefix + "/login"`.
A live probe against the built route then showed the exit is a **loop**: bare `GET /t/{slug}/login`
(no `authRequestID`) answers **404** `error.html` (U1/§5.7 — the id is the required entry point), so
the 404 page's own "Back to sign in" href resolves back to the same 404, forever. This contradicts
U56/I16 as written ("following that link answers 200 A1") — those assertions were drafted before the
id-required mount landed and are **wrong as written**. Three ways out:
- **A — make the exit link live-request-aware.** `terminalError` renders
  `/t/{slug}/login?authRequestID=<id>` when a live id is in scope (query or body), and **omits the
  link entirely** on load-failure errors — absent/unknown/expired id, an unusable `method`/step, and
  `handleError`'s `/error` (no id in scope) — because in each of those the target would loop. One new
  helper (`terminalErrorNoExit`) + ~10 lines; U56/U57/I16 are amended to match (unknown id ⇒ **no**
  link; live id ⇒ link carrying the id, following it answers A1). *Why A: it is the only option that
  makes the exit genuinely lead back into the flow, and it drops the link where a link cannot.*
- **B — keep the bare `/login` href and give `/login` a session-less entry** (render A1 with a
  synthetic, cookie-free request). Bigger blast radius: a new entry mode the engine's authorize
  redirect never produces, an open "start a login with no pending request" surface, and `032d`'s
  MFA/passkey work owns that entry mode anyway.
- **C — drop the exit line entirely** (revert Q6 = A). Rejected: re-opens the dead end Q6 exists to
  close.

**Recommended: A.** **Answered 2026-10-28 ("go with recommendation") → A.** *Resulting change (all
applied in this revision):*
1. `flows/render.go`: `terminalError` gains the live-id exit URL via `exitURL(r, r.FormValue(queryParam))`;
   new `terminalErrorNoExit` renders the same buffered page with an empty `SignInURL`; `error.html`
   wraps the exit line in `{{if .SignInURL}}` so an empty URL omits the anchor (no `href=""` self-loop).
2. `flows/signin.go` / `consent.go`: every load-failure and unusable-row branch switches to
   `terminalErrorNoExit` — `loadSignIn`'s five branches, `loginGET`'s expired / non-`password`-method /
   unknown-step terminal 404s, `loginPOST`'s expired 404, and `DenyAuthRequest`'s not-found 404. Live-id
   errors (origin 403, unknown action 400, limiter 429, server faults on a loaded row) keep `terminalError`
   and therefore carry the id-aware exit.
3. **U56/U57/I16 are amended** (§6.1/§6.2): U56 splits into *unknown id ⇒ no exit link* + *live id ⇒
   exit href carries `?authRequestID=`*; U57 asserts `/error` (no id) carries **no** exit link;
   I16 re-scopes to the same two assertions on the live route.
4. `handleError` (`/error`, D22's redirect target) renders **no** exit link until the session-less
   login entry lands later (a link from `/error` would loop the same way) — noted here so the
   absence is a decision, not a regression.

> **Reopened narrowly by `032ed` (S4d, 2026-11-19).** A15's `Return to …` and A16's `Cancel`
> (`032ed` §10/§11, §18 Q3 = A′) are two exit controls rendered **on** `/error` — each pointing at
> the **stored row's** exact registered `redirect_uri` (byte-matched against the client's
> `redirect_uris`, never a query value) with `error` + `state` and **without** `error_description`.
> Q7's objection (*"any authRequestID in the query is untrusted here"*) does not apply to a
> destination read from server state and allow-listed, so `032c` Q7's answer **stands unchanged for
> every other error branch** — all of them keep `terminalErrorNoExit` (no exit link). One branch,
> one rule: destination from stored state + exact match.

---

## 9. Self-grill (round 1 — `design-grill` answers 1–17 + §2b failure-mode probes)

Run against the first draft. Findings below are numbered **F1…F24**; each carries its disposition
(**applied** / **deferred with reason**).

### 9.1 `design-grill` answers 1–17

| # | Question | Answer |
| --- | --- | --- |
| 1 | Simplest version that still ships A-signin + A-consent? | D4 (mount gate) + `000009` (6 columns) + A1/A2/A5 + `prompt=none`. Everything else in this slice earns its place: `display_name` (a consent screen that cannot name the app is worse than useless), `GrantCovers` (A-consent is a MUST), `SecurityHeaders` (a `032b` obligation), the limiter (a login form with no throttle is a defect **now**). |
| 2 | What breaks if it is wrong? | The front door: 404 in production posture (I1), an impostor authorisation (U15/I3), an open redirect (destination = stored `redirect_uri` only, C2), a `prompt=none` interaction (D19/D28). Each has a named test. |
| 3 | Who owns the data? | `authn.auth_requests` + `authn.clients` = `opstorage`. `flows` never issues SQL (C7/D16); `session.GrantCovers` reads `authn.grants`, which `session` already owns. |
| 4 | Tenancy / RLS execution trace? | **Finding F4** — the draft's SQL had no transaction. Now every method opens `tenancy.Begin(ctx, s.deps.Pool, t)` explicitly (D30), and `GrantCovers` mirrors `ListGrants`. Mismatched tenant ⇒ zero rows ⇒ `ErrAuthRequestNotFound` (U33). |
| 5 | Failure modes enumerated? | See 9.2 P1–P6; F6 (directory outage), F10/F11 (not-found), F12/F13 (nil deps), F1 (stuck 429) all came out of this pass. |
| 6 | Idempotency + transaction shape? | `UpdateSignIn` / `SetSignInProof` are guarded by `NOT done AND expires_at > now()` and treat 0 rows as not-found (U35). `DenyAuthRequest` = select + delete + audit in **one** tx. `SetAuthRequestAuthorized` already is. |
| 7 | Events / audit / outbox? | **Finding F17** — now explicit (D31): step transitions and `SetSignInProof` write neither outbox nor audit (transient state; M2.7 owns `authn.login.*`). One new action, `authn.consent.denied`, in-tx with the delete (D10). |
| 8 | Concurrency / races? | Two tabs racing on `allow`: loser gets `ErrAuthRequestNotFound` ⇒ 303 to the callback instead of a 500 (D29, U46). Concurrent `verify` on a consumed row ⇒ 0 rows ⇒ not-found ⇒ terminal, never `SetSignInProof` (U35). |
| 9 | Security: PII, secrets, deny-closed? | Identifier at rest = **Q1** (asked, not decided). Password never stored/logged/pre-filled (U50, I10). Limiter key hashed (U19). Deny-closed: nil `Credentials`/`SignIn` ⇒ 500 (D32), grant read error ⇒ ask (D8), directory error ⇒ 500 not "verified" (D27), `prompt=none` read guard (D28), no PEP/PDP involved (M3). No new secrets, no config. |
| 10 | Every statement idempotent? | `ADD/DROP COLUMN IF NOT EXISTS`, `DROP CONSTRAINT IF EXISTS`, `DEFAULT`-guarded backfill (§5.1); I9/I13 replay up→down→up and standalone. |
| 11 | Layout / dependency direction? | `flows → opstorage` (types, same module, no cycle), `authn → libs/ui` (workspace lib, `replace` + `go.work`), `cmd/asmita` wires the directory seam. No `internal/` crossing, no import cycle. §1.4. |
| 12 | Seam / default / contract (§0b)? | **Finding F7** — the draft had no such section. §1.4 now states each seam, its default, and why it is **sealed**, plus the contract check (no event/OpenAPI/DB-owner change). |
| 13 | New dependencies? | None external (C13). `internal/ratelimit` is a **move** of code already in the tree; `libs/ui` is already a workspace module. |
| 14 | Minimal diff / speculative code? | Deleted, not duplicated: `flows/templates/login.html`, `saml/ratelimit.go`. Added only what has a caller here — `ui.RenderPartial` (two call sites), `Issuer.PathPrefix` (every auth URL). `logo_uri` explicitly **not** added (D12). |
| 15 | Enumerated tests + verify? | §6 — U1–U63, I1–I16, plus the four non-regression commands in 6.3. |
| 16 | Which milestone? | M2.5 slice S2 (§0.3); the S3/S4 successors are named in §1.2. |
| 17 | What would a fresh implementer still improvise? | Resolved: the `dict`-vs-typed-struct rendering (F2), `Field.Body` composition (F3), the transaction preamble (F4), stale-tab branches (F5), the 429 mechanics (F1), `reenter` (F19), per-step error copy (F21), `Retry-After` = 300, `flows`' three new files and their contents (§5.7), `consentTitle` (§5.9), the I3 fixture (F15). |

### 9.2 Failure-mode probes

| Probe | Result |
| --- | --- |
| **P1 — tenancy/RLS** | **Fail (F4)** → fixed by D30 (explicit `tenancy.Begin` per method) + U33. |
| **P2 — branch equivalence / oracle** | Three gaps: the `action` guard's **else branch was unspecified** (F5) → D24 (303 to the current step); the limiter branch persisted a code that could never clear (F1) → 429 direct; **A5's `[Switch]` posted to `/consent`** (F19) → D25 `reenter` GET links. Remaining branches are equal on all user-visible axes: unknown/expired/wrong-tenant all give one 404 message (U2/U3), format validation is existence-blind by construction (`021a` V2), and the generic credential copy is constant (U37). |
| **P3 — error taxonomy** | Directory outage was folded into `invalid_credentials` (F6) → D27 separates them. `DenyAuthRequest` not-found had no branch (F11) → D29. `ui.Render` failure had no branch (F12) and nil `Credentials` had none (F13) → D32. |
| **P4 — call-site / test feasibility** | `SignInState.ACR` had **no caller** and its reuse would have echoed *requested* as *achieved* (F9) → dropped, `032d` re-adds. `notFoundError` was not `errors.Is`-able (F10) → D29. `ReenterLink`, `consentTitle`, `RenderPartial` all now have a named test (U45/U49/U51/U52). |
| **P5 — read/write validation symmetry** | `prompt=none` was validated **only on write**; a row written before the deploy would have rendered an interactive login, which is precisely what OIDC Core §17.12.1 forbids (F8) → D28 closes the read path by handing the request to the engine, which already knows how to redirect `interaction_required`. |
| **P6 — reconciliation sweep** | The §3 table, §5.7 dispatch, §5.8 templates and §6 tests disagreed in four places: `rate_limited` (F1, F16), `dict` (F2), `action=change` (F19), `loginErrorCopy` name (F21). All now converge on one wording. Also caught: `handleAccount`'s `next=` echo (D22) and the shell's dead `/recover` link (D14). |

### 9.3 Findings

| # | Severity | Finding | Disposition |
| --- | --- | --- | --- |
| F1 | **BLOCKER** | Persisting `last_error_code="rate_limited"` makes the 429 **permanent** — nothing ever clears it, so the GET would 429 forever after the window expired | **applied** — the POST answers 429 directly and writes nothing; `rate_limited` is not a code (D9, §5.7, U17) |
| F2 | **BLOCKER** | Template sketch used `dict`, which is **not** in `libs/ui`'s FuncMap (`asset` + `t` only; `gallery.html` never uses it) | **applied** — pages carry pre-built typed component structs (D23, §5.8) |
| F3 | MAJOR | `Field.Body` is `template.HTML` and nothing can compose a partial into it — the only producer inlines raw markup in a test | **applied** — new decision **D23** (options A/B/C, chosen A): `ui.RenderPartial` |
| F4 | MAJOR | New `opstorage` SQL had no transaction/RLS preamble | **applied** — D30 + the §5.5 preamble (quoting `IsPending`'s shape) |
| F5 | MAJOR | Stale-tab POST guards had no else-branch | **applied** — D24 (303 to the current step, row untouched) + U46 |
| F6 | MAJOR | Directory outage folded into `invalid_credentials` (and counted as an attempt) | **applied** — D27 three-way branch + U16 |
| F7 | MAJOR | No §0b seam/default/contract statement | **applied** — new §1.4 |
| F8 | MAJOR | `prompt=none` validated only on the **write** path | **applied** — D28 read guard + U47/I14 |
| F9 | MAJOR | `SignInState.ACR` had no caller; reusing it would echo *requested* ACR as *achieved* | **applied** — field dropped; `032d` re-adds it (§5.5 comment) |
| F10 | MINOR | `notFoundError` not `errors.Is`-able ⇒ a racing `finalize` would 500 | **applied** — D29 (`Is` method) + U46 |
| F11 | MINOR | `DenyAuthRequest` not-found had no branch in `flows` | **applied** — D29 (404 terminal) |
| F12 | MINOR | `ui.Render` failure handling unspecified | **applied** — D32 (+ why it is safe: buffered) |
| F13 | MINOR | Nil `CredentialVerifier` branch unspecified | **applied** — D32 |
| F14 | NIT | `LoginPage.IdentifierLabel` looked like a dead constant while Q4 is open | **applied** — made a package constant with the Q4 rationale (§5.8 sketch) |
| F15 | MINOR | I3's "user with a password" fixture unspecified | **applied** — named (`EnsureSeedUser` + `032a`'s helper; test-only) |
| F16 | NIT | §3 D9 still described the old 429 mechanics | **applied** — with F1 |
| F17 | MINOR | No outbox/audit stance for step transitions | **applied** — D31 |
| F19 | **BLOCKER** | A5's `[Switch]` and A2's "Not you?" were links posting to the **wrong route** (`/consent?action=change` ⇒ 400; a GET to `/login` on a `credential` row would loop) | **applied** — D25: `reenter=1` GET links, no `action=change` anywhere, no mutation on GET (U20/U45/U51) |
| F20 | MINOR | Shell's "Forgot your password?" link lands on a JSON 501 | **applied** — D14 (HTML error page) + U41 |
| F21 | MINOR | Error copy was not selected per step (a stale `invalid_credentials` could render on A1) | **applied** — D26 + U48 |
| F22 | NIT | `LoginPage.Error`/`FieldError` had no defined mapping | **applied** — folded into D26; error rides the control, never `Field.Error` (duplicate `id` risk) |
| F23 | MINOR | Consent `<p>` repeated the shell's `<h1>` ("…wants access") | **applied** — `ConsentPage` carries no client name; the title *is* the h1 (U52) |
| F24 | NIT | I12 asserted a 429 that could no longer be produced the old way | **applied** — with F1 |

**Numbering note (C18):** the table jumps **F17 → F19** — F18 was never issued (the id was skipped
when F19 was written). No finding is missing, and the gap is deliberately left alone because F19 /
F21 / F23 are cross-referenced from §2 (D25, D26) and §6 (U51).

**Round-1 verdict: REWORK (self)** — three BLOCKERs (F1, F2, F19). All findings applied to the doc;
no unknowns remain that the implementer would have to guess at. A second self-pass (P1–P6 re-run
after the edits) surfaced nothing new — two consecutive clean rounds not yet reached, so round 2
goes to the independent critic.

## 10. Independent critic (round 2 — `design-critic`)

**Status: the formal independent pass HAS run.** Round 2 was first executed as a *fallback* review
by the same agent that wrote the doc — the provider returned *"Free usage limit reached"* on two
launch attempts — which did **not** satisfy the generator-evaluator rule; that pass is preserved
below as §10.1/§10.2 for audit. On **2026-10-28** the independent **`design-critic` agent was
re-run cold against this document** and returned **REWORK — 19 findings (C1 BLOCKER · C2–C5 MAJOR ·
C6–C13 MINOR · C14–C19 NIT)**; all nineteen are applied in this revision and recorded in **§10.3**.
A **confirmation pass (round 2b)** then ran on the changed sections only: it **confirmed all 19
C-dispositions** and returned **APPROVED WITH CHANGES — N1…N9**, all applied in **§10.4**.
Generator ≠ evaluator is satisfied for round 2.

**Method (both passes):** re-verify every load-bearing claim in §5 against the tree (signatures,
template behaviour, CSS class vocabulary, mount wiring, module boundaries) plus a §3↔§5↔§6
consistency sweep. Findings numbered **R1…R12** (fallback) and **C1…C19** (independent pass).

### 10.1 Findings — fallback review (self-run, R1–R12)

| # | Sev | Finding | Evidence | Disposition |
| --- | --- | --- | --- | --- |
| **R1** | **BLOCKER** | `ui.Render`'s third argument is the **`{{define}}` name**, not the file name — `base.Lookup(page)` returns nil for `"login.html"` ⇒ `ErrUndefinedPage` ⇒ every auth page 500s | `libs/ui/template.go:79-82`; the only working call passes `"gallery"` (`gallery_dev_test.go:64`); `templates/pages/gallery.html:1` is `{{define "gallery"}}`; the doc said `"login.html"` at D1, §5.7, §5.8, §6 U39 | **applied** — D1 states the lookup rule, §5.7 keys `navCurrent` by define name, all four literals now pass `"login"` / `"consent"`; U39 reworded |
| **R2** | **BLOCKER** | §5's `ui.ConsentPage{…}` literal does not compile against §5.8's type: no `ClientName`, no `Identifier` (it is `IdentifierText`), `ReenterLink` is `Link` not `string`; **U26** simultaneously asserted a body field §5.8 says must not exist | 032c §5 vs `ConsentPage` (§5.8) | **applied** — consent step 6 rewritten as a complete, compiling literal; U26 re-pointed at `Page.Title`/`consentTitle` |
| **R3** | **BLOCKER** (grill §0/17) | There was **no A2 (`step=credential`) `LoginPage` construction** — only the A1 literal existed, so the implementer had to invent `IdentifierText`, `PasswordField`, `Summary`, `ReenterLink`, and `Submit.Value="verify"` | `grep 'ui.LoginPage{'` → one hit | **applied** — full A2 literal added in §5.8 with its four governing rules (control-level error never set on A2; `PasswordInput.Value` never set; `ReenterLink` is `Link`; `FieldError.ID` must match `a-password`'s id) |
| **R4** | **BLOCKER** | §4.1's state diagram still showed `POST action=change ("Not you?")` — an action D24/D25/F19 deleted ("no `action=change` branch anywhere") | 032c §4.1 vs D25, F19 | **applied** — diagram redrawn with no return arrow; §4.1 gained the explicit no-write-back note |
| **R5** | **MAJOR** | D14-B's rationale is **false**: it rejects option C as *"a dead end on the first screen of the product"* while its own choice — `flows/templates/error.html` — is a bare `<html>` with **no stylesheet, no header, no footer and no links at all**, so it is exactly that dead end. Compounding it, the APPROVED `025b` **D2/D3/D4** specify `a-inline-error` in the host shell and a `429` in-flow panel above the still-visible form, none of which this page does | whole of `modules/authn/internal/flows/templates/error.html`; 032c D14 option C; `025b:73-75` | **resolved 2026-10-28 (§8 Q6 = A)** — the exit line is now specified in §5.7 and §5.10 (`error.html` Modified), D14's false rationale is corrected in §2, D14/D15 are decided in §3, §7 risk 7 records the `025b` deviation as **M5.1-owned**, and U56/U57/I16 assert the exit + no reflection |
| **R6** | MINOR | The new templates name **two classes that do not exist**: `a-identity` (0 matches) and `a-form` (the only `a-form*` rules are `a-form-summary`). `a-form` is not cosmetic — `.a-field`/`.a-input-wrap` are `flex-column` and space only their own children, so a `<form>`'s children would stack with **zero** gap | `032c` template block vs `libs/ui/static/{base,components}.css`; `components.css:501-506`, `:1281-1285` (`.a-gallery__form` solves this today) | **applied** — new decision **D33** (options A/B/C, chosen A) + §1.5 recording `020b` amendments **A5**/**A6** + verbatim CSS in §13 |
| **R7** | MINOR | The POST `authRequestID` source was unspecified: GET says `r.URL.Query().Get`, the existing stub reads `r.Form.Get` (body only), and the form carries it in **both** query and body — the implementer had to guess | `flows/handler.go:104` vs 032c §5.7 | **applied** — `r.FormValue("authRequestID")` specified for both POSTs, GET keeps the query form, with the reason |
| **R8** | MINOR | `scopeRows(st.Scopes)`'s return type was never declared — `ConsentPage.Scopes` is `ui.ConsentScopes` | 032c §5 vs §5.8 | **applied** — signature given: `scopeRows(scopes []string) ui.ConsentScopes` |
| **R9** | MINOR | `handleError` writes **HTTP 200**, and D22 newly redirects `/account` straight to it; `/error`, `/recover`, `/account` were also absent from the §4.2 route map | `flows/handler.go:208-213` | **applied** — explicit 401 (`login_required`) / 400 (otherwise), buffered, plus three route-map rows |
| **R10** | NIT | §4.1 listed `credential → identifier` as an allowed transition while **no S2 handler writes it** (`reenter` is a GET; `continue` always lands on `credential`) | 032c §4.1 vs D24/D25, U20/U45 | **applied** — return arrow removed, note added; the CHECK value stays legal |
| **R11** | NIT | `terminalError` wrote straight into `w` **before** checking the render error, contradicting D32's "buffered, nothing partial ever reaches the client" | 032c §5.7 vs D32 | **applied** — the helper is now specified as buffer-then-commit, with the fallback able to run because nothing was written |
| **R12** | MINOR | **§2 stopped at D15/D23 while §3 runs to D33** — sixteen normative decisions (**D16–D22** and **D24–D32**) carried no option set at all, i.e. they were presented as directives, which is the §2 rule's exact failure mode | `grep '^### D'` → blocks D1–D15, D23, D33 only | **applied** — §2 gained a condensed alternatives/choice/reason row for all sixteen, sourced from §9's dispositions; the first pass listed only D24–D32 and a second sweep caught D16–D22 |

### 10.2 Checked and clean — fallback review (no finding)

`ui.SecurityHeaders` both mints the CSP **and** stores the request nonce (`securityheaders.go:31-41`),
so D11 alone satisfies `Page.Nonce` — and its own doc comment already assigns route-wrapping to
"S2's one-line change", i.e. this slice · `authn → libs/ui` passes `scripts/check-boundaries.sh`
(modules may import `libs/*`) · nothing else in the workspace sets `Content-Security-Policy`, so
there is no header collision · `checkDefines` only reports **duplicate** define names, so adding
`{{define "login"}}`/`{{define "consent"}}` cannot trip it, and a file with no define is skipped ·
`gallery_test.go:327`'s `len(partials) != 46` counts `templates/components/` only, so new `pages/`
files do not break it · `a-consent-scopes` expects `ConsentScopes{Scopes []Scope}` and the page
passes exactly that · `.a-scopes`/`.a-scope*` CSS exists · `flows.Deps.Callback`
(`interfaces.go:38`), `handler.deviceInput` (`handler.go:227`), `handleAccount`'s `?next=`
(`handler.go:221`) all match the doc's citations · `mount.Deps.Issuer` is the concrete
`*issuer.Resolver`, so adding `PathPrefix(slug)` breaks no other implementer · `a-password` already
emits `id`/`name`/`autocomplete`, so `PasswordField.Body` needs no extra markup · `a-input`'s
`type="{{or .Type "text"}}"` makes the identifier field's unset `Type` safe · `shell-auth` renders
`<h1>{{t .Title}}</h1>` and gates its two links on `Nav.Current`, matching `navCurrent` after R1 ·
`021a` §A5 draws Allow=primary / Deny=secondary / `[Switch]`, matching D12/§5.8.

**Fallback verdict (2026-10-28, historical): REWORK** — 4 BLOCKERs + 1 MAJOR + 5 minor/nits, all
applied or raised as Q6; plus R12 (§2 coverage) applied. §8 Q1–Q6 were then answered (every one at
its recommended option), which closed R5. That pass was **self-run** and did not satisfy
generator-evaluator — superseded by §10.3.

### 10.3 Formal independent pass — `design-critic`, 2026-10-28 (C1…C19)

Run cold against this document by an independent agent (generator ≠ evaluator), quoting both the
design and the tree. **Verdict: REWORK — 1 BLOCKER, 4 MAJOR, 8 MINOR, 6 NIT. All 19 applied in this
revision;** the re-grill scope it prescribed (§3 D5/D21, §4.1, §5.5, §5.7 `loginGET`/`loginPOST`/
`sameOrigin`, §5.10, §6, §8 Q1, §9.1) is exactly what changed.

| # | Sev | Finding (condensed) | Evidence | Disposition |
| --- | --- | --- | --- | --- |
| **C1** | **BLOCKER** | `sameOrigin` compared the full `Origin` (`https://app.test`) to `hostOnly(r.Host)` (`app.test`) with `EqualFold` — **always false**, so it would 403 every legitimate login POST; `hostOnly`/`refererHost` were undefined, with no port/scheme/`Origin: null` rules | §5.7 sketch; `grep -rn 'Get("Origin")' modules/ libs/ cmd/` → no matches | **applied** — D6 rewritten (options A / A1 / A2, chosen A+A1), `sameOrigin` now `url.Parse`s and compares `u.Host` to `r.Host`, a normative 7-row case table, helpers deleted, U8/U9/U10 split into **U8/U9/U10/U10b/U10c/U10d** |
| **C2** | MAJOR | D21's deny-closed-on-unknown-`method` rule was asserted in §3 but implemented nowhere and tested nowhere; `SignInState.Method` was selected and never read | `grep -n 'st.Method\|\.Method =='` → 0 hits; §5.7 step 8 keyed on `step` only | **applied** — `loginGET` step 8 now guards `st.Method != "password"` ⇒ 404 before rendering A2; §3 D21 names the enforcement point; **U58** added (negative + positive control) |
| **C3** | MAJOR | §4.1 claimed the CHECK enforces transitions and "anything else is a terminal error" — false twice: the CHECK only constrains the value domain, and `consent → credential` (D24/U45 re-entry) is legal but unlisted; stale tabs answer 303, not an error | §4.1 vs D24, U45/U46, §5.1 DDL | **applied** — §4.1 rewritten: CHECK = value domain; a 7-row transition table with writer/guard/outcome; "anything else" now cites the write guard + D29/D24 outcomes |
| **C4** | MAJOR | The write-time `ErrAuthRequestNotFound` from `UpdateSignIn`/`SetSignInProof` had **no branch** in `loginPOST` — a stale tab would 500 | §5.5 (`0 rows ⇒ ErrAuthRequestNotFound`) vs the §5.7 dispatch table | **applied** — mandatory branch on **all three** guarded writes, `303 deps.Callback` (D29 parity, with the rejected 404 alternative justified); **U59** added |
| **C5** | MAJOR | `loginGET`/`consentGET` collapsed **every** load error — nil store, no id, no row, other tenant, DB outage — into one 404 with user-input copy, contradicting D32 and D27; no test | §5.7 step 2 vs D32, D27, §5.5 (`ErrNoRows ⇒ ErrAuthRequestNotFound`) | **applied** — 4-row condition/response table (404 for id/`ErrAuthRequestNotFound`, **500** for nil store and any other error); `Deps` comment reconciled; `consentGET` inherits; **U60** added |
| **C6** | MINOR | D5's "303 after **every** POST outcome" was false for 400/403/429/500 | D5 option A + §3 vs §5.7 steps 1/limiter/400/500 | **applied** — D5 (§2 and §3) and `loginPOST` step 3 now say "every outcome that leaves row state to re-read", with direct 400/403/429/500 listed |
| **C7** | MINOR | `UpdateSignIn`'s guard comment wrote `updated = …`; `authn.auth_requests` has no such column (000001 `created_at` only, 000009 adds none) ⇒ `column "updated" does not exist` | `modules/authn/migrations/000001_authn_op.up.sql:36-57` | **applied** — guard comment now `SET <patched columns only>` with the reason inline |
| **C8** | MINOR | `func (notFoundError) Is(target) bool { return target == ErrAuthRequestNotFound }` over-matched every producer — client/key/auth-code/token misses would read as "already completed" | `opstorage/{authrequest,client,keys,token,userinfo}.go` (16 `notFoundError{…}` sites) | **applied** — `notFoundError` gains an `authReq` flag set only at `authrequest.go:50/:217/:309/:341`; `Is` requires it; option block records the rejected "document + test only" alternative; **U61** added; §2 D29 and §3 D29 updated |
| **C9** | MINOR | The no-inline-`<style>` rule was cited to "`020c` S3" four times; `020c` S3 is the **asset-hashing** test row | `020c-layout-shells.md:255`; the real rule is `020a-design-tokens.md:421-424` | **applied** — all four citations re-scoped: `020c` S3 for *asset hashing* (no page-scoped `<style>`), `020a` §8.4 for *no inline `style="…"` attributes* |
| **C10** | MINOR | §8 Q1 named a seam `PutAuthRequestIdentifier` that exists nowhere in the doc; the real mechanism is `UpdateSignIn{Identifier: …}` | `grep PutAuthRequestIdentifier` → only §8 | **applied** — Q1's resulting change now names `UpdateSignIn{Identifier: &identifier}` + `AuthRequest.Identifier` + `000009` |
| **C11** | MINOR | §5.10 "Files touched (complete)" filed `opstorage/signin.go` under **Modified** though the file does not exist (it is created), and omitted `libs/ui/static/components.css` (the D33 target) | `ls modules/authn/internal/opstorage/` → no `signin.go` | **applied** — `signin.go` → **Created** (and §5.5 now *decides* it rather than hedging "also acceptable"); `components.css` → **Modified**; `models.go` named for the C8 flag |
| **C12** | MINOR | I7 asserted the `auth_requests` row count is "unchanged after purge" while D18 **deletes** the row in the deny tx | I7 vs D18 / §5.5 `DELETE` | **applied** — I7 now says **baseline − 1**, plus "a subsequent expiry purge removes nothing further" |
| **C13** | MINOR | I13 asserted `000009` runs "standalone on a fresh DB" — impossible, it ALTERs tables `000001` creates | `000001_authn_op.up.sql:10,36` | **applied** — I13 reworded to "after the chain, `up → down → up` with a schema-qualified `search_path`" |
| **C14** | NIT | "`a-link` already exists in `components/links.html`" — no such file | `libs/ui/templates/components/` = actions/display/feedback/forms | **applied** — cited `templates/components/actions.html:3` (`{{define "a-link"}}`) |
| **C15** | NIT | "`016` §644" is a line number, not a section (it is the `AUTHN_LOGIN_STUB` row inside §7.9b) | `016-oidc-op-core.md:637` heading, `:644` row | **applied** — three citations → `016` §7.9b (`AUTHN_LOGIN_STUB` row) |
| **C16** | NIT | `base.Lookup` cited as `template.go:74-77` | actual `template.go:79`, nil check `:80-82` | **applied** — both citations corrected |
| **C17** | NIT | `identifier_invalid` comment said "only when the value contains `@`" — no such rule exists, and a static map cannot express it | §5.7's actual rule (empty / >254 / control char) | **applied** — comment now "set only by the length/control-char rule" |
| **C18** | NIT | §9.1 answer 15 still said "U1–U52, I1–I15"; §11 said U1–U57/I1–I16; §9.3 skips F18 | §6 now runs U1–U61 / I1–I16 | **applied** — both counts updated to **U1–U61, I1–I16**; an explicit numbering note records that F18 was never issued and is not renumbered because F19/F21/F23 are cross-referenced |
| **C19** | NIT | `recordAudit` sketch omitted `ctx` and passed a map where the real signature takes `[]byte` | `opstorage/storage.go:129` | **applied** — sketch corrected to `(ctx, tx, t, action, actor, entity, payload []byte)` with `marshal(...)` |

**Checked and clean in the independent pass** (its own list, quoted): §0 preamble order exactly
problem → value → criticality (task id + *Depends* → *Done when*) → priority/scope · research pass
cited and real with the R3.5 deviation recorded and owned · every D1–D33 carries an option set
(R12 genuinely applied) · the `025b` D2/D3/D4 deviation recorded + M5.1-owned at §7 risk 7 with the
`spec.md` §7 pickup point — **not silent** · mount defect and stub-only wiring all accurate ·
`deps.Callback`, `loginSubmit`'s `?next=`, `deviceInput`, `handleError` 200→R9 all accurate ·
`SetAuthRequestAuthorized` is one UPDATE and `linkGrant` upserts `request.GetScopes()` so D8's "no
new grant write" holds · `000009` DDL idempotent with correct CHECKs/DEFAULTs, no RLS change needed
(000001 already FORCE-RLS's both tables), migrations end at `000008` · `clients` has no
`display_name` today so A5's column is needed · `.a-form`/`.a-identity` genuinely absent so D33/U53
are meaningful · `shell-auth.html` `<h1>` + Nav gating match `navCurrent` · `Render`'s
`ErrUndefinedPage` confirms R1's fix · `ConsentScopes`/`Scope` types exist · `021a` and `spec.md`
§5.1 characterizations match the wireframes · `025b` D2/D3/D4 quotes match ·
`directory.NewCredentialVerifier` / `contract.CredentialVerifier` / `ErrInvalidCredentials`
signatures match · `saml/ratelimit.go` is a genuine move, `issuer.LoginPath` exists · no new
external dep · `scripts/check-boundaries.sh` allows `authn → libs/*` · round-1 F1–F24 and fallback
R1–R12 dispositions genuinely applied.

**Round-2 verdict: REWORK (independent) → all 19 findings applied.** Superseded by §10.4.

### 10.4 Confirmation pass — `design-critic` round 2b, 2026-10-28 (N1…N9)

A second independent run, scoped exactly as the first pass prescribed (the changed sections only):
verify each C1…C19 disposition, then check the edit sweep introduced nothing new.
**Verdict: APPROVED WITH CHANGES** — **all 19 C-dispositions CONFIRMED** as genuinely applied and
tree-true (the audit is in that agent's report; every one was re-checked against the cited section
*and* the tree), plus **9 new findings — N1 MAJOR · N2–N7 MINOR (6) · N8–N9 NIT (2)** — all applied below.

| # | Sev | Finding (condensed) | Evidence | Disposition |
| --- | --- | --- | --- | --- |
| **N1** | **MAJOR** | The A1 literal passed `Step: st.Step`, but the template picks its half with `{{if eq .Data.Step "identifier"}}` — so rendering A1 from the `reenter=1` path (row at `credential`/`consent`) would have taken the **password** half with an empty `PasswordField`, defeating D25/U20/U45 | §5.8 A1 literal vs the `login.html` branch and `loginGET` step 6 | **applied** — A1 now passes the constant `Step: "identifier"` (with the reason inline), A2 passes `Step: "credential"`, and `loginGET` step 6 binds the rule |
| **N2** | MINOR | Two names for the error-copy map after the per-step split (`loginErrorCopy` vs `a1ErrorCodes`/`a2ErrorCodes`) — three live references still used the deleted name | §5.7 (×3) + §5.8 A2 literal | **applied** — all four now use `a2ErrorCodes`; the D26 paragraph states the single map is **deleted** and nothing else may call it |
| **N3** | MINOR | U58's negative fixture `'totp'` is unconstructible — §5.1's `CHECK (method IS NULL OR method IN ('password','passkey','otp','saml'))` would reject the INSERT | §5.1 DDL vs U58 | **applied** — U58 uses `'passkey'`/`'otp'`/`'saml'` (the values `032d` will actually write) and says why `'totp'` was dropped |
| **N4** | MINOR | `needsConsent` had no nil-`Grants` guard although the `Deps` comment promised one — a nil seam would panic | §5.7 `needsConsent` sketch vs the `Deps` comment; `Handler()` defaults only `LoginLimiter` | **applied** — `if h.deps.Grants == nil { return true }` at the top of the sketch; `Grants` folded into D32's deny-closed nil list; **U62** added |
| **N5** | MINOR | U55 asserted `terminalError` sets **no** status on render failure, but the specified fallback is `http.Error(…, 500)` | U55 vs the `terminalError` sketch | **applied** — U55 now asserts **both** halves: 0 bytes from the page buffer **and** a clean 500 with the constant body |
| **N6** | MINOR | `POST /consent` used `st` but never stated where it is loaded, and C5's split extended to `consentGET` only | §5.7 `POST /consent` | **applied** — the load is stated explicitly (same as `consentGET` step 1, the C5 split) with `allow`/`deny` running only after a successful load; **U63** added |
| **N7** | MINOR | Three §8 "resulting change" pointers were stale: `submitPassword` (no such function), `D12`/`LoginPartial` (D12 is A5's client display name; `LoginPartial` does not exist), and "§5.9's A5" (§5.9 is the wiring table) | §8 Q2/Q4/Q5 | **applied** — Q2 → `loginPOST`'s `verify` branch, Q4 → §5.8's `identifierLabel`, Q5 → §5.8's `ConsentPage` |
| **N8** | NIT | `op/auth_request.go:466-473` is off by four lines in the pinned `zitadel/oidc v3.51.14` (the block is at `:462-467`) | module cache | **applied** — cite corrected |
| **N9** | NIT | D29/§5.5 claimed "existing `.(notFoundError)` assertions" — the tree has none; miss detection is the `IsNotFound()` marker interface + value-typed literals | `models.go:267`, `models_test.go:201` | **applied** — D29 (§2 and §3) and the §5.5 `Is` comment now name the marker interface and the value literal |

**Checked and clean in the confirmation pass** (its own list): §0 preamble order · every D1–D33 has
an option set · §8 records all six answers · §7 risk 7 still M5.1-owned with the `spec.md` pickup ·
no new external dependency (`internal/ratelimit` is a byte-for-byte move; `url`/`sha256`/`hex`/`slices`
are stdlib) · boundary-safe (`scripts/check-boundaries.sh` allows `modules/* → libs/*`) · §5.10's
Created/Modified split matches every section's claims · every load-bearing tree citation verified
(mount gate, `ServeHTTP` dispatch, `loginSubmit` TODO, `handleConsent` 501, `handleError` 200,
`deviceInput`, `Deps.Callback`, `.a-field`/`.a-input-wrap` flex columns, `gallery_test.go:327`,
`a-field`/`a-input`/`a-password` duplicate-`id` risk, `shell-auth` `<h1>` + Nav gating, `staticFuncs`
= `asset`+`t`, `template.go:79`, `.a-form`/`.a-identity` absent, `authn.grants` UNIQUE, `IsPending`'s
`tenancy.Begin` shape, migrations end at `000008`, `clients.display_name` absent) · test-id
discipline (each new id exactly once, cross-referenced) · §10.3's severity arithmetic
(1+4+8+6 = 19) · `sameOrigin` ↔ D6 ↔ U8–U10d agree row-for-row · §4.1 ↔ §5.7 ↔ D24/D29/C4 agree ·
no scope creep beyond the M2.5 *Done when*.

**Round-2 verdict: APPROVED WITH CHANGES (independent, N1–N9) → all applied.** The design is now
ready for user review; **only the user may flip `Status` to `APPROVED`.**

## 11. Verify record (mandatory before close)

**Recorded 2026-10-29 — every command green.**

| Command | Result |
| --- | --- |
| `PATH="$PATH:$(go env GOPATH)/bin" make check` (build + vet + lint + boundary + unit, all modules) | **exit 0** |
| `make test-integration` (migrations up × 3 schemas + `provision-logins` + integration suite, all modules, `-p 1`) | **exit 0** — `cmd/asmita` `ok … 8.297s`, `cmd/asmita/internal/migrate` `ok … 1.158s`, `modules/authn/internal/flows` `ok … 0.653s`, every other module `ok`; no `FAIL` anywhere |
| `go vet -tags=integration ./…` in `cmd/asmita` | **clean** |
| `make docs-links` | **green** (482 links, final after §12 corrections) |

**Test evidence by id.**

- **U1–U63** — `modules/authn/internal/flows` unit suite (`signin_test.go`, `consent_test.go`) + `libs/ui` `pages_test.go` (U39/U49/U53) + `opstorage` integration tests, all green under `make check` and again under the integration run. The Q7 amendment is pinned by the two rewritten tests: `TestTerminalErrorUnknownIDHasNoExitLink` (U56a — 404 body carries **no** `Back to sign in`, no bare-`/login` href), `TestTerminalErrorLiveIDLinksBackToThatRequest` (U56b — the origin-refused 403 carries `href="/t/acme/login?authRequestID=req-1"`), and `TestErrorPageCarriesNoRequestInput` (U57 — `/error` with no id renders **no** exit link).
- **I1/I2** — `TestSignInMountGateFlowsWithoutStub` / `…WithStubMounted`: `GET /t/{slug}/login?authRequestID=…` answers the A1 page (200, `name="identifier"`) with the stub **unset** and **set**; no `not_implemented`, no `login_stub_ok` in either body.
- **I3** — `TestSignInRoundTripAmrAndAuthTime`: A1 → A2 → A5 → allow → code → `POST /oauth/token` 200; the `id_token` payload carries `amr=["pwd"]` and a non-zero `auth_time`.
- **I4** — `TestSignInGrantRemembersConsent`: after the token exchange writes the grant, the second run's consent GET answers **303** to the callback — `Allow` never rendered.
- **I5** — `TestSignInPromptNoneIsAnsweredClientSide`: `prompt=none` with no session ⇒ authorize answers **302 to `redirect_uri`** with `error=login_required&state=st-none`; no login HTML.
- **I6** — `TestSignInPromptConsentRePrompts`: `prompt=consent` with a covering grant ⇒ A5 renders (200, `Allow`).
- **I7** — `TestSignInDenyIsAuditedAndDeletesRow`: deny ⇒ 303 to `{redirect_uri}?error=access_denied&state=st-flow`, **no** `code`; `authn.auth_requests` count = baseline − 1; `audit.audit_log` gains exactly one `authn.consent.denied` row.
- **I8** — `TestSignInSecurityHeadersOnLoginPage`: A1 carries CSP with `nonce-…`, `require-trusted-types-for 'script'`, `trusted-types htmx`, `frame-ancestors 'none'`; plus `X-Content-Type-Options: nosniff`, `Referrer-Policy: no-referrer`, `Cache-Control: no-store`; the CSP nonce matches the `nonce="…"` in the body.
- **I9/I13** — `cmd/asmita/internal/migrate/authn_migration_integration_test.go` (`TestAuthnSignInStepsMigrationReplay`): `000009` up → down → up replays on its own with a schema-qualified `search_path`, after the full chain replays.
- **I10** — `TestSignInNeverEchoesOrLogsSecrets`: a failed verify's 200 A2 body contains no submitted password substring; the captured `slog` output contains neither the identifier nor the password.
- **I11** — `TestSignInPathPrefixEndToEnd`: the A2 303 lands on `/t/{slug}/login?…`, A1's `action` is `"/t/{slug}/login?authRequestID=…"`, the verify 303 lands on `/t/{slug}/consent?…`, A5's `action` is `"/t/{slug}/consent?authRequestID=…"`.
- **I12** — `TestSignInVerifyRateLimited`: a 12-POST in-window burst against the live route produces a **429** with `Retry-After: 300`; every earlier attempt fails closed (303), none succeeds.
- **I14** — `TestSignInPromptNoneReadGuard`: a row inserted directly with `prompt='none'`, `step='identifier'`, future `expires_at` ⇒ `GET /login` answers **303** to the engine callback, which redirects to the client with `error=interaction_required`; no A1 markup served.
- **I15** — `TestSignInAccessibilityMarkup`: A1 carries `<label class="a-label" for="identifier">` + `autocomplete="username webauthn"` + `class="a-form"`; A2 carries `autocomplete="current-password"` and the "Not you?" link — the pages render through `shell-auth` + the `a-*` vocabulary.
- **I16** — `TestSignInTerminalErrorExitLinkIsLiveAware` (**re-scoped by §8 Q7 = A**): **(a)** unknown id ⇒ 404 with **no** `Back to sign in` link; **(b)** a live id whose `POST` is origin-refused ⇒ 403 carrying `href="/t/{slug}/login?authRequestID=<id>"`, and following that link answers **200 A1** — the exit leads back into the flow, and the probe-confirmed loop is gone.

**Non-regression (§6.3).** `make check` covers the `libs/ui` gallery/axe unit proofs and the authn
module suite; the SAML/OP/session integration tests re-ran green inside `make test-integration`.

**Re-verify after the §12 implementation-critic corrections (2026-10-29).** After applying the
critic's in-scope findings (consent `Expired ⇒ 404` guard, `handleError` → no exit link, the conformance-script
comment refresh, the README stale-row fix, the test-fixture comment + two new unit tests), the full
suite re-ran green: `make check` **exit 0** · `make test-integration` **exit 0**
(`cmd/asmita` `ok … 8.922s`, `cmd/asmita/internal/migrate` `ok … 1.428s`, `modules/authn/internal/flows` `ok … 0.658s`,
no `FAIL`) · the two new tests (`TestConsentGETExpiredRenders404NoExitLink`,
`TestErrorPageNoExitLinkEvenWithAuthRequestID`) pass.

**Implementation note (recorded per §12 F7).** `libs/ui/template.go` `Render` rejects a `page`
handle ending in `.html` (`strings.HasSuffix`) even when the lookup would succeed: `ParseFS`
registers every file by its base name as well as its `{{define}}` name, and a `.html` handle
selects a file that holds no content of its own — silently rendering an empty page. This guard is
the enforcement of design **D1/R1**'s define-name contract (not an unrequested addition): it turns
the html/template silent-last-wins trap into a loud `ErrUndefinedPage`.

## 12. Implementation critic (post-build — `implementation-critic`)

**Run 2026-10-29** (independent subagent, generator ≠ evaluator, read-only) against the full S2
working-tree diff. Verdict: **REWORK** — 6 findings (2 blockers, 1 major, 3 minors). The critic
confirmed the integration axis otherwise clean: module boundaries hold (`flows` touches the
directory only through `directory/contract.CredentialVerifier`), `libs/ui` imports no router and has
zero runtime Go deps beyond `libs/tenantconfig`, the migration `000009` is idempotent, no
cross-module schema reads, and the §13 same-change docs were all present in the diff.

| # | Sev | Finding (critic) | Resolution |
| --- | --- | --- | --- |
| F1 | **blocker** | `consentGET` omitted the design-mandated `Expired ⇒ 404` guard (`032c` §5.7: "same guards as loginGET steps 1–4 … expired ⇒ 404"); an auth request expiring at the consent screen rendered the A5 page (200) instead of the terminal 404. `consent.go:33-41` checked only `st == nil`. | **applied** — `consentGET` now renders `terminalErrorNoExit(404)` on `st.Expired` (matching `loginGET`'s Done→Expired order); new unit test `TestConsentGETExpiredRenders404NoExitLink` (expired consent-step row ⇒ 404, no A5 markup, no exit link). |
| F2 | **blocker** | `handleError` called `terminalError` (id-aware exit link) where §5.7 + §8 Q7 #4 mandate `SignInURL: ""` — an engine-side `/error` with a live id in the query would have rendered an exit link back into the flow. `handler.go:159-165`. | **applied** — `handleError` now calls `terminalErrorNoExit` (no exit link, unconditionally); new unit test `TestErrorPageNoExitLinkEvenWithAuthRequestID` (`/error?…&authRequestID=req-1` ⇒ 400, no `Back to sign in`, no bare-`/login` href). |
| F3 | **major** | `scripts/oidc-conformance.sh` (sets `AUTHN_LOGIN_STUB=1`, comment "starting Asmita (login stub)") may be invalidated: with `d.Flows != nil` the stub is never reached. | **verified not a regression; comment staleness fixed.** At HEAD the mount gate was already `d.Login != nil && path==login { Flows if non-nil else Login }` with `d.Flows` **always non-nil** (authn.go wired `Flows: flowsHandler` unconditionally), so the conformance posture already served `/login` from **Flows** before this diff — the gate change is behaviour-preserving for it (I2). What changed is `loginSubmit` now verifying a real credential (the approved S2 mandate), so the suite's **browser** modules need the seeded conformance user's credentials (`016` §7.8) instead of the removed fixed-seed auto-login; those modules are tolerated to skip (`016` §9 test 16) and the always-on smoke check (discovery + JWKS) is login-free. **Applied:** the script's header/export/startup comments and `016` §7.6 now say the stub is the inert nil-Flows fallback and browser modules need real credentials. No D4 change → no user question. |
| F4 | **minor** | Stale `modules/authn/README.md` file-map row still listed the deleted `internal/saml/ratelimit.go`. | **applied** — row corrected to `internal/saml/{store,sp,assertion,handlers,tracker}.go` (the limiter moved to the shared `internal/ratelimit`, already its own row). |
| F5 | **minor** | `clearSeedSubject` (`cmd/asmita/authn_integration_test.go`) deletes across schemas with no `tenant_id` predicate (rule-4 pattern). | **documented, deliberately not scoped** — `directory.users.id` is a global PRIMARY KEY (`000002`), so a leftover seed-subject row from a prior run sits under a *different* tenant; a `tenant_id = <this run>` predicate would miss it and `EnsureSeedUser` would collide on the PK. The delete is bounded to the compile-time constant `authn.SeedSubject` UUID (never request input). The function comment now states this explicitly. |
| F6 | **minor** | `TestLoginFlowPlaceholder` (`cmd/asmita/authn_integration_test.go:65`) is no longer a placeholder — rename it. | **not reproducible** — the symbol exists nowhere in the tree at HEAD or in the working tree (the file's tests are `TestOIDCLoginRoundTrip` etc.); no action possible or needed. |
| F7 | note | `libs/ui/template.go` `.html`-suffix guard is beyond the written design — record its justification. | **recorded** — §11 implementation note (the guard is D1/R1's define-name contract enforcement, not an addition). |

**Outcome:** all in-scope findings (F1, F2, F3-comment, F4, F5-comment, F7) applied; F6 not
reproducible. No finding required a change to the APPROVED design, so no user question was raised.
Re-verify (above) is green.

---

## 13. Same-change docs

| Doc | Change |
| --- | --- |
| `modules/authn/README.md` | add the sign-in state machine (states, routes, `opstorage` seam) and the `Credentials`/`SignIn`/`Grants` deps |
| `libs/ui/README.md` | add `RenderPartial` (`partial.go`), the `login` / `consent` page templates + `LoginPage`/`ConsentPage`, and the **A5/A6** component rules |
| `020b-base-components.md` §3.2 / §3.3 | **amendment A5** `a-form` (Forms) and **amendment A6** `a-identity` (Display & data) inventory rows — ids recorded by this design per §1.5 (precedent: `025` §8 → A1/A4, `022` §9.2 → F4) |
| `libs/ui/static/components.css` | the two amendment rules, verbatim below — **no inline `<style>`** (`020c` S3 asset hashing) and no inline `style="…"` attributes (`020a` §8.4); no page-scoped stylesheet |
| `016-oidc-op-core.md` §7.6 + §7.9b (`AUTHN_LOGIN_STUB` row) | note: `/login` now dispatches to Flows whenever Flows is mounted (the stub is reachable only when `Flows` is nil); `prompt=none` pre-store validation lives in `CreateAuthRequest` as §7.6a already prescribes |
| `032-authn-flows-rework.md` §2 | mark the `032c` row as built once closed |
| `docs/STRUCTURE.md` §5 | record the `modules/authn → libs/ui` module edge (no new external dep) |
| `021a-signin-consent.md` §A1/§A2/§A5 | **live (§8 Q3/Q4/Q5 = A, 2026-10-28)** — record the three S2 omissions with a pointer to `032c` §8: (Q3) no SSO buttons / passkey primer / `Create an account` / `Forgot password?` links on A1–A2 (their routes are `032d`/`032e`); (Q4) the identifier label ships as the fixed literal `"Email or username"` and the tenant-configurable-text key is deferred to M5.1's settings page; (Q5) no `Stay signed in on this device` checkbox (no session cookie exists yet) — **landed in `033`** (2026-11-09): the checkbox is rendered in A2, persisted on `auth_requests.remember_session` (`000011`) and honoured at `finalize`, where the session cookie gains its `Max-Age` |
| `docs/designs/UX-design/spec.md` §7 **and** `025b` D2/D3/D4 | **live (§8 Q6 = A, 2026-10-28)** — record the terminal-error deviation: S2 ships `flows/templates/error.html` **with the `Back to sign in` exit line**; `025b` D2/D3/D4 (`a-inline-error` in the host shell, `429` as an in-flow panel above a submit-disabled form) is **M5.1**-owned debt — so the handoff spec does not read as though the family were built (§7 risk 7) |
| `MILESTONES.md` | close-out note on the reopened M2.4/M2.5 rows' S2 slice |
| `docs/research/2026-10-22-technical-authn-credential-mfa-seams.md` | **no edit** (research is read-only); R3.5's amendment is recorded in this doc §8 Q1 |

**`libs/ui/static/components.css` — verbatim (D33 / §1.5):**

```css
/* 032c A5 (020b §3.2) — the form's layout wrapper. A field/button/summary stack
   gets its vertical rhythm here; .a-field and .a-input-wrap are flex columns and
   space only their own children. Same shape as .a-gallery__form. */
.a-form {
  display: flex;
  flex-direction: column;
  gap: var(--a-space-5);
}

/* 032c A6 (020b §3.3) — the quiet "signed in as … [Not you?]" line on A2/A5
   (021a §A2/§A5). Wraps rather than overflowing at 320px (WCAG 1.4.10). */
.a-identity {
  display: flex;
  flex-wrap: wrap;
  align-items: baseline;
  gap: var(--a-space-2);
  color: var(--a-text-secondary);
  font-size: var(--a-text-sm);
}
```
