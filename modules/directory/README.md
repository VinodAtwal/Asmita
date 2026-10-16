# `directory` — module dossier

- **Milestone tasks** (MILESTONES.md): `M1.1` (tenancy & isolation foundation), `M1.2` (data model), `M1.3`, `M1.4`, `M1.5`, `M1.6` (isolation matrix + RLS-bypass hardening), `M1.7`, `G1` (tenant configuration & compliance) · **Status**: schema through M1.7 (users, groups, memberships, attribute schema `schema_versions`/`schema_config`, credentials/identifiers, idempotency records, `outbox`) + `000007`/`000008` (tenant-inclusive FKs; app login roles); validator + store sealed at M1.3; credentials/identifiers + password-policy + hasher SPI seam at M1.4; admin CRUD HTTP surface + tx cores + audit seam at M1.5; catalog-driven isolation matrix + RLS-bypass hardening at M1.6; directory-owned transactional outbox + `iam.v1.*` events + relay at M1.7; M2.1 adds `000009` (tenant `slug` + `tenant_lookup` role) and the read side the OP needs (`Resolver`, `Provisioner`) — no authn code in this module; `G1` adds `000010` (`tenant_config` + append-only `tenant_config_history`, RLS FORCE) + `contract.ConfigReader`/`TenantConfig`/`ConfigExport` + admin config routes — the persistence owner for the `00-global/017` model
- **Owner/domain**: the identity directory for Asmita — tenants, users, groups, memberships, per-tenant attribute schema, credentials; the namespace root of tenancy.

## Responsibilities & non-goals

- **Does**: own the `directory` schema; tenant isolation foundation (pooled Postgres + RLS, `SET LOCAL` per tx, `tenant_app`/`system_batch` role matrix); `tenants` namespace root; M1.2 users/groups/memberships schema, M1.3+ attribute schema, M1.4 credential + identifier stores, per-tenant password policy, PRECIS identifier normalization, and the default password-hasher implementations behind the `libs/spi` seam; publishes `iam.v1.*` events via its own outbox (same-tx), audits through the audit seam.
- **Does not**: authenticate anyone (M2), never reads/writes `audit`'s schema (events + `audit/contract` only), no NATS (broker only when a consumer exists), schema-per-tenant only via ADR 001 escalation, never accepts tenant context from request input (env stand-in pre-M2, session-derived at M2).

## Schema & data

| | |
| --- | --- |
| Schema name | `directory` (one owner: this module; see D001) |
| Tables | `tenants` (namespace root: id, name, region, status — the documented NO-tenant_id exception, D008 §3; M1.4 adds the `password_policy` + `login_policy` jsonb columns; M2.1 adds `slug` (`NOT NULL`, unique `ux_tenants_slug`)); `users`, `groups`, `memberships` (every row carries `tenant_id` + `region`) added at M1.2 (009); `schema_versions` (append-only, immutable-publish versions) + `schema_config` (per-tenant active pointer) added at M1.3 (010); `credentials` (`(tenant_id,user_id,kind)` unique, single PHC hash) + `identifiers` (normalized values, `(tenant_id,type,value)` unique + partial-unique one-username-per-user) added at M1.4 (000004); `idempotency_keys` added at M1.5 (000005); `outbox` (directory-owned transactional outbox; `event_id` PK shared with the `audit_log` row) added at M1.7 (000006); `tenant_config` (per-tenant `profile`/`residency`/`capabilities`/`policies` jsonb + `version`, `tenant_id` PK) + `tenant_config_history` (append-only diff, `(tenant_id,version)` PK) added at `G1` (000010) |
| Migrations | `migrations/` (golang-migrate, embedded; expand → migrate → contract) |
| Cross-module access | *never — events only; contract interfaces for sync needs* |

## Contracts

- **Exposes** (`contract/`): admin wire DTOs (`User`, `CreateUserRequest`, `UpdateUserRequest`, `Group`, `CreateGroupRequest`, `UpdateGroupRequest`, `Membership`, `AddMemberRequest`, `AttributeSchemaVersion`, `PublishSchemaRequest`, `ListResponse[T]`) added at M1.5; **M2.1** adds `contract.Tenant` (`{ID,Region,Slug}`), `contract.TenantResolver` (`ResolveBySlug` → `ErrTenantNotFound`) and `contract.Provisioner` (`EnsureTenant(ctx,slug,region)`, `EnsureSeedUser(ctx,Tenant,subject)`), implemented by `directory.NewResolver` (lookup pool) / `directory.NewProvisioner` (system pool). **`G1`** adds the `00-global/017` tenant-config contract: `contract.TenantConfig` (`{TenantID,Region,Residency,Profile,ProfileVersion,Version,Capabilities,Policies}`), `contract.ConfigReader` (`Effective(ctx,tenantID)` → default/Version 0 when no row; `Export(ctx,tenantID)` → `ConfigExport{Config,History}` for M6.1 evidence), `contract.ConfigExport`/`ConfigHistoryEntry`, implemented by `directory.NewConfigReader(tenantPool)` (RLS-governed reads). `iam.v1.*` events are emitted from `directory.outbox` at M1.7 (`directory.NewOutboxRelay`/`NewOutboxLagChecker` in `outbox.go` are the exported composition handles).
- **Consumes** (other modules' `contract/`): `audit/contract` (`AuditRecorder.RecordAudit` — added at M1.5), `gateway/contract` (`Route`, `PathVar`, `RequestID`/`OpID`), `libs/tenancy` (Tenant + role pools).

## Events (outbox = truth)

Every mutation writes one `directory.outbox` row + one `audit.audit_log` row sharing `event_id` in the same `tenant_app` tx (`recordMutation`, 013 §3.5); the module relay drains it via `libs/spi.Publisher` (default `audit.inbox`, deduped on `event_id`). Subject catalog in `internal/outbox/subjects.go`, source `"directory"`.

| Subject (`domain.vN.event`) | Trigger | Payload gist |
| --- | --- | --- |
| `iam.v1.user.created` | `user.create` | `{action,resource_type,resource_id}` |
| `iam.v1.user.updated` | `user.update` (no `status` in body) | same |
| `iam.v1.user.status_changed` | `user.update` (`status` in body) | same |
| `iam.v1.user.deleted` | `user.delete` (soft) | same |
| `iam.v1.group.created` / `.updated` / `.deleted` | group mutations | same |
| `iam.v1.membership.added` / `.revoked` | membership mutations | same |
| `iam.v1.attribute_schema.published` | `attribute_schema.publish` | same |
| `iam.v1.tenant_config.updated` | `tenant_config.update` (`G1`, `PUT /admin/v1/tenant-config`) | same |

Payloads are metadata-only (ids + action; no PII, no values — 013 §7 Q3). Delivery is **at-least-once, unordered**; consumers dedupe on `event_id` (013 §3.4).

## SPI seams used/implemented

- **Uses**: `libs/tenancy` — TenantCtx tx wrapper + `tenant_app`/`system_batch` pools (roles created by the directory migration).
- **Implements**: credential hasher seam (M1.4, `libs/spi` `PasswordHasher`; default `argon2id`, plus `scrypt` + `pbkdf2-sha256`; registration happens explicitly at the composition root via `directory.RegisterHashers` / `RegisterHashersFromEnv` (`ASMITA_HASHER_*` env overrides, empty ⇒ defaults), no `init()`; swap proof in `plugins/hasher`).

## Dependencies

- `github.com/jackc/pgx/v5` (driver) — listed in `STRUCTURE.md` §5.
- `github.com/google/uuid` (v1.6.0) — immutable `schema_versions.id` + FK pointer (M1.3); already vetted via `libs/ids`, `STRUCTURE.md` §5.
- `golang.org/x/crypto` (v0.57.0) — argon2id/scrypt/pbkdf2 password hashing (M1.4), `STRUCTURE.md` §5.
- `golang.org/x/text` (v0.42.0) — PRECIS + NFKC identifier normalization (M1.4), `STRUCTURE.md` §5.
- `libs/tenancy`, `libs/ids`, `libs/spi` via `go.work` (not in go.mod).

## Key invariants & gotchas

- Deny-closed: tenant context comes only from `TenantCtx` (tx-local `SET LOCAL`); missing/stalled `SET` ⇒ 0 rows, never a leak.
- **Attribute schema immutability is DB-level, not app discipline (010 §3.6)**: `tenant_app` grants are `SELECT, INSERT` on `schema_versions` and `SELECT, INSERT, UPDATE` on `schema_config` only — a published version can never be UPDATE/DELETEd on the request path; `system_batch` keeps ALL (instance-level jobs only). The compiled validator + `compiled_hash`/`spec_hash` (sha256 canonical) is the **only authority** over both jsonb bags; any drift → `ErrCompileDrift`/`ErrStaleSpec` → deny.
- Sealed-validator rule (validates a bag by bag, merges onto existing values — never replaces; null = absent; unknown attribute names rejected, deny-closed), per 010 §3.4.
- RLS `FORCE` on every directory table + `tenant_app` (NOBYPASSRLS) request path; `system_batch` (BYPASSRLS) ONLY for instance-level jobs (relay, migrate/seed, lag checker, backup, fixtures) — never the request path.
- **Tenant config write is one tx (`G1`, 017 §5.7):** `PUT /admin/v1/tenant-config` validates the selected `profile`/`capabilities`/`policies` through the `libs/tenantconfig` registry + profile bounds (fail closed on unknown key / invalid value / profile violation), then writes `tenant_config` (+`version`) + `tenant_config_history` + `directory.outbox` (`iam.v1.tenant_config.updated`) + `audit.audit_log` sharing one `event_id` in **one** tx. Actor is the interim `"admin"` until M2 supplies the subject (017 §5.8). A write whose validated state equals the current row is a **no-op** (017 §5.7): `version` is not bumped and no history/outbox/audit rows are written. Reads (`GET /admin/v1/tenant-config`, `.../export`) go through `ConfigReader` on the `tenant_app` pool; `TenantConfig` carries `Residency` (the `region` vs `residency` split) so M6.2 can consume it. The registry + profiles are wired at the composition root only; the module imports `libs/tenantconfig` (a lib, not a module). **Post-commit hook (018 §5.6):** a *state-changing* config write returns an optional post-commit callback that the idempotency wrapper runs **only after `tx.Commit`** (never on a replay or a rollback); `cmd/asmita` supplies it as `AdminConfig.OnConfigChange` to invalidate the cached `Effective`. The hook is nil-guarded — the module has no dependency on `libs/cache` and a nil hook is a no-op (the generic `handlerFunc` post-commit seam lets every mutation opt in; 018 §5.6).
- **Tenant-inclusive composite FKs (M1.6, 014 §3.1/§3.2, migration `000007`):** Postgres **RI checks always bypass RLS** (verified live), so a plain single-column FK lets a child row in tenant A reference a parent id owned by tenant B. `000007` restores a parent `UNIQUE (tenant_id, id)` on `users`/`groups`/`schema_versions` (reversing 009 decision D2 — see ADR `002`) and swaps each child FK to the composite `(tenant_id, <parent>_id)`, so a cross-tenant reference fails `23503` **before** the RLS `WITH CHECK` even runs (a foreign-tenant insert is rejected `42501` by RLS first). A dirty-data **preflight** (`DO` block) aborts the migration if any existing child row already violates the constraint; the 000007 down re-adds the original single-column FKs with drop-then-create (idempotent, rule 11).
- **Isolation matrix is catalog-driven (M1.6, 014 §3.4):** `internal/directory`'s `isolation_integration_test.go` enumerates `tenantTables` and asserts, both directions, that every `directory` table has RLS enabled + `FORCE` + a tenant policy and that no orphan policy exists — a new table without a matrix case fails the suite.
- **Compliance mapping (M1.6, 014 §7 Q7):** the matrix + bypass proofs are audit-ready evidence for **OWASP A01 (Broken Access Control)**, **ASVS V8.4.1** (tenant data isolation) and **NIST SP 800-53 AC-3** (access enforcement) — no separate control framework is introduced.
- The pooling roles are cluster-level and created idempotently by the migration (dev/CI); production may pre-create them — the migration's `DO $$` block skips existing roles.
- **Tenant slug + lookup role (M2.1, 016 §7.3, migration `000009`):** `tenants.slug` is canonicalized exactly as the resolver validates (lower, non-alnum → `-`, squeezed, trimmed, ≤63) and unique; the OP resolves `slug → tenant` over a dedicated `tenant_lookup` pool (`NOLOGIN NOBYPASSRLS`, member of `tenant_login`) whose grant on `directory.tenants` is **column-limited to `(id, name, region, slug, status)`** with a `USING (true)` select policy — the one cross-tenant read the request path needs, and **no `system_batch` on the request path**. `ResolveBySlug` filters `status = 'active'` (unknown/inactive ⇒ `ErrTenantNotFound` ⇒ deny-closed 404).
- **Login roles (M1.6, 014 §3.6.1, migration `000008`):** the deployment connects through two **non-superuser** login roles, `tenant_login` (can `SET ROLE tenant_app`) and `system_login` (can `SET ROLE system_batch`), so `SET ROLE …`/`RESET ROLE` are real privilege transitions rather than a superuser no-op. The migration creates them **passwordless** (rule 7 — no secret in DDL); the dev/CI path applies passwords from env via `asmita provision-logins` (`ALTER ROLE %I WITH LOGIN PASSWORD %L` from `TENANT_LOGIN_PASSWORD`/`SYSTEM_LOGIN_PASSWORD`, after `migrate up`). The request path uses `TENANT_DATABASE_URL` (`tenant_login`), instance jobs use `SYSTEM_DATABASE_URL` (`system_login`); `DATABASE_URL` (deploy/superuser) is used only for migrate/provision and owner-level verification.
- Every SQL statement is idempotent (rule 11); RLS policies use drop-then-create.
- Migrations run as the deploy role (superuser in dev) and bypass RLS — the app must never query as that role.
- **Password change protocol (M1.4, 011 §3.7):** `SetPassword` reads the tenant's `password_policy` (missing ⇒ `ErrNoTenant`; unparseable/non-object/null ⇒ `ErrInvalidPolicy` — deny-closed), validates code-point length + the embedded common-password deny-list, hashes via `spi.DefaultHasher()`, and upserts exactly one `credentials` row per `(tenant_id,user_id,kind)` — rotation **replaces** the superseded hash. Plaintext is zeroed after hashing and never logged/stored. Policy **deny** is checked before hashing (a rejected password writes no row).
- **Verification demux (M1.4, 011 §3.8):** `Verify` parses the stored PHC token, resolves the provider via `spi.LookupHasher` (so old algorithms still verify after a default swap), and returns `(false, nil)` on unknown provider/malformed hash/empty credential — never an error that distinguishes "no such user" from "wrong password".
- **Identifier invariants (M1.4, 011 §3.5/§3.6):** values are PRECIS-normalized (`FoldWidth`/`LowerCase`/NFKC, BidiRule + disallow-sets) before every store/lookup, so `"Alice"`, `"ALICE"`, `"Ａlice"` collide; per `(tenant_id,type,value)` unique; **at most one username per user** (`ux_identifiers_one_username`) — a second `Ensure(...username...)` ⇒ `ErrUsernameAlreadySet`, an existing value owned by another user ⇒ `ErrIdentifierTaken`; username rows are protected (`Remove(username)` ⇒ `ErrUsernameProtected`) and released only by `RemoveAll` — which is **not** called by the M1.5 delete path (soft-delete only; see next bullet); it is reserved for the future hard-delete / reuse-after-tombstone operation. Email is addr-spec only (no display name); phone is E.164. All rows carry `tenant_id` + `region` and are RLS `FORCE`d like the rest of the schema (`tenant_app` full CRUD, `system_batch` ALL).
- **Admin CRUD surface (M1.5, 012):** `/admin/v1` users/groups/memberships/attribute-schema. Every mutation runs on ONE `tenant_app` tx (rule 3): `Idem.Claim` → business write → `AuditRecordAudit` → `Idem.Finish` → commit; any error rolls the whole tx back. Idempotency is scoped `(tenant_id, surface, key)` with `surface = "METHOD /path"`; **only 2xx responses are cached** and the cached body is `bytea` so a replay is **byte-identical** (`METHOD\npath\ncanonical-json` request hash; same key + different body ⇒ 409 `idempotency_key_reuse`; missing key ⇒ 400). Tenant is `DIRECTORY_TENANT_ID`/`DIRECTORY_REGION` (dev-only until M2); routes mount only when set (deny-closed). Metadata writes validate against the active schema; no active schema ⇒ 422 (deny-closed). Audit is metadata-only `{action,resource_type,resource_id}`. **`DELETE` is a soft-delete** (`status='deleted'`; repeat delete 200, no audit) — it does **not** release the username identifier or credentials (`RemoveAll`/`Remove` are reserved for a future hard-delete), so a tombstoned username stays taken; `user.create`'s `mapPasswordErr` maps only the three policy-violation sentinels to 422 (server faults fall through to 500).
- **Tx cores (M1.5, 012 §3.4):** every store exposes a `...Tx(ctx, tx, …)` core that runs on the caller's tx (no commit), with the pool-opening public method wrapping it: `credentials.SetPasswordTx`, `identifiers.EnsureTx`, `attributeschemastore.PublishVersionTx`/`GetActiveTx`. New tx-based packages: `internal/store` (users/groups/memberships) and `internal/idempotencystore` (`Claim`/`Finish`).
- **Events via outbox (M1.7, 013):** `recordMutation(ctx, tx, action, subject, resourceType, resourceID)` mints one uuidv7, writes the `directory.outbox` row (RLS `WITH CHECK` on `tenant_id`) and the append-only `audit.audit_log` row sharing that `event_id`, all on the caller's `tenant_app` tx — business + outbox + audit + idempotency commit or roll back together. The **module relay** (`directory.NewOutboxRelay`, an instance job on the `system_batch` pool) claims with `FOR UPDATE SKIP LOCKED`, `ORDER BY (recorded_at, event_id)`, `attempts < 10`, publishes via `libs/spi.Publisher` (default `audit.inbox`, `ON CONFLICT (event_id) DO NOTHING`), then marks `published_at`. Delivery is **at-least-once, unordered**; a poison row dead-letters at `maxAttempts = 10` (no replay UI). `Event.Time` is the row's `recorded_at` (commit time, not publish time). The lag checker `directory.outbox.lag` is non-critical (dead-letter ⇒ fail, pending > 1000 ⇒ degraded). `system_batch` is BYPASSRLS and only ever used by the relay/checker, never the request path. No broker (NATS deferred to M5.3).

## Where things live

| Piece | Path |
| --- | --- |
| RLS/tenancy foundation + `tenants` root | `migrations/000001_directory_tenancy.*` |
| Data-model schema (users/groups/memberships) | `migrations/000002_directory_data_model.*` (009) |
| Attribute-schema schema (`schema_versions`/`schema_config`, grant-split immutability) | `migrations/000003_attribute_schema.*` (010) |
| Tenancy proof (isolate, misused pooler, deny-closed, bypass) | `tenancy_integration_test.go` (root, `+integration`) |
| Data-model schema-conformance proof (two-tenant) | `data_model_integration_test.go` (root, `+integration`); up/down/up replay in `cmd/asmita/internal/migrate` |
| Attribute-schema validator/compiler (compile-or-fail; sealed validator + hashes) | `internal/attributeschema/` (+ `compile_test.go`/`validate_test.go`/`hash_test.go`) |
| Attribute-schema store (`PublishVersion` row-lock publish, `GetActive`, `ListVersions`) | `internal/attributeschemastore/` (+ `store_integration_test.go`) |
| Credential store (`SetPassword`/`Verify`/`Remove`) | `internal/credentials/` (+ `credentials_integration_test.go`) |
| Identifier normalization + store (`NormalizeIdentifier`, `Ensure`/`Remove`/`RemoveAll`/`Lookup`) | `internal/identifiers/` (+ `normalize_test.go`, `identifiers_integration_test.go`) |
| Password-policy engine + embedded deny-list | `internal/passwordpolicy/` (+ `denylist.txt`, `policy_test.go`) |
| Default password hashers (argon2id/scrypt/pbkdf2-sha256) + registry wiring | `internal/hasher/` (+ `hasher_test.go`); seam in `libs/spi/hasher.go`; `RegisterHashers` in `doc.go` |
| Plugin hasher-seam swap proof (STRUCTURE §4) | `plugins/hasher/` |
| Credentials/identifiers schema + policy columns | `migrations/000004_credentials.*` |
| Idempotency records `(tenant_id,surface,key)` (`response_body bytea`) | `migrations/000005_admin_crud.*` |
| Directory outbox table (RLS + partial pending index + grants) | `migrations/000006_events_outbox.*` |
| Tenant-inclusive composite FKs + dirty-data preflight (M1.6) | `migrations/000007_tenant_inclusive_fks.*` (014; ADR 002) |
| App login roles `tenant_login`/`system_login` (M1.6; passwordless DDL) | `migrations/000008_app_login_roles.*` (014) |
| Tenant `slug` + `tenant_lookup` role + column-limited grant (M2.1) | `migrations/000009_tenant_slug.*` (016) |
| Slug→tenant resolver (`tenant_lookup` pool, active-only) + tenant provisioner | `tenant.go` (`NewResolver`), `provision.go` (`NewProvisioner`); contracts in `contract/tenant.go`, `contract/provision.go` |
| Isolation matrix + RLS-bypass suite (catalog guard, grant-aware matrix, non-superuser bypass) | `isolation_integration_test.go` (root, `+integration`) |
| Outbox store/relay/checker + subject catalog | `internal/outbox/` (+ `outbox_integration_test.go`, `subjects_test.go`) |
| Exported outbox composition handles for `cmd` | `outbox.go` (`NewOutboxRelay`, `NewOutboxLagChecker`) |
| Admin CRUD HTTP surface (`/admin/v1`, 16 routes, idempotency flow, problem+json) | `internal/httpapi/` (+ `httpapi_test.go`; `+integration` in `cmd/asmita/admin_integration_test.go`) |
| User/group/membership persistence (tx-based) | `internal/store/` (+ `store_integration_test.go`) |
| Idempotency persistence (`Claim`/`Finish`, tx-based) | `internal/idempotencystore/` (+ `store_integration_test.go`) |
| Composition surface for `cmd` (avoids importing `internal/`) | `admin.go` (`directory.AdminRoutes`, `AdminConfig` incl. `OnConfigChange`) |
| Outbox/relay/checker + subjects | `internal/outbox/`; handles in `outbox.go` |

| Tests/fixtures | `.../testdata/` |