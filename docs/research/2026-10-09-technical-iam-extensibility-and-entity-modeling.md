# Research Report — Provider extensibility & entity modeling across IAM systems

- **Date:** 2026-10-09
- **Type:** technical (architecture comparison / durable project reference)
- **Systems in scope:** Keycloak, Ory (Kratos + Keto; Hydra where relevant), Zitadel, Fosite, and
  the managed SaaS players (Auth0, Okta, Cognito) where the extension model is only web-sourced.
- **Goals — two axes per system:**
  1. **Extensibility / plug-and-play** — how a third party or deployer adds or replaces a provider
     (SPI / registry / plugin / hook / action), how it is discovered and configured, and how existing
     data stays usable after a swap.
  2. **Entity / data model** — the persisted entities (identity/user, credentials, identifiers,
     groups/memberships, attributes/metadata), their tenancy discriminator, and their
     schema-migration style.
- **Why now:** design 011 (credentials + identifiers + hasher seam) raised the plug-and-play question
  directly ("have you checked keycloak plug and play ideology?"). This report is the durable, cited
  reference later Asmita designs point at, instead of re-deriving it per task.
- **Assumptions:** primary sources are the local clones under `.refs/` (pins below) plus official
  docs via web; the SaaS players have no clone, so they are web-only and carry lower confidence.

## Methodology note

Codebase-first. Each server system was analysed directly from its local clone with `file:line`
evidence; official docs were used to confirm intent or fill gaps. Per-axis notes (full evidence)
live in `2026-10-09-technical-iam-extensibility-and-entity-modeling/`. Fosite is a *library* analysed
as a composition-model reference, not a product. This report is **read-only background** — it feeds
designs; it does not itself approve anything.

## Source pins

- `upstream=keycloak@3c612ce66a38840ca6707bf31f101fae58946f42`
- `upstream=kratos@b86338da04a040247a07f46100a86dcfb3875909`
- `upstream=keto@f50b4892b31d01d736720c7ec358db9a1bd3e724`
- `upstream=zitadel@8a54a2a0c611b244a282bab70060e6e9bc7cfce3`
- `upstream=fosite@a5f0b09bf31c17297b25637bb3fec2ff7a55b159`
- Hydra: **not cloned** — web-sourced (`ory.sh/docs`), marked accordingly.
- Managed SaaS (Auth0/Okta/Cognito): official docs, accessed 2026-10-09.

---

## System: Keycloak

### Extensibility / plug-and-play

Keycloak's entire extension model is one small SPI framework. A provider is an interface deriving
from `Provider`, paired with a `ProviderFactory` whose string `ID` (the algorithm/provider name) is
its registry key; the pairing is declared by an `Spi` descriptor. For password hashing this is
`PasswordHashProvider` (`server-spi/src/main/java/org/keycloak/credential/hash/PasswordHashProvider.java:28`
— `verify`, `encodedCredential`, `policyCheck`) + `PasswordHashProviderFactory`, declared by
`PasswordHashSpi` whose name is `password-hashing`
(`server-spi-private/.../credential/hash/PasswordHashSpi.java:29`). Factories are discovered through
`META-INF/services/org.keycloak.credential.hash.PasswordHashProviderFactory`, so **adding a provider
is a new class + a services-file entry — no edit to core**. A deployer drops custom provider JARs
into the `providers/` directory; the server composes them at startup (server config via `--spi-*`
keys). This is structurally the same as Asmita's `spi.PasswordHasher` interface + named registry +
explicit registration at the composition root.

Keycloak ships several hashers out of the box: `argon2`, `pbkdf2-sha256`, `pbkdf2-sha512`, and the
legacy `pbkdf2` (PBKDF2-HMAC-SHA1, explicitly warned against at factory init —
`server-spi-private/.../Pbkdf2PasswordHashProvider.java:49`). The *default provider* is whichever
factory's default the SPI resolves (argon2 in current Keycloak). Algorithm and iterations are then
selected **per realm** via the realm password policy: `PasswordPolicy` carries `hashAlgorithm` and
`hashIterations` (`server-spi/.../models/PasswordPolicy.java:38,40`, getters at `:85-94`), and
encoding picks the provider by that policy value:
`session.getProvider(PasswordHashProvider.class, policy.getHashAlgorithm())`
(`services/.../credential/PasswordCredentialProvider.java:176,290`; falls back to the default
provider at `:292`).

The key correctness property — and the one Asmita copies — is that **verification demuxes by the
algorithm stored on the credential itself**, not by current config:
`session.getProvider(PasswordHashProvider.class, algorithm)` where `algorithm` is read from the
credential's stored JSON (`PasswordCredentialModel.createFromValues(algorithm, salt, hashIterations,
additionalParameters, encodedPassword)`), see `PasswordCredentialProvider.java:234`. A per-realm
policy change therefore never orphans existing hashes; keys rotate forward on next login. Other SPIs
(Authenticator, UserStorageProvider, EventListener, ProtocolMapper, …) follow the identical
interface + factory + services-file + per-realm-config pattern, which is what makes the seam
credible as a general architecture rather than a one-off.

### Entity / data model

Keycloak persists its entities in JPA-mapped relational tables (`model/jpa`) created by forward-only
Liquibase changelogs. The core identity tables are `USER_ENTITY`, `CREDENTIAL`, `USER_ATTRIBUTE`,
`USER_ENTITY`, plus group tables. Since the 8.0.0 rewrite, credentials are no longer denormalized
columns but a row in `CREDENTIAL` whose `credentialData`/`secretData` are JSON blobs
(`PasswordCredentialModel.createFromValues(algorithm, salt, hashIterations, …)`,
`server-spi/.../credential/PasswordCredentialModel.java:31-36`; `PasswordCredentialData` carries
`hashIterations` + `algorithm` + `algorithmData`). This is the closest mainstream analogue to
Asmita's PHC-string-in-one-column: the algorithm and its params travel *with the credential row*.

Realms are the tenancy discriminator; tables carry a realm/realm-id foreign key, not a generic
`tenant_id`, and there is no RLS or schema-per-tenant in the design — isolation is enforced by realm
scoping in queries. Migrations are forward-only Liquibase changelogs under the model module; the
notable 8.0.0 change was an add→backfill→drop-data-migration of the credential JSON (cited in
`schema-evolution.md` in the 2026-10-08 research set).

## System: Ory (Kratos / Keto / Hydra)

### Extensibility / plug-and-play

Kratos is built around a **registry + registry-registered components**, not a server SPI. Cohesive
components (identity, credentials, hasher, courier, persister, eventing) are constructed and wired
through `driver/registry*.go`; an operator swaps an implementation primarily through configuration
plus the composition root, not by dropping a JAR. The hasher is selected by config
(`hashers`), and — the important detail for design 011 — verification demuxes by the **stored hash
format / PHC prefix**, not by the currently-configured algorithm: a config change never orphans
existing password hashes. This is the same property Asmita's `LookupHasher(name-from-hash)` gives.
Kratos's own known wart is the bcrypt-vs-argon2 default ambiguity between its JSON schema default
and its Go default (see research `2026-10-08-technical-credentials-identifiers.md` E1), which
Asmita avoided by fixing argon2id at D007/D008.

Keto: no provider registry — config + a persister interface (SQL/memory) plus the relation-tuple
namespace config. Extension is deployment-level config, not runtime plugins.

Hydra (web-sourced only): built on Fosite; extension is via the OAuth2 storage interfaces + token
hooks configured in the service config. No plugin registry.

### Entity / data model

Kratos models identity with a core `identities` row plus a *credentials* sub-model: identifiers
(email/phone/username) are rows in `identity_credential_identifiers`, credentials
(password/webauthn/totp/oidc/…) in `identity_credentials` with their config as JSON, joined through
`identity_credential_types`. This is the key conceptual comparison for Asmita: Kratos treats
"identifier" as a *kind of credential*, whereas Asmita/Keycloak/G3 treat identifiers as a distinct
typed table. Attributes are JSON-Schema `traits` plus `metadata_public`/`metadata_public`-style
metadata blobs, not columns. Multitenancy is organization/project-scoped (org id on the identity,
region concept) rather than a `tenant_id` on every table; RLS is not used (Kratos relies on
deployment isolation). Keto models relation tuples (subject/relation/object + namespace) — an
authorization log, not an identity store, with no tenant `tenant_id` column (namespace/network
scoped). Migrations are versioned SQL files applied in order (kratos + keto), with the Ory
"forward, idempotent, one-direction" convention.

## System: Zitadel

### Extensibility / plug-and-play

Zitadel is event-sourced: a write appends events, and read models are projections. Its extension
surface is deliberately **compile-time Go interfaces, not a runtime plugin registry** — a deployer
extends by writing Go code into the project, not by dropping a provider in a directory. The two
places end-users can inject behavior are: (1) **Actions** (JavaScript, executed inline at defined
trigger points), and (2) a webhook escape hatch. Notification channels (SMS/email) are composed Go
`Chain`s, not a runtime registry; new channels require code.

For password hashing, Zitadel uses `passwap` (`Swapper`) with prefix-demuxed verifiers for
argon2/bcrypt/scrypt/pbkdf2/sha2 plus legacy formats (MD5/phpass/drupal7). Hashing cost/iterations
is **operator-level config**, not tenant policy (mirroring Asmita's §8 Q8 choice), and there is
**auto rehash-on-login recorded as an event** when the stored hash is below current cost. Complexity
(min length/classes) is the per-org policy. Notably, Zitadel's credential hashes live only in event
payloads (AES-encrypted or encoded-hash) with only password-set *markers* in projections — a very
different storage shape from Asmita's single `phc_hash` column.

AXIS-1 takeaway: Zitadel shows two genuinely different extension philosophies — v1 inline JS
"Actions" (user code in-process) being superseded by v2 "Executions" delivered as signed
webhooks/endpoints (queued inside the write transaction). The latter is a provider-swap at the
network boundary rather than in-process, and is the closest thing Zitadel has to plug-and-play.

AXIS 2 — Entity / data model:
- Event-sourced: credentials live in event payloads (encrypted), not in a verifiable column; login
  names are a projection (`projections.login_names`) with uniqueness, users are `projections.users`.
- Tenancy: `instance_id` everywhere (events + projections PKs); organizations as the resource-owner
  scope. No Postgres RLS found.
- Migration style: numbered setup steps tracked by `system.migration.*` events; projections are
  idempotently created and backfilled from events (handler-as-migration).

## System: Fosite

Fosite is a **library**, not a server — its "plug-and-play" is interface-based composition, not a
provider registry. The whole surface is one `OAuth2Provider` interface (`oauth2.go:42-201`) and a
composition root (`compose.Compose`, `compose/compose.go:39-59`) that type-asserts factory output
into typed handler lists. Extension = Go interfaces + factories + ordered handler lists deduped by
`reflect.TypeOf`; an embedder swaps token strategy (opaque HMAC vs JWT), grants, and storage by
choosing what to pass at compile time. There is no registry, no `META-INF/services`, no config-file
plugin discovery. **Fosite defines no schema and no identity entity** — persistence and users are the
embedder's (Kratos's) job; Fosite reasons only about protocol verbs (`Request`/`AccessRequest`/
`AuthorizeRequest`, `Session`) and requires an embedder-supplied storage interface. Config is a
getter interface (`Configurator`) whose fields mix plain tunables with interface-swap seams.

Relevance to Asmita: the plug-and-play "seam = narrow interface + composition root + default"
pattern matches Asmita's own SPI rule (STRUCTURE §2.5), and Fosite is the proof that a pure-library
seam needs no registry at all. It also warns that signature-format changes with token strategy (the
embedder's storage index key must match), and that Fosite has no transactional/outbox hooks — such
concerns must be layered into the embedder's storage (which is exactly where Asmita's outbox rule
lives).

### Source pins
- `upstream=fosite@a5f0b09bf31c17297b25637bb3fec2ff7a55b159`

## System: Managed SaaS (Auth0 / Okta / Cognito)

_(Web-only, accessed 2026-10-09; see `saas.md` for the full cited version.)_

All three are closed control planes: extension happens *inside the vendor*. Auth0 runs your code in
its sandbox (Node.js **Actions** on ~7 triggers; the legacy Custom DB Connection login script is the
only "bring your own hasher" path, plus import-time `custom_password_hash` re-hashed to bcrypt on
first login). Okta calls your infra via synchronous **Inline Hooks** (token/password-import/SAML/
registration/telephony) and async Event Hooks, with imported-hash API accepting
BCRYPT/SHA-512/256/1/MD5/PBKDF2. Cognito runs your code in your AWS account via **Lambda triggers**
(including a full custom-auth-challenge trio and a migrate-user trigger; hard 5 s sync timeout);
JIT migration is algorithm-agnostic because your Lambda verifies plaintext, while CSV import accepts
only BCRYPT/SCRYPT/ARGON2ID/PBKDF2_SHA256 (one per job).

Entity models: **Auth0** = user + `identities[]` + `user_metadata`/`app_metadata` + roles/permissions,
tenancy via Organizations; **Okta** = org tenant, 31-attribute Universal Directory profiles,
AppUser, groups; **Cognito** = user pool + `custom:*` attributes + groups, tenancy only as a pattern.

**Why it matters to Asmita:** the SaaS trio proves the value of a first-class extension seam (hooks/
triggers), but none lets a deployer own the store or swap the hasher of the vendor store — exactly
the Keycloak-style in-process provider swap Asmita is building and that SaaS cannot offer.

## Cross-system comparison

| Axis | Keycloak | Ory (Kratos/Keto) | Zitadel | Fosite | SaaS (Auth0/Okta/Cognito) |
| --- | --- | --- | --- | --- | --- |
| Extension mechanism | Spi + Provider + Factory, META-INF/services; custom JARs | config-driven registry + plugin components | event-sourcing + JS Actions / webhook Executions; Go interfaces | Go interfaces + composition (`compose.Compose`) | your code in their cloud / their call to yours (Actions / hooks / Lambdas) |
| Provider swap without core change? | Yes (drop-in JAR) | Yes (config/registry wiring) | Partially (actions/webhooks; providers are compile-time) | Yes (interfaces at composition root) | No (closed store) |
| Hasher algorithm selection | per-realm policy (`hashAlgorithm`/`hashIterations`) | per-deployment config (hasher section) | operator config (passwap), not per-tenant | strategy swap at compose time | vendor-owned; BYO-hash only via custom store/import |
| Verify demux after swap | stored `algorithm` on credential | stored hash format/PHC | hash prefix demux (`passwap`) + rehash-on-login event | token strategy determines signature format | re-hash on first login (import) |
- **Multi-KDF ship** | Keycloak: argon2 + pbkdf2-sha256/-512 + legacy | argon2 + bcrypt + many verifiers | argon2/bcrypt/scrypt/pbkdf2/sha2 + legacy (passwap) | n/a (strategy) | Auth0 11 algos import; Cognito 4 |
| Identity entity | `USER_ENTITY` + `CREDENTIAL` JSON | `identities` + `identity_credentials` JSON | event-backed, projections | none (embedder's) | user + identities[]; org/pool |
| Identifier modeling | attributes + credentialData (email as user field) | identifiers ARE credentials (`identity_credential_identifiers`) | login_names projection | none | attrs / identities[] |
| Tenancy | realm | org/network (oss: project) | instance_id + org | embedder's | org / org / user pool |
| RLS | no | no | no | n/a | n/a (SaaS) |
| Migration style | forward-only Liquibase | forward-only SQL migrations | event-backed idempotent steps | none (embedder's) | managed |

## Key findings

1. **The seam shape Asmita chose is the mainstream one.** Keycloak's `password-hashing` SPI and our
   `spi.PasswordHasher` are structurally the same (interface + named registry + shipped defaults +
  provider swap without core change); Zitadel reaches the same goal with passwap prefixes and Fosite
  with plain Go interfaces. The registry approach is the strongest fit when a *user-visible* seam
  must be swappable at deploy time.
- **Per-row algorithm demux is the invariant that makes swapping safe.** Every system that swaps
  hashers stores the algorithm/params *with the credential* (Keycloak credentialData; PHC in
  Kratos/Kratos-scrypt/Asmita; Zitadel passwap prefix). Asmita's PHC-per-row is the same mechanism.
- **Per-tenant algorithm selection is the one place Keycloak goes further** than Asmita's M1.4 scope:
  Keycloak's `hashAlgorithm`/`hashIterations` are realm policy. Asmita deliberately keeps this
  operator-level for now (§8 Q8) with a clean M2 extension path (extend the policy JSON; verify demux
  is unaffected).
- **"Events-first" (Zitadel) is a fundamentally different axis** for where credentials live: only in
  encrypted event payloads, projections keep markers. Asmita's simple credential row + hash-on-row is
  the kratos/keycloak shape, not Zitadel's; adopting event-sourcing for credentials is an M-future
  architectural decision, not an M1.4 one.
- **SaaS extension is a different species.** Auth0/Okta/Cognito prove the operator wants a first-class
  extension seam, but they intentionally deny data-store ownership; Asmita's in-process provider
  swap is a capability these products cannot offer. This validates D008's seam-for-extension posture.
- **Nobody in scope combines per-tenant RLS isolation with a provider seam.** Keycloak/Zitadel/Ory
  each pick one axis; Asmita's bet (RLS + contract interfaces + SPI seam) is not contradicted by any
  of them, but it is a combination the reference systems do not demonstrate end-to-end.
- **Two upgrade patterns recur and are worth copying as M2 work:** (a) verify-demux-by-stored-
  algorithm (we already have it), and (2) rehash-on-login when a stored credential is below the
  current policy/cost (Keycloak `policyCheck`; Zitadel auto-rehash event; Kratos, Auth0, Okta,
  Cognito all re-hash on first login) — deferred in 011 §1, and every peer system has it.

## Adopt / adapt / reject for Asmita

**Adopt now / confirmed by the reference set (already in 011 or trivially aligned):**
- Interface + named registry + shipped defaults seam for the Hasher — matches Keycloak's SPI and is
  the most-cited proof of a user-visible seam. **Evidence:** design 011 §3.3; `keycloak.md`.
- Verify by demuxing the algorithm/params embedded in the stored value (PHC prefix) so a default
  swap never orphans rows — every system that swaps hashers does exactly this.
- Multiple shipped KDFs with a documented default (Keycloak ships 4; Zitadel ships ~8 via passwap) —
  confirms 011 §8 Q2 = ship three.
- Operator/wiring-level algorithm + params (env-config) with the tenant-policy knob explicitly
  deferred — matches Zitadel exactly, and matches kratos (process-level default), while leaving the
  Keycloak per-realm path open as a documented M2 extension (011 §8 Q8).

**Adapt (worth designing in later, not now):**
- **Rehash-on-login / strength upgrade.** Every system that ships a hasher seam also upgrades weak
  stored hashes on successful login (Keycloak `policyCheck`; Zitadel records it as an event). This
  belongs with M2 (login) and should be written into the M2 design as soon as login exists.
- **Per-tenant hashing policy knob** — mirror Keycloak by adding `hash_algorithm`/`hash_iterations`
  to the `password_policy` JSON when a tenant actually needs to differ; no schema change, only Parse
  + a policy-plumb through `SetSecret`.
- **Provider discovery ergonomics:** Keycloak's `META-INF/services` drop-in and Zitadel's webhook
  escape hatch both reduce the "how does a third party ship a provider" friction. For Asmita at M1.4
  the `plugins/hasher` demo (Q7) is the right-sized proof; a broader plugin-loading story is not yet
  warranted.

### Reject / do not adopt

- **Postgres RLS-free tenant isolation** (Keycloak/Zitadel/Keto all rely on application-level
  filtering; Asmita's rule 4 mandates RLS FORCE/NOBYPASSRLS) — Asmita is deliberately stricter.
- **Event-sourced credentials** (Zitadel stores only in the event stream) — heavier than M1.4 needs,
  and our approved D008 model is a rotated hash row.
- **SaaS-style sandbox/webhook extension** — no data-store ownership; contradicts Asmita's seam
  intent (in-process provider swap) and the tenant-owned contract.
- **Fosite's "embedder assembles everything" model** is a library-composition pattern, not a service
  plugin model — useful as a composition-root precedent, not as the Asmita module boundary.

## Source pins

- `upstream=keycloak@3c612ce66a38840ca6707bf31f101fae58946f42`
- `upstream=kratos@b86338da04a040247a07f46100a86dcfb3875909`
- `upstream=keto@f50b4892b31d01d736720c7ec358db9a1bd3e724`
- `upstream=zitadel@8a54a2a0c611b244a282bab70060e6e9bc7cfce3`
- `upstream=fosite@a5f0b09bf31c17297b25637bb3fec2ff7a55b159`
- SaaS: Auth0/Okta/Cognito official docs, accessed 2026-10-09 (URLs in `.../saas.md`).

## Per-axis notes

- `2026-10-09-technical-iam-extensibility-and-entity-modeling/keycloak.md`
- `.../ory.md` · `.../zitadel.md` · `.../fosite.md` · `.../saas.md`
- Prior: `2026-10-09-keycloak-plug-and-play-hashing.md`, `2026-10-08-technical-ory-keycloak-identity-modeling.md`,
  `2026-10-08-technical-credentials-identifiers.md`.

## Gaps & uncertainties

- Hydra and the SaaS players are web-sourced only (no clone); their internal storage DDL was not
  inspected.
- Keycloak's exact shipped default has ported/extra providers beyond the four verified; this report
  covers the shipped SPI set relevant to hashing.
- Zitadel is mid-transition to a relational "system of record" (the `relational_tables` projection);
  its entity story is a moving target and should be re-checked before being relied on for a design.
