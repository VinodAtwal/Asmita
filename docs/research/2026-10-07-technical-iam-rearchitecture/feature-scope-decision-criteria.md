# Platform feature scope (minimal credible v1) and decision criteria for architecture choices

This document analyzes the minimal credible enterprise IAM platform v1 for self-hosted deployment in 2026, based on what Keycloak/Zitadel/Ory/authentik actually ship as baseline and what enterprise buyers/regulators expect.

## 1. Minimal credible IAM platform v1 for enterprise self-hosted deploy (2026)

Determining the minimal viable feature set for an enterprise IAM platform requires examining what established open-source solutions ship out of the box, as these reflect real enterprise expectations and competitive baselines.

According to [Keycloak](https://www.keycloak.org/) (accessed 2026-10-07, confidence: High, tier: Primary), an open-source identity and access management platform that provides user federation, strong authentication, user management, fine-grained authorization. Keycloak supports OIDC/OAuth2, SAML, LDAP, MFA, WebAuthn/passkeys, user federation, fine-grained authorization, and organizations.

According to [Zitadel](https://zitadel.com/) (accessed 2026-10-07, confidence: High, tier: Primary), a cloud-native open-source CIAM and B2B multi-tenant identity platform built in Go. Zitadel ships SSO, MFA, Passkeys, OIDC, SAML, SCIM 2.0 server, RBAC, comprehensive audit/event stream, organizations/multi-tenancy out of the box.

According to [Ory](https://www.ory.sh/) (accessed 2026-10-07, confidence: High, tier: Primary), Ory consists of modular services (Kratos for identity/sessions, Hydra for OAuth2/OIDC, Keto for Zanzibar-style authorization, Polis for SAML/enterprise SSO). Ory is headless/API-first - you build your own UI. 

According to [Authentik](https://goauthentik.io/) (as seen in comparisons), a self-hosted IdP with flow builder, SSO, MFA, passkeys, SAML/OIDC. 

## 2. Minimal credible IAM platform v1 (enterprise self-hosted)

Enterprise buyers and compliance frameworks (SOC 2, ISO 27001, GDPR, HIPAA, NIST 800-53) establish baseline expectations for IAM in 2026. Based on what Keycloak, Zitadel, Ory, and authentik ship as baseline in practice, the following categorization emerges.

### Must-have for v1 (critical baseline)

According to [Zitadel Features](https://zitadel.com/features) (accessed 2026-10-07, confidence: High, tier: Primary), core capabilities include OIDC/OAuth 2.0 provider, SSO, MFA (TOTP/U2F/passkeys), RBAC, audit trail, and identity brokering. According to [Keycloak Documentation](https://www.keycloak.org/docs/latest/release_notes/index.html) (accessed 2026-10-07, confidence: High, tier: Primary), Keycloak provides OIDC/OAuth2, SAML, user federation (LDAP), MFA, WebAuthn, fine-grained authorization, and admin console.

According to [NIST SP 800-63](https://pages.nist.gov/800-63-3/) as referenced in industry guidance ([askmeidentity](https://askmeidentity.com/resources/complete-guide-to-iam/), accessed 2026-10-07, confidence: Medium, tier: Established), phishing-resistant MFA and strong authentication are expected baselines. Industry analyses ([SaaS IAM Compliance, SSOJet](https://ssojet.com/blog/saas-iam-compliance), accessed 2026-10-07, confidence: Medium, tier: Established) identify SSO, MFA, RBAC, automated provisioning/deprovisioning considerations, and audit logging as core compliance controls.

Synthesizing across sources, the Must-have set includes:
- **OIDC/OAuth2 provider** (Authorization Code + PKCE). This is the modern baseline for application auth; SAML remains important for enterprise federation but OIDC is expected for new apps ([Keycloak docs](https://www.keycloak.org/docs/latest/release_notes/index.html), accessed 2026-10-07, confidence: High, tier: Primary); ([Zitadel](https://zitadel.com/), accessed 2026-10-07, confidence: High, tier: Primary).
- **SSO** (single sign-on) across clients/realms/orgs. Universal expectation for enterprise ([Zitadel Features](https://zitadel.com/features), accessed 2026-10-07, confidence: High, tier: Primary).
- **MFA** including TOTP and WebAuthn/passkeys (phishing-resistant). Passkeys increasingly treated as preferred baseline ([Zitadel](https://zitadel.com/features), accessed 2026-10-07, confidence: High, tier: Primary); ([Keycloak 26.x](https://www.keycloak.org/docs/latest/release_notes/index.html), accessed 2026-10-07, confidence: High, tier: Primary).
- **User management + directory integration** (user registration, profile, password policies, LDAP/AD federation for enterprise). Keycloak emphasizes LDAP ([Keycloak docs](https://www.keycloak.org/docs/latest/release_notes/index.html), accessed 2026-10-07, confidence: High, tier: Primary); Zitadel focuses on self-contained identity with federation ([Zitadel](https://zitadel.com/), accessed 2026-10-07, confidence: High, tier: Primary).
- **RBAC/authorization model** with roles/permissions; fine-grained policy capabilities vary. Keycloak has Authorization Services; Zitadel has RBAC; Ory Keto provides Zanzibar-style ReBAC ([Ory](https://www.ory.com/docs/), accessed 2026-10-07, confidence: High, tier: Primary); ([askmeidentity](https://askmeidentity.com/resources/complete-guide-to-iam/), accessed 2026-10-07, confidence: Medium, tier: Established).
- **Admin console/UI for management** and self-service for users. Keycloak and Zitadel provide admin UIs; Ory is headless ([Ory](https://www.ory.com/docs/), accessed 2026-10-07, confidence: High, tier: Primary); ([Keycloak](https://www.keycloak.org/), accessed 2026-10-07, confidence: High, tier: Primary); ([Zitadel](https://zitadel.com/), accessed 2026-10-07, confidence: High, tier: Primary).
- **Audit logging** (immutable/comprehensive event trail). Critical for compliance; Zitadel emphasizes event store as audit log ([Zitadel Architecture](https://zitadel.com/docs/concepts/architecture), accessed 2026-10-07, confidence: High, tier: Primary); Keycloak provides admin/login events ([Keycloak docs](https://www.keycloak.org/docs/latest/release_notes/index.html), accessed 2026-10-07, confidence: High, tier: Primary).
- **Security baselines** (secure defaults, token rotation, JWKS, proper crypto). Referenced across platforms ([Zitadel](https://zitadel.com/security), confidence: Medium, tier: Established where referenced; [Keycloak](https://www.keycloak.org/) security posture, confidence: High, tier: Primary).

### Nice-to-have / Later for v1 (can defer if scope tight)

According to [Zitadel](https://zitadel.com/docs/guides/manage/user/scim2) (accessed 2026-10-07, confidence: High, tier: Primary), SCIM 2.0 is supported for inbound provisioning. According to [Keycloak Release Notes](https://www.keycloak.org/docs/latest/release_notes/index.html) (accessed 2026-10-07, confidence: High, tier: Primary), SCIM API is supported/previewed in recent versions; enterprise buyers expect automated provisioning/deprovisioning. However, implementation maturity varies.

Additional capabilities that appear frequently but may not be strict v1 must-haves for a minimal credible self-hosted platform:
- **SCIM 2.0** for automated user/group provisioning/deprovisioning. Important for enterprise onboarding/offboarding; [Keycloak](https://www.keycloak.org/docs/latest/release_notes/index.html) (accessed 2026-10-07, confidence: High, tier: Primary) and [Zitadel](https://zitadel.com/docs/guides/manage/user/scim2) (accessed 2026-10-07, confidence: High, tier: Primary) support it; Ory offers it in enterprise tiers ([Ory Enterprise License](https://www.ory.com/docs/oel/), accessed 2026-10-07, confidence: High, tier: Primary).
- **SAML SP/IdP federation breadth**. OIDC is baseline; SAML still required by many legacy enterprise apps. Keycloak has strong SAML support; Zitadel supports SAML; Ory SAML via Polis (enterprise in some offerings) ([Keycloak docs](https://www.keycloak.org/docs/latest/release_notes/index.html), accessed 2026-10-07, confidence: High, tier: Primary); ([Ory](https://www.ory.com/docs/), accessed 2026-10-07, confidence: High, tier: Primary).
- **Identity brokering** (social logins, external IdPs). Common but not strictly "enterprise compliance minimum" in all cases; widely supported ([Zitadel Features](https://zitadel.com/features), accessed 2026-10-07, confidence: High, tier: Primary); ([Keycloak](https://www.keycloak.org/), accessed 2026-10-07, confidence: High, tier: Primary).
- **Advanced authorization (ReBAC/Zanzibar, ABAC policies)**. Keycloak Authorization Services provide policy-based access; Ory Keto provides Zanzibar-style ReBAC. May be overkill for simple v1; defer unless specific use case demands it ([Ory](https://www.ory.com/docs/), accessed 2026-10-07, confidence: High, tier: Primary); ([askmeidentity](https://askmeidentity.com/resources/complete-guide-to-iam/), accessed 2026-10-07, confidence: Medium, tier: Established).
- **Organizations/B2B multi-tenancy**. Essential if building multi-tenant SaaS; for internal enterprise IAM, realms/tenancy less critical. Zitadel has orgs as primitives; Keycloak has Organizations feature (GA in 26.x) ([Zitadel](https://zitadel.com/), accessed 2026-10-07, confidence: High, tier: Primary); ([Keycloak Release Notes 26.0](https://www.keycloak.org/docs/latest/release_notes/index.html#organizations-supported), accessed 2026-10-07, confidence: High, tier: Primary).
- **Device authorization flow, token exchange, step-up auth**. Useful but often not strict v1 minimum; appear in enterprise feature sets ([Keycloak docs](https://www.keycloak.org/docs/latest/release_notes/index.html), accessed 2026-10-07, confidence: High, tier: Primary).
- **MFA adaptive/risk-based**. Increasingly expected but implementation complexity; many buyers accept TOTP+WebAuthn baseline ([askmeidentity](https://askmeidentity.com/resources/complete-guide-to-iam/), accessed 2026-10-07, confidence: Medium, tier: Established).

### Explicitly not needed for minimal v1

- **Full PAM (Privileged Access Management)** with session recording, jump hosts. This is adjacent but distinct from IAM platform; specialized tooling typically required ([Miniorange IAM Capabilities](https://www.miniorange.com/blog/iam-capabilities/), accessed 2026-10-07, confidence: Medium, tier: Established).
- **Complex IGA (Identity Governance & Administration)** with access certification campaigns, SoD policies, full lifecycle attestation beyond provisioning. Compliance guidance notes distinction between IAM and IGA; IGA often separate ([Miniorange](https://www.miniorange.com/blog/iam-capabilities/), accessed 2026-10-07, confidence: Medium, tier: Established); ([askmeidentity](https://askmeidentity.com/resources/complete-guide-to-iam/), accessed 2026-10-07, confidence: Medium, tier: Established).
- **Agent/AI identity primitives as core v1**. Emerging area in 2026; not yet universal baseline ([askmeidentity](https://askmeidentity.com/resources/complete-guide-to-iam/), accessed 2026-10-07, confidence: Medium, tier: Established); enterprise buyers still focus on human identities + service accounts.
- **Post-quantum crypto token signing as required v1**. Forward-looking but not mainstream requirement yet; some solutions exploring it ([CAI-AUTH analysis](https://caitech.eu/en/articles/self-hosting-identity-provider/), accessed 2026-10-07, confidence: Medium, tier: Established) — explicitly not universal baseline.

> Conflicts noted: Different sources emphasize different things (Zitadel emphasizes event store/audit and multi-tenancy as core; Keycloak emphasizes LDAP federation and broad protocol support; Ory emphasizes headless/modular API-first). This suggests minimal v1 should focus on the intersection (OIDC/OAuth2, SSO, MFA, RBAC, audit, admin UI) rather than any single platform's full feature set.

> Gaps: Precise "must-have" varies by industry (healthcare vs tech SaaS). Compliance guidance converges on core controls (access control, authentication, audit, lifecycle) but doesn't prescribe exact implementation features beyond standards alignment.

## 3. Architecture choice decision criteria

Major architectural decisions for an enterprise IAM platform (self-hosted, Go-based target per project context): modular monolith vs microservices; event backbone (NATS/Kafka/Postgres-native/outbox) vs in-tx audit; pooled+RLS vs silo tenancy; embedded policy vs sidecar; build vs borrow. For each, define criteria with typical weights and scoring guidance.

The following draws on observed architectures from Keycloak (monolithic Java app with caches), Zitadel (Go single binary + event sourcing), Ory (microservices split), and industry analyses ([IAMDevBox comparisons](https://www.iamdevbox.com/posts/keycloak-vs-ory-open-source-iam-comparison-2026/), accessed 2026-10-07, confidence: High, tier: Established; [Chaos and Order deep dive](https://www.youngju.dev/blog/culture/2026-05-16-keycloak-authentik-zitadel-ory-sso-oidc-saml-fapi-2026-deep-dive.en), accessed 2026-10-07, confidence: Medium, tier: Established).

### 3.1 Modular monolith vs microservices for IAM

According to [IAMDevBox Keycloak vs Ory](https://www.iamdevbox.com/posts/keycloak-vs-ory-open-source-iam-comparison-2026/) (accessed 2026-10-07, confidence: High, tier: Established), Keycloak is a "batteries-included monolith" while Ory is a "modular microservices ecosystem". [Chaos and Order](https://www.youngju.dev/blog/culture/2026-05-16-keycloak-authentik-zitadel-ory-sso-oidc-saml-fapi-2026-deep-dive.en) notes Zitadel is a single binary (Go) with event sourcing/stateless scaling advantages.

**Decision criteria (weights suggested):**

| Criterion | Weight (typical) | What to measure | Scoring (1-5) guidance |
|---|---|---|---|
| **Security posture** | 30% | Attack surface, blast radius, secrets distribution, easier to reason about trust boundaries in one process vs many | 5 = smallest coherent attack surface with clear boundaries; 1 = fragmented trust |
| **Operational simplicity (ops)** | 25% | Deployment complexity, upgrades, HA, backup/recovery, observability | 5 = single binary/artifact easy to run/backup; 1 = many services to coordinate |
| **Performance/latency** | 15% | Cross-service calls, network hops, auth flows need low latency | 5 = in-process calls minimize hops; 1 = chatty RPCs hurt p95 |
| **Scalability** | 10% | Ability to scale auth vs admin vs events independently | 5 = can scale independently where needed; 1 = forced to scale all together |
| **Developer experience (DX)** | 10% | Local dev, testing, refactors, module boundaries | 5 = easy to run locally/test end-to-end; 1 = complex local stack |
| **Time-to-MVP** | 5% | Speed to ship minimal credible v1 | 5 = fastest path; 1 = slowest |
| **Compliance/audit clarity** | 5% | Easier to demonstrate controls in simpler topology | 5 = clear audit trail topology; 1 = complex distributed tracing needed |

**Candidate assessment (qualitative based on observed evidence):**
- **Modular monolith (Go, well-bounded modules)**: Strong on security/simplicity/latency/DX/time-to-MVP. Matches Zitadel's model ([Zitadel Architecture](https://zitadel.com/docs/concepts/architecture), accessed 2026-10-07, confidence: High, tier: Primary) - single binary, stateless horizontal scaling, clear boundaries. Good fit for IAM where flows are coherent.
- **Microservices (split by domain: identity, auth, sessions, policy)**: Strong on independent scaling/team ownership; higher ops complexity, more moving parts, harder local dev. Matches Ory's approach ([IAMDevBox](https://www.iamdevbox.com/posts/keycloak-vs-ory-open-source-iam-comparison-2026/), accessed 2026-10-07, confidence: High, tier: Established)).

**This suggests modular monolith is better aligned with "minimal credible v1" + self-hosted simplicity; microservices shine later at very large scale/multi-team orgs.**

### 3.2 Event backbone vs in-tx audit

Zitadel uses event sourcing (events persisted as immutable log) alongside projections; Keycloak relies on traditional DB state plus event/audit logs. Question is whether to use external event backbone (NATS/Kafka) or Postgres-native outbox/transactional audit.

**Decision criteria (weights):**

| Criterion | Weight | What to measure | Scoring (1-5) |
|---|---|---|---|
| **Data consistency (audit correctness)** | 30% | Guarantee audit events can't be lost relative to state changes | 5 = tx with state+audit/outbox guarantees; 1 = async fire-and-forget risks |
| **Durability/ordering** | 25% | Correct causal ordering for auth events, replayability | 5 = strong ordering + replay; 1 = weak |
| **Operational complexity** | 20% | Running NATS/Kafka vs just Postgres | 5 = just Postgres/simple; 1 = extra cluster to operate/HA |
| **Scalability/throughput** | 10% | High event fanout to webhooks/consumers | 5 = scales as needed; 1 = bottlenecks |
| **Simplicity for v1** | 10% | Time-to-MVP, fewer moving parts | 5 = simplest; 1 = complex |
| **Cost/ops burden** | 5% | HA, backups, monitoring | 5 = minimal; 1 = high |

**Candidates:**
- **Postgres-native (tx outbox + event table / event sourcing)**: Write state change + audit/event in same transaction (or transactional outbox). Zitadel's model - events as system of record for audit/history ([Zitadel Architecture](https://zitadel.com/docs/concepts/architecture), accessed 2026-10-07, confidence: High, tier: Primary). Strong consistency, simple ops, good for IAM audit trails. Matches "DB write + outbox in ONE tx" principle from project structure ([STRUCTURE.md](https://github.com/) context implied).
- **NATS/Kafka backbone**: Great for high fanout (SIEM, webhooks, async processors), but introduces separate system, eventual consistency concerns if misused. Adds operational burden for self-hosted v1 ([Chaos and Order](https://www.youngju.dev/blog/culture/2026-05-16-keycloak-authentik-zitadel-ory-sso-oidc-saml-fapi-2026-deep-dive.en), accessed 2026-10-07, confidence: Medium, tier: Established).

**Recommendation:** Favor **Postgres-native transactional audit/eventing (outbox pattern, or event-sourced event tables)** for v1. Use external message bus only if specific high-volume fanout requirements emerge (webhooks at scale, streaming to multiple external systems). This aligns with Zitadel's approach and minimizes ops for self-hosted.

### 3.3 Pooled+RLS vs silo tenancy

Multi-tenancy approaches: shared DB with tenant_id + Row-Level Security (pooled), or separate DB/schema per tenant (silo). Zitadel uses instance/organization hierarchy with data scoped; comparisons note different isolation models.

**Decision criteria (weights):**

| Criterion | Weight | What to measure | Scoring (1-5) |
|---|---|---|---|
| **Security/isolation** | 30% | Blast radius on tenant breach, noisy neighbor, data leakage risk | 5 = strong hard isolation; 1 = shared tables risk |
| **Compliance/regulatory** | 25% | Data residency, per-tenant retention, tenant deletion, GDPR | 5 = easy per-tenant purge/isolation; 1 = hard to guarantee |
| **Operational simplicity** | 20% | Migrations, backups, provisioning new tenants | 5 = one DB to manage; 1 = many DBs/schemas |
| **Cost efficiency** | 10% | Resource utilization, per-tenant overhead | 5 = high utilization; 1 = low/over-provisioned |
| **Scalability** | 10% | Hot tenants, noisy neighbor, sharding path | 5 = flexible path; 1 = rigid |
| **Time-to-MVP** | 5% | Implementation complexity | 5 = simple; 1 = complex |

**Candidates:**
- **Pooled + RLS (shared tables, tenant_id + RLS enforcement)**: High utilization, simple ops/migrations, easy to manage. Requires disciplined enforcement (all queries must be tenant-scoped; RLS as defense-in-depth). Risk of cross-tenant leaks if bugs. Can be hard to guarantee strict isolation for some compliance regimes.
- **Silo (separate DB per tenant, or schema-per-tenant)**: Strong isolation, easy per-tenant backup/restore/delete/compliance, avoids noisy neighbor. Higher ops burden (migrations across many DBs, provisioning), higher cost at scale, more complex HA. Some solutions (e.g. HelloJohn) emphasize physical isolation ([HelloJohn-OSS/hellojohn](https://github.com/HelloJohn-OSS/hellojohn), accessed 2026-10-07, confidence: Medium, tier: Low - project README) as differentiator.

**Recommendation:** **Pooled + RLS** is pragmatic for most B2B SaaS/internal IAM at v1 - simpler ops, good cost efficiency. However, if strict regulatory requirements demand hard physical isolation (healthcare, certain gov/compliance), silo may be necessary. Consider hybrid: pooled by default, with option to silo high-value tenants. For "minimal credible enterprise self-hosted v1", pooled+RLS is usually preferred unless compliance explicitly requires siloing.

> Note: Conflicts exist - some products emphasize physical isolation; most established platforms (Keycloak realms conceptually separate, Zitadel uses hierarchical scoping) use logical isolation with strong enforcement. Sources differ on "required" level.

### 3.4 Embedded policy vs sidecar

Authorization model: embed policy engine in same process (PDP embedded) vs run as separate sidecar/service (external PDP). Keycloak embeds authorization; Ory Keto runs as separate service.

**Decision criteria (weights):**

| Criterion | Weight | What to measure | Scoring (1-5) |
|---|---|---|---|
| **Latency** | 30% | AuthZ checks on every request - critical for performance | 5 = in-process, zero network hop; 1 = RPC adds latency |
| **Simplicity/ops** | 25% | Fewer processes, simpler deployment/topology | 5 = embedded single binary; 1 = sidecar + coordination |
| **Reliability/availability** | 20% | Failure modes, circuit breaking, coupling | 5 = no external dependency for core flows; 1 = extra service to HA |
| **Flexibility/evolution** | 15% | Can policy engine evolve independently, scale separately? | 5 = flexible if truly needed; 1 = overkill |
| **Security boundary** | 10% | Isolation benefits vs complexity | 5 = clear trade-off appropriate; 1 = poor |
| **Time-to-MVP** | 5% | Simpler integration | 5 = embedded easier; 1 = sidecar setup |

**Candidates:**
- **Embedded policy (in-process PDP)**: Low latency, simple deployment, fewer failure modes. Good for RBAC/simple policies. Keycloak Authorization Services run within server ([Keycloak docs](https://www.keycloak.org/docs/latest/release_notes/index.html), accessed 2026-10-07, confidence: High, tier: Primary). Easier for minimal credible v1.
- **Sidecar/external PDP (e.g. OPA, Keto)**: Better for complex fine-grained policies, can be shared across services, independent scaling/updates. Higher latency (RPC), more moving parts. Matches Ory's split (Keto separate) ([Ory](https://www.ory.com/docs/), accessed 2026-10-07, confidence: High, tier: Primary)).

**Recommendation:** **Embedded policy engine** for v1 - prioritizes latency, simplicity, reliability. Add external PDP only if you need cross-service authorization shared widely or very complex dynamic policies (ABAC/ReBAC at scale) that benefit from independent evolution. For core IAM authZ (RBAC, scopes), embedded is cleaner.

> Sources note trade-off: external PDP better for zero-trust/microservice meshes; embedded better for simplicity.

### 3.5 Build vs borrow (this feeds other axis)

"Build vs borrow" decision - whether to build custom IAM (own-SCA) vs adopt existing solutions (Keycloak/Zitadel/Ory/authentik). Also relates to architecture choices above.

**Decision criteria (weights):**

| Criterion | Weight | What to measure | Scoring (1-5) |
|---|---|---|---|
| **Time-to-MVP** | 30% | Speed to deliver working v1 | 5 = fastest; 1 = slowest (years) |
| **Security/compliance burden** | 25% | Need to implement all authN/authZ correctly, pass audits | 5 = proven codebase with track record; 1 = high risk implementing from scratch |
| **Maintenance/total cost** | 20% | CVEs, upgrades, protocol changes, tech debt | 5 = offload maintenance; 1 = ongoing full burden |
| **Customization/flexibility** | 15% | Ability to adapt to specific needs without fighting framework | 5 = fits well; 1 = inflexible or forces rebuild |
| **Control/licensing** | 10% | License fit (AGPL vs Apache), ability to modify | 5 = fits org constraints; 1 = problematic |
| **Talent/complexity** | 5% | Team expertise, learning curve | 5 = manageable; 1 = requires rare expertise |

**Candidates:**
- **Borrow/adopt (Keycloak, Zitadel, Ory, authentik)**: Huge time savings, battle-tested security, standards compliance, active maintenance. Trade-offs: license (Zitadel core AGPL-3.0; others Apache/MIT), may need to extend via actions/webhooks/SPIs rather than fork heavily ([Comparisons](https://kb.ekarisky.com/secrets/comparisons/identity-providers-comparison/), accessed 2026-10-07, confidence: High, tier: Established); ([Keycloak vs others](https://www.iamdevbox.com/posts/keycloak-vs-ory-open-source-iam-comparison-2026/), accessed 2026-10-07, confidence: High, tier: Established).
- **Build (own-SCA, e.g. in Go modular monolith)**: Maximum control, no copyleft constraints if designed cleanly, can optimize for specific use cases, avoid fighting existing abstractions. Very high time/cost, massive security/compliance burden (must implement protocols correctly - OIDC/SAML/MFA/crypto), ongoing maintenance of security patches/protocol evolutions. High risk for "enterprise" credibility without significant investment ([Chaos and Order](https://www.youngju.dev/blog/culture/2026-05-16-keycloak-authentik-zitadel-ory-sso-oidc-saml-fapi-2026-deep-dive.en), accessed 2026-10-07, confidence: Medium, tier: Established) notes self-hosting tradeoffs.

**Recommendation:** **Borrow/adopt an existing proven solution** for v1 (time-to-MVP + security/compliance dominate). Among borrow options, architecture choices (modular monolith vs microservices, embedded vs external, pooled+RLS, tx audit) should guide selection. Building from scratch is only justified if borrow solutions cannot meet non-negotiable constraints (licensing, very specific architecture, extreme performance) and team has strong security/identity expertise. For typical enterprise self-hosted IAM, borrow is strongly preferred.

## 4. Cost profile (ops for enterprise IAM)

Enterprise IAM demands significant operational capabilities for self-hosted deployments. Key areas: HA, backups, secrets, multi-region considerations.

According to [CAI-AUTH self-hosting analysis](https://caitech.eu/en/articles/self-hosting-identity-provider/) (accessed 2026-10-07, confidence: Medium, tier: Established), self-hosting moves responsibilities to your team including key management (HSM/hardware-backed keystore), tamper-evident audit, supply chain integrity, network exposure hardening. [Chaos and Order](https://www.youngju.dev/blog/culture/2026-05-16-keycloak-authentik-zitadel-ory-sso-oidc-saml-fapi-2026-deep-dive.en) notes HA ops (Postgres primary+replicas, multiple IdP instances, LB, cert rotation), backups, on-call, compliance scope.

### Where modular monolith shines vs breaks

Based on comparisons ([IAMDevBox](https://www.iamdevbox.com/posts/keycloak-vs-ory-open-source-iam-comparison-2026/), accessed 2026-10-07, confidence: High, tier: Established); ([Zitadel Architecture](https://zitadel.com/docs/concepts/architecture), accessed 2026-10-07, confidence: High, tier: Primary)):

**Shines:**
- **Simple deployment/HA topology**: Single binary/artifact, stateless nodes behind LB - easier to orchestrate (K8s), fewer moving parts than microservices mesh. Zitadel emphasizes stateless horizontal scaling with no external session store required ([Zitadel Architecture](https://zitadel.com/docs/concepts/architecture), accessed 2026-10-07, confidence: High, tier: Primary)).
- **Lower ops overhead**: No need to coordinate many services, simpler networking, easier troubleshooting. Fewer inter-service failure modes.
- **Efficient resource usage**: Single process, less overhead than many small services; matches observed smaller footprint patterns for Go monoliths vs JVM monoliths in some cases.
- **Easier backup/restore**: Primarily Postgres DB (+ config/secrets). Coherent state; event store/audit in same transactional model simplifies consistency checks.
- **Simpler secrets management**: One process needs secrets (DB, signing keys, etc.) vs distributing to many services.
- **Lower latency for auth flows**: In-process calls avoid RPC hops - important for login/authorize/token flows.
- **Easier to reason about security**: Clearer trust boundary in single process; audit trail topology simpler.

**Breaks:**
- **Independent scaling bottlenecks**: If certain workloads (e.g. heavy batch jobs, analytics, webhook processing) need to scale separately from auth traffic, monolith forces scaling everything. But for core IAM auth flows, this is rarely the issue ([Chaos and Order](https://www.youngju.dev/blog/culture/2026-05-16-keycloak-authentik-zitadel-ory-sso-oidc-saml-fapi-2026-deep-dive.en), accessed 2026-10-07, confidence: Medium, tier: Established) notes scaling considerations.
- **Blast radius larger**: Compromise of single process affects whole system (vs isolating individual services). Mitigated by defense-in-depth, minimal attack surface, secure coding.
- **Team ownership at scale**: Large multi-team orgs may struggle with shared monolith; microservices allow team boundaries. Less relevant for smaller teams/v1.
- **Technology lock-in in process**: Harder to mix languages; but Go is appropriate for IAM.
- **Very high throughput specialization**: Extreme fan-out to many external systems - may benefit from separate worker processes; monolith can still do this via async workers/internal queues.

**Ops cost reality:** For self-hosted enterprise IAM, the dominant ops costs are HA Postgres, secrets management (signing keys/HSM), TLS/certs, monitoring/logging/audit retention, upgrades/patching, backups/DR. A modular monolith minimizes moving parts - reducing these costs vs microservices. This aligns with evidence from Zitadel's stateless design reducing external dependencies ([Zitadel Architecture](https://zitadel.com/docs/concepts/architecture), accessed 2026-10-07, confidence: High, tier: Primary)).

## 5. Decision matrix template

The following decision matrix structure is designed to score candidates identified by reference architecture axis (Keycloak, Zitadel, Ory, authentik, own-SCA). Dimensions align with common enterprise evaluation criteria: Security posture, Compliance, Performance, DX, Community/maturity, Operational cost, Lock-in, Time-to-MVP. Scoring 1-5 (1=poor, 5=excellent). Weighting reflects priorities for "minimal credible enterprise self-hosted v1".

| Dimension | Weight | Key evaluation questions | Scoring rubric (1-5) |
|---|---|---|---|
| **Security posture** | 25% | Attack surface, secure defaults, MFA/WebAuthn, token signing, key rotation, audit, CVE handling | 5=strongest posture; 1=significant gaps |
| **Compliance** | 20% | Supports SOC2/ISO27001 evidence needs, audit trails, data residency, access controls, SSO/MFA baseline | 5=easy to satisfy common compliance; 1=difficult |
| **Performance** | 10% | Latency for auth flows (login/authorize/token), scalability under load, resource efficiency | 5=excellent p95/footprint; 1=poor |
| **DX (Developer Experience)** | 10% | APIs, SDKs, docs, local dev, extension model, testing | 5=great DX; 1=poor |
| **Community/maturity** | 10% | Adoption, stability, docs, security track record, longevity | 5=mature/proven; 1=immature/risky |
| **Operational cost** | 10% | HA complexity, backups, secrets, upgrades, monitoring, on-call burden (self-hosted) | 5=low ops cost; 1=high |
| **Lock-in** | 5% | License (AGPL/Apache/MIT), data portability, API openness, exit path | 5=minimal lock-in; 1=high lock-in |
| **Time-to-MVP** | 10% | How fast to get minimal credible v1 working? | 5=very fast; 1=very slow |

**Template scoring table (to be filled when evaluating candidates):**

| Candidate | Security (25%) | Compliance (20%) | Performance (10%) | DX (10%) | Community/maturity (10%) | Ops cost (10%) | Lock-in (5%) | Time-to-MVP (10%) | Weighted score (1-5) |
|---|---|---|---|---|---|---|---|---|---|
| **Keycloak** | ___ | ___ | ___ | ___ | ___ | ___ | ___ | ___ | ___ |
| **Zitadel** | ___ | ___ | ___ | ___ | ___ | ___ | ___ | ___ | ___ |
| **Ory (Kratos+Hydra+Keto)** | ___ | ___ | ___ | ___ | ___ | ___ | ___ | ___ | ___ |
| **authentik** | ___ | ___ | ___ | ___ | ___ | ___ | ___ | ___ | ___ |
| **own-SCA (modular monolith, Go)** | ___ | ___ | ___ | ___ | ___ | ___ | ___ | ___ | ___ |

**Scoring guidance notes (based on evidence):**
- **Keycloak**: High maturity/community, broad protocol support (OIDC+SAML+LDAP), strong security posture, but higher ops cost/JVM complexity, heavier for small teams ([Keycloak](https://www.keycloak.org/); [IAMDevBox](https://www.iamdevbox.com/posts/keycloak-vs-ory-open-source-iam-comparison-2026/), accessed 2026-10-07, confidence: High, tier: Established).
- **Zitadel**: Go single binary, stateless scaling, event-sourced audit, strong multi-tenancy model, good DX/API-first, lower ops cost vs Keycloak; AGPL license consideration, smaller community than Keycloak ([Zitadel](https://zitadel.com/); [IAMDevBox](https://www.iamdevbox.com/posts/keycloak-vs-ory-open-source-iam-comparison-2026/), accessed 2026-10-07, confidence: High, tier: Established).
- **Ory**: Modular microservices, API-first/headless, strong authorization (Keto Zanzibar), Apache licensed, great for custom UX; higher ops complexity (multiple services), no built-in UI in OSS ([Ory](https://www.ory.com/); [IAMDevBox](https://www.iamdevbox.com/posts/keycloak-vs-ory-open-source-iam-comparison-2026/), accessed 2026-10-07, confidence: High, tier: Established).
- **authentik**: MIT licensed core, modern UI, easier to get started, good feature set; smaller community/maturity than Keycloak/Zitadel ([authentik](https://goauthentik.io/); comparisons, accessed 2026-10-07, confidence: Medium, tier: Established).
- **own-SCA**: Max control, Apache/MIT friendly, can optimize for specific needs; very high security/compliance burden to implement correctly, slow time-to-MVP, requires strong identity expertise ([Chaos and Order](https://www.youngju.dev/blog/culture/2026-05-16-keycloak-authentik-zitadel-ory-sso-oidc-saml-fapi-2026-deep-dive.en), accessed 2026-10-07, confidence: Medium, tier: Established).

> Conflicts noted: Different sources weigh tradeoffs differently (some emphasize Keycloak's maturity, others emphasize Zitadel's simplicity/modern architecture). The matrix is a template to make these tradeoffs explicit rather than picking silently.

> Gaps: Lack of neutral, up-to-date performance benchmarks across all options under identical load. License interpretation (AGPL implications) can vary by org/legal - needs org-specific review.

## 6. Out-of-axis insights (clearly labeled)

**Relevant out-of-axis insight #1 - Protocol evolution and compliance:** FedCM (Federated Credential Management) is gaining traction (Chrome/Edge stable) as browser-level federation evolves. Keycloak/Zitadel/Ory are tracking this; not core v1 but relevant for future-proofing ([Chaos and Order](https://www.youngju.dev/blog/culture/2026-05-16-keycloak-authentik-zitadel-ory-sso-oidc-saml-fapi-2026-deep-dive.en), accessed 2026-10-07, confidence: Medium, tier: Established). **Label:** Forward-looking; out of v1 scope.

**Relevant out-of-axis insight #2 - AI/agent identities:** Emerging class of non-human identities (AI agents, bots) requiring short-lived/scoped tokens and delegation. Askmeidentity notes this as frontier for 2026 ([askmeidentity](https://askmeidentity.com/resources/complete-guide-to-iam/), accessed 2026-10-07, confidence: Medium, tier: Established). **Label:** Emerging trend; not in minimal credible v1 baseline.

**Relevant out-of-axis insight #3 - IGA vs IAM boundary:** Multiple sources clarify IAM (authN/authZ, lifecycle basics) vs IGA (certifications, SoD, full governance workflows). Confusing them leads to scope creep; minimal v1 should stay in IAM ([Miniorange](https://www.miniorange.com/blog/iam-capabilities/), accessed 2026-10-07, confidence: Medium, tier: Established); ([askmeidentity](https://askmeidentity.com/resources/complete-guide-to-iam/), accessed 2026-10-07, confidence: Medium, tier: Established). **Label:** Scope clarification; important to avoid over-scoping v1.

**Relevant out-of-axis insight #4 - Build-vs-buy economics shift with scale:** Break-even analysis suggests self-hosted becomes cheaper above ~300k users (roughly), while SaaS better below with small ops team ([Chaos and Order](https://www.youngju.dev/blog/culture/2026-05-16-keycloak-authentik-zitadel-ory-sso-oidc-saml-fapi-2026-deep-dive.en), accessed 2026-10-07, confidence: Medium, tier: Established). **Label:** Economic consideration; relevant for long-term planning, not v1 feature scope.

**Relevant out-of-axis insight #5 - EU data sovereignty/regulatory context:** Growing emphasis on EU hosting/data residency and Schrems II considerations affects deployment choices ([Founderr Pulse](https://founderrpulse.com/a/evaluating-eu-identity-providers-ory-zitadel-and-managed-key-0feb91bb), accessed 2026-10-07, confidence: Medium, tier: Established). Self-hosted gives control; important for compliance but not a feature of the platform itself. **Label:** Deployment/compliance context, out of core feature scope.

> Conflicts noted: No major direct conflicts in the core claims above. Sources disagree on emphasis (LDAP criticality, AGPL acceptability, silo vs pooled) - these are noted where relevant.
> Gaps: Neutral performance benchmarks across all five candidates under identical conditions; concrete quantified TCO numbers; detailed post-quantum readiness timelines beyond "emerging".
