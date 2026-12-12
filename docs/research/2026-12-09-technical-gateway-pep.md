---
topic: "gateway policy-enforcement-point (PEP)"
type: "technical"
goals: "Design inputs for design 036c (M3.3): PEP placement + pattern, route→permission mapping, fail-closed posture under PDP outage, principal extraction for first-party admin APIs, coverage assurance + live PDP-down proof"
date: "2026-12-09"
methodology: "Research pass conducted in-session via direct web search/fetch across 5 axes (the planned sub-agent fan-out hit the provider's free-usage limit; same citation discipline kept). Citations inline per references/citations.md. Confidence levels: High / Medium / Low. Source tiers: Primary / Established / Low. Dual output: flat report + per-axis notes in docs/research/2026-12-09-technical-gateway-pep/."
---

# Research Report — Gateway policy-enforcement-point (PEP)

> **Type:** technical | **Date:** 2026-12-09 | **Constraints:** Asmita (Go, chi, modular monolith,
> small-libs policy, deny-closed rule 7); first-party admin API only for this task's first ship
> (user decision Q-U2 = admin-first, citizen endpoints later)
>
> **Goals:**
> - Which PEP pattern fits an in-process chi gateway (middleware vs per-route wrapper vs sidecar), and what failure modes each brings
> - How to declare/route HTTP method+path → permission action + resource id, and how products prove *every* route is classified
> - Fail-closed precedent: what "PDP-down ⇒ deny" looks like in mature systems (status codes, timeouts, exemptions like health)
> - Principal extraction for a first-party admin API before an admin console exists: session cookie vs bearer vs introspection; bootstrap-admin pitfalls
> - How products demo/verify "PDP down ⇒ denied live" (chaos tests, fault injection, integration proofs)

---

## Why We're Researching This

### Problem Statement

M3.2 shipped the `Check` seam + default PG PDP, but nothing in the HTTP path calls it: `/admin/v1`
(31 routes across directory + authz) currently has **zero request-time authentication**, route
declarations carry no permission metadata (`gateway/contract.Route` = method/path/handler only), and
the session cookie→subject resolver lives in `authn/internal` where the gateway may not import it
(boundary rule). Before design `036c` (the gateway PEP) can be drafted, five open questions must be
answered from evidence rather than improvised: where the enforcement point sits, how routes map to
the 25-permission vocabulary, what deny looks like when the PDP is down, where a principal comes
from on an admin request today, and how "all data paths + PDP-down shown live" is proven.

### Value

Answering these gives `036c` an implementation-ready shape: an enforceable route→permission
contract, a deny-closed posture with precedents (not ad-hoc status codes), a principal source that
respects rule 4 (tenant/identity only from the verified carrier — never request input), and a
demonstrable PDP-outage deny for the Part 4 proof gate. It unblocks M3.3 (`Depends` M3.2 ✓) and,
through it, M3.4/M3.5.

### Criticality & Priority

Owning task: **M3.3** (GH #88), *Depends* → M3.2 `[x]`; *Done when* → **PEP in all data paths;
PDP-down ⇒ denied shown live**. Blast radius if the design is wrong: an authorization layer that
fails open (data exposure), a PEP that silently skips unclassified routes (coverage holes), or a
principal source that trusts request input (impersonation — rule 4/7 violation). Priority: next in
the Part 4 spine; M3.4 (attribute visibility) and M3.5 (decision audit) both sit on it.

---

## Findings (per axis)

Full per-axis evidence with citations lives in `docs/research/2026-12-09-technical-gateway-pep/`
(five notes files). Summary of what each axis established:

1. **PEP placement** — The AuthZEN *Authorization Design Patterns* doc (standards track,
   2026-12-03) prescribes exactly Asmita's situation: do **not** stack a proxy PEP in front of an
   API gateway; instead "make the Gateway itself behave like a PEP" via the **External API
   Call / Resource-Enforcer** pattern — the enforcement point lives in-process, as "a code wrapper
   around this external authorization call" to the PDP ([patterns §5.1.3/§5.3](https://openid.github.io/authzen/patterns.html)).
   The proxy alternatives (Envoy ext_authz 200 ms hop, Istio sidecar) add operational surface
   Asmita's small-libs policy rejects. Framework precedent for in-process middleware: Spring
   Security filter chain, ASP.NET `UseAuthorization` before dispatch. → **chi middleware inside
   `modules/gateway`** is the evidence-backed placement; per-route wrappers are the fallback if
   global middleware proves insufficiently testable.

2. **Route→permission mapping** — Two declaration styles exist in the wild: metadata on the route
   (ASP.NET `RequireAuthorization`) vs a central method+path table (Spring matchers, all six
   coverage-test repos). Both require an **explicit default-deny rule** — Spring Security 6 made
   unmatched-endpoint-deny the default precisely because v5's abstain-implies-allow was a defect
   ([#11967](https://github.com/spring-projects/spring-security/issues/11967)). Action naming
   `resource.verb` is the converged convention (AWS `s3:GetObject`, `chat:read`, Asmita's own 25
   seeds) — no rename needed. Resource id comes from the path param; id-less collection routes
   check the collection-level resource. → **extend `gateway/contract.Route` with an optional
   permission field (named-field literals are additive) OR a central cmd-level map** — grill
   decision, with the coverage test mandatory either way.

3. **Fail-closed outages** — Industry default is deny-on-failure: Envoy `failure_mode_allow`
   **defaults false** (deny + 403 on authz outage/5xx; 200 ms default timeout). OWASP mandates
   deny-by-default, permission validation on *every* request via *one* site-wide component,
   server-side "at the gateway" enforcement, fail-secure on exceptions, and "deny all access if
   the application cannot access its security configuration information"
   ([Authorization cheat sheet](https://cheatsheetseries.owasp.org/cheatsheets/Authorization_Cheat_Sheet.html),
   [Developer Guide](https://devguide.owasp.org/en/04-design/02-web-app-checklist/07-access-controls),
   ASVS V4.1.1/V4.1.5/4.3.5). **Conflict flagged**: Istio with *no* policy is fail-open — Asmita
   must not import that default; its equivalent of Istio's "allow-nothing" is an explicit exempt
   list + deny-everything-else. Status codes: **401 = no principal, 403 = denied** (Keycloak's
   measured split); RFC 9457 `application/problem+json` for the body; **403 (not 503) even for
   PDP-down** — a 503 advertises control-plane state and invites retry storms; the deny must be
   indistinguishable from a policy deny on the wire, distinguishable only in logs/metrics.
   Health routes stay exempt as an explicit enumerated class (they must survive a PDP outage).

4. **Admin principal extraction** — Keycloak's admin API authenticates with **bearer tokens**
   (OIDC token endpoint; service accounts for machines) and authorizes per-resource via split
   roles; Grafana uses a **session cookie** for the UI, basic/service-account tokens for the API,
   and ships the canonical **default-credentials anti-pattern** (`admin_password = admin`) that
   Asmita must never copy — bootstrap credentials come from env at provision time (Keycloak's
   `KC_BOOTSTRAP_ADMIN_*` is the modern shape; Asmita rule 7 already demands this). Cookie-carrier
   defenses are OWASP's SameSite + Origin/Referer validation (ASVS V4.2.2) — already partially
   built (032c Origin defence, 033 cookie matrix). **The gap**: neither carrier seam is exported
   today — session resolver is `authn/internal`; an opaque-AT introspection seam does not exist at
   all (and `access_token_format` defaults to opaque, making bearer validation the *heavier* path).
   → **session cookie via a new `authn/contract` resolver seam** is the evidence-backed carrier:
   matches the RBAC data model (admin = user with `tenant-admin` role), matches the future M5.1
   console BFF, and is one seam instead of two.

5. **Coverage + PDP-down proof** — Six real projects (MLflow, ARTEX in Go, gin ratchet,
   archestra, dockhand, kindatechnical) guard "every route classified" in CI by diffing the real
   route table against the classification, with the exempt set as a checked-in exact list and
   offenders named in the failure. Asmita's flat `[]contract.Route` registry makes this cheap.
   For "shown live": OWASP asks directly "does the application terminate safely when an access
   control check fails, even under abnormal conditions?"; the convincing demo is the **real binary
   with the PDP's backing store actually gone** (DB stopped or catalog unreachable) returning the
   same 403 as a policy deny, paired with a deterministic CI test using an injected failing
   checker. Fault proxies (Toxiproxy) are unnecessary for an in-process PDP.

## Synthesis — design inputs for `036c`

The five answers compose into a coherent shape (each row is a grill question with the
evidence-backed recommendation; the design doc will carry the full option set):

| # | Design question | Evidence-backed recommendation |
| --- | --- | --- |
| D1 | PEP placement | chi middleware (`r.Use`) inside `modules/gateway` — AuthZEN "gateway behaves as PEP" pattern; OWASP "single site-wide component… at the gateway" |
| D2 | Route→permission declaration | permission declared **with** the route (`Route` gains an additive field) + a mandatory route-table-vs-classification coverage test with an exact exempt list; explicit default-deny for anything unclassified |
| D3 | Scope (Q-U2 reserved this call) | admin-first (`/admin/v1`, 31 routes) per user decision Q-U2(a); citizen/self-service endpoints stay behind their existing session+step-up gates and widen in a later task |
| D4 | Principal source | exported `authn/contract` session-resolver seam, cmd-wired (boundary-legal); no bearer/introspection in this task; identity never from request input (rule 4) |
| D5 | Deny semantics | no principal ⇒ 401; deny **or** PDP failure/timeout/no-registry ⇒ **403** + RFC 9457 problem+json, no policy internals on the wire; exempt routes enumerated (health, static assets, authn flow endpoints, OIDC engine) |
| D6 | Exemptions | explicit checked-in exempt set, proven by the coverage test to be *exactly* the exempt set (ARTEX pattern) |
| D7 | Existing test/demo impact | every `/admin/v1` integration test and `scripts/demo.sh` must obtain a real principal (sign in via `/login` to a user holding `tenant-admin`) — no bypass env, no test-only back door |
| D8 | Done-when proof | CI: failing-checker integration test ⇒ 403 + coverage test green. Live: real binary, PDP backing store down, curl a gated route ⇒ 403 shown, logged as PDP-failure, handler never reached |

Open questions for the design grill (not answerable from sources): exact 401-vs-403 policy on
unauthenticated admin calls (recommendation above follows Keycloak), whether the PEP puts the
resolved principal/tenant into `libs/tenancy` context for downstream handlers (`036b` §3.3
anticipates this), and how the `tenant-admin` assignment is bootstrapped for the first demo
without a default password.

---

## Sources

- [OpenID AuthZEN specifications](https://openid.net/wg/authzen/specifications/) (accessed 2026-12-09, High, Primary)
- [AuthZEN Authorization Design Patterns](https://openid.github.io/authzen/patterns.html) (accessed 2026-12-09, High, Primary)
- [Envoy ext_authz proto reference](https://www.envoyproxy.io/docs/envoy/latest/api-v3/extensions/filters/http/ext_authz/v3/ext_authz.proto.html) (accessed 2026-12-09, High, Primary)
- [Istio security concepts](https://istio.io/latest/docs/concepts/security/) (accessed 2026-12-09, High, Primary)
- [Spring Security authorizeHttpRequests](https://docs.spring.io/spring-security/reference/servlet/authorization/authorize-http-requests.html) (accessed 2026-12-09, High, Primary)
- [spring-security #11967 (unmatched → deny in v6)](https://github.com/spring-projects/spring-security/issues/11967) (accessed 2026-12-09, High, Primary)
- [ASP.NET Core policy-based authorization](https://learn.microsoft.com/en-us/aspnet/core/security/authorization/policies) (accessed 2026-12-09, High, Primary)
- [ASP.NET Core routing (health + RequireAuthorization)](https://learn.microsoft.com/en-us/aspnet/core/fundamentals/routing) (accessed 2026-12-09, High, Primary)
- [OWASP Authorization Cheat Sheet](https://cheatsheetseries.owasp.org/cheatsheets/Authorization_Cheat_Sheet.html) (accessed 2026-12-09, High, Primary)
- [OWASP CSRF Prevention Cheat Sheet](https://cheatsheetseries.owasp.org/cheatsheets/Cross-Site_Request_Forgery_Prevention_Cheat_Sheet.html) (accessed 2026-12-09, High, Primary)
- [OWASP Developer Guide — Enforce Access Controls](https://devguide.owasp.org/en/04-design/02-web-app-checklist/07-access-controls) (accessed 2026-12-09, High, Primary)
- [OWASP Proactive Controls C1](https://top10proactive.owasp.org/the-top-10/c1-accesscontrol) (accessed 2026-12-09, High, Primary)
- [OWASP ASVS V4 Access Control (source)](https://github.com/OWASP/ASVS/blob/master/4.0/en/0x12-V4-Access-Control.md) + [issue #2063 (4.3.5)](https://github.com/OWASP/ASVS/issues/2063) (accessed 2026-12-09, High, Primary)
- [RFC 9457 Problem Details](https://www.ietf.org/rfc/rfc9457.html) (accessed 2026-12-09, High, Primary)
- [httpstatuses — RFC 9457 guide (401/403/503 mapping)](https://httpstatuses.net/guides/rfc-9457-problem-details) (accessed 2026-12-09, Medium, Low tier)
- [Phase Two — Keycloak 403/401 measured table](https://phasetwo.io/blog/keycloak-403-forbidden) (accessed 2026-12-09, Medium, Low tier — measured against Keycloak 26.7.x)
- [Phase Two — Keycloak admin CLI + token flows](https://phasetwo.io/tutorials/getting-started/admin-cli) (accessed 2026-12-09, Medium, Low tier)
- [Grafana — HTTP API authentication](https://grafana.com/docs/grafana/latest/developer-resources/api-reference/http-api/authentication/) (accessed 2026-12-09, High, Primary)
- [Grafana — Admin HTTP API requirements](https://grafana.com/docs/grafana/latest/developer-resources/api-reference/http-api/admin) (accessed 2026-12-09, High, Primary)
- [Grafana — configure Grafana (default admin_password)](https://grafana.com/docs/grafana/latest/setup-grafana/configure-grafana) (accessed 2026-12-09, High, Primary)
- [Grafana — security hardening (cookie SameSite/Secure)](https://grafana.com/docs/grafana/latest/setup-grafana/configure-security/configure-security-hardening) (accessed 2026-12-09, High, Primary)
- [MLflow test_authorization_coverage.py](https://github.com/mlflow/mlflow/blob/master/tests/server/auth/test_authorization_coverage.py) (accessed 2026-12-09, High, Primary — repo)
- [ARTEX server/routes_test.go (Go route-coverage precedent)](https://github.com/BaaRai/ARTEX/blob/main/server/routes_test.go) (accessed 2026-12-09, High, Primary — repo)
- [archestra access-control.test.ts](https://github.com/archestra-ai/archestra/blob/main/platform/shared/access-control.test.ts) (accessed 2026-12-09, High, Primary — repo)
- [dockhand route-authz-coverage.test.ts](https://github.com/Finsys/dockhand/blob/main/tests/route-authz-coverage.test.ts) (accessed 2026-12-09, High, Primary — repo)
- [fenixara — gin ratchet test](https://fenixara.com/a-ratchet-test-that-stops-new-gin-routes-shipping-without-an-authorization-policy/) (accessed 2026-12-09, Medium, Low tier)
- [kindatechnical — generated authorization matrix](https://kindatechnical.com/identity-and-access/testing-your-identity-system.html) (accessed 2026-12-09, Medium, Low tier)
- [kindatechnical — role/permission route table lesson](https://kindatechnical.com/golang/lesson-80-role-based-access-control.html) (accessed 2026-12-09, Medium, Low tier)
