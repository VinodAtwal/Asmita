# 016 — OIDC OP core (M2.1): multi-tenant issuer, `zitadel/oidc` wiring, keys, tokens

| | |
| --- | --- |
| **Status** | `APPROVED` <!-- DRAFT · IN REVIEW · APPROVED · IMPLEMENTED · SUPERSEDED · REJECTED --> |
| **Task** | M2.1 — OIDC OP core: authorize/token/userinfo, authorization code + PKCE, refresh; conformance target |
| **Depends** | M1 `[x]` (directory/tenancy foundation; design `008`–`014`) |
| **Done when** | OIDC login round-trip against a test client; token defaults secure (aud/iss/exp, no HS\* blindly) |
| **Research** | `docs/research/2026-10-14-technical-oidc-op-core.md` (this change) |
| **Upstream refs** | D007 §5/§6/§8 Q2/Q8/Q13; `STRUCTURE.md` §2 rules 2/3/4/5/8/10, §5, §6; MILESTONES M2.1–M2.8; `modules/directory/README.md` |
| **Grills** | self-grill §11; independent critic §12 (generator ≠ evaluator) |
| **GH issue** | #— (to be linked on approval) |

> **Gate**: **APPROVED** (user, 2026-10-14) — implementable. Paragraph-11/§1.1 same-change list applies.
> Answered choices: Q1 path issuer · Q2 opaque+introspection · Q3 EdDSA/RS256 · Q4 manual+seed · Q5 stub
> login · Q6 resolver+provisioner · Q7 reserve-only events · Q8 OIDF local · Q9 `tenant_lookup` role ·
> Q10 `slug` · Q11 firewall (no runtime wrapper) · Q12 global doc `017` · **Q13 PoP reserved seam
> (resolved 2026-10-14 — reserved now / build later)**. Standing constraints: **self-implementation
> escape hatch + fallback trigger** (§7.13) — if the engine blocks structural/extensibility/configurability
> adherence, the agent proposes self-implementing the OP at that time.

> **Revision note (2026-10-14)**: current revision is **v6**. v1→v2 fixed six structural findings;
> v2→v3 fixed a BLOCKER (tenant-inclusive FK) + lookup wiring + slug dedupe + alg reconciliation;
> v3→v4 applied the round-3 `APPROVED WITH CHANGES` items; **v4→v5** added the user-requested
> **extensibility guarantees** — the `zitadel/oidc` **import firewall** (§2, §7.13), the per-axis
> **freedom-vs-binding** matrix (§7.13), the extended **seam table** (§7.10), and **interaction
> ownership** incl. a pluggable **OTP/MFA/step-up step** (§7.6a); **v5→v6** applies the round-4
> `APPROVED WITH CHANGES` findings (firewall sketch correctness, `NewProvider` signature, callback
> path, `amr/acr/auth_time` persistence, override-proof honesty) and adds the user-decided **JOSE
> substrate** (JWS+opaque now, JWE phased — §7.14) with a per-tenant **`tenant_token_policy`**, plus
> the dependency policy (`go.mod`/`go.sum`, no vendor). Pin moved to **`v3.51.14`**. Complete DDL in
> Appendix A. Awaiting the user's answers to §13 (Q1–Q12).

---

## Why We're Building This

### Problem statement

Asmita today has **no authentication module**. The `directory` module owns users, groups, attributes,
and credentials, but by design **does not authenticate anyone** (`modules/directory/README.md`;
D007). There is no OIDC surface, no token issuance, no session, and no way for an app to log a user
in. M2.1 is the task that makes Asmita *be* an OpenID Provider: serve `authorize` / `token` /
`userinfo` / discovery / JWKS over **Authorization Code + PKCE**, issue ID + access + refresh tokens
with secure defaults, and pass an OIDC conformance target. The concrete problem this design solves is
**how to build a standards-conformant OP on `zitadel/oidc` for a *pooled, multi-tenant* deployment
without the shared-issuer/shared-key cross-tenant forgery defect**, and with a login seam that the
later flow tasks (M2.5) can own.

### Value

M2.1 is the **first task of Part 3** and the *Depends* predecessor of every authN sibling (sessions
M2.2, passkeys M2.3, TOTP M2.4, flows M2.5, SAML M2.6, authN audit M2.7, token security M2.8). It
creates the `authn` module — the second bounded context after `directory` — and the contract seam
that the M5 console and M4 interop consume. It strengthens the system by establishing the **token
trust root**: correct `iss`/`aud`/`exp`, an allow-listed asymmetric algorithm set (no HS\*), opaque
reference tokens with introspection, and per-tenant signing keys. It feeds the Part 3 proof gate
("OIDC login round-trip with passkey + MFA by tenant policy") and the M2.1 *Done when*.

### Criticality & Priority

**Critical, on the path, and the security keystone of the platform.** Blast radius if absent or
wrong: no authentication exists (all downstream parts blocked), and if built wrong the OP becomes the
single highest-value attack surface — the issuer/signing-key model either prevents or *introduces* a
cross-tenant confused-deputy/forgery class of attack, and the token crypto is the subject of the live
advisory GHSA-j8gq-92xf-382c. Priority: M2.1 is **first in Part 3**, *Depends* M1 (`[x]`), and its
*Done when* is the Part 3 entry condition. **Class: product/domain** (a user-visible capability a
relying party consumes), not infra/DX ⇒ **in the initial scope, now.** It is also the "small-libs ADR
for the OIDC library" named as the Part 3 human-review gate in MILESTONES.md.

---

## 0. Read-first / preconditions (frozen facts this design builds on)

1. **Decisions already frozen by D007** (do not re-litigate): library = `zitadel/oidc` (§8 Q2);
   opaque access tokens + RFC 7662 introspection default, JWT opt-in; JWKS rotation grace = max
   access-token lifetime plus a forced/immediate type (§8 Q8); deny-closed; login excluded from the
   library and owned via the `op.Storage`/login seam. **One D007 decision is deliberately reopened
   here — the mandated "authN OIDC/SAML wrapper" SPI seam — as Q11 (§13), not silently sealed.**
2. **`zitadel/oidc` API — pinned version for transcribed signatures = `v3.51.14`** (security floor
   `≥ v3.47`). The OP is `op.NewProvider(config, storage, issuerFunc, opts...)` → `*op.Provider` (an
   `http.Handler`); routes via `op.RegisterServer`. `op.Storage` = `AuthStorage` + `OPStorage` +
   `Health`, with optional interfaces. Issuer resolved per request (`IssuerFromContext`). Config
   carries `CodeMethodS256`, `GrantTypeRefreshToken`, a 32-byte `CryptoKey`, `DefaultLogoutRedirectURI`.
3. **Security floor**: pin `zitadel/oidc ≥ v3.47` and set
   `op.WithCrypto(op.NewAES256GCMCrypto(key, ""))` with a 32-byte env key — closes GHSA-j8gq-92xf-382c
   (opaque-token forge via introspection; research Finding 7).
4. **Tenancy machinery** (M1.1–M1.6, `[x]`): `libs/tenancy` `Tenant{ID string; Region string}`,
   `Begin(ctx,pool,t)` SET LOCALs `app.tenant_id`/`app.region`; `NewTenantPool` (role `tenant_app`,
   NOBYPASSRLS) for the request path; `NewSystemPool` (role `system_batch`, BYPASSRLS) for instance
   jobs **only — never the request path** (`libs/tenancy/tenancy.go:59`, `directory/README.md:59`).
5. **Store convention**: every business table uses `tenant_id text NOT NULL` (with `CHECK (tenant_id
   <> '')` in `000002`) and RLS policy `tenant_id = current_setting('app.tenant_id', true)`
   (`000002_directory_data_model.up.sql:8,70`; `audit/migrations/000001_audit_schema.up.sql:7`).
6. **Module boundary law** (`scripts/check-boundaries.sh`): a module imports another module only via
   its `contract/`; only `cmd/` wires all modules; `go.work` glues one `go.mod` per module/lib.
7. **Composition root** (`cmd/asmita/main.go:76-111`): builds `checks`, pools, wires audit +
   directory relays, mounts routes via `gateway.NewRouter(log, checks, routes...)`. Routes are
   `contract.Route{Method, Path, Handler}` and the gateway mounts each with chi `r.Method(method,
   path, handler)` — **chi patterns support wildcards**, so a prefix route is mountable.
8. **Audit contract** (`modules/audit/contract`): `Recorder.RecordAudit(ctx, tx, Entry)` writes the
   append-only `audit.audit_log` row on the caller's tx (no outbox); `Entry.EventID` is **required**
   (audit row id, uuidv7) and maps to `audit_log.id`; `Entity` → `subject`; `Actor`/`Action`/`CorrID`/
   `OpID`/`Payload` complete the row (`modules/audit/store.go:59-78`). `corr_id`/`op_id` are NOT NULL.
   `tenant_app` holds USAGE+INSERT on `audit.audit_log` (M1 grants), so an `authn` tx can write it.
9. **No `authn` module exists**; `docs/designs/M2-authentication/` did not exist; `016` is the next
   free global design number.

---

## 1. Scope

### 1.1 In scope
- New **`modules/authn`** (`go.mod`, `contract/`, `internal/…`, `migrations/`, `doc.go`, an exported
  wire surface) — the OIDC OP bounded context. Added to **`go.work`**.
- **Multi-tenant issuer resolution**: a request→tenant resolver + per-tenant issuer, wired to
  `IssuerFromContext`, running on a **request-path-safe, NOBYPASSRLS `tenant_lookup` role** (Q9).
- One **`op.Storage` adapter** over a new `authn` schema (Appendix A), tenant-scoped via
  `TenantCtx`/RLS (`AuthStorage` + `OPStorage` + `Health`).
- OIDC endpoints: **authorization, token, userinfo, discovery, JWKS, introspection, revocation,
  end-session** — served by the library, mounted through the gateway under the tenant prefix.
- **Authorization Code + PKCE (S256)**, refresh tokens (rotation), client auth
  `client_secret_basic`/`_post` + `none` (public/PKCE).
- **Per-tenant signing keys**: storage, JWKS publication, rotation state machine satisfying D007 §8
  Q8. Keys are **created by `system_batch` during seeding/provisioning**, never lazily on the request
  path (§7.7).
- **Client registry**: manual registration + a seeded conformance client; hashed confidential secrets
  (Argon2id via the existing hasher seam); per-client access-token type (opaque | JWT).
- A **stub login route** (`/t/{tenant}/login`) that completes an auth request against a seeded test
  subject — the seam M2.5 replaces.
- New schema `authn` migration `000001_authn_op` (complete DDL in **Appendix A**; roles created
  idempotently so the migration replays standalone).
- **Two small `directory` changes** (same change, §7.3): migration `000009_tenant_slug` (add
  `slug` + `tenant_lookup` role + grant + permissive-for-that-role RLS policy) and
  `contract.TenantResolver`.
- A **`make oidc-conformance`** target with a concrete recipe (§7.12) — OIDF suite in Docker,
  Basic OP + Config OP plans, pinned `IMAGE_TAG`.
- A **JOSE substrate** (`internal/jose` registry + `internal/token` composer, §7.14): JWS(EdDSA/RS/ES/PS)
  + opaque shipped; JWE/JARM **phased** (seam + policy fields + fail-closed rejection present now). The
  per-tenant policy lives in `authn.tenant_token_policy` (Appendix A).
- Same-change docs & wiring: `modules/authn/README.md`, `modules/directory/README.md`,
  `docs/STRUCTURE.md` §1 (module list) + §4 (authN engine-seam note) + §5 (pin `zitadel/oidc ≥ v3.47`,
  `go-jose` **direct** dep note, dependency-location policy, new `LOOKUP_DATABASE_URL` env),
  **`go.work`** (add `./modules/authn`), **`Makefile`**
  (`test-integration` adds `-schema authn`; new `oidc-conformance` target), **`scripts/check-boundaries.sh`**
  (intra-module **import firewall** rule, §7.13 + test #17), `libs/tenancy`
  (`NewLookupPool` + role switch), **`cmd/asmita`** (mount branch + `seed-oidc-conformance` and
  `rotate-signing-key` subcommand dispatch), `MILESTONES.md` 2.1 tick.
- **D007 update + new global design doc (`00-global/017`, §13 Q12):** record the config-first per-tenant
  capability/compliance-profile principle in `007-…architecture.md` and define the tenant
  configuration/compliance model that feeds M1.3, M3, M5.1 and M6 (same doc; DRAFT).
- `authn.v1.*` event subjects **reserved only** (Q7); no emission in M2.1. **Landed from M2.7:** emitted via the authn-owned outbox (`034a`).
- **Boundary note (critic finding 9):** M2.1 implements only the minimum refresh rotation +
  revocation + introspection the OP core requires; **M2.2** extends to session listing, all-sessions
  logout, and cross-device revoke. M2.1 writes minimal authN audit rows; **M2.7** owns the full
  taxonomy and PII boundary.

### 1.2 Out of scope (explicitly deferred)
- **Real login/registration/consent UI & attribute collection** → **M2.5** (UX.6).
- **Sessions & token lifecycle beyond the OP core** (lists, all-sessions logout, cross-device revoke
  UI) → **M2.2**.
- **Passkeys/WebAuthn (M2.3), TOTP/MFA policy (M2.4)**; M2.1's login stub does no MFA.
- **SAML-SP (M2.6)**, **authN audit taxonomy/PII completeness (M2.7)**, **JWKS rotation drill +
  key-storage hardening review (M2.8)**; M2.1 designs the key model + rotation trigger so M2.8 needs
  no schema change, and writes minimal authN audit rows in-tx (§7.11).
- **RFC 7591 DCR, RFC 8693 token exchange, RFC 8628 device flow, PAR/RAR/DPoP, mTLS, JAR/JARM** — later
  (each is an optional-storage interface added when a tenant needs it).
- **`client_secret_jwt` / HMAC JOSE** — unsupported by design (secret hashed; §3 D5).
- **Formal OIDF certification submission** (paid) → M6.1; M2.1 runs the suite locally.
- **Multi-region key replication, HSM/KMS key custody** → M6 (secrets/key posture).
- **The generic OP-wrapper SPI** (`libs/spi` registry to swap the OIDC engine) → pending **Q11**;
  the **import firewall + documented seams (§7.13)** are the enforced extensibility guarantee in the
  meantime; if the user prefers an explicit runtime seam now, it is added in M2.1, else deferred.

---

## 2. Constraints (inherited; not re-litigated)

- **STRUCTURE rule 2**: `authn` owns schema `authn`; no cross-schema read/JOIN; directory data goes
  through a **contract interface**. (The conformance seed that needs a directory tenant/subject is
  therefore split — §7.8.)
- **STRUCTURE rule 3**: DB write + outbox + audit in ONE tx where a mutation is an Asmita event. M2.1
  emits **no** events (Q7) → mutations are state-only + **audit-only** rows via `RecordAudit` in-tx.
- **STRUCTURE rule 4**: every `authn` table carries `tenant_id` + `region`; tenant context only from
  the verified issuer/session/token, never request input.
- **STRUCTURE rule 5/§5**: SPI seams = narrow interface + registry + default. New dep = `zitadel/oidc`
  (inventoried) **plus a direct `go-jose/v4` import** for the `op.Storage` signatures (`jose.JSONWebKey`
  / `jose.SignatureAlgorithm`) → added to §5 same-change. `x/oauth2` is not imported directly.
- **STRUCTURE rule 6**: minimal diff, no speculative code, no comments unless asked.
- **Import firewall — the "not bound to the library" guarantee (STRUCTURE rule 10).** The OIDC engine
  (`github.com/zitadel/oidc/...`) may be imported **only** by `modules/authn/internal/{provider,opstorage,
  keystore}`. The JOSE library (`github.com/go-jose/...`) may be imported only by those three **plus** the
  substrate/composer `internal/jose` and `internal/token` (§7.14). Every other `authn` package —
  flow/interaction, session, claims, audit, resolver, mount, login stub, `httperr`, and `cmd` — must
  depend on our own types, never the library. Consequence: algorithm, flow, session, claims and domain
  code **cannot** couple to the library; swapping the engine later rewrites **two-or-three isolated
  packages**, not the module. Enforced by an **intra-module rule added to `scripts/check-boundaries.sh`**
  (same change); rationale and the per-axis matrix are in **§7.13**.
- **STRUCTURE rule 8**: every SQL statement idempotent (Appendix A).
- **`system_batch` never on the request path** (rule 8 / `libs/tenancy:59`). The resolver uses the new
  `tenant_lookup` role (Q9).
- **Secrets env-only**; **no PII/token material in logs or events** (D007 attack vector 3).

---

## 3. Options considered

### D1 — Multi-tenant issuer model *(headline)*
| Option | Why considered | Verdict |
| --- | --- | --- |
| **A. Issuer-per-tenant, path-based** `https://{host}/t/{tenant}` (recommended) | unique issuer + per-tenant keys on one host; no wildcard cert; `IssuerFromContext` + Spring SAS precedent | **accept**; subdomain behind the same resolver |
| B. Issuer-per-tenant, subdomain `{tenant}.{host}` | conventional SaaS | **config mode** (needs wildcard DNS+TLS; same resolver) |
| C. Single issuer + tenant claim | simplest routing | **reject** — shared signing keys ⇒ cross-tenant forgery |

### D2 — OP storage & hosting shape
| Option | Verdict |
| --- | --- |
| **`op.Storage` adapter over Postgres in a new `authn` schema** (recommended) | **accept** |
| Reuse `directory` schema/tables | **reject** — one-owner-per-store; couples migrations |
| In-memory / Redis | **reject** — not durable; no Redis in the stack |

### D3 — Access-token format
| Option | Verdict |
| --- | --- |
| **Opaque reference default + RFC 7662 introspection; RS256 JWT per-client opt-in** | **accept** (D007) |
| Always JWT | **reject as default** — no revocation; keep as opt-in |

### D4 — Client registration
| Option | Verdict |
| --- | --- |
| **Manual registration + seeded conformance client** | **accept** — "manual" in M2.1 = the same `system_batch` seed/CLI path (`asmita seed-oidc-conformance`); a client-management API arrives with the console (5.1) |
| RFC 7591 DCR now | **reject for M2.1** — not in *Done when*; larger surface |

### D5 — Client-secret storage
| Option | Verdict |
| --- | --- |
| **Argon2id hash (existing hasher seam); no `client_secret_jwt`** | **accept** |
| Encrypted (reversible) secret | **defer** — only if a tenant needs HMAC JOSE |
| Plaintext | **reject** |

### D6 — Tenant identifier for issuer routing
| Option | Verdict |
| --- | --- |
| **Add `directory.tenants.slug` (normalized, unique) via migration `000009`; resolve by slug** (recommended) | **accept** — `name` is display-only and not URL-safe |
| Reuse `name` | **reject** — spaces/case/unicode; breaks issuer URL canonicalization |

---

## 4. Reasoning & best practices

- **Correctness first, library-owned protocol.** We implement the *storage* and *tenant/issuer* seams;
  the certified library owns the protocol state machine (small-libs policy; "never fork").
- **Isolation is the centre of gravity.** Issuer, keys, clients, OP state are per-tenant by
  construction; tenant comes only from the verified issuer path — mirroring rule 4 and D007 attack
  vector 2.
- **Reversibility.** Three narrow seams — the `op.Storage` adapter, the issuer resolver, the login
  route — contain change (issuer mode, login UI, even the library).
- **Deny-closed & secure defaults.** PKCE S256; algorithm allow-list EdDSA/RS\*/ES\* (no HS\*); opaque
  tokens with authenticated crypto; introspection requires client auth + audience; unknown tenant ⇒
  deny (never a default).
- **Least privilege on the request path.** The resolver runs on a dedicated NOBYPASSRLS role that can
  read only `{id,name,region,slug}` — never `system_batch`.

---

## 5. Standards adherence

| Standard | How this design adheres | Later |
| --- | --- | --- |
| OIDC Core 1.0 / Discovery 1.0 | library-served; per-request issuer | certification M6.1 |
| OAuth 2.0 (6749) + PKCE (7636) forced S256 | `op.Config.CodeMethodS256` | M2.1 |
| RFC 9700 Security BCP | PKCE everywhere, no implicit, strict redirect match, refresh rotation, asymmetric signing only (EdDSA/RS\*/ES\*; no HS\*) | M2.2/M2.8 |
| RFC 7662 / RFC 7009 | library endpoints over storage; client-auth required | M2.1 |
| RFC 9068 | per-client opt-in only | later |
| RFC 7517 / JOSE | per-tenant JWKS, `kid`, allow-list; no HS\* | M2.8 |
| NIST 800-63B / ASVS V7 | asymmetric signing, secret hashing, TLS-only | M2/M6 |

Honest gaps: OIDF **certificate** later (M6.1); FAPI out of scope; `client_secret_jwt` unsupported;
DCR not in M2.1.

---

## 6. Attack vectors (design perspective)

| # | Vector | Mitigation in this design | Residual |
| --- | --- | --- | --- |
| 1 | Shared issuer ⇒ shared key ⇒ cross-tenant forgery | issuer-per-tenant + per-tenant keys; tenant from verified issuer | Low |
| 2 | Opaque-token forge (GHSA-j8gq-92xf-382c) | pin `≥ v3.47`; `op.WithCrypto(op.NewAES256GCMCrypto(envKey))` | Low (key custody M6) |
| 3 | Client-derived tenant context | tenant only from issuer path/host; resolver validates; deny-closed | Low |
| 4 | Code interception / PKCE downgrade | S256 enforced; code bound to client+redirect; single-use | Low |
| 5 | Refresh replay | rotation + reuse detection; opaque; revocable | Low–Med |
| 6 | Client-secret DB leak | Argon2id hash; never logged | Low |
| 7 | `alg=none` / HS\* confusion | allow-list; `kid`+`alg` match; no symmetric signing | Low |
| 8 | Token/PII in logs/audit/events | authN audit/events carry ids only (§7.11) | Low |
| 9 | RLS bypass via pooled `SET` | FORCE RLS + NOBYPASSRLS + per-tx `SET LOCAL` (M1.6 proof) | Low |
| 10 | Auth-request/token storage growth (DoS) | TTL purge job, indexes, code expiry; rate limits later | Med (watch) |
| 11 | Supply chain of `zitadel/oidc` | pinned floor; advisory watch (M6.4); adapter seam | Med (standing) |
| 12 | Resolver as cross-tenant read vector | dedicated `tenant_lookup` role, NOBYPASSRLS, returns `{id,name,region,slug}` only | Low |

---

## 7. Detailed design

### 7.1 Module layout (new `modules/authn`, one `go.mod`)

```
modules/authn/
  go.mod                       module github.com/VinodAtwal/Asmita/modules/authn
  doc.go                       package authn (doc only)
  authn.go                     exported wire surface: OPRoutes(cfg, deps) []gatewaycontract.Route
  contract/
    userclaims.go              UserClaims interface (consumer-defined; stub in M2.1) + DTOs (zero deps)
    recorder.go                re-export the audit contract alias used by authn (or import audit/contract)
  migrations/
    000001_authn_op.up.sql     Appendix A (schema authn + tables + RLS + grants + roles idempotent)
    000001_authn_op.down.sql
  internal/
    config/config.go           env parsing + validation (§7.9b)
    issuer/issuer.go           tenant+issuer resolver (path & subdomain) -> context
    opstorage/
      storage.go               Storage struct (embed op.Storage) + Health
      client.go                GetClientByClientID, AuthorizeClientIDSecret, GetKeyByIDAndClientID
      authrequest.go           CreateAuthRequest, AuthRequestByID/ByCode, SaveAuthCode, DeleteAuthRequest
      token.go                 CreateAccessToken, CreateAccessAndRefreshTokens, TokenRequestByRefreshToken,
                               GetRefreshTokenInfo, RevokeToken, SetIntrospectionFromToken
      userinfo.go              SetUserinfoFromScopes(empty), SetUserinfoFromToken, GetPrivateClaimsFromScopes,
                               ValidateJWTProfileScopes
      keys.go                  SigningKey, SignatureAlgorithms, KeySet
      models.go                row structs + mappers to op/oidc types
    keystore/keystore.go       signing-key generation/lifecycle + rotation (called by seed/tool)
    provider/provider.go       op.Config assembly, op.NewProvider, op.WithCrypto, op.RegisterServer
    mount/mount.go             chi wildcard route + resolver middleware + StripPrefix (§7.5)
    loginstub/handler.go       M2.1 stub login route (replaced by M2.5)
    httperr/                   error mapping to OIDC responses
  README.md
```

### 7.2 New schema `authn` — tables, RLS, grants

The **complete, idempotent DDL** is in **Appendix A** (`000001_authn_op.up.sql` / `.down.sql`). Shape:
- **`tenant_id text NOT NULL CHECK (tenant_id <> '')` on every table** + `region text NOT NULL` —
  matching the existing store convention (critic finding 1).
- Tables: `clients`, `auth_requests`, `auth_codes`, `access_tokens`, `refresh_tokens`, `signing_keys`.
- **`signing_keys` PK = `(tenant_id, kid)`** — `kid` is tenant-unique (`t{tenant}-{uuidv7}`), so it
  never collides across tenants (critic finding 5); the `kid` primary key is *not* global.
- **Roles created idempotently inside this migration** (mirroring `000001_directory_tenancy` lines
  10–19) so `migrate -schema authn up/down/up` replays on a fresh DB (critic finding 12). `tenant_lookup`
  itself is created in the directory migration `000009` (§7.3); the `authn` migration creates
  `tenant_app`/`system_batch` defensively if absent.
- RLS: `ENABLE` + `FORCE` + drop-then-create policy `tenant_id = current_setting('app.tenant_id', true)`
  (`WITH CHECK` on the same) on every table.
- Grants (least privilege, deny-closed):
  ```sql
  GRANT USAGE ON SCHEMA authn TO tenant_app, system_batch;   -- tenant_lookup gets NO authn access
  GRANT SELECT, INSERT, UPDATE, DELETE ON
      authn.auth_requests, authn.auth_codes, authn.access_tokens, authn.refresh_tokens TO tenant_app;
  GRANT SELECT ON authn.clients, authn.signing_keys TO tenant_app;   -- request path reads (and decrypts) private_jwk under SELECT-only
  GRANT ALL ON
      authn.clients, authn.auth_requests, authn.auth_codes, authn.access_tokens,
      authn.refresh_tokens, authn.signing_keys TO system_batch;
  ```
  The request path is **SELECT-only on `clients`/`signing_keys`**; a missing key/client ⇒ fail closed.

### 7.3 Issuer & tenant resolution (`internal/issuer`) + the directory changes

- Modes: **path** (`/t/{tenant}/…`, default) and **subdomain** (`{tenant}.{host}`, opt-in), selected
  by `AUTHN_ISSUER_MODE` + `AUTHN_ISSUER_BASE`.
- **Cross-module boundary (rules 2/9).** The tenant registry lives in `directory.tenants`, so `authn`
  resolves through a **directory `contract` interface**:
  ```go
  // modules/directory/contract/tenant.go (added in this change; zero deps)
  type Tenant struct { ID string; Region string; Slug string }
  var ErrTenantNotFound = errors.New("directory: tenant not found")
  type TenantResolver interface {
      ResolveBySlug(ctx context.Context, slug string) (Tenant, error)
  }
  ```
- **Slug column (critic finding 4).** `directory.tenants` has no slug today (`id,name,region,status,
  created_at`). Add it via **`directory/migrations/000009_tenant_slug.up.sql`** (idempotent):
  ```sql
  ALTER TABLE directory.tenants ADD COLUMN IF NOT EXISTS slug text;
  UPDATE directory.tenants SET slug = lower(regexp_replace(name, '[^a-zA-Z0-9]+', '-', 'g'))
      WHERE slug IS NULL;
  ALTER TABLE directory.tenants ALTER COLUMN slug SET NOT NULL;
  CREATE UNIQUE INDEX IF NOT EXISTS ux_tenants_slug ON directory.tenants (slug);
  ```
  Slug canonicalization in the resolver: lower-case, trim, validate `^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`
  before lookup; a malformed slug is a 404 without a DB hit.
- **Request-path-safe resolver role (critic finding 3).** The resolver runs on a new **`tenant_lookup`
  role: `NOLOGIN NOBYPASSRLS`** (created in `000009`), with a column-limited grant and a permissive
  read policy for that role only:
  ```sql
  DO $$ BEGIN
    IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname='tenant_lookup') THEN
      CREATE ROLE tenant_lookup NOLOGIN NOBYPASSRLS;
    END IF;
  END $$;
  GRANT USAGE ON SCHEMA directory TO tenant_lookup;
  GRANT SELECT (id, name, region, slug, status) ON directory.tenants TO tenant_lookup;
  DROP POLICY IF EXISTS tenants_lookup ON directory.tenants;
  CREATE POLICY tenants_lookup ON directory.tenants FOR SELECT TO tenant_lookup USING (true);
  ```
  `libs/tenancy` gains `NewLookupPool(ctx, dsn)` (pins `SET ROLE tenant_lookup`), and `cmd` wires it as
  a third pool. This **preserves the "never `system_batch` on the request path" invariant** while
  allowing the one unavoidable cross-tenant read (research Finding: slug→id needs cross-tenant). The
  `tenant_lookup` role can see only `{id,name,region,slug,status}` — no PII. `status` is included so the
  resolver can keep the **active-only** filter (`WHERE slug = $1 AND status = 'active'`) — a suspended
  tenant must not resolve (user decision 2026-10-14, §13 correction C17).
  **Concrete wiring required (critic finding 2):** (a) `000009` ends with `GRANT tenant_lookup TO
  tenant_login;` so the login role can assume it; (b) `libs/tenancy.newRolePool`'s role switch is
  extended to accept `"tenant_lookup"`; (c) a `LOOKUP_DATABASE_URL` env (defaults to
  `TENANT_DATABASE_URL`) is provisioned like the M1.6 logins; (d) `libs/tenancy` + the STRUCTURE env
  table entry are listed in §1.1 same-change docs. Without (a)+(b) the pool cannot `SET ROLE` and the
  resolver fails at runtime.
  `directory` **owns** the `TenantResolver` implementation (reads via the `tenant_lookup` pool); exact
  signature: `func (r *Resolver) ResolveBySlug(ctx context.Context, slug string) (contract.Tenant, error)`
  where `contract.Tenant` is the `contract` package struct below.
  *(Alternative considered and noted: mirror `(slug→id,region)` into `authn.tenant_index` from
  `iam.v1.tenant.*` events — rejected for M2.1 as premature; revisit at 10x.)*
- Middleware (OIDC paths only): extract slug → `TenantResolver.ResolveBySlug` → store
  `tenancy.Tenant{ID,Region}` + the issuer string in context. Unknown/malformed ⇒ 404, never a default.

### 7.4 `op.Storage` adapter (`internal/opstorage`)

Interface (verbatim `zitadel/oidc/v3 v3.51.14 pkg/op/storage.go`; `Storage = AuthStorage + OPStorage +
Health`). The adapter embeds `op.Storage` and implements all methods; the optional interfaces
(`ClientCredentialsStorage`, `TokenExchangeStorage`, `DeviceAuthorizationStorage`,
`CanSetUserinfoFromRequest`, `CanGetPrivateClaimsFromRequest`, `CanTerminateSessionFromRequest`) are
**not** implemented (keeps client_credentials/token-exchange/device/DCR off):

```go
// AuthStorage
CreateAuthRequest(context.Context, *oidc.AuthRequest, string) (AuthRequest, error)
AuthRequestByID(context.Context, string) (AuthRequest, error)
AuthRequestByCode(context.Context, string) (AuthRequest, error)
SaveAuthCode(context.Context, string, string) error            // (authRequestID, code)
DeleteAuthRequest(context.Context, string) error
CreateAccessToken(context.Context, TokenRequest) (accessTokenID string, expiration time.Time, err error)
CreateAccessAndRefreshTokens(ctx context.Context, request TokenRequest, currentRefreshToken string) (accessTokenID string, newRefreshToken string, expiration time.Time, err error)
TokenRequestByRefreshToken(ctx context.Context, refreshToken string) (RefreshTokenRequest, error)
TerminateSession(ctx context.Context, userID string, clientID string) error
RevokeToken(ctx context.Context, tokenOrTokenID string, userID string, clientID string) *oidc.Error
GetRefreshTokenInfo(ctx context.Context, clientID string, token string) (userID string, tokenID string, err error)
SigningKey(context.Context) (SigningKey, error)
SignatureAlgorithms(context.Context) ([]jose.SignatureAlgorithm, error)
KeySet(context.Context) ([]Key, error)
// OPStorage
GetClientByClientID(ctx context.Context, clientID string) (Client, error)
AuthorizeClientIDSecret(ctx context.Context, clientID, clientSecret string) error
SetUserinfoFromScopes(ctx context.Context, userinfo *oidc.UserInfo, userID, clientID string, scopes []string) error // deprecated → sets Subject only
SetUserinfoFromToken(ctx context.Context, userinfo *oidc.UserInfo, tokenID, subject, origin string) error
SetIntrospectionFromToken(ctx context.Context, userinfo *oidc.IntrospectionResponse, tokenID, subject, clientID string) error
GetPrivateClaimsFromScopes(ctx context.Context, userID, clientID string, scopes []string) (map[string]any, error)
GetKeyByIDAndClientID(ctx context.Context, keyID, clientID string) (*jose.JSONWebKey, error)
ValidateJWTProfileScopes(ctx context.Context, userID string, scopes []string) ([]string, error)
// Health
Health(context.Context) error
```

Semantics bound to the implementation:
- Every method opens `tenancy.Begin(ctx, tenantPool, tenantFromCtx)` (RLS scoped).
- `CreateAccessToken` `TokenRequest` may be a `TokenRequest`/`AuthRequest`/`JWTTokenRequest`/
  token-exchange request → M2.1 supports only `AuthRequest`/refresh; others return
  `oidc.ErrUnsupportedGrantType`.
- `CreateAccessAndRefreshTokens` returns the **refresh token value** (id == credential) stored in
  `authn.refresh_tokens.id`; rotation invalidates the prior row when `currentRefreshToken != ""`.
  *(**Amended 2026-10-17 by `023` §8.1 #1:** the refresh **value** is now a random 32-byte base64url
  string and `authn.refresh_tokens.id` is its **sha256 hex** — the raw value is never stored. M2.2
  owns this change; the rotation semantics here still hold, only the at-rest form changes.)*
- `GetRefreshTokenInfo` returns `op.ErrInvalidRefreshToken` for non-refresh tokens.
- `SignatureAlgorithms` excludes `HS*`; `KeySet` returns active + retiring public keys.
- `GetClientByClientID`/`GetKeyByIDAndClientID` return an error implementing `op.StorageNotFoundError`
  (`IsNotFound()`) when absent.
- `SetUserinfoFromScopes` → no claims, but **sets `userinfo.Subject = subject`**: `CreateTokenResponse`
  calls `claims.SetUserInfo(userInfo)` which assigns `t.Subject = userInfo.Subject`, so leaving it
  empty blanks the id_token `sub`. *(Corrected 2026-10-15 — see §13 row 15.)*
  `GetPrivateClaimsFromScopes` → claims via **`contract.UserClaims`** (§7.4b);
  `SetIntrospectionFromToken` populates claims only when the calling client is in the token's
  audience, else inactive.
- **FK/RI notes (ADR-002):** the only modeled FK is the tenant-inclusive
  `auth_codes → auth_requests` (Appendix A); `refresh_tokens.parent_id` is a **lineage column with no
  FK** (if ever constrained it MUST be composite `(tenant_id, parent_id) → refresh_tokens(tenant_id,
  id)`), and every `client_id` reference is **deliberately unconstrained** (enforced in application
  code, not RI, to avoid per-row FK checks on the hot token path).

#### 7.4b `UserClaims` (consumer-defined; **no** directory contract in M2.1)
To avoid speculative cross-module surface (STRUCTURE rule 10; critic finding 15), M2.1 keeps the
claims source **inside `authn`**:
```go
// modules/authn/contract/userclaims.go — zero deps
type UserInfo struct { Subject string; Email string; EmailVerified bool; Name string }
type UserClaims interface {
    Claims(ctx context.Context, tenantID, subject string, scopes []string) (UserInfo, error)
}
```
Default (`internal/opstorage`): a **seeded-subject stub** (M2.1). The real `directory`-backed
implementation lands at **M2.5**, when the directory profile contract is actually needed.

### 7.5 Provider assembly, mounting & routes

- `internal/provider` builds the provider once:
  ```go
  opConfig := &op.Config{ CodeMethodS256: true, GrantTypeRefreshToken: true, AuthMethodPost: true,
      DefaultLogoutRedirectURI: cfg.defaultLogout }
  copy(opConfig.CryptoKey[:], cfg.tokenCryptoKey) // 32 bytes, validated
  // 3rd arg is a FACTORY: func(insecure bool) (op.IssuerFromRequest, error), not an IssuerFromRequest.
  provider, err := op.NewProvider(opConfig, storage, issuer.Factory(cfg),
      op.WithCrypto(op.NewAES256GCMCrypto(cfg.tokenCryptoKey, "")),
      maybeAllowInsecure(cfg.insecure))
  ```
  `op.IssuerFromRequest` is `func(r *http.Request) string` (`v3.51.14` `op/config.go:58`); the factory
  returns one (and errors when the issuer base is unusable). `internal/issuer` stays engine-free (it
  returns `func(*http.Request) string`); `internal/provider` adapts it to `op.IssuerFromRequest` so the
  engine type never leaks into the resolver.
- **Mounting (critic finding 7).** `op.NewProvider` returns a `*Provider` that is **already an
  `http.Handler`** serving the OP endpoints (`v3.51.14` `op/op.go:294` sets `o.Handler = CreateRouter(...)`);
  `op.RegisterServer` is a *separate* experimental `Server` API and is **not** used. `authn.OPRoutes`
  registers the provider handler once per HTTP method as a **chi wildcard route** `/t/{tenant}/*`; the
  handler (`internal/mount`) (1) extracts the tenant, (2) calls the engine-free resolver →
  `tenancy.Tenant` into context, (3) strips the `/t/{tenant}` prefix (chi route param), then delegates.
  Subdomain mode uses host-based resolution with the same handler and no strip. **The exact library
  endpoint path strings are confirmed by an added spike test (§8 #15) against the pinned `v3.51.14`**
  rather than assumed.
- Logical issuer-relative endpoints the library serves (for reference; not separate `contract.Route`s):
  `/authorize`, `/authorize/callback` (the login-UI return path — `op.AuthCallbackURL` =
  `{AuthorizationEndpoint}/callback`, `v3.51.14` `op/op.go:162-169`), `/oauth/token`, `/userinfo`,
  `/oauth/introspect`, `/revoke`, `/keys`, `/end_session`,
  `/.well-known/openid-configuration`. The issuer is `{AUTHN_ISSUER_BASE}/t/{tenant}` (path mode) or
  `https://{tenant}.{host}` (subdomain). *(Corrected 2026-10-15 from the earlier `/oauth/revoke`,
  `/oauth/keys`, `/oidc/logout`: the real `v3.51.14` defaults are `revoke`, `keys`, `end_session`
  — `op/op.go:25-35`; guarded by §8 #15.)*

### 7.6 Login seam (`internal/loginstub`)
- `GET/POST /t/{tenant}/login?authRequestID=…` renders a trivial form; on submit sets the subject to
  the seeded test subject, marks the auth request done via storage, and redirects back into the OP.
  Guarded by `AUTHN_LOGIN_STUB=1`; absent in production posture. **Replaced by M2.5.**
- **Amended by `032c` (S2, built 2026-10-29):** `/login` now dispatches to the **Flows** handler
  (`internal/flows`) whenever `d.Flows` is non-nil — the mount gate checks Flows **first**, and the
  stub is reachable only as the nil-Flows fallback (a dev convenience; the conformance script's
  `AUTHN_LOGIN_STUB=1` is inert because its env always mounts Flows, so `make oidc-conformance`
  serves the real step machine — its browser modules need the seeded conformance user's
  credentials per §7.8, and are tolerated to skip). The real surface is the
  A1→A2→A5 step machine on `authn.auth_requests` (`032c` D4); the id (`?authRequestID=`) is its
  required entry point.

### 7.6a Interaction ownership — OTP / MFA / consent plug in here (the flow axis)

The library **does not own login/interaction**; its own `NewProvider` doc says *"This does not include
login. Login is handled with a redirect that includes the request ID."* Inserting an extra step
(a one-time-password / TOTP challenge, WebAuthn, consent, ToS, attribute collection) is therefore a
step in **our** login handler — **not** a modification of the engine. Authorization-code + PKCE flow:

```
1. GET  /t/{tenant}/authorize?response_type=code&code_challenge=…&acr_values=…
          library parses + validates client/redirect/PKCE
          → Storage.CreateAuthRequest()  (OURS: persists row, returns AuthRequest{ID})
          → RedirectToLogin(): 302 to Client.LoginURL(authRequestID)      ← library yields here
──────────────────────────────────────────────────────────────────────────────────────────
2. THAT URL IS OUR UI — the library runs nothing during this segment:
          step 1  password form       → verify (plugins/hasher)
          step 2  OTP / TOTP form     → verify + backup code            ← THE "EXTRA STEP"
          step 3  consent / ToS / attribute collection (optional)
          → Storage.SetAuthRequestAuthorized(ctx, tenant, id, subject, amr, acr, authTime)
             (OURS: sets subject + done=true; library's AuthRequest is read-only → the setter is ours)
          → 302 to op.AuthCallbackURL(provider)  =  /t/{tenant}/authorize/callback?id=<authRequestID>
──────────────────────────────────────────────────────────────────────────────────────────
3. GET  /t/{tenant}/authorize/callback?id=…
          library AuthRequestByID() → checks authReq.Done() → creates the code → 302 to client ?code&state
4. POST /t/{tenant}/oauth/token (code + code_verifier)  → tokens        ← normal PKCE exchange
```

Only **four contract points** exist between the library and our flow: `Client.LoginURL(authRequestID)`,
`AuthRequest.GetID()`, our storage setter that marks it authorized, and `op.AuthCallbackURL(provider)`.
The `AuthRequest` interface already exposes `GetACR()`, `GetAMR()`, `GetAuthTime()`, so the factors
performed propagate onto the session/tokens (`amr` e.g. `["pwd","otp"]`, `acr`, `auth_time`) — **but only
if we persist them.** Our `auth_requests` row stores `subject`, `amr text[]`, `acr text`, `auth_time
timestamptz` (Appendix A); `SetAuthRequestAuthorized` writes all four, and our `op.AuthRequest`
implementation reads them back so the library copies them onto the code/token. The setter is ours because
the library's `AuthRequest` is read-only. Step-up inputs available to the handler: `prompt=login`
(library forces `max_age=0`), `max_age`, `acr_values`.
- **Pre-store validation is ours, not `AuthorizeValidator` (critic F2/N2).** `v3.51.14` defines an
  `AuthorizeValidator` interface (`op/auth_request.go`) but **`op.NewProvider`'s `*Provider` does not
  implement `ValidateAuthRequest`, so the library never calls it** — that seam only works if you build a
  custom `openid.Provider`. Therefore request-time policy checks (client active, redirect URI, allowed
  scopes/response types, tenant capability) happen **inside our `Storage.CreateAuthRequest`** before the
  row is written, returning an OAuth error to the library. No reliance on the dead seam.
  **Built (`032c` D19):** the `prompt=none` rules live here — `prompt=["none"]` alone ⇒
  `login_required`, combined with another value ⇒ `invalid_request`, no row written; and a
  read guard in the flows handlers 303s any already-written `prompt=none` row to the callback
  (the engine then answers `interaction_required` on the client side).

M2.1 ships the stub only; **M2.3 (passkeys), M2.4 (TOTP + tenant MFA policy), M2.5 (full flows +
attribute collection)** are each "another step/decision in this handler + `amr`/`acr` bookkeeping" —
**no change to the OP core.**

### 7.7 Signing keys & rotation (`internal/keystore`)
- **Ownership (critic finding 5):** keys are created by `system_batch` in
  `asmita seed-oidc-conformance` and by tenant provisioning (5.4) — **never lazily on the request
  path**. `keystore.Generate(ctx, systemPool, tenant, alg)` inserts the `active` key; the request path
  is SELECT-only. If no `active` key exists, `SigningKey` fails closed.
- `kid` = `t{tenantID}-{uuidv7}` (tenant-unique; stored as part of PK `(tenant_id, kid)`).
- Default algorithm **EdDSA (Ed25519)**; RS256 fallback; allow-list EdDSA/RS256/384/512/ES256/384/512;
  **no HS\***.
- **Client ↔ key reconciliation (critic finding 4):** each tenant has **one active signing key per
  algorithm family** (invariant A since `035` §3.1: exactly one active row per `(tenant_id,
  algorithm)`); a client's `id_token_signed_alg` must equal that key's algorithm family. `id_token_signed_alg`
  defaults to **`EdDSA`** (Appendix A) so the default client matches the default key. A client whose
  requested alg has no matching tenant key is **rejected at registration/seed** (fail closed). If a
  tenant later needs a different family, `keystore` mints a second active key for that family and
  `SignatureAlgorithms(ctx)` returns every algorithm with an available active key (never the full
  static allow-list).
- `KeySet(ctx)` returns active + `retiring` public keys; `retiring` keys drop after `retire_after`
  (created_at + max access-token lifetime). **Forced rotation** sets the old key `retired` immediately
  (rejected by `kid`). Tool: `asmita rotate-signing-key --tenant … [-alg <alg>] [--force]`
  (system_batch) — `-alg` rotates **one** family (minting it when absent), no `-alg` rotates
  **every active family** in one transaction (`035` §3.3); driven by the M2.8 drill.
- Private JWK encrypted at rest with AES-256-GCM under `AUTHN_SIGNING_KEY_MASTER` (M2.1-minimal; HSM/KMS
  is M6). Public JWK plaintext. The JWKS cache holds the whole key set **keyed per tenant** (not per
  `kid`), TTL `AUTHN_JWKS_CACHE_TTL`, **default `0` = always-fresh JWKS** (`035` §3.4, Q1=A) — a
  non-zero TTL re-opens the post-rotation window where `/keys` can miss the new kid until it lapses.

### 7.8 Seeding & conformance fixture (split across the boundary)
- **`authn` owns its own seed** (`asmita seed-oidc-conformance`, `system_batch`): creates the `authn`
  clients (`client_secret_basic`, `client_secret_post`, one public PKCE client) with the OIDF redirect
  URI `https://localhost.emobix.co.uk:8443/test/a/{ALIAS}/callback`, and the **active signing key**.
  Idempotent (`ON CONFLICT DO NOTHING`).
- **Directory-side seeding is *not* done by `authn` (critic findings 2, 6).** The `cmd`-level
  orchestrator calls the **directory contract** provisioning surface — `directory` owns it, on the
  `system_batch` pool:
  ```go
  // modules/directory/contract/provision.go (added in this change; zero deps)
  type Provisioner interface {
      EnsureTenant(ctx context.Context, slug, region string) (Tenant, error) // idempotent by slug
      EnsureSeedUser(ctx context.Context, tenant Tenant, subject string) error
  }
  ```
  `Tenant` is `{ID string; Region string; Slug string}` (§7.3). The orchestrator resolves the tenant
  first, then passes the resolved `{tenant_id, region}` to `authn`'s seed. **No `authn` code writes
  `directory.*`.** The CLI surface is added to `cmd/asmita` dispatch (§7.9) and listed in §1.1.

### 7.9 `cmd/asmita` wiring
- Build `authn` once and append `authn.OPRoutes(cfg, authn.Deps{TenantPool, SystemPool, LookupPool,
  TenantResolver, Provisioner, AuditRecorder, UserClaims, Log})` **when `AUTHN_ISSUER_BASE` is set**
  (deny-closed otherwise, mirroring `wireDirectory`). `TenantResolver`/`Provisioner` are the directory
  implementations (system/lookup pools), injected here. Construct the `LookupPool` via
  `tenancy.NewLookupPool(ctx, envOr("LOOKUP_DATABASE_URL", tenantDSN))`. Register an authn readiness
  checker (DB ping + an active signing key exists for at least one tenant). No change to the directory
  dev tenant stand-in.
- **New subcommands** (dispatch added beside `migrate`/`admin-prove`/`provision-logins`):
  `seed-oidc-conformance` (directory `Provisioner` → `authn` seed, §7.8) and
  `rotate-signing-key --tenant … [--force]` (§7.7).

### 7.9b Env vars (validated at boot; deny-closed)
| Var | Required | Default | Rule |
| --- | --- | --- | --- |
| `AUTHN_ISSUER_BASE` | to enable authn | — | public `https://…` origin; unset ⇒ authn routes not mounted |
| `AUTHN_ISSUER_MODE` | no | `path` | `path` \| `subdomain` |
| `AUTHN_TOKEN_CRYPTO_KEY` | yes | — | base64, **exactly 32 bytes** after decode; else fatal |
| `AUTHN_SIGNING_KEY_MASTER` | yes | — | base64, 32 bytes; wraps private JWKs at rest |
| `AUTHN_LOGIN_STUB` | no | `0` | `1` enables `/login` stub (dev/conformance only). **Amended `032c`:** the stub is the **nil-Flows fallback** only — with Flows mounted, `/login` always reaches the real step machine (`032c` D4) |
| `AUTHN_JWKS_CACHE_TTL` | no | `0` | Go duration; **`0` = always-fresh JWKS** (`035` §3.4, Q1=A; an explicit `0`/`0s` parses — Q5=A). Non-zero ⇒ post-rotation staleness window on `/keys` |
| `AUTHN_ACCESS_TOKEN_TTL` | no | `15m` | Go duration (feeds key-retire grace, D007 Q8) |
| `AUTHN_REFRESH_TOKEN_TTL` | no | `720h` | Go duration |
| `AUTHN_INSECURE` | no | `0` | `1` ⇒ `op.WithAllowInsecure()` (local only) |

### 7.10 Extension seams (design-for-extensibility filter, skill §0b)

| Extension point | Shape | Default shipped | Override proof | Sealed? |
| --- | --- | --- | --- | --- |
| Tenant→issuer resolution | config mode + `directory/contract.TenantResolver` | path mode + directory resolver | test resolver stub in unit tests | no |
| User claims for `userinfo` | `authn/contract.UserClaims` | seeded-subject stub | stub impl in M2.1 integration | no (real impl M2.5) |
| Login / interaction (incl. **OTP/MFA/consent**) | our login handler + storage setter | `internal/loginstub` | M2.5 replaces with the real flow UI (§7.6a) | no (M2.5 owns) |
| Signing algorithm set | per-tenant key + `tenant_token_policy.jws_algs` | EdDSA, fallback RS256 | §8 #12 accept/reject | no |
| **JOSE algorithm registry** (JWS/JWE) | `internal/jose.Registry` (§7.14) | JWS EdDSA/RS/ES/PS + opaque | §8 #18 (register 4th alg ⇒ no code change elsewhere) | no |
| **Token composer** (JWS now, JWE phased) | `internal/token` over the registry | JWS id_token + opaque access | §8 #19 (JWE handler absent ⇒ clean error, never a silent downgrade) | no |
| Signing-key provider | `op.SigningKey` interface (`SignatureAlgorithm`/`Key`/`ID`) | `internal/keystore` (Postgres) | alt `SigningKey` impl | no |
| Token crypto | `op.Crypto` (`Encrypt`/`Decrypt`) via `op.WithCrypto` | AES-256-GCM (`NewAES256GCMCrypto`) + `CompositeCrypto` decrypter rotation | KMS/HSM `Crypto` impl | no |
| Access-token format (opaque↔JWT) | `AccessTokenType` per client + our `CreateAccessToken` | opaque + RFC 7662 | per-client JWT opt-in | no |
| Client-auth method | `op.Config` (`AuthMethodPost`/`AuthMethodPrivateKeyJWT`) + `AuthorizeClientIDSecret` | `client_secret_basic` + `client_secret_post` | method toggle | no |
| Endpoint paths | `op.WithCustom*Endpoint` / `op.Endpoints` | library defaults under `/t/{tenant}` | option override | no |
| HTTP middleware on OP handlers | `op.WithHttpInterceptors` | none (gateway does corr-id) | interceptor injection | no |
| Session model | `op.SessionEnder` (`TerminateSession`/`CanTerminateSessionFromRequest`) as the **seam**; our session store is the **default** | **not implemented in M2.1** (M2.2 owns the store) | deferred — M2.2 | no |
| Back-channel logout | `op.Config.BackChannelLogout*Supported` | off (M2.2) | config toggle | no |
| Custom protocol extensions (CIBA / PAR / DCR / device) | **our own endpoints beside the OP** (library has no extension point for new grants) | none in M2.1 | mount as separate `contract.Route`s (ZITADEL precedent) | no — additive, not a rewrite |
| **The OIDC engine itself** | **import firewall (§2/§7.13)** + the three isolated packages | `zitadel/oidc` | swap rewrites `internal/{provider,opstorage,keystore}` only | **reopened — see Q11; not silently sealed (D007 mandates this seam)** |

Everything `authn` exposes to other modules is versioned through `modules/authn/contract`; event
subjects are `authn.v1.*` (new, reserved, not emitted in M2.1). No existing subject/envelope/openapi
contract changes.

> **N5 — "Override proof" means *proved in M2.1*, not aspirational.** Rows whose proof cites a §8 test
> are demonstrated by that test in this change. Rows marked **deferred** (session model → M2.2, JWE
> composer → M2.x, engine wrapper → Q11) are **seams with a named future owner**, not claims true today;
> they are listed so the shape is fixed, not to assert the capability already exists.

### 7.11 In-tx authN audit (M2.1-minimal)
`authn` receives `auditcontract.Recorder` and calls `RecordAudit(ctx, tx, Entry)` on the **same** tx
as the state write. Exact rows (critic finding 11):

| Trigger | `Action` | `Actor` | `Entity` (→ subject) | `Payload` | `EventID` source |
| --- | --- | --- | --- | --- | --- |
| access/refresh token issued | `authn.token.issued` | `client_id` | access-token id | `{scopes, amr, grant}` (no token material) | `libs/ids` uuidv7, minted by authn |
| token revoked | `authn.token.revoked` | `client_id` | token id | `{}` | uuidv7 |
| client auth failure | `authn.client.auth_failed` | `client_id` (or `""`) | `client_id` | `{}` | uuidv7 |

`TenantID`/`Region` come from the request's `tenancy.Tenant`; `CorrID` from the gateway
`X-Request-ID` in context; `OpID` from the OTel span/request id in context (M2.7 owns the full
taxonomy — landed: `034b` §3.2 completes it as `025` §4b). No token/secret material ever enters
a row.

**`acr` vocabulary (unified by `034b` §3.5):** the RP-visible `acr` this OP publishes is exactly
the pair **`urn:asmita:aal1` / `urn:asmita:aal2`** (AAL-derived, set on `authn.sessions.acr`) —
the earlier flows-local `urn:asmita:acr:pwd` / `urn:asmita:acr:mfa` spelling is superseded
(`032d` R6 discharged; grep scope pinned in `034b` §3.5 R8-1: zero in `*.go` +
`modules/authn/README.md`, `docs/designs/**` + `docs/research/**` are dated records). The
`authn.login.succeeded` audit/outbox payload `{client_id, amr, aal, acr}` carries this same
`acr` value.

### 7.12 Conformance recipe (concrete; critic finding 13)
- Compose/profile `conf/oidc-conformance.yml`: pinned `registry.gitlab.com/openid/conformance-suite`
  `IMAGE_TAG` (recorded in the file), TLS, `extra_hosts: ["localhost.emobix.co.uk:127.0.0.1"]`.
- `make oidc-conformance` starts Asmita with `AUTHN_INSECURE=1`, `AUTHN_LOGIN_STUB=1`, seeds the
  conformance tenant/clients, then drives the suite via its REST API (`/api/plan`, `/api/runner`) for
  the **Config OP** plan (discovery) and **Basic OP** plan; tolerates browser-module skips per suite
  notes;   writes a JSON/HTML result and **fails on `FAILED`** (warnings reviewed). Formal certification
  remains M6.1.

### 7.13 Extensibility & non-binding guarantees (user requirement, 2026-10-14)

The user's requirement: *"we should not be bound with algorithm changes, flow modification, session
management — everything should be flexible and extensible."* This section makes that a **testable
property**, not a promise. Every claim is grounded in the pinned `v3.51.14` seams.

**Per-axis freedom-vs-binding matrix** (who controls each axis, and the seam):

| Axis | Who controls | Library seam | Bound? |
| --- | --- | --- | --- |
| Signing algorithm | **us** | `SigningKey.SignatureAlgorithm()` + `SignatureAlgorithms(ctx)` + `KeySet(ctx)` | free |
| Opaque-token crypto | **us** | `op.Crypto` interface via `op.WithCrypto` (`CompositeCrypto` rotates decrypters) | free |
| Token format (opaque↔JWT) | **us** | `AccessTokenType` per client | free |
| **JOSE algorithm registry** (which JWS/JWE alg per tenant) | **us** | our `internal/jose` registry over `go-jose` + `tenant_token_policy` (§7.14) | free (add an alg = register a handler) |
| **id_token/userinfo encryption (JWE)** | **us (phased)** | our nested-JWT composer; the library **signs only** | free but **deferred** to M2.x (§7.14) |
| Client-auth method | **us** | `AuthMethodPost`/`AuthMethodPrivateKeyJWT` + `AuthorizeClientIDSecret` | free |
| Login/interaction & MFA/OTP/consent | **us** | login excluded by design; §7.6a | free (M2.3–2.5) |
| Claims / userinfo | **us** | `GetPrivateClaimsFromScopes`, `SetUserinfoFromToken`, `CanGetPrivateClaimsFromRequest` | free |
| Session management | **us** | library only *delegates*: `TerminateSession`/`CanTerminateSessionFromRequest`/`EndSessionRequest` | free (M2.2) |
| Grant set (client-credentials / token-exchange / device) | **us (toggle)** | enabled iff our storage implements the optional interface | free |
| Endpoint paths | **us** | `op.WithCustom*Endpoint`, `op.Endpoints` | free |
| HTTP middleware on OP handlers | **us** | `op.WithHttpInterceptors` | free |
| Issuer | **us** | `IssuerFromRequest` (per-request function) | free |
| Standard grant state machine (code/refresh/PKCE wire) | library | certified protocol | bound — **by intent** (conformance) |
| A **new** custom grant (CIBA/PAR/RAR/DPoP/JARM) | neither | no library extension point | bounded — mounted as **our own endpoints beside the OP** (ZITADEL precedent) |
| **Replacing the engine with our own OIDC OP** (user directive 2026-10-14) | **us** | import firewall isolates all coupling to `internal/{provider,opstorage,keystore}`; state, JOSE, sessions, interaction are ours | free — **bounded rewrite** of those 3 packages behind the same handler/`contract` boundary |

**The structural guarantee — import firewall (§2).** The real "not bound" mechanism is confinement.
Two dependencies are firewalled, with **separate allow-lists** (our JOSE substrate legitimately uses
`go-jose` without the OP library):

| Dependency | May be imported **only** by (`modules/authn`) |
| --- | --- |
| `github.com/zitadel/oidc/*` | `internal/provider`, `internal/opstorage`, `internal/keystore` |
| `github.com/go-jose/*` | the three above **+** `internal/jose` (substrate), `internal/token` (composer) |

Flow, session, claims, audit, resolver, mount, login-stub, `httperr`, `authn` root and `cmd` code
**cannot** reference either. Swapping engines is a bounded rewrite of two-or-three packages, never a
module-wide refactor — and `cmd` is included in the ban (it only calls the engine-free
`authn.OPRoutes`/`authn.Seed` wrappers).

Enforced in `scripts/check-boundaries.sh` by a dedicated block. The **main loop cannot do this** (it
only inspects Asmita-prefixed import paths, and the engine path is external), so the firewall inspects
**the authn module's own packages' direct imports** via a template that emits one `pkg import` edge per
line:

```
# --- modules/authn import firewall (design 016 §7.13) ---
if [ -d modules/authn ]; then
    is_allowed() { # $1=pkg  $2="patterns"; glob patterns, unquoted on purpose
        for a in $2; do
            case "$1" in $a) return 0 ;; esac
        done
        return 1
    }
    edges=$(cd modules/authn &&
        go list -f '{{$p := .ImportPath}}{{range .Imports}}{{printf "%s %s\n" $p .}}{{end}}' ./... 2>/dev/null || true)
    OLDIFS=$IFS; IFS='
'
    for edge in $edges; do
        pkg=${edge%% *}; imp=${edge##* }
        case "$imp" in
        github.com/zitadel/oidc/*)
            is_allowed "$pkg" '*/internal/provider */internal/opstorage */internal/keystore' ||
                note "$pkg imports the OIDC engine $imp (import firewall, design 016 §7.13)" ;;
        github.com/go-jose/*)
            is_allowed "$pkg" '*/internal/provider */internal/opstorage */internal/keystore */internal/jose */internal/token' ||
                note "$pkg imports JOSE $imp (import firewall, design 016 §7.13)" ;;
        esac
    done
    IFS=$OLDIFS
fi
```

This is a **sketch**; the exact code lands in `scripts/check-boundaries.sh` in the same change (§1.1) and
is proven by test **§8 #17** (a negative fixture in `internal/flow` trips it; the real tree passes).
`is_allowed` uses the calling shell's `case` (no sub-shell), so `note`'s `violations` counter is
incremented in the main shell — unlike a `| while` pipe, which would run in a subshell and lose the count.

**Behaviour toggles are config-driven, defaulting to the secure minimum.** Grants, client-auth
methods, JAR (`RequestObjectSupported`), back-channel logout and check-session iframe
(`Endpoints.CheckSessionIframe`) are assembled from config in `internal/provider` — never hard-coded
into flow code. Per-tenant algorithm/format policy lives in `authn.tenant_token_policy` (§7.14).

**Self-implementation escape hatch (user requirement, 2026-10-14).** The user requires that if Asmita
later *must* replace `zitadel/oidc` with our **own** OIDC OP, that stays a bounded change — not a
rewrite of the authn module. The design preserves this deliberately:

1. **Confinement** — the import firewall (§7.13) means only `internal/{provider,opstorage,keystore}`
   touch the engine; every other `authn` package (flow/logic/contract/mount/errors) is engine-agnostic.
2. **We own the state** — all protocol state (`auth_requests`, `auth_codes`, `access_tokens`,
   `refresh_tokens`, `signing_keys`, `tenant_token_policy`) is our `authn` schema; the library owns no
   persistent store. A replacement reads/writes the same tables.
3. **We own the crypto** — the JOSE substrate (§7.14) signs/verifies/encrypts independently of the
   library; a self-built OP reuses `internal/jose` + `internal/token` unchanged.
4. **We own session, interaction and claims** — §7.6a and §7.10; the library only *delegates*.

Therefore self-implementing the OP = reimplementing the standard wire endpoints inside those 3
firewalled packages, behind the **same `http.Handler` / `contract` boundary**, keeping all state and the
JOSE substrate. Correctness of any such replacement is gated by the **OIDF conformance suite**
(§7.9/§8), which is protocol-versioned and library-independent. **No M2.1 work is added** by this — it
is a preserved option, proven by test §8 #17 (firewall) + the fact that the engine never appears outside
the 3 packages.

**Fallback trigger (user decision, 2026-10-14).** If at any point the engine (`zitadel/oidc`) prevents
Asmita from staying **perfectly structured, extensible and configurable** — e.g. a required behavior
forces library code outside the 3 firewalled packages, or a supported extension cannot be expressed as
our endpoints/composer/PEP — the agent must **surface a recommendation to self-implement the OIDC engine
at that time** (not silently work around it). The escape hatch above is what makes that recommendation
feasible as a bounded change; the decision itself remains the user's.

**Honest boundary (what we are bound to).** (1) The library owns the *standard* grant wire semantics —
we configure and feed it, we do not re-implement it; that is the price of "never fork the certified
protocol." (2) `op.NewProvider(config *op.Config, …)` takes the library's `*Config` struct (plus
`With…` options) as the toggle surface; we do not inject a custom `Configuration` impl (the struct's
fields cover grants/auth-methods/JAR/back-channel/scopes/claims/locales). (3) New protocol extensions
are **our endpoints**, not library plugins. (4) **The library cannot encrypt an `id_token`/`userinfo`
as JWE** — `CreateIDToken` signs only and the `Crypto` seam is for opaque token/code material
(§7.14); JWE output is therefore *our* composer (nested JWT) when we ship it, not a library call.

### 7.14 Token & crypto substrate — JOSE (JWS / JWE / JWT / opaque), per-tenant configurable

**User requirement (2026-10-14):** *"JWE/JWS/JWT every type and handling must be selectable/pluggable
per tenant/client."* Asmita is a multi-tenant SaaS where each tenant may carry a different compliance
profile, so the **algorithm/format policy is data, not code**.

**Design.** A thin, engine-independent substrate at `internal/jose` exposes a **handler registry**;
`internal/token` composes tokens from it. Neither imports `zitadel/oidc` (only `go-jose`, §7.13).

```go
// internal/jose/jose.go — engine-free
type Signer   interface { Alg() string; Sign(payload []byte) ([]byte, error) }
type Verifier interface { Alg() string; Verify(payload, sig []byte) error }
type Encrypter interface { Alg() string; Enc() string; Encrypt(plain []byte) ([]byte, error) }
type Decrypter interface { Alg() string; Enc() string; Decrypt(cipher []byte) ([]byte, error) }

// Registry is process-global and populated at boot; adding an algorithm = one registration.
type Registry struct{ /* maps */ }
func (r *Registry) RegisterJWS(s Signer, v Verifier)
func (r *Registry) RegisterJWE(e Encrypter, d Decrypter)
func (r *Registry) Signer(alg string) (Signer, bool)
func (r *Registry) Encrypter(alg, enc string) (Encrypter, bool)
```

**M2.1 scope trim (user decision 2026-10-14).** The registry above is the *target* substrate, not
what M2.1 ships. In M2.1 the library performs id_token signing itself via `op.SigningKey` (§7.7), so
the `Signer`/`Verifier`/`Encrypter`/`Decrypter` composition surface has **no caller yet**. M2.1 ships
only the pieces the token-policy path actually uses — the algorithm **allow-list** (`EdDSA`/`RS*`/`ES*`/`PS*`,
no `HS*`) and the **fail-closed** JWE rejection — and does **not** ship the unused signer/verifier/
encrypter/decrypter registry. The composer + JWE handlers land in a later M2.x task (below), at which
point the registry is introduced with its callers and tests in the same change. No dead code in M2.1.

**Phasing (per user decision 2026-10-14 — seam now, JWE later):**

| Capability | M2.1 ships | Phased (M2.x) |
| --- | --- | --- |
| **JWS** signed `id_token`/JWT access/`userinfo` | ✅ registered handlers `EdDSA`, `RS256/384/512`, `ES256/384/512`, `PS256/384/512` (backed by `go-jose`) | — |
| **Opaque** access/refresh | ✅ (library `Crypto`/`op.NewAES256GCMCrypto`) | — |
| **JWE** nested-JWT `id_token`/`userinfo` | seam + policy fields present; **no handler shipped** | ✅ `RSA-OAEP`/`A256GCMKW` + `A128GCM`/`A256GCM` via `internal/token` composer (sign-then-encrypt) |
| **JARM** (encrypted/signed auth response) | not shipped | ✅ mounted as our endpoints (§7.10 "custom protocol extensions") |

**Per-tenant policy** (`authn.tenant_token_policy`, Appendix A): `jws_algs text[]`, `jwe_algs text[]`,
`jwe_encs text[]`, `id_token_format text` (`jws`|`jwe`), `access_token_format text`
(`opaque`|`jwt`), plus a `compliance_profile text` reference (the global model, new design doc §13 Q12).
*(**Amended 2026-10-17 by `023` §8.1 #6:** `authn.token.access_token_format` is now a **set**
⊆ `{opaque,jwt}` (default `{opaque}`) rather than this scalar enum; a client `access_token_type` must be
a **member** of the tenant's effective set, and JWT additionally requires a confidential client and obeys
a hard ≤5 m cap. `016`'s column is a projection of the `017` registry value; the scalar shape above is
superseded. M2.2/`023d` owns the change.)*
**Per-client metadata** (Appendix A `authn.clients`): `id_token_signed_alg`, `id_token_format`,
`id_token_encrypted_alg`, `id_token_encryption_enc`, `userinfo_signed_alg`, `userinfo_encrypted_alg`,
`userinfo_encryption_enc`, `access_token_type`. **Enforcement is fail-closed at the storage boundary:**
our `CreateAuthRequest`/client-load path rejects a client whose declared algs are **not a subset** of the
tenant's policy; our `SigningKey(ctx)` picks the key matching the effective alg (client carried in
context — the library's `Client` has **no** alg accessors, so *we* map client→alg before signing, §7.7).

**Honest library gap (why the composer is ours).** `zitadel/oidc` `v3.51.14` advertises
`id_token_encryption_alg_values_supported` etc. as **`omitempty` discovery fields it never sets or
consumes** (`oidc/discovery.go`; `CreateIDToken` only signs — verified). So M2.1's discovery advertises
**JWS only** (encryption fields absent ⇒ no lie). When we ship JWE (M2.x) we must (a) implement the
nested-JWT composer ourselves and (b) emit those discovery fields from our `Configuration`, since the
library will not.

**Out of scope here (Q12):** whether `tenant_token_policy` + `compliance_profile` land as
`00-global/017` (recommended, feeds M1.3/M3/M5.1/M6) or are folded into D007 only.




---

## 8. Test plan (enumerated — every assertion)

**Unit (stdlib `testing`, no DB):**
1. `issuer`: path mode parses `/t/{tenant}/...` → slug+issuer; subdomain mode parses `{tenant}.host`;
   malformed slug rejected before DB; issuer string matches OIDC Core URL rules (no query/fragment).
2. `opstorage` mappers: row→`op.Client`, row→`op.AuthRequest`, row→`op.SigningKey`, row→`op.Key`;
   public client ⇒ no secret; argon2id verify true/false; `StorageNotFoundError` on missing client/key.
3. `keystore` state machine: active→retiring→next→active; retiring dropped after `retire_after`;
   forced ⇒ retired immediately; `KeySet` excludes `retired`; allow-list rejects HS\*; `kid` unique.
4. Token format: `'opaque'` client ⇒ opaque id; `'jwt'` client ⇒ verifiable RS256 JWT with iss/aud/exp/sub.
5. `config`: 32-byte key validation (reject 31/33), issuer-mode enum, durations parse.

**Integration (`-tags=integration`, Postgres):**
6. `000001_authn_op` up → down → up replay clean on a fresh DB (roles created idempotently); `authn`
   tables exist with RLS ENABLE+FORCE; PK `(tenant_id,kid)` present.
7. **RLS isolation**: tenant A request-path tx cannot read tenant B's client/auth_request/token (zero
   rows); `system_batch` sees all; `tenant_lookup` sees all `directory.tenants` but no `authn` rows.
8. **End-to-end OIDC code+PKCE round-trip** (the *Done when*): discovery fetches; `/authorize` with
   `code_challenge` → stub login → code → `/token` returns access/id/refresh; `id_token` has correct
   iss/aud/exp/sub/nonce; `/userinfo` with the opaque token returns `sub`; `/introspect` `active=true`
   within audience and `active=false` after `/revoke`.
9. **PKCE downgrade rejected**: `code_challenge_method=plain`/missing refused; code replay rejected.
10. **Refresh rotation**: refresh grant returns a new refresh token and invalidates the old; reuse fails.
11. **Cross-tenant token**: a token issued for tenant A presented to tenant B's introspection/userinfo
    ⇒ `active=false`/error.
12. **No HS\***: an HS\* client is rejected at registration/verify; default `id_token` alg ∈ allow-list.
13. **Opaque-token integrity (GHSA regression)**: tampering with the opaque token ⇒ introspection/userinfo fail.
14. **AuthN audit in-tx**: each §7.11 trigger writes exactly one `audit.audit_log` row with the expected
    Action/Actor/Entity, tenant_id/region, non-empty corr_id/op_id, and **no token material** in payload.
15. **Library spike (critic finding 7)**: assert the routes served by the `*Provider` returned from
    `op.NewProvider` (which is itself an `http.Handler`) match §7.5 against the pinned `v3.51.14`; if
    they differ, the mount/strip logic is corrected (guards the assumption). Confirms
    `/authorize/callback` is the login-UI return path.
16. **Conformance smoke** (target-gated): Config OP green; Basic OP with no `FAILED` (browser modules
    tolerated); result recorded in §14.
17. **Import firewall (§7.13)**: `scripts/check-boundaries.sh` fails if any `modules/authn` package
    outside the two allow-lists imports `github.com/zitadel/oidc/*` (allowed: `internal/{provider,
    opstorage,keystore}`) or `github.com/go-jose/*` (allowed: those three + `internal/jose`,
    `internal/token`). A **negative fixture** — a stray `go-jose` import in `internal/flow`, added then
    removed within the test — must trip the rule (assert the script exits non-zero); the real tree must
    pass. Asserted in `make check`.
18. **JOSE registry extensibility (§7.14)**: registering a new `Signer`/`Verifier` for an unused alg
    makes `id_token_signed_alg` selectable for a client **with no change** outside `internal/jose`;
    `tenant_token_policy` rejects a client alg not in the tenant's `jws_algs` (fail closed).
19. **JWE phased honestly**: a client declaring `id_token_format='jwe'` in M2.1 ⇒ **clean error**
    (`unsupported format`), never a silent fallback to JWS; discovery omits
    `id_token_encryption_alg_values_supported` (asserted by decoding `/.well-known/openid-configuration`).
20. **Per-tenant policy isolation**: tenant A's `jws_algs={EdDSA}` + client B asking `RS256` ⇒ rejected at
    load; tenant C with `RS256` allowed succeeds; a policy row for A is never visible under B's RLS.

---

## 9. Verify commands

- `make check` (fmt, vet, golangci, boundary test, unit tests) — all modules green.
- Migration replay: `make migrate schema=authn …` requires **directory first** (roles/`tenant_lookup`
  from `000009`); the `authn` migration also creates `tenant_app`/`system_batch` defensively.
- `make test-integration` (migrate **directory → audit → authn**, provision logins, run integration).
- `asmita seed-oidc-conformance …` then a manual curl discovery→authorize→token round-trip.
- `make oidc-conformance` (§7.12) — record result in §14.
- Record results + exit status in §14 before the task closes.

---

## 10. Consequences & rollback

- **Becomes harder:** changing the issuer after clients register; changing token format per client.
  Both are config/per-client, contained.
- **Watch:** `zitadel/oidc` advisory cadence (floor `≥ v3.47`, M6.4); auth-request/token growth (TTL
  purge before scale); conformance-suite version drift (pin `IMAGE_TAG`); the third pool
  (`tenant_lookup`) — if per-request resolution proves hot, add `authn.tenant_index` (§7.3).
- **Rollback:** the `authn` module is additive and mounts only when `AUTHN_ISSUER_BASE` is set; unset
  it + `migrate -schema authn down` + drop `directory.tenants.slug`/`tenant_lookup` (000009 down) to
  revert with no impact on M1.
- **DoD / proof:** `make check` + `make test-integration` green **and** §8 #8 + #11/#12 passing;
  conformance result recorded. *(To be filled with actual output at verification.)*

---

## 11. Self-grill (answers 1–17, dependency-first, honest)

**§0 extensiveness / §0b seams.** Why-preamble present. Complete DDL now in **Appendix A** (all
columns, CHECKs, FKs, named indexes, grants, policies, roles) — no longer a sketch. Seam table §7.10.
**Self-grill §17 note:** the earlier v1 claim "G1 fixed" was inaccurate (critic finding 10); v2 makes
it true via Appendix A.

**§1 restate (≤5 lines).** *Goal:* make Asmita an OIDC OP on `zitadel/oidc`, multi-tenant isolation via
per-tenant issuer+keys, code+PKCE, opaque tokens+introspection. *Non-goal:* login UI, MFA, passkeys,
sessions UI, SAML, DCR, engine-wrapper SPI (Q11). *Interface:* `authn.OPRoutes(...)` mounted by `cmd`;
`op.Storage` over schema `authn`; `directory/contract.TenantResolver`. *Touches:* new module + schema
`authn`, directory migration `000009`, a third `tenant_lookup` pool, `cmd`/`go.work`/`Makefile`.
*Extends through:* `TenantResolver`, `UserClaims`, login seam, algorithm set (defaults §7.10; engine
seam pending Q11).

**§2 alternatives.** (a) hand-rolled OP on `fosite`/`jwx` — **rejected** (code, no conformance harness;
D007 chose `zitadel/oidc`). (b) single-issuer+claim — **rejected** (shared-key forgery). (c) external
OP (Keycloak) — **rejected** (defeats "build the IAM"). Cost of the chosen library: advisory
continuity + a direct `go-jose` dep, bounded by the adapter seam + `≥ v3.47` floor.

**§3 10x.** Breaks first at: (i) `auth_requests`/`access_tokens`/`refresh_tokens` growth — add a TTL
purge job before scale; (ii) per-tenant key cold-start — keys pre-created at provisioning, not lazy;
(iii) per-request introspection — cache (M2.2/M6.3); (iv) per-request `TenantResolver` — mirror
`authn.tenant_index` (noted §7.3).

**§4 contract/versioning.** No existing subject/envelope/openapi change. New `authn.v1.*` reserved.
Whether M2.1 emits any authn event is **Q7** — recommend **reserve-only** (state, not yet a domain
event); emit at M2.7.

**§5 immutability.** `audit.audit_log` stays append-only; M2.1 writes in-tx rows. Mutable OP state
(`auth_requests.done`, `auth_codes.used`, `*.revoked`, `signing_keys.state`) is state, not audit; key
transitions also audited.

**§6 tenant_id + region.** Yes on every `authn.*` table (text convention), even single-region today.

**§7 PEP/PDP.** No authz `Check` yet (M3). M2.1 access decisions: unauthenticated `/authorize` expected;
`/token` requires client auth; `/userinfo`/`/introspect`/`/revoke` require bearer/client credential;
**unknown tenant unresolvable ⇒ 404, never a default** (deny-closed). M3 adds the PEP.

**§8 secrets/PII.** Env-only: `AUTHN_TOKEN_CRYPTO_KEY`, `AUTHN_SIGNING_KEY_MASTER`, hashed client
secrets. PII: `sub` pseudonymous; `userinfo` may return email/name (classified, scope-gated, never
logged). Token material never logged/emitted.

**§9 other service's DB.** No. The cross-module needs are: tenant slug→id (via `TenantResolver`) and
directory-side seed (via a directory `Provisioner`) — both contract-mediated. Surfaced by the grill/critic.

**§10 write + outbox one tx.** Only if an `authn.v1.*` event is emitted; Q7 recommends reserve-only ⇒
state-only + audit-only (`RecordAudit`) in one tx. If emit-now is chosen, event + outbox + audit share
the tx.

**§11 layout.** New `modules/authn/go.mod`; added to `go.work`; only `cmd` wires modules.

**§12 SPI seam.** Per §7.10; engine seam is **Q11**.

**§13 dependencies.** `zitadel/oidc ≥ v3.47` (inventoried; pinned `v3.51.14`) + **direct `go-jose/v4`**
(for the storage signatures and the `internal/jose` substrate) — both to §5, pinned in `go.mod`/`go.sum`
(no vendoring, per user 2026-10-14). stdlib insufficient for the OIDC/JOSE protocol surface.

**§14 LOC.** Adapter methods (+ optional interfaces absent), resolver, keystore, provider/mount, one
migration, stub login, directory `000009` + contract. Additive; no deletions; no speculative DCR.

**§15 demo/verify/rollback.** §8 #8 is the demo; §9 commands; §10 rollback.

**§16 MILESTONES.** M2.1 (*Done when*: login round-trip + secure token defaults). No task ⇒ none.

**§17 extensiveness.** All v1 gaps G1–G5 addressed; Appendix A makes G1 real; critic findings 1–15
addressed (§12). Remaining improvised choices are only the user decisions **Q9/Q10/Q11/Q12** and the
three 2026-10-14 forks (dependency policy, JOSE phasing, config-model location; §13).

**Self-grill verdict: APPROVED** (post-revision). Independent critic: **see §12**.

## 12. Independent critic verdict (generator ≠ evaluator)

**Round 1 (v1 doc): `REWORK`** — six structural, quote-backed findings. All addressed in v2:

| # | Finding (v1) | Resolution in v2 |
| --- | --- | --- |
| 1 | `tenant_id uuid` vs store `text` ⇒ RLS predicate fails | **all `tenant_id text NOT NULL CHECK (<> '')`** (§7.2, Appendix A) |
| 2 | `authn` seed writes `directory.*` | split: directory `Provisioner` contract via `cmd` (§7.8) |
| 3 | resolver on `system_batch` (BYPASSRLS) request path | new `tenant_lookup` NOBYPASSRLS role + `NewLookupPool` (§7.3; Q9) |
| 4 | `ResolveBySlug` but no `slug` column | `directory` migration `000009` adds `slug` + canonicalization (§7.3; Q10) |
| 5 | signing key has no owner / `kid` collision | keys created by `system_batch` at seed/provision; PK `(tenant_id,kid)`, unique `kid` (§7.7) |
| 6 | D007-mandated engine seam silently sealed | reopened as **Q11** (§7.10, §13) |
| 7 | mount mechanism unspecified / §7.5 vs §7.9b | chi wildcard mount + StripPrefix + spike test #15 (§7.5) |
| 8 | same-change docs incomplete (`go.work`/`Makefile`/`go-jose`) | §1.1 + §2 fixed |
| 9 | `UserClaims` owner/signature undefined | consumer-defined in `authn/contract`, exact sig (§7.4b) |
| 10 | DDL not complete despite "G1 fixed" | **Appendix A** complete DDL; §11 corrected |
| 11 | audit `Entry` fields unspecified | §7.11 table (action/actor/entity/event_id/corr/op) |
| 12 | migration ordering/roles | roles created idempotently in `000001`; directory-first note (§9) |
| 13 | conformance recipe absent | concrete recipe §7.12 |
| 14 | version pin stated inconsistently | pinned `v3.51.14` for signatures + floor `≥ v3.47` (§0.2) |
| 15 | speculative `UserClaims` cross-module surface | stub kept in `authn`; directory impl deferred M2.5 (§7.4b) |

**Round 2 (v2 doc): `REWORK`** — F1/F2/F5/F6 confirmed resolved, F3/F4 partial, plus new findings.
All addressed in v3:

| # | Round-2 finding | Resolution in v3 |
| --- | --- | --- |
| 1 | **BLOCKER** single-column cross-tenant FK `auth_codes → auth_requests` (M1.6/ADR-002) | `UNIQUE (tenant_id, id)` on `auth_requests` + composite FK `(tenant_id, auth_request_id)` (Appendix A); isolation test §8 |
| 2 | `tenant_lookup` not wireable: no membership grant, `newRolePool` rejects the role, no DSN | `GRANT tenant_lookup TO tenant_login` in `000009`; `newRolePool` switch + `NewLookupPool`; `LOOKUP_DATABASE_URL`; §1.1 (§7.3 concrete-wiring bullet) |
| 3 | slug backfill emits validator-rejected/duplicate slugs | canonical backfill (squeeze/trim/cap) + dedupe in `000009`; §7.3 |
| 4 | client `id_token_signed_alg` RS256 vs default EdDSA key | default `EdDSA` (Appendix A) + client↔key reconciliation rule (§7.7) |
| 5 | §7.2 grant contradicts DDL; wrong `signing_keys` comment | removed `tenant_lookup` grant; corrected comment (§7.2) |
| 6 | `Provisioner`/`TenantResolver` ownership + signatures unstated | `directory` owns both; exact signatures + pool per impl (§7.3, §7.8) |
| 7 | CLI subcommands / `main.go` dispatch not listed | §1.1 + §7.9 |
| 8 | "manual registration" path undefined | D4 + §7.8 (seed/CLI in M2.1) |
| 9 | scope boundary with M2.2/M2.7 | noted §1.1 (implemented here / extended there) |

**Round 3 (v3 doc, bounded confirmation): `APPROVED WITH CHANGES`** — the round-2 BLOCKER
(tenant-inclusive FK) and the lookup-wiring defect confirmed **correct** against the repo; no
structural defect remains. Remaining low-severity items now applied: §7.2↔Appendix A `system_batch`
grant reconciled; §5 "RS\* only" → asymmetric (EdDSA/RS/ES); `000009` down revokes membership +
schema USAGE; `refresh_tokens.parent_id`/`client_id` FK posture documented (§7.4); naming/cosmetic
nits fixed.

**Round 4 (v5 delta): `APPROVED WITH CHANGES`** — 2nd attempt (a subagent model-config error aborted
the 1st). Findings F1–F4 / N1–N7, all applied in v6:

| # | v5 finding | Resolution in v6 |
| --- | --- | --- |
| F1 **BLOCKER** | firewall sketch uses undefined `$pkg_rel`; quoted globs break `case`; main loop can't see external imports | rewrote §7.13 with a dedicated authn block (`go list -f` edge template + `is_allowed` helper, unquoted patterns, no subshell) |
| F2 HIGH | `amr`/`acr`/`auth_time` claimed to propagate but not persisted | added columns to `auth_requests` (Appendix A) + explicit setter/reader mapping (§7.6a) |
| F3 MED | callback path wrong (`/callback` vs real `/authorize/callback`) | corrected §7.5/§7.6a; traced to `op/op.go:162-169` |
| F4 MED | allow-list incomplete (httperr/jose/cmd) + `cmd` unenforced | two allow-lists + explicit ban list (incl. `cmd`) in §7.13/§2 |
| N1 | `NewProvider` 3rd arg is a factory, not `IssuerFromRequest` | corrected §7.5 (factory sig + `op/config.go:58`) |
| N2 | `AuthorizeValidator` unreachable via `NewProvider` | §7.6a: pre-store validation moves into our `CreateAuthRequest` |
| N3 | `RegisterServer` wording (provider is already an `http.Handler`) | corrected §7.5 (`op/op.go:294`) |
| N4 | `SessionEnder` row mislabeled as the default | relabeled: seam vs default; **deferred → M2.2** (§7.10) |
| N5 | override-proof column read as proved-today | added N5 note splitting "proved in M2.1" vs "deferred" |
| N6 | firewall scope/justification + test coverage | §2/§7.13 rationale + test §8 #17 (negative fixture) |
| N7 | research evidence anchors | §7.13/§7.14 cite `v3.51.14` file:line; §13 row anchors research doc |


## 13. Counter-questions & corrections

*Open questions for the user (each with a recommended answer). Recorded answers become rows below.*

| # | Open question | Recommended | Why |
| --- | --- | --- | --- |
| Q1 | **Issuer model** (§3 D1): path vs subdomain vs single-issuer | **path now, subdomain as a config mode** | correct isolation, lowest friction; single-issuer rejected |
| Q2 | Access-token default (§3 D3) | **opaque + introspection, JWT opt-in** | D007 default; revocation; no claim leakage |
| Q3 | Default signing algorithm (§7.7) | **EdDSA (Ed25519), RS256 fallback** | modern, small; allow-list excludes HS\* |
| Q4 | Client registration in M2.1 (§3 D4) | **manual + seeded client; defer DCR** | smallest surface; DCR not in *Done when* |
| Q5 | Ship a **stub login route** in M2.1 (§7.6) | **yes, env-guarded, replaced by M2.5** | unblocks the *Done when* round-trip |
| Q6 | Add `directory.contract.TenantResolver` + `Provisioner` now (§7.3/§7.8) | **yes** | only boundary-legal way to resolve/seed |
| Q7 | Emit `authn.v1.*` events now vs reserve-only | **reserve-only; emit at M2.7** — landed, `034a` (M2.7) | M2.1 state isn't a domain event yet |
| Q8 | Run OIDF suite in M2.1 vs defer (§7.12) | **run Basic+Config locally; certify M6.1** | de-risks early; not the certification |
| **Q9** | **New `tenant_lookup` NOBYPASSRLS role + third pool** for slug→id (§7.3) | **yes** | preserves "never `system_batch` on request path" while allowing the cross-tenant read; only `{id,name,region,slug,status}` exposed |
| **Q10** | **Add `directory.tenants.slug`** via migration `000009` (§7.3) | **yes** | `name` is display-only/not URL-safe; issuer needs a canonical slug |
| **Q11** | **D007's "authN OIDC/SAML wrapper" SPI seam** (§7.10, §7.13) | **defer generic wrapper to M2.6 / first second engine** — the **import firewall** (§7.13) is now the concrete, enforced extensibility guarantee (engine importable only from 3 packages; swap = bounded rewrite), so rule 10's "extract at second use" holds; **seal `zitadel/oidc` behind `modules/authn`** with the firewall as the safety net | reconciles D007 vs rule 10; §7.13 gives the per-axis freedom matrix + enforced firewall instead of a speculative `libs/spi` registry. If you prefer an explicit runtime seam now, say so and a `libs/spi` OP-wrapper is added in M2.1 |
| **Q12** | **Where does the per-tenant capability/compliance model live** (§7.14, user ask 2026-10-14)? | **new global design doc `docs/designs/00-global/017-tenant-configuration-and-compliance.md`** + a config-first principle added to **D007** | Asmita is multi-tenant SaaS (each org differs) ⇒ the model is cross-cutting (feeds M1.3 attributes, M3 authz, M5.1 console, M6 compliance), not authn-local. `authn.tenant_token_policy.compliance_profile` references it; the full model (residency, retention, feature toggles, algorithm allow-lists) is defined once |
| **Q13** | **Sender-constrained / proof-of-possession tokens** (DPoP RFC 9449, mTLS-bound RFC 8705) — user ask 2026-10-14. Where do they land? (§7.15 pending) | **reserved seam now; build later** — (a) issuance = new **M2.x** task, (b) **validation = M3.3 PEP** (introspection → `cnf` → proof/cert check, deny-closed), (c) mTLS = ingress/TLS-termination (M6). The **engine (OP) has zero PoP support** (verified: no `dpop`/`cnf`/`x5t` in `pkg/op`), so PoP is one of "our endpoints/our composer/our PEP" extensions — **not** a library toggle | PoP spans OP + resource server + ingress; it is **not** required by M2.1's *Done when* ⇒ per the priority/scope check it defaults out of the M2.1 build. Extensibility is preserved by the §7.14 substrate (thumbprint/strength helpers) + §7.13 firewall + 017 capability keys |

| # | Question (who, date) | Answer | Resulting change to this doc |
| --- | --- | --- | --- |
| 1 | user (2026-10-14): *"not bound with algorithm changes, flow modification, session management — everything should be flexible and extensible"* | requirement (not yet a design answer) | added **§7.13** (per-axis freedom-vs-binding matrix + honest boundary), the **import firewall** constraint (§2) enforced by `check-boundaries.sh`, the extended **§7.10** seam table, and test **§8 #17** |
| 2 | user (2026-10-14): *"in auth-code/PKCE I want one OTP step — can we work with this lib?"* | requirement | added **§7.6a** (interaction is ours; OTP/MFA/consent/step-up plug into our login handler; 4 contract points; `amr`/`acr`/`auth_time` propagation) + §7.10 row |
| 3 | user (2026-10-14): dependency strategy — how are deps pinned/committed? | **`go.mod`/`go.sum` only; no `vendor/`, no project-local module cache** | recorded in **STRUCTURE §5** (dependency-location policy); §13 dependency row; no repo artifact added |
| 4 | user (2026-10-14): JWE/JWS/JWT selectability scope | **design the JOSE seam now; ship JWS+opaque in M2.1; phase JWE/JARM** | added **§7.14** (substrate registry + per-tenant `tenant_token_policy` + per-client alg metadata + honest library-gap); Appendix A; tests §8 #18–#20 |
| 5 | user (2026-10-14): where the per-tenant capability/compliance model lives | **D007 principle + new global design doc `00-global/017`** | see **Q12**; same-change list §1.1; §7.14 references `compliance_profile` |
| 6 | user (2026-10-14): **both `016` (v6) and `017` approved** | `Status` → `APPROVED` for both | this row; `017` §13; MILESTONES status note. Q1–Q12 stand as recommended |
| 7 | user (2026-10-14): *"proof of possession — how will those be extended?"* | **Q13, pending** — recommend **reserved seam now, build later** (issuance M2.x; validation M3.3 PEP; mTLS at ingress/M6); the engine (OP) has **zero** PoP support | **Q13** added above; **§7.15** to be added once Q13 is answered |
| 8 | user (2026-10-14): *"later, if OIDC needs to be self-implemented, we will implement it ourselves if required"* | **constraint (not a build item)** — keep self-implementation a **bounded** change | §7.13 **self-implementation escape hatch** + matrix row; no M2.1 work added |
| 9 | user (2026-10-14): Q13 + fallback trigger — *"go with recommended; if later we can't adhere to structure because of the zitadel lib, suggest implementing the OIDC engine ourselves then; project must stay perfectly structured/extensible/configurable"* | **Q13 accepted as recommended** (reserved seam now, build later: issuance M2.x, validation M3.3 PEP, mTLS ingress/M6). **Fallback trigger accepted**: if the engine ever blocks structural/extensibility/configurability adherence, the agent **proposes self-implementing the OP at that time** (bounded per §7.13 escape hatch) | Q13 resolved; §7.13 escape-hatch trigger note added |
| 10 | user (2026-10-14): implementation-critic blocker — `ResolveBySlug` filters `status='active'` but `tenant_lookup` grant excluded `status` | **add `status` to the grant** (keeps the active-only filter; grant stays column-limited, non-PII) | §7.3 grant → `SELECT (id, name, region, slug, status)`; migration `000009` grant updated |
| 11 | user (2026-10-14): implementation-critic major — unused JOSE `Signer`/`Verifier`/`Encrypter`/`Decrypter` registry (id_token signing is via `op.SigningKey`) | **cut to the used surface in M2.1; wire the composer + JWE later** | §7.14 M2.1 scope-trim note; no dead code |
| 12 | agent (2026-10-15): M2.1 verify — the Appendix A `000001_authn_op.down.sql` (`DROP SCHEMA authn CASCADE`) drops golang-migrate's in-schema `schema_migrations`, so `migrate -schema authn down` errors (`TRUNCATE "authn"."schema_migrations"`) and §8 #6 / §10 rollback were unsatisfiable | **user decision: drop the OP tables but KEEP the `authn` schema + cluster roles** (mirrors directory 000001) | Appendix A down-sql corrected; `modules/authn/migrations/000001_authn_op.down.sql` rewritten; **`TestAuthnMigrationUpDownUp`** added (§8 #6) |
| 13 | agent (2026-10-15): M2.1 verify — §7.5 listed engine routes `/oauth/revoke`, `/oauth/keys`, `/oidc/logout`, but the pinned `v3.51.14` serves `/revoke`, `/keys`, `/end_session` (`op/op.go:25-35`) | **user decision: correct §7.5 to the real paths** | §7.5 route list corrected; §8 #15 route-guard test asserts the real paths |
| 14 | agent (2026-10-15): M2.1 verify — `TestDirectoryMigrationUpDownUp` + `TestCatalogTenantsRootRLS` predated migration `000009` | **update both for `000009`** (replay now steps 000009→…→000005 and re-ups to version 9; the root-policy check allows the added `tenants_lookup` policy) | `cmd/asmita/internal/migrate/migrate_integration_test.go`, `modules/directory/isolation_integration_test.go` |
| 15 | implementation-critic (2026-10-15): §7.4 described `SetUserinfoFromScopes` as "→ empty", but the engine's `claims.SetUserInfo(userInfo)` assigns `t.Subject = userInfo.Subject`, so an empty userinfo blanks the id_token `sub` | **set `userinfo.Subject = subject`** in the method (implementation already did; doc corrected) | §7.4 method rows corrected; `modules/authn/internal/opstorage/userinfo.go`; §8 #8 asserts `sub` |
| 16 | implementation-critic (2026-10-15): `tenant_token_policy.access_token_format` is loaded but **not enforced**, and `token.Format.AccessTokenType` is unused (the JWT-vs-opaque switch is the per-client `clients.access_token_type` → `clientData.AccessTokenType()` the engine consumes) | **RESOLVED (2026-10-16, `G1`/D4-A)** — the tenant-level format is now an enforced bound: `token.Validate` rejects a client `access_token_type` outside the tenant's effective `authn.token.access_token_format` (fail closed, `ErrUnsupportedFormat`). `authn.tenant_token_policy` is a **projection** of `directory.tenant_config` (017 §5.6 D4-A) | 017 §5.6 D4-A + §10.2; `token_test.go` `ErrUnsupportedFormat` row; §8 #4 no longer deferred |
| 17 | implementation-critic (2026-10-15): `keystore.Generate` is SELECT-then-INSERT (TOCTOU — two concurrent seed runs can mint two active keys) and `Rotate` was non-atomic (a failure between retire and create left no active key). **Ambiguity:** §7.7 says both "one active key" and "a second active key for a different family" — so the true invariant (per tenant, or per tenant+alg?) is unclear | **Rotate made atomic** (one tx around retire→create→prune, applied — code only); ~~Generate uniqueness left as pending user decision~~ → **✅ RESOLVED 2026-12-01** (user decision A, `035` §8 Q-0): the invariant is **one active key per `(tenant, algorithm)` family**; DDL shipped in `035` §3.1 (migration `000016`, partial unique index) | `modules/authn/internal/keystore/keystore.go` (Rotate tx); §7.7 invariant **disambiguated** — see `035` §3.1 |
| — | (pending) | | |

## 14. Approval record

| Date | Who | Decision | Evidence |
| --- | --- | --- | --- |
| 2026-10-14 | opencode | v1 draft for M2.1 | research `2026-10-14-technical-oidc-op-core.md` |
| 2026-10-14 | design-critic | **REWORK** (v1) — 6 structural findings | §12 table |
| 2026-10-14 | opencode | v2 revision — all findings addressed | §12; Appendix A |
| 2026-10-14 | design-critic | **REWORK** (v2) — F1/F2/F5/F6 resolved; F3/F4 partial; BLOCKER cross-tenant FK + 8 more | §12 round-2 table |
| 2026-10-14 | opencode | v3 revision — all round-2 findings addressed (composite FK, lookup wiring, slug dedupe, alg reconciliation, contracts) | §12; Appendix A |
| 2026-10-14 | design-critic | **APPROVED WITH CHANGES** (v3, bounded confirmation) — BLOCKER + lookup wiring confirmed fixed; only low-severity doc-consistency items | §12 |
| 2026-10-14 | opencode | v4 — round-3 items applied (grant reconcile, §5 wording, down-migration, FK notes) | §12 |
| 2026-10-14 | user | v5 — extensibility requirements (2 asks): import firewall, per-axis freedom matrix, interaction/OTP ownership | §7.6a, §7.10, §7.13, §2, §8 #17, §13 |
| 2026-10-14 | design-critic | **APPROVED WITH CHANGES** (v5 delta) — firewall sketch unbuildable ($pkg_rel/quoting), `NewProvider` signature/`RegisterServer` wording, `AuthorizeValidator` unreachable, override-proof column aspirational | §12 (v5 findings F1–F4/N1–N7) |
| 2026-10-14 | opencode | v6 — all F1–F4/N1–N7 applied; pin → `v3.51.14`; **JOSE substrate** (§7.14) + per-tenant `tenant_token_policy`; SaaS config principle; dependency policy | §7.5, §7.6a, §7.10, §7.13, §7.14, §2, Appendix A, STRUCTURE §5, Q12 |
| 2026-10-14 | **user** | **APPROVED** — v6 accepted; Q1–Q12 stand as recommended; requested PoP extension track (Q13) | this record; Q13; MILESTONES status note |
| 2026-10-14 | **user** | **Q13 resolved** — PoP reserved seam now / build later; **fallback trigger accepted** (self-implement the engine if the library blocks structural/extensibility/configurability adherence) | §7.13 escape-hatch + trigger; §13 rows 8–9 |
| 2026-10-14 | implementation-critic | **REWORK** (M2.1 build) — 3 blockers (grant/query mismatch, missing §8 tests, hasher-registration order) + majors (conformance stub, dead JOSE surface) + minors | §13 rows 10–11; applied in the M2.1 change |
| 2026-10-14 | **user** | post-build amendments approved — (1) add `status` to `tenant_lookup` grant; (2) cut JOSE registry to used surface now, wire later | §7.3; §7.14 scope-trim; §13 rows 10–11 |
| 2026-10-15 | **user** | **REWORK corrections verified** — authn down fixed (drop tables, keep schema) per decision; §7.5 routes corrected to the pinned engine; migration replay + RLS tests updated for `000009`; remaining §8 tests added | §13 rows 12–14; §10 verify record |
| 2026-10-16 | opencode | `G1`/D4-A landed — `access_token_format` now enforced via `Effective`/`token.Validate`; §13 row 16 **resolved**, §8 #4 no longer deferred | 017 §5.6/§10.2; §13 row 16 |
| 2026-10-17 | opencode | **`M2.1` closed** — re-verified at HEAD `98049e9` (`make check` + `make test-integration` both exit 0); MILESTONES `M2.1` → `[x]`; GH issue **#78** closed with the verify evidence | this row; MILESTONES `M2.1`; GH #78 |
| 2026-10-17 | **user** | **§7.4 amended by `023` §8.1 #1** — refresh token now stored as `sha256(value)` (row id = hash), not the raw value; M2.2 owns the change | §7.4 inline amendment; `023` §8.1/§5.4; `023b` §0/§7.2 |
| 2026-10-17 | **user** | **§7.7 amended by `023` §8.1 #6** — `authn.token.access_token_format` becomes a **set** ⊆ `{opaque,jwt}` (default `{opaque}`), not the scalar enum of §7.7/Appendix A; a client `access_token_type` must be a **member** of the tenant set (JWT additionally confidential-only + ≤5 m cap). M2.2/`023d` owns the change; the `016` column is a projection of the `017` registry value | §7.7 inline amendment; `023` §8.1/§5.3; `023d` §7.2; `017` §5.6 |

### Verify record (M2.1)

- `make check` → **exit 0** (fmt, vet, golangci-lint, boundary test, unit tests, all modules).
- `make test-integration` → **exit 0** (migrate directory→audit→authn, provision logins, `-tags=integration -p 1 ./...`, all modules).
- §8 coverage: #1–#3, #5 unit (issuer/opstorage/config/keystore); #2 also the wrong-secret
  (argon2id verify-false) path + `authn.client.auth_failed` audit in `TestOIDCLoginRoundTrip`;
  #6 `TestAuthnMigrationUpDownUp` + `TestDirectoryMigrationUpDownUp`; #7 `TestAuthnRLSIsolation`;
  #8 `TestOIDCLoginRoundTrip`; #9 `TestOIDCPKCERequiredForPublicClient` + `TestOIDCAuthCodeReplayRejected`;
  #10 (rotation in round-trip); #11 `TestOIDCCrossTenantTokenRejected`;
  #12 (HS\* rejected in `token`/`jose` unit); #13 `TestOIDCTamperedAccessTokenRejected`;
  #14 strengthened round-trip assertion (Action/Actor/Entity/tenant/region/corr_id/op_id + no-token-material);
  #15 `TestOIDCDiscoveryRoutes`; #17 `firewall_test.go`; #19/#20 `token_test.go`
  (+ #20 tenant-`{EdDSA}`-rejects-`RS256` row). **#4 resolved (2026-10-16):** `access_token_format`
  is now an enforced tenant bound via `Effective`/`token.Validate` (017 §5.6 D4-A; §13 row 16).
  **Deferred with a recorded rationale:** **#18** (§7.14 scope-trim, user amendment).
- #16 conformance smoke: `make oidc-conformance` local discovery+JWKS smoke; full OIDF REST driving
  gated on `CONFORMANCE_API_TOKEN` (recorded at certify time).

---

## Appendix A — migration DDL (complete, idempotent)

### `modules/authn/migrations/000001_authn_op.up.sql`
```sql
-- D016 M2.1: OIDC OP core state (schema: authn). Idempotent by STRUCTURE rule 8.
CREATE SCHEMA IF NOT EXISTS authn;

-- Roles: created defensively so this migration replays standalone (mirror 000001 dir).
DO $$ BEGIN
  IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname='tenant_app')  THEN CREATE ROLE tenant_app  NOLOGIN NOBYPASSRLS; END IF;
  IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname='system_batch') THEN CREATE ROLE system_batch NOLOGIN BYPASSRLS;  END IF;
END $$;

CREATE TABLE IF NOT EXISTS authn.clients (
  tenant_id           text NOT NULL CHECK (tenant_id <> ''),
  region              text NOT NULL,
  client_id           text NOT NULL,
  secret_hash         text,
  app_type            text NOT NULL CHECK (app_type IN ('web','native','spa')),
  redirect_uris       text[] NOT NULL DEFAULT '{}',
  post_logout_uris    text[] NOT NULL DEFAULT '{}',
  grant_types         text[] NOT NULL DEFAULT '{authorization_code,refresh_token}',
  response_types      text[] NOT NULL DEFAULT '{code}',
  scopes              text[] NOT NULL DEFAULT '{openid,profile,email,offline_access}',
  access_token_type   text NOT NULL DEFAULT 'opaque' CHECK (access_token_type IN ('opaque','jwt')),
  id_token_signed_alg text NOT NULL DEFAULT 'EdDSA',
  -- JOSE metadata (§7.14): declared per client; validated ⊆ authn.tenant_token_policy (fail closed).
  id_token_format        text NOT NULL DEFAULT 'jws' CHECK (id_token_format IN ('jws','jwe')),
  id_token_encrypted_alg text,
  id_token_encryption_enc text,
  userinfo_signed_alg    text,
  userinfo_encrypted_alg text,
  userinfo_encryption_enc text,
  created_at          timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (tenant_id, client_id),
  CONSTRAINT clients_public_no_secret CHECK (app_type NOT IN ('web') OR secret_hash IS NOT NULL),
  CONSTRAINT clients_spa_no_secret    CHECK (app_type NOT IN ('spa','native') OR secret_hash IS NULL)
);

CREATE TABLE IF NOT EXISTS authn.auth_requests (
  tenant_id             text NOT NULL CHECK (tenant_id <> ''),
  region                text NOT NULL,
  id                    text PRIMARY KEY,
  client_id             text NOT NULL,
  subject               text,
  scopes                text[] NOT NULL DEFAULT '{}',
  response_type         text NOT NULL,
  redirect_uri          text NOT NULL,
  state                 text,
  nonce                 text,
  code_challenge        text,
  code_challenge_method text,
  prompt                text,
  max_age               integer,
  amr                   text[] NOT NULL DEFAULT '{}',   -- ["pwd","otp",…] set by our login handler
  acr                   text,                            -- requested/achieved ACR; NULL ⇒ default
  auth_time             timestamptz,                     -- when the human last authenticated
  done                  boolean NOT NULL DEFAULT false,
  created_at            timestamptz NOT NULL DEFAULT now(),
  expires_at            timestamptz NOT NULL,
  CONSTRAINT auth_requests_pkce CHECK (code_challenge_method IS NULL OR code_challenge_method = 'S256'),
  -- M1.6/ADR-002 pattern: RI checks bypass RLS, so any child FK must be
  -- tenant-inclusive and the parent must expose (tenant_id, id).
  CONSTRAINT auth_requests_tenant_id UNIQUE (tenant_id, id)
);
CREATE INDEX IF NOT EXISTS ix_auth_requests_tenant_client ON authn.auth_requests (tenant_id, client_id);
CREATE INDEX IF NOT EXISTS ix_auth_requests_expires_at    ON authn.auth_requests (expires_at);

CREATE TABLE IF NOT EXISTS authn.auth_codes (
  tenant_id       text NOT NULL CHECK (tenant_id <> ''),
  region          text NOT NULL,
  code            text PRIMARY KEY,
  auth_request_id text NOT NULL,
  client_id       text NOT NULL,
  subject         text NOT NULL,
  expires_at      timestamptz NOT NULL,
  used            boolean NOT NULL DEFAULT false,
  -- tenant-inclusive FK (M1.6/ADR-002): RI bypasses RLS, so the FK carries
  -- tenant_id and the parent exposes UNIQUE (tenant_id, id).
  CONSTRAINT auth_codes_auth_request_fk
    FOREIGN KEY (tenant_id, auth_request_id)
    REFERENCES authn.auth_requests (tenant_id, id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS ix_auth_codes_tenant ON authn.auth_codes (tenant_id);

CREATE TABLE IF NOT EXISTS authn.access_tokens (
  tenant_id  text NOT NULL CHECK (tenant_id <> ''),
  region     text NOT NULL,
  id         text PRIMARY KEY,
  client_id  text NOT NULL,
  subject    text NOT NULL,
  scopes     text[] NOT NULL DEFAULT '{}',
  audience   text[] NOT NULL DEFAULT '{}',
  issued_at  timestamptz NOT NULL DEFAULT now(),
  expiration timestamptz NOT NULL,
  revoked    boolean NOT NULL DEFAULT false
);
CREATE INDEX IF NOT EXISTS ix_access_tokens_tenant_subject ON authn.access_tokens (tenant_id, subject);
CREATE INDEX IF NOT EXISTS ix_access_tokens_expiration      ON authn.access_tokens (expiration);

CREATE TABLE IF NOT EXISTS authn.refresh_tokens (
  tenant_id       text NOT NULL CHECK (tenant_id <> ''),
  region          text NOT NULL,
  id              text PRIMARY KEY,
  client_id       text NOT NULL,
  subject         text NOT NULL,
  auth_time       timestamptz NOT NULL,
  scopes          text[] NOT NULL DEFAULT '{}',
  audience        text[] NOT NULL DEFAULT '{}',
  amr             text[] NOT NULL DEFAULT '{}',
  expiration      timestamptz NOT NULL,
  idle_expiration timestamptz,
  parent_id       text,
  revoked         boolean NOT NULL DEFAULT false
);
CREATE INDEX IF NOT EXISTS ix_refresh_tokens_tenant_subject ON authn.refresh_tokens (tenant_id, subject);
CREATE INDEX IF NOT EXISTS ix_refresh_tokens_expiration      ON authn.refresh_tokens (expiration);

CREATE TABLE IF NOT EXISTS authn.signing_keys (
  tenant_id    text NOT NULL CHECK (tenant_id <> ''),
  region       text NOT NULL,
  kid          text NOT NULL,                    -- tenant-unique: t{tenant}-{uuidv7}
  algorithm    text NOT NULL CHECK (algorithm IN ('EdDSA','RS256','RS384','RS512','ES256','ES384','ES512')),
  private_jwk  text NOT NULL,                    -- JWK, AES-256-GCM encrypted at rest
  public_jwk   text NOT NULL,                    -- JWK, plaintext
  state        text NOT NULL DEFAULT 'active' CHECK (state IN ('active','next','retiring','retired')),
  created_at   timestamptz NOT NULL DEFAULT now(),
  retire_after timestamptz,
  PRIMARY KEY (tenant_id, kid)
);
CREATE INDEX IF NOT EXISTS ix_signing_keys_state ON authn.signing_keys (tenant_id, state);

-- Per-tenant token/crypto policy (§7.14). One row per tenant; absent ⇒ secure defaults in code.
CREATE TABLE IF NOT EXISTS authn.tenant_token_policy (
  tenant_id           text PRIMARY KEY CHECK (tenant_id <> ''),
  region              text NOT NULL,
  compliance_profile  text NOT NULL DEFAULT 'default',  -- global model, design 017 (Q12)
  jws_algs            text[] NOT NULL DEFAULT '{EdDSA,RS256,ES256}',
  jwe_algs            text[] NOT NULL DEFAULT '{}',      -- empty in M2.1 (JWE phased)
  jwe_encs            text[] NOT NULL DEFAULT '{}',
  id_token_format     text NOT NULL DEFAULT 'jws' CHECK (id_token_format IN ('jws','jwe')),
  access_token_format text NOT NULL DEFAULT 'opaque' CHECK (access_token_format IN ('opaque','jwt')),
  updated_at          timestamptz NOT NULL DEFAULT now()
);

-- RLS: FORCE + drop-then-create tenant policy per table.
DO $$
DECLARE t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['clients','auth_requests','auth_codes','access_tokens','refresh_tokens','signing_keys','tenant_token_policy'] LOOP
    EXECUTE format('ALTER TABLE authn.%I ENABLE ROW LEVEL SECURITY', t);
    EXECUTE format('ALTER TABLE authn.%I FORCE  ROW LEVEL SECURITY', t);
    EXECUTE format('DROP POLICY IF EXISTS %I ON authn.%I', t||'_tenant', t);
    EXECUTE format('CREATE POLICY %I ON authn.%I USING (tenant_id = current_setting(''app.tenant_id'', true)) WITH CHECK (tenant_id = current_setting(''app.tenant_id'', true))', t||'_tenant', t);
  END LOOP;
END $$;

-- Grants: least privilege (request path DML on OP state; SELECT-only on registry/keys).
GRANT USAGE ON SCHEMA authn TO tenant_app, system_batch;
GRANT SELECT, INSERT, UPDATE, DELETE ON
  authn.auth_requests, authn.auth_codes, authn.access_tokens, authn.refresh_tokens TO tenant_app;
GRANT SELECT ON authn.clients, authn.signing_keys, authn.tenant_token_policy TO tenant_app;
GRANT ALL ON
  authn.clients, authn.auth_requests, authn.auth_codes, authn.access_tokens,
  authn.refresh_tokens, authn.signing_keys, authn.tenant_token_policy TO system_batch;
```

### `modules/authn/migrations/000001_authn_op.down.sql`
```sql
-- Drop the OP state but KEEP the authn schema: golang-migrate's schema_migrations
-- bookkeeping lives inside this schema (search_path-scoped), so dropping the
-- schema would break the down → up replay (mirrors directory 000001). Cluster
-- roles are intentionally NOT dropped (shared with other schemas).
DROP TABLE IF EXISTS authn.auth_codes;
DROP TABLE IF EXISTS authn.auth_requests CASCADE;
DROP TABLE IF EXISTS authn.access_tokens;
DROP TABLE IF EXISTS authn.refresh_tokens;
DROP TABLE IF EXISTS authn.signing_keys;
DROP TABLE IF EXISTS authn.tenant_token_policy;
DROP TABLE IF EXISTS authn.clients;
```

### `modules/directory/migrations/000009_tenant_slug.up.sql`
```sql
ALTER TABLE directory.tenants ADD COLUMN IF NOT EXISTS slug text;
-- Backfill with the SAME canonicalization the resolver validates:
-- lower, non-alnum -> '-', squeeze repeats, trim leading/trailing '-', cap 63.
WITH base AS (
  SELECT id,
         left(trim(both '-' FROM regexp_replace(lower(name), '[^a-z0-9]+', '-', 'g')), 63) AS s
    FROM directory.tenants
   WHERE slug IS NULL
), dedup AS (
  SELECT id,
         CASE WHEN row_number() OVER (PARTITION BY s ORDER BY id) = 1
              THEN s
              ELSE left(s, 58) || '-' || (row_number() OVER (PARTITION BY s ORDER BY id) - 1)::text
         END AS slug
    FROM base
)
UPDATE directory.tenants t SET slug = d.slug FROM dedup d WHERE t.id = d.id;
ALTER TABLE directory.tenants ALTER COLUMN slug SET NOT NULL;
CREATE UNIQUE INDEX IF NOT EXISTS ux_tenants_slug ON directory.tenants (slug);

DO $$ BEGIN
  IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname='tenant_lookup') THEN
    CREATE ROLE tenant_lookup NOLOGIN NOBYPASSRLS;
  END IF;
END $$;
GRANT USAGE ON SCHEMA directory TO tenant_lookup;
GRANT SELECT (id, name, region, slug, status) ON directory.tenants TO tenant_lookup;
DROP POLICY IF EXISTS tenants_lookup ON directory.tenants;
CREATE POLICY tenants_lookup ON directory.tenants FOR SELECT TO tenant_lookup USING (true);
-- Login-role membership so the lookup pool can SET ROLE tenant_lookup
-- (mirrors the 000008 tenant_app/system_batch membership pattern). tenant_login
-- is created by 000008.
GRANT tenant_lookup TO tenant_login;
```

### `modules/directory/migrations/000009_tenant_slug.down.sql`
```sql
DROP POLICY IF EXISTS tenants_lookup ON directory.tenants;
REVOKE SELECT (id, name, region, slug, status) ON directory.tenants FROM tenant_lookup;
REVOKE USAGE ON SCHEMA directory FROM tenant_lookup;
REVOKE tenant_lookup FROM tenant_login;
DROP INDEX IF EXISTS ux_tenants_slug;
ALTER TABLE directory.tenants DROP COLUMN IF EXISTS slug;
-- role tenant_lookup intentionally retained (cluster-level, mirrors 000001's roles).
```
