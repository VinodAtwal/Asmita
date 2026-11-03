# `authn` — module dossier

- **Milestone tasks** (MILESTONES.md): `M2.1` (OIDC OP core), `M2.2` (sessions & tokens — designs `023a`–`023d`), `M2.3` (passkeys/WebAuthn — designs `026`/`026a`/`026b`/`026c`/`026d`: RP-ID + credential/ceremony store, ceremonies/login (`026c`) + policy keys (`026d`) built), `M2.6` (SAML-SP — design `031`: SP metadata/login/ACS, SP-initiated + opt-in IdP-initiated flows), `G1` (tenant config — D4-A unification, finalized by 018), `M2.4` (TOTP MFA + backup codes — design `032d`: A4 challenge, A9a/A9b enrolment, A10 backup codes, built in slices S1–S3) · **Status**: M2.1 + M2.2 built — `/authorize` (code + PKCE), `/oauth/token` (code/refresh), `/userinfo`, `/oauth/introspect`, `/revoke`, `/keys`, `/end_session` (+ back-channel logout), opaque **and** opt-in JWT access tokens, refresh rotation with a reuse eraser, session/device/grant store, per-tenant signing keys with rotation, in-tx authN audit; stub login (`AUTHN_LOGIN_STUB`) only. `G1` — authn registers its token-policy keys with `libs/tenantconfig` (`authn.RegisterConfig`); the OP receives an **injected** `Deps.ResolveEffective` from `cmd/asmita` (the D4-A resolver owner, 018 §4) and places the returned **`Effective`** on the request ctx (`internal/mount`); `authn.tenant_token_policy` is a projection, not the authority (017 §5.6 D4-A). `M2.6` — the SAML SP surface (`/saml/metadata`, `/saml/login`, `/saml/acs`) is built: per-tenant IdP registration (`authn.saml_idps`), SP metadata from the tenant's own signing key, SP-initiated login correlated on `authn.auth_requests` (`saml_request_id`/`saml_relay_state`), and IdP-initiated login **opt-in per tenant** (`idp_initiated_enabled`, default `false`). `M2.4` (S3 `032d`) — the second-factor surface is built: `GET/POST /mfa` (A4 challenge, TOTP + backup mode), `GET/POST /register/mfa` (A9a QR/manual key + A9b verify), `GET/POST /register/backup-codes` (A10 display-once codes behind a mandatory ack), the `internal/mfa` service/store over `authn.totp_secrets`/`authn.backup_codes`, eight `mfa.*` policy keys resolved from `Effective` (deny-closed), and one shared 10/5-min second-factor limiter keyed tenant‖subject across A4/A9b/A10
- **Owner/domain**: the OIDC provider (OpenID Provider / OAuth 2.1 AS) for Asmita — clients, authorization requests, codes, sessions, grants, access/refresh tokens, signing keys, and the discovery/JWKS/logout surface.

## Responsibilities & non-goals

- **Does**: own the `authn` schema; serve `/t/{tenant}/.well-known/openid-configuration`, `/authorize` (+ `/authorize/callback`), `/oauth/token`, `/userinfo`, `/oauth/introspect`, `/revoke`, `/keys`, `/end_session`, and the SAML-SP surface `/saml/metadata`, `/saml/login`, `/saml/acs` (M2.6); serve the second-factor surface `/mfa`, `/register/mfa`, `/register/backup-codes` (M2.4 S3 `032d`); issue/rotate/verify tokens (opaque by default, JWT opt-in with caps); own the **session, device, grant and refresh-family** store and its maintenance job; own the **TOTP secret + backup-code** store (sealed at rest, argon2id-hashed codes); own the **SAML SP** role (per-tenant IdP registration, SP metadata, assertion validation, SP-initiated + opt-in IdP-initiated login); end sessions and deliver back-channel logout; audit issue/revoke/logout/auth-failure/MFA in the same tx as the state write; expose a login interaction handler (stub in M2.1/M2.2).
- **Does not**: authenticate a human (the stub only authorizes a fixed seeded subject — passkeys M2.3, full flows + attribute collection M2.5 S4); own the directory, roles, or any other module's data; emit `authn.v1.*` events yet (reserved, not emitted — no outbox publisher); validate access tokens at the resource server (that PEP is `M3.3`, which reuses `isDenied`); ever read another module's schema — it reaches the directory only through `directory/contract`.

## Schema & data

| | |
| --- | --- |
| Schema name | `authn` (one owner: this module) |
| Tables | `clients` (per-tenant OIDC clients, hashed secrets, `backchannel_logout_uri`), `tenant_token_policy` (per-tenant allowed JOSE algs + TTLs; `access_token_format text[]`), `signing_keys` (`state` ∈ active/next/retiring/retired; `purpose` ∈ oidc/saml since M2.6 — the SAML SP has its own RSA key; sealed `private_jwk`, public `public_jwk`, `certificate_pem` for the SAML SP key), `auth_requests` (+ `auth_codes`; + `saml_request_id`, `saml_relay_state`, `saml_issuer`, `saml_consumed_at` since M2.6), `access_tokens` (`token_type`, `session_id`), `refresh_tokens` (hashed id, `family_id`, `generation`, `consumed_at`, `first_used_at`, `used_times`, `session_id`), `sessions` (+ `acr` since M2.3), `session_devices`, `session_clients`, `grants`, `jwt_denylist`, and (M2.3) `webauthn_users` (stable per-`(tenant,rp_id,subject)` handle), `webauthn_credentials` (per-RP credential store), `webauthn_ceremonies` (single-use server-side ceremony state; `auth_request_id` binds a login ceremony to its pending request, `026c` §8.1 #4), and (M2.6) `saml_idps` (per-tenant IdP registration: entity id, SSO URL, IdP certificate, enabled + `idp_initiated_enabled` flags, signature-algorithm allow-list, attribute mapping), and (M2.4 S3) `totp_secrets` (per-`(tenant,user)` sealed secret, `verified_at` NULL = pending) + `backup_codes` (argon2id `code_hash`, `used_at` single-use) — every row carries `tenant_id` + `region`, RLS `FORCE` |
| Migrations | `migrations/000001_authn_op.{up,down}.sql` (OP core), `migrations/000002_authn_sessions.{up,down}.sql` (sessions/devices/grants, refresh-rotation state, `jwt_denylist`, `token_type`, back-channel URI, `access_token_format` → `text[]`), `migrations/000003_authn_webauthn.{up,down}.sql` (M2.3: `sessions.acr` + the three webauthn tables), `migrations/000004_mfa.{up,down}.sql` (M2.4: TOTP/MFA policy), `migrations/000005_saml.{up,down}.sql` (M2.6: `saml_idps` + its RLS policy/grants), `migrations/000006_saml_tracking.{up,down}.sql` (M2.6: the four `auth_requests` SAML columns + `signing_keys.certificate_pem`), `migrations/000007_saml_sp_key.{up,down}.sql` (M2.6: `signing_keys.purpose` + the one-active-SP-key index — the dedicated SAML SP key, `031` D13a), `migrations/000008_saml_name_id.{up,down}.sql` (M2.6: `saml_idps.name_id_attribute` — the per-tenant NameID mapping, `031` D11a), `migrations/000009_authn_signin_steps.{up,down}.sql` (M2.5 S2 `032c`: the six sign-in step-machine columns on `auth_requests` — `step` CHECK ∈ identifier/credential/mfa/consent/done, `identifier`, `method` CHECK ∈ password/passkey/otp/saml, `attempts`, `last_error_code`, `aal`; plus `clients.display_name` for A5), `migrations/000010_authn_mfa.{up,down}.sql` (M2.4 S3 `032d`: the corrected MFA shape — drop-then-create `totp_secrets`/`backup_codes` with RLS/grants, D1/D3 — plus the enrolment-interposition steps in the `step` CHECK) — golang-migrate, embedded; idempotent |
| Cross-module access | *never* — the OP reads the tenant via `directory/contract.TenantResolver` (`tenant_lookup` pool), never the directory schema |

**Refresh tokens are hashed at rest** (`023b` §7.4): `refresh_tokens.id = sha256_hex(value)`; the engine's
`GetRefreshTokenInfo` hashes the presented value and returns the hash, so `/revoke` and rotation never
see the plaintext.

**M2.3 migration numbering** (`026` §8.1 #3): the session-completion seam widening adds
`authn.sessions.acr`. It is folded into `000003_authn_webauthn` rather than a separate `000004`
because no applied version exists between M2.2 and M2.3 — nothing has run `000003` yet, so both
changes land as one replayable step. The `acr` column is additive and dropped by the same
migration's `down`.

## Contracts

- **Exposes** (`contract/`):
  - `authn.OPRoutes(cfg, Deps) []gwycontract.Route`; `authn.Seed` (clients + active signing key, system pool); `authn.RotateSigningKey` (system pool); `authn.StartSessionMaintenance` (purge/PII-redaction job, system pool); `authn.RegisterConfig` + `authn.SessionDefaults`; `authn.Config`/`ConfigFromEnv`/`Enabled`; `authn.Readiness`; `authn.SeedSubject`.
  - `contract.UserClaims` (stub in M2.1, real in M2.5); `contract.SessionReader`/`SessionWriter` (+ `SessionSummary`, `GrantSummary`, `DeviceInfo`, `Location`); `contract.GlobalRevoker` (ends all sessions + revokes all tokens for a subject); `contract.LocationResolver` + `RegisterLocationResolver`/`NewLocationResolver` (seam for the country/city lookup, default from trusted-proxy headers); `contract.PasskeyReader` (+ `PasskeyCredential`, M2.3 read model — no key material, no handle; implemented by `internal/webauthn.PasskeyStore`).
  - `contract.SubjectResolver` (+ `ErrUnknownSubject`, `DenyAllSubjects`, M2.6 `031` D11) — maps a SAML assertion's NameID to an existing directory subject. **No just-in-time provisioning**: a miss is an error, never a create, so an unverified NameID can never mint an account. The implementation lives outside this module (directory owns users); it is **injected** through `authn.Deps.Subjects`, and until one is wired the deny-closed `DenyAllSubjects` is the default and every SAML login fails closed.
- **Consumes**: `directory/contract` (`TenantResolver`, `Provisioner`, `Tenant`) via `cmd/asmita` injection — never directly; `audit/contract` (`AuditRecorder`); `gateway/contract` (`Route`, `PathVar`); `libs/tenancy` (role pools); `libs/tenantconfig` for its policy keys + the `Effective` type carried by the injected resolver; `libs/cache` for the opt-in introspection cache; `libs/{ids,spi}`. The config **resolution** (cache, layering, read-through) is **not** authn's: it is injected as `Deps.ResolveEffective` (018 §4).
- **Sign-in flow deps (`032c` S2, injected through `authn.Deps`)**: `Credentials directory/contract.CredentialVerifier` (the directory's password verify — `flows` never hashes or reads the directory schema), `SignIn opstorage.SignInStore` (the step-machine seam: `SignInState`, `UpdateSignIn`, `SetSignInProof`, `DenyAuthRequest` — `flows` never touches `authn.*` tables directly), `Grants session.GrantReader` (the `GrantCovers` consent-memory read; **nil ⇒ deny-closed, consent is always asked**), `LoginLimiter *ratelimit.RateLimiter` (in-process fixed window, 10/5 min keyed `sha256(tenant‖lower(trim(identifier)))`), `MFA mfa.Service` (the second-factor seam: `HasVerifiedSecret`/`Verify`/`BeginEnrolment`/`ConfirmEnrolment`/`HasBackupCodes`/`IssueBackupCodes` — **nil ⇒ terminal 500, never "MFA off"**, `032d` D14), `MFALimiter *ratelimit.RateLimiter` (the shared second-factor bucket, 10/5 min keyed `mfa:{tenant}‖{subject}`, spent by A4/A9b/A10 alike).

## Events (outbox = truth)

`authn.v1.*` subjects are **reserved, not emitted** (no outbox publisher yet — §7.7/A convention); the
in-tx audit rows written on the same tx as the state write are `authn.token.issued` /
`authn.token.refresh_rotated` / `authn.token.reuse_detected` / `authn.token.revoked` /
`authn.token.policy_clamped` / `authn.session.created` / `authn.session.ended` / `authn.session.logout` /
`authn.session.revoke_denied` / `authn.grant.revoked` / `authn.logout.{skipped,delivered,delivery_failed}`
/ `authn.client.auth_failed` — metadata-only (no token/secret material, no PII).

**SAML audit actions** (M2.6 `031` §7.4 — a closed set; an implementer must not invent names):

| Action | When |
| --- | --- |
| `authn.saml.login_succeeded` | an assertion completed a login (SP-initiated: the auth request was authorized; IdP-initiated: the session + this row committed in one tx) |
| `authn.saml.login_failed` | an assertion was rejected (signature, conditions, audience, issuer, destination, subject confirmation, version, authn context, malformed) |
| `authn.saml.idp_initiated_denied` | an IdP-initiated assertion arrived for a tenant that has not opted in |
| `authn.saml.relay_state_replayed` | a relay-state handle or assertion was presented twice (one-time claim lost the race) |
| `authn.saml.algorithm_opt_in` | a tenant allowed a signature algorithm outside the SHA-256 default |
| `authn.saml.idp_config_changed` | a tenant's IdP registration was created or changed |

The rows carry **metadata only** — never the assertion XML, attribute values, the NameID or
certificate material.

**MFA audit actions** (M2.4 S3 `032d` §7 — a closed set, written in-tx by `internal/mfa`):

| Action | When |
| --- | --- |
| `authn.mfa.verified` | a second factor verified at A4/A9b — payload `{"method":"totp"\|"backup"}`, never the code or hash |
| `authn.mfa.enrolled` | TOTP enrolment confirmed (the pending row became verified) |
| `authn.mfa.backup_codes_issued` | a backup-code set was generated/replaced — payload carries the count only |

## SPI seams used/implemented

- Uses `libs/tenancy` (`tenant_app` request pool + `system_batch` seed/rotate/purge pool + `tenant_lookup` for the resolver).
- Extensible-by-design seams (016 §7.10, `023a` §7.5): engine confined to `internal/{provider,opstorage,keystore}` behind the import firewall; token/JOSE in `internal/{jose,token}`; login via `internal/loginstub`; session-end notification via the `SessionEndNotifier` interface (`opstorage`, implemented by the provider — called only after COMMIT, nil-safe, non-blocking); location enrichment via `contract.LocationResolver` (registry); per-tenant policy in `tenant_token_policy` (projection) + the injected `Effective`.

## Dependencies

- `github.com/zitadel/oidc/v3` (v3.51.14) — OP engine, **confined to `internal/{provider,opstorage,keystore}`** by `scripts/check-boundaries.sh`.
- `github.com/go-jose/go-jose/v4` — JWK/JWS, confined to those three + `internal/jose` + `internal/token`.
- `github.com/go-webauthn/webauthn` (v0.18.2, BSD-3) — WebAuthn relying-party + credential/ceremony parsing, **confined to `internal/webauthn`** by `scripts/check-boundaries.sh`; version deliberately pinned (security-critical protocol code, small focused library).
- `github.com/medama-io/go-useragent` (v1.0.2) — user-agent parsing for device metadata (`internal/session/device.go`); small, focused, no transitive weight.
- `github.com/crewjam/saml` (v0.5.1) — SAML 2.0 **SP** (assertion parsing/validation, SP metadata, AuthnRequest), **confined to `internal/saml`** by `scripts/check-boundaries.sh`; version deliberately pinned (protocol code — patch-monitoring duty in ADR `docs/decisions/005-saml-patch-vigilance.md`).
- `github.com/russellhaering/goxmldsig` (v1.6.1, **direct** dep) — XML-DSig validation behind `crewjam/saml`; the direct `require` makes the CVE floor (v1.6.0+, CVE-2026-33487 / GO-2026-4753) enforceable in our own `go.mod` and assertable by test I12. Same firewall confinement as `crewjam/saml`.
- `github.com/jackc/pgx/v5`, `github.com/google/uuid` — driver + ids.
- `libs/tenancy`, `libs/tenantconfig`, `libs/cache`, `libs/ids`, `libs/spi`, `modules/{directory,audit,gateway}/contract` via `go.work`.

## Key invariants & gotchas

- **Deny-closed**: authn routes mount only when `AUTHN_ISSUER_BASE` is set; unknown/inactive tenant ⇒ 404; no `active` signing key ⇒ `SigningKey` fails closed (`ErrNoActiveKey`).
- **Keys are never minted on the request path** — created by `system_batch` (`seed-oidc-conformance`, tenant provisioning); the request path is SELECT-only. `KeySet` returns active + `retiring`; forced rotation sets the old key `retired` immediately.
- **Import firewall (016 §7.13)**: the engine and JOSE libs may only be imported by the isolated packages; `modules/authn/firewall_test.go` negative-tests the guard.
- **In-tx audit (016 §7.11)**: every issue/rotate/revoke/logout/failure row shares the mutation tx; no token/secret material ever enters a row.
- **Containment order is denylist-first (`023c` critic BL-2)**: on revoke / session end / the reuse eraser the JWT `jwt_denylist` row is inserted **before** the access rows are marked `revoked`, because the denylist `SELECT` predicate requires `NOT revoked`. Revoking the rows first would leave JWTs valid until `exp`.
- **Refresh rotation + reuse eraser (`023b`)**: one live refresh per family; a consumed row presented again (outside the `grace_seconds` window measured from `first_used_at`, which never slides) is reuse — audit `authn.token.reuse_detected`, denylist, revoke the family (`family_grant`) or the whole subject (`all_user`), end the affected sessions, then notify. A retry inside the window only increments `used_times`.
- **Access-token strategy (`023d`)**: `authn.token.access_token_format` is a **set** ⊆ `{opaque,jwt}` (default `{opaque}`) — opaque is centrally revocable and stays the default; a client `access_token_type` outside the tenant's set is rejected at load (`ErrUnsupportedFormat`). A **JWT** access token additionally requires a **confidential** client (`app_type=web` + secret), is hard-capped at **5m** (`jwt_access_ttl`, clamped + `authn.token.policy_clamped` audit), carries `sub` (standard) and `sid` (session anchor, via `CanGetPrivateClaimsFromRequest`) and its `jti` equals `access_tokens.id`. Revocation is enforced at introspection **and** userinfo by one `isDenied` lookup that covers both formats (opaque is governed by `revoked`). No `at+jwt` `typ`: the pinned engine signs JWT ATs with the id_token signer/`kid` set, so integrators **MUST** validate `aud`/`exp` and never accept an AT where an id_token is expected (023d §6 #9).
- **Introspection cache is opt-in and off by default** (`authn.token.introspection_cache_ttl`, `0`, cap 60s): positive results only, never past `exp`, deny-closed on any cache error, and invalidated write-through on revoke/session-end/erase. With the in-memory provider invalidation is per-replica, which is exactly why the default is off.
- **Seed is idempotent**: `Seed`/`Generate` upsert clients and install one active key without duplicating on re-run.
- **Tenant policy comes from `Effective` (`G1`, 017 §5.6 D4-A; 018 §4)**: `authn.RegisterConfig(reg, SessionDefaults{AccessTTL,RefreshTTL})` declares `authn.token.{jws_algs,jwe_algs,jwe_encs,id_token_format,access_token_format,jwt_access_ttl,introspection_cache_ttl}` + `authn.session.{access_ttl,refresh_ttl,idle_ttl,absolute_ttl,grace_seconds,history_days,location.enabled}` in the shared registry (TTLs default from the authn env config). `cmd/asmita` owns resolution (cache-first `confres.Resolver`, 018) and injects it as `Deps.ResolveEffective`; `internal/mount` invokes it per request (nil-guarded) and puts the returned `Effective` on the request context; `opstorage` reads it via `token.FromEffective`. `authn.tenant_token_policy` is a **projection**, never a less-restrictive fallback. When the resolver is nil or fails (`ok=false`), the request falls back to the projection (fail-closed: absent projection ⇒ deny).
- **AAL/acr are explicit, never inferred (`026` §8.1 #3)**: `SetAuthRequestAuthorized` takes an explicit `aal int` because WebAuthn's `amr` always has two elements — deriving AAL from `len(amr)` would record `aal=2` for a UP-only passkey. The chosen `acr` is persisted on `authn.sessions.acr` (`urn:asmita:aal2` when UV verified, else `urn:asmita:aal1`, set by `026c`). A zero `aal` from a caller defaults to `1`.
- **WebAuthn scope is per tenant, deny-closed (`026a`)**: `internal/webauthn.Deriver` derives one RP ID per tenant (`{slug}.{baseHost}`) only in `subdomain` mode with a registrable base host; path mode, `localhost`, IPs, and bare TLDs yield `ErrWebAuthnDisabled`. `Manager` memoises one `*webauthn.WebAuthn` per RP ID so tenants never share one, caching **only** the RP-ID-derived fields — the per-tenant ceremony posture is applied per ceremony from `PasskeyPolicy` (`policy.go`), never pinned by the cache. The dev override `AUTHN_WEBAUTHN_DEV_RPID` is honoured **only** with `AUTHN_INSECURE=1`.
- **Credentials/ceremonies are per-RP and anti-oracle (`026b`)**: uniqueness is `(tenant_id, rp_id, credential_id)`; the ceremony queue is single-use and RP-ID-bound (a second take, a wrong RP/kind, or an expired row ⇒ `ErrNoCeremony`); every credential/handle miss returns the same generic `ErrNoCredential`. `user_verified` is monotone (`uvInitialized`, only false→true) so a later UP-only login cannot clear it.
- **Ceremony ↔ auth-request binding is server-side (`026c` §8.1 #4)**: `loginBegin` validates the id through the narrow `AuthRequestChecker` seam (`opstorage.IsPending`, deny-closed when unset) and persists it on the ceremony row; `loginFinish` completes the **ceremony-bound** id and ignores client input (a ceremony with an empty bound id ⇒ `400`). The ceremony flow never depends on the auth-request store, so the checker impl can be swapped without touching ceremony code.
- **Self-service enrolment is deny-closed until M2.5 (`026c` §8.1 #1)**: the `SessionResolver` seam's production wiring is `DenyAllSessions`, so `/webauthn/registration/*` and credential removal answer `401 reauth_required`; M2.5 injects the real session middleware.
- **SAML IdP-initiated is opt-in per tenant (`031` Q1/D1)**: `authn.saml_idps.idp_initiated_enabled` defaults to **false**; an IdP-initiated assertion for a tenant that has not opted in is rejected and audited (`authn.saml.idp_initiated_denied`). Opted-in logins are audited, rate-limited and bounded by the assertion's `NotOnOrAfter` — the replay window is a property of the SAML profiles (`crewjam`'s `AllowIDPInitiated` *disables* the `InResponseTo` check), not something Asmita can strengthen.
- **RelayState is an opaque handle, never a row key (`031` Q2/D3)**: a separate random 32-byte value, unique per tenant while live, stored on the pending `authn.auth_requests` row next to `saml_request_id`. It is never derived from a row PK, so a leaked handle exposes no id.
- **One-time claim happens before any identity work (`031` D5)**: the relay-state/assertion claim is taken first, so a replayed assertion never reaches the subject resolver.
- **The SP has its own RSA key (`031` D13a, user decision 2026-10-22)**: `authn.signing_keys.purpose` separates the tenant's **OIDC** key from its **SAML SP** key, and the two lifecycles never touch each other — the SP's RSA key is created by an explicit administrative action (`asmita saml-sp-key -tenant <slug>`, rotated with `-rotate`) and is **never** published in the OIDC JWKS. The tenant's OIDC algorithm stays free (the platform default EdDSA included), so enabling SAML never rotates the tenant's published signing key. A tenant with no SP key has no SAML SP (fail-closed, `ErrNoSAMLKey`).
- **The SP metadata is published before an IdP is registered (`031` §5.4)**: `GET /{tenant}/saml/metadata` needs only the tenant's own key + certificate — it does **not** require an enabled `authn.saml_idps` row, because the metadata document is what an operator hands to the IdP administrator.
- **The SAML subject resolver is injectable (`031` D11/D11a)**: `authn.Deps.Subjects` (`contract.SubjectResolver`) is where the composition root supplies a resolver; `authn.Deps.Users` (`directorycontract.UserResolver`) is the path the composition root actually uses — the **directory's** generic subject-key lookup ("which user does this external identity belong to?"), which SAML is the first consumer of (SCIM and the importers follow in M4). The tenant's IdP registration names which directory attribute the NameID maps to (`name_id_attribute`, default `email`) — the per-tenant knob a multi-tenant deployment needs. A miss is an error, never a create: no just-in-time provisioning, ever.
- **The ACS rate limiter is process-local (`031` §5.7)**: the counter table lives in the replica's memory, so a multi-replica deployment enforces the limit per replica. It bounds unauthenticated work; it is not a distributed quota.
- **SHA-1 needs an explicit opt-in, digests included (`031` D7)**: the per-tenant allow-list covers the signature **and** the digest algorithm — an IdP that signs with RSA-SHA256 and digests with SHA-1 is rejected unless the tenant opted in, and the opt-in is audited (`authn.saml.algorithm_opt_in`).
- **An incomplete assertion is rejected before the library parses it (`031` D6/§5.8)**: the ACS handler runs a structural pre-check on the raw document (an assertion must carry an `Issuer`, `Conditions`, a `Subject` with a `SubjectConfirmation` that has `SubjectConfirmationData`) because the SAML library dereferences those fields without a nil check — a signed-but-incomplete document would panic inside it. The check is namespace-agnostic, and a rejection is audited as `authn.saml.login_failed` like every other denial.
- **The SP's public identity comes from the issuer, never the request (`031` D14)**: the SP entity ID, ACS URL and metadata URL are derived from `issuer.Resolver` — never from a `Host` header — and the SP metadata is published **before** an IdP is registered (`GET /{tenant}/saml/metadata` needs only the tenant's SP key + certificate).
- **Signature algorithms are a per-tenant allow-list (`031` D6/D7)**: SHA-256 by default; SHA-1 is accepted only where the tenant opted in, and the opt-in is audited (`authn.saml.algorithm_opt_in`).
- **The IdP-initiated login is one transaction (`031` D15)**: the session row, its `authn.session.created` row and the `authn.saml.login_succeeded` row commit together or not at all (proofs I8/I13). The SP-initiated path reuses `opstorage.SetAuthRequestAuthorized` unchanged.
- **No admin/CLI surface for the IdP registration in M2.6 (`031` Q5)**: `IDPStore.Upsert` is the **sole writer** — there is no HTTP route or CLI command for it; M5.1 owns the console surface.
- **M2.6 issues no session cookie on the IdP-initiated path**: the ACS handler completes the session and redirects (303); cookie issuance belongs to M2.5's session middleware.
- **The sign-in state machine lives on the pending auth request (`032c` D2)**: `authn.auth_requests.step` ∈ `identifier → credential → (mfa) → consent → done`, six additive columns from `000009`, never a cookie and never a second table. `flows` (the HTML surface) reads/writes it **only** through the `opstorage.SignInStore` seam; every POST is PRG (303 that leaves row state to re-read), and a stale-tab POST changes nothing and is sent to the row's current step (`032c` D24).
- **`/login` dispatches to Flows whenever Flows is mounted (`032c` D4)**: the `AUTHN_LOGIN_STUB` handler is reachable only as the **nil-Flows** fallback (dev/conformance), never in the production posture. The id (`?authRequestID=`) is the required entry point: an absent/unknown/expired id is a 404 `error.html`.
- **The identifier is transient, never a secret and never logged (`032c` D7/Q1=B)**: persisted on `auth_requests.identifier` so A2/A5 can display it, NULLed in the same tx as `SetAuthRequestAuthorized`, deleted with the row on deny/expiry, and never echoed into error copy or a `slog` line. The password is read once from the form and passed straight to `Credentials.VerifyPassword` — never stored, never logged, never re-rendered.
- **A directory outage is not a wrong password (`032c` D27)**: only `directorycontract.ErrInvalidCredentials` increments `attempts` and sets `last_error_code=invalid_credentials`; **any other** verify error is a terminal 500 with no attempt increment — so a directory outage can never lock a user out as a credential failure.
- **The credential render is deny-closed on `method` (`032c` D21)**: only `method='password'` reaches A2 in S2; any other in-domain value (or NULL) is a terminal 404, never a password fallback — `032d`'s passkey/OTP methods extend the switch, they do not open a fallback.
- **The terminal-error exit link is live-request-aware (`032c` §8 Q7)**: `error.html`'s `Back to sign in` href is `/login?authRequestID=<id>` when a live id is in scope and is **omitted** when the id cannot resolve to a step (`terminalErrorNoExit` — bare `/login` is a 404, so a link there would loop).
- **`prompt=none` never reaches the login surface**: `CreateAuthRequest` rejects it pre-store (`login_required` alone, `invalid_request` combined), and `loginGET`/`loginPOST`/`consentGET` carry a read guard that 303s any already-written `prompt=none` row to the engine's callback — which answers `interaction_required` on the client side.
- **MFA policy is deny-closed (`032d` D14/D10)**: `mfa.FromEffective` reads the eight `mfa.*` registry keys; a missing `Effective`, an undecodable key, or the `required && !totp.enabled` misconfiguration is a terminal 500 — never a silent "MFA off". `verifyStep` interposes `enrol_totp` at A2 when the policy requires and the subject has no verified secret (021a A4), and A9b's verify view carries no backup link (codes don't exist yet).
- **The second-factor limiter is one shared bucket (`032d` §5.9)**: 10/5 min per `mfa:{tenant}‖{subject}`, spent by A4 verify, A9b confirm and A10 generate/regenerate alike; a 429 answers `Retry-After: 300` and writes nothing (no attempts, no step).
- **Backup codes are display-once behind a mandatory ack (`032d` D12/F5)**: the plaintext exists only in the generate POST response (PRG cannot carry it); `action=done` requires `ack=on` as server-side authority, and a missing ack re-renders the issued placeholder with a D29 error summary — the placeholder carries the checkbox too, because that is where the re-render lands. Codes are argon2id-hashed, single-use (`used_at`), and rejected uniformly — used-again, exhausted and never-issued are indistinguishable.
- **A4 backup mode is form state (`032d` §5.12)**: `mfa-challenge.html` carries hidden `authRequestID` + `mode` inputs (the handler reads `FormValue`, so the action's query works as a fallback), the backup view's toggle drops `mode` (a backup view never links to itself), and the mode only selects the `Verify` factor — the copy stays uniform so no oracle distinguishes the modes.

## Subcommands (composition root)

- `asmita seed-oidc-conformance -tenant <slug> ...` — directory `Provisioner` → authn `Seed` (clients + active key). The only place both modules meet.
- `asmita rotate-signing-key -tenant <slug> [-alg <alg>] [-force]` — the tenant's **OIDC** key.
- `asmita saml-sp-key -tenant <slug> [-rotate] [-force]` — the tenant's **SAML SP** key (`031` D13a): creates it (RSA + certificate) when the tenant has none, or rotates it. The SP key is created by this explicit action, never on a request path.
- **No SAML IdP-registration subcommand in M2.6** (`031` Q5): the registration is written only through `internal/saml.IDPStore.Upsert`; the admin surface lands with M5.1's console.

## Env (016 §7.9b, 023a §7.9; validated at boot, deny-closed)

| Var | Required | Default | Rule |
| --- | --- | --- | --- |
| `AUTHN_ISSUER_BASE` | to enable authn | — | public origin; unset ⇒ routes not mounted |
| `AUTHN_ISSUER_MODE` | no | `path` | `path` \| `subdomain` |
| `AUTHN_TOKEN_CRYPTO_KEY` | yes | — | base64, **exactly 32 bytes** after decode; else fatal |
| `AUTHN_SIGNING_KEY_MASTER` | yes | — | base64, 32 bytes; wraps private JWKs at rest |
| `AUTHN_LOGIN_STUB` | no | `0` | `1` enables `/login` stub (dev/conformance only) |
| `AUTHN_LOGOUT_ALLOW_INSECURE` | no | `0` | `1` permits `http` back-channel-logout URIs to loopback/private hosts (dev only) |
| `AUTHN_JWKS_CACHE_TTL` | no | `300s` | Go duration |
| `AUTHN_ACCESS_TOKEN_TTL` | no | `15m` | Go duration (feeds key-retire grace) |
| `AUTHN_REFRESH_TOKEN_TTL` | no | `720h` | Go duration |
| `AUTHN_SESSION_PURGE_INTERVAL` | no | `1h` | Go duration; `0` disables the maintenance job |
| `AUTHN_TRUSTED_PROXY_CIDRS` | no | — | CIDR list whose `X-Forwarded-For` is honoured for client IP |
| `AUTHN_LOCATION_COUNTRY_HEADER` | no | `CF-IPCountry` | header carrying the country code (only from a trusted proxy) |
| `AUTHN_LOCATION_CITY_HEADER` | no | `CF-IPCity` | header carrying the city |
| `AUTHN_DEFAULT_LOGOUT_REDIRECT_URI` | no | — | logout fallback redirect |
| `AUTHN_INSECURE` | no | `0` | `1` ⇒ `op.WithAllowInsecure()` (local only) |
| `AUTHN_WEBAUTHN_DEV_RPID` | no | — | dev-only single-RP override; honoured **only** with `AUTHN_INSECURE=1` (M2.3 `026a`; read by `cmd/asmita`, wire-up lands in `026c`) |

## Where things live

| Piece | Path |
| --- | --- |
| Route mount + config + seed/rotate/maintenance composition surface | `authn.go` |
| Cross-module contracts (`UserClaims`, `SessionReader`/`Writer`, `GlobalRevoker`, `DeviceInfo`, `LocationResolver`) | `contract/` |
| Engine wiring, callback/issuer, interceptors, logout/back-channel fan-out | `internal/provider/` |
| Tenant resolution + injected `Effective` onto ctx (`G1`/018 D4-A) | `internal/mount/` |
| Tenant token-policy keys + `FromEffective` + format guard | `internal/token/policy.go`, `internal/token/token.go` |
| Engine storage adapter (clients, auth requests, tokens, keys, introspection) | `internal/opstorage/` |
| Refresh rotation + reuse eraser (`023b`) | `internal/opstorage/rotate.go` |
| Revocation cascade + logout containment (`023c`) | `internal/opstorage/logout.go`, `internal/opstorage/sessionops.go`, `internal/provider/logout.go` |
| JWT denylist + opt-in introspection cache (`023d`) | `internal/opstorage/denylist.go`, `internal/opstorage/introspect.go` |
| Session/device/grant store + purge/PII redaction | `internal/session/` |
| WebAuthn RP-ID/scope derivation + per-tenant manager (M2.3 `026a`) | `internal/webauthn/{tenant,manager,errors}.go` |
| WebAuthn resolved posture (`PasskeyPolicy`/`FromEffective`, fail-closed defaults; `026d` adds the registry keys) | `internal/webauthn/policy.go` |
| WebAuthn credential + ceremony store, credential row mapping (M2.3 `026b`) | `internal/webauthn/{store,model}.go` |
| WebAuthn ceremony/login handler + flows (`SessionResolver`, `AuthRequestChecker` binding seams) (M2.3 `026c`) | `internal/webauthn/{handler,flows}.go` |
| Signing-key crypto (keygen, seal, rotation state machine) | `internal/keystore/` |
| JOSE allow-list (JWS algs) + format validation | `internal/jose/`, `internal/token/` |
| Issuer/slug resolution (path/subdomain) | `internal/issuer/` |
| Dev login stub (nil-Flows fallback only — `032c` D4) | `internal/loginstub/` |
| Sign-in flow surface: A1/A2/A5 handlers, PRG, origin defence, rate-limit key, buffered terminal errors (`032c` S2) | `internal/flows/{handler,signin,consent,render}.go` + `internal/flows/templates/error.html` |
| Second-factor surface: A4 challenge, A9a/A9b enrolment, A10 backup codes, view toggle, ack gate (`032d` S3) | `internal/flows/mfa.go` |
| MFA service + store + policy (`FromEffective`, 8 `mfa.*` keys, sealed TOTP, argon2id codes, in-tx audits) (`032d` S3) | `internal/mfa/` |
| Fixed-window rate limiter (login verify + SAML ACS) | `internal/ratelimit/ratelimit.go` |
| Sign-in step-machine store (`SignInStore`: state read, step/proof writes, deny-in-tx) | `internal/opstorage/signin.go` |
| Schema | `migrations/000001_authn_op.*`, `migrations/000002_authn_sessions.*`, `migrations/000003_authn_webauthn.*`, `migrations/000004_mfa.*`, `migrations/000005_saml.*`, `migrations/000006_saml_tracking.*`, `migrations/000007_saml_sp_key.*`, `migrations/000008_saml_name_id.*`, `migrations/000009_authn_signin_steps.*`, `migrations/000010_authn_mfa.*` |
| SAML SP surface — IdP store, SP builder, assertion validation, ACS/login/metadata handlers, request tracker (M2.6 `031`) | `internal/saml/{store,sp,assertion,handlers,tracker}.go` |
| SAML request ↔ auth-request correlation (`Begin`/`Claim`) | `internal/opstorage/tracker.go` |
| Import-firewall negative test | `firewall_test.go` |
| Keystore lifecycle + RLS isolation proofs | `keystore_integration_test.go` (`+integration`) |
| WebAuthn store proofs (handles, credentials, ceremonies, RLS) | `internal/webauthn/store_integration_test.go` (`+integration`) |
| WebAuthn ceremony/login proofs (virtual authenticator, binding, anti-oracle) | `internal/webauthn/ceremony_integration_test.go` (`+integration`) |
| SAML SP proofs (metadata, SP-initiated, IdP-initiated, replay, cross-tenant, tx atomicity, `goxmldsig` floor) | `internal/saml/saml_integration_test.go` (`+integration`) |
| Rotation / eraser / session-linkage / strategy / logout proofs | `internal/opstorage/*_integration_test.go` (`+integration`) |
| End-to-end OP + logout + back-channel proof | `cmd/asmita/{authn,logout}_integration_test.go` (`+integration`) |
| Sign-in step-machine proofs (mount gate, round trip, grant memory, prompt=none, deny audit, headers, PII, path prefix, rate limit, a11y markup, live-aware exit link) | `cmd/asmita/signin_integration_test.go` (`+integration`) |
| MFA proofs (migration replay/shape, service + store, flows U1–U32, e2e enrol→challenge→backup→limiter I1–I14) | `cmd/asmita/mfa_integration_test.go`, `internal/mfa/*_test.go`, `internal/flows/mfa_test.go` (`+integration`) |
