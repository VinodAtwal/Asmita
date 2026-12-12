# 019 — Page inventory & information architecture (UX)

> **Status**: `APPROVED` (2026-10-16 — UX.0).
> **Part**: UX (`docs/designs/UX-design/`) · **Milestone task**: `UX.0` (page inventory & IA) ·
> **Depends**: `—` (parallel-safe) · **Done when**: inventory table approved; URL/route map
> complete; every existing M-task mapping audited.
> **Feeds**: `UX.1` (tokens + base components + shells), `UX.2` (auth-flow wireframes → `M2.5`),
> `UX.3` (self-service wireframes → `M2.5`), `UX.4` (console wireframes → `M5.1`), `UX.5`
> (audit/error/empty/loading → `M5.1`), `UX.6` (handoff spec `UX-design/spec.md`, the design gate
> for `M2.5` + `M5.1`).
> **Companion**: `019-page-inventory-and-ia.html` (same dir) at review time.
> **Research**: `docs/research/2026-10-16-technical-iam-ui-ia-and-rendering.md` (page families across
> ZITADEL/Keycloak/Logto/Auth0; route namespaces; server-rendered vs SPA) — cited as `R` below.
> **Related**: `M2-authentication/016` (path-mode issuer `/t/{tenant}`, login surface is ours),
> `00-global/017` (tenant config surfaces), `M1-identity-directory/009/010` (attribute schema
> drives the profile page), `D007` §8 (architecture). `MILESTONES.md` UX table.

---

### Why We're Building This

#### Problem statement

Asmita has **no user-facing UI beyond the `M2.1` login stub** (`modules/authn/internal/loginstub`
renders one hard-coded form). Three whole surfaces are unbuilt and unspecified: the **auth flow**
(login/register/recovery/MFA/consent — `M2.5`), the **self-service account center** (`M2.5`), and
the **tenant admin console** (`M5.1`). Without a fixed **page inventory**, **URL/route map**, and
**navigation/IA**, neither `UX.1` (tokens/components/shells) nor `UX.2`–`UX.5` (wireframes) nor the
build tasks (`M2.5`, `M5.1`) can be specified — every one of them needs to know *which pages exist,
who owns each, and where each lives*. There is also an unresolved **route inconsistency**: the OIDC/
auth surface is tenant-prefixed (`/t/{tenant}/*`, path mode — `016`) but the admin **API** is
root-level `/admin/v1/*` with a dev-only tenant stand-in (`DIRECTORY_TENANT_ID`), so any console
built today would sit on an inconsistent namespace.

#### Value

- **One contract for the whole UX track.** The inventory + route map is the single source of truth
  `UX.1`–`UX.6` and both UI builds (`M2.5`, `M5.1`) consume; it removes per-task improvisation of
  routes, page names, and navigation — the exact drift the design-first UX track exists to prevent.
- **Ties to the part's user story + proof gate.** The UX proof gate is *"user walks the approved
  wireframe set (auth + self-service + console + audit + errors); the handoff spec is the design-done
  signal for `M2.5` and `M5.1`."* This doc fixes the *set* being walked — no wireframe family can be
  complete while a page is missing or unnamed.
- **De-risks the architectural choice early.** The route namespace and the render-vs-API question
  are cheap to settle now and expensive after `M2.5`/`M5.1` ship (bookmarks, SDK, tests, redirect
  URIs). It also surfaces the admin-API namespace gap before the console is built on top of it.

#### Criticality & priority

- **Blast radius if absent:** `UX.1`–`UX.6` and `M2.5`/`M5.1` have no destination; wireframes and
  builds proceed on divergent assumptions (duplicate/renamed routes, missing error states). **If
  wrong:** a bad namespace costs a breaking route migration after clients/SDK exist; a missed page
  causes a mid-build redesign. Neither is data loss — it is schedule + contract risk.
- **Priority:** **product** (it *is* a deliverable — the page/route contract), **now**, first of the
  UX foundation pair (`UX.0`→`UX.1`). It is **parallel-safe** (`Depends: —`) and design-only, so it
  runs alongside Parts 2–3 without blocking them.
- **Task id + Depends → Done when:** `UX.0` · `—` → inventory table approved; URL/route map complete;
  every existing M-task mapping audited. Downstream: `UX.1` (blocked only by `UX.0` in-track).

---

### 0. Extensibility & seam check (§0b)

| Question | Answer |
| --- | --- |
| Seam(s) introduced | **Theme/token seam** (the look: logo, product name, brand color, fonts, favicon) and **page/shell composition seam** — both *declared here, built in `UX.1`*. Because Asmita is a multi-tenant **SaaS**, the theme seam is not a developer nicety — it is a **product capability**: each tenant (your end customer) configures their own branding. |
| Data source for branding (reuse, not new) | Branding is stored as part of the per-tenant config in `directory.tenant_config` and resolved through the **existing** `contract.ConfigReader.Effective` seam (`G1`/`017`, cached by `018`) — put on ctx like any other tenant config. **No parallel config mechanism.** Unset keys → built-in default. **This is an *extension*, not an existing key:** `017`'s registry is closed (`017` — unknown key ⇒ `ErrUnknownConfig`, fail closed), so branding adds `ui.branding.*` capability keys via `Registry.RegisterPolicy` with a **fail-closed validator** (string/enum for name/colors; a blob/allowlisted-string validator for `custom_css`), owned by `G1` in the same change that first consumes them. |
| Defaults shipped | One built-in **default theme** (self-host/minimal aesthetic) + one **default shell set** (auth shell, account shell, console shell). Shells are **data-driven**: they render the tenant's effective branding; with no branding configured, the default shows. |
| Sealed parts (explicit — §0b) | The **page inventory / route names are sealed** — *sealed because* they are the product's URL/page **contract** (bookmarks, redirect URIs, SDK docs, tests depend on them), not a runtime-pluggable provider set; no plausible second consumer needs to register/remove core pages at runtime, so per rule 10 no registration seam is built. **Branding is deliberately NOT sealed** — it is the per-tenant extension point (above). A tenant **themes**, it does not add/remove core pages in v1. |
| Contract check | No events/OpenAPI change in UX.0 (design-only). Route names become a stable URL contract once approved; renaming later is a deliberate breaking change. Branding rides the existing `tenant_config` model; if it needs its own event key it is a `tenant_config` write (already covered by `iam.v1.tenant_config.updated`). |
| Rule 10 (no seam at first use) | i18n/locale is **not** built now — *rule-10 rationale:* only one locale and one consumer exist today with no plausible second, so the named seam is not built; extract the locale seam at second use. Tokens ship an i18n-ready string convention but no framework. Same reasoning defers the notifications/email-template seam. |

Extension surface in one line: *a tenant configures their own branding via the `UX.1` theme/token
seam (backed by `tenant_config`/`Effective`); core pages are fixed (**sealed because** they are the
v1 URL/page contract) and every page is reached through the single tenant-prefixed URL space below.*

---

### 0c. Implementation walkthrough (design-task artifacts)

UX.0 is design-only — **no code, DB, event, or config file is created or modified**. The
"implementation" is producing and approving the design artifacts, so the walkthrough is:

1. **Create** `docs/designs/UX-design/019-page-inventory-and-ia.md` (this file) — the inventory,
   route map, IA, and M-task audit.
2. **Produce** the sibling `docs/designs/UX-design/019-page-inventory-and-ia.html` at review time,
   ad-hoc via the `html-artifact` skill (no generator); Markdown stays the source of truth.
3. **Validate** the HTML with HTMLParser (`ERRORS: [] unclosed: []`) and run `make fmt` (check-only).
4. **Grill twice** (self-grill §11 + independent `design-critic` §12), apply in-scope corrections.
5. **Record** the user's counter-questions/answers in §8 in the same change; only the **user** flips
   `Status` → `APPROVED` (§13).
6. **Hand off** to `UX.1` (tokens/shells) — the next in-track task — once approved.

No contract/interface/DDL text applies to UX.0; the *contract it defines* is the page/route table in
§5.1–§5.2, which downstream tasks treat as immutable URL names.

---

### 1. Scope

#### 1.1 In scope
- **Page inventory** — every page, grouped by family (auth flow / self-service / console /
  error / operator), with route, auth requirement, owner task, and build status.
- **URL/route map** — the complete target route namespace for Asmita's web surfaces, tenant
  resolution, and method/response shape, consistent with the existing path-mode issuer.
- **IA / navigation model** — the shells and primary navigation per family (what the console nav is,
  what the account nav is, how auth pages are shell-less).
- **M-task mapping audit** — every existing M-task (M1.1–M1.7, M2.1–M2.8, M3.1–M3.5, M4.1–M4.6,
  M5.1–M5.4, M6.1–M6.5) audited: does it produce a page, feed a page, or is it backend/API-only?
  Any page with no owning task is flagged.
- **Cross-task findings** — the admin-API namespace (decided: tenant-prefixed, §8 Q2), consent-screen
  ownership (decided: custom `M2.5` page, §8 Q3), operator-console build-now decision (new Family E,
  §8 Q5/Q10), notifications/email templates boundary.

#### 1.2 Out of scope (explicitly deferred)
- **Design tokens, colors, typography, components** → `UX.1`.
- **Wireframes / interaction detail per page** → `UX.2`–`UX.5`; consolidated → `UX.6` `spec.md`.
- **The rendering-stack ADR** (server-rendered `html/template` + HTMX + classless CSS + `embed.FS`)
  → **`UX.1`** (it is a component/shell concern). UX.0 *recommends* it (§4 D3) and fixes the route
  shape that assumes it, but does not adopt the dependency here.
- **Re-mounting the admin API under `/t/{tenant}/admin/v1/*`** (§8 Q2 decision) — the *move* is owned
  by `M5.1`/`M5.2` (M3.3 narrowed 2026-12-13 at its close: PEP gate only, re-mount → §5.2 note);
  UX.0 records the decision, the deny-closed tenant rule, and the
  impact on the existing root mount (tests/demo/main.go surface string — **not** the import-graph
  boundary test).
- **i18n, email/SMS templates, marketing pages** — deferred.
- **Rebuilding/branding the operator console's own design system** — the operator shell inherits
  `UX.1` components but is not tenant-branded (Family E, §3.3).

---

### 2. Constraints (inherited; not re-litigated)

- **Path-mode issuer (`016`):** the OIDC/auth surface is already `/t/{tenant}/*`; the login surface
  is **ours** (`016` §7.6 excludes login from the engine; the stub is the seam). The route map must
  extend, not contradict, this.
- **Tenant resolution:** tenant slug resolves via the `tenant_lookup` role (M1.1); the console/
  account tenant is the *same* tenant the issuer serves. No second tenant-resolution mechanism.
- **Attribute schema drives the profile page (`M1.3`):** the self-service profile page renders from
  the per-tenant declarative schema, and attribute *sensitivity* (`M3.4`) decides render/redact.
- **Module boundaries (`scripts/check-boundaries.sh`):** UI pages are served by the module that owns
  the data (authn serves auth+account; the console `M5.1` is a new surface over `directory`/`authz`
  contracts) — a page never reads another module's store directly.
- **Small-libs policy (`STRUCTURE.md` §5):** no SPA framework; the rendering stack stays stdlib-first
  (`UX.1` ADR).
- **WCAG 2.2 AA + render-time RBAC + deny-closed** are per-page requirements (not bolt-ons) — `M3.3`
  PEP, `D007`.
- **PII boundary (rule 7):** pages render only attributes the attribute-schema sensitivity + `M3.4`
  policy allow; no tenant/PII in URLs beyond the tenant slug.

---

### 3. The IA model

#### 3.1 Five page families

| Family | Consumer | Shell | Owner build | Feeds |
| --- | --- | --- | --- | --- |
| **A — Auth flow** | unauthenticated / step-up | **none** (focused, minimal chrome) | `M2.5` (`M2.3`/`M2.4` steps, `M2.2` logout) | `UX.2` |
| **B — Self-service** | authenticated end user | **account shell** (account nav) | `M2.5` (`M2.2`/`M2.3`/`M2.4` panels) | `UX.3` |
| **C — Admin console** | authenticated tenant admin | **console shell** (console nav) | `M5.1` (`M3.1`/`M1.x` data) | `UX.4` |
| **D — Error/edge** | any | inherits host-family shell (or none) | platform + `UX.5` | `UX.5` |
| **E — Operator/platform** *(added §8 Q5)* | Asmita operator (cross-tenant) | **operator shell** (distinct, `ops.{host}/platform/*`) | **`M5.5` (new, §8 Q10)** (`M5.4` data) | `UX.4` |

#### 3.2 Grouping principle (from `R`)

- Group by **consequence + ownership**, not feature adjacency: identity/profile ≠ security ≠
  sessions ≠ danger zone.
- **Show state before controls** (a summary strip "MFA on · 3 active sessions", then controls, then a
  clearly separated **danger zone**).
- **Centralise sessions** at the account and console level (not per-resource).
- **Security is its own group** (Keycloak `Security`: keys/tokens/defenses; here: signing keys,
  token policy, identity providers, clients).

#### 3.3 Shells (composed in `UX.1`, fixed here)

The three **tenant** shells are **data-driven**: they render the tenant's **effective branding**
(logo, product name, brand color, favicon, fonts) resolved from `tenant_config` via `Effective`
(§0b). With no branding configured the built-in default theme shows. The shell is never hard-coded
to a fixed look. The **operator shell** (E, added §8 Q5) is a fourth, distinct shell that is **not**
tenant-branded and never reachable from a tenant session.

- **Auth shell** — no app nav; tenant product name/logo, the current step, an escape link ("back to
  sign-in"), and a help/recovery link. One column, mobile-first.
- **Account shell** — top bar (product name, user menu, sign out) + left nav (Profile, Security hub,
  Sessions, Connected apps, Danger zone) + content region. No admin nav.
- **Console shell** — top bar (tenant name, tenant/user menu) + left nav (Dashboard, Users, Groups,
  Roles & permissions, Attribute schema, Sessions, Security, Audit log, Provisioning, Compliance,
  Settings) + content region. Admin-only; every page is RBAC-gated at render time.
- **Operator shell** *(proposed, §8 Q9–Q11)* — `ops.{host}/platform/*` (own origin), cross-tenant; top bar (platform mark,
  operator menu) + left nav (Tenants, Platform health, Platform audit) + content region. Separate
  operator identity; custom CSS does **not** apply here either (§5.7).

---

### 4. Options considered

#### D1. Route namespace for the human-facing surfaces

| Option | Why considered | Verdict |
| --- | --- | --- |
| **A. Single tenant-prefixed space** — `/t/{tenant}/{auth,account,admin}/…` | Matches the chosen path-mode issuer (`016`); one resolver; deep-linkable; no cross-tenant cookie ambiguity; assets/redirects align with the OP. | **Recommended** |
| B. Root console/account, tenant from session — `/admin/…`, `/account/…` (ZITADEL `/ui/console` style) | Shorter URLs; matches upstream consoles; the API already lives at root `/admin/v1`. | Rejected: the *unauthenticated* entry (login redirect) then has no tenant in the path, contradicting path-mode issuer; adds a tenant-hint round-trip. Kept as documented alternative for subdomain mode. |
| C. Subdomain per tenant — `{tenant}.host` | Cookie isolation, clean console URLs. | Rejected: not the chosen issuer mode; wildcard TLS + dev complexity; revisit only if subdomain mode is adopted. |

#### D2. Tenant resolution signal

| Option | Verdict |
| --- | --- |
| **Path segment `/t/{tenant}` (same as issuer)** | **Recommended** — single mechanism, already implemented, no new secret/PII in URLs beyond the slug. |
| Cookie/JWT-only tenant | Rejected — unauthenticated pages (login) cannot resolve it; invites cross-tenant confusion. |

#### D3. Rendering stack (recommendation only; ADR lands in `UX.1`)

| Option | Verdict |
| --- | --- |
| **Server-rendered `html/template` + HTMX + classless CSS + `embed.FS`** | **Recommended** (`R` F4): no Node toolchain, no client RBAC mirror, strict CSP, single binary, render-time authz. |
| Client SPA (React/Vue) | Rejected: framework-scale dep (violates small-libs), client RBAC drift, token handling. |
| SSR meta-framework (Next.js) | Rejected: Node runtime, duplicated API, redundant for same-origin authenticated tool. |

#### D4. Console primary navigation grouping

| Option | Verdict |
| --- | --- |
| **Flat task nav** — Dashboard · Users · Groups · Roles & permissions · Attribute schema · Sessions · Security · Audit · Settings | **Recommended** — smallest surface that covers `M5.1` scope + near-term (`M2.8`/`M3.1`/`M2.6`) pages without inventing empty tiers. |
| Keycloak 3-tier (Dashboard / Manage / Configure) | Deferred: appropriate at Keycloak's breadth; over-structured for Asmita's current page count. Revisit if nav exceeds ~12 items. |

#### D5. Operator console

| Option | Verdict |
| --- | --- |
| Defer — tenant-admin console only in v1; platform/tenant provisioning stays API/CLI (`M5.4`). | Not chosen. |
| **Build a cross-tenant operator shell now** (new **Family E**, `ops.{host}/platform/*`) | **Chosen ✅ 2026-10-16 (§8 Q5)** — an operator view over tenants is wanted in v1. **Owning-task gap** flagged (§8 Q10): no milestone task owns an operator UI today; `M5.4` is API/CLI. |

---

### 5. Detailed design

#### 5.1 Page inventory

Legend — **Auth**: `no` (unauthenticated) · `yes` (session required) · `admin` (RBAC-gated) ·
`step` (within an in-progress flow). **Status**: `live` (exists) · `new` (to build) · `eng` (engine-
rendered today, revisit). Routes shown in **path mode** (`/t/{tenant}`); in subdomain mode the
`/t/{tenant}` prefix is dropped (host carries the tenant) — see §5.2.

**Serving modules (HTML ownership, per module boundaries).** Pages are served by the module that
owns the data; no module reads another module's store to render.
- **Family A (auth flow, A1–A16) + Family B (self-service, B1–B10)** are served by **`authn`**,
  extending the login-surface seam (`016` §7.6 — login/flow UI is ours, not engine-rendered). This
  is the module that already runs the OIDC flow and holds the session.
- **Family C (tenant admin console, C1–C16)** is served by the **console** surface created by
  `M5.1` (its own module/surface per the approved `M5.1` design), mounted through the gateway
  `contract.Route` seam; it calls `directory`/`authz`/`authn` via their `contract` interfaces, never
  their stores.
- **Engine JSON / OIDC endpoints** (`/oauth/token`, `/userinfo`, `/.well-known/…`, etc.) stay in
  **`authn`** (the `zitadel/oidc` provider mount).
- **Family D (error/edge, D1–D8)** is emitted by whichever module serves the host page, using the
  shared `UX.1` components/templates.
- **Family E (operator/platform, E1–E6)** is served by the **operator surface** created by `M5.5`
  on its **own origin** (`ops.{host}`), reached by **host-based routing at the gateway** (the `ops`
  subdomain routes to the operator handler; tenant hosts route to the tenant surface). It calls
  `directory`/`authn` via `contract` for tenant data, never their stores; operator identity is
  separate (§8 Q11).

**Family A — Auth flow** (`M2.5`; steps from `M2.3`/`M2.4`; consumer `UX.2`)

| # | Page | Route | Auth | Owner | Status |
| --- | --- | --- | --- | --- | --- |
| A1 | Sign-in (identifier) | `GET/POST /t/{tenant}/login` | no | `M2.5` | new (stub live) |
| A2 | Password step | `POST /t/{tenant}/login` | step | `M2.5` | new |
| A3 | Passkey sign-in (WebAuthn) | `POST /t/{tenant}/login/passkey` | step | `M2.3` | new |
| A4 | MFA challenge (TOTP / backup code) | `GET/POST /t/{tenant}/mfa` | step | `M2.4` | new |
| A5 | Consent / authorize screen | `GET/POST /t/{tenant}/consent` | step | `M2.5` (**custom, decided §8 Q3**) | new |
| A6 | Registration (self sign-up start) | `GET/POST /t/{tenant}/register` | no | `M2.5` | new |
| A7 | Attribute collection (secondary form) | `GET/POST /t/{tenant}/register/profile` | step | `M2.5` + `M1.3` | new |
| A8 | Passkey enrolment | `POST /t/{tenant}/register/passkey` | step | `M2.3` | new |
| A9 | Authenticator-app (TOTP) enrolment | `GET/POST /t/{tenant}/register/mfa` | step | `M2.4` | new |
| A10 | Backup codes (generate/ack) | `GET /t/{tenant}/register/backup-codes` | step | `M2.4` | new |
| A11 | Recovery request | `GET/POST /t/{tenant}/recover` | no | `M2.5` | new |
| A12 | Recovery verify + reset | `GET/POST /t/{tenant}/recover/confirm` | no | `M2.5` | new |
| A13 | Step-up / re-auth challenge | `GET/POST /t/{tenant}/reauth` | step | `M2.5` | new |
| A14 | Logout / end-session confirmation | `GET/POST /t/{tenant}/logout` | yes | `M2.2`/`M2.5` | new |
| A15 | Auth error (invalid request, expired) | `GET /t/{tenant}/error` | no | `M2.5` | new |
| A16 | Session-expired / continue (preserve destination) | `GET /t/{tenant}/login?next=…` | no | `M2.5` | new |

**A5 consent ownership (decided §8 Q3, 2026-10-16).** Consent is a **custom `M2.5` page**, not the
engine default — chosen so the consent screen can carry tenant branding like every other auth page
(user directive). Route ownership: `M2.5` (was `M2.1` engine).

**Compatible with the approved `016` OP wiring (not a risk).** `016` §7.6a fixes that the `zitadel/oidc`
provider renders **only** the carriage of the auth-request; *every* human step — password, OTP/MFA,
**consent/ToS**, attribute collection — is a step in **our** login handler, reached via the
`op.Authenticate`/`SetAuthRequestAuthorized` seam (`016` §7.6a table, §7.10 login/interaction seam:
"OTP/MFA/consent … our login handler … no (M2.5 owns)"). The engine exposes **no** consent renderer to
plug into (only the `PromptConsent` constant), so there is nothing to "defer" — a custom A5 is the
**expected** integration, exactly as `M2.5` owns the login surface (`016` §7.6). The only open work is
the `prompt=consent`/`prompt=none` handling, owned by `M2.5`. This restates the `016` decision; it does
**not** reopen §7.13 (nothing blocks the engine here).

**Family B — Self-service account center** (`M2.5` consumers; `M2.2`/`M2.3`/`M2.4`/`M1.3` data; `UX.3`)

| # | Page | Route | Auth | Owner | Status |
| --- | --- | --- | --- | --- | --- |
| B1 | Account overview / security hub (state summary) | `GET /t/{tenant}/account` | yes | `M2.5` | new |
| B2 | Profile (attributes view/edit per schema) | `GET/POST /t/{tenant}/account/profile` | yes | `M2.5` + `M1.3`/`M3.4` | new |
| B3 | Password change | `GET/POST /t/{tenant}/account/password` | yes | `M2.5` + `M1.4` | new |
| B4 | Identifiers (email / phone / username) | `GET/POST /t/{tenant}/account/identifiers` | yes | `M2.5` | new |
| B5 | Passkeys (list/add/remove) | `GET/POST /t/{tenant}/account/passkeys` | yes | `M2.3` | new |
| B6 | Authenticator app (TOTP) setup / replace | `GET/POST /t/{tenant}/account/authenticator` | yes | `M2.4` | new |
| B7 | Backup codes (view/regenerate) | `GET/POST /t/{tenant}/account/backup-codes` | yes | `M2.4` | new |
| B8 | Sessions (list / revoke / revoke-all) | `GET/POST /t/{tenant}/account/sessions` | yes | `M2.2` | new |
| B9 | Connected / authorized apps (OIDC grants) | `GET/POST /t/{tenant}/account/apps` | yes | `M2.1`/`M2.2` | new |
| B10 | Danger zone (deactivate / delete account) | `GET/POST /t/{tenant}/account/danger` | yes | `M1.2` lifecycle + `M2.5` | new |

> **B1 build deviation (`033`, built 2026-11-09 — recorded as `033` §7.2 L5).** B1 ships as the
> **plain link list** in v1: `GET /t/{tenant}/account` renders the shipped-route sidebar
> (Overview · Authenticator app · Backup codes) plus the "Need help?" line — the **state summary**
> half of "Account overview / security hub" (MFA on/off, active-session count, passkey count,
> last-login) is **deferred to `032e`**, because those read-models (M2.2 sessions, M2.3 passkeys,
> `M1.3` profile) are not behind one seam yet. Per-factor status is not lost: B6/B7 carry it on
> their own cards (`033` §5.6/§5.8 — "on · since …", "generated · saved: yes|no"). The row's
> **route, auth and owner are unchanged**; only the rendered depth differs.

**Family C — Tenant admin console** (`M5.1`; data from `M1.x`/`M3.1`; consumer `UX.4`)

| # | Page | Route | Auth | Owner | Status |
| --- | --- | --- | --- | --- | --- |
| C1 | Dashboard (counts + recent audit) | `GET /t/{tenant}/admin` | admin | `M5.1` | new |
| C2 | Users list (+ search/filter) | `GET /t/{tenant}/admin/users` | admin | `M5.1` | new |
| C3 | User detail / edit | `GET/POST /t/{tenant}/admin/users/{id}` | admin | `M5.1` | new |
| C4 | Create user | `GET/POST /t/{tenant}/admin/users/new` | admin | `M5.1` | new |
| C5 | Groups list | `GET /t/{tenant}/admin/groups` | admin | `M5.1` | new |
| C6 | Group detail / members | `GET/POST /t/{tenant}/admin/groups/{id}` | admin | `M5.1` | new |
| C7 | Roles & permissions (catalog + assignment) | `GET/POST /t/{tenant}/admin/roles` | admin | `M3.1` | new |
| C8 | Attribute schema (versions / publish) | `GET/POST /t/{tenant}/admin/attribute-schema` | admin | `M1.3` | new |
| C9 | Sessions (tenant-wide view / revoke) | `GET/POST /t/{tenant}/admin/sessions` | admin | `M2.2` | new |
| C10 | Security — signing keys / token policy | `GET/POST /t/{tenant}/admin/security/keys` | admin | `M2.8` | new |
| C11 | Security — identity providers (federation) | `GET/POST /t/{tenant}/admin/security/idp` | admin | `M2.6` | new |
| C12 | Security — clients (OIDC apps / redirect URIs) | `GET/POST /t/{tenant}/admin/security/clients` | admin | `M2.1` | new |
| C13 | Audit log viewer | `GET /t/{tenant}/admin/audit` | admin | `M5.1` + `M1.7` data | new |
| C14 | Settings — tenant config (profile/capabilities/policies) + **Branding & appearance** (incl. **custom CSS**) | `GET/POST /t/{tenant}/admin/settings` · branding `…/settings/branding` | admin | `017`/`G1` | new |
| C15 | Provisioning — SCIM import / sync history / reconciliation diff | `GET/POST /t/{tenant}/admin/provisioning` · `…/provisioning/{job}` | admin | `M4` (`M4.1`–`M4.6` data) | new |
| C16 | Compliance — evidence export / audit pack builder | `GET/POST /t/{tenant}/admin/compliance` | admin | `M6.1` | new |

**Per-tenant branding (SaaS configurability).** Because Asmita is a multi-tenant SaaS, each tenant
may want their own style/branding. Branding is a **configurable product surface**, not a hard-coded
design system: a tenant admin edits it in **C14 → Branding & appearance**, it is stored in
`tenant_config` (as `ui.branding.*` keys added to the `017` registry — §0b), resolved via `Effective`,
and rendered by every shell (§0b/§3.3). v1 includes the token-slot knobs **and** opt-in **custom CSS**
(§8 Q8), subject to the mandatory guardrails in §5.7 (never on auth pages; sanitized; scoped; shared
strict CSP). The exact sanitizer/CSP control spec is a precondition on `M5.1` (§5.7).

**Family D — Error / edge states** (`UX.5`; platform)

| # | Page | Route / trigger | Auth | Owner | Status |
| --- | --- | --- | --- | --- | --- |
| D1 | 401 unauthenticated → redirect to sign-in | any `yes`/`admin` page | — | platform + `M2.5` | new |
| D2 | 403 forbidden | any `admin` page | — | `M3.3` + `UX.5` | new |
| D3 | 404 not found | unknown route | — | platform + `UX.5` | new |
| D4 | 429 rate-limited / account lockout | auth + API | — | `M2.5` + `UX.5` | new |
| D5 | 500 server error | any | — | platform + `UX.5` | new |
| D6 | Unknown tenant / suspended tenant | `/t/{unknown}/…` | — | `M1.1` + `UX.5` | new |
| D7 | Empty states (no users/groups/sessions/audit) | list pages | — | `UX.5` | new |
| D8 | Loading / pending states (HTMX swap) | any async region | — | `UX.5` | new |

**Family E — Operator / platform console** (cross-tenant, Asmita ops; `UX.4`; **added §8 Q5, 2026-10-16**)

> **Owning task (§8 Q10, 2026-10-16):** the operator shell (E1–E6) is owned by a **new task
> `M5.5 Operator console`** under Part 6 — **approved 2026-10-16** (row in `MILESTONES.md`).

| # | Page | Route (proposed — `ops.{host}/platform/*`, §8 Q9) | Auth | Owner | Status |
| --- | --- | --- | --- | --- | --- |
| E1 | Operator sign-in | `GET/POST /platform/login` | operator | `M5.5` | new |
| E2 | Tenants list | `GET /platform/tenants` | operator | `M5.5` | new |
| E3 | Tenant detail / status | `GET /platform/tenants/{id}` | operator | `M5.5` | new |
| E4 | Create / onboard tenant | `GET/POST /platform/tenants/new` | operator | `M5.5` (+ `M5.4` data) | new |
| E5 | Platform health / status | `GET /platform/health` | operator | `M5.5` | new |
| E6 | Platform audit (cross-tenant) | `GET /platform/audit` | operator | `M5.5` | new |

**Operator surface notes.** Family E is **cross-tenant**, so it is **not** under `/t/{tenant}/`; it is
served on a dedicated **`ops.{host}` subdomain** (own origin → cookies/CSP isolated from tenant
traffic) under the explicit **`/platform/*`** path (§8 Q9). Operator auth is a **separate, stronger
identity** (platform-operator role, own login, stronger MFA) — distinct from tenant-admin sessions
(§8 Q11). Operator pages are a distinct shell from the tenant console and are never reachable from a
tenant session. Custom CSS (§5.7) does **not** apply to the operator shell.

**Non-page (JSON) surfaces** (unchanged by UX.0; not UI): `GET /healthz`, `GET /readyz`,
`GET /health/details` (gateway); admin API `…/admin/v1/*` (§5.4 finding); OIDC JSON endpoints
(`/oauth/token`, `/userinfo`, `/oauth/introspect`, `/revoke`, `/keys`, `/.well-known/openid-configuration`).

#### 5.2 URL / route map

**Namespace (path mode, recommended — D1-A).**

```
https://{host}/
  healthz | readyz | health/details              # JSON, global (existing)

  /t/{tenant}/                                   # tenant-scoped (existing engine wildcard, extended)
    .well-known/openid-configuration             # OIDC discovery (existing)
    authorize | authorize/callback               # OIDC (existing)
    oauth/token | userinfo | oauth/introspect    # OIDC (existing)
    revoke | keys | end_session                  # OIDC (existing)

    login | login/passkey                        # A1–A3, A16
    mfa | reauth                                 # A4, A13
    consent                                      # A5
    register | register/profile | register/passkey | register/mfa | register/backup-codes  # A6–A10
    recover | recover/confirm                    # A11–A12
    logout                                       # A14
    error                                        # A15

    account [ | profile | password | identifiers | passkeys | authenticator | backup-codes |
              sessions | apps | danger ]         # B1–B10

    admin [ | users[ {id} | new ] | groups[{id}] | roles | attribute-schema | sessions |
             security/{keys,idp,clients} | audit | provisioning[{job}] | compliance |
             settings[ /branding ] ]            # C1–C16

    admin/v1/*                                   # tenant-scoped admin API (decided §8 Q2)

# operator console — own origin (subdomain 'ops') + /platform path (decided §8 Q9/Q5)
ops.{host}/platform/
  login | tenants[ {id} | new ] | health | audit  # E1–E6 (separate operator identity §8 Q11)
```

**Method/response convention.**
- Page `GET` → HTML (`text/html`, `Content-Security-Policy: default-src 'self'`).
- Form `POST` → HTML (redirect-after-post `303` for full-page; HTMX fragment `200` for partial
  swaps on `HX-Request`).
- JSON APIs unchanged (`/admin/v1/*`, OIDC endpoints).
- Auth redirect: an unauthenticated request to a `yes`/`admin` page → `302` to
  `/t/{tenant}/login?next=<path>` (A16 preserves destination).

**Tenant resolution.** `{tenant}` is the slug resolved by the `tenant_lookup` role (`M1.1`); the
same slug the issuer serves. Unknown/suspended tenant → D6. In **subdomain mode** the `/t/{tenant}`/
prefix is dropped (host carries the tenant) — the inventory routes are identical minus the prefix.
**Operator host:** the `ops.{host}` host is **not** tenant-scoped — the gateway routes it to the
operator surface (`M5.5`) by host, bypassing tenant resolution; tenant hosts never reach it.

**UI→API boundary (decided §8 Q2, 2026-10-16).** Console/account **pages** are tenant-prefixed
(`/t/{tenant}/admin/*`, `/t/{tenant}/account/*`) and same-origin, and the admin **API mirrors them**
at **`/t/{tenant}/admin/v1/*`** (chosen over a root `/admin/v1/*`). Origin/CORS is a non-issue
(single origin).

**Deny-closed tenant rule (mandatory — `STRUCTURE.md` §2 rule 8: "never trust client-supplied tenant
context alone").** The `{tenant}` path segment is *request input*. It is a **routing/consistency hint
only, never an authority**: on every admin API call the path tenant is **verified against the
authenticated session/token tenant** — mismatch → **no data**. Enumerated, fail-closed:

- **No authenticated session/tenant** → **401** (unauthenticated).
- **Path tenant ≠ session/token tenant** → **403** (forbidden; no data rendered/returned).
- **Unknown / suspended slug** → **404** (D6; never reveals whether the slug exists).

The check is a **gateway middleware (deny-closed)**, owned by `M3.3` at the PEP — it runs *before*
the handler, and the handler's query tenant still comes from the **verified** context (the `SET LOCAL`
`TenantCtx` path from `M1.1`), never from the raw path segment. This keeps the mirrored namespace
*convenient* without weakening isolation.

**Impact / ownership (this is a change to code that exists today).** `modules/directory` currently
mounts the admin API at **root** `/admin/v1/*` (`router.go:21-39`), gated by the dev-only
`DIRECTORY_TENANT_ID` stand-in (`cmd/asmita/main.go:253-260`; `STRUCTURE.md:205` — "may mount only
when set — deny-closed"). Moving it under the tenant prefix is owned by **`M5.1`/`M5.2`/`M3.3`** and
must, in the same change: (a) **re-mount** the handlers under `/t/{tenant}/admin/v1/*` and **remove
the root registration** (an *alias* that keeps the root path reachable is not acceptable — it would
leave an unverified-tenant bypass); (b) add the deny-closed middleware (above); (c) update the tests
and scripts that reference the old path — `cmd/asmita/admin_integration_test.go`, the M0.7
`scripts/demo.sh` proof gate, and the idempotency surface string in `cmd/asmita/main.go:338`
(`POST /admin/v1/users`); (d) document the new prefix in the `M5.2` OpenAPI. **Note the CI boundary
test (`scripts/check-boundaries.sh`) is an import-graph guard and does *not* reference routes — it
needs no change.** UX.0 records the decision and the constraint; the move itself is not built here.

> **Ownership narrowed 2026-12-13 (M3.3 close, `036c` implementation critic F2):** M3.3 delivered
> only **(b)** — the deny-closed gateway PEP over the **root** `/admin/v1/*` registration
> (`036c`, APPROVED scope = Q-U2 admin-only, no namespace move). The **re-mount (a)** — moving the
> handlers under `/t/{tenant}/admin/v1/*`, removing the root registration, and the test/script
> surface-string updates (c) — is **deferred to `M5.1`/`M5.2`** (with (d) at `M5.2` OpenAPI). M3.3
> is no longer a co-owner of the move; recorded here so the milestone record and this decision
> agree.

#### 5.3 Navigation & shells

- **Console nav (D4, recommended):** Dashboard · Users · Groups · Roles & permissions · Attribute
  schema · Sessions · Security (keys · idp · clients) · Audit log · Provisioning · Compliance ·
  Settings.
- **Account nav:** Overview (security hub) · Profile · Password · Identifiers · Passkeys ·
  Authenticator app · Backup codes · Sessions · Connected apps · Danger zone.
- **Auth pages:** no app nav — product mark, step title, escape/help link only.
- **Responsive/a11y:** single-column auth; two-column (shell) console/account collapses to a
  hamburger nav below ~48rem; skip-link to `#main`; `lang` set; focus-visible rings; AA contrast.
  Detail deferred to `UX.1` (tokens/components) + `UX.2`–`UX.5` (per page).

#### 5.4 M-task mapping audit

Every existing task, classified: **page** (ships UI), **feeds** (data/contract for a page), or
**backend** (no UI). Any page with **no owning task** is flagged ⚠.

| Task | Produces | UI relation |
| --- | --- | --- |
| M0.1–0.8 | skeleton, gateway, observability, outbox/audit | backend (healthz family D-only) |
| M1.1 | tenancy/RLS | backend; feeds D6 (tenant resolve) |
| M1.2 | directory data model (lifecycle/status) | feeds B10 (danger zone), C2–C6 |
| M1.3 | attribute schema | feeds B2 (profile edit), C8 (schema admin) |
| M1.4 | credentials / password policy | feeds B3 (password change) |
| M1.5 | admin CRUD APIs | backend; feeds C2–C6 |
| M1.6 | isolation matrix | backend |
| M1.7 | events + audit | feeds C1/C13 (audit viewer) |
| M1.8 | (deferred → M6.2) | — |
| M2.1 | OIDC OP core | **backend** (A5 consent is a `M2.5` step in our login handler per `016` §7.6a); B9 (grants), C12 (clients) |
| M2.2 | sessions & tokens | pages A14, B8, C9 |
| M2.3 | passkeys | pages A3, A8, B5 |
| M2.4 | TOTP MFA + policy | pages A4, A9, A10, B6, B7 |
| M2.5 | registration/login/account flows (+ attr collection) | pages A1–A2, **A5 (consent, custom)**, A6–A7, A11–A16, B1–B4, B10 |
| M2.6 | SAML-SP federation | feeds C11 (idp) |
| M2.7 | session/auth audit events | feeds C13 |
| M2.8 | token/JWKS security review | page C10 (keys/token policy) |
| M3.1 | permission catalog + RBAC APIs | page C7 |
| M3.2 | `Check` seam/PDP | backend (feeds render-time RBAC) |
| M3.3 | PEP at gateway | feeds D2 (403), all `admin` gating |
| M3.4 | attribute-level visibility | feeds B2/C3 render/redact |
| M3.5 | decision audit | feeds C13 |
| M4.1–4.6 | SCIM, mapping, import, outbound, importers, sync | **feeds C15** (SCIM console UI, `M5.1`) |
| M5.1 | admin console | pages C1–C6, C13, **C15 (SCIM) + C16 (compliance)** (§8 Q4/Q7/Q10) |
| M5.2 | OpenAPI + SDK | backend (documents `/t/{tenant}/admin/v1/*`; see finding) |
| M5.3 | webhooks | backend |
| M5.4 | self-serve onboarding | feeds **E4** (operator onboarding, `M5.5`) |
| M6.1 | compliance export | **feeds C16** (compliance console UI, `M5.1`) |
| M6.2–6.5 | DR, load, hardening, observability | backend |
| **`M5.5` (new)** | operator console E1–E6 | **new task under Part 6 — approved 2026-10-16 (§8 Q10)** |

**Flagged gaps (resolved → §8):** (a) console pages C7–C12, C14 are **owned by earlier
milestones** (`M3.1`, `M2.8`, `M2.6`, `M2.1`, `G1`) but *rendered* by `M5.1` — **decided §8 Q4:**
`M5.1` owns the UI, the data task owns the contract; (b) **§8 Q7 + Q10:** SCIM (C15) + compliance
(C16) UI are owned by **`M5.1`** (data from `M4`/`M6.1`), and tenant onboarding folds into the
operator shell **E4** (`M5.5`, data from `M5.4`) — no longer API/CLI-only.

#### 5.5 Cross-task findings

1. **Admin-API namespace — DECIDED §8 Q2 (2026-10-16), owner `M5.1`/`M5.2` (M3.3 narrowed at its
   close 2026-12-13 — PEP gate only, re-mount deferred; §5.2 note):** the OIDC/auth
   surface is `/t/{tenant}/*` but the admin API is still root `/admin/v1/*` with a dev-only
   `DIRECTORY_TENANT_ID` stand-in (`router.go:21-39`). **Decision: move the admin API under
   `/t/{tenant}/admin/v1/*`** so it mirrors the UI prefix, **with a deny-closed tenant rule** — the
   path tenant is verified against the session/token tenant (mismatch → 401/403) and the query tenant
   still comes from verified `TenantCtx` (§5.2). The move, the downstream test/demo updates and the OpenAPI
   rewrite are owned by the downstream tasks, not built in UX.0.
2. **Consent screen — DECIDED §8 Q3 (2026-10-16): custom `M2.5` page.** A5 is now a custom `M2.5`
   page (was `M2.1` engine) so it can carry tenant branding. This is **compatible with the approved
   `016` wiring** — the engine renders no consent; consent is a step in our login handler
   (`016` §7.6a/§7.10). Open work owned by `M2.5`: `prompt=consent`/`prompt=none` handling. No
   `016` §7.13 self-implementation trigger fires.
3. **Operator console — DECIDED §8 Q5/Q9/Q10/Q11 (2026-10-16): build now.** New **Family E**
   (operator/platform, `ops.{host}/platform/*`, own origin) added. Owning task = **new `M5.5`**
   (under Part 6, **approved 2026-10-16**); `M5.4` feeds onboarding (E4).
   Namespace (§8 Q9) = `ops.{host}/platform/*`; operator auth (§8 Q11) = separate operator identity.
   Custom CSS does not apply to this shell (§5.7).
4. **Notifications/email templates:** out of scope; flagged as a later seam (no task yet).

#### 5.6 Page conventions (bind every page; detailed in `UX.1`–`UX.5`)

- **Status before controls** on security pages (summary strip → controls → danger zone).
- **Re-auth for sensitive actions** (password, email/phone change, passkey add/remove, MFA disable,
  account delete) via A13 step-up.
- **Render-time RBAC:** a control a principal cannot use is not rendered (`M3.3`); the server must
  still re-check on submit (render ≠ enforcement).
- **Errors are plain-language and actionable**, always offering the next step (retry / recovery).
- **Every list page defines empty + loading states** (D7/D8).
- **No PII in URLs/logs** beyond the tenant slug; secrets never rendered.

#### 5.7 Branding & custom-CSS security (scope binding — §8 Q8; control spec pending research)

Tenant branding is applied in two layers:

1. **Token-slot overrides** (safe, default): logo, product/tenant name, favicon, primary/accent
   color, mode, optional brand font → filled into named `UX.1` theme slots from the tenant's
   `Effective` config. This is the mechanism for all auth + account + console surfaces.
2. **Custom CSS** (opt-in, guarded): a tenant may additionally supply a custom stylesheet. Because
   Asmita is a **shared-origin multi-tenant SaaS**, tenant CSS is untrusted input and is subject to
   these **mandatory guardrails**:
   - **Never on auth-critical pages (A1–A16).** Custom CSS does **not** apply to login, MFA,
     consent, recovery or step-up pages — preventing a tenant from overlaying/hiding auth controls
     or building a credential-harvesting UI. Only the console (C) and account (B) shells honor it.
   - **Scoped + sanitized.** Tenant CSS is applied under a tenant-scoped wrapper selector and run
     through a **CSS sanitizer** (allowlist of properties/values; blocks `position:fixed`/overlay
     tricks, `display:none` on security controls, `@import`/`url()` fetches, and `behavior`). The
     property/value allowlist is defined by `M5.1`/`UX.1` (it is not fixed here).
   - **Shared, fixed response CSP (not per-tenant).** On the chosen **single origin** (§8 Q12) the
     CSP is a **per-response header**, not per-tenant. Tenant CSS is delivered either as a
     same-origin `.css` served `text/css` + `X-Content-Type-Options: nosniff`, or as a nonce'd
     inline `<style>`, under the **platform's fixed, strict** policy (`style-src` is *not* widened
     for any tenant). A genuinely **per-tenant** CSP would require the *rejected* separate-CSS-origin
     option (§8 Q12) and is not promised here.
   - **Isolation mechanism** = **sanitizer + scoped wrapper on the existing origin** (decided §8 Q12,
     2026-10-16). Separate CSS origin only if the sanitizer proves insufficient. Owned by
     `M5.1`/`UX.1`.

If a tenant's custom CSS fails sanitization it is rejected with a clear error (never silently applied).

> **Binding-status precondition (§0/design-grill).** The guardrails above are **directional**; the
> **sanitizer allowlist, shared-origin CSP shape, and CSS-injection hardening** must be backed by a
> **bounded `deep-research` pass** (multi-tenant custom-CSS isolation) before `M5.1` treats §5.7 as a
> binding build spec. Until then, §5.7 governs *scope* (what a tenant may change, and where it must
> not apply), not the exact control implementation.

---

### 6. Consumption map

| Consumer | Consumes from this doc |
| --- | --- |
| `UX.1` | shells (§3.3), nav model (§5.3), the render-stack recommendation (D3 → ADR). |
| `UX.2` | Family A inventory (§5.1 A1–A16) → wireframes. |
| `UX.3` | Family B inventory (B1–B10) → wireframes. |
| `UX.4` | Family C (C1–C16) + Family E (E1–E6) inventory + console/operator nav → wireframes. |
| `UX.5` | Family D (D1–D8) → wireframes. |
| `UX.6` | all families → `UX-design/spec.md` (design gate for `M2.5`/`M5.1`). |
| `M2.5` / `M5.1` | the page/route contract they build to. |

---

### 7. Extensibility seams

*(Full treatment in §0b; repeated here for the seam inventory.)*

- **Theme/token seam** (declared; built in `UX.1`) — the **per-tenant branding capability**: each
  tenant overrides logo / product name / favicon / brand color / fonts / mode. Backed by
  `tenant_config` + `Effective` (`G1`/`017`/`018`); no parallel config mechanism. This is the SaaS
  end-user self-branding surface (user directive 2026-10-16).
- **Shell composition** (declared; `UX.1`): default shells are composed from named regions and are
  data-driven by the effective branding.
- **Sealed:** the page inventory and route names are a **contract** (not pluggable) — a tenant themes,
  it does not add/remove core pages in v1.
- **Later seams (flagged, not built):** i18n/locale strings; notifications/email templates.

---

### 8. Counter-questions & corrections (open — to resolve with the user)

| # | Question | Recommended answer | User decision |
| --- | --- | --- | --- |
| 1 | Route namespace: single tenant-prefixed `/t/{tenant}/{auth,account,admin}` (D1-A) vs root console/account (D1-B)? | **D1-A** — it matches the path-mode issuer already chosen and gives one resolver. | **D1-A** ✅ 2026-10-16 |
| 2 | Admin API: keep root `/admin/v1/*` (tenant from session) or move to `/t/{tenant}/admin/v1/*`? | Keep root API, tenant from verified session; **UI** is tenant-prefixed. **Constraint on `M5.1`:** console calls `/admin/v1/*` same-origin (§5.2). Owning task `M5.2`/`M3.3`. | **`/t/{tenant}/admin/v1/*`** ✅ 2026-10-16 — API mirrors the UI prefix. **Deny-closed requirement** added to §5.2: path tenant verified against session/token tenant (failure → 401/403/404, no data); query tenant still from verified `TenantCtx`. Impact (re-mount, remove root registration; update `admin_integration_test.go`/`demo.sh`/`main.go` surface string) owned by `M5.1`/`M5.2`/`M3.3`. **Narrowed 2026-12-13 (M3.3 close, `036c` critic F2):** `M3.3` shipped the deny-closed PEP over the root registration only; the re-mount + root-removal + test/script updates are **`M5.1`/`M5.2`**'s (see the §5.2 ownership note). |
| 3 | Consent screen: engine default (A5) or custom `M2.5` page? | **Custom `M2.5` page** — the engine renders no consent (`016` §7.6a/§7.10); consent is a step in our login handler, so a branded custom page is the expected integration, not an engine override. | **Custom `M2.5` page now** ✅ 2026-10-16 — consent carries tenant branding like every other auth page. Compatible with `016` §7.6a (login/interaction step we own); open work = `prompt=consent`/`prompt=none` handling, owned by `M2.5`. |
| 4 | Console pages owned by earlier tasks (C7–C12, C14): does `M5.1` own the *UI* while the data task owns the contract? | **Yes** — `M5.1` renders; `M3.1`/`M2.8`/`M2.6`/`M2.1`/`G1` own the data/contract. | **Yes — `M5.1` owns UI** ✅ 2026-10-16 |
| 5 | Operator/platform console (multi-tenant) in v1? | **Defer** (D5); `M5.4` stays API/CLI. | **Design operator shell now** ✅ 2026-10-16 — adds a new cross-tenant **Family E (operator/platform)** to the inventory. Follow-ups: route namespace, owning milestone/task (no task exists today — gap), operator auth model → §8 Q9–Q11. D5 decision flipped (§4). |
| 6 | Confirm rendering stack (D3) is adopted as the `UX.1` ADR. | **Yes** — record the ADR in `UX.1`. | **Yes** ✅ 2026-10-16 |
| 7 | SCIM import (M4) / compliance export (M6.1) / onboarding (M5.4) UI in v1? | **No** — API/CLI only in v1; flag for a later UX task. | **Add SCIM + compliance UI too** ✅ 2026-10-16 — new tenant-admin console pages for SCIM import/sync history and compliance evidence export; onboarding folds into the operator shell (E4). Follow-ups: owning tasks (M4/M6.1 are backend-only today — gap) → §8 Q10. |
| 8 | Per-tenant **branding** scope (user directive 2026-10-16 — SaaS end-customers want their own style): which knobs are configurable, and is **custom CSS** allowed? | **v1 knobs:** logo, product/tenant name, favicon, primary/accent color, dark/light mode, (optionally) one brand font. **No arbitrary custom CSS in v1** — in a multi-tenant SaaS custom CSS is a CSP/injection risk and defeats the token contract; offer a **token-slot override** model instead (theme slots, not raw CSS). Custom-CSS-by-tenant can be a later capability behind a strict sanitizer + CSP if demanded. | **Allow custom CSS too** ✅ 2026-10-16 — tenant may supply custom CSS **in addition to** the token-slot knobs. **Mandatory guardrails added (§5.7)** because this is a shared-origin multi-tenant SaaS: (1) tenant CSS is **scoped under a wrapper** and **sanitized** (property allowlist; no `position:fixed` overlays / no hiding auth controls); (2) it **never applies to auth-critical pages** (A1–A16 login/MFA/consent) to prevent credential-harvesting overlays — only the console/account shells; (3) served under the platform's **fixed strict CSP** (shared origin — a true per-tenant CSP is not promised; §5.7); isolation mechanism (separate origin vs sanitizer) is an `M5.1`/`UX.1` build decision — §8 Q12. |

**User directive recorded (2026-10-16):** *"UX is configurable — this is SaaS; the end user might
want their own style and branding."* Applied as: the theme/token seam is a **first-class per-tenant
configurable capability** riding the existing `tenant_config`/`Effective` model (`§0b`, `§3.3`,
`§5.1` C14), **not** a fixed global design system. Scope of knobs + custom-CSS question → §8 Q8.

**New questions raised by the 2026-10-16 decisions:**

| # | Question | Recommended answer | User decision |
| --- | --- | --- | --- |
| 9 | Operator console (Family E) route namespace — it is cross-tenant, so it cannot sit under `/t/{tenant}/`. | **`/ops/*`** (root, operator-authenticated, distinct shell). Alternatives: `/platform/*`, or subdomain `ops.{host}`. | **`ops.{host}/platform/*`** ✅ 2026-10-16 — dedicated **subdomain `ops`** (own origin → isolated cookies/CSP from tenant traffic) **plus** the explicit `/platform` path. Pages: `/platform/login`, `/platform/tenants`, `/platform/tenants/{id}`, `/platform/tenants/new`, `/platform/health`, `/platform/audit`. Own-origin implies the operator session is separate → §8 Q11. |
| 10 | Owning milestone/task for the new surfaces (**operator shell E1–E6**, **SCIM console C15**, **compliance console C16**) — no task owns these today (`M4`/`M6.1` are backend-only; `M5.4` is API/CLI). | **Fold all three into `M5.1`** (one console, one shell) OR create explicit new tasks. Recommend: SCIM/compliance UI under **`M5.1`**; operator shell as a **new task under Part 6** (e.g. `M5.5 Operator console`) — only the user may add/re-order milestones. | **`M5.1` + new `M5.5`** ✅ 2026-10-16 — SCIM (C15) + compliance (C16) UI under **`M5.1`**; operator shell (E1–E6) becomes **new `M5.5 Operator console`** under Part 6. `M5.5` row added to `MILESTONES.md` (approved 2026-10-16, status `[ ]`). | — |
| 11 | Operator auth model for `ops.{host}/platform/*` — reuse the tenant OIDC stack (operator as a special principal) or a separate operator login/IdP? | **Separate operator identity** (platform-operator role, its own login, stronger MFA) — never reachable from a tenant session; consistent with tenant isolation. | **Separate operator identity** ✅ 2026-10-16 — dedicated principal + login on the `ops` origin, stronger MFA, session cookie scoped to `ops.{host}`; never reachable from a tenant session and vice versa. |
| 12 | Custom-CSS isolation mechanism (§5.7): sanitizer-only, or serve tenant CSS from a **separate origin/subdomain** with its own CSP? | **Sanitizer + scoped wrapper now** (simplest, single origin); revisit a separate CSS origin if the sanitizer proves insufficient. Owned by `M5.1`/`UX.1`. | **Sanitizer + scoped wrapper** ✅ 2026-10-16 — allowlist sanitizer + tenant wrapper class on the existing origin; no extra infra in v1; separate CSS origin only if the sanitizer proves insufficient. Owned by `M5.1`/`UX.1`. |

*(Each is presented with a recommendation per the design-as-options rule; the user's answers/resulting
changes are recorded here.)*

---

### 9. Test / acceptance plan (how UX.0 is "done")

- [ ] **Inventory complete:** every family (A–E) enumerated with route + auth + owner + status; no
  page left unnamed.
- [ ] **Route map complete:** every page has a concrete URL under the agreed namespace; auth-redirect
  and method/response conventions stated; subdomain variant noted.
- [ ] **M-task audit complete:** every M-task classified (page/feeds/backend); every page traced to
  an owning or feeding task; gaps flagged with a resolution.
- [ ] **Options + recommendations** present for each open decision (§4/§8); user answers recorded.
- [ ] **HTML companion** produced + HTMLParser-validated; presented with both grill verdicts.
- [ ] **User approval** → `Status: APPROVED` (user only).

### 10. Verify & rollback

- **Verify:** HTMLParser clean on `019-page-inventory-and-ia.html`; doc self-consistent (every §5.1
  route appears in §5.2 and vice-versa); `make fmt` clean (Markdown/HTML only, no code).
- **Rollback:** design-only — revert the doc + HTML (git). No route exists until `M2.5`/`M5.1` build.

---

### 11. Self-grill (round 1, dependency-first)

**1. Simplest version shipping `UX.0`'s criteria?** Inventory (tables) + route map + M-task audit;
options kept to the 5 that actually fork the design (D1–D5). Nothing else needed.

**2. Two alternatives + cost?** D1-A vs D1-B (cost of B: unauthenticated tenant resolution gap);
D3 server-rendered vs SPA (cost of SPA: Node toolchain + client RBAC drift + small-libs violation).

**3. Where does it break at 10×?** At ~12+ console nav items the flat nav (D4) becomes cramped →
revisit Keycloak 3-tier; at many tenants, path-mode URLs remain stable (no per-tenant host cost).
Both flagged, not solved now.

**4. Event/OpenAPI contract change?** None (design-only). Route names become a stable URL contract
on approval.

**5. Anything made non-immutable?** No. Audit viewer (C13) is read-only over append-only `audit_log`.

**6. Every new row carries tenant_id+region?** N/A — no DB in UX.0.

**7. PEP & deny-closed?** Every `admin` page gated at render time (`M3.3`), re-checked server-side;
D2 (403) is the deny surface. No page renders data it cannot authorize.

**8. New secrets/PII paths?** None. No PII in URLs/logs beyond the tenant slug.

**9. Touches another service's DB?** No.

**10. One tx for DB+outbox?** N/A.

**11. Layout holds (go.mod/go.work)?** N/A — no code; the render stack (D3) stays within existing
`chi` + stdlib, adding only a vendored HTMX+CSS asset under `UX.1`.

**12. SPI seam where extensible + default?** Theme/token + shell seams declared with defaults;
core pages explicitly sealed (rule 10: i18n/notifications deferred).

**13. Deps justified?** None in UX.0; D3 defers the only asset (HTMX/CSS) to `UX.1`.

**14. Minimal diff?** Design-only; the smallest doc that fixes the contract.

**15. Demo/verify + rollback?** §9/§10.

**16. Serves which milestone?** `UX.0` → unblocks `UX.1`–`UX.6` and the `M2.5`/`M5.1` gates.

**17. Buildable from the doc alone?** The *wireframe* tasks (`UX.2`–`UX.5`) can enumerate every page
and route from §5 without guessing; residual unknowns are the §8 decisions (each with a default),
so a wireframe task can proceed on the recommendation while the user confirms. No missing page,
route, or owner.

**Self-verdict: APPROVED WITH CHANGES** (none blocking) — round-2 critic applied (§12).

### 12. Independent critic verdict

**Round 2 — `design-critic` (agent, read-only), 2026-10-16 → `APPROVED WITH CHANGES`.**
Restatement: design-only page inventory & IA for UX.0; path-mode issuer `/t/{tenant}/*` confirmed
against `modules/authn/internal/mount/mount.go:78`; admin API root-level confirmed against
`modules/directory/internal/httpapi/router.go:21–39`; no blocking structural errors.

Findings + disposition (all applied in same change):
1. *(major)* §0b sealed rationale implicit → **applied**: explicit *"sealed because … v1 URL/page
   contract, no runtime page-registration consumer"* + i18n deferral restated as rule-10.
2. *(major)* UI→API boundary unspecified → **applied**: §5.2 UI→API note (UI tenant-prefixed, API
   root, tenant from verified session, same-origin) + §8 Q2 constraint on `M5.1`.
3. *(major)* Consent ownership ambiguous → **applied**: A5 pinned to **engine default first** with a
   trigger + §8 Q3.
4. *(major)* Serving-module boundary absent → **applied**: §5.1 serving-modules note (auth+account →
   `authn`; console → `M5.1` surface; OIDC JSON stays `authn`).
5. *(minor)* No implementation walkthrough → **applied**: §0c "design-task artifacts".

Non-blocking note (applied): §8 Q2 states the console→root-API constraint.
Route-namespace consistency, why-preamble completeness, options-with-defaults, and the acceptance
plan were each verified and required no change.

**Round 3 — `design-critic` (agent, read-only), 2026-10-16 → `APPROVED WITH CHANGES`.** Re-grill of
the **materially-changed** doc after all 12 §8 decisions (new operator Family E, custom CSS, consent
change, admin-API move). Findings + disposition (all applied in same change):

1. *(major)* Operator console declared both "deferred" (§1.1/§1.2) and "build now" → **applied:**
   §1.1 lists family 5 (operator), §1.2 drops the deferral; Family E is in scope.
2. *(major)* §5.4(b) said SCIM/compliance UI "stay API/CLI-only", contradicting Q7 → **applied:**
   (b) rewritten — C15/C16 under `M5.1`, onboarding in E4 (`M5.5`).
3. *(major)* Q3 "engine-integration risk" contradicted approved `016` §7.6a/§7.10 & the research →
   **applied:** risk removed; consent is a `M2.5` login-handler step (not an engine override); no
   §7.13 trigger.
4. *(major)* §5.7 "per-tenant CSP" does not hold on the chosen shared origin → **applied:** reworded
   to a **fixed shared strict CSP** + delivery (nonce'd `<style>`/same-origin `.css`); per-tenant CSP
   explicitly *not* promised without the rejected separate origin.
5. *(major)* Deny-closed rule left "re-mount **or alias**" + undefined check location/codes →
   **applied:** re-mount required, root registration removed; enumerated 401/403/404; check = gateway
   PEP (`M3.3`).
6. *(medium)* §5.2 impact named the wrong test (boundary test is import-graph only) → **applied:**
   names `admin_integration_test.go`, `demo.sh`, `main.go:338` surface string; boundary test unchanged.
7. *(medium)* Stale "open" text + C1–C14 counts → **applied:** Q9/Q11 marked decided; counts C1–C16;
   `UX.4` consumes Family E too.
8. *(medium)* Family E had no serving module/routing → **applied:** §5.1 serving-module + §5.2
   operator-host routing note.
9. *(medium)* Branding "rides the existing `Effective`" but `017` registry is closed → **applied:**
   `ui.branding.*` keys added via `Registry.RegisterPolicy` (fail-closed), owned by `G1`.
10. *(medium)* Custom-CSS decision had no research pass → **applied:** §5.7 binding-status
    precondition (bounded `deep-research` before `M5.1` treats it as a build spec).
11. *(medium)* HTML disagreed with `.md` (KPI counts, §13-vs-§8 refs, "custom CSS deferred") →
    **applied:** HTML synced (§11 below/companion).
12. *(low)* Wrong rule citation → **applied:** `STRUCTURE.md` §2 **rule 8**.
13. *(low)* `MILESTONES.md` UX.0/UX.4 rows stale → **applied:** both updated for the operator family +
    C15/C16.

### 13. Approval record

| Date | Who | Decision | Evidence |
| --- | --- | --- | --- |
| 2026-10-16 | user | **APPROVED** — 019 (UX.0 page inventory & IA); all 12 §8 decisions recorded; round-3 `design-critic` APPROVED WITH CHANGES, all 13 findings applied. | chat 2026-10-16 |
