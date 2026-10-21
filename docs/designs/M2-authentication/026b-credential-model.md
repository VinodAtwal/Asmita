# D026b — Credential & ceremony data model (M2.3 sub-design)

| | |
| --- | --- |
| **Status** | `APPROVED` <!-- DRAFT · IN REVIEW · APPROVED · IMPLEMENTED · SUPERSEDED · REJECTED --> |
| **Task** | M2.3 — Passkeys/WebAuthn (issue #__) |
| **Author / date** | opencode, 2026-10-20 |
| **Approved by / date** | — |
| **Parent** | [`026-passkeys-webauthn.md`](026-passkeys-webauthn.md) — §5 shared decisions are normative |
| **Consumed by** | `026c`, `026d`, `M2.5` (list/manage render), `M2.7` (audit), `M2.8` (store exercised in drill) |

## Why

**Problem.** M2.3 must persist two distinct things that have no home today: (1) a **credential** — the
public key, credential ID, per-user handle, sign counter, and authenticator flags that WebAuthn
requires to survive for the **lifetime of the credential**; and (2) **ceremony state** — the challenge
and reconstructed `SessionData` that must live *only* long enough to span a begin→finish pair, single
use, expiring. Getting either shape wrong is unrecoverable: a mis-keyed credential can be exercised in
the wrong tenant scope; a lost `user_verified`/`sign_count` column silently defeats clone detection and
re-attestation for good; a client-held ceremony state is an authentication-bypass. `023a`'s
`authn.sessions` is the *session* anchor, not a credential store, so a new store is required.

**Value.** This sub-design is the **data anchor** for the whole factor: every ceremony reads/writes
here, M2.5 lists/removes credentials here, M2.7 audits from here. It is what makes "enrollment + login,
resident keys" (M2.3 *Done when*) physically possible, and it fixes the tenant-scoped uniqueness model
(`(rp_id, credential_id)`) that `026a` requires. It also defines the PII-minimum posture (public key +
metadata only; never private material) that keeps the store GDPR-defensible.

**Criticality & priority.** **Critical, now.** Blast radius if wrong: cross-tenant credential
confusion, permanent loss of clone-detection signals, or an RLS gap exposing one tenant's credentials
to another. It is a hard prerequisite for `026c`/`026d` and sits on the Part 3 proof-gate path.
**Task id + Depends → Done when:** `026b` · `M2.1` → migration `000003` replays `up/down/up`; RLS
proven with two tenants; a credential round-trips via the store API. Product work, now.

## 0. Preconditions
Parent `026` §0/§5. Specifically: `authn` schema + roles exist (`000001`); `000002` established the
`(tenant_id, id)` **composite-FK parent** pattern (ADR `002`) and RLS grant shape; `libs/tenancy`
(`Begin(ctx, pool, tenant)`) available; `auditcontract.AuditRecorder` available; `libs/ids` mints
uuidv7; the library's own PostgreSQL storage guidance (v0.18.2 "Storage" section) is the schema
reference (research §3).

## 1. Scope
**In:** `authn.webauthn_users` (per-user handle), `authn.webauthn_credentials`, and
`authn.webauthn_ceremonies` (server-side ceremony state); migration `000003_authn_webauthn` (up/down);
RLS policies + grants; the `contract` read model M2.5 consumes; purge/retention posture for ceremony
state. **Out:** the ceremony *logic* (`026c`); RP-ID derivation (`026a`); policy (`026d`). Field names
for the policy-driven columns (`attestation_type`, `uv` handling) are fixed **here** (schema owner)
even where their semantics belong to `026d`.

## 2. Fit in the global picture
One owner (`modules/authn`), one schema (`authn`), additive migration `000003` (never edits
`000001`/`000002`). Credentials link to a directory user **only** by `(tenant_id, subject)` — no FK to
`directory` (module boundary law). `M2.5` renders the list/remove surface from `contract.PasskeyCredential`.
The ceremony table is a **work queue**, aggressively purged; it is not a durable record.

## 3. Options considered

### 3.1 Credential persistence shape
| Option | Trade-off | Evidence |
| --- | --- | --- |
| Single opaque column (JSONB/bytea for the whole `Credential`) | Simple, but loses typed/queryable/indexable fields; library explicitly calls this the non-preferred shape; can't enforce per-field constraints or audit individual values. | library "Storage" §1 |
| **Explicit per-field columns using native types** — chosen | Typed, queryable, constraint-able, matches the library's recommended shape; lets `(rp_id, credential_id)` be a unique index and flags be booleans. | library "Storage" §1 |

### 3.2 User handle placement
| Option | Trade-off |
| --- | --- |
| Store the handle on each credential row | **Wrong**: a user may own several credentials that must share one handle; storing per-row permits divergence and breaks discoverable login. Library: "MUST NOT be stored on the credential row". |
| **Store once per `(rp_id, user_id)` in `webauthn_users`** — chosen | Exactly the library requirement; enables handle-first discoverable resolution and handle-first uniqueness. |

### 3.3 Ceremony state
| Option | Trade-off |
| --- | --- |
| Client-held (cookie with `SessionData`) | Common, but the app then owns integrity/size/TTL and it is far easier to get wrong; also cross-tenant if cookie scope is mis-set. |
| **Server-side table, single-use, expiring, RP-ID-bound** — chosen | Library-compliant, auditable, tenant-scoped by RLS, easy to reap. Slightly more DB traffic per ceremony (negligible). |

### 3.4 Sign-count / flags columns
| Option | Trade-off |
| --- | --- |
| Persist the counter and flags in one `bytea` blob | Opaque; can't query "credentials with clone warnings". |
| **Persist `sign_count`, `clone_warning`, `backup_eligible`, `backup_state`, `user_verified` as columns** — chosen | Queryable, auditable, matches library "must be written back on every successful login" (D5). |

## 4. Reasoning & best practices
- Follow the library's **own** recommended schema shape (it is written for PostgreSQL and names every
  column) but adapt to Asmita's conventions: add `tenant_id`+`region`, use the `(tenant_id, id)`
  composite-FK parent pattern (ADR `002`), RLS-`FORCE` every table, and use `text` PKs (uuidv7) to
  match `authn.sessions`.
- Keep the **public key** as `bytea` (never log it; it is public but is still ceremony material).
- Store `attestation` (the raw object) only when attestation is not `none`; the default is to store
  `NULL` (D6) to avoid retaining unused attestation blobs.
- Ceremony rows are **single-use**: consumed by a `DELETE ... RETURNING` at finish, and reaped by a
  background tick if abandoned (TTL ≈ 5 min, matching the WebAuthn challenge lifetime).

## 5. Standards adherence
- **WebAuthn L2/L3 Credential Record** (all fields the RP must retain) — mapped 1:1 below.
- **library "Storage" guidance** (v0.18.2): per-field columns; handle per user; RP-ID partitioning;
  write back mutable fields on every login.
- **STRUCTURE rule 3/4/8**: `tenant_id`+`region` on every store, RLS `FORCE`, idempotent DDL.
- **ADR `002`** composite-FK pattern; **ADR `001`** isolation philosophy.

## 6. Attack vectors
| Vector | Mitigation |
| --- | --- |
| Cross-tenant credential read/write | RLS `FORCE` + `tenant_id` in every predicate; no cross-schema access |
| Credential ID collision across tenants | Unique index is `(tenant_id, rp_id, credential_id)`; RP ID already tenant-scoped (`026a`) |
| Handle divergence across a user's credentials | Handle stored once per `(rp_id, user_id)`; unique per `(rp_id, handle)` |
| Ceremony replay / abandonment | Single-use `DELETE ... RETURNING`, TTL + reaper, RP-ID-bound |
| Retained attestation / PII leakage | `attestation` NULL by default; no PII columns; public key not logged (D11) |
| Migration drift | Idempotent DDL (`IF NOT EXISTS`), tested `up/down/up` |

## 7. Detailed design

### 7.1 Package layout (new files)
```
modules/authn/
  internal/webauthn/
    store.go        # PasskeyStore: users/credentials/ceremonies read+write
    model.go        # internal row structs <-> library *webauthn.Credential mapping
  contract/
    passkey.go      # consumer-defined read model (zero deps)
  migrations/
    000003_authn_webauthn.up.sql
    000003_authn_webauthn.down.sql
```

### 7.2 `contract/passkey.go` (consumer-defined, zero deps)
```go
package contract

import "time"

// PasskeyCredential is the read model the admin/self-service surfaces (M2.5)
// render. It carries NO key material and NO user handle.
type PasskeyCredential struct {
    ID           string     // authn.webauthn_credentials.id (uuidv7)
    Subject      string     // directory user (opaque subject)
    RPID         string     // scoping RP ID (informational; tenant implied)
    AAGUID       string     // canonical UUID string; "" if unknown
    AAGUIDName   string     // from the in-code name map (026d §7.5); "" if unknown
    Transports   []string   // usb|nfc|ble|internal|hybrid|smart-card
    Discoverable bool        // credProps.rk (resident/discoverable passkey)
    BackupEligible bool
    BackupState    bool
    UserVerified   bool
    SignCount    int64
    CloneWarning bool
    CreatedAt    time.Time
    LastUsedAt   *time.Time
}

// PasskeyReader lists a subject's credentials for a tenant. Implemented by
// internal/webauthn.PasskeyStore; consumed by M2.5.
type PasskeyReader interface {
    ListCredentials(ctx context.Context, tenant tenancy.Tenant, subject string) ([]PasskeyCredential, error)
    CountCredentials(ctx context.Context, tenant tenancy.Tenant, subject string) (int, error)
}
```
`(tenancy` import in `contract` is legal: `scripts/check-boundaries.sh` allows `modules/*` → `libs/*`,
and `contract` already imports `libs/*` elsewhere in the tree; the earlier "already is in
`contract/session.go`" claim was wrong (that file imports only `context`/`time`) and is corrected
here (critic #6).)

### 7.3 Migration `000003_authn_webauthn.up.sql` (complete, idempotent)
```sql
-- D026 M2.3: WebAuthn/passkey credential store + server-side ceremony state.
-- Schema authn; roles exist from 000001. Idempotent by STRUCTURE rule 8.
-- Column set follows the go-webauthn v0.18.2 "Storage" guidance (explicit per-field).

-- Per-user WebAuthn handle: one row per (tenant, rp_id, subject). The handle is
-- the opaque User.WebAuthnID exchanged with authenticators and MUST be stable
-- for the account's lifetime (library requirement); it is stored once per user.
CREATE TABLE IF NOT EXISTS authn.webauthn_users (
  tenant_id   text NOT NULL CHECK (tenant_id <> ''),
  region      text NOT NULL,
  id          text NOT NULL,                       -- uuidv7 (internal PK)
  rp_id       text NOT NULL CHECK (rp_id <> ''),   -- scoping RP ID (026a)
  subject     text NOT NULL CHECK (subject <> ''), -- directory user (opaque)
  handle      bytea NOT NULL,                      -- User.WebAuthnID; stable per (rp_id,subject)
  created_at  timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (tenant_id, id),
  CONSTRAINT webauthn_users_subject_uniq UNIQUE (tenant_id, rp_id, subject),
  CONSTRAINT webauthn_users_handle_uniq  UNIQUE (tenant_id, rp_id, handle)
);
CREATE INDEX IF NOT EXISTS ix_webauthn_users_subject ON authn.webauthn_users (tenant_id, subject);

CREATE TABLE IF NOT EXISTS authn.webauthn_credentials (
  tenant_id         text NOT NULL CHECK (tenant_id <> ''),
  region            text NOT NULL,
  id                text NOT NULL,                 -- uuidv7 (internal PK)
  rp_id             text NOT NULL CHECK (rp_id <> ''),
  subject           text NOT NULL CHECK (subject <> ''),
  credential_id     bytea NOT NULL,                -- Credential.ID (authenticator)
  public_key        bytea NOT NULL,                -- Credential.PublicKey
  attestation_type  text NOT NULL DEFAULT 'none',  -- Credential.AttestationType
  attestation_format text NOT NULL DEFAULT '',     -- Credential.AttestationFormat
  attestation       bytea,                          -- raw object; NULL when type=none (D6)
  transport         text NOT NULL DEFAULT '',      -- comma-separated: usb,nfc,ble,internal,hybrid
  discoverable      boolean NOT NULL DEFAULT false,-- credProps.rk result (research §5): resident/discoverable
  aaguid            bytea,                          -- Authenticator.AAGUID (always stored, D6)
  sign_count        bigint NOT NULL DEFAULT 0,     -- Authenticator.SignCount (D5)
  clone_warning     boolean NOT NULL DEFAULT false,-- Authenticator.CloneWarning (D5)
  attachment        text NOT NULL DEFAULT '',      -- Authenticator.Attachment (platform|cross-platform)
  flags             bytea NOT NULL DEFAULT '\x00', -- CredentialFlags.ProtocolValue (one octet)
  user_present      boolean NOT NULL DEFAULT false,-- Flags.UserPresent
  user_verified     boolean NOT NULL DEFAULT false,-- uvInitialized; only advances false->true (D5/D7)
  backup_eligible   boolean NOT NULL DEFAULT false,-- Flags.BackupEligible
  backup_state      boolean NOT NULL DEFAULT false,-- Flags.BackupState
  extensions        bytea,                          -- durable extension results (credProps), NULL ok
  created_at        timestamptz NOT NULL DEFAULT now(),
  last_used_at      timestamptz,
  PRIMARY KEY (tenant_id, id),
  -- Scoping key (D2/026a): a credential is unique within its RP scope.
  CONSTRAINT webauthn_credentials_kid_uniq UNIQUE (tenant_id, rp_id, credential_id)
  -- NOTE (self-grill S3): NO CHECK on attestation_type/attestation_format. In
  -- go-webauthn >= v0.17 these are version-coupled strings (AttestationType was
  -- split from AttestationFormat; the library ships IsAttestationFormatString to
  -- migrate old rows), so a hard DB enum would break on a library bump. They are
  -- validated in Go (model.go) against the pinned library's values instead.
);
CREATE INDEX IF NOT EXISTS ix_webauthn_credentials_subject ON authn.webauthn_credentials (tenant_id, subject);

-- Server-side ceremony state (D3): the challenge + reconstructed SessionData,
-- single-use, short-lived, RP-ID-bound. This is a work queue, not a record.
CREATE TABLE IF NOT EXISTS authn.webauthn_ceremonies (
  tenant_id   text NOT NULL CHECK (tenant_id <> ''),
  region      text NOT NULL,
  id          text NOT NULL,                       -- uuidv7
  challenge   bytea NOT NULL,                      -- raw challenge bytes (also unique below)
  rp_id       text NOT NULL CHECK (rp_id <> ''),
  subject     text NOT NULL DEFAULT '',            -- bound user (empty for discoverable begin)
  kind        text NOT NULL CHECK (kind IN ('registration','authentication')),
  auth_request_id text NOT NULL DEFAULT '',         -- bound pending auth request (026c §8.1 #4; empty for registration)
  session_data bytea NOT NULL,                     -- go-webauthn SessionData (json or msgpack)
  created_at  timestamptz NOT NULL DEFAULT now(),
  expires_at  timestamptz NOT NULL,
  PRIMARY KEY (tenant_id, id),
  CONSTRAINT webauthn_ceremonies_challenge_uniq UNIQUE (tenant_id, challenge)
);
CREATE INDEX IF NOT EXISTS ix_webauthn_ceremonies_expires ON authn.webauthn_ceremonies (expires_at);

-- RLS: FORCE, tenant-scoped, one policy per table (mirrors 000002).
ALTER TABLE authn.webauthn_users        ENABLE ROW LEVEL SECURITY;
ALTER TABLE authn.webauthn_users        FORCE  ROW LEVEL SECURITY;
ALTER TABLE authn.webauthn_credentials  ENABLE ROW LEVEL SECURITY;
ALTER TABLE authn.webauthn_credentials  FORCE  ROW LEVEL SECURITY;
ALTER TABLE authn.webauthn_ceremonies   ENABLE ROW LEVEL SECURITY;
ALTER TABLE authn.webauthn_ceremonies   FORCE  ROW LEVEL SECURITY;

DROP POLICY IF EXISTS webauthn_users_tenant ON authn.webauthn_users;
CREATE POLICY webauthn_users_tenant ON authn.webauthn_users
  USING (tenant_id = current_setting('app.tenant_id', true))
  WITH CHECK (tenant_id = current_setting('app.tenant_id', true));

DROP POLICY IF EXISTS webauthn_credentials_tenant ON authn.webauthn_credentials;
CREATE POLICY webauthn_credentials_tenant ON authn.webauthn_credentials
  USING (tenant_id = current_setting('app.tenant_id', true))
  WITH CHECK (tenant_id = current_setting('app.tenant_id', true));

DROP POLICY IF EXISTS webauthn_ceremonies_tenant ON authn.webauthn_ceremonies;
CREATE POLICY webauthn_ceremonies_tenant ON authn.webauthn_ceremonies
  USING (tenant_id = current_setting('app.tenant_id', true))
  WITH CHECK (tenant_id = current_setting('app.tenant_id', true));

-- Grants: the tenant_app role gets DML only (no DDL) on the new tables.
GRANT SELECT, INSERT, UPDATE, DELETE ON authn.webauthn_users       TO tenant_app;
GRANT SELECT, INSERT, UPDATE, DELETE ON authn.webauthn_credentials TO tenant_app;
GRANT SELECT, INSERT, UPDATE, DELETE ON authn.webauthn_ceremonies  TO tenant_app;
-- The ceremony reaper runs on the system_batch pool (mirrors StartSessionMaintenance),
-- so system_batch needs full DML on the ceremony queue (critic #2). Users/credentials
-- are request-path only, but grant ALL there too for the bulk-purge/account-deletion seam.
GRANT ALL ON authn.webauthn_ceremonies TO system_batch;
GRANT ALL ON authn.webauthn_users, authn.webauthn_credentials TO system_batch;
```

**Value-set validation (critic #11):** removed the DDL `CHECK` (self-grill S3), so `model.go` MUST
enumerate the accepted set. `attestation_type` accepts the pinned library's values (W3C set:
`none`, `self`, `basic`, `attca`, `anonca`); `attestation_format` accepts any value for which
`protocol.IsAttestationFormatString(s)` is true (e.g. `packed`, `tpm`, `android-key`, `apple`,
`fido-u2f`, `none`, plus `*_full`/`*_surrogate` variants). The validator rejects anything else with a
constructor error, and `IsAttestationFormatString` is the migration-compat gate for older rows.

**Package/firewall rule (critic #7).** `store.go`/`model.go`/`handler.go`/`flows.go`/`authz.go` all
live in the **same** `internal/webauthn` package, so passing `*webauthn.Credential` between store and
handler is **intra-package** and legal. The firewall applies at the package edge: **no** library type
may appear in `contract/`, in the exported `authn` surface, or in any other `internal/*` package. A
future split (e.g. a `store` subpackage) must keep the library types inside the subpackage that the
firewall allow-list names.

### 7.4 Migration `000003_authn_webauthn.down.sql`
```sql
-- Drop the passkey state, KEEP the authn schema + cluster roles (mirrors 000002 down).
DROP TABLE IF EXISTS authn.webauthn_ceremonies;
DROP TABLE IF EXISTS authn.webauthn_credentials;
DROP TABLE IF EXISTS authn.webauthn_users;
```
(RLS policies and grants die with their tables; no other object is touched.)

### 7.5 Store API (`internal/webauthn/store.go`)
```go
package webauthn

// PasskeyStore persists WebAuthn users, credentials and ceremony state. All
// methods open their own tenancy tx (tenancy.Begin) unless a tx is supplied.
type PasskeyStore struct { pool *pgxpool.Pool; audit auditcontract.AuditRecorder; ids func() string; log *slog.Logger }

func NewPasskeyStore(pool *pgxpool.Pool, audit auditcontract.AuditRecorder, log *slog.Logger) *PasskeyStore

// EnsureUserHandle returns the stable handle for (tenant, rp_id, subject),
// minting and persisting one (32 random bytes, libs/ids-adjacent crypto/rand)
// on first use. Idempotent under concurrency (unique constraint + retry).
func (s *PasskeyStore) EnsureUserHandle(ctx context.Context, t tenancy.Tenant, rpID, subject string) ([]byte, error)

// CredentialsForSubject lists a subject's credentials (allow-list login, M2.5).
func (s *PasskeyStore) CredentialsForSubject(ctx context.Context, t tenancy.Tenant, rpID, subject string) ([]*webauthn.Credential, error)

// CredentialByID resolves a credential in the tenant's RP scope (allow-list finish).
func (s *PasskeyStore) CredentialByID(ctx context.Context, t tenancy.Tenant, rpID string, credID []byte) (*webauthn.Credential, string /*subject*/, error)

// SubjectByHandle resolves the user for a discoverable (passkey) login.
func (s *PasskeyStore) SubjectByHandle(ctx context.Context, t tenancy.Tenant, rpID string, handle []byte) (string, error)

// SaveCredential persists a newly registered credential (registration finish)
// and writes an in-tx audit row (026d §7.6).
func (s *PasskeyStore) SaveCredential(ctx context.Context, t tenancy.Tenant, rpID, subject string, c *webauthn.Credential) (string /*id*/, error)

// TouchCredential writes back the mutable fields on a successful login
// (sign_count, clone_warning, flags/user_verified, backup_state, last_used_at).
func (s *PasskeyStore) TouchCredential(ctx context.Context, t tenancy.Tenant, rpID string, c *webauthn.Credential) error

// RemoveCredential deletes one credential (idempotent), scoped to the subject
// and RP (defence in depth). Returns whether a row existed and the remaining
// RP-correct count for the subject (last-credential warning).
// Signature widened by 026c §12 critic #6: rpID added.
func (s *PasskeyStore) RemoveCredential(ctx context.Context, t tenancy.Tenant, rpID, subject, id string) (existed bool, remaining int, err error)

// --- ceremony state (single-use) ---

func (s *PasskeyStore) PutCeremony(ctx context.Context, t tenancy.Tenant, c Ceremony) (string, error)
// TakeCeremony consumes a ceremony by challenge (DELETE ... RETURNING). It is
// single-use: a second call for the same challenge returns ErrNoCeremony.
func (s *PasskeyStore) TakeCeremony(ctx context.Context, t tenancy.Tenant, rpID string, kind string, challenge []byte) (Ceremony, error)
// ReapCeremonies deletes expired ceremony rows (background tick).
func (s *PasskeyStore) ReapCeremonies(ctx context.Context, t tenancy.Tenant) (int64, error)
```
`Ceremony` is the internal row struct (kind, rpID, subject, challenge, `session_data []byte`,
expiry). `model.go` owns `toCredential(row)` / `fromCredential(c)` mapping (including
`NewCredentialFlags`/`ProtocolValue` round-trip and `aaguid` byte slice). `ErrNoCeremony` =
`errors.New("authn/webauthn: no ceremony")`.

> **Build note (M2.3, 2026-10-21).** Two implementation details settled during the build:
> (a) `CredentialByID` resolves the credential **and** its owner subject in a single query
> (`SELECT subject, rp_id, id, …`), so it opens one transaction, not two; (b)
> `contract.PasskeyCredential.AAGUIDName` ships as `""` until `026d` lands the in-code AAGUID
> name map (§7.5) — the field and its test assertion (§8 #15) are satisfied by the map in
> `026d`, and the store populates every other field now.
>
> **Amendment (implementation critic #4, user 2026-10-21).** `authn.webauthn_ceremonies` gains
> `auth_request_id text NOT NULL DEFAULT ''`, binding a login ceremony to its pending auth request
> (`026c` §8.1 #4). It is persisted by `PutCeremony` and returned by `TakeCeremony`; finish reads it
> from the ceremony (client input ignored). Applied to migration `000003` as an idempotent
> `ALTER TABLE ... ADD COLUMN IF NOT EXISTS` (no prior M2.3 deployment, so forward-only within the
> design set). `Ceremony.AuthRequestID` mirrors it in the row struct.

### 7.5a Verbatim DML (every store statement — critic #4)
All statements run inside `tenancy.Begin(ctx, pool, t)`; every bind that writes a row sets `region =
t.Region` and `tenant_id` comes from the RLS GUC (still written explicitly for clarity). Identifiers
are uuidv7 from `libs/ids`.

```sql
-- EnsureUserHandle: upsert; ON CONFLICT returns the existing handle (idempotent
-- under concurrency). $1 tenant_id, $2 id, $3 region, $4 rp_id, $5 subject, $6 handle.
INSERT INTO authn.webauthn_users (tenant_id, region, id, rp_id, subject, handle)
VALUES ($1, $3, $2, $4, $5, $6)
ON CONFLICT (tenant_id, rp_id, subject) DO NOTHING;
SELECT handle FROM authn.webauthn_users
WHERE tenant_id = $1 AND rp_id = $4 AND subject = $5;

-- CredentialsForSubject / PasskeyReader.ListCredentials (ordered, stable):
SELECT id, credential_id, public_key, attestation_type, attestation_format, attestation,
       transport, discoverable, aaguid, sign_count, clone_warning, attachment, flags,
       user_present, user_verified, backup_eligible, backup_state, extensions,
       created_at, last_used_at
FROM authn.webauthn_credentials
WHERE tenant_id = $1 AND rp_id = $2 AND subject = $3
ORDER BY created_at, id;

-- CredentialByID (allow-list finish; returns subject as $3):
SELECT subject, id, credential_id, public_key, attestation_type, attestation_format, attestation,
       transport, discoverable, aaguid, sign_count, clone_warning, attachment, flags,
       user_present, user_verified, backup_eligible, backup_state, extensions,
       created_at, last_used_at
FROM authn.webauthn_credentials
WHERE tenant_id = $1 AND rp_id = $2 AND credential_id = $3;
-- 0 rows ⇒ ErrNoCredential (generic, anti-oracle).

-- SubjectByHandle (discoverable login resolves handle→subject):
SELECT subject FROM authn.webauthn_users
WHERE tenant_id = $1 AND rp_id = $2 AND handle = $3;
-- 0 rows ⇒ ErrNoCredential.

-- SaveCredential (registration finish). $1 tenant_id,$2 id,$3 region,$4 rp_id,$5 subject,
-- $6 credential_id,$7 public_key,$8 attestation_type,$9 attestation_format,$10 attestation,
-- $11 transport,$12 discoverable,$13 aaguid,$14 sign_count,$15 clone_warning,$16 attachment,
-- $17 flags,$18 user_present,$19 user_verified,$20 backup_eligible,$21 backup_state,$22 extensions.
INSERT INTO authn.webauthn_credentials (
    tenant_id, id, region, rp_id, subject, credential_id, public_key,
    attestation_type, attestation_format, attestation, transport, discoverable, aaguid,
    sign_count, clone_warning, attachment, flags, user_present, user_verified,
    backup_eligible, backup_state, extensions)
VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22);
-- duplicate (tenant_id, rp_id, credential_id) ⇒ unique-violation ⇒ generic error.

-- TouchCredential (login finish; write-back of mutable fields only):
UPDATE authn.webauthn_credentials
SET sign_count      = $3,
    clone_warning   = $4,
    flags           = $5,
    user_present    = $6,
    user_verified   = user_verified OR $7,   -- uvInitialized: monotone false→true
    backup_state    = $8,
    last_used_at    = now()
WHERE tenant_id = $1 AND rp_id = $2 AND credential_id = $9;
-- $1 tenant_id, $2 rp_id, $9 credential_id. The rp_id conjunct is the deployed
-- form (M2.3 build): it adds the RP-ID scope guard on top of the unique
-- (tenant_id, rp_id, credential_id) key, so a cross-RP write cannot match.

-- RemoveCredential: idempotent delete + honest remaining count, RP+subject scoped
-- (026c §12 critic #6: the rp_id + subject conjuncts are defence in depth).
DELETE FROM authn.webauthn_credentials
WHERE tenant_id = $1 AND rp_id = $2 AND subject = $3 AND id = $4;  -- RowsAffected()=0 ⇒ existed=false
SELECT count(*) FROM authn.webauthn_credentials
WHERE tenant_id = $1 AND rp_id = $2 AND subject = $3;              -- remaining

-- PutCeremony:
INSERT INTO authn.webauthn_ceremonies
  (tenant_id, region, id, challenge, rp_id, subject, kind, session_data, auth_request_id, expires_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, now() + interval '5 minutes');

-- TakeCeremony (single-use, RP-ID-bound; challenge ⇒ row):
DELETE FROM authn.webauthn_ceremonies
WHERE tenant_id = $1 AND rp_id = $2 AND kind = $3 AND challenge = $4
  AND expires_at > now()
RETURNING id, rp_id, subject, kind, session_data, auth_request_id, expires_at;
-- 0 rows ⇒ ErrNoCeremony. Expired rows (expires_at <= now()) also return 0 rows by
-- adding `AND expires_at > now()` so a stale row can never complete a ceremony.

-- ReapCeremonies (background tick on the system_batch pool):
DELETE FROM authn.webauthn_ceremonies
WHERE tenant_id = $1 AND expires_at <= now();
```

### 7.6 Retention / purge
- Ceremonies: `expires_at = now() + 5 minutes`; `ReapCeremonies` on a tick (reuse the 023a purge
  cadence) and opportunistically at begin. No PII beyond a subject id.
- Credentials: retained for the account lifetime; removed on explicit removal or account deletion
  (the directory owns account deletion — authn exposes `RemoveCredential`; a directory-driven bulk
  purge seam is **out of scope** here and noted as a follow-up for `M1.2`/deletion work).
- `attestation` blob: NULL unless the tenant opted into non-`none` attestation (`026d` D6).

### 7.7 Same-change docs
`modules/authn/README.md` (store + schema note); parent `026`/this doc + HTML companions.

## 8. Test plan (enumerated — every assertion)
1. Migration `000003` replays `up → down → up` cleanly on a fresh schema.
2. **Two-tenant RLS proof**: tenant A cannot read/insert a `webauthn_credentials` row of tenant B
   (both SELECT and INSERT with a mismatched `tenant_id` are denied).
3. `EnsureUserHandle` is idempotent: two calls for the same `(tenant,rp_id,subject)` return the same
   handle; concurrent calls (10 goroutines) return one handle (unique-constraint retry).
4. Distinct subjects on the same RP get **distinct** handles (unique `(tenant,rp_id,handle)`).
5. `SaveCredential` round-trips a library `*webauthn.Credential` (public key, id, counter, flags,
   transports, aaguid, `discoverable` from `credProps`) and `CredentialsForSubject` returns an equal
   struct.
6. `(tenant, rp_id, credential_id)` uniqueness: a duplicate insert fails.
7. `CredentialByID` returns `ErrNoCredential`/`not found` for an unknown or wrong-RP id.
8. `SubjectByHandle` resolves the owner; an unknown handle returns not-found (discoverable path).
9. `TouchCredential` advances `sign_count`, `last_used_at`, and a `user_verified` true (uvInitialized)
   only ever moves false→true (setting false over true is a no-op).
10. `TakeCeremony` deletes and returns the row; a second `TakeCeremony` for the same challenge returns
    `ErrNoCeremony` (single-use).
11. `TakeCeremony` with the **wrong `rp_id`** returns `ErrNoCeremony` (RP-ID-bound, D3).
12. `ReapCeremonies` deletes only expired rows; a fresh row survives. **Reaper runs on the
    `system_batch` pool** (`StartSessionMaintenance`-style) and succeeds — proving the `system_batch`
    grant (critic #2).
13. `RemoveCredential` is idempotent (second call `existed=false`) and returns the correct `remaining`.
14. `attestation` is NULL for a `none`-attestation credential saved through the normal path.
15. `contract.PasskeyReader` lists exactly a subject's credentials, with `AAGUIDName` populated from the
    name map and `CloneWarning` reflected.
16. `go test -race` over concurrent `SaveCredential`/`TouchCredential` for one tenant.

## 9. Verify commands
```
export PATH="$PATH:$(go env GOPATH)/bin"
go test ./modules/authn/... -race
make test-integration        # -p 1; runs the two-tenant RLS + migration replay proofs
make check
```

## 10. Consequences & rollback
**Consequences.** Three new `authn` tables with RLS; the library's recommended schema shape is
adopted; ceremony state is a short-lived queue. **Rollback.** `000003.down.sql` drops the three tables
(schema/roles retained); no other object depends on them at this stage.

## 11. Verify record
**2026-10-21 — partial build (`026a` + `026b` + `023a` §7.8 seam).** All commands run from the repo
root with `export PATH="$PATH:$(go env GOPATH)/bin"` and the dev stack up (`make dev`):

| Command | Result |
| --- | --- |
| `gofmt -l modules/authn` | clean (empty) |
| `go build ./modules/authn/...` | exit 0 |
| `go vet ./modules/authn/...` | exit 0 |
| `go test -count=1 -race ./modules/authn/internal/webauthn/...` | **ok** (1.7s) |
| `make check` | **exit 0** — build + vet + lint + boundary (13 modules) + unit tests |
| `make test-integration` | **exit 0** — `ok modules/authn/internal/webauthn 0.950s` incl. `TestSaveCredentialRoundTrip` (audit taxonomy), `TestPasskeyReader` (RPID), `TestRLSIsolation` |

Migration `000003` applied via `go run ./cmd/asmita migrate -schema authn … up` on the dev DB; the
integration suite exercises the store end-to-end on the `tenant_app`/`system_batch` pools.
`026c`/`026d` remain unbuilt (routes/ceremonies/policy keys) — their verify records stay open.

## 12. Grill verdict
**Round 1 (self-grill, 2026-10-20).** Verdict: **APPROVED WITH CHANGES** (applied). **S3:** removed the
hard `CHECK` on `attestation_type`/`attestation_format` — these are library-version-coupled strings in
`go-webauthn ≥ v0.17`; validated in Go instead (§7.3, `026` §9 S3). **S4:** added the `discoverable`
(`credProps.rk`) column, read-model field, and test (§7.3, §8 #5). Tenancy: `tenant_id`+`region` on all
three tables, RLS `FORCE`d, composite `(tenant_id, rp_id, …)` uniqueness. No cross-schema FK.

**Round 2 (independent `design-critic`, 2026-10-20).** Verdict: **REWORK** — findings applied:
- **#2 (blocking)** `system_batch` grants added for the ceremony queue (reaper runs on the system
  pool) + §8 #12 test. 
- **#4 (major)** verbatim DML added for every store statement (§7.5a).
- **#6 (major)** corrected the false "`contract/session.go` already imports `tenancy`" claim.
- **#7 (major)** stated the intra-package firewall rule.
- **#11 (minor)** enumerated the accepted `AttestationType`/`AttestationFormat` value set.
- **#8 (minor)** `TouchCredential` uses `Flags.UpdateWithUVInitialization` (monotone) — see §7.5a.
Dropped (not substantiated): #9 ceremony `subject=""` uniqueness — no defect.

**Implementation critic (independent, post-build, 2026-10-21).** Verdict: **REWORK** →
**APPROVED WITH CHANGES** — findings applied:
- **A1 (material)** the pre-`026d` `Manager` hardcoded UV/`residentKey` and ignored the `eff`
  argument. Fixed: `policy.go` (`PasskeyPolicy` + `FromEffective`, fail-closed defaults);
  `Manager.For` caches only RP-ID-derived fields; ceremony-time posture applied from policy
  (§7.5a build note, `026a` §7.3 build note).
- **A2 (material)** audit actions renamed to the approved taxonomy: `authn.webauthn.registered`
  / `authn.webauthn.removed` (`026` §2, `026d` §7.8); assertion added to §8 (audit taxonomy).
- **A4 (minor)** `CredentialByID` folded into one query/tx (§7.5a build note).
- **A5 (minor)** `PasskeyCredential.RPID` now populated; `AAGUIDName` deferral recorded (§7.5a).
- **A6 (minor)** `TouchCredential` `rp_id` conjunct kept and mirrored into §7.5a.
- **B1/B2 (docs)** `AUTHN_WEBAUTHN_DEV_RPID` added to `STRUCTURE.md` §6; `023a` §7.8 amendment
  marked user-decided.

## 13. Approval record
| Role | Name | Decision | Date | Note |
| --- | --- | --- | --- | --- |
| Author | opencode | drafted | 2026-10-20 | — |
| Reviewer | user | **APPROVED** | 2026-10-20 | design set approved; build may start |
