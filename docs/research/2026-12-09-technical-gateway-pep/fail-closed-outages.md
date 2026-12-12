# Axis 3 — Fail-closed authorization under PDP outage (status codes, timeouts, exemptions)

Access date for all sources: 2026-12-09.

## What mature systems do when the authz backend fails

**Envoy ext_authz** — `failure_mode_allow` "specifies the behavior when the authz service is
unreachable or returns an error"; its **default is false**, i.e. **deny** when the authz service
fails, and denials are returned as **403 Forbidden**. The authz call itself has a **default
timeout of 200 ms** (gRPC and HTTP service configs both)
([ext_authz API reference](https://www.envoyproxy.io/docs/envoy/latest/api-v3/extensions/filters/http/ext_authz/v3/ext_authz.proto.html)
— accessed 2026-12-09, High confidence, Primary). So the industry-default proxy posture is
fail-closed with a sub-quarter-second budget.

**Istio** — nuanced: "For workloads without authorization policies applied, Istio allows all
requests"; but once any AuthorizationPolicy exists, requests matching no ALLOW rule are denied
(implicit deny). Istio's own docs therefore push the **"allow-nothing" pattern** — create an
explicit deny-all policy first, then add ALLOWs
([Istio security concepts](https://istio.io/latest/docs/concepts/security/) — accessed 2026-12-09,
High confidence, Primary). **Conflict flagged**: Istio's *no-policy* default is fail-open; its
*with-policy* default is fail-closed. Asmita should not import the no-policy default at all —
see synthesis.

## What the standards say

**OWASP Authorization Cheat Sheet — "Deny by Default"**: "Even when no access control rules are
explicitly matched, the application cannot remain neutral… For security purposes an application
should be configured to deny access by default." It adds a second directive that matters for how
Asmita wires this: **"explicit configuration should be preferred over relying on framework or
library defaults. The logic and defaults of third-party code may evolve over time"**
([cheat sheet](https://cheatsheetseries.owasp.org/cheatsheets/Authorization_Cheat_Sheet.html) —
accessed 2026-12-09, High confidence, Primary). Same sheet: **"Validate the Permissions on Every
Request… should allow for global, application-wide configuration rather than needing to be applied
individually to every method or class"** (i.e. one middleware, not per-handler sprinkles), and
**"Access control checks must be performed server-side, at the gateway"** (citing ASVS V4.1.1/V1.4.1)
— the direct mandate for gateway placement.

**OWASP ASVS**: V4.1.5 "Verify that access controls fail securely including when an exception
occurs" (all levels, CWE 285); V4.1.1 "enforces access control rules on a trusted service layer";
the proposed (closed, merged) requirement 4.3.5: "Verify that every object is addressed by at
least one access control policy, and when an object does not have an access control policy all
access to that object is rejected" (L2/L3, CWE 280)
([ASVS issue #2063](https://github.com/OWASP/ASVS/issues/2063) + [ASVS V4 source](https://github.com/OWASP/ASVS/blob/master/4.0/en/0x12-V4-Access-Control.md)
— accessed 2026-12-09, High confidence, Primary).

**OWASP Developer Guide (Enforce Access Controls)** lists the operational rules in one place:
"Access control should fail securely"; **"Deny all access if the application cannot access its
security configuration information"**; "Use a single site-wide component to check authorization";
"Force all requests to go through access control checks unless public"
([devguide.owasp.org](https://devguide.owasp.org/en/04-design/02-web-app-checklist/07-access-controls)
— accessed 2026-12-09, High confidence, Primary). The "cannot access its security configuration"
line is precisely the PDP-down case (checker unset / catalog unreachable ⇒ deny).

**OWASP Proactive Controls C1** spells out the failure branch: "Application code may throw an
error or exception while processing access control requests. In these cases, access control should
always be denied"
([C1](https://top10proactive.owasp.org/the-top-10/c1-accesscontrol) — accessed 2026-12-09, High
confidence, Primary).

**Spring Security** provides the framework-level precedent for default-deny on *any* unmatched
path (v6, axis 2), and its authorization filter returns **403** for policy denials (401 when the
scheme challenges for credentials).

## Status codes on deny

**RFC 9457 (Problem Details)** is the response-shape standard: `application/problem+json` with
`type`/`title`/`status`/`detail`/`instance`
([RFC 9457 §3](https://www.ietf.org/rfc/rfc9457.html) — accessed 2026-12-09, High confidence,
Primary). Its own example pairs **403 with authorization-style problems**, and current API
guidance maps the failure classes as: authentication challenge → **401** (+ `WWW-Authenticate`
header, per RFC 9110), authorization refusal → **403** (problem *type* only when remediation
differs; "Required entitlement identifier" as a safe extension), unavailable dependency →
**503** (+ `Retry-After` when retry is meaningful)
([apiguide/problem-details reference](https://apiguide.dev/specifications/problem-details) and
[httpstatuses RFC 9457 guide](https://httpstatuses.net/guides/rfc-9457-problem-details) — accessed
2026-12-09, Medium confidence, Established/Low tier — but consistent with the RFC itself).

**Keycloak gives the operational precedent for splitting 401/403** (measured table): no
Authorization header → **401**; invalid/garbage token → **401**; **valid token without the
required admin role → 403**; valid token from the wrong realm → 403
([Phase Two "Keycloak 403 Forbidden"](https://phasetwo.io/blog/keycloak-403-forbidden) — accessed
2026-12-09, Medium confidence, Low tier — but explicitly measured against Keycloak 26.7.x and
matches HTTP semantics). So: **unauthenticated = 401, authenticated-but-denied = 403.**

**Does 503 leak infrastructure state?** Yes — announcing "authz infra down" tells an attacker the
control plane is degraded, and it invites retry storms. The RFC 9457 mapping above treats 503 as
"unavailable dependency" for *clients that may safely retry*, but for an authorization refusal the
conventional, safer answer is **403 with a non-specific problem type** (no `Reason`/policy
internals on the wire — which Asmita's `Decision.Reason` already documents as local-only).
Conflict/choice to settle in the design: 403-everything (uniform, non-leaking) vs 403-deny /
503-pdp-down (operationally distinguishable but leaks state). Recommendation: **403 for all PEP
denies including PDP failure** — deny-closed means the caller cannot distinguish "denied" from
"broken", which is the point; distinguish only in logs/metrics.

## Health / probe exemptions

Liveness and readiness must not depend on the PDP — otherwise a PDP outage takes down the
orchestrator's ability to restart the service (circular failure). The ASP.NET docs show health
endpoints as first-class route mappings that *may* be gated (`MapHealthChecks("/healthz").RequireAuthorization()`)
— i.e. they are deliberately a separate class of route
([ASP.NET routing](https://learn.microsoft.com/en-us/aspnet/core/fundamentals/routing) — accessed
2026-12-09, High confidence, Primary). Asmita's three health routes are already a separate class
(D004); the design should make their exemption **explicit and enumerated**, not implicit.

## Degradation aids (and their risks)

No source recommends allow-caching decisions through an outage; Envoy's default is deny-on-failure
with no allow cache. A cache of *allows* served while the PDP is down is a fail-open door (stale
grants survive revocation); a cache of *denies* served through an outage is fail-closed but
availability-hostile. Analysis (not sourced): given Asmita already has a version-keyed decision
cache in the PDP (036b) that only serves *fresh* entries, the PEP should add **no** additional
circuit-breaker or fallback — the failure path is simply: error/timeout/no-registry ⇒ deny.
Timeout budget: borrow Envoy's **200 ms default** as the PEP's ceiling while the PDP's own
per-check deadline is 100 ms (036b), so PDP-timeout ⇒ PEP-deny rather than handler-timeout.
