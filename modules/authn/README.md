# `authn` — module dossier

- **Milestone tasks** (MILESTONES.md): `M2.1` (OIDC OP core), `G1` (tenant config — D4-A unification, finalized by 018) · **Status**: M2.1 — authorize/token/userinfo, authorization code + PKCE, refresh, opaque access tokens + introspection + revocation, per-tenant signing keys with rotation, in-tx authN audit; stub login (`AUTHN_LOGIN_STUB`) only. `G1` — authn registers its token-policy keys with `libs/tenantconfig` (`authn.RegisterConfig`); the OP receives an **injected** `Deps.ResolveEffective` from `cmd/asmita` (the D4-A resolver owner, 018 §4) and places the returned **`Effective`** on the request ctx (`internal/mount`); `authn.tenant_token_policy` is a projection, not the authority (017 §5.6 D4-A)
- **Owner/domain**: the OIDC provider (OpenID Provider / OAuth 2.1 AS) for Asmita — clients, authorization requests, codes, access/refresh tokens, signing keys, and the discovery/JWKS surface.

## Responsibilities & non-goals

- **Does**: own the `authn` schema; serve `/t/{tenant}/.well-known/openid-configuration`, `/authorize` (+ `/authorize/callback`), `/oauth/token`, `/userinfo`, `/oauth/introspect`, `/revoke`, `/keys`, `/end_session`; issue/rotate/verify tokens; wrap private JWKs at rest; audit issue/revoke/auth-failure in the same tx as the state write; expose a login interaction handler (stub in M2.1).
- **Does not**: authenticate a human (the stub only authorizes a fixed seeded subject in M2.1 — passkeys M2.3, TOTP/MFA policy M2.4, full flows + attribute collection M2.5); own the directory, roles, or sessions store (M2.2); emit `authn.v1.*` events yet (reserved, not emitted in M2.1); ever read another module's schema — it reaches the directory only through `directory/contract`.

## Schema & data

| | |
| --- | --- |
| Schema name | `authn` (one owner: this module) |
| Tables | `clients` (per-tenant OIDC clients, hashed secrets), `tenant_token_policy` (per-tenant allowed JOSE algs + TTLs), `signing_keys` (`state` ∈ active/next/retiring/retired; sealed `private_jwk`, public `public_jwk`), `auth_requests` (+ `auth_codes`), `access_tokens`, `refresh_tokens` — every row carries `tenant_id` + `region`, RLS `FORCE` |
| Migrations | `migrations/000001_authn_op.{up,down}.sql` (golang-migrate, embedded; idempotent, creates roles defensively) |
| Cross-module access | *never* — the OP reads the tenant via `directory/contract.TenantResolver` (`tenant_lookup` pool), never the directory schema |

## Contracts

- **Exposes** (`contract/`): `authn.OPRoutes(cfg, Deps) []gwycontract.Route`; `authn.Seed` (clients + active signing key, system pool); `authn.RotateSigningKey` (system pool); `authn.Config`/`ConfigFromEnv`/`Enabled`; `authn.Readiness`; `authn.SeedSubject`; `contract.UserClaims` (stub in M2.1, real in M2.5).
- **Consumes**: `directory/contract` (`TenantResolver`, `Provisioner`, `Tenant`) via `cmd/asmita` injection — never directly; `audit/contract` (`AuditRecorder`); `gateway/contract` (`Route`, `PathVar`); `libs/tenancy` (role pools); `libs/tenantconfig` for its policy keys + the `Effective` type carried by the injected resolver; `libs/{ids,spi}`. The config **resolution** (cache, layering, read-through) is **not** authn's: it is injected as `Deps.ResolveEffective` (018 §4).

## Events (outbox = truth)

`authn.v1.*` subjects are **reserved, not emitted in M2.1** (no outbox publisher yet — §7.7/A convention); the in-tx audit rows (`authn.token.issued`, `authn.token.revoked`, `authn.client.auth_failed`) are written on the same tx as the state write, metadata-only (no token/secret material).

## SPI seams used/implemented

- Uses `libs/tenancy` (`tenant_app` request pool + `system_batch` seed/rotate pool; the tenant resolver runs on the separate `tenant_lookup` pool).
- Extensible-by-design seams (016 §7.10): engine confined to `internal/{provider,opstorage,keystore}` behind the import firewall; token/JOSE in `internal/{jose,token}`; login via `internal/loginstub`; per-tenant policy in `tenant_token_policy`.

## Dependencies

- `github.com/zitadel/oidc/v3` (v3.51.14) — OP engine, **confined to `internal/{provider,opstorage,keystore}`** by `scripts/check-boundaries.sh`.
- `github.com/go-jose/go-jose/v4` — JWK/JWS, confined to those three + `internal/jose` + `internal/token`.
- `github.com/jackc/pgx/v5`, `github.com/google/uuid` — driver + ids.
- `libs/tenancy`, `libs/ids`, `libs/spi`, `modules/{directory,audit,gateway}/contract`, `libs/...` via `go.work`.

## Key invariants & gotchas

- **Deny-closed**: authn routes mount only when `AUTHN_ISSUER_BASE` is set; unknown/inactive tenant ⇒ 404; no `active` signing key ⇒ `SigningKey` fails closed (`ErrNoActiveKey`).
- **Keys are never minted on the request path** — created by `system_batch` (`seed-oidc-conformance`, tenant provisioning); the request path is SELECT-only. `KeySet` returns active + `retiring`; forced rotation sets the old key `retired` immediately.
- **Import firewall (016 §7.13)**: the engine and JOSE libs may only be imported by the isolated packages; `modules/authn/firewall_test.go` negative-tests the guard.
- **In-tx audit (016 §7.11)**: token issued/revoked + client-auth-failure rows share the mutation tx; no token/secret material ever enters a row.
- **Seed is idempotent**: `Seed`/`Generate` upsert clients and install one active key without duplicating on re-run.
- **Tenant policy comes from `Effective` (`G1`, 017 §5.6 D4-A; 018 §4)**: `authn.RegisterConfig(reg, SessionDefaults{AccessTTL,RefreshTTL})` declares `authn.token.{jws_algs,jwe_algs,jwe_encs,id_token_format,access_token_format}` + `authn.session.{access_ttl,refresh_ttl}` in the shared registry (TTLs default from the authn env config). `cmd/asmita` owns resolution (cache-first `confres.Resolver`, 018) and injects it as `Deps.ResolveEffective`; `internal/mount` invokes it per request (nil-guarded) and puts the returned `Effective` on the request context; `opstorage` reads it via `token.FromEffective`. `authn.tenant_token_policy` is a **projection**, never a less-restrictive fallback. `access_token_format` is enforced: a client `access_token_type` outside the tenant's effective format is rejected at load (`ErrUnsupportedFormat`). When the resolver is nil or fails (`ok=false`), the request falls back to the projection (fail-closed: absent projection ⇒ deny).

## Subcommands (composition root)

- `asmita seed-oidc-conformance -tenant <slug> ...` — directory `Provisioner` → authn `Seed` (clients + active key). The only place both modules meet.
- `asmita rotate-signing-key -tenant <slug> [-alg <alg>] [-force]`.

## Env (016 §7.9b; validated at boot, deny-closed)

| Var | Required | Default | Rule |
| --- | --- | --- | --- |
| `AUTHN_ISSUER_BASE` | to enable authn | — | public origin; unset ⇒ routes not mounted |
| `AUTHN_ISSUER_MODE` | no | `path` | `path` \| `subdomain` |
| `AUTHN_TOKEN_CRYPTO_KEY` | yes | — | base64, **exactly 32 bytes** after decode; else fatal |
| `AUTHN_SIGNING_KEY_MASTER` | yes | — | base64, 32 bytes; wraps private JWKs at rest |
| `AUTHN_LOGIN_STUB` | no | `0` | `1` enables `/login` stub (dev/conformance only) |
| `AUTHN_JWKS_CACHE_TTL` | no | `300s` | Go duration |
| `AUTHN_ACCESS_TOKEN_TTL` | no | `15m` | Go duration (feeds key-retire grace) |
| `AUTHN_REFRESH_TOKEN_TTL` | no | `720h` | Go duration |
| `AUTHN_DEFAULT_LOGOUT_REDIRECT_URI` | no | — | logout fallback redirect |
| `AUTHN_INSECURE` | no | `0` | `1` ⇒ `op.WithAllowInsecure()` (local only) |

## Where things live

| Piece | Path |
| --- | --- |
| Route mount + config + seed/rotate composition surface | `authn.go` |
| Cross-module contract (`UserClaims`) | `contract/` |
| Engine wiring, callback/issuer, interceptors | `internal/provider/` |
| Tenant resolution + injected `Effective` onto ctx (`G1`/018 D4-A) | `internal/mount/` |
| Tenant token-policy keys + `FromEffective` | `internal/token/policy.go` |
| Engine storage adapter (clients, auth requests, tokens, keys) | `internal/opstorage/` |
| Signing-key crypto (keygen, seal, rotation state machine) | `internal/keystore/` |
| JOSE allow-list (JWS algs) + format validation | `internal/jose/`, `internal/token/` |
| Issuer/slug resolution (path/subdomain) | `internal/issuer/` |
| Dev login stub | `internal/loginstub/` |
| Schema | `migrations/000001_authn_op.*` |
| Import-firewall negative test | `firewall_test.go` |
| Keystore lifecycle + RLS isolation proofs | `keystore_integration_test.go` (`+integration`) |
| End-to-end OP round-trip proof | `cmd/asmita/authn_integration_test.go` (`+integration`) |
