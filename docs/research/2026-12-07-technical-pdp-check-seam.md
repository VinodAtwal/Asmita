# 2026-12-07 — Technical: PDP check seam (M3.2 evaluation, cache & failure posture research)

- **Type**: technical · **Task**: M3.2 (`MILESTONES.md` row 3.2, GH #87) — *Depends* M3.1 ✓ →
  *Done when* "all checks deny on timeout; cache invalidation test".
- **Feeds**: design `036b` (the `036` umbrella §6 already fixes the seam *shape* — SD6/SD7/§5;
  this report supplies the evidence for the parts the umbrella deliberately left open: check-time
  evaluation SQL, membership resolution at check time, cache mechanics, and timeout values).
- **Predecessor**: `2026-12-03-technical-authorization-rbac-catalog.md` (catalog/Q7 AuthZEN shape —
  not re-derived here; this report is additive, scoped to M3.2's open questions).
- **Assumptions**: type=technical, scope=incumbent IAM/proxy engines + specs, horizon 2023–2026,
  primary sources preferred. Method: 3-axis web research (sub-agent fan-out was unavailable — all
  three sessions timed out — so all axes were gathered first-hand via direct search/fetch; no axis
  was dropped).

## 0. Why

### 0.1 Problem statement

M3.1 shipped the catalog (tables, seed, CRUD, `policy_version`). What does **not** exist yet is
the thing that actually answers "may this principal perform this action on this resource": the
`Check` seam, its default relational PDP, the decision cache, and the deny-on-timeout posture.
Without it there is no PDP behind M3.3's gateway PEP, no policy version consumer for M3.5's
decision audit, and the Part 4 proof gate ("PDP-down ⇒ denied shown live") is undemonstrable.
The `036` umbrella fixed the *contract shape* (SD6: `Check(ctx, principal, action, resource) →
Decision`, deny inside the seam; SD7: cache keyed by `policy_version`) but explicitly deferred the
implementation questions to `036b`: how a check is evaluated in SQL, how group-derived grants
resolve at check time, what TTL/stampede posture the cache takes, and what timeout turns a slow
PDP into a deny.

### 0.2 Value

This research lets `036b` be written implementation-ready without improvising: every query shape,
cache rule, and timeout value carries incumbent/spec evidence rather than an implementer guess. It
feeds M3.2's *Done when* directly — "all checks deny on timeout" and "cache invalidation test" are
exactly the two behaviours whose right-hand sides this report pins down, and the Part 4 proof gate
that retires the PDP-down risk.

### 0.3 Criticality & priority

**High blast radius if wrong**: a check path that fails open (or a cache that survives a policy
bump) is a security defect, not a performance bug — it silently grants revoked access. Priority is
constrained by the dependency spine: M3.2 is the *Depends*-root of M3.3–M3.5 (three tasks blocked),
so it is the next task after M3.1 by the milestone's own ordering, and this report is its mandated
research gate (AGENTS.md: research before design).

---

## 1. Check-time evaluation shape — how incumbents answer one check

**Zitadel nextgen ADR 032 is the closest precedent to our model** (relational storage, our own
Postgres, no sidecar). Its §3 states that assignment rows "stay exactly as numerous as the real
assignments made, and **expansion happens at check time, not write time**" — adding a user to a
100k-member group must not touch 100k downstream rows. At check time "the resolver walks the
(small) stored relation rows plus the precomputed schema-level closure using **indexed
semi-joins** — index lookups that ask 'does at least one matching row exist' rather than
materializing every match" [ADR 032](https://github.com/zitadel/nextgen/blob/main/docs/adrs/032-permission-catalogs.md)
(accessed 2026-12-07, confidence: High, tier: Primary). The check path is an `EXISTS`-shaped
semi-join, not a load-everything-into-memory lookup; §4 adds that "single-resource checks use
indexed semi-joins over the principal's assignments, relation/permission closure… and resolved
scope", and that **list endpoints get a SQL predicate** from the resolver instead of row-by-row
filtering after fetch. The ADR is explicit that this exact plan "is a design intent, not a shipped
implementation" for the *Leopard flattening* part — but the semi-join evaluation shape itself is
shipped (resolver issue #423, closed 2026-08-13).

**The generic SQL shape for our flat-RBAC case is a single `EXISTS` over the union of the two
assignment paths.** Community guidance converges on one query that ORs the direct-permission path
and the via-role path rather than iterating roles in application code: `EXISTS (SELECT 1 FROM …
WHERE (direct_perm = $1 OR role_perm = $1) AND user = $2)` — described as "the optimized query"
versus "get direct permissions, then iterate through the roles" [SQL structure design for flexible
user roles](https://medium.com/@steve.wandie90_36505/sql-structure-design-for-flexible-user-roles-and-permissions-777c616401c)
(accessed 2026-12-07, confidence: Medium, tier: Low — practitioner blog, but the shape matches
Zitadel's shipped semi-joins above, so the two agree). SQL Server's own `fn_my_permissions`
likewise computes effective permissions as a set operation over direct + role-inherited grants
rather than per-role probes [SQL Jana](https://sqljana.wordpress.com/2017/01/12/sql-server-find-effective-permissions-of-an-user-at-database-server-or-object-level/)
(accessed 2026-12-07, confidence: Medium, tier: Low). The general principle — effective
permissions are the **union** of direct and role-derived grants — was already established in the
2026-12-03 report Q3 (Auth0: "RBAC is an additive model… the union of your role assignments",
tier: Primary); this pass confirms the *evaluation* consequence: one set-membership query, no
materialization.

**Loading a principal's full permission set per request is the alternative to price.** OPA's
control-plane authorizer caches *partial-evaluation results* precisely because "each authorization
check involves running OPA's partial evaluation… which can be computationally expensive"
[OPA authorization caching, DeepWiki over opa-control-plane](https://deepwiki.com/open-policy-agent/opa-control-plane/12.2-authorization-caching)
(accessed 2026-12-07, confidence: Medium, tier: Established — machine-generated wiki over source;
claims cite `internal/authz/cache.go` line numbers) — i.e. even OPA, with an in-memory policy,
treats per-check computation as expensive enough to cache, which argues for the narrow `EXISTS`
query plus a decision cache rather than computing a full effective-permission set on every check.

**Implication for `036b`**: the default PDP evaluates one `EXISTS` over
`role_permissions` × (`role_user_assignments` ∪ `role_group_assignments` ∪ the directory's group
membership), tenant-scoped by the leading `tenant_id` indexes `036a` §3.2 already created
(`ix_role_user_assignments_user`, `ix_role_group_assignments_group`,
`ix_role_permissions_permission`). No new tables, no closure precompute — our flat-role model has
no relation graph to close (ADR 006's deferral).

## 2. Check-time group-membership resolution — the directory seam

The 2026-12-03 report Q3 already established the requirement and the gap: "the PDP must resolve a
principal's **group memberships at check time** (or a bounded, versioned cache of them), because a
group-role assignment must take effect without touching each member row… there is **no
group/membership read interface today**" — naming seam (b) check-time membership resolution as
M3.2's to design (tier: Primary, in-repo evidence: grep of `modules/directory/contract/`). This
pass adds the incumbent shape for *how deep* that resolution goes. Keycloak resolves group-derived
role mappings through its group tables (user→group→role, with **nested groups** supported — group
membership is transitive in Keycloak's model), while Entra's group transitivity is a directory
feature ("transitive group membership" is how a user inherits a role-assignable group's grants)
[Create a role-assignable group](https://learn.microsoft.com/en-us/entra/identity/access-control/groups-create-eligible)
(accessed 2026-12-07, confidence: Medium, tier: Primary — Microsoft Learn). Cedar's guidance keeps
membership **outside** the policy store: "You manage role assignment independently from the policy
store, typically by using an identity provider" [Cedar RBAC best practice](https://docs.cedarpolicy.com/bestpractices/bp-implementing-roles.html)
(accessed 2026-12-07, confidence: High, tier: Primary) — corroborating that the directory, not
`authz`, owns membership and the PDP consumes it through a seam (our rule 2 + the `036a` §3.8
`PrincipalReader` precedent: consumer-defined contract, directory sole implementer, sealed, no
registry).

**Nested-group depth is a real design question the evidence does not force**: our directory's
`memberships` table (M1.2) is a flat user↔group relation — there is no group↔group edge in the
schema, so check-time resolution is one hop (user's groups → group-role assignments) by
construction, not by choice. Keycloak/Entra transitivity matters only if a group-hierarchy model
arrives later; the seam signature should therefore return the user's group ids (one hop) and let a
future nested model widen it behind the same seam.

> Gaps: no published benchmark comparing EXISTS-per-check vs full-permission-set-load at realistic
> IAM scale (Zitadel's benchmarks are follow-up 3, still deferred).

## 3. Decision-cache mechanics — TTL, version keys, stampede

**Version-keyed invalidation is corroborated as the right shape.** Zitadel ADR 032 §5: "Compiled
policy metadata, permission ids, and relation closure **by catalog version** may be cached across
requests because they are immutable by version. **Cross-request decision caching requires an
explicit invalidation design and is out of scope for MVP**" — permission decisions themselves are
"cached only inside a request" (accessed 2026-12-07, confidence: High, tier: Primary). Two things
follow. First, *version-keyed* caching of anything derived from the catalog is blessed by the
strongest relational-FGA source we have — exactly our SD7 key
`(tenant, principal, action, resource, policy_version)`. Second, Zitadel deliberately does **not**
ship cross-request decision caching — a data point for the option set: D007 Q5 *chose* a TTL
decision cache, so we ship it, but the ADR's caution justifies keeping the TTL short and the key
version-locked (a bump changes the key ⇒ stale entries are unreachable and age out by TTL — the
"invalidate by key mismatch, never by scan" rule SD7 already fixed).

**The in-repo cache lib already exists for the plumbing**: `libs/cache` is a narrow `Get/Set/Delete`
seam over opaque bytes with `Config{DefaultTTL}` and a built-in memory provider
(`libs/cache/cache.go:24-83`) — so the decision cache composes the existing seam rather than
inventing a new one (D007 Q5 "behind the cache SPI" + plugin precedent `plugins/cache-redis` for a
later Redis provider).

**Stampede control has a canonical Go answer.** OPA's control-plane authorizer implements exactly
the problem: concurrent identical misses must not duplicate the expensive evaluation — its cache
tracks `pendingGet` entries with a `ready` channel; "First Miss: the first goroutine… creates a
pendingGet entry and begins evaluation. Concurrent Misses: subsequent goroutines for the same key
wait on the `ready` channel" — and "**Errors are not cached**; the pending entry is simply removed"
[OPA authorization caching](https://deepwiki.com/open-policy-agent/opa-control-plane/12.2-authorization-caching)
(accessed 2026-12-07, confidence: Medium, tier: Established, source lines cited). This is
`golang.org/x/sync/singleflight` semantics — but note the small-libs rule: singleflight is a
**test-dependency-grade** stdlib-adjacent package (x/sync); the same semantics in ~40 lines over a
`map[string]chan struct{}` keeps us dependency-free, or x/sync must be justified in `STRUCTURE.md`
§5. Two design options for `036b`'s §8.

**Cache sizing/eviction evidence**: OPA's partial-eval cache is a fixed **128-entry LRU** with
explicit rationale ("balance between memory usage and hit rate"; "bounded staleness"; "a server
restart clears the cache completely"), and its invalidation table admits permission/role/policy
changes cause **no explicit invalidation** — staleness is bounded by LRU + restart, with "Version
Tagging: Tag cache entries with policy version and invalidate on policy updates" listed as a *future*
improvement (same source). This is instructive: OPA ships the *weaker* posture (no version key,
accepted staleness) and names our SD7 design as its own desired future state. A practitioner
production guide adds the rule we already follow: "If you cache authorization results, the cache
must account for the inputs and versions that can change the answer. Caching only by user ID is
unsafe for a resource-specific decision" and recommends defining a **revocation objective** (e.g.
"revoked access must stop within 60 seconds") before picking TTL [OPA in production](https://raunakbalchandani.medium.com/opa-in-production-the-policy-is-only-half-the-system-acee57df37aa)
(accessed 2026-12-07, confidence: Low, tier: Low — single practitioner blog; flagged, but its
"include ALL decision-relevant fields + a data version in the key" rule is consistent with SD7).

**Negative caching** (caching denials): no source found that forbids it; the systems above cache
both outcomes (OPA's cached partial eval serves allow and deny alike; its staleness table treats a
stale *allow* as the risky direction). Synthesis: caching a deny under a version-locked key is safe
for the same reason a cached allow is — the key dies on the next bump — but a stale deny is
*fail-closed* anyway, so the risk asymmetry favours caching both. This stays a design §8
recommendation, not a sourced claim.

> Conflicts: OPA control-plane (no version key, accepted staleness) vs Zitadel ADR 032 (version-
> immutable caching blessed, decision caching deferred) vs our D007 Q5 (ship TTL decision cache).
> Not a factual conflict — three different products at different maturity; reconciled in §5.

## 4. Timeout & deny-on-failure posture

**The spec-level mandate is unambiguous.** The current OWASP Authorization Patterns cheat sheet:
"**Configure PDP errors and timeouts to deny protected operations.** Envoy's failure-mode setting
makes this choice explicit: allowing requests when authorization fails bypasses the control" and
"**Deny by default and validate permissions on every request**"
[OWASP Authorization Patterns](https://cheatsheetseries.owasp.org/cheatsheets/Authorization_Patterns_Cheat_Sheet.html)
(accessed 2026-12-07, confidence: High, tier: Primary). The main Authorization cheat sheet adds:
"For security purposes an application should be configured to deny access by default"
[OWASP Authorization](https://cheatsheetseries.owasp.org/cheatsheets/Authorization_Cheat_Sheet.html)
(accessed 2026-12-07, confidence: High, tier: Primary) — already cited by ADR 006, now with the
timeout-specific sentence in hand. OWASP Cornucopia's AA8 control states it as a testable rule:
"Ensure that any **exception, timeout, or validation failure** results in access being denied"
[Cornucopia AA8](https://cornucopia.owasp.org/edition/mobileapp/AA8/2.0/en)
(accessed 2026-12-07, confidence: High, tier: Primary). Notably, OWASP's AISVS working group
acknowledged this exact gap in a 2026 issue — "No existing control explicitly requires fail-closed
behavior on **PDP timeout or network partition**" — and added C9.7.7 for it
[OWASP/AISVS #676](https://github.com/OWASP/AISVS/issues/676) (accessed 2026-12-07, confidence:
High, tier: Primary) — the "PDP unreachable ≠ PDP denied" distinction our SD6/`Decision.Reason`
design already encodes.

**Concrete timeout values from the proxy layer**: Envoy's `ext_authz` filter documents its gRPC
timeout **default of 200ms** ("Default is 200ms; override if your server needs e.g. warmup time")
with shipped examples at `0.25s`, `0.5s`, and `2s` for heavier backends, and `failure_mode_allow`
has protobuf **default `false`** (deny on error) — "a behavior-changing Boolean whose protobuf
default is `false`" — with docs urging operators to "Set the timeout and failure mode
deliberately, since a fail-closed setting denies traffic when [the auth service] is unreachable"
[Envoy ext_authz reference](https://www.envoyproxy.io/docs/envoy/latest/configuration/http/http_filters/ext_authz_filter)
· [authentik forward-auth guide](https://deployopen.com/open-source/authentik/outposts-and-forward-auth/envoy-istio-ext-authz)
(accessed 2026-12-07, confidence: High, tier: Primary). Hardening guides recommend `timeout: 2s`
with `failure_mode_allow: false` as the production posture and call fail-open "RBAC bypass"
[System Hardening Envoy article](https://www.systemshardening.com/articles/network/envoy-security-hardening)
(accessed 2026-12-07, confidence: Medium, tier: Low — practitioner site, but matches the primary
Envoy docs above). **For an in-process PG-backed PDP the relevant budget is far smaller than a
network hop**: the check is one indexed `EXISTS` in our own Postgres, so a per-check context
deadline in the **10–100ms** range (vs Envoy's 200ms default for a *remote* call) is the design
space; the evidence brackets it from above (200ms remote default) without pinning an in-process
number — that is a `036b` §8 decision.

**Distinguishability of infrastructure-deny from policy-deny**: no source mandates it on the wire —
AuthZEN's `Decision` is a bare boolean and a `false` decision "MUST NOT be permitted to go forward"
(Authorization API 1.0 §5, tier: Primary, per the 2026-12-03 report Q7) — but observability
guidance insists the *operator* can tell them apart: Envoy's fail-open guidance says "Make fail-open
traffic observable" and monitor `ext_authz_error`
[API7 guide](https://api7.ai/learning-center/api-gateway-guide/api-gateway-envoy)
(accessed 2026-12-07, confidence: Medium, tier: Established). Our shape already does this: the
`Decision.Reason` stays local (SD6) and M3.5's audit row records allow/deny with reason — so the
wire sees a boolean, the audit/metrics see `reason="pdp_timeout"` vs `reason="no_matching_grant"`.

**AuthZEN spec on timeouts**: nothing found — §11.9's caching section governs only metadata HTTP
caching; the spec is silent on evaluation timeouts (consistent with 2026-12-03 Q7's finding).
No sources found for an AuthZEN-mandated latency number.

> Gaps: no published p99 target for "a Check" from NIST SP 800-63-4 or ASVS 5.0 in the time
> available — the M3.2 design should not claim spec-backed latency numbers, only the OWASP/Envoy
> deny-on-timeout mandate plus a chosen internal budget.

## 5. Synthesis — the evidence-backed shape for `036b`

1. **Evaluation = one tenant-scoped `EXISTS` semi-join** (Zitadel ADR 032 shipped shape; union
   semantics from Auth0 via the 2026-12-03 report), over `role_permissions` × user/group
   assignments, with the group ids fetched from a new **sealed `directory/contract` membership
   seam** (Cedar: membership is the IdP's; `036a` §3.8 precedent; one hop — our schema has no
   group↔group edge). No closure precompute, no full-set materialization.
2. **Cache = `libs/cache` seam, key includes `policy_version`** (SD7, blessed as "version-
   immutable caching" by ADR 032 §5), TTL short (OPA's production guidance: pick TTL from an
   explicit revocation objective; Zitadel ships *no* cross-request decision cache at all — our
   TTL is the consciously chosen middle), both outcomes cacheable under the version-locked key,
   **errors never cached** (OPA `pendingGet` rule), stampede suppressed by singleflight
   semantics — implemented either as x/sync (justify in §5) or a ~40-line in-module primitive
   (small-libs default).
3. **Timeout ⇒ deny, inside the seam**: OWASP Patterns "configure PDP errors and timeouts to deny
   protected operations" + Cornucopia AA8 + AISVS C9.7.7 (the unreachable-vs-denied distinction);
   Envoy gives the 200ms remote default and `failure_mode_allow:false` as the shipped fail-closed
   baseline; our in-process budget is a `036b` §8 choice bracketed by that evidence.
4. **Observability**: infrastructure-deny is distinguishable *locally* via `Decision.Reason`
   (`pdp_timeout`, `pdp_unavailable`, `no_matching_grant`, `unknown_principal`) while the contract
   stays AuthZEN-boolean — feeding M3.5's `authz.decision.{allow,deny}` rows.

**Recommended option set for `036b` §8** (each with the evidence above): (a) per-check deadline
default **100ms** (bracketed by Envoy's 200ms remote default; one local indexed query) vs 50ms vs
configurable-per-tenant; (b) singleflight via **in-module ~40-line primitive** (small-libs) vs
`golang.org/x/sync` (justify in STRUCTURE §5); (c) TTL default **30–60s** (revocation-objective
framing from the OPA production guide) vs Zitadel's request-scope-only purity (no cross-request
cache — but D007 Q5 already chose a cache, so this is only the TTL number, not the existence);
(d) cache **allow and deny both** under version-locked keys (synthesis, §3) vs allow-only.

## 6. Risks & uncertainties

- The **100ms in-process deadline** has no spec source — bracketed by Envoy's remote default only;
  must be presented to the user as a choice, not a sourced fact.
- OPA cache details rest on a **machine-generated DeepWiki** over the source (Medium confidence;
  line-number citations check out structurally but were not re-verified against raw source).
- No **benchmark** exists in-repo or published for our exact flat-RBAC EXISTS at tenant scale —
  the cache test in *Done when* is the empirical substitute.
- Sub-agent fan-out failed (3/3 timeouts); all axes were gathered first-hand instead — no axis was
  dropped, but secondary practitioner sources were used where primary ones were thin (flagged
  tier: Low above).

## 7. Next steps

- Draft `docs/designs/M3-authorization/036b-check-seam-pdp.md` with §8 carrying the four option
  sets above (one at a time, recommended answers: 100ms / in-module primitive / 30–60s TTL / cache
  both), then self-grill → `design-critic` → user review.
- The membership seam design goes in the same doc (it is `036b`'s, per the 2026-12-03 Q3 flag).
- Deferred: Leopard-style flattening / nested-group depth (no schema edge exists today); remote
  AuthZEN PDP adapter (mechanical once the seam is real, ADR 006 §1).

## Appendix — sources (all accessed **2026-12-07**)

- [Zitadel nextgen ADR 032 — Permission Catalogs](https://github.com/zitadel/nextgen/blob/main/docs/adrs/032-permission-catalogs.md) (Primary)
- [OWASP Authorization Patterns Cheat Sheet](https://cheatsheetseries.owasp.org/cheatsheets/Authorization_Patterns_Cheat_Sheet.html) (Primary)
- [OWASP Authorization Cheat Sheet](https://cheatsheetseries.owasp.org/cheatsheets/Authorization_Cheat_Sheet.html) (Primary)
- [OWASP Cornucopia AA8](https://cornucopia.owasp.org/edition/mobileapp/AA8/2.0/en) (Primary)
- [OWASP/AISVS issue #676 — fail-closed on PDP unavailability](https://github.com/OWASP/AISVS/issues/676) (Primary)
- [Envoy ext_authz filter reference](https://www.envoyproxy.io/docs/envoy/latest/configuration/http/http_filters/ext_authz_filter) (Primary)
- [OPA authorization caching (DeepWiki over opa-control-plane)](https://deepwiki.com/open-policy-agent/opa-control-plane/12.2-authorization-caching) (Established, Medium)
- [OPA in production — revocation objectives & cache keys](https://raunakbalchandani.medium.com/opa-in-production-the-policy-is-only-half-the-system-acee57df37aa) (Low)
- [Cedar RBAC best practice — membership is the IdP's](https://docs.cedarpolicy.com/bestpractices/bp-implementing-roles.html) (Primary)
- [Microsoft Learn — role-assignable groups](https://learn.microsoft.com/en-us/entra/identity/access-control/groups-create-eligible) (Primary, Medium)
- [SQL structure design for flexible user roles ( practitioner )](https://medium.com/@steve.wandie90_36505/sql-structure-design-for-flexible-user-roles-and-permissions-777c616401c) (Low)
- [Envoy security hardening (practitioner)](https://www.systemshardening.com/articles/network/envoy-security-hardening) (Low)
- [authentik forward-auth / ext_authz guide](https://deployopen.com/open-source/authentik/outposts-and-forward-auth/envoy-istio-ext-authz) (Established)
- [API7 API gateway + Envoy guide](https://api7.ai/learning-center/api-gateway-guide/api-gateway-envoy) (Established)
- In-repo: `libs/cache/cache.go`, `docs/decisions/006-authzen-check-seam.md`, `docs/research/2026-12-03-technical-authorization-rbac-catalog.md` (Q3/Q4/Q7), `docs/designs/M3-authorization/036-authorization.md` (SD6/SD7)
