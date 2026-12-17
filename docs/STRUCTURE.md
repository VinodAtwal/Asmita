# Asmita — Structure blueprint (`docs/STRUCTURE.md`)

Source of truth for **where code lives and what rules it obeys**. Created by task **M0.0**,
governs every later task (the `asmita-structure` skill defers to this file).
Build shape per the architecture (**D007**, `docs/designs/00-global/007-*.md`, approval pending);
foundation shape per the research report
(`docs/research/2026-10-07-technical-iam-rearchitecture.md`).
Form-premise modules (`definitions`, `submissions`, `webhooks`-as-form-hooks) are **withdrawn**;
bounded contexts for M1–M4 are finalized by D007 — until then this tree shows only what exists.

## 1. Layout

```
Asmita/
├── AGENTS.md                  # agent workflow: read-first order, task loop, rules digest
├── ARCHITECTURE.md            # root architecture entry point (pointer layer over D007); see docs/architecture/
├── go.work                    # glues every module (go 1.26) — committed, architectural
├── Makefile                   # check / test / demo / dev entry points (module discovery via go list)
├── cmd/
│   └── asmita/               # THE composition root — the only deployable
│       └── main.go            # wires modules; zero domain logic; only code importing all modules
├── modules/                   # bounded contexts (names for M1–M4 per D007) — one go.mod each
│   ├── gateway/               # M0.3  HTTP edge: routing, corr-id, health, tenant resolution (no DB)
│   ├── audit/                 # M0.6  append-only audit trail + outbox proof  [schema: audit]
│   ├── directory/             # M1.1  identity directory: tenancy root + users/groups/attrs/credentials [schema: directory]
│   ├── authn/                 # M2.1  OIDC OP core: authorize/token/userinfo, keys, introspection [schema: authn]
│   ├── authz/                 # M3.1  permission catalog: roles/permissions/assignments + RBAC admin API [schema: authz]
│   └── <name>/                # every module has the same shape:
│       ├── go.mod             #   module github.com/VinodAtwal/Asmita/modules/<name>
│       ├── README.md          #   module dossier for agents (docs/templates/module-readme.md)
│       ├── contract/          #   ONLY public surface others may import: interfaces + DTOs, zero deps
│       ├── internal/          #   private — CI boundary test forbids any cross-module import
│       └── migrations/        #   golang-migrate SQL, embedded, owned by this module
├── libs/                      # shared modules — pure logic, no DB/network side effects at init
│   ├── evbus/                 # M0.1  event envelope, Bus interface, outbox types
│   ├── ids/                   # M0.5  UUIDv7 minting + corr-id validation (D005)
│   ├── spi/                   # M0.6  seam interfaces + registries (defaults live in modules)
│   ├── tenancy/               # M1.1  TenantCtx tx wrapper (SET LOCAL) + tenant_app/system_batch/tenant_lookup role pools (D008/M2.1)
│   ├── tenantconfig/          # G1    capability/policy registry + resolver + profile bounds (D017); stdlib-only, sub-pkg profiles/ ships default/fips-140-3/gdpr-eu
│   ├── cache/                 # G1    018 byte-oriented cache SPI seam (Get/Set/Delete/Close) + registry + default in-memory provider; stdlib-only
│   ├── ui/                    # S1b   032b render layer: `Page`/`Render` + the five 020c shells, the 46 020b `a-*` partials, 020a token/branding emission, hashed static assets + CSP/nonce helpers (all `go:embed`); router-agnostic (no chi), zero runtime deps
│   └── idempotency/           # M3.1  tx-based idempotency store (`Claim`/`Finish`, canonical-JSON request hash) — moved from `directory/internal/idempotencystore` (036a D-idem); imported by `directory` + `authz`
├── plugins/                   # provider plugins — own go.mod, carry a third-party dep, register a libs/ seam impl
│   └── cache-redis/           # G1    018 libs/cache provider backed by go-redis (own go.mod; imported only when cmd selects it)
├── scripts/
│   ├── check-boundaries.sh    # boundary test (§6): go list import-graph guard, run by `make boundary`
│   └── check-docs-links.sh    # doc entry-point link check (§6): `make docs-links`, part of `make check`
├── security/
│   └── threat-model.md        # consolidated threat catalog (product + agent surface); cites owner designs
├── deployments/compose/       # dev env: Postgres 16 (+ NATS only when a consumer exists)
├── docs/
│   ├── STRUCTURE.md           # this file
│   ├── index.md               # documentation index: one authority per kind of knowledge + §4.1 reconciliation
│   ├── architecture/          # architecture entry points (system-overview, component-model, dependency-rules, data-flow, security-architecture)
│   ├── designs/               # NNN design docs, approved BEFORE code (00-global/ + M0…M6/)
│   ├── decisions/             # NNN-<slug>.md one-page ADRs
│   ├── operations/            # runbooks, drills (M6) — declared, created at M6
│   ├── views/                 # committed HTML views (reports/walkthroughs/approval packs) of the Markdown sources
│   └── research/              # dated research reports produced by the deep-research skill
├── .github/workflows/ci.yml   # CI: `make check` on push/PR (fmt, build, vet, lint, boundary, docs-links, test)
├── .githooks/                 # pre-commit (fmt+boundary+build); enable: git config core.hooksPath .githooks
├── testdata/                  # shared fixtures only (module-specific fixtures stay in-module)
└── .opencode/                 # agents, skills, commands for multi-agent work
```

## 2. Hard rules

1. **One `go.mod` per module and per lib**, glued by `go.work` — never a mega-module; never
   a shared `internal/`.
2. **One owner per data store**: schema-per-module today, own database on extraction (D007).
   Never read/write another module's schema; no cross-schema FK/JOIN — events only.
3. DB write + **outbox insert happen in ONE local transaction**; relay publishes with
   `Nats-Msg-Id` = `event_id` **when a broker exists** (none today); consumers dedupe on
   `event_id` (at-least-once).
4. **Events are the contract**: subject `domain.vN.event`, envelope in `libs/evbus`;
   synchronous cross-module calls go through `contract/` interfaces only.
5. Shared, side-effect-free logic goes in `libs/`; domain logic lives in
   `modules/<name>/internal/`. Only `cmd/asmita` wires modules together.
6. **Extensibility = interface + registry (SPI) with a shipped default.** Core never
   hard-codes a seam implementation; overriding must not require forking core.
7. **Audit is append-only** (audit row written in the same tx as the mutation, never updated);
   identity lifecycle (attributes, memberships, credentials, decisions) is recorded immutably.
8. **Tenancy is systemic**: every store carries `tenant_id` + `region`; pooled Postgres + RLS
   by default, schema-per-tenant escalation only via documented ADR; never trust client-supplied
   tenant context alone.
9. **Deny-closed**: PEP in front of every data path; PDP-down or timeout ⇒ deny.
10. **Minimal code**: smallest diff that meets the acceptance criteria. No speculative code,
    no comments unless asked, no abstraction with a single implementation yet
    (extract at the second real use).
11. **Every SQL statement is idempotent**: migrations and any ad-hoc SQL re-run safely —
    `CREATE [OR REPLACE] ... IF [NOT] EXISTS`, `DROP ... IF EXISTS`, drop-then-create for
    objects without `CREATE OR REPLACE` (e.g. triggers). No partial-reapply dependency on
    migration-runner bookkeeping (golang-migrate tracks versions; the SQL itself must not
    assume it is the only safety net).

## 3. Where does X go?

| X | Location |
| --- | --- |
| HTTP routing / correlation / health / tenant resolution | `modules/gateway` |
| Domain logic with its own schema | `modules/<name>/internal/` |
| Interfaces/DTOs another module must consume | `modules/<name>/contract/` (zero deps) |
| Authorization policies / Check seam | `modules/authz` (M3.1 ships the tenant-scoped catalog + admin API; M3.2 ships the AuthZEN-shaped `contract/Check` seam + default PG PDP + version-keyed decision cache — D007/M3, ADR `006`, design `036b`) |
| Wiring, lifecycle (errgroup/Supervisor), build tags | `cmd/asmita/` |
| Reusable pure logic (envelope, registries, hashing helpers) | `libs/<name>/` |
| DB migration | `modules/<name>/migrations/` (embedded; run at deploy, not bootstrap) |
| SPI seam interface + default registry | `libs/spi/`; default impl with its module (a seam that carries a third-party dep and is provider-shaped — e.g. `libs/cache` + `plugins/cache-redis` — lives in its own `libs/<name>/` + `plugins/<name>/`, keeping `libs/spi` dependency-free) |
| Demo/override plugin | `plugins/<name>/` (own `go.mod`; only when a seam needs proving) |
| OpenAPI contract | `docs/openapi/<module>.yaml` |
| Architecture decision | `docs/decisions/NNN-<slug>.md` (ADR) |
| Design proposal (before code) | `docs/designs/<part>/NNN-<slug>.md` |
| Module dossier (agent-facing) | `modules/<name>/README.md` (template: `docs/templates/module-readme.md`) |
| User-facing HTML view (report/walkthrough/pending list/approval pack) | `docs/views/<slug>-<YYYY-MM-DD>.html` (committed, self-contained; Markdown stays the source of truth) |
| Agent workflow | `AGENTS.md` (root) |
| Dev env / compose | `deployments/compose/` |
| New opencode agent/skill/command | `.opencode/agents/`, `.opencode/skills/`, `.opencode/commands/` |
| System shape (agent/human entry point) | `ARCHITECTURE.md` (root; pointer layer over `007`) |
| Which document is authoritative for what | `docs/index.md` (documentation index + §4.1 reconciliation) |

## 4. SPI seams

Narrow interfaces (1–3 methods) + registries in `libs/spi/`, defaults shipped in modules
(Mapper for legacy importers, Notifier/webhook handlers, plus authN/authZ wrappers where the
chosen small library is swapped without touching core — D007). Overriding a seam must not
require forking core; any end-user-visible seam is proven by a `plugins/<name>` demo.
Seams may also live as a standalone `libs/<name>/` (registry + default) when the provider set
carries a third-party dep and should stay out of `libs/spi` — `libs/cache` (in-memory default) +
`plugins/cache-redis` (018) is the first of this shape.

> **authN engine seam (reconciled 2026-10-14):** the authN/OIDC engine is sealed inside
> `modules/authn` and kept swappable by an **enforced import firewall** (the engine + its JOSE
> transitively are importable only from a small allow-list of packages — design `016` §2/§7.13),
> **not** by a runtime `libs/spi` wrapper yet. A generic engine-wrapper registry is deferred to the
> first second engine (rule 10); until then, swapping the engine is a *bounded rewrite of the
> allow-listed packages*, which does not fully satisfy this §4 "without touching core" promise —
> recorded as an accepted, user-approved gap in `016` §13 Q11. **M2.3 (`026` D12) extends the same
> firewall mechanism to `github.com/go-webauthn/*`**, which may be imported only from
> `modules/authn/internal/webauthn`; `modules/authn/firewall_test.go` negative-tests both guards.
> **M2.6 (`031` D12/D13a) extends the same firewall to the SAML/XML surface**:
> `github.com/crewjam/saml/*`, `github.com/russellhaering/goxmldsig/*` and
> `github.com/beevik/etree/*` may be imported only from `modules/authn/internal/saml` (ADR
> `docs/decisions/005-saml-patch-vigilance.md`).

> **Directory subject-key seam (M2.6, `031` D11a):** `directory/contract.UserResolver` —
> `ResolveBySubjectKey(ctx, tenantID, key, value)` — is the generic "which user does this external
> identity belong to?" lookup, implemented by `directory.NewSubjectResolver` and consumed through
> the composition root (the SAML SP first; SCIM and the legacy importers follow in M4). The
> directory owns the users, so the lookup — and the **trust rule** that only
> directory-controlled identity (the canonical email, the login identifiers, the admin-owned
> `app_metadata`) is searchable — live in the directory, not in the consumer.

## 5. Dependency inventory (every dep justified; stdlib-first; **small-libs policy**)

**Small-libs policy** (user decision, 2026-10-07): borrow **small, focused libraries** only;
**no product-scale / framework-scale dependencies** that reduce flexibility. Anything large
enough to lock the architecture in goes through a D007 design decision first.

**Dependency location (user decision, 2026-10-14):** dependencies are pinned **project-level** in
each module's `go.mod` + committed `go.sum`, glued by `go.work`; **no vendoring** (`vendor/` is not
committed) and no project-local module cache. The Go module cache (`$GOMODCACHE`, e.g.
`~/go/pkg/mod`) is only an **artifact store**, not a "global install": reproducible builds come from
the committed `go.mod`/`go.sum`, and CI builds from those. Adding/removing a dep touches the owning
module's `go.mod`+`go.sum` in the same change.

| Dependency | First needed | Why stdlib is not enough | Status |
| --- | --- | --- | --- |
| `go-chi/chi/v5` | M0.3 | **chosen** (D004 §2.1): gateway router — method/path patterns + middleware chain; stdlib mux fallback rejected | adopted |
| `jackc/pgx/v5` | M0.4 | Postgres driver: batch, notifications; `database/sql` wrapper alone lacks these | **chosen** (M0.4) |
| `golang-migrate/migrate/v4` | M0.4 | embedded, versioned, up/down migrations; hand-rolled runners lack checksum safety | **chosen** (M0.4) |
| `google/uuid` | M0.1 | UUIDv7 for IDs/events (RFC 9562, avoids hand-rolling) | **chosen** (D005) — wrapped by `libs/ids` (`New`/`Valid`); since M1.3 also a direct dep of `modules/directory` (immutable `schema_versions.id` PK + `schema_config.active_version_id` FK are `uuid`) |
| `go.opentelemetry.io/otel` + SDK + OTLP/trace (HTTP) | M0.5 | traces/OTLP; hand-writing span/metrics exporters is not our product; stub wired in `cmd/asmita/internal/otelx` (no-op default; dev collector = compose `otel` profile) | **chosen** (D005) |
| `golang.org/x/crypto` (argon2id, scrypt, pbkdf2-sha256) | M1.4 | password hashing; stdlib has no argon2/scrypt/pbkdf2 | **chosen** (D011 §8 Q2) — since S3 also a **test-only** direct dep of `modules/authn`: the `internal/mfa` U8/U11 suite seeds its own cheap-params argon2id hasher via `spi.RegisterHasher` (the shipped hasher is `directory/internal/hasher`, unreachable across the module boundary; the production registration is proven by I10) |
| `golang.org/x/text` (precis, norm) | M1.4 | identifier normalization (PRECIS profile + NFKC); stdlib has no PRECIS | **chosen** (D011 §8 Q4) |
| `golang.org/x/sync` (singleflight) | G1 | in-process request coalescing for the tenant-config resolver (concurrent-miss stampede guard); official Go `x` package, tiny | **chosen** (D018 §5.4) — direct dep of `cmd/asmita` |
| `redis/go-redis/v9` (BSD-2-Clause) | G1 | the shipped `libs/cache` provider for a **shared** cache (multi-replica invalidation); stdlib has no Redis client; isolated in `plugins/cache-redis` so it is pulled only when the operator selects `TENANT_CONFIG_CACHE_PROVIDER=redis` | **chosen** (D018 §5.2) |
| `medama-io/go-useragent` (MIT) | M2.2 | user-agent parsing for session/device metadata (family, OS, device type); hand-maintaining a UA regex table is a permanent maintenance trap; small, single-purpose, no transitive weight | **chosen** (`023a` §7.5) — direct dep of `modules/authn` |
| `zitadel/oidc` | M2.1 | OIDC OP — certified, single-purpose; verified flexible for custom auth flows (login excluded by design; flows owned via `op.Storage`/`authenticate` seam) — **chosen (D007 §8 Q2)** | chosen (D007) |
| `go-jose/go-jose/v4` | M2.1 | JWS/JWE envelope — used by our JOSE registry/substrate (and transitively by the engine); we directly depend on v4 for storage signatures and per-tenant policy enforcement (§7.14). | chosen (D016) |
| `go-webauthn/webauthn` (BSD-3-Clause) | M2.3 | passkeys/WebAuthn — RP-side credential/ceremony parsing (`AttestationObject`, `Assertion`, COSE/ASN.1 attestation formats, CBOR). Hand-rolling CBOR + attestation verification is a security trap; single-purpose, no framework weight, **confined to `modules/authn/internal/webauthn`** by the import firewall. Pinned **v0.18.2** (protocol code — deliberately pinned; upgrade deliberately) | **chosen** (`026` §8.1) — direct dep of `modules/authn` |
| `descope/virtualwebauthn` (MIT) | M2.3 | **test-only** (build tag `integration`) in-process virtual authenticator that produces real attestation/assertion responses, so the `026c` ceremony proofs exercise our handler + store end-to-end without a browser/real key. MIT, single-purpose, no production weight; never imported by non-test code | **chosen** (`026c` §8 test plan; user-approved as test-only) — direct dep of `modules/authn` |
| `axe-core` 4.14.0 (npm tarball, vendored **JS**) | S1b | **test-only, not a Go module.** The `032b` §8 Q2 accessibility proof: `libs/ui/testdata/axe.min.js` (sha256 `20c09fe157a8a34a30e241aaa1fcdade657734f08ab379ecfbeb7d45cc46e878`) is read **only** by `libs/ui/accessibility_dev_test.go` (build tag `dev`), which serves the component gallery under the real CSP and drives installed headless Chrome to run it against the rendered DOM. Never embedded, never served to a client, adds nothing to `go.mod` | **vendored test asset** (`032b` §3 D6, §8 Q2=A; CI wiring deferred to M5.1) |
| `pquerna/otp` | M2.4 | TOTP/HOTP (small-libs candidate; ADR at M2) | chosen (D007) |
| `skip2/go-qrcode` (MIT) | S3 | RFC 6238 enrolment QR (`032d` D8): encodes the `otpauth://` URI as a PNG data URI behind `qrDataURI` in `modules/authn/internal/flows`. Single-purpose, zero transitive deps; stdlib has no QR encoder; confined to the flows render path (swappable behind the one helper) | **chosen** (`032d` §5.13) — direct dep of `modules/authn` |
| `crewjam/saml` | M2.6 | SAML 2.0 SP — assertion parsing/validation, SP metadata, AuthnRequest signing. Hand-rolling XML-DSig + SAML profile validation is a security trap; single-purpose, no framework weight, **confined to `modules/authn/internal/saml`** by the import firewall. Pinned **v0.5.1** (protocol code — deliberately pinned; upgrade deliberately) | **chosen** (`031` §3.1, Q3) — direct dep of `modules/authn`; ADR `docs/decisions/005-saml-patch-vigilance.md` |
| `russellhaering/goxmldsig` | M2.6 | XML-DSig validation behind `crewjam/saml` (enveloped-signature + canonicalisation). **Direct** dep so the D1 floor is ours to enforce: `v1.6.1` (fixes CVE-2026-33487 / GO-2026-4753) is asserted by test I12 and a downgrade cannot be pulled in transitively. Same firewall confinement as `crewjam/saml` | **chosen** (`031` §2 D1, Q4) — direct dep of `modules/authn` |
| `beevik/etree` | M2.6 | XML traversal for the two **pre-flight** checks on the raw SAML document — the per-tenant signature-algorithm allow-list (D7) and the structural presence check that keeps an incomplete assertion out of the library's nil-unsafe validator (D6, §5.8). `encoding/xml` (stdlib) cannot do a namespace-agnostic element lookup (`local-name()`), and parsing with the same library the SAML layer itself uses keeps the two views of the document identical. Already in the module graph via `crewjam/saml` — a **direct** dep adds no new module. Same firewall confinement as `crewjam/saml` | **chosen** (`031` §5.8, §11.3) — direct dep of `modules/authn` |
| `go-ldap` | M2.x | directory/LDAP federation (ADR at M2) | deferred (M2 ADR) |
| `oapi-codegen` (tool) | M5.2 | client SDKs from OpenAPI | adopted |
| `nats-io/nats.go` | — | deferred: **no broker until a consumer exists** (research: NATS optional fan-out only) | deferred (~M0.6/M5.3) |
| `sqlc` | — | revisit when query volume justifies codegen | not adopted (revisit M1+) |
| `testcontainers` | — | compose-based integration tests suffice | not adopted |
| `testify` | — | stdlib `testing` unless a pattern proves painful | not adopted |
| SpiceDB / OpenFGA / OPA | — | replaced by relational PG-backed catalog + AuthZEN-shaped `Check` seam; deferred per research | deferred (M3 ADR) |

> **G1 had no new external dependency until D018.** `libs/tenantconfig` (registry + resolver +
> `profiles/`) and `libs/cache` (seam + in-memory default) are stdlib-only; the directory config
> store uses `jackc/pgx/v5` (already chosen). D018 adds two: `golang.org/x/sync` (singleflight,
> direct in `cmd/asmita`) and `redis/go-redis/v9` (isolated in `plugins/cache-redis`, pulled only
> when the operator selects the Redis provider). No dev-env service is mandatory: the default
> provider is in-memory; `make dev` also runs a dev-only Redis (ephemeral) so the shared provider
> is exercisable.

> **M2.2 (`023a`–`023d`) adds one dependency: `medama-io/go-useragent`.** It is used only to
> classify the user agent string into session-device metadata (`internal/session/device.go`) —
> no other new external dep. The introspection cache (`023d` §7.5) reuses the **already-shipped**
> `libs/cache` seam (in-memory default; Redis opt-in via `plugins/cache-redis`), so it adds none.
> `libs/cache` therefore becomes a direct dependency of `modules/authn`.

> **M2.3 (`026`/`026a`/`026b`/`026c`/`026d`) adds two dependencies.** `go-webauthn/webauthn`
> v0.18.2 is used only by `modules/authn/internal/webauthn` (RP config + credential/ceremony
> parsing); pulled nowhere else, enforced by the import firewall. `descope/virtualwebauthn`
> v1.0.5 is a **test-only** dep (build tag `integration`, `026c` ceremony proofs); it is never
> imported by production code. No other new external dep: ceremony state, handles and the read
> model are stdlib/`libs/*`.
>
> **M2.6 (`031`) adds three dependencies, all protocol code, all confined to one package.**
> `crewjam/saml` v0.5.1, `russellhaering/goxmldsig` v1.6.1 and `beevik/etree` v1.7.0 are
> imported **only** by `modules/authn/internal/saml` — the import firewall in
> `scripts/check-boundaries.sh` rejects them anywhere else (negative-tested in
> `modules/authn/firewall_test.go`), so a protocol-library swap or a security bump touches
> exactly one package. `goxmldsig` is a **direct** dependency (not only transitive) because the
> CVE floor (v1.6.1, CVE-2026-33487 / GO-2026-4753) must be enforceable in our own `go.mod` and
> asserted by a gating test (I12); `etree` is **direct** because we traverse the raw document
> ourselves (algorithm allow-list + structural pre-check) rather than only through the library —
> it was already in the module graph via `crewjam/saml`, so this adds no new module. Patch-
> monitoring duty and the swap criteria live in ADR
> `docs/decisions/005-saml-patch-vigilance.md`.

> **S1b (`032b` `libs/ui`) adds no Go dependency at all.** Everything in `libs/ui` — OKLCH colour
> maths, CSP nonce/format, content-hash asset URLs, `html/template` composition — is stdlib. The
> only non-Go artifact it carries is the vendored **`axe-core`** JS file above, which exists purely
> so the §8 Q2 manual accessibility run is reproducible and is excluded from `go:embed` by living
> under `testdata/`.

> **S2 (`032c`) adds no Go dependency either** — it records one new **in-repo** module edge:
> `modules/authn` → `libs/ui` (the A1/A2/A5 pages render through `ui.Render` + `ui.RenderPartial`,
> and the flows handler is wrapped in `ui.SecurityHeaders`). Both are ordinary `go.work` members
> already in the boundary allow-list (`libs` may be imported by modules; `libs/ui` imports no
> module and no router). The rate limiter is stdlib (`sync` + `time`), not a library.
>
> **S3.5 (`033` session bootstrap) adds no Go dependency and no env var.** The session cookie,
> its name/secure matrix and the remember-device envelope are stdlib (`net/http` cookies,
> `crypto/hmac`, `crypto/sha256`, `crypto/subtle`, `encoding/base64`); the resolver and the
> account surface add no library either. The only config it reads is the **pre-existing**
> `AUTHN_INSECURE` (`cfg.Insecure`), which now also decides the cookie's `Secure` flag and hence
> its name — `033` D1/D2. Its one in-repo edge is the same `modules/authn` → `libs/ui` edge S2
> recorded, plus `modules/authn` → `modules/directory/contract` for the widened
> `VerifyPasswordForSubject` seam (consumer-defined interface, already the pattern).
>
> **S4 (`032ea` registration & self-service seams) adds no Go dependency and no env var.** The
> whole slice is stdlib + already-chosen deps: email syntax is `net/mail`, JSON encoding is
> `encoding/json`, the 422 buffered re-render is `bytes.Buffer`, and the passkey create hook is
> vanilla JS in the existing `libs/ui/static/ui.js`. In-repo edges it records: `modules/authn` →
> `modules/directory/contract` gains three **consumer-defined** seams (`AttributeSchema`,
> `UserWriter`, `UserReader` — the directory implements them in `internal/users`, authn never sees
> the schema or a `pgx` handle), and `libs/ui` gains three page structs + templates it already
> owned the render path for. No new module, no new service, no new config key: the registration
> rate limiter is the existing stdlib fixed-window `internal/ratelimit`, and the A6 session reuses
> the shipped `authn.sessions` table (no migration in this sub-design).
>
> **S4b (`032eb` password recovery) adds no Go dependency, six env rows, and one dev service.**
> The notifier is `net/smtp` + `crypto/tls` (stdlib) in `modules/authn/internal/notify` — the
> `Notifier` seam with a structured-log default; no mail library. The code is minted from
> `crypto/rand` over Crockford base32 and stored as an HMAC-SHA256 of itself under the **existing**
> `AUTHN_SIGNING_KEY_MASTER` (E13/A — no new secret). Env: `NOTIFIER_TRANSPORT`, `SMTP_ADDR`,
> `SMTP_FROM`, `SMTP_USERNAME`/`SMTP_PASSWORD`, `SMTP_TIMEOUT` (§7 table). Dev infra:
> `axllent/mailpit:v1.33` — dev-only mail catcher, no volume, always-on in `make dev` (§9 Q4),
> replaced MailHog (archived + unfixed stored XSS). In-repo edges: `modules/authn` →
> `modules/directory/contract` (`IdentifierResolver`, and `UserWriter.SetPassword`, both already
> declared in S4a) — no new seam, no new module.
>
> **M3.1 (`036`/`036a` permission catalog) adds no Go dependency and no env var.** The catalog,
> admin HTTP surface, seed and audit wiring are stdlib + the already-chosen `jackc/pgx/v5`. In-repo
> edges it records: `modules/authz` → `modules/directory/contract` (the `PrincipalReader` seam,
> consumer-defined), `modules/authz` + `modules/directory` → `libs/idempotency` (D-idem: the store
> moved out of `directory/internal/idempotencystore` into the shared lib — behaviour identical,
> hash stays canonical-JSON), and `cmd/asmita` → `modules/authz` (12 admin routes + the seed hook in
> `runSeedOIDCConformance`). The `authz` schema ships `000001_authz_catalog` (7 tables, RLS
> ENABLE+FORCE, `GRANT USAGE` for the login roles); `DIRECTORY_TENANT_ID`/`DIRECTORY_REGION` are
> re-used, not extended.
>
> **M3.2 (`036b` check seam + default PG PDP) adds no Go dependency** (the singleflight is in-module,
> Q3=a). Edges it records: `modules/authz` → `libs/cache` (version-keyed decision cache — provider from
> `AUTHZ_CHECK_CACHE_PROVIDER`; Q6=a adds the `MaxEntries` field + expired-first eviction to the
> memory provider), `modules/authz` → `libs/tenancy` (tenant-from-ctx, rule 4), and the widened
> `modules/authz` → `modules/directory/contract` edge (now `PrincipalReader` **+** the new sealed
> `MembershipReader`, both consumer-defined). `cmd/asmita` wires `NewPGChecker` and the five
> `AUTHZ_CHECK_*` env vars (Environment variables table).
>
> **M3.3 (`036c` gateway PEP) adds no Go dependency** — the PEP is stdlib (`net/http`,
> `log/slog`) + the already-chosen `chi`. Edges it records: **`modules/gateway` →
> `modules/authz/contract`** (the PEP is the `Checker` consumer — contract-only edge: the
> wrapper calls `Check(ctx, principal, action, resource)` and never reaches into authz)
> and **`modules/gateway` → `libs/tenancy`** (the env-pair `Tenant` + `WithTenant`
> request-scoping, rule 4 — tenant context comes from verified env, never request input);
> plus `modules/authn` → `modules/gateway/contract` for the `PrincipalResolver` seam
> (`authn.NewPrincipalResolver` implements the gateway's consumer-defined interface). One
> new env var: `AUTHZ_PEP_TIMEOUT` (Environment variables table); `cmd/asmita` passes the
> fixed `pepCfg` to `gateway.NewRouter` and dispatches the `authz-grant` CLI (no route
> registration bypass — deny-closed is structural).
>
> **M3.5 (`036e` decision audit) adds no Go dependency and no env var** — the seam is the
> already-chosen `jackc/pgx/v5`. Edges it records: **`modules/gateway` → `modules/audit/contract`**
> (the `DecisionAuditor` seam — contract-only edge: the PEP calls `RecordDecision(ctx, Entry)`
> and never reaches into the audit schema; the store is injected from `cmd/asmita`, same
> `*audit.Store` every consumer shares) and **`modules/audit` → `libs/ids`** (`RecordDecision`
> mints the uuidv7 `EventID` when the caller leaves it empty — decision rows have no outbox
> twin to share an id with). The gateway's `Principal` widens with an optional `SessionID`
> (payload-only on decision rows, never logged — `036e` §8 Q8 = b); no new seam beyond the
> two above, no migration in any schema but `audit` (`000005_audit_outcome`).

## 6. Conventions

- Go **1.26**, module path `github.com/VinodAtwal/Asmita/...`, `gofmt` + golangci-lint in CI.
- Boundary test in CI (M0.2): `scripts/check-boundaries.sh` (`make boundary`) — no module
  imports another module's code except its `contract/` package; libs import no modules;
  only `cmd/` imports all modules. Covers test files (`go list -deps -test`).
- CI: `.github/workflows/ci.yml` runs `make check`; local pre-commit runs
  fmt+boundary+build — enable once per clone with `git config core.hooksPath .githooks`.
  Build artifacts go to `/dev/null`; binaries are never committed (`.gitignore`).
- Config & secrets: **env only** (`os.Getenv`), never in repo or images; PII only where
  classified (M1.3 sensitivity).
- Logging: `log/slog` JSON; every request-scoped line carries `uuidv7` (server operation id,
  minted by `libs/ids`) + `request_id` (propagated corr-id, gateway middleware); lifecycle
  logs carry neither; OTel root `http.request` span links by attribute (D005); authN events
  never carry token material.
- Errors: stdlib `errors`/`fmt.Errorf %w` + sentinel/typed errors; no error-handling dep.
- Tests: stdlib `testing`, table-driven; integration tests behind `-tags=integration`
  against `deployments/compose`; fixtures in `testdata/`.
- API/versioning: OIDC on `.well-known` + `/v1` admin APIs, OpenAPI-first for admin surfaces;
  events `domain.vN.event`.
- Migrations: expand → migrate → contract; run at deploy, never on app bootstrap.

### Environment variables (runtime; env-only config/secrets)

| Var | Purpose | Default |
| --- | --- | --- |
| `DATABASE_URL` | deploy/superuser DSN — migrate, `provision-logins`, owner-level verification (never the request path) | — |
| `TENANT_DATABASE_URL` | request-path DSN — login role `tenant_login` (member of `tenant_app`); falls back to `DATABASE_URL` if unset (dev) | `DATABASE_URL` |
| `SYSTEM_DATABASE_URL` | instance-job DSN — login role `system_login` (member of `system_batch`) used by relays/checkers; falls back to `DATABASE_URL` (dev) | `DATABASE_URL` |
| `LOOKUP_DATABASE_URL` | slug→tenant lookup DSN — login role `tenant_login` (`SET ROLE tenant_lookup`, column-limited grant); falls back to `TENANT_DATABASE_URL` (M2.1, 016 §7.3) | `TENANT_DATABASE_URL` |
| `TENANT_LOGIN_PASSWORD` | password applied to `tenant_login` by `asmita provision-logins` (M1.6, 014 Q2=C) | — (dev/CI: `tenantlogin`) |
| `SYSTEM_LOGIN_PASSWORD` | password applied to `system_login` by `asmita provision-logins` (M1.6, 014 Q2=C) | — (dev/CI: `systemlogin`) |
| `HTTP_ADDR` | gateway listen address | `:8080` |
| `DIRECTORY_TENANT_ID` / `DIRECTORY_REGION` | dev/CLI tenant context stand-in until M2 (routes mount only when set — deny-closed); gates **both** the directory admin API and the authz admin API (`036a` §3.9) | — / `local` |
| `AUDIT_RELAY_POLL_MS` / `AUDIT_RELAY_BATCH` | audit relay tuning | `500` / `100` |
| `DIRECTORY_RELAY_POLL_MS` / `DIRECTORY_RELAY_BATCH` | directory relay tuning (fall back to the audit values) | audit values |
| `AUTHN_RELAY_POLL_MS` / `AUTHN_RELAY_BATCH` | authn outbox relay tuning (M2.7, `034a` §3.7; fall back to the audit values) | audit values |
| `AUTHN_*` (`ISSUER_BASE`, `ISSUER_MODE`, `TOKEN_CRYPTO_KEY`, `SIGNING_KEY_MASTER`, `LOGIN_STUB`, `JWKS_CACHE_TTL`, `ACCESS_TOKEN_TTL`, `REFRESH_TOKEN_TTL`, `DEFAULT_LOGOUT_REDIRECT_URI`, `INSECURE`) | OIDC OP config (M2.1, 016 §7.9b); `AUTHN_ISSUER_BASE` unset ⇒ authn routes not mounted (deny-closed) | see 016 §7.9b |
| `AUTHN_WEBAUTHN_DEV_RPID` | dev-only single-RP override for WebAuthn (M2.3, `026a` §7.6); honoured **only** with `AUTHN_INSECURE=true`, never in production | `026a` §7.6 |
| `AUTHN_LOGOUT_ALLOW_INSECURE` | M2.2 (023c §7.4): `1` permits **`http` back-channel-logout URIs to loopback/private hosts only** — dev/test escape hatch; `0` keeps the https-only guard | `0` |
| `AUTHN_SESSION_PURGE_INTERVAL` | M2.2 (023a §7.9): session/device PII-redaction + denylist-prune job interval (Go duration); `0` disables the job | `1h` |
| `TRUSTED_PROXY_HEADERS` | M2.2 (023a §7.3): `1` honours the forwarded-for / location headers below — only behind a trusted proxy | `0` |
| `AUTHN_TRUSTED_PROXY_CIDRS` | M2.2 (023a §7.3): CIDR list whose `X-Forwarded-For` is trusted for the session's client IP | — |
| `AUTHN_LOCATION_COUNTRY_HEADER` / `AUTHN_LOCATION_CITY_HEADER` | M2.2 (023a §7.3): headers used for session `Location` (only from a trusted proxy); disabled when `authn.session.location.enabled=false` | `CF-IPCountry` / `CF-IPCity` |
| `TENANT_CONFIG_CACHE_PROVIDER` | tenant-config Effective cache provider (G1, 018 §5.2): `memory` (per-process) or `redis` (shared, multi-replica) | `memory` |
| `TENANT_CONFIG_CACHE_URL` | provider DSN, e.g. `redis://localhost:6379/0` (only read by the `redis` provider) | — |
| `TENANT_CONFIG_CACHE_TTL` | Effective cache TTL (Go duration); invalidation is delete-on-write, TTL is the backstop | `60s` |
| `REDIS_PORT` | dev-only host port for the compose Redis service (018) | `6379` |
| `NOTIFIER_TRANSPORT` | M2.5 (032eb §8.1): recovery notification sink — `log` (structured Warn, never the secret) or `smtp`; unknown value is a boot error | `log` |
| `SMTP_ADDR` / `SMTP_FROM` | M2.5 (032eb §8.1): SMTP `host:port` + envelope sender; **both required** when `NOTIFIER_TRANSPORT=smtp` (never a silent fallback) | — |
| `SMTP_USERNAME` / `SMTP_PASSWORD` | M2.5 (032eb §8.1): optional SMTP AUTH credentials; `SMTP_PASSWORD` is a **secret, env-only** (rule 7) | — |
| `SMTP_TIMEOUT` | M2.5 (032eb §8.1): per-send dial/deadline budget (Go duration) | `5s` |
| `SMTP_PORT` / `MAILPIT_UI_PORT` | dev-only host ports for the compose Mailpit service (032eb); always started by `make dev` (§9 Q4) | `1025` / `8025` |
| `AUTHZ_CHECK_TIMEOUT` | M3.2 (036b §3.9): per-check deadline of the `Check` seam; `<= 0` clamped back to the default | `100ms` |
| `AUTHZ_CHECK_CACHE_TTL` | M3.2 (036b): decision-cache TTL; `<= 0` clamped (a `0` TTL never expires in the memory provider) | `30s` |
| `AUTHZ_CHECK_CACHE_PROVIDER` | M3.2 (036b B9): `libs/cache` provider for decisions (`memory` per-process / `redis` shared; `redis` is self-registered by the check-cache wiring) | `memory` |
| `AUTHZ_CHECK_CACHE_URL` | M3.2 (036b): provider dial URL, redis only; ignored by `memory` | `""` |
| `AUTHZ_CHECK_CACHE_MAX` | M3.2 (036b Q6=a): `MaxEntries` bound on the memory provider (orphaned version-keys); `<= 0` clamped back to the default (build critic F5) | `10000` |
| `AUTHZ_PEP_TIMEOUT` | M3.3 (036c §3.6): the gateway PEP's outer `Check` budget — deliberately **greater** than `AUTHZ_CHECK_TIMEOUT` so the PDP's deny-on-timeout fires first; `<= 0` falls back to the default (never disables the budget) | `200ms` |
| `OTEL_EXPORTER_OTLP_ENDPOINT` | OTLP exporter target (no-op stub otherwise) | — |

## 7. Checklists

**Adding a module**: 1) design doc in `docs/designs/<part>/` approved by user (per D007) ·
2) `modules/<name>/{go.mod,README.md,contract/,internal/,migrations/}` — README from
`docs/templates/module-readme.md`, filled in (not a stub) · 3) add to `go.work` +
Makefile discovery · 4) schema owned exclusively, outbox if it publishes events ·
5) wire in `cmd/asmita` only · 6) `make check` green; update this file + `MILESTONES.md`
+ README layout table + GitHub issue **+ the architecture entry points** (`ARCHITECTURE.md`,
`docs/index.md`, `docs/architecture/component-model.md`) · 7) every later change to the module
updates its README in the same change.

**Adding an SPI seam**: 1) narrow interface in `libs/spi/` + registry · 2) default impl with
its module · 3) override test proves replacement without touching core · 4) covered by
`plugins/<name>` if user-visible.

**Adding a dependency**: justify here (§5) in the same change — an unlisted or
framework-scale dep fails review.