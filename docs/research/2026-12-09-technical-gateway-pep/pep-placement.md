# Axis 1 — PEP placement & pattern (in-process middleware vs sidecar vs per-route wrapper)

Access date for all sources: 2026-12-09.

## AuthZEN: the standard vocabulary

The AuthZEN working group's **Authorization API 1.0** was approved as an OpenID Final
Specification in January 2026; its stated purpose is to let "Policy Decision Points (PDPs) and
Policy Enforcement Points (PEPs) communicate authorization requests and decisions to each other
without requiring knowledge of each other's inner workings"
([OpenID AuthZEN specifications](https://openid.net/wg/authzen/specifications/) — accessed
2026-12-09, High confidence, Primary). Asmita's `authz/contract.Checker` already is the client
side of that relationship: the PEP will be the caller.

The more architecturally useful document is the working group's **Authorization Design Patterns**
(standards track, published 3 December 2026, editor A. Babeanu)
([openid.github.io/authzen/patterns.html](https://openid.github.io/authzen/patterns.html) —
accessed 2026-12-09, High confidence, Primary). It catalogues six patterns and is explicit that
"PEP" means different things in each:

**Traditional PEP (§5.1)** is the XACML-era model: "The PEP component is a proxy-like agent placed
in front of the resource to protect and serves as its 'authorization firewall'. It captures all
requests incoming to the Resource Server, and asks the PDP to decide whether to allow or deny each
request. The Resource Server only ever receives the requests that are allowed to go through." It
"works at the protocol level, typically over HTTP (it is basically a reverse-proxy server)". It
fits REST APIs, "particularly well suited… since each full API URL is a resource".

**External API Call / Resource-Enforcer (§5.3)** is the in-process model: "the resource server
itself makes API calls to an external Dynamic Authorization system that acts as the PDP. The PEP
resides here inside the resource server's own business logic, and is generally just a code wrapper
around this external authorization call." Benefits listed: works for custom/in-house apps and REST
APIs, "simpler deployments (no external PEP)", but "requires code changes" and can add latency
"which can be reduced by placing the PDP near the resource to protect".

Two passages matter directly for Asmita's shape:

1. **On API gateways specifically** (§5.1.3 "When Not to use"): "API Gateways — The API Gateway
   itself is a proxy. One would therefore not add another proxy (a PEP) in front of it. Instead,
   the trick here is to make the Gateway itself behave like a PEP — see 'External API Call'
   pattern." Asmita's `modules/gateway` is exactly this: the single flat router every route is
   registered into, so the prescribed pattern is an in-process enforcement layer inside it.
2. **On granularity** (§5.3.1 note): "An API Gateway or any other proxy will likely only be able
   to enforce coarse-grained policies, since it can only access the request itself (Method, Body,
   Access_token)." For Asmita's RBAC (`resource.verb` on method+path) this limitation does not
   bite: the permission vocabulary was designed at exactly the granularity a request carries.
   Field-level / object-ownership nuance is deferred to M3.4 (attribute visibility) and the RLS
   layer.

## What the proxies and frameworks actually do

**Envoy ext_authz** is the canonical sidecar/proxy PEP: an HTTP filter that forwards the request
context to an external authz service. Its configuration includes a **default timeout of 200 ms**
for the authz call and `failure_mode_allow` (default **false** = deny on authz failure) — see
[ext_authz proto reference](https://www.envoyproxy.io/docs/envoy/latest/api-v3/extensions/filters/http/ext_authz/v3/ext_authz.proto.html)
— accessed 2026-12-09, High confidence, Primary). It adds a network hop per request and a new
operational dependency — the trade-off Asmita avoids by staying in-process.

**Istio AuthorizationPolicy** runs an authorization engine inside the sidecar proxy: "When a
request comes to the proxy, the authorization engine evaluates the request context against the
current authorization policies, and returns the authorization result, either ALLOW or DENY"
([Istio security concepts](https://istio.io/latest/docs/concepts/security/) — accessed 2026-12-09,
High confidence, Primary). Same placement class as Envoy.

**In-process framework precedents** (both run the authorization decision inside the same process,
in middleware, before the handler):

- **Spring Security** — a servlet filter chain (`AuthorizationFilter`) that is "the last filter in
  the chain" before handlers; rules declared per method+authority
  ([Spring Security authorizeHttpRequests](https://docs.spring.io/spring-security/reference/servlet/authorization/authorize-http-requests.html)
  — accessed 2026-12-09, High confidence, Primary).
- **ASP.NET Core** — `UseAuthentication`/`UseAuthorization` middleware that "can see which endpoint
  was selected by UseRouting" and applies the endpoint's policy "before UseEndpoints dispatches to
  the endpoint" ([ASP.NET routing docs](https://learn.microsoft.com/en-us/aspnet/core/fundamentals/routing)
  — accessed 2026-12-09, High confidence, Primary). Authorization is **metadata on the route**
  (`RequireAuthorization()`), not a central table — see axis 2.

## Synthesis for Asmita

Three candidate placements exist, all legitimate:

| Option | AuthZEN pattern | Verdict |
| --- | --- | --- |
| (a) chi middleware inside `modules/gateway` (one `r.Use`) | External API Call / Resource-Enforcer, gateway-as-PEP variant | Recommended — the patterns doc names this exact situation ("make the Gateway itself behave like a PEP"); one choke point; no new dependency; PDP is in-process so no latency story |
| (b) per-route wrapper at registration (wrap each handler) | External API Call, per-resource | Equivalent security, but enforcement can be forgotten per route unless a coverage test exists (axis 5); no single `r.Use` choke point |
| (c) sidecar/proxy PEP (Envoy-style) | Traditional PEP | Rejected — small-libs policy, no mesh in dev/CI, new operational surface, and the patterns doc says *not* to stack a proxy in front of an API gateway |

Option (a) collapses into (b) in coverage terms only if a test proves every route passes through
the middleware — which is trivially true for chi `r.Use` (global) but must still be proven for the
**classification** of each route (axis 5).
