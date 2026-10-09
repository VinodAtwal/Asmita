# D011 — Credentials, identifiers & password policy (M1.4)

| | |
| --- | --- |
| **Status** | `APPROVED` <!-- DRAFT · IN REVIEW · APPROVED · IMPLEMENTED · SUPERSEDED · REJECTED --> |
| **Task** | M1.4 "Credentials: password hashing (argon2id via `golang.org/x/crypto`), never stored/logged in plaintext; per-tenant password policy" (MILESTONES row 1.4, issue #73) |
| **Author / date** | opencode, 2026-10-08 |
| **Approved by / date** | user, 2026-10-09 |
| **Supersedes / superseded by** | builds on D008 (creds M1.4 scope, hasher seam, per-tenant policy), 009 (decisions A4/G3), 010 (Q11 username) |
| **Research** | `docs/research/2026-10-08-technical-credentials-identifiers.md` |

## 1. Proposal

**Restatement:** Add the M1.4 credential layer to `modules/directory`: a **`credentials` table**
(one active PHC hash per user/kind), an **`identifiers` table** (decision G3: normalized
unique login identifiers; username always-on), per-tenant **password policy** as JSON columns on
`directory.tenants`, a **`Hasher` SPI seam** in `libs/spi` (interface + registry + default
argon2id; scrypt + pbkdf2-sha256 registered alternatives), PRECIS identifier normalization
(kratos-identical), and the store methods `SetPassword`/`Verify`/`Remove` +
`Ensure`/`Remove`/`RemoveAll`/`Lookup` with verify-after-create + override-swap proof.
Plaintext never stored, never logged; hashes are secrets, never audit/log payload.

**Non-goals:** verification/login *flow*, sessions, rate limiting, lockout, rehash-on-login,
HIBP breach checks (all M2); SCIM (M4); admin HTTP API (M1.5); audit/outbox writes on mutations
(M1.5, per 010 F7 store-precedent); MFA credential kinds (M2, additive).

**Contract impact:** events: none (M1.7) · openapi: none (M5.2) · db: schema `directory` grows
`credentials`, `identifiers` + two JSON columns on `tenants` (**000004**); `libs/spi` grows the
`PasswordHasher` seam.

**Extension surface (design-grill §0):** the **`Hasher` seam = interface (`spi.PasswordHasher`) +
named registry (`RegisterHasher`/`SetDefaultHasher`/`DefaultHasher`/`LookupHasher`) + shipped
defaults** (argon2id primary; scrypt + pbkdf2-sha256 as registered alternatives — D008 §3, NIST
SP 800-132 FIPS path). **Plug-and-play in both axes (user directive, §8 Q1b):** a *different
provider* is `RegisterHasher(name, impl)` + `SetDefaultHasher(name)` (custom KDF/HSM/FIPS, zero
core change); *different params for a shipped provider* is the wiring layer's `Config` passed to
`Register(cfg)`, env-derived at M1.5. Override proof: register a fake hasher → `SetDefaultHasher`
→ store consumer unchanged (mirrors `libs/spi/publisher_test.go`; test 20), plus a params-swap
test (5b), plus the optional `plugins/hasher` demo (— §8 Q7). Everything else in M1.4 is explicitly
sealed: policy engine (`Parse`/`Validate`) is pure code with no eval/no plugin point (additive at
second consumer, rule 10); identifier normalization is sealed (PRECIS profile is the single
correct answer; extension = new type strings, not a seam).

## 2. Fit in the global picture

- Builds the factual store M2 authN consumes; M1.5 admin APIs call `Store.SetPassword` /
  `Identifiers.Ensure`; rotation + username release join the M1.5 mutation/audit/outbox story.
- Mirrors 010's store-level M1.3/seam-level proof pattern: store-level surfaces now, HTTP at M1.5.
- Adds no product- or framework-scale dep: `golang.org/x/crypto` (argon2/scrypt/pbkdf2) is already
  adopted for M1.4 (STRUCTURE §5, x/crypto row); `golang.org/x/text` (PRECIS + norm) is already an
  indirect dep of `modules/directory` (v0.42.0 via pgx) — promotion to direct, no new module in
  `go.sum`.

### 2.1 Constraints inherited (quoted — not re-litigatable)

From **D008** (parent, `APPROVED`): M1.4 deliverable and the seam contract —

> "**M1.4** credentials: argon2id (via `golang.org/x/crypto`) behind the directory **`Hasher`
> SPI seam** (narrow interface + registry + default, per D007 §7.12), per-tenant password
> policy, plaintext never stored/logged beyond entry, override test proves a plugin can swap
> the KDF without touching core" (D008 line 39–42)

> "**PBKDF2 (NIST SP 800-132, FIPS-friendly) and scrypt are registered alternatives behind the
> `Hasher` seam** for orgs whose compliance posture … requires them — at most a plugin, zero
> core change" (D008 line 89, KDF row)

> "password policy applied server-side at set-time; policy is per-tenant (JSON on
> `directory.tenants`), enforced here, consumed by M2 verify. … Hashes are secrets: a rotated
> hash row is deleted/cleared, not retained" (D008 §4, line 123–126)

> "password policy is a per-tenant column (JSON) in `directory.tenants`, NOT a settings engine"
> (D008 §2, line 73–74)

> "credential verifier rows are per-change records (a rotated hash is active-row-replaced;
> superseded rows are deleted/cleared — hashes are secrets, not history)" (D008 grill Q5, line 208–209)

From **D009** (parent, `APPROVED`) — decisions **A4** and **G3**:

> "**A4** — code-enforced: normalize + conflict-check in the write path, no DB constraint. …
> DB uniqueness comes with the M1.4 `identifiers` table (A3's shape, where it belongs)"
> (009 decision A, line 253)

> G3 (decided 2026-10-08, user): "keep `users.email NOT NULL` as canonical contact + **merge key**;
> add the typed `identifiers` table + per-tenant login policy at **M1.4** (credential seam). The
> *enabled set* of unique identifiers is tenant-config (code …); the DB index is static per type
> (race backstop) and `username` is always-on (default, non-removable); email reuse-after-tombstone
> handled in code (decision A)" (009 decision G, line 259)

From **D010** (parent, `APPROVED`) — **Q11**: username is an identifier, not an attribute:

> "Because it is an identifier, not a profile attribute: Kratos keycloak both model username as a
> credential/identifier field outside the profile schema; decision G3 (009) routes it to the typed
> `identifiers` table at M1.4 (`UNIQUE(tenant_id,type,normalized_value)`, always-on unique username
> + per-tenant login policy)" (010 §8 Q11, line 508)

From **D007** (§8, binding): "15-char default password policy behind configurable engine";
NIST SP 800-63B-4 + ASVS 5.0 as the policy targets (research-tracked).

## 3. Design (implementation-ready)

### 3.1 Migration `modules/directory/migrations/000004_credentials.{up,down}.sql`

Same idioms as 000001–000003 (idempotent rule 11; RLS policies drop-then-create; grants
re-run). Up:

```sql
-- D011 M1.4 (DRAFT): credentials + typed identifiers + per-tenant auth policy columns.
-- Idempotent by rule 11 (STRUCTURE); policies drop-then-create; grants re-run.

-- Per-tenant policies (D008 §2: policy is a per-tenant JSON column on tenants, NOT a
-- settings engine). Validation is server-side (package passwordpolicy); the DB only
-- stores. Defaults MUST stay in lock-step with passwordpolicy.Default() / identifiers
-- login policy (single source of truth is the Go package; this default is the seed
-- value new/legacy rows get).
ALTER TABLE directory.tenants ADD COLUMN IF NOT EXISTS password_policy jsonb
    NOT NULL DEFAULT '{"min_length":15,"max_length":64,"deny_list":true}'::jsonb;
ALTER TABLE directory.tenants ADD COLUMN IF NOT EXISTS login_policy jsonb
    NOT NULL DEFAULT '{"enabled_identifier_types":["username"]}'::jsonb;

-- credentials: one ACTIVE verifier per (tenant, user, kind). phc_hash is a
-- self-describing PHC string ($algo$v$params$salt$digest) — algorithm+params travel with
-- the hash, so a registry-default switch never breaks existing hashes (D011 §3.3).
-- kind is free text (no CHECK) so M2 adds webauthn/totp rows without a constraint migration.
-- These rows are NOT history: rotation overwrites the row; superseded hashes are
-- cleared, never retained (D008 §7.2 Q5). Hashes are secrets — never a log/audit payload.
CREATE TABLE IF NOT EXISTS directory.credentials (
    id         uuid PRIMARY KEY,
    tenant_id  text NOT NULL CHECK (tenant_id <> ''),
    region     text NOT NULL CHECK (region <> ''),
    user_id    uuid NOT NULL REFERENCES directory.users(id),
    kind       text NOT NULL DEFAULT 'password',
    phc_hash   text NOT NULL CHECK (phc_hash <> ''),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT credentials_one_active UNIQUE (tenant_id, user_id, kind)
);

-- identifiers: typed login identifier per G3 (Kratos identity_credential_identifiers shape).
-- value = display form; normalized_value = PRECIS-normalized lookup key (uniqueness lives on
-- the NORMALIZED value: case/width-insensitive). username always-on (G3); email/phone per
-- login_policy. Rows released when a user leaves (M1.5 delete path).
CREATE TABLE IF NOT EXISTS directory.identifiers (
    id               uuid PRIMARY KEY,
    tenant_id        text NOT NULL CHECK (tenant_id <> ''),
    region           text NOT NULL CHECK (region <> ''),
    user_id          uuid NOT NULL REFERENCES directory.users(id),
    type             text NOT NULL CHECK (type IN ('username','email','phone')),
    value            text NOT NULL CHECK (value <> ''),
    normalized_value text NOT NULL CHECK (normalized_value <> ''),
    verified         boolean NOT NULL DEFAULT false,
    created_at       timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT identifiers_unique UNIQUE (tenant_id, type, normalized_value)
);

-- exactly one username per user (always-on identifier); email/phone may be multi/missing.
CREATE UNIQUE INDEX IF NOT EXISTS ux_identifiers_one_username
    ON directory.identifiers (tenant_id, user_id) WHERE type = 'username';

ALTER TABLE directory.credentials  ENABLE ROW LEVEL SECURITY;
ALTER TABLE directory.credentials  FORCE ROW LEVEL SECURITY;
ALTER TABLE directory.identifiers  ENABLE ROW LEVEL SECURITY;
ALTER TABLE directory.identifiers  FORCE ROW LEVEL SECURITY;

DROP POLICY IF EXISTS credentials_tenant ON directory.credentials;
CREATE POLICY credentials_tenant ON directory.credentials
    USING (tenant_id = current_setting('app.tenant_id', true))
    WITH CHECK (tenant_id = current_setting('app.tenant_id', true));
DROP POLICY IF EXISTS identifiers_tenant ON directory.identifiers;
CREATE POLICY identifiers_tenant ON directory.identifiers
    USING (tenant_id = current_setting('app.tenant_id', true))
    WITH CHECK (tenant_id = current_setting('app.tenant_id', true));

-- tenant_app: full write set (rotation = UPDATE, superseded = DELETE — credentials are not
-- append-only; only audit/schema_versions are). system_batch: ALL (instance-level jobs).
GRANT SELECT, INSERT, UPDATE, DELETE ON
    directory.credentials, directory.identifiers TO tenant_app;
GRANT ALL ON directory.credentials, directory.identifiers TO system_batch;
```

Down (drop child before parent; drop the added columns):

```sql
DROP TABLE IF EXISTS directory.identifiers CASCADE;
DROP TABLE IF EXISTS directory.credentials CASCADE;
ALTER TABLE directory.tenants DROP COLUMN IF EXISTS password_policy;
ALTER TABLE directory.tenants DROP COLUMN IF EXISTS login_policy;
```

### 3.2 Password policy (pure package — `modules/directory/internal/passwordpolicy`)

```go
// Policy is the enforced, per-tenant password policy (D011 §3.2, NIST SP 800-63B-4).
// JSON tags are the tenants.password_policy wire shape (values validated by Parse).
type Policy struct {
    MinLength int  `json:"min_length"` // single-factor SHALL ≥ 15 (D007); valid range [8, 64]
    MaxLength int  `json:"max_length"` // NIST SHOULD permit ≥ 64; valid range [MinLength, 1024]
    DenyList  bool `json:"deny_list"`  // consult the embedded common-password list at set-time (NIST SHALL)
}
```

- `func Default() Policy` → `{MinLength: 15, MaxLength: 64, DenyList: true}` — the single source
  of truth; §8 Q5 decides the column shape, and the JSON default ships in the migration constant.
- `func DefaultJSON() json.RawMessage` → the canonical `{"min_length":15,"max_length":64,"deny_list":true}`
  used by the migration constant and by seed/assert in tests (must byte-match §3.1).
- `func Parse(raw json.RawMessage) (Policy, error)` — deny-closed: decode into
  `map[string]json.RawMessage` first; unknown keys **rejected** (allowed: `min_length`,
  `max_length`, `deny_list`); a present key whose value is JSON `null`, the wrong type, or
  out-of-range ⇒ `ErrInvalidPolicy` (**null is NOT treated as missing**); a **missing** key
  falls back to `Default()`'s value (so tenants may override one field). Bounds: min<8 || min>64
  ⇒ error; max<min || max>1024 ⇒ error; `deny_list` must be bool.
- `func (p Policy) Validate(password []byte) []error` — returns one error per violated rule:
  - `ErrTooShort` (len(code-points) < MinLength; **code-point count**, not bytes — NIST rule 4),
  - `ErrTooLong` (len > MaxLength),
  - `ErrOnDenyList` (only when `p.DenyList`; matches only whole passwords with len ≥ MinLength —
    ASVS 6.2.4, NIST "entire password SHALL be subject to comparison").
  No composition rules (NIST SHALL NOT impose any).
- `denylist.txt` (`//go:embed`, package-level): top **3000** common passwords, one per line, `<LF>`
  terminated, UTF-8. Source: SecLists `CommonCredentialSets/10k-most-common.txt` (MIT), trimmed to
  the top 3000, with a provenance header (source URL + license + generation date) inside the file.
  Loaded once at package init into a `map[string]struct{}`; entries shorter than a caller's
  MinLength are skipped at compare time (kept verbatim in the file for the max-length tenant).
  Empty/comment lines (`# …`/`// …`) allowed; trailing `\r` stripped.
  **Sealed (extension filter §0b):** the embedded corpus is sealed at M1.4 — a deny-list source is
  a compliance/breach-list surface orgs will want their own data for, so a pluggable list source
  (or HIBP `HaveIBeenPwned` at verification) is deliberately decided at **M2** as its own seam;
  M1.4 ships the single correct embedded default. This reasoning, not silence, is the seal.
- Exported pipeline: `func CheckDenyList(p Policy, password []byte) bool` (used by `Validate`).
- Exported errors (errors.go): `var ErrTooShort`, `ErrTooLong`, `ErrOnDenyList`, and
  `ErrInvalidPolicy` (wraps Parse reasons; deny-closed).
- Files: `internal/passwordpolicy/{policy,denylist,errors}.go`, `denylist.txt`,
  `policy_test.go` (unit; no DB).

Default-policy jsonb byte-string (`DefaultJSON`), lock-step enforced by a unit test
(`TestDefaultJSONMatchesMigration` in `policy_test.go`): the test file **hard-codes the literal
`{"min_length":15,"max_length":64,"deny_list":true}`** (a `//go:embed` cannot reach `../migrations/`,
and a relative path read would make the unit test filesystem-dependent); a comment cross-references
`000004_credentials.up.sql` §3.1 as the migration twin, and the assertion is
`string(passwordpolicy.DefaultJSON()) == literal`. Both sides are documented single-source helpers
feeding one truth.

### 3.3 Hasher SPI seam (`libs/spi/hasher.go` + `internal/hasher` impls)

Interface (narrow; consumers — the credential store — depend only on it):

```go
// PasswordHasher hashes and verifies passwords. Encoded strings are self-describing PHC
// strings ($algorithm$params$salt$digest) — algorithm + cost params travel with the hash,
// so a registry default change never orphans existing hashes (D011 §3.3).
type PasswordHasher interface {
    HashPassword(password []byte) (string, error)
    VerifyPassword(encoded string, password []byte) (bool, error)
}

const DefaultPasswordHasher = "argon2id"
```

Registry (mirror `publisher.go` exactly: `sync.RWMutex` map + current name; duplicate register =
error; unregistered default = error) **plus a lookup by name** for verification demux:

```go
func RegisterHasher(name string, h PasswordHasher) error
func SetDefaultHasher(name string) error
func DefaultHasher() (PasswordHasher, error)
func LookupHasher(name string) (PasswordHasher, error) // verification demux (§3.3)
```

**PHC encoding** (implemented in `internal/hasher/phc.go`; OWASP 2026 baselines unless grills
change them — §8 Q1):

| Registry name | Format | Params | x/crypto call |
| --- | --- | --- | --- |
| `argon2id` (default) | `$argon2id$v=19$m=131072,t=2,p=<NumCPU×2>$<salt>$<key>` | m=131072 KiB (128 MiB), t=2, p=`runtime.NumCPU()*2` (kratos default, host-dependent — §8 Q1); salt 16 B, key 32 B | `argon2.IDKey(pw, salt, t, m, p, 32)` |
| `scrypt` | `$scrypt$N=131072,r=8,p=1$<salt>$<key>` | N=2^17, r=8, p=1; salt 16 B, key 32 B | `scrypt.Key(pw, salt, N, r, p, 32)` |
| `pbkdf2-sha256` | `$pbkdf2-sha256$i=600000$<salt>$<key>` | i=600000, PRF HMAC-SHA-256 (NIST SP 800-132, FIPS path); salt 16 B, key 32 B | `pbkdf2.Key(pw, salt, 600000, 32, sha256.New)` |

- Salt = `crypto/rand` 16 bytes per hash; digest = the derived key, both `base64.RawStdEncoding`
  (kratos-identical `hash/hasher_argon2.go:74-79`). `phc.go` Split on `$` — exactly 6 parts for
  argon2id (`$algo$v$m,t,p$salt$key`), 5 parts for scrypt/pbkdf2 (`$algo$params$salt$key`);
  unknown algorithm prefix → error (deny-closed); parse failure → error, never a panic.
- `HashPassword`: kratos-verified params (v=19); returns the PHC string.
- `VerifyPassword(encoded, password)`: parse name + params from `encoded` (NOT from package
  state), recompute the key, compare with `crypto/subtle.ConstantTimeCompare` (length-safe);
  malformed/unknown → `(false, error)`.
- Verification **demux** (in the store, §3.4): the *stored* hash names its own algorithm; the
  store calls `spi.LookupHasher(name)` then `VerifyPassword`. A future default switch
  (org prefers scrypt) still verifies existing argon2id rows. If `LookupHasher` fails → error
  (deny-closed; treat as "cannot verify", never as "verified").
- **Wiring (explicit, mirrors the `spi.Publisher` precedent — `cmd/asmita/main.go:136`
  `spi.Register(spi.DefaultPublisher, …)`; NOT `init()`).** `internal/hasher` exposes ONE
  registration entry point that builds the shipped KDFs from a **`Config`** (so even the
  *parameters* of the default provider are plug-and-play, not a compile-time constant):

  ```go
  // Config carries the shipped defaults' parameters. Config.Default() = the §8 Q1 baseline.
  // An org NEVER edits this file: either pass its own Config at wiring (for incumbent KDFs)
  // or register its own provider on the spi registry (custom name + SetDefaultHasher).
  type Config struct {
      Argon2Memory      uint32 // KiB
      Argon2Iterations  uint32
      Argon2Parallelism uint8
      ScryptN, ScryptR, ScryptP int
      Pbkdf2Iterations int
  }
  func ConfigDefault() Config

  // Register installs the shipped KDFs (argon2id, scrypt, pbkdf2-sha256) from cfg and selects
  // DefaultPasswordHasher. Call exactly once per process, at the wiring layer (duplicate
  // registration errors loudly by registry contract).
  func Register(cfg Config) error
  ```

  **Plug-and-play contract (the user's directive in the §8 Q-record):** choosing a *different
  provider* never touches core — `spi.RegisterHasher("my-fips-hash", impl)` +
  `spi.SetDefaultHasher("my-fips-hash")` anywhere (a deployment's wiring; a `plugins/` module);
  verification still demuxes old rows by the algorithm name embedded in each PHC string.
  Choosing *different params for the shipped providers* is the `Config` above — the wiring layer
  supplies it (env-derived at M1.5). Both seams ship proved by test 20 (provider swap) and the
  Config test (params swap, unit test 5b in `hasher_test.go`).

  Who calls it:
  - **M1.5 wiring** — `cmd/asmita/main.go` calls **`directory.RegisterHashers(cfg) error`**, an
    exported wrapper at the `modules/directory` package root (`modules/directory/doc.go`, one
    function that calls `internal/hasher.Register(cfg)`) — required because `internal/hasher` is
    Go-`internal` and importable only from inside `modules/directory`; `cmd/asmita` cannot see it.
    `cfg` is built from env vars there (`ASMITA_HASHER_ARGON2_MEMORY` KiB,
    `ASMITA_HASHER_ARGON2_ITERATIONS`, `ASMITA_HASHER_ARGON2_PARALLELISM`, analogously for
    scrypt/pbkdf2) — **env-only config, rule 7** — falling back to `ConfigDefault()`; an empty env
    is the §8 Q1 baseline. (No env plumbing in M1.4 — zero-config `ConfigDefault()`.)
  - **M1.4 scope** — nothing in the running binary consumes the seam yet, so the M1.4
    `+integration` test packages (`credentials` and `identifiers` tests) each call
    `hasher.Register(hasher.ConfigDefault())` in an `init()` (each test package is its own binary
    — no double call; a store without a registered default hits `DefaultHasher()`'s error path,
    deny-closed).
  - Constructors (registered by `Register(cfg)` from cfg; tests construct their own instances
    directly): `func NewArgon2id(memory uint32, iterations uint32, parallelism uint8)
    spi.PasswordHasher`, `func NewScrypt(N, r, p int) spi.PasswordHasher`,
    `func NewPBKDF2SHA256(iterations int) spi.PasswordHasher` — each returns a hasher whose
    `HashPassword` emits the PHC string with those params and whose `VerifyPassword` reads the
    encoded string's own params.
  - Files: `internal/hasher/{phc,argon2id,scrypt,pbkdf2,register}.go` (the registry itself stays
    in `libs/spi` — `internal/hasher` only calls it), `hasher_test.go` (unit, no DB).

`libs/spi/hasher.go` + `libs/spi/hasher_test.go` (mirror `publisher_test.go`: register a fake,
`SetDefaultHasher("fake")`, `DefaultHasher()` returns it, consumer code unchanged; double-register
and unregistered-default paths error). The `libs/spi` test may NOT reference `argon2id`/`modules/
directory` (libs import no modules — STRUCTURE boundary, incl. test files); it exercises the
registry with its own named fake only. The argon2id-registered assertion lives in the
`modules/directory` integration tests (test 20, §5).

### 3.4 Credential store (`modules/directory/internal/credentials`, package `credentials`)

```go
// Store persists active credential hashes for users (D011 §3.4). All methods run on the
// tenant_app pool inside tenancy.Begin (RLS is the only gate). Hashes are secrets: nothing
// here logs phc_hash or plaintext.
type Store struct{ pool *pgxpool.Pool }
func New(pool *pgxpool.Pool) *Store

// SetPassword enforces the tenant's password policy OFF the write path (deny-closed:
// a policy that cannot be parsed, or a missing tenants row, is a denial) — then hashes via
// the registry DEFAULT hasher and upserts the active 'password' credential (rotation
// overwrites the row in place; the superseded hash is gone — never retained, D008 §7.2 Q5).
// Returns: ErrInvalidPolicy / ErrTooShort / ErrTooLong / ErrOnDenyList (policy), otherwise
// a DB error. Verify-after-create is a caller test (SetPassword then Verify / true).
func (s *Store) SetPassword(ctx context.Context, tenantID, region, userID string, plaintext []byte) error

// Verify checks plaintext against the stored 'password' credential for the user. The hash
// names its own algorithm; Select + LookupHasher + VerifyPassword (demux, §3.3). No credential
// row exists -> (false, nil) (M2 treats as invalid credentials; no existence oracle in the
// error shape). Parse/lookup/db errors -> (false, err) (deny-closed: never "verified").
func (s *Store) Verify(ctx context.Context, tenantID, userID string, plaintext []byte) (bool, error)

// Remove deletes every credential row for the user (clear secrets on user tombstone; M1.5).
func (s *Store) Remove(ctx context.Context, tenantID, userID string) error
```

Implementation detail (`SetPassword`):
1. `tx, err := tenancy.Begin(ctx, s.pool, tenancy.Tenant{ID: tenantID, Region: region})`; defer rollback.
2. `SELECT password_policy FROM directory.tenants WHERE id = $1` (tenant_app SELECT already
   granted on `tenants`). `pgx.ErrNoRows` → `ErrNoTenant` (deny). Parse → error ⇒
   `fmt.Errorf("%w: %v", ErrInvalidPolicy, err)` (deny).
3. `p.Validate(plaintext)` → any error → return it (NO hash work for a rejected password —
   anchors the argon2 DoS surface to policy-valid attempts only).
4. `h, err := spi.DefaultHasher()`; `enc, err := h.HashPassword(plaintext)` (params from §8 Q1).
   **Zero-lease:** after hashing, zero the **caller's** backing array in place
   (`for i := range plaintext { plaintext[i] = 0 }`). That is a caller-visible side effect, and
   doc.go MUST state the contract plainly: callers pass a fresh slice per call; the store never
   reads it afterwards. (No local copy exists to zero — the slice is shared.)
5. `INSERT INTO directory.credentials (id, tenant_id, region, user_id, kind, phc_hash) VALUES ($1,…, 'password', $2) ON CONFLICT (tenant_id, user_id, kind) DO UPDATE SET phc_hash = EXCLUDED.phc_hash, updated_at = now()` (id = new uuid, minted via `ids.New()` — same as 010).
6. `tx.Commit`.

Errors (errors.go): `ErrNoTenant`, `ErrInvalidPolicy`, re-exported policy sentinels for the
store surface (`ErrTooShort`, `ErrTooLong`, `ErrOnDenyList`) — the store returns the policy
package's errors directly (single sentinel set, imported).

### 3.5 Identifiers (`modules/directory/internal/identifiers`, package `identifiers`)

PRECIS normalization (kratos-identical recipe, `x/text/secure/precis` + `x/text/unicode/norm`):

```go
// NormalizeIdentifier returns the canonical lookup form for a raw identifier.
// trim → PRECIS FreeformClass(FoldWidth, LowerCase, DisallowEmpty, BidiRule, NFKC,
// Disallow(Bidi_Control ∪ Other_Default_Ignorable_Code_Point ∪ Unicode.Other ∪
// Noncharacter_Code_Point)) → type-specific shape:
//   username: result as-is                      (bounds §8 Q6: min 3, max 64 code points)
//   email:    addr-spec ONLY — net/mail.ParseAddress then reject if DisplayName != ""
//             or the raw string differs from the parsed Address (no whitespace/display form);
//             fold the addr-spec via the same PRECIS profile (lowercases; NFKC)
//   phone:    must match ^\+[1-9][0-9]{6,14}$ (E.164); kept as-is
//
// Precedence of errors (first to fire): the PRECIS profile itself (ErrInvalidIdentifier) →
// empty-after-trim (ErrInvalidIdentifier) → len(bytes) > 255 (ErrTooLong — the DB text bound;
// e.g. 64 CJK Ext-B letters U+20000 (4 B each) = 256 bytes trips this before the code-point cap;
// NOTE: emoji-only input never reaches this bound — it fails the PRECIS BidiRule first and yields
// ErrInvalidIdentifier; an LTR letter is required for a pure byte-length vector) → type-specific shape
// (ErrInvalidIdentifier) → code-point bounds for username, min 3 / max 64 (ErrTooShort /
// ErrTooLong). ErrTooShort and ErrTooLong are shared with passwordpolicy ONLY by name —
// identifiers defines its own copies in errors.go so neither package imports the other:
// ErrInvalidIdentifier, ErrIdentifierTaken, ErrTooShort, ErrTooLong, ErrUsernameProtected,
// ErrUsernameAlreadySet.
func NormalizeIdentifier(typ, raw string) (string, error)
func NormalizeUsername(raw string) (string, error)
func NormalizeEmail(raw string) (string, error)
func NormalizePhone(raw string) (string, error)
```

Store:

```go
type Store struct{ pool *pgxpool.Pool }
func New(pool *pgxpool.Pool) *Store

// Ensure inserts (or no-ops) the identifier for userID. Idempotent per user per type.
func (s *Store) Ensure(ctx, tenantID, region, userID string, typ, raw string, verified bool) error

// Remove deletes the identifier row (M1.5 un-set email-as-identifier). Rejects typ='username':
// G3's "username always-on (default, non-removable)" (009 decision G, D011 §2.1) — a guard,
// error ErrUsernameProtected, not just documentation.
func (s *Store) Remove(ctx, tenantID, userID string, typ string) error

// RemoveAll releases every identifier for the user. RemoveAll is the ONLY path that releases a
// username (M1.5 delete / tombstone; reuse-after-tombstone, decision A). It needs no typ guard.
func (s *Store) RemoveAll(ctx, tenantID, userID string) error

// Lookup maps a raw identifier to a user ID (M2 login). Exact-match on the NORMALIZED value.
func (s *Store) Lookup(ctx, tenantID string, typ, raw string) (userID string, found bool, err error)
```

**Ensure walkthrough** (mirrors 010's `publishOnce` retry pattern — one retry, then propagate).
The distinguishing rule is **which constraint fired**: the retry-once happens ONLY for a race on
the NORMALIZED-value unique (`identifiers_unique`); the username one-per-user partial index
(`ux_identifiers_one_username`) is an *invariant*, never retried — a second, *different* username
for the same user means the caller asked to overwrite (Ensure never overwrites):
1. Normalize (`NormalizeIdentifier(typ, raw)`) off-tx; invalid → return the identifier error.
2. `tx := tenancy.Begin(…)`; `defer tx.Rollback()`.
3. Pre-checks in-tx:
   a. `SELECT user_id FROM directory.identifiers WHERE tenant_id=$1 AND type=$2 AND
      normalized_value=$3` — found: same `user_id` → `Commit`, success (idempotent no-op — the
      existing row, **including its `verified` flag, is left untouched**; flipping verification is
      a future explicit setter, out of M1.4 scope); different `user_id` → `ErrIdentifierTaken`.
   b. **only when `typ='username'`**: `SELECT id FROM directory.identifiers WHERE tenant_id=$1
      AND user_id=$2 AND type='username'` — found ⇒ `ErrUsernameAlreadySet` (G3 one-username
      invariant; step 3a already returned the no-op for the *same* value, so any row here proves
      a DIFFERENT username — Ensure never changes/overwrites it).
4. `INSERT (id=ids.New(), tenant_id, region, user_id, type, value=raw, normalized_value, verified)`.
5. `Commit`. On `23505` (a racing writer won between step 3 and 4 — the tx is aborted): inspect
   `*pgconn.PgError.ConstraintName`:
   - `identifiers_unique` (the true race): roll back, re-run **once** from step 2 in a fresh
     `tenancy.Begin`; the re-run's step 3a resolves deterministically (same-user no-op / taken).
     A second `identifiers_unique` 23505 on the retry propagates as a DB error (defensive).
   - `ux_identifiers_one_username`: no retry — a different username won the slot between 3b and 4
     ⇒ `ErrUsernameAlreadySet` (the invariant, not a data race on values).
   - any other constraint: propagate (defensive; never guessed).

Type strings live in `identifiers`; the login policy (`tenants.login_policy`) decides *which* calls
M1.5 makes — the store always enforces uniqueness (DB race backstop, G3). M1.4 ships the
`enabled_identifier_types` reader as a small helper
`func EnabledTypes(raw json.RawMessage) (map[string]bool, error)` — deny-closed: **unknown type
strings are REJECTED** (exactly the `Parse` posture — the allowed set is `{"username","email",
"phone"}`, i.e. the table CHECK's type list); a missing key / `{}` → default `{"username":true}`;
non-object body → error. So M1.5 + M2 consumers share one parser and a typo like
`"national_id"` cannot silently enable a type the table can't hold.

### 3.6 Deps (`modules/directory/go.mod` + `STRUCTURE.md` §5)

- Add `golang.org/x/crypto` (sub-packages `argon2`, `scrypt`, `pbkdf2`) as a direct require —
  already "adopted (M1.4)" in `STRUCTURE.md` §5; update the row to name the three sub-packages.
- Promote `golang.org/x/text` (v0.42.0, already in go.sum via pgx) to a direct require for
  `secure/precis` + `unicode/norm` — new §5 row: "PRECIS + UTF-NFKC normalization of login
  identifiers (kratos-identical); stdlib has no Unicode normalization/PRECIS" (small-libs: same
  x-lib family already adopted; sub-package usage, not a framework).
- No other new deps. Deny-list is a data file, not a dependency (§3.2 provenance).

### 3.7 Same-change docs + repo surfaces touched

- `modules/directory/README.md`: tables row, key-invariants (credential rows are secrets + not
  history; identifier normalization; policy default), where-things-live rows, deps.
- `docs/STRUCTURE.md` §5 (x/crypto row amend + x/text row) and §2 rule list untouched.
- `MILESTONES.md` row 1.4 tick at close.
- `cmd/asmita/internal/migrate/migrate_integration_test.go` `TestDirectoryMigrationUpDownUp`:
  Down now reverts **000004** (assert `credentials`+`identifiers` absent, `password_policy`/
  `login_policy` columns absent; `schema_versions`+`schema_config` and data tables still
  present); Up restores all (+ columns).
- Research report + this design (git-tracked).

## 4. Concurrency, races, edge cases

- **Concurrent SetPassword (same user):** single row upsert — last-writer-wins on the hash;
  the UNIQUE(tenant_id,user_id,kind) makes it a plain upsert, no 23505 surface. No retry needed.
- **Concurrent Ensure(same normalized value, different users):** UNIQUE(tenant_id,type,
  normalized_value) 23505 → constraint-name `identifiers_unique` → fresh-tx retry-once → step-3a
  pre-check resolves (same user → no-op, else ErrIdentifierTaken). Different-value username on
  same user: pre-check 3b returns ErrUsernameAlreadySet; the racing-window 23505 on
  `ux_identifiers_one_username` maps to the same sentinel, never retried (§3.5).
- **Policy change mid-flight:** SetPassword reads the policy in the same tx that writes — a policy
  bump is linearizable with the write (single statement after read).
- **Missing tenants row → deny** (never default-open). **Unparseable policy → deny**.
- **Argon2 cost during policy parse tx:** the hash runs after validation inside the same tx
  (~200–500 ms at the kratos-grade 128 MiB baseline, §8 Q1) — acceptable for M1.5 admin ops
  (create/reset); M2 login verify is a separate read path and its concurrency budget must
  account for 128 MiB × concurrent verifies (host sizing; the p=NumCPU×2 parallelism is
  host-dependent by choice). Param changes are a §8-Q1 follow-up knob.
- **Zero-lease:** SetPassword zeroes the caller's plaintext slice in place after hashing; doc.go
  makes the caller-supplied-slice contract explicit. Verify never copies plaintext into logs.
- **M1.5 same-tx audit (evolution, not a promise):** M1.4 store methods own their tx
  (`SetPassword` step 1) — that is the 010 F7 precedent and stays. D008's one-tx
  write+outbox+audit is honored the moment a mutation API exists: M1.5 will refactor the store's
  methods into **tx-accepting variants** (`SetPasswordTx(ctx, tx pgx.Tx, …)`) and have the API
  handler open the tx, call the store, then `RecordAudit` on that same tx. The M1.4 single-tx
  body is exactly the inner block M1.5 wraps; nothing here is written in a way M1.5 must undo.

## 5. Test plan (enumerated; unit + integration)

Unit, `passwordpolicy` (`policy_test.go`):
1. `Default()` = {15,64,true}; `DefaultJSON()` byte-equals the §3.1 migration constant.
2. Parse: minimal object `{}` → `Default()`; single-field overrides; unknown key ⇒ error;
   `min_length` 0/7/65 ⇒ errors; `max_length` < min / >1024 ⇒ errors; non-object ⇒ error;
   **`{"min_length":null}` and `{"deny_list":null}` ⇒ ErrInvalidPolicy (null ≠ missing)**.
3. Validate: 14-char ⇒ ErrTooShort; 15 ⇒ pass; 65 ⇒ ErrTooLong; 64 ⇒ pass; code points counted
   (10 × "é" = len 10, not 20 bytes); deny-list off ignores the list; deny-list on rejects a
   listed password whose len ≥ MinLength and whole-matches (substring of a longer password passes).
4. Deny-list loader: file embedded, non-empty, `CheckDenyList` hit on a known entry (e.g. a
   fixture entry), trimmed CR, comments skipped.

Unit, `internal/hasher` (`hasher_test.go`):
5. argon2id/scrypt/pbkdf2 round-trip: Hash → Verify(true); wrong password → Verify(false,nil).
5b. **Params plug-and-play:** build an argon2id instance from a non-default `Config` value
    (`NewArgon2id(cfg.Argon2Memory, cfg.Argon2Iterations, cfg.Argon2Parallelism)` with custom
    values) → its `HashPassword` emits a PHC string carrying those params (assert the
    `m=`/`t=`/`p=` substrings), and `VerifyPassword` re-reads them from the string (round-trip) —
    proving params ride the wiring's Config, not a package constant. (Production calls
    `Register(cfg)` exactly once with that cfg; a second Register would error by registry
    contract — covered by spi test 10.)
6. Same plaintext → two hashes differ (fresh salts).
7. PHC idempotence: verify works with a hard-coded fixture string per algorithm ($…$ literal),
   proving params are read from the string, not package state.
8. Malformed strings (3 parts, 7 parts, unknown `$algo$`, garbage params) ⇒ error, no panic.
9. Constant-time compare path exercised (length-mismatch encoded vs key).

Unit, `libs/spi` (`hasher_test.go`):
10. Registry behavior with a **self-registered fake** (never `argon2id` — `libs` may not import
    modules): Register/SetDefault/Default happy path; double-register ⇒ error; SetDefault
    unregistered ⇒ error; `LookupHasher` returns the registered impl. (The argon2id-registered
    after-`Register()` assertion lives in the module integration tests, test 20.)

Unit, `identifiers` (`normalize_test.go`):
11. Vectors (kratos-adapted): `" Alice@Example.COM "`→`alice@example.com`; `"Ａlice"` (full-width
    A) → `alice`; leading/trailing + internal spaces trimmed by PRECIS rules (Freeform trims
    leading/trailing); empty ⇒ ErrInvalidIdentifier; `"a"` (username) ⇒ ErrTooShort; 65-char ⇒
    ErrTooLong; **`strings.Repeat("𠀀",64)` (U+20000 CJK Ext-B letter, 4 B × 64 = 256 bytes) ⇒
    ErrTooLong via the byte bound** (correction 2026-10-09: the earlier "64 emoji" vector was
    wrong — emoji-only input fails PRECIS BidiRule first ⇒ ErrInvalidIdentifier, covered as a
    separate case); phone
    `"+14155552671"` ok, `"14155552671"`/`"+1a"` ⇒ errors; email without `@` ⇒ error; email
    **with display name `"Alice <alice@example.com>"` ⇒ error (addr-spec only)**; email with
    internal space `"ali ce@example.com"` ⇒ error.

Integration, `internal/credentials` (`credentials_integration_test.go`, `+integration`, patterns
from `store_integration_test.go`):
12. SetPassword → Verify true (verify-after-create, M1.4 done-when).
13. Verify wrong password → (false, nil).
14. Rotation: SetPassword(A) then SetPassword(B) ⇒ only B verifies; the row count is 1 and
    `updated_at` advanced (superseded hash cleared, never retained).
15. Policy denial: short password (length < tenant min) ⇒ ErrTooShort and **no** credential row
    written (count unchanged); a tenant whose policy is a NON-object ⇒ ErrInvalidPolicy and no
    row; a tenant whose policy has a key = `null` (`{"min_length":null}`) ⇒ ErrInvalidPolicy and
    no row (null ≠ missing).
16. Missing tenant ⇒ ErrNoTenant (deny-closed).
17. Remove ⇒ Verify (false,nil) and zero rows.
18. Isolation: tenant B cannot see/alter A's credential (RLS + cross-tenant Verify → (false,nil)).
19. Grant matrix: tenant_app has SELECT/INSERT/UPDATE/DELETE on `credentials`+`identifiers`;
    system_batch ALL on both (has_table_privilege, 010-pattern).
20. Override proof: `spi.SetDefaultHasher("fake")` (a test hasher that stores a recognizable
    marker) → SetPassword persists + Verify works; restore `SetDefaultHasher("argon2id")`.
    **Registration assertion:** after the package's `init()` ran `hasher.Register()`,
    `spi.LookupHasher("argon2id")` and `spi.DefaultHasher()` are both non-nil and a
    Hash→Verify round-trip through the registered default succeeds (params from §8 Q1).
21. **Secret-absence proof (MILESTONES done-when "logs" + D008 §6 row 4 "test asserts
    absence"):** a `slog` handler with captured output wraps `SetPassword` and `Verify`; assert
    neither the plaintext (`"hunter2"`) nor the persisted `phc_hash` value appears in any
    emitted record — including error records returned and logged by the test harness.

Integration, `internal/identifiers` (`identifiers_integration_test.go`, `+integration`):
22. Ensure username for user U → Lookup(raw with different case/width) → U (normalized match).
23. Ensure same username for user V → ErrIdentifierTaken (no second row).
24. Ensure same username again for U → no-op success (idempotent), one row; **re-Ensure with a
    different `verified` value leaves the row unchanged (verified stays as first written)**.
25. Ensure a SECOND, DIFFERENT username for U ("bob" after "alice") → **ErrUsernameAlreadySet**
    (pre-check 3b) and the row count stays 1 — G3 one-username invariant, Ensure never
    overwrites; re-Ensure of the SAME value stays the test-24 no-op.
26. Remove(email) → Lookup not found → release: Ensure same email for V now succeeds
    (reuse-after-tombstone, decision A). **Remove(username) on a live user ⇒ ErrUsernameProtected
    and the row still exists** — G3 non-removable.
27. RemoveAll → zero rows; Ensure after RemoveAll works (username included — the only release path).
28. Isolation: tenant B cannot see/`Ensure` into A's set (ids in B succeed even when A holds one).
29. `EnabledTypes`: default `{username}`; `{"enabled_identifier_types":["username","email"]}`
    parses truthy for both; **`["national_id"]` (a type outside the table's CHECK set) ⇒ error
    (deny-closed, no pass-through)**; `{}` → default; non-object body → error.

Integration, `cmd/asmita/internal/migrate` (`migrate_integration_test.go`):
30. `TestDirectoryMigrationUpDownUp` updated for 000004 (§3.7) — Down removes the two tables +
    two columns while 000001–000003 objects remain; Up restores all.

Verify commands: unit via `make check`; integration via `make test-integration`; replay via the
migrate test inside it. Record results + exit status in §10.

## 6. Alternatives & costs (every decision)

| Decision | Option A (chosen) | Option B | Option C |
| --- | --- | --- | --- |
| Argon2 baseline (Q1) | **Kratos-grade: m=131072 KiB (128 MiB), t=2, p=NumCPU×2** — the kratos default (research §1; matches the heaviest mainstream argon2id deployment, generous collision/power headroom); per-login RAM is host-dependent by choice (p) | OWASP 2026 foot-minimum m=19456 (19 MiB) — the OWASP-listed equal-defense floor, cheaper, but skips headroom for a long-lived credential corpus | keycloak m=7168/t=5 — 7 MiB but 5 passes (longer CPU), less headroom per OWASP |
| KDF impls shipped (Q2) | **default argon2id + registered scrypt + pbkdf2-sha256** (D008 §3 "registered alternatives"; ~40 LOC each, x/crypto) | argon2id only + test-only fake swap proof (less code; "alternatives" stay documentation-only, FIPS orgs build their own) | — |
| **Seam proof home (Q7)** | **`plugins/hasher` demo now** (own `go.mod`; registers a swapped-in marker hasher and proves the **registry**-level swap — `SetDefaultHasher`/`DefaultHasher`/`RegisterHasher` on `libs/spi`; the store-level swap proof stays in integration test 20 because `internal/credentials` is Go-internal and `plugins/` may import a module only via its `contract/` package, which has no credstore interface at M1.4) — saves nothing to defer; D008 §4 lines 129–130 "proven by a `plugins/` override test" + STRUCTURE §4 line 107 "any end-user-visible seam is proven by a `plugins/<name>` demo" cite it verbatim | in-module fake-swap test only (test 20) + plugins demo deferred to M1.5 wiring (cheaper now; the seam is inert until the store is wired into the binary) | keep the swap proof as a Go test forever, no plugins demo (breaks the approved parent's wording) |
| Deny-list (Q3) | **embed top-3000 (SecLists, MIT) with provenance header; default ON** — NIST SP 800-63B-4 SHALL, ASVS 6.2.4 | none now; HIBP at M2 (defers a SHALL to the login path) | a "small curated 100" set (below ASVS 3000) |
| Normalization (Q4) | **`x/text` PRECIS FreeformClass recipe (kratos-identical)** — NFKC+fold+lower+bidi screening | hand-rolled trim+lower (drops NFKC/confusables/bidi screening; ~20 LOC) | skip normalization (case-sensitive usernames — breaks "Alice"=="alice" login UX) |
| Policy columns (Q5) | **two JSON columns** `password_policy` + `login_policy` (D008 §2 names the per-tenant password column; G3 login policy is a distinct shape) | one combined `auth_policy` blob (single col but couples two evolution axes) | policy as a settings table (rejected by D008 §2 — "NOT a settings engine") |
| Username bounds (Q6) | **min 3 / max 64 code points, no charset allow-list** (NIST counts code points; kratos imposes none) | min 1, no max (kratos parity; unbounded storage) | charset allow-list `[a-z0-9_-]` (rejects internationalized usernames) |
| Credential row lifecycle | **rotate = upsert overwrite; superseded cleared** (D008 §7.2 Q5) | keep last-N hashes (rejected: hashes are secrets) | append-only credential rows (breaks D008) |
| Verification demux | **LookupHasher(name-from-hash)** (a default switch never orphans rows) | verify via default only (older KDF rows become unverifiable after a switch) | store KDF id column (redundant — PHC encodes it) |
| Per-tenant vs operator algorithm knob (Q8) | **operator-level for M1.4** — algorithm/params fixed by wiring (`Register(Config)`, env-derived at M1.5, §8 Q1b/Q8); per-tenant `hash_algorithm`/`hash_iterations` = M2 extension of password_policy JSON (Parse ours to extend; verify demux unchanged; kratos-style) | full keycloak parity now: `password_policy` carries `hashAlgorithm`/`hashIterations` (PasswordPolicy.java:38,40), `credentials.SetSecret` plumbs tenant policy into encode (PasswordCredentialProvider.java:176,290) — real knob today, but unevaluated policy surface + plumbing through SetCredential at M1.4 | (none) |

## 7. Grill answers (Round 1 self)

1. **Simplest shippable?** Policy package + hasher seam + one store pair + one migration + tests.
   Deletable: HIBP (M2), MFA kinds (M2), env-param wiring (M1.5). The `plugins/hasher` demo is
   in scope per §8 Q7 (user decision; parent D008 names a `plugins/` override proof).
2. **Alternatives** — see §6 nine option rows; each rejected option states its cost.
3. **Breaks first at 10x?** Argon2 wall-time under concurrent M1.5 admin resets (host sizing + the
   OWASP middle-band baseline help); `identifiers` table write contention per tenant on Ensure is
   single-key — fine; migration replay growth is linear.
4. **Contracts?** No event subjects, no OpenAPI. `libs/spi` gains an additive seam (no existing
   surface touched). DB: **000004** (additive).
5. **Immutability?** Credential rows are deliberately NOT append-only (secrets, D008 §7.2 Q5). No
   audit/event rows here (M1.5). Policy columns are mutable per-tenant *config*, not recorded
   history — audit of policy change is an M1.5 mutation. Verified.
6. **Every row `tenant_id`+`region`?** Yes on `credentials` + `identifiers` (+ CHECKs). `tenants`
   columns live on the namespace root (documented no-tenant_id exception, unchanged).
7. **PEP/PDP deny-closed?** M1 store-level: RLS absent-context ⇒ 0 rows; missing policy ⇒ deny;
   unparseable policy ⇒ deny; unknown hasher ⇒ deny (never "verified"); malformed PHC ⇒ error.
8. **Secrets/PII?** `phc_hash` is a secret: never selected into logs, never audit payload, cleared
   on rotation; plaintext zeroed after hashing. `identifiers.value` (email/phone) carries the
   same classification as `users.email` — canonical contact, **PII only where classified**
   (STRUCTURE §6, Conventions — line 145; no new classification change). No new environment
   secrets (parameters are code defaults, env-configurable at M1.5 wiring).
9. **Another module's DB?** No — `directory` schema only.
10. **Write+outbox+audit in ONE tx?** n/a at M1.4 store level (010 F7 precedent: M1.5 adds
    audit/outbox on the mutation tx via `RecordAudit(ctx, tx, …)`). Evolution is specified in
    §4: M1.5 refactors the store methods into tx-accepting variants so its own caller passes the
    tx — the M1.4 single-tx body is the block M1.5 wraps.
11. **go.mod layout holds?** Yes: one module, `libs/spi` grows a seam file; `go.work` unchanged.
12. **SPI seam where extensible?** Yes — `PasswordHasher` interface + registry + 3 shipped
    defaults + plug-and-play in BOTH axes (§8 Q1b, user directive): provider swap via
    `RegisterHasher`/`SetDefaultHasher` (test 20 + plugins demo, §8 Q7) and shipped-KDF params
    swap via wiring `Config` (test 5b). Structurally matches Keycloak's `password-hashing` SPI
    (research 2026-10-09, keycloak + cross-system); the only deliberate divergence is per-tenant
    algorithm selection (§8 Q8 = operator-level at M1.4, tenant knob is an M2 policy-JSON extension). Rest is
    explicitly sealed with reasons (§1).
13. **Deps justified?** `x/crypto` (argon2/scrypt/pbkdf2 — stdlib has none); `x/text`
    (PRECIS/NFKC — stdlib has neither); both already in go.sum; denied-list is data.
14. **LOC deficit?** Modest: ~6 small packages + 1 migration + tests; no scaffolding of M2 shapes.
15. **Demo/verify?** `make check` + `make test-integration` + migrate replay; §10 proof.
16. **MILESTONES row?** 1.4 (issue #73) — exactly that row; password policy per-tenant + verify-
    after-create + hasher/rotation are its exit criteria.
17. **Extensiveness?** Every path above named; a fresh implementer needs no improvisation beyond
    the §8 user answers.

## 8. Counter-questions & corrections

> Record of the **user's** counter-questions/decisions. Open questions at presentation (each with
> a recommended answer; agent asks one at a time in chat, never batching across a dependency):

| # | Question | Answer / decision | Resulting change |
| --- | --- | --- | --- |
| Q1 | **Argon2id default params** (research §1/§6): OWASP m=19456/t=2/p=1 (19 MiB) vs kratos m=131072 (128 MiB)? | **2026-10-08 (user): Kratos-grade** — m=131072 KiB, t=2, p=`runtime.NumCPU()*2` (128 MiB; salt 16, key 32 unchanged) | §3.3 PHC table, constructors, §4 well-time/RAM note, §6 Q1 row |
| Q2 | **Which KDF impls ship?** D008 §3 says scrypt + PBKDF2 are "registered alternatives" — ship all three (~40 LOC each) or argon2id only + a test-only swap proof? | **2026-10-08 (user): all three** — argon2id default + registered scrypt + pbkdf2-sha256 (D008 §3 verbatim; FIPS orgs plug in with zero core change) | §3.3, §6 Q2 row |
| Q3 | **Deny-list at M1.4?** NIST SHALL blocklist at set-time (ASVS 6.2.4 top-3000) → embed top-3000? | **2026-10-08 (user): embed top-3000** — SecLists MIT, provenance header, default ON; HIBP/list-seam is the M2 decision | §3.2, §6 Q3 row |
| Q8 | **Keycloak plug-and-play ideology (user, 2026-10-09 "have you checked keycloak plug and play ideology?")** — checked against the clone (research 2026-10-09): Keycloak's `password-hashing` SPI (`PasswordHashProvider` + factory-by-algorithm-ID + services discovery) + per-row algorithm demux at verify + multi-KDF ship = structurally identical to our seam. Unique delta: Keycloak selects algorithm+iterations **per-realm** via `hashAlgorithm`/`hashIterations` policy values; we fix them at operator/wiring level (`Register(Config)`, §8 Q1b). Decision below. | **2026-10-09 (user): operator-level for M1.4** — kratos-style, matches the plug-and-play directive (operator picks provider/params; per-tenant `hash_algorithm`/`hash_iterations` becomes an M2 extension of the password_policy JSON — deny-closed Parse is ours to extend; verify demux unchanged) | §6 Keycloak row, §7.12, research `2026-10-09-technical-iam-extensibility-and-entity-modeling.md` (Keycloak/Ory/Zitadel/Fosite/SaaS comparison) |
| Q4 | **Normalization**: `x/text` PRECIS (kratos-identical) vs hand-rolled trim+lower? | **2026-10-08 (user): PRECIS** via `x/text/secure/precis` (already indirect v0.42.0; promotes to direct) | §3.5, §6 Q4 row |
| Q5 | **Policy column shape**: two JSON cols (`password_policy` + `login_policy`) vs one combined blob? | **2026-10-08 (user): two columns** — D008 §2 names the per-tenant password column explicitly, G3 the login policy; independent evolution axes | §3.1, §3.5, §6 Q5 row |
| Q6 | **Username bounds**: min 3 / max 64 code points, no charset allow-list? | **2026-10-08 (user): min 3 / max 64 code points, no charset allow-list** (kratos/keycloak parity) | §3.5, §6 Q6 row |
| Q7 | **Where does the seam-override proof live?** D008 §4 + STRUCTURE §4 name a `plugins/` demo for user-visible seams — ship `plugins/hasher` now (own `go.mod`, swapped-in marker hasher, registry-level swap proof) or keep the in-module fake-swap test (test 20) and defer? | **2026-10-08 (user): `plugins/hasher` now** — own go.mod + go.work row; registry-level swap (store-level stays test 20 because `plugins/` imports only `contract/`) | §6 Q7 row, §7.1, §11 (conditional removed), go.work |
| Q1b | **Plug-and-play directive (user, 2026-10-08)**: "follow plug and play ideology — if someone wants to choose a different [provider or params] they can" | **Accepted — plug-and-play is the M1.4 contract, in both axes**: (1) *different provider* → `spi.RegisterHasher("name", impl)` + `SetDefaultHasher` (custom KDF/HSM/FIPS), zero core change; (2) *different params for shipped providers* → `internal/hasher.Register(Config)` built by the wiring layer, env-derived at M1.5 (env-only config, rule 7), `ConfigDefault()` = §8 Q1 baseline | §3.3 (Config + plug-and-play contract + env vars), test 5b (params swap), §6 Q7 row |
| C1 | **Implementation correction (2026-10-09, agent-raised, no user decision needed)**: §5 test 11's "64 emoji (256 bytes) ⇒ ErrTooLong" vector is unreachable — emoji-only input fails PRECIS `BidiRule` first and returns `ErrInvalidIdentifier`. | **Accepted** — replaced the byte-bound vector with `strings.Repeat("𠀀", 64)` (U+20000 CJK Ext-B letter, 4 B each = 256 B, LTR) ⇒ `ErrTooLong`; added a separate `"😀😀😀"` ⇒ `ErrInvalidIdentifier` case. | §3.5 precedence comment, §5 test 11, implementation in `internal/identifiers/normalize_test.go` |

## 9. Approval record

| Date | Who | Decision | Evidence |
| --- | --- | --- | --- |
| 2026-10-09 | user | **APPROVED** (chat) — proceed to implementation of M1.4 per §11 change set | §8 Q1–Q8 answered; research reports `2026-10-09-*`; this doc §1–§11 |

## 10. Consequences & rollback

- **Becomes harder after M2/M4:** renaming `credentials.kind` values or changing the PHC format
  would orphan verifiers; identifier `normalized_value` changes would break login lookups —
  both frozen at M1.4 (PHC format is kratos-verified; normalization is write-time).
- **Rollback:** `down` for **000004** drops the two tables + columns (code packages unused by any
  consumer until M1.5); the `libs/spi` seam is additive and inert if unregistered. No events,
  no consumers on M1.4 surfaces — nothing outside `modules/directory` reads them yet.
- **Proof (verify record, mandated 2026-10-08):** `make check` green (fmt/build/vet/lint/boundary/
  unit incl. §5 1–11 + 5b) + `make test-integration` green (exit 0; §5 12–30 incl. 000004 replay);
  M1.4 row ticked; results + exit status recorded here at close.

**Verify record — 2026-10-09 (agent run, `make dev` Postgres 16 up):**

- `make check` → **exit 0**. fmt clean; build + vet + `golangci-lint` (0 issues, all 9 workspace
  modules incl. `plugins/hasher`); `boundary OK (9 workspace modules)`; unit tests green
  (`libs/spi`, `internal/hasher` 1.4s, `internal/identifiers`, `internal/passwordpolicy`,
  `plugins/hasher`).
- `make test-integration` → **exit 0**. all `+integration` packages green:
  `cmd/asmita/internal/migrate` 0.674s (000004 up→down→up replay), `internal/credentials` 1.198s
  (§5 12–21), `internal/hashers` 2.636s, `internal/identifiers` 2.504s (§5 22–29),
  `internal/passwordpolicy` 3.140s, `plugins/hasher` 0.502s.
- §5 coverage: 1–11 + 5b (unit) and 12–30 (integration incl. 000004 replay) all executed;
  correction C1 applied (LTR byte-bound vector + emoji ⇒ ErrInvalidIdentifier).
- M1.4 row ticked in `MILESTONES.md`.

## 11. Files created/modified (the exact change set)

Created:
- `libs/spi/hasher.go`, `libs/spi/hasher_test.go`
- `modules/directory/doc.go` (package root: `RegisterHashers() error` wrapper over
  `internal/hasher.Register()` — the M1.5 cmd/asmita wiring surface)
- `modules/directory/internal/passwordpolicy/{policy,denylist,errors}.go`, `denylist.txt`,
  `policy_test.go`
- `modules/directory/internal/hasher/{phc,argon2id,scrypt,pbkdf2,register}.go`, `hasher_test.go`
- `modules/directory/internal/credentials/{store,errors,doc}.go`, `credentials_integration_test.go`
- `modules/directory/internal/identifiers/{normalize,store,errors,doc}.go`,
  `normalize_test.go`, `identifiers_integration_test.go`
- `modules/directory/migrations/000004_credentials.{up,down}.sql`
- `plugins/hasher/` (own `go.mod` — `register.go` marker-hasher + swap proof against `libs/spi`;
  §8 Q7 = ship-now) — `go.work` gains the module
- `docs/research/2026-10-08-technical-credentials-identifiers.md` (this pass)

Modified:
- `modules/directory/go.mod`/`go.sum` (x/crypto direct; x/text directly promoted)
- `modules/directory/README.md`, `docs/STRUCTURE.md` §5
- `cmd/asmita/internal/migrate/migrate_integration_test.go` (000004 replay)
- `go.work` (`plugins/hasher` use — §8 Q7)
- `MILESTONES.md` (row 1.4 tick at close)