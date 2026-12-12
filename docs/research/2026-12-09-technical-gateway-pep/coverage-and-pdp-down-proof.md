# Axis 5 — Coverage assurance + proving "PDP-down ⇒ denied" live

Access date for all sources: 2026-12-09.

## Proving every route is covered

The pattern is repeated across at least six real projects (full details in
`route-action-mapping.md`): a test that enumerates the **real registered route set** and diffs it
against the **authorization classification**, failing CI with the offending route named. Canonical
shapes:

- **ARTEX (Go)** — `TestEveryRouteHasPermission`: every route carries a permission; the exempt
  (`Public`) set equals a checked-in list exactly; the real middleware is then driven over every
  route unauthenticated, asserting only exempt routes pass
  ([repo](https://github.com/BaaRai/ARTEX/blob/main/server/routes_test.go) — accessed 2026-12-09,
  High, Primary). Includes a floor check (`len(perms) < 250 ⇒ route table looks incomplete`).
- **MLflow** — uncovered-route list must be empty or documented as debt
  ([repo](https://github.com/mlflow/mlflow/blob/master/tests/server/auth/test_authorization_coverage.py)
  — accessed 2026-12-09, High, Primary).
- **Gin ratchet** — policies-diff-routes test + a shrink-only baseline file
  ([article](https://fenixara.com/a-ratchet-test-that-stops-new-gin-routes-shipping-without-an-authorization-policy/)
  — accessed 2026-12-09, Medium, Low tier).
- **archestra** — every gate must name an action the permission vocabulary actually contains
  ([repo](https://github.com/archestra-ai/archestra/blob/main/platform/shared/access-control.test.ts)
  — accessed 2026-12-09, High, Primary).

The OWASP mandate behind it: "Force all requests to go through access control checks unless
public" + "Use a single site-wide component" + ASVS 4.3.5 (every object covered by a policy or
rejected) — see `fail-closed-outages.md`.

**Design input for 036c**: Asmita's single flat `[]contract.Route` registry makes the diff test
cheap: build the real router, walk `chi`'s route table (or the registry itself), assert (i) every
route's method+path resolves to a classification, (ii) the exempt set equals an explicit checked-in
list, (iii) no classification references an action outside the 25-permission seed, and (iv) an
unauthenticated request over every gated route never reaches its handler.

## Deny-by-default route matching

- Spring Security 6: unmatched endpoint ⇒ deny (issue #11967, axis 2).
- ASP.NET: fallback policy must be *configured* to deny/require-auth — default `null` is allow
  (axis 2). Lesson: default-deny must be **explicit in our code**, not inherited.
- Istio: no policy ⇒ allow-all; ≥1 policy ⇒ implicit deny; recommend "allow-nothing" first
  (axis 3). Lesson: an explicit allow-list of exempt routes with deny-everything-else is the
  Asmita equivalent of the allow-nothing pattern.
- OWASP: explicit config preferred over framework defaults (axis 3).

## Proving fail-closed behavior

**The documented behavior**: Envoy `failure_mode_allow=false` (default) denies on authz-service
failure/5xx/timeout — this is the industry's reference implementation of "PDP down ⇒ denied"
([ext_authz reference](https://www.envoyproxy.io/docs/envoy/latest/api-v3/extensions/filters/http/ext_authz/v3/ext_authz.proto.html)
— accessed 2026-12-09, High, Primary). Istio tests the equivalent via authorization-policy
evaluation on control-plane skew (no separate fault-injection tool required for the *decision*
path).

**Testing guidance**: OWASP Authorization Cheat Sheet explicitly asks the question Asmita must
answer: "Does the application terminate safely when an access control check fails, even under
abnormal conditions?" and says unit/integration tests should cover "is access being denied by
default?"
([cheat sheet](https://cheatsheetseries.owasp.org/cheatsheets/Authorization_Cheat_Sheet.html) —
accessed 2026-12-09, High, Primary).

**What makes a convincing live demo** (analysis, anchored on the above): the Done-when says
"PDP-down ⇒ denied **shown live**". Options ranked by evidentiary strength:

1. **Real binary + real fault** — run the actual `asmita` binary against the dev Postgres, take
   the PDP's backing connection/registry away (stop the DB, or start with the authz catalog
   unreadable), and curl a gated admin route: expect the same 403 as a policy deny, with the deny
   recorded in logs. Strongest: it exercises the shipped binary end-to-end. Risk: stopping the DB
   also breaks unrelated reads the PDP needs — but that *is* the failure mode (checker error ⇒
   deny), so it is faithful. Needs care that the request fails at the PEP, not earlier (e.g. a
   route handler that itself needs the DB must never be reached — which the proof also asserts).
2. **Integration test with an injected failing checker** — deterministic, CI-friendly, proves the
   branch but not "live".
3. **Fault-injection proxy (Toxiproxy-style)** — unnecessary complexity for an in-process PDP
   (the dependency is a DB socket, not a service hop); small-libs policy argues against it.

Recommended combo: (2) in CI as the regression guard + (1) as the demo step in the verify record —
mirroring how M3.2 recorded timeout-deny as both unit and integration proofs.

## Deny response conventions

RFC 9457 `application/problem+json` for the body; 403 as the deny status (both for policy deny and
PDP failure — see axis 3's leak analysis); no `Decision.Reason`/policy internals on the wire
(Asmita already mandates local-only `Reason`); 401 (+ challenge) reserved for "no principal at
all" if the design distinguishes it (Keycloak precedent). Safe extension candidates: a stable
`type` URI and a machine code (e.g. `access_denied`), never the permission key or role names of
*other* principals.
