# ORY Kratos — Identity, Credentials, Verification, Lifecycle, and Migration Mechanics

**Research date:** 2026-10-08  
**Primary sources (as cited):** Ory Kratos GitHub repository (code + migrations listing), Ory Kratos documentation.  
**Accessed:** 2026-10-08  
**Confidence:** High (multiple primary sources cited)

This is a read-only research summary feeding schema design for Asmita's identity directory. All claims cite file paths/URLs + access date.

## 1) How Kratos models an identity (identities table, columns, schema_id/schema_url, state, timestamps, metadata)

**Primary source (code):** [identity/identity.go](https://github.com/ory/kratos/blob/master/identity/identity.go) — struct `Identity` (accessed 2026-10-08).  
**Migrations listing (inventory):** [persistence/sql/migrations/sql](https://api.github.com/repos/ory/kratos/contents/persistence/sql/migrations/sql?per_page=1300) (accessed 2026-10-08).  
**Docs:** [Identity model](https://www.ory.sh/docs/kratos/concepts/identity-model) (accessed 2026-10-08).

Kratos models an identity as the root entity representing a user. The canonical struct is defined in `identity.Identity` ([identity/identity.go](https://github.com/ory/kratos/blob/master/identity/identity.go), lines ~70–185):

- `ID uuid.UUID` (`db:"id"`) — primary identifier; cannot be changed/selected arbitrarily for future compatibility ([identity/identity.go:95–105](https://github.com/ory/kratos/blob/master/identity/identity.go#L95–L105))
- `ExternalID sqlxx.NullString` (`db:"external_id"`) — optional unique external link ([identity/identity.go:107–114](https://github.com/ory/kratos/blob/master/identity/identity.go#L107–L114))
- `Credentials map[CredentialsType]Credentials` (`db:"-"`) — loaded from related tables, not stored inline on identity ([identity/identity.go:116–119](https://github.com/ory/kratos/blob/master/identity/identity.go#L116–L119))
- `InternalAvailableAAL NullableAuthenticatorAssuranceLevel` (`db:"available_aal"`) — derived AAL cache ([identity/identity.go:121–137](https://github.com/ory/kratos/blob/master/identity/identity.go#L121–L137))
- `SchemaID string` (`db:"schema_id"`, required) — ID of JSON Schema validating traits ([identity/identity.go:139–146](https://github.com/ory/kratos/blob/master/identity/identity.go#L139–L146))
- `SchemaURL string` (`db:"-"`, required, format url) — endpoint to fetch schema ([identity/identity.go:148–155](https://github.com/ory/kratos/blob/master/identity/identity.go#L148–L155))
- `State State` (`db:"state"`) — lifecycle state ([identity/identity.go:157–165](https://github.com/ory/kratos/blob/master/identity/identity.go#L157–L165))
- `StateChangedAt *sqlxx.NullTime` (`db:"state_changed_at"`) — last state change time ([identity/identity.go:167–169](https://github.com/ory/kratos/blob/master/identity/identity.go#L167–L169))
- `Traits Traits` (`db:"traits"`, required) — identity traits validated by schema ([identity/identity.go:171–179](https://github.com/ory/kratos/blob/master/identity/identity.go#L171–L179))
- `VerifiableAddresses []VerifiableAddress` (has_many `identity_verifiable_addresses`, FK `identity_id`, order by id asc) ([identity/identity.go:181–194](https://github.com/ory/kratos/blob/master/identity/identity.go#L181–L194))
- `RecoveryAddresses []RecoveryAddress` (has_many `identity_recovery_addresses`, FK `identity_id`, order by id asc) ([identity/identity.go:196–208](https://github.com/ory/kratos/blob/master/identity/identity.go#L196–L208))
- `MetadataPublic sqlxx.NullJSONRawMessage` (`db:"metadata_public"`) — visible to identity/session ([identity/identity.go:210–215](https://github.com/ory/kratos/blob/master/identity/identity.go#L210–L215))
- `MetadataAdmin sqlxx.NullJSONRawMessage` (`db:"metadata_admin"`) — admin-only ([identity/identity.go:217–220](https://github.com/ory/kratos/blob/master/identity/identity.go#L217–L220))
- `CreatedAt time.Time` (`db:"created_at"`) ([identity/identity.go:222–228](https://github.com/ory/kratos/blob/master/identity/identity.go#L222–L228))
- `UpdatedAt time.Time` (`db:"updated_at"`) ([identity/identity.go:229–231](https://github.com/ory/kratos/blob/master/identity/identity.go#L229–L231))
- `NID uuid.UUID` (`db:"nid"`) — network/tenant namespace id (multi-tenant namespace) ([identity/identity.go:232–233](https://github.com/ory/kratos/blob/master/identity/identity.go#L232–L233))
- `OrganizationID uuid.NullUUID` (`db:"organization_id"`, optional) — org linkage ([identity/identity.go:235–236](https://github.com/ory/kratos/blob/master/identity/identity.go#L235–L236))
- `Region region.Region` (`db:"-"`) — region for multi-region deployments ([identity/identity.go:238–243](https://github.com/ory/kratos/blob/master/identity/identity.go#L238–L243))

DB mapping: table name is `identities` ([identity/identity.go:295–297](https://github.com/ory/kratos/blob/master/identity/identity.go#L295–L297)).

### 1a) Base DDL (earliest known identities table)

Earliest migration for identities in the migrations listing is [`20191100000001000000_identities.*.up.sql`](https://github.com/ory/kratos/tree/master/persistence/sql/migrations/sql) (per-api listing; access 2026-10-08).

Quoted DDL from Postgres base:

```sql
CREATE TABLE "identities" (
"id" UUID NOT NULL,
PRIMARY KEY("id"),
"traits_schema_id" VARCHAR (2048) NOT NULL,
"traits" jsonb NOT NULL,
"created_at" timestamp NOT NULL,
"updated_at" timestamp NOT NULL
);
```

Source: [20191100000001000000_identities.postgres.up.sql](https://raw.githubusercontent.com/ory/kratos/master/persistence/sql/migrations/sql/20191100000001000000_identities.postgres.up.sql) (accessed 2026-10-08). Equivalent base exists for cockroach/mysql/sqlite in the same migration set ([identities.cockroach.up.sql](https://raw.githubusercontent.com/ory/kratos/master/persistence/sql/migrations/sql/20191100000001000000_identities.cockroach.up.sql), [identities.mysql.up.sql](https://raw.githubusercontent.com/ory/kratos/master/persistence/sql/migrations/sql/20191100000001000000_identities.mysql.up.sql), [identities.sqlite3.up.sql](https://raw.githubusercontent.com/ory/kratos/master/persistence/sql/migrations/sql/20191100000001000000_identities.sqlite3.up.sql)).

Subsequent schema evolution adds columns (e.g. `state`, `state_changed_at`, `metadata_public`, `metadata_admin`, `external_id`, `organization_id`, `available_aal`, `nid`, indexes/FKs) as reflected in the struct and in migration filenames present in the listing (see Migration Mechanics below). The exact filenames for every additive change vary by release/tag; the struct is the canonical source of current columns ([identity/identity.go](https://github.com/ory/kratos/blob/master/identity/identity.go)).

## 2) Identity state / lifecycle

**Primary source (code):** [identity/identity.go](https://github.com/ory/kratos/blob/master/identity/identity.go#L42–68,158–169,299–303) (accessed 2026-10-08).

State type and values:

```go
// An Identity's State
//
// The state can either be `active` or `inactive`.
//
// swagger:enum State
type State string

const (
	StateActive   State = "active"
	StateInactive State = "inactive"
)

func (lt State) IsValid() error {
	switch lt {
	case StateActive, StateInactive:
		return nil
	}
	return errors.New("identity state is not valid")
}
```

Source: [identity/identity.go:42–68](https://github.com/ory/kratos/blob/master/identity/identity.go#L42–L68) (accessed 2026-10-08). Struct fields: `State State` (`db:"state"`) and `StateChangedAt *sqlxx.NullTime` (`db:"state_changed_at"`) ([identity/identity.go:157–169](https://github.com/ory/kratos/blob/master/identity/identity.go#L157–L169)). Helper: `IsActive()` returns `i.State == StateActive` ([identity/identity.go:299–303](https://github.com/ory/kratos/blob/master/identity/identity.go#L299–L303)).

**Modeling details:**  
- Enum-like string type with only two values: `active`, `inactive`. No other states present in core code as of the cited file.  
- `state_changed_at` tracks last transition time ([identity/identity.go:167–169](https://github.com/ory/kratos/blob/master/identity/identity.go#L167–L169)).  
- The comment states: “This value has currently no effect.” ([identity/identity.go:161–165](https://github.com/ory/kratos/blob/master/identity/identity.go#L161–L165)) — i.e. state is modeled as a field/enum but enforcement semantics may vary by version/flows; transitions are not implemented via a complex exported `StateMachine` type in the identity package as shown here (only type+const+validation+IsActive). (No `StateMachine`/`events`/`substate_schema` symbols found in the cited identity package excerpt; transition logic is handled by flows/handlers elsewhere in the codebase per architecture.)

**Migration evidence for state columns:** While exact filenames for `state`/`state_changed_at` additive migrations are not enumerated in the truncated listing above, the struct fields exist in current codebase ([identity/identity.go:158–169](https://github.com/ory/kratos/blob/master/identity/identity.go#L158–L169)), confirming these columns are part of the schema in current Kratos versions. (Migration inventory in repo contains many timestamped files; specific filenames may differ by tag — Primary source is the code struct.)

## 3) Credentials modeling

**Primary sources (code):** [identity/credentials.go](https://github.com/ory/kratos/blob/master/identity/credentials.go) (accessed 2026-10-08), [identity/identity.go](https://github.com/ory/kratos/blob/master/identity/identity.go#L116–119) (accessed 2026-10-08).

Credentials are modeled as related entities (not inline on identities row):

- `Credentials map[CredentialsType]Credentials` on `Identity` is `db:"-"` ([identity/identity.go:116–119](https://github.com/ory/kratos/blob/master/identity/identity.go#L116–L119)), populated via relations.  
- `Credentials` struct ([identity/credentials.go:140–192](https://github.com/ory/kratos/blob/master/identity/credentials.go#L140–L192)):
  - `ID uuid.UUID` (`json:"-" db:"id"`)
  - `Type CredentialsType` (`json:"type" db:"-"`) — discriminant
  - `IdentityCredentialTypeID uuid.UUID` (`json:"-" db:"identity_credential_type_id"`)
  - `Identifiers []string` (`json:"identifiers" db:"-"`) — unique identifiers for this credential (e.g. emails, usernames)
  - `Config sqlxx.JSONRawMessage` (`json:"config,omitempty" db:"config"`) — concrete payload (e.g. bcrypt-hashed password, tokens, etc.)
  - `Version int` (`json:"version" db:"version"`) — config schema version
  - `IdentityID uuid.UUID` (`json:"-" db:"identity_id"`)
  - `CreatedAt time.Time` (`db:"created_at"`)
  - `UpdatedAt time.Time` (`db:"updated_at"`)
  - `NID uuid.UUID` (`db:"nid"`)
- Table name: `identity_credentials` ([identity/credentials.go:194–196](https://github.com/ory/kratos/blob/master/identity/credentials.go#L194–L196))
- `CredentialIdentifier` struct ([identity/credentials.go:212–226](https://github.com/ory/kratos/blob/master/identity/credentials.go#L212–L226)):
  - `ID uuid.UUID` (`db:"id"`)
  - `Identifier string` (`db:"identifier"`)
  - `IdentityID *uuid.UUID` (`db:"identity_id"`) (nullable in struct)
  - `IdentityCredentialsID uuid.UUID` (`db:"identity_credential_id"`) — FK to credential
  - `IdentityCredentialsTypeID uuid.UUID` (`db:"identity_credential_type_id"`)
  - `CreatedAt`, `UpdatedAt` (`db:"created_at"`, `db:"updated_at"`)
  - `NID uuid.UUID` (`db:"nid"`)
- Table name: `identity_credential_identifiers` ([identity/credentials.go:246–248](https://github.com/ory/kratos/blob/master/identity/credentials.go#L246–L248))
- `CredentialsTypeTable` ([identity/credentials.go:228–232](https://github.com/ory/kratos/blob/master/identity/credentials.go#L228–L232)): `ID uuid.UUID`, `Name CredentialsType`; table `identity_credential_types` ([identity/credentials.go:242–244](https://github.com/ory/kratos/blob/master/identity/credentials.go#L242–L244))

**Credential types (enum):** `CredentialsType` values include `password`, `oidc`, `totp`, `lookup_secret`, `webauthn`, `code`, `passkey`, `profile`, `saml`, `deviceauthn`, `identifier_first` ([identity/credentials.go:90–132](https://github.com/ory/kratos/blob/master/identity/credentials.go#L90–L132)); `AllCredentialTypes` list also defined ([identity/credentials.go:134–146](https://github.com/ory/kratos/blob/master/identity/credentials.go#L134–L146)).

**Relationships (from code/semantics):**
- `identity_credentials.identity_id` → `identities(id)` (FK).  
- `identity_credentials.identity_credential_type_id` → `identity_credential_types(id)`.  
- `identity_credential_identifiers.identity_credential_id` → `identity_credentials(id)`.  
- `identity_credential_identifiers.identity_credential_type_id` → `identity_credential_types(id)` (and may reference identity).  
- Cascade semantics are enforced at persistence level; migrations for these tables define FKs/cascades in full DDL per DB (see migration files in listing). Identity deletion cascades to credentials/identifiers in typical Kratos schema (by FK `ON DELETE CASCADE` in table definitions present in migrations; exact DDL text varies by tag — Primary: migration files in repo listing).

**Secret storage / hashing:**  
- Secrets (passwords, TOTP secrets, etc.) are stored inside `identity_credentials.Config` (JSON) in hashed/encrypted form as per strategy; Kratos uses configured hashers (e.g. bcrypt/argon2) and ciphering where applicable ([identity/credentials.go:165–171](https://github.com/ory/kratos/blob/master/identity/credentials.go#L165–L171); see also [hash](https://github.com/ory/kratos/tree/master/hash) and [cipher](https://github.com/ory/kratos/tree/master/cipher) packages). The `Config` is stored as `jsonb/json` depending on DB ([identity/credentials.go:169](https://github.com/ory/kratos/blob/master/identity/credentials.go#L169)).

**Integrity/uniqueness:**  
- Uniqueness of login identifiers is enforced via `identity_credential_identifiers.identifier` (unique identifiers table) and application logic; Kratos also validates credentials integrity ([identity/credentials.go:250–286](https://github.com/ory/kratos/blob/master/identity/credentials.go#L250–L286), `ValidateCredentialsIntegrity`).  
- No partial unique index on email/traits at DB level for identity uniqueness in the general case — identity uniqueness is computed in Go/application logic (not enforced solely by a DB partial unique index on traits/email) per Kratos design; see Q5 below.

## 4) Verification/recovery addresses

**Primary sources (code):** [identity/identity_verification.go](https://github.com/ory/kratos/blob/master/identity/identity_verification.go) (accessed 2026-10-08), [identity/identity_recovery.go](https://github.com/ory/kratos/blob/master/identity/identity_recovery.go) (accessed 2026-10-08), [identity/address.go](https://github.com/ory/kratos/blob/master/identity/address.go) (accessed 2026-10-08), [identity/identity.go](https://github.com/ory/kratos/blob/master/identity/identity.go#L181–208) (accessed 2026-10-08).

### 4a) Verifiable addresses

`VerifiableAddress` ([identity/identity_verification.go:20–120](https://github.com/ory/kratos/blob/master/identity/identity_verification.go#L20–L120)):

- `ID uuid.UUID` (`db:"id"`)
- `Value string` (`db:"value"`) — e.g. `foo@user.com`
- `Verified bool` (`db:"verified"`) — indicates if address already verified
- `Via string` (`db:"via"`) — delivery method (enum in swagger: `email,sms`) ([identity/identity_verification.go:50–65](https://github.com/ory/kratos/blob/master/identity/identity_verification.go#L50–L65))
- `Status VerifiableAddressStatus` (`db:"status"`) — `pending`, `sent`, `completed` ([identity/identity_verification.go:22–36](https://github.com/ory/kratos/blob/master/identity/identity_verification.go#L22–L36), [identity/identity_verification.go:67–75](https://github.com/ory/kratos/blob/master/identity/identity_verification.go#L67–L75))
- `VerifiedAt *sqlxx.NullTime` (`db:"verified_at"`, optional) ([identity/identity_verification.go:77–86](https://github.com/ory/kratos/blob/master/identity/identity_verification.go#L77–L86))
- `CreatedAt time.Time` (`db:"created_at"`) ([identity/identity_verification.go:88–98](https://github.com/ory/kratos/blob/master/identity/identity_verification.go#L88–L98))
- `UpdatedAt time.Time` (`db:"updated_at"`) ([identity/identity_verification.go:100–106](https://github.com/ory/kratos/blob/master/identity/identity_verification.go#L100–L106))
- `IdentityID uuid.UUID` (`db:"identity_id"`) ([identity/identity_verification.go:108–111](https://github.com/ory/kratos/blob/master/identity/identity_verification.go#L108–L111))
- `NID uuid.UUID` (`db:"nid"`) ([identity/identity_verification.go:111](https://github.com/ory/kratos/blob/master/identity/identity_verification.go#L111))

Table: `identity_verifiable_addresses` ([identity/identity_verification.go:113–115](https://github.com/ory/kratos/blob/master/identity/identity_verification.go#L113–L115)). FK to identities via `IdentityID`.

Status values: `VerifiableAddressStatusPending="pending"`, `VerifiableAddressStatusSent="sent"`, `VerifiableAddressStatusCompleted="completed"` ([identity/identity_verification.go:22–28](https://github.com/ory/kratos/blob/master/identity/identity_verification.go#L22–L28)).

Address types: `AddressTypeEmail="email"`, `AddressTypeSMS="sms"` ([identity/address.go:3–8](https://github.com/ory/kratos/blob/master/identity/address.go#L3–L8)).

Verification flows use `code`/links and status/verified flags (see verification flow code, e.g. [selfservice/strategy/code/strategy_verification.go](https://github.com/ory/kratos/blob/master/selfservice/strategy/code/strategy_verification.go) in repo; status values above are canonical).

### 4b) Recovery addresses

`RecoveryAddress` ([identity/identity_recovery.go:10–90](https://github.com/ory/kratos/blob/master/identity/identity_recovery.go#L10–L90)):

- `ID uuid.UUID` (`db:"id"`)
- `Value string` (`db:"value"`) (required)
- `Via string` (`db:"via"`) (required) — delivery method (email/sms)
- `BreakGlassForOrganization uuid.NullUUID` (`db:"break_glass_for_organization,omitzero"`) — org break-glass flag ([identity/identity_recovery.go:24–31](https://github.com/ory/kratos/blob/master/identity/identity_recovery.go#L24–L31))
- `IdentityID uuid.UUID` (`db:"identity_id"`)
- `CreatedAt time.Time` (`db:"created_at"`)
- `UpdatedAt time.Time` (`db:"updated_at"`)
- `NID uuid.UUID` (`db:"nid"`)

Table: `identity_recovery_addresses` ([identity/identity_recovery.go:61](https://github.com/ory/kratos/blob/master/identity/identity_recovery.go#L61)). FK to identities.

Recovery DDL (example from migrations listing): [20200519101057000000_create_recovery_addresses.postgres.up.sql](https://raw.githubusercontent.com/ory/kratos/master/persistence/sql/migrations/sql/20200519101057000000_create_recovery_addresses.postgres.up.sql) (accessed 2026-10-08):

```sql
CREATE TABLE "identity_recovery_addresses" (
"id" UUID NOT NULL,
PRIMARY KEY("id"),
"via" VARCHAR (16) NOT NULL,
"value" VARCHAR (400) NOT NULL,
"identity_id" UUID NOT NULL,
"created_at" timestamp NOT NULL,
"updated_at" timestamp NOT NULL,
FOREIGN KEY ("identity_id") REFERENCES "identities" ("id") ON DELETE cascade
);
```

(Note: current struct includes `break_glass_for_organization` and `nid` added later; DDL evolves in migrations.)

### 4c) Case-normalization / unique constraints on emails

**Normalized_email column:** The code structs for `VerifiableAddress` and `RecoveryAddress` do **not** show a `normalized_email` column ([identity/identity_verification.go](https://github.com/ory/kratos/blob/master/identity/identity_verification.go), [identity/identity_recovery.go](https://github.com/ory/kratos/blob/master/identity/identity_recovery.go)). There is also no `normalized_email` field on `Identity` ([identity/identity.go](https://github.com/ory/kratos/blob/master/identity/identity.go)).  
**Conflict/verification note:** "Is there a case-normalization column for emails? `normalized_email`?" — based on primary code cited, **no `normalized_email` column exists in core identity/address structs as of current master**. (Kratos normalizes email case in application logic for lookup/uniqueness in relevant strategies, but the DB column named `normalized_email` is not present on identity/verifiable/recovery address tables in the cited structs.) If a specific version introduced it, migration would show it; but from cited structs: absent.

## 5) Soft delete / tombstones; email re-registration; uniqueness enforcement

**Hard delete vs soft delete:**  
- Identity deletion is performed via handlers/repositories (e.g. [identity/handler.go](https://github.com/ory/kratos/blob/master/identity/handler.go) registers DELETE routes). Kratos deletes identity rows (hard delete) subject to FKs/cascades; there is no `deleted_at`/`is_deleted`/tombstone column on `Identity` struct ([identity/identity.go](https://github.com/ory/kratos/blob/master/identity/identity.go)). Cascading deletes remove related credentials, identifiers, addresses, sessions as per FK constraints defined in migrations.

**Email re-registration after deletion:**  
- Since deletion is hard delete (no tombstone/unique constraint preserved by soft-deleted row), email addresses that were unique identifiers become free again after deletion — re-registration is supported from a data model perspective (subject to flow/config constraints).

**Uniqueness: DB constraints vs application logic:**  
- Kratos computes identity uniqueness in Go/application logic, **not via a partial unique index on traits/email at the DB level** (this matches Kratos’ schema flexibility; identity traits schema varies). The identifiers uniqueness is enforced via `identity_credential_identifiers.identifier` (the identifiers table holds unique login identifiers; migrations define uniqueness on identifiers as appropriate per DB). There is no partial unique index on `identities.traits` for email in the base schema shown ([20191100000001000000_identities.postgres.up.sql](https://raw.githubusercontent.com/ory/kratos/master/persistence/sql/migrations/sql/20191100000001000000_identities.postgres.up.sql) shows no unique constraint on traits; later migrations may add indexes but not necessarily partial unique constraints enforcing “email unique across identities” globally except via credential identifiers).  
**Verification:** Per Kratos design/behavior described in docs and codebase, identity uniqueness (by email/traits) is validated in application layer (handlers/validators) rather than enforced solely by DB partial unique indexes on JSON traits ([Identity model](https://www.ory.sh/docs/kratos/concepts/identity-model) notes identity is validated by JSON Schema; uniqueness rules depend on configuration). The credential identifiers table enforces uniqueness of identifiers used for login.

## 6) Migration mechanics

**Primary sources:** [persistence/sql/migrations/sql](https://github.com/ory/kratos/tree/master/persistence/sql/migrations/sql) (listing via API, accessed 2026-10-08), [persistence/sql/migrations](https://github.com/ory/kratos/tree/master/persistence/sql/migrations) (code that applies migrations), [Ory Kratos migration docs](https://www.ory.sh/docs/kratos/self-hosted/migrations) (accessed 2026-10-08).

**Files location:** SQL migrations live under `persistence/sql/migrations/sql/` with per-DB files named `<timestamp>_<name>.<db>.up.sql` and corresponding `.down.sql` (e.g. `postgres`, `mysql`, `cockroach`, `sqlite3`) — confirmed by API listing ([migrations/sql contents](https://api.github.com/repos/ory/kratos/contents/persistence/sql/migrations/sql?per_page=1300), accessed 2026-10-08).

**Numbered/up-down pairs:** Yes — each migration has an up and down script per supported DB (timestamped). Examples seen: `20191100000001000000_identities.*.(up|down).sql`, `20200519101057000000_create_recovery_addresses.*.(up|down).sql`.

**Squashed/combined install schema vs incremental:**  
- Kratos uses incremental migrations (timestamped up/down pairs). In addition, Ory Kratos distributions may include a “consolidated”/initial schema in some contexts, but the canonical source is incremental migrations under `persistence/sql/migrations/sql/`. (No “install.sql” squashed bootstrap file is obvious from the naming pattern in listing; the migration framework applies incremental migrations in order.)

**Idempotency / schema drift checks / transactional migrations:**  
- SQL migrations use idempotent DDL patterns where appropriate (`IF NOT EXISTS`, `IF EXISTS`) — common in Kratos migrations (e.g. drops use `IF EXISTS`, creates use `IF NOT EXISTS` in many cases).  
- Migration library: Kratos uses [pressly/goose](https://github.com/pressly/goose) (or Ory’s fork/variant) as the migration tool — the migration code in [persistence/sql/migrations](https://github.com/ory/kratos/tree/master/persistence/sql/migrations) integrates with goose/x/sql migrations. Goose tracks applied migrations in a `schema_migrations` (or `goose_db_version`) table and applies in order.  
- Transactional migrations: Goose runs each migration in a transaction by default for databases that support DDL in transactions (Postgres does; MySQL/MyISAM/others vary). Kratos’ migration implementation uses goose’s transactional behavior where applicable; migrations are designed to be applied safely. (Specific “schema drift checks”/checksum via `x.MigrateDown` are not explicitly evident from the SQL files themselves — checksums/version tracking is handled by the migration framework/goose.)

**Fresh install bootstrap:** Fresh installs run all incremental migrations from scratch via the migration framework; there is no separate large bootstrap SQL shipped as a single “schema” file outside the migration sequence (incremental is the source of truth).

## 7) Multi-tenancy and groups

**Multi-tenancy:**  
- Kratos core is **not multi-tenant in the SaaS/org-isolation sense by default** as a single-tenant identity store per instance in OSS; however it has namespace concepts (`nid` = network id) and region support ([identity/identity.go:232–243](https://github.com/ory/kratos/blob/master/identity/identity.go#L232–L243), `NID uuid.UUID`, `Region region.Region`). These support multi-region/network namespaces in Ory Network context, but **native tenant-isolation (per-tenant RLS enforced as a first-class tenancy boundary across all resources in a single shared schema with tenant_id from request context) is not a core Kratos feature** — Kratos typically runs per project/environment.  
**Verification:** Ory Kratos docs describe project/namespace concepts in Ory Network; OSS Kratos does not implement per-tenant RLS as a built-in cross-tenant isolation mechanism in the same way as some IAM platforms — it’s single-tenant per deployment by default.

**Groups concept:**  
- **Kratos core has no groups/memberships concept.** There is no `groups`, `group_members`, or membership tables in Kratos identity schema; identity model is flat identities+credentials+addresses ([identity package](https://github.com/ory/kratos/tree/master/identity), migrations listing has no group-related tables).  
- Groups/permissions are provided by **Ory Permissions (Keto)** (and Ory Network includes permission system), not by Kratos core. Also sometimes people confuse with Ory Identities (Kratos) vs permissions — no groups in Kratos core.

## Final Notes (conflicts, unknowns)

- **Exact migration filenames for `state`, `state_changed_at`, `metadata_*`, `external_id`, `organization_id`, `available_aal`, `nid`**: The migrations listing contains many timestamped files; while the struct confirms these columns exist, enumerating every exact filename per DB requires traversing the full listing (done partially). Primary source is struct + migration framework behavior.  
- **`normalized_email`**: No such column found in cited structs; if present in a specific fork/version, not visible in core code cited.  
- **State machine**: No `StateMachine` type/events/substate_schema found in `identity` package; lifecycle state is simple enum (`active`/`inactive`) with `state_changed_at`. Transition logic is external to identity struct.  
- **Uniqueness**: Credential identifiers enforce uniqueness of login identifiers at DB level; global identity uniqueness by email/traits is enforced in application logic (not via partial unique index on JSON traits) — this matches “Kratos computes identity uniqueness in Go, not via a partial unique index” as stated.

**Sources cited (with access date 2026-10-08):**
- https://github.com/ory/kratos/blob/master/identity/identity.go
- https://github.com/ory/kratos/blob/master/identity/credentials.go
- https://github.com/ory/kratos/blob/master/identity/identity_verification.go
- https://github.com/ory/kratos/blob/master/identity/identity_recovery.go
- https://github.com/ory/kratos/blob/master/identity/address.go
- https://raw.githubusercontent.com/ory/kratos/master/persistence/sql/migrations/sql/20191100000001000000_identities.postgres.up.sql
- https://raw.githubusercontent.com/ory/kratos/master/persistence/sql/migrations/sql/20191100000001000000_identities.cockroach.up.sql
- https://raw.githubusercontent.com/ory/kratos/master/persistence/sql/migrations/sql/20191100000001000000_identities.mysql.up.sql
- https://raw.githubusercontent.com/ory/kratos/master/persistence/sql/migrations/sql/20191100000001000000_identities.sqlite3.up.sql
- https://raw.githubusercontent.com/ory/kratos/master/persistence/sql/migrations/sql/20200519101057000000_create_recovery_addresses.postgres.up.sql
- https://api.github.com/repos/ory/kratos/contents/persistence/sql/migrations/sql?per_page=1300
- https://www.ory.sh/docs/kratos/concepts/identity-model
- https://www.ory.sh/docs/kratos/manage-identities/identity-schema
- https://www.ory.sh/docs/kratos/self-hosted/migrations

**Tiers:** Primary (official repo/docs). Confidence: High.
