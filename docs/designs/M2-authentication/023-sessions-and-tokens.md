# D023 — Sessions & tokens (M2.2 umbrella)

| | |
| --- | --- |
| **Status** | `APPROVED` <!-- DRAFT · IN REVIEW · APPROVED · IMPLEMENTED · SUPERSEDED · REJECTED --> |
| **Task** | M2.2 — Sessions & tokens: short-lived access, expiring refresh, revocation, all-sessions logout (issue #79) |
| **Author / date** | opencode, 2026-10-17 |
| **Approved by / date** | user, 2026-10-17 |
| **Supersedes / superseded by** | — (extends `016`; consumed by `022b` B8/B9, `M2.7`, `M3.3`) |
| **Sub-designs** | [`023a`](023a-session-model.md) · [`023b`](023b-refresh-rotation.md) · [`023c`](023c-revocation-and-logout.md) · [`023d`](023d-access-token-strategy.md) |

> **One-line shape.** Make the login **session a first-class, listable, revocable record** in the
> `authn` schema, enforce **rotate-on-use refresh with family/lineage reuse detection**, expose the
> **full revocation + logout surface** (RFC 7009, RP-initiated, back-channel, all-sessions), keep
> **opaque access tokens as the default** with a **constrained JWT opt-in**, and feed the approved
> self-service **B8/B9** surfaces with PII-minimised device metadata.

---

## Why We're Building This

### Problem statement
`016` shipped the OIDC OP core and deliberately stopped at the *minimum* the engine requires: access,
ID and refresh tokens that round-trip, one signing key, opaque access tokens, and a token-policy
mirror. It **has no login session**: `016` §160 defers "sessions & token lifecycle beyond the OP core
(lists, all-sessions logout, cross-device revoke…)" to M2.2, and §153–154 record that M2.1 implements
"only the minimum refresh rotation + revocation + introspection the OP core requires". Concretely, in
the system today the `authn.refresh_tokens` table has a `parent_id` lineage column but **no family /
generation / reuse-detection semantics**, there is **no way to enumerate a user's sessions**, no
"sign out everywhere", no way for a user to revoke one device, and no propagation of a session end to
the relying parties. The approved self-service wireframes (`022b` B8 sessions, B9 connected apps)
describe exactly these surfaces and have **no owner** until M2.2.

### Value
M2.2 turns the OP core into a **session-managed** OP. It gives (1) the user a real security-posture
surface — see and terminate sessions and app grants; (2) the operator a real incident lever — revoke a
user everywhere; (3) the platform the **session anchor** every later authN task consumes: passkeys and
MFA enroll into sessions (`M2.3`/`M2.4`), registration/login render against them (`M2.5`), the
authN audit taxonomy and PII boundary build on them (`M2.7`), and the JWKS/rotation drill exercises
them (`M2.8`). It directly feeds **Part 3's proof gate** ("OIDC login round-trip with passkey + MFA by
tenant policy" — you cannot prove "by tenant policy" without a session that carries AAL/AMR and an
enforced idle/absolute lifetime) and the **Part 4 PEP** (`M3.3` validates tokens that M2.2 makes
revocable).

### Criticality & Priority
**Critical, now.** Blast radius if absent or wrong is severe and *security-shaped*: a refresh token
that can be replayed undetected is a durable account takeover; a "sign out" that silently fails to
propagate leaves a live session on a stolen device; a session list that leaks IP/UA/location to the
wrong principal or retains them forever is a GDPR exposure. It is the **first task of Part 3 after
the OP core**, on the critical path to M3/M5. **Task id + Depends → Done when:** `M2.2` ·
`M2.1` → *sessions listable/revocable; refresh rotation enforced*. Design is split (per AGENTS
"split large designs") into this umbrella + four grillable sub-designs; it is `product` work, **now**,
not infra.

---

## 0. Read-first / preconditions (frozen facts this design builds on)

- **`016` (M2.1, APPROVED + `[x]`)** fixed: `authn` is a firewalled module (`ARCH` firewall — `authn`
  never imports `zitadel/oidc` outside `opstorage`/`provider`/`mount`); `op.Storage` is implemented in
  `internal/opstorage`; the OP state tables are `clients`, `auth_requests`, `auth_codes`,
  `access_tokens`, `refresh_tokens`, `signing_keys`, `tenant_token_policy` (migration
  `000001_authn_op`); opaque access tokens are the default; `refresh_tokens.parent_id` exists (lineage
  column, no FK); `CreateAccessAndRefreshTokens` returns the refresh value and "rotation invalidates
  the prior row when `currentRefreshToken != ''`" (`016` §7.4) — **M2.2 makes that rotation strict and
  reuse-aware**; `authn` writes **in-tx audit** via `auditcontract.Recorder.RecordAudit(ctx, tx, Entry)`
  on the mutation tx (`016` §7.11). Per-tenant token policy (`access_token_format`, TTLs, algs) is a
  **projection** of `directory.tenant_config` (`017` §5.6 D4-A) — `Effective` is the authority.
- **`017`/`G1` (APPROVED + `[x]`)** fixed the config model: `libs/tenantconfig` registry + profiles +
  fail-closed `Effective`; `authn` already registers and reads `authn.session.access_ttl`,
  `authn.session.refresh_ttl`, `authn.token.access_token_format`, `authn.token.id_token_format`, and the
  JWS/JWE algorithm keys (`internal/token/policy.go` `RegisterConfig`); `token.SessionDefaults`/
  `TTLFromEffective` are wired into `opstorage`. New M2.2 keys (§5.3) join the same registry.

  > **Correction (critic round-3 M3, 2026-10-17).** An earlier draft claimed `authn.session.id_ttl` was
  > an existing registered key. It is **not**: `RegisterConfig` (`policy.go:88-112`) registers
  > `jws_algs`/`jwe_algs`/`jwe_encs`/`id_token_format`/`access_token_format`/`access_ttl`/`refresh_ttl`
  > only. The id_token lifetime is the **env** `IDTokenTTL` (`opstorage` `defaultIDTokenTTL = 15m`,
  > `client.go:137`), **not** a registry key — and `017` §5.6's table restated the same untrue claim
  > (also corrected). M2.2 adds **no** `id_ttl` key.
- **`022b` (UX.3, user-approved)** fixed the B8/B9 contract: sessions table (device, **approximate
  location**, last active, current marker; per-row revoke; "revoke all other sessions"; current-session
  revoke ⇒ sign-out), connected-apps table (app, grouped plain-language scopes, authorised, last used,
  revoke). Location is **IP-derived, on by default, tenant policy can disable, classified PII** (UX.3
  Q5, overrides F12).
- **`docs/STRUCTURE.md`** rules 2/3/4/6/8 and the **M1.6 / ADR 002** composite-FK convention are law:
  every store carries `tenant_id` + `region`; pooled Postgres + RLS `FORCE`/`NOBYPASSRLS`; tenant
  context only from the verified session/token; DB write + audit in **one tx**; idempotent SQL; small
  libs / stdlib-first.
- **Research:** `docs/research/2026-10-17-technical-sessions-and-tokens.md` (+ 5 axis notes) is the
  evidence base for §4/§6/§8; upstream pins are `kratos@b86338d`, `zitadel@8a54a2a`,
  `keycloak@3c612ce`, `fosite@a5f0b09`, `hydra@master` (see the notes' citations).

## 1. Scope

### 1.1 In scope
- **`023a` Session model** — first-class `authn.sessions` + typed `authn.session_devices` +
  `authn.session_clients` (RP fan-out membership); link tokens to sessions (`session_id`); add
  `authn.grants` (connected apps / consent grants); add `authn.jwt_denylist` (JWT-opt-in revocation
  ledger); `clients.backchannel_logout_uri`; migration `000002_authn_sessions`; RLS/grants;
  retention/purge of PII.
- **`023b` Refresh rotation** — rotate-on-use; `family_id` + `generation` lineage; bounded
  time-based grace; reuse detection → eraser; atomic CAS on Postgres; reuse audit.
- **`023c` Revocation & logout** — RFC 7009 `/revoke`; RP-initiated `/end_session`; **back-channel
  logout** (OP→RP `logout_token`); user "revoke session" / "revoke all other sessions"; admin
  `revoke-all-for-user`; Global-Token-Revocation seam.
- **`023d` Access-token strategy** — opaque default + RFC 7662 introspection + caching; **JWT opt-in**
  (short TTL, `jti` denylist, trusted/confidential clients only); lifetime/config wiring.
- The **session/grant read model** that `022b` B8/B9 render (a `contract` read interface — the render
  contract lives with the future `M2.5` page task; M2.2 supplies the data + actions).
- New `017` config keys (§5.3) and a migration; same-change module dossier + STRUCTURE updates.

### 1.2 Out of scope (explicitly deferred — denomination, not omission)
- **The account UI pages themselves** (`M2.5` renders B8/B9 using the `M2.2` read/action contract; this
  design fixes the *contract* only).
- **Passkey/TOTP enrolment & MFA policy** (`M2.3`/`M2.4`); M2.2 records `amr`/`aal` **as issued** but
  does not create factors.
- **AuthN event taxonomy / outbox / full PII boundary** (`M2.7`). M2.2 writes **in-tx audit** (as
  `016` §7.11) and denominates the `iam.v1.*` event set here but **does not add an `authn.outbox`** —
  see §5.5.
- **JWT access-token *sender-constraining*** (DPoP/mTLS) — reserved seam (`016` Q13); M2.2 ships JWT
  opt-in **without** PoP (decision §8 Q3b).
- **Front-channel logout** (iframe) — rejected (third-party-cookie blocking; research Axis 3).
- **`authn.tenant_token_policy` retirement** (`017` §5.6 step 4) — a later change.
- **Global Token Revocation *endpoint* GA** — seam + contract only (§`023c`).

## 2. Fit in the global picture

- **Serves** M2.2's *Done when* (sessions listable/revocable; refresh rotation enforced) and Part 3's
  proof gate; unblocks `M2.3`/`M2.4` (factors enrol into sessions), `M2.5` (pages), `M2.7` (audit),
  `M2.8` (rotation drill), and `M3.3` (PEP validates revocable tokens).
- **Relates to** `modules/authn` (owner of all new tables — one owner per store), `libs/tenantconfig`
  (new keys), `modules/audit/contract` (in-tx audit), `modules/directory` (unchanged; `authn` reads
  the subject id from the verified session/claims, never directory tables), the gateway (route
  mounting under `/t/{tenant}`).
- **Does NOT** read or write another module's store; does not call another module's data — events
  remain the contract (`M2.7`).

## 3. Sub-design index

| Doc | Concern | Depends on | Key outputs |
| --- | --- | --- | --- |
| [`023a-session-model.md`](023a-session-model.md) | Data model & migration | shared § | `authn.sessions`, `session_devices`, `grants`, `jwt_denylist`, `refresh_tokens`/`access_tokens` columns; migration `000002` |
| [`023b-refresh-rotation.md`](023b-refresh-rotation.md) | Rotation & reuse | `023a` | rotation algorithm, `family_id`/`generation`, grace, eraser, CAS, audit |
| [`023c-revocation-and-logout.md`](023c-revocation-and-logout.md) | Revocation & logout | `023a`, `023b` | `/revoke`, `/end_session`, back-channel logout, all-sessions, GTG seam |
| [`023d-access-token-strategy.md`](023d-access-token-strategy.md) | Access tokens | `023a` | opaque default + introspection cache; JWT opt-in (TTL/denylist/trusted clients) |

**Decisions shared by all sub-designs are normative here (§5)**; each sub-design may add
concern-specific decisions and must not contradict §5 without a recorded user decision.

## 4. Options considered (umbrella-level)

| Decision | Options | Chosen | Why |
| --- | --- | --- | --- |
| Session substrate | (a) no first-class session (Fosite-style) · (b) **first-class `sessions` row + typed device child (Kratos-style)** · (c) Keycloak-style collapsed JSON | **(b)** | (a) cannot list/revoke or back-channel; (c) is hard to index/RLS-scope/purge PII and untyped in Go. (b) matches Done-when + RLS typing (research Axis 1) |
| Rotation concurrency | (a) strict single-use · (b) **bounded time-based grace** · (c) count-based tolerance | **(b)** — user §8 Q1 | absorbs benign multi-tab/mobile races; vendor-converged (Auth0/Okta/Hydra); RFC 9700-aligned |
| Propagation | (a) RFC 7009 only · (b) RP-initiated only · (c) **back-channel as primary + RP-initiated + RFC 7009 + admin/global** · (d) front-channel | **(c)** — user §8 Q2 | only (c) makes "sign out everywhere" real at RPs; (d) breaks under cookie blocking |
| Access tokens | (a) JWT default · (b) opaque default + introspection · (c) **opaque default, JWT opt-in (constrained)** | **(c)** — user §8 Q3/Q3b | central revocability is critical; JWT only for trusted confidential clients with hard caps |
| Eraser on reuse | (a) family only · (b) family+grant · (c) **all tokens for the user** | **(c)** — user §8 Q6 | user chose the strictest containment (see the flagged trade-off in §8) |
| Design split | (a) monolith · (b) **umbrella + 4 sub-designs** | **(b)** — user decision | independent bounded concerns; independently grillable (AGENTS large-design rule) |

## 5. Shared decisions (binding on `023a`–`023d`)

### 5.1 Data ownership & schema
- **Owner:** `modules/authn`. **All** new state lives in the `authn` schema. No other module reads it.
  The self-service surfaces (`M2.5`) consume an `authn` **`contract`** interface, never tables.
- **New tables:** `authn.sessions`, `authn.session_devices`, `authn.session_clients`, `authn.grants`,
  `authn.jwt_denylist`.
- **Altered tables:** `authn.access_tokens` gains `session_id text` and
  `token_type text NOT NULL DEFAULT 'opaque'`; `authn.refresh_tokens` gains `session_id text`,
  `family_id text`, `generation integer NOT NULL DEFAULT 0`, `consumed_at timestamptz`,
  `first_used_at timestamptz`, `used_times integer NOT NULL DEFAULT 0`; `authn.clients` gains
  `backchannel_logout_uri text`.
- **Migration:** `modules/authn/migrations/000002_authn_sessions.up.sql` / `.down.sql` (exact DDL in
  `023a`). Idempotent (`ADD COLUMN IF NOT EXISTS`, `CREATE TABLE IF NOT EXISTS`, drop-then-create
  policies) per STRUCTURE rule 8; `up → down → up` replays on a fresh DB.

### 5.2 Tenancy, RLS, grants
- Every new table carries **`tenant_id text NOT NULL CHECK (tenant_id <> '')` + `region text NOT NULL`**.
- RLS: `ENABLE` + `FORCE` + drop-then-create policy `tenant_id = current_setting('app.tenant_id', true)`
  (`WITH CHECK` on the same) on every new table — mirroring `000001`.
- Grants follow `000001`'s least-privilege pattern: `tenant_app` gets DML only on the session/token
  state it writes on the request path; `system_batch` gets `ALL`; **no** `authn` grant to
  `tenant_lookup`. A request-path read that misses a row ⇒ fail closed.
- **Composite-FK convention (ADR 002):** any FK is tenant-inclusive; parents expose
  `UNIQUE (tenant_id, id)`. `sessions` exposes `(tenant_id, id)` so `session_devices`/tokens can FK to
  it; `session_devices` cascades on session delete (PII purge). Client/subject references stay
  **unconstrained in app code** (hot path; `016` §7.4 FK note) except where explicitly stated in `023a`.

### 5.3 Config keys (join the `017` registry; owned by `authn`)

| Key | Type | Default | Bounds / notes | Used by |
| --- | --- | --- | --- | --- |
| `authn.session.access_ttl` | duration | `15m` | tightening-only via profile | `023d` (opaque TTL) |
| `authn.session.refresh_ttl` | duration | `720h` | **refresh-token *idle* window** — reset on every rotation (`idle_expiration := now()+refresh_ttl`, `023b` §7.3); the absolute refresh bound is `LEAST(now()+absolute_ttl, session.expires_at)`. *(Description corrected round-3 m4: the earlier "absolute refresh lifetime" was wrong.)* | `023b` |
| `authn.session.idle_ttl` | duration | `720h` | `>=0`; **session** idle window reset by `Touch` on each rotation; `0` disables idle logout (absolute only). **Added round 2 (MJ-2)**; enforcement specified round 3 (M1) — `SweepExpired` + the refresh-validity `EXISTS` require `idle_expires_at > now()` | `023a` (`Create`/`Touch`/`SweepExpired`) |
| `authn.session.absolute_ttl` | duration | `2160h` | absolute session lifetime (never extended by rotation) | `023a`/`023b` |
| `authn.session.grace_seconds` | int | `30` | `0..=300`; `0` ⇒ strict single-use (§8 Q1) | `023b` |
| `authn.session.history_days` | int | `30` | `1..=365`; visible ended-session window (§8 Q5) | `023a` (read model) |
| `authn.session.location.enabled` | bool | `true` | tenant policy can disable location display (§8 Q4) | `023a`/`023c` read |
| `authn.session.reuse_eraser` | enum `family_grant`\|`all_user` | `all_user` | eraser size on reuse (§8 Q6) | `023b` |
| `authn.token.access_token_format` | set ⊆ `{opaque,jwt}` | `{opaque}` | **amended 2026-10-17 (§8.1 #6)**: a *set*, not the scalar enum of `016`; client `access_token_type` must be a member; `{jwt}` = JWT-only. `023d` enforces | `023d` |
| `authn.token.jwt_access_ttl` | duration | `5m` | hard **cap 5m** (`>5m` ⇒ reject/clamp, fail-closed); only when format=`jwt` | `023d` |
| `authn.token.introspection_cache_ttl` | duration | `0` (off) | `0..=60s`; never beyond token `exp`; default **off** so the stale-allow window is zero unless an operator opts in (§8.1 #4) | `023d` |

All keys are **fail-closed**: unset/unreadable ⇒ the default above and, for any tightening key,
the **most restrictive** value consistent with the profile (mirrors `017` §5.6). New keys are
registered in the same change as their first read.

> **Registration touchpoints (round-3 m6).** Every new key above is registered in
> `modules/authn/internal/token/policy.go` `RegisterConfig` (decode + validate + default) and read in
> `FromEffective`, alongside the existing `jws_algs`/`access_ttl`/`refresh_ttl` entries
> (`policy.go:88-112` `RegisterConfig`, `:124-155` `FromEffective`) — the same file for all nine keys,
> so there is no per-key ambiguity.
> Session keys (`absolute_ttl`, `idle_ttl`, `grace_seconds`, `history_days`, `location.enabled`,
> `reuse_eraser`) are read by `internal/session`'s `Effective` resolver (`023a` §7.6); token keys
> (`access_token_format`, `jwt_access_ttl`, `introspection_cache_ttl`) by `internal/token`/`opstorage`
> (`023d` §7.1).

> **`id_ttl` — not a key (round-3 M3).** There is **no** `authn.session.id_ttl` registry key; the
> id_token lifetime is the **env** `IDTokenTTL` (`opstorage` default `15m`). `017` §5.6's table listed
> it as existing and is corrected in the same change.

### 5.4 Token storage & hashing
- **No *access*/authorization-code token is stored raw.** Opaque access/authorization-code values are
  stored as the existing library credential id (`016` §7.4) with `session_id`/lineage alongside; the
  value is **never logged**. JWT access-token **`jti`** (not the token) is the denylist key (`023d`).
- **Refresh token storage — amended 2026-10-17 (§8.1 #1).** The refresh **value** is a random 32-byte
  base64url string; the stored `authn.refresh_tokens.id` is its **sha256 hex** (lookup by hash,
  `parent_id` = parent hash). This supersedes `016` §7.4's "raw value as id". The value is never logged.
- `authn.jwt_denylist` rows are `(tenant_id, jti, expires_at)` and are **pruned by `expires_at`**
  (bounded growth); a JWT is rejected if its `jti` is present and unexpired.

### 5.5 Audit & events
- **In-tx audit (normative now):** every session/token/grant mutation writes an `audit.audit_log` row
  on the **same tx** via `auditcontract.AuditRecorder` (`016` §7.11). Minimum new actions:
  `authn.session.created`, `authn.session.create_failed`, `authn.session.ended`, `authn.session.revoked`,
  `authn.token.refresh_rotated`, `authn.token.reuse_detected`, `authn.token.policy_clamped`,
  `authn.grant.revoked`, and the logout delivery trio `authn.logout.delivered`,
  `authn.logout.skipped{reason}`, `authn.logout.delivery_failed`. *(Taxonomy completed round-3 mn-3:
  the earlier minimum omitted the actions the sub-designs rely on — `023a` §7.8 create-failure, `023c`
  §7.4 delivery, `023d` §7.2 policy clamp.)* **No token/
  secret/PII material** enters a row (device text is not put in audit payloads).
- **Events deferred to `M2.7`:** the `iam.v1.session.*` / `iam.v1.token.*` **event** taxonomy and any
  `authn` outbox. M2.2 does **not** add an outbox (module ownership; `M2.7` owns the authN event
  contract + PII boundary). This is denominated, not forgotten. **Landed in `034a` (M2.7):** the
  taxonomy shipped as **`authn.v1.*`** — the `iam.v1.session.*`/`iam.v1.token.*` spelling here is a
  recorded deviation (SH-D1/Q-A1: one prefix per owning module; `iam.v1.*` is directory's live
  stream) — with the authn-owned outbox + subject-routed relay.
- Logs: `session_id`/`family_id` are safe correlation ids; raw IP/UA are **never** logged (§5.6).

### 5.6 PII classification (drives `023a` storage/purge and `022b` render)
- **IP address, raw User-Agent, and derived location are PII.** Store **parsed** device fields
  (family/version/OS/device-type/mobile) — never the raw UA indefinitely (optional `raw_ua_hash` for
  correlation only). Location is **approximate** (country/city), `NULL`-able, and sourced from
  trusted proxy/CDN headers (**decision §8 Q4**), never precise coordinates, never used for auth.
- **Retention:** `session_devices` PII columns are **redacted/purged** when the session ages past
  `authn.session.history_days` (data still needed for security/audit is retained in *session* rows
  without device PII). The self-service read model **never** exposes another principal's device data
  (RLS + owner check in the contract).

### 5.7 Migration & verification conventions
- Migration `000002` is additive and idempotent; `down` drops the new tables/columns but **keeps the
  `authn` schema and cluster roles** (mirrors `000001` down).
- Verification (recorded in each sub-design §10): `make check` + `make test-integration` (both
  schemas + authn migrate up/down/up, provision-logins, `-tags=integration -p 1 ./...`), plus the
  RLS/reuse/logout integration tests enumerated in `023a`–`023d`.

## 6. Standards adherence

| Standard | How this design adheres | Applies later |
| --- | --- | --- |
| RFC 9700 (OAuth 2.0 Security BCP §4.14.2) | rotate-on-use refresh; short access TTL; no HS*; sender-constraining reserved | PoP/DPoP (`M2.x`/`M3.3`) |
| OAuth 2.1 draft-13 §4.3.1 | refresh grant lineage (`family_id`) + reuse revocation | — |
| RFC 7662 introspection | opaque default validated by introspection; cache never beyond `exp` | — |
| RFC 7009 revocation | `/revoke` client-authenticated, cascades within a grant | — |
| OIDC RP-Initiated Logout 1.0 | `/end_session` with `id_token_hint`/`post_logout_redirect_uri`/`sid` | — |
| OIDC Back-Channel Logout 1.0 | signed `logout_token` (`sub` or `sid`), `typ` `logout+jwt`-style | front-channel intentionally omitted |
| RFC 9449 (DPoP) | reserved seam for JWT/refresh sender-constraining | `016` Q13 |
| RFC 9068 (JWT Profile for OAuth 2.0 Access Tokens) | referenced by the JWT-AT option (`023d`); **honest gap:** the pinned engine signs JWT ATs with `typ: JWT` (same `SignerFromKey` as id_tokens, `op/signer.go:24`), so `at+jwt`-style `typ` differentiation is **not** available in M2.2; integrators MUST validate `aud`/`exp` and MUST NOT accept an AT where an id_token is expected (`023d` §5/§6) | distinct AT signer/`typ` = later |
| GDPR / IP as personal data (CJEU C-582/14) | IP/UA/location treated as PII; parsed-only; bounded retention; tenant policy toggle | `M6.1` retention mapping |
| STRUCTURE rules 2/3/4/6/8, ADR 002 | one owner per store; tenant_id+region; RLS FORCE; in-tx audit; idempotent SQL; composite FK | — |
| WCAG 2.2 AA | inherited from `022b` B8/B9 (contract only here) | `M2.5` |

**Honest gaps:** front-channel logout omitted deliberately; sender-constraining not shipped in M2.2;
`authn` outbox/events deferred to `M2.7`.

## 7. Attack vectors (design perspective)

| # | Vector | Why it applies | Mitigation | Residual |
| --- | --- | --- | --- | --- |
| 1 | Refresh-token replay/theft | durable takeover | rotate-on-use + reuse detection → eraser (`023b`) | grace window widens exposure slightly |
| 2 | Rotation races multi-instance | false logouts | atomic CAS + bounded grace (`023b`) | rare retryable conflict |
| 3 | Revocation not propagated | stolen device stays logged in | back-channel logout + short TTL (`023c`/`023d`) | JWT/inactive-RP window (documented) |
| 4 | Cross-tenant session read | multi-tenant breach | RLS FORCE + owner check in contract (`023a`) | — |
| 5 | PII leakage (IP/UA/location) | GDPR, logs | parsed-only, no logging, bounded retention, tenant toggle (§5.6) | — |
| 6 | `jti` denylist unbounded growth | DoS/storage | rows pruned at token `exp` (`023d`) | — |
| 7 | Back-channel SSRF/endpoint abuse | OP posts to client URIs | only **registered** `backchannel_logout_uri` (https), timeouts, no redirects (`023c`) | — |
| 8 | "Revoke all" over-revocation | user lockout | current session excluded; scoped to user (`023c`) | eraser `all_user` is intentionally broad (§8 Q6) |
| 9 | Session fixation | pre-set id | server-minted `sid` (uuidv7); never accept client-supplied id (`023a`) | — |
| 10 | Enumeration via session list | info leak | list is self-only (owner scope), RLS-enforced (`023a`) | — |

## 8. Counter-questions & decisions

Recorded user decisions (2026-10-17) resolving the research report's open questions. `Q3`/`Q6`
**deviate** from the research recommendation — kept as the user chose, with the trade-off flagged.

| # | Question | Decision | Resulting change |
| --- | --- | --- | --- |
| Q1 | Refresh concurrency/grace strategy | **B — bounded time-based grace** (default `30s`, `authn.session.grace_seconds`, `0..=300`; never extends absolute lifetime) | `023b` algorithm + key in §5.3 |
| Q2 | Back-channel logout now or later | **A — ship in M2.2** | `023c` adds `backchannel_logout_uri` to client registration + `logout_token` delivery |
| Q3 | JWT access-token opt-in timing | **B — ship JWT opt-in in M2.2** *(deviation from research "defer")* | `023d` implements JWT path; `access_token_format=jwt` per tenant/client |
| Q3b | JWT constraining (PoP not built) | **Ship now: short TTL (≤5m cap) + `jti` denylist + trusted/confidential clients only**; document revocation-propagation window; DPoP/mTLS later | `023d` TTL cap + `jwt_denylist` |
| Q4 | Location PII default | **A — approximate location from trusted proxy/CDN headers, else "Unknown"**; no geo-IP DB; tenant toggle (`authn.session.location.enabled`) | `023a` device columns; `022b` B8 render |
| Q5 | Visible session-history window | **A — 30-day default, tenant-configurable** (`authn.session.history_days`); active sessions always shown | `023a` read model |
| Q6 | Reuse-detection eraser size | **C — all tokens for the user** *(deviation from research "family+grant")*; `authn.session.reuse_eraser` default `all_user` | `023b` eraser; ⚠️ trade-off flagged below |
| Q7 | Refresh token at rest | **hash `sha256(value)` as the id** (amends `016` §7.4) | `023b` §0/§7.2/§7.4; `016` §7.4 note |
| Q8 | Access-token format key | **widen to a set ⊆ `{opaque,jwt}`, default `{opaque}`** (amends `016` scalar + `017` type) | `023d` §7.2; §5.3 |
| Q9 | Grant population | **auto-create grant on first token issuance** (no consent screen in `016`) | `023a` §7.7 |
| Q10 | `offline_access` on logout/revoke | **revoke it** | `023c` §7.6 |
| Q11 | Back-channel retries | **bounded in-process (3×, 1s/4s/16s) + audit**; `M2.7` reuses via outbox | `023c` §7.4 |
| Q12 | Insecure logout URI | **default off (https-only); `AUTHN_LOGOUT_ALLOW_INSECURE=1` ⇒ http for loopback/private only** | `023c` §7.4/§7.7 |
| Q13 | Introspection cache default | **off** (`introspection_cache_ttl=0`) | `023d` §7.5; §5.3 |
| Q14 | Location trusted headers | **configurable names, default off** (`TRUSTED_PROXY_HEADERS`) | `023a` §7.3 |
| Split | Design structure | **umbrella + `023a`–`023d`** | §3 |

> ⚠️ **Flagged trade-off (Q6 = C).** Revoking **all** of a user's tokens on any single reuse is
> stricter than every vendor studied and means *one leaked/replayed refresh token signs the user out
> of every device and app*. Rationale accepted: reuse detection is a strong theft signal and the
> eraser is made tenant-configurable (`family_grant` available). Worst case is user inconvenience,
> not data loss. Re-open if abuse/lockout reports appear.

Open for the grills: whether `reuse_eraser` should also key on **AAL/`amr`** (e.g. only escalate to
`all_user` when the reused grant was a password-only/`aal1` session); and the exact back-channel
retry/backoff policy (`023c`).

### 8.1 Open questions raised during drafting (need a user answer or grill resolution)
These surfaced while specifying the sub-designs against the actual `016` code and the engine source.
Each carries a **recommended** answer; they are not yet decided.

1. **Hash refresh tokens at rest — DECIDED 2026-10-17: store `sha256(value)` as the id.** The raw
   32-byte value is a random base64url string returned to the client; the row id is the sha256 hex of
   it (lookup by hash; `parent_id` = parent hash). Opaque **access** tokens were already safe (AES-GCM
   `id:subject`, `op.CreateBearerToken`). **This amends approved `016` §7.4** (which stored the raw
   value as the id); pre-production, so no live-value migration. See `023b` §0/§7.2/§7.4.
2. **`offline_access` on user logout / grant revoke — DECIDED 2026-10-17: revoke it.** User logout and
   `RevokeGrant` revoke `offline_access` refresh tokens too; admin/security paths (eraser, GTG) revoke
   everything regardless (`023c` §7.6 option (a)).
3. **Back-channel retries without an `authn` outbox — DECIDED 2026-10-17: bounded in-process retries.**
   3× backoff (1s/4s/16s) + audit now (`023c` §7.4); `M2.7` reuses the path via the outbox. Keeps
   back-channel logout in M2.2 (Q2 = A) without pre-empting the authn event contract.
4. **Introspection cache default — DECIDED 2026-10-17: off.** `authn.token.introspection_cache_ttl`
   defaults to `0` (disabled) so the stale-allow window is zero unless an operator opts in (`023d` §7.5);
   §5.3 aligned.
5. **`AUTHN_LOGOUT_ALLOW_INSECURE` — DECIDED 2026-10-17: env-gated, default off, loopback-only.** With
   the flag off, `backchannel_logout_uri` must be **https**. With `AUTHN_LOGOUT_ALLOW_INSECURE=1`,
   **http is permitted only for loopback/private hosts** (dev test RPs); non-loopback stays https-only.
   This composes with the M7 public-IP dial guard (`023c` §6/§7.4): a URI may be http *and* must resolve
   to a loopback/private address, or https and a public address.
6. **Access-token format cardinality — DECIDED 2026-10-17: widen the key to a set.** The approved `016`
   key `authn.token.access_token_format` (scalar `opaque`|`jwt`) cannot express "tenant allows JWT,
   only confidential clients opt in". **Decision:** the key becomes a **set** ⊆ `{opaque,jwt}` with
   default `{opaque}` (`{jwt}` means JWT-only); a client's `access_token_type` must be a member of the
   tenant set, and JWT additionally requires a confidential client and honours the ≤5 m cap. **Amends
   `016`'s scalar key shape and `017`'s registry type** for this key. See `023d` §7.2.
7. **Grant (`authn.grants`) population — DECIDED 2026-10-17: auto-create on token issuance.** The engine
   renders **no consent screen** (`016`), so `023a` §7.7's "`UpsertGrant` on consent" had no call site
   in M2.2. **Decision:** a grant is **auto-created/updated on first successful token issuance** for
   `(subject, client_id)` (implicit consent for registered/first-party clients), scopes unioned,
   `last_used_at` on token use; the real consent screen is deferred and reuses the same `UpsertGrant`.
   `023a` §7.7 updated.
8. **Location trust model — DECIDED 2026-10-17: configurable header names, default off.** The trusted
   country/city header names are **env-configured** (no hard-coded Cloudflare assumption); location is
   read only when `TRUSTED_PROXY_HEADERS=1` and the request arrives from a trusted hop. `023a` §7.3.

`023` §0 note on the `sid` claim: the engine does **not** put `sid` on id_tokens; `023c` adds it via
the id-token-only `CanSetUserinfoFromRequest` hook (verified `op/token.go:247`).

## 9. Grill verdict

**Round 1 — independent `design-critic` (2026-10-17): REWORK.** Corrections **applied in-place** (each
is marked with a "Correction (critic …)" callout in the sub-design). **Record reconciliation (critic
MJ-8, round 2):** the round-1 header originally claimed "5 blockers + 9 majors + 11 minors" but only
the 16 rows below were persisted, and the round-1 report was not committed to the repo, so the
remaining claimed items (M1, m2, m5–m11) are not recoverable. Round 2 therefore re-derived every
finding independently from the current text + engine source (its new findings are listed below); the
round-1 count is corrected here to match the persisted table.

| Finding | Where fixed |
| --- | --- |
| **B1** refresh lookup had `consumed_at IS NULL`, disabling grace/reuse (engine calls `TokenRequestByRefreshToken` *before* rotation) | `023b` §7.3 |
| **B2** reuse returned `op.ErrInvalidRefreshToken` from the rotation path (unmapped) → use `oidc.ErrInvalidGrant()` | `023b` §7.5/§7.9 |
| **B3** `TerminateSessionFromRequest` declared with a **value** `op.EndSessionRequest` → does not satisfy `CanTerminateSessionFromRequest` (pointer `*EndSessionRequest`) and falls back to the stub | `023c` §7.3 |
| **B4** `req.IDTokenHintClaims.SessionID` nil-panics when no `id_token_hint` (`*oidc.IDTokenClaims` is nil) → `sidFromHint` guard | `023c` §7.3 |
| **B5** no `auth_requests.session_id` column / no session-creation call site | `023a` §7.4/§7.8 (column ✓; call site **re-fixed round 2 → MJ-4**) |
| **M2** scalar `access_token_format` cannot express per-client opt-in | flagged → §8.1 #6 (**user decision**); applied round 2 → **MJ-5** |
| **M3** denylist insert must filter `token_type='jwt'` | `023b` §7.5 |
| **M4** back-channel fan-out ran before `COMMIT` → move after commit | `023b` §7.5, `023c` §7.4 |
| **M5** `introspection_cache_ttl` default inconsistent (10s vs off) → default `0` | `023` §5.3 |
| **M6** fan-out needs a consumer-declared notifier seam (opstorage ↛ provider) | `023c` §7.1 |
| **M7** back-channel SSRF: block loopback/private/metadata IPs at dial | `023c` §6/§7.4 |
| **M8** UA-only device detection limitation (no Client-Hints) | `023a` §5 |
| **M9** `grants` have no call site (engine renders no consent) | flagged → §8.1 #7 (**user decision**) |
| **m1** `GetRefreshTokenInfo` wrongly credited for client binding | `023b` §7.6 (claim corrected round 2 → **MJ-1**) |
| **m3** `session_clients` missing from §1.1 | `023` §1.1 |
| **m4** "never store a raw token" contradicted the refresh-token open question | `023` §5.4 |

**Round 2 — independent `design-critic` (2026-10-17): REWORK.** Fresh quote-backed pass over the
corrected set + the engine source; recovered the missing findings and found new correctness defects.
Corrections applied in-place (callouts in the sub-designs):

| Finding | Where fixed |
| --- | --- |
| **BL-1** under §8.1 #1 hashing, `/revoke`'s `GetRefreshTokenInfo` still looked up the **raw** value → silent no-op revocation | `023c` §7.5 (hash before `WHERE id=…`) |
| **BL-2** eraser's denylist `INSERT … SELECT` ran **after** the `UPDATE … SET revoked` in the same tx → matched zero rows; JWT ATs survived reuse detection | `023b` §7.5 (denylist first) |
| **MJ-1** false engine claim: `ValidateRefreshTokenRequest` **does** compare `client_id` (`op/token_refresh.go:72-74`) | `023b` §7.6 |
| **MJ-2** idle expiry dead: no `Touch` call site, no idle config key, `access_ttl` misuse | `023` §5.3 (`idle_ttl`), `023a` §7.6 |
| **MJ-3** expiry never flipped `active` → expired sessions shown/treated active | `023a` §7.6 (`SweepExpired`) |
| **MJ-4** B5 call site pointed at `internal/provider` (no auth-request completion there) → `opstorage.SetAuthRequestAuthorized` + seam widening | `023a` §7.8 |
| **MJ-5** §8.1 #6 decided but no ALTER/col-type/Go touchpoints (`tenant_token_policy.access_token_format`) | `023a` §7.4/§7.5, `023d` §7.1/§7.2 |
| **MJ-6** `reuse_eraser=family_grant` wrote no denylist rows; "family's sessions" was prose not SQL | `023b` §7.5 |
| **MJ-7** RFC 9068 absent; JWT AT `typ`/signer indistinguishable from id_token (confusion vector) | `023` §6, `023d` §5/§6 |
| **MJ-8** round-1 count vs table mismatch; 9 items unrecoverable | this section (reconciled) |
| **MJ-9** Store API not implementable (`tenancy.Resolver` nonexistent, `NewSession`/`Session` undefined, ambiguous audit contract) | `023a` §7.6 |
| **mn-1** `Store.End(id,…)` arity | `023b` §7.5, `023c` §7.5/§7.6 |
| **mn-2** audit `no_endpoint`/`insecure_uri` broke `authn.<domain>.<action>` convention | `023c` §7.4 (`authn.logout.skipped{reason}`) |
| **mn-3** introspection cache TTL 10s vs 60s inconsistency | `023d` §2/§6 |
| **mn-4** `op/userinfo.go:103,111` line refs off | `023d` §0 |
| **mn-5** `CanGetPrivateClaimsFromRequest` replaces (not adds to) `GetPrivateClaimsFromScopes` on the JWT path | `023d` §7.3 |
| **mn-6** `CanSetUserinfoFromRequest`/`sid` omitted when post-strip scopes are empty | `023c` §7.2 |
| **mn-7** `TouchGrant` has no call site/mechanism | `023a` §7.7 |
| **mn-8** `refreshTokenRow` needs `session_id`; no `models.go` in layout | `023c` §7.2, `023d` §7.3 |
| **mn-9** device/location resolution sealed without a seam | `023a` §7.3 (`LocationResolver` seam) |
| **mn-10** "trusted hop" undefined (spoofable headers with flag on) | `023a` §7.3 |

**Not closed until two consecutive clean rounds or the user stops the loop** (user control, as with
UX.3). Remaining **user decisions** (all in §8.1): #1 refresh-hash-at-rest (changes `016`), #2/#3/#5
logout/retry/env (recommended values), #4 introspection cache (now defaulted off), #6 format
cardinality, #7 grant population, #8 location header config — **all resolved 2026-10-17 (see §8.1)**.

**Round 3 — independent `design-critic` (2026-10-17): REWORK.** Targeted re-review of the round-2
changed sections + the engine/repo source. Confirmed closed: BL-2, MJ-1, MJ-6, MJ-7, MJ-8, mn-2,
mn-3, mn-5, mn-6, mn-7, mn-8, mn-9, mn-10. Found two blockers, five majors, six minors — **all applied
in-place**;

| Finding | Where fixed |
| --- | --- |
| **B1** Store-API arity contradiction: `023a` §7.6 defines tenant-free `End(ctx,id,reason)` but `023b`/`023c` called `End(ctx,$t,id,reason)` (round-2 mn-1 over-corrected) | `023b` §7.5; `023c` §7.3/§7.5/§7.6 (tenant-free restored; tenant from ctx) |
| **B2** BL-1 half-closed: `GetRefreshTokenInfo`'s **return value** feeds `RevokeToken` (`storage.go:58`) and was left as the raw value → silent no-op persists | `023c` §7.5 (return the **hash**; `RevokeToken` not blanket-hashed) |
| **M1** `Touch` had no call site in `023b` §7.4 and `idle_expires_at` was read nowhere → `idle_ttl` inert | `023b` §7.4 (Touch in tx) + §7.3 (EXISTS on `idle_expires_at`), `023a` §7.6 (`Touch`/`SweepExpired`) |
| **M2** MJ-5 touchpoints incomplete: registration is `token/policy.go` `RegisterConfig`+`FromEffective`, DTO read `opstorage/client.go:52-56`; existing integration fixtures break | `023d` §7.1/§7.7 |
| **M3** false fact: `authn.session.id_ttl` does not exist (id_token TTL is env `IDTokenTTL`, 15m) | `023` §0/§5.3, `017` §5.6 |
| **M4** MJ-9 regressed: duplicate `SessionSummary`, undefined `sessionIDForAuthRequest`/`sessionIDFromRequest`, dep list omitted `issuer`/`tenantconfig` | `023a` §7.1/§7.6, `023c` §7.2, `023d` §7.3 |
| **M5** Authorizer seam left as an either/or; false claim that the firewall governs `internal/session` imports | `023a` §7.8 (one widened signature; firewall wording corrected) |
| **m1** `ALTER … TYPE text[] USING ARRAY[col]` non-idempotent (2-D array on re-run) | `023a` §7.4/§7.5 (guarded by `information_schema` type check) |
| **m2** `op/userinfo.go` line refs stale (`:42`/`:103-107` → `:19`/`:91`) | `023d` §0 |
| **m3** audit taxonomy omitted `logout.skipped/delivered/delivery_failed`, `token.policy_clamped`, `session.create_failed` | `023` §5.5 |
| **m4** `refresh_ttl` described as "absolute" but used as sliding idle | `023` §5.3 |
| **m5** `RevokeAllOthers` return type `error` vs no-return | `023c` §7.6 |
| **m6** config registration touchpoints for the 9 new keys under-specified | `023` §5.3 (registration note) |

**Round 3 additions surfaced for the user (assessed, not settled):** `authn.session.idle_ttl`
(sensible, now enforceable), `contract.LocationResolver` seam (meets SPI rule 5), `AUTHN_TRUSTED_PROXY_CIDRS`
(default-empty, closes mn-10). These are choices in §8.1 — **all resolved 2026-10-17**.

**Round 4 — independent `design-critic` (2026-10-17): REWORK.** Targeted confirmation re-review of the
round-3 changed sections against the engine + repo source. Round-3 findings re-verified: **genuinely
closed** — B1, B2, M1, M3, M5, m1, m3, m4, m5, m6 (verified in code/engine); **NOT closed** — M4 (its
round-3 fix referenced a non-existent type), M2 (touchpoint/fixture list still incomplete). Found one new
blocker + two new majors + three new minors:

| Finding | Where fixed |
| --- | --- |
| **BLOCKER-1** `session.Store` mutating methods took **no `pgx.Tx`** yet the design mandated same-tx composition in ≥6 places (rotation successor+Touch, eraser revokes, `Store.Create` inside `SetAuthRequestAuthorized`'s tx, grants on the token-insert tx). The audit seam itself is `RecordAudit(ctx, tx pgx.Tx, e)` (`modules/audit/contract/recorder.go:13-14`) and "RLS via `tenancy.Begin` inside each method" + "on the caller's tx" are mutually impossible | `023a` §7.6 (all mutating methods take `tx pgx.Tx`; self-owned-tx list stated), §7.7/§7.8; `023b` §7.4/§7.5; `023c` §7.6 |
| **M4 (reopened)** `case *AuthRequest:` names a type that does not exist (`opstorage` has `authRequestRow`, `models.go:120`) → compile error / impossible type-switch; scan sites for the new `session_id` field also unspecified | `023c` §7.2 (`*authRequestRow` + `authRequestColumns`/`scanAuthRequest` + `TokenRequestByRefreshToken` scan sites) |
| **MAJOR-2** `contract.SessionWriter` said to be implemented in two places (`023a` §7.1 "internal/session" vs `023c` §7.1/§7.6 `opstorage/sessionops.go`) | `023a` §7.1 (SessionReader = `internal/session.Store`; SessionWriter = `internal/opstorage`) |
| **MINOR-1** `op/userinfo.go` refs wrong again: `:19` is blank; `SetUserinfoFromToken` call is `:42`; `token_intospection.go` call `:41` | `023d` §0 |
| **MINOR-2** `policy.go` refs out of range: declaration `:98`, `FromEffective` read `:149-152` (file is 155 lines) | `023d` §7.1 |
| **MINOR-3** fixture list omitted `tenantconfig_integration_test.go:237` (the `:236` loop body) | `023d` §7.1/§7.7 |
| **MINOR-4** `023a` §7.6 "tenant is **never a caller argument**" contradicted the tenant args on grants / `SetAuthRequestAuthorized` | `023a` §7.6 ("never derived from request input"; tenant from ctx) |
| **MINOR-5** `LocationResolver` claimed "+ registry" but specified only the interface | `023a` §7.3 (`RegisterLocationResolver`/`NewLocationResolver`, `libs/spi`-style) |

**Round 5 — independent `design-critic` (2026-10-17): REWORK.** Targeted confirmation re-review of the
round-4 changed sections against the engine + repo source. Round-4 findings re-verified: **all 8 genuinely
closed** — BLOCKER-1 (tx-threading across all five md + html pairs), M4-reopened, MAJOR-2, MINOR-1…5.
Found **no blocker**, but **3 new majors + 7 new minors**, all quote-verified against source:

| Finding | Where fixed |
| --- | --- |
| **MAJOR-1** `023d` §7.3 declares `GetPrivateClaimsFromRequest(ctx, req op.TokenRequest, …)` then calls `sessionIDFromRequest(s, ctx, req)`, but the helper was defined taking `op.IDTokenRequest` — `op.TokenRequest` (`op/token.go:17-21`) is a **subset** of `op.IDTokenRequest` (`op/token.go:192-198`), so the value is **not assignable** (compile error introduced by the round-4 amendment) | `023d` §7.3; `023c` §7.2 (helper param → `op.TokenRequest`; both call sites compile) |
| **MAJOR-2** logout (`/end_session`) ended only the session **row** — no token revocation / denylist — so an opaque AT (to `access_ttl`) and JWT AT (to the 5 m cap) survived logout; contradicts `023c` §8 test 10, `023d` §6 vector 2, and the `offline_access` open question | `023c` §7.3 (new `endSessionTx` containment: JWT denylist first per MJ-6, then refresh/access revoke, then `Store.End`; logout + SessionWriter share it; the `023b` eraser mirrors the shape) |
| **MAJOR-3** `contract.SessionReader` requires `ListSessions`/`ListGrants`, but `Store` only has `List(ctx, subject, includeEnded)` — no such methods exist, so the §7.8 M2.5 injection would not compile | `023a` §7.2/§7.6 (two adapter methods: `ListSessions` = `List(ctx, subject, true)`; `ListGrants`) |
| **MINOR-1** `023a` live test plan said `Touch(ctx,id)` | `023a` §8 test 5 (`Touch(ctx, tx, id)`) |
| **MINOR-2** tx-take enumeration omitted `RevokeGrant`; §7.6 API block omitted the grant trio | `023a` §7.6 |
| **MINOR-3** confres fixture refs omitted `:267`/`:285`/`:293` (the literals the change edits) | `023d` §7.1/§7.7 |
| **MINOR-4** `023d.html` §7.3 note still said bare `AuthRequest` | `023d.html` §7.3 |
| **MINOR-5** `023a` §7.1 file list omitted `contract/location.go` + `internal/session/grants.go` | `023a` §7.1 |
| **MINOR-6** `SetAuthRequestAuthorized` labeled "an `op.Storage` method" (repo comment `authrequest.go:229-232` says it is **not**) | `023a` §7.8 |
| **MINOR-7** `op.CreateJWT` span `op/token.go:142-187` (`func` is `:145`) | `023d` §0 |

**Round 1/2/3/4/5 in sum:** the architecture is stable; every round found *specification* defects
(contracts, arity, tx-threading, line refs, idempotency), never a design-level reversal. Round 5 closed
all round-4 findings and surfaced three localized majors (a parameter-type compile error introduced by
the round-4 fix, a logout containment gap, and a reader-interface mismatch). Per the ≥2-clean-rounds
rule, a round 6 (targeted at the round-5 changed sections) is warranted before the user gate.

**Round 6 — independent `design-critic` (2026-10-17): APPROVED WITH CHANGES.** Targeted confirmation
re-review of the round-5 changed sections **and md↔html parity**, against the engine + repo source.
Round-5 findings re-verified: genuinely closed — MAJOR-1, MAJOR-2 (substance), MAJOR-3, MINOR-1,
MINOR-3 (depth-verified against fixtures), MINOR-4, MINOR-5, MINOR-6, MINOR-7; MINOR-2 half-closed
(the §7.6 API block). The four md↔html parity fixes were all verified. No design-level defect:
**1 new major + 4 new minors**, all quote-verified:

| Finding | Where fixed |
| --- | --- |
| **F1 (MAJOR)** `023c` §7.3b passed `t` (`tenancy.Tenant`) to `SessionEnded(ctx, tenant, sessionID, subject string)` — a compile error introduced by the round-5 MAJOR-2 rewrite | `023c` §7.3b md+html → `t.ID` |
| **F2 (MINOR)** `023a` §7.6 API block lacked `UpsertGrant`/`TouchGrant`/`RevokeGrant` while the round-5 record claimed they were added | `023a` §7.6 (three signatures added) |
| **F3 (MINOR)** "the `023b` eraser shares `endSessionTx`" is false — its `family_grant` denylist is scope-filtered by subject+client, not `session_id` | reworded to "mirrors the shape" in `023c` §7.3 + `023` §9 + the html companions |
| **F4 (MINOR)** nullable `session_id` scanned into a non-pointer `string` | `023c` §7.2 → `COALESCE(session_id, '')` at both scan sites |
| **F5 (MINOR)** stale refs: `policy.go:88-120,160-164` (file is 155 lines); `op/token_refresh.go:115,144` (`:144` is the def) | `023` §5.3 (`:88-112`/`:124-155`); `023b` §7.3 (`:115,129,138`) |

**Round 1–6 in sum:** the architecture is stable; every round found *specification* defects
(contracts, arity, tx-threading, line refs, idempotency), never a design-level reversal. Round 6 is the
**first non-REWORK verdict** (APPROVED WITH CHANGES) — the drift is converging on localized
record/wording/type-annotation edits. Per the ≥2-clean-rounds rule, a round 7 (targeted at the round-6
changed sections) is warranted before the user gate.

### Round 7 (2026-10-17) — independent `design-critic`: **APPROVED WITH CHANGES**

Targeted re-review of the round-6 changed sections **and md↔html parity**. Round-6 findings
re-verified against repo/engine source: **F1, F2, F3, F5 genuinely closed**; **F4 closed in md but not
mirrored in `023c.html`**. Three new findings — all html/record sync, **zero md-spec changes**:

| Finding | Where fixed |
| --- | --- |
| **F1 (html sync)** `023c.html` §7.2 scan-site note lacked the `COALESCE(session_id, '')` the md body and the html's own round-6 entry require | `023c.html` §7.2 → both scan sites carry `COALESCE(session_id, '') AS session_id` |
| **F2 (html sync, pre-existing)** `023c.html` §7.1/§7.4 declared `SessionEnded(…) error` (md = void, "MUST be non-blocking"), `authn.bc_logout.sent` (md taxonomy = `authn.logout.delivered`/`delivery_failed`), timeout `5s` (md = `3s`) | `023c.html` §7.1/§7.4 synced to the md contract |
| **F3 (record label)** F5 "Where fixed" cells said "`023b` §7.2"; the corrected ref lives in the **§7.3** B1 callout | `023` §9, `023b` §12, `023d` §12 (md+html) → "§7.3" |

Non-blocking: added `scopes []string` to `023a` §7.7 prose signature; reworded the eraser-mirror
parenthetical to "denylist-first containment in one tx". Confirmed no compile/type errors in the md
spec (`endSessionTx`/`endAllForSubjectTx` call sites, the `COALESCE`'d helper) and engine refs verified
(`op/token_refresh.go:115,129,138`, `:144` = def; `policy.go` 155 lines).

**Round 1–7 in sum:** the architecture has never required a design-level reversal; findings remain
specification/record/parity fixes. Rounds 6–7 are both non-REWORK and all round-7 findings are
html/record sync — one further confirmation round is expected to reach two consecutive clean rounds.

### Round 8 (2026-10-17) — independent `design-critic`: **APPROVED WITH CHANGES**

Targeted confirmation. Round-7 fixes (F1 COALESCE, F2 notifier-contract sync, F3 label, F4 `scopes []string`)
**all verified closed**. Two new **minor** wording/record findings (zero md-spec/behavior change):

| Finding | Where fixed |
| --- | --- |
| **B1** `023c.html` §7.5 described `/revoke` on a refresh token as revoking "the whole session (family)", but the md specifies a **grant-scoped** cascade — every access token of the same `(subject, client_id, session_id)`; session row and other clients untouched | `023c.html` §7.5 reworded to the md cascade |
| **B2** stale `offline_access` "open question" framing despite parent §8.1 #2 ("DECIDED: revoke it") | `023c` §3 row + §7.6 bullet + §7.7 item-1 (md) and `023c.html` offline-access bullet → "DECIDED 2026-10-17 (parent §8.1 #2): revoke it" |

**Round 1–8 in sum:** no design-level reversal ever required. Rounds 6, 7, 8 are all non-REWORK and
every finding is html/record wording sync; the md design spec has been stable since round 6. One more
clean confirmation round reaches the ≥2-consecutive-clean-rounds gate.

### Round 9 (2026-10-17) — independent `design-critic`: **APPROVED**

Confirmation pass. **B1 + B2 verified closed.** Full fresh pass over the umbrella + four sub-designs
(md↔html): no new compile/type, arity, contract, dangling-ref, idempotency, or md↔html divergence
surfaced. First clean round.

### Round 10 (2026-10-17) — independent `design-critic`: **APPROVED**

Second consecutive clean round. Verified the only delta since round 9 is the round-9 records themselves;
re-checked cross-doc `Store` contracts (all call sites) and ran a full fresh md+html pass — no defects.
**Gate met: two consecutive clean rounds (9, 10); the set is ready for the user approval gate.**

## 10. Approval record

| Date | Who | Decision | Evidence |
| --- | --- | --- | --- |
| 2026-10-17 | opencode | DRAFT umbrella + 4 sub-designs written from the M2.2 research report | this doc; `docs/research/2026-10-17-technical-sessions-and-tokens.md` |
| 2026-10-17 | user | Q1–Q6 (+Q3b) resolved (Q3/Q6 deviate; recorded §8) | chat |
| 2026-10-17 | design-critic | **REWORK** round 1 (corrections applied, marked in-line; table re-reconciled round 2 per MJ-8) | §9 table |
| 2026-10-17 | user | **§8.1 #1–#8 all resolved** (hash refresh; format set; grant auto-create; offline_access revoked; in-process retries; loopback-only insecure; cache off; configurable location headers) | §8.1; sub-designs |
| 2026-10-17 | design-critic | **REWORK** round 2 (2 blockers BL-1/BL-2 + MJ-1…MJ-9 + mn-1…mn-10) — corrections applied, marked in-line | §9 (round-2) table |
| 2026-10-17 | design-critic | **REWORK** round 3 (2 blockers B1/B2 + M1…M5 + m1…m6) — corrections applied in-place | §9 (round-3) table |
| 2026-10-17 | design-critic | **REWORK** round 4 (BLOCKER-1 tx-threading + M4-reopened + MAJOR-2 + MINOR-1…5) — corrections applied in-place | §9 (round-4) table |
| 2026-10-17 | design-critic | **REWORK** round 5 (MAJOR-1 param-type compile error + MAJOR-2 logout token containment + MAJOR-3 SessionReader adapters + MINOR-1…7) — corrections applied in-place | §9 (round-5) table |
| 2026-10-17 | design-critic | **APPROVED WITH CHANGES** round 6 (F1 `SessionEnded` tenant type + F2 grant trio in API block + F3 "shares"→"mirrors" + F4 nullable `session_id` COALESCE + F5 stale refs) — corrections applied in-place | §9 (round-6) table |
| 2026-10-17 | design-critic | **APPROVED WITH CHANGES** round 7 (F1 `023c.html` §7.2 COALESCE sync + F2 `023c.html` §7.1/§7.4 notifier-contract sync + F3 F5-record section label) — all applied; zero md-spec changes | §9 (round-7) |
| 2026-10-17 | design-critic | **APPROVED WITH CHANGES** round 8 (B1 `023c.html` §7.5 revoke-cascade wording + B2 `023c` `offline_access` open-question labels) — all applied; zero md-spec changes | §9 (round-8) |
| 2026-10-17 | design-critic | **APPROVED** round 9 (B1/B2 verified closed; full fresh pass clean) — first clean round | §9 (round-9) |
| 2026-10-17 | design-critic | **APPROVED** round 10 (no delta since round 9; full pass clean) — **second consecutive clean round; ≥2-clean gate met** | §9 (round-10) |
| 2026-10-17 | user | **Status → `APPROVED`** — design set approved after two consecutive clean rounds (9, 10); all §8/§8.1 decisions resolved | this doc; chat |

## 11. Consequences & rollback

- **Becomes harder / to watch:** an added revision to the token tables (columns) means the rotation
  hot path gains a CAS write and a lineage column — watch write latency and lock contention (`023b`
  gives the exact statement + index). The `jti` denylist and `session_devices` PII purge are new
  background/pruning surfaces to monitor.
- **Rollback:** migration `000002.down` drops the new tables/columns, reverting to the `016` shape
  (tokens still work; sessions/rotation/denylist features disappear). Each sub-design adds its own
  rollback line (feature flags via `017` keys: e.g. set `authn.session.grace_seconds=0`,
  `access_token_format=opaque`, `authn.session.location.enabled=false`).
- **Proof (Done-when demo):** log in twice (two sessions) → the sessions list shows both, "revoke all
  other sessions" ends the other; a replayed refresh token triggers reuse detection → the user's
  sessions/tokens are revoked (per `reuse_eraser`) and an `authn.token.reuse_detected` audit row is
  written in-tx; a revoked session's tokens fail introspection; a back-channel logout `POST` is
  delivered to a registered test client. Demonstrated + recorded in the sub-designs' §10 verify
  records.

## 12. Build status

**Built and verified 2026-10-20** (`023a`–`023d` merged into `modules/authn` + `cmd/asmita`).

| Sub-design | Status | §11 verify record |
| --- | --- | --- |
| `023a` session data model | `IMPLEMENTED` | pass (`make check` + `make test-integration` green) |
| `023b` refresh rotation + reuse eraser | `IMPLEMENTED` | pass (+ §8.1 deviations) |
| `023c` revocation & logout | `IMPLEMENTED` | pass (+ §8.1 deviations) |
| `023d` access-token strategy | `IMPLEMENTED` | pass (+ §8.1 deviations) |

Proof-gate demo evidence (per §11 above): two-session login + list/current marking, "revoke all
others", refresh replay ⇒ reuse eraser (revoke + `authn.token.reuse_detected` in-tx), revoked-session
tokens fail introspection (`active:false`, incl. the JWT denylist path), back-channel logout `POST`
delivered to a registered test client (`cmd/asmita/logout_integration_test.go`). Migration replayed
up→down→up (`TestAuthnMigrationUpDownUp`). Full run: `make check` **exit 0**,
`make test-integration` **exit 0**.
