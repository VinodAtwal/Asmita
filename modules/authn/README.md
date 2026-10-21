# `authn` — module dossier

- **Milestone tasks** (MILESTONES.md): `M2.1` (OIDC OP core), `M2.2` (sessions & tokens — designs `023a`–`023d`), `M2.3` (passkeys/WebAuthn — designs `026`/`026a`/`026b`/`026c`/`026d`: RP-ID + credential/ceremony store, ceremonies/login (`026c`) + policy keys (`026d`) built), `G1` (tenant config — D4-A unification, finalized by 018) · **Status**: M2.1 + M2.2 built — `/authorize` (code + PKCE), `/oauth/token` (code/refresh), `/userinfo`, `/oauth/introspect`, `/revoke`, `/keys`, `/end_session` (+ back-channel logout), opaque **and** opt-in JWT access tokens, refresh rotation with a reuse eraser, session/device/grant store, per-tenant signing keys with rotation, in-tx authN audit; stub login (`AUTHN_LOGIN_STUB`) only. `G1` — authn registers its token-policy keys with `libs/tenantconfig` (`authn.RegisterConfig`); the OP receives an **injected** `Deps.ResolveEffective` from `cmd/asmita` (the D4-A resolver owner, 018 §4) and places the returned **`Effective`** on the request ctx (`internal/mount`); `authn.tenant_token_policy` is a projection, not the authority (017 §5.6 D4-A)
- **Owner/domain**: the OIDC provider (OpenID Provider / OAuth 2.1 AS) for Asmita — clients, authorization requests, codes, sessions, grants, access/refresh tokens, signing keys, and the discovery/JWKS/logout surface.

## Responsibilities & non-goals

- **Does**: own the `authn` schema; serve `/t/{tenant}/.well-known/openid-configuration`, `/authorize` (+ `/authorize/callback`), `/oauth/token`, `/userinfo`, `/oauth/introspect`, `/revoke`, `/keys`, `/end_session`; issue/rotate/verify tokens (opaque by default, JWT opt-in with caps); own the **session, device, grant and refresh-family** store and its maintenance job; end sessions and deliver back-channel logout; audit issue/revoke/logout/auth-failure in the same tx as the state write; expose a login interaction handler (stub in M2.1/M2.2).
- **Does not**: authenticate a human (the stub only authorizes a fixed seeded subject — passkeys M2.3, TOTP/MFA policy M2.4, full flows + attribute collection M2.5); own the directory, roles, or any other module's data; emit `authn.v1.*` events yet (reserved, not emitted — no outbox publisher); validate access tokens at the resource server (that PEP is `M3.3`, which reuses `isDenied`); ever read another module's schema — it reaches the directory only through `directory/contract`.

## Schema & data

| | |
| --- | --- |
| Schema name | `authn` (one owner: this module) |
| Tables | `clients` (per-tenant OIDC clients, hashed secrets, `backchannel_logout_uri`), `tenant_token_policy` (per-tenant allowed JOSE algs + TTLs; `access_token_format text[]`), `signing_keys` (`state` ∈ active/next/retiring/retired; sealed `private_jwk`, public `public_jwk`), `auth_requests` (+ `auth_codes`), `access_tokens` (`token_type`, `session_id`), `refresh_tokens` (hashed id, `family_id`, `generation`, `consumed_at`, `first_used_at`, `used_times`, `session_id`), `sessions` (+ `acr` since M2.3), `session_devices`, `session_clients`, `grants`, `jwt_denylist`, and (M2.3) `webauthn_users` (stable per-`(tenant,rp_id,subject)` handle), `webauthn_credentials` (per-RP credential store), `webauthn_ceremonies` (single-use server-side ceremony state; `auth_request_id` binds a login ceremony to its pending request, `026c` §8.1 #4) — every row carries `tenant_id` + `region`, RLS `FORCE` |
| Migrations | `migrations/000001_authn_op.{up,down}.sql` (OP core), `migrations/000002_authn_sessions.{up,down}.sql` (sessions/devices/grants, refresh-rotation state, `jwt_denylist`, `token_type`, back-channel URI, `access_token_format` → `text[]`), `migrations/000003_authn_webauthn.{up,down}.sql` (M2.3: `sessions.acr` + the three webauthn tables) — golang-migrate, embedded; idempotent |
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
- **Consumes**: `directory/contract` (`TenantResolver`, `Provisioner`, `Tenant`) via `cmd/asmita` injection — never directly; `audit/contract` (`AuditRecorder`); `gateway/contract` (`Route`, `PathVar`); `libs/tenancy` (role pools); `libs/tenantconfig` for its policy keys + the `Effective` type carried by the injected resolver; `libs/cache` for the opt-in introspection cache; `libs/{ids,spi}`. The config **resolution** (cache, layering, read-through) is **not** authn's: it is injected as `Deps.ResolveEffective` (018 §4).

## Events (outbox = truth)

`authn.v1.*` subjects are **reserved, not emitted** (no outbox publisher yet — §7.7/A convention); the
in-tx audit rows written on the same tx as the state write are `authn.token.issued` /
`authn.token.refresh_rotated` / `authn.token.reuse_detected` / `authn.token.revoked` /
`authn.token.policy_clamped` / `authn.session.created` / `authn.session.ended` / `authn.session.logout` /
`authn.session.revoke_denied` / `authn.grant.revoked` / `authn.logout.{skipped,delivered,delivery_failed}`
/ `authn.client.auth_failed` — metadata-only (no token/secret material, no PII).

## SPI seams used/implemented

- Uses `libs/tenancy` (`tenant_app` request pool + `system_batch` seed/rotate/purge pool + `tenant_lookup` for the resolver).
- Extensible-by-design seams (016 §7.10, `023a` §7.5): engine confined to `internal/{provider,opstorage,keystore}` behind the import firewall; token/JOSE in `internal/{jose,token}`; login via `internal/loginstub`; session-end notification via the `SessionEndNotifier` interface (`opstorage`, implemented by the provider — called only after COMMIT, nil-safe, non-blocking); location enrichment via `contract.LocationResolver` (registry); per-tenant policy in `tenant_token_policy` (projection) + the injected `Effective`.

## Dependencies

- `github.com/zitadel/oidc/v3` (v3.51.14) — OP engine, **confined to `internal/{provider,opstorage,keystore}`** by `scripts/check-boundaries.sh`.
- `github.com/go-jose/go-jose/v4` — JWK/JWS, confined to those three + `internal/jose` + `internal/token`.
- `github.com/go-webauthn/webauthn` (v0.18.2, BSD-3) — WebAuthn relying-party + credential/ceremony parsing, **confined to `internal/webauthn`** by `scripts/check-boundaries.sh`; version deliberately pinned (security-critical protocol code, small focused library).
- `github.com/medama-io/go-useragent` (v1.0.2) — user-agent parsing for device metadata (`internal/session/device.go`); small, focused, no transitive weight.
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

## Subcommands (composition root)

- `asmita seed-oidc-conformance -tenant <slug> ...` — directory `Provisioner` → authn `Seed` (clients + active key). The only place both modules meet.
- `asmita rotate-signing-key -tenant <slug> [-alg <alg>] [-force]`.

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
| Dev login stub | `internal/loginstub/` |
| Schema | `migrations/000001_authn_op.*`, `migrations/000002_authn_sessions.*`, `migrations/000003_authn_webauthn.*` |
| Import-firewall negative test | `firewall_test.go` |
| Keystore lifecycle + RLS isolation proofs | `keystore_integration_test.go` (`+integration`) |
| WebAuthn store proofs (handles, credentials, ceremonies, RLS) | `internal/webauthn/store_integration_test.go` (`+integration`) |
| WebAuthn ceremony/login proofs (virtual authenticator, binding, anti-oracle) | `internal/webauthn/ceremony_integration_test.go` (`+integration`) |
| Rotation / eraser / session-linkage / strategy / logout proofs | `internal/opstorage/*_integration_test.go` (`+integration`) |
| End-to-end OP + logout + back-channel proof | `cmd/asmita/{authn,logout}_integration_test.go` (`+integration`) |
