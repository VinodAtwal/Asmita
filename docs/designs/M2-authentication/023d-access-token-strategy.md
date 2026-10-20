# D023d — Access-token strategy (M2.2 sub-design)

| | |
| --- | --- |
| **Status** | `APPROVED` <!-- DRAFT · IN REVIEW · APPROVED · IMPLEMENTED · SUPERSEDED · REJECTED --> |
| **Task** | M2.2 — Sessions & tokens (issue #79) |
| **Author / date** | opencode, 2026-10-17 |
| **Approved by / date** | user, 2026-10-17 |
| **Parent** | [`023-sessions-and-tokens.md`](023-sessions-and-tokens.md) — §5 shared decisions are normative |
| **Builds on** | `016` §7.4/§7.7 (opaque AT = encrypted `id:subject`; per-client `access_token_type`; tenant format policy), `023a` (`access_tokens.token_type`, `jwt_denylist`, `session_id`) |

## Why
**Problem.** `016` made **opaque** the default and already enforces that a client's
`access_token_type` lies inside the tenant's `access_token_format` — but it left two gaps. (1) There is
**no JWT path work at all**: the engine's `op.CreateJWT` (`op/token.go:145`) fires whenever
`client.AccessTokenType() == AccessTokenTypeJWT`, yet nothing caps its lifetime, nothing restricts it
to confidential clients, and a revoked JWT access token stays cryptographically valid because there is
**no denylist**. (2) Revocation of an access token has **no format awareness**, so a JWT could not be
invalidated even if one existed. **Value.** This is the third leg of M2.2: it keeps opaque (centrally
revocable) as the default for the tenant-isolation/compliance posture, and makes the **JWT opt-in safe
enough to ship** — short TTL, `jti` denylist, confidential-clients-only — so tenants with stateless
resource servers can use it without weakening revocation. **Criticality & priority:** high, now — a
naive JWT path is an *unrevocable* credential (the exact risk `016` deferred); shipping it without the
caps is worse than not shipping it. **Task id + Depends → Done when:** `023d` · `023a` → `access_token_format`
enforced with the JWT caps and denylist live; opaque stays default and revocable.

## 0. Preconditions
`023a` (`access_tokens.token_type`, `jwt_denylist`, `session_id`); parent §5.3/§5.4; `017` `Effective`
with `authn.token.{access_token_format,jwt_access_ttl,introspection_cache_ttl}`.

**Frozen engine facts (verified at `zitadel/oidc v3.51.14`):**
- Opaque AT value = **AES-256-GCM of `id:subject`** (`op.CreateBearerToken`, key `AUTHN_TOKEN_CRYPTO_KEY`);
  the DB never sees the client-visible value; `access_tokens.id` is a uuidv7.
- JWT AT is minted by `op.CreateJWT`: claims `oidc.NewAccessTokenClaims(issuer, sub, aud, exp, id, azp, skew)`
  → **`jti` = `access_tokens.id`**; signed with `storage.SigningKey` (the tenant's id_token key);
  additional claims come from the optional `CanGetPrivateClaimsFromRequest` hook.
- Both **introspection** and **userinfo** resolve `tokenID` to the opaque id (decrypt) or the JWT
  `jti` (`AccessTokenClaims.JWTID`) before calling `SetIntrospectionFromToken`/`SetUserinfoFromToken` —
  verifying the JWT signature themselves first (`op/userinfo.go`: `SetUserinfoFromToken` call at `:42`,
  `getTokenIDAndSubject` at `:91`; `op/token_intospection.go`: `getTokenIDAndSubject` call at `:41`).
  **So one denylist check inside those storage methods covers both formats.** *(Line refs corrected per
  round-3 m2 → round-4 MINOR-1: the round-3 refs `:19`/`:42` were themselves wrong — `:19` is blank and
  the `SetUserinfoFromToken` call is `:42`.)*
- `token.Format` (`internal/token/token.go:72-75`) already rejects a client `access_token_type` outside
  the tenant's effective format (`ErrUnsupportedFormat`).

## 1. Scope
**In:** JWT opt-in hardening (TTL cap ≤ 5 min, confidential-clients-only, private claims `sid`),
`jti` denylist enforcement (introspection + userinfo), denylist insertion on revoke/erase (with `023c`),
`access_tokens.token_type` stamping, opaque-default guarantee, optional introspection cache
(bounded, **off by default**), config keys, fail-closed rules.
**Out:** PEP-side JWT validation (`M3.3`); DPoP/mTLS sender-constraining (`016` Q13 seam);
introspection **metrics** (`M6.5`); a public JWKS-for-AT distinction (JWT ATs use the same id_token keys).

## 2. Fit in the global picture
`modules/authn/internal/opstorage` (+ `internal/token` for the format guard). `M3.3`'s PEP will reuse the
denylist check; `M6` rehearses key rotation over the JWT path.

## 3. Options considered

| Decision | Options | Chosen | Why |
| --- | --- | --- | --- |
| Default format | (a) keep opaque · (b) switch to JWT · (c) per-client either | **(a)** + (c) opt-in | user Q3 = B: ship JWT **opt-in**, opaque stays the fail-closed default (`016` posture) |
| JWT revocability without PoP | (a) **short TTL + `jti` denylist** · (b) TTL only · (c) block JWT until DPoP exists | **(a)** — Q3b | (b) leaves a ≤TTL blind spot with no lever; (c) contradicts Q3 = B; (a) is the documented vendor compromise |
| JWT TTL | (a) same as opaque (15 m) · (b) **≤ 5 m hard cap** · (c) tenant-free | **(b)** — Q3b | the denylist is best-effort across replicas; a short TTL is the primary bound |
| Who may use JWT | (a) any client · (b) **confidential clients only (web + secret)** | **(b)** — Q3b | public clients (`spa`/`native`) cannot keep a token secret and can't be the audience of a centrally-revocable design |
| Denylist key | (a) whole token hash · (b) **`jti` (`access_tokens.id`)** | **(b)** | the engine already exposes `jti` = our id; bounded, pruned at `exp` |
| Introspection cache | (a) none · (b) **opt-in, default off, ≤60 s, invalidated on revoke** · (c) always on | **(b)** | default-off means **zero** stale-allow window unless an operator opts in; (c) bakes in a distributed-invalidation problem we don't need yet |

## 4. Reasoning & best practices
The research note is explicit: *"Opaque default provides strongest revocability with minimal
complexity; JWT opt-in is viable with disciplined TTLs, sender-constraining, and revocation controls"*
(Axis 4). We ship the disciplined TTL + denylist + confidential-only subset and **reserve** the
sender-constraining that RFC 9700 §4.14.2 prefers (`016` Q13). Defaulting the introspection cache off
avoids the "stale allow" window entirely (RFC 7662 warns against caching beyond `exp`; the research
note quantifies the residual). This keeps opaque the posture for the multi-tenant/compliance part
while giving integrators the stateless option explicitly.

## 5. Standards adherence
RFC 9700 §4.14.2 (short-lived access tokens; binding-or-rotation is about *refresh* — AT revocation
handled by denylist); RFC 7662 §2.2 (introspection; cache never beyond `exp`); RFC 9068 (JWT Profile
for OAuth 2.0 Access Tokens — the profile for this artifact); RFC 7519 (`jti`, `exp`,
`iss`, `aud`, `azp`); RFC 7515/7517 (JWS/JWKS — reuses the id_token key set); RFC 9449 reserved.
Honest gaps: no DPoP/mTLS in M2.2 (documented; TTL+denylist is the interim bound); introspection cache
invalidation is per-replica when the in-memory provider is used (hence default off); **no `at+jwt`
`typ`** — the pinned engine signs JWT ATs with `SignerFromKey` which hard-codes
`WithType("JWT")` (`op/signer.go:24`), the *same* signer and `kid` set as id_tokens, so an AT and an
id_token are not `typ`-distinguishable (see vector 9).

## 6. Attack vectors
| # | Vector | Mitigation |
| --- | --- | --- |
| 1 | Revoked JWT AT still accepted stateless | `jti` denylist check at introspection/userinfo now; **PEP check is `M3.3`'s MUST** — until then JWT is confidential-clients-only and TTL-capped |
| 2 | Long-lived JWT outliving a logout | hard TTL cap 5 m + deny-list insert on every session end/revoke |
| 3 | Public client requests JWT | rejected at client load (`ErrUnsupportedFormat`-family) |
| 4 | Unbounded denylist growth | rows pruned at `exp` (`023a` `Purge`) |
| 5 | Tenant requests JWT but policy says opaque | client type outside `Effective.access_token_format` ⇒ reject (fail-closed, `016` behavior) |
| 6 | Cache serving a revoked token as active | cache **off by default**; when on, TTL ≤60 s and write-through delete on revoke; never beyond `exp` |
| 7 | Enforcing cap silently mis-issues 15 m JWTs | cap is applied **and** a `slog` warning + audit `authn.token.policy_clamped` records the clamp |
| 8 | Cross-tenant `jti` collision | `jwt_denylist` PK is `(tenant_id, jti)`; checks are tenant-scoped |
| 9 | **Token confusion / confused deputy** — a JWT AT and an id_token are both `typ: JWT`, same `iss`/`aud`/`sub`/`client_id`, same signing key/`kid` (MJ-7). A resource server that accepts either could be fed an id_token as an AT, or a client could replay an AT where an id_token is expected | M2.2 cannot set `at+jwt` `typ` (engine hard-codes `JWT`); mitigation is contractual + structural: JWT ATs carry `jti` and (via `CanGetPrivateClaimsFromRequest`) `sid`, while id_tokens carry `sid`/`nonce`/`auth_time` and no `jti` — integrators **MUST** validate `aud`/`exp` and **MUST NOT** accept an AT where an id_token is expected; the PEP's AT-only validation is `M3.3`. A distinct AT signer/`typ` is recorded as a later hardening item |

## 7. Detailed design

### 7.1 Package layout
```
modules/authn/internal/token/token.go            // Format guard: jwt ⇒ confidential client + TTL source
modules/authn/internal/opstorage/token.go        // stamp token_type; JWT TTL; jti denylist on issue/revoke
modules/authn/internal/opstorage/models.go       // tenantPolicy.accessTokenFormat string -> []string
modules/authn/internal/opstorage/denylist.go     // IsDenied/Deny/Cache (new)
modules/authn/internal/opstorage/introspect.go   // (if split) cached introspection (new)
modules/authn/internal/opstorage/token_jwt_test.go, denylist_test.go, token_test.go
```
No new dependency (uses `libs/cache` seam already shipped in G1/`018`).

**Go/storage touchpoints for the set widening (critic MJ-5, round 3 M2)** — the `017` registry already
decodes string sets (`libs/tenantconfig` `Strings`; `subsetOrWithin`/`narrowWithin` handle `[]string` at
`resolve.go:173-188,249-263`), so no lib change is needed; these are the concrete edits:
1. **Registry registration** — `modules/authn/internal/token/policy.go` `RegisterConfig` (called from
   `modules/authn/authn.go:42` — **not** `internal/confres`): register
    `authn.token.access_token_format` as `tenantconfig.Strings` (closed set ⊆ `{opaque,jwt}`), default
    `["opaque"]`. Replace the current `decodeString`/`validateFormat`/default-`"opaque"` declaration
    (`policy.go:98`, `KeyAccessTokenFormat`).
 2. **Effective mapping** — `internal/token/policy.go` `FromEffective` (`policy.go:149-152`, the
    `e.Policy(KeyAccessTokenFormat)` read) currently asserts the key as a `string`; change to a
    `[]string` (set) read. (`register`+`FromEffective` are one file, `policy.go` — 155 lines total, so
    any `:160+` ref is out of range; round-4 MINOR-2.)
3. **`internal/token/token.go`**: `TenantPolicy.AccessTokenFormat` changes `string` → `[]string`; the
   guard `token.go:72-75` becomes a **membership** test (`slices.Contains(tenantFormats, clientType)`)
   instead of an equality test; keep `ErrUnsupportedFormat` for "client type not in the tenant set".
4. **DTO read** — `opstorage/client.go:52-56` (`SELECT … access_token_format … .Scan(&p.accessTokenFormat…)`)
   **and** `opstorage/models.go:239` (`tenantPolicy.accessTokenFormat string`) both change to `[]string`;
   the read maps the `text[]` column (see `023a` §7.4 ALTER).
5. **DDL**: `023a` §7.4 widens `authn.tenant_token_policy.access_token_format` to `text[]` (idempotent
   up/down) — the scalar column is superseded.
6. **Tests** — `internal/token/token_test.go:37` compiles against the slice type; add table cases for
  `{opaque,jwt}` (jwt allowed) and `{jwt}` (opaque client rejected). **Existing fixtures must change**
  (round-3 M2; completed round-4 MINOR-3; confres refs completed round-5 MINOR-3):
  `cmd/asmita/tenantconfig_integration_test.go:120,171,237,272`
  (currently write the key as a JSON **string** `"jws"` — `:237` is the loop body `for _, v := range
  []string{"jws","opaque"}` at `:236`), `cmd/asmita/confres_integration_test.go:252,267,276,285,293`
  (`:252` builder body, `:267` `e.putConfig(t, configBody("jws"))` → `"jwt"`, `:276` `got != "jws"`,
  `:285` `configBody("opaque")`, `:293` `got != "opaque"`), and
  `modules/directory/tenantconfig_integration_test.go:252,254` (`"jws"`/`"opaque"`)
  must become JSON **arrays** of `"opaque"`/`"jwt"` (note `"jws"` **is not** a member of the closed set
  and must be replaced by `"jwt"`).

### 7.2 Format selection (fail-closed, per tenant × per client)
At client load / token issuance:
```
tenantFormats := Effective["authn.token.access_token_format"]   // SET ⊆ {opaque,jwt}; default {opaque}
clientType    := clients.access_token_type                       // opaque | jwt
if clientType not in tenantFormats                           -> ErrUnsupportedFormat   (016, existing)
if clientType == "jwt":
    if client.app_type not confidential (web w/ secret)      -> ErrUnsupportedFormat   (NEW: public clients may not use JWT)
    ttl = Effective["authn.token.jwt_access_ttl"]            // default 5m
    if ttl <= 0 || ttl > 5m: ttl = 5m; log warn; audit "authn.token.policy_clamped"
else:
    ttl = Effective["authn.session.access_ttl"]              // default 15m
```
Opaque stays the default **because** `authn.token.access_token_format` defaults to the set `{opaque}`:
a tenant that never sets it can never issue a JWT (`jwt ∉ {opaque}`), and a client that declares `jwt`
under an opaque-only tenant is rejected. A tenant that opts in sets `{opaque,jwt}` and only its
**confidential** clients that declare `jwt` get JWT — everything else stays opaque. `{jwt}` means
JWT-only (opaque clients rejected). This is the fail-closed direction and the per-client opt-in the
scalar `016` key could not express.

> **Resolved (critic M2, 2026-10-17).** The key is widened to a **set** per parent §8.1 #6 (user
> decision) — the scalar `opaque|jwt` from `016`/`017` could not express per-client opt-in. `016` and
> the `017` registry note this amendment.

### 7.3 Issuance (stamp the format; travel with the session)
`insertAccessToken` records `token_type = <resolved format>` and `session_id`, and uses the TTL from
§7.2. For JWT, implement `CanGetPrivateClaimsFromRequest`:
```go
func (s *Storage) GetPrivateClaimsFromRequest(ctx context.Context, req op.TokenRequest, scopes []string) (map[string]any, error) {
    // add the session anchor so a resource server can correlate (never a secret)
    if sid, _ := sessionIDFromRequest(s, ctx, req); sid != "" { return map[string]any{"sid": sid}, nil }
    return map[string]any{}, nil
}
```
(JWT AT `jti` is set by the engine to `access_tokens.id`; we do not add it ourselves.)

> **Note (critic mn-5, round 2 — 2026-10-17).** The engine uses `CanGetPrivateClaimsFromRequest` as an
> **exclusive-or**, not an addition: `op/token.go:164-171` calls the request hook **instead of**
> `GetPrivateClaimsFromScopes` (`opstorage/userinfo.go:45-67`) when `req != nil`. So on the JWT-AT path
> the private claims change from today's `{"sub": userID}` to `{"sid": sid}` — no loss, because `sub`
> is a *standard* claim set independently by `NewAccessTokenClaims` (`oidc/token.go:107-122`). The
> existing `GetPrivateClaimsFromScopes` comment ("feeds JWT access tokens") is now **stale for this
> path** (the engine already passes `removeUserinfoScopes`, stripping profile/email/address/phone,
> `op/token.go:269-283`) — fix the comment and assert `{"sid": …}` in a JWT decode test.

> **Note (critic mn-8, round 2 — 2026-10-17).** `sessionIDFromRequest(req)` needs the session id off
> the request; `op.TokenRequest` exposes no request id, so on the **refresh** grant it must come from
> our own `refreshTokenRow` (which therefore needs a `session_id` field — see `023c` §7.2 / `023a`
> §7.6), and on the **code** grant from the stored auth request. State the type assertion explicitly;
> the `refreshTokenRow` struct lives in `opstorage/models.go` (now listed in §7.1).

> **Correction (critic round-3 M4, 2026-10-17; amended round-4 MAJOR-1; param widened round-5
> MAJOR-1).** `sessionIDFromRequest` is **not** an undefined helper — it is the `023c` §7.2
> `sessionIDForAuthRequest` (one implementation, defined there):
> `func sessionIDFromRequest(s *Storage, ctx context.Context, req op.TokenRequest) (string, error)`
> delegates to it. The parameter is **`op.TokenRequest`**, not `op.IDTokenRequest`: the engine's
> private-claims hook hands over a `op.TokenRequest` (`op/storage.go:157`), and `TokenRequest`
> (`op/token.go:17-21`) is a **subset** of `IDTokenRequest` (`op/token.go:192-198`, which adds
> `GetAMR/GetAuthTime/GetClientID`) — so an `op.TokenRequest` value is **not assignable** to an
> `op.IDTokenRequest` parameter (compile error), whereas the reverse is. The helper only type-switches
> on our concrete rows, so it needs neither method set beyond the shared ones. Both `authRequestRow`
> (not `AuthRequest` — round-4 MAJOR-1) and `refreshTokenRow` carry `sessionID string` (mapped from
> the `session_id` column). §7.3's call becomes
> `if sid, _ := sessionIDFromRequest(s, ctx, req); sid != ""`.

### 7.4 Denylist (`internal/opstorage/denylist.go`)
```sql
-- insert (called from 023c cascade on revoke and from the 023b eraser)
INSERT INTO authn.jwt_denylist (tenant_id, region, jti, subject, expires_at, reason)
VALUES ($1,$2,$3,$4,$5,$6) ON CONFLICT (tenant_id, jti) DO NOTHING;

-- check (cheap PK lookup; only reached for revoked/expired candidate tokens)
SELECT 1 FROM authn.jwt_denylist
 WHERE tenant_id = $1 AND jti = $2 AND expires_at > now();
```
Enforcement — one shared helper used by **both** storage methods (which the engine reaches for opaque
*and* JWT, §0):
```go
// in SetIntrospectionFromToken AND SetUserinfoFromToken, before returning active claims:
if denied, err := s.isDenied(ctx, tenant, tokenID); err != nil { return err } else if denied { return notFound }
```
plus the existing `NOT revoked` predicate. **Opaque path is unchanged** (its `revoked = true` already
lands); the denylist check is a no-op for opaque ids (no rows) but guards the JWT path.

### 7.5 Introspection cache (opt-in, **default off**)
- Gated by `authn.token.introspection_cache_ttl` (default `0` = disabled; max `60s`).
- Key `authn:introspect:{tenant}:{tokenID}`; value = the resolved `active` claims for **positive**
  results only; TTL = `min(configured, exp-now)`; deny-closed on any cache error (fall through to DB).
- Invalidated write-through on `/revoke`, session end, and the eraser (delete key). With the in-memory
  provider (`G1` default) invalidation is **per-replica**, so staleness ≤ TTL — which is why the default
  is off and the TTL is short when enabled. Redis provider ⇒ shared invalidation.
- Never caches a token past its `exp` (RFC 7662).

### 7.6 Config keys (already in parent §5.3; restated with fail-closed behaviour)
`authn.token.access_token_format` (`{opaque}` set), `authn.token.jwt_access_ttl` (5m, **cap 5m**,
clamp+warn), `authn.token.introspection_cache_ttl` (`0`, `0..=60s`). All unset/unreadable ⇒ the default
above and the **most restrictive** consistent value.

### 7.7 Same-change docs
`modules/authn/README.md` (JWT opt-in preconditions, TTL cap, denylist, cache), parent §5.3 cross-ref,
`docs/STRUCTURE.md` (no new dep; `libs/cache` already listed). **Existing test fixtures must be updated
in the same change (round-3 M2; completed round-4 MINOR-3; confres refs completed round-5 MINOR-3):** `cmd/asmita/tenantconfig_integration_test.go:120,171,237,272`
(the `:237` write is inside the `:236` loop),
`cmd/asmita/confres_integration_test.go:252,267,276,285,293`, `modules/directory/tenantconfig_integration_test.go:252,254`
— the `authn.token.access_token_format` value changes from a JSON string (`"jws"`) to a JSON array
(`["opaque"]`/`["jwt"]`), and `"jws"` is not a member of the closed set (use `"jwt"`).

## 8. Test plan (enumerated)
Unit:
1. Tenant `{opaque}` + client `jwt` ⇒ `ErrUnsupportedFormat` (fail-closed). Tenant `{opaque,jwt}` +
   confidential client `jwt` ⇒ allowed; tenant `{jwt}` + client `opaque` ⇒ rejected (set membership,
   MJ-5).
2. Tenant `{opaque,jwt}` or `{jwt}` + **public** client (`spa`/`native`) requesting `jwt` ⇒ rejected.
3. Tenant `jwt` + confidential client ⇒ issues a JWT; `access_tokens.token_type='jwt'`; claims carry
   `iss`/`sub`/`aud`/`azp`/`exp`/`jti`/`sid`; **no** `nonce`.
4. `jwt_access_ttl` unset ⇒ 5m; set to `1h` ⇒ clamped to 5m + `authn.token.policy_clamped` audit row;
   set to `60` (seconds) ⇒ 60 s.
5. Opaque default: tenant unset ⇒ opaque issued; opaque value decrypts to `id:subject`; `token_type='opaque'`.
6. Denylist: `Deny(jti)` then `SetIntrospectionFromToken` for a JWT with that `jti` ⇒ inactive; the same
   for `SetUserinfoFromToken` ⇒ not found; an **opaque** token with the same id is unaffected.
7. Denylist prune: rows with `expires_at < now()` are removed by `Purge` and no longer deny.
8. Cache (enabled): second introspection is served from cache; `Deny` then delete ⇒ next call denies;
   `introspection_cache_ttl=0` ⇒ cache never used; TTL never exceeds `exp-now`.
Integration (`-tags=integration`):
9. `TestJWTRevocationEndToEnd` — issue a JWT AT (confidential client, tenant jwt) → introspection
   `active:true` → revoke the session → denylist row exists → introspection `active:false`.
10. `TestOpaqueStaysRevocable` — opaque default unaffected by the JWT changes; revoke ⇒ `active:false`
    via the existing `revoked` flag (regression guard for `016`).
11. `TestIntrospectionCacheOffByDefault` — with the key unset, no cache reads occur (assert via the
    cache stub) and revocation is immediately visible.

## 9. Verify commands
```
make check
make test-integration
```
Record exit status + result in §11.

## 10. Consequences & rollback
Adds denylist writes on revocation paths and an optional cache read; the token hot path is otherwise
unchanged for the default (opaque) tenant. Rollback: set `authn.token.access_token_format={opaque}`
(tenant cannot issue JWT), `introspection_cache_ttl=0` (no cache); `000002.down` narrows
`tenant_token_policy.access_token_format` back to `text` and drops `token_type`/`jwt_denylist`
(denylist enforcement disappears — acceptable only as a full revert to `016`).

### 8.1 Implementation deviations (recorded at close, 2026-10-20)

Behaviours and contracts are as approved; the items below are literal choices the spec left open.

| # | Deviation | Why |
| --- | --- | --- |
| D1 | `authn.token.access_token_format` is decoded/validated as a JSON **array** ⊆ `{opaque,jwt}` via `tenantconfig.Strings` + `validateFormats`; `TenantPolicy.AccessTokenFormat []string`. `"jws"` is **not** a member — fixtures and clients must use `"jwt"`. | §7.1 widened the key to a set; the literal JSON form (array vs `{opaque,jwt}` string) and the closed-set spelling were left to the implementer. Matches the DDL `text[]` (`023a` MJ-5). |
| D2 | `ClientPolicy.Confidential` is derived as `app_type == "web" && hasSecret()` and carried into `token.Validate`; a **public** client (`spa`/`native`) requesting `jwt` is rejected. | §7.2 requires "confidential clients only" but the schema has no `confidential` column — the flag is derived from `app_type` + secret presence, which is the durable definition. |
| D3 | `jwt_access_ttl` is resolved through `accessTokenTTL` inside `insertAccessToken`, so the `exp` the engine stamps on the JWT is already clamped; `ClampJWTAccessTTL` returns a `clamped` bool used for the slog warning + `authn.token.policy_clamped` audit row. | The cap must apply to the value the engine signs (`CreateJWT` uses the `exp` our storage returns); enforcing it in the composer alone would let the engine exceed it. |
| D4 | The introspection cache key is `authn:introspect:{tenant}:{tokenID}`, **positive-only**, never past `exp`, TTL capped at 60 s (`maxIntrospectionCacheTTL`); `introspection_cache_ttl` default **0 = off** (the `TTLFromEffective` zero-fallback must be 0, so "unset" and "off" coincide). | §7.5 fixed the positivity/TTL bounds but not the key shape; the 0 default is what makes "off by default" enforceable through the shared TTL helper. |
| D5 | Cache invalidation is a **write-through delete before COMMIT** from `denylistSessionTokens` / `revokeAccessTokens` (both now `*Storage` methods using `RETURNING jti`/`RETURNING id`). | Deletion before commit is fail-safe and idempotent (a rollback re-populates cache on the next read); doing it after commit would race the expiry window on any error path. `revokeRefreshTokens` stays a free function (refresh tokens are never cached). |
| D6 | `opstorage.Deps.Cache` / `authn.Deps.Cache` are optional; `cmd/asmita` passes its `cacheStore`. A caller passing a typed-nil implementation is a caller bug (nil **interface** disables the cache). | Keeps `023d` free of a hard cache dependency for the default (off) path; documented so the typed-nil trap is explicit. |

## 11. Verify record

**Verified 2026-10-20** (opencode, M2.2 build closeout; after the independent `implementation-critic` round — verdict *APPROVED WITH CHANGES*, all in-scope corrections applied).

| Command | Result |
| --- | --- |
| `make check` | **exit 0**, all packages green |
| `make test-integration` (`-tags=integration -p 1`) | **exit 0**, all packages green |

Evidence against the §8 plan:

| §8 # | Test | Kind | Result |
| --- | --- | --- | --- |
| 1 | `TestValidateAccessTokenFormatSet`, `TestAccessTokenFormatSetValidated` | unit | pass |
| 2 | `TestValidateAccessTokenFormatSet` (public client + `jwt` ⇒ rejected) | unit | pass |
| 3 | `TestGetPrivateClaimsFromRequestSid`, `TestGetPrivateClaimsFromRequestNoSession` (engine passes `sub`/`jti` itself; `sid` is our contribution); `TestJWTRevocationEndToEnd` asserts `token_type='jwt'` | unit + integration | pass |
| 4 | `TestJWTAccessTTLDefault`, `TestJWTAccessTTLClampedAndAudited` (+integration, asserts the `authn.token.policy_clamped` row); `TestClampJWTAccessTTL` (unset→5m, 1h→5m, 60s→60s) | unit + integration | pass |
| 5 | `TestOpaqueStaysRevocable` (`token_type='opaque'`) | integration | pass |
| 6 | `TestJWTDenylistEnforcedBothPaths` (introspection inactive + userinfo not found); opaque insert-side unaffected asserted by `denylistCount == 0` in `TestOpaqueStaysRevocable` | integration | pass |
| 7 | `TestPurgeRedactsAndDeletes` (`internal/session`, stale `jwt_denylist` pruned + no longer denies) | integration | pass |
| 8 | `TestIntrospectionCacheDisabled`, `TestIntrospectionCacheEnabled`, `TestIntrospectionCacheScopeAndExpiry`, `TestIntrospectionCacheTTLNeverPastExp`, `TestIntrospectionCacheTTLClamped`, `TestDropIntrospection` | unit | pass |
| 9 | `TestJWTRevocationEndToEnd` | integration | pass |
| 10 | `TestOpaqueStaysRevocable` | integration | pass |
| 11 | `TestIntrospectionCacheOffByDefault` (stub proves zero cache reads) | integration | pass |
| §7.5 ext | `TestIntrospectionCacheEnabledInvalidated` (deny → delete → next call denies) | integration | pass |

Unit `internal/opstorage/{strategy_test,introspect_test}.go`,
`internal/token/{token_test,policy_test}.go`; integration
`internal/opstorage/strategy_integration_test.go`.

## 12. Grill verdict
Round 1 `design-critic` = REWORK; see `023` §9. Fix here: **M2** flagged in §7.2 (scalar key cannot
express per-client opt-in) → parent §8.1 #6 (**user decision**). Remaining open items were parent §8.1 — **all resolved 2026-10-17.**

Round 2 `design-critic` = REWORK; see `023` §9 (round-2). Fixes applied here: **MJ-5** (Go/storage
touchpoints for the format **set**: registry `Strings`, `TenantPolicy`/`models.go` slice, DDL ALTER,
tests — §7.1/§7.2/§7.6/§8), **MJ-7** (RFC 9068 + token-confusion vector 9 — §5/§6), **mn-3** (cache
TTL 10s→60s — §2/§6), **mn-4** (`op/userinfo.go` line refs — §0), **mn-5**
(`CanGetPrivateClaimsFromRequest` is exclusive-or, `sub` lossless, stale comment — §7.3), **mn-8**
(`sessionIDFromRequest` source on refresh/code grant; `refreshTokenRow.session_id`; `models.go` — §7.3).

Round 3 `design-critic` = REWORK; see `023` §9 (round-3). Fixes applied here: **M2** (MJ-5 touchpoints
completed — registration is `internal/token/policy.go` `RegisterConfig` + `FromEffective`, the DTO read
is `opstorage/client.go:52-56`, and the three existing integration-test fixtures are named — §7.1/§7.7),
**M4** (`sessionIDFromRequest` now defined as the `023c` §7.2 helper with a fixed signature — §7.3),
**m2** (`op/userinfo.go` line refs corrected to `:19`/`:91` — §0).

Round 4 `design-critic` = REWORK; see `023` §9 (round-4). Fixes applied here: **MINOR-1** (`op/userinfo.go`
refs corrected again — `SetUserinfoFromToken` call at `:42` not `:19`; `token_intospection.go` `:41`; §0),
**MINOR-2** (`policy.go` refs corrected — declaration `:98`, `FromEffective` read `:149-152`; §7.1),
**MINOR-3** (fixture list gains `tenantconfig_integration_test.go:237`, inside the `:236` loop; §7.1/§7.7).

Round 5 `design-critic` = REWORK; see `023` §9 (round-5). Fixes applied here: **MAJOR-1**
(`sessionIDFromRequest`/`sessionIDForAuthRequest` parameter corrected to `op.TokenRequest` — the engine's
`CanGetPrivateClaimsFromRequest` passes an `op.TokenRequest` (`op/storage.go:157`), a subset of
`op.IDTokenRequest`, so the round-4 signature would not compile; §0/§7.3), **MINOR-3** (confres fixture
refs completed — `:267`/`:285`/`:293` in addition to `:252`/`:276`; §7.1/§7.7), **MINOR-4** (html §7.3
note still said bare `AuthRequest` — fixed), **MINOR-7** (`op.CreateJWT` span `op/token.go:145`, not
`142-187`; §0).

Round 6 `design-critic` = **APPROVED WITH CHANGES**; see `023` §9 (round-6). No round-6 change was
required **in this doc** — the round-6 findings landed in `023c` §7.3b (`SessionEnded` tenant type),
`023a` §7.6 (grant trio), `023c` §7.2/§7.3 (nullable `session_id`, eraser "mirrors"), `023` §5.3, and
`023b` §7.3 (stale refs).

Round 7 `design-critic` = **APPROVED WITH CHANGES**; see `023` §9 (round-7). No change in this doc —
the label fix above landed in `023`/`023b`/`023d` records and the html companions.

## 13. Approval record
| Date | Who | Decision | Evidence |
| --- | --- | --- | --- |
| 2026-10-17 | opencode | DRAFT written (research Axis 4 + verified engine `CreateJWT`/`getTokenIDAndSubject`) | this doc |
| 2026-10-17 | user | Q3 = B (ship JWT opt-in), Q3b (TTL cap + denylist + confidential-only) | parent §8 |
| 2026-10-17 | user | **Status → `APPROVED`** — sub-design approved with parent `023` (two consecutive clean rounds 9, 10) | parent `023` §10 |
