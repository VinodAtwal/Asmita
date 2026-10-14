## Standards, guidance & peer implementation

This section situates the RLS isolation-testing methodology (see the companion sections in this
report: *Test matrix methodology* and *RLS bypass / leak vectors*) within the standards landscape and
against how peer IAM / SaaS products actually isolate tenants in PostgreSQL. It answers six research
questions: what OWASP requires (ASVS 5.0, Top 10:2025, Multi-Tenant Cheat Sheet); what NIST says
(SP 800-210, SP 800-53 AC-3/AC-6, and where SP 800-63-4 is silent); what AWS prescribes for pooled
SaaS (Well-Architected SaaS Lens + Prescriptive Guidance on RLS); how peer products (Keycloak,
ZITADEL, Auth0, ORY, GitLab) implement or explicitly decline RLS; the exact guarantees PostgreSQL's
documentation makes; and whether a published end-to-end tenant-isolation test plan exists. Context
for all claims is kept aligned with Asmita's model: pooled `tenant_id` tables, `ENABLE` + `FORCE
ROW LEVEL SECURITY`, a `NOBYPASSRLS` request role (`tenant_app`) with transaction-local
`SET LOCAL app.tenant_id`, and a `BYPASSRLS` system role (`system_batch`).

**Tier legend** (consistent with the sibling sections): Primary = official documentation (OWASP,
NIST, PostgreSQL docs, vendor product docs). Established = AWS, analysts, and reputable vendor
guidance. Low = individual/company blogs — flagged where used.

---

### 1. OWASP: ASVS 5.0, Top 10:2025, and the Multi-Tenant Security Cheat Sheet

**ASVS 5.0** (the current major version, released March 2025) is the canonical verification
standard relevant to this study. In the V8 Authorization control family, the multi-tenant
requirement is explicit. According to [OWASP ASVS 5.0 — V8.4.1 "Other Authorization Considerations"](https://github.com/OWASP/ASVS/blob/master/5.0/en/0x17-V8-Authorization.md)
(accessed 2026-10-12, confidence: High, tier: Primary):

> Verify that multi-tenant applications use cross-tenant controls to ensure consumer operations will
> never affect tenants with which they do not have permissions to interact.

This is a **Level 2 (L2)** requirement, meaning it is mandatory for applications claiming ASVS
Level 2 or Level 3 compliance — the default target for an enterprise IAM offering. The companion
V8.4 heading text states that "Additional considerations for authorization, particularly for
administrative interfaces and multi-tenant environments, help prevent unauthorized access"
([ASVS V8](https://github.com/OWASP/ASVS/blob/master/5.0/en/0x17-V8-Authorization.md), accessed
2026-10-12, confidence: High, tier: Primary). Two further V8 requirements shape the isolation test
design: V8.2.2 (L1) requires data-specific access be restricted to consumers with explicit
permissions "to mitigate insecure direct object reference (IDOR) and broken object level
authorization (BOLA)", and V8.3.1 (L1) requires that "the application enforces authorization rules
at a trusted service layer and doesn't rely on controls that an untrusted consumer could
manipulate". A database-level RLS policy that the pool role cannot trip satisfies the "trusted
service layer" intent: the enforcement is inside PostgreSQL, not in client-controllable code.

**OWASP Top 10:2025** keeps Broken Access Control at **#1**, with 100% of sampled applications
showing some form of it ([A01:2025 Broken Access Control](https://top10.owasp.org/2025/A01_2025-Broken_Access_Control/),
accessed 2026-10-12, confidence: High, tier: Primary). The category description is directly
relevant to multi-tenant RLS:

> Access control enforces policy such that users cannot act outside of their intended permissions.
> Failures typically lead to unauthorized information disclosure, modification or destruction of all
> data...

Its prevention list includes "Except for public resources, deny by default", "Model access controls
should enforce record ownership rather than allowing users to create, read, update, or delete any
record", and "Developers and QA staff should include functional access control in their unit and
integration tests." The last point is a direct mandate for the kind of integration test suite the
other sections of this report specify — the Top 10 is stating that access-control verification
belongs in automated tests, not manual review.

**OWASP Multi-Tenant Security Cheat Sheet** is the closest published checklist for the exact
architecture Asmita uses ([OWASP Multi-Tenant Security Cheat Sheet](https://cheatsheetseries.owasp.org/cheatsheets/Multi_Tenant_Security_Cheat_Sheet.html),
accessed 2026-10-12, confidence: High, tier: Primary). It contains a "Row-Level Security
Implementation (PostgreSQL)" subsection whose guidance matches this report's model verbatim:
`ALTER TABLE ... ENABLE ROW LEVEL SECURITY`, a `USING (tenant_id = current_setting('app.current_tenant')::uuid)`
policy, and `ALTER TABLE ... FORCE ROW LEVEL SECURITY`. Three of its best practices are the pillars
of the Asmita test design:

- **"Do Not Use an RLS-Bypassing Role for Tenant-Scoped Request Paths."** The cheat sheet states:
  "`FORCE ROW LEVEL SECURITY` applies policies to a table owner. It does not constrain a superuser
  or a role with the `BYPASSRLS` attribute; PostgreSQL documents that both always bypass row
  security." Its guidance is to "Connect the normal application request path with a least-privileged
  role that is neither a superuser nor a `BYPASSRLS` role", "Reserve privileged connections for
  migrations and explicitly authorized administrative jobs", and — importantly for testing —
  "Check the deployed request role, not only the role declared in source-controlled configuration.
  PostgreSQL exposes `rolsuper` and `rolbypassrls` in `pg_roles`." This supports the config/catalog
  role assertions in the *Test matrix methodology* section §6.
- **"Scope Tenant Context to the Transaction."** The cheat sheet explains the `current_setting`
  vs `set_config('app.current_tenant', tenant_id, true)` distinction, warns that "When an
  application or connection pool reuses a database session without resetting it, session-scoped
  tenant state can therefore be inherited by the next request", and instructs to "Re-establish the
  tenant context for every transaction. Never assume a newly borrowed connection has the correct
  setting", and to "Fail closed if the tenant context is missing or invalid; do not fall back to an
  unscoped query." These are exactly the assertions the connection-reuse test implements.
- **"Verify Tenant Isolation."** This subsection is in effect a micro-checklist and is the closest
  thing to a published tenant-isolation test plan found in this research:

  > Test isolation through the same role, connection path, and pooling mode used by the application.
  > A privileged test connection can make a correct policy appear broken, while a test that never
  > exercises the deployed request role can miss a bypass.

  with the four concrete steps: test the authorization matrix per RLS-protected table (both deny and
  allow directions); **discover coverage** by deriving the tenant-scoped table inventory from the
  schema/classification and comparing it with `pg_class.relrowsecurity` / `relforcerowsecurity` and
  the `pg_policies` view, "Fail when a new table has no classification, RLS is disabled, or the
  expected policy is absent"; **assert the request role** in the deployed environment
  (`rolsuper`/`rolbypassrls` must be false); and **exercise connection reuse** — "Run requests for
  two tenants over reused connections and prove the second request cannot observe the first
  request's tenant context." It closes with the schema-drift warning that "A hand-maintained table
  list can drift: the same omission that leaves RLS off a new table can also leave that table out of
  the test. Prefer schema-derived discovery."

Note that the dedicated **OWASP Cloud Tenant Isolation** project
([OWASP Cloud Tenant Isolation](https://owasp.org/projects/cloud-tenant-isolation/), accessed
2026-10-12, confidence: High, tier: Primary) exists to create "highly practical guidance" for
cross-tenant isolation but is still an **incubator project with no published substantive guidance**
(2 contributors, no released content as of access). No downloadable checklist could be cited from
it; this is a stated gap.

---

### 2. NIST: SP 800-210 (cloud AC), SP 800-53 Rev 5 (AC-3/AC-6), and the silence of SP 800-63-4

**NIST SP 800-210** ("General Access Control Guidance for Cloud Systems", 2020) is the primary
NIST publication that directly discusses multi-tenant resource pooling and isolation
([NIST SP 800-210, PDF](https://nvlpubs.nist.gov/nistpubs/SpecialPublications/NIST.SP.800-210.pdf),
accessed 2026-10-12, confidence: High, tier: Primary). Its framing of resource pooling is that
tenants share "applications and underlying databases": "multiple applications and users can be
supported simultaneously by the cloud system to share common resources, including applications and
underlying databases" (p. 13). The engineering directive follows from this: "methods for
implementing resource pooling while ensuring the isolation of shared resources should be considered
in the AC design" (p. 7). Note the careful wording: isolation is a *design-time* obligation of the
access-control architecture; the document does not prescribe RLS, but its SaaS section supports the
contract that shared-database tenants must be access-isolated even from each other — "access to
application data in these layers is not granted to the SaaS system administrator, consumers, or
other users unless they are trusted" (p. 13). SP 800-210 is a design consideration document, not a
test checklist, and it contains no runnable isolation-verification methodology; it establishes the
*requirement*, not the *proof*.

**NIST SP 800-53 Rev 5** supplies the baseline controls a compliance-driven IAM product must map to.
Two controls are the relevant anchors. **AC-3 (Access Enforcement)**, in the Low, Moderate, and High
baselines, states: "Enforce approved authorizations for logical access to information and system
resources in accordance with applicable access control policies"
([NIST SP 800-53 Rev 5 AC-3](https://csf.tools/reference/nist-sp-800-53/r5/ac/ac-3/), accessed
2026-10-12, confidence: High, tier: Primary). Its supplemental guidance explicitly notes that access
enforcement "can also be employed at the application and service level" in addition to the system
level — which is the correct home for tenant-row scoping. The relevant enhancement **AC-3(13)
Attribute-based Access Control** (not in a baseline) is the textbook mapping for policies of the
form `tenant_id = current_setting('app.tenant_id')`: enforcement "based upon organization-defined
attributes". **AC-6 (Least Privilege)**, in the Moderate and High baselines (Low: not applicable),
states: "Employ the principle of least privilege, allowing only authorized accesses for users (or
processes acting on behalf of users) that are necessary to accomplish assigned organizational
tasks" ([NIST SP 800-53 Rev 5 AC-6](https://csf.tools/reference/nist-sp-800-53/r5/ac/ac-6/),
accessed 2026-10-12, confidence: High, tier: Primary). Its supplement adds that "Organizations
consider the creation of additional processes, roles, and accounts as necessary to achieve least
privilege" — the direct antecedent of the `tenant_app`/`system_batch` role split, and of the
requirement that the request path hold no `BYPASSRLS`/superuser privileges. AC-24 (Access Control
Decisions) and AC-25 (Reference Monitor) are adjacent but detail-heavy and outside the scope of
this isolation study. SP 800-53 provides control statements and baselines, not test plans; the
verification obligation is expressed elsewhere as "assessment" procedures, which AC-3/AC-6 do not
spell out for multi-tenancy.

**NIST SP 800-63-4** (final public draft finalized 2025; the current identity-proofing and
authentication guidance) was reviewed for this axis
([NIST SP 800-63-4](https://csrc.nist.gov/pubs/sp/800/63/4/final), accessed 2026-10-12,
confidence: High, tier: Primary). It governs identity assurance levels and authenticator strength —
the credential side of IAM — but **contains no multi-tenant data isolation or RLS guidance**. Its
relevance to this report is indirect: the "authenticator-bound" and "verifier" concepts reinforce
that tenant context must come from a server-verified session, not request input, which the Asmita
model already satisfies (tenant context is injected from the verified session, never from the
client). No section of SP 800-63-4 can be cited as requiring a database isolation test. This is a
flagged gap: NIST has no product-specific RLS test plan.

---

### 3. AWS: Well-Architected SaaS Lens (silo / pool / bridge) and Prescriptive Guidance on RLS

AWS is the most explicit primary-source vendor on pooled-model isolation, and it is prescriptive
about both the model choice and the enforcement mechanism.

**Well-Architected SaaS Lens — isolation models.** The lens defines three models: **silo**
(per-tenant dedicated resources, "the natural and clean way" to isolate but operationally heavy, and
the model that "maps very nicely" for compliance-constrained tenants), **pool** (shared resources
"represented as a table indexed by individual tenant identifiers"), and **bridge** (hybrid pivot).
See [AWS SaaS Lens — Silo, Pool, and Bridge models](https://docs.aws.amazon.com/wellarchitected/latest/saas-lens/silo-pool-and-bridge-models.html)
and [AWS SaaS Lens — Pool isolation](https://docs.aws.amazon.com/wellarchitected/latest/saas-lens/pool-isolation.html)
(both accessed 2026-10-12, confidence: High, tier: Established). The pool page is unambiguous about
the stakes for pooled databases: "With shared resources, implementing isolation is not as clear and
typical networking and IAM constructs cannot be relied upon to create boundaries between tenants",
and crucially: "you cannot use this [shared model] as a rationale to relax the isolation
requirements of your environment. The shared model increases the chance for cross-tenant access and,
as such, it represents an area that requires you to be especially diligent about ensuring that
resources are isolated." The lens explicitly scopes the pool model's data isolation: enforcing
tenant boundaries at runtime in a shared table, which is the RLS-via-runtime-variable pattern Asmita
uses. The SaaS Lens also documents **selecting a tier-based mix** (silver/bridge/silo) for
compliance-tiered tenants rather than a single model for all tenants
([AWS SaaS Lens PDF](https://docs.aws.amazon.com/wellarchitected/latest/saas-lens/wellarchitected-saas-lens.pdf),
accessed 2026-10-12, confidence: High, tier: Established); this is the justification for the
escalation path (schema-per-tenant) already ADR'd in Asmita.

**AWS Prescriptive Guidance — "[Row-level security recommendations](https://docs.aws.amazon.com/prescriptive-guidance/latest/saas-multitenant-managed-postgresql/rls.html)"**
(accessed 2026-10-12, confidence: High, tier: Established) is the most direct vendor statement that
RLS is *the* mechanism for pooled PostgreSQL:

> "Row-level security (RLS) is required to maintain tenant data isolation in a pooled model with
> PostgreSQL. RLS centralizes the enforcement of isolation policies at the database level and
> removes the burden of maintaining this isolation from software developers."

It compares the two policy bindings — compare the tenant column to the PostgreSQL user vs. to "a
runtime variable set by the application" — and states "The second option is preferred, because the
first option requires the creation of a new PostgreSQL user for each tenant." The runtime-variable
form (`current_setting('app.current_tenant')`) is exactly the Asmita `SET LOCAL app.tenant_id`
design. Its example policy uses `USING (tenant_id = current_setting('app.current_tenant')::UUID)`,
noting "This policy implies a WITH CHECK that matches the USING clause" (see the *Test matrix
methodology* section on write-path enforcement). Closing best practice: "As a best practice, you
should enable RLS on all tables that contain tenant data." AWS additionally runs an official
reference implementation of this pattern
([aws-saas-factory-postgresql-rls](https://github.com/aws-samples/aws-saas-factory-postgresql-rls),
accessed 2026-10-12, confidence: High, tier: Established). AWS guidance validates the mechanism but
does not specify a test plan; its testing focus is the isolation model (silo/pool) decision, not
RLS assertion coverage. Asmita's test matrix (§ next sections) fills that gap.

---

### 4. Peer IAM implementations: Keycloak, ZITADEL, Auth0, ORY (Kratos/Hydra), and GitLab

The peer survey answers "how do real IAM products isolate tenants in shared PostgreSQL?", which
grounds the test design in what shipped systems actually do. This research drew on a prior Asmita
report for ORY/Keycloak ([2026-10-08-technical-ory-keycloak-identity-modeling.md](../2026-10-08-technical-ory-keycloak-identity-modeling.md),
accessed 2026-10-12, confidence: High) — a companion research write-up that examined Kratos (`nid`
discriminator in the identity schema tables, per-deployment identity store) and Keycloak (realm
model) — and on primary vendor documentation for ZITADEL, Auth0, and GitLab.

**Keycloak** isolates by **realm** within one PostgreSQL schema/datasource: one deployment "can
define, store, and manage as many realms as there is space for in the database", and "realms are
isolated from one another" ([Red Hat build of Keycloak 24.0 — Configuring realms](https://docs.redhat.com/en/documentation/red_hat_build_of_keycloak/24.0/html/server_administration_guide/configuring_realms),
accessed 2026-10-12, confidence: High, tier: Primary). Keycloak's isolation boundary is application
logic + per-realm ID/token namespacing, *not* RLS; all realms share tables such as `USER_ENTITY` and
Keycloak filters by `REALM_ID` in queries. This is the classic "application-layer discriminator
column" pattern. Its practical implication for the test design: app-layer `WHERE realm_id = ?`
filters constitute a single point of failure (ONE missing filter = cross-realm leak), which is the
exact risk RLS removes — and which the "raw SQL path" tests in the *Test matrix methodology* section
guard against.

**ZITADEL** runs an **event-sourced store**: events are the source of truth in a single shared
database, and tenancy is a *virtual-instance* concept at the top of the data hierarchy. ZITADEL's
structure doc describes instances as isolated groupings inside one deployment
([ZITADEL — Instance concept](https://zitadel.com/docs/concepts/structure/instance), accessed
2026-10-12, confidence: Medium, tier: Primary), and its eventstore doc shows events/aggregates that
carry instance scoping (instance-scoped sequence numbers, `resource_owner` fields that resolve to an
instance) ([ZITADEL — Eventstore implementation](https://zitadel.com/docs/concepts/eventstore/implementation),
accessed 2026-10-12, confidence: Medium, tier: Primary). Isolation therefore lives in the event
aggregate-IDs / instance layer rather than RLS, with the access vector being the application's
store interfaces + authorization layer, not row policies. Because ZITADEL's operator-facing
documents do not include a published RLS isolation test plan, the confidence is Medium and the
conclusion is qualified: ZITADEL demonstrates the "one shared database, logical isolation via
discriminator + app layer" model working at scale, but not an RLS-based one.

**Auth0** runs a **multi-tenant public cloud** whose data layer is not publicly documented as RLS.
The relevant primary statement is about deployment topology: Auth0's *Private Cloud* exists
precisely because public multi-tenant cloud is shared, and clients requiring isolation or residency
get dedicated/isolated infrastructure ([Auth0 — Deploy Private Cloud](https://auth0.com/docs/deploy-monitor/deploy-private-cloud),
accessed 2026-10-12, confidence: High, tier: Primary). The docs describe private-cloud reasons as
dedicated capacity, network isolation, and data residency, framing multi-tenancy in the *public*
cloud as the default sharing model. Auth0 does not publish how its tenant namespace is enforced
inside a shared database, so no RLS claim is made about it; it is cited as evidence that the
"shared logical multi-tenant layer + dedicated high-compliance tier" two-tier model is an industry
pattern (matching the AWS bridge/silo mix and Asmita's schema-per-tenant escalation ADR).

**ORY Kratos** (open-source) is single-tenant per database deployment in its OSS form and uses an
`nid` (network/namespace ID) discriminator across identity tables in org's SaaS "network" mode;
see the prior report ([2026-10-08-technical-ory-keycloak-identity-modeling.md](../2026-10-08-technical-ory-keycloak-identity-modeling.md),
accessed 2026-10-12, confidence: High). Like Keycloak, Kratos applies the discriminator in
application queries rather than RLS. This keeps the peer baseline consistent: the majority of
open-source IAM products isolate at the application layer. Asmita's RLS layer is therefore a
*stronger, defense-in-depth* choice relative to peers, and the isolation test suite must prove the
RLS layer is real and not merely replicated app logic — the "raw SQL through `tenant_app`, bypassing
repository code" tests.

**GitLab** is the informative *counterpoint*: it recently shipped an application-layer "query
scoping" isolation feature and publicly documents its limitations, which is rare first-party
evidence about why database-enforced isolation matters. GitLab's data isolation works "by
transparently rewriting ActiveRecord queries against tables that have a sharding key configured",
injecting e.g. `AND users.organization_id = 1000` ([GitLab — Organization data isolation](https://docs.gitlab.com/development/organization/query_scoping),
accessed 2026-10-12, confidence: High, tier: Primary). GitLab's own "Known issues" state: "Only
queries processed by ActiveRecord are supported. `UPDATE`, `DELETE`, and `INSERT` statements are
**not isolated**." and bypasses are provided for admin tooling and performance
([GitLab — Query scoping when to bypass](https://docs.gitlab.com/development/organization/query_scoping),
accessed 2026-10-12, confidence: High, tier: Primary). This is a documented, shipping example of the
failure mode the *Test matrix methodology* section warns about (app-layer scoping misses write paths)
and directly motivates RLS-with-`WITH CHECK` as the enforcement boundary, plus GitLab's sharding-key
rule — "Every row must have exactly 1 sharding key" and the key "should always be immutable"
([GitLab — Sharding guidelines](https://docs.gitlab.com/development/organization/sharding),
accessed 2026-10-12, confidence: High, tier: Primary) — corroborates the Asmita rule that
`tenant_id` is `NOT NULL` immutable in every tenant table.

**Synthesis (peer axis).** No peer product found in this research publishes an RLS isolation test
plan; the open-source majority (Keycloak, Kratos, ZITADEL, Auth0 public cloud, GitLab) isolates at
the application layer, and the only peer applying RLS (GitLab's feature set is active work) is
documenting the app-layer write-path gap rather than RLS enforcement. This means the Asmita
`FORCE RLS + NOBYPASSRLS + SET LOCAL` design is *more* database-enforced than the surveyed peers,
and the published-test-plan question reduces to OWASP/AWS guidance (sections 1 and 3) plus the
PostgreSQL test suite (see section 6).

---

### 5. What PostgreSQL's documentation actually guarantees

The exact, citable PostgreSQL language for the isolation model (from
[PostgreSQL 18 docs — 5.9 Row Security Policies](https://www.postgresql.org/docs/current/ddl-rowsecurity.html),
accessed 2026-10-12, confidence: High, tier: Primary; relevant across PG ≥ 9.5, including Asmita's
PG 16.15 dev runtime) matters because several test assertions hinge on precisely these semantics:

- **Default-deny when no policy exists.** "If no policy exists for the table, a default-deny policy
  is used, meaning that no rows are visible or can be modified." This makes deny-closed the
  *documented default* once RLS is enabled — the basis for the fail-closed test (no context ⇒ zero
  rows) in the test matrix.
- **`BYPASSRLS` and superusers always bypass.** "Superusers and roles with the `BYPASSRLS`
  attribute always bypass the row security system when accessing a table." This is the documented
  guarantee backing the role-assertion tests: `tenant_app` must be neither.
- **Table owners bypass unless `FORCE`.** "Table owners normally bypass row security as well, though
  a table owner can choose to be subject to row security with `ALTER TABLE ... FORCE ROW LEVEL
  SECURITY`." Hence the test suite asserts `relforcerowsecurity` on every tenant table (see *Test
  matrix methodology* §5) and the role-split keeps `tenant_app` from owning tables.
- **Policy management is owner-only.** "Enabling and disabling row security, as well as adding
  policies to a table, is always the privilege of the table owner only." So RLS state cannot be
  altered by the request role — a contract the schema-drift test implicitly relies on.
- **`USING` vs `WITH CHECK`, and permissive OR / restrictive AND.** "When multiple policies apply to
  a given query, they are combined using either OR (for permissive policies, which are the default)
  or using AND (for restrictive policies)." Writes are governed by `WITH CHECK`; the docs show that
  a simple `USING` policy "implicitly provides a WITH CHECK clause identical to its USING clause,
  so that the constraint applies both to rows selected... and to rows modified by a command". Read-
  vs write-path are therefore distinct behaviors the tests must assert separately (this is why the
  matrix separates read-filters from write-errors).
- **Policy expressions run as the querying user.** "Policy expressions are run as part of the query
  and with the privileges of the user running the query" — with the caveat that SECURITY DEFINER
  functions can change that. The tests exercise raw SQL as `tenant_app` so the policy evaluation
  actually runs under the request role.
- **Referential-integrity checks bypass RLS (documented).** "Referential integrity checks, such as
  unique or primary key constraints and foreign key references, always bypass row security to ensure
  that data integrity is maintained. Care must be taken when developing schemas and row level
  policies to avoid 'covert channel' leaks of information through such referential integrity
  checks." This is *the* documented constraint problem, already analyzed and empirically reproduced
  in the companion *RLS bypass / leak vectors* section (vector #1), so it is referenced here rather
  than re-derived.
- **Whole-table operations are exempt.** "Operations that apply to the whole table, such as
  `TRUNCATE` and `REFERENCES`, are not subject to row security." The request role must therefore not
  hold `TRUNCATE`/`REFERENCES` — a role-governance assertion.

These guarantees are stable, so the tests' correctness rests on documented semantics rather than on
observed behavior. The companion *RLS bypass / leak vectors* section augments this with empirically
verified PG 16.15 behavior (misused pooler `SET`, FK oracle) not fully documented in this page.

---

### 6. Published tenant-isolation test plans: what exists and the gap

This research looked specifically for a complete, published "multi-tenant RLS isolation test plan"
(checklist, matrix, or packaged suite). Findings:

- **OWASP Multi-Tenant Cheat Sheet §2 (Verify Tenant Isolation)** is the most complete published
  checklist found (quoted in section 1): same-role/connection/pool testing, authorization matrix
  both directions, schema-derived coverage discovery against `pg_class`/`pg_policies`, request-role
  assertion, and connection-reuse test. It is a checklist, not a runnable plan, and it does not
  enumerate table-by-table cases.
- **ASVS 5.0 V8.4.1** (section 1) is the compliance *requirement* the plan must satisfy, but it
  gives no method.
- **The PostgreSQL regression and isolation test suites**
  ([`src/test/regress/sql/rowsecurity.sql`](https://github.com/postgres/postgres/blob/master/src/test/regress/sql/rowsecurity.sql)
  and [`src/test/isolation`](https://github.com/postgres/postgres/tree/master/src/test/isolation),
  accessed 2026-10-12, confidence: High, tier: Primary) are the only complete, in-tree RLS test
  plans — but they test PostgreSQL's own policy engine, not a particular tenant application. They
  are the reference for *how to structure* RLS correctness tests and for which PG behaviors to
  assume, and they are already drawn upon in the methodology sibling section.
- **AWS** (SaaS Lens + prescriptive guidance) validates mechanism and model but intentionally stops
  at "enable RLS on all tenant tables"; no AWS sample in the
  [aws-saas-factory-postgresql-rls repository](https://github.com/aws-samples/aws-saas-factory-postgresql-rls)
  (accessed 2026-10-12, confidence: High, tier: Established) ships an isolation-verification test
  suite beyond demonstration queries.
- **Tooling** (rlsgrid, rlsautotest, rls-policy-tester, Supabase testing docs) is inventoried in the
  *Test matrix methodology* section and provides the semi-automated harnesses; none is a shipped
  two-tenant isolation proof for a `SET LOCAL`/pooled/`NOBYPASSRLS` Go stack. The sibling section
  explicitly admits this gap and this report's methodology fills it.
- One practitioner blog ([Trail of Bits / Jason A. C. Kardiab — PostgreSQL RLS lab](https://docs.jasonachkardiab.com/labs/postgresql-rls),
  accessed 2026-10-12, confidence: Low, tier: Low) reproduces a fail-closed tenant-context
  experiment against a modern PG; it is flagged Low because it is an individual blog, used only as a
  reproducible-lab example, not as guidance.

**Stated gap.** No authority (OWASP, NIST, AWS, PostgreSQL, or a peer IAM vendor) publishes a
complete, runnable execution plan for proving tenant isolation over pooled PostgreSQL via
`FORCE RLS` + `NOBYPASSRLS` + transaction-local `SET LOCAL`. The strongest published artifacts are
OWASP's checklist (non-runnable), PostgreSQL's regression suite (engine-internal), and AWS's
mechanism guidance (non-verification). The companion *Test matrix methodology* section is the
deliberate answer to this gap, built on the guarantees in section 5.

---

### 7. Synthesis for Asmita

The standards and peers evidence converges on a single conclusion that validates the Asmita design
and sharpens the test plan:

1. **Compliance anchors.** ASVS 5.0 **V8.4.1 (L2)** is the explicit multi-tenant requirement;
   NIST **AC-3** (+policies-agnostic A-BAC enhancement AC-3(13)) and **AC-6** give the control
   statements the RLS layer and the `tenant_app`/`system_batch` least-privilege split map to; OWASP
   Top 10 A01 makes "deny by default" and automated functional access-control tests non-optional.
2. **Mechanism is settled.** AWS prescriptive guidance states RLS "is required to maintain tenant
   data isolation in a pooled model with PostgreSQL" and prefers the runtime-variable policy;
   OWASP's cheat sheet prescribes the identical `FORCE RLS` + `current_setting` + transaction-scoped
   `SET LOCAL` pattern with fail-closed semantics; PostgreSQL documents grant default-deny, owner
   bypass vs `FORCE`, and RI-check bypass in its own docs.
3. **Peers polarize, and favor RLS.** Open-source IAM peers isolate at the application layer
   (Keycloak realm, Kratos `nid`, ZITADEL instance/aggregates, Auth0 public-cloud namespacing), but
   GitLab's shipped query-scoping feature documents the app-layer write-path gap
   ("`UPDATE`, `DELETE`, and `INSERT` statements are not isolated") — first-party evidence for why
   the *database* must enforce isolation and why the test plan must assert RLS independently of
   application code.
4. **The test plan must therefore be original.** No published runnable plan exists for this exact
   stack; the verification obligations (V8.4.1, AC-3/AC-6, OWASP cheat-sheet checklist) are met by
   the matrix, raw-SQL-through-`tenant_app`, connection-reuse, and catalog roles assertions defined
   in the *Test matrix methodology* and *RLS bypass / leak vectors* companion sections — executed
   via `make test-integration` per the project workflow.