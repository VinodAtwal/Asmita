# Axis 2 — Route→permission mapping, action naming, and coverage tests

Access date for all sources: 2026-12-09.

## How frameworks attach authorization to routes

**Spring Security** declares rules at the request level, matched by URL pattern **and HTTP
method**, e.g. `requestMatchers(HttpMethod.GET).hasAuthority("read")` /
`requestMatchers(HttpMethod.POST).hasAuthority("write")` /
`anyRequest().denyAll()`
([authorizeHttpRequests](https://docs.spring.io/spring-security/reference/servlet/authorization/authorize-http-requests.html)
— accessed 2026-12-09, High confidence, Primary). The docs state the design intent verbatim:
**"Denying the request by default is a healthy security practice since it turns the set of rules
into an allow list."** Matching is first-match-wins, so specific rules precede general ones.

Spring Security **6 changed the default for unmatched endpoints to deny**: "In Spring Security 5,
the default for unmatched endpoints is to abstain (which has the effect of permitting the request),
and the default in Spring Security 6 is to deny"
([spring-security issue #11967](https://github.com/spring-projects/spring-security/issues/11967) —
accessed 2026-12-09, High confidence, Primary). This is a framework explicitly moving toward
default-deny over a major version.

**ASP.NET Core** attaches authorization as **endpoint metadata** (`[Authorize]` /
`RequireAuthorization()` on the route mapping) and the middleware evaluates the matched endpoint's
metadata before dispatch. Endpoints *without* metadata fall to the **fallback policy**:
"By default, the fallback policy is null, so authorization isn't required" — which is why the
docs recommend `SetFallbackPolicy(requireAuthenticatedUser)` as the "secure-by-default" option:
"This secure-by-default approach **protects newly added endpoints** that don't specify
authorization metadata"
([policy-based authorization](https://learn.microsoft.com/en-us/aspnet/core/security/authorization/policies)
— accessed 2026-12-09, High confidence, Primary). So ASP.NET's *per-route metadata* model needs
an explicit fallback to become default-deny; Spring's model is default-deny out of the box (v6).

**Takeaway for Asmita**: both viable declaration styles exist — (i) metadata on the route
(ASP.NET style: extend `gateway/contract.Route`) or (ii) a central table keyed by method+path
(Spring style, and the style used by every coverage-test example below). Both need an explicit
"everything else denies" rule; neither should rely on a library default (OWASP says as much —
axis 3).

## Action naming conventions

The evidence space converges on `resource:verb` / `resource.verb` strings: AWS IAM
(`s3:GetObject`), Spring's `hasAuthority("product:write")` examples, and the coverage-test repos
below (`chat:read`, `invoice:approve`, `manage-users`). Asmita's 25 builtin permissions already
follow `resource.verb` (`user.read`, `tenant_config.write`), so no rename is needed; the mapping
question is purely *which route demands which key*. (No source argues for a different convention
for a small RBAC surface; GraphQL is the one context where route-level mapping is called an
anti-pattern — authorization must sit at the business-logic level there
([AuthZEN patterns §5.1.3](https://openid.github.io/authzen/patterns.html) — accessed 2026-12-09,
High confidence, Primary) — Asmita has no GraphQL.)

## Resource id extraction

No standard prescribes it; the pattern in the wild is: the permission's **resource type** comes
from the route's classification, the **resource id** from the path parameter (`{id}`, `{role}`,
chi's `r.URLParam`), and routes without an id (collections: `GET /admin/v1/users`) check against
the **collection-level** resource (e.g. `resource="user", id=""` — a scope-level check). The
kindatechnical generated-matrix article makes the related point that list endpoints need a data
assertion (no cross-tenant rows) in addition to the status code
([Testing Your Identity System Continuously](https://kindatechnical.com/identity-and-access/testing-your-identity-system.html)
— accessed 2026-12-09, Medium confidence, Low tier — teaching material, but consistent with the
repo examples).

## Coverage tests: concrete, real-repo examples

This is the strongest evidence cluster — "every route must be classified" is a widely repeated CI
guard:

1. **MLflow** — `tests/server/auth/test_authorization_coverage.py`: "every route the basic-auth
   server serves must resolve to an authorization decision, or be listed in the debt list";
   `test_no_ungated_fastapi_native_routes` fails "a new one [as] a failing test rather than a 403
   first seen in production"
   ([GitHub](https://github.com/mlflow/mlflow/blob/master/tests/server/auth/test_authorization_coverage.py)
   — accessed 2026-12-09, High confidence, Primary source = repo).
2. **ARTEX (Go)** — `server/routes_test.go`: `TestEveryRouteHasPermission` iterates the real route
   table, asserts every route carries a permission, that the `Public` routes are *exactly* a
   checked-in `wantPublicRoutes` list, and then drives the **real auth middleware** over every
   route without credentials asserting only public routes pass; a second test asserts the real
   handler answers 401 on every authenticated route
   ([GitHub](https://github.com/BaaRai/ARTEX/blob/main/server/routes_test.go) — accessed
   2026-12-09, High confidence, Primary source = repo). **Closest analogue to Asmita's Go shape.**
3. **Gin ratchet pattern** — one policy table keyed by `method + route template`; two tests: one
   diffs `router.Routes()` against the table (policies for non-existent routes fail — catches
   renames), one compares uncovered routes against a checked-in `legacy_routes.txt` that "may
   shrink, must never grow"
   ([fenixara.com article](https://fenixara.com/a-ratchet-test-that-stops-new-gin-routes-shipping-without-an-authorization-policy/)
   — accessed 2026-12-09, Medium confidence, Low tier — blog, but the code is concrete).
4. **archestra** — `access-control.test.ts`: "every route and page gate names an action its
   resource has" (validates the mapping against the permission vocabulary, so a typo'd/unknown
   action fails CI rather than silently denying-or-wrong)
   ([GitHub](https://github.com/archestra-ai/archestra/blob/main/platform/shared/access-control.test.ts)
   — accessed 2026-12-09, High confidence, Primary source = repo).
5. **kindatechnical generated matrix** — enumerate `app.routes`, fail if any route lacks a declared
   permission (`test_every_route_declares_a_permission` names the offender), then run every route
   as every persona and compare status to the declaration
   ([article](https://kindatechnical.com/identity-and-access/testing-your-identity-system.html) —
   accessed 2026-12-09, Medium confidence, Low tier).
6. **Finsys/dockhand** — static source-scan test: every handler must be in the public allow-list
   or carry a recognized auth gate, else build fails
   ([GitHub](https://github.com/Finsys/dockhand/blob/main/tests/route-authz-coverage.test.ts) —
   accessed 2026-12-09, High confidence, Primary source = repo).

**Design input**: the winning combo appears to be (i) permission declared *with* the route
(single source of truth), (ii) a test that diffs the real router's route set against the
declarations (no unclassified route, no orphan declaration), (iii) the public/exempt set checked
in as an explicit list, and (iv) a dynamic matrix that executes allow/deny per role.
