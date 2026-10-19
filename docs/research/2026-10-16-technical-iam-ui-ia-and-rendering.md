---
topic: "IAM user-facing surfaces — page information architecture, URL/route map, and rendering stack"
type: "technical"
goals: "Enumerate the page families a self-hosted IAM platform needs (auth flow + self-service + admin console + error states); identify universal IA/navigation and route-namespace patterns; choose a rendering architecture consistent with Asmita's small-libs / single-binary / strict-CSP posture."
date: "2026-10-16"
methodology: "Parallel web research (vendor docs, upstream consoles, ADRs, design-engineering essays). Source tiers: Primary (product docs/upstream source), Established (vendor engineering blogs), Secondary (opinion/community). Confidence: High / Medium / Low."
---

# Research Report — IAM UI information architecture & rendering stack

> **Type:** technical (with domain/competitive signals) | **Date:** 2026-10-16 | **Constraints:** Asmita is a Go modular monolith, multi-tenant, path-mode OIDC issuer, small-libs policy (no framework-scale deps), env-only config.
>
> **Goals:**
> - Enumerate the page families a self-hosted IAM platform (auth flow + self-service + admin console + error states) requires.
> - Identify universal IA/navigation and route-namespace patterns across reference IAM products.
> - Choose a rendering architecture consistent with the single-binary / small-libs / strict-CSP posture.
> - Feed `UX.0` (page inventory & IA) so `UX.1`–`UX.6` and the UI builds (`M2.5`, `M5.1`) have a fixed page/route contract.

---

## Why We're Researching This

### Problem Statement

Asmita has **no user-facing UI beyond the `M2.1` login stub** (`modules/authn/internal/loginstub` renders a single hard-coded form). The authentication surface, the end-user self-service account center, and the tenant admin console are all unbuilt and there is no agreed **page inventory**, **URL/route map**, or **rendering architecture**. `M2.5` (registration/login/account flows including attribute collection) and `M5.1` (admin console) cannot be specified — let alone built — until what pages exist, who owns them, and where they live is fixed. The one existing HTML surface (the login stub) is explicitly a placeholder, and the existing admin **API** lives at a root `/admin/v1/*` path with a dev-only tenant stand-in env var (`DIRECTORY_TENANT_ID`), while the OIDC/auth surface is tenant-prefixed (`/t/{tenant}/*`) — an inconsistency that must be resolved before a console UI is built on top of it.

### Value

This research fixes the **IA + route contract** that the whole UX track consumes: `UX.1` (tokens/components) needs to know the shells and navigation; `UX.2`–`UX.5` (wireframes) need the page list and route names; `UX.6` (handoff spec) is the "design done" gate for `M2.5` and `M5.1`. It also de-risks the *rendering* decision, which is architectural: choosing a client SPA now would import a JS toolchain, a second RBAC model in the browser, and a token-handling surface that conflicts with Asmita's small-libs policy, single-binary deploy, and deny-closed posture.

### Criticality & Priority

**Blast radius:** a wrong route namespace is cheap to change before `M2.5`/`M5.1` ship and expensive (bookmarks, SDK, tests, auth redirect URIs) afterwards; a wrong rendering stack is architectural (it determines the frontend toolchain, CSP/CSRF strategy, and where authorization is evaluated). **Owning task:** `UX.0` — *Depends:* `—` (parallel-safe) → *Done when:* inventory table approved; URL/route map complete; every existing M-task mapping audited. **Priority:** first of the UX foundation tasks (`UX.0`→`UX.1`); nothing depends on it *yet* but every later UX task and both UI builds do. It can run in parallel with Part 2 (M1) and Part 3 (M2) since it is design-only.

---

## Technology Landscape

### Overview of Approaches

Three credible ways to serve Asmita's surfaces from one Go binary:

1. **Server-rendered hypermedia** — Go `net/http` + `chi` (already the gateway router) + stdlib `html/template` + a small JS interactivity layer (HTMX) + a classless/minimal CSS base, all embedded via `embed.FS`. The server owns rendering; the browser is a swap engine. This is the exact stack chosen by a comparable single-binary Go service (`switchboard` ADR-0001) and repeatedly recommended for admin/internal tools.
2. **Client SPA** (React/Vue/Svelte + JSON API). The classic admin-dashboard shape. Requires a Node build pipeline, a JSON API surface, client-side state, and a *second* authorization model in the browser that drifts from the server's.
3. **SSR meta-framework** (Next.js/Remix). Adds a Node runtime and framework magic that duplicates an existing API; the value it buys (SSR/SEO/RSC/API routes) is largely redundant for an authenticated, same-origin tool.

### Performance and Benchmarks

- HTMX is ~14 KB minified+gzipped with no framework runtime; React DOM alone is ~42 KB before app code. For screens that are "update this panel after a form post", the smaller surface is a maintenance win. Server-rendered HTML also removes the hydration step entirely, shifting latency work to server render + DB, which dominates anyway.
- The honest cost: server-rendered hypermedia returns to the server for fine-grained interactions, so **fragment render cost and DB/I/O** become the tuning target (not bundle size). Acceptable for a tenant-scoped admin tool whose request volume is admin-scale, not consumer-scale.

### Community Health and Maturity

The server-rendered HTML-over-the-wire approach is mainstream for internal tools in 2026 (multiple Go ADRs and essays, mature HTMX). It is not a niche bet.

### Integration and Compatibility

- `chi` is **already** a chosen dependency (`STRUCTURE.md` §5, D004) — using it as the HTML router adds zero new deps.
- stdlib `html/template` + `embed.FS` + `net/http` are stdlib. The only optional new external asset is the HTMX script (a single vendored file) and a CSS base.
- Strict CSP with no inline script is *structurally* achievable because there was never anything inline to whitelist; CSRF collapses to a fetch-metadata guard; and RBAC is evaluated **at render time** in the same process that enforces the action (no second model to drift).

## Comparative Analysis

### Decision Matrix

| Approach | Fit for Asmita | New deps | Security posture | Build pipeline | Render-authz drift |
| --- | --- | --- | --- | --- | --- |
| **Server-rendered + HTMX** | High | `chi`(have) + 1 vendored JS file + CSS | Best: render-time RBAC, strict CSP, fetch-metadata CSRF, single origin | none (Go build) | none |
| Client SPA | Low | Node toolchain + framework + router + state + forms + bundler | Weaker: client RBAC mirror, token handling, CORS | Node build | high |
| SSR meta-framework | Low | Node runtime + framework | Mixed | Node build | high |

### Migration and Lock-in Risks

Server-rendered HTML has the **lowest** lock-in: templates are stdlib, and an interaction can later be upgraded to a client island on a single screen if a genuinely client-shaped requirement appears. A SPA is a one-way, toolchain-shaped commitment.

## Implementation Considerations

### Reference page families (from upstream consoles)

- **ZITADEL** serves its admin console at `/ui/console`; it is multi-tenant with an **org context switcher**; end-users can also reach self-service (password reset, MFA setup) there unless restricted. Console feature areas: default settings, resource management, user management, access control, admin assignment, audit logging.
- **Keycloak Admin Console** (new IA proposal): a top-level **Dashboard**, then **Manage** (daily-use: Users, Groups, Clients, Client scopes, Roles, centralized **Sessions**), then **Configure** (realm settings; a **Security** group: Keys, Tokens, Client registration, Security defenses; Authentication flows; Identity providers; User federation). Events/Import/Export move to the Dashboard.
- **Logto Account Center** (self-service) serves pages under `/account/*`: profile, security hub, email, phone, username, password, passkey add/manage, authenticator-app setup/replace, backup-codes generate/manage, sessions, authorized apps. Sensitive changes require **identity verification** (current password/2FA) and email/phone changes require a **verification code**.
- **Auth0 Universal Portals** / **PingOne hosted account pages**: the same self-service set (profile, MFA, password, sessions, account controls), plus **step-up (automatic MFA challenge)** on sensitive operations and back-channel logout across devices.

### Reference auth-flow pages (from OP UX guidance)

Login page, **consent page**, account-linking, registration, recovery, MFA/step-up, session-expired/re-auth, logout confirmation, and error pages. Guidance emphasises: match protection to risk; make recovery a *stack* of methods, not one fallback; plain-language errors; preserve the user's destination across re-auth; offer paste/autofill/password-manager support; announce a stronger-factor fallback whenever enrolling.

### IA/naming patterns that recur

- **Group by consequence + ownership**, not by feature adjacency: identity/profile ≠ security ≠ notifications ≠ danger zone. Put destructive actions in a clearly separate area with confirmation/re-auth.
- **Show state before controls** ("MFA enabled", "3 active sessions") as a summary strip, then the controls, then a distinct danger zone.
- Centralise **sessions** at the account/console level rather than only per-resource (Keycloak's explicit change).
- Route namespaces split along audit/host boundaries: tenant scoping in the path (`/t/{tenant}`) vs a separate console path (`/ui/console`) vs a separate account path (`/account`).

### Common Pitfalls

- Scattering security controls across profile/account/support routes.
- Presenting MFA as a single toggle instead of a verified enrolment flow with surfaced backup codes.
- Rendering destructive and routine actions at equal visual weight.
- Vague lockout/session-expiry copy that hides what actually happened.
- Deep-linking routes that break browser history (partial-vs-full render branches in HTMX).

### Security and Compliance

- Render-time authorization (one evaluation) is a **security** property, not just a DX one; it removes the class of "button shown, action rejected" drift.
- Sensitive self-service operations need re-authentication + verification codes (GDPR/account-takeover mitigation).
- PII boundary: attributes carry sensitivity (`M1.3`); the UI must render only what policy allows (`M3.4`).

---

## Key Findings

1. **Page families are stable across products.** Four families: (A) auth flow, (B) self-service account center, (C) tenant admin console, (D) error/empty/loading states. Security settings always form their own group; sessions are centralised; a danger zone is separate and guarded.
2. **A single, tenant-prefixed URL space is the natural fit** for Asmita's chosen **path-mode issuer** (`/t/{tenant}/…`): auth UI, self-service, and console all resolve the tenant from the same path segment the OIDC issuer already uses. Console/account pages are then deep-linkable and share the resolver.
3. **There is a real inconsistency to resolve in Asmita today:** the OIDC/auth surface is tenant-prefixed (`/t/{tenant}/*`) but the admin **API** is root-level (`/admin/v1/*`) with a dev-only tenant env stand-in. The target console must decide whether the tenant is carried by path or by session/token; UX.0 must surface this and hand the API-namespace call to the owning task (`M5.2`/`M3.3`).
4. **Server-rendered Go templates + HTMX + classless CSS, embedded in the binary, is the best-fit rendering stack** for a self-hosted, multi-tenant, small-libs, deny-closed IAM platform: no Node toolchain, no client RBAC mirror, strict CSP, single origin, one binary, and an upgrade path (client islands) if a screen ever needs one.
5. **Auth surfaces must be custom, not engine-rendered.** `D016` already excludes login from the engine (flows owned via `op.Storage`/`authenticate`); the login stub is the seam. The full login/registration/consent/recovery/MFA set is ours to design and build (`M2.5`).

## Strategic Recommendations

- **R1.** Adopt the four-family inventory as the canonical page taxonomy; make security its own console/account group and centralise sessions.
- **R2.** Adopt a single tenant-prefixed route space `/t/{tenant}/…` for auth UI + `/account/…` (self-service) + `/admin/…` (console) in **path mode**, mirroring the issuer path; keep subdomain mode a documented alternative.
- **R3.** Adopt server-rendered `html/template` + HTMX + classless CSS (Pico-class) + `embed.FS`, consistent with the small-libs policy; record it as an ADR (feeds `UX.1`).
- **R4.** Treat the admin-API namespace (`/admin/v1/*` root-level vs tenant-scoped) as a **cross-task finding** to be decided by the owning task, not silently changed in UX.0.
- **R5.** Bake WCAG 2.2 AA + render-time RBAC + re-auth for sensitive actions into the page inventory as per-page requirements, not bolt-ons.

## Risks and Uncertainties

- **Tenant-scoping of the admin API** (root vs path) is unresolved and owned elsewhere (medium confidence on the right answer without an authz/session design).
- **Consent screen ownership** (engine default vs custom) depends on `M2.1`'s engine behaviour; the inventory lists it but marks the owner as "engine or M2.5 custom".
- **Operator vs tenant-admin console** (platform-level tenant management, `M5.4`) may need a distinct shell; the inventory keeps the tenant console primary and flags the operator console as deferred.

## Next Steps

- `UX.0` design doc: the page inventory table + URL/route map + M-task mapping (feeds `UX.1`).
- `UX.1`: design tokens + base components + layout shells (the rendering stack ADR lands here).
- `UX.2`–`UX.5`: wireframes per family; `UX.6`: handoff spec gating `M2.5`/`M5.1`.

## Sources

- Keycloak new IA proposal (upstream) — https://github.com/keycloak/keycloak-community/blob/main/design/New%20IA%20Proposal.md
- Keycloak Admin UI architecture (upstream) — https://deepwiki.com/keycloak/keycloak/2.3-admin-ui-application
- ZITADEL Management Console overview — https://zitadel.com/docs/guides/manage/console/console-overview
- ZITADEL console architecture (Angular console + Next.js login) — https://zitadel-zitadel.mintlify.app/concepts/architecture
- Logto Account Center (self-service pages/API) — https://docs.logto.io/end-user-flows/account-settings/by-account-center-ui
- Auth0 Universal Portals (hosted self-service, step-up, back-channel logout) — https://auth0.com/docs/customize/portals/overview
- PingOne hosted account pages — https://docs.pingidentity.com/pingoneaic/end-user/hosted-pages-account.html
- OpenID UX best practices for OPs (login/consent/account-linking) — http://wiki.openid.net/w/page/12995153/Details-of-UX-Best-Practices-for-OPs
- Security settings UI patterns (password/MFA/sessions/devices) — https://setting.page/security-settings-ui-patterns
- Account settings pattern (re-auth, danger zone, per-section save) — https://uxpatterns.dev/patterns/authentication/account-settings
- Google Passkeys user journeys (enrol/enroll timing) — https://developers.google.com/identity/passkeys/ux/user-journeys
- WorkOS MFA UX best practices — https://workos.com/blog/ux-best-practices-for-mfa
- Better Web UI — authentication & account recovery reference — https://github.com/aladicf/better-web-ui
- Switchboard ADR-0001 (Go chi + html/template + HTMX + Pico + embed.FS, single binary) — https://switchboard.stump.wtf/docs/decisions/ADR-0001-web-stack-go-htmx-pico
- "Your Admin Panel Doesn't Need React" (render-time RBAC, strict CSP, fetch-metadata CSRF) — https://www.aice-lab.org/posts/server-rendered-admin-panels-htmx/
- HTMX at scale (dual render mode, fragment contracts) — https://thinhdanggroup.github.io/htmx-spa-model/
- Go + HTMX admin (partial vs full render, HX-Redirect) — https://sourcefeed.dev/a/htmx-and-go-keep-interactive-uis-honest
