## System: Managed SaaS (Auth0 / Okta / Cognito)

- **Scope:** extensibility / plug-and-play model and entity / data model for the three managed SaaS
  IAM players. Web-sourced only (no local clone exists for any of them).
- **Accessed:** 2026-10-09. **Type:** technical (architecture comparison). **Method:** official
  vendor docs (`auth0.com/docs`, `developer.okta.com/docs`, `help.okta.com`,
  `docs.aws.amazon.com/cognito`) plus the AWS "What's New" announcement as a second source for the
  2026 Cognito hash-import change. Sources tagged Primary / Established / Low with High / Medium /
  Low confidence per the report methodology; critical numeric or format claims carry 2+ sources.
- **Framing constraint (holds for all three):** these are **closed managed services**. Every
  extension mechanism runs **inside the vendor's control plane** — you register code, a web service,
  or a capability with the vendor, and the vendor's runtime orchestrates it. There is no supported
  path to swap out the vendor's own provider libraries (token engine, credential hasher, storage).
  This is the opposite of the self-hosted systems (Keycloak/Ory/Zitadel/Fosite), where a deployer
  can replace a provider jar/library in-process. The closest thing to "bring your own provider"
  here is OIDC/SAML federation, where an *external IdP* you operate authenticates the user while the
  vendor brokers the session.

### Extensibility / plug-and-play

**Auth0.** Auth0's current extension surface is **Actions**, described in the official docs as
"secure, tenant-specific, versioned functions written in Node.js that execute at certain points
within the Auth0 platform" ([Actions Overview](https://auth0.com/docs/customize/actions/actions-overview),
Primary, High). The configurable points are called **triggers**, and multiple Actions can be chained
on a trigger with defined ordering; some run synchronously (blocking) and some asynchronously. The
documented triggers are `pre-user-registration`, `post-user-registration`, `post-login`,
`send-phone-message`, `post-change-password`, `password-reset-post-challenge`, and
`credentials-exchange` for machine-to-machine flows (same source). This is unambiguously the
"your code runs in our sandbox" model: your JavaScript executes on Auth0's runtime, can use public
`npm` packages, and is versioned/rollback-able by the platform. **Rules** and **Hooks** are the
legacy equivalents of the same in-sandbox model; the docs state their **End of Life is November 18,
2026**, they have been unavailable to tenants created after **October 16, 2023**, and Auth0
"highly recommend[s] that you use Actions to extend Auth0"
([Auth0 Hooks](https://auth0.com/docs/customize/hooks), Primary, High). **Extensions** are a further
legacy surface — installable apps/scripts that "extend the functionality of the Auth0 base product,"
defined per tenant and stored by the pair tenant|extension
([Auth0 Extensions](https://auth0.com/docs/customize/extensions.md), Primary, High).

Credential hashing is where Auth0's plug-and-play story is most configurable, and it splits into
three cases. First, the **default Auth0 user store** hashes passwords itself: "Passwords are never
stored or logged in plain text but are hashed with bcrypt"
([Database Connections](https://auth0.com/docs/authenticate/database-connections.md), Primary, High);
there is no documented switch to argon2 for the managed store. Second, a **Custom Database
Connection** lets an external store remain the identity provider, via Node.js **database action
scripts** Auth0 calls during login, sign-up, password reset, and delete operations
([Custom Database Connections](https://auth0.com/docs/authenticate/database-connections/custom-db),
Primary, High). This is the "bring your own hash" path: the login script owns password verification,
so an operator can implement `bcrypt.compare` (or any algorithm) against a hash held in their own
database; in the pure external-store mode "Auth0 creates a user account but does not store a hash of
their passwords," while in the **automatic/incremental ("trickle") migration** mode Auth0 creates the
user in its own store with the same ID and password used at external login (same source). Third, for
**bulk import** Auth0 accepts a simple `password_hash` field only for **bcrypt `$2a$`/`$2b$` at 10
rounds**, and a richer `custom_password_hash` object for alternate algorithms — the schema enumerates
`argon2, bcrypt, hmac, ldap, md4, md5, sha1, sha256, sha512, pbkdf2, scrypt`
([Bulk User Import Schema](https://auth0.com/docs/manage-users/user-migration/bulk-user-import-schema),
Primary, High; the same eleven-algorithm list is independently reported by the third-party
[CerberAuth migration guide](https://www.cerberauth.com/docs/iamigrate/guides/import/auth0), Low,
Medium). Per Auth0's own support documentation, the import hash is stored once and "cannot be updated
later," and on first successful login Auth0 re-hashes to its native bcrypt
([Auth0 Support: Bulk Import Without Hashes](https://support.auth0.com/center/s/article/auth0-bulk-user-import-without-password-hashes),
Primary, Medium; community-sourced re-hash-on-first-login corroborated in
[Auth0 Community](https://community.auth0.com/t/bulk-user-import-customer-hash-does-auth0-change-to-bcrypt/62383),
Low, Low). *Inference:* the managed store therefore offers **import-time** hash compatibility but not
**ongoing** custom verification — sustained "bring your own hash" requires a Custom Database
Connection, not the managed store.

**Okta.** Okta's primary event-time extension mechanism is **Inline Hooks**, which the docs define as
"outbound calls from Okta to your own custom code, triggered at specific points in Okta process
flows," implemented "as a web service with an internet-accessible endpoint" that "you host ... on a
system external to Okta" ([Inline Hooks](https://developer.okta.com/docs/concepts/inline-hooks/),
Primary, High). This is the inverse architecture from Auth0 Actions: rather than Okta running your
code in its sandbox, **Okta calls your infrastructure synchronously** (default 3-second timeout, one
retry, process flow paused until your response) and consumes a JSON `commands` contract; failure
behavior is per-type (e.g. a password-import hook failure stops sign-in). Supported hook types are
token, user import, SAML assertion, registration, **password import**, and telephony (same source;
the enumerated type IDs also appear in the
[Inline Hooks API](https://developer.okta.com/docs/reference/api/inline-hooks), Primary, High). Okta
also exposes **Event Hooks**, which are outbound calls to your endpoint on Okta system events and
must be ACTIVE and VERIFIED before they receive events
([Event Hooks API](https://developer.okta.com/docs/api/openapi/okta-management/management/tags/eventhook),
Primary, High; [Verify an event hook](https://help.okta.com/en-us/content/topics/automation-hooks/verify-event-hooks.htm),
Primary, High), plus **Workflows**, a no-code automation platform whose connector catalog is hosted
in the Okta cloud ([Connectors](https://help.okta.com/wf/en-us/content/topics/workflows/connector-reference/connector-reference.htm),
Primary, High). *Inference:* Okta thus offers both models — "your provider runs in your infra" for
inline/event hooks, and "your logic runs in Okta's cloud" for Workflows flows — with inline hooks
able to extend Workflows.

For credential migration, Okta supports two distinct paths. The **password import inline hook**
verifies a user-supplied password the first time a migrated user signs in: "If the credentials are
verified, the external service responds to Okta with a command to import the password"
([Password Import Inline Hook](https://developer.okta.com/docs/guides/password-import-inline-hook/nodejs/main),
Primary, High); the API docs add that only **one password import inline hook per org** is allowed and
password policies do not apply, and that Okta then "stores the hash of the password ... and can
authenticate the user independently from then on"
([Inline Hooks API](https://developer.okta.com/docs/reference/api/inline-hooks), Primary, High). The
**imported-hashed-password** path (Users API / user creation) accepts a stored hash directly; Okta
"supports the BCRYPT, SHA-512, SHA-256, SHA-1, MD5, and PBKDF2 hash functions for password import,"
with `salt`/`saltOrder` for salted algorithms, and the user must be in `STAGED` status to update a
hash ([Users API](https://developer.okta.com/docs/reference/api/users), Primary, High; see also
[Create user with imported hashed password](https://developer.okta.com/docs/api/openapi/okta-management/management/tags/user/section/create-user-with-imported-hashed-password),
Primary, High). Okta can also act purely as an OIDC **service provider** delegating authentication to
an external IdP ("Okta acts as the SP and delegates the user authentication to the external IdP"),
where "users, client apps, and external IdPs can all be on your intranet"
([OIDC Integrations](https://help.okta.com/en-us/content/topics/integrations/open-id-connect.htm),
Primary, High; [External Identity Providers](https://developer.okta.com/docs/concepts/identity-providers),
Primary, High).

**Cognito.** Cognito's extensibility model is **Lambda triggers** — but with a materially different
ownership boundary than Auth0's sandbox. The docs state plainly that "the code in your Lambda
functions is your own" and that Amazon Cognito "sends event data to your function, waits for the
function to process the data, and in most cases anticipates a response event"
([Customizing user pool workflows with Lambda triggers](https://docs.aws.amazon.com/cognito/latest/developerguide/cognito-user-pools-working-with-lambda-triggers.html),
Primary, High). The functions run **in your AWS account** (with a resource-based policy granting the
user pool invoke permission), invoked **synchronously with a hard 5-second timeout** — so this is
"your code runs in your infra, orchestrated by the vendor," a third variant distinct from both Auth0
(sandbox) and Okta (outbound webhook). The documented trigger set covers pre sign-up, post
confirmation, pre authentication, post authentication, inbound federation, pre token generation,
custom message, custom senders, and the **custom authentication challenge** trio
(`DefineAuthChallenge` / `CreateAuthChallenge` / `VerifyAuthChallengeResponse`) that lets a deployer
build an entirely custom challenge flow, plus the **migrate user** trigger (same source). Custom
challenge is a genuine plug-in point for the *authentication method itself*, not just post-hoc
logic.

Cognito's password-migration story has two mechanisms, and the "which hash formats" answer changed
in 2026. The **user migration Lambda trigger** performs just-in-time migration: at sign-in for a
user not in the pool, Cognito passes the username and password to your function, which
"checks for or authenticates the user with your existing user directory or user database" and
returns profile attributes; setting `finalUserStatus` to `CONFIRMED` lets users "continue to use
their existing passwords"
([Importing users with a user migration Lambda trigger](https://docs.aws.amazon.com/cognito/latest/developerguide/cognito-user-pools-import-using-lambda.html),
Primary, High; [Migrate user Lambda trigger](https://docs.aws.amazon.com/cognito/latest/developerguide/user-pool-lambda-migrate-user.html),
Primary, High). The migration path **requires** `USER_PASSWORD_AUTH` / `ADMIN_USER_PASSWORD_AUTH`
(not SRP) so the plaintext reaches your function, and SRP is discouraged until migration completes.
*Inference:* because your Lambda compares the plaintext against your own store, the **JIT path is
algorithm-agnostic** — the legacy hash format never reaches Cognito; there is no fixed accepted-hash
list for JIT migration. By contrast, the **CSV bulk-import** path historically forced a password
reset; as of the July 2026 release Cognito accepts existing hashes in a `password_hash` CSV column,
with supported algorithms **`BCRYPT` (max cost 12), `SCRYPT`, `ARGON2ID`, `PBKDF2_SHA256`**, all
self-describing, one algorithm per import job, imported as `CONFIRMED` and re-hashed with "an
additional layer of cryptographic protection," then migrated to native SRP after first sign-in
([Importing users from a CSV file](https://docs.aws.amazon.com/cognito/latest/developerguide/cognito-user-pools-using-import-tool.html),
Primary, High; [CreateUserImportJob API](https://docs.aws.amazon.com/cognito-user-identity-pools/latest/APIReference/API_CreateUserImportJob.html),
Primary, High; [AWS What's New, 2026-07-15](https://aws.amazon.com/about-aws/whats-new/2026/07/amazon-cognito-password-hash-import),
Established, High). Cognito stores passwords as "a hash of each user's password with a user-specific
salt" and cannot retrieve them
([Passwords, account recovery, and password policies](https://docs.aws.amazon.com/cognito/latest/developerguide/managing-users-passwords.html),
Primary, High). Cognito also federates to external OIDC/SAML providers
([Using OIDC identity providers](https://docs.aws.amazon.com/cognito/latest/developerguide/cognito-user-pools-oidc-idp.html),
Primary, High).

**Gaps.** (1) The exact accepted-hash bounds for Cognito CSV import are documented per-algorithm but
availability is gated — "Password hash import is not available for all user pools at this time" and
requires "next-generation infrastructure" (same CSV-import source); pools on older infrastructure
show no algorithm option. (2) Auth0's documented managed-store hash is bcrypt only with no
documented switch, so the only in-place "bring your own hash" for the managed store is import-time
`custom_password_hash` (which is then re-hashed). (3) No vendor publishes a guarantee that imported
hashes are never re-hashed; all three converge on native hashing after first successful login.

### Entity / data model

**Auth0.** The core identity entity is the **user**, exposed as a **normalized user profile** whose
fields are standardized across the providers Auth0 calls **connections** — "the relationship between
Auth0 and a source of users, which may include external identity providers (such as Google or
LinkedIn), databases, or passwordless authentication methods"
([Identity Providers](https://auth0.com/docs/authenticate/identity-providers), Primary, High;
[User Profiles](https://auth0.com/docs/manage-users/user-accounts/user-profiles), Primary, High). A
user carries an **`identities[]` array**: "Contains info retrieved from the identity provider with
which the user originally authenticates. Users may also link their profile to multiple identity
providers; those identities will then also appear in this array," with each element carrying
`connection`, `isSocial`, `provider`, `user_id`, and `profileData`
([User Profile Structure](https://auth0.com/docs/manage-users/user-accounts/user-profiles/user-profile-structure),
Primary, High) — this is Auth0's multi-identity linking model. Two namespaced metadata objects hang
off the user: **`user_metadata`** for user-editable preferences that "do[es] not impact what users
can or cannot access" and **`app_metadata`** for access-affecting data (roles, plan, external IDs)
that users cannot edit ([Metadata](https://auth0.com/docs/manage-users/user-accounts/metadata),
Primary, High). Authorization is a **roles + permissions** model: "a role is a collection of
permissions that you can apply to users," and RBAC is additive
([Role-Based Access Control](https://auth0.com/docs/manage-users/access-control/rbac), Primary,
High). For multi-tenancy the canonical discriminator is **Organizations** — "the best method for
implementing multi-tenancy is Auth0 Organizations" — which group B2B customers within a single Auth0
tenant with per-organization branding, connections, members, and roles, each backed by an
`Organization` object in the Management API
([Multi-Tenant Best Practices](https://auth0.com/docs/get-started/auth0-overview/create-tenants/multi-tenant-apps-best-practices),
Primary, High; [Auth0 Organizations](https://auth0.com/docs/manage-users/organizations), Primary,
High; [List user's organizations](https://auth0.com/docs/api/management/v2/users/get-user-organizations),
Primary, High). Legacy alternatives are a separate Auth0 tenant, a connection, an application, or a
marker in `app_metadata` (Multi-Tenant Best Practices, same source).

**Okta.** The tenant is the **org**: "When you sign up for Okta, a private data space is created for
you that's represented as an organization (org) in Okta. As an Okta customer, you own your org and
everything in it: apps, directories, users, groups, policies" ([Okta Data Model](https://developer.okta.com/docs/concepts/okta-data-model/),
Primary, High). The entity set is **Users**, **Groups**, **Apps**, **AppUser** (the per-app
relationship storing profile mappings), **Policies**, and **authorization servers** (same source).
The directory layer is **Universal Directory**, "the underlying data store that enables all of Okta's
services" and "the definitive source of truth for all identities"; each user is "a single user
object" whose profile is built on "a base schema of 31 standard attributes ... following the RFC
System for Cross-domain Identity Management: Core Schema"
([Universal Directory](https://developer.okta.com/docs/concepts/universal-directory), Primary, High).
Okta distinguishes three profile types — the **Okta user profile** (base + custom attributes), the
**Okta group profile**, and the **app user profile** — and group membership is "the effective access
management" unit rather than per-user assignment
([Profile types](https://help.okta.com/en-us/Content/Topics/users-groups-profiles/usgp-about-profiles.htm),
Primary, High; Universal Directory, same source). The multi-tenancy discriminator is therefore the
**org** (one org per customer/tenant), with directories, groups, and policies scoped inside it. *Gap:*
Okta does not expose a first-class "tenant" object below the org for B2B sub-tenancy in the core
data-model docs; that is handled by org separation or by group/profile constructs.

**Cognito.** The primary directory and tenancy unit is the **user pool**, a per-pool user directory
which "can scale to millions of users" and holds standard OIDC attributes plus **up to 50 custom
attributes** named `custom:*` ([Managing users](https://docs.aws.amazon.com/cognito/latest/developerguide/managing-users.html),
Primary, High; [Working with user attributes](https://docs.aws.amazon.com/cognito/latest/developerguide/user-pool-settings-attributes.md),
Primary, High). Users carry a fixed `sub` identifier, an optional `identities` attribute for
federated links (e.g. `providerName`, `providerType`, `primary`), and **groups**; groups support a
`Precedence` value and an optional IAM `RoleArn` for role-based access, and group membership is
emitted in the `cognito:groups` token claim
([Adding groups to a user pool](https://docs.aws.amazon.com/cognito/latest/developerguide/cognito-user-pools-user-groups.html),
Primary, High). Cognito is unusual in that it splits its identity surface into two services:
**user pools** (authentication directory / OIDC issuer) and **identity pools** (a separate
"directory of federated identities that you can exchange for Amazon credentials," supporting social,
SAML, OIDC, user-pool, and developer-authenticated identities)
([Identity pools](https://docs.aws.amazon.com/cognito/latest/developerguide/cognito-identity.html),
Primary, High). Multi-tenancy is documented as an **architectural pattern, not a first-class object**:
AWS offers three best-practice models — **per-tenant user pools** ("maximum isolation"), **per-tenant
groups** (RBAC sharing a pool), and **per-tenant custom attributes** (`custom:tenantID` for
"surface-level" tenancy) — each with explicit trade-offs
([User-pool multi-tenancy](https://docs.aws.amazon.com/cognito/latest/developerguide/bp_user-pool-based-multi-tenancy.html),
Primary, High; [Group multi-tenancy](https://docs.aws.amazon.com/cognito/latest/developerguide/group-based-multi-tenancy.html),
Primary, High; [Custom-attribute multi-tenancy](https://docs.aws.amazon.com/cognito/latest/developerguide/custom-attribute-based-multi-tenancy.html),
Primary, High). *Inference:* because Cognito has no tenant object, a deployer's "tenant discriminator"
is a chosen convention (pool boundary, group, or custom attribute) rather than a platform-enforced
scoping key.

**Cross-system entity contrast (synthesis).** Auth0 and Okta both model an explicit platform tenant
(Auth0 tenant/Organization, Okta org) and a rich user profile with per-provider identity linkage and
namespaced metadata; Auth0 layers B2B sub-tenancy via Organizations and Okta keeps tenancy at the org
level. Cognito is the least "entity-rich": it exposes a user directory (user pool), flat groups, and
custom attributes, treats multi-tenancy as a pattern, and pushes AWS-credential identity into a
separate identity-pool service. None of the three exposes the actual persistence schema or lets a
deployer own the credential store the way the self-hosted systems do.

### Sources

| # | Source | Tier | Confidence | Accessed |
| - | --- | --- | --- | --- |
| 1 | [Auth0 Actions Overview](https://auth0.com/docs/customize/actions/actions-overview) | Primary | High | 2026-10-09 |
| 2 | [Auth0 Hooks (Rules/Hooks EOL)](https://auth0.com/docs/customize/hooks) | Primary | High | 2026-10-09 |
| 3 | [Auth0 Extensions](https://auth0.com/docs/customize/extensions.md) | Primary | High | 2026-10-09 |
| 4 | [Auth0 Custom Database Connections](https://auth0.com/docs/authenticate/database-connections/custom-db) | Primary | High | 2026-10-09 |
| 5 | [Auth0 Database Connections (bcrypt)](https://auth0.com/docs/authenticate/database-connections.md) | Primary | High | 2026-10-09 |
| 6 | [Auth0 Bulk User Import Schema (`custom_password_hash`)](https://auth0.com/docs/manage-users/user-migration/bulk-user-import-schema) | Primary | High | 2026-10-09 |
| 7 | [Auth0 Support: Bulk Import Without Hashes](https://support.auth0.com/center/s/article/auth0-bulk-user-import-without-password-hashes) | Primary | Medium | 2026-10-09 |
| 8 | [Auth0 Community: hash re-hash on first login](https://community.auth0.com/t/bulk-user-import-customer-hash-does-auth0-change-to-bcrypt/62383) | Low | Low | 2026-10-09 |
| 9 | [CerberAuth: Import users into Auth0](https://www.cerberauth.com/docs/iamigrate/guides/import/auth0) | Low | Medium | 2026-10-09 |
| 10 | [Auth0 User Profile Structure (`identities`)](https://auth0.com/docs/manage-users/user-accounts/user-profiles/user-profile-structure) | Primary | High | 2026-10-09 |
| 11 | [Auth0 Metadata](https://auth0.com/docs/manage-users/user-accounts/metadata) | Primary | High | 2026-10-09 |
| 12 | [Auth0 Identity Providers (connections)](https://auth0.com/docs/authenticate/identity-providers) | Primary | High | 2026-10-09 |
| 13 | [Auth0 RBAC](https://auth0.com/docs/manage-users/access-control/rbac) | Primary | High | 2026-10-09 |
| 14 | [Auth0 Multi-Tenant Best Practices](https://auth0.com/docs/get-started/auth0-overview/create-tenants/multi-tenant-apps-best-practices) | Primary | High | 2026-10-09 |
| 15 | [Auth0 Organizations](https://auth0.com/docs/manage-users/organizations) | Primary | High | 2026-10-09 |
| 16 | [Auth0 SAML: Okta as IdP (federation)](https://auth0.com/docs/authenticate/protocols/saml/saml-sso-integrations/configure-auth0-saml-service-provider/configure-okta-as-saml-identity-provider) | Primary | High | 2026-10-09 |
| 17 | [Okta Inline Hooks concept](https://developer.okta.com/docs/concepts/inline-hooks/) | Primary | High | 2026-10-09 |
| 18 | [Okta Inline Hooks API (password import specifics)](https://developer.okta.com/docs/reference/api/inline-hooks) | Primary | High | 2026-10-09 |
| 19 | [Okta Password Import Inline Hook guide](https://developer.okta.com/docs/guides/password-import-inline-hook/nodejs/main) | Primary | High | 2026-10-09 |
| 20 | [Okta Event Hooks API](https://developer.okta.com/docs/api/openapi/okta-management/management/tags/eventhook) | Primary | High | 2026-10-09 |
| 21 | [Okta Verify an event hook](https://help.okta.com/en-us/content/topics/automation-hooks/verify-event-hooks.htm) | Primary | High | 2026-10-09 |
| 22 | [Okta Workflows Connectors](https://help.okta.com/wf/en-us/content/topics/workflows/connector-reference/connector-reference.htm) | Primary | High | 2026-10-09 |
| 23 | [Okta Users API (hash algorithms, STAGED)](https://developer.okta.com/docs/reference/api/users) | Primary | High | 2026-10-09 |
| 24 | [Okta Create user with imported hashed password](https://developer.okta.com/docs/api/openapi/okta-management/management/tags/user/section/create-user-with-imported-hashed-password) | Primary | High | 2026-10-09 |
| 25 | [Okta OIDC Integrations (Okta as SP)](https://help.okta.com/en-us/content/topics/integrations/open-id-connect.htm) | Primary | High | 2026-10-09 |
| 26 | [Okta External Identity Providers](https://developer.okta.com/docs/concepts/identity-providers) | Primary | High | 2026-10-09 |
| 27 | [Okta Data Model](https://developer.okta.com/docs/concepts/okta-data-model/) | Primary | High | 2026-10-09 |
| 28 | [Okta Universal Directory](https://developer.okta.com/docs/concepts/universal-directory) | Primary | High | 2026-10-09 |
| 29 | [Okta Profile types](https://help.okta.com/en-us/Content/Topics/users-groups-profiles/usgp-about-profiles.htm) | Primary | High | 2026-10-09 |
| 30 | [Cognito Lambda triggers overview](https://docs.aws.amazon.com/cognito/latest/developerguide/cognito-user-pools-working-with-lambda-triggers.html) | Primary | High | 2026-10-09 |
| 31 | [Cognito Migrate user Lambda trigger](https://docs.aws.amazon.com/cognito/latest/developerguide/user-pool-lambda-migrate-user.html) | Primary | High | 2026-10-09 |
| 32 | [Cognito Importing users with a user migration Lambda trigger](https://docs.aws.amazon.com/cognito/latest/developerguide/cognito-user-pools-import-using-lambda.html) | Primary | High | 2026-10-09 |
| 33 | [Cognito CSV import + supported hashes](https://docs.aws.amazon.com/cognito/latest/developerguide/cognito-user-pools-using-import-tool.html) | Primary | High | 2026-10-09 |
| 34 | [Cognito CreateUserImportJob API](https://docs.aws.amazon.com/cognito-user-identity-pools/latest/APIReference/API_CreateUserImportJob.html) | Primary | High | 2026-10-09 |
| 35 | [AWS What's New: Cognito password hash import (2026-07-15)](https://aws.amazon.com/about-aws/whats-new/2026/07/amazon-cognito-password-hash-import) | Established | High | 2026-10-09 |
| 36 | [Cognito user groups](https://docs.aws.amazon.com/cognito/latest/developerguide/cognito-user-pools-user-groups.html) | Primary | High | 2026-10-09 |
| 37 | [Cognito user-pool multi-tenancy](https://docs.aws.amazon.com/cognito/latest/developerguide/bp_user-pool-based-multi-tenancy.html) | Primary | High | 2026-10-09 |
| 38 | [Cognito group multi-tenancy](https://docs.aws.amazon.com/cognito/latest/developerguide/group-based-multi-tenancy.html) | Primary | High | 2026-10-09 |
| 39 | [Cognito custom-attribute multi-tenancy](https://docs.aws.amazon.com/cognito/latest/developerguide/custom-attribute-based-multi-tenancy.html) | Primary | High | 2026-10-09 |
| 40 | [Cognito user attributes](https://docs.aws.amazon.com/cognito/latest/developerguide/user-pool-settings-attributes.md) | Primary | High | 2026-10-09 |
| 41 | [Cognito identity pools](https://docs.aws.amazon.com/cognito/latest/developerguide/cognito-identity.html) | Primary | High | 2026-10-09 |
| 42 | [Cognito OIDC identity providers](https://docs.aws.amazon.com/cognito/latest/developerguide/cognito-user-pools-oidc-idp.html) | Primary | High | 2026-10-09 |
| 43 | [Cognito passwords and hashing](https://docs.aws.amazon.com/cognito/latest/developerguide/managing-users-passwords.html) | Primary | High | 2026-10-09 |
