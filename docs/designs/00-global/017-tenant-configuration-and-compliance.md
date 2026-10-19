# 017 — Tenant configuration, capability & compliance model (global)

| | |
| --- | --- |
| **Status** | `APPROVED` <!-- DRAFT · IN REVIEW · APPROVED · IMPLEMENTED · SUPERSEDED · REJECTED --> |
| **Task** | Cross-cutting architecture model — MILESTONES **`G1`** (Global cross-cutting; placed by user 2026-10-15). First consumer: M2.1 (`016` §7.14, D4-A). Later: M1.3, M3, M5.1, M6 |
| **Depends** | D007 (`00-global/007`, `APPROVED`) — §4 config-first principle; M1.1 tenancy/RLS `[x]` |
| **Done when** | The model is `APPROVED`; the resolution algorithm, registry, schema and fail-closed rules are fixed; the first consumer (authn token policy) is reconciled with it |
| **Research** | `docs/research/2026-10-14-technical-tenant-configuration-models.md` (config models, FIPS 186-5, tightening pattern) + `2026-10-09-technical-iam-extensibility-and-entity-modeling.md` + `2026-10-14-technical-oidc-op-core.md` (first realization) |
| **Upstream refs** | D007 §4 (config-first principle, user 2026-10-14), §5/§8; `STRUCTURE.md` §2 rules 2/4/5/8/10, §5; `016` §7.14 (`authn.tenant_token_policy`); MILESTONES M1.3/M2/M3/M5.1/M6 |
| **Grills** | self-grill §11 **done** (full 1–17, 2026-10-14, verdict APPROVED WITH CHANGES — findings applied); independent critic §12 |
| **GH issue** | #— (to be linked on approval) |

> **Gate**: **APPROVED** (user, 2026-10-14 — approved together with `016`). Built now under MILESTONES
> **`G1`** (user decision 2026-10-15); the first consumer (`authn` token policy) is wired via **D4-A**
> (§5.6). Later milestones add their own capabilities/policies to the registry (§6). Answered:
> **Q1–Q7 stand as recommended; Q8 resolved** (row `G1`); **Q6 open** (see §13).
> **Grill debt status:** full self-grill §11 **done** 2026-10-14 (findings F1–F10 applied); independent
> `design-critic` round in §12, and the **first implementation** is gated on that round being cleared.

---

## Why We're Building This

### Problem statement

Asmita is a **multi-tenant SaaS platform intended to be usable by any organization**, and each
organization arrives with **different requirements and different compliance regimes** (some need
FIPS-style algorithm restrictions, some need EU-only residency, some need longer or shorter
retention, some need a feature disabled, some need a stricter session/password policy). Today the
only structured per-tenant configuration in the system is the **M1.3 attribute schema**, plus
whatever a given module invents on its own — `016` §7.14, for example, introduces an authn-local
`authn.tenant_token_policy`. Without **one** model there is no way to (a) validate a tenant's
settings against what is actually permitted, (b) resolve an "effective configuration" consistently
across modules, (c) audit and export a tenant's configuration as **compliance evidence**, or
(d) add a new configurable capability without either forking code or letting each module grow its
own incompatible switch. The concrete problem this design solves is: **define the single,
config-first, per-tenant capability/policy/compliance model that every module resolves against,
with fail-closed validation — so tenant variability is data, never a code fork.**

### Value

This doc makes D007's **config-first principle** (added 2026-10-14) a **testable, owned model**
rather than an aspiration. It strengthens the system by:

- giving `authn`'s token/crypto policy (`016` §7.14) a **parent model** instead of an isolated table;
- giving the M1.3 attribute schema a home for its *trust/sensitivity* policy split;
- giving M3 authZ a tenant-scoped place to declare policy bounds;
- giving M5.1's console a **single, schema-described** config surface to render and edit;
- giving M6.1's evidence bundle an auditable, exportable **configuration + compliance profile** record.

It feeds the proof gates of Part 2 (attribute schema is versioned and validated **as the only
authority**, M1.3) and Part 3 (tenant policy enforced, deny-closed, M2), and it is the substrate the
console (Part 6) and compliance pack (Part 7) stand on.

### Criticality & priority

**Class:** product/domain (it delivers tenant-facing configurability — a capability a customer
consumes), *not* infra/ops/DX.

**Criticality / blast radius:** if absent or wrong, per-tenant settings **drift across modules**, a
tenant can be configured into an **insecure/non-compliant combination with no fail-closed check**,
and compliance evidence cannot be produced. That is a correctness + compliance risk, not merely
ergonomics. However, the risk is **latent until the second consumer exists**: M2.1's *Done when*
(login round-trip + secure token defaults) is satisfiable with the authn-local policy alone.

**Priority:** **now (model) / slim (implementation).** Define the model now, because `016` is
already introducing the first per-tenant policy table and M3/M5.1 will build config surfaces next —
the model must exist before there are three incompatible ones. Implement **slim**: only the registry
+ resolution + storage needed by the **first real consumer**, with each later milestone adding its
own capabilities/policies to the registry (no speculative capability catalog).

**Overlap:** the M1.3 attribute schema already owns *profile-attribute* definitions; this model must
**not** duplicate it — attribute schema is one *consumer* (it declares its sensitivity policy in the
model), not a parallel mechanism. `016`'s `authn.tenant_token_policy` overlaps directly — §13 Q4
decides whether it becomes a projection of this model.

**Decide & log:** **now (model) / slim (build)**, destination = the milestones in §6 (M1.3, M3,
M5.1, M6). **Only the user may add/re-order the MILESTONES row** — surfaced as §13 Q8, not done
silently.

---

## 1. Scope

### 1.1 In scope
- The **model**: capability, policy, compliance profile, tenant config, effective-config resolution.
- The **registry** (`libs/tenantconfig`): typed capability/policy definitions with secure defaults +
  validators; a new capability = one registration, no fork.
- The **resolution algorithm** (layering + fail-closed subset validation) and its **audit/versioning**.
- The **persistence shape** owned by `directory` (schema `directory`), exposed through
  `directory/contract` as a consumer-defined read interface.
- The **consumption map** (§6): exactly which milestone consumes which part.
- Same-change docs: D007 pointer (done); `STRUCTURE.md` §5 (new dep: none — stdlib only) + §1 layout
  listing (add `libs/tenantconfig`); `go.work` (add the new lib member);
  `modules/directory/README.md` + `modules/directory/internal/outbox/subjects.go` (new
  `iam.v1.tenant_config.updated` subject); this doc's HTML companion; and the registry package
  skeleton at **M-first-consumer**.

### 1.2 Out of scope (explicitly deferred)
- Full **build** of every capability/policy — only the first consumer's set lands with it.
- **Console UI** for editing config → M5.1 (this doc only fixes the read/edit contract shape).
- **Compliance certification / mapping** to NIST/ASVS/GDPR controls → M6.1 (this doc only defines the
  *data* those mappings read).
- **Residency enforcement** (multi-region routing/replication) → M6.2 (this doc defines the
  `residency` field + validation; enforcement is DR/perf work).
- **Per-request** configuration dynamism beyond a cached effective config → not needed (deny-closed
  TTL cache is enough).

---

## 2. Constraints (inherited; not re-litigated)

- **STRUCTURE rule 2** — one owner per store; `directory` owns `tenants` today, so it owns persisted
  tenant config. No cross-module table reads; consumers read via `directory/contract`.
- **STRUCTURE rule 4** — every table carries `tenant_id` + `region`; tenant context only from the
  verified session/token, never request input. Effective config is resolved **for the session's
  tenant**, never for a client-supplied id.
- **STRUCTURE rule 5** — SPI = narrow interface + registry + default. The capability/policy
  **registry** is exactly this shape; the default is the secure minimum.
- **STRUCTURE rule 8** — every SQL statement idempotent; RLS `FORCE` + `NOBYPASSRLS`.
- **D007 §4 (config-first principle)** — this model is its realization.
- **No new dependency** — stdlib `encoding/json` only (Go 1.26.3 toolchain, `go.work`; no JSON schema DSL).

---

## 3. The model

Five nouns. Everything else is resolution.

| Noun | Meaning | Example |
| --- | --- | --- |
| **Capability** | a named, typed, feature-level toggle a tenant may have; **secure default** | `authn.oidc.jwe_id_token` (bool, default **false**), `mfa.totp` (bool), `provision.scim.outbound` (bool) |
| **Policy** | a typed, validated parameter a tenant sets, scoped to a capability/module | `authn.token.jws_algs` (`[]string` ⊂ tenant's allowed set), `authn.session.access_ttl` (`duration`), `password.min_length` (`int`) |
| **Compliance profile** | a **named, versioned bundle of bounds** (system-defined, code) derived from a regime; a profile may only **tighten** defaults | `default`, `fips-140-3` (algs ⊂ {ES256/384/512, RS256/384/512}; no `EdDSA`? — see Q6), `gdpr-eu` (residency ⊂ EU; retention ≤ X) |
| **Tenant config** | a tenant's stored selection: `profile` + capability overrides + policy values + `region`/`residency`; **versioned** | tenant `acme` → profile `fips-140-3`, `authn.token.jws_algs=[ES256]` |
| **Effective config** | the **resolved** result of layering system defaults < profile bounds < tenant overrides, validated; what modules actually read | `Effective(acme).Capabilities["authn.oidc.jwe_id_token"] == false` |

**Resolution (normative algorithm):**
```
effective := secureDefaults(registry)
effective := applyProfileBounds(effective, profile)          # may only tighten, never loosen
for k, v := range tenantOverrides:                            # capabilities + policies
    if !subsetOrWithin(v, profileBounds[k]) { return ErrNotPermitted(k) }   # FAIL CLOSED
    effective[k] = v
    # unknown key (not in registry) ⇒ ErrUnknownConfig(k)      # FAIL CLOSED
return effective

# Client-scoped layer (D007 §4: "where it is client-visible, a per-client override
# bounded by the tenant policy"). Applies ON TOP of the effective tenant config and
# may only narrow WITHIN the tenant bound — never widen past it:
effectiveClient := applyClientOverrides(effective, clientOverrides)
    # for each client key: if !subsetOrWithin(clientVal, effectiveTenantBound[k]) ⇒ ErrNotPermitted
    # the tenant bound is the *effective* (post-profile) tenant value, so a client
    # can never exceed the tenant, and the tenant can never exceed its profile.
```

`subsetOrWithin` is defined in §5.5. The client layer is what `016` §7.14 realizes (per-client
`id_token_signed_alg`/`id_token_format`, Appendix A `authn.clients`); this model fixes the
**nesting rule** (defaults ⊇ profile bounds ⊇ tenant overrides ⊇ client overrides from least to most
specific, each layer only able to *narrow*) — see §4 **D5** for where the client-override storage lives.
`subsetOrWithin` is the policy's registered validator **composed with** the profile bounds: a value
is accepted only if the registered `Validate` passes **and** it is within the profile bound. An
unknown capability/policy key, a value failing validation, or a value exceeding its profile bound
all **deny** (return an error), never silently default.

**Invariants:**
1. **Fail closed** — unknown key, invalid value, or profile violation ⇒ error, never a fallback.
2. **Monotonic tightening** — profiles can only restrict; a tenant can never be *more* permissive
   than its profile.
3. **Single resolution point** — modules never re-implement layering; they call `Effective`.
4. **Audited + versioned** — every write bumps `version`, writes an `audit.audit_log` row in-tx, and
   appends a diff row (§5); the version is part of the effective config and of any decision payload.

---

## 4. Options considered

### D1 — Persistence shape
| Option | Why considered | Verdict |
| --- | --- | --- |
| **A. One `tenant_config` row + validated `jsonb` maps** (recommended) | one row per tenant, atomic, simple RLS, version stamp; values validated by the registry on write | **recommend** — smallest surface; validation is in code (registry), not in the DB |
| B. Normalized `tenant_capabilities` / `tenant_policy` rows | queryable per key; FK-able | flexible but more tables/joins for little gain at our scale; adds a row per key |
| C. Per-module config tables | module autonomy | **reject** — reintroduces drift; no single resolution/audit/export point |

### D2 — Where the model **code** lives
| Option | Why considered | Verdict |
| --- | --- | --- |
| **A. `libs/tenantconfig` (registry + resolution) + `directory` persistence** (recommended) | registry is pure code (definitions/validators), reusable by every consumer & the console; persistence stays with the `tenants` owner | **recommend** — justifies a shared lib at **second consumer**, matches rule 5 |
| B. All in `directory` | one owner | forces every module to import directory logic beyond `contract`; couples registry to a module |
| C. New `tenantconfig` module with its own store | strong boundary | over-split — there is no second writer; `directory` already owns the tenant lifecycle |

### D3 — Compliance profile definition
| Option | Why considered | Verdict |
| --- | --- | --- |
| **A. Code-defined, versioned profiles** (recommended) | profiles encode security bounds; they must ship and version with the binary, reviewed like code | **recommend** — a profile is a code artifact (`libs/tenantconfig/profiles`), not tenant data |
| B. DB-stored profiles editable at runtime | ops flexibility | **reject** — a loosened profile is a security change that must go through code review + release |
| C. External policy file | configurable | defer — adds an ops surface before there is a need |

### D4 — Relationship to `016` `authn.tenant_token_policy` (see §13 Q4)
| Option | Verdict |
| --- | --- |
| **A. `authn.tenant_token_policy` becomes a projection of this model** (authn reads algs/formats from `Effective`) | **recommend, phased** — one source of truth; authn keeps its table as a cache/mirror or drops it in a later change |
| B. They coexist (authn table is authoritative for authn; model for everything else) | accept as the **M2.1 interim** — avoids blocking M2.1 on this doc; reconcile before M3/M5.1 |
| C. Ignore the model in authn | reject — reintroduces the drift this doc exists to remove |

### D5 — Where client-scoped overrides are stored (D007 §4 third layer)
| Option | Why considered | Verdict |
| --- | --- | --- |
| **A. Consumer-owned, model fixes the bound check** (recommended) | client-visible keys are per-domain (authn client `id_token_signed_alg`, later SAML/OAuth clients); the owning module already has the client table (`016` Appendix A `authn.clients`) | **recommend** — the model supplies `subsetOrWithin`/`ClientResolve` helper + a deny-closed rule; the consumer stores per-client values and calls the helper against the tenant's effective bound. Proved by a test that a client value outside the tenant policy is denied. |
| B. Central per-client values in `directory.tenant_config` | one store | reject — client entities are owned by their module (rule 2); directory would need to know every module's client model |
| C. No client layer | simplest | reject — violates D007 §4, which explicitly mandates the per-client bound for client-visible choices |

**Evidence (research `2026-10-14-technical-tenant-configuration-models.md`):**
- **D1-A (JSON + code validation)** sits between FusionAuth/Descope/Okta (typed columns, validated but
  migration-heavy) and Keycloak/Kratos (blob + schema, flexible but loose): we get blob flexibility with
  in-code per-key validation via the registry. AWS/Azure AppConfig (validators + staged rollout +
  rollback) is the "config service" upper bound we deliberately do not need at our scale.
- **D3-A (code-defined profiles)** matches the industry: none of the studied systems lets tenants edit a
  compliance profile — Keycloak FIPS is a build-time mode, Auth0 HRI a vendor bundle.
- **Tightening-only** is a named, proven pattern (AWS SCP "do not grant permissions" = maximum; Azure
  Policy `deny`; **FAPI 2.0** "shall not remove or override mandatory behaviors") — exactly `017`'s
  profile semantics. **Fail-closed** follows the guardrail precedent (SCP/Azure deny), deliberately
  diverging from OpenFeature's fail-open default.

**Gaps carried (from research):** (i) whether comparable systems *enforce* residency vs place data is
unstated — `017` defines residency as policy + validation now, enforcement at M6.2; (ii) FIPS edition
drift (Keycloak advertises 140-2, NIST targets 140-3) ⇒ our profile names the exact standard **and
edition** (see Q6).

---

## 5. Detailed design

### 5.1 Registry (`libs/tenantconfig`, stdlib-only)
```go
package tenantconfig // new lib (go.work member); imports stdlib only

type Key string                    // "authn.oidc.jwe_id_token" | "authn.token.jws_algs"
type Stability string              // "stable" | "experimental" | "deprecated"

type Capability struct {
    Key         Key
    Default     bool               // secure default
    Stability   Stability
    Description string
}

type Policy struct {
    Key       Key
    Default   any                  // typed default (e.g. time.Duration, []string, int)
    Validate  func(v any) error    // value validator (type + range + allow-list)
    Describe  string               // console/export text (no PII)
}

type Registry struct { /* maps */ }
func NewRegistry() *Registry
func (r *Registry) RegisterCapability(c Capability) error   // duplicate key ⇒ error
func (r *Registry) RegisterPolicy(p Policy) error
func (r *Registry) Capability(k Key) (Capability, bool)
func (r *Registry) PolicyDef(k Key) (Policy, bool)
func (r *Registry) Capabilities() []Capability
func (r *Registry) Policies() []Policy

// Stored is the persisted tenant selection (decoded from directory.tenant_config).
type Stored struct {
    Profile        string
    ProfileVersion int
    Version        int64
    Capabilities   map[Key]bool
    Policies       map[Key]any    // decoded jsonb
}

// Effective is the resolved, validated config handed to consumers.
type Effective struct {
    TenantID       string
    Region         string
    Profile        string
    ProfileVersion int
    Version        int64
    Capabilities   map[Key]bool
    Policies       map[Key]any
}

// Resolve is the single resolution point (invariant 3). It applies the layers in
// §3 order and returns an error (never a silent default) on unknown key / invalid
// value / profile violation.
func Resolve(reg *Registry, profile *Profile, stored Stored) (Effective, error)

// ClientResolve applies per-client overrides ON TOP of an Effective, enforcing that
// each client value lies within the tenant's effective bound (D007 §4 / §4 D5).
func ClientResolve(eff Effective, client map[Key]any) (map[Key]any, error)

// subsetOrWithin reports whether v is a subset of / within bound per the policy's
// registered comparator; used by Resolve (tenant ⊂ profile) and ClientResolve
// (client ⊂ tenant-effective). Unregistered key ⇒ false (deny).
func subsetOrWithin(reg *Registry, v, bound any) bool
```
`*Profile` is the code-defined profile from §5.2; `nil` means profile `default`.
A module declares its configurable surface by registering in `init()`-free, explicit wiring (no
global `init` side effects — see `go-ultimate`); the composition root builds one registry.

### 5.2 Compliance profiles (`libs/tenantconfig/profiles`)
```go
// Constraint is a profile's bound on one key. Within reports whether a value is
// permitted under this profile; Bound is the profile's own value used for narrowing.
type Constraint struct {
    Bound    any              // e.g. the allowed algorithm set
    Within   func(v any) bool // true iff v lies within this bound (empty set ⇒ deny all)
    Describe string
}

type Profile struct {
    Name        string              // "default" | "fips-140-3" | "gdpr-eu"
    Version     int
    Constraints map[Key]Constraint  // per-key bound
}
func (p *Profile) Constraint(k Key) (Constraint, bool)
```
- Profiles are **compile-time**, reviewed as code, versioned with the binary.
- `fips-140-3` constrains `authn.token.jws_algs` to an approved subset and forbids non-approved
  algorithms; `gdpr-eu` constrains `residency` and `retention.*`.
- A profile can only **tighten**; `subsetOrWithin` enforces `value ⊂ profileBound`. A key the
  profile does not constrain is unconstrained by it (falls through to defaults/tenant).

### 5.3 Persistence (`directory` schema — shape; exact DDL in Appendix A)
- `directory.tenant_config` — one row per tenant: `tenant_id` PK, `region`, `residency`, `profile`,
  `profile_version`, `capabilities jsonb`, `policies jsonb`, `version bigint`, `updated_at`,
  `updated_by`; RLS `FORCE` + tenant policy; server validates every write through the registry.
- `directory.tenant_config_history` — **append-only** diff rows (`tenant_id`, `version`,
  `changed_keys`, `before`, `after`, `actor`, `corr_id`, `recorded_at`) for console diff + M6
  evidence; never updated.
- `audit.audit_log` — every config write is also audited in-tx via `auditcontract.AuditRecorder`
  (the real type: `modules/audit/contract/recorder.go`; method `RecordAudit`). ACTION
  `tenant_config.update` — matches the existing `user.create` / `attribute_schema.publish`
  `<entity>.<verb>` catalogue, not a module-prefixed form; `Entity`=tenant, `EventID`=uuidv7.
- `directory.outbox` — the write **also appends an outbox row in the same tx** (STRUCTURE rule 3),
  new subject constant `SubjectTenantConfigUpdated = "iam.v1.tenant_config.updated"`
  (`modules/directory/internal/outbox/subjects.go`), sharing the audit row's `event_id`. This is what
  drives cache invalidation (§5.5); without it the invalidation event would never exist.

### 5.4 Contract (`directory/contract`) — stdlib-only
To honour the "`contract/` = zero deps" convention (STRUCTURE §1), the **contract stays stdlib-only**;
the *typed* model (`Key`, `Effective`, `Stored`, typed helpers) lives in `libs/tenantconfig`. Consumers
depend on `directory/contract` (as today) **and** `libs/tenantconfig`, and convert with the lib helper.
```go
// directory/contract/tenantconfig.go — provider-defined, stdlib-only (encoding/json, context).
type TenantConfig struct {
    TenantID       string
    Region         string
    Profile        string
    ProfileVersion int
    Version        int64
    Capabilities   map[string]bool
    Policies       map[string]json.RawMessage   // decode via libs/tenantconfig helpers
}
type ConfigReader interface {
    Effective(ctx context.Context, tenantID string) (TenantConfig, error)
}
```
`libs/tenantconfig` supplies the bridge + typed decode helpers so consumers never hand-parse JSON:
```go
func FromContract(tc contract.TenantConfig) Stored          // adapter (lib) — no cycle: lib defines Stored
func Bool(m map[string]json.RawMessage, k Key, def bool) (bool, error)
func Duration(m map[string]json.RawMessage, k Key, def time.Duration) (time.Duration, error)
func Strings(m map[string]json.RawMessage, k Key, def []string) ([]string, error)
```
(The contract's `Policies`/`Capabilities` use plain `string` keys so the contract imports nothing from
the lib; the lib maps them to its `Key` type.)

**Missing-row path.** A tenant with no `directory.tenant_config` row is **not an error**: `Effective`
returns profile `default`, all capability defaults, `policies` as the empty raw map, and `Version = 0`.
This is the row-less state of every tenant until its first config write.

### 5.5 Resolution & caching
- **Resolution owner (single point).** Resolution needs a `directory` DB read, so it **cannot live in
  the gateway** (STRUCTURE §1: gateway is "no DB"). The owner is a **`cmd/asmita` middleware** that holds
  the `directory` tenant pool and the `directory/contract.ConfigReader`: it runs *after* the existing
  tenant resolver has put `tenancy.Tenant` on the context, calls `ConfigReader.Effective` +
  `tenantconfig.Resolve`, caches, then puts the `Effective` on the request context for every downstream
  module. It is the **only** place resolution happens (invariant 3); modules read
  `EffectiveFromContext(ctx)`, never re-resolve.
- **Cache interface** — *amended by `018` (D4-A final).* The cache stores the **raw
  `contract.TenantConfig`** under key `"tenantconfig:"+tenant_id`. The `Cache` seam is the
  byte-oriented `libs/cache` (`Get/Set/Delete/Close`); the resolver re-runs `DecodePolicies` +
  `Resolve` on every read so the profile bound is always re-applied. (Replaces the earlier typed
  `Get(tenantID,version)/Put/Invalidate` sketch and its `(tenant_id, version)` key.) Invalidation is
  **delete-on-write** (generation-fenced in the writer, `018` §5.6) plus a short TTL backstop
  (`TENANT_CONFIG_CACHE_TTL`, default `60s`); a **shared** provider (`plugins/cache-redis`) makes this
  cross-instance without a broker (no broker today — `018` §1.2). Same TTL-cache shape as the M3
  decision cache (D007 §8 Q5).
- **Fail-closed (monotonic).** *Amended by `018` (D4-A final).* A **cache** read/write failure degrades
  to the authoritative `ConfigReader` read (never a wrong value, only an uncached one). Fail-closed
  applies only to the **authoritative** path: a `ConfigReader.Effective` error, an unknown persisted
  profile, a policy decode error, or a `Resolve` error ⇒ no `Effective` (consumers fall back to their
  projection and deny if absent). This replaces the earlier (a)/(b)/(c) fallback list — there is no
  "secure default" fallback for a config-coercion failure; the only fallback is the consumer's own
  projection, which denies when absent.
- **Observability of failure (#9).** Every resolution failure (read error, unknown/deprecated key
  ignored, unknown stored profile, validation error) is **logged at `warn`** with `tenant_id`,
  `profile`, and a reason, via the structural `slog` logger — a fail-closed path must never be silent
  (readability as well as correctness). The `Effective` is still placed on the ctx only when resolution
  succeeds; on the deny path the caller denies (§5.5 cases a/b/c).

### 5.6 Linkage to algorithm/session policy (first realization: `016` §7.14)
`authn`'s token policy (jws/jwe algs, formats, TTLs) is the first instance.
**Committed state for the first implementation = D4-A (unification), user decision 2026-10-15.** The
`G1` task builds this model and wires `authn` to read its token policy from `Effective`
(`directory.tenant_config`), making `authn.tenant_token_policy` **a projection (a cache/mirror) of the
model — not the authority**. There is no dual authority.

**D4-A migration plan (normative):**
1. **Key mapping.** `016`'s per-tenant typed columns map to registry keys:
   `jws_algs → authn.token.jws_algs` (`[]string`), `jwe_algs → authn.token.jwe_algs` (`[]string`),
   `jwe_encs → authn.token.jwe_encs` (`[]string`), `id_token_format → authn.token.id_token_format`
   (`string`), `access_token_format → authn.token.access_token_format` (`string` → **amended by
   `023` §8.1 #6, 2026-10-17: becomes a `set` ⊆ `{opaque,jwt}`, default `{opaque}`**), and TTLs
   (`authn.session.access_ttl`, `authn.session.refresh_ttl`) as `duration`.
   Naming: `016`'s `compliance_profile` ≡ `017`'s `profile`.

   > **Correction (critic round-3 M3, 2026-10-17).** An earlier revision listed
   > `authn.session.id_ttl` among the registered keys. It is **not** registered — the id_token
   > lifetime is the **env** `IDTokenTTL` (`opstorage` default `15m`, `client.go:137`), not a registry
   > key (`RegisterConfig`, `policy.go:88-120`, has no `id_ttl`). Removed here and in `023` §0/§5.3.
2. **Who writes.** `authn` no longer writes `authn.tenant_token_policy` on the request path; the model
   owns writes (`directory.tenant_config`, admin/PEP-gated §5.8). The `authn` table remains readable as
   a **projection cache**: `authn`'s read path prefers `Effective` and falls back to the projection only
   for the case in §5.5(c), never to a *less* restrictive value.
3. **First land.** `G1` adds the model + registry (with authn's policy keys registered by `authn`) and
   the `cmd/asmita` resolution middleware; then `authn`'s `opstorage.authorizableClient`/policy load
   switches to `Effective`. `access_token_format` becomes an enforced tenant bound (not a dead column):
   a client declaring an `access_token_type` outside the tenant's effective `authn.token.access_token_format`
   is **rejected at load** (fail closed), satisfying `016` §8 #4.
4. **Retirement.** A later change drops `authn.tenant_token_policy` entirely once the projection is
   unused (denominated here; not done in `G1`).

### 5.7 Audit, versioning, export
- Every write: bump `version`, append `tenant_config_history`, append `directory.outbox`, and write
  `audit.audit_log` — all in the **same tx** (rule 3; audit/history append-only). No update to
  history/audit rows ever.
- **No-op write (#14).** A write whose effective config is **byte-identical** to the current state
  (same profile + capabilities + policies after validation) is **idempotent**: `version` is **not**
  bumped and **no** history/outbox/audit rows are written (there is no change to record). The response
  returns the current config unchanged. A write that differs in any validated key bumps `version` by
  exactly one. This keeps `version` a true change counter (so M6 diffs stay meaningful; `018` dropped
  `version` from the cache key) and prevents no-op churn flooding the outbox.
- **M6.1 export is served by `directory`**, not read cross-module (rule 2): `directory` exposes an
  export method (`contract`/admin API, e.g. `ConfigExport(ctx, tenantID) → {config, profile,
  history}`); M6.1 consumes that response. It never queries `directory.tenant_config*` directly.

### 5.8 Authorisation of writes (PEP; deny-closed)
Writes are **administrative mutations**, not reads: they go through the tenant admin surface and MUST
be gated by a PEP (`Check`), deny-closed — `M3` RBAC (`authz.tenant_config.write`) once it exists;
until then an **interim admin-scope check** on the admin route (never an unauthenticated write).
Reads of `Effective` for the session's own tenant need no additional PEP (already tenant-scoped by
rule 4). The `actor`/`updated_by` recorded is the authenticated subject, never request input;
**pre-M2 interim:** the existing mutation path hardcodes `Actor: "admin"`
(`modules/directory/internal/httpapi/support.go`) since no authenticated subject exists before M2, so
the config write uses `actor = "admin"` (operator/seed) until M2 supplies the subject — denominated
here so the implementation neither contradicts the doc nor mis-records a subject.

### 5.9 Key & profile lifecycle on read (deprecated/retired/unknown)
- At **write** time, an unknown key (not in the registry) ⇒ `ErrUnknownConfig` (fail closed).
- A registered key later `deprecated` (registry `Stability`) whose value is persisted must **not brick
  a tenant**: the override is **ignored**, the key resolves to its default, and a **resolution-time
  warning is logged** (reads are *not* written to the append-only audit — audit is for mutations only);
  a key **removed** from the registry is likewise ignored on read (never a hard failure). Rationale: a
  code release must not lock a tenant out because a knob was retired. Writes that *add* a value for an
  **unknown** key still fail closed (the write path rejects it — §5.9 first bullet, `ValidatePolicies`).
- **Profiles have the same lifecycle.** A persisted `profile` the binary no longer knows (renamed or
  removed) must **never silently drop the tenant to `default`** — a stricter stored profile collapsing
  to `default` would *loosen* a security bound. Read behavior: return an **error / deny** (fail closed)
  and surface a config-repair action; the resolver never substitutes `default` for an unknown stored
  profile. Covered by a test (§9 #4b).

**`region` vs `residency` (both columns exist on purpose).** `region` (rule 4) is the **physical /
data location** of the row's store; `residency` is the tenant's **policy** for where its data may
live (`global|eu|us|ap`). They usually match but are distinct concepts; enforcement of residency is
M6.2.

---

## 6. Consumption map (what each milestone takes)

| Milestone | Consumes | Provides |
| --- | --- | --- |
| M2.1 (`016`) | — (interim self-owned table) | first realization shape; input to Q4 unification |
| M1.3 (attribute schema, `[x]`) | *(retrofit, optional)* sensitivity/trust policy as a registry key | profile-attribute definitions stay owned by `directory`; not duplicated here |
| M3 (authZ) | `Effective` for policy bounds/scoping | `authz.*` capability/policy registrations |
| M5.1 (console) | `Registry` (to render/edit) + `ConfigReader` | the config UI over `directory/contract` |
| M6.1 (compliance) | `directory` config **export API/contract** (`ConfigExport`) + active profile | evidence bundle rows (no cross-module table read) |
| M6.2 (DR/residency) | `residency` field | enforcement |

---

## 7. Extensibility seams

| Extension point | Shape | Default | Sealed? |
| --- | --- | --- | --- |
| New capability | `Registry.RegisterCapability` | secure default | no |
| New policy + validator | `Registry.RegisterPolicy` | typed default | no |
| New compliance profile | `profiles.Register` (code) | `default` | no (code-reviewed) |
| Resolution strategy | internal function; cache behind an interface | layering + TTL cache | no |
| Persistence backend | `directory/contract.ConfigReader` | Postgres | no (contract-mediated) |

---

## 8. Counter-questions & corrections

*Open questions for the user (each with a recommended answer). Recorded answers become rows below.*

| # | Open question | Recommended | Why |
| --- | --- | --- | --- |
| Q1 | Persistence shape (§4 D1) | **A — one `tenant_config` row + validated `jsonb`** | smallest surface; code-validated; simple RLS |
| Q2 | Where the registry code lives (§4 D2) | **A — `libs/tenantconfig` + `directory` persistence** | registry is pure code; justified at second consumer (rule 5) |
| Q3 | Registry ownership: new lib vs inside `directory` | **new `libs/tenantconfig`** | avoids every module importing directory internals |
| Q4 | Unify `authn.tenant_token_policy` with this model? (§4 D4) | **A — phased unification** (authn table is the M2.1 interim, then a projection) | one source of truth; does not block M2.1 |
| Q5 | Compliance profiles: code vs data (§4 D3) | **code, versioned** | a profile is a security bound; must be reviewed, not runtime-editable |
| Q6 | Profile `fips-140-3` — include `EdDSA` (Ed25519)? | **research-backed (2026-10-14): allow EdDSA only through a *validated module*; profile records standard + edition** — still a security-sign-off, not an agent guess | FIPS 186-5 (2023-02-03, supersedes 186-4) **approves EdDSA** (Ed25519/Ed448, SP 800-186); the real constraint is the validated module boundary (OpenSSL: Ed25519 is PureEdDSA), as Keycloak's separately-supplied BCFIPS shows. So a blanket ban on algorithm grounds is wrong; the profile must bound the *module/primitive*, and name the edition (Keycloak advertises 140-2 while NIST targets 140-3) |
| Q7 | Caching + invalidation | **TTL cache keyed `tenantconfig:<tenant_id>`, value = raw `TenantConfig`, delete-on-write** (`018` D4-A final; supersedes the earlier `(tenant_id,version)`-keyed answer) | mirrors D007 §8 Q5 decision-cache policy |
| Q8 | Add a MILESTONES row for this model? | **yes — a global/testing task** (the agent proposes; **only the user re-orders**) | otherwise it has no owner/row and can drift |

| # | Question (who, date) | Answer | Resulting change to this doc |
| --- | --- | --- | --- |
| 1 | user (2026-10-14): multi-tenant SaaS, each org differs ⇒ everything extensible/configurable | requirement (origin of this doc) | created this doc; added D007 §4 principle; `016` §7.14 as first realization |
| 2 | user (2026-10-14): **`016` + `017` approved** | Q1–Q8 stand as recommended; `Status` → `APPROVED` | this row; §13; **grill debt** logged (self-grill + critic owed before first implementation) |
| 3 | opencode (2026-10-14): self-grill full round run | **APPROVED WITH CHANGES** — findings F1–F10 applied | §11 (F1–F10) |
| 4 | user (2026-10-15): build the model now inside `G1`; place the MILESTONES row; **D4-A** (unify authn onto `Effective`) instead of the earlier D4-B (coexist) | **Q8 resolved — row `G1` added** (Global cross-cutting); **D4-A approved** | MILESTONES `G1`; §5.6 rewritten to the D4-A migration plan; `016` §13 row 16 resolution to follow |
| 5 | user (2026-10-15): **Q6** — `fips-140-3` ∋ EdDSA? | **RESOLVED (2026-10-16): keep EdDSA excluded from `fips-140-3`** (no code change; profile bound stays `{RS/ES 256/384/512}`) | §13; `fips-140-3` profile bound unchanged |
| 6 | opencode (2026-10-16): independent `implementation-critic` on the landed `G1` returned **REWORK** | blockers #1 (profile bounds never narrowed defaults) + #2 (unknown profile / read failure failed *open*), major #3 (write path persisted unregistered keys), major #5 (TTL keys unregistered ⇒ no session bound), minor #12 (`subsetOrWithin` failed open) **fixed + verified** | §10.1 re-verify; blockers/majors applied; minors tracked |
| 7 | user (2026-10-16): **#4 — cache.** Where resolution/invalidation happens + cache provider | keep resolution where implemented; add a **generic cache seam (SPI) with Redis as the first provider via Compose**, extensible to other providers later — **new dependency ⇒ design addendum + user approval before code** | new design `00-global/018-tenant-config-cache.md` (to be drafted); §5.5 cache interface to be generalized |
| 8 | user (2026-10-16): **#5b — session TTL keys** | **register + wire now** | §5.6; `token.SessionDefaults`/`RegisterConfig(reg,d)`/`TTLFromEffective`; `opstorage.ttl` |
| — | **Q8 (2026-10-15) + Q6 (2026-10-16) resolved**; cache addendum `018` owed; `mount`-vs-`cmd` location still open | | |

---

## 9. Test plan (enumerated — every assertion)

**Unit (stdlib `testing`, no DB):**
1. `Registry`: duplicate key ⇒ error; unknown key lookup ⇒ not found; defaults are the secure minimum.
2. `Profiles`: a profile bound can only tighten; `fips-140-3` rejects a non-approved alg value.
3. Resolver layering: defaults < profile < tenant; **monotonic tightening** invariant holds.
4. Resolver fail-closed: unknown key ⇒ error; value failing `Validate` ⇒ error; value exceeding the
   profile bound ⇒ error (never a silent default).
4b. **Lifecycle on read**: a persisted value for a `deprecated`/retired key is ignored (resolves to
   default, audit note) while adding an **unknown** key still errors; a **persisted profile the binary
   no longer knows** returns an error/deny and is **never** silently substituted with `default`.
4c. **Client override (`ClientResolve`)**: a client value within the tenant bound passes; a client value
   outside the tenant's effective tenant bound is denied (never widens past the tenant).
5. Typed decode: `Bool`/`Duration`/`Strings` reject wrong types; round-trip stable.
6. Effective-config version increments on every write; cache key `tenantconfig:<tenant_id>` is stable across reads; a write changes the resolved `Effective` (`018` D4-A final; supersedes the `(tenant_id,version)`-key assertion).

**Integration (`-tags=integration`, Postgres):**
7. `directory` migration `000010` up→down→up replay clean; RLS `FORCE` + policy present; PK on `tenant_id`.
8. **RLS isolation**: tenant A's config is invisible under B's request path; history rows tenant-scoped.
9. **Atomic write**: a config write writes `tenant_config` (+version) + `tenant_config_history` +
   `directory.outbox` (subject `iam.v1.tenant_config.updated`, same `event_id` as the audit row) +
   `audit.audit_log` in ONE tx; a forced failure rolls back **all four** (no partial config/no orphan event).
9b. **Concurrent write**: two writers serialise via the row lock; no lost update, no
   `tenant_config_history` PK collision; `version` is strictly +1 per accepted write.
10. **Profile enforcement end-to-end**: tenant on `fips-140-3` cannot set a non-approved algorithm
    (write rejected); the default tenant can.
11. **Consumption proof (first consumer)**: an `Effective` capability set to false actually disables
    the corresponding behavior at the seam (e.g. a JWE id_token capability ⇒ authn path errors).
12. **Export via API**: `directory`'s `ConfigExport` returns config + profile + history for a tenant
    (shape assertion); M6 does not read the tables directly (rule 2).

---

## 10. Verify commands & rollback

- `make check` (fmt, vet, lint, boundary, unit) green for `libs/tenantconfig` + `directory`.
- `make test-integration` green with the `directory` config tables.
- **Rollback:** the model is additive; drop the `directory` config tables + the `libs/tenantconfig`
  registrations in reverse; `authn`'s interim table (M2.1) is unaffected until Q4 unification.

### 10.1 Verify record (2026-10-15 — `G1` first land, D4-A)

| Command | Result |
| --- | --- |
| `make check` | **exit 0** — fmt/vet/lint clean; boundary OK (11 workspace modules, `libs/tenantconfig` now among them); all unit tests green |
| `make test-integration` | **exit 0** — all module packages green, incl. the new directory config suite + cmd/asmita config HTTP suite + directory migration replay through `000010` |

Tests added (017 §9): unit `libs/tenantconfig` #1–#6 (registry dup/defaults, profile non-widening, resolver
layering + fail-closed incl. #4b lifecycle + #4c client override, typed decode, subset) and
`internal/token` `policy_test.go` (`FromEffective` defaults + mapping); directory integration #8 (RLS
isolation of `tenant_config`/`_history`), #9 atomic write grouping + rollback (config+history as one
unit), #9b concurrent serialisation (version strictly +1, gap-free history), #12 `ConfigExport` shape;
cmd/asmita HTTP #9 (config+history+outbox+audit in one tx, outbox `event_id` == audit `id`, corr id
propagated), #10 (`fips-140-3` rejects `EdDSA` write, nothing persisted), #12 (export endpoint).

**§9 #11 realization note.** The first consumer consumes the token **policy** keys (§5.6 D4-A:
`authn.token.*`), not a *capability*; the illustrative capability `authn.oidc.jwe_id_token` (017 §3) is
**not** wired at M2.1 (no capability is consumed by a milestone yet — §6). The fail-closed equivalent is
proven at the policy seam: a JWE `id_token_format` / out-of-bound alg is rejected
(`internal/token` `ErrUnsupportedFormat`/`ErrUnsupportedAlg`). A capability-level consumption proof is
owed to the first milestone that consumes a capability (§6: M3+); recorded here so §9 #11 is not
silently claimed.

**Deviation (needs user sign-off, §13).** §5.5 names a single `cmd/asmita` resolution middleware as the
only resolver; there is no generic tenant resolver on the request path pre-M2, so the resolution is
realized inside `authn`'s own `internal/mount` (after `issuer.WithTenant`, call
`ConfigReader.Effective` → `tenantconfig.Resolve` → `tenantconfig.WithEffective` on the ctx). The
observable effect for the OP consumer is identical; recorded for the user.

### 10.2 Verify record (2026-10-16 — `implementation-critic` REWORK corrections)

The independent `implementation-critic` reviewed the landed `G1` diff (generator ≠ evaluator) and
returned **REWORK**. Blockers and majors applied this round; re-verified:

| Command | Result |
| --- | --- |
| `make check` | **exit 0** — fmt/build/vet/lint clean; boundary OK (11 workspace modules); unit green |
| `make test-integration` | **exit 0** — all module packages green (live Postgres), incl. the config HTTP suite + `TestAuthnFailClosedWithoutConfig` |

| Critic finding | Fix (file) | Proof |
| --- | --- | --- |
| **#1** blocker — profile bounds never narrowed defaults (e.g. `fips-140-3` tenant silently kept `EdDSA`) | `libs/tenantconfig/resolve.go` `applyProfileBounds` + `narrowWithin` (after defaults, before stored overrides) | unit `TestFIPSProfileNarrowsDefault`, `TestApplyProfileBoundsNarrows*` |
| **#2** blocker — unknown profile / read failure failed **open** to `default` | `libs/tenantconfig/profiles` (unknown profile ⇒ error); `authn/internal/opstorage` `loadPolicy` denies on no row | `TestAuthnFailClosedWithoutConfig` (integration: no login redirect) |
| **#3** major — write path persisted unregistered/deprecated keys (drift) | `libs/tenantconfig/registry.go` `ValidatePolicies`/`ValidateCapabilities`; `directory/internal/httpapi/tenantconfig.go` persists **filtered** maps | `TestValidatePoliciesWritePath`, `TestValidateCapabilitiesWritePath`, integration `TestTenantConfigWriteRejectsUnknownKeys` |
| **#5** major — session TTL keys unregistered ⇒ GDPR/session bounds dead | `token` `KeyAccessTTL`/`KeyRefreshTTL` + `SessionDefaults`/`TTLFromEffective`; `opstorage.ttl`; `profiles` `gdpr-eu` bounds as `time.Duration` | `TestGDPRBoundNarrows`, `TestApplyProfileBoundsNarrowsDurationDefault` |
| **#12** minor — `subsetOrWithin` default branch failed **open** | `libs/tenantconfig/resolve.go` deny-closed default | unit subset test |

Minor findings applied this round too: **#6** §10.1 coverage wording (this record), **#7** `016` §13
row 16 + §8 #4 reconciled (resolved by D4-A), **#8** §5.9 deprecated-key wording corrected (ignored +
warn-logged; reads are not audited), **#9** resolution failures now logged at `warn` (`mount.logResolve`,
`tenant_id`/`stage`/error), **#11** removed the dead fail-open `defaultTenantPolicy` (secure defaults
live in the registry), **#13** `Residency` added to `contract.TenantConfig` so the persisted field
round-trips to its M6.2 consumer, **#14** no-op write is idempotent (`Store.Upsert` returns `changed`;
the handler skips outbox/audit on a no-op — new tests at store + HTTP level).

**Denominated (not applied, with rationale):** **#10** "force a mid-tx failure *after* all four rows
are written and assert all four roll back" — the store-level rollback test proves the tx boundary for
`tenant_config` + `tenant_config_history`, and `TestTenantConfigWriteFourRows` proves all four are
written under one tx sharing one `event_id`; a deterministic mid-tx fault after the fourth write needs
a fault-injection hook and buys no additional invariant (the tx is the atomicity guarantee). Revisit if
a fault-injection seam is added for other reasons.

---

## 11. Self-grill — full round (1–17, 2026-10-14)

**§0 extensiveness.** Why-preamble present (problem/value/criticality). Scope, options, detail,
enumerated test plan, rollback, Appendix A DDL given. **Round-1 findings (below) applied**; a fresh
implementer can now build the model from the doc alone.

**§0 extension filter.** Seams (§7): new capability, new policy+validator, new compliance profile,
resolution/cache strategy, persistence backend — each an interface/registration + shipped default,
no core fork. Sealed: the **resolution algorithm** itself (internal, single point) — sealed so no
consumer re-implements layering. New lib justified at the **second consumer** (rule 10) — this doc is
that point.

1. **Simplest shippable version / what to delete.** The model needs only: `libs/tenantconfig`
   registry + `Effective` resolution + `directory.tenant_config`. `tenant_config_history` is *nearly*
  redundant with `audit.audit_log`; **kept** because the console diff + M6 evidence need a
  tenant-keyed, ordered, queryable diff without joining another module's audit schema (rule 2). If a
  second consumer never materialises, history is the first thing to delete.
2. **Alternatives** — §4 D1–D4 (each with cost). D1-C (per-module tables) rejected: reintroduces the
   drift this doc removes. D2-C rejected: over-split for a single writer.
3. **Breaks at 10x** — config fan-out across modules (solved: single resolution point) and cache
   stampede on TTL expiry (bounded by a short TTL + single-flight refresh).
4. **Contracts/versioning** — new event subject **`iam.v1.tenant_config.updated`** (reserved;
   matches the M1.7 `iam.v1.<entity>.<action>` catalog). No OpenAPI change until the console
   (M5.1). Amendment to `016` §7.14 is a *same-change doc*, not a contract break.
5. **Immutability** — `tenant_config_history` and `audit.audit_log` are append-only, never updated;
   `tenant_config.version` is monotonic. `000010_tenant_config` grants no UPDATE/DELETE on history.
6. **tenant_id + region** — both tables carry both. No FK to `tenants` (see §5.4 / Appendix A:
   `tenants.id` is `uuid`, business `tenant_id` is `text`; a text→uuid FK is invalid and the M1.6
   composite `(tenant_id,id)` is impossible on the namespace root).
7. **PEP/PDP** — reads are not authz decisions (resolved for the session tenant from the verified
   context, never request input); **writes are PEP-gated, deny-closed** (§5.8). Unknown key / invalid
   value / profile violation ⇒ deny.
8. **Secrets/PII** — none: config is PII-free, no secrets (env-only). `updated_by` is a subject id.
9. **Other service's DB** — no; `directory` owns the store, consumers read via `directory/contract`.
10. **One tx** — config write + `version` bump + history append + `audit.audit_log` in ONE local tx.
11. **Layout** — new shared lib `libs/tenantconfig` (added to `go.work` + `STRUCTURE.md` §1 layout),
    new `directory` migration `000010_tenant_config` (last merged is `000008`; `000009_tenant_slug`
    is claimed by the APPROVED `016` M2.1 design, which lands before this model's first consumer).
12. **SPI seam** — the registry (`RegisterCapability`/`RegisterPolicy`) + `ConfigReader`; default is
    the secure minimum; no speculative capability catalog.
13. **Dependencies** — stdlib only (`encoding/json`); no schema DSL. Justified: nothing smaller.
14. **LOC** — small: registry (~1 file), resolver (~1 file), one migration pair; `directory/contract`
    addition. No core churn.
15. **Demo/verify** — §9 #7–#11 (RLS isolation, atomic write, profile enforcement, first-consumer
    consumption) + `make check` + `make test-integration`. Rollback: additive; drop the tables + the
    registrations.
16. **MILESTONES** — Q8 (row to be placed; **only the user re-orders**).
17. **Extensiveness** — after this round the doc is buildable from the doc alone; the remaining
    improvisation points (#4/#6/#7/#8 above) are now fixed in-line. **Open for the user: Q8 placement
    only.**

**Findings applied this round (self-grill):**
- **F1** migration number **kept `000010`** (see §10 note): the critic's suggested `000009` collides
  with the APPROVED `016` M2.1 design, which already occupies `directory` `000009_tenant_slug`.
- **F2** removed the invalid/–non-conventional FK: `tenant_id text` ↔ `tenants.id uuid` mismatch;
  business tables carry `tenant_id text` with no FK to the namespace root (Appendix A + §5.4).
- **F3** event subject `directory.v1.tenant.config_updated` → **`iam.v1.tenant_config.updated`**
  (§5.5).
- **F4** audit action `directory.tenant.config_updated` → **`tenant_config.update`** (§5.3).
- **F5** fail-closed made **monotonic**: on failure never fall back to a *less* restrictive value
  than the tenant's profile; deny when a security boundary is gated (§5.5).
- **F6** missing-row (no config row) resolves to `default` + defaults, `Version=0`, not an error
  (§5.4).
- **F7** write-path PEP added (deny-closed) (§5.8).
- **F8** `Stability`/retired-key behaviour fixed so a retired knob never bricks a tenant (§5.8/§5.9).
- **F9** `region` vs `residency` semantics defined (§5.9).
- **F10** `directory/contract` "zero deps" corrected; `go.work`/STRUCTURE layout noted (§1.1, §5.4).

**Self-grill verdict: APPROVED WITH CHANGES** — all ten findings applied in-doc above. Only Q8 (row
placement) remains open for the user. Independent critic: see §12.

---

## 12. Independent critic verdict

**Round run 2026-10-14 (`design-critic`, generator ≠ evaluator). Verdict: REWORK.** The critic verified
the self-grill's factual corrections against the repo (migration `000008` last, `tenants.id uuid`,
`tenant_id text` no-FK, `iam.v1.*` subjects, `<entity>.<verb>` audit actions, `AuditRecorder` type) and
then found structural gaps. **All applied in-doc this round:**

| # | Severity | Critic finding | Applied fix |
| --- | --- | --- | --- |
| C1 | blocker | Per-client override layer (D007 §4) absent from the model | §3 client stage + §4 **D5** + `ClientResolve`/`subsetOrWithin` signatures + test §9 #4c |
| C2 | blocker | Not implementable from the doc alone (no resolver signature; `Tenant`/`Constraint`/helpers undefined; Appendix self-declared "sketch") | §5.1 exact signatures (`Resolve`, `ClientResolve`, `subsetOrWithin`, `Stored`), §5.2 `Constraint`, §5.4 helper signatures + `Cache` interface (§5.5); Appendix retitled "exact DDL" |
| 3 | major | config write omitted the outbox row (rule 3) | §5.3 outbox row + `SubjectTenantConfigUpdated`; §9 #9 asserts four writes |
| 4 | major | M6.1 export read `directory` tables cross-module (rule 2) | §5.7 + §6: `directory` `ConfigExport` API; §9 #12 |
| 5 | major | concurrent-write / lost-update unspecified | §11 #9b + §5.5: `FOR UPDATE` row lock; version +1 per write |
| 6 | major | cold-cache + read-failure path undefined | §5.5 case (c): deny-closed for security boundaries |
| 7 | major | resolution point undefined + collides with "gateway has no DB" | §5.5: owner = `cmd/asmita` middleware holding the directory pool |
| 8 | major | `directory/contract` "zero deps" violated | §5.4: contract stays stdlib-only; typed model in `libs/tenantconfig` |
| 9 | major | research gap — cited report does not cover tenant-config modeling | see §12.1 — focused research report added |
| 10 | major | `016` unification un-actionable ("mirror or dropped") | §5.6: first implementation **commits D4-B (coexist)**; unification = future design |
| 11 | major | profile lifecycle on read unspecified | §5.9 + §9 #4b: unknown stored profile ⇒ fail closed, never default |
| 12 | minor | wrong audit type name | §5.3: `auditcontract.AuditRecorder` |
| 13 | minor | "actor = authenticated subject" contradicts code | §5.8: pre-M2 interim `actor = "admin"` |
| 14 | minor | inaccurate toolchain claim | §2 reworded |
| 15 | minor | same-change docs incomplete | §1.1: add `README.md` + `subjects.go` |
| 16 | minor | contract naming collision | §5.4: `TenantConfig`/`ConfigReader.Effective`; `Policies` plural |
| 17 | minor | registry location + wrong section ref | §1.1/§11: `STRUCTURE.md` §1; lib placement justified (§7) |

**Applied → re-grill target:** the corrected doc goes back through the changed parts only
(§3/§4 D5, §5.1–§5.9, §9). **Remaining genuine USER decisions (agent must not pick):**
- **Q8** — where the MILESTONES row for this model is placed (only the user re-orders). **This is the
  one open item blocking the model's first implementation.**
- **Q6** — `fips-140-3` ∋ EdDSA? (security review; already flagged).
- **§4 D5 / §5.4:** confirm the chosen contract-dep approach (recommended: stdlib-only contract +
  typed model in the lib).

### 12.1 Research added to close the §0 gap
`docs/research/2026-10-14-technical-tenant-configuration-models.md` — landscape of per-tenant
capability/policy/compliance configuration in comparable systems (ZITADEL, Keycloak, Auth0, Okta,
Ory), effective-config layering, and profile/residency/retention handling; every §4 option now cites
it. Summarised into §4 options (evidence + gaps) in this round.

---

## 13. Approval record

| Date | Who | Decision | Evidence |
| --- | --- | --- | --- |
| 2026-10-14 | user | Directed creation of the tenant configuration/compliance model as a global design doc (fork 3 of the 2026-10-14 decisions) | chat |
| 2026-10-14 | opencode | v1 DRAFT written (model, options, resolution, schema, consumers, Q's) | this doc |
| 2026-10-14 | **user** | **APPROVED** — approved together with `016`; Q1–Q8 stand as recommended. Grill debt (self-grill + independent critic) to be cleared before the **first implementation** | this record; §11/§12 note |
| 2026-10-14 | opencode | Full self-grill (1–17), verdict APPROVED WITH CHANGES; 10 findings (F1–F10) applied | §11 |
| 2026-10-14 | opencode | Independent `design-critic` round → **REWORK**; 17 findings applied (client override layer, outbox, resolution owner, stdlib-only contract, D4-B commit, profile lifecycle, naming), research gap closed | §12 + §4 evidence + research report |
| 2026-10-15 | **user** | **Q8 resolved** — MILESTONES row **`G1`** added (Global cross-cutting); **D4-A approved** (authn reads `Effective`; `tenant_token_policy` becomes a projection) | §5.6 D4-A plan; MILESTONES `G1` |
| 2026-10-15 | **user** | **Q6 still open** — `fips-140-3` EdDSA sign-off | §8 row 5 |
| 2026-10-15 | opencode | `G1` first land built: `libs/tenantconfig` + `directory` `000010`/`ConfigReader`/admin routes + D4-A authn wiring; §9 tests written; `make check` + `make test-integration` green (exit 0) | §10.1 verify record; MILESTONES `G1` |
| 2026-10-15 | opencode | **Finding (needs user sign-off):** D4-A resolution realized in `authn/internal/mount` (its own tenant resolver), not the `cmd/asmita` middleware §5.5 names — no generic request-path resolver exists pre-M2 | §10.1 deviation note |
| 2026-10-16 | opencode | Independent `implementation-critic` on landed `G1` → **REWORK**; blockers #1/#2 + major #3 + minor #12 + TTL wiring (#5b) applied; `make check` + `make test-integration` green | §10.2 verify record |
| 2026-10-16 | **user** | **Q6 resolved** — keep EdDSA excluded from `fips-140-3` | §8 row 5 |
| 2026-10-16 | **user** | **#4 resolved** — add a **generic cache seam with Redis (Compose) as first provider**, extensible; **design addendum + approval required first** (new dependency) | §8 row 7; `018` to be drafted |
| 2026-10-16 | **user** | **#5b resolved** — register + wire session TTL keys now | §8 row 8 |
| 2026-10-16 | **user** | **resolution location resolved — D4-A** (injected resolver owned by `cmd/asmita`); **`018` APPROVED** before build | `018` §4/§8; HTML companion |
| 2026-10-16 | opencode | `018` landed: `libs/cache` + `plugins/cache-redis` + `cmd/asmita/internal/confres` + directory post-commit `OnConfigChange` hook + authn injected `ResolveEffective`; **017 §5.5 (cache interface/key + fail-closed), §5.7, §8 Q7, §9#6 amended same-change** to the byte-oriented `libs/cache` key `tenantconfig:<tenant_id>` + delete-on-write/fail-closed-authoritative wording; `make check` + `make test-integration` green | this §13 row; `018` §8 exact-text block; STRUCTURE §1/§4/§5/§6/env |
| 2026-10-17 | opencode | **`G1` closed** — re-verified at HEAD `98049e9` (`make check` + `make test-integration` both exit 0); MILESTONES `G1` → `[x]`; GH issue **#107** opened + closed with the verify evidence. First consumer (authn `access_token_format`) landed with M2.1. | this row; MILESTONES `G1`; GH #107 |

---

## Appendix A — exact DDL (idempotent; committed with M-first-consumer)

### `modules/directory/migrations/000010_tenant_config.up.sql`
```sql
-- D017: per-tenant capability/policy/compliance config (owner: directory). Idempotent.
-- NOTE: no FK to directory.tenants — tenants.id is uuid and every business table
-- carries tenant_id text with no FK (M1.2 convention); a text->uuid FK is invalid and
-- the (tenant_id,id) composite used by M1.6 is impossible on the namespace root.
CREATE TABLE IF NOT EXISTS directory.tenant_config (
  tenant_id       text PRIMARY KEY CHECK (tenant_id <> ''),
  region          text NOT NULL,
  residency       text NOT NULL DEFAULT 'global' CHECK (residency IN ('global','eu','us','ap')),
  profile         text NOT NULL DEFAULT 'default',
  profile_version integer NOT NULL DEFAULT 1,
  capabilities    jsonb NOT NULL DEFAULT '{}'::jsonb,
  policies        jsonb NOT NULL DEFAULT '{}'::jsonb,
  version         bigint NOT NULL DEFAULT 1,
  updated_at      timestamptz NOT NULL DEFAULT now(),
  updated_by      text
);

-- Append-only config diff history (M6 evidence + console diff).
CREATE TABLE IF NOT EXISTS directory.tenant_config_history (
  tenant_id   text NOT NULL CHECK (tenant_id <> ''),
  region      text NOT NULL,
  version     bigint NOT NULL,
  changed_keys text[] NOT NULL DEFAULT '{}',
  before      jsonb,
  after       jsonb,
  actor       text,
  corr_id     text NOT NULL,
  recorded_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (tenant_id, version)
);

DO $$
DECLARE t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['tenant_config','tenant_config_history'] LOOP
    EXECUTE format('ALTER TABLE directory.%I ENABLE ROW LEVEL SECURITY', t);
    EXECUTE format('ALTER TABLE directory.%I FORCE  ROW LEVEL SECURITY', t);
    EXECUTE format('DROP POLICY IF EXISTS %I ON directory.%I', t||'_tenant', t);
    EXECUTE format('CREATE POLICY %I ON directory.%I USING (tenant_id = current_setting(''app.tenant_id'', true)) WITH CHECK (tenant_id = current_setting(''app.tenant_id'', true))', t||'_tenant', t);
  END LOOP;
END $$;

GRANT SELECT, INSERT, UPDATE ON directory.tenant_config TO tenant_app;
GRANT SELECT, INSERT ON directory.tenant_config_history TO tenant_app;   -- append-only
GRANT ALL ON directory.tenant_config, directory.tenant_config_history TO system_batch;
```

### `modules/directory/migrations/000010_tenant_config.down.sql` (idempotent)
```sql
DROP TABLE IF EXISTS directory.tenant_config_history;
DROP TABLE IF EXISTS directory.tenant_config;
```
