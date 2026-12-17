# 010 — M1.3 Per-tenant attribute schema (declarative, versioned, server-authority)

- **Status**: APPROVED (2026-10-08, user — all §8 recommendations accepted; Q11 answered)
- **Depends**: M1.2 `[x]` (`users`/`groups`/`memberships` + jsonb `user_metadata`/`app_metadata`,
  009 APPROVED) · **Approval of this doc before any code** (AGENTS gate)
- **Upstream**: D008 (identity & directory, `APPROVED`) — this doc fixes the M1.3 detail D008 left
  open: exact per-tenant attribute-schema storage (append-only immutable published versions), the
  per-attribute vocabulary, the trust split, and the compiled (non-DSL) validator as the only
  authority. D008 Q5 (append-only versions) is honoured: **`schema_versions` rows are immutable;
  a separate `schema_config` row holds the active pointer** — flips never reach history rows.
- **Research track**: `docs/research/2026-10-08-technical-attribute-schema-tenant-profiles.md` +
  4 axis notes (Keycloak/Ory/Okta/Auth0/Cognito, deep-research 2026-10-08) — every option in §7.4
  cites it. Local clones `.refs/` (kratos/keycloak/zitadel/fosite/keto, pinned) for source checks.
- **Grill**: round 1 self-grill §7.2; round 2 independent critic §7.3 (F1–F16, all applied).

## 1. Restatement

**Goal** — schema v1 for per-tenant attribute schema in `directory`: **append-only immutable**
`schema_versions` table (row per published version: `spec` JSON + semantic hashes), a per-tenant
`schema_config` active pointer, a store with publish + listing, and a **compiled validator** as
the **only** validation authority over the two jsonb bags on `users` — `user_metadata`
(user-writable) and `app_metadata` (admin/application-writable). Migration `000003_attribute_schema`,
RLS/grant shape mirrors 009, idempotent up→down→up.

**Scope boundary (fixed fields, decision F5)**: `users.name`, `users.email`, `users.status` are
**column-backed fixed fields, deliberately outside the schema vocabulary in M1.3**. The schema
governs the jsonb bags only. Consequence for M2.5: the render contract will surface `email`/`name`
as a small synthesized fixed set (validated by the write path exactly as today: email format +
code-enforced uniqueness, decision A4/B1), so a tenant cannot re-declare or drop them. This is a
deliberate, recorded decision, not an omission. **`username` is in the same family but arrives at
M1.4** via the typed `identifiers` table (decision G3: always-unique, per-tenant login policy) — it
is a login **identifier**, never a profile attribute, so it is never a jsonb-bag attribute; M2.5
renders it as a synthesized fixed field exactly like `email` (Kratos trait-identifier / Keycloak
credential-field precedent — research §3; Q11).

**Non-goals** — write-path enforcement in admin CRUD (M1.5 consumes this schema), self-service
flows + synthesis for M2.5, credentials/password policy + typed `identifiers` (M1.4), full
attribute visibility/redaction (M3.4 binds the `sensitive` flag), SCIM mapping (M4.2 binds
versions by id), unique-attribute semantics (not in D008 scope), per-context requiredness/selector
(Keycloak `required.roles/scopes` — no flow consumer until M2; recorded extension, not a knob),
per-field encryption at rest (no surveyed IAM does it — research §6/G, flagged), DSL/eval
(**sealed compiled**, D008 §4).

**Contract impact** — db: `schema_versions`, `schema_config` + indexes + RLS + grants ·
events: none shipped (`iam.v1.attribute_schema.*` already reserved, D008 §1/Q4) · openapi: none.

**Extension surface (design-grill §0)** — *no new SPI seam now*; validator explicitly sealed with
rationale (§6): D008 §7.2 Q12 ("compiled, not a pluggable DSL") is the eval prohibition; rule 10
(extract at second use) defers the *interface+registry* until a second implementer exists. When
that happens the seam is **narrow interface `AttributeValidator` + registry with this compiled
package as shipped default** — adding it is additive (call sites stay inside `modules/directory`).
The `sensitive` + `writable_by`/`readable_by` vocabulary is the extension surface M3.4/M4.2 bind to
by name. `libphonenumber` deferred to M2.5 (rule 6; until then phone = E.164-lite, §3.4).

## 2. Constraints inherited from D008 (quotes)

- §1 M1.3 — "per-tenant attribute schema (validation/requiredness/sensitivity/read-only,
  `user_metadata` vs `app_metadata` trust split) as **append-only immutable published versions**
  (`schema_version` rows); M3.4 visibility / M4.2 SCIM bind to stable versions".
- §4 — "**Attribute schema compiled, not eval'd.** The per-tenant schema is stored as rows/JSON
  (name, kind, required, sensitive, read-only, rules), compiled into typed validators at load;
  no DSL eval, no JS (D007 §4 determinism / no-eval). `user_metadata` (user-writable, non-sensitive)
  vs `app_metadata` (admin/application-writable, may be access-impacting)".
- §3 — "jsonb envelope … `user_metadata` + `app_metadata` jsonb columns; validation from
  per-tenant schema compiled server-side; sensitivity/requiredness/read-only metadata drives
  read/write + M3.4 visibility".
- §7 row 5 — "Unbounded input into attribute jsonb … server-side validation by schema kind +
  max lengths + rejected deep nesting; validation compiled, no eval".
- §7 row 6 — "Attribute schema is trust-bearing … published as **append-only immutable versions**
  (no in-place overwrite of history), changes audited in-tx; sensitivity/read-only server-enforced
  at read/write".
- Architecture root / D008 §6 row 6 — append-only immutable versions; per-tenant root exception
  (`directory.tenants` carries no `tenant_id`, D008 §3/§7.2 Q6).
- 009 §3 — `users.user_metadata`/`app_metadata` jsonb `NOT NULL DEFAULT '{}'`; email/name/status
  columns (decision A4/B1: email code-unique, app-normalize only).
- STRUCTURE — rule 2 (one owner per store; no cross-schema), rule 6 (small-libs stdlib-first),
  rule 8 (idempotent SQL), rule 10 (extract at second use).

## 3. Design v1 (migration `000003_attribute_schema`)

### 3.1 Tables (verbatim DDL, all idempotent — rule 8)

```sql
CREATE TABLE IF NOT EXISTS directory.schema_versions (
    id           uuid        PRIMARY KEY,                 -- uuidv7 (libs/ids)
    tenant_id    text        NOT NULL,
    region       text        NOT NULL,
    version      int         NOT NULL,                    -- per-tenant monotonic 1,2,3…
    spec         jsonb       NOT NULL,                    -- declarative document (3.2)
    spec_hash    text        NOT NULL,                    -- sha256(canonical spec JSON)
    compiled_hash text       NOT NULL,                    -- sha256(canonical compiled rules)
    created_at   timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT schema_versions_tenant_not_empty    CHECK (tenant_id <> ''),
    CONSTRAINT schema_versions_per_tenant_version  UNIQUE (tenant_id, version),
    CONSTRAINT schema_versions_region_not_empty    CHECK (region <> '')
);

CREATE TABLE IF NOT EXISTS directory.schema_config (
    tenant_id          text   PRIMARY KEY,                -- one row per tenant
    region             text   NOT NULL,
    active_version_id  uuid   REFERENCES directory.schema_versions(id), -- NULL = no schema published
    updated_at         timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT schema_config_tenant_not_empty CHECK (tenant_id <> ''),
    CONSTRAINT schema_config_region_not_empty CHECK (region <> '')
);
```

- IDs are uuidv7 minted by `libs/ids` (same as 009).
- `active_version_id` FK keeps the pointer type-safe (can only point at a real published row).
- **Append-only enforcement**: `tenant_app` gets **SELECT, INSERT only** on `schema_versions`
  (§3.6) — no UPDATE/DELETE grant, so immutability is DB-level, not app discipline (stronger than
  Ory Network's config-file immutability — research kratos-schema-metadata ¶4).

### 3.2 The declarative document (spec)

Per-attribute vocabulary (minimal M1 set, decision V1): `name`, `bag`, `kind`, `required`,
`sensitive`, `writable_by`, `readable_by`, `rules`, plus `display_name`/`description`/`default`
for M2.5 rendering.

```json
{
  "attributes": [
    {
      "name": "alias",
      "bag": "user_metadata",
      "display_name": "Alias",
      "description": "public handle shown to other members",
      "kind": "string",
      "required": false,
      "sensitive": false,
      "writable_by": "self",
      "rules": { "max_length": 64, "pattern": "^[a-z0-9_-]+$" }
    },
    {
      "name": "employee_id",
      "bag": "app_metadata",
      "display_name": "Employee ID",
      "kind": "string",
      "required": true,
      "sensitive": false,
      "writable_by": "admin",
      "readable_by": "admin",
      "rules": { "max_length": 32 }
    },
    {
      "name": "date_of_birth",
      "bag": "user_metadata",
      "display_name": "Date of birth",
      "kind": "date",
      "required": false,
      "sensitive": true,
      "writable_by": "self",
      "readable_by": "admin",
      "rules": { "min": "1900-01-01" }
    }
  ]
}
```

The `date_of_birth` example is **self-writable AND sensitive AND in the user bag** — this is the
decision **T1** (a sensitive flag is orthogonal to which bag/who-writes; §7.4, user Q8), and it
fixes round-2 F1/F2. Under the alternative T2 (sensitive fields admin-only) that example would be
rejected by `Compile`.

Field semantics (each enforced at `Compile` publish time — compile-or-fail, §3.4; Kratos compiles
its extension meta-schema at config load, research kratos ¶1):

- `name`: `^[a-z][a-z0-9_]{0,63}$`; collisions, reserved names (the fixed column fields
  `name`/`email`/`status` + document-level keywords) rejected. No `.`/`$` in names (Auth0
  metadata limits, auth0-okta-cognito note ¶7).
- `bag`: `user_metadata | app_metadata`. **Trust-split invariant (checked in Compile):**
  `writable_by:"self"` implies `bag:"user_metadata"`. A self-writable attribute can never land in
  the admin bag (Auth0 `app_metadata` "cannot be edited by users"; Kratos metadata split;
  Keycloak permission matrix — research §2/§3). **T1 additionally allows `sensitive:true` in
  `user_metadata`** — bag controls who writes, `sensitive` controls visibility; the two are
  orthogonal (research §1 sensitivity = "advisory metadata consumed by read path").
- `kind`: `string | email | phone | number | boolean | date | uri | enum | array`. (`array` = array
  of strings; enum = closed string set. Compiled type `KindArrayString`.)
- `required` (bool): enforced on **every** bag-touching write against the **merged** bag (§3.4,
  F8) — Keycloak validates "at any time when writing" (research §4). Per-context requiredness
  (Keycloak `required.roles/scopes`) is a recorded M2 extension.
- `sensitive`: PII mark; consumption at M1.3 = write-path + never-log verbatim; **visibility
  binding built at M3.4** (036d — see `readable_by` below: the read gate is `readable_by`, not
  `sensitive`; the two stay orthogonal, 036d §8 Q2(b)); erase-vs-retain feeds M6.1. **Storage
  unchanged — nothing encrypts at rest in any surveyed IAM** (research §6/G).
- `writable_by` / `readable_by`: `self | admin | none`. Defaults: `writable_by:"admin"` (Keycloak:
  "new attributes are admin-context-only until opened" — research §2); `readable_by` defaults to
  `writable_by` (Keycloak: `edit` implies `view`). `none` = not settable by anyone (M3/4
  write-once/immutable fields — Okta IMMUTABLE equivalent, recorded add enum `auditor` for M3
  audit-readers; research §2/F12). **No tenant-level "self-service opt-in" flag exists in M1.3** —
  M2.5 decides which self-writable attributes its flows render (removes undefined F11 mechanism);
  provisioning/directory-fed fields are declared `writable_by:"admin"` from day one.
  **M3.4 deferral closed (036d, APPROVED 2026-12-15, built):** the read side is now enforced on
  BOTH paths — the self-service account renders `readable_by == self` only (032ea §8 Q1), and the
  admin API renders **`readable_by == admin` only** (036d §8 Q1(a): `self`/`none` keys are hidden
  from admins too — evidence follows the gate, not the `sensitive` flag), deny-closed to `{}`
  with no active schema, with one metadata-only `user.read` redaction-audit row per rendered user
  that withholds anything (036d §8 Q2(a)). **Gap recorded, not built (036d §8 Q4 = a):** the admin
  **write** path still runs no `writable_by` check — `Schema.ValidateBag` takes no principal, so
  `writable_by:"none"` is admin-writable today; disposition = follow-up task, pinned by 036d I5.
- `rules`: `max_length` (**default 2048 when undeclared — Keycloak precedent, research §4**; 2048 is
  also the **hard ceiling** — declared `max_length > 2048` is rejected at compile, user Q13),
  `min_length`, `pattern` (RE2), `min`/`max` (number or ISO-8601 date), `enum`, `max_items`,
  `unique_items`, numeric `min`/`max`. Unknown rule keys rejected at compile.
- `default`: applied by the write path when a required attribute is missing on admin-provisioned
  creation (Okta defaultValue, research §3).

### 3.3 Hashes (`spec_hash`, `compiled_hash`) — round-2 F3 fixed

- `spec_hash = sha256(canonicalize(spec))` where canonicalize = depth-first sorted keys, compact
  JSON. Integrity of the stored document; a stale-write mismatch is **rejected at store level** (§5).
- `compiled_hash = sha256(canonicalize(validatorRules))` where `validatorRules` is the **semantic
  rule set** the compiler derives (`{name, kind, required, sensitive, writable_by, readable_by,
  min/max/enum/pattern}` normalized), **not** the Go struct layout. Therefore:
  - a **pure refactor** (rename fields, split files) that does not change validation outcomes
    keeps `compiled_hash` identical — no false mismatch;
  - a **semantic change** (new rule, changed kind semantics) changes the hash ⇒ the published
    version must be re-published (new `version` row) — old rows keep their own hashes.
- **Mismatch policy (deny-closed)**: at validator load, recompute current `compiled_hash` for the
  active spec; if it differs from the stored value, validation is **blocked** with
  `ErrCompileDrift` ("validator semantics for schema version N changed; re-publish to adopt") —
  tenants must publish a new version. This is the only way to keep "old versions validate against
  their compiled rules" true when rules cannot be run through older code (F3).

### 3.4 The validator — server-side only authority
(package `modules/directory/internal/attributeschema`)

Compiled (not eval'd), stdlib-only (`regexp`, `strconv`, `net/mail`, `net/url`, `time`,
`crypto/sha256`, `encoding/json`). Signatures:

```go
// Compile parses + validates a spec document. Everything wrong fails here, before any publish.
// Returns the compiled schema and its semantic hash (the canonical serialization feeds
// compiled_hash in 3.3). Error strings are bag-agnostic and never contain attribute values.
func Compile(spec []byte, log *slog.Logger) (*Schema, hash string, err error)

type Schema struct { Attributes []*Attr }   // ordered as declared (Keycloak guiOrder, research keycloak ¶1)

type Attr struct {
    Name, Bag                    string            // "user_metadata" | "app_metadata"
    Kind                         Kind
    Required, Sensitive          bool
    WritableBy, ReadableBy       Principal         // "self" | "admin" | "none"
    DisplayName, Description     string
    Rules                        Rules             // min/max length, pattern(RE2), enum, min/max, max_items/unique_items
    Default                      json.RawMessage
}

type Kind uint8 // KindString KindEmail KindPhone(EL64) KindNumber KindBoolean KindDate KindURI KindEnum KindArrayString

// ValidateBag is the ONLY validation authority. Fateful edges (F8):
//
//   input  = the submitted attribute map (already pgx-decoded; keys are attribute names).
//   merged = input merged onto the existing bag values (existing bag is passed in).
//            Update/patch: existing values are kept and revalidated; required is enforced
//            against merged, so a PATCH that omits an untouched required field does NOT fail.
//            Create/batch: full payload is the merged set.
//   unknown attribute name in input  ⇒ error (default-deny, decision N1 — research §4/N).
//   sensitive ≠ WritableBy:self logger redaction (values never logged verbatim).
//   Returns the validated, normalized merged bag (defaults applied) + a path-tagged []error
//   (each entry names the attribute + rule; full-failure semantics — a single violation is a
//   whole-write rejection: callers refuse partial acceptance, OWASP research §4).
func (s *Schema) ValidateBag(bag string, existing, input map[string]json.RawMessage) (merged map[string]json.RawMessage, errs []error)
```

Validation rules (every one enumerated — no implicit behavior):

1. **Unknown name ⇒ error** (default-deny, N1); conjunct: Keycloak drops undeclared when
   `unmanagedAttributePolicy: DISABLED` (default), OWASP `additionalProperties` (research §4).
2. **Required**: after merge, every `required:true` attribute in the bag must have a value.
3. **Kind**: type check (string/number/boolean/iso-date/uri/email/enum/array-of-strings);
   `email` via `net/mail` ParseAddress + host format (deliberately looser than Kratos RFC 5322+
   RFC 1034 — accepted M1 risk, note F9/Q13); `phone` = E.164-lite (`^\+[1-9][0-9]{6,14}$` —
   format only, **no** numbering-plan check; `libphonenumber` deferred, rule 6);
   `uri` via `url.ParseRequestURI`; `date` = `time.Parse("2006-01-02")`.
4. **Rules**: max_length (default 2048), min_length, pattern, enum membership, numeric/date
   min/max, max_items/unique_items.
5. **Size/depth floor** (D008 §7 row 5, decision L1 — **final values, not "e.g."**):
   value length ≤ **2048** (declared `max_length` default AND hard ceiling — Q13; the stale "254"
   fragment was dropped, Q14), nesting depth ≤ 4, per-bag encoded size cap **32 KiB**; a violation
   is an error.
6. **Null/empty**: `null` values = absent (allowed unless required); `""` counts as a value
   (validated against min_length/pattern).
7. **Constructor guarantees**: `Compile` rejects `writable_by:self` in `app_metadata` (F1), unknown
   kind/rule/bag, bad `name`, unresolvable enum, invalid default (default must pass its own rules)
   — a spec with any of these **never publishes**.
8. Concurrency inside one process: `Schema` is read-only after `Compile`; `ValidateBag` is
   goroutine-safe (no shared mutable state).

### 3.5 Store: publish, flip, list, get-active (round-2 F14/F4)

`modules/directory/internal/attributeschemastore` — a small store over `pgx.Tx`/`TenantCtx`, same
pattern as 009 tests.

```go
// PublishVersion atomically: (1) lock the tenant's schema_config row FOR UPDATE (serializes concurrent
// publishes per tenant — F14), (2) version = COALESCE(MAX(version),0)+1 within that tx,
// (3) INSERT schema_versions (UNIQUE(tenant_id,version) is the final race backstop; on a
// 23505 conflict the tx aborts and the caller retries once), (4) UPDATE schema_config SET
// active_version_id=new. spec_hash/compiled_hash are computed in Compile (3.3/3.4). Compile-or-
// fail happens BEFORE step (2), off the write path. region is carried by the caller (user Q12 —
// M1.5 handlers hold it in TenantCtx) and written from that context on both tables.
func (s *Store) PublishVersion(ctx, tenantID, region string, spec []byte, log *slog.Logger) (VersionID uuid.UUID, err error)

// ListVersions returns ALL published versions for a tenant, ordered by version asc.
// Used by M1.5 listing and later by M4.2 (which binds to schema_versions.id — never GetActive —
// so a non-active version stays mappable; F16/attack answer recorded).
func (s *Store) ListVersions(ctx, tenantID string) ([]VersionRow, error)

// GetActive returns the active version row; (nil, nil) when schema_config row/version missing.
func (s *Store) GetActive(ctx, tenantID string) (*VersionRow, error)
```

**Bootstrap / deny-closed precondition (F4)**: `000003` ships **tables only — no seeded schema
rows** (per-tenant data is never migration-owned, rule 8/rule 2 territory). Invariants:
- A bag-touching write (M1.5+) requires an active version; `GetActive` → nil ⇒ the write path
  **rejects** ("no profile schema published"). This also protects the shipped M1.2 rows (their
  bags are empty `{}` and M1.2 tests insert by raw SQL — unaffected, verified at F4).
- Provisioning (system-batch flow, M1.4+; today the integration test) **publishes v1** before the
  first application write; the test seeds tenant + publishes v1 via `SystemPool` (§3.6 test plan).
- **Audit note (F7)**: M1.3 ships **no non-test publish/finalize path** — publish runs only under
  integration tests and direct store calls — so no audit/outbox write exists yet (D008 §7 row 6's
  "changes audited in-tx" binds at M1.5 when `RecordAudit` + outbox wiring land; user Q6 confirms).
  Until then the ~ activation history is `schema_config.updated_at` only (pointer-flip history is
  an accepted M1.3 gap, recorded).

### 3.6 RLS + grants (mirrors 009; F15 noted)

```sql
ALTER TABLE directory.schema_versions ENABLE ROW LEVEL SECURITY;
ALTER TABLE directory.schema_versions FORCE ROW LEVEL SECURITY;
ALTER TABLE directory.schema_config    ENABLE ROW LEVEL SECURITY;
ALTER TABLE directory.schema_config    FORCE ROW LEVEL SECURITY;

DROP POLICY IF EXISTS schema_versions_tenant ON directory.schema_versions;
CREATE POLICY schema_versions_tenant ON directory.schema_versions
  USING (tenant_id = current_setting('app.tenant_id', true))
  WITH CHECK (tenant_id = current_setting('app.tenant_id', true));

DROP POLICY IF EXISTS schema_config_tenant ON directory.schema_config;
CREATE POLICY schema_config_tenant ON directory.schema_config
  USING (tenant_id = current_setting('app.tenant_id', true))
  WITH CHECK (tenant_id = current_setting('app.tenant_id', true));

GRANT SELECT, INSERT ON directory.schema_versions TO tenant_app;   -- NO UPDATE/DELETE: immutability
GRANT SELECT, UPDATE, INSERT ON directory.schema_config    TO tenant_app;   -- pointer flip, no DELETE
GRANT ALL ON directory.schema_versions, directory.schema_config TO system_batch;
```

- `schema_config.region` is written from `TenantCtx` (matches `region` rule 4); a `null`
  context ⇒ `current_setting` NULL ⇒ 0 rows / WITH CHECK fail ⇒ deny (M1 PDP).
- **F15 accepted**: `system_batch` (`ALL`) can write malformed bags directly — it is the trusted
  BYPASSRLS plumbing (seeds/backup/fixtures, D008 §6 row 7); the app validator is the boundary for
  `tenant_app`, and `schema_versions` immutability holds for it too only via the grant split (a
  `system_batch` UPDATE is out of M1.3 scope — recorded, rule 10).

Down migration:

```sql
DROP TABLE IF EXISTS directory.schema_config    CASCADE;
DROP TABLE IF EXISTS directory.schema_versions  CASCADE;   -- order: config references versions
```

## 4. Alternatives considered

| Option | Why considered | Verdict |
| --- | --- | --- |
| **JSON-Schema engine** (`santhosh-tekuri/jsonschema`; Kratos `ory/jsonschema`) | battle-tested, free-form per-tenant schemas like Kratos traits | **rejected** — D008 §4 seals compiled/eval-free; a generic engine is a per-tenant free-form eval surface, hand-feeds unbounded depth/size (threat row 5), error text is not product-shaped (research §5). |
| Per-user schema ref (Kratos `schema_id` on the row) | mixed-schema population within a tenant | **rejected** — no M1 consumer; per-tenant batch migration is the Asmita model (schema-evolution research); single-active + immutable history covers 3.x/4.x binding. |
| Pointer = `active` bool on version rows | fewest objects | **rejected** — flips `UPDATE` immutable published rows (violates append-only, D008 §1/Q5). |
| Pointer = column on `directory.tenants` | fewest objects | **rejected** — `tenants` is the tenantless root row (D008 exception); a tenant-shaped `schema_config` row stays under normal RLS and keeps tenants-table ownership untouched. |
| Trust split = single bag (user_metadata only; app_metadata free-form) | Kratos metadata not validated | **rejected** — D008 §3: both bags jsonb, both validated; app_metadata "may be access-impacting" needs shape too (research §2/§4). |
| `required` = plain bool vs Keycloak `required{roles,scopes}` | precedent exists | **bool now** — per-context knobs need M2 flows; adding them is speculative API (rule 6). Recorded M2 extension. |
| Sensitivity = whole-bag only (Auth0/Ory style) | fewest concepts | **rejected** — per-attribute flag is the vocabulary M3.4 binds to; bag-level would not express T1 (§7.4) (research §6). |

## 5. Security posture (extends D008 §6; threat rows 5/6)

- **Schema trust (row 6)**: append-only versions, `spec_hash` + `compiled_hash` (§3.3);
  publish is compile-or-fail; stale/errored `spec` write ⇒ hash mismatch ⇒ **rejected**;
  semantic drift ⇒ `ErrCompileDrift` blocks validation (deny-closed) until re-publish;
  no UPDATE/DELETE grant on `schema_versions`.
- **Input bound (row 5)**: len ≤ 2048 default, depth ≤ 4, bag cap 32 KiB, unknown-name
  default-deny — all in `ValidateBag`, server-side only (OWASP "client-only checks" warning,
  research §4).
- **PII**: `sensitive` = classification M3.4/M6.1 consume; at M1.3 directory never logs attribute
  values, only names + rule verdicts; validation errors are bag-agnostic.
- RLS rows 1/3/7 inherited from 009 §5; `tenant_id <> ''` CHECK on both tables (009 F12);
  region stored per row.

## 6. Extensibility (design-grill §0 answers)

- **Seam check**: validator explicitly **sealed now**; rationale: D008 §7.2 Q12 forbids DSL/eval
  (a different claim than "no interface"); rule 10 = extract at second use. Stated futures:
  `AttributeValidator` interface + registry with the compiled package as shipped default, the
  `existing` validation call sites already module-internal (additive). The research line "the
  validator must be a self-contained seam with a default" (report §6/Q6) is honoured as **policy
  for when a second implementer appears**, not built today (no consumer before M2) — recorded
  (F6 fixed). `sensitive`/`writable_by`/`readable_by` vocabulary = the M3.4/M4.2 binding surface.
- **Default check**: n/a (sealed; default = compiled package when the seam is extracted).
- **Swappable-libs check**: stdlib only; `libphonenumber` deferred (§1, F9). E.164-lite phone and
  looser-than-Kratos email are **accepted M1 risks recorded in §3.4** (F9/Q13 fixed).
- **Contract check**: no event/OpenAPI change; `iam.v1.attribute_schema.*` reserved at D008.
- **When NOT to build a seam**: sealed with rationale above (F6).

## 7. Grill

### 7.1 Restate
As §1 — two RLS-bound tables (append-only versions + active pointer), declarative spec
(name/bag/kind/required/sensitive/writable_by/readable_by/rules + T1), compiled stdlib validator
sealed as the only authority with enumerated semantics (F8 merge, L1 caps), publish/list/get-active
store, compile-or-fail publish, deny-closed bootstrap (F4), no events/API/seams, audit attach at
M1.5 (F7/Q6), idempotent up/down/up.

### 7.2 Self-grill (round 1)
1. **Simplest exit criteria?** migration 000003 + `attributeschema` + `attributeschemastore` +
   tests (publish/flip, immutability-via-grants, isolation, compile-or-fail, ValidateBag rejects,
   hash integrity + drift, up/down/up). Deletable: no per-context requiredness, no unique-attribute,
   no phone lib, no tenant-level flags (F11 removed).
2. **Two alternatives + cost?** (a) JSON-Schema engine — rejected (cost: free-form per-tenant eval
   surface + engine dep + unfriendly errors). (b) per-user schema ref — rejected (cost: row pointer +
   mixed-cohort validation in M1.5 with no consumer). Both scope-only.
3. **Breaks first at 10x?** `schema_versions` ~1 row/publish, `schema_config` 1/tenant (tiny).
   Publish rate human-scale; concurrent publish serialized by the `schema_config` row lock (F14),
   `UNIQUE(tenant_id,version)` backstop. First real pressure: `ValidateBag` per write at high
   mutation rate — O(attributes) map lookups; revisit only under M1.5 profiling.
4. **Contract/version?** None — subjects/OpenAPI untouched.
5. **Immutability?** Yes — versions append-only (no UPDATE/DELETE grant, hash-bound); only mutable
   surface = `schema_config` pointer (config, not history). Activation history pre-M1.5 =
   `updated_at` only (F7 gap recorded).
6. **tenant_id+region?** Both tables yes; `schema_config` is a tenant-bound row (not the root
   exception).
7. **PEP/PDP deny-closed?** RLS absent-context ⇒ deny; publish compile-or-fail (no partial
   publish); bag write without active version ⇒ reject (deny-closed until schema exists — F4
   bootstrap precondition stated).
8. **Secrets/PII?** No secrets. PII: `sensitive` values never logged verbatim; classification
   travels with schema (GDPR Art 9, research §6). T1 allows self-writable sensitive fields —
   user Q8 decides.
9. **Another module's DB?** No — `directory` only.
10. **Write+outbox+audit ONE tx?** Publish + flip are one `pgx.Tx`; outbox/audit wiring is M1.5
    with the no-non-test-publish-path invariant (F7/Q6); attribute-value writes land in the same
    tx as the user mutation at M1.5 (slot ready).
11. **Layout?** Holds — `modules/directory/internal/{attributeschema,attributeschemastore}` +
    migrations + tests; `go.work`/`libs` untouched.
12. **SPI seams?** None new; validator sealed with rationale (F6). Meets §0.
13. **Deps?** None new (stdlib; `libphonenumber` deferred; looser email parsing accepted+recorded).
14. **LOC?** ~120 SQL (up+down) + `attributeschema` ~650 + `attributeschemastore` ~220 + tests
    ~550; no handlers, no `internal/` outside the module.
15. **Verify/rollback?** up→down→up inside `make test-integration` (009 F3 pattern) + unit
    Compile/ValidateBag + store integration; `make check` green. Rollback: `down` drops both tables;
    bags stay columns (009) unvalidated; no events/consumers before M1.5.
16. **Which task?** M1.3 row (Depends 1.2 `[x]`; done-when "schema versioned; listing + validation
    handled server-side as the only authority"). Reading: store-level listing counts; HTTP API at
    M1.5 — user Q10 confirms.
17. **Extensiveness?** Covered by §3.1–§3.6, §7.4, §8, §10 — every file, signature, SQL statement,
    edge case and assertion enumerated here; grills found residual gaps (F1–F16) and all are now
    either fixed or user decisions.

### 7.3 Round-2 independent critic (F1–F16, all applied)

Run by the `design-critic` agent (generator ≠ evaluator) after the draft. Findings below are
**applied** in §3–§6 and §7.4; the three user decisions are flagged in §8.

| # | Sev | Finding (quote) | Applied as |
| --- | --- | --- | --- |
| F1 | major | Example `date_of_birth` (`app_metadata` + `writable_by:self`) violates the §3.2 invariant the doc itself declares | Example fixed to `user_metadata` bag (T1); invariant unchanged; compile-reject list keeps the check |
| F2 | major | Trust-split gap: `user_metadata` "non-sensitive" (009/D008) vs T1 self-writable sensitive — contradictory, and the example was trying to be exactly that | Decision **T1** recorded (user Q8): `sensitive` orthogonal to bag; user_metadata may carry declared-sensitive attrs; D008 "non-sensitive" re-read as "no undocumented secrets" |
| F3 | major | `compiled_hash` semantics undefined; "re-validate against their rules" impossible; no mismatch action | §3.3 rebuilt: semantic-serialization hash (refactor-stable), mismatch ⇒ `ErrCompileDrift` deny-closed until re-publish |
| F4 | major | Deny-on-null-bootstrap: no seeded spec, so at M1.5 every first write fails until publish | §3.5 Bootstrap invariant: no seed in migration (per-tenant data); provisioning/test publishes v1 before first write; M1.2 rows/tests verified unaffected |
| F5 | major | Bag-only schema vs M2.5 (fixed `email`/`name` columns) unstated | §1 Scope boundary recorded (user Q9): columns deliberately outside schema authority; M2.5 synthesizes fixed fields |
| F6 | minor | Seal rationale answers eval, not the interface question; research says "seam with a default" | §6 reworded: no-DSL ≠ no-interface; future `AttributeValidator` interface + registry, compiled package = default, additive (rule 10) |
| F7 | minor | Deferring audit-on-publish vs D008 §7 row 6 "changes audited in-tx" + Q4 "no fake deferred gap" | Defended only via invariant: **no non-test publish path exists pre-M1.5**; §3.5 states it; user Q6 re-confirms |
| F8 | minor | ValidateBag merge semantics unspecified (whole-doc replace vs PATCH) | §3.4 defined: merge-onto-existing, required against merged, full-failure reject |
| F9 | minor | Citation hygiene (`research §2/G` etc. don't exist) | Fixed inline (net/mail/E.164-lite risks now §3.4-recorded; dot/$ cites auth0 note) |
| F10 | minor | Caps written "e.g. 32 KiB" in normative text | §3.4/§8 uses final values (2048, depth 4, 32 KiB) |
| F11 | low | "tenant opts into self-service" mechanism undefined | Removed — no tenant flag in M1.3; M2.5 picks self-writable attrs to render |
| F12 | low | `auditor` principal dropped vs research proposal | Recorded additive enum for M3; §3.2 note |
| F13 | low | `kind` list garbled (`array\|string`) | §3.2: `array` = array-of-strings (`KindArrayString`) |
| F14 | low | Publish mechanics/race backstop unstated | §3.5: schema_config row lock + max+1 + UNIQUE backstop + single retry |
| F15 | low | No DB backstop for `system_batch` malformed bags | §3.6: accepted (trusted plumbing, rule 10), recorded |
| F16 | low | Done-when reading (store listing vs HTTP) unconfirmed | §7.2 Q16 + user Q10 |

**Verdict (round 2): `APPROVED WITH CHANGES`** — architecture sound and parent-consistent;
defects were specification-level. All applied or user-decided as listed. Residual unknowns → §8.

### 7.4 Research read-across (deep-research 2026-10-08)

Dated report + axis notes cited inline throughout. Recommendation column = agent default; user
picks at review (§8 records their decisions).

| # | Decision | Options + reasoning | Recommendation |
| --- | --- | --- | --- |
| **S** | Active-schema model | **(S1)** per-tenant single active (config pointer) — Kratos `default_schema_id`, per-tenant batch migration. **(S2)** per-user `schema_id` (Kratos) — mixed cohort, no M1 consumer. | **S1** (§3.1) |
| **V** | Attribute vocabulary scope | **(V1)** minimal: name/bag/kind/required/sensitive/writable_by/readable_by/rules — D008's exact list. **(V2)** + Keycloak per-context `required{roles,scopes}`/`selector` — no flow consumer. **(V3)** Okta `mutability` enum — WRITE_ONLY covered by `sensitive`+`readable_by:admin`, IMMUTABLE by `writable_by:none`. | **V1** |
| **B** | Trust split | **(B1)** both bags validated (two-bag schema). **(B2)** user_metadata only; app_metadata free-form (Kratos metadata not schema-validated). | **B1** (D008 §3) |
| **N** | Unknown attribute names | **(N1)** default-deny (reject). **(N2)** Keycloak unmanaged tiers (ENABLED/ADMIN_VIEW/ADMIN_EDIT). | **N1** (N2 is M3/M4 vocabulary) |
| **L** | Size/depth defaults | **(L1)** default max 2048 + depth ≤ 4 + 32 KiB bag cap (Keycloak 2048 precedent; D008 row 5). **(L2)** no implicit cap. | **L1** |
| **E** | Sensitivity consumption at M1.3 | **(E1)** flag + write-path + never-log, redaction at M3.4. **(E2)** full masking pipeline now (no consumer). | **E1** |
| **T** | Sensitive × self-writable (F1/F2) | **(T1)** `sensitive` orthogonal to bag — self-writable sensitive attrs live in `user_metadata`, D008 "non-sensitive" re-read as "no undocumented secrets". **(T2)** sensitive ⇒ admin-only (`app_metadata`), no self-editable sensitive fields (Auth0 "don't store PII in user_metadata", research §2). | **T1** (T2 forecloses legit DOB/gender self-service and contradicts research §6 "flag = advisory metadata"; user decides Q8) |

## 8. Open questions (for user review)

Each carries the recommended answer; research + grills inline. **All recommendations accepted by
the user 2026-10-08** ("do recommended"; one-at-a-time). Q11 recorded the user's counter-question.

| # | Question | Recommended answer (evidence) | Recorded decision |
| --- | --- | --- | --- |
| 1 | Active-schema model: **single active version per tenant** (config pointer, batch migrate) vs per-user `schema_id` (Kratos mixed cohort)? | **Single active (S1)** — no M1 consumer for mixed cohort; per-tenant batch migration is the model; pointer flip keeps versions immutable (research §3, schema-evolution). | **Accepted (S1)** |
| 2 | Vocabulary: **minimal V1** vs Keycloak per-context required/selector now? | **V1** — D008's field list; per-context knobs need M2 flows (rule 6). | **Accepted (V1)** |
| 3 | Trust split: **both bags validated (B1)** vs user_metadata-only (B2)? | **B1** — D008 §3 mandates both bags validated; app_metadata "may be access-impacting". | **Accepted (B1)** |
| 4 | Unknown attribute names: **reject (N1)** vs Keycloak unmanaged-policy tiers now? | **N1** — safer default (OWASP additionalProperties, Keycloak DISABLED); tiers are M3/M4. | **Accepted (N1)** |
| 5 | Caps: **max_length default 2048, depth ≤ 4, 32 KiB bag cap (L1)** — final values OK? | **Yes (L1)** — Keycloak 2048 precedent + D008 threat row 5. | **Accepted (L1)** |
| 6 | Audit on publish: **attach with M1.5's RecordAudit/outbox wiring** — this doc ships **no non-test publish path**, so D008's "changes audited in-tx" is satisfied from M1.5; activation history = `updated_at` until then. OK? | **Yes — no non-test publish path exists pre-M1.5** (F7). The alternative (wire a half-outbox audit call now) creates a second audit shape for no consumer. | **Accepted** |
| 7 | Encryption at rest: **defer (E1)** — `sensitive` classification now, encryption later? | **Defer** — no surveyed IAM encrypts profile attrs at rest (research §6/G); classification ships for M3.4/M6.1. | **Accepted (E1)** |
| 8 | **T1 vs T2 (F1/F2)**: may a tenant declare a **self-writable sensitive** attribute (`user_metadata` + `sensitive:true`, e.g. date of birth)? | **T1 — yes, orthogonal** (research §6: flag is advisory visibility metadata never encryption; Auth0's "don't store PII" is advisory for undocumented data). T2 would foreclose legit self-service DOB/gender. | **Accepted (T1)** |
| 9 | **F5 scope boundary**: `email`/`name`/`status` stay column-backed, **outside** the schema vocabulary in M1.3 (M2.5 synthesizes them as fixed fields)? | **Yes, deliberate** — decision A4/B1 already make email code-owned; redeclaring it in the schema would create two authorities. | **Accepted** |
| 10 | **F16 done-when**: "listing … server-side as the only authority" = **store-level listing at M1.3** (HTTP API at M1.5 row)? | **Yes** — row 1.5 ("Admin CRUD APIs … attributes") owns the HTTP surface; M1.3 proves server-authority at the store/validator boundary. | **Accepted** |
| 11 | **Username** — why is `username` not in the attribute schema? | **Because it is an identifier, not a profile attribute**: Kratos keycloak both model username as a credential/identifier field outside the profile schema; decision G3 (009) routes it to the typed `identifiers` table at M1.4 (`UNIQUE(tenant_id,type,normalized_value)`, always-on unique username + per-tenant login policy). It is a **synthesized fixed field** (like `email`) for M2.5 forms, validated by M1.4, never a jsonb-bag attribute — so adding it to `schema_versions` would create two authorities for one field. | **Answered, no design change** — §1 scope boundary updated to name it explicitly |
| 12 | **Implementation chokepoint**: `PublishVersion(ctx, tenantID, spec, log)` takes no `region`, but both inserts need a NOT NULL `region` and §3.5 says "region written from TenantCtx on both tables" — TenantCtx = {ID, Region} and only ID is passed. Fix: read `region` from the tenant's own `directory.tenants` root row inside the publish tx vs **change the signature to carry region**. | Both work; the in-tx lookup keeps `tenants.region` the single authority but adds a hidden dependency + read on every publish. M1.5 handlers already hold TenantCtx (session-derived), so passing region is the honest shape. | **Accepted: change signature to `PublishVersion(ctx, tenantID, region string, spec []byte, log *slog.Logger)` (2026-10-08, user)** — §3.5 amended; read paths (`GetActive`/`ListVersions`) unchanged (no policy reads `region`). |
| 13 | **Implementation chokepoint**: `max_length` "default 2048 when undeclared" — may a tenant **explicitly declare > 2048** (2048 = soft default) or is 2048 also a hard server ceiling? | Enforcing a ceiling keeps D008 threat-row-5's unbounded-input bound authoritative even against a careless tenant admin (deny-closed). Soft-default would let a tenant re-open the exact input hole the cap exists to close. | **Accepted: 2048 is the hard ceiling — `Compile` rejects any declared `max_length > 2048` (2026-10-08, user)** — §3.2/§3.4 amended. |
| 14 | **Doc bug**: §3.4 rule 5 says "value length ≤ 2048 default (254 for the override default)" — "254" appears nowhere else; §3.2 (default 2048) and §7.4 L1 (2048/4/32 KiB) both support 2048. The parenthetical reads as a stale edit fragment. | Drop it; the canonical L1 trio (§7.4) governs. | **Accepted: "254" dropped; final caps = 2048 / depth ≤ 4 / 32 KiB (2026-10-08, user)** |

## 9. Approval record

| Date | Who | Decision | Evidence |
| --- | --- | --- | --- |
| 2026-10-08 | user | **APPROVED** — all §8 Q1–Q10 recommendations accepted (one-at-a-time); Q11 (username) answered, no design change | chat; Status flipped on user instruction; proceed to M1.3 implementation per §11 |

## 10. Consequences & rollback

- **Becomes harder after M1.5**: once the write path validates against the active version, the
  vocabulary is **additive-only** from APPROVAL (new kind/rule = new compiled branch + next-publish
  hash bump; removing a kind could orphan published specs).
- **Rollback**: `down` drops the two tables; bags stay columns (009) unvalidated until M1.5; no
  events/consumers. The bags' trust-split shape is intact for a re-publish.
- **Same-change docs (STRUCTURE §7)**: update `modules/directory/README.md` — M1.3 dossier lines
  (adds `schema_versions`/`schema_config`, `attributeschema` + `attributeschemastore` packages,
  sealed-validator note in the module extension inventory; DTOs/API remain M1.5).
- **Proof**: unit (Compile/ValidateBag/hash) + integration (publish/flip/isolate/hash/drift/
  up-down-up) green; `make check` green; done-when target at §7.2 Q16.
- **Verify (implementation, 2026-10-08)**: `make check` green (fmt/build/vet/lint/boundary/
  unit); `make test-integration` green (exit 0) — includes `TestDirectoryMigrationUpDownUp`
  (000003 down → 000001+000002 intact → re-up restores all five tables) and
  `TestStoreAttributeSchema` (publish→flip→list; isolation; concurrent publish → versions
  1,2; compile-or-fail leaves rows untouched; grant-split immutability: tenant_app UPDATE/
  DELETE denied on `schema_versions`; spec_hash tamper → `ErrStaleSpec`; compiled_hash drift
  → `ErrCompileDrift`). M1.3 row ticked same day.

## 11. Implementation order (the "how to approach it" — exhaustive)

1. Migration `000003_attribute_schema.{up,down}.sql` verbatim §3.1/§3.6 (idempotent; up→down→up).
2. `modules/directory/internal/attributeschema/`: `types.go` (Kind, Principal, Rules, Attr, Schema),
   `compile.go` (`Compile`, canonicalize, semantic-serialize, hash), `validate.go`
   (`ValidateBag` with the 8 rules of §3.4), `errors.go` (per-attribute path-tagged errors,
   `ErrCompileDrift`), `doc.go`. Tests: `compile_test.go`, `validate_test.go`, `hash_test.go`.
3. `modules/directory/internal/attributeschemastore/`: `store.go` (`PublishVersion`,
   `ListVersions`, `GetActive` per §3.5; row-lock publish), `store_integration_test.go`.
4. Wire migration into the module's migrate list (patterns from 000002).
5. README updates (§10) + `make check` + `make test-integration` green; the done-when proof (row
   ticked from within tests: publish→flip→list→validate→down→up replay).

Known gotchas for the implementer (repeat of the grill): `max+1` version computed **after** the
schema_config row `FOR UPDATE`; single retry on 23505; `ValidateBag` merges (never replaces) on
update (F8); `compiled_hash` must not include Go struct/package layout (F3 — only the semantic
rule set); M1.2 data_model tests must stay green (they insert raw SQL, empty bags — F4); region
written from TenantCtx on both tables; no `UPDATE`/`DELETE` grant on `schema_versions` (grant-split
is the immutability proof the test asserts).