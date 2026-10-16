---
topic: "OIDC OpenID Provider (OP) core for Asmita — multi-tenant issuer model, `zitadel/oidc` wiring, key/JWKS management, token format & introspection, client registration, and the conformance target"
type: "technical"
goals: "Settle the open implementation axes for M2.1 (OIDC OP core) that D007 did not decide: (1) issuer-per-tenant vs single issuer; (2) how `zitadel/oidc` is wired as an OP and where the custom login seam sits; (3) signing-key storage/rotation; (4) opaque-reference access tokens + RFC 7662 introspection vs JWT; (5) client registration and client-secret storage; (6) the OIDF conformance profile target and how to run it in CI."
date: "2026-10-14"
constraints: "Go 1.26 modular monolith; single binary; Postgres 16 schema-per-module with FORCE RLS + NOBYPASSRLS tenant_app role and system_batch; pooled tenants (tenant_id + region); small-libs policy (stdlib-first, no framework-scale deps); library already chosen = `zitadel/oidc` (D007 §8 Q2); opaque-access-token + introspection default and JWKS rotation policy already chosen (D007 §8 Q8); deny-closed; authN module name `authn`."
methodology: "Coordinator-led targeted web research (deep-research skill, standard depth; no parallel fan-out) plus primary-code reads of the pinned upstream clones (`.refs/zitadel@8a54a2a`). Citations inline. Confidence: High / Medium / Low. Source tiers: Primary / Established / Low. Flat report only (no per-axis notes dir)."
---

# Research Report — OIDC OP Core for Asmita

> **Type:** technical | **Date:** 2026-10-14 | **Constraints:** Go modular monolith, Postgres 16 + RLS, pooled multi-tenant, small-libs, `zitadel/oidc` chosen
>
> **Goals:**
> - Decide the **multi-tenant issuer model** (issuer-per-tenant vs. shared issuer) and how the OP resolves a tenant per request.
> - Map the **`zitadel/oidc` OP surface** (`op.Provider`, `op.Storage`, config, options) and the **custom-login seam** this feeds into M2.5.
> - Decide **signing-key storage + rotation** mechanics that satisfy D007 §8 Q8.
> - Confirm **opaque-reference access token + RFC 7662 introspection** is directly implementable (D007 default) and how JWT opt-in works.
> - Decide **client registration** (manual vs. RFC 7591) and **client-secret storage**.
> - Fix the **OIDF conformance profile target** and how to run the suite against Asmita in CI.
>
> **Drives:** MILESTONES.md task **M2.1** ("OIDC OP core: authorize/token/userinfo, authorization code + PKCE, refresh; conformance target (OIDC)") — the *Depends* gate for M2.2–M2.8; design doc `docs/designs/M2-authentication/016-oidc-op-core.md`.

---

## Why We're Researching This

### Problem Statement

MILESTONES.md task **M2.1** requires Asmita to *be* an OIDC OpenID Provider: serve authorization,
token, and userinfo endpoints over Authorization Code + PKCE, issue refresh tokens, and pass an
OpenID conformance target — the *Done when* is "**OIDC login round-trip against a test client; token
defaults secure (aud/iss/exp, no HS\* blindly)**". Today **no authentication module exists**: the
`directory` module owns users/credentials but, by design, **does not authenticate anyone** (D007;
`modules/directory/README.md`), and there is no HTTP surface for OIDC. The architecture root D007 has
already fixed the *library* (`zitadel/oidc`, §8 Q2), the *token default* (opaque reference + RFC 7662
introspection, JWT opt-in), the *JWKS rotation policy* (keep old key for max access-token lifetime,
plus a forced/immediate type, §8 Q8), and *deny-closed* behavior — but it explicitly left the
**implementation axes** open. The concrete unknowns this research must settle are: (1) how a
**pooled multi-tenant** OP avoids the well-documented **shared-issuer/shared-signing-key** security
hole (issuer-per-tenant vs. single issuer); (2) exactly **how `zitadel/oidc` is wired** — its
`op.Storage` interface, config, options, and the seam where the OP hands off to our own login UI;
(3) how signing keys are **stored and rotated** under RLS; (4) how opaque tokens + introspection are
implemented from `op.Storage`; (5) how **clients** (and their secrets) are registered and stored; and
(6) what the **conformance target** actually is and how to run it reproducibly.

### Value

M2.1 is the **first task of Part 3 (Authentication)** and the *Depends* predecessor of every other
authN task (M2.2 sessions/tokens, M2.3 passkeys, M2.4 MFA, M2.5 flows, M2.6 SAML, M2.7 audit, M2.8
token security). It is the OIDC **protocol core** that makes Asmita a credible identity provider at
all; without it there is no login round-trip, no token issuance, and no interop surface for the
M4 SCIM/apps or the M5 console. Answering the unknowns lets M2.1 ship a **standards-conformant OP
whose default token posture is safe** (opaque reference, no HS\* symmetric signing, correct
`aud`/`iss`/`exp`), on a **tenant-isolation model that cannot be abused into cross-tenant token
forgery**, and feeds the Part 3 proof gate ("OIDC login round-trip with passkey + MFA by tenant
policy") and the M2.1 *Done when*.

### Criticality & Priority

**Critical, on the path, and central.** Blast radius if wrong is near-maximal: the OP is the
component attackers target, and the single most consequential decision here — the issuer/signing-key
model — either **prevents** or **introduces** a confused-deputy/privilege-escalation class of
cross-tenant attack (an RP that trusts tenant A's issuer accepting a token forged for tenant B).
Because Asmita is *pooled* (one deployment, many tenants, RLS), this is not theoretical: the pooled
model is precisely the "single OIDC server instance" that the vendor guidance says must **still**
separate issuers and keys. Priority relative to siblings: M2.1 is first in Part 3, *Depends* on M1
(`[x]`), and its *Done when* is the Part 3 entry condition; M2.2–M2.8 all *Depends* on it. It is
**product/domain** work (a user-visible capability), not infra/DX, and therefore **in the initial
scope**. The design it produces (`016-oidc-op-core.md`) is also the "small-libs ADR for the OIDC
library" named as the Part 3 human-review gate in MILESTONES.md.

---

## Finding 1 — The multi-tenant issuer model is the governing decision (issuer-per-tenant)

The OpenID Connect Core 1.0 defines the issuer (`iss`) as "a case-sensitive URL using the `https`
scheme that contains scheme, host, and optionally, port number and **path components** and no query
or fragment components" ([OpenID Connect Core 1.0 §2](https://openid.net/specs/openid-connect-core-1_0.html)
(accessed 2026-10-14, confidence: High, tier: Primary)). That "optionally path components" clause is
the hinge: it means a **single host can host multiple distinct issuers** by giving each tenant a
distinct issuer URL (subdomain *or* path), which is exactly what pooled multi-tenant deployments
need.

The multi-tenant security consensus is unambiguous that a **single issuer shared across tenants is a
defect**, because it forces the tenants to share signing keys. The OpenIddict maintainer states that
if an authorization server adopts a multitenant model, "the same `issuer` value MUST NOT be shared
between instances to help prevent confused deputy attacks (otherwise, a client or resource server
might be tricked into accepting identity or access tokens meant to be used with a different OIDC
server instance/tenant)", and that sharing signing credentials across tenants means an attacker who
steals one tenant's key "will be able to not only decrypt the tokens issued by that tenant, but also
by any other tenant", and can "forge counterfeited tokens that will be considered valid by all the
resource servers" ([openiddict-core issue #2064](https://github.com/openiddict/openiddict-core/issues/2064)
(accessed 2026-10-14, confidence: Medium, tier: Established — maintainer answer; corroborated by the
CyberArk guidance quoted in the same thread)). The same thread draws the important distinction that
a server which merely *resolves tenant from a claim* while sharing clients/keys is "multitenant-aware",
**not** a genuinely multitenant OIDC server — "Multitenant OIDC servers … don't share any client
registration between tenants, … and they will generally maintain **different credentials per
tenant**" (same source).

Commercial and open-source multi-tenant servers converge on the same design. Connect2id's multitenant
edition "hosts multiple OpenID Connect providers / OAuth 2.0 authorisation servers as securely
isolated tenants with their own **issuer URI, keys, configurations and data**", identified per
request by a proxy-injected `Tenant-ID` or `Issuer` header ([Connect2id — Multitenancy](https://connect2id.com/products/server/docs/guides/multi-tenancy)
(accessed 2026-10-14, confidence: High, tier: Primary)). Spring Authorization Server's multi-tenant
guide explicitly uses a **path component as the tenant identifier** ("an issuer identifier with a
path component represents the 'tenant identifier'") and requires a per-issuer registry of client,
authorization, consent, and JWK components — each tenant's `JWKSource` holding its own key, because
"using multitenancy, we can segregate clients so that each tenant uses its own key pairs to sign
tokens. Even if clients from one tenant are compromised, the tokens won't be recognized by other
tenants" ([Spring Authorization Server — How-to: Multitenancy](https://docs.spring.io/spring-authorization-server/reference/guides/how-to-multitenancy.html)
(accessed 2026-10-14, confidence: High, tier: Primary); [Baeldung — Spring multitenancy](https://www.baeldung.com/spring-multitenancy)
(accessed 2026-10-14, confidence: Medium, tier: Established — consistent restatement)).

**`zitadel/oidc` supports dynamic/multi-tenant issuers natively.** `op.NewOpenIDProvider(issuer string, …)`
is now deprecated in favour of `op.NewProvider(config, storage, issuer func(insecure bool) (IssuerFromRequest, error), opOpts ...)`,
whose doc says "Issuer is a function that must return the issuer on every request. Typically
[`StaticIssuer`], [`IssuerFromHost`] or [`IssuerFromForwardedOrHost`] can be used"
([`pkg/op/op.go`](https://github.com/zitadel/oidc/blob/6d2092802811f0a9d38cc0a070f2fff708a44181/pkg/op/op.go)
(accessed 2026-10-14, confidence: High, tier: Primary)). The library ships an explicit multi-issuer
example, `storage_dynamic.go`, whose comment reads "NewMultiStorage implements the op.Storage
interface by wrapping multiple storage structs and selecting them by the calling issuer", dispatching
every storage call through `op.IssuerFromContext(ctx)`
([`example/server/storage/storage_dynamic.go`](https://github.com/zitadel/oidc/blob/v3.49.2/example/server/storage/storage_dynamic.go)
(accessed 2026-10-14, confidence: High, tier: Primary)). ZITADEL itself uses this pattern in
production: its OP is built with `op.NewProvider(opConfig, storage, IssuerFromContext, options...)`,
and `IssuerFromContext` returns the request-context origin
(`upstream=zitadel@8a54a2a0c611b244a282bab70060e6e9bc7cfce3`, `internal/api/oidc/op.go:159-164`,
`op.go:256-264`). In other words, the library's designed-for shape is exactly "one provider, issuer
resolved from the incoming request, storage scoped to that issuer/tenant".

**Asmita reading.** The three candidate models are: (a) **single issuer + tenant claim** — rejected,
because it is the documented shared-key/confused-deputy defect and because OIDC RPs commonly fail to
validate anything but `iss` + signature; (b) **issuer-per-tenant via subdomain**
(`https://{tenant}.auth.example`) — strong isolation, but needs wildcard DNS + wildcard TLS certs and
per-host routing; (c) **issuer-per-tenant via path** (`https://auth.example/t/{tenant}`) — the same
issuer uniqueness and key separation with no wildcard-cert requirement, and it is the model Spring
Authorization Server documents as its multi-issuer mechanism. Because Asmita is a **single binary,
pooled, self-hosted** deployment where the operator may run one host, path-based issuers (c) are the
lower-friction default, with subdomain (b) as a later deployment option behind the same
`IssuerFromContext` seam. This is a design-level option to put to the user, not a settled fact.

---

## Finding 2 — `zitadel/oidc` OP wiring: `op.Provider` + a single `op.Storage` implementation

The OP is created once and exposes an `http.Handler`. `NewProvider` builds a `*Provider` that
implements `OpenIDProvider` and embeds `http.Handler` (so it can be mounted directly), with
`Configuration`, `Storage()`, `Crypto()`, `Decoder()`/`Encoder()`, and probe hooks
([`pkg/op/op.go`](https://github.com/zitadel/oidc/blob/6d2092802811f0a9d38cc0a070f2fff708a44181/pkg/op/op.go)
(accessed 2026-10-14, confidence: High, tier: Primary)). The config carries the behavioral switches
ZITADEL sets: `CodeMethodS256` (force PKCE S256), `AuthMethodPost`, `AuthMethodPrivateKeyJWT`,
`GrantTypeRefreshToken`, `RequestObjectSupported`, `DeviceAuthorization`, a 32-byte `CryptoKey`, and
`DefaultLogoutRedirectURI` (`upstream=zitadel@8a54a2a…`, `internal/api/oidc/op.go:30-48,281-296`).
Options include `op.WithCrypto(...)` and `op.WithAllowInsecure()` (for non-TLS local/dev)
(`op.go:153-158`). Routes are registered with `op.RegisterServer(server, endpoints, opts...)`
(`op.go:207-231`).

The **`op.Storage` interface is the whole integration surface**, and it is larger than one might
expect — it is composed of `AuthStorage` + `OPStorage` + `Health`
([`pkg/op/storage.go`](https://github.com/zitadel/oidc/blob/v3.49.2/pkg/op/storage.go) (accessed
2026-10-14, confidence: High, tier: Primary)):

- **`AuthStorage`** — `CreateAuthRequest`, `AuthRequestByID`, `AuthRequestByCode`, `SaveAuthCode`,
  `DeleteAuthRequest`; `CreateAccessToken`, `CreateAccessAndRefreshTokens`,
  `TokenRequestByRefreshToken`; `RevokeToken`, `GetRefreshTokenInfo`; `TerminateSession`; and the
  key methods `SigningKey`, `SignatureAlgorithms`, `KeySet`.
- **`OPStorage`** — `GetClientByClientID`, `AuthorizeClientIDSecret`, `SetUserinfoFromScopes` (now
  deprecated, implement empty), `SetUserinfoFromToken`, `SetIntrospectionFromToken`,
  `GetPrivateClaimsFromScopes`, `GetKeyByIDAndClientID`, `ValidateJWTProfileScopes`.
- **`Health(ctx)`**.
- **Optional interfaces** that unlock extra features: `ClientCredentialsStorage` (enables the
  `client_credentials` grant), `TokenExchangeStorage` (RFC 8693), `CanSetUserinfoFromRequest`,
  `CanGetPrivateClaimsFromRequest`, `DeviceAuthorizationStorage` (RFC 8628), and
  `CanTerminateSessionFromRequest`. The doc is explicit that these are opt-in by interface
  assertion, so a minimal M2.1 can implement only what the chosen flows need.

The **custom-login seam** is inherent to the AuthRequest lifecycle: `CreateAuthRequest` receives the
parsed `*oidc.AuthRequest` and must persist an auth request and return an `AuthRequest` whose
`GetLoginURL()` the OP redirects to; the browser then completes login/consent on *our* pages, and the
flow resumes via `AuthRequestByID`/`Authorize` (the library's own example server stores an auth
request and redirects to a login URL). ZITADEL wires this by pointing its auth request at its login
UI (`defaultLoginURL = <login handler>?<authRequestID>=`; `op.go:183`) — confirming that the library
deliberately does **not** own login/consent UI, which matches D007's "login excluded by design; flows
owned via `op.Storage`/`authenticate` seam" (§8 Q2). This is the seam M2.5 (registration/login/attribute
collection) plugs into; M2.1 only needs to *establish* it and prove a round-trip against a test client.

**Asmita reading.** M2.1 implements one `op.Storage` adapter (in `modules/authn`) over the authn
Postgres schema, scoped by tenant via the existing `TenantCtx`/RLS machinery, and mounts the OP
handler through the gateway's `contract.Route` seam. The client-credentials/token-exchange/device
optional interfaces are *not* implemented in M2.1 (not required by the *Done when*); they are added
when their flows are. The login redirect is stubbed to a local test-login route for the M2.1 proof
and replaced by the real M2.5 flow later — a clean, reversible seam.

---

## Finding 3 — Opaque reference access tokens + RFC 7662 introspection are first-class, and are the safe default

RFC 7662 standardizes token introspection precisely so deployments "can implement opaque access
tokens in an interoperable way"; the introspection endpoint returns `active` plus metadata (`scope`,
`client_id`, `exp`, `sub`, …) ([RFC 7662 §1, §2.2](https://www.rfc-editor.org/rfc/rfc7662)
(accessed 2026-10-14, confidence: High, tier: Primary)). The security BCP (RFC 9700) requires replay
countermeasures for any publicly used token, and RFC 9701 ("JWT Response for OAuth Token
Introspection") is the *optional* performance variant of the same endpoint. ZITADEL documents opaque
tokens as "references or pointers to information stored on the authorization server … a unique
identifier … that allows the server to look up the associated session information", validated by
introspection ([ZITADEL — Opaque Tokens](https://zitadel.com/docs/concepts/knowledge/opaque-tokens)
(accessed 2026-10-14, confidence: Medium, tier: Primary)).

`zitadel/oidc` implements both cleanly from the storage layer. `CreateAccessToken` returns an
`accessTokenID` + expiration — the storage decides whether that ID surfaces as an opaque string or as
a signed JWT — and introspection is served by `SetIntrospectionFromToken`, which the example
implements by looking the token up and populating the response (or returning an error to signal
inactive) ([`pkg/op/storage.go`](https://github.com/zitadel/oidc/blob/v3.49.2/pkg/op/storage.go) and
[`example/server/storage/storage.go`](https://github.com/zitadel/oidc/blob/4ac692bfd83b832eeb9f59d24ae000dfb117eb13/example/server/storage/storage.go)
(accessed 2026-10-14, confidence: High, tier: Primary)). The library also exposes a configurable
`AccessTokenType` (Bearer/opaque vs. JWT) per client, and the `ClientCredentialsStorage` doc notes
that when client-credentials is used "the access token returned by `CreateAccessToken` should be a
JWT" (same `storage.go`) — i.e. the format is a per-client policy, which is exactly D007's "opaque by
default, JWT opt-in". `SetIntrospectionFromToken`'s signature also shows the two-axis design the BCP
recommends: `token_type_hint` is handled by the library, and the storage returns richer claims only
when the caller is in the token's audience.

**Asmita reading.** Keep the D007 default: **opaque reference access tokens** (a random id into the
authn schema; immediate revocation) + **RFC 7662 introspection**; offer **RFC 9068 JWT** access
tokens only as a per-client opt-in for high-throughput APIs, and never sign with an HS\* symmetric
algorithm derived from a client secret ("no HS\* blindly"). The introspection endpoint must require
client authentication and be TLS-only (RFC 7662 §4).

---

## Finding 4 — Signing keys: store, publish, and rotate under the D007 policy

`zitadel/oidc` needs three key methods from storage: `SigningKey(ctx)` (the active signing key),
`SignatureAlgorithms(ctx)` (the accepted algorithm set), and `KeySet(ctx)` (the published public
keys). The library wraps `KeySet` in an `OpenIDKeySet` that verifies token signatures by matching
`kid`+`alg` against the stored keys ([`pkg/op/op.go`](https://github.com/zitadel/oidc/blob/6d2092802811f0a9d38cc0a070f2fff708a44181/pkg/op/op.go)
(accessed 2026-10-14, confidence: High, tier: Primary)). The example's `SigningKey` returns a struct
implementing `ID()`, `SignatureAlgorithm()`, and `Key()` ([`example storage`](https://github.com/zitadel/oidc/blob/v3.49.2/example/server/storage/storage.go)
(accessed 2026-10-14, confidence: High, tier: Primary)). ZITADEL restricts algorithms to a fixed
allow-list — `EdDSA`, `RS256/384/512`, `ES256/384/512` — and implements a **public-key cache keyed
by instance and key id** with a purge loop, verifying `kid` and (optionally) key expiry
(`upstream=zitadel@8a54a2a…`, `internal/api/oidc/key.go:23-31,266-320`). Its `Server.Keys` handler
serves the JWKS with a `Cache-Control: max-age=…, must-revalidate` header (`key.go:278-294`).

There is an important asymmetry the D007 policy must respect: **signing keys** (private) must be
per-tenant and never shared; **the algorithm set** can be global. Rotation is standard JWKS
practice: publish the new public key alongside the old for a grace window, sign new tokens with the
new key, then retire the old key after the grace window has passed. D007 §8 Q8 fixed the grace
window as **"max access-token lifetime"** with an additional **forced/immediate rotation** type for
compromise (§8 Q8; `docs/designs/00-global/007-iam-platform-architecture.md:204`).

**Asmita reading.** Store one active signing key per tenant (private material encrypted at rest /
loaded from env-or-DB per the secrets rule), publish all not-yet-retired public keys in a per-tenant
JWKS, cache public keys keyed by `(tenant_id, kid)` with a TTL, and implement normal rotation (grace =
max access-token lifetime) plus forced rotation (old `kid` immediately rejected). The reuse of the
existing `plugins/hasher` and `libs/tenancy` patterns means no new crypto dependency is needed
(`go-jose` is pulled transitively by `zitadel/oidc` and exposed via `op`). Algorithm allow-list =
EdDSA/RS*/ES* (as ZITADEL), **no HS\***. This partially satisfies M2.8 (rot rotation drill) and must be
designed so M2.8 can exercise it without schema change.

---

## Finding 5 — Client registration: manual now, RFC 7591 optional; hash client secrets

OIDC distinguishes **public** clients (no secret; PKCE mandatory) from **confidential** clients
(authenticated via `client_secret_basic`/`_post`, `private_key_jwt`, or mTLS). `private_key_jwt` is
"generally the most secure option"; `client_secret_basic` sends credentials on the wire and
`client_secret_post` is "not recommended … unless headers are technically impossible … highly prone
to leaking in server access logs" ([AboutAuth — Client Authentication](https://aboutauth.com/docs/learn/oidc/client-authentication/)
(accessed 2026-10-14, confidence: Medium, tier: Established)). For **secret storage**, the consensus
is to hash (Argon2/bcrypt/scrypt) or encrypt the secret at rest, "to minimise the risk of a credential
leak from the database"; **but** hashing is incompatible with `client_secret_jwt` / HMAC JOSE
algorithms that need the cleartext secret, so deployments that need those must encrypt instead, and
the strongest posture is to allow only public-key methods
([Connect2id — Client secret store codec](https://connect2id.com/products/server/docs/integration/client-secret-store-codec)
(accessed 2026-10-14, confidence: Medium, tier: Primary — vendor engineering doc, consistent with
OWASP guidance)). OWASP's current Password Storage guidance is Argon2id-first (m=19 MiB, t=2, p=1),
bcrypt only legacy, and warns that hashing is the right protection for credentials at rest
([OWASP Password Storage Cheat Sheet](https://cheatsheetseries.owasp.org/cheatsheets/Password_Storage_Cheat_Sheet.html)
(accessed 2026-10-14, confidence: High, tier: Established)).

`zitadel/oidc` requires only `GetClientByClientID` + `AuthorizeClientIDSecret` for client auth, and
`GetKeyByIDAndClientID` for public-key (JWT-profile) auth (`pkg/op/storage.go`, accessed above). It
does **not** provide dynamic client registration itself — ZITADEL *adds* RFC 7591 endpoints on top
via a custom router (`op.go:224-231`), confirming DCR is an add-on, not a library default.

**Asmita reading.** M2.1 registers clients **manually** (DB rows / seed for the conformance test
client); RFC 7591 dynamic registration is deferred (not required by the *Done when*, and it enlarges
the attack surface). Confidential client secrets are **hashed with the existing Argon2id hasher**
(`plugins/hasher` / directory credential hasher) — which means **`client_secret_jwt` is not
supported**, consistent with "no HS\* blindly"; if a future tenant needs the HMAC JWT methods, the
design must switch that client to encryption instead (explicitly noted, not silently). Public clients
must use PKCE S256 (`CodeMethodS256`), which is already a library config switch.

---

## Finding 6 — OIDF conformance: target the Basic OP + Config OP profiles; run locally via pinned Docker, drive with the REST API

The OpenID Foundation conformance suite is the credibility bar D007 §5 names ("OpenID Connect (OIDF
conformance) … `zitadel/oidc`-based OP, conformance run is budgeted (M2.1, M6.1)"). The OIDF
documents the profiles: "Most OPs will test the **Basic OP** profile … Most OPs will also test the
**Config OP** profile, which tests your discovery information published at your
`.well-known/openid-configuration` endpoint. Some OPs will also test the **Dynamic OP** profile" and
"Form Post OP" ([OpenID Foundation — Conformance Testing for OPs](https://openid.net/certification/connect_op_testing/)
(accessed 2026-10-14, confidence: High, tier: Primary)). For the Basic profile, if DCR is not
supported, "you are required to manually register three clients": two supporting
`client_secret_basic` (one needed to test code-to-client binding) and one supporting
`client_secret_post`, all with the redirect
`https://www.certification.openid.net/test/a/{ALIAS}/callback` (same source). Certification needs
`PASSED`/`REVIEW`/`WARNING`/`SKIPPED` for every module — no `FAILED`/`INTERRUPTED`.

The suite can be run **locally in Docker with no source build**, using prebuilt images from
`registry.gitlab.com/openid/conformance-suite`, a pinned `IMAGE_TAG` for reproducibility, and a
hosts entry `127.0.0.1 localhost.emobix.co.uk` (the default `BASE_URL`); it exposes a REST API
(`/api/plan`, `/api/runner`, `/api/info`, `/api/log`) that lets CI create plans, run modules, poll,
and fail on any `FAIL`
([conformance-suite — Build & Run](https://gitlab.com/openid/conformance-suite/-/wikis/Developers/Build-%26-Run)
(accessed 2026-10-14, confidence: High, tier: Primary)). Real projects demonstrate the exact CI shape:
a compose stack of Mongo + suite + provider, a runner that submits `oidcc-basic-certification-test-plan`
and exits non-zero on any failure, and a pinned suite version (e.g. `release-v5.1.43`), with
provider-side requirements such as a no-slash `/.well-known/openid-configuration` route and HTTPS
endpoints ([6RUN0/allianceauth-oidc-provider tests/conformance](https://github.com/6RUN0/allianceauth-oidc-provider/blob/current/tests/conformance/README.md)
(accessed 2026-10-14, confidence: Medium, tier: Low — single project README, but matches the OIDF
primary docs); [vouch-sh/conformance](https://github.com/vouch-sh/conformance) (accessed 2026-10-14,
confidence: Medium, tier: Low — single project, same pattern)). The suite also drives the browser
(headless HtmlUnit) for interactive login steps and can be given a pre-registered test
client/redirect/username.

**Asmita reading.** The M2.1 conformance target is the **Basic OP + Config OP** profiles run against
Asmita in **local (docker-compose) mode with a pinned `IMAGE_TAG`**, driven by the REST API so CI can
run it; the interactive login steps are satisfied by the M2.1 stub login route for now (full flows at
M2.5). Formal **certification** (paid submission) is a later milestone (M6.1), matching D007 §5's
"conformance *certificate* is a later milestone" gap. The known provider-side traps to design for:
no-slash discovery route, HTTPS/`https://` endpoint URLs, and manual registration of the three test
clients (or a minimal DCR shim) — the first two are deployment/config concerns, the third is a seeded
fixture.

---

## Finding 7 — Library health, license, and one advisory that lands squarely on Asmita's chosen token path

Maintainer bandwidth is explicitly required for the M2.1 ADR by D007 §8 Q13 ("M2.1 (oidc) must cover
maintainer-bandwidth expectations + fallback evaluation criteria"). As of 2026-10-14 the GitHub API
reports `zitadel/oidc` at **1,903 stars, 44 open issues, `pushed_at` 2026-10-09, not archived,
license Apache-2.0** ([GitHub API: zitadel/oidc](https://api.github.com/repos/zitadel/oidc) (accessed
2026-10-14, confidence: Medium, tier: Primary)), with releases **v3.51.10 (2026-09-29), v3.51.11
(2026-10-01), v3.51.12 (2026-10-06), v3.51.13 (2026-10-06), v3.51.14 (2026-10-09)** — five tagged
releases in eleven days ([GitHub API: zitadel/oidc releases](https://api.github.com/repos/zitadel/oidc/releases)
(accessed 2026-10-14, confidence: Medium, tier: Primary)). That is a healthy, actively maintained,
permissively licensed (Apache-2.0) dependency — **no AGPL/fork-drift problem** of the kind that ruled
out embedding Keycloak/ZITADEL (D007 §3). Fallback evaluation criteria if that changes: (a) `ory/fosite`
as the storage-agnostic alternative (already surveyed in the protocols report), behind the same
`op.Storage`-shaped adapter idea; (b) own the JOSE layer directly on `lestrrat-go/jwx` — the option
D007 §8 Q2 explicitly rejected in favour of the certified library. Trigger to re-evaluate: no release
for ~2 quarters, an unpatched high/critical advisory, or a maintenance statement.

The **one advisory is directly on Asmita's chosen path** and must be treated as a hard constraint:
**GHSA-j8gq-92xf-382c** (medium, published 2026-08-24) — "Authentication bypass due to cryptographic
flaw". Its description states that, because opaque-token encryption was *unauthenticated*, "a holder
of an access_token can change the cipher text … its possible to forge a token with any other user ID.
When validated via token introspection this can lead to a complete bypass of the AuthN of any
application using the library." It affects **`< v3.47`** and is patched in **`v3.47.0`**, which "adds
**signing of opaque tokens**", with the note that "by secure default, all existing opaque access
tokens … will be invalid" unless `op.WithCrypto()` + `op.NewCompositeCrypto()` is configured for a
gradual upgrade ([GitHub Security Advisory GHSA-j8gq-92xf-382c](https://github.com/zitadel/oidc/security-advisories)
(accessed 2026-10-14, confidence: High, tier: Primary)). ZITADEL's own OP sets
`op.WithCrypto(op.NewAES256GCMCrypto(cryptoKey, ""))` with a 32-byte key
(`upstream=zitadel@8a54a2a…`, `internal/api/oidc/op.go:143-155,291-294`).

**Asmita reading.** (1) **Pin `zitadel/oidc ≥ v3.47`** (current is v3.51.x) — an absolute floor, and
record the advisory + floor in the M2.1 ADR and `STRUCTURE.md` §5. (2) **Always set
`op.WithCrypto(op.NewAES256GCMCrypto(key, ""))` with a 32-byte key from env** — never rely on the
zero-value crypto; this is the exact control that closes GHSA-j8gq-92xf-382c for opaque tokens. (3)
This is a *feature* for Asmita's default posture (opaque + introspection): the token's authenticity
must come from an authenticated-encryption/signature scheme, not a plaintext-guessable reference.
It also reinforces the recommendation to prefer per-client **RS\*** JWT access tokens where a
stateless validation path is wanted.

---

## Synthesis

### Key Findings

1. **Issuer-per-tenant is the governing decision, and `zitadel/oidc` is built for it.** The library's
   `op.NewProvider` takes an issuer *function* (`IssuerFromContext`) and ships a `multiStorage`
   example that dispatches storage by issuer, which is exactly the "one provider, per-request issuer,
   per-tenant storage" shape. Sharing one issuer across pooled tenants is a documented
   confused-deputy/signing-key-reuse defect. The remaining choice is *routing* (path vs. subdomain),
   not *whether* to separate.
2. **The integration surface is one `op.Storage` implementation**, composed of `AuthStorage` +
   `OPStorage` + `Health`, with optional interfaces for extra grants. Login/consent UI is
   deliberately excluded from the library and reached via the AuthRequest redirect seam — the hook
   M2.5 fills.
3. **Opaque reference tokens + RFC 7662 introspection are first-class** (storage decides token
   format; `SetIntrospectionFromToken` serves the endpoint), and are the safe D007 default; JWT is a
   per-client opt-in and HS\* must be avoided.
4. **Signing keys are per-tenant** (`SigningKey`/`KeySet`/`SignatureAlgorithms`), algorithm
   allow-listed (EdDSA/RS*/ES*), cached by `(tenant, kid)`, and rotated with a max-access-token-
   lifetime grace plus a forced mode — satisfying D007 §8 Q8 and pre-staging M2.8.
5. **Client secrets must be hashed (Argon2id) or encrypted**; hashing forbids `client_secret_jwt`.
   DCR is optional and deferrable; manual registration + PKCE S256 covers M2.1.
6. **The conformance target is Basic OP + Config OP**, runnable locally via pinned Docker images and
   drivable over the REST API in CI; known traps are the no-slash discovery route, HTTPS endpoints,
   and the three manually-registered test clients.

### Strategic Recommendations

1. **Adopt issuer-per-tenant with a path-based default** (`https://{host}/t/{tenant}`), resolved by a
   gateway/authn middleware that puts the tenant in request context, feeding `IssuerFromContext` and
   a tenant-scoped `op.Storage`. Keep subdomain issuers as a configuration mode behind the same seam.
   Evidence: OIDC Core `iss` allows path components; Spring SAS uses path-as-tenant; OpenIddict/
   CyberArk require per-tenant issuers/keys.
2. **Implement one `modules/authn` `op.Storage`** over a new `authn` schema, scoped by `TenantCtx`/
   RLS, wired only from `cmd/asmita` and mounted through `gateway.contract.Route`; keep the login
   redirect as a stub seam for M2.1 and hand it to M2.5.
3. **Default to opaque access tokens + introspection; allow RS256 JWT per client; never HS\*.** Store
   auth codes/refresh tokens in the authn schema with rotation and revocation.
4. **Per-tenant signing keys with an explicit rotation state machine** (active/next/retiring/retired),
   grace = max access-token lifetime, forced-rotation path, algorithm allow-list, JWKS cache with
   `Cache-Control`.
5. **Hash confidential client secrets with the existing Argon2id hasher; enforce PKCE S256; defer
   RFC 7591 DCR.** Document that `client_secret_jwt` is unsupported by design.
6. **Make Basic OP + Config OP conformance a `make` target** using a pinned conformance image, seeded
   test clients, and the REST API; record results in the M2.1 design §10.
7. **Pin `zitadel/oidc ≥ v3.47` (floor) and set `op.WithCrypto(op.NewAES256GCMCrypto(32-byte key))`.**
   This closes GHSA-j8gq-92xf-382c, the opaque-token forge/introspection-bypass advisory, which sits
   exactly on Asmita's default token path. Record the floor + advisory in the ADR and `STRUCTURE.md`
   §5. Evidence: GitHub advisory; ZITADEL's own OP config.

### Risks and Uncertainties

- **No head-to-head benchmark** of `zitadel/oidc` OP throughput vs. Fosite exists; the earlier
  protocols report flags the same gap. M2.1 must not assume performance — M6.3 measures it.
- **Dynamic-issuer behavior is lightly documented.** `storage_dynamic.go` is an *example*, not an
  API contract; the exact interaction of `IssuerFromContext` with discovery routing and the
  `op.WithAllowInsecure` path must be verified against the pinned library version during the design's
  spike, and a regression test written (this is a design/verify obligation, not a settled fact).
- **Path-based issuers** require RPs to accept an issuer with a path; a minority of RPs hard-code
  assumptions about issuer shape. This is a documented trade-off of model (c) vs. subdomain (b) and
  should be surfaced as an explicit option in the design.
- **Client-secret hashing forbids `client_secret_jwt`.** If a tenant needs HMAC-signed request
  objects/ID tokens, that client must use encryption (or public-key auth) instead — a per-client
  policy, flagged now rather than discovered later.
- **`zitadel/oidc` opaque-token crypto advisory (GHSA-j8gq-92xf-382c)** — resolved by pinning
  `≥ v3.47` and always configuring `op.WithCrypto`; the residual risk is that the *master crypto key*
  is now a critical secret (compromise = token forgery), so it must be env-only and rotatable.
- **Sub-agent fan-out was not used** (coordinator-led research), so the evidence is thinner on
  operational conformance-flakiness (timeouts in the headless-browser login steps, suite version
  drift) than a parallel pass would give; flagged as a verification-time watch item.

### Next Steps

- Write `docs/designs/M2-authentication/016-oidc-op-core.md` from these findings, presenting the
  issuer-routing choice (path vs. subdomain vs. single-issuer) as the headline option set.
- Design the `authn` schema (clients, auth requests, codes, tokens, signing keys, consents) with
  idempotent DDL and RLS, the `op.Storage` adapter, the tenant/issuer resolver, and the conformance
  `make` target.
- Then self-grill + `design-critic`, and present to the user for `APPROVED`.
- Maintainer-bandwidth check for the ADR is **done** (§ Finding 7): `zitadel/oidc` is healthy
  (Apache-2.0, five releases in eleven days, one patched advisory).

---

*Methodology note: coordinator-led targeted web research (deep-research skill, standard depth) plus
primary-code reads of the pinned upstream clone (`.refs/zitadel@8a54a2a`, `zitadel/oidc` docs/source).
No parallel sub-agent fan-out was used. Critical multi-source claims (multi-tenant issuer security,
conformance procedure) were corroborated across at least two sources; library-API claims are Primary
(library source/docs). Repository statistics and single-project CI write-ups are marked Low/Medium.*
