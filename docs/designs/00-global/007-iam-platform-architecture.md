# D007 — IAM Platform Architecture (four planes, small-libs)

| | |
| --- | --- |
| **Status** | `APPROVED` <!-- DRAFT · IN REVIEW · APPROVED · IMPLEMENTED · SUPERSEDED · REJECTED --> |
| **Task** | M0.0 (issue #61); design gate for M1–M6 |
| **Author / date** | opencode, 2026-10-07 |
| **Approved by / date** | user, 2026-10-07 (chat: "approved") |
| **Supersedes / superseded by** | supersedes D001/D002 (removed 2026-10-07 by user decision); builds on D004 (gateway) |

## 1. Proposal

**Restatement (≤5 lines):** Asmita is one Go binary — a modular monolith with four bounded
contexts plus a console: **directory** (users/groups/attributes/credentials), **authn**
(OIDC OP, sessions/tokens, passkeys, MFA, SAML-SP), **authz** (relational permission catalog
behind an AuthZEN-shaped `Check`), **provisioning** (SCIM/import/outbound), all behind the
**gateway**, with **append-only audit + outbox in one Postgres transaction** (NATS optional
fan-out only). Tenancy = pooled `tenant_id`+`region` + Postgres RLS (`SET LOCAL`/`FORCE`/
`NOBYPASSRLS`). **Small-libs policy**: borrow small focused libraries (`zitadel/oidc`,
`go-webauthn`, `pquerna/otp`, `argon2`, `crewjam/saml`, `go-ldap/v3`), embed nothing,
fork nothing. **Forms = secondary**: per-tenant declarative attribute schema + flow-configured
collection points (registration/profile/admin/password-reset), no form-builder domain.
Non-goal: PAM, IGA campaigns, SAML-IdP, ReBAC engine, embedded policy DBs (SpiceDB/OpenFGA)
until a sharing-graph pattern actually appears.

**This doc decides:** module layout + ownership, storage/event model, tenancy/isolation,
authorization seam, dependency policy, the **per-tenant capability/compliance configuration
principle** (2026-10-14), and the sequence that maps to `MILESTONES.md` M0–M6.

## 2. Fit in the global picture

- Serves the *Done when* of M0.0 (STRUCTURE re-aligned, user-approved) and is the design gate
  for M1 (identity & directory), M2 (authentication), M3 (authorization), M4 (interoperability).
- Confirms D004 (gateway, chi, correlation, `/health/details`). Keeps `go.work` +
  one-`go.mod`-per-module + CI boundary test + SPI seams (STRUCTURE §2) as laid down;
  no code changes until this doc is `APPROVED`.
- Derives from `docs/research/2026-10-07-technical-iam-rearchitecture.md`
  (Strategic Recommendations 1–5), incorporating every "analysis-only" risk flag as an
  explicit counter-question (§8).
- **Deliberately NOT decided here** (deferred to their own gates): exact authZ evaluation
  internals and library pick (M3 ADR), SCIM restore semantics and reconciliation watermark
  details (M4), console screen inventory (M5), numeric SLO targets (M6), and the NATS adoption
  moment (stands deferred until a consumer exists — per Q10 that too lands via STRUCTURE §5).
  Everything the research left as "analysis-only" that the user could decide *now* has been
  decided in §8 (Q1–Q10).

## 3. Options considered

| Option | Why considered | Why accepted / rejected |
| --- | --- | --- |
| **Four planes + console, single binary** | research corpus consensus across all six surveyed platforms | **accepted** — matches every reference platform; provisioning arrives late as a plane, not core |
| Eight microservices / extract-on-trigger now | traditional scalability | rejected — ZITADEL/fowler/plan-02 "one binary with hard internal modules"; extraction stays cheap via contract modules + events (prior research held) |
| Embed Keycloak / ZITADEL | fastest authN capability | rejected (researched, user affirmed 2026-10-07): AGPL/fork-drift, second runtime, foreign tenancy primitive, no ownership of data model/console; fallback documented but disabled |
| Fork ZITADEL / Ory themselves | keep a proven codebase, full ownership | rejected — AGPL relicensing burden, non-backportable upstream fixes, fork-drift/rebasing treadmill, multi-repo scope, capability attrition; research weighs this option and recommends **never fork** (Key Findings 3); cost of rejecting = we own authN correctness in-house, offset by OIDF conformance + seams |
| Pure event sourcing + CQRS | ZITADEL's older docs | rejected — ZITADEL itself migrated to hybrid (2026); state + same-tx audit + outbox keeps correctness broker-free |
| SpiceDB/OpenFGA/OPA for authz | industry names | deferred — relational permission catalog in-Postgres behind `Check` seam; decision-logging in our audit store regardless; revisit when sharing-graph/condition-heavy policies appear |
| Silo (DB/tenant) as default tenancy | maximal isolation | rejected as default — pooled+RLS is consensus; silo/schema-per-tenant is the documented escalation path (ADR at M1.1) |
| Form-builder domain (definitions/submissions) | original brief | rejected (user decision 2026-10-07) — withdrawn; forms = attribute surface only |

## 4. Reasoning & best practices

- **Simplicity/reversibility:** one deployable + schema-per-module + `go.work` keeps every
  extraction reversible (contract modules + events are the affordance). NATS stays optional —
  the storage/event decision does not gamble correctness on a broker (revocation flushes
  synchronously in-tx; broker outage may delay an email, never a revoke).
- **Deny-closed:** PDP-down or timeout ⇒ deny; PEP in front of every data path.
- **Tenancy:** mandatory `tenant_id`+`region` on every row; application-level scoping as the
  *primary* enforcement with `SET LOCAL` RLS as *defense-in-depth* under `FORCE ROW LEVEL
  SECURITY` and a `NOBYPASSRLS` role; tenant identity derived only from the verified
  session/token — never from request input (era's dominant breach pattern, research §4).
- **Audit immutability:** audit row written in the same tx as the mutation, never updated,
  GDPR-aligned retention (erase primary identity records, retain minimized security audit
  records, expire).
- **Determinism / no-eval:** attribute-schema validation is compiled server-side (no DSL
  eval, no JS), mirroring the journaled "no expression eval anywhere" rule.
- **Small-libs not frameworks:** flexibility is a user requirement; every library must be
  narrow-purpose, patch-pinned (pin + advisory watch, `dependabot`-style), and swappable at a
  seam boundary without touching core. OIDF conformance + funded CVE ownership answer OWASP's
  "don't roll your own."
- **Config-first, per-tenant capability/compliance profiles (user decision, 2026-10-14).**
  Asmita is a **multi-tenant SaaS usable by any org**, and each org carries different
  requirements and different compliance regimes. Therefore the *variability a tenant needs must
  be **data/config**, not a code fork*: algorithm allow-lists, token formats, feature toggles,
  residency, retention and authN/authZ policy are resolved per tenant from a **tenant
  capability/compliance profile**, and a tenant's settings are validated as a **subset** of its
  declared profile (fail closed). Concretely: every algorithm/format/policy choice at a seam
  takes a **tenant-scoped default + a per-tenant override** and, where it is client-visible, a
  **per-client override** bounded by the tenant policy (authn token policy: design `016` §7.14).
  This is a first-class architectural principle (rule 5's "seam" made *per-tenant*), not a
  per-module afterthought. The cross-cutting model is defined once in
  `docs/designs/00-global/017-tenant-configuration-and-compliance.md` and consumed by M1.3
  (attribute schema), M2 (authN algorithms/session policy), M3 (authZ), M5.1 (console config UI)
  and M6 (compliance evidence).
- **What was intentionally left out:** no second runtime, no broker dependence, no embedded
  policy engine, no SDK/console in this doc (M5), no hardening numbers (M6).

## 5. Standards adherence

| Standard / convention | How this design adheres | Where it applies later |
| --- | --- | --- |
| OpenID Connect (OIDF conformance) | `zitadel/oidc`-based OP, conformance run is budgeted (M2.1, M6.1) | M2 |
| WebAuthn (FIDO2) | passkeys first-class, TOTP legacy (RFC 6238) | M2.3/M2.4 |
| NIST 800-63B-4 / ASVS 5.0 | design targets: AAL-aware sessions (absolute+idle deadlines, step-up), 15-char default password policy behind configurable engine; ASVS V7/V8 test IDs | M2, M6 |
| RFC 7643/7644 (SCIM 2.0) | v1.1 parity: `/Users /Groups /Schemas /ServiceProviderConfig /ResourceTypes /Bulk` | M4 |
| AuthZEN-shaped Check (OIDF working group) | narrow `Check(ctx, principal, action, resource)` seam + relational catalog | M3 |
| CloudEvents-shaped envelope | `libs/evbus` envelope, `domain.vN.event` subjects | everywhere |
| GDPR-aligned audit retention | AU-2/AU-3/CC7/CC8-like object set; erase-vs-retain split | audit module |
| Go idiom + `go vet` + golangci | CI boundary test + lint gates | all |

Honest gaps: OpenID conformance *certificate* is a later milestone; SCIM/SAML conformance
suites M4; exact 800-63 AAL mapping in M2 ADRs.

## 6. Attack vectors (design perspective)

| # | Vector / threat | Why it applies | Mitigation in this design | Residual risk |
| --- | --- | --- | --- | --- |
| 1 | RLS bypass via pooled-connection `SET` (session-level) | `SET ROLE`/`SET LOCAL` leak across reused connections | `FORCE ROW LEVEL SECURITY` + `NOBYPASSRLS` role + per-tx `SET LOCAL` via a wrapper; interleaved-tenant concurrency proof test in CI (M1.6) | Medium untouched: RLS is defense-in-depth, app-layer scoping is primary |
| 2 | Client-derived tenant context (X-Tenant header etc.) | era's leading IAM breach pattern | tenant always from verified session/token only; gateway binds context after authN | Low if M2 PEP wired everywhere |
| 3 | Token/session material in logs/audit/events | access/refresh tokens are critical secrets | authn events carry event_id + subject, never token payload; log scrub rule in M2.7 | Low |
| 4 | Supply chain of borrowed libs | `zitadel/oidc` maintainer-bandwidth notice; `crewjam/saml` signature-bypass CVE history | small-libs only, patch-pinning, per-bump activity check, advisory watch (M6.4); SAML behind seam so a swap stays contained | Medium — standing monitoring item |
| 5 | PDP fail-open | timeout/error could be map-to-allow | deny on timeout/error, decision logged with policy version (M3.2/M3.5) | Low |
| 6 | Cross-tenant via index/JOIN/derived reads | pooled model | tenant_id-leading composite indexes; no cross-module JOINs; boundary test; isolation matrix (M1.6) | Low–Medium |
| 7 | Unbounded input into attribute schema / flows | user-profile collection surface | server-side size/depth validation, schema compiled, requiredness/read-only enforced server-side | Low |
| 8 | Audit tampering / retention overreach | compliance dependency | append-only (no UPDATE path), erase-vs-retain split, export API (M6.1) | Low |

## 7. Grill verdict

Sharpened below (answers 1–16 of `design-grill`):

1. **Simplest version shipping the exit criteria?** One deployable + Postgres; audit/outbox in
   one tx; no broker; four planes as modules with contract packages. What can be deleted now:
   OTel exporter config (functionality lands M0.5 stub). **SAML-SP ships in v1** (§8 Q3);
   **console (M5) is deferrable only if scope is challenged, not deletable** — it is funded
   product work (§8 Q9); the minimal M0 scope ships foundation only (gateway, audit/outbox,
   `make demo`), not the full plane set.
2. **Two alternatives + cost?** (a) Extract eight services now — rejected: ops/correctness
   cost with no load evidence; (b) Keycloak sidecar — rejected (this session): second runtime,
   tenancy fit, no data-model ownership; (c) fork ZITADEL/Ory — rejected: AGPL relicensing +
   fork-drift, non-backportable fixes (research Key Findings 3: never fork). Cost of rejected
   (b) restated as the fallback and kept documented, not coded.
3. **Breaks first at 10x?** Outbox/audit single-writer throughput and `Check` PDP latency for
   admin lists (SQL-predicate list filtering) — mitigated by tenant_id-leading indexes and a
   decision cache; schema-per-tenant escalation documented (M1.1 ADR) for silo-sized tenants,
   triggers per §8 Q6 (compliance-on-request primary, scale as emergency path). Decision-cache
   policy is concrete before M3: cached entries keyed by tenant_id+principal+action+resource+
   policy_version, per-check-type TTL, invalidated on policy/schema change **and** on JWKS/cert
   refresh; the whole authz path stays plug-and-play behind seams (§8 Q5) — TTL cache is the
   default, swappable without core change.
4. **Contract/version impact?** New event subjects `iam.v1.*, authn.v1.*, authz.v1.*,
   provision.v1.*`; envelope unchanged (`libs/evbus`). No OpenAPI until M5; `contract/`
   packages introduced per module (zero deps). Version bumps governed by subject `vN`.
5. **Immutability?** Audit append-only; attribute-schema changes are versioned migrations
   (no in-place overwrite); nothing becomes non-append-only/non-byte-identical. Security audit
   records stay append-only and tamper-evident even when primary identity records are erased
   (GDPR Art. 17(3) carve-out — only minimizable PII is erased per the documented retention
   schedule, M6.1).
6. **Every row tenant_id+region?** Yes, all business tables; gateway has no DB; audit store
   also carries tenant_id+region (+ actor, event) for per-tenant export; **outbox rows carry
   tenant_id+region too** (else the envelope embeds tenant context) so per-tenant replay/export
   stays possible and outbox queries can be tenant-scoped.
7. **PEP/PDP deny-closed?** PEP in gateway + module entrypoints (admin + citizen paths);
   PDP down/timeout ⇒ deny with logged decision (M3.2/3.3/3.5).
8. **Secrets/PII?** Secrets env-only. PII classified via attribute-schema `sensitivity`
   (M1.3); PII boundary in authn events (M2.7); GDPR erase-vs-retain (M6.1).
9. **Another module's DB?** No — schema-per-module, contract interfaces + events only
   (STRUCTURE §2).

10. **Write+outbox+audit in ONE tx?** Yes, mandated (M0.6 proof; relay optional).
11. **One go.mod per module + libs + go.work?** Holds; new modules `directory`, `authn`,
    `authz`, `provisioning`, `audit`, `console` (names final at M1 design approval).
12. **SPI seams where extensible?** Directory credential hasher, authN OIDC/SAML wrapper,
    authZ `Check`, provisioning Mapper — each narrow interface + registry + default;
    proved by `plugins/` demo when user-visible.
13. **Deps justified, stdlib-first?** Yes (§5 inventory): chi, pgx, migrate, uuid,
    otel, x/crypto(argon2) start; `zitadel/oidc` chosen for the OIDC OP (§8 Q2, flexibility
    for custom auth flows verified in the vendor API — flows owned via `op.Storage`/
    `authenticate` seam); `go-webauthn`, `pquerna/otp`, `crewjam/saml`, `go-ldap/v3`, `jwx`
    land at M2 ADRs (small-libs policy per §8 Q10); **no framework-scale deps**.
    ADR depth: **M2.1 (oidc)** must cover maintainer-bandwidth expectations + fallback
    evaluation criteria; **M2.6 (SAML)** must include a patch-monitoring/containment plan and
    concrete swap criteria if maintenance degrades (`crewjam/saml` has a signature-bypass CVE
    history — attack vector 4).
14. **Lines of code / minimal diff?** Foundation diff is modest (gateway exists; M0.4–0.7
    are env, outbox/audit, logging, make demo). All docs churn already done in the
    re-architecture commit e0c6492.
15. **Demo/verify + rollback?** Each part ends with its proof gate (MILESTONES); D007 rollback
    = keep modules in one deployable (no extraction happened), contracts versioned, broker
    never load-bearing.
16. **Which MILESTONES task?** Serves M0.0 gate and unblocks M1.1–M6.5; without it there is
    no M1 design to write.

**Verdict:** `APPROVED WITH CHANGES` (round 1 self-grill + round 2 independent critic,
2026-10-07) — the architecture direction is sound and matches research. The required
user-decision items (Q1–Q10, §8) have all been answered by the user; the doc is rewritten to
incorporate them and now stands in `DRAFT` waiting only for the user's approval to flip to
`APPROVED` before the M1 identity/directory design doc is written.

Round-2 independent-critic pass (generator ≠ evaluator, 2026-10-07) confirmed the verdict and
contributed six concrete fixes, applied above: fork path added to alternatives; decision-cache
policy made concrete (M3.2 ADR); outbox tenant context stated; oidc/SAML ADR depth for
maintainer-bandwidth + patch monitoring; GDPR erase-vs-retain carve-out made explicit; console
clarified as defer-able-not-deletable.

## 8. Counter-questions & corrections

> Record of the **user's** counter-questions and decisions (each with the resulting change to
> this doc). The agent's own confirmation questions are asked directly in chat — never planted
> here.

| # | Question (user, date) | Answer | Resulting change to this doc |
| --- | --- | --- | --- |
| 1 | Module set and names — `directory, authn, authz, provisioning, console, gateway, audit` — OK, or fewer? (2026-10-07) | **Keep all 7** — "7 is fine" | none — module set confirmed as proposed |
| 2 | OIDC foundation — `zitadel/oidc` (certified OP) vs home-grown OP on `jwx`? (2026-10-07) | **`zitadel/oidc`** — "go with recommendation" | locks M2.1 OIDC ADR to `zitadel/oidc`; wrapper seam + vendor-responsiveness monitor stay; note its flexibility for custom auth flows (login excluded by design; flows owned via `op.Storage`/`authenticate` seam) |
| 3 | SAML-SP (M2.6) in v1 or deferred to v1.1? (2026-10-07) | **Ship in v1** — "yes go with it" | M2.6 in v1 with SAML seam, patch-pinning, advisory watch (M6.4); v1.1 fallback only if M2 ADR shows maintenance degrading |
| 4 | PDP-outage fail mode — deny-on-error for *every* check? (2026-10-07) | **Deny always** — "yes deny always" | rule 9 hard fail-closed confirmed for every `Check` incl. login-changing attributes and admin CRUD; no fail-open path anywhere |
| 5 | Decision-cache policy — TTL-based vs event-invalidated? (2026-10-07) | **TTL-based**, with the whole authz path **extensible / plug-and-play** — "yes sure but everything should extensible plug and play" | M3.2: TTL-based cache (keyed tenant_id+principal+action+resource+policy_version, short window, invalidate on policy/schema/JWKS change) as the default; cache policy itself lives behind an SPI seam (interface + registry + default) so a later swap (event-invalidated, embedded engine, sidecar PDP) needs no core change |
| 6 | Schema-per-tenant escalation trigger — scale-based, compliance-based, or both? (2026-10-07) | **C — both** — "C" | M1.1 ADR: compliance-driven schema isolation on regulated-tenant request is the primary trigger; scale is the documented emergency path. No size-based isolation at our stage |
| 7 | Consent semantics — end-user, org-admin, or hybrid? (2026-10-07) | **C — hybrid** — "C" | M2.2: org-level admin consent as the default for workforce; per-client/tenant flag enables end-user consent where needed (B2C-style tenants) |
| 8 | JWKS rotation grace window — max token lifetime, with forced mode? (2026-10-07) | **C — max access-token lifetime**, **plus a forced/immediate rotation type** — "C but give forced type too" | M2.8: normal rotation keeps the old key for the max access-token lifetime (bound to real `exp`, small overlap with short-lived tokens); **forced rotation** drops the old key immediately (emergency/compromise path, `kid` rejection); revocation flush synchronous in-tx |
| 9 | Console scope — funded product work from M5, not a stub? (2026-10-07) | **Yes — funded, real from M5** — "yes" | M5.1 confirmed: admin console ships as a thin module over M1/M3 surfaces (view/controller over APIs, not a second domain), in scope as funded product work |
| 10 | Small-libs policy — later NEW libraries only via STRUCTURE §5 justification + ADR? (2026-10-07) | **Confirmed** — "confirmed" | Rule locked: stdlib-first, small focused libs only; any new library (e.g. `go-ldap/v3`, `jwx`) is justified in STRUCTURE §5 in the same change, with a design/ADR if architecture-affecting |
| 11 | Asmita is a multi-tenant SaaS usable by any org with different requirements/compliance — how is that captured? (2026-10-14) | **Config-first per-tenant capability/compliance profiles** — every variable choice is tenant-scoped data/config, page/algorithm/format extensible, no code fork per tenant | Added the **config-first, per-tenant capability/compliance principle** to §4; `authn` token/crypto policy is the first realization (`016` §7.14, `authn.tenant_token_policy`); the cross-cutting model is defined in the new `00-global/017-tenant-configuration-and-compliance.md` (feeds M1.3, M2, M3, M5.1, M6) |

## 9. Approval record

| Date | Who | Decision | Evidence |
| --- | --- | --- | --- |
| 2026-10-07 | user | **Reopened for revision** — back to DRAFT for a counter-question-driven rewrite | chat: "last arch you can put back in draft and rewrite it" |
| 2026-10-07 | user | **Q1–Q10 answered** (module set 7 · `zitadel/oidc` · SAML in v1 · deny always · TTL cache plug-and-play · escalation both · hybrid consent · JWKS max lifetime + forced type · console funded · small-libs confirmed) | chat review session |
| 2026-10-07 | opencode | Doc rewritten to fold in Q1–Q10 (see §8 for decisions and resulting changes) | this revision |
| 2026-10-07 | user | Status → `APPROVED` | chat: "approved" after counter-question rewrite |
| 2026-10-14 | user | **Q11 answered** — multi-tenant SaaS ⇒ **config-first per-tenant capability/compliance principle** added (§4); status stays `APPROVED` (approved-scope extension, no re-open) | chat: "everything must be extensible & configurable" + the three 2026-10-14 forks (dependency policy, JOSE phasing, config-model location) |

## 10. Consequences & rollback

- **Becomes harder:** adding a second runtime later (extraction is one-way-ish); changing the
  event subjects after consumers exist. Watched via boundary test + subject `vN` bumping.
- **Rollback:** stay single-binary until evidence says otherwise; broker never load-bearing;
  every seam has a default impl, so any library swap is contained (re-point the registry).
- **Proof:** M0.7 `make demo` (traced request → outbox → audit), M1.6 isolation matrix,
  M3.5 decision audit. Nothing in D007 requires infra beyond Postgres 16.