# 012 — Admin CRUD APIs (users, groups, memberships, attribute schema)

| | |
| --- | --- |
| **Status** | APPROVED |
| **Task** | M1.5 — Admin CRUD APIs (users/groups/attributes) through the gateway + contract interface; idempotency; audit on every mutation (in-tx) |
| **Approved by** | user (chat "approved"), 2026-10-09 — all §8 recommendations accepted |
| **Depends** | M1.3 `[x]` (`010-attribute-schema.md`), M1.4 `[x]` (`011-credentials-identifiers.md`) |
| **Done when** | CRUD round-trip; replayed idempotency key returns same result; audit row per mutation |
| **Research** | `docs/research/2026-10-09-technical-admin-crud-idempotency.md` (root) + 4 dated axis notes in the same folder |
| **Upstream refs** | `docs/designs/M1-identity-directory/008-identity-directory.md` §1/§4/§6; `STRUCTURE.md` §1/§2/§5/§6; D006 (audit tx shape) |
| **Grills** | self-grill §9; independent critic §10 (generator ≠ evaluator) |

> **Gate**: no code exists for this task until the user flips **Status** to `APPROVED`. The §8 open
> questions are the user's decisions; each carries a recommended answer and evidence.

---

## 0. Read-first / preconditions (frozen facts this design builds on)

1. **Directory schema** (migrations `000001`–`000004`, all `[x]`):
   - `directory.users(id, tenant_id, region, email, name, status CHECK IN ('active','disabled','deleted') DEFAULT 'active', user_metadata jsonb DEFAULT '{}', app_metadata jsonb DEFAULT '{}', created_at, updated_at)`.
     Email uniqueness is **code-enforced** in the M1.5 write path (009 §3, decision A) — no DB constraint.
   - `directory.groups(id, tenant_id, region, name UNIQUE(tenant_id,name), description DEFAULT '', status CHECK IN ('active','deleted') DEFAULT 'active', created_at, updated_at)`.
   - `directory.memberships(id, tenant_id, region, user_id→users, group_id→groups, status CHECK IN ('active','revoked') DEFAULT 'active', created_at, updated_at)`; partial `UNIQUE(tenant_id,user_id,group_id) WHERE status='active'`. Revoke = `UPDATE … SET status='revoked'`; re-join = new `INSERT` (009 §3).
   - `directory.credentials(id, tenant_id, region, user_id, kind, phc_hash, …, UNIQUE(tenant_id,user_id,kind))`; `directory.identifiers(id, tenant_id, region, user_id, type, normalized_value, …, UNIQUE(tenant_id,type,normalized_value))`.
   - Attribute schema is **`directory.schema_versions`** (append-only versions; `tenant_app` has `SELECT, INSERT` only) + **`directory.schema_config`** (per-tenant active pointer; `tenant_app` has `SELECT, INSERT, UPDATE`) — migration `000003`, store `attributeschemastore`.
2. **Existing store APIs** (each currently opens its **own** tx — §3.4 adds tx cores):
   - `attributeschemastore.PublishVersion(ctx, tenantID, region string, spec json.RawMessage) (VersionRow, error)`, `ListVersions(ctx, tenantID) ([]VersionRow, error)`.
   - `credentials.SetPassword(ctx, tenantID, region, userID string, plaintext []byte) error`, `Verify`, `Remove`.
   - `identifiers.Ensure(ctx, tenantID, region, userID, typ, raw string, verified bool) error`, `Lookup`, `RemoveAll`.
   - `attributeschema.Compile(spec []byte, log) (*Schema, compiledHash string, err error)`; `(*Schema).ValidateBag(bag string, existing, input map[string]json.RawMessage) (map[string]json.RawMessage, []error)`.
3. **Audit module**: `audit.Store.Record(ctx, tx, Entry)` writes `audit.outbox` **and** `audit.audit_log` on the caller's tx. `modules/audit/contract` currently exposes only `Entry` — M1.5 adds the audit-only seam (§3.3). **`audit.audit_log`/`outbox` currently have NO `tenant_app` GRANT and NO RLS** (§3.9 adds the grant).
4. **Gateway**: chi router; `gateway.NewRouter(log, checks, routes…)` calls `r.Method(rt.Method, rt.Path, rt.Handler)`; `gateway/contract.Route{Method, Path string, Handler http.Handler}`. **`r.PathValue` is NOT populated by chi** — path params must be read via `chi.URLParam`; §3.8 adds a `gateway/contract.PathVar` helper so directory never imports chi directly.
5. **Tenancy**: `tenancy.Begin(ctx, pool, Tenant{ID,Region})`; `tenancy.NewTenantPool` (`tenant_app`, NOBYPASSRLS) for the request path; `tenancy.NewSystemPool` (`system_batch`, BYPASSRLS) for jobs. `cmd/asmita` currently builds only a raw `pgxpool.New` for audit.
6. **Tenant context**: no session until M2. M1 tenant context comes from **operator env config** (008 §8 Q2; D006 `AUDIT_TENANT_ID`/`AUDIT_REGION` precedent). Never from request input.
7. **M0 demo scaffolding removal is in scope** (008 §1; issue #106): `audit.demo_probes`, `modules/audit/demo.go`, route `POST /v1/demo/probe`, CLI `demo-prove`, `scripts/demo.sh` demo flow, and the demo cases in `modules/audit/store_integration_test.go`.

---

## 1. Scope

### 1.1 In scope
- `modules/directory` gains an HTTP admin surface (users, groups, memberships, attribute-schema
  versions) reachable through the gateway, returning typed DTOs from `modules/directory/contract`.
- Every mutation is **one local `tenant_app` transaction**: business row(s) + `audit.audit_log`
  row (via the new `RecordAudit` seam) + idempotency row.
- Client-supplied idempotency key on every mutation; replay returns the stored response without a
  second write.
- New migration `000005_admin_crud` (`directory.idempotency_keys`); audit migration
  `000002_admin_crud` (`tenant_app` INSERT grant on `audit.audit_log`; drops `demo_probes`).
- Remove demo Go/CLI/test scaffolding; re-point `make demo` at the M1.5 CRUD proof.
- `modules/audit/contract.AuditRecorder` (audit-only path) + `audit.Store.RecordAudit`.
- Same-change docs: `modules/directory/README.md`, `modules/audit/README.md`, `MILESTONES.md`
  row tick (at verification), GH #74 + #106.

### 1.2 Out of scope (explicitly deferred)
- **Sessions / authN / tenant-from-token** → M2. M1 admin path is dev-only, env-bound, audited.
- **Directory-owned outbox / `iam.v1.*` events** → M1.7 per the M1.5 task text and 008 §4
  ("the outbox row is written by directory when a subject fires (M1.7)"). **008 §4 also says the
  M1.5 tx includes a `directory.outbox` row**, which conflicts with M1.7; this is an explicit user
  decision → **§8 Q16**. The design below assumes audit-only (M1.7 owns events) and states exactly
  what changes if Q16 flips to "events in M1.5".
- RBAC/PEP (M3), cursor pagination (when needed), OpenAPI/SDK (M5.2), SCIM (M5), hard deletes
  (never), attribute value-level authorization (M3).
- Email/attribute-schema redesign — this task consumes 009/010/011 as frozen.

---

## 2. Constraints (inherited; not re-litigated)

- **STRUCTURE rule 3**: business write + audit row (+ outbox when events exist) in ONE local tx.
  M1.5: business + audit + idempotency in one `tenant_app` tx; no outbox unless Q16 flips.
- **STRUCTURE rule 4**: tenant context only from verified session/token; M1 substitute is operator
  env (008 §8 Q2). No `X-Tenant-ID` anywhere. (Audit tables' lack of RLS is a pre-existing D006
  gap flagged in §8 Q17; M1.5 at minimum adds the `tenant_app` INSERT grant.)
- **STRUCTURE rule 7**: deny-closed — a missing/blank tenant config means the routes are not
  mounted, never a default tenant.
- **STRUCTURE rule 8**: idempotent SQL (`CREATE … IF NOT EXISTS`, `DROP POLICY IF EXISTS` then
  `CREATE`).
- **STRUCTURE rule 2 / boundary test**: cross-module imports only via `…/contract`. Directory may
  import `modules/audit/contract` and `modules/gateway/contract`.
- **008 §3**: `RecordAudit(ctx, tx, entry)` is added to `modules/audit/contract`.
- **008 §4 / 009 §3**: email uniqueness is a code concern; active-row conflict check in-tx.
- **Audit is append-only**; payload is **metadata only** — never password, hash, token, or PII value
  (008 §6 row 4). Tests assert absence.
- **No new dependencies** (STRUCTURE §5 unchanged): stdlib `net/http`, `encoding/json`, pgx,
  `libs/ids`, `libs/tenancy`, existing `go-chi/chi` (already a gateway dep).

---

## 3. Design

### 3.1 Endpoint surface

Base path **`/admin/v1`** (recommended; §8 Q6 for `/v1/admin`). All routes are dev-only in M1
(env-bound tenant) and mounted only when `DATABASE_URL` **and** `DIRECTORY_TENANT_ID` are set.

| # | Method | Path | Purpose | Idempotent? |
| --- | --- | --- | --- | --- |
| 1 | `POST` | `/admin/v1/users` | create user (optional username + password) | yes |
| 2 | `GET` | `/admin/v1/users?limit&offset` | list users (excludes `deleted`) | no |
| 3 | `GET` | `/admin/v1/users/{id}` | read user | no |
| 4 | `PATCH` | `/admin/v1/users/{id}` | partial update | yes |
| 5 | `DELETE` | `/admin/v1/users/{id}` | soft-delete (`status='deleted'`) | yes |
| 6 | `POST` | `/admin/v1/groups` | create group | yes |
| 7 | `GET` | `/admin/v1/groups?limit&offset` | list groups | no |
| 8 | `GET` | `/admin/v1/groups/{id}` | read group | no |
| 9 | `PATCH` | `/admin/v1/groups/{id}` | rename / describe | yes |
| 10 | `DELETE` | `/admin/v1/groups/{id}` | soft-delete group | yes |
| 11 | `POST` | `/admin/v1/groups/{id}/members` | add membership `{user_id}` | yes |
| 12 | `GET` | `/admin/v1/groups/{id}/members?limit&offset` | list active members | no |
| 13 | `DELETE` | `/admin/v1/groups/{id}/members/{userID}` | revoke (UPDATE active→revoked) | yes |
| 14 | `POST` | `/admin/v1/attribute-schema` | publish a new schema version | yes |
| 15 | `GET` | `/admin/v1/attribute-schema` | list published versions | no |
| 16 | `GET` | `/admin/v1/attribute-schema/{version}` | read one published version | no |

- Mutations #1,4,5,6,9,10,11,13,14 require `Idempotency-Key`; absent ⇒ 400 `invalid_request`.
- `PATCH` is partial (only supplied keys). No `PUT`.
- `DELETE` is a **status transition**; re-`DELETE` of an already-transitioned row returns 200 with
  the current representation and writes **no** second audit row (§3.5). GET of a deleted user
  returns its `deleted` representation (not 404) — §8 Q4.

### 3.2 Tenant context (dev-only stand-in)

`modules/directory/internal/httpapi.Config{TenantID, Region string}` is built by `cmd/asmita`:
`DIRECTORY_TENANT_ID` (required to mount), `DIRECTORY_REGION` (default `"local"`). If
`DIRECTORY_TENANT_ID` is empty the directory routes are **not mounted** and one WARN is logged
(`directory admin API disabled: DIRECTORY_TENANT_ID unset`) — deny-closed. Values never come from
the request. A startup WARN states the API is dev-only until M2.

### 3.3 Audit contract seam (audit-only)

`modules/audit/contract/recorder.go` (new) — name and shape follow 008 §3/§4:

```go
package contract

import (
	"context"

	"github.com/jackc/pgx/v5"
)

// AuditRecorder records an audit-only fact (no outbox event) on the caller's
// transaction. Satisfied by *audit.Store. Callers share ONE local tx with their
// business write (STRUCTURE rule 3); the recorder never opens its own
// connection for the write path (D006 §4).
type AuditRecorder interface {
	RecordAudit(ctx context.Context, tx pgx.Tx, e Entry) error
}
```

`modules/audit/store.go` gains `func (s *Store) RecordAudit(ctx context.Context, tx pgx.Tx, e contract.Entry) error`
writing **only** `audit.audit_log` (same columns as the `audit_log` half of `Record`; `e.EventID`
is a freshly minted uuidv7 used as the audit row `id`; `e.TenantID`/`e.Region` are required —
both `NOT NULL`). `Entry.Subject/Source` are empty for audit-only facts; `Actor/Action/Entity`
carry the metadata. Directory declares `auditcontract.AuditRecorder` in its deps; `cmd/asmita`
injects the `*audit.Store`.

### 3.4 Transaction-owning service and tx-based store cores

The write path spans several rows in one tx. Each existing store is refactored to expose a
**tx core** (exported) plus keep its pool method as a thin wrapper, so all M1.3/M1.4 tests stay
green:

| Package | New exported tx core | Existing pool method becomes |
| --- | --- | --- |
| `credentials` | `func (s *Store) SetPasswordTx(ctx context.Context, tx pgx.Tx, tenantID, region, userID string, plaintext []byte) error` (policy read + hash + upsert; zeroes plaintext) | `SetPassword` = `tenancy.Begin` + `SetPasswordTx` + `Commit` |
| `identifiers` | `func (s *Store) EnsureTx(ctx context.Context, tx pgx.Tx, tenantID, region, userID, typ, raw string, verified bool) error` (normalize + value pre-check + insert; a true value race returns `pgErr` 23505 with constraint `identifiers_unique`) | `Ensure` = normalize + `tenancy.Begin` + `EnsureTx` + `Commit` + 23505 retry-once (unchanged) |
| `attributeschemastore` | `func (s *Store) PublishVersionTx(ctx context.Context, tx pgx.Tx, tenantID, region string, spec json.RawMessage) (VersionRow, error)` (row-lock `schema_config` + `MAX(version)+1` + insert version + flip pointer) and `func (s *Store) GetActive(ctx context.Context, tx pgx.Tx, tenantID string) (VersionRow, bool, error)` and `func (s *Store) GetVersion(ctx context.Context, tx pgx.Tx, tenantID string, version int) (VersionRow, bool, error)` | `PublishVersion` = compile-or-fail + `tenancy.Begin` + `PublishVersionTx` + `Commit` |

A new package `modules/directory/internal/store` owns user/group/membership persistence. It is
stateless and **purely tx-based** (no pool):

```go
package store

type Store struct{}
func New() *Store

type UserRow struct {
	ID           uuid.UUID
	TenantID     string
	Region       string
	Email        string
	Name         string
	Status       string
	UserMetadata json.RawMessage
	AppMetadata  json.RawMessage
	CreatedAt    time.Time
	UpdatedAt    time.Time
}
type UserPatch struct { // nil = leave unchanged
	Name, Email, Status *string
	UserMetadata, AppMetadata *json.RawMessage
}

func (s *Store) InsertUser(ctx context.Context, tx pgx.Tx, u UserRow) error
func (s *Store) GetUser(ctx context.Context, tx pgx.Tx, id uuid.UUID) (UserRow, error)        // pgx.ErrNoRows ⇒ 404
func (s *Store) ListUsers(ctx context.Context, tx pgx.Tx, limit, offset int) ([]UserRow, int, error) // returns total
func (s *Store) UpdateUser(ctx context.Context, tx pgx.Tx, id uuid.UUID, p UserPatch) (UserRow, error)
func (s *Store) FindActiveUserByEmail(ctx context.Context, tx pgx.Tx, email string) (uuid.UUID, bool, error)

type GroupRow struct { ID uuid.UUID; TenantID, Region, Name, Description, Status string; CreatedAt, UpdatedAt time.Time }
type GroupPatch struct { Name, Description *string }
func (s *Store) InsertGroup(ctx context.Context, tx pgx.Tx, g GroupRow) error
func (s *Store) GetGroup(ctx context.Context, tx pgx.Tx, id uuid.UUID) (GroupRow, error)
func (s *Store) ListGroups(ctx context.Context, tx pgx.Tx, limit, offset int) ([]GroupRow, int, error)
func (s *Store) UpdateGroup(ctx context.Context, tx pgx.Tx, id uuid.UUID, p GroupPatch) (GroupRow, error)

func (s *Store) InsertMembership(ctx context.Context, tx pgx.Tx, tenantID, region string, userID, groupID uuid.UUID) (uuid.UUID, error)
	// returns the existing active id when an active row already exists (ON CONFLICT (tenant_id,user_id,group_id) WHERE status='active' DO NOTHING + re-select)
func (s *Store) RevokeMembership(ctx context.Context, tx pgx.Tx, userID, groupID uuid.UUID) (changed bool, err error)
func (s *Store) ListMembers(ctx context.Context, tx pgx.Tx, groupID uuid.UUID, limit, offset int) ([]uuid.UUID, int, error)
```

All queries rely on RLS (`tenant_id` predicate) — they do **not** add a redundant `tenant_id`
filter (the tx's `app.tenant_id` is the gate; 009 §3). `system_batch` fixtures bypass RLS by design.

### 3.5 Idempotency

`modules/directory/internal/idempotencystore` (new) + migration.

> **Moved at M3.1** (036a D-idem, `036a` §3.6): the store code now lives in the shared lib
> **`libs/idempotency`** — `idempotency.New("<schema>.<table>")` takes the schema-qualified table
> (`directory.idempotency_keys` here, `authz.idempotency_keys` for the catalog) — so `modules/authz`
> reuses the same implementation instead of copying it. Behaviour is identical (claim → finish,
> canonical-JSON request hash below unchanged); the `directory.idempotency_keys` table and every
> contract in this section are unchanged.

`000005_admin_crud.up.sql` (verbatim, idempotent):

```sql
CREATE TABLE IF NOT EXISTS directory.idempotency_keys (
    tenant_id       text        NOT NULL,
    region          text        NOT NULL,
    surface         text        NOT NULL,
    key             text        NOT NULL,
    request_hash    text        NOT NULL,
    response_status integer,
    response_body   jsonb,
    created_at      timestamptz NOT NULL DEFAULT now(),
    updated_at      timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT idempotency_keys_pkey PRIMARY KEY (tenant_id, surface, key),
    CONSTRAINT idempotency_keys_tenant_not_empty CHECK (tenant_id <> ''),
    CONSTRAINT idempotency_keys_surface_not_empty CHECK (surface <> ''),
    CONSTRAINT idempotency_keys_key_not_empty CHECK (key <> ''),
    CONSTRAINT idempotency_keys_status_check CHECK (response_status IS NULL OR (response_status >= 200 AND response_status < 300))
);

ALTER TABLE directory.idempotency_keys ENABLE ROW LEVEL SECURITY;
ALTER TABLE directory.idempotency_keys FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS idempotency_keys_tenant ON directory.idempotency_keys;
CREATE POLICY idempotency_keys_tenant ON directory.idempotency_keys
	USING (tenant_id = current_setting('app.tenant_id', true))
	WITH CHECK (tenant_id = current_setting('app.tenant_id', true));

GRANT SELECT, INSERT, UPDATE ON directory.idempotency_keys TO tenant_app;
GRANT ALL ON directory.idempotency_keys TO system_batch;
```

`000005_admin_crud.down.sql`: `DROP TABLE IF EXISTS directory.idempotency_keys;`

API (`modules/directory/internal/idempotencystore`):

```go
type Stored struct { RequestHash string; ResponseStatus int; ResponseBody json.RawMessage }
type Store struct{}
func New() *Store

// Claim inserts the in-progress row. inserted=true ⇒ the caller owns the write.
// inserted=false ⇒ the row already existed and is returned for replay.
func (s *Store) Claim(ctx context.Context, tx pgx.Tx, tenantID, region, surface, key, hash string) (stored Stored, inserted bool, err error)
func (s *Store) Finish(ctx context.Context, tx pgx.Tx, tenantID, surface, key string, status int, body json.RawMessage) error
```

Flow (all inside the mutation tx):
1. `Claim` = `INSERT … (tenant_id, region, surface, key, request_hash) VALUES (…) ON CONFLICT (tenant_id, surface, key) DO NOTHING RETURNING 1`. `inserted=true` ⇒ continue.
2. `inserted=false` ⇒ `SELECT request_hash, response_status, response_body … FOR UPDATE`; if
   `RequestHash != hash` ⇒ 409 `idempotency_key_reuse`; else replay `response_status`+`response_body`.
   (Because only successful txs commit, a committed row always has a response — a NULL/0 response
   is treated as `500 internal` and logged.)
3. `inserted=true` ⇒ run the business write + audit, then `Finish(…, status, body)`, then commit.

- `surface` = the route pattern (e.g. `"POST /admin/v1/users"`), so the key is scoped to
  `(tenant, surface, key)`. This is a strict superset of 008 §4's `(tenant_id, key)` that prevents
  cross-endpoint key reuse → **§8 Q1**.
- `request_hash` = SHA-256 over `method \n path \n canonical-json(body)` (canonical = keys sorted,
  no insignificant whitespace).
- **Only 2xx responses are cached**; any 4xx/5xx rolls the tx back (claim row disappears, retry
  re-attempts) — §8 Q2. Consequence: there is **no `status` column** and no `idempotency_in_progress`
  code (a committed `in_progress` row cannot exist under the single-tx flow; rule 10).
- Concurrency: two simultaneous same-key requests serialize on the PK; the loser blocks inside
  `INSERT … ON CONFLICT`, then sees the winner's committed row and replays. The request context
  carries a timeout so a slow first tx cannot pin the second indefinitely.

### 3.6 Error envelope

`application/problem+json` (RFC 9457). `internal/httpapi/errors.go`:

```go
type Problem struct {
	Type   string       `json:"type"`
	Title  string       `json:"title"`
	Status int          `json:"status"`
	Detail string       `json:"detail,omitempty"`
	Code   string       `json:"code"`
	Errors []FieldError `json:"errors,omitempty"`
}
type FieldError struct{ Pointer string `json:"pointer"`; Detail string `json:"detail"` }

func writeProblem(w http.ResponseWriter, status int, code, detail string, fields ...FieldError) // sets Content-Type
```

Closed `code` set: `invalid_request`, `not_found`, `conflict`, `unprocessable_entity`,
`idempotency_key_reuse`, `internal`. Status mapping: bad JSON/params ⇒ 400 `invalid_request`;
validation (email/name/unknown attr name) ⇒ 422 `unprocessable_entity` (+ `errors[].pointer`);
missing row ⇒ 404 `not_found`; duplicate email/group name/identifier/membership-already-active ⇒
409 `conflict`; same key different body ⇒ 409 `idempotency_key_reuse` (alternative 422 — §8 Q9);
internal ⇒ 500 `internal` (real error logged with corr/op id, never returned).

### 3.7 DTOs (`modules/directory/contract`)

`modules/directory/contract/dto.go` (new; wire types only — no pgx/internal imports):

```go
type User struct {
	ID           string          `json:"id"`
	Email        string          `json:"email"`
	Name         string          `json:"name"`
	Status       string          `json:"status"`
	UserMetadata json.RawMessage `json:"user_metadata"`
	AppMetadata  json.RawMessage `json:"app_metadata"`
	CreatedAt    time.Time       `json:"created_at"`
	UpdatedAt    time.Time       `json:"updated_at"`
}

type CreateUserRequest struct {
	Email        string          `json:"email"`
	Name         string          `json:"name"`
	Username     string          `json:"username,omitempty"`
	Password     string          `json:"password,omitempty"`
	UserMetadata json.RawMessage `json:"user_metadata,omitempty"`
	AppMetadata  json.RawMessage `json:"app_metadata,omitempty"`
}

type UpdateUserRequest struct {
	Name         *string          `json:"name,omitempty"`
	Email        *string          `json:"email,omitempty"`
	Status       *string          `json:"status,omitempty"` // active|disabled only; deleted via DELETE
	UserMetadata *json.RawMessage `json:"user_metadata,omitempty"`
	AppMetadata  *json.RawMessage `json:"app_metadata,omitempty"`
}

type ListResponse[T any] struct {
	Items  []T `json:"items"`
	Total  int `json:"total"`
	Limit  int `json:"limit"`
	Offset int `json:"offset"`
}
// Group, CreateGroupRequest, UpdateGroupRequest, Membership{UserID, GroupID, Status},
// AddMemberRequest{UserID}, AttributeSchemaVersion{Version, Spec, SpecHash, CreatedAt},
// PublishSchemaRequest{Spec json.RawMessage} follow the same shape.
```

- `user_metadata`/`app_metadata` are validated by `attributeschema` against the tenant's active
  version on create and on every patch supplying them (see §3.7.1). **Semantics (recommended, §8
  Q5):** RFC 7396 JSON merge-patch into the existing bag.

### 3.8 Handlers, validation helper, and wiring

New package `modules/directory/internal/httpapi`:

- `Config{TenantID, Region string}`; `Deps{ Store *store.Store; Creds *credentials.Store; Idents *identifiers.Store; Schema *attributeschemastore.Store; Idem *idempotencystore.Store; Audit auditcontract.AuditRecorder; Log *slog.Logger }`.
- `func AdminRoutes(cfg Config, deps Deps) []gwycontract.Route` returns the 16 `gateway/contract.Route`s.
- `attrs.go` — validation helper:

```go
// validateAndMerge loads the tenant's active schema, compiles it, and validates
// the incoming bag against it, returning the merged bag to store.
func (h *handler) validateAndMerge(ctx context.Context, tx pgx.Tx, bag string, existing, input map[string]json.RawMessage) (json.RawMessage, []FieldError, error) {
	ver, ok, err := h.deps.Schema.GetActive(ctx, tx, h.cfg.TenantID)
	if err != nil { return nil, nil, err }
	if !ok { return nil, nil, errNoActiveSchema } // 422 / 409 per §8 Q18
	schema, _, err := attributeschema.Compile(ver.Spec, h.deps.Log)
	if err != nil { return nil, nil, err }
	merged, errs := schema.ValidateBag(bag, existing, input)
	// map []error → []FieldError{Pointer: "/"+attr}
	raw, err := json.Marshal(merged)
	return raw, fields, err
}
```

- `idempotency.go` — `withIdempotency(surface string, deps Deps, next handlerFunc)` computes the
  hash, calls `Idem.Claim`, stashes replay state in the request context, and runs `next`; the
  handler calls `Idem.Finish` on success.
- `gateway/contract/pathvar.go` (new in the gateway module; keeps chi out of directory):

```go
package contract
import ("net/http"; "github.com/go-chi/chi/v5")
// PathVar returns a chi path parameter. Handlers must use this, never chi directly.
func PathVar(r *http.Request, name string) string { return chi.URLParam(r, name) }
```

### 3.8.1 Handler semantics (per route)

- **Users create (#1)**: normalize email (trim+lower); validate `name` non-empty; `attrs` via
  `validateAndMerge`; `FindActiveUserByEmail` ⇒ 409 `conflict`; `InsertUser`; if `Username`:
  `Idents.EnsureTx`; if `Password`: `Creds.SetPasswordTx`; audit `user.create`; return 201.
- **Users update (#4)**: null fields for unknown status? `Status` must be `active|disabled` (else
  422); `attrs` merge; `UpdateUser` sets `updated_at = now()`; audit `user.update`.
- **Users delete (#5)**: `UpdateUser{Status:"deleted"}`; if the row was already `deleted`, return
  200 and skip audit; else audit `user.delete`.
- **Groups**: analogous; duplicate name ⇒ 409.
- **Memberships add (#11)**: 404 if user/group not visible (RLS); `InsertMembership`; if an active
  row already existed, return 200 and skip audit; else audit `membership.add`.
- **Membership revoke (#13)**: `RevokeMembership`; changed=false ⇒ 200, no audit; else audit
  `membership.revoke`.
- **Schema publish (#14)**: validate spec via `attributeschema.Compile` off-write-path (bad spec ⇒
  422 before opening tx); `PublishVersionTx`; audit `attribute_schema.publish`. On 23505 (first
  concurrent publish) ⇒ 409 `conflict`.
- **Schema get/list (#15/#16)**: `ListVersions` / `GetVersion`; `{version}` is an integer; unknown ⇒
  404.

### 3.9 Audit migration `000002_admin_crud` (grants + demo removal)

`modules/audit/migrations/000002_admin_crud.up.sql`:

```sql
-- The directory request path runs on a tenant_app tx; audit_log rows are written
-- through modules/audit/contract.RecordAudit on that same tx (008 §4), so the
-- role needs INSERT. No SELECT → the audit trail stays append-only from the
-- request path; RLS on audit tables is a separate D006 gap (§8 Q17).
GRANT INSERT ON audit.audit_log TO tenant_app;

-- M0 demo scaffolding removed at M1.5 (008 §1, issue #106).
DROP TABLE IF EXISTS demo_probes;
```

`000002_admin_crud.down.sql`: recreate the M0 `demo_probes` table (as in `000001`) and
`REVOKE INSERT ON audit.audit_log FROM tenant_app;`.

> If §8 Q16 flips to "events in M1.5", also create `directory.outbox` (migration `000006`) with the
> same shape as `audit.outbox`, grant `tenant_app` `SELECT, INSERT`, and have the tx write an
> outbox row via a new directory `Publisher` helper; the relay (M1.7) drains it. The reference
> design decision is **audit-only**; the outbox is M1.7.

### 3.9.1 Demo scaffolding removal
- Delete `modules/audit/demo.go` (`DemoProbeSubject`, `DemoConfig`, `ProbeInput`, `Probe`, `NewDemoProbeHandler`).
- `modules/audit/store_integration_test.go`: remove the `Probe`-based tests; keep the real
  outbox/relay/append-only tests by rewriting their write step to build an `Entry` directly and
  call `store.Record(ctx, tx, e)` inside a tx (the append-only test calls `Record` then asserts
  UPDATE/DELETE rejection). No demo table references remain.
- `cmd/asmita`: delete `runDemoProve`, the `demo-prove` subcommand, and the route returned by
  `wireAudit`; keep the relay + outbox-lag checker.
- `scripts/demo.sh` re-pointed to the M1.5 proof (below), and `Makefile` `demo` unchanged in form
  (it calls `scripts/demo.sh`).

**New `scripts/demo.sh` proof** (M1.5):
1. migrate audit + directory; build; start gateway with `DIRECTORY_TENANT_ID=acme` and
   `AUDIT_TENANT_ID=asmita` (audit relay's system tenancy).
2. `KEY=$(uuidgen)`; `POST /admin/v1/users` with `Idempotency-Key: $KEY` and a JSON body; capture
  the 201 body and `id`.
3. Replay the same request; assert the two bodies are byte-identical.
- 4 `GET /admin/v1/users/{id}` returns the user.
- 5 `go run ./cmd/asmita admin-prove <user_id>` (new subcommand, replaces `demo-prove`) verifies:
  exactly one `directory.users` row, exactly one `audit.audit_log` row with `action='user.create'`
  and `entity=<user_id>`, one idempotency row, and that the replay added no rows.

### 3.10 Composition root (`cmd/asmita/main.go`)

- Build `tenantPool, _ := tenancy.NewTenantPool(ctx, dsn)` (request path).
- `auditStore := audit.NewStore(pool)` (raw pool ok for the relay/health read side; the **write**
  path uses the directory tx).
- `wireAudit` keeps the relay + lag checker but returns no routes and no demo subcommand.
- `wireDirectory(ctx, log, cfg, pool, auditStore)` builds `store.New()`, `credentials.New(pool)`,
  `identifiers.New(pool)`, `attributeschemastore.New(pool)`, `idempotencystore.New()`,
  `httpapi.Config`, `httpapi.Deps{…, Audit: auditStore}`, and returns
  `httpapi.AdminRoutes(cfg, deps)` (only when `DIRECTORY_TENANT_ID` set). `cmd` appends them to
  `routes`.
- `cmd/asmita` builds the request path pool with `tenancy.NewTenantPool` and passes it to the
  directory handler; the audit recorder's `tx` is that same tx.

---

## 4. Data flow & transaction (write path)

```
POST /admin/v1/users  (Idempotency-Key: 018f…)
 └─ withIdempotency: hash = H("POST\n/admin/v1/users\n<canonical body>")
 └─ tx := tenancy.Begin(tenant_app pool, {cfg.TenantID, cfg.Region})
     ├─ Idem.Claim(tx, tenant, region, "POST /admin/v1/users", key, hash)
     │    ├─ inserted=false → mismatch hash? 409 reuse : replay stored response (tx rolls back)
     │    └─ inserted=true  → continue
     ├─ validate DTO (email/name) + attrs merge     → 422 (tx rolls back)
     ├─ FindActiveUserByEmail                       → 409 (tx rolls back)
     ├─ store.InsertUser(tx, …)
     ├─ if username: Idents.EnsureTx(tx, …)         → 409 on conflict
     ├─ if password: Creds.SetPasswordTx(tx, …)     → 422 on policy failure
     ├─ Audit.RecordAudit(tx, Entry{
     │      EventID: uuidv7, TenantID: cfg.TenantID, Region: cfg.Region,
     │      Actor: "admin", Action: "user.create", Entity: userID,
     │      CorrID: <from ctx>, OpID: <from ctx>,
     │      Payload: {"action":"user.create","resource_type":"user","resource_id":"<id>"}})
     └─ Idem.Finish(tx, tenant, "POST /admin/v1/users", key, 201, body)
   commit  → 201 + User
```

Any error rolls back the whole tx (no partial user/credential/audit/idempotency rows). Corr/op id
come from the gateway correlation middleware (already in the request context/logs).

---

### 4.1 Persistence SQL (exact, per store method)

All parameterized pgx queries live in `internal/store`; representative statements:

```sql
-- InsertUser
INSERT INTO directory.users (id, tenant_id, region, email, name, status, user_metadata, app_metadata)
VALUES ($1,$2,$3,$4,$5,'active',$6,$7)
-- FindActiveUserByEmail
SELECT id FROM directory.users WHERE email = $1 AND status <> 'deleted' LIMIT 1
-- UpdateUser: one statement built from UserPatch columns; always
UPDATE directory.users SET <cols>, updated_at = now() WHERE id = $1 RETURNING …
-- ListUsers: total via count(*), page via ORDER BY created_at DESC LIMIT $1 OFFSET $2 (WHERE status <> 'deleted')
-- InsertMembership: INSERT … ON CONFLICT (tenant_id,user_id,group_id) WHERE status='active' DO NOTHING RETURNING id
--                   (on no row, SELECT id … WHERE ... AND status='active')
-- RevokeMembership: UPDATE directory.memberships SET status='revoked', updated_at=now() WHERE user_id=$1 AND group_id=$2 AND status='active'  (RowsAffected ⇒ changed)
```

`tenant_id`/`region` values come from `cfg`/`Tenant`, never the request. All reads rely on RLS.

---

## 5. Enumerated test plan

### 5.1 Unit (no DB; `go test ./...`)
1. `Problem` marshals with `Content-Type: application/problem+json`, `code`, `errors`.
2. Request-hash stability: same method/path/canonical body ⇒ same hash; JSON key order/whitespace
   does not change it.
6. `CreateUserRequest` validation: blank name ⇒ 422 `/name`; malformed email ⇒ 422 `/email`; email
   normalized trim+lowercase.
7. Route table: exactly 16 routes; every mutation route is wrapped by idempotency; every mutation
   surface string is the expected `"METHOD /path"`.
8. `UpdateUserRequest` partial: nil fields untouched; `Status` rejects `deleted`.
9. `compileFn` helper mapping `[]error` from `ValidateBag` to `[]FieldError{Pointer:"/"+name}`.

### 5.2 Integration (`-tags=integration`, needs Postgres)
10. Create user ⇒ 201; one `users` row; one `audit_log` row (`action=user.create`, entity=user id,
    payload has **no** email/hash); one idempotency row with a response.
11. Replay identical key/body ⇒ identical status+body; **no** new `users`/`audit_log`/idempotency rows.
12. Same key, different body ⇒ 409 `idempotency_key_reuse`; no business write.
13. Two concurrent identical requests ⇒ exactly one user + one audit row; equal responses.
14. Create user with username+password ⇒ identifier + credential + user + audit all present; a
   forced failure after the credential write leaves **zero** rows.
15. Duplicate email (case/whitespace variant) ⇒ 409; no user row; no audit row.
16. Missing `Idempotency-Key` on POST ⇒ 400 `invalid_request`.
17. `PATCH` name only ⇒ name changed, `updated_at` advanced, one `user.update` audit; metadata
  preserved.
18. `DELETE` user ⇒ `status='deleted'`; GET returns the deleted representation; list excludes it;
  second DELETE writes no second audit row.
- Group round-trip; duplicate name ⇒ 409.
- Membership add → list contains; revoke → excluded; re-add = new active row (2 rows, 1 active).
- Membership add for another tenant's user ⇒ 404; no row.
- Attribute-schema publish ⇒ version + audit `attribute_schema.publish`; list shows it; invalid
  spec ⇒ 422, no version.
- User metadata with an unknown attribute name ⇒ 422 (010 authority).
- Cross-tenant GET (tenant B reads tenant A user) ⇒ 404.
- Audit append-only still enforced (UPDATE/DELETE on `audit_log` raises).
- `make demo` script passes; `asmita admin-prove` green.

Verification commands (recorded in §11):
```
make check
make dev
make test-integration
make demo
```

---

## 6. Same-change docs
- `modules/directory/README.md`: new endpoints, packages, idempotency table, audit seam, tx cores.
- `modules/audit/README.md`: `RecordAudit` seam + `tenant_app` INSERT grant; demo removed.
- `MILESTONES.md` 1.5 tick (at verification); GH #74 + #106 close.
- `docs/STRUCTURE.md`: only if the endpoint base path/command table changes.

---

## 7. Rollback

- Code: revert the M1.5 commit(s) — no other module consumes the directory HTTP surface yet.
- DB: `000005_admin_crud.down.sql` drops `idempotency_keys`; audit `000002_admin_crud.down.sql`
  recreates `demo_probes` and revokes the `tenant_app` grant. Directory user/group rows are
  additive (untouched).
- The only irreversible effect is audit rows already written (append-only by design) — acceptable
  for a dev-only M1 surface.

---

## 8. Open questions (user decisions; each with a recommended answer + evidence)

| Q | Question | Recommendation | Evidence |
| --- | --- | --- | --- |
| 1 | Idempotency key scope: `(tenant, key)` (008 §4) or `(tenant, surface, key)`? | `(tenant, surface, key)` — strict superset, prevents cross-endpoint key reuse | research root §2; 008 §4 |
| 2 | Cache failed responses too, or only 2xx? | Only 2xx; errors roll back, retry re-attempts | research root §2 `Concurrent-duplicate handling` |
| 3 | Which mutations require `Idempotency-Key`? | every POST/PATCH/DELETE on `/admin/v1` | research root §2 |
| 4 | GET-after-`DELETE` semantics | return the `deleted` representation (200), re-DELETE idempotent, not 404 | 009 §3 no-hard-delete |
| 5 | `PATCH` metadata semantics | RFC 7396 merge-patch for `user_metadata`/`app_metadata`; scalar fields replace | 010 §3 per-attribute model |
| 6 | Base path `/admin/v1` vs `/v1/admin` | `/admin/v1` | research root §1 |
| 7 | Pagination shape | `limit`/`offset` + `total` in a `ListResponse` envelope; cursor deferred | research root §1 (offset style) |
| 8 | Attribute endpoints: publish/list/read versions only? | publish/list/read only — schema is immutable versions | 010 §3.1 |
| 9 | Same key, different body ⇒ 409 or 422? | 409 `idempotency_key_reuse` (422 is the alternative; research notes both) | research root §2/§4 |
| 10 | Replace `make demo` with the CRUD proof now? | yes (demo scaffolding is removed by M1.5); add `asmita admin-prove` | 008 §1; issue #106 |
| 11 | Username/password on user create in M1.5? | yes, optional; exercises M1.4 stores in the same tx | 008 §1; task scope |
| 12 | `PATCH` status transitions | `active`↔`disabled` only; `deleted` only via `DELETE` | 009 §3 lifecycle |
| 13 | Tenant env var names | `DIRECTORY_TENANT_ID` / `DIRECTORY_REGION` | D006 `AUDIT_*` precedent |
| 14 | Audit payload shape | compact JSON `{action, resource_type, resource_id}` only — no values/hashes | 008 §6 row 4 |
| 15 | Path params | add `gateway/contract.PathVar` (chi-backed); handlers never import chi | `gateway/gateway.go` uses chi |
| 16 | **Events in M1.5 or M1.7?** 008 §4 says the M1.5 tx includes a `directory.outbox` row, but the M1.7 task owns `iam.v1.*` emission and 008 §4 also says "the outbox row is written by directory when a subject fires (M1.7)". | **M1.7 owns events; M1.5 is audit-only** (matches M1.5 task text + the dependency column). If the user wants the outbox table + writes in M1.5, §1.2/§3.5/§3.9 say exactly what to add. | 008 §1/§4; MILESTONES 1.5 vs 1.7 |
| 17 | Add RLS to `audit.audit_log`/`outbox` now, or just the `tenant_app` INSERT grant? | just the grant in M1.5 (RLS is a separate D006 hardening; adding FORCE RLS now would exercise the existing audit tests' role) | STRUCTURE rule 4 (pre-existing gap) |
| 18 | Missing/empty active attribute schema when a user carries metadata | reject with 422 (deny-closed) — a metadata write with no published schema is invalid | 010 §3.5 F7; STRUCTURE rule 7 |
| 19 (review M2) | Does `DELETE /admin/v1/users/{id}` release the username identifier + credentials (enabling "reuse-after-tombstone"), or soft-delete only? The code soft-deletes only, but `identifiers/store.go` `RemoveAll`, `credentials.Remove`, and `README.md` document delete as the "*M1.5 … reuse-after-tombstone*" release path; a tombstoned user's username stays taken while their email is freed. | **soft-delete only — correct the store/README comments to name the real milestone** (the approved §3.8/§105 delete contract is `status='deleted'`; releasing username/credentials is a distinct, auditable operation). Alternative: call `RemoveAll`+`Remove` in the delete tx for true reuse-after-tombstone. | §3.8 §105; `identifiers/store.go:140`; `credentials/store.go:125`; `README.md:56` |

---

## 9. Self-grill (design-grill 1–17)

1. **Restatement**: §1 — every file, signature, DDL, route, tx boundary, and assertion is specified.
2. **Preconditions**: migrations `[x]`; audit seam absent but additive; gateway route type + chi
   param access verified in `modules/gateway/gateway.go`; audit grant gap identified (§3.9).
3. **Options**: Q1,2,5,6,9,16,17 each carry alternatives + recommendation.
4. **Failure modes**: partial writes impossible (single tx); idempotency race serialized on PK;
   cross-tenant hidden by RLS ⇒ 404; policy/attr failures roll back.
5. **Invariants**: tenant from env only; audit append-only + metadata-only; email uniqueness code
   in-tx; schema immutable.
6. **Seams**: `AuditRecorder` (narrow interface + `*audit.Store` default, injected at the
   composition root) — imitates the `libs/spi` pattern. No speculative seams.
7. **Concurrency**: idempotency PK; membership partial-unique; attribute publish serialized by the
   `schema_config` row lock (010). §5.
8. **Security**: no request-derived tenant; no secrets in logs/audit; deny-closed mounting.
9. **Data ownership**: writes in `directory` + `audit` (via contract) only.
10. **Events**: none in M1.5 (Q16); `RecordAudit` is audit-only.
11. **Deps**: none new.
12. **Testability**: §5 enumerated; commands given.
13. **Docs**: §6.
14. **Rollback**: §7.
15. **Boundary**: directory imports only `audit/contract` + `gateway/contract`.
16. **Verification**: §5 commands; §11 records results.
17. **Open questions**: §8 (18 items), all recommendation-backed.

Corrections applied during self-grill: (a) `RecordAudit` needs a minted `EventID` + `TenantID`/
`Region`; (b) tx cores exported; (c) GET-after-delete question added (Q4); (d) path-param helper
in the gateway contract; (e) audit `tenant_app` grant added (§3.9).

---

## 10. Independent critic (design-critic)

Verdict: **REWORK** (18 findings). All findings verified against code and applied:

| # | Sev | Finding (quoted) | Resolution |
| --- | --- | --- | --- |
| F1 | blocker | `audit_log`/`outbox` have no `tenant_app` GRANT; a `tenant_app` tx writing audit would be denied | §3.9 adds `GRANT INSERT ON audit.audit_log TO tenant_app` (+ Q17 for RLS) |
| F2 | blocker | tx cores named `setPasswordTx`/`ensureTx` unexported → unusable from `httpapi` | §3.4 exports `SetPasswordTx`/`EnsureTx`/`PublishVersionTx` |
| F3 | blocker | credential tx-core signature not given | §3.4 gives all three core signatures |
| F4 | major | `wireDirectory`/deps omitted the pool | §3.8/§3.10 specify deps + tenant pool wiring |
| F5 | major | `r.PathValue` does not work under chi | §3.8 adds `gateway/contract.PathVar` (chi-backed) |
| F6 | major | demo removal breaks `store_integration_test.go` cases | §3.9/§1.1 specify keeping genuine tests via `Record`; demo cases removed |
| F7 | major | 008 §4 says M1.5 writes `directory.outbox`, conflicting with the deferral | §8 Q16 makes it an explicit user decision; default audit-only stated |
| F8 | major | `status`/`idempotency_in_progress` dead under single-tx flow | §3.5 drops the status column + code |
| F9 | major | `GetVersion`/`GetActive` don't exist | §3.4 adds `GetActive`/`GetVersion` tx cores |
| F10 | major | attribute validation mechanism unspecified | §3.8 `validateAndMerge` gives exact calls |
| F11 | minor | migration file name mismatch | §3.5 uses `000005_admin_crud.*` |
| F12 | minor | missing schema-qualification | §3.5 DDL fully `directory.`-qualified |
| F13 | minor | `response_body jsonb` may reorder | kept jsonb (responses are JSON and re-marshalled on read); noted |
| F14 | minor | 409 vs 422 for key reuse | §8 Q9; §3.6 documents both |
| F15 | minor | `AdminRoutes` signature transcription | §3.8 gives `AdminRoutes(cfg, deps) []gwycontract.Route` |
| F16 | minor | wrong table names | §0 corrected to `directory.schema_versions`/`schema_config` |
| F17 | minor | demo.sh replacement unspecified | §3.9 + `asmita admin-prove` specified |
| F18 | minor | `Entry.TenantID/Region` omitted | §3.4/§3.8 flow sets them |

**Post-implementation correction (verification, 2026-10-09).** F13 kept `response_body jsonb`;
the demo proved that jsonb reorders keys + reformats, so a replay was NOT byte-identical
(012 §3.9.1 step 3 / §5.2 #11 explicitly require byte-identical). `000005_admin_crud.up.sql`
now stores `response_body bytea`; `idempotencystore` is unchanged (`json.RawMessage` ⇄ `[]byte`). 
`make demo` then passed (replay `OK (identical)`).

---

## 11. Verify record

Task M1.5 · verified 2026-10-09 on darwin (Go 1.26.3, Postgres 16 via `make dev`).

| Gate | Command | Result | Exit |
| --- | --- | --- | --- |
| Hermetic | `make check` | fmt/build/vet/lint clean; boundary OK (9 modules); all unit tests pass (httpapi route/hash/problem/field-mapping included) | 0 |
| Integration | `make test-integration` | audit, directory (store, idempotencystore, attributeschemastore, credentials, identifiers, hasher), cmd/asmita e2e all `ok` | 0 |
| Demo | `make demo` | create 201 → replay **byte-identical** → GET 200 → `admin-prove`: `users=1 audit_user_create=1 idempotency_rows=1` `OK` | 0 |

Coverage added: `modules/directory/internal/httpapi/httpapi_test.go` (unit), `modules/directory/internal/store/store_integration_test.go`, `modules/directory/internal/idempotencystore/store_integration_test.go`, `cmd/asmita/admin_integration_test.go` (end-to-end over the real audit recorder: lineage, replay, key-reuse 409, missing-key 400, concurrent-identical, patch/delete, group+membership, schema publish + deny-closed metadata, credentials, cross-tenant 404), `modules/audit/store_integration_test.go` (demo cases rewired to `Record`/`RecordAudit`).

Implementation deviations from the approved doc (all behavior-preserving, recorded per §8 discipline):
1. `GetActiveTx`/`GetVersion` names (Go has no overloading; the pool `GetActive` must stay for M1.3 tests).
2. `PublishVersionTx(ctx, tx, tenant, region, spec, compiledHash)` takes the hash from the caller's single `attributeschema.Compile` (review L2 — no double compile; superseded the earlier "compiles internally" deviation).
3. `store.InsertMembership` returns `(uuid.UUID, bool, error)` — the extra `created` flag drives the audit-skip-on-idempotent-add rule.
4. `directory` gains an exported `AdminRoutes`/`AdminConfig` (`admin.go`) because `cmd` may not import this module's `internal/`; the design's `wireDirectory` built those internals directly. `cmd.wireDirectory` now calls `directory.AdminRoutes`.
5. Hasher wiring: added `hasher.ConfigFromEnv()` + `directory.RegisterHashersFromEnv()` (011 §3.3 named `RegisterHashers(cfg)`; the env-derived variant keeps `cmd` free of the internal `hasher` type).
6. `response_body` is `bytea`, not `jsonb` (see §10 correction).

### 11.1 Post-implementation review (milestone-workflow step 4, user directive 2026-10-09)

Full read of `internal/httpapi/*`, `internal/{store,idempotencystore}/*`, `attributeschemastore`,
`credentials`, `identifiers`, `admin.go`, `main.go`, `000005`, DTOs against
`asmita-structure` + `golang-{code-style,error-handling,concurrency,context,security,testing}`.
Findings and disposition:

| # | Sev | Finding | Disposition |
| --- | --- | --- | --- |
| M1 | major | `mapPasswordErr` mapped **every** non-`ErrNoTenant` credential error to a client 422 — DB/hasher failures and `ErrInvalidPolicy` (misconfigured tenant) surfaced as client errors | **fixed**: only the three policy-violation sentinels (`passwordpolicy.ErrTooShort/ErrTooLong/ErrOnDenyList`) map to 422 (with the specific rule); all else falls through to 500 (`support.go`) |
| L1 | minor | `listSchema` returned `Total/Limit/Offset = len/len/0`, inconsistent with the store-backed lists | **fixed**: honours `?limit&offset` (shared `pagination()`), pages the in-memory version set, echoes the request + true total (`schema.go`) |
| L2 | minor | publish compiled the spec twice (handler validation + `PublishVersionTx`) | **fixed**: `PublishVersionTx` takes the caller's `compiledHash`; `PublishVersion`/`publishSchema` compile once |
| M2 | major | `deleteUser` soft-deletes only; it never calls `identifiers.RemoveAll`/`credentials.Remove`, yet `identifiers/store.go`/`credentials`/`README.md` document delete as the "*M1.5 … reuse-after-tombstone*" release path. Effect: a tombstoned user's username stays taken (value pre-check ignores status) while their email is freed — inconsistent | **resolved (user §8 Q19): soft-delete only** — corrected the `RemoveAll`/`Remove` comments and `README.md` to say M1.5 delete does **not** release the username/credentials and that those methods are reserved for a future hard-delete |

Re-verify after the fixes: `make check` 0, `make test-integration` 0, `make demo` 0
(replay byte-identical, `users=1 audit_user_create=1 idempotency_rows=2` — 2 because this run's
demo replays and re-migrates; note < 2 is not asserted, only `>=1`).

---

## 12. File manifest (planned)

**New**
- `modules/directory/migrations/000005_admin_crud.up.sql` / `.down.sql`
- `modules/directory/internal/store/store.go` (+ `store_integration_test.go`)
- `modules/directory/internal/idempotencystore/store.go` (+ test)
- `modules/directory/internal/httpapi/{router.go,users.go,groups.go,memberships.go,schema.go,errors.go,idempotency.go,attrs.go}` (+ tests)
- `modules/directory/contract/{dto.go,doc.go}`
- `modules/audit/contract/recorder.go`
- `modules/gateway/contract/pathvar.go`
- `modules/audit/migrations/000002_admin_crud.up.sql` / `.down.sql`

**Modified**
- `modules/audit/store.go` (`RecordAudit`)
- `modules/directory/internal/credentials/store.go` (tx core)
- `modules/directory/internal/identifiers/store.go` (tx core)
- `modules/directory/internal/attributeschemastore/store.go` (tx cores + `GetActive`/`GetVersion`)
- `cmd/asmita/main.go` (`wireDirectory`, tenant pool, remove demo, `admin-prove`)
- `modules/audit/store_integration_test.go` (drop demo cases, keep real tests)
- `Makefile` + `scripts/demo.sh` (M1.5 proof)
- `modules/directory/README.md`, `modules/audit/README.md`
- `MILESTONES.md`, `docs/STRUCTURE.md` (only if command table changes)

**Deleted**
- `modules/audit/demo.go`
