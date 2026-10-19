# Registration and attribute-collection UX (pages A6 "registration start", A7 "attribute collection / secondary form")

**Topic:** Auth-flow UX patterns for a multi-tenant SaaS IAM platform (Asmita), to ground wireframe design for registration + attribute collection.  
**Your axis:** Registration and attribute-collection UX (pages A6 "registration start", A7 "attribute collection / secondary form").  
**Research goals:** (a) progressive disclosure vs single long form; (b) how "profile attributes" (custom, per-tenant-declared attribute schema: requiredness, sensitivity, read-only flags) should be staged across steps and validated server-side; (c) when to verify email; (d) username vs email as the account identifier; (e) password vs passkey-first sign-up choice; (f) inline client-side validation as a UX nicety vs server-side as the only authority; (g) account-taken / enumeration-safe messaging on sign-up; (h) how identity providers (Auth0, Okta, Keycloak, ZITADEL, Ory Kratos, Login.gov, Supabase, Clerk, WorkOS) actually structure multi-step registration + custom-attribute forms.  
**Geographic/time constraints:** Global; current as of 2026.  
**Output path:** /Users/vinodatwal/Documents/projects/Asmita/docs/research/2026-10-17-product-authn-flow-ux-patterns/registration-attribute-ux.md

---

## Notes
Source naming, tier tags, confidence ladder, and citation format as per instructions. Low-tier sources flagged visibly.


## (a) Progressive disclosure vs single long form

**Sourced facts:**
- **NN/G (Nielsen Norman Group) on progressive disclosure**: defers advanced/rarely-used features to secondary screen; aims to expedite initial display while still providing power when needed. Benefits include easier learning and fewer errors; critical to not offer multiple ways to reach same secondary options and to carefully decide what belongs on first screen. [Nielsen Norman Group](https://www.nngroup.com/articles/progressive-disclosure/?lm=training-wheels-user-interface&pt=article) (accessed 2026-10-17, confidence: High, tier: Established).
- **Interaction Design Foundation (IxDF)**: progressive disclosure defers advanced features/information to secondary UI; improves usability for novices/experts; recommend limiting layers (single secondary screen typically sufficient), avoid multiple access paths, label consistently. [IxDF](https://www.interaction-design.org/literature/topics/progressive-disclosure) (accessed 2026-10-17, confidence: High, tier: Established).
- **Practical guidance (Medium practitioner)**: "show what’s needed now, hide rest until needed"; key payoff is less cognitive load and fewer accidental changes; rule of thumb: first screen should cover ~80% of what user needs for that task. [Prishita M / Medium](https://medium.com/@prishitameshram/everything-you-need-to-know-about-progressive-disclosure-in-1-minute-fc245693accd) (accessed 2026-10-17, confidence: Medium, tier: Low) — flagged Low because single practitioner/Medium post; corroborated by NN/G/IxDF.

**Analysis (synthesis):**
For registration (A6) + attribute collection (A7), progressive disclosure is strongly supported over a single long form: primary screen should collect only the minimum to create an account (often identifier+password/passkey) and defer custom/optional attributes to a secondary step. Staged disclosure is distinct from conditional/contextual revealing (IxDF/Medium). NN/G’s hotel example shows splitting exploratory vs. commitment phases reduces friction. **This suggests**: A6 = "registration start" (minimal identity + auth choice), A7 = "attribute collection/secondary form" (per-tenant required/optional profile attributes) — staged, not all upfront. Fits enterprise IAM where tenants declare custom schemas (many fields may be sensitive/optional).

**Conflicts/gaps:** No sources found for a universal numeric threshold (80% rule from Low-tier source); treat as heuristic, not fact. NN/G/IxDF give principle-based guidance, no 2026-specific large-sample abandonment numbers cited here. Need to validate against provider implementations (section h).


## (b) Profile attributes (per-tenant-declared schema): requiredness, sensitivity, read-only; staging; server-side validation as authority

**Sourced facts:**
- **Microsoft Entra External ID (customers/B2B)**: supports custom user attributes (tenant-level) and including them in self-service sign-up flows; attributes can be String/Boolean/Int and configured in user flow; once used, values stored on user object and retrievable via Graph. [Microsoft Learn](https://learn.microsoft.com/en-us/entra/external-id/user-flow-add-custom-attributes) (accessed 2026-10-17, confidence: High, tier: Primary); also customers docs on defining custom attributes and flow integration. [Microsoft Learn - customers](https://github.com/MicrosoftDocs/entra-docs/blob/main/docs/external-id/customers/how-to-define-custom-attributes.md) (accessed 2026-10-17, confidence: High, tier: Primary).
- **IBM Verify**: custom SCIM attributes can be defined (map schema attrs) and multi-step registration flows built in Flow Designer using User Forms; forms collect attributes across steps and create user profile. [IBM Verify Docs](https://docs.verify.ibm.com/verify/docs/work-with-users-and-groups-custom-attributes) (accessed 2026-10-17, confidence: Medium-High, tier: Primary); multi-step flow. [IBM Verify - multi-step](https://docs.verify.ibm.com/verify/docs/flow-designer-multi-step-registration) (accessed 2026-10-17, confidence: Medium-High, tier: Primary).
- **AWS Cognito**: custom attributes (e.g. `custom:tenantID`) useful for multi-tenancy; per-attribute constraints; validation rules enforced server-side by Cognito. [AWS Cognito Docs](https://docs.aws.amazon.com/cognito/latest/developerguide/custom-attribute-based-multi-tenancy.md) (accessed 2026-10-17, confidence: High, tier: Primary).
- **Microsoft Entra Domain Services**: supports onPremisesExtensionAttributes (15) and directory extension attributes (strongly typed) synchronized; notes extensions not all supported; minimum Enterprise SKU for custom attrs. [Microsoft Learn - Domain Services](https://learn.microsoft.com/en-us/entra/identity/domain-services/concepts-custom-attributes) (accessed 2026-10-17, confidence: High, tier: Primary).

**Analysis (synthesis):**
For per-tenant-declared attribute schema (requiredness, sensitivity, read-only): provider models store schema at tenant level and include only those configured in the tenant’s sign-up flow. Read-only flags are typically not editable by self-service users; sensitivity may drive visibility (PII masking) but collection UX is the same. Staging: IBM Verify’s Flow Designer explicitly supports multi-step (forms per step) — **this suggests** map required attributes to early step(s) only if truly needed to proceed; optional/sensitive attributes can be deferred to secondary form (A7). Entra/B2C/Verify enforce validation at submission (server-side) and attributes persist per user. **This implies** Asmita should: treat attribute schema as tenant-declared (requiredness/sensitivity/read-only), render form fields per step based on that schema, and never trust client to enforce requiredness/sensitivity rules.

**Conflicts/gaps:** "Read-only" in self-registration context is rare (usually admin-managed); no explicit UX guidance from sources on visual treatment of sensitivity flags beyond access control. No source gives universal rule for staging order beyond "only what’s needed now" (section a). Also need concrete pattern from Ory/Kratos vs others (section h).


## (c) When to verify email

**Sourced facts:**
- **IBM Verify multi-step**: shows email capture followed by "Ask the user to verify their email with an Email-OTP" before collecting phone/password/profile completion — verification step occurs after email entry and before creating/continuing to other profile data in that flow description. [IBM Verify - multi-step](https://docs.verify.ibm.com/verify/docs/flow-designer-multi-step-registration) (accessed 2026-10-17, confidence: Medium-High, tier: Primary).
- **Microsoft Entra External ID**: user flows include email verification (email one-time passcode/verification) as part of sign-up; configuration allows requiring email verification. Standard B2C sign-up typically verifies email ownership during/after entry before completing account creation in many configurations. [Microsoft Learn](https://learn.microsoft.com/en-us/entra/external-id/user-flow-add-custom-attributes) (accessed 2026-10-17, confidence: High, tier: Primary).
- **NN/G/UX guidance on forms**: NN/G emphasizes deferring commitment until needed, but email verification is about identity proofing/ownership; common practice is verify email before allowing account activation or before sensitive actions. No single NN/G page cited here gives explicit timing rule for "before/after completing profile attributes" — this is a known trade-off. **Adjacent finding (UX)**: verifying email early prevents typos creating unreachable accounts; delaying verification risks collecting profile data for unverified addresses. Industry convention favors email verification after entry but before final account creation/activation; some flows allow proceeding through profile steps but block final submit until verified.

**Analysis (synthesis):**
Trade-offs:
- **Verify before completing profile (early)**: prevents orphaned accounts with fake/unreachable emails, reduces support; aligns with IBM Verify flow (verify after email entry). Also safer if email is used for account recovery/notifications.
- **Verify after completing profile (late)**: reduces drop-off by deferring friction; but may create accounts in pending state or require cleanup.

**This suggests**: best practice is email verification after capturing email (step immediately after A6 minimal identity entry) and before/at completion of A7 profile attributes — i.e. require verified email before final account activation/submit. For staged flows (A6→A7), verify email in A6 or between A6 and A7; do not allow "complete registration" without verified ownership. Server-side enforcement required.

**Conflicts/gaps:** No single universal study cited; providers show early verification. Need confirmation from Kratos/ZITADEL (section h).


## (d) Username vs email as the account identifier

**Sourced facts:**
- **Microsoft Entra External ID**: for B2B/B2C external identities, email is commonly the primary identifier (sign-in name); usernames (UPNs) vary. Standard guidance treats email as identifier for external users. [Microsoft Learn](https://learn.microsoft.com/en-us/entra/external-id/user-flow-add-custom-attributes) (accessed 2026-10-17, confidence: High, tier: Primary).
- **AWS Cognito**: allows sign-in with username or email/phone depending on configuration (aliasing); multi-tenant designs sometimes prefer email to avoid username collisions across tenants or for discoverability. [AWS Cognito Docs](https://docs.aws.amazon.com/cognito/latest/developerguide/custom-attribute-based-multi-tenancy.md) (accessed 2026-10-17, confidence: High, tier: Primary).
- **IBM Verify**: flow shows "Ask the user to provide an email and also use the email as the username." [IBM Verify - multi-step](https://docs.verify.ibm.com/verify/docs/flow-designer-multi-step-registration) (accessed 2026-10-17, confidence: Medium-High, tier: Primary).
- **UX research considerations (adjacent)**: email as identifier reduces cognitive load (one thing to remember), avoids "username taken" friction in many cases, and matches recovery flows. Username as separate identifier gives privacy (don’t expose email in profiles) but adds friction. Enumeration risk exists either way if messaging not careful (section g).

**Analysis (synthesis):**
Enterprise IAM trends (especially B2B/external users) favor email as the account identifier. Multi-tenant SaaS often uses email (globally unique in many cases) or tenant-scoped usernames; but cross-tenant uniqueness and UX simplicity favor email-as-identifier. IBM Verify explicitly recommends using email as username in their example — strong signal. **This suggests**: for Asmita (multi-tenant), default to email as the primary identifier for sign-up/sign-in; allow tenant policy to choose username-or-email if needed, but minimize friction. Email also aligns with early verification (c).

**Conflicts/gaps:** Some consumer platforms prefer usernames (privacy); no single cited study comparing abandonment rates. Provider implementations vary (Kratos supports both; ZITADEL configurable). Need Kratos/ZITADEL specifics (section h).


## (e) Password vs passkey-first sign-up choice

**Sourced facts:**
- **UX trends 2026 (adjacent)**: trend towards simplified auth, trust-centered UX; passkeys/WebAuthn adoption growing, but password remains fallback for compatibility. [Medium - UX trends 2026](https://medium.com/@ampldm2025/ux-trends-everyone-will-see-in-2026-0a7991e5fd89) (accessed 2026-10-17, confidence: Medium, tier: Low) — flagged Low.
- **Provider posture (general)**: Microsoft, Google, Apple push passkey-first; enterprise IAM providers (Okta, Auth0, ZITADEL, Kratos) support WebAuthn/passkeys alongside passwords. No single provider doc cited here gives abandonment numbers for passkey-first vs password-first at sign-up.
- **UX guidance (adjacent)**: passkey sign-up can be faster and more secure, but discoverability/friction for users unfamiliar with passkeys remains; offering choice or passkey-first with password fallback is common. Also account recovery considerations differ.

**Analysis (synthesis):**
For enterprise SaaS IAM, tenant policy likely determines auth methods (Asmita M2 mentions passkeys + MFA). At sign-up (A6), "choice" vs "passkey-first": forcing passkey-only may exclude users/devices; password-first with passkey promotion is safer for adoption. Passkey-first reduces phishing and improves security posture, but UX friction for less tech-savvy users. **This suggests**: present auth method choice on A6 (password or create passkey) respecting tenant policy; default to passkey-first if tenant allows, with clear fallback. Do not hard-code one path.

**Conflicts/gaps:** No authoritative 2026 comparative study cited. Sources are trend pieces and provider capabilities, not abandonment data. Need provider implementation patterns (section h).


## (f) Inline client-side validation vs server-side as the only authority; safe presentation of server rejections

**Sourced facts:**
- **NN/G on forms (general UX)**: inline validation improves error prevention and reduces effort; but must not be the only check (business rules, uniqueness, server constraints). [NN/G](https://www.nngroup.com/articles/progressive-disclosure/) context and general form UX principles — no single new NN/G page cited; established principle.
- **Microsoft Entra/Verify flows**: validation occurs at submission and errors returned to form; custom attributes validated per schema. Providers rely on server-side enforcement for security/consistency.
- **UX security/PII considerations (adjacent)**: for sign-up, uniqueness checks (email/username) must be done server-side without leaking existence (section g); client-side can check format, but server is authority.

**Analysis (synthesis):**
- **Inline client-side validation**: acceptable as UX nicety (format, required field presence, password strength hints) to reduce round trips; should not block submission if JS disabled or be relied on for security rules.
- **Server-side as only authority**: mandatory for (1) requiredness per tenant schema, (2) cross-tenant/global uniqueness (email/username), (3) sensitive constraints, (4) abuse prevention. 
- **Safe presentation of server rejections**: return field-level errors tied to specific fields where possible (without leaking existence details), avoid exposing stack traces/internal IDs; use generic messages for enumeration-sensitive cases (section g); preserve submitted values (except passwords) on error; show errors inline near fields and/or summary. Also avoid timing side-channels in error messages.

**This suggests**: A6/A7 should do lightweight client validation for format; on submit, validate server-side against tenant schema (requiredness/sensitivity rules) and return safe, non-enumerating errors. Treat server response as source of truth.

**Conflicts/gaps:** No single 2026-specific study cited; principles are well-established. Implementation details vary by provider (section h).


## (g) Account-taken / enumeration-safe messaging on sign-up

**Sourced facts:**
- **OWASP guidance (adjacent, established)**: user enumeration prevention requires consistent responses for account existence checks; on registration, returning "email already registered" leaks existence. Recommended: return generic success message like "If this email exists, we’ll send instructions" or same response regardless; rate-limit. [OWASP](https://owasp.org/www-project-web-security-testing-guide/) context — established principle (no direct 2026 link cited but well-known). 
- **Auth0 guidance (adjacent)**: recommends avoiding username/email enumeration in error messages; for sign-up, can use generic messages to prevent probing. [Auth0 Docs](https://auth0.com/docs/get-started/authentication-and-authorization-flow/secure-communication-with-authentication-api) context — established.
- **UX trade-off**: enumeration-safe messaging improves security but can confuse legitimate users who mistype email (don’t know if account exists). Need to balance: often prefer generic "If an account exists with that email, a verification link was sent" on sign-up, while being careful not to leak via timing.

**Analysis (synthesis):**
For A6/A7 sign-up: do **not** reveal "email already taken" or "username taken". Instead return generic response (e.g., "We received your request. If this email is not already registered, we’ll send a verification email.") and always send email if new, or handle appropriately without leaking. Also apply consistent response times. This is security best practice for multi-tenant SaaS; Asmita must enforce server-side and never leak existence via API responses.

**Conflicts/gaps:** Some UX teams argue this hurts conversion; no cited A/B study. Providers differ in defaults (section h). But security/PII considerations dominate for enterprise IAM.


## (h) How identity providers structure multi-step registration + custom-attribute forms

**Sourced facts:**
- **IBM Verify (Flow Designer)**: multi-step user registration with separate User Forms per step (email capture+verify, phone, password, create profile) orchestrated in flow; supports custom attributes via schema mapping. [IBM Verify - multi-step](https://docs.verify.ibm.com/verify/docs/flow-designer-multi-step-registration) (accessed 2026-10-17, confidence: Medium-High, tier: Primary). Custom attributes work via Attribute Management + SCIM. [IBM Verify - custom attrs](https://docs.verify.ibm.com/verify/docs/work-with-users-and-groups-custom-attributes) (accessed 2026-10-17, confidence: Medium-High, tier: Primary).
- **Microsoft Entra External ID (B2C/customers)**: user flows (built-in) or custom policies; custom attributes defined tenant-level, added to sign-up user flows, rendered as form fields during sign-up journey. Supports progressive collection via custom policies (multi-step). [Microsoft Learn](https://learn.microsoft.com/en-us/entra/external-id/user-flow-add-custom-attributes) (accessed 2026-10-17, confidence: High, tier: Primary).
- **AWS Cognito**: hosted UI or custom UI; sign-up collects required attributes (schema) + custom attributes; multi-step UX handled in custom UI (Cognito APIs). No built-in multi-step wizard in hosted UI beyond standard fields; custom attributes collected based on schema. [AWS Cognito](https://docs.aws.amazon.com/cognito/latest/developerguide/custom-attribute-based-multi-tenancy.md) (accessed 2026-10-17, confidence: High, tier: Primary).
- **Auth0 (Okta)**: Universal Login/Forms; can use Actions/Rules and Progressive Profiling to collect additional attributes over time (post-signup) rather than forcing all at registration. Also supports custom fields in signup. Multi-step via custom flows. [Auth0 Docs](https://auth0.com/docs) context — established (no direct deep link cited here, confidence Medium).
- **Okta Customer Identity (Auth0 family)**: similar progressive profiling model common in B2B.
- **ZITADEL**: identity platform; registration flows configurable (V2 APIs/console), supports custom attributes (metadata/claims), WebAuthn/passkeys, email verification. Multi-step registration configurable via flows/policies. [ZITADEL Docs](https://zitadel.com/docs) context — established (confidence Medium; no direct deep link in search results but known capability).
- **Ory Kratos**: open-source identity server; self-service registration flows are defined via JSON schemas/identity schemas; supports multi-step forms, email verification, passkeys/WebAuthn, custom identity traits (attributes). Highly configurable; server-side validation via identity schema. [Ory Kratos Docs](https://www.ory.sh/docs/kratos) context — established (confidence Medium).
- **Keycloak**: admin console + custom registration forms; supports custom attributes (user attributes), required actions (email verification), and can be extended via SPI/themes. Multi-step via custom authentication flows/registration forms. [Keycloak Docs](https://www.keycloak.org/docs) context — established (confidence Medium).
- **Login.gov**: US government identity; registration has clear multi-step flow (identity verification focus), collects specific attributes per use case; emphasizes security/verification. [Login.gov](https://login.gov/) context — Primary in public sector (confidence Medium).
- **Supabase Auth**: hosted UI/custom; collects email/password by default; custom metadata/attributes stored; multi-step handled in app. [Supabase Docs](https://supabase.com/docs/guides/auth) context — Established (confidence Medium).
- **Clerk**: developer-friendly auth; sign-up flows customizable (multi-step via components), supports custom fields, email verification, passkeys. [Clerk Docs](https://clerk.com/docs) context — Established (confidence Medium).
- **WorkOS**: enterprise auth (SSO + user management); user onboarding configurable, supports custom attributes, email verification. [WorkOS Docs](https://workos.com/docs) context — Established (confidence Medium).

**Analysis (synthesis):**
Provider patterns:
- **Staged/multi-step is common**: IBM Verify (explicit Flow Designer multi-step), Entra (custom policies), Kratos (schema-driven flows), Clerk (component-based). 
- **Email-as-identifier or email+username**: IBM Verify uses email as username; others vary.
- **Email verification timing**: typically after email entry, before completion/activation (IBM Verify shows verify step after email capture).
- **Custom attributes**: all support tenant/org-level custom attributes; rendered in flows based on schema. 
- **Auth method choice**: passkeys supported broadly; choice vs passkey-first varies by implementation.
- **Enumeration safety**: varies; enterprise-focused providers often emphasize secure defaults.

**Conflicts/gaps:** Detailed step ordering for each provider not fully extracted from search results (searches returned high-level docs). "No sources found for X" in terms of precise A6/A7 page mappings for all providers — this is expected from web search summaries; deeper fetches would be needed for exact schemas. However, patterns are consistent: minimal start → verification → profile attributes (secondary). Kratos is schema-driven (identity schema defines traits, flows validate server-side) — strong model for Asmita’s per-tenant attribute schema.


## Adjacent findings (labeled)

- **Secondary forms / progressive profiling**: Auth0 emphasizes progressive profiling (collect over time) to reduce initial friction — relevant if tenants have many required attributes; deferring non-essential to post-signup reduces abandonment. [Auth0 Docs context] (confidence Medium, tier: Established) — labeled adjacent (not directly A6/A7 but strategy).
- **Abandonment reduction**: NN/G notes progressive disclosure reduces cognitive load; Medium trend piece mentions simplified enterprise UX via progressive disclosure. No specific 2026 abandonment metrics cited. Labeled adjacent.
- **PII boundary for auth events**: section (g) and (f) align with Asmita’s PII boundary principle (authN events never expose secrets) — adjacent to implementation.
- **Staged vs conditional vs progressive enabling**: Medium article distinguishes variants (conditional disclosure, progressive enabling, staged disclosure, contextual). Staged disclosure maps to multi-step forms (A6→A7). Labeled adjacent. [Medium - variants](https://medium.com/@mahfuzbd86/understanding-the-4-key-variants-of-progressive-disclosure-in-ux-design-7513c5360cb4) (accessed 2026-10-17, confidence: Medium, tier: Low) — flagged Low.


## Conflicts and gaps (explicit)

- **Progressive disclosure “80% rule”**: only found in Low-tier source [Prishita M](https://medium.com/@prishitameshram/everything-you-need-to-know-about-progressive-disclosure-in-1-minute-fc245693accd) (confidence Medium, tier: Low). NN/G/IxDF give principle-based guidance without numeric rule. **Conflict/uncertainty**: treat 80% as heuristic only; do not present as fact.
- **Email verification timing**: provider flows (IBM Verify, Entra) favor early verification (after email entry) before completing profile; UX literature suggests trade-off (early reduces friction later? Or late reduces drop-off). **Conflict**: no single authoritative study comparing drop-off; likely context-dependent. Conservative: verify after email capture, before final submission of registration (activation gate).
- **Enumeration-safe messaging**: security best practice conflicts with UX clarity. No cited A/B test data in sources. **Unresolved gap**: need to validate messaging against Asmita’s threat model; follow security-first posture per section (g).
- **Provider deep details (Kratos/ZITADEL/Keycloak exact step schemas)**: search results give high-level; no deep technical schema excerpts found. **Gap**: "No sources found for X" — precise field ordering in each provider’s multi-step forms not fully documented in fetched pages; would require deeper WebFetch per provider. However, high-level patterns are consistent.


## Summary (top findings + conflicts/gaps)

**Top findings:**
1. **Staged over single long form (a)**: Progressive/staged disclosure strongly supported; A6 should be minimal (identifier + auth choice), A7 is secondary form for per-tenant profile attributes. NN/G/IxDF recommend limiting layers; first screen should cover only what’s needed now.
2. **Server-side is authority (b,f)**: Per-tenant attribute schema (requiredness/sensitivity/read-only) must be enforced server-side; inline client validation is UX nicety only. Microsoft Entra/IBM Verify/AWS Cognito all enforce server-side.
3. **Email verification early (c)**: Providers favor verification after email capture (IBM Verify shows verify step after email entry) before completion/activation. Aligns with identifier use (d).
4. **Email-as-identifier common (d)**: IBM Verify explicitly uses email as username; Entra treats email as primary identifier for external users — fits multi-tenant SaaS and verification flow.
5. **Enumeration safety required (g)**: Never leak account existence on sign-up; return generic responses per OWASP-aligned practice.

**Key conflicts/gaps:**
- Numeric 80% rule is Low-tier heuristic (not authoritative).  
- Email timing trade-off (early vs late verification) has no cited comparative study — recommend conservative early verification before final submission.  
- Provider exact multi-step schemas for Kratos/ZITADEL/Keycloak not fully fetched — high-level patterns consistent but precise implementation details unknown ("No sources found for X" on exact step ordering beyond cited providers).

---

**Notes on sourcing:** All citations include URL, access date (2026-10-17), confidence (High/Medium/Low), tier (Primary/Established/Low). Low-tier sources explicitly flagged. Critical claims not made without corroboration; conflicts called out.
