# Axis 4 — Principal extraction for a first-party admin API (pre-console)

Access date for all sources: 2026-12-09.

## How IAM products authenticate their own admin APIs

**Keycloak** — the Admin REST API is authenticated with **bearer access tokens** obtained from the
realm's OIDC token endpoint (password grant via `admin-cli`, or `client_credentials` via service
accounts), then authorized per-resource by `realm-management` roles split three ways per resource
(`query-*` / `view-*` / `manage-*` — e.g. `query-users` can list but not read a user, `view-users`
can read but not write)
([Phase Two admin CLI tutorial](https://phasetwo.io/tutorials/getting-started/admin-cli) and
[403 analysis](https://phasetwo.io/blog/keycloak-403-forbidden) — accessed 2026-12-09, Medium
confidence, Low tier (vendor blog) but measured against Keycloak 26.7.x; consistent with
[Keycloak Admin REST API docs](https://www.keycloak.org/docs-api/latest/rest-api/index.html)).
The **401/403 split** is documented behavior: no/bad token → 401; valid token without authority →
403. Keycloak's first admin is bootstrapped through **environment variables**
(`KC_BOOTSTRAP_ADMIN_USERNAME` / `KC_BOOTSTRAP_ADMIN_PASSWORD`) rather than a hardcoded default —
the modern replacement for the old `admin/admin` default.

**Grafana** — three carriers: the **UI uses a session cookie** (`grafana_session`, with token
rotation and idle/max lifetimes); the **HTTP API accepts basic auth or service-account bearer
tokens**; the **Admin API requires basic auth specifically** ("To use the Admin API endpoints you
have to use Basic authentication, and the Grafana user must have the Grafana server administrator
permission" — service-account tokens are org-scoped and cannot hold server-admin)
([Grafana HTTP API auth](https://grafana.com/docs/grafana/latest/developer-resources/api-reference/http-api/authentication/)
and [Admin HTTP API](https://grafana.com/docs/grafana/latest/developer-resources/api-reference/http-api/admin)
— accessed 2026-12-09, High confidence, Primary). **The anti-precedent**: Grafana still ships a
default `admin_password = admin` on first run (`[security] admin_password`, documented default)
and documents `grafana cli admin reset-admin-password` as the recovery path
([configure Grafana](https://grafana.com/docs/grafana/latest/setup-grafana/configure-grafana) —
accessed 2026-12-09, High confidence, Primary). This is the canonical default-credentials pitfall
(CWE-1392 class) that Asmita must not copy: **no default admin password, ever**. Grafana's
cookie hardening guidance (`cookie_secure`, `cookie_samesite=strict`, `__Host-` prefix) matches
Asmita's existing session-cookie work (033).

**Zitadel / ORY** — not separately fetched; Keycloak+Grafana cover the two carrier families
(bearer token vs session cookie) with primary documentation. Gap flagged (Low confidence, no
source): Zitadel console uses OIDC tokens + machine users/PATs; Kratos has no admin API of its
own (admin access is network-isolated). Treat as unverified color, not design input.

## Cookie vs bearer for a first-party admin API

**OWASP CSRF Prevention Cheat Sheet** is the governing source for the cookie path: SameSite
semantics (`Strict` blocks all cross-site sends incl. top-level navigations; `Lax` allows safe
top-level GETs; `None` requires Secure) plus **Origin/Referer validation** as defense-in-depth,
with guidance to treat `same-site` (sibling subdomains) conservatively
([cheat sheet](https://cheatsheetseries.owasp.org/cheatsheets/Cross-Site_Request_Forgery_Prevention_Cheat_Sheet.html)
— accessed 2026-12-09, High confidence, Primary). **ASVS V4.2.2**: "Verify that the application or
framework enforces a strong anti-CSRF mechanism to protect authenticated functionality"
(all levels, CWE 352). A browser-first admin surface (M5.1 console, same-origin htmx) is the BFF
pattern: session cookie + SameSite/Origin, exactly what Asmita's authn flows already do (033's
step-up, Origin defence D6 in 032c).

**Bearer path**: an opaque access token at a resource server is validated either by **introspection
(RFC 7662)** — a network round trip per request, Keycloak exposes `/token/introspect` — or by
local validation if the token is self-contained
([Phase Two token tutorial](https://phasetwo.io/tutorials/getting-started/your-first-token) —
accessed 2026-12-09, Medium confidence, Low tier, but demonstrates both flows concretely).
Asmita's default `access_token_format` is **opaque** (016/023d), so a bearer-carrier PEP would
need an introspection seam from authn — a second cross-module contract that does not exist today.
A session-cookie carrier needs an exported session resolver (also does not exist today, but the
resolver is already built inside `authn/internal/session`).

## Bootstrap and dev-bypass pitfalls

Grafana's default `admin/admin` and the general "first admin" problem (above). Keycloak's env-var
bootstrap shows the safer pattern: **credentials come from the environment at provision time, are
never a shipped default** (matches Asmita's env-only config rule 7). No source found endorsing a
"disable auth in dev" flag; OWASP's stance (axis 3) is explicit-config-over-defaults and
fail-secure. Analysis (not sourced): a PEP bypass env var would be a rule-7/8 violation in
Asmita's own constitution — the deny-closed posture must hold in every posture including dev;
test fixtures obtain a principal the same way production does (sign in), not by bypassing the PEP.

## Synthesis for Asmita

The principal on an admin request must come from a **verified carrier** (rule 4). Two families:

| Carrier | Precedent | What Asmita lacks today | Cost |
| --- | --- | --- | --- |
| (a) session cookie (browser admin, M5.1 BFF) | Grafana UI, Asmita's own `/account` surface | an **exported** session-resolver seam (`authn/contract`) — the resolver exists but is `internal` | new contract + cmd wiring; tests sign in via `/login` to get a cookie |
| (b) bearer opaque AT | Keycloak admin API | an **introspection/token-validation seam** — does not exist | new contract + RFC 7662 plumbing; every test must run the auth-code flow to mint a token |
| (c) both | Keycloak accepts bearer; Grafana accepts both | both seams | widest surface, most code |

Q-U2 (user, 2026-12-04) scoped `036c` to **admin-first**; the admin surface today is curl/tests,
not a browser — but the *identity model* is already "a user with the `tenant-admin` role", so
carrier (a) is the one that matches both the current RBAC data model and the future console.
