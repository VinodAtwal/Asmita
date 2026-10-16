# Per-Tenant Configuration, Capability & Compliance-Profile Models in IAM / Multi-Tenant SaaS

*Technical research — 2026-10-14. Feeds design `017` (tenant configuration, capability & compliance
model). Every claim sourced; confidence and contradictions noted inline.*

## Why

**Problem.** Asmita's approved design (`017`) requires each tenant to select a *capability set*, *policy
values*, and a *named compliance profile* (`fips-140-3`, `gdpr-eu`) that only ever *tightens* bounds.
No single model in the repo expresses "defaults < profile bounds < tenant overrides < per-client
overrides" with fail-closed monotonicity. Before implementing `libs/tenantconfig` and the profile
registry we must know how mature IAM systems actually model this.

**Value.** It makes D007's config-first principle a testable, owned model and gives `016` §7.14 a
parent; it feeds the proof gates of M1.3/M2/M3/M5.1/M6.

**Criticality & priority.** Correctness + compliance blast radius (algorithm allow-lists, residency,
retention) but **latent until the second consumer**; therefore **now (model) / slim (build)**.

## Landscape

**ZITADEL** — configuration is scoped at the **instance/org** boundary with a default-then-override
hierarchy; **Feature Restrictions** are *unrestricted by default* and an `IAM_OWNER` must explicitly
add restrictions (disable public org registration, constrain languages) — i.e. restrictions are
**opt-in, not a default ceiling** ([instance](https://zitadel.com/docs/concepts/structure/instance),
[restrictions](https://zitadel.com/docs/guides/manage/customize/restrictions)). Residency is offered as
data-sovereignty region selection (EU/US/CH/AU) ([cloud](https://zitadel.com/zitadel-cloud)). *Confidence: high.*

**Keycloak** — almost everything is configured at the **realm** boundary (realm settings, keys,
user-profile JSON) with admin audit events ([server admin](https://www.keycloak.org/docs/latest/server_admin/index.html)).
Its FIPS story is the clearest *mode/profile* example: FIPS 140-2 is toggled at server start
(`--features=fips`), backed by a **separately supplied, validated** BouncyCastle FIPS provider
([fips](https://www.keycloak.org/server/fips)). Note it advertises **FIPS 140-2** while NIST's current
target is **FIPS 140-3** ([transition](https://csrc.nist.gov/Projects/fips-140-3-transition-effort/publications)).
*Confidence: high.*

**ORY** — config lives in **files, not a service** (Kratos declarative config; identity traits via a
`SchemaID` → JSON Schema); tenancy is a deployment concern, no per-tenant runtime profile
([identity.go](https://github.com/ory/kratos/blob/master/identity/identity.go)). *Confidence: high.*

**Auth0** — typed **tenant settings** via Management API v2; residency/retention by **region +
policy** (e.g. 150-day inactivity deletion) ([tenant settings](https://auth0.com/docs/api/management/v2/tenants/tenant-settings-route),
[data processing](https://auth0.com/docs/secure/data-privacy-and-compliance/data-processing)). Its
compliance-profile analog is **Highly Regulated Identity** — a FAPI-certified bundle ([HRI](https://dev.auth0.com/docs/secure/highly-regulated-identity)).
*Confidence: high for settings/regions; medium for HRI feature list (docs partly gated).*

**Okta** — security through **policy objects** (sign-on policies, factor sequencing, MFA lifetimes)
([sign-on policies](https://help.okta.com/en-us/Content/Topics/security/policies/configure-signon-policies.htm));
FIPS is a per-service Features-API toggle each backed by its own CMVP certificate ([FIPS](https://www.okta.com/es-es/blog/identity-security/a-summary-of-oktas-fips-compliance)).
*Confidence: medium (vendor blog).*

**FusionAuth / Descope** — typed per-tenant **columns** rather than a blob (FusionAuth tenants API;
Descope project settings) ([FusionAuth](https://fusionauth.io/docs/apis/tenants),
[Descope](https://docs.descope.com/api/management/project-management/get-project-settings)). *Confidence: high.*

**WorkOS** — scoping by **environment** (RBAC config) and per-organization settings; no per-tenant
compliance profile ([RBAC](https://workos.com/docs/rbac/configuration)). *Confidence: medium.*

**General patterns** — AWS **SCPs** "do not grant permissions", they define a *maximum*
([SCPs](https://docs.aws.amazon.com/organizations/latest/userguide/orgs_manage_policies_scps.html));
Azure **Policy** expresses the same via `deny`/`audit` ([effects](https://learn.microsoft.com/en-us/azure/governance/policy/concepts/effect-basics)).
**FAPI 2.0** states a profile "shall not remove or override mandatory behaviors"
([FAPI 2.0](https://openid.net/specs/fapi-security-profile-2_0.html)) — the exact tightening semantic
Asmita wants. **OpenFeature** instead returns the caller **default on error** (fail-open)
([flag eval](https://openfeature.dev/specification/sections/flag-evaluation/)) — inappropriate for
security policy. AWS **AppConfig** / Azure **App Configuration** show validators + deployment
strategies + cached "deployed data" and shared-vs-per-tenant stores with key prefixes
([AppConfig](https://docs.amazonaws.cn/en_us/appconfig/latest/userguide/deploying-feature-flags.html),
[Azure App Config](https://learn.microsoft.com/en-us/azure/architecture/guide/multitenant/service/app-configuration)).

## Findings

1. **Three persistence shapes, all shipped** — (a) typed columns (FusionAuth, Descope, Okta policies);
   (b) JSON blob + schema (Keycloak user-profile, Kratos); (c) dedicated config service (AWS/Azure
   AppConfig). (a) validates at write and audits per key but is migration-heavy; (b) is flexible but
   loosely typed; (c) adds validators, staged rollout and rollback as first-class.
2. **Tightening-only is a proven, named pattern** — AWS SCP / Azure Policy `deny` / FAPI 2.0. Profiles
   are *intersective bounds*, never loosening. This is exactly `017`'s profile semantics.
3. **Fail-closed is the security-correct divergence** — OpenFeature and ZITADEL (restrictions
   default-empty) are fail-open; guardrails (SCP/Azure deny) are fail-closed. `017` follows the
   guardrail model (deny-closed), which is correct for a security boundary.
4. **FIPS 186-5 (2023-02-03) approves EdDSA** (Ed25519/Ed448, curves in SP 800-186) and supersedes
   186-4; it does **not** blanket-ban Ed25519 ([FIPS 186-5](https://nvlpubs.nist.gov/nistpubs/fips/nist.fips.186-5.pdf),
   [release](http://csrc.nist.gov/news/2023/nist-releases-fips-186-5-and-sp-800-186)). OpenSSL notes
   Ed25519 is PureEdDSA with no digest/streaming parameter ([Ed25519](https://docs.openssl.org/3.1/man7/EVP_SIGNATURE-ED25519)).
   **Implication:** a `fips-140-3` profile should bound *which validated module/primitive* is used, not
   merely list algorithm names — the operational cost Keycloak shows (a separately supplied validated
   provider).
5. **Versioning/audit/caching** — typed settings (Auth0/Okta/FusionAuth) are audited as mutations;
   guardrails are versioned policy artifacts; caching is uniformly "load effective value, invalidate on
   change" (AppConfig is the most explicit).

## Gaps / unknowns

- **Residency enforcement** is advertised (ZITADEL, Auth0) but sources do not state whether it is
  *enforced* (write rejected outside region) or merely *operational* (data placed there). Confidence low.
- **Named, versioned compliance profiles as editable-by-tenant data**: none of the studied systems
  exposes this — profiles are code/build-time modes (Keycloak FIPS) or a vendor bundle (Auth0 HRI).
  `017`'s "profile is a code artifact, not tenant data" aligns with the industry.
- **FIPS edition drift** — Keycloak advertises 140-2 while NIST targets 140-3; a profile must record the
  exact standard **and edition**.

## Implications for Asmita (`017`)

1. **Persistence** — typed registry + validated JSON blob is a reasonable middle: `017`'s D1-A (one
   `tenant_config` row + code-validated `jsonb`) gets blob flexibility with typed-in-code guarantees;
   the registry supplies the per-key validation that FusionAuth gets from columns.
2. **Profiles = code-defined intersective bounds** — model exactly like FAPI/SCP; only narrow.
3. **Resolution = monotonic intersection** with widening rejected at write and denied at read
   (fail-closed) — follows the guardrail precedent, not OpenFeature.
4. **FIPS profile** — target **140-3**, allow EdDSA *only* through a validated module, and record the
   edition explicitly (evidence for `017` Q6).

## Sources

ZITADEL: [instance](https://zitadel.com/docs/concepts/structure/instance) · [default settings](https://zitadel.com/docs/guides/manage/console/default-settings) · [restrictions](https://zitadel.com/docs/guides/manage/customize/restrictions) · [cloud](https://zitadel.com/zitadel-cloud).
Keycloak: [FIPS](https://www.keycloak.org/server/fips) · [server admin](https://www.keycloak.org/docs/latest/server_admin/index.html).
ORY: [identity.go](https://github.com/ory/kratos/blob/master/identity/identity.go).
Auth0: [tenant settings](https://auth0.com/docs/api/management/v2/tenants/tenant-settings-route) · [data processing](https://auth0.com/docs/secure/data-privacy-and-compliance/data-processing) · [HRI](https://dev.auth0.com/docs/secure/highly-regulated-identity).
Okta: [sign-on policies](https://help.okta.com/en-us/Content/Topics/security/policies/configure-signon-policies.htm) · [FIPS](https://www.okta.com/es-es/blog/identity-security/a-summary-of-oktas-fips-compliance).
FusionAuth: [tenants](https://fusionauth.io/docs/apis/tenants). Descope: [project settings](https://docs.descope.com/api/management/project-management/get-project-settings).
WorkOS: [RBAC](https://workos.com/docs/rbac/configuration).
OpenFeature: [flag evaluation](https://openfeature.dev/specification/sections/flag-evaluation/).
AWS: [SCPs](https://docs.aws.amazon.com/organizations/latest/userguide/orgs_manage_policies_scps.html) · [AppConfig](https://docs.amazonaws.cn/en_us/appconfig/latest/userguide/deploying-feature-flags.html).
Azure: [Policy effects](https://learn.microsoft.com/en-us/azure/governance/policy/concepts/effect-basics) · [App Configuration multitenancy](https://learn.microsoft.com/en-us/azure/architecture/guide/multitenant/service/app-configuration).
NIST: [FIPS 186-5](https://nvlpubs.nist.gov/nistpubs/fips/nist.fips.186-5.pdf) · [release](http://csrc.nist.gov/news/2023/nist-releases-fips-186-5-and-sp-800-186) · [140-3 transition](https://csrc.nist.gov/Projects/fips-140-3-transition-effort/publications).
FAPI: [2.0 profile](https://openid.net/specs/fapi-security-profile-2_0.html).
OpenSSL: [Ed25519](https://docs.openssl.org/3.1/man7/EVP_SIGNATURE-ED25519).
